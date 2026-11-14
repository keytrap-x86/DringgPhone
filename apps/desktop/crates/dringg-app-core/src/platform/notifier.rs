use crate::domain::CallId;
use std::sync::Mutex;

pub const INCOMING_CATEGORY: &str = "org.dringg.call.incoming";
pub const MISSED_CATEGORY: &str = "org.dringg.call.missed";

pub fn incoming_id(call: CallId) -> String {
    format!("incoming.{}", call.0)
}
pub fn missed_id(call: CallId) -> String {
    format!("missed.{}", call.0)
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum NotificationAuthorization {
    /// Not asked yet (or cannot be known).
    NotDetermined,
    Authorized,
    Denied,
    /// No way to show system notifications here.
    Unavailable,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum NotificationKind {
    /// Shows Answer and Decline actions.
    IncomingCall,
    /// Passive, no actions.
    MissedCall,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum NotificationLevel {
    Active,
    Passive,
}

/// Plain-text notification. Title and body are already sanitised (`presentation::text`).
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct NotificationContent {
    pub identifier: String,
    pub title: String,
    pub body: String,
    pub kind: NotificationKind,
    pub call: CallId,
    pub level: NotificationLevel,
    pub plays_sound: bool,
}

impl NotificationContent {
    pub fn category(&self) -> &'static str {
        match self.kind {
            NotificationKind::IncomingCall => INCOMING_CATEGORY,
            NotificationKind::MissedCall => MISSED_CATEGORY,
        }
    }
}

/// What the user did with a notification; routed to the store by the platform crate.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum NotificationAction {
    Answer(CallId),
    Decline(CallId),
    /// The notification body was clicked.
    Open,
}

/// Toasts (Windows) / `org.freedesktop.Notifications` (Linux).
pub trait Notifier: Send + Sync {
    fn authorization(&self) -> NotificationAuthorization;
    /// Shows the system prompt if needed; returns the resulting status.
    fn request_authorization(&self) -> NotificationAuthorization;
    fn post(&self, content: &NotificationContent);
    /// Removes both delivered and pending notifications.
    fn remove(&self, identifiers: &[String]);
}

#[derive(Default)]
struct Box_ {
    posted: Vec<NotificationContent>,
    removed: Vec<String>,
    auth_requests: usize,
    status: Option<NotificationAuthorization>,
    grant: Option<NotificationAuthorization>,
}

/// Records everything the app asks of the system.
#[derive(Default)]
pub struct FakeNotifier {
    b: Mutex<Box_>,
}

impl FakeNotifier {
    pub fn new() -> Self {
        Self::default()
    }
    fn g(&self) -> std::sync::MutexGuard<'_, Box_> {
        self.b.lock().unwrap_or_else(|p| p.into_inner())
    }
    pub fn set_status(&self, s: NotificationAuthorization) {
        self.g().status = Some(s);
    }
    /// What `request_authorization` resolves to when the status is `NotDetermined`.
    pub fn set_grant(&self, s: NotificationAuthorization) {
        self.g().grant = Some(s);
    }
    pub fn posted(&self) -> Vec<NotificationContent> {
        self.g().posted.clone()
    }
    pub fn removed(&self) -> Vec<String> {
        self.g().removed.clone()
    }
    pub fn auth_requests(&self) -> usize {
        self.g().auth_requests
    }
    /// Posted and not removed since.
    pub fn live(&self) -> Vec<String> {
        let g = self.g();
        g.posted.iter().map(|p| p.identifier.clone()).filter(|i| !g.removed.contains(i)).collect()
    }
}

impl Notifier for FakeNotifier {
    fn authorization(&self) -> NotificationAuthorization {
        self.g().status.unwrap_or(NotificationAuthorization::NotDetermined)
    }
    fn request_authorization(&self) -> NotificationAuthorization {
        let mut g = self.g();
        g.auth_requests += 1;
        if g.status.unwrap_or(NotificationAuthorization::NotDetermined) == NotificationAuthorization::NotDetermined {
            g.status = Some(g.grant.unwrap_or(NotificationAuthorization::Authorized));
        }
        g.status.unwrap_or(NotificationAuthorization::NotDetermined)
    }
    fn post(&self, content: &NotificationContent) {
        self.g().posted.push(content.clone());
    }
    fn remove(&self, identifiers: &[String]) {
        self.g().removed.extend(identifiers.iter().cloned());
    }
}
