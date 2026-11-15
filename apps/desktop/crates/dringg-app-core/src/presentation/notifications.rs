//! Decides, from state changes, which notifications to post and remove. Holds no OS knowledge: it produces
//! [`NotifierCommand`]s which [`CallNotifier::execute`] runs against a `platform::Notifier` in order, so a removal can
//! never overtake the post it belongs to. Ported from `CallNotifier.swift` (decision logic only).

use super::text::{caller_name_from_uri, sanitize_default};
use crate::domain::*;
use crate::i18n::{t, Msg};
use crate::tr;
use crate::platform::*;
use crate::state::AppState;
use std::collections::BTreeSet;

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum NotifierCommand {
    /// Ask the OS for permission (once, lazily).
    RequestAuthorization,
    Post(NotificationContent),
    Remove(Vec<String>),
}

#[derive(Debug)]
pub struct CallNotifier {
    authorization: NotificationAuthorization,
    /// Incoming notifications currently shown.
    posted: BTreeSet<CallId>,
    notified_missed: BTreeSet<CallId>,
    authorization_requested: bool,
}

impl Default for CallNotifier {
    fn default() -> Self {
        Self::new()
    }
}

impl CallNotifier {
    pub fn new() -> Self {
        CallNotifier {
            authorization: NotificationAuthorization::NotDetermined,
            posted: BTreeSet::new(),
            notified_missed: BTreeSet::new(),
            authorization_requested: false,
        }
    }

    pub fn authorization(&self) -> NotificationAuthorization {
        self.authorization
    }

    /// Whether the system may show notifications; false hides nothing in the app, it only drives the settings hint.
    pub fn notifications_off(&self) -> bool {
        self.authorization == NotificationAuthorization::Denied
    }

    /// Asks for permission the first time an account is registered. Nothing is asked at launch and a denial is never
    /// asked again.
    fn ensure_authorization(&mut self, state: &AppState, out: &mut Vec<NotifierCommand>) {
        if !self.authorization_requested && state.accounts.values().any(|a| a.registration == RegistrationState::Registered) {
            self.authorization_requested = true;
            out.push(NotifierCommand::RequestAuthorization);
        }
    }

    /// The commands a state change calls for. `account_title` names the account of a call (already a display string; it
    /// is sanitised here).
    pub fn state_did_change(&mut self, old: &AppState, new: &AppState, account_title: &dyn Fn(&CallInfo) -> Option<String>) -> Vec<NotifierCommand> {
        let mut out = Vec::new();
        self.ensure_authorization(new, &mut out);

        // Ringing now -> post once.
        for call in new.call_list() {
            if call.state == CallState::Incoming && !self.posted.contains(&call.id) {
                self.posted.insert(call.id);
                let mut body = t(Msg::IncomingCall);
                if let Some(title) = account_title(call) {
                    let account = sanitize_default(&title);
                    if !account.is_empty() {
                        body = tr!(Msg::IncomingCallOnAccount, account = account);
                    }
                }
                out.push(NotifierCommand::Post(NotificationContent {
                    identifier: incoming_id(call.id),
                    title: caller_name_from_uri(&call.remote_uri),
                    body,
                    kind: NotificationKind::IncomingCall,
                    call: call.id,
                    level: NotificationLevel::Active,
                    plays_sound: true,
                }));
            }
        }

        // No longer ringing for any reason (answered, declined, cancelled, removed): take the notification away.
        let stale: Vec<CallId> = self.posted.iter().copied().filter(|id| new.calls.get(id).map(|c| c.state) != Some(CallState::Incoming)).collect();
        if !stale.is_empty() {
            for id in &stale {
                self.posted.remove(id);
            }
            out.push(NotifierCommand::Remove(stale.into_iter().map(incoming_id).collect()));
        }

        // Missed: passive notification, once per call.
        for missed in &new.missed_calls {
            if self.notified_missed.insert(missed.id) {
                out.push(NotifierCommand::Post(NotificationContent {
                    identifier: missed_id(missed.id),
                    title: t(Msg::MissedCall),
                    body: caller_name_from_uri(&missed.remote_uri),
                    kind: NotificationKind::MissedCall,
                    call: missed.id,
                    level: NotificationLevel::Passive,
                    plays_sound: false,
                }));
            }
        }
        // Acknowledged on the Calls view: the delivered missed-call notifications are no longer needed.
        if new.missed_calls.is_empty() && !old.missed_calls.is_empty() {
            out.push(NotifierCommand::Remove(old.missed_calls.iter().map(|m| missed_id(m.id)).collect()));
        }
        out
    }

    /// Runs the commands in order.
    pub fn execute(&mut self, commands: &[NotifierCommand], notifier: &dyn Notifier) {
        for c in commands {
            match c {
                NotifierCommand::RequestAuthorization => self.authorization = notifier.request_authorization(),
                NotifierCommand::Post(content) => {
                    if self.authorization == NotificationAuthorization::NotDetermined {
                        self.authorization = notifier.authorization();
                    }
                    if self.authorization == NotificationAuthorization::Authorized {
                        notifier.post(content);
                    }
                }
                NotifierCommand::Remove(ids) => notifier.remove(ids),
            }
        }
    }

    /// `state_did_change` + `execute`.
    pub fn process(&mut self, old: &AppState, new: &AppState, account_title: &dyn Fn(&CallInfo) -> Option<String>, notifier: &dyn Notifier) {
        let cmds = self.state_did_change(old, new, account_title);
        self.execute(&cmds, notifier);
    }

    /// Re-reads the status (the user may have changed it in the system settings). Cheap; call when the app activates.
    pub fn refresh_authorization(&mut self, notifier: &dyn Notifier) {
        self.authorization = notifier.authorization();
    }
}

/// Whether a notification may be shown as a system banner while the app is running.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum PresentationDecision {
    ShowBannerAndSound,
    ShowQuietly,
    Suppress,
}

/// Incoming calls are already shown in the window when the app is frontmost and a window is key; otherwise the banner
/// is shown. Missed calls are always shown quietly.
pub fn decide_presentation(kind: NotificationKind, app_is_active: bool, has_key_window: bool) -> PresentationDecision {
    match kind {
        NotificationKind::IncomingCall if app_is_active && has_key_window => PresentationDecision::Suppress,
        NotificationKind::IncomingCall => PresentationDecision::ShowBannerAndSound,
        NotificationKind::MissedCall => PresentationDecision::ShowQuietly,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::reducer::reduce;

    const T0: Timestamp = Timestamp(1_000_000);
    const ACC: AccountId = AccountId(1);
    const CALL: CallId = CallId(7);

    struct Rig {
        n: CallNotifier,
        center: FakeNotifier,
        state: AppState,
    }
    impl Rig {
        fn new() -> Rig {
            Rig { n: CallNotifier::new(), center: FakeNotifier::new(), state: AppState::new() }
        }
        fn feed(&mut self, e: Event) {
            self.feed_handled(e, false)
        }
        fn feed_handled(&mut self, e: Event, handled: bool) {
            if handled {
                if let Event::CallState { call, .. } = &e {
                    self.state.mark_user_handled(*call);
                }
            }
            let before = self.state.clone();
            self.state = reduce(&self.state, &e, T0);
            self.n.process(&before, &self.state, &|_| Some("Work".into()), &self.center);
        }
        fn register(&mut self) {
            self.feed(Event::Registration { account: ACC, state: RegistrationState::Registered, sip_status: 200, reason: "OK".into() });
        }
    }
    fn cs(st: CallState, uri: &str, status: i32, id: CallId) -> Event {
        Event::CallState { call: id, account: ACC, state: st, direction: CallDirection::Incoming, remote_uri: uri.into(), sip_status: status, reason: String::new() }
    }
    const ALICE: &str = "\"Alice\" <sip:alice@example.com>";

    // From NotificationTests.CallNotifierTests.testAuthorizationNotRequestedUntilFirstRegisteredAccount.
    #[test]
    fn authorization_not_requested_until_first_registered_account() {
        let mut r = Rig::new();
        r.feed(Event::Registration { account: ACC, state: RegistrationState::InProgress, sip_status: 0, reason: String::new() });
        assert_eq!(r.center.auth_requests(), 0, "nothing at launch or while registering");
        r.register();
        assert_eq!(r.center.auth_requests(), 1);
        assert_eq!(r.n.authorization(), NotificationAuthorization::Authorized);
        r.feed(Event::Registration { account: AccountId(2), state: RegistrationState::Registered, sip_status: 200, reason: String::new() });
        assert_eq!(r.center.auth_requests(), 1, "asked once");
    }

    #[test]
    fn denial_is_recorded_not_nagged_and_nothing_posted() {
        let mut r = Rig::new();
        r.center.set_grant(NotificationAuthorization::Denied);
        r.register();
        assert!(r.n.notifications_off());
        r.feed(cs(CallState::Incoming, ALICE, 0, CALL));
        assert!(r.center.posted().is_empty(), "no system notification when denied; the in-window banner still works");
        r.feed(cs(CallState::Ended, ALICE, 0, CALL));
        assert_eq!(r.center.auth_requests(), 1, "never asks again after denial");
    }

    #[test]
    fn posts_on_incoming_with_actions_category_and_default_sound() {
        let mut r = Rig::new();
        r.register();
        r.feed(cs(CallState::Incoming, ALICE, 0, CALL));
        let p = r.center.posted();
        assert_eq!(p.len(), 1);
        let n = &p[0];
        assert_eq!((n.identifier.as_str(), n.title.as_str(), n.body.as_str()), ("incoming.7", "Alice", "Incoming call on Work"));
        assert_eq!((n.kind, n.call, n.level, n.plays_sound), (NotificationKind::IncomingCall, CALL, NotificationLevel::Active, true));
        assert_eq!(n.category(), INCOMING_CATEGORY);
    }

    #[test]
    fn incoming_posted_only_once_per_call() {
        let mut r = Rig::new();
        r.register();
        r.feed(cs(CallState::Incoming, ALICE, 0, CALL));
        r.feed(cs(CallState::Incoming, ALICE, 0, CALL));
        r.feed(Event::CallMedia { call: CALL, state: MediaState::Inactive, srtp_active: false, codec: String::new() });
        assert_eq!(r.center.posted().len(), 1);
    }

    #[test]
    fn removed_when_answered() {
        let mut r = Rig::new();
        r.register();
        r.feed(cs(CallState::Incoming, ALICE, 0, CALL));
        r.feed_handled(cs(CallState::Connecting, ALICE, 0, CALL), true);
        assert!(r.center.live().is_empty());
        assert_eq!(r.center.removed(), ["incoming.7"]);
        r.feed(cs(CallState::Active, ALICE, 0, CALL));
        r.feed(cs(CallState::Ended, ALICE, 0, CALL));
        assert_eq!(r.center.posted().len(), 1, "answered then ended: no missed-call notification");
    }

    #[test]
    fn removed_when_declined_locally() {
        let mut r = Rig::new();
        r.register();
        r.feed(cs(CallState::Incoming, ALICE, 0, CALL));
        r.feed_handled(cs(CallState::Ended, ALICE, 603, CALL), true);
        assert!(r.center.live().is_empty());
        assert_eq!(r.center.posted().len(), 1, "declined is not missed");
    }

    #[test]
    fn removed_when_caller_cancels_and_missed_posted() {
        let mut r = Rig::new();
        r.register();
        r.feed(cs(CallState::Incoming, ALICE, 0, CALL));
        r.feed(cs(CallState::Ended, ALICE, 487, CALL));
        assert_eq!(r.center.removed(), ["incoming.7"]);
        let ids: Vec<_> = r.center.posted().iter().map(|p| p.identifier.clone()).collect();
        assert_eq!(ids, ["incoming.7", "missed.7"]);
        let m = &r.center.posted()[1];
        assert_eq!((m.title.as_str(), m.body.as_str(), m.level, m.plays_sound), ("Missed call", "Alice", NotificationLevel::Passive, false));
        assert_eq!(m.category(), MISSED_CATEGORY);
    }

    #[test]
    fn removed_when_call_disappears_from_state() {
        let mut r = Rig::new();
        r.register();
        r.feed(cs(CallState::Incoming, ALICE, 0, CALL));
        let old = r.state.clone();
        r.state = AppState::new(); // e.g. engine restarted
        r.n.process(&old, &r.state, &|_| None, &r.center);
        assert_eq!(r.center.removed(), ["incoming.7"]);
    }

    #[test]
    fn two_calls_independent() {
        let mut r = Rig::new();
        r.register();
        r.feed(cs(CallState::Incoming, ALICE, 0, CALL));
        r.feed(cs(CallState::Incoming, ALICE, 0, CallId(8)));
        let mut live = r.center.live();
        live.sort();
        assert_eq!(live, ["incoming.7", "incoming.8"]);
        r.feed_handled(cs(CallState::Connecting, ALICE, 0, CALL), true);
        assert_eq!(r.center.live(), ["incoming.8"]);
    }

    #[test]
    fn missed_notification_cleared_when_calls_view_shown() {
        let mut r = Rig::new();
        r.register();
        r.feed(cs(CallState::Incoming, ALICE, 0, CALL));
        r.feed(cs(CallState::Ended, ALICE, 0, CALL));
        let old = r.state.clone();
        r.state.clear_missed_calls();
        r.n.process(&old, &r.state, &|_| None, &r.center);
        assert!(r.center.removed().contains(&"missed.7".to_string()));
    }

    // From testRemovalNeverOvertakesPost: both in one burst, executed in order.
    #[test]
    fn removal_never_overtakes_post() {
        let mut r = Rig::new();
        r.register();
        let a = r.state.clone();
        r.state = reduce(&r.state, &cs(CallState::Incoming, ALICE, 0, CALL), T0);
        let mut cmds = r.n.state_did_change(&a, &r.state, &|_| None);
        let b = r.state.clone();
        r.state = reduce(&r.state, &cs(CallState::Ended, ALICE, 0, CALL), T0);
        cmds.extend(r.n.state_did_change(&b, &r.state, &|_| None));
        r.n.execute(&cmds, &r.center);
        assert!(!r.center.live().contains(&"incoming.7".to_string()));
        assert!(matches!(cmds[0], NotifierCommand::Post(_)));
        assert!(matches!(cmds[1], NotifierCommand::Remove(_)));
    }

    #[test]
    fn hostile_caller_never_reaches_notification_raw() {
        let mut r = Rig::new();
        r.register();
        r.feed(cs(CallState::Incoming, "\"\u{202E}evil\u{7}\nname\" <sip:x@y>", 0, CALL));
        assert_eq!(r.center.posted()[0].title, "evil name");
    }

    #[test]
    fn hostile_account_title_is_sanitised_and_empty_title_omitted() {
        let mut r = Rig::new();
        r.register();
        let before = r.state.clone();
        r.state = reduce(&r.state, &cs(CallState::Incoming, ALICE, 0, CALL), T0);
        r.n.process(&before, &r.state, &|_| Some("Wo\u{202E}rk\n".into()), &r.center);
        assert_eq!(r.center.posted()[0].body, "Incoming call on Work");
        let mut r2 = Rig::new();
        r2.register();
        let before = r2.state.clone();
        r2.state = reduce(&r2.state, &cs(CallState::Incoming, ALICE, 0, CALL), T0);
        r2.n.process(&before, &r2.state, &|_| Some("\u{200B}".into()), &r2.center);
        assert_eq!(r2.center.posted()[0].body, "Incoming call");
    }

    // From NotificationPresentationTests.
    #[test]
    fn incoming_suppressed_only_when_frontmost_and_key() {
        use NotificationKind::*;
        use PresentationDecision::*;
        assert_eq!(decide_presentation(IncomingCall, true, true), Suppress);
        assert_eq!(decide_presentation(IncomingCall, true, false), ShowBannerAndSound);
        assert_eq!(decide_presentation(IncomingCall, false, true), ShowBannerAndSound);
        assert_eq!(decide_presentation(IncomingCall, false, false), ShowBannerAndSound);
        for a in [true, false] {
            for k in [true, false] {
                assert_eq!(decide_presentation(MissedCall, a, k), ShowQuietly);
            }
        }
    }
}
