//! Settings window panes, main navigation, appearance and window preferences. Ported from `SettingsModel.swift`,
//! `Navigation.swift`, `AppAppearance.swift` and `AppPreferences.swift` (Amendment 2026-11-14: dedicated settings
//! window; panes General/Accounts/Audio; main navigation Dial, Calls, History).

use crate::domain::Uuid;
use crate::i18n::{t, Msg};
use crate::platform::{AppIdentity, Preferences};
use std::sync::Arc;

/// The panes of the settings window, in order. Adding a pane = one case here. No placeholder panes.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum SettingsPane {
    General,
    Accounts,
    Audio,
}

impl SettingsPane {
    pub const ALL: [SettingsPane; 3] = [Self::General, Self::Accounts, Self::Audio];
    pub fn as_str(self) -> &'static str {
        match self {
            Self::General => "general",
            Self::Accounts => "accounts",
            Self::Audio => "audio",
        }
    }
    pub fn title(self) -> String {
        t(match self {
            Self::General => Msg::SettingsGeneral,
            Self::Accounts => Msg::SettingsAccounts,
            Self::Audio => Msg::SettingsAudio,
        })
    }
    /// An unknown or missing stored value opens General.
    pub fn from_stored(s: Option<&str>) -> SettingsPane {
        Self::ALL.into_iter().find(|p| Some(p.as_str()) == s).unwrap_or(Self::General)
    }
}

/// Sections of the main window. Accounts, audio and app preferences live in the settings window.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum AppTab {
    Dial,
    Calls,
    History,
    Contacts,
}

impl AppTab {
    pub const ALL: [AppTab; 4] = [Self::Dial, Self::Calls, Self::History, Self::Contacts];
    pub fn title(self) -> String {
        t(match self {
            Self::Dial => Msg::TabDial,
            Self::Calls => Msg::TabCalls,
            Self::History => Msg::TabHistory,
            Self::Contacts => Msg::TabContacts,
        })
    }
    /// The digit of the shortcut: Mod+1 Dial, Mod+2 Calls, Mod+3 History (Mod = Ctrl on Windows/Linux).
    pub fn shortcut_key(self) -> char {
        match self {
            Self::Dial => '1',
            Self::Calls => '2',
            Self::History => '3',
            Self::Contacts => '4',
        }
    }
}

/// Desktop shortcuts (spec amendment): `Mod+,` opens settings, `Mod+L` focuses the dial field.
pub const SETTINGS_SHORTCUT_KEY: char = ',';
pub const FOCUS_DIAL_SHORTCUT_KEY: char = 'l';

/// What a navigation intent asks the GUI to do.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum NavigationRequest {
    OpenSettings(Option<SettingsPane>),
    EditAccount(Uuid),
}

/// Which main tab is shown and which side effects navigation intents request. Pure.
#[derive(Debug)]
pub struct Navigation {
    pub tab: AppTab,
    /// Incremented to ask the dial field to take focus (Mod+L).
    pub dial_focus_request: u64,
}

impl Default for Navigation {
    fn default() -> Self {
        Navigation { tab: AppTab::Dial, dial_focus_request: 0 }
    }
}

impl Navigation {
    pub fn focus_dial_field(&mut self) {
        self.tab = AppTab::Dial;
        self.dial_focus_request += 1;
    }
    pub fn show_settings(&self, pane: Option<SettingsPane>) -> NavigationRequest {
        NavigationRequest::OpenSettings(pane)
    }
    /// The "Add account..." intent: settings on the Accounts pane. The main window's tab is untouched.
    pub fn request_add_account(&self) -> NavigationRequest {
        NavigationRequest::OpenSettings(Some(SettingsPane::Accounts))
    }
    pub fn edit_account(&self, profile: Uuid) -> NavigationRequest {
        NavigationRequest::EditAccount(profile)
    }
}

/// The user's theme choice. `System` follows the OS. Stored as the raw string; anything unknown reads as `System`.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum AppearanceMode {
    System,
    Light,
    Dark,
}

impl AppearanceMode {
    pub const ALL: [AppearanceMode; 3] = [Self::System, Self::Light, Self::Dark];
    pub fn as_str(self) -> &'static str {
        match self {
            Self::System => "system",
            Self::Light => "light",
            Self::Dark => "dark",
        }
    }
    pub fn title(self) -> String {
        t(match self {
            Self::System => Msg::AppearanceSystem,
            Self::Light => Msg::AppearanceLight,
            Self::Dark => Msg::AppearanceDark,
        })
    }
    pub fn from_stored(s: Option<&str>) -> AppearanceMode {
        Self::ALL.into_iter().find(|m| Some(m.as_str()) == s).unwrap_or(Self::System)
    }
    /// The scheme to force app-wide; `None` lets the OS decide.
    pub fn forced_scheme(self) -> Option<crate::design::ColorScheme> {
        match self {
            Self::System => None,
            Self::Light => Some(crate::design::ColorScheme::Light),
            Self::Dark => Some(crate::design::ColorScheme::Dark),
        }
    }
    /// The scheme to use given what the OS currently prefers.
    pub fn resolve(self, system: crate::design::ColorScheme) -> crate::design::ColorScheme {
        self.forced_scheme().unwrap_or(system)
    }
}

/// Window/tray and appearance preferences plus the last settings pane, stored under identity-derived keys.
pub struct AppPreferences {
    prefs: Arc<dyn Preferences>,
    identity: AppIdentity,
}

impl AppPreferences {
    pub const SHOW_TRAY_ITEM: &'static str = "showTrayItem";
    pub const KEEP_RUNNING_IN_TRAY: &'static str = "keepRunningInTray";
    pub const APPEARANCE: &'static str = "appearance";
    pub const SETTINGS_PANE: &'static str = "settingsPane";

    pub fn new(prefs: Arc<dyn Preferences>, identity: AppIdentity) -> Self {
        AppPreferences { prefs, identity }
    }
    fn key(&self, k: &str) -> String {
        self.identity.pref_key(k)
    }
    fn bool_default_on(&self, k: &str) -> bool {
        self.prefs.get_bool(&self.key(k)).unwrap_or(true)
    }
    /// Show the tray item. Default on.
    pub fn show_tray_item(&self) -> bool {
        self.bool_default_on(Self::SHOW_TRAY_ITEM)
    }
    pub fn set_show_tray_item(&self, v: bool) {
        self.prefs.set_bool(&self.key(Self::SHOW_TRAY_ITEM), v);
    }
    /// Closing the window keeps the app (and its calls and registrations) running. Default on; Quit still quits.
    pub fn keep_running_in_tray(&self) -> bool {
        self.bool_default_on(Self::KEEP_RUNNING_IN_TRAY)
    }
    pub fn set_keep_running_in_tray(&self, v: bool) {
        self.prefs.set_bool(&self.key(Self::KEEP_RUNNING_IN_TRAY), v);
    }
    pub fn appearance(&self) -> AppearanceMode {
        AppearanceMode::from_stored(self.prefs.get_string(&self.key(Self::APPEARANCE)).as_deref())
    }
    pub fn set_appearance(&self, m: AppearanceMode) {
        self.prefs.set_string(&self.key(Self::APPEARANCE), m.as_str());
    }
    pub fn settings_pane(&self) -> SettingsPane {
        SettingsPane::from_stored(self.prefs.get_string(&self.key(Self::SETTINGS_PANE)).as_deref())
    }
    pub fn set_settings_pane(&self, p: SettingsPane) {
        self.prefs.set_string(&self.key(Self::SETTINGS_PANE), p.as_str());
    }
}

/// Which settings pane is selected (persisted, so the window reopens where it was) and the pending "edit this account".
pub struct SettingsModel {
    prefs: Arc<AppPreferences>,
    selected: SettingsPane,
    /// Set by `show_editing`; the Accounts pane opens the editor for this account and clears it with `take_account_to_edit`.
    account_to_edit: Option<Uuid>,
    /// Set by `show_adding`: the Accounts pane opens an empty "Add account" form and clears it with
    /// `take_add_account_request`.
    add_account_requested: bool,
}

impl SettingsModel {
    pub fn new(prefs: Arc<AppPreferences>) -> Self {
        let selected = prefs.settings_pane();
        SettingsModel { prefs, selected, account_to_edit: None, add_account_requested: false }
    }
    pub fn selected(&self) -> SettingsPane {
        self.selected
    }
    pub fn select(&mut self, p: SettingsPane) {
        self.selected = p;
        self.prefs.set_settings_pane(p);
    }
    /// Pane to show when the window opens: `pane` when given, otherwise the last selected one.
    pub fn show(&mut self, pane: Option<SettingsPane>) -> SettingsPane {
        if let Some(p) = pane {
            self.select(p);
        }
        self.selected
    }
    /// Opens Settings > Accounts with the editor of the saved account `profile`.
    pub fn show_editing(&mut self, profile: Uuid) -> SettingsPane {
        self.select(SettingsPane::Accounts);
        self.account_to_edit = Some(profile);
        self.selected
    }
    /// Opens Settings > Accounts with an empty "Add account" form (the Dial empty state's "Add account...").
    pub fn show_adding(&mut self) -> SettingsPane {
        self.select(SettingsPane::Accounts);
        self.add_account_requested = true;
        self.selected
    }
    /// `true` once after `show_adding`.
    pub fn take_add_account_request(&mut self) -> bool {
        std::mem::take(&mut self.add_account_requested)
    }
    pub fn take_account_to_edit(&mut self) -> Option<Uuid> {
        self.account_to_edit.take()
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::design::ColorScheme;
    use crate::platform::InMemoryPreferences;

    fn dev() -> AppIdentity {
        AppIdentity::new(Some("org.dringg.phone.desktop.dev"))
    }
    fn prefs() -> (Arc<InMemoryPreferences>, AppPreferences) {
        let m = Arc::new(InMemoryPreferences::new());
        (m.clone(), AppPreferences::new(m, dev()))
    }

    // From SettingsTests.AppearanceTests.testDefaultIsSystem.
    #[test]
    fn default_is_system_and_nothing_written_until_chosen() {
        let (m, p) = prefs();
        assert_eq!(p.appearance(), AppearanceMode::System);
        assert!(m.is_empty());
    }

    #[test]
    fn appearance_round_trip_under_identity_derived_key() {
        let (m, p) = prefs();
        for mode in AppearanceMode::ALL {
            p.set_appearance(mode);
            assert_eq!(m.get_string("org.dringg.phone.desktop.dev.pref.appearance").as_deref(), Some(mode.as_str()));
            assert_eq!(AppPreferences::new(m.clone(), dev()).appearance(), mode);
        }
        let other = AppPreferences::new(m, AppIdentity::production());
        assert_eq!(other.appearance(), AppearanceMode::System, "other app ids do not share it");
    }

    #[test]
    fn unknown_stored_value_is_system() {
        let (m, p) = prefs();
        m.set_string("org.dringg.phone.desktop.dev.pref.appearance", "sepia");
        assert_eq!(p.appearance(), AppearanceMode::System);
        m.set_string("org.dringg.phone.desktop.dev.pref.appearance", "3");
        assert_eq!(p.appearance(), AppearanceMode::System);
        assert_eq!(AppearanceMode::from_stored(None), AppearanceMode::System);
        assert_eq!(AppearanceMode::from_stored(Some("DARK")), AppearanceMode::System, "case-sensitive raw values");
    }

    #[test]
    fn appearance_mapping() {
        assert_eq!(AppearanceMode::System.forced_scheme(), None);
        assert_eq!(AppearanceMode::Light.forced_scheme(), Some(ColorScheme::Light));
        assert_eq!(AppearanceMode::Dark.forced_scheme(), Some(ColorScheme::Dark));
        assert_eq!(AppearanceMode::System.resolve(ColorScheme::Dark), ColorScheme::Dark);
        assert_eq!(AppearanceMode::Light.resolve(ColorScheme::Dark), ColorScheme::Light);
        let titles: Vec<_> = AppearanceMode::ALL.iter().map(|m| m.title()).collect();
        assert_eq!(titles, ["System", "Light", "Dark"]);
    }

    // From MenuBarTests.testDefaultsAreOnAndPersistUnderBundleDerivedKeys / testDifferentBundleIdentifiersDoNotShareValues.
    #[test]
    fn tray_preferences_default_on_and_persist() {
        let (m, p) = prefs();
        assert!(p.show_tray_item() && p.keep_running_in_tray());
        p.set_show_tray_item(false);
        assert_eq!(m.get_bool("org.dringg.phone.desktop.dev.pref.showTrayItem"), Some(false));
        assert_eq!(m.get_string("org.dringg.phone.desktop.dev.pref.keepRunningInTray"), None, "untouched stays unset");
        let again = AppPreferences::new(m.clone(), dev());
        assert!(!again.show_tray_item() && again.keep_running_in_tray());
        again.set_keep_running_in_tray(false);
        assert!(!AppPreferences::new(m.clone(), dev()).keep_running_in_tray());
        assert!(AppPreferences::new(m, AppIdentity::production()).show_tray_item(), "other ids do not share values");
    }

    // From SettingsTests.SettingsModelTests.
    #[test]
    fn pane_list() {
        assert_eq!(SettingsPane::ALL, [SettingsPane::General, SettingsPane::Accounts, SettingsPane::Audio]);
        assert!(SettingsPane::ALL.iter().all(|p| !p.title().is_empty()));
    }

    #[test]
    fn defaults_to_general_unknown_falls_back_and_last_pane_persists() {
        let (m, p) = prefs();
        let p = Arc::new(p);
        assert_eq!(SettingsModel::new(p.clone()).selected(), SettingsPane::General);
        m.set_string("org.dringg.phone.desktop.dev.pref.settingsPane", "history");
        assert_eq!(SettingsModel::new(p.clone()).selected(), SettingsPane::General);
        SettingsModel::new(p.clone()).select(SettingsPane::Audio);
        assert_eq!(m.get_string("org.dringg.phone.desktop.dev.pref.settingsPane").as_deref(), Some("audio"));
        assert_eq!(SettingsModel::new(p).selected(), SettingsPane::Audio);
    }

    #[test]
    fn show_selects_pane_and_editing_opens_accounts() {
        let (_, p) = prefs();
        let mut m = SettingsModel::new(Arc::new(p));
        m.select(SettingsPane::Audio);
        assert_eq!(m.show(None), SettingsPane::Audio, "no pane given keeps the last one");
        assert_eq!(m.show(Some(SettingsPane::Accounts)), SettingsPane::Accounts);
        assert_eq!(m.show_editing(Uuid(5)), SettingsPane::Accounts);
        assert_eq!(m.take_account_to_edit(), Some(Uuid(5)));
        assert_eq!(m.take_account_to_edit(), None);
    }

    // From SettingsTests.NavigationTests.
    #[test]
    fn main_window_has_dial_calls_history_and_contacts() {
        assert_eq!(AppTab::ALL, [AppTab::Dial, AppTab::Calls, AppTab::History, AppTab::Contacts]);
        let titles: Vec<_> = AppTab::ALL.iter().map(|t| t.title()).collect();
        assert_eq!(titles, ["Dial", "Calls", "History", "Contacts"]);
        let keys: Vec<_> = AppTab::ALL.iter().map(|t| t.shortcut_key()).collect();
        assert_eq!(keys, ['1', '2', '3', '4'], "Mod+1 Dial, Mod+2 Calls, Mod+3 History, Mod+4 Contacts");
        assert_eq!((SETTINGS_SHORTCUT_KEY, FOCUS_DIAL_SHORTCUT_KEY), (',', 'l'));
    }

    #[test]
    fn show_adding_selects_accounts_and_requests_the_form_once() {
        let (_, p) = prefs();
        let mut m = SettingsModel::new(Arc::new(p));
        assert!(!m.take_add_account_request());
        assert_eq!(m.show_adding(), SettingsPane::Accounts);
        assert_eq!(m.selected(), SettingsPane::Accounts);
        assert!(m.take_add_account_request());
        assert!(!m.take_add_account_request(), "taken once");
        assert_eq!(m.take_account_to_edit(), None);
    }

    #[test]
    fn add_account_opens_settings_on_accounts_without_touching_the_tab() {
        let mut nav = Navigation { tab: AppTab::Calls, ..Navigation::default() };
        assert_eq!(nav.request_add_account(), NavigationRequest::OpenSettings(Some(SettingsPane::Accounts)));
        assert_eq!(nav.show_settings(None), NavigationRequest::OpenSettings(None));
        assert_eq!(nav.show_settings(Some(SettingsPane::Audio)), NavigationRequest::OpenSettings(Some(SettingsPane::Audio)));
        assert_eq!(nav.tab, AppTab::Calls, "the main window's tab is untouched");
        nav.focus_dial_field();
        assert_eq!((nav.tab, nav.dial_focus_request), (AppTab::Dial, 1));
        assert_eq!(nav.edit_account(Uuid(3)), NavigationRequest::EditAccount(Uuid(3)));
    }
}
