package settings_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/uitest"
)

// The account form's "Call pickup code" field: the saved value is shown with its one line of help, an invalid code keeps Save
// disabled with its message, a valid change is saved through SetPickupCode after the account, and an empty one clears it.
func TestPickupCodeField(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			id := domain.UUID{0xB0, 8}
			st := domain.NewStoredAccount(id, "alice", "sip.example.org")
			if err := h.Fake.Rig.Store.SaveAccount(st, domain.Some(domain.NewSecret("pw"))); err != nil {
				t.Fatal(err)
			}
			h.Fake.SetPickupCode(id, "**", nil)
			h.Lanes()
			h.Fake.Publish()
			h.Settle()
			h.openOn(present.NavigationRequest{Kind: present.NavEditAccount, Profile: id})
			label := l.P(i18n.PickupSettingsLabel)
			if h.value(label) != "**" {
				t.Fatalf("saved value: %q", h.value(label))
			}
			if !strings.Contains(h.screen(), l.P(i18n.PickupSettingsHelp)) {
				t.Fatal("the help line is missing")
			}
			h.focus(label)
			h.Key(h.Win.Mod(), ui.KeyA)
			h.Type("*8x")
			h.Settle()
			if !strings.Contains(h.screen(), l.P(i18n.PickupSettingsInvalid)) {
				t.Fatalf("the problem is not shown: %s", h.screen())
			}
			if a, ok := h.TT.AccessByRole(ui.RoleButton, l.T(i18n.Save)); !ok || !a.Disabled {
				t.Fatal("Save must be disabled while the code is invalid")
			}
			h.Key(h.Win.Mod(), ui.KeyA)
			h.Type("*8#")
			h.Click(l.T(i18n.Save))
			h.Lanes()
			h.Settle()
			if got := h.Fake.PickupCode(id); got != "*8#" {
				t.Fatalf("saved: %q", got)
			}
			// emptied: the feature is off for the account again
			h.openOn(present.NavigationRequest{Kind: present.NavEditAccount, Profile: id})
			h.focus(label)
			h.Key(h.Win.Mod(), ui.KeyA)
			h.Key(0, ui.KeyBackspace)
			h.Click(l.T(i18n.Save))
			h.Lanes()
			h.Settle()
			if got := h.Fake.PickupCode(id); got != "" {
				t.Fatalf("cleared: %q", got)
			}
		})
	}
}

func TestPickupProblemText(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		l := i18n.NewLocalizer(i18n.LanguageFor(lang))
		if settings.PickupProblemText(l, domain.PickupInvalid) == "" {
			t.Errorf("%s: no text for an invalid code", lang)
		}
		if settings.PickupProblemText(l, domain.PickupOK) != "" || settings.PickupProblemText(l, domain.PickupNotConfigured) != "" {
			t.Errorf("%s: no problem, no text", lang)
		}
	}
}

// TestPickupSettingsSnapshots draws the account form with the pickup field, light and dark, in both languages, narrow and wide (PNG
// files when DRINGGPHONE_SNAPSHOTS is set), and checks that the field is inside the frame.
func TestPickupSettingsSnapshots(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, lang := range []string{"en", "fr"} {
			for _, w := range []int{360, 1040} {
				th := "light"
				if dark {
					th = "dark"
				}
				name := fmt.Sprintf("pickup-settings-%s-%s-%d", th, lang, w)
				t.Run(name, func(t *testing.T) {
					h := newHarness(t, uitest.Options{Lang: lang, W: w, H: 1500, Dark: dark})
					id := h.office()
					h.Fake.SetPickupCode(id, "**", nil)
					h.Lanes()
					h.Fake.Publish()
					h.Settle()
					h.openOn(present.NavigationRequest{Kind: present.NavEditAccount, Profile: id})
					if h.value(loc(h).P(i18n.PickupSettingsLabel)) != "**" {
						t.Fatal("the saved code is not shown")
					}
					kittest.Snapshot(t, h.TT, name)
				})
			}
		}
	}
}

// The switch "dial the code alone" of the account form: off by default, saved with the account through SetPickupAlone (with or
// without a change of the code), shown again as saved, and turned off the same way.
func TestPickupCodeAloneSwitch(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, uitest.Options{Lang: lang, W: 1040, H: 1500}) // tall: the switch is at the end of the form
			l := loc(h)
			id := domain.UUID{0xB0, 9}
			st := domain.NewStoredAccount(id, "alice", "sip.example.org")
			if err := h.Fake.Rig.Store.SaveAccount(st, domain.Some(domain.NewSecret("pw"))); err != nil {
				t.Fatal(err)
			}
			h.Fake.SetPickupCode(id, "*8", nil)
			h.Lanes()
			h.Fake.Publish()
			h.Settle()
			edit := present.NavigationRequest{Kind: present.NavEditAccount, Profile: id}
			h.openOn(edit)
			label := l.P(i18n.PickupSettingsAlone)
			sw, ok := h.control(label)
			if !ok || sw.Checked {
				t.Fatalf("no switch, or on by default (%+v): %s", sw, h.screen())
			}
			if !strings.Contains(h.screen(), l.P(i18n.PickupSettingsAloneHelp)) {
				t.Fatal("the help line is missing")
			}
			h.press(label)
			h.Settle()
			if sw, _ := h.control(label); !sw.Checked {
				t.Fatalf("the press did not turn the switch on: %+v", sw)
			}
			h.Click(l.T(i18n.Save))
			h.Lanes()
			h.Settle()
			if !h.Fake.PickupAlone(id) || h.Fake.PickupCode(id) != "*8" {
				t.Fatalf("saved: alone %v, code %q", h.Fake.PickupAlone(id), h.Fake.PickupCode(id))
			}
			if !h.Fake.Snapshot().PickupAlone[id] {
				t.Fatal("the snapshot does not carry the choice")
			}
			h.openOn(edit)
			if sw, _ := h.control(label); !sw.Checked {
				t.Fatal("the saved choice is not shown")
			}
			h.press(label)
			h.Click(l.T(i18n.Save))
			h.Lanes()
			h.Settle()
			if h.Fake.PickupAlone(id) {
				t.Fatal("not turned off")
			}
		})
	}
}
