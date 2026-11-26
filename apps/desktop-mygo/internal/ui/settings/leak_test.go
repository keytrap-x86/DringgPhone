package settings_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/i18n"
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
func TestThePasswordNeverLeaks(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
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
			if u, _ := h.TT.AccessByRole(ui.RoleTextField, l.T(i18n.UserName)); u.Value != "alice" {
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
			if a, _ := h.TT.AccessByRole(ui.RoleTextField, l.T(i18n.Password)); a.Value != "" {
				t.Fatalf("the password field keeps %q after a failed save", a.Value)
			}
			// the buffer really was emptied: saving again without retyping sends no password
			h.Core.SaveErr = nil
			n := len(h.Core.Log)
			h.Click(l.T(i18n.Save))
			if len(h.Core.Log) != n+1 {
				t.Fatalf("the second save was not asked: %v", h.Core.Log)
			}
			if s, ok := h.Core.LastSecret.Get(); ok {
				t.Fatalf("the emptied buffer still sent a password (%d characters)", len(s.Reveal()))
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
		})
	}
}

var _ = uitest.Options{}
