package settings_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/uitest"
)

var logStart = time.Date(2026, 12, 2, 16, 4, 5, 0, time.UTC)

func sampleLogs() []app.LogLine {
	texts := []string{
		"app id org.dringg.phone.mygo.dev (null audio: false, OS integration: true)",
		"engine: running",
		"account 1: registering",
		"account 1: registered",
		"realtime /v1/realtime/sync: name resolution failed",
		"realtime: Real time unavailable. Reconnecting automatically.",
		"call 1: incoming, ringing here",
		"call 1: ended (486 Busy Here)",
	}
	out := make([]app.LogLine, len(texts))
	for i, s := range texts {
		out[i] = app.LogLine{At: logStart.Add(time.Duration(i) * time.Second), Text: s}
	}
	return out
}

// onLogs opens Settings on the Logs pane.
func (h *harness) onLogs() {
	h.T.Helper()
	h.openOn(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneLogs)})
}

// The pane shows the journal newest first, says where the file is, tells the core it is shown, and follows new lines.
func TestLogsPaneShowsTheJournal(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			h.Core.Logs, h.Core.LogPath = sampleLogs(), "/logs/dringg.log"
			h.onLogs()
			title := map[string]string{"en": "Diagnostics & About", "fr": "Diagnostic et à propos"}[lang]
			if !h.Has(title) || !h.Has("16:04:12") || !h.Has("call 1: ended (486 Busy Here)") {
				t.Fatalf("the journal is not shown: %s", h.screen())
			}
			if s := h.screen(); !strings.Contains(s, "/logs/dringg.log") {
				t.Fatalf("the file is not named: %s", s)
			}
			if s := h.screen(); strings.Index(s, "call 1: ended") > strings.Index(s, "engine: running") {
				t.Fatalf("the newest line is not first: %s", s)
			}
			if h.lastShown() != domain.Some(present.SettingsPaneLogs) {
				t.Fatalf("the core was told %v", h.lastShown())
			}
			h.Core.Logs = append(h.Core.Logs, app.LogLine{At: logStart.Add(time.Minute), Text: "network: offline"})
			h.Fake.Publish() // the core wakes the window for a new line while the pane is shown
			h.Settle()
			if !h.Has("network: offline") {
				t.Fatalf("a new line is not shown: %s", h.screen())
			}
		})
	}
}

// Copy puts every line on the clipboard, oldest first, with full timestamps; only the newest lines are drawn.
func TestLogsCopyTakesEveryLine(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	for i := range 230 {
		h.Core.Logs = append(h.Core.Logs, app.LogLine{At: logStart.Add(time.Duration(i) * time.Second), Text: fmt.Sprintf("line %03d", i)})
	}
	h.onLogs()
	if h.Has("line 029") || !h.Has("line 030") || !h.Has("line 229") {
		t.Fatalf("the pane does not draw exactly the newest 200 lines: first %t, 30th %t, last %t", h.Has("line 029"), h.Has("line 030"), h.Has("line 229"))
	}
	if s := h.screen(); !strings.Contains(s, "30 older lines") {
		t.Fatalf("the hidden lines are not counted: %s", s[max(len(s)-300, 0):])
	}
	h.pressButton("Copy the logs")
	got := h.TT.Clipboard()
	if !strings.HasPrefix(got, "2026-12-02 16:04:05.000 line 000\n") || !strings.HasSuffix(got, " line 229\n") || strings.Count(got, "\n") != 230 {
		t.Fatalf("clipboard: %d lines, starts %q", strings.Count(got, "\n"), got[:min(len(got), 60)])
	}
	if !h.Has("Copied.") {
		t.Fatalf("no confirmation: %s", h.screen()[:300])
	}
}

// Without a file the pane says the journal is lost at quit; with no line Copy is disabled.
func TestLogsPaneWithoutFileOrLines(t *testing.T) {
	h := newHarness(t, opts("fr", 1040))
	h.onLogs()
	s := h.screen()
	if !strings.Contains(s, "mémoire seulement") || !strings.Contains(s, "Rien pour l’instant.") {
		t.Fatalf("screen: %s", s)
	}
	if b, ok := h.control("Copier le journal"); !ok || !b.Disabled {
		t.Fatalf("Copy with no line: found %t, disabled %t", ok, b.Disabled)
	}
}

func TestLogsSnapshots(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, lang := range []string{"en", "fr"} {
			for _, w := range []int{360, 1040} {
				th := "light"
				if dark {
					th = "dark"
				}
				name := fmt.Sprintf("logs-%s-%s-%d", th, lang, w)
				t.Run(name, func(t *testing.T) {
					h := newHarness(t, uitest.Options{Lang: lang, W: w, H: 900, Dark: dark})
					h.Core.Logs, h.Core.LogPath = sampleLogs(), `C:\Users\Someone\AppData\Roaming\DringgPhoneDesktop.org.dringg.phone.mygo\logs\dringg.log`
					h.onLogs()
					if !h.Has("engine: running") {
						t.Fatalf("screen: %s", h.screen())
					}
					kittest.Snapshot(t, h.TT, name)
				})
			}
		}
	}
}
