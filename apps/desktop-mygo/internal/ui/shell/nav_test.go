package shell_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/tokens"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

func selectedTabs(h *uitest.Harness) (n int) {
	for _, a := range h.TT.AccessAll() {
		if a.Role == ui.RoleTab && a.Selected {
			n++
		}
	}
	return n
}

// While Settings is the current destination no nav item is chosen; on any other destination exactly one is; the arrows of the
// tab list move the destination.
func TestNavHasNoSelectionInSettings(t *testing.T) {
	for _, w := range []int{360, 700, 1040} {
		h, _ := newH(t, uitest.Options{Lang: "en", W: w, H: 700})
		if selectedTabs(h) != 1 {
			t.Fatalf("w=%d on Dial: %d chosen items", w, selectedTabs(h))
		}
		h.Win.Go(shell.DestSettings)
		h.Settle()
		if n := selectedTabs(h); n != 0 {
			t.Errorf("w=%d in Settings: %d chosen items", w, n)
		}
		h.Win.Go(shell.DestCalls)
		h.Settle()
		if n := selectedTabs(h); n != 1 {
			t.Errorf("w=%d on Calls: %d chosen items", w, n)
		}
	}
}

func TestNavArrowsMoveTheDestination(t *testing.T) {
	h, _ := newH(t, uitest.Options{Lang: "en", W: 1040, H: 700})
	// focus the chosen nav item (the first Tab stop in the bar is not necessarily it: walk until a tab has the focus)
	for i := 0; i < 30; i++ {
		focused := false
		for _, a := range h.TT.AccessAll() {
			if a.Role == ui.RoleTab && a.Focused {
				focused = true
			}
		}
		if focused {
			break
		}
		h.Key(0, ui.KeyTab)
	}
	h.Key(0, ui.KeyDown)
	h.Settle()
	if h.Win.Current() != shell.DestCalls {
		t.Errorf("Down from Dial: %v", h.Win.Current())
	}
}

func statusPanel(h *uitest.Harness) (ui.AccessInfo, bool) {
	return h.TT.AccessByRole(ui.RoleDialog, uistr.T(h.Fake.Localizer(), uistr.StatusTitle))
}

// From 360 wide the status panel is a popover anchored under the chip (non-modal: no backdrop, the chip stays reachable); Escape
// closes it and the focus goes back to the chip. Narrower, it is the modal dialog, centred.
func TestStatusPanelIsAPopoverFrom360(t *testing.T) {
	for _, w := range []int{360, 700, 1040} {
		h, _ := newH(t, uitest.Options{Lang: "en", W: w, H: 700})
		chipName := uistr.T(h.Fake.Localizer(), uistr.ChipOpenLabel)
		var chip ui.AccessInfo
		for _, a := range h.TT.AccessAll() {
			if a.Role == ui.RoleButton && strings.HasPrefix(a.Name, chipName) {
				chip = a
			}
		}
		if chip.Bounds.W == 0 {
			t.Fatalf("w=%d: no status chip", w)
		}
		h.Key(ui.Super|ui.Shift, ui.KeyS)
		h.Settle()
		p, ok := statusPanel(h)
		if !ok {
			t.Fatalf("w=%d: no status panel", w)
		}
		if p.Bounds.Y < chip.Bounds.Y+chip.Bounds.H-0.5 || p.Bounds.Y > chip.Bounds.Y+chip.Bounds.H+20 {
			t.Errorf("w=%d: panel %+v is not hanging under the chip %+v", w, p.Bounds, chip.Bounds)
		}
		if p.Bounds.W > tokens.PopoverWidth+0.5 || p.Bounds.X < 0 || p.Bounds.X+p.Bounds.W > float32(w) {
			t.Errorf("w=%d: panel %+v", w, p.Bounds)
		}
		if !h.TT.Focused(uistr.T(h.Fake.Localizer(), uistr.StatusTitle)) {
			t.Errorf("w=%d: the focus did not move into the panel", w)
		}
		h.Key(0, ui.KeyEscape)
		h.Settle()
		if _, ok := statusPanel(h); ok {
			t.Errorf("w=%d: Escape left the panel open", w)
		}
		focused := ""
		for _, a := range h.TT.AccessAll() {
			if a.Focused {
				focused = a.Name
			}
		}
		if !strings.HasPrefix(focused, chipName) {
			t.Errorf("w=%d: the focus is on %q after Escape, want the status chip", w, focused)
		}
	}
	// 320: the modal dialog, not hanging under the chip
	h, _ := newH(t, uitest.Options{Lang: "en", W: 320, H: 600})
	h.Key(ui.Super|ui.Shift, ui.KeyS)
	h.Settle()
	p, ok := statusPanel(h)
	if !ok {
		t.Fatal("w=320: no status dialog")
	}
	if p.Bounds.Y < 60 {
		t.Errorf("w=320: the dialog %+v hangs under the title bar like a popover", p.Bounds)
	}
}

// The status popover in both themes at 360 and 1040, with an account that failed to register (the notice and Try again): drawn,
// audited for names, and written as a PNG when DRINGGPHONE_SNAPSHOTS is set.
func TestStatusPopoverSnapshots(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, w := range []int{360, 1040} {
			h := uitest.New(t, uitest.Options{Lang: "en", W: w, H: 700, Dark: dark})
			a, _ := h.Fake.AddAccount("Office", "alice", "sip.example.org")
			h.Fake.RegistrationFailed(a, 403, "Forbidden")
			h.Settle()
			h.Key(ui.Super|ui.Shift, ui.KeyS)
			h.Settle()
			if _, ok := statusPanel(h); !ok {
				t.Fatalf("dark=%v w=%d: no panel", dark, w)
			}
			name := "status-popover-light-"
			if dark {
				name = "status-popover-dark-"
			}
			kittest.Snapshot(t, h.TT, name+strconv.Itoa(w))
			kittest.AssertAllNamed(t, h.TT)
		}
	}
}
