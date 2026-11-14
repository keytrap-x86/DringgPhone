//! Aggregate state of the tray/menu-bar icon and the menu as data. Ported from `MenuBarState.swift` and
//! `MenuBarModel.swift`.

use super::registration::registration_presentation;
use super::text::{caller_name_from_uri, sanitize_default};
use crate::domain::*;
use crate::state::{AccountProfile, AppState};

/// Aggregate state shown by the tray icon. Priority, highest first: incoming, in call, some failed, no accounts,
/// connecting, all registered.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum TrayState {
    NoAccounts,
    AllRegistered,
    Connecting,
    SomeFailed,
    InCall,
    Incoming,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum AccountHealth {
    Registered,
    Pending,
    Failed,
}

impl TrayState {
    pub const ALL: [TrayState; 6] =
        [Self::NoAccounts, Self::AllRegistered, Self::Connecting, Self::SomeFailed, Self::InCall, Self::Incoming];

    pub fn compute_from(accounts: &[AccountHealth], has_incoming_call: bool, has_live_call: bool) -> TrayState {
        if has_incoming_call {
            TrayState::Incoming
        } else if has_live_call {
            TrayState::InCall
        } else if accounts.is_empty() {
            TrayState::NoAccounts
        } else if accounts.contains(&AccountHealth::Failed) {
            TrayState::SomeFailed
        } else if accounts.contains(&AccountHealth::Pending) {
            TrayState::Connecting
        } else {
            TrayState::AllRegistered
        }
    }

    /// From the app state. Disabled accounts are ignored (not registering is what the user asked for); an account that is
    /// saved but not known to the engine (password required, engine error) counts as failed.
    pub fn compute(state: &AppState) -> TrayState {
        let health = |r: RegistrationState| match r {
            RegistrationState::Registered => AccountHealth::Registered,
            RegistrationState::Failed => AccountHealth::Failed,
            _ => AccountHealth::Pending,
        };
        let mut healths = Vec::new();
        if state.profiles.is_empty() {
            healths.extend(state.accounts.values().map(|a| health(a.registration)));
        } else {
            for p in state.profiles.iter().filter(|p| p.settings.enabled) {
                if p.password_required || p.engine_error.is_some() {
                    healths.push(AccountHealth::Failed);
                    continue;
                }
                match p.engine_id.and_then(|id| state.accounts.get(&id)) {
                    Some(a) => healths.push(health(a.registration)),
                    None => healths.push(AccountHealth::Pending),
                }
            }
        }
        let live: Vec<&CallInfo> = state.calls.values().filter(|c| !c.is_ended()).collect();
        Self::compute_from(&healths, live.iter().any(|c| c.state == CallState::Incoming), !live.is_empty())
    }

    /// Stable icon id for the GUI's tray icon set (distinct per state).
    pub fn icon_name(self) -> &'static str {
        match self {
            Self::NoAccounts => "tray-no-accounts",
            Self::AllRegistered => "tray-registered",
            Self::Connecting => "tray-connecting",
            Self::SomeFailed => "tray-failed",
            Self::InCall => "tray-in-call",
            Self::Incoming => "tray-incoming",
        }
    }

    /// Tooltip / screen-reader text (the icon is never the only carrier of the state).
    pub fn accessibility_description(self) -> &'static str {
        match self {
            Self::NoAccounts => "Dringg Phone: no accounts",
            Self::AllRegistered => "Dringg Phone: registered",
            Self::Connecting => "Dringg Phone: registering",
            Self::SomeFailed => "Dringg Phone: an account is not registered",
            Self::InCall => "Dringg Phone: in a call",
            Self::Incoming => "Dringg Phone: incoming call",
        }
    }
}

/// Quit asks for confirmation while a call is live.
pub struct QuitPolicy;

impl QuitPolicy {
    pub fn live_call_count(state: &AppState) -> usize {
        state.calls.values().filter(|c| !c.is_ended()).count()
    }
    pub fn needs_confirmation(state: &AppState) -> bool {
        Self::live_call_count(state) > 0
    }
    /// The confirmation shown before quitting with `live` calls: (message, destructive button title).
    pub fn confirmation(live: usize) -> (String, &'static str) {
        let calls = if live == 1 { "1 call".to_string() } else { format!("{live} calls") };
        (format!("Quit Dringg Phone? {calls} will be ended."), "End calls and quit")
    }
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum MenuItem {
    Header(String),
    Account { title: String, status: String },
    Call { id: CallId, title: String, status: String, action_title: &'static str },
    Info(String),
    Separator,
    ShowWindow,
    Settings,
    Quit,
}

pub fn menu_items(state: &AppState) -> Vec<MenuItem> {
    let mut items = vec![MenuItem::Header("Accounts".into())];
    let pill = |a: &crate::state::AccountState| {
        registration_presentation(a.registration, a.last_sip_status, &a.last_reason, state.network).text
    };
    if state.profiles.is_empty() && state.accounts.is_empty() {
        items.push(MenuItem::Info("No accounts".into()));
    } else if state.profiles.is_empty() {
        for a in state.accounts.values() {
            let title = a.config.as_ref().map(|c| c.title()).unwrap_or_else(|| format!("Account {}", a.id.0));
            items.push(MenuItem::Account { title: sanitize_default(&title), status: pill(a) });
        }
    } else {
        for p in &state.profiles {
            items.push(MenuItem::Account { title: sanitize_default(&p.settings.title()), status: profile_status(p, state) });
        }
    }
    let live: Vec<&CallInfo> = state.call_list().into_iter().filter(|c| !c.is_ended()).collect();
    if !live.is_empty() {
        items.push(MenuItem::Separator);
        items.push(MenuItem::Header("Calls".into()));
        for c in live {
            items.push(MenuItem::Call {
                id: c.id,
                title: caller_name_from_uri(&c.remote_uri),
                status: super::state_view::call_presentation(&c.presentation_input()).text,
                action_title: if c.state == CallState::Incoming { "Decline" } else { "Hang Up" },
            });
        }
    }
    items.extend([MenuItem::Separator, MenuItem::ShowWindow, MenuItem::Settings, MenuItem::Quit]);
    items
}

fn profile_status(p: &AccountProfile, state: &AppState) -> String {
    if !p.settings.enabled {
        return "Disabled".into();
    }
    if p.password_required {
        return "Password required".into();
    }
    if p.engine_error.is_some() {
        return "Error".into();
    }
    match state.registration_of(p) {
        None => "Not started".into(),
        Some(a) => registration_presentation(a.registration, a.last_sip_status, &a.last_reason, state.network).text,
    }
}

/// Badge text (taskbar/dock): the number of missed calls, none when there are none.
pub fn badge_label(missed_count: usize) -> Option<String> {
    (missed_count > 0).then(|| missed_count.to_string())
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::platform::NetworkStatus;
    use crate::reducer::reduce;

    const T0: Timestamp = Timestamp(1_000_000);
    const ACC: AccountId = AccountId(1);
    use AccountHealth::*;

    // From MenuBarTests.MenuBarStateTests.testAggregateTable.
    #[test]
    fn aggregate_table() {
        let rows: Vec<(&str, Vec<AccountHealth>, bool, bool, TrayState)> = vec![
            ("no accounts", vec![], false, false, TrayState::NoAccounts),
            ("all registered", vec![Registered, Registered], false, false, TrayState::AllRegistered),
            ("one account registered", vec![Registered], false, false, TrayState::AllRegistered),
            ("some pending", vec![Registered, Pending], false, false, TrayState::Connecting),
            ("failed beats pending", vec![Pending, Failed], false, false, TrayState::SomeFailed),
            ("one failed", vec![Registered, Failed], false, false, TrayState::SomeFailed),
            ("in call", vec![Registered], false, true, TrayState::InCall),
            ("in call beats failed", vec![Failed], false, true, TrayState::InCall),
            ("in call with no accounts", vec![], false, true, TrayState::InCall),
            ("incoming", vec![Registered], true, true, TrayState::Incoming),
            ("incoming beats everything", vec![Failed, Pending], true, true, TrayState::Incoming),
        ];
        for (name, accounts, incoming, live, expected) in rows {
            assert_eq!(TrayState::compute_from(&accounts, incoming, live), expected, "{name}");
        }
    }

    #[test]
    fn every_state_has_a_distinct_icon_and_a_description() {
        let mut names: Vec<_> = TrayState::ALL.iter().map(|s| s.icon_name()).collect();
        names.sort();
        names.dedup();
        assert_eq!(names.len(), TrayState::ALL.len(), "distinct icons");
        assert!(TrayState::ALL.iter().all(|s| !s.accessibility_description().is_empty()));
    }

    fn stored(id: u128, enabled: bool) -> StoredAccount {
        let mut s = StoredAccount::new(Uuid(id), "1003", "pbx");
        s.enabled = enabled;
        s
    }
    fn reg(state: RegistrationState, status: i32) -> Event {
        Event::Registration { account: ACC, state, sip_status: status, reason: String::new() }
    }
    fn call_ev(id: i32, st: CallState, dir: CallDirection, uri: &str) -> Event {
        Event::CallState { call: CallId(id), account: ACC, state: st, direction: dir, remote_uri: uri.into(), sip_status: 0, reason: String::new() }
    }

    // From testFromStateUsesProfilesAndIgnoresDisabled.
    #[test]
    fn from_state_uses_profiles_and_ignores_disabled() {
        let mut s = AppState::new();
        s.profile_upserted(AccountProfile::with_engine(stored(1, true), ACC));
        s.profile_upserted(AccountProfile::new(stored(2, false)));
        s = reduce(&s, &reg(RegistrationState::Registered, 200), T0);
        assert_eq!(TrayState::compute(&s), TrayState::AllRegistered);
        let mut pw = AccountProfile::new(stored(3, true));
        pw.password_required = true;
        s.profile_upserted(pw);
        assert_eq!(TrayState::compute(&s), TrayState::SomeFailed, "password required counts as not registered");
    }

    // From testFromStateWithoutProfilesUsesEngineAccounts.
    #[test]
    fn from_state_without_profiles_uses_engine_accounts() {
        let mut s = reduce(&AppState::new(), &reg(RegistrationState::Failed, 403), T0);
        assert_eq!(TrayState::compute(&s), TrayState::SomeFailed);
        s = reduce(&s, &call_ev(1, CallState::Incoming, CallDirection::Incoming, "sip:a@b"), T0);
        assert_eq!(TrayState::compute(&s), TrayState::Incoming);
        s = reduce(&s, &call_ev(1, CallState::Ended, CallDirection::Incoming, "sip:a@b"), T0);
        assert_eq!(TrayState::compute(&s), TrayState::SomeFailed, "ended calls do not count");
    }

    // From testQuitPolicy.
    #[test]
    fn quit_policy() {
        let mut s = AppState::new();
        assert!(!QuitPolicy::needs_confirmation(&s));
        s = reduce(&s, &call_ev(1, CallState::Active, CallDirection::Outgoing, "sip:a@b"), T0);
        assert!(QuitPolicy::needs_confirmation(&s));
        assert_eq!(QuitPolicy::live_call_count(&s), 1);
        s = reduce(&s, &call_ev(1, CallState::Ended, CallDirection::Outgoing, "sip:a@b"), T0);
        assert!(!QuitPolicy::needs_confirmation(&s));
        assert_eq!(QuitPolicy::confirmation(1).0, "Quit Dringg Phone? 1 call will be ended.");
        assert_eq!(QuitPolicy::confirmation(2), ("Quit Dringg Phone? 2 calls will be ended.".to_string(), "End calls and quit"));
    }

    // From testMenuModelListsAccountsCallsAndFixedItems.
    #[test]
    fn menu_model_lists_accounts_calls_and_fixed_items() {
        use MenuItem::*;
        let mut s = AppState::new();
        assert_eq!(menu_items(&s), vec![Header("Accounts".into()), Info("No accounts".into()), Separator, ShowWindow, Settings, Quit]);
        s.profile_upserted(AccountProfile::with_engine(stored(1, true), ACC));
        s = reduce(&s, &reg(RegistrationState::Registered, 200), T0);
        s = reduce(&s, &call_ev(3, CallState::Active, CallDirection::Outgoing, "\"Bob\u{202E}\" <sip:bob@x>"), T0);
        s = reduce(&s, &call_ev(4, CallState::Incoming, CallDirection::Incoming, "sip:600@x"), T0);
        let items = menu_items(&s);
        assert!(items.contains(&Account { title: "1003@pbx".into(), status: "Registered".into() }));
        assert!(items.contains(&Call { id: CallId(3), title: "Bob".into(), status: "Connected".into(), action_title: "Hang Up" }));
        assert!(items.contains(&Call { id: CallId(4), title: "600@x".into(), status: "Incoming call".into(), action_title: "Decline" }));
        assert_eq!(&items[items.len() - 4..], &[Separator, ShowWindow, Settings, Quit]);
    }

    #[test]
    fn menu_status_of_profiles_and_offline() {
        use MenuItem::*;
        let mut s = AppState::new();
        s.profile_upserted(AccountProfile::new(stored(1, false)));
        let mut pw = AccountProfile::new(stored(2, true));
        pw.password_required = true;
        s.profile_upserted(pw);
        let mut err = AccountProfile::new(stored(3, true));
        err.engine_error = Some("x".into());
        s.profile_upserted(err);
        s.profile_upserted(AccountProfile::new(stored(4, true)));
        s.profile_upserted(AccountProfile::with_engine(stored(5, true), ACC));
        s = reduce(&s, &reg(RegistrationState::Registered, 200), T0);
        let statuses: Vec<String> = menu_items(&s).into_iter().filter_map(|i| if let Account { status, .. } = i { Some(status) } else { None }).collect();
        assert_eq!(statuses, ["Disabled", "Password required", "Error", "Not started", "Registered"]);
        // From NetworkTests.testMenuBarStatusWhileOffline.
        s.set_network(NetworkStatus::Offline);
        let off: Vec<String> = menu_items(&s).into_iter().filter_map(|i| if let Account { status, .. } = i { Some(status) } else { None }).collect();
        assert_eq!(off[4], "No network");
    }

    #[test]
    fn badge() {
        assert_eq!(badge_label(0), None);
        assert_eq!(badge_label(3).as_deref(), Some("3"));
    }
}
