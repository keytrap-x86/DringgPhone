package calls_test

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// The destination of the transfer panel takes the dial rules (a pasted "(60) 2" is 602) and Enter in it submits the transfer
// (UI-141, UI-142).
// Parity rows: UI-151, UI-244.
func TestTransferDestinationPasteRuleAndEnter(t *testing.T) {
	h, a := newH(t, "en", 1040)
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Settle()
	loc := h.Fake.Localizer()
	h.Click(loc.T(i18n.TabCalls))
	h.Click(loc.Tr(i18n.TransferCallWith, i18n.A("name", "Alice Martin")))
	h.Click(loc.T(i18n.TransferDestination))
	h.TT.SetClipboard("(60) 2")
	h.TT.Command("paste")
	h.Step()
	h.Key(0, ui.KeyEnter)
	if got := h.Fake.Asked(); !slices.Equal(got, []string{"transfer 20 602"}) {
		t.Fatalf("asked %v, want one transfer to 602", got)
	}
}

// Cancel closes the transfer panel without sending anything (UI-148).
func TestTransferPanelCancelSendsNothing(t *testing.T) {
	h, a := newH(t, "en", 1040)
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Settle()
	loc := h.Fake.Localizer()
	h.Click(loc.T(i18n.TabCalls))
	open := loc.T(i18n.TransferDestination)
	h.Click(loc.Tr(i18n.TransferCallWith, i18n.A("name", "Alice Martin")))
	if !h.Has(open) {
		t.Fatal("no panel")
	}
	h.Click(loc.T(i18n.Cancel))
	if h.Has(open) || len(h.Fake.Asked()) != 0 {
		t.Fatalf("Cancel: panel open %v, asked %v", h.Has(open), h.Fake.Asked())
	}
}

// Opening Calls acknowledges the missed calls (UI-092).
func TestShowingCallsClearsTheMissedCalls(t *testing.T) {
	h, a := newH(t, "en", 1040)
	h.Fake.Incoming(20, a, uitest.Bob)
	h.Fake.End(20, a, uitest.Bob, domain.DirectionIncoming, 487, "Request Terminated")
	h.Settle()
	if n := len(h.Win.Snapshot().State.MissedCalls); n != 1 {
		t.Fatalf("missed calls %d, want 1", n)
	}
	h.Win.Go(shell.DestCalls)
	h.Settle()
	if n := len(h.Win.Snapshot().State.MissedCalls); n != 0 {
		t.Fatalf("the missed calls were not acknowledged: %d", n)
	}
}

// A failed call stays as a card until its Dismiss is pressed, then it is gone (UI-106).
func TestDismissRemovesAnEndedCard(t *testing.T) {
	h, a := newH(t, "en", 1040)
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Win.Go(shell.DestCalls)
	h.Fake.End(20, a, uitest.Alice, domain.DirectionOutgoing, 403, "Forbidden")
	h.Settle()
	if n := len(h.Fake.Rig.Store.State().CallList()); n != 1 {
		t.Fatalf("%d calls, want the failed one", n)
	}
	h.Click(h.Fake.Localizer().T(i18n.Dismiss))
	h.Settle()
	if n := len(h.Fake.Rig.Store.State().CallList()); n != 0 {
		t.Fatalf("%d calls after Dismiss, want none", n)
	}
}
