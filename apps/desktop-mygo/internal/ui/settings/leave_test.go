package settings_test

import (
	"errors"
	"testing"

	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

func leaver(h *harness) shell.Leaver { return h.Win.Dest(shell.DestSettings).(shell.Leaver) }

// No form, or a clean one: nothing to ask, proceed is not called. A form with changes: false, the question, and proceed only by
// Discard (once).
func TestCanLeaveContract(t *testing.T) {
	h := newHarness(t, uitest.Options{Lang: "en", W: 1040, H: 800})
	n := 0
	proceed := func() { n++ }
	h.open()
	if !leaver(h).CanLeave(proceed) {
		t.Fatal("no form")
	}
	h.onAccounts() // with no account the empty form opens by itself
	if !leaver(h).CanLeave(proceed) {
		t.Fatal("an empty form is not unsaved work")
	}
	h.Type("alice")
	if leaver(h).CanLeave(proceed) {
		t.Fatal("a form with changes was left")
	}
	h.Settle()
	if n != 0 || !h.Has("Discard your changes?") {
		t.Fatal("proceed called before the answer")
	}
	h.pressButton("Keep editing")
	h.Settle()
	if n != 0 {
		t.Fatal("Keep editing went on")
	}
	leaver(h).CanLeave(proceed)
	h.Settle()
	h.pressButton("Discard")
	h.Settle()
	if n != 1 {
		t.Fatalf("Discard called proceed %d times", n)
	}
}

// A form being saved holds the move until the core answers: a saved form lets it go (once, no question), a failed one asks.
func TestCanLeaveWhileSaving(t *testing.T) {
	for _, fail := range []bool{false, true} {
		h := newHarness(t, uitest.Options{Lang: "en", W: 1040, H: 800})
		h.onAccounts()
		h.fillNew("alice", "sip.example.org", secretPW)
		if fail {
			h.Core.SaveErr = errors.New("the engine said no")
		}
		h.Click(loc(h).T(i18n.Save)) // on the lane, not answered yet
		n := 0
		if leaver(h).CanLeave(func() { n++ }) {
			t.Fatalf("fail=%v: a form being saved was left", fail)
		}
		h.Step()
		if h.Has("Discard") {
			t.Fatalf("fail=%v: a question while the save is in flight", fail)
		}
		h.Lanes()
		h.Settle()
		if !fail {
			if n != 1 || h.Has("Discard your changes?") {
				t.Fatalf("saved: proceed %d, question %v", n, h.Has("Discard your changes?"))
			}
			continue
		}
		if n != 0 || !h.Has("Discard your changes?") {
			t.Fatalf("failed save: proceed %d, question %v", n, h.Has("Discard your changes?"))
		}
		h.pressButton("Discard")
		if n != 1 {
			t.Fatalf("failed save, Discard: proceed %d", n)
		}
	}
}
