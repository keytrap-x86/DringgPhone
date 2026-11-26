package settings_test

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// everything the toolkit exposes as text: every string of every accessible element, the texts, the alerts, the announcements and the
// clipboard.
func exposed(h *harness) []string {
	var out []string
	for _, a := range h.TT.AccessAll() {
		v := reflect.ValueOf(a)
		for i := 0; i < v.NumField(); i++ {
			if v.Field(i).Kind() == reflect.String {
				out = append(out, v.Field(i).String())
			}
		}
	}
	out = append(out, h.TT.Texts()...)
	out = append(out, h.TT.Alerts()...)
	out = append(out, h.TT.Announcements()...)
	out = append(out, h.TT.Clipboard())
	return out
}

func assertNoSecret(t *testing.T, h *harness, where string) {
	t.Helper()
	for _, s := range exposed(h) {
		if strings.Contains(s, secretPW) || strings.Contains(s, "LEAKCANARY") {
			t.Fatalf("%s: the password is exposed in %q", where, s)
		}
	}
	for _, st := range settings.States(h.Win.Dest(shell.DestSettings)) {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q"} {
			if out := fmt.Sprintf(verb, st); strings.Contains(out, secretPW) || strings.Contains(out, "LEAKCANARY") {
				t.Fatalf("%s: %s of %T prints the password: %s", where, verb, st, out)
			}
		}
	}
}

// THE PASSWORD NEVER LEAKS: not in a name, value, description or placeholder, not in a text, an alert, an announcement, the
// clipboard, an error, nor in the print of a state struct (value or pointer, every verb) - while typing, while saving, after a
// failure, after a success.
// Parity rows: UI-222.
func TestThePasswordNeverLeaks(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			logs := captureLogs(t)
			h := newHarness(t, opts(lang, 480))
			l := loc(h)
			h.onAccounts()
			h.Type("alice")
			h.tab()
			h.Type("sip.example.org")
			h.tab()
			h.Type(secretPW)
			assertNoSecret(t, h, "typing")
			// the audit sees typed text in an ordinary field (so it would see the password if it were exposed)
			if u := h.field(l.T(i18n.UserName)); u.Value != "alice" {
				t.Fatalf("the audit cannot see typed text: %q", u.Value)
			}
			// the field is masked, and copying from it puts nothing on the clipboard
			pw, ok := h.TT.AccessByRole(ui.RoleTextField, l.T(i18n.Password))
			if !ok || !pw.Password {
				t.Fatalf("password field %+v ok=%v", pw, ok)
			}
			h.Key(h.Win.Mod(), ui.KeyA)
			h.Key(h.Win.Mod(), ui.KeyC)
			assertNoSecret(t, h, "copy")

			// a failed save: the error is shown, the field was emptied, the password is nowhere
			h.Core.SaveErr = errors.New("the engine said no")
			h.Click(l.T(i18n.Save))
			if s, ok := h.Core.LastSecret.Get(); !ok || s.Reveal() != secretPW {
				t.Fatal("the first save did not carry the typed password: the later phases would prove nothing")
			}
			assertNoSecret(t, h, "saving")
			h.Lanes()
			h.Settle()
			assertNoSecret(t, h, "failed save")
			if !h.Has("the engine said no") {
				t.Fatalf("the failure is not shown: %v", h.TT.Texts())
			}
			if a := h.field(l.T(i18n.Password)); a.Value != "" || !a.Invalid {
				t.Fatalf("the password field after a failed save: %+v", a)
			}
			// the emptied buffer is never sent as "no password": the form asks for it again and does not save without it
			h.Core.SaveErr = nil
			n := len(h.Core.Log)
			h.Key(0, ui.KeyEnter)
			if len(h.Core.Log) != n {
				t.Fatalf("a save went out without the password the user had typed: %v", h.Core.Log)
			}
			h.focus(l.T(i18n.Password))
			h.Type(secretPW)
			h.Click(l.T(i18n.Save))
			if len(h.Core.Log) != n+1 {
				t.Fatalf("the second save was not asked: %v", h.Core.Log)
			}
			if s, ok := h.Core.LastSecret.Get(); !ok || s.Reveal() != secretPW {
				t.Fatal("the retyped password did not reach the core")
			}
			h.Lanes()
			h.Settle()
			assertNoSecret(t, h, "second save")
			// and a retyped one goes through
			h.Click(l.T(i18n.AddAccountEllipsis))
			h.Type("carol")
			h.tab()
			h.Type("sip.example.org")
			h.tab()
			h.Type(secretPW)
			h.Click(l.T(i18n.Save))
			h.Lanes()
			h.Settle()
			assertNoSecret(t, h, "after save")
			if out := logs.String(); strings.Contains(out, secretPW) || strings.Contains(out, "LEAKCANARY") {
				t.Fatalf("the password reached the log: %q", out)
			}
		})
	}
}

// syncBuffer is a log destination the lanes may write to from any goroutine.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// captureLogs sends the default log and slog output to a buffer for the rest of the test, and proves the capture works.
func captureLogs(t *testing.T) *syncBuffer {
	t.Helper()
	buf := &syncBuffer{}
	oldWriter, oldFlags, oldSlog := log.Writer(), log.Flags(), slog.Default()
	log.SetOutput(buf)
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(oldSlog); log.SetOutput(oldWriter); log.SetFlags(oldFlags) })
	log.Print("probe-log")
	slog.Info("probe-slog", "secret", domain.NewSecret(secretPW))
	out := buf.String()
	if !strings.Contains(out, "probe-log") || !strings.Contains(out, "probe-slog") || strings.Contains(out, secretPW) {
		t.Fatalf("the log capture does not work (or a Secret printed in clear): %q", out)
	}
	return buf
}

// A failure of the core whose text CONTAINS the password is shown with the password replaced: the text comes from the engine or the
// credential store, which may repeat what it was given. Both shapes of error are covered, in both languages, and the log stays clean.
func TestACoreErrorThatContainsThePasswordIsRedacted(t *testing.T) {
	cases := map[string]error{
		"plain":       errors.New("sign-in refused for the password " + secretPW + ": try again"),
		"presentable": intents.Error{PresentableError: domain.NewPresentableError("Rejected "+secretPW, "The store said "+secretPW+" and "+secretPW+" again.")},
	}
	for name, e := range cases {
		for _, lang := range []string{"en", "fr"} {
			t.Run(name+"-"+lang, func(t *testing.T) {
				logs := captureLogs(t)
				h := newHarness(t, opts(lang, 480))
				l := loc(h)
				h.onAccounts()
				h.Type("alice")
				h.tab()
				h.Type("sip.example.org")
				h.tab()
				h.Type(secretPW)
				h.Core.SaveErr = e
				h.Click(l.T(i18n.Save))
				h.Lanes()
				h.Settle()
				assertNoSecret(t, h, "failed save with the password in the error")
				if !h.Has("try again") && !h.Has("The store said") {
					t.Fatalf("the failure is not shown at all: %v", h.TT.Texts())
				}
				found := false
				for _, tx := range h.TT.Texts() {
					found = found || strings.Contains(tx, domain.RedactedText)
				}
				if !found {
					t.Fatalf("the redaction mark is not shown: %v", h.TT.Texts())
				}
				if out := logs.String(); strings.Contains(out, secretPW) {
					t.Fatalf("the password reached the log: %q", out)
				}
			})
		}
	}
}

var _ = uitest.Options{}
