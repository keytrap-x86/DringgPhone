package dial_test

import (
	"github.com/egoist/mygo/ui"
	"strings"

	"testing"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/ui/uitest"
)

// B5: the Dial view tells the core which account it selects, at once for the effective (first) account and again at every change;
// the core publishes it (Snapshot.DialSelected).
// Parity rows: UI-065.
func TestTheDialAccountIsToldToTheCore(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := uitest.New(t, uitest.Options{Lang: lang, W: 480, H: 800})
			// with no account the view has no selection (told once, as None)
			for _, c := range h.Fake.DialAccountCalls() {
				if c.IsSome() {
					t.Fatalf("told an account with none: %v", h.Fake.DialAccountCalls())
				}
			}
			a, ida := h.Fake.AddAccount("Office", "alice", "sip.example.org")
			h.Fake.Register(a)
			b, idb := h.Fake.AddAccount("Home", "bob", "sip.home.example")
			h.Fake.Register(b)
			h.Settle()
			calls := h.Fake.DialAccountCalls()
			if len(calls) == 0 || calls[len(calls)-1] != domain.Some(ida) {
				t.Fatalf("the initial effective account was not told: %v (want %v)", calls, ida)
			}
			if got := h.Fake.Snapshot().DialEffective; got != domain.Some(ida) {
				t.Fatalf("DialEffective %v", got)
			}
			n := len(calls)
			h.Settle()
			h.Settle()
			if len(h.Fake.DialAccountCalls()) != n {
				t.Fatalf("told again and again: %v", h.Fake.DialAccountCalls())
			}
			h.Click("Home")
			calls = h.Fake.DialAccountCalls()
			if calls[len(calls)-1] != domain.Some(idb) {
				t.Fatalf("the change was not told: %v (want %v)", calls, idb)
			}
			if got := h.Fake.Snapshot().DialSelected; got != domain.Some(idb) {
				t.Fatalf("DialSelected %v", got)
			}
			h.Click("Office")
			calls = h.Fake.DialAccountCalls()
			if calls[len(calls)-1] != domain.Some(ida) {
				t.Fatalf("the change back was not told: %v", calls)
			}
		})
	}
}

// The empty state's "Add account" asks for the EMPTY form through the core's mailbox.
// Parity rows: UI-063.
func TestAddAccountRequestIsTheCoresEmptyForm(t *testing.T) {
	h := uitest.New(t, uitest.Options{Lang: "en", W: 480, H: 800})
	h.Click(h.Fake.Localizer().T(i18n.AddAccountEllipsis))
	r, ok := h.Fake.TakeNavigation()
	if !ok || r.Kind != app.NavAddAccount {
		t.Fatalf("the request is %+v (ok %v)", r, ok)
	}
}

// R3: a pane too short for the keypad hides it behind a button instead of clipping it; the button reveals it. The button is the toggle
// the Call footer carries (never in the scrolling body, where it could end up half under the footer).
func TestAShortPaneHidesTheKeypadBehindAButton(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := uitest.New(t, uitest.Options{Lang: lang, W: 320, H: 400})
			uitest.Office(h)
			h.Settle()
			l := h.Fake.Localizer()
			if _, ok := h.TT.AccessByRole(ui.RoleToggleButton, l.T(i18n.DialPad)); !ok {
				t.Fatalf("no reveal button: %v", h.TT.Texts())
			}
			if hasKey5(h) {
				t.Fatal("the keys are drawn in a pane too short for them")
			}
			h.Click(l.T(i18n.DialPad))
			if !hasKey5(h) {
				t.Fatalf("the button did not reveal the keypad: %v", h.TT.Texts())
			}
		})
	}
}

func hasKey5(h *uitest.Harness) bool {
	for _, a := range h.TT.AccessAll() {
		if strings.HasPrefix(a.Name, "5, ") && a.Bounds.W > 0 {
			return true
		}
	}
	return false
}
