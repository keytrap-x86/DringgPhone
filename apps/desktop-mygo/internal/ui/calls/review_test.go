package calls_test

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// Decline is on the left (first), Answer on the right, in the rows as on the incoming card.
func TestDeclineComesBeforeAnswerInRows(t *testing.T) {
	for _, w := range []int{480, 1040} {
		h, a := newH(t, "en", w)
		h.Fake.Connect(19, a, uitest.Alice, domain.DirectionOutgoing)
		h.Fake.Incoming(21, a, uitest.Bob)
		h.Fake.Incoming(22, a, uitest.Carl)
		h.Settle()
		h.Win.Go(shell.DestCalls)
		h.Settle()
		loc := h.Fake.Localizer()
		for _, who := range []string{"Bob Durand", "Carl Dupont"} {
			answer, decline := names(loc, who)
			var ax, dx float32 = -1, -1
			for _, x := range h.TT.AccessAll() {
				if x.Role == ui.RoleButton && x.Bounds.W > 0 {
					switch x.Name {
					case answer:
						ax = x.Bounds.X
					case decline:
						dx = x.Bounds.X
					}
				}
			}
			if ax < 0 || dx < 0 {
				continue // a ringing call that is the banner's has its buttons on the banner (tested with the banner)
			}
			if dx >= ax {
				t.Errorf("%d %s: Decline at %.0f is not left of Answer at %.0f", w, who, dx, ax)
			}
		}
	}
}

// The compact surface's pinned Hang up keeps the guard of the kit's call controls: a key within 600 ms of the focus is ignored, a
// key after it hangs up once; a pointer press is never guarded.
// Parity rows: UI-105.
func TestPinnedHangUpIsGuarded(t *testing.T) {
	h := uitest.New(t, uitest.Options{W: 320, H: 480})
	st := uitest.States[5] // one-active
	st.Apply(h)
	hang := h.Fake.Localizer().Tr(i18n.HangUpCallWith, i18n.A("name", "Alice Martin"))
	if !tabTo(h, hang) {
		t.Fatal("Hang up is not reachable by Tab")
	}
	h.Key(0, ui.KeyEnter) // within the guard time
	if got := asked(h, "hangup"); got != 0 {
		t.Fatalf("a key right after the focus hung up (%d)", got)
	}
	h.Elapse(700)
	h.Key(0, ui.KeyEnter)
	if got := asked(h, "hangup"); got != 1 {
		t.Fatalf("a key after the guard hung up %d times", got)
	}
	h.Key(0, ui.KeyEnter) // the latch: once per call
	if got := asked(h, "hangup"); got != 1 {
		t.Fatalf("a second key hung up again (%d)", got)
	}
}

func tabTo(h *uitest.Harness, name string) bool {
	for i := 0; i < 40; i++ {
		if h.TT.Focused(name) {
			return true
		}
		h.Key(0, ui.KeyTab)
	}
	return h.TT.Focused(name)
}

// The compact surface (a short window) keeps every action of the card, and holds the call without leaving the card.
func TestCompactSurfaceKeepsTheActions(t *testing.T) {
	h := uitest.New(t, uitest.Options{W: 320, H: 480})
	uitest.States[5].Apply(h)
	loc := h.Fake.Localizer()
	for _, name := range []string{loc.Tr(i18n.HoldCallWith, i18n.A("name", "Alice Martin")), uistr.T(loc, uistr.DTMFHeading, i18n.A("name", "Alice Martin")),
		loc.Tr(i18n.TransferCallWith, i18n.A("name", "Alice Martin")), loc.T(i18n.Mute)} {
		if _, ok := h.TT.AccessByRole(ui.RoleButton, name); !ok {
			if _, ok := h.TT.AccessByRole(ui.RoleToggleButton, name); !ok {
				t.Errorf("no action %q: %v", name, h.TT.Texts())
			}
		}
	}
	h.Click(loc.Tr(i18n.HoldCallWith, i18n.A("name", "Alice Martin")))
	if !slices.Contains(h.Fake.Asked(), "hold 20") {
		t.Fatalf("asked %v", h.Fake.Asked())
	}
}
