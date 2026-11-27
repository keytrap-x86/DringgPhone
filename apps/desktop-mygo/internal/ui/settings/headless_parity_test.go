package settings_test

import (
	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/store"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/shell"
	"github.com/egoist/mygo/ui"
	"slices"
	"strings"
	"testing"
)

// General refreshes its facts on each entry, rather than retaining the previous
// authorization status or repeatedly probing an unchanged visible pane.
// Parity rows: UI-060, UI-201.
func TestGeneralRefreshOnReentryShowsCurrentAuthorization(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	h.open()
	before := len(h.Core.Shown)
	if !h.Has(l.T(i18n.NotificationsOn)) {
		t.Fatal(h.screen())
	}
	if _, ok := h.TT.AccessByRole(ui.RoleStatus, l.T(i18n.NotificationsOn)); !ok {
		t.Fatal("authorization text lacks Status role")
	}
	h.Settle()
	if got := len(h.Core.Shown); got != before {
		t.Fatal("visible General sends another pane edge")
	}
	h.Click(present.SettingsPaneAudio.Title(l))
	h.Settle()
	h.Core.OS.Notifications = platform.AuthDenied
	h.Fake.Publish()
	h.Click(present.SettingsPaneGeneral.Title(l))
	h.Settle()
	if got := h.Core.Shown[before:]; !slices.Equal(got, []domain.Option[present.SettingsPane]{domain.Some(present.SettingsPaneAudio), domain.Some(present.SettingsPaneGeneral)}) {
		t.Fatalf("wrong refresh edges: %v", got)
	}
	if h.Has(l.T(i18n.NotificationsOn)) || !h.Has(l.T(i18n.NotificationsOff)) {
		t.Fatalf("stale authorization: %s", h.screen())
	}
}

// A hotplug answer updates the currently open native-style list without
// dismissing it. Selecting its newly inserted device uses the normal callback.
// Parity rows: UI-209.
func TestAudioRefreshKeepsTheOpenPickerUsable(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	h.onAudio()
	h.press("Microphone")
	if _, ok := h.TT.AccessByRole(ui.RoleListBox, ""); !ok { // named lists differ by toolkit version; the option is the actionable proof below.
		if !h.Has("USB Mic") {
			t.Fatal("microphone picker did not open")
		}
	}
	more := append(slices.Clone(devices), domain.AudioDevice{ID: 4, Name: "Conference Puck", Driver: "CoreAudio", InputChannels: 1})
	h.Fake.Rig.Engine.SetDevices(more)
	h.Core.audio.Reload(h.Fake.Rig.Store, false)
	h.Fake.BumpAudioReloads()
	h.Settle()
	if !h.Has("Conference Puck") {
		t.Fatalf("refresh closed/staled the open picker: %s", h.screen())
	}
	h.Click("Conference Puck")
	h.Lanes()
	h.Settle()
	if !slices.Contains(h.Fake.Rig.Engine.DBCalls(), "setAudioDevices:4:default") {
		t.Fatalf("new option did not act: %v", h.Fake.Rig.Engine.DBCalls())
	}
}

type audioFacts struct {
	*core
	data app.AudioData
}

func (c *audioFacts) AudioRead(done func(app.AudioData)) {
	c.slow(func(*app.Env) func() { d := c.data; return func() { done(d) } })
}

// Missing, unselected devices are not actionable, and keyboard navigation skips
// them. Notices, the error line and the immediate-application caption coexist.
// Parity rows: UI-203, UI-206, UI-210.
func TestAudioPendingDisabledOptionAndNotices(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	missing := present.NewAudioDeviceKey("Absent USB", "CoreAudio")
	c := &audioFacts{core: h.Core, data: app.AudioData{InputChoices: []present.AudioChoice{
		{Title: "System default", Connected: true}, {Key: domain.Some(missing), Title: "Absent USB", Connected: false},
		{Key: domain.Some(present.NewAudioDeviceKey("USB Mic", "CoreAudio")), Title: "USB Mic", Connected: true}},
		OutputChoices: []present.AudioChoice{{Title: "System default", Connected: true}}, Notices: []string{"Test device warning"}, Error: domain.Some(domain.NewPresentableError("Audio read failed", "Test read detail"))}}
	h.Win.Register(settings.New(h.Win, c, h.Themes, &platform.SequentialIDs{}))
	h.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAudio)})
	h.Step()
	if !h.Has(l.T(i18n.AudioDevicesAppear)) {
		t.Fatalf("pending audio lacks caption: %s", h.screen())
	}
	h.Lanes()
	h.Settle()
	for _, s := range []string{"Test device warning", "Audio read failed", "Test read detail", l.T(i18n.AudioChangeAppliesImmediately)} {
		if !h.Has(s) {
			t.Fatalf("missing %q: %s", s, h.screen())
		}
	}
	h.press("Microphone")
	a, ok := h.TT.AccessByRole(ui.RoleOption, "Absent USB")
	if !ok || !a.Disabled {
		t.Fatalf("missing option not disabled: %+v %v", a, ok)
	}
	before := len(h.Core.Log)
	h.TT.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
	h.Step()
	if len(h.Core.Log) != before {
		t.Fatal("disabled option submitted work")
	}
	h.Key(0, ui.KeyEscape)
	h.press("Microphone")
	h.Key(0, ui.KeyDown)
	h.Key(0, ui.KeyEnter)
	h.Lanes()
	h.Settle()
	for _, s := range h.Core.Log[before:] {
		if strings.Contains(s, "Absent USB") {
			t.Fatalf("arrows chose unavailable device: %s", s)
		}
	}
	selectedUSB := false
	for _, s := range h.Core.Log[before:] {
		selectedUSB = selectedUSB || strings.HasPrefix(s, "audio-input") && strings.Contains(s, "USB Mic")
	}
	if !selectedUSB {
		t.Fatalf("arrows did not skip missing device to USB: %v", h.Core.Log[before:])
	}
	if a, ok := h.control("Microphone"); !ok || a.Value == "Absent USB" {
		t.Fatalf("unavailable device selected: %+v", a)
	}
	h.Win.Go(shell.DestDial)
	h.Settle()
}

// Accounts' realtime footer follows connection changes while the pane stays
// mounted; it disappears entirely when enrollment is absent.
// Parity rows: UI-216.
func TestAccountsRealtimeFooterFollowsConnection(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	h.office()
	l := loc(h)
	h.Fake.Realtime.Enrolled = true
	h.Fake.Realtime.Connected = true
	h.Fake.Publish()
	h.openOn(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAccounts)})
	if !h.Has(l.T(i18n.RealtimeAutomatic)) || !h.Has(l.T(i18n.RealtimeConnected)) {
		t.Fatal(h.screen())
	}
	h.Fake.Realtime.Connected = false
	h.Fake.Publish()
	h.Settle()
	if h.Has(l.T(i18n.RealtimeConnected)) || !h.Has(l.T(i18n.RealtimeDisconnected)) {
		t.Fatal(h.screen())
	}
	h.Fake.Realtime.Enrolled = false
	h.Fake.Publish()
	h.Settle()
	if h.Has(l.T(i18n.RealtimeAutomatic)) || h.Has(l.T(i18n.RealtimeDisconnected)) {
		t.Fatal("unenrolled footer remains")
	}
	h.Core.Meta = func(m *intents.Meta) { m.AccountStorageMode = store.StorageSessionOnly }
	h.Fake.Publish()
	h.Settle()
	if !h.Has(l.T(i18n.NoDatabaseSessionOnly)) {
		t.Fatal("running session storage lacks notice")
	}
	h.Fake.Rig.Store.FailStart(domain.NewPresentableError("test engine failed", ""))
	h.Fake.Publish()
	h.Settle()
	if h.Has(l.T(i18n.NoDatabaseSessionOnly)) {
		t.Fatal("session-only notice shown while engine unavailable")
	}
}

// Both title states and every optional placeholder remain localized. The
// redesigned container is currently Group, so Form-role parity stays open.
// Parity rows: UI-224 (titles/placeholders only).
func TestAccountFormTitlesAndOptionalPlaceholders(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		h := newHarness(t, opts(lang, 1040))
		l := loc(h)
		h.onAccounts()
		if _, ok := h.TT.AccessByRole(ui.RoleHeading, l.T(i18n.AddAccount)); !ok {
			t.Fatal("Add title absent")
		}
		advanced := "Advanced options"
		if lang == "fr" {
			advanced = "Options avancées"
		}
		h.Click(advanced)
		for _, tc := range []struct{ field, placeholder i18n.Msg }{{i18n.DisplayName, i18n.Optional}, {i18n.OutboundProxy, i18n.Optional}, {i18n.AuthenticationName, i18n.OptionalDefaultsToUserName}, {i18n.RegistrationExpirySeconds, i18n.Default}} {
			if f := h.field(l.T(tc.field)); f.Placeholder != l.T(tc.placeholder) {
				t.Fatalf("%s field%v placeholder%q", lang, tc.field, f.Placeholder)
			}
		}
	}
}
