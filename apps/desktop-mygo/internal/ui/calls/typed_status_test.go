package calls_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

func tonesAsked(h *uitest.Harness) (out []string) {
	for _, c := range h.Fake.Asked() {
		if strings.HasPrefix(c, "dtmf") {
			out = append(out, c)
		}
	}
	return out
}

// With the in-call keypad open, "*" and "#" typed on the keyboard (a text event, no Key) go as tones like a digit; "+" is no tone and
// does nothing; and neither reaches the dial field.
// Parity rows: UI-110, UI-245.
func TestTypedSymbolsWithTheKeypadOpen(t *testing.T) {
	h, a := newH(t, "en", 1040)
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	loc := h.Fake.Localizer()
	h.Click(uistr.T(loc, uistr.DTMFHeading, i18n.A("name", "Alice Martin")))
	h.Click("5") // a pad key holds the focus: a text event needs a focused element to be observed (see observeText)
	h.TT.Type("*")
	h.Step()
	h.TT.Type("#")
	h.Step()
	h.TT.Type("+")
	h.Step()
	h.Key(0, ui.Key7)
	if got := tonesAsked(h); !slices.Equal(got, []string{"dtmf 20 5", "dtmf 20 *", "dtmf 20 #", "dtmf 20 7"}) {
		t.Fatalf("tones %v", got)
	}
	if h.Dial.Text() != "" {
		t.Errorf("a typed symbol reached the dial field: %q", h.Dial.Text())
	}
}

// The status popover is non-modal: with the transfer panel open on Calls, the first Escape closes ONLY the popover (the focus is in
// it) and the transfer panel stays; the second closes the panel.
func TestEscapeClosesOnlyTheStatusPopoverFirst(t *testing.T) {
	h, a := newH(t, "en", 1040)
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	loc := h.Fake.Localizer()
	open := loc.T(i18n.TransferDestination)
	h.Click(loc.Tr(i18n.TransferCallWith, i18n.A("name", "Alice Martin")))
	if !h.Has(open) {
		t.Fatal("no transfer panel")
	}
	h.Key(ui.Super|ui.Shift, ui.KeyS)
	h.Settle()
	status := uistr.T(loc, uistr.StatusTitle)
	if _, ok := h.TT.AccessByRole(ui.RoleDialog, status); !ok {
		t.Fatal("no status popover")
	}
	h.Key(0, ui.KeyEscape)
	h.Settle()
	if _, ok := h.TT.AccessByRole(ui.RoleDialog, status); ok {
		t.Error("Escape left the popover open")
	}
	if !h.Has(open) {
		t.Fatal("the first Escape also closed the transfer panel")
	}
	h.Key(0, ui.KeyEscape)
	if h.Has(open) {
		t.Error("the second Escape did not close the transfer panel")
	}
}
