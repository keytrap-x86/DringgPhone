package present

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

func devIdentity() platform.AppIdentity {
	return platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.dev"))
}

func newPrefs() (*platform.InMemoryPreferences, *AppPreferences) {
	m := platform.NewInMemoryPreferences()
	return m, NewAppPreferences(m, devIdentity())
}

func somePane(p SettingsPane) domain.Option[SettingsPane] { return domain.Some(p) }

func nonePane() domain.Option[SettingsPane] { return domain.None[SettingsPane]() }

// Rust: settings.rs::default_is_system_and_nothing_written_until_chosen (From SettingsTests.AppearanceTests.testDefaultIsSystem)
// CORE-347
func TestAppearanceDefaultIsSystemAndNothingWrittenUntilChosen(t *testing.T) {
	m, p := newPrefs()
	eq(t, p.Appearance(), AppearanceModeSystem)
	isTrue(t, m.IsEmpty())
}

// Rust: settings.rs::appearance_round_trip_under_identity_derived_key
// CORE-343, CORE-348, CORE-350
func TestAppearanceRoundTripUnderIdentityDerivedKey(t *testing.T) {
	m, p := newPrefs()
	for _, mode := range AllAppearanceModes() {
		p.SetAppearance(mode)
		eq(t, optStr(m.GetString("org.dringg.phone.desktop.dev.pref.appearance")), "Some("+mode.ID()+")")
		eq(t, NewAppPreferences(m, devIdentity()).Appearance(), mode)
	}
	other := NewAppPreferences(m, platform.ProductionIdentity())
	eq(t, other.Appearance(), AppearanceModeSystem, "other app ids do not share it")
}

// Rust: settings.rs::unknown_stored_value_is_system
// CORE-344
func TestUnknownStoredValueIsSystem(t *testing.T) {
	m, p := newPrefs()
	m.SetString("org.dringg.phone.desktop.dev.pref.appearance", "sepia")
	eq(t, p.Appearance(), AppearanceModeSystem)
	m.SetString("org.dringg.phone.desktop.dev.pref.appearance", "3")
	eq(t, p.Appearance(), AppearanceModeSystem)
	eq(t, AppearanceModeFromStored(domain.None[string]()), AppearanceModeSystem)
	eq(t, AppearanceModeFromStored(domain.Some("DARK")), AppearanceModeSystem, "case-sensitive raw values")
}

// Rust: settings.rs::appearance_mapping
// CORE-343, CORE-345, CORE-346
func TestAppearanceMapping(t *testing.T) {
	eq(t, AppearanceModeSystem.ForcedScheme(), domain.None[ColorScheme]())
	eq(t, AppearanceModeLight.ForcedScheme(), domain.Some(ColorSchemeLight))
	eq(t, AppearanceModeDark.ForcedScheme(), domain.Some(ColorSchemeDark))
	eq(t, AppearanceModeSystem.Resolve(ColorSchemeDark), ColorSchemeDark)
	eq(t, AppearanceModeLight.Resolve(ColorSchemeDark), ColorSchemeLight)
	var titles []string
	for _, m := range AllAppearanceModes() {
		titles = append(titles, m.Title(en))
	}
	eqSlice(t, titles, []string{"System", "Light", "Dark"})
}

// Rust: settings.rs::tray_preferences_default_on_and_persist (From MenuBarTests.testDefaultsAreOnAndPersistUnderBundleDerivedKeys / testDifferentBundleIdentifiersDoNotShareValues)
// CORE-349, CORE-350
func TestTrayPreferencesDefaultOnAndPersist(t *testing.T) {
	m, p := newPrefs()
	isTrue(t, p.ShowTrayItem() && p.KeepRunningInTray())
	p.SetShowTrayItem(false)
	eq(t, platform.GetBool(m, "org.dringg.phone.desktop.dev.pref.showTrayItem"), domain.Some(false))
	eq(t, optStr(m.GetString("org.dringg.phone.desktop.dev.pref.keepRunningInTray")), "None", "untouched stays unset")
	again := NewAppPreferences(m, devIdentity())
	isTrue(t, !again.ShowTrayItem() && again.KeepRunningInTray())
	again.SetKeepRunningInTray(false)
	isTrue(t, !NewAppPreferences(m, devIdentity()).KeepRunningInTray())
	isTrue(t, NewAppPreferences(m, platform.ProductionIdentity()).ShowTrayItem(), "other ids do not share values")
}

// Rust: settings.rs::pane_list (From SettingsTests.SettingsModelTests)
// CORE-333
func TestSettingsPaneList(t *testing.T) {
	eqSlice(t, AllSettingsPanes(), []SettingsPane{SettingsPaneAccounts, SettingsPaneAudio, SettingsPaneGeneral, SettingsPaneLogs})
	for _, p := range AllSettingsPanes() {
		isTrue(t, p.Title(en) != "")
	}
}

// Rust: settings.rs::defaults_to_general_unknown_falls_back_and_last_pane_persists
// CORE-334, CORE-351, CORE-352
func TestSettingsDefaultsToGeneralUnknownFallsBackAndLastPanePersists(t *testing.T) {
	m, p := newPrefs()
	eq(t, NewSettingsModel(p).Selected(), SettingsPaneGeneral)
	m.SetString("org.dringg.phone.desktop.dev.pref.settingsPane", "history")
	eq(t, NewSettingsModel(p).Selected(), SettingsPaneGeneral)
	NewSettingsModel(p).Select(SettingsPaneAudio)
	eq(t, optStr(m.GetString("org.dringg.phone.desktop.dev.pref.settingsPane")), "Some(audio)")
	eq(t, NewSettingsModel(p).Selected(), SettingsPaneAudio)
}

// Rust: settings.rs::show_selects_pane_and_editing_opens_accounts
// CORE-353, CORE-354
func TestSettingsShowSelectsPaneAndEditingOpensAccounts(t *testing.T) {
	_, p := newPrefs()
	m := NewSettingsModel(p)
	m.Select(SettingsPaneAudio)
	eq(t, m.Show(nonePane()), SettingsPaneAudio, "no pane given keeps the last one")
	eq(t, m.Show(somePane(SettingsPaneAccounts)), SettingsPaneAccounts)
	eq(t, m.ShowEditing(domain.UUIDFromUint64(5)), SettingsPaneAccounts)
	eq(t, m.TakeAccountToEdit(), domain.Some(domain.UUIDFromUint64(5)))
	eq(t, m.TakeAccountToEdit(), domain.None[domain.UUID]())
}

// Rust: settings.rs::main_window_has_dial_calls_history_and_contacts (From SettingsTests.NavigationTests)
// CORE-335, CORE-336, CORE-337
func TestMainWindowHasDialCallsHistoryAndContacts(t *testing.T) {
	eqSlice(t, AllAppTabs(), []AppTab{AppTabDial, AppTabCalls, AppTabHistory, AppTabContacts})
	var titles []string
	var keys []rune
	for _, tab := range AllAppTabs() {
		titles = append(titles, tab.Title(en))
		keys = append(keys, tab.ShortcutKey())
	}
	eqSlice(t, titles, []string{"Dial", "Calls", "History", "Contacts"})
	eqSlice(t, keys, []rune{'1', '2', '3', '4'}) // Mod+1 Dial, Mod+2 Calls, Mod+3 History, Mod+4 Contacts
	eq(t, rune(SettingsShortcutKey), ',')
	eq(t, rune(FocusDialShortcutKey), 'l')
}

// Rust: settings.rs::show_adding_selects_accounts_and_requests_the_form_once
// CORE-355
func TestShowAddingSelectsAccountsAndRequestsTheFormOnce(t *testing.T) {
	_, p := newPrefs()
	m := NewSettingsModel(p)
	isTrue(t, !m.TakeAddAccountRequest())
	eq(t, m.ShowAdding(), SettingsPaneAccounts)
	eq(t, m.Selected(), SettingsPaneAccounts)
	isTrue(t, m.TakeAddAccountRequest())
	isTrue(t, !m.TakeAddAccountRequest(), "taken once")
	eq(t, m.TakeAccountToEdit(), domain.None[domain.UUID]())
}

// Rust: settings.rs::add_account_opens_settings_on_accounts_without_touching_the_tab
// CORE-339, CORE-340, CORE-341, CORE-342
func TestAddAccountOpensSettingsOnAccountsWithoutTouchingTheTab(t *testing.T) {
	nav := Navigation{Tab: AppTabCalls}
	eq(t, nav.RequestAddAccount(), NavigationRequest{Kind: NavOpenSettings, Pane: somePane(SettingsPaneAccounts)})
	eq(t, nav.ShowSettings(nonePane()), NavigationRequest{Kind: NavOpenSettings})
	eq(t, nav.ShowSettings(somePane(SettingsPaneAudio)), NavigationRequest{Kind: NavOpenSettings, Pane: somePane(SettingsPaneAudio)})
	eq(t, nav.Tab, AppTabCalls, "the main window's tab is untouched")
	nav.FocusDialField()
	eq(t, nav.Tab, AppTabDial)
	eq(t, nav.DialFocusRequest, 1)
	eq(t, nav.EditAccount(domain.UUIDFromUint64(3)), NavigationRequest{Kind: NavEditAccount, Profile: domain.UUIDFromUint64(3)})
}

// new (no Rust test): CORE-333 stored ids and titles of the panes, CORE-334 exact matching.
func TestSettingsPaneIDsAndFromStored(t *testing.T) {
	var ids []string
	for _, p := range AllSettingsPanes() {
		ids = append(ids, p.ID())
	}
	eqSlice(t, ids, []string{"accounts", "audio", "general", "logs"})
	eqSlice(t, []string{SettingsPaneLogs.Title(en), SettingsPaneLogs.Title(fr)}, []string{"Diagnostics & About", "Diagnostic et à propos"})
	eq(t, SettingsPaneFromStored(domain.Some("logs")), SettingsPaneLogs)
	eqSlice(t, []string{SettingsPaneAccounts.Title(en), SettingsPaneAudio.Title(en), SettingsPaneGeneral.Title(en)}, []string{"Accounts", "Calling & Audio", "General"})
	eq(t, SettingsPaneFromStored(domain.Some("audio")), SettingsPaneAudio)
	eq(t, SettingsPaneFromStored(domain.Some("Audio")), SettingsPaneGeneral, "case-sensitive")
	eq(t, SettingsPaneFromStored(domain.None[string]()), SettingsPaneGeneral)
	isTrue(t, SettingsPaneAudio.Title(fr) != SettingsPaneAudio.Title(en) || SettingsPaneAccounts.Title(fr) != SettingsPaneAccounts.Title(en))
}

// new (no Rust test): CORE-338 the zero value of Navigation is the default; CORE-339 each FocusDialField increments.
func TestNavigationDefaultsAndFocusRequests(t *testing.T) {
	var nav Navigation
	eq(t, nav.Tab, AppTabDial)
	eq(t, nav.DialFocusRequest, 0)
	nav.FocusDialField()
	nav.FocusDialField()
	eq(t, nav.DialFocusRequest, 2)
}

// new (no Rust test): CORE-351 the settings pane preference; CORE-349 only exactly "true"/"false" are read as bools.
func TestAppPreferencesSettingsPaneAndMalformedBool(t *testing.T) {
	m, p := newPrefs()
	eq(t, p.SettingsPane(), SettingsPaneGeneral)
	p.SetSettingsPane(SettingsPaneAccounts)
	eq(t, p.SettingsPane(), SettingsPaneAccounts)
	m.SetString("org.dringg.phone.desktop.dev.pref.showTrayItem", "False")
	isTrue(t, p.ShowTrayItem(), "an unreadable bool is the default (on)")
}

// new: the zero SettingsModel works in memory; a zero or nil AppPreferences fails with a clear message.
func TestZeroValuesOfSettingsAndPreferences(t *testing.T) {
	var m SettingsModel
	eq(t, m.Selected(), SettingsPaneGeneral)
	eq(t, m.ShowAdding(), SettingsPaneAccounts)
	isTrue(t, m.TakeAddAccountRequest())
	eq(t, m.Show(domain.Some(SettingsPaneAudio)), SettingsPaneAudio)
	mustPanic := func(what string, f func()) {
		t.Helper()
		defer func() {
			r := recover()
			msg, _ := r.(string)
			isTrue(t, strings.Contains(msg, "NewAppPreferences") || strings.Contains(msg, "nil AppPreferences"), what, r)
		}()
		f()
	}
	mustPanic("zero", func() { (&AppPreferences{}).ShowTrayItem() })
	mustPanic("nil", func() { var p *AppPreferences; p.SetAppearance(AppearanceModeDark) })
	mustPanic("model", func() { NewSettingsModel(nil) })
}

// The voice visualizer preference: the default is the living blob and nothing is written until a choice; every choice round-trips
// under the identity-derived key; a missing, unknown or differently cased stored value reads as the living blob.
func TestVoiceVisualizerDefaultRoundTripAndFallback(t *testing.T) {
	m, p := newPrefs()
	eq(t, p.VoiceVisualizer(), VoiceVisualizerBlob)
	isTrue(t, m.IsEmpty())
	for _, v := range AllVoiceVisualizers() {
		p.SetVoiceVisualizer(v)
		eq(t, optStr(m.GetString("org.dringg.phone.desktop.dev.pref.voiceVisualizer")), "Some("+v.ID()+")")
		eq(t, NewAppPreferences(m, devIdentity()).VoiceVisualizer(), v)
	}
	eqSlice(t, func() []string {
		var ids []string
		for _, v := range AllVoiceVisualizers() {
			ids = append(ids, v.ID())
		}
		return ids
	}(), []string{"blob", "ripples", "halo", "off"})
	for _, bad := range []string{"", "sepia", "OFF", "Blob", "3", "none"} {
		m.SetString("org.dringg.phone.desktop.dev.pref.voiceVisualizer", bad)
		eq(t, p.VoiceVisualizer(), VoiceVisualizerBlob, "stored "+bad)
	}
	eq(t, VoiceVisualizerFromStored(domain.None[string]()), VoiceVisualizerBlob)
	eq(t, VoiceVisualizer(0), VoiceVisualizerBlob, "the zero value is the default")
	other := NewAppPreferences(m, platform.ProductionIdentity())
	eq(t, other.VoiceVisualizer(), VoiceVisualizerBlob, "other app ids do not share it")
}

// The custom ringtone preference: nothing stored reads as the built-in ringtone; a choice round-trips under the identity's
// keys with a sanitized, bounded display name; a reset drops both values; a name without a file is ignored.
func TestRingtonePreferenceRoundTripAndReset(t *testing.T) {
	m, p := newPrefs()
	file, name := p.Ringtone()
	eq(t, file+"|"+name, "|")
	isTrue(t, m.IsEmpty())
	if err := p.SetRingtone("ringtone-00.dat", "  My\u202e tune\n.wav "+strings.Repeat("x", 200)); err != nil {
		t.Fatal(err)
	}
	eq(t, optStr(m.GetString("org.dringg.phone.desktop.dev.pref.ringtoneFile")), "Some(ringtone-00.dat)")
	file, name = NewAppPreferences(m, devIdentity()).Ringtone()
	eq(t, file, "ringtone-00.dat")
	isTrue(t, strings.HasPrefix(name, "My tune") && len([]rune(name)) <= RingtoneNameMax+1 && !strings.ContainsAny(name, "\n\u202e"))
	if err := p.SetRingtone("", "ignored"); err != nil {
		t.Fatal(err)
	}
	file, name = p.Ringtone()
	eq(t, file+"|"+name, "|")
	m.SetString("org.dringg.phone.desktop.dev.pref.ringtoneName", "orphan")
	file, name = p.Ringtone()
	eq(t, file+"|"+name, "|")
}

// The key tones preference is on until the user turns it off, and round-trips under the identity-derived key.
func TestKeyTonesDefaultOnAndRoundTrip(t *testing.T) {
	m, p := newPrefs()
	isTrue(t, p.KeyTones())
	isTrue(t, m.IsEmpty())
	p.SetKeyTones(false)
	isTrue(t, !NewAppPreferences(m, devIdentity()).KeyTones())
	isTrue(t, m.GetString("org.dringg.phone.desktop.dev.pref.keyTones").IsSome())
	p.SetKeyTones(true)
	isTrue(t, NewAppPreferences(m, devIdentity()).KeyTones())
}

// The compact mode preference is off by default, writes nothing until toggled, round-trips under the identity-derived key,
// and does not leak to other app identities.
func TestCompactModeDefaultOffAndRoundTrip(t *testing.T) {
	m, p := newPrefs()
	isTrue(t, !p.CompactMode())
	isTrue(t, m.IsEmpty())
	p.SetCompactMode(true)
	eq(t, platform.GetBool(m, "org.dringg.phone.desktop.dev.pref.compactMode"), domain.Some(true))
	isTrue(t, NewAppPreferences(m, devIdentity()).CompactMode())
	isTrue(t, !NewAppPreferences(m, platform.ProductionIdentity()).CompactMode(), "other app ids do not share it")
	p.SetCompactMode(false)
	isTrue(t, !NewAppPreferences(m, devIdentity()).CompactMode())
	m.SetString("org.dringg.phone.desktop.dev.pref.compactMode", "True")
	isTrue(t, !p.CompactMode(), "malformed bool reads as default (off)")
}
