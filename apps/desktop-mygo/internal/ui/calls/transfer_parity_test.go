package calls_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// activeCall is a window on the Calls destination with Alice connected (id 20).
func activeCall(t *testing.T, lang string, w, hgt int) (*uitest.Harness, domain.AccountID) {
	t.Helper()
	h := uitest.New(t, uitest.Options{Lang: lang, W: w, H: hgt})
	a := uitest.Office(h)
	h.Settle()
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	return h, a
}

// A transfer panel keeps its source when another call becomes active. That new call must keep its compact row and controls, also
// after the source ends while the panel remains open.
// Parity rows: UI-150.
func TestCompactTransferKeepsTheOtherCallsReachable(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h, account := activeCall(t, lang, 360, 640)
			loc := h.Fake.Localizer()
			h.Click(transferName(h))
			h.Fake.Media(20, domain.MediaLocalHold)
			h.Fake.Connect(21, account, uitest.Bob, domain.DirectionOutgoing)
			h.Settle()
			assertOtherRow := func() {
				t.Helper()
				if !h.Has(loc.T(i18n.TransferDestination)) {
					t.Fatalf("the source panel disappeared: %v", h.TT.Texts())
				}
				for _, a := range h.TT.AccessAll() {
					if a.Role == ui.RoleButton && strings.Contains(a.Name, "Bob Durand") && !strings.Contains(a.Name, loc.T(i18n.HangUp)) {
						return
					}
				}
				t.Fatalf("Bob lost the compact row while Alice's panel is open: %v", h.TT.Texts())
			}
			assertOtherRow()
			h.Fake.End(20, account, uitest.Alice, domain.DirectionOutgoing, 0, "")
			h.Settle()
			assertOtherRow()
		})
	}
}

func transferName(h *uitest.Harness) string {
	return h.Fake.Localizer().Tr(i18n.TransferCallWith, i18n.A("name", "Alice Martin"))
}

// controlText is the disabled-reason or any text shown: true when some element of the tree has exactly this text.
func shows(h *uitest.Harness, text string) bool {
	for _, a := range h.TT.AccessAll() {
		if a.Name == text || a.Value == text {
			return true
		}
	}
	return h.Has(text)
}

// A call that ends under an open transfer panel keeps the panel: Transfer is disabled with "The call is no longer active." and Cancel
// still closes it (Rust: the sheet outlives its call). Typed text is kept, nothing is sent.
// Parity rows: UI-150.
func TestTransferPanelSurvivesTheEndOfItsCall(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, sz := range [][2]int{{360, 640}, {1040, 800}} {
			t.Run(fmt.Sprintf("%s-%d", lang, sz[0]), func(t *testing.T) {
				h, a := activeCall(t, lang, sz[0], sz[1])
				loc := h.Fake.Localizer()
				h.Click(transferName(h))
				h.Click(loc.T(i18n.TransferDestination))
				h.Type("602")
				if a, ok := h.TT.AccessByRole(ui.RoleButton, loc.T(i18n.Transfer)); !ok || a.Disabled {
					t.Fatalf("Transfer is not enabled with a destination: %+v %v", a, ok)
				}
				h.Fake.End(20, a, uitest.Alice, domain.DirectionOutgoing, 0, "")
				h.Settle()
				if !h.Has(loc.T(i18n.TransferDestination)) {
					t.Fatalf("the panel went away with its call: %v", h.TT.Texts())
				}
				if x, ok := h.TT.AccessByRole(ui.RoleButton, loc.T(i18n.Transfer)); !ok || !x.Disabled {
					t.Fatalf("Transfer is not disabled after the call ended: %+v %v", x, ok)
				}
				if !h.Has(loc.T(i18n.CallNoLongerActive)) {
					t.Fatalf("no reason %q: %v", loc.T(i18n.CallNoLongerActive), h.TT.Texts())
				}
				// Enter in the field sends nothing either
				h.Click(loc.T(i18n.TransferDestination))
				h.Key(0, ui.KeyEnter)
				h.Lanes()
				if n := asked(h, "transfer"); n != 0 {
					t.Fatalf("a transfer was sent for an ended call: %v", h.Fake.Asked())
				}
				kittest.AssertAllNamed(t, h.TT)
				h.Click(loc.T(i18n.Cancel))
				if h.Has(loc.T(i18n.TransferDestination)) {
					t.Fatal("Cancel did not close the panel")
				}
			})
		}
	}
}

// The transfer panel takes the focus into its destination field when it opens, and only one panel is open at a time (a second Transfer
// on another call is ignored while it is).
// Cancel/Escape/success opener restoration is covered by transfer_focus_test.go.
// Parity rows: UI-136.
func TestTransferPanelOpensOnTheDestinationAndIsAlone(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h, a := activeCall(t, lang, 1040, 800)
			loc := h.Fake.Localizer()
			h.Fake.Connect(21, a, uitest.Bob, domain.DirectionOutgoing)
			h.Fake.Media(20, domain.MediaLocalHold)
			h.Settle()
			h.Click(loc.Tr(i18n.TransferCallWith, i18n.A("name", "Bob Durand")))
			dest := loc.T(i18n.TransferDestination)
			if !h.TT.Focused(dest) {
				t.Fatalf("the focus is not in the destination field; search %v", h.TT.Focused(loc.T(i18n.ContactsSearch)))
			}
			if h.TT.Focused(loc.T(i18n.ContactsSearch)) {
				t.Fatal("the contact search has the focus too")
			}
			// a Transfer of the held call asked while the panel is open (its row's, the shortcut's) changes nothing
			h.Calls.OpenTransfer(20)
			h.Step()
			title := loc.Tr(i18n.TransferCallWith, i18n.A("name", "Bob Durand"))
			n := 0
			for _, x := range h.TT.AccessAll() {
				if x.Name == dest && x.Bounds.W > 0 {
					n++
				}
			}
			if n != 1 || !h.Has(title) {
				t.Fatalf("%d destination fields; texts %v", n, h.TT.Texts())
			}
		})
	}
}

// A consultation that starts while a blind panel is open disables both modes. Enter in the destination must not submit a blind
// transfer, even though that panel's destination is valid. Cancel still reveals the consultation controls.
// Parity rows: UI-146.
func TestOpenTransferPanelRefusesWhileAConsultationExists(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h, _ := activeCall(t, lang, 1040, 800)
			loc := h.Fake.Localizer()
			h.Click(transferName(h))
			h.Type("602")
			h.Win.SupervisedBegin(20, "710", func(err error) {
				if err != nil {
					t.Errorf("start consultation: %v", err)
				}
			})
			h.Lanes()
			h.Settle()
			if !h.Has(loc.T(i18n.FinishConsultationFirst)) || !h.Has(loc.T(i18n.TransferDestination)) {
				t.Fatalf("the panel did not stay with its disabled reason: %v", h.TT.Texts())
			}
			if a, ok := h.TT.AccessByRole(ui.RoleButton, loc.T(i18n.Transfer)); !ok || !a.Disabled {
				t.Fatalf("blind transfer is not disabled: %+v %v", a, ok)
			}
			h.Key(0, ui.KeyEnter)
			h.Lanes()
			if n := asked(h, "transfer"); n != 0 {
				t.Fatalf("a blind transfer escaped the guard: %v", h.Fake.Asked())
			}
			want := loc.Tr(i18n.ErrorLine, i18n.A("title", loc.T(i18n.TransferCall)), i18n.A("detail", loc.T(i18n.FinishConsultationFirst)))
			if !shows(h, want) {
				t.Fatalf("no refusal %q: %v", want, h.TT.Texts())
			}
			dest, ok := h.TT.AccessByRole(ui.RoleTextField, loc.T(i18n.TransferDestination))
			if !ok || !dest.Invalid || !slices.Contains(dest.ErrorMessage, want) {
				t.Fatalf("transfer destination ok=%v invalid=%v ErrorMessage=%v, want %q", ok, dest.Invalid, dest.ErrorMessage, want)
			}
			h.Click(loc.T(i18n.SupervisedTransfer))
			if a, ok := h.TT.AccessByRole(ui.RoleButton, loc.T(i18n.CallToConsult)); !ok || !a.Disabled {
				t.Fatalf("another consultation is not disabled: %+v %v", a, ok)
			}
			h.Click(loc.T(i18n.Cancel))
			if h.Has(loc.T(i18n.TransferDestination)) || !h.Has(loc.T(i18n.CompleteTransfer)) {
				t.Fatalf("Cancel did not reveal the consultation: %v", h.TT.Texts())
			}
		})
	}
}
