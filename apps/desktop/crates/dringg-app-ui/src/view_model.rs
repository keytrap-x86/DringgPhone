//! Display models the core crate's `presentation` module does not have (yet), composed ONLY from its functions. Pure,
//! no GPUI, unit tested here. Each one is a candidate to move into `dringg_app_core::presentation` (see README,
//! "app-core friction"); views never decide these themselves.

use dringg_app_core::design::color;
use dringg_app_core::domain::*;
use dringg_app_core::presentation::registration::{registration_presentation, RegistrationNotice};
use dringg_app_core::presentation::state_view::{Icon, StateIcon, StatePresentation};
use dringg_app_core::presentation::text::{caller_name_from_uri, sanitize};
use dringg_app_core::state::{AppState, EngineStatus};

/// The status bar line (the Swift `RootView` engine status).
pub fn engine_status(e: &EngineStatus) -> StatePresentation {
    match e {
        EngineStatus::Starting => StatePresentation::new(color::STATE_WARN, StateIcon::Spinner, "Engine starting\u{2026}", None),
        EngineStatus::Running => StatePresentation::new(color::STATE_OK, StateIcon::Static(Icon::CheckCircleFilled), "Engine ready", None),
        EngineStatus::Failed(err) => {
            StatePresentation::new(color::STATE_ERROR, StateIcon::Static(Icon::WarningFilled), "Engine failed", Some(sanitize(&err.detail, 300)))
        }
        EngineStatus::Stopped => StatePresentation::new(color::STATE_ENDED, StateIcon::Static(Icon::PhoneDownFilled), "Engine stopped", None),
    }
}

/// One saved account in the account status area and in Settings ▸ Accounts.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct AccountStatus {
    pub profile: Uuid,
    pub title: String,
    pub enabled: bool,
    pub pill: StatePresentation,
    /// The secondary notice with its actions (offline, rejected, will retry).
    pub notice: Option<RegistrationNotice>,
}

/// Registration state of every saved account, in list order. Accounts the engine does not know show why.
pub fn account_statuses(s: &AppState) -> Vec<AccountStatus> {
    s.profiles
        .iter()
        .map(|p| {
            let title = sanitize(&p.settings.title(), 120);
            let (pill, notice) = if p.password_required {
                (
                    StatePresentation::new(color::STATE_ERROR, StateIcon::Static(Icon::WarningFilled), "Password required", Some("Edit the account and enter its password.".into())),
                    None,
                )
            } else if let Some(err) = &p.engine_error {
                (StatePresentation::new(color::STATE_ERROR, StateIcon::Static(Icon::WarningFilled), "Not available", Some(sanitize(err, 200))), None)
            } else if let Some(a) = s.registration_of(p) {
                (
                    registration_presentation(a.registration, a.last_sip_status, &a.last_reason, s.network),
                    RegistrationNotice::make(a.registration, a.last_sip_status, &a.last_reason, s.network),
                )
            } else {
                (registration_presentation(RegistrationState::Unregistered, 0, "", s.network), None)
            };
            AccountStatus { profile: p.id(), title, enabled: p.settings.enabled, pill, notice }
        })
        .collect()
}

/// "Calls" or "Calls (2)" while calls are live.
pub fn calls_tab_title(s: &AppState) -> String {
    match s.live_calls().len() {
        0 => "Calls".into(),
        n => format!("Calls ({n})"),
    }
}

/// The incoming-call banner (spec 7): the first ringing incoming call.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct IncomingBanner {
    pub call: CallId,
    pub caller: String,
    pub uri: String,
    pub account: Option<String>,
    /// Accessible name / announcement text.
    pub announcement: String,
}

pub fn incoming_banner(s: &AppState) -> Option<IncomingBanner> {
    let c = s.live_calls().into_iter().find(|c| c.state == CallState::Incoming)?;
    let caller = caller_name_from_uri(&c.remote_uri);
    let account = account_title_in(s, c).map(|t| sanitize(&t, 120));
    Some(IncomingBanner {
        call: c.id,
        announcement: format!("Incoming call from {caller}"),
        caller,
        uri: sanitize(&c.remote_uri, 200),
        account,
    })
}

/// Name of the account a call belongs to (same rule as the core's private `account_title_in`, which is not exported:
/// the saved profile's title, else the engine account's).
pub fn account_title_in(s: &AppState, call: &CallInfo) -> Option<String> {
    let aid = call.account?;
    s.profiles
        .iter()
        .find(|p| p.engine_id == Some(aid))
        .map(|p| p.settings.title())
        .or_else(|| s.accounts.get(&aid).and_then(|a| a.config.as_ref()).map(|c| c.title()))
}

/// Duration text of a call (`mm:ss` / `h:mm:ss`) at `now`, `None` before it connected.
pub fn duration_text(c: &CallInfo, now: Timestamp) -> Option<String> {
    c.duration_secs(now).map(dringg_app_core::presentation::text::format_duration)
}

/// Whether the 1 s duration ticker must run: some live call shows a running duration.
pub fn needs_ticker(s: &AppState) -> bool {
    s.live_calls().iter().any(|c| matches!(c.state, CallState::Connecting | CallState::Active) && c.start_time.is_some())
}

#[cfg(test)]
mod tests {
    use super::*;
    use dringg_app_core::intents::testkit::Rig;

    fn reg(rig: &Rig, state: RegistrationState, sip: i32, reason: &str) {
        rig.send(Event::Registration { account: AccountId(1), state, sip_status: sip, reason: reason.into() });
    }

    #[test]
    fn statuses_follow_registration_and_show_notice_actions() {
        let rig = Rig::new();
        assert!(account_statuses(&rig.store.state()).is_empty());
        let a = StoredAccount::new(Uuid(7), "1003", "pbx");
        assert_eq!(rig.store.save_account(&a, Some("pw")), None);
        let st = account_statuses(&rig.store.state());
        assert_eq!((st[0].title.as_str(), st[0].pill.text.as_str()), ("1003@pbx", "Not registered"));
        reg(&rig, RegistrationState::InProgress, 0, "");
        assert_eq!(account_statuses(&rig.store.state())[0].pill.text, "Registering\u{2026}");
        reg(&rig, RegistrationState::Failed, 403, "Forbidden");
        let st = account_statuses(&rig.store.state());
        assert_eq!(st[0].pill.text, "Failed: 403");
        assert_eq!(st[0].notice.as_ref().unwrap().text, RegistrationNotice::REJECTED_TEXT);
        reg(&rig, RegistrationState::Registered, 200, "OK");
        assert_eq!(account_statuses(&rig.store.state())[0].pill.text, "Registered");
    }

    #[test]
    fn engine_line_banner_and_titles() {
        assert_eq!(engine_status(&EngineStatus::Starting).text, "Engine starting\u{2026}");
        assert_eq!(engine_status(&EngineStatus::Failed(PresentableError::new("x", "boom"))).detail.as_deref(), Some("boom"));
        let rig = Rig::new();
        assert_eq!(calls_tab_title(&rig.store.state()), "Calls");
        rig.send(Event::CallState {
            call: CallId(3),
            account: AccountId(1),
            state: CallState::Incoming,
            direction: CallDirection::Incoming,
            remote_uri: "\"Bob\" <sip:200@pbx>".into(),
            sip_status: 0,
            reason: String::new(),
        });
        let s = rig.store.state();
        assert_eq!(calls_tab_title(&s), "Calls (1)");
        let b = incoming_banner(&s).unwrap();
        assert_eq!((b.call, b.announcement.as_str()), (CallId(3), "Incoming call from Bob"));
        assert!(!needs_ticker(&s));
    }
}
