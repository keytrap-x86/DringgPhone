package settings_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/ui/settings"
)

// The account form's "Move calls between devices" group: the saved values are shown, a problem keeps Save disabled with its
// typed message, and a valid change is saved through SetParkSettings after the account.
func TestMoveSettingsGroup(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			id := domain.UUID{0xB0, 7}
			st := domain.NewStoredAccount(id, "alice", "sip.example.org")
			if err := h.Fake.Rig.Store.SaveAccount(st, domain.Some(domain.NewSecret("pw"))); err != nil {
				t.Fatal(err)
			}
			h.Fake.SetParkSettings(id, domain.ParkSettings{Template: "8{slot}", Slots: "701-720"}, nil)
			h.Lanes()
			h.Fake.Publish()
			h.Settle()
			h.openOn(present.NavigationRequest{Kind: present.NavEditAccount, Profile: id})
			code, slots := l.H(i18n.MoveSettingsCode), l.H(i18n.MoveSettingsSlots)
			if h.value(code) != "8{slot}" || h.value(slots) != "701-720" {
				t.Fatalf("saved values: %q %q", h.value(code), h.value(slots))
			}
			if !strings.Contains(h.screen(), l.H(i18n.MoveSettingsHelp)) {
				t.Fatal("the help line is missing")
			}
			h.focus(slots)
			h.Key(h.Win.Mod(), ui.KeyA)
			h.Type("720-701")
			h.Settle()
			if !strings.Contains(h.screen(), l.H(i18n.MoveSettingsSlotsInvalid)) {
				t.Fatalf("the problem is not shown: %s", h.screen())
			}
			if a, ok := h.TT.AccessByRole(ui.RoleButton, l.T(i18n.Save)); !ok || !a.Disabled {
				t.Fatal("Save must be disabled while the parking settings are invalid")
			}
			h.Key(h.Win.Mod(), ui.KeyA)
			h.Type("801-810")
			h.Click(l.T(i18n.Save))
			h.Lanes()
			h.Settle()
			if got := h.Fake.ParkSettings(id); got != (domain.ParkSettings{Template: "8{slot}", Slots: "801-810"}) {
				t.Fatalf("saved: %+v", got)
			}
		})
	}
}

func TestParkProblemTexts(t *testing.T) {
	l := i18n.NewLocalizer(i18n.LanguageFor("fr"))
	seen := map[string]bool{}
	for _, p := range []domain.ParkProblem{domain.ParkTemplateMissing, domain.ParkSlotsMissing, domain.ParkTemplateInvalid, domain.ParkSlotsInvalid} {
		s := settings.ParkProblemText(l, p)
		if s == "" || seen[s] {
			t.Errorf("%v: %q", p, s)
		}
		seen[s] = true
	}
	if settings.ParkProblemText(l, domain.ParkOK) != "" || settings.ParkProblemText(l, domain.ParkNotConfigured) != "" {
		t.Error("no problem, no text")
	}
	if !strings.Contains(settings.ParkProblemText(l, domain.ParkTemplateInvalid), "{slot}") {
		t.Error("the code's problem names the {slot} marker")
	}
}

// A handoff offered to this device closes the delete question as a ringing call does (its card must never sit under it), and
// Delete cannot open the question while it rings.
func TestRingingHandoffClosesTheDeleteQuestion(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	h.office()
	h.onAccounts()
	question := l.Tr(i18n.DeleteNamedQuestion, i18n.A("name", "Office"))
	h.pressButton(l.Tr(i18n.DeleteNamed, i18n.A("name", "Office")))
	h.Elapse(300)
	if !h.Has(question) {
		t.Fatalf("no question: %s", h.screen())
	}
	ringing := intents.HandoffSnapshot{Incoming: []intents.IncomingHandoff{{ID: "hof_66666666666666666666666666666666", Phase: intents.TargetIncoming,
		From: domain.HandoffDevice{Name: "Pixel 8"}, CallerName: "Zoé Leroy"}}}
	h.Fake.SetHandoff(ringing, intents.HandoffInputs{})
	h.Settle()
	if h.Has(question) {
		t.Fatal("the question stays over a ringing handoff")
	}
	if got := h.asked(); strings.Contains(strings.Join(got, ","), "delete") {
		t.Fatalf("the safe answer is to keep the account: %v", got)
	}
}
