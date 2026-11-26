package settings_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/shell"
)

// The compact layout is a stack: the pane, the list of panes behind it, the account form on top of the Accounts pane.
func TestCompactPushNavigation(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 360))
			l := loc(h)
			h.office()
			h.open()
			general := present.SettingsPaneGeneral.Title(l)
			if !h.Has(l.T(i18n.Appearance)) {
				t.Fatalf("the remembered pane is not shown: %s", h.screen())
			}
			if _, ok := h.control(settings.BackLabel(l)); !ok {
				t.Fatal("no Back button")
			}
			h.Click(settings.BackLabel(l)) // Back to the list of panes
			if h.Has(l.T(i18n.Appearance)) || !h.Has(present.SettingsPaneAudio.Title(l)) {
				t.Fatalf("not the list of panes: %s", h.screen())
			}
			h.Click(present.SettingsPaneAccounts.Title(l))
			if !h.Has("alice@sip.example.org") {
				t.Fatalf("not the Accounts pane: %s", h.screen())
			}
			if len(h.Core.Panes) == 0 || h.Core.Panes[len(h.Core.Panes)-1] != present.SettingsPaneAccounts {
				t.Fatalf("the choice is not remembered: %v", h.Core.Panes)
			}
			h.Click(l.Tr(i18n.EditNamed, i18n.A("name", "Office")))
			if !h.Has(l.T(i18n.EditAccount)) {
				t.Fatalf("no form: %s", h.screen())
			}
			// Cancel on an untouched form, then Back to the panes
			h.Click(l.T(i18n.Cancel))
			if _, ok := h.control(l.T(i18n.Save)); ok {
				t.Fatal("the form is still open")
			}
			h.Click(settings.BackLabel(l))
			if !h.Has(general) {
				t.Fatalf("not back on the panes: %s", h.screen())
			}
			// the window grows: the pane stays, beside the list
			h.TT.SetSize(1040, 900)
			h.Settle()
			if !h.Has(l.T(i18n.AddAccountEllipsis)) {
				t.Fatalf("the selected pane is not shown beside the list: %s", h.screen())
			}
		})
	}
}

// Typed keys are taken only while a question of the screen is open (otherwise the window decides, as on History).
func TestTypedKeysAreTakenOnlyUnderAQuestion(t *testing.T) {
	h := newHarness(t, opts("en", 480))
	h.office()
	h.onAccounts()
	d := h.Win.Dest(shell.DestSettings)
	if d.Typed(h.Win.Frame(), '5') {
		t.Fatal("a digit is swallowed with no question open")
	}
	h.Click(loc(h).Tr(i18n.DeleteNamed, i18n.A("name", "Office")))
	if !d.Typed(h.Win.Frame(), '5') {
		t.Fatal("a digit is not taken under the delete question")
	}
}

// The saving state says the system may be waiting, calmly, after a while.
func TestSlowSaveHint(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 480))
			l := loc(h)
			h.onAccounts()
			h.Type("alice")
			h.tab()
			h.Type("sip.example.org")
			h.Click(l.T(i18n.Save))
			hint := func() bool {
				for _, tx := range h.TT.Texts() {
					if len(tx) > 20 && (tx[:9] == "Still sav" || tx[:9] == "Enregistr") && tx != l.T(i18n.Saving) {
						return true
					}
				}
				return false
			}
			if hint() {
				t.Fatal("the hint shows at once")
			}
			if a, _ := h.control(l.T(i18n.Saving)); !a.Disabled {
				t.Fatalf("Save is not disabled while saving: %+v", a)
			}
			// the screen has no timer of its own: time passing says nothing, the core's Snapshot.SlowCall does
			h.Elapse(8000)
			if hint() {
				t.Fatalf("the hint came from a UI timer: %s", h.screen())
			}
			h.Fake.SetSlowCall(true)
			h.Step()
			if !hint() {
				t.Fatalf("no hint while the core reports a slow credential-store call: %s", h.screen())
			}
			h.Fake.SetSlowCall(false)
			h.Step()
			if hint() {
				t.Fatal("the hint stays after the slow call ended")
			}
			h.Fake.SetSlowCall(true)
			h.Step()
			// inputs are disabled while saving; a second press does nothing
			n := len(h.Core.Log)
			h.Key(0, ui.KeyEnter)
			if len(h.Core.Log) != n {
				t.Fatal("saved twice")
			}
			h.Lanes()
			h.Settle()
			if hint() {
				t.Fatal("the hint stays after the save")
			}
		})
	}
}

// A save that fails shows the error inline and keeps the form; the account is not added.
func TestSaveFailureStaysInTheForm(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	h.onAccounts()
	h.Type("alice")
	h.tab()
	h.Type("sip.example.org")
	h.Core.SaveErr = intents.Error{PresentableError: domain.NewPresentableError("Could not save the account", "The credential store refused.")}
	h.Click(l.T(i18n.Save))
	h.Lanes()
	h.Settle()
	if !h.Has("Could not save the account") || !h.Has("The credential store refused.") {
		t.Fatalf("no inline error: %s", h.screen())
	}
	if _, ok := h.control(l.T(i18n.Save)); !ok {
		t.Fatal("the form closed")
	}
	if len(h.Fake.Rig.Store.State().Profiles) != 0 {
		t.Fatal("an account was added")
	}
	kittest.AssertAllNamed(t, h.TT)
}

// Escape and Back leave a form that is being saved alone: the failure of the save is still shown.
func TestEscapeWhileSavingKeepsTheFailure(t *testing.T) {
	for _, compact := range []bool{false, true} {
		w := 1040
		if compact {
			w = 360
		}
		h := newHarness(t, opts("en", w))
		l := loc(h)
		h.onAccounts()
		h.Type("alice")
		h.tab()
		h.Type("sip.example.org")
		h.Core.SaveErr = intents.Error{PresentableError: domain.NewPresentableError("Could not save the account", "The credential store refused.")}
		h.Click(l.T(i18n.Save))
		h.Key(0, ui.KeyEscape)
		if compact {
			h.Win.Dest(shell.DestSettings).Back()
			h.Step()
		}
		h.Lanes()
		h.Settle()
		if !h.Has("The credential store refused.") {
			t.Fatalf("compact=%v: the failure was lost: %s", compact, h.screen())
		}
	}
}
