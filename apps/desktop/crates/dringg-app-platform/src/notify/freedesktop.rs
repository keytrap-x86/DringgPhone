//! Linux notifications through `notify-rust` 4.19 (zbus backend, the same crate and features GPUI already uses):
//! `org.freedesktop.Notifications` `Notify` (Answer / Decline / default actions, `urgency=critical`, no timeout for an
//! incoming call; `urgency=low`, `suppress-sound` for a missed call), `CloseNotification` when the call stops ringing.
//! Each posted notification gets a short-lived thread blocked in `notify_rust::handle_action(id)` until the
//! `ActionInvoked` or `NotificationClosed` signal arrives; actions go to the sink (then the UI thread → the store).
//! Availability = whether `GetServerInformation` answers on the session bus.
//! Verification: TYPE-CHECKED for linux-gnu; RUN in the Linux container against a minimal fake
//! `org.freedesktop.Notifications` service on a private session bus (see README). UNVERIFIED on a real desktop.

use super::{action_for, buttons, ActionSink};
use dringg_app_core::i18n::{t, Msg};
use dringg_app_core::platform::{NotificationAuthorization, NotificationContent, NotificationKind, Notifier};
use notify_rust::{Hint, Notification, NotificationHandle, Timeout, Urgency};
use std::collections::HashMap;
use std::sync::Mutex;

pub struct FreedesktopNotifier {
    app_name: String,
    sink: ActionSink,
    open: Mutex<HashMap<String, NotificationHandle>>,
}

impl FreedesktopNotifier {
    pub fn new(app_name: &str, sink: ActionSink) -> Self {
        FreedesktopNotifier { app_name: app_name.into(), sink, open: Mutex::default() }
    }

    fn build(&self, c: &NotificationContent) -> Notification {
        let mut n = Notification::new();
        n.appname(&self.app_name).summary(&c.title).body(&c.body).icon("call-start");
        for (id, label) in buttons(c.kind) {
            n.action(id, &label);
        }
        match c.kind {
            NotificationKind::IncomingCall => {
                n.action(super::ACTION_DEFAULT, &t(Msg::Show)).urgency(Urgency::Critical).timeout(Timeout::Never).hint(Hint::Category("x-dringg.call.incoming".into())).hint(Hint::Resident(true));
            }
            NotificationKind::MissedCall => {
                n.action(super::ACTION_DEFAULT, &t(Msg::Show)).urgency(Urgency::Low).hint(Hint::Category("x-dringg.call.missed".into()));
            }
        }
        if !c.plays_sound {
            n.hint(Hint::SuppressSound(true));
        }
        n
    }
}

impl Notifier for FreedesktopNotifier {
    fn authorization(&self) -> NotificationAuthorization {
        match notify_rust::get_server_information() {
            Ok(_) => NotificationAuthorization::Authorized,
            Err(_) => NotificationAuthorization::Unavailable,
        }
    }
    /// freedesktop has no permission prompt.
    fn request_authorization(&self) -> NotificationAuthorization {
        self.authorization()
    }
    fn post(&self, content: &NotificationContent) {
        let handle = match self.build(content).show() {
            Ok(h) => h,
            Err(_) => return,
        };
        let id = handle.id();
        if let Ok(mut open) = self.open.lock() {
            open.insert(content.identifier.clone(), handle);
        }
        let identifier = content.identifier.clone();
        let sink = self.sink.clone();
        let _ = std::thread::Builder::new().name("dringg-notify-wait".into()).spawn(move || {
            let _ = notify_rust::handle_action(id, |r: &notify_rust::ActionResponse<'_>| {
                if let notify_rust::ActionResponse::Custom(action) = r {
                    if let Some(a) = action_for(&identifier, Some(action)) {
                        sink(a);
                    }
                }
            });
        });
    }
    fn remove(&self, identifiers: &[String]) {
        let handles: Vec<NotificationHandle> = match self.open.lock() {
            Ok(mut open) => identifiers.iter().filter_map(|i| open.remove(i)).collect(),
            Err(_) => return,
        };
        for h in handles {
            h.close(); // the waiting thread receives NotificationClosed and ends
        }
    }
}
