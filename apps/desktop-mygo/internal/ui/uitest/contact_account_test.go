package uitest

import (
	"fmt"
	"slices"
	"testing"

	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/ui/shell"
)

// Contacts uses the Dial selection without replacing the draft.
// Parity rows: UI-085, UI-179, UI-180.
func TestContactCallUsesTheDialAccount(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := NewMounted(t, Options{Lang: lang, W: 1040, H: 800})
			first, _ := h.Fake.AddAccount("Office", "alice", "office.example.org")
			second, selected := h.Fake.AddAccount("Home", "bob", "home.example.org")
			h.Fake.Register(first)
			h.Fake.Register(second)
			h.Fake.SetContacts(contacts.ContactDraft{Name: "Carl Dupont", Address: "710"})
			h.Dial.Prefill("123")
			h.Fake.SetDialAccount(domain.Some(selected))
			h.Win.Go(shell.DestContacts)
			h.Settle()
			h.Click(h.Fake.Localizer().Tr(i18n.ContactDialNamed, i18n.A("name", "Carl Dupont")))
			h.Lanes()
			if want := fmt.Sprintf("makeCall:%d:710", second); !slices.Contains(h.Fake.EngineCalls(), want) {
				t.Fatalf("selected account: engine calls %v; want %q", h.Fake.EngineCalls(), want)
			}
			if got := h.Dial.Text(); got != "123" {
				t.Fatalf("Dial draft changed to %q", got)
			}
		})
	}
}
