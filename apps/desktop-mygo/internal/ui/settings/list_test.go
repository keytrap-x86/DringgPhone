package settings_test

import (
	"slices"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/store"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/realtime"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/shell"
)

// Parity rows: UI-212, UI-225.
func TestListShowsTheAccountWithItsStateAndActions(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			id := h.office()
			h.onAccounts()
			reg := l.T(i18n.Registered)
			for _, want := range []string{"Office", "alice@sip.example.org", reg, l.Tr(i18n.TitleCommaStatus, i18n.A("title", "Office"), i18n.A("status", reg))} {
				if !h.Has(want) {
					t.Fatalf("%q missing: %s", want, h.screen())
				}
			}
			// the calls of the account ring here (realtime in use)
			h.Fake.Realtime = realtime.View{Enrolled: true, Connected: true, InstallationID: domain.Some("mine"),
				Links: []realtime.Link{{ID: "h1", ClientAccountID: id.String(), Label: "Office"}},
				Observation: domain.Some(realtime.Observation{Accounts: []realtime.Account{{AccountID: "h1",
					Master: domain.Some(realtime.Master{InstallationID: "mine", Name: "This computer", Kind: "desktop"})}}})}
			h.Fake.Publish()
			h.Settle()
			// the caption says "(this device)": "Calls ring here" would repeat it (B7)
			if !h.Has(l.Tr(i18n.MasterDevice, i18n.A("name", l.Tr(i18n.MasterThisDevice, i18n.A("name", "This computer"))))) {
				t.Fatalf("no realtime line: %s", h.screen())
			}
			kittest.AssertAllNamed(t, h.TT)
		})
	}
}

// Parity rows: UI-213.
func TestEnableAndDisable(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	h.office()
	h.onAccounts()
	name := settings.EnableName(l, "Office")
	sw, ok := h.TT.Access(name)
	if !ok || !sw.Checked {
		t.Fatalf("switch %+v ok=%v", sw, ok)
	}
	h.Click(name)
	if got := h.asked(); !slices.Equal(got[len(got)-1:], []string{"enabled false"}) {
		t.Fatalf("asked %v", got)
	}
	if sw, _ := h.TT.Access(name); sw.Checked {
		t.Fatal("the switch does not show the choice while the core works")
	}
	h.Lanes()
	h.Settle()
	st := h.Fake.Rig.Store.State()
	if st.Profiles[0].Settings.Enabled {
		t.Fatal("the account is still enabled")
	}
	if sw, _ := h.TT.Access(name); sw.Checked {
		t.Fatal("the switch shows enabled after the core disabled it")
	}
	h.Click(name)
	h.Lanes()
	h.Settle()
	if !h.Fake.Rig.Store.State().Profiles[0].Settings.Enabled {
		t.Fatal("not enabled again")
	}
}

// Parity rows: UI-226.
func TestTryAgainOnAFailedRegistration(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			a, _ := h.Fake.AddAccount("Office", "alice", "sip.example.org")
			h.Fake.RegistrationFailed(a, 403, "Forbidden")
			h.Settle()
			h.onAccounts()
			if !h.Has(l.T(i18n.SignInRejected)) {
				t.Fatalf("no notice: %s", h.screen())
			}
			h.Click(l.Tr(i18n.TryAgainRegister, i18n.A("name", "Office")))
			if got := h.asked(); got[len(got)-1] != "enabled true" {
				t.Fatalf("asked %v", got)
			}
			// busy until the core answers, and one press asks once
			h.Click(l.Tr(i18n.TryAgainRegister, i18n.A("name", "Office")))
			if n := strings.Count(strings.Join(h.asked(), ","), "enabled true"); n != 1 {
				t.Fatalf("asked %d times", n)
			}
			h.Lanes()
			h.Settle()
			kittest.AssertAllNamed(t, h.TT)
		})
	}
}

// Parity rows: UI-214.
func TestDeleteNeedsConfirmation(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 480))
			l := loc(h)
			h.office()
			h.onAccounts()
			h.Click(l.Tr(i18n.DeleteNamed, i18n.A("name", "Office")))
			if got := strings.Join(h.asked(), ","); strings.Contains(got, "delete") {
				t.Fatalf("deleted before the confirmation: %s", got)
			}
			if !h.Has(l.Tr(i18n.DeleteAccountConfirm, i18n.A("name", "Office"))) {
				t.Fatalf("no confirmation: %s", h.screen())
			}
			h.Click(l.T(i18n.Cancel))
			if strings.Contains(strings.Join(h.asked(), ","), "delete") || h.Has(l.Tr(i18n.DeleteNamedQuestion, i18n.A("name", "Office"))) {
				t.Fatal("Cancel did not close the confirmation or deleted")
			}
			h.Click(l.Tr(i18n.DeleteNamed, i18n.A("name", "Office")))
			kittest.AssertAllNamed(t, h.TT)
			h.Click(l.T(i18n.Delete))
			if got := h.asked(); got[len(got)-1] != "delete" {
				t.Fatalf("asked %v", got)
			}
			h.Lanes()
			h.Settle()
			if len(h.Fake.Rig.Store.State().Profiles) != 0 || h.Has("alice@sip.example.org") {
				t.Fatalf("the account is still there: %s", h.screen())
			}
			if !h.Has(l.T(i18n.AddSipAccountHint)) {
				t.Fatalf("no empty state: %s", h.screen())
			}
		})
	}
}

func TestStorageNotices(t *testing.T) {
	l := i18n.NewLocalizer(i18n.LanguageFor("en"))
	cases := []struct {
		name string
		meta func(*intents.Meta)
		want string
	}{
		{"issue", func(m *intents.Meta) {
			m.StorageIssues = []store.AccountStorageIssue{{Kind: store.IssueLoadFailed, Title: l.T(i18n.SavedAccountsNotRead), Detail: "database is locked"}}
		}, l.T(i18n.SavedAccountsNotRead)},
		{"unavailable", func(m *intents.Meta) {
			m.Persistence = domain.PersistenceUnavailable("/x/dringg.sqlite", "not a database")
		}, l.T(i18n.DatabaseNotOpened)},
		{"session-only", func(m *intents.Meta) { m.AccountStorageMode = store.StorageSessionOnly }, l.T(i18n.NoDatabaseSessionOnly)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, opts("en", 1040))
			h.office()
			h.Core.Meta = tc.meta
			h.Fake.Publish()
			h.onAccounts()
			if !h.Has(tc.want) {
				t.Fatalf("%q missing: %s", tc.want, h.screen())
			}
		})
	}
}

// Requests that arrive through TakeSettingsRequest open the right pane or form, also while Settings is already open.
// Parity rows: UI-215.
func TestRequestsOpenThePaneOrTheForm(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	id := h.office()
	h.openOn(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAudio)})
	if !h.Has(l.T(i18n.AudioChangeAppliesImmediately)) {
		t.Fatalf("not on Audio: %s", h.screen())
	}
	// Settings is already current: the status popover's "Edit…" does not enter it again
	h.Win.OpenSettings(present.NavigationRequest{Kind: present.NavEditAccount, Profile: id})
	h.Settle()
	if got := h.value(l.T(i18n.UserName)); got != "alice" {
		t.Fatalf("the edit request was missed: %s", h.screen())
	}
	if !h.Has(l.T(i18n.EditAccount)) {
		t.Fatal("not the edit form")
	}
	// the pane of a request is remembered through the core
	if !slices.Contains(h.Core.Panes, present.SettingsPaneAccounts) || !slices.Contains(h.Core.Panes, present.SettingsPaneAudio) {
		t.Fatalf("panes remembered: %v", h.Core.Panes)
	}
	// "Add account" with accounts shows the list, not a form
	h.Win.Go(shell.DestDial)
	h.Settle()
	h.openOn(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAccounts)})
	if h.Win.Current() != shell.DestSettings {
		t.Fatal("not in Settings")
	}
	// the clean form of the former visit was dropped when Settings was left: the list shows
	if h.Has(l.T(i18n.EditAccount)) || !h.Has(l.T(i18n.AddAccountEllipsis)) {
		t.Fatalf("the list of accounts is not shown: %s", h.screen())
	}
}

// A form with changes is kept when Settings is left and entered again, without its password: the field says it has to be typed again
// and Save waits for that (the password buffer is never kept, and its absence is never sent as a choice).
func TestAFormWithChangesIsKeptButNotItsPassword(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	h.onAccounts()
	h.Type("alice")
	h.tab()
	h.Type("sip.example.org")
	h.tab()
	h.Type(secretPW)
	h.leaveUnasked() // the window asks first (leave_test.go); what Left does without the question is the defence in depth
	if got := h.value(l.T(i18n.UserName)); got != "alice" {
		t.Fatalf("the form was lost: %q", got)
	}
	if pw := h.field(l.T(i18n.Password)); pw.Value != "" {
		t.Fatal("the password was kept in a buffer while Settings was closed")
	}
	if a, _ := h.control(l.T(i18n.Save)); !a.Disabled {
		t.Fatal("Save is enabled: it would send no password in silence")
	}
	if _, ok := h.Core.LastSecret.Get(); ok {
		t.Fatal("a password was sent")
	}
}

// The pane the user left Settings on is the one it opens on (the core remembers it).
// Parity rows: UI-192.
func TestTheRememberedPaneIsRestored(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			h.Core.prefs.SetSettingsPane(present.SettingsPaneAudio)
			h.Fake.SetRememberedPane(present.SettingsPaneAudio) // Snapshot.SettingsPane: what the core publishes
			h.Settle()
			h.open()
			if !h.Has(l.T(i18n.AudioChangeAppliesImmediately)) && !h.Has(l.T(i18n.AudioDevicesAppear)) {
				t.Fatalf("not on Audio: %s", h.screen())
			}
			if h.lastShown() != domain.Some(present.SettingsPaneAudio) {
				t.Fatalf("shown %v", h.Core.Shown)
			}
		})
	}
}
