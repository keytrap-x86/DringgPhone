package present

import (
	"errors"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
)

// Settings window panes, main navigation, appearance and window preferences. Ported from `SettingsModel.swift`,
// `Navigation.swift`, `AppAppearance.swift` and `AppPreferences.swift` (Amendment 2026-11-14: dedicated settings
// window; panes General/Accounts/Audio; main navigation Dial, Calls, History) through Rust `presentation/settings.rs`.

// SettingsPane is a pane of the settings window, in order. Adding a pane = one case here. No placeholder panes.
type SettingsPane int

// SettingsPane values.
const (
	SettingsPaneGeneral SettingsPane = iota
	SettingsPaneAccounts
	SettingsPaneAudio
	// SettingsPaneLogs is the journal of what the app did (desktop-mygo only; no Rust counterpart).
	SettingsPaneLogs
)

// AllSettingsPanes lists the panes in unified display order: Accounts, Calling & Audio, General, Diagnostics & About.
func AllSettingsPanes() []SettingsPane {
	return []SettingsPane{SettingsPaneAccounts, SettingsPaneAudio, SettingsPaneGeneral, SettingsPaneLogs}
}

// ID is the stored, untranslated value (Rust `as_str`): "general", "accounts", "audio", "logs".
func (p SettingsPane) ID() string {
	switch p {
	case SettingsPaneAccounts:
		return "accounts"
	case SettingsPaneAudio:
		return "audio"
	case SettingsPaneLogs:
		return "logs"
	}
	return "general"
}

// Title is the translated title of the pane.
func (p SettingsPane) Title(loc i18n.Localizer) string {
	switch p {
	case SettingsPaneAccounts:
		return loc.T(i18n.SettingsAccounts)
	case SettingsPaneAudio:
		return i18n.SettingsCallingAudioTitle(loc.Language())
	case SettingsPaneLogs:
		return i18n.SettingsLogsTitle(loc.Language())
	}
	return loc.T(i18n.SettingsGeneral)
}

// SettingsPaneFromStored: an unknown or missing stored value opens General (exact, case-sensitive match).
func SettingsPaneFromStored(s domain.Option[string]) SettingsPane {
	if v, ok := s.Get(); ok {
		for _, p := range AllSettingsPanes() {
			if p.ID() == v {
				return p
			}
		}
	}
	return SettingsPaneGeneral
}

// AppTab is a section of the main window. Accounts, audio and app preferences live in the settings window.
type AppTab int

// AppTab values.
const (
	AppTabDial AppTab = iota
	AppTabCalls
	AppTabHistory
	AppTabContacts
)

// AllAppTabs lists the tabs in display order (Rust `AppTab::ALL`).
func AllAppTabs() []AppTab { return []AppTab{AppTabDial, AppTabCalls, AppTabHistory, AppTabContacts} }

// Title is the translated title of the tab.
func (t AppTab) Title(loc i18n.Localizer) string {
	switch t {
	case AppTabCalls:
		return loc.T(i18n.TabCalls)
	case AppTabHistory:
		return loc.T(i18n.TabHistory)
	case AppTabContacts:
		return loc.T(i18n.TabContacts)
	}
	return loc.T(i18n.TabDial)
}

// ShortcutKey is the digit of the shortcut: Mod+1 Dial, Mod+2 Calls, Mod+3 History, Mod+4 Contacts (Mod = Ctrl on
// Windows/Linux).
func (t AppTab) ShortcutKey() rune {
	switch t {
	case AppTabCalls:
		return '2'
	case AppTabHistory:
		return '3'
	case AppTabContacts:
		return '4'
	}
	return '1'
}

// Desktop shortcuts (spec amendment): Mod+, opens settings, Mod+L focuses the dial field.
const (
	SettingsShortcutKey  = ','
	FocusDialShortcutKey = 'l'
)

// NavigationRequestKind is the kind of a [NavigationRequest].
type NavigationRequestKind int

// NavigationRequestKind values.
const (
	// NavOpenSettings opens the settings window on Pane (absent: the last pane).
	NavOpenSettings NavigationRequestKind = iota
	// NavEditAccount opens Settings > Accounts with the editor of Profile.
	NavEditAccount
)

// NavigationRequest is what a navigation intent asks the GUI to do. Comparable.
type NavigationRequest struct {
	Kind NavigationRequestKind
	// Pane is only meaningful for NavOpenSettings.
	Pane domain.Option[SettingsPane]
	// Profile is only meaningful for NavEditAccount.
	Profile domain.UUID
}

// Navigation is which main tab is shown and which side effects navigation intents request. Pure; the zero value is
// the default (Dial tab, no focus request). Not safe for concurrent use.
type Navigation struct {
	Tab AppTab
	// DialFocusRequest is incremented to ask the dial field to take focus (Mod+L).
	DialFocusRequest uint64
}

// FocusDialField selects the Dial tab and asks the dial field to take focus.
func (n *Navigation) FocusDialField() {
	n.Tab = AppTabDial
	n.DialFocusRequest++
}

// ShowSettings asks to open the settings window (on pane when given).
func (n *Navigation) ShowSettings(pane domain.Option[SettingsPane]) NavigationRequest {
	return NavigationRequest{Kind: NavOpenSettings, Pane: pane}
}

// RequestAddAccount is the "Add account..." intent: settings on the Accounts pane. The main window's tab is untouched.
func (n *Navigation) RequestAddAccount() NavigationRequest {
	return NavigationRequest{Kind: NavOpenSettings, Pane: domain.Some(SettingsPaneAccounts)}
}

// EditAccount asks to edit a saved account.
func (n *Navigation) EditAccount(profile domain.UUID) NavigationRequest {
	return NavigationRequest{Kind: NavEditAccount, Profile: profile}
}

// AppearanceMode is the user's theme choice. System follows the OS. Stored as the raw string; anything unknown reads
// as System.
type AppearanceMode int

// AppearanceMode values.
const (
	AppearanceModeSystem AppearanceMode = iota
	AppearanceModeLight
	AppearanceModeDark
)

// AllAppearanceModes lists the modes in display order (Rust `AppearanceMode::ALL`).
func AllAppearanceModes() []AppearanceMode {
	return []AppearanceMode{AppearanceModeSystem, AppearanceModeLight, AppearanceModeDark}
}

// ID is the stored, untranslated value (Rust `as_str`): "system", "light", "dark".
func (m AppearanceMode) ID() string {
	switch m {
	case AppearanceModeLight:
		return "light"
	case AppearanceModeDark:
		return "dark"
	}
	return "system"
}

// Title is the translated title of the mode.
func (m AppearanceMode) Title(loc i18n.Localizer) string {
	switch m {
	case AppearanceModeLight:
		return loc.T(i18n.AppearanceLight)
	case AppearanceModeDark:
		return loc.T(i18n.AppearanceDark)
	}
	return loc.T(i18n.AppearanceSystem)
}

// AppearanceModeFromStored reads the stored raw value: exact, case-sensitive; missing or unknown is System.
func AppearanceModeFromStored(s domain.Option[string]) AppearanceMode {
	if v, ok := s.Get(); ok {
		for _, m := range AllAppearanceModes() {
			if m.ID() == v {
				return m
			}
		}
	}
	return AppearanceModeSystem
}

// VoiceVisualizer is the user's choice of the voice visualizer behind the avatar of a call whose media flows. Stored as the
// raw string; anything missing or unknown reads as the living blob, the default.
type VoiceVisualizer int

// VoiceVisualizer values (the order of the zero value is the default: the living blob).
const (
	VoiceVisualizerBlob VoiceVisualizer = iota
	VoiceVisualizerRipples
	VoiceVisualizerHalo
	VoiceVisualizerOff
)

// AllVoiceVisualizers lists the choices in display order.
func AllVoiceVisualizers() []VoiceVisualizer {
	return []VoiceVisualizer{VoiceVisualizerBlob, VoiceVisualizerRipples, VoiceVisualizerHalo, VoiceVisualizerOff}
}

// ID is the stored, untranslated value: "blob", "ripples", "halo", "off".
func (v VoiceVisualizer) ID() string {
	switch v {
	case VoiceVisualizerRipples:
		return "ripples"
	case VoiceVisualizerHalo:
		return "halo"
	case VoiceVisualizerOff:
		return "off"
	}
	return "blob"
}

// VoiceVisualizerFromStored reads the stored raw value: exact, case-sensitive; missing or unknown is the living blob.
func VoiceVisualizerFromStored(s domain.Option[string]) VoiceVisualizer {
	if raw, ok := s.Get(); ok {
		for _, v := range AllVoiceVisualizers() {
			if v.ID() == raw {
				return v
			}
		}
	}
	return VoiceVisualizerBlob
}

// ForcedScheme is the scheme to force app-wide; absent lets the OS decide.
func (m AppearanceMode) ForcedScheme() domain.Option[ColorScheme] {
	switch m {
	case AppearanceModeLight:
		return domain.Some(ColorSchemeLight)
	case AppearanceModeDark:
		return domain.Some(ColorSchemeDark)
	}
	return domain.None[ColorScheme]()
}

// Resolve is the scheme to use given what the OS currently prefers.
func (m AppearanceMode) Resolve(system ColorScheme) ColorScheme {
	return m.ForcedScheme().UnwrapOr(system)
}

// AppPreferences are the window/tray and appearance preferences plus the last settings pane, stored under
// identity-derived keys. Safe for concurrent use as far as the platform.Preferences is. Build it with
// [NewAppPreferences]: the zero value (and a nil pointer) has no store behind it, and every method panics with a clear
// message instead of a nil dereference.
type AppPreferences struct {
	prefs    platform.Preferences
	identity platform.AppIdentity
}

// Preference names (before identity namespacing, see platform.AppIdentity.PrefKey).
const (
	PrefShowTrayItem      = "showTrayItem"
	PrefKeepRunningInTray = "keepRunningInTray"
	PrefAppearance        = "appearance"
	PrefVoiceVisualizer   = "voiceVisualizer"
	// PrefKeyTones: play a short tone for each key while a number is dialled (pad or keyboard). Default on.
	PrefKeyTones     = "keyTones"
	PrefSettingsPane = "settingsPane"
	// PrefRingtoneFile is the name of the stored copy of the user's ringtone inside the app's ringtone folder (a name the
	// app generated, never a path of the user's); PrefRingtoneName is the name shown for it. Both empty or absent: the
	// built-in ringtone.
	PrefRingtoneFile = "ringtoneFile"
	PrefRingtoneName = "ringtoneName"
	// PrefAutoRecord: automatically start local WAV recording when a call becomes active. Default off.
	PrefAutoRecord = "autoRecord"
	// PrefRecordingFolder: custom folder for local WAV recordings; empty uses the default <DataDir>/recordings.
	PrefRecordingFolder = "recordingFolder"
	// PrefCompactMode: tighten padding, gaps, and row spacing across desktop screens. Default off.
	PrefCompactMode = "compactMode"
)

// NewAppPreferences binds the preferences store to an identity.
func NewAppPreferences(prefs platform.Preferences, identity platform.AppIdentity) *AppPreferences {
	return &AppPreferences{prefs: prefs, identity: identity}
}

func (p *AppPreferences) key(k string) string {
	if p == nil || p.prefs == nil {
		panic("present.AppPreferences: not constructed; use NewAppPreferences")
	}
	return p.identity.PrefKey(k)
}

func (p *AppPreferences) boolDefaultOn(k string) bool {
	key := p.key(k)
	return platform.GetBool(p.prefs, key).UnwrapOr(true)
}

// ShowTrayItem: show the tray item. Default on.
func (p *AppPreferences) ShowTrayItem() bool { return p.boolDefaultOn(PrefShowTrayItem) }

// SetShowTrayItem stores the choice.
func (p *AppPreferences) SetShowTrayItem(v bool) {
	key := p.key(PrefShowTrayItem)
	platform.SetBool(p.prefs, key, v)
}

// KeepRunningInTray: closing the window keeps the app (and its calls and registrations) running. Default on; Quit
// still quits.
func (p *AppPreferences) KeepRunningInTray() bool { return p.boolDefaultOn(PrefKeepRunningInTray) }

// SetKeepRunningInTray stores the choice.
func (p *AppPreferences) SetKeepRunningInTray(v bool) {
	key := p.key(PrefKeepRunningInTray)
	platform.SetBool(p.prefs, key, v)
}

// KeyTones: a short tone is played for each key (0-9, "*", "#") while the user dials a number. Default on.
func (p *AppPreferences) KeyTones() bool { return p.boolDefaultOn(PrefKeyTones) }

// SetKeyTones stores the choice.
func (p *AppPreferences) SetKeyTones(v bool) {
	key := p.key(PrefKeyTones)
	platform.SetBool(p.prefs, key, v)
}

// AutoRecord: automatically start local WAV recording when a call becomes active. Default off.
func (p *AppPreferences) AutoRecord() bool {
	return platform.GetBool(p.prefs, p.key(PrefAutoRecord)).UnwrapOr(false)
}

// SetAutoRecord stores the choice.
func (p *AppPreferences) SetAutoRecord(v bool) {
	platform.SetBool(p.prefs, p.key(PrefAutoRecord), v)
}

// CompactMode: tighten padding, gaps, and row spacing across desktop screens. Default off.
func (p *AppPreferences) CompactMode() bool {
	return platform.GetBool(p.prefs, p.key(PrefCompactMode)).UnwrapOr(false)
}

// SetCompactMode stores the choice.
func (p *AppPreferences) SetCompactMode(v bool) {
	platform.SetBool(p.prefs, p.key(PrefCompactMode), v)
}

// RecordingFolder returns the user's custom recordings directory, or "" for the default folder.
func (p *AppPreferences) RecordingFolder() string {
	return p.prefs.GetString(p.key(PrefRecordingFolder)).UnwrapOr("")
}

// SetRecordingFolder stores a custom recordings directory, or clears it when empty.
func (p *AppPreferences) SetRecordingFolder(dir string) {
	key := p.key(PrefRecordingFolder)
	if dir == "" {
		p.prefs.Remove(key)
		return
	}
	p.prefs.SetString(key, dir)
}

// Appearance is the stored theme choice (System when unset or unknown).
func (p *AppPreferences) Appearance() AppearanceMode {
	key := p.key(PrefAppearance)
	return AppearanceModeFromStored(p.prefs.GetString(key))
}

// SetAppearance stores the raw value.
func (p *AppPreferences) SetAppearance(m AppearanceMode) {
	key := p.key(PrefAppearance)
	p.prefs.SetString(key, m.ID())
}

// VoiceVisualizer is the stored voice visualizer style (the living blob when unset or unknown).
func (p *AppPreferences) VoiceVisualizer() VoiceVisualizer {
	return VoiceVisualizerFromStored(p.prefs.GetString(p.key(PrefVoiceVisualizer)))
}

// SetVoiceVisualizer stores the choice.
func (p *AppPreferences) SetVoiceVisualizer(v VoiceVisualizer) {
	p.prefs.SetString(p.key(PrefVoiceVisualizer), v.ID())
}

// RingtoneNameMax is the longest display name kept for a custom ringtone (characters, before the ellipsis of a cut name).
const RingtoneNameMax = 80

// Ringtone is the stored custom ringtone: the name of its copy in the app's ringtone folder and the name to show for it.
// file is "" when the built-in ringtone is chosen (nothing stored, or a reset). The values come from a file the user can
// edit: the caller must treat file as untrusted (the ringtone store refuses anything but a name it generated); name is
// sanitized here.
func (p *AppPreferences) Ringtone() (file, name string) {
	file = p.prefs.GetString(p.key(PrefRingtoneFile)).UnwrapOr("")
	if file == "" {
		return "", ""
	}
	return file, Sanitize(p.prefs.GetString(p.key(PrefRingtoneName)).UnwrapOr(""), RingtoneNameMax)
}

// SetRingtone stores the custom ringtone (file "": back to the built-in one, the name is dropped too) and reports whether
// it was stored: a caller must not delete the previous file when it was not. The name is written before the file, so a
// failure between the two leaves the previous file in force. A store without durable backing (in memory) just keeps it.
func (p *AppPreferences) SetRingtone(file, name string) error {
	if file == "" {
		name = ""
	}
	set := func(k, v string) error {
		err := p.prefs.TrySetString(p.key(k), v)
		if errors.Is(err, platform.ErrDurablePreferencesUnavailable) {
			p.prefs.SetString(p.key(k), v)
			return nil
		}
		return err
	}
	if err := set(PrefRingtoneName, Sanitize(name, RingtoneNameMax)); err != nil {
		return err
	}
	return set(PrefRingtoneFile, file)
}

// SettingsPane is the stored last pane (General when unset or unknown).
func (p *AppPreferences) SettingsPane() SettingsPane {
	key := p.key(PrefSettingsPane)
	return SettingsPaneFromStored(p.prefs.GetString(key))
}

// SetSettingsPane stores the pane.
func (p *AppPreferences) SetSettingsPane(pane SettingsPane) {
	key := p.key(PrefSettingsPane)
	p.prefs.SetString(key, pane.ID())
}

// SettingsModel is which settings pane is selected (persisted, so the window reopens where it was) and the pending
// "edit this account". Not safe for concurrent use (UI thread). The zero value is usable and keeps the selection in
// memory only (General, nothing persisted); [NewSettingsModel] persists it.
type SettingsModel struct {
	prefs    *AppPreferences
	selected SettingsPane
	// accountToEdit is set by ShowEditing; the Accounts pane opens the editor for this account and clears it with
	// TakeAccountToEdit.
	accountToEdit domain.Option[domain.UUID]
	// addAccountRequested is set by ShowAdding: the Accounts pane opens an empty "Add account" form and clears it
	// with TakeAddAccountRequest.
	addAccountRequested bool
}

// NewSettingsModel loads the persisted pane.
func NewSettingsModel(prefs *AppPreferences) *SettingsModel {
	if prefs == nil {
		panic("present.NewSettingsModel: nil AppPreferences")
	}
	return &SettingsModel{prefs: prefs, selected: prefs.SettingsPane()}
}

// Selected is the selected pane.
func (m *SettingsModel) Selected() SettingsPane { return m.selected }

// Select selects and persists a pane.
func (m *SettingsModel) Select(p SettingsPane) {
	m.selected = p
	if m.prefs != nil {
		m.prefs.SetSettingsPane(p)
	}
}

// Show returns the pane to show when the window opens: pane when given (and selected), otherwise the last selected one.
func (m *SettingsModel) Show(pane domain.Option[SettingsPane]) SettingsPane {
	if p, ok := pane.Get(); ok {
		m.Select(p)
	}
	return m.selected
}

// ShowEditing opens Settings > Accounts with the editor of the saved account profile.
func (m *SettingsModel) ShowEditing(profile domain.UUID) SettingsPane {
	m.Select(SettingsPaneAccounts)
	m.accountToEdit = domain.Some(profile)
	return m.selected
}

// ShowAdding opens Settings > Accounts with an empty "Add account" form (the Dial empty state's "Add account...").
func (m *SettingsModel) ShowAdding() SettingsPane {
	m.Select(SettingsPaneAccounts)
	m.addAccountRequested = true
	return m.selected
}

// TakeAddAccountRequest is true once after ShowAdding.
func (m *SettingsModel) TakeAddAccountRequest() bool {
	v := m.addAccountRequested
	m.addAccountRequested = false
	return v
}

// TakeAccountToEdit returns the pending account once, then nothing.
func (m *SettingsModel) TakeAccountToEdit() domain.Option[domain.UUID] {
	v := m.accountToEdit
	m.accountToEdit = domain.None[domain.UUID]()
	return v
}
