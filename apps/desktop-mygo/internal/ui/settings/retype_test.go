package settings_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/shell"
)

// typeInto replaces the text of the field with this name.
func (h *harness) typeInto(name, text string) {
	h.T.Helper()
	h.focus(name)
	h.Key(h.Win.Mod(), ui.KeyA)
	if text == "" {
		h.Key(0, ui.KeyBackspace)
		return
	}
	h.Type(text)
}

// fillNew types a user, a server and a password into the empty form.
func (h *harness) fillNew(user, host, pw string) {
	h.T.Helper()
	l := h.Fake.Localizer()
	h.typeInto(l.T(i18n.UserName), user)
	h.typeInto(l.T(i18n.ServerDomain), host)
	if pw != "" {
		h.typeInto(l.T(i18n.Password), pw)
	}
}

func (h *harness) saveDisabled() bool {
	h.T.Helper()
	a, ok := h.control(h.Fake.Localizer().T(i18n.Save))
	if !ok {
		h.T.Fatal("no Save button")
	}
	return a.Disabled
}

// secretAsked is whether the last save carried a password.
func (h *harness) secretAsked() bool { _, ok := h.Core.LastSecret.Get(); return ok }

// M1: a failed save empties the password buffer. The next Save must not send "no password" in silence: the form says on the password
// field that it has to be typed again, blocks Save (button and Enter) with that reason, keeps saying it through other edits, and lets
// go only when the user types the password or uses the visible action.
func TestAFailedSaveKeepsAskingForThePasswordThroughOtherEdits(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			h.onAccounts()
			h.fillNew("alice", "sip.example.org", secretPW)
			h.Core.SaveErr = errors.New("the engine said no")
			h.Click(l.T(i18n.Save))
			h.Lanes()
			h.Settle()
			msg := settings.RetypeMessage(l)
			pw := h.field(l.T(i18n.Password))
			if !pw.Invalid || pw.Value != "" {
				t.Fatalf("the password field: %+v", pw)
			}
			h.alertNamed(msg)
			if !h.saveDisabled() {
				t.Fatal("Save stays enabled: the next save would go without the password")
			}
			if !h.TT.Focused(pw.Name) {
				t.Fatalf("the focus is not on the password field after a failed save")
			}
			// the repro of the review: edit another field. The state must survive it.
			h.Core.SaveErr = nil
			h.typeInto(l.T(i18n.UserName), "alice2")
			h.alertNamed(msg)
			if !h.saveDisabled() || !h.Has(settings.SaveHint(l, settings.RetypeReason(l))) {
				t.Fatalf("after another edit Save is %v, hint %v: %s", h.saveDisabled(), h.Has(settings.SaveHint(l, settings.RetypeReason(l))), h.screen())
			}
			n := len(h.Core.Log)
			h.Key(0, ui.KeyEnter) // Enter in the field submits: the rule is in submit, not only on the button
			if len(h.Core.Log) != n {
				t.Fatalf("Enter saved without the password: %v", h.Core.Log)
			}
			// the refused Enter takes the focus to the field to fix
			if !h.TT.Focused(h.field(l.T(i18n.Password)).Name) {
				t.Fatal("the focus did not go to the password field")
			}
			// typing the password again lifts the state
			h.Type(secretPW)
			if h.Has(msg) || h.saveDisabled() {
				t.Fatalf("typing the password again did not lift the state: %s", h.screen())
			}
			h.Click(l.T(i18n.Save))
			if s, ok := h.Core.LastSecret.Get(); !ok || s.Reveal() != secretPW {
				t.Fatal("the retyped password was not sent")
			}
			if h.Core.LastSettings.Username != "alice2" || !h.Core.LastSettings.HasPassword {
				t.Fatalf("settings %+v", h.Core.LastSettings)
			}
		})
	}
}

// New account: the visible action continues without a password (an explicit choice), and sends none.
func TestContinueWithoutAPasswordIsAnExplicitChoice(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	h.onAccounts()
	h.fillNew("alice", "sip.example.org", secretPW)
	h.Core.SaveErr = errors.New("the engine said no")
	h.Click(l.T(i18n.Save))
	h.Lanes()
	h.Settle()
	if _, ok := h.control(settings.KeepSaved(l)); ok {
		t.Fatal("a new account offers to keep a saved password it does not have")
	}
	h.Core.SaveErr = nil
	h.pressButton(settings.NoPassword(l))
	if h.Has(settings.RetypeMessage(l)) || h.saveDisabled() {
		t.Fatalf("the action did not lift the state: %s", h.screen())
	}
	h.Click(l.T(i18n.Save))
	if h.secretAsked() || h.Core.LastSettings.HasPassword {
		t.Fatalf("a password was sent or recorded after the user chose to continue without one: %+v", h.Core.LastSettings)
	}
}

// Edit: the user typed a NEW password and the save failed. The saved one must not be kept in silence: Save is blocked until the new
// password is typed again or the user chooses "keep the saved password" (visible, explicit). A user who never typed a password is
// not asked anything: the saved one is kept as it always was.
func TestEditWithATypedPasswordThatFailedNeedsAChoice(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			id := domain.UUID{0xB0, 7}
			st := domain.NewStoredAccount(id, "alice", "sip.example.org")
			if err := h.Fake.Rig.Store.SaveAccount(st, domain.Some(domain.NewSecret("saved-secret"))); err != nil {
				t.Fatal(err)
			}
			h.Fake.Publish()
			h.Settle()
			// never typed: a failed save changes nothing about the next one
			h.openOn(present.NavigationRequest{Kind: present.NavEditAccount, Profile: id})
			h.Core.SaveErr = errors.New("the engine said no")
			h.Click(l.T(i18n.Save))
			h.Lanes()
			h.Settle()
			if h.Has(settings.RetypeMessage(l)) || h.saveDisabled() {
				t.Fatalf("a form whose password was never typed asks for it: %s", h.screen())
			}
			h.Core.SaveErr = nil
			h.Click(l.T(i18n.Save))
			if h.secretAsked() || !h.Core.LastSettings.HasPassword {
				t.Fatalf("the saved password was not kept: %+v", h.Core.LastSettings)
			}
			h.Lanes()
			h.Settle()

			// typed, failed: a choice is needed
			h.openOn(present.NavigationRequest{Kind: present.NavEditAccount, Profile: id})
			h.typeInto(l.T(i18n.Password), secretPW)
			h.Core.SaveErr = errors.New("the engine said no")
			h.Click(l.T(i18n.Save))
			h.Lanes()
			h.Settle()
			h.alertNamed(settings.RetypeMessage(l))
			if !h.saveDisabled() {
				t.Fatal("Save is enabled: the old password would be kept in silence")
			}
			h.Core.SaveErr = nil
			h.pressButton(settings.KeepSaved(l)) // the visible, explicit way out
			if h.Has(settings.RetypeMessage(l)) || h.saveDisabled() {
				t.Fatalf("the action did not lift the state: %s", h.screen())
			}
			h.Click(l.T(i18n.Save))
			if h.secretAsked() {
				t.Fatal("a password went out after the user chose to keep the saved one")
			}
			h.Lanes()
			h.Settle()
		})
	}
}

// Leaving the form's pane, or Settings, drops the password the same way: the form comes back asking for it, with its other fields.
func TestSwitchingPaneOrLeavingSettingsDropsThePasswordVisibly(t *testing.T) {
	for _, how := range []string{"pane", "leave"} {
		t.Run(how, func(t *testing.T) {
			h := newHarness(t, opts("en", 1040))
			l := loc(h)
			h.onAccounts()
			h.fillNew("alice", "sip.example.org", secretPW)
			switch how {
			case "pane":
				h.Click(present.SettingsPaneGeneral.Title(l))
				h.Click(present.SettingsPaneAccounts.Title(l))
			default:
				h.Win.Go(shell.DestDial)
				h.Settle()
				h.open()
			}
			if got := h.value(l.T(i18n.UserName)); got != "alice" {
				t.Fatalf("the form was lost: %q", got)
			}
			if pw := h.field(l.T(i18n.Password)); pw.Value != "" || !pw.Invalid {
				t.Fatalf("the password field %+v", pw)
			}
			h.alertNamed(settings.RetypeMessage(l))
			if !h.saveDisabled() {
				t.Fatal("Save is enabled: it would create the account without the password")
			}
			h.typeInto(l.T(i18n.Password), secretPW)
			h.Click(l.T(i18n.Save))
			if s, ok := h.Core.LastSecret.Get(); !ok || s.Reveal() != secretPW {
				t.Fatal("the retyped password was not sent")
			}
		})
	}
	// a form that held nothing but a password is not silently dropped
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	h.onAccounts()
	h.typeInto(l.T(i18n.Password), secretPW)
	h.Win.Go(shell.DestDial)
	h.Settle()
	h.open()
	h.alertNamed(settings.RetypeMessage(l))
}

// The reason line counts the problems: the first one, then (+N); a French reason starts in lower case after the colon, an acronym
// keeps its capitals.
func TestTheReasonLineCountsTheProblems(t *testing.T) {
	en, fr := loc(newHarness(t, opts("en", 480))), loc(newHarness(t, opts("fr", 480)))
	if got := settings.ReasonLine(en, "Enter the user name.", "Enter the server."); got != "Enter the user name (+1)" {
		t.Errorf("en: %q", got)
	}
	if got := settings.ReasonLine(en, "Enter the user name."); got != "Enter the user name." {
		t.Errorf("en single: %q", got)
	}
	if got := settings.ReasonLine(fr, "Saisissez le nom.", "b", "c"); got != "saisissez le nom (+2)" {
		t.Errorf("fr: %q", got)
	}
	if got := settings.ReasonLine(fr, "TLS indisponible."); got != "TLS indisponible." {
		t.Errorf("fr acronym: %q", got)
	}
	h := newHarness(t, opts("en", 1040))
	h.onAccounts()
	h.Type("")
	l := loc(h)
	// two problems at once: the user name and the server
	if !h.Has(settings.SaveHint(l, l.T(i18n.EnterUserName), l.T(i18n.EnterServerDomain))) {
		t.Fatalf("the reason line does not say there is one more: %s", h.screen())
	}
	if strings.Contains(h.screen(), "keychain") {
		t.Fatal("keychain")
	}
}
