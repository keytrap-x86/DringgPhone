//! System notifications for calls. The DECISIONS (what to post/remove, from state changes) are the core crate's
//! `CallNotifier`; this module runs them off the UI thread ([`NotificationWorker`]), suppresses an incoming-call banner
//! while the main window is focused (the core's `decide_presentation`, [`GatedNotifier`]) and maps OS responses
//! (action ids) back to `NotificationAction`s for `Store::handle_notification_action`.
//!
//! | OS | Backend | Verification |
//! |---|---|---|
//! | Linux | [`freedesktop::FreedesktopNotifier`]: `notify-rust` (zbus) → `org.freedesktop.Notifications.Notify` with actions Answer / Decline / default, `CloseNotification` when the call stops ringing, `ActionInvoked`/`NotificationClosed` signals per notification on a short-lived thread | TYPE-CHECKED for linux-gnu; RUN in the Linux container against a minimal fake notification service (see README) |
//! | Windows | [`ChannelNotifier`] → the UI thread → GPUI's `App::show_system_notification` (WinRT `ToastNotification` with buttons) / `dismiss_system_notification`; responses via `App::on_system_notification_response`. Limits (from `gpui-pre-windows-0.3.12/src/system_notifications.rs`): activation reaches the app only while the process runs (in-process `Activated` handler, no COM activator; the app stays in the tray, so this holds while it is running); no `scenario="incomingCall"`, audio forced silent; unpackaged, GPUI writes `HKCU\Software\Classes\AppUserModelId\<app id>` (DisplayName) at the first toast and uses that AUMID | TYPE-CHECKED (the UI crate's thin GPUI module), UNVERIFIED AT RUNTIME |
//! | macOS (development) | none ([`UnavailableNotifier`]): the owner's real notification centre must not be touched | – |
//!
//! Every title/body is the core's sanitised text (`presentation::text`).

#[cfg(target_os = "linux")]
pub mod freedesktop;

use dringg_app_core::domain::CallId;
use dringg_app_core::i18n::{t, Msg};
use dringg_app_core::intents::account_title_in;
use dringg_app_core::platform::{NotificationAction, NotificationAuthorization, NotificationContent, NotificationKind, Notifier};
use dringg_app_core::presentation::notifications::{decide_presentation, CallNotifier, PresentationDecision};
use dringg_app_core::state::AppState;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::mpsc;
use std::sync::{Arc, Mutex};

pub const ACTION_ANSWER: &str = "answer";
pub const ACTION_DECLINE: &str = "decline";
/// The notification body (freedesktop "default" action; GPUI reports `None`).
pub const ACTION_DEFAULT: &str = "default";

/// Buttons of a notification kind: (action id, label).
pub fn buttons(kind: NotificationKind) -> Vec<(&'static str, String)> {
    match kind {
        NotificationKind::IncomingCall => vec![(ACTION_ANSWER, t(Msg::Answer)), (ACTION_DECLINE, t(Msg::Decline))],
        NotificationKind::MissedCall => vec![],
    }
}

fn call_of(identifier: &str) -> Option<(NotificationKind, CallId)> {
    let (kind, n) = if let Some(n) = identifier.strip_prefix("incoming.") {
        (NotificationKind::IncomingCall, n)
    } else {
        (NotificationKind::MissedCall, identifier.strip_prefix("missed.")?)
    };
    Some((kind, CallId(n.parse().ok()?)))
}

/// What the user did, from the notification identifier (`incoming.<id>` / `missed.<id>`) and the action id
/// (`None` or "default" = the body was clicked). Unknown identifiers or actions are ignored (`None`); Answer/Decline on a
/// missed-call notification are ignored too.
pub fn action_for(identifier: &str, action_id: Option<&str>) -> Option<NotificationAction> {
    let (kind, call) = call_of(identifier)?;
    match (kind, action_id) {
        (_, None) | (_, Some(ACTION_DEFAULT)) => Some(NotificationAction::Open),
        (NotificationKind::IncomingCall, Some(ACTION_ANSWER)) => Some(NotificationAction::Answer(call)),
        (NotificationKind::IncomingCall, Some(ACTION_DECLINE)) => Some(NotificationAction::Decline(call)),
        _ => None,
    }
}

pub type ActionSink = Arc<dyn Fn(NotificationAction) + Send + Sync>;

/// Applies the core's presentation decision: an incoming call is not posted while the main window is focused (the
/// in-window banner shows it); missed calls are posted quietly.
pub struct GatedNotifier {
    inner: Arc<dyn Notifier>,
    foreground: Arc<AtomicBool>,
    custom_ringtone: bool,
}

impl GatedNotifier {
    pub fn new(inner: Arc<dyn Notifier>, foreground: Arc<AtomicBool>) -> Self {
        GatedNotifier { inner, foreground, custom_ringtone: false }
    }

    /// A separate looping ringtone owns incoming-call audio, including when the window is focused.
    pub fn with_custom_ringtone(mut self, enabled: bool) -> Self {
        self.custom_ringtone = enabled;
        self
    }
}

impl Notifier for GatedNotifier {
    fn authorization(&self) -> NotificationAuthorization {
        self.inner.authorization()
    }
    fn request_authorization(&self) -> NotificationAuthorization {
        self.inner.request_authorization()
    }
    fn post(&self, content: &NotificationContent) {
        let fg = self.foreground.load(Ordering::SeqCst);
        match decide_presentation(content.kind, fg, fg) {
            PresentationDecision::Suppress => {}
            PresentationDecision::ShowBannerAndSound if !self.custom_ringtone => self.inner.post(content),
            PresentationDecision::ShowBannerAndSound => self.inner.post(&NotificationContent { plays_sound: false, ..content.clone() }),
            PresentationDecision::ShowQuietly => self.inner.post(&NotificationContent { plays_sound: false, ..content.clone() }),
        }
    }
    fn remove(&self, identifiers: &[String]) {
        self.inner.remove(identifiers)
    }
}

/// A notifier operation for a backend that must run elsewhere (GPUI's API runs on the UI thread).
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum NotifierOp {
    Post(NotificationContent),
    Remove(Vec<String>),
}

/// Hands every operation to a sink (Windows: into a channel drained on the UI thread; tests: a recorder).
pub struct ChannelNotifier {
    status: NotificationAuthorization,
    sink: Box<dyn Fn(NotifierOp) + Send + Sync>,
}

impl ChannelNotifier {
    pub fn new(status: NotificationAuthorization, sink: Box<dyn Fn(NotifierOp) + Send + Sync>) -> Self {
        ChannelNotifier { status, sink }
    }
}

impl Notifier for ChannelNotifier {
    fn authorization(&self) -> NotificationAuthorization {
        self.status
    }
    fn request_authorization(&self) -> NotificationAuthorization {
        self.status
    }
    fn post(&self, content: &NotificationContent) {
        (self.sink)(NotifierOp::Post(content.clone()))
    }
    fn remove(&self, identifiers: &[String]) {
        (self.sink)(NotifierOp::Remove(identifiers.to_vec()))
    }
}

/// No system notifications on this OS / build.
pub struct UnavailableNotifier;

impl Notifier for UnavailableNotifier {
    fn authorization(&self) -> NotificationAuthorization {
        NotificationAuthorization::Unavailable
    }
    fn request_authorization(&self) -> NotificationAuthorization {
        NotificationAuthorization::Unavailable
    }
    fn post(&self, _: &NotificationContent) {}
    fn remove(&self, _: &[String]) {}
}

enum Job {
    Change(Box<AppState>, Box<AppState>),
    Refresh,
}

/// Runs the core's `CallNotifier` on its own thread (backends may block on D-Bus), in the order the state changes were
/// reported. `authorization()` is the last known status (Settings ▸ General shows it).
pub struct NotificationWorker {
    tx: Mutex<mpsc::Sender<Job>>,
    status: Arc<Mutex<NotificationAuthorization>>,
}

impl NotificationWorker {
    pub fn start(notifier: Arc<dyn Notifier>) -> NotificationWorker {
        let (tx, rx) = mpsc::channel::<Job>();
        let status = Arc::new(Mutex::new(NotificationAuthorization::NotDetermined));
        let st = status.clone();
        let _ = std::thread::Builder::new().name("dringg-notify".into()).spawn(move || {
            let mut n = CallNotifier::new();
            n.refresh_authorization(notifier.as_ref());
            *st.lock().unwrap_or_else(|p| p.into_inner()) = n.authorization();
            while let Ok(job) = rx.recv() {
                match job {
                    Job::Change(old, new) => {
                        let title = |c: &dringg_app_core::domain::CallInfo| account_title_in(&new, c);
                        n.process(&old, &new, &title, notifier.as_ref());
                    }
                    Job::Refresh => n.refresh_authorization(notifier.as_ref()),
                }
                *st.lock().unwrap_or_else(|p| p.into_inner()) = n.authorization();
            }
        });
        NotificationWorker { tx: Mutex::new(tx), status }
    }

    /// A state change (old, new), in order.
    pub fn state_changed(&self, old: &AppState, new: &AppState) {
        if let Ok(tx) = self.tx.lock() {
            let _ = tx.send(Job::Change(Box::new(old.clone()), Box::new(new.clone())));
        }
    }

    /// Re-read the OS status (e.g. when the settings pane opens).
    pub fn refresh(&self) {
        if let Ok(tx) = self.tx.lock() {
            let _ = tx.send(Job::Refresh);
        }
    }

    pub fn authorization(&self) -> NotificationAuthorization {
        *self.status.lock().unwrap_or_else(|p| p.into_inner())
    }
}

/// What Settings ▸ General says about notifications (`None` = no row on this OS).
pub fn status_text(a: NotificationAuthorization) -> Option<String> {
    match a {
        NotificationAuthorization::Authorized => Some(t(Msg::NotificationsOn)),
        NotificationAuthorization::Denied => Some(t(Msg::NotificationsOff)),
        NotificationAuthorization::NotDetermined => Some(t(Msg::Checking)),
        NotificationAuthorization::Unavailable => None,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use dringg_app_core::domain::*;
    use dringg_app_core::platform::{FakeNotifier, NotificationLevel};
    use dringg_app_core::reducer::reduce;
    use std::time::{Duration, Instant};

    #[test]
    fn response_routing_table() {
        use NotificationAction::*;
        let rows: Vec<(&str, Option<&str>, Option<NotificationAction>)> = vec![
            ("incoming.7", Some("answer"), Some(Answer(CallId(7)))),
            ("incoming.7", Some("decline"), Some(Decline(CallId(7)))),
            ("incoming.7", None, Some(Open)),
            ("incoming.7", Some("default"), Some(Open)),
            ("missed.3", None, Some(Open)),
            ("missed.3", Some("answer"), None),
            ("incoming.7", Some("rm -rf"), None),
            ("incoming.x", Some("answer"), None),
            ("other.7", None, None),
            ("", None, None),
        ];
        for (id, action, want) in rows {
            assert_eq!(action_for(id, action), want, "{id} {action:?}");
        }
        assert_eq!(buttons(NotificationKind::IncomingCall).len(), 2);
        assert!(buttons(NotificationKind::MissedCall).is_empty());
    }

    fn content(kind: NotificationKind) -> NotificationContent {
        NotificationContent { identifier: "incoming.1".into(), title: "t".into(), body: "b".into(), kind, call: CallId(1), level: NotificationLevel::Active, plays_sound: true }
    }

    #[test]
    fn gate_suppresses_incoming_while_focused_and_quiets_missed() {
        let fake = Arc::new(FakeNotifier::new());
        let fg = Arc::new(AtomicBool::new(true));
        let g = GatedNotifier::new(fake.clone(), fg.clone());
        g.post(&content(NotificationKind::IncomingCall));
        assert!(fake.posted().is_empty(), "the in-window banner shows it");
        g.post(&content(NotificationKind::MissedCall));
        assert_eq!(fake.posted().len(), 1);
        assert!(!fake.posted()[0].plays_sound);
        fg.store(false, Ordering::SeqCst);
        g.post(&content(NotificationKind::IncomingCall));
        assert_eq!(fake.posted().len(), 2);
        assert!(fake.posted()[1].plays_sound);
        g.remove(&["incoming.1".into()]);
        assert_eq!(fake.removed(), ["incoming.1"]);
    }

    #[test]
    fn custom_ringtone_disables_duplicate_notification_sound() {
        let fake = Arc::new(FakeNotifier::new());
        let gate = GatedNotifier::new(fake.clone(), Arc::new(AtomicBool::new(false))).with_custom_ringtone(true);
        gate.post(&content(NotificationKind::IncomingCall));
        assert_eq!(fake.posted().len(), 1);
        assert!(!fake.posted()[0].plays_sound);
    }

    fn wait(cond: impl Fn() -> bool) {
        let t = Instant::now();
        while !cond() && t.elapsed() < Duration::from_secs(5) {
            std::thread::sleep(Duration::from_millis(5));
        }
        assert!(cond());
    }

    #[test]
    fn worker_posts_and_removes_through_a_fake_backend() {
        let ops = Arc::new(Mutex::new(Vec::<NotifierOp>::new()));
        let o = ops.clone();
        let backend = Arc::new(ChannelNotifier::new(NotificationAuthorization::Authorized, Box::new(move |op| o.lock().unwrap().push(op))));
        let fg = Arc::new(AtomicBool::new(false));
        let w = NotificationWorker::start(Arc::new(GatedNotifier::new(backend, fg)));
        let t = Timestamp(1_000_000);
        let s0 = AppState::new();
        let s1 = reduce(&s0, &Event::Registration { account: AccountId(1), state: RegistrationState::Registered, sip_status: 200, reason: String::new() }, t);
        let ring = |st| Event::CallState { call: CallId(5), account: AccountId(1), state: st, direction: CallDirection::Incoming, remote_uri: "\"Al\u{202E}ice\" <sip:a@b>".into(), sip_status: 487, reason: String::new() };
        let s2 = reduce(&s1, &ring(CallState::Incoming), t);
        let s3 = reduce(&s2, &ring(CallState::Ended), t);
        w.state_changed(&s0, &s1);
        w.state_changed(&s1, &s2);
        w.state_changed(&s2, &s3);
        wait(|| ops.lock().unwrap().len() >= 3);
        let ops = ops.lock().unwrap().clone();
        match &ops[0] {
            NotifierOp::Post(c) => {
                assert_eq!((c.identifier.as_str(), c.title.as_str(), c.kind), ("incoming.5", "Alice", NotificationKind::IncomingCall));
            }
            o => panic!("{o:?}"),
        }
        assert_eq!(ops[1], NotifierOp::Remove(vec!["incoming.5".into()]));
        assert!(matches!(&ops[2], NotifierOp::Post(c) if c.identifier == "missed.5" && !c.plays_sound));
        assert_eq!(w.authorization(), NotificationAuthorization::Authorized);
    }

    #[test]
    fn unavailable_has_no_settings_row() {
        assert_eq!(status_text(NotificationAuthorization::Unavailable), None);
        assert!(status_text(NotificationAuthorization::Denied).unwrap().contains("Off"));
        assert_eq!(UnavailableNotifier.request_authorization(), NotificationAuthorization::Unavailable);
    }
}
