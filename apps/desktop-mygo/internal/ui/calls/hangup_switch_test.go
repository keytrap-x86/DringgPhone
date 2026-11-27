package calls_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/ui/uitest"
)

// The card's own Hang up (a tall pane) and the pinned bar's (a short one) are different controls with a latch each. When the window
// is resized across the threshold the hang up that was already reported must not be reported again by the control that takes over.

func hangName(h *uitest.Harness) string {
	return h.Fake.Localizer().Tr(i18n.HangUpCallWith, i18n.A("name", "Alice Martin"))
}

func resize(h *uitest.Harness, w, hh int) {
	h.T.Helper()
	h.TT.SetSize(w, hh)
	h.Step()
	h.Settle()
}

func newSwitchHarness(t *testing.T) *uitest.Harness {
	t.Helper()
	h := uitest.New(t, uitest.Options{W: 320, H: 760})
	uitest.States[5].Apply(h) // one active call
	h.Settle()
	if _, ok := h.TT.Access(hangName(h)); !ok {
		t.Fatal("no Hang up")
	}
	return h
}

func TestResizeAcrossTheThresholdWithEnterHeldReportsOnce(t *testing.T) {
	h := newSwitchHarness(t)
	if !tabTo(h, hangName(h)) {
		t.Fatal("Hang up not reachable")
	}
	h.Elapse(700)
	h.TT.KeyDown(ui.KeyEnter) // a fresh press after the guard: reported
	h.Step()
	for i := 0; i < 3; i++ {
		h.TT.KeyRepeat(0, ui.KeyEnter)
		h.Step()
	}
	resize(h, 320, 480) // the card's button is replaced by the pinned bar's
	for i := 0; i < 3; i++ {
		h.TT.KeyRepeat(0, ui.KeyEnter) // the key is still held
		h.Step()
	}
	h.TT.KeyUp(ui.KeyEnter)
	h.Step()
	if n := asked(h, "hangup"); n != 1 {
		t.Fatalf("%d hang ups reported", n)
	}
	// a new press on the control that took over is a new decision of the user, but the call is already being hung up
	if !tabTo(h, hangName(h)) {
		t.Fatal("the pinned Hang up is not reachable")
	}
	h.Elapse(700)
	h.Key(0, ui.KeyEnter)
	if n := asked(h, "hangup"); n != 1 {
		t.Fatalf("the new control reported again: %d", n)
	}
}

func TestResizeRightAfterAReportReportsOnce(t *testing.T) {
	for _, to := range [][2]int{{320, 480}, {360, 480}} {
		h := newSwitchHarness(t)
		if !tabTo(h, hangName(h)) {
			t.Fatal("Hang up not reachable")
		}
		h.Elapse(700)
		h.Key(0, ui.KeyEnter)
		resize(h, to[0], to[1])
		tabTo(h, hangName(h))
		h.Elapse(700)
		h.Key(0, ui.KeyEnter)
		h.Click(hangName(h)) // a pointer press too
		resize(h, 320, 760)
		h.Click(hangName(h))
		if n := asked(h, "hangup"); n != 1 {
			t.Fatalf("%v: %d hang ups reported", to, n)
		}
	}
}

func TestResizeWithinTheGuardKeepsTheGuard(t *testing.T) {
	h := newSwitchHarness(t)
	if !tabTo(h, hangName(h)) {
		t.Fatal("Hang up not reachable")
	}
	h.Key(0, ui.KeyEnter) // within 600 ms of the focus: dropped
	if n := asked(h, "hangup"); n != 0 {
		t.Fatalf("a key within the guard hung up (%d)", n)
	}
	resize(h, 320, 480)
	tabTo(h, hangName(h))
	h.Key(0, ui.KeyEnter) // the new control has its own guard from ITS focus
	if n := asked(h, "hangup"); n != 0 {
		t.Fatalf("a key right after the resize hung up (%d)", n)
	}
	h.Elapse(700)
	h.Key(0, ui.KeyEnter)
	if n := asked(h, "hangup"); n != 1 {
		t.Fatalf("after the guard: %d", n)
	}
	resize(h, 320, 760)
	tabTo(h, hangName(h))
	h.Elapse(700)
	h.Key(0, ui.KeyEnter)
	if n := asked(h, "hangup"); n != 1 {
		t.Fatalf("back on the card: %d hang ups", n)
	}
}
