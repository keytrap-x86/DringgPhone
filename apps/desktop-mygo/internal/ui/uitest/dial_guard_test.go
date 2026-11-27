package uitest

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/ui/shell"
)

// sharedDialWindow loads Contacts before the test queues any call, then selects Home on the actual Dial controls.
func sharedDialWindow(t *testing.T, lang string) (*Harness, domain.AccountID, domain.UUID) {
	t.Helper()
	h := NewMounted(t, Options{Lang: lang, W: 1040, H: 800})
	first, _ := h.Fake.AddAccount("Office", "alice", "office.example.org")
	second, selected := h.Fake.AddAccount("Home", "bob", "home.example.org")
	h.Fake.Register(first)
	h.Fake.Register(second)
	h.Fake.SetContacts(contacts.ContactDraft{Name: "Carl Dupont", Address: "710"})
	h.Win.Go(shell.DestContacts)
	h.Settle()
	h.Win.Go(shell.DestDial)
	h.Settle()
	h.Click("Home")
	h.Dial.Prefill("602")
	h.Dial.FocusField()
	h.Step()
	return h, second, selected
}

func contactCallName(h *Harness) string {
	return h.Fake.Localizer().Tr(i18n.ContactDialNamed, i18n.A("name", "Carl Dupont"))
}

func makeCalls(h *Harness) []string {
	var out []string
	for _, c := range h.Fake.EngineCalls() {
		if len(c) >= len("makeCall:") && c[:len("makeCall:")] == "makeCall:" {
			out = append(out, c)
		}
	}
	return out
}

// DialView::call and call_destination have ONE in-flight flag. Changing destination while the CALL lane is queued must not
// place a second call. Contacts gets the localized callback refusal; Dial shows the same disabled reason. Neither path changes
// the selected account, and both can place another call after completion.
// Parity rows: UI-073, UI-085, UI-179.
func TestDialAndContactsShareThePlacementGuard(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, first := range []shell.DestID{shell.DestDial, shell.DestContacts} {
			t.Run(fmt.Sprintf("%s-first-%d", lang, first), func(t *testing.T) {
				h, account, selected := sharedDialWindow(t, lang)
				loc := h.Fake.Localizer()
				if first == shell.DestDial {
					h.Key(0, ui.KeyEnter)
					h.Key(0, ui.KeyEnter) // same view duplicate
					h.Win.Go(shell.DestContacts)
					h.Step()
					h.Click(contactCallName(h))
					h.Click(contactCallName(h)) // a refusal releases Contacts' local guard too
					if !h.Has(loc.T(i18n.CallCalling)) {
						t.Fatalf("no localized callback refusal: %v", h.TT.Texts())
					}
				} else {
					h.Win.Go(shell.DestContacts)
					h.Step()
					h.Click(contactCallName(h))
					h.Click(contactCallName(h)) // same view duplicate
					h.Win.Go(shell.DestDial)
					h.Step()
					h.Key(0, ui.KeyEnter)
					if b, ok := h.TT.AccessByRole(ui.RoleButton, loc.T(i18n.Call)); !ok || !b.Disabled || !h.Has(loc.T(i18n.CallCalling)) {
						t.Fatalf("Dial is not disabled by the shared request: %+v %v; %v", b, ok, h.TT.Texts())
					}
				}
				if len(h.Fake.Asked()) != 1 || len(makeCalls(h)) != 0 || !h.Win.DialCallPlacing() {
					t.Fatalf("queued requests %v; engine %v; placing %v", h.Fake.Asked(), makeCalls(h), h.Win.DialCallPlacing())
				}
				h.Lanes()
				if len(makeCalls(h)) != 1 || h.Win.DialCallPlacing() {
					t.Fatalf("completion did not release exactly one call: %v, placing %v", makeCalls(h), h.Win.DialCallPlacing())
				}
				if h.Fake.Snapshot().DialSelected != domain.Some(selected) {
					t.Fatal("the selected account changed")
				}
				if first == shell.DestDial {
					h.Click(contactCallName(h))
				} else {
					h.Win.Go(shell.DestDial)
					h.Step()
					h.Key(0, ui.KeyEnter)
				}
				h.Lanes()
				want := []string{fmt.Sprintf("makeCall:%d:602", account), fmt.Sprintf("makeCall:%d:710", account)}
				if got := makeCalls(h); len(got) != 2 || !slices.Contains(got, want[0]) || !slices.Contains(got, want[1]) {
					t.Fatalf("retry/account routing: calls %v, want %v", got, want)
				}
			})
		}
	}
}

// Failure releases the shared request and the destination's own state, so retry works from either screen.
// Parity rows: UI-073, UI-075, UI-085, UI-179.
func TestSharedPlacementGuardReleasesAfterFailure(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, dest := range []shell.DestID{shell.DestDial, shell.DestContacts} {
			t.Run(fmt.Sprintf("%s-%d", lang, dest), func(t *testing.T) {
				h, account, _ := sharedDialWindow(t, lang)
				h.Win.Go(dest)
				h.Step()
				place := func() {
					if dest == shell.DestDial {
						h.Key(0, ui.KeyEnter)
					} else {
						h.Click(contactCallName(h))
					}
				}
				h.Fake.Busy = true
				place()
				h.Lanes()
				if h.Win.DialCallPlacing() || len(makeCalls(h)) != 0 || h.Win.Current() != dest {
					t.Fatalf("failure left a stuck guard or moved away: placing %v, calls %v, current %v", h.Win.DialCallPlacing(), makeCalls(h), h.Win.Current())
				}
				h.Fake.Busy = false
				place()
				h.Lanes()
				number := "602"
				if dest == shell.DestContacts {
					number = "710"
				}
				if want := fmt.Sprintf("makeCall:%d:%s", account, number); !slices.Equal(makeCalls(h), []string{want}) || len(h.Fake.Asked()) != 2 {
					t.Fatalf("retry calls %v; requests %v", makeCalls(h), h.Fake.Asked())
				}
			})
		}
	}
}

// The guard is attached to the application-long shell, not a toolkit-window generation. A reopen cannot queue another call
// until the previous request finishes; its callback still releases the guard while the toolkit window is unbound.
// Parity rows: UI-085.
func TestSharedPlacementGuardSurvivesWindowRebind(t *testing.T) {
	for _, finishHidden := range []bool{false, true} {
		t.Run(fmt.Sprint("finish-hidden-", finishHidden), func(t *testing.T) {
			h, _, _ := sharedDialWindow(t, "en")
			h.Key(0, ui.KeyEnter)
			h.Win.Unbind()
			if finishHidden {
				h.Lanes()
				if h.Win.DialCallPlacing() {
					t.Fatal("a completion while hidden left the guard stuck")
				}
			}
			h.Win.Bind(h.Fake.Window())
			h.Win.Go(shell.DestContacts)
			h.Step()
			h.Click(contactCallName(h))
			if !finishHidden && len(h.Fake.Asked()) != 1 {
				t.Fatalf("reopen bypassed the pending request: %v", h.Fake.Asked())
			}
			h.Lanes()
			if h.Win.DialCallPlacing() {
				t.Fatal("the guard stayed set after completion")
			}
		})
	}
}
