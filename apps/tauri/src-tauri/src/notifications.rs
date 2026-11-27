use crate::dto::Preferences;
use dringg_app_core::platform::*;
use std::sync::{Arc, Mutex};
use tauri::{AppHandle, Manager};
use tauri_plugin_notification::{NotificationExt, PermissionState};

pub struct NativeNotifier {
    pub app: AppHandle,
    pub prefs: Arc<Mutex<Preferences>>,
}
impl NativeNotifier {
    pub fn new(app: AppHandle, prefs: Arc<Mutex<Preferences>>) -> Self {
        Self { app, prefs }
    }
}
fn number(id: &str) -> i32 {
    let call = id
        .rsplit('.')
        .next()
        .and_then(|n| n.parse::<i32>().ok())
        .unwrap_or(0);
    if id.starts_with("missed.") {
        call.saturating_neg()
    } else {
        call
    }
}
impl Notifier for NativeNotifier {
    fn authorization(&self) -> NotificationAuthorization {
        match self.app.notification().permission_state() {
            Ok(PermissionState::Granted) => NotificationAuthorization::Authorized,
            Ok(PermissionState::Denied) => NotificationAuthorization::Denied,
            _ => NotificationAuthorization::NotDetermined,
        }
    }
    fn request_authorization(&self) -> NotificationAuthorization {
        match self.app.notification().request_permission() {
            Ok(PermissionState::Granted) => NotificationAuthorization::Authorized,
            Ok(PermissionState::Denied) => NotificationAuthorization::Denied,
            _ => NotificationAuthorization::NotDetermined,
        }
    }
    fn post(&self, c: &NotificationContent) {
        let prefs = self.prefs.lock().unwrap_or_else(|e| e.into_inner()).clone();
        if (c.kind == NotificationKind::IncomingCall && !prefs.incoming_notifications)
            || (c.kind == NotificationKind::MissedCall && !prefs.missed_notifications)
        {
            return;
        }
        if c.kind == NotificationKind::IncomingCall
            && ["main", "call"].iter().any(|label| {
                self.app
                    .get_webview_window(label)
                    .is_some_and(|window| window.is_focused().unwrap_or(false))
            })
        {
            return;
        }
        let mut b = self
            .app
            .notification()
            .builder()
            .id(number(&c.identifier))
            .title(&c.title)
            .body(&c.body)
            .extra("callID", c.call.0);
        if c.kind == NotificationKind::IncomingCall {
            b = b.action_type_id("incoming-call");
        }
        if let Err(e) = b.show() {
            eprintln!("Notification failed: {e}");
        }
    }
    fn remove(&self, identifiers: &[String]) {
        let _ = self
            .app
            .notification()
            .remove_active(identifiers.iter().map(|s| number(s)).collect());
    }
}
