//! Compositions the main window shows around the call views: the engine status line, the registration state of every
//! saved account (pill + notice), the incoming-call banner, the "Calls (n)" tab title and the predicate for the 1 s
//! duration ticker. Pure functions over `AppState` (moved here from the desktop UI crate's `view_model`).

use super::registration::{registration_presentation, RegistrationNotice};
use super::state_view::{Icon, StateIcon, StatePresentation};
use super::text::{caller_name_from_uri, format_duration, remote_party_address, sanitize};
use crate::design::color;
use crate::domain::*;
use crate::i18n::{t, Msg};
use crate::tr;
use crate::intents::account_title_in;
use crate::state::{AppState, EngineStatus};

/// The status bar line (the Swift `RootView` engine status).
pub fn engine_status(e: &EngineStatus) -> StatePresentation {
    match e {
        EngineStatus::Starting => StatePresentation::new(color::STATE_WARN, StateIcon::Spinner, t(Msg::EngineStarting), None),
        EngineStatus::Running => StatePresentation::new(color::STATE_OK, StateIcon::Static(Icon::CheckCircleFilled), t(Msg::EngineReady), None),
        EngineStatus::Failed(err) => {
            StatePresentation::new(color::STATE_ERROR, StateIcon::Static(Icon::WarningFilled), t(Msg::EngineFailed), Some(sanitize(&err.detail, 300)))
        }
        EngineStatus::Stopped => StatePresentation::new(color::STATE_ENDED, StateIcon::Static(Icon::PhoneDownFilled), t(Msg::EngineStopped), None),
    }
}

/// One saved account in the account status area and in Settings > Accounts.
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
                    StatePresentation::new(color::STATE_ERROR, StateIcon::Static(Icon::WarningFilled), t(Msg::PasswordRequired), Some(t(Msg::EditAccountEnterPassword))),
                    None,
                )
            } else if let Some(err) = &p.engine_error {
                (StatePresentation::new(color::STATE_ERROR, StateIcon::Static(Icon::WarningFilled), t(Msg::NotAvailable), Some(sanitize(err, 200))), None)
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
        0 => t(Msg::TabCalls),
        n => tr!(Msg::TabCallsCount, n = n),
    }
}

/// The incoming-call banner (spec 7): the first ringing incoming call.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct IncomingBanner {
    pub call: CallId,
    pub caller: String,
    /// Sanitised display address, without the display name, scheme or URI parameters.
    pub uri: String,
    pub account: Option<String>,
    /// Accessible name / announcement text.
    pub announcement: String,
}

/// What the window should do about incoming calls after a state change: come to the front when a new call starts
/// ringing (also a second one while the first still rings), stop insisting once nothing rings any more.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum IncomingAttention {
    Raise,
    Release,
    Unchanged,
}

pub fn incoming_attention(old: &AppState, new: &AppState) -> IncomingAttention {
    let ringing = |s: &AppState| -> Vec<_> { s.live_calls().into_iter().filter(|c| c.state == CallState::Incoming).map(|c| c.id).collect() };
    let (before, after) = (ringing(old), ringing(new));
    if after.iter().any(|id| !before.contains(id)) {
        IncomingAttention::Raise
    } else if after.is_empty() && !before.is_empty() {
        IncomingAttention::Release
    } else {
        IncomingAttention::Unchanged
    }
}

pub fn incoming_banner(s: &AppState) -> Option<IncomingBanner> {
    let c = s.live_calls().into_iter().find(|c| c.state == CallState::Incoming)?;
    let caller = caller_name_from_uri(&c.remote_uri);
    let account = account_title_in(s, c).map(|t| sanitize(&t, 120));
    Some(IncomingBanner {
        call: c.id,
        announcement: tr!(Msg::IncomingCallFrom, name = caller),
        caller,
        uri: remote_party_address(&c.remote_uri),
        account,
    })
}

/// Duration text of a call (`mm:ss` / `h:mm:ss`) at `now`, `None` before it connected.
pub fn call_duration_text(c: &CallInfo, now: Timestamp) -> Option<String> {
    c.duration_secs(now).map(format_duration)
}

/// Whether the 1 s duration ticker must run: some live call shows a running duration.
pub fn needs_duration_ticker(s: &AppState) -> bool {
    s.live_calls().iter().any(|c| matches!(c.state, CallState::Connecting | CallState::Active) && c.start_time.is_some())
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::intents::testkit::Rig;

    fn reg(rig: &Rig, state: RegistrationState, sip: i32, reason: &str) {
        rig.send(Event::Registration { account: AccountId(1), state, sip_status: sip, reason: reason.into() });
    }
    fn incoming(call: i32, uri: &str) -> Event {
        Event::CallState {
            call: CallId(call),
            account: AccountId(1),
            state: CallState::Incoming,
            direction: CallDirection::Incoming,
            remote_uri: uri.into(),
            sip_status: 0,
            reason: String::new(),
        }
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
        assert_eq!(st[0].notice.as_ref().unwrap().text, "Sign-in rejected \u{2014} check the username and password");
        reg(&rig, RegistrationState::Registered, 200, "OK");
        let st = account_statuses(&rig.store.state());
        assert_eq!(st[0].pill.text, "Registered");
        assert!(st[0].notice.is_none() && st[0].enabled);
    }

    #[test]
    fn incoming_attention_raises_per_new_ringing_call_and_releases_when_none_rings() {
        use IncomingAttention::*;
        let rig = Rig::new();
        let ended = |call: i32| Event::CallState {
            call: CallId(call),
            account: AccountId(1),
            state: CallState::Ended,
            direction: CallDirection::Incoming,
            remote_uri: "sip:a@x".into(),
            sip_status: 487,
            reason: String::new(),
        };
        let s0 = rig.store.state();
        assert_eq!(incoming_attention(&s0, &s0), Unchanged);
        rig.send(incoming(1, "sip:a@x"));
        let s1 = rig.store.state();
        assert_eq!(incoming_attention(&s0, &s1), Raise);
        assert_eq!(incoming_attention(&s1, &s1), Unchanged, "still ringing: no repeated raise");
        rig.send(incoming(2, "sip:b@x"));
        let s2 = rig.store.state();
        assert_eq!(incoming_attention(&s1, &s2), Raise, "a second ringing call raises again");
        rig.send(ended(1));
        let s3 = rig.store.state();
        assert_eq!(incoming_attention(&s2, &s3), Unchanged, "one still rings");
        rig.send(ended(2));
        let s4 = rig.store.state();
        assert_eq!(incoming_attention(&s3, &s4), Release);
        assert_eq!(incoming_attention(&s4, &s4), Unchanged);
    }

    #[test]
    fn account_title_is_sanitised() {
        let rig = Rig::new();
        let mut a = StoredAccount::new(Uuid(8), "10\u{202E}03", "pbx");
        a.display_name = Some("Of\u{7}fice".into());
        assert_eq!(rig.store.save_account(&a, Some("pw")), None);
        let t = &account_statuses(&rig.store.state())[0].title;
        assert!(!t.chars().any(|c| c == '\u{202E}' || c == '\u{7}'), "{t:?}");
    }

    #[test]
    fn engine_line_for_every_status() {
        let p = engine_status(&EngineStatus::Starting);
        assert_eq!((p.text.as_str(), p.icon), ("Engine starting\u{2026}", StateIcon::Spinner));
        assert_eq!(engine_status(&EngineStatus::Running).text, "Engine ready");
        assert_eq!(engine_status(&EngineStatus::Stopped).text, "Engine stopped");
        let f = engine_status(&EngineStatus::Failed(PresentableError::new("x", "boo\u{202E}m")));
        assert_eq!(f.text, "Engine failed");
        assert_eq!(f.detail.as_deref(), Some("boom"), "the detail is sanitised");
    }

    #[test]
    fn calls_tab_title_banner_and_ticker() {
        let rig = Rig::new();
        let s = rig.store.state();
        assert_eq!((calls_tab_title(&s).as_str(), incoming_banner(&s), needs_duration_ticker(&s)), ("Calls", None, false));
        rig.send(incoming(3, "\"Bob\" <sip:200@pbx>"));
        let s = rig.store.state();
        assert_eq!(calls_tab_title(&s), "Calls (1)");
        let b = incoming_banner(&s).unwrap();
        assert_eq!((b.call, b.announcement.as_str(), b.caller.as_str(), b.uri.as_str()), (CallId(3), "Incoming call from Bob", "Bob", "200@pbx"));
        assert!(!needs_duration_ticker(&s), "a ringing call has no running duration");
        rig.send(Event::CallState {
            call: CallId(4),
            account: AccountId(1),
            state: CallState::Active,
            direction: CallDirection::Outgoing,
            remote_uri: "sip:600@pbx".into(),
            sip_status: 0,
            reason: String::new(),
        });
        let s = rig.store.state();
        assert_eq!(calls_tab_title(&s), "Calls (2)");
        assert_eq!(incoming_banner(&s).unwrap().call, CallId(3), "the ringing call, not the active one");
        assert!(needs_duration_ticker(&s), "an active call with a start time ticks");
        let c = s.calls.get(&CallId(4)).unwrap();
        assert!(call_duration_text(c, rig.store.clock().now()).is_some());
        assert_eq!(call_duration_text(s.calls.get(&CallId(3)).unwrap(), rig.store.clock().now()), None);
    }

    #[test]
    fn banner_text_is_sanitised() {
        let rig = Rig::new();
        rig.send(incoming(5, "\"Ev\u{202E}il\u{7}\" <sip:200@pbx>"));
        let b = incoming_banner(&rig.store.state()).unwrap();
        assert_eq!(b.caller, "Evil");
        assert!(!b.uri.contains('\u{202E}') && !b.announcement.contains('\u{7}'));
    }
}
