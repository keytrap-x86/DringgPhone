package settings_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/realtime"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// ---- m1: requests and the form of an account that goes ----

func (h *harness) guardShown() bool { return h.Has(settings.DiscardTitle(h.Fake.Localizer())) }

// A request to open another form (the status popover's "Edit…") never drops a form with changes without asking: the discard
// question comes first, "keep editing" keeps the form and forgets the request, "discard" opens what was asked for.
func TestARequestAsksBeforeDroppingAFormWithChanges(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			id := h.office()
			h.onAccounts()
			h.Click(l.T(i18n.AddAccountEllipsis))
			h.typeInto(l.T(i18n.UserName), "bob")
			edit := present.NavigationRequest{Kind: present.NavEditAccount, Profile: id}
			h.Win.OpenSettings(edit)
			h.Settle()
			if !h.guardShown() {
				t.Fatalf("no question: %s", h.screen())
			}
			h.Click(settings.DiscardKeep(l))
			if h.guardShown() || h.value(l.T(i18n.UserName)) != "bob" || h.Has(l.T(i18n.EditAccount)) {
				t.Fatalf("keep editing did not keep the form: %s", h.screen())
			}
			h.Win.OpenSettings(edit)
			h.Settle()
			h.Click(settings.DiscardConfirm(l))
			if !h.Has(l.T(i18n.EditAccount)) || h.value(l.T(i18n.UserName)) != "alice" {
				t.Fatalf("discard did not open the requested form: %s", h.screen())
			}
		})
	}
}

// A request for the form that is already open changes nothing (no question, nothing lost); a clean form is replaced at once.
func TestARequestForTheOpenFormIsANoOpAndACleanFormIsReplaced(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	id := h.office()
	edit := present.NavigationRequest{Kind: present.NavEditAccount, Profile: id}
	h.openOn(edit)
	h.typeInto(l.T(i18n.DisplayName), "Bureau")
	h.Win.OpenSettings(edit)
	h.Settle()
	if h.guardShown() || h.value(l.T(i18n.DisplayName)) != "Bureau" {
		t.Fatalf("the open form was disturbed: %s", h.screen())
	}
	h.Click(l.T(i18n.Cancel))
	h.Click(settings.DiscardConfirm(l))
	h.Click(l.T(i18n.AddAccountEllipsis)) // a clean empty form
	h.Win.OpenSettings(edit)
	h.Settle()
	if h.guardShown() || !h.Has(l.T(i18n.EditAccount)) {
		t.Fatalf("a clean form was not replaced at once: %s", h.screen())
	}
}

// A request that comes while a save is in flight waits: a failed save asks what to do with the form, a successful one opens it.
func TestARequestDuringASaveWaitsForItsEnd(t *testing.T) {
	for _, fail := range []bool{true, false} {
		h := newHarness(t, opts("en", 1040))
		l := loc(h)
		id := h.office()
		h.onAccounts()
		h.Click(l.T(i18n.AddAccountEllipsis))
		h.fillNew("bob", "sip.home.example", "")
		if fail {
			h.Core.SaveErr = errors.New("the engine said no")
		}
		h.Click(l.T(i18n.Save))
		h.Win.OpenSettings(present.NavigationRequest{Kind: present.NavEditAccount, Profile: id})
		h.Settle() // the lane has not run: Settle runs it. Step only draws
		if fail {
			if !h.guardShown() {
				t.Fatalf("a failed save with a request waiting: %s", h.screen())
			}
			h.Click(settings.DiscardKeep(l))
			if h.value(l.T(i18n.UserName)) != "bob" {
				t.Fatalf("the failed form was lost: %s", h.screen())
			}
		} else if !h.Has(l.T(i18n.EditAccount)) || h.value(l.T(i18n.UserName)) != "alice" {
			t.Fatalf("a successful save did not open the requested form: %s", h.screen())
		}
	}
}

// The account of a form that is removed meanwhile closes the form and says so.
func TestTheFormOfARemovedAccountClosesWithANotice(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			id := h.office()
			h.openOn(present.NavigationRequest{Kind: present.NavEditAccount, Profile: id})
			h.typeInto(l.T(i18n.DisplayName), "Bureau")
			if err := h.Fake.Rig.Store.DeleteAccount(id); err != nil {
				t.Fatal(err)
			}
			h.Fake.Publish()
			h.Settle()
			if _, ok := h.control(l.T(i18n.Save)); ok {
				t.Fatal("the form of a removed account is still open")
			}
			notice := settings.Removed(l, "Office")
			if !h.Has(notice) {
				t.Fatalf("no notice %q: %s", notice, h.screen())
			}
			h.Click(l.T(i18n.Dismiss))
			if h.Has(notice) {
				t.Fatal("the notice cannot be dismissed")
			}
		})
	}
}

// ---- m10: focus ----

// Closing the form puts the focus back on the control that opened it.
func TestClosingTheFormRestoresTheFocus(t *testing.T) {
	for _, via := range []string{"cancel", "escape", "discard"} {
		t.Run(via, func(t *testing.T) {
			h := newHarness(t, opts("en", 1040))
			l := loc(h)
			h.office()
			h.onAccounts()
			editBtn := l.Tr(i18n.EditNamed, i18n.A("name", "Office"))
			for _, opener := range []string{editBtn, l.T(i18n.AddAccountEllipsis)} {
				h.Click(opener)
				if via != "cancel" {
					h.typeInto(l.T(i18n.UserName), "x")
				}
				switch via {
				case "cancel":
					h.Click(l.T(i18n.Cancel))
				case "escape":
					h.Key(0, ui.KeyEscape)
					h.Click(settings.DiscardConfirm(l))
				default:
					h.Click(l.T(i18n.Cancel))
					h.Click(settings.DiscardConfirm(l))
				}
				if _, ok := h.control(l.T(i18n.Save)); ok {
					t.Fatal("the form is still open")
				}
				if !h.TT.Focused(opener) {
					t.Fatalf("after closing the form of %q the focus is not back on it", opener)
				}
			}
		})
	}
}

// A refused save (Enter in a field of an invalid form) takes the focus to the first invalid field.
func TestARefusedSaveFocusesTheFirstInvalidField(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	h.onAccounts()
	h.typeInto(l.T(i18n.ServerDomain), "sip.example.org")
	h.focus(l.T(i18n.Password))
	h.Key(0, ui.KeyEnter)
	if !h.TT.Focused(h.field(l.T(i18n.UserName)).Name) {
		t.Fatalf("the focus is not on the user name field")
	}
}

// ---- m11: names ----

// Required fields say so in their accessible name, in both languages; the optional ones do not; the enable switch is named after the
// account and tells its state through its own state, not through its name.
func TestRequiredFieldsAndTheEnableSwitchAreNamedForAssistiveTechnology(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			h.office()
			h.onAccounts()
			sw, ok := h.TT.Access(settings.EnableName(l, "Office"))
			if !ok || sw.Role != ui.RoleSwitch || !sw.Checked {
				t.Fatalf("the enable switch %+v ok=%v", sw, ok)
			}
			for _, bad := range []string{"Enabled", "Activé"} {
				if strings.Contains(sw.Name, bad) {
					t.Fatalf("the switch name carries its state: %q", sw.Name)
				}
			}
			h.Click(l.T(i18n.AddAccountEllipsis))
			for _, label := range []string{l.T(i18n.UserName), l.T(i18n.ServerDomain)} {
				if _, ok := h.TT.AccessByRole(ui.RoleTextField, settings.RequiredName(l, label)); !ok {
					t.Errorf("the field %q does not announce that it is required", label)
				}
			}
			if _, ok := h.TT.AccessByRole(ui.RoleTextField, l.T(i18n.Password)); !ok {
				t.Error("the password field is named otherwise than by its label")
			}
			kittest.AssertAllNamed(t, h.TT)
		})
	}
}

// ---- M3: the default focus of the two confirmations ----

// Enter and Space on a freshly opened confirmation take the SAFE path and send nothing destructive: the focus starts on Cancel / Keep
// editing, never on the danger button.
func TestTheConfirmationsStartOnTheSafeButton(t *testing.T) {
	keys := map[string]ui.Key{"enter": ui.KeyEnter, "space": ui.KeySpace}
	for name, key := range keys {
		t.Run("delete-"+name, func(t *testing.T) {
			h := newHarness(t, opts("en", 1040))
			l := loc(h)
			h.office()
			h.onAccounts()
			h.Click(l.Tr(i18n.DeleteNamed, i18n.A("name", "Office")))
			question := l.Tr(i18n.DeleteNamedQuestion, i18n.A("name", "Office"))
			if !h.Has(question) {
				t.Fatalf("no confirmation: %s", h.screen())
			}
			if !h.TT.Focused(l.T(i18n.Cancel)) {
				t.Fatal("the focus is not on Cancel")
			}
			h.Key(0, key)
			h.Lanes()
			if h.Has(question) {
				t.Fatalf("the confirmation is still open: %s", h.screen())
			}
			if got := strings.Join(h.asked(), ","); strings.Contains(got, "delete") {
				t.Fatalf("%s deleted the account: %s", name, got)
			}
			if len(h.Fake.Rig.Store.State().Profiles) != 1 {
				t.Fatal("the account is gone")
			}
		})
		t.Run("discard-"+name, func(t *testing.T) {
			h := newHarness(t, opts("en", 1040))
			l := loc(h)
			h.onAccounts()
			h.typeInto(l.T(i18n.UserName), "bob")
			h.Key(0, ui.KeyEscape)
			if !h.guardShown() {
				t.Fatalf("no question: %s", h.screen())
			}
			if !h.TT.Focused(settings.DiscardKeep(l)) {
				t.Fatal("the focus is not on Keep editing")
			}
			h.Key(0, key)
			if h.guardShown() || h.value(l.T(i18n.UserName)) != "bob" {
				t.Fatalf("%s discarded the form or left the question open: %s", name, h.screen())
			}
		})
	}
}

// ---- M3: typed keys during a live call ----

// stubDest is a destination that takes no typed key, as History and Contacts: the control that shows the digit would go to the call.
type stubDest struct{ id shell.DestID }

func (s stubDest) ID() shell.DestID                                { return s.id }
func (stubDest) Title(i18n.Localizer) string                       { return "stub" }
func (stubDest) Entered(shell.Frame)                               {}
func (stubDest) Left()                                             {}
func (stubDest) Observe(shell.Frame)                               {}
func (stubDest) ShowsDetail() bool                                 { return false }
func (stubDest) Back() bool                                        { return false }
func (stubDest) Escape() bool                                      { return false }
func (stubDest) Typed(shell.Frame, rune) bool                      { return false }
func (stubDest) Shortcuts(kit.OS, i18n.Localizer) []shell.Shortcut { return nil }
func (stubDest) List(*ui.Context, theme.Env, i18n.Localizer, shell.Frame) {
}
func (stubDest) Detail(*ui.Context, theme.Env, i18n.Localizer, shell.Frame) {
}

func dtmfAsked(h *harness) bool {
	for _, a := range h.Fake.Asked() {
		if strings.HasPrefix(a, "dtmf") {
			return true
		}
	}
	return false
}

// A digit, "*" or "#" typed while Settings is shown during a live call reaches no tone request, with or without a confirmation open;
// the same key on a destination that does not take it does send a tone (so the check can fail).
func TestTypedKeysDoNotReachTheCallFromSettings(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	h.Win.Register(stubDest{id: shell.DestHistory})
	a, _ := h.Fake.AddAccount("Office", "alice", "sip.example.org")
	h.Fake.Register(a)
	h.Fake.Connect(1, a, uitest.Alice, domain.DirectionOutgoing)
	h.Settle()
	// positive control: a destination that does not take the digit sends the tone
	h.Win.Go(shell.DestHistory)
	h.Settle()
	h.Key(0, ui.Key5)
	h.Lanes()
	if !dtmfAsked(h) {
		t.Fatalf("the control did not send a tone: %v: the test below would prove nothing", h.Fake.Asked())
	}
	h2 := newHarness(t, opts("en", 1040))
	a, _ = h2.Fake.AddAccount("Office", "alice", "sip.example.org")
	h2.Fake.Register(a)
	h2.Fake.Connect(1, a, uitest.Alice, domain.DirectionOutgoing)
	h2.Settle()
	h2.open()
	press := func() {
		h2.Key(0, ui.Key5)
		h2.Key(0, ui.Key0)
		h2.TT.Type("*")
		h2.TT.Type("#")
		h2.Step()
		h2.Lanes()
	}
	press()
	// and with the delete confirmation open
	h2.onAccounts()
	h2.Click(l.Tr(i18n.DeleteNamed, i18n.A("name", "Office")))
	press()
	if dtmfAsked(h2) {
		t.Fatalf("a typed key reached the call: %v", h2.Fake.Asked())
	}
	for _, c := range h2.Fake.EngineCalls() {
		if strings.Contains(c, "dtmf") || strings.Contains(c, "tone") {
			t.Fatalf("the engine was asked for a tone: %v", h2.Fake.EngineCalls())
		}
	}
}

// ---- M2: the appearance ----

// failingKV is a theme store that cannot write.
type failingKV struct{}

func (failingKV) Get(string) (string, bool) { return "", false }
func (failingKV) Set(string, string) error  { return errors.New("disk full") }

func (h *harness) appearanceShows(m present.AppearanceMode) bool {
	sel, _ := h.TT.Access(m.Title(h.Fake.Localizer()))
	return sel.Checked || sel.Selected
}

// The saved mode of the core's preferences is what the control shows, also when the theme manager of this run does not hold it (a
// restart whose manager was not seeded): the core preference is the single source.
func TestTheSavedAppearanceIsShownAfterARestart(t *testing.T) {
	for _, m := range []present.AppearanceMode{present.AppearanceModeDark, present.AppearanceModeLight} {
		t.Run(m.ID(), func(t *testing.T) {
			h1 := newHarness(t, opts("en", 1040))
			h1.open()
			h1.Click(m.Title(loc(h1)))
			h1.Lanes()
			if h1.Core.prefs.Appearance() != m {
				t.Fatal("not saved")
			}
			// "restart": a new destination over a new theme manager at System, over the preferences the first run saved
			h2 := newHarness(t, opts("en", 1040))
			h2.Core.prefs.SetAppearance(h1.Core.prefs.Appearance())
			if h2.Themes.Preference() != theme.System {
				t.Fatal("the new manager is not at System")
			}
			h2.open()
			if !h2.appearanceShows(m) {
				t.Fatalf("the control does not show the saved mode %s", m.ID())
			}
			if h2.appearanceShows(present.AppearanceModeSystem) {
				t.Fatal("System is shown as chosen")
			}
		})
	}
}

// A failure of the live switch is shown, not ignored; the choice itself still applies and is saved by the core.
func TestAFailureOfTheLiveAppearanceSwitchIsShown(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			themes := theme.NewManager(failingKV{}, "k", nil)
			h := newHarnessThemes(t, opts(lang, 1040), themes)
			l := loc(h)
			h.open()
			h.Click(present.AppearanceModeDark.Title(l))
			h.Lanes()
			if !h.Has(settings.AppearanceFailed(l)) || !h.Has("disk full") {
				t.Fatalf("the failure is not shown: %s", h.screen())
			}
			if themes.Preference() != theme.Dark || h.Core.prefs.Appearance() != present.AppearanceModeDark {
				t.Fatal("the choice was not applied and saved")
			}
			if !h.appearanceShows(present.AppearanceModeDark) {
				t.Fatal("the control does not show the choice")
			}
			h.Click(l.T(i18n.Dismiss))
			if h.Has(settings.AppearanceFailed(l)) {
				t.Fatal("the failure cannot be dismissed")
			}
		})
	}
}

// ---- m6: the master caption ----

func TestEveryAccountCardSaysWhereItsCallsRing(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			id := h.office()
			h.onAccounts()
			caption := func(name string) string { return l.Tr(i18n.MasterDevice, i18n.A("name", name)) }
			// no realtime at all: unknown
			if !h.Has(caption(l.T(i18n.Unknown))) {
				t.Fatalf("no caption while disconnected: %s", h.screen())
			}
			link := []realtime.Link{{ID: "h1", ClientAccountID: id.String(), Label: "Office"}}
			obs := func(m domain.Option[realtime.Master]) domain.Option[realtime.Observation] {
				return domain.Some(realtime.Observation{Accounts: []realtime.Account{{AccountID: "h1", Master: m}}})
			}
			cases := []struct {
				name string
				view realtime.View
				want string
			}{
				{"this device", realtime.View{Enrolled: true, Connected: true, InstallationID: domain.Some("mine"), Links: link,
					Observation: obs(domain.Some(realtime.Master{InstallationID: "mine", Name: "This computer", Kind: "desktop"}))},
					caption(l.Tr(i18n.MasterThisDevice, i18n.A("name", "This computer")))},
				{"another device", realtime.View{Enrolled: true, Connected: true, InstallationID: domain.Some("mine"), Links: link,
					Observation: obs(domain.Some(realtime.Master{InstallationID: "other", Name: "Pixel", Kind: "phone"}))}, caption("Pixel")},
				{"none", realtime.View{Enrolled: true, Connected: true, InstallationID: domain.Some("mine"), Links: link, Observation: obs(domain.None[realtime.Master]())},
					caption(l.T(i18n.MasterNone))},
				{"not linked", realtime.View{Enrolled: true, Connected: true, InstallationID: domain.Some("mine")}, caption(l.T(i18n.MasterNone))},
				{"link down", realtime.View{Enrolled: true, Connected: false, Links: link}, caption(l.T(i18n.Unknown))},
			}
			for _, tc := range cases {
				h.Fake.Realtime = tc.view
				h.Fake.Publish()
				h.Settle()
				if !h.Has(tc.want) {
					t.Errorf("%s: %q missing: %s", tc.name, tc.want, h.screen())
				}
			}
		})
	}
}

// ---- m9: the slow-save hint names no keychain ----

func TestTheSlowSaveHintIsNeutralOnEveryOS(t *testing.T) {
	for _, os := range []kit.OS{kit.Darwin, kit.Windows, kit.Linux} {
		for _, lang := range []string{"en", "fr"} {
			t.Run(string(os)+"-"+lang, func(t *testing.T) {
				h := newHarness(t, uitest.Options{Lang: lang, W: 480, H: 900, OS: os})
				l := loc(h)
				h.onAccounts()
				h.fillNew("alice", "sip.example.org", "")
				h.Click(l.T(i18n.Save))
				h.Elapse(2500)
				hint := settings.SavingSlow(l)
				if !h.Has(hint) {
					t.Fatalf("no hint: %s", h.screen())
				}
				low := strings.ToLower(hint)
				for _, bad := range []string{"keychain", "trousseau", "keyring"} {
					if strings.Contains(low, bad) {
						t.Fatalf("the hint names the %s of one OS: %q", bad, hint)
					}
				}
			})
		}
	}
}

// ---- deviation: the Delete button of a card is the destructive variant ----

func TestTheDeleteButtonOfACardIsDestructive(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	h.office()
	h.onAccounts()
	del, _ := h.control(l.Tr(i18n.DeleteNamed, i18n.A("name", "Office")))
	edit, _ := h.control(l.Tr(i18n.EditNamed, i18n.A("name", "Office")))
	d := kittest.Pixel(h.TT, del.Bounds.X+3, del.Bounds.Y+del.Bounds.H/2)
	e := kittest.Pixel(h.TT, edit.Bounds.X+3, edit.Bounds.Y+edit.Bounds.H/2)
	if !(d.R > 150 && d.G < 110 && d.B < 130) {
		t.Fatalf("Delete is not the danger colour: %+v", d)
	}
	if e.R < 200 || e.G < 200 {
		t.Fatalf("Edit is not the outline variant: %+v", e)
	}
}
