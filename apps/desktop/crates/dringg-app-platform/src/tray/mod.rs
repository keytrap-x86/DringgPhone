//! The tray icon: its menu model (from `presentation::menu_bar`, pure, tested), generated status icons, and the
//! per-OS backends.
//!
//! | OS | Backend | Event loop | Verification |
//! |---|---|---|---|
//! | Windows | `tray-icon` 0.26 (Shell_NotifyIcon + a hidden message window on the creating thread) | must be created on GPUI's main thread: GPUI's Windows loop (`gpui-pre-windows-0.3.12/src/platform.rs` `run`, lines 575-589: `GetMessageW(None)` + `DispatchMessageW`) dispatches the messages of EVERY window of that thread, including tray-icon's; menu/click callbacks then run on the main thread and only push a [`TrayCommand`] into the sink | TYPE-CHECKED for x86_64-pc-windows-msvc, UNVERIFIED AT RUNTIME |
//! | macOS (development) | `tray-icon` (NSStatusItem) on the main thread (GPUI runs NSApplication) | as Windows | TYPE-CHECKED (host build); NOT RUN: creating it would put an item into the owner's menu bar |
//! | Linux | `ksni` 0.3 (StatusNotifierItem + dbusmenu over the D-Bus session bus, zbus + async-io, no GTK); it runs its own service thread | callbacks run on ksni's thread and only push into the sink | TYPE-CHECKED for linux-gnu; RUN in the Linux container against a session bus (see README) |
//!
//! When Linux has no StatusNotifierWatcher (GNOME without the AppIndicator extension), `create_system_tray` returns
//! [`TrayError::NoHost`] and the app quits when its window is closed (Settings says why).
//!
//! The sink is how the UI thread learns about clicks: the UI crate passes a closure that sends into a futures channel
//! drained by a GPUI foreground task (`cx.spawn`), the same pattern as the store subscription (`AppModel`).

// Keep the pure icon/model API available when a shell supplies its own tray.
pub mod icons;
#[cfg(all(feature = "native-tray", target_os = "linux"))]
mod ksni_backend;
#[cfg(all(feature = "native-tray", any(windows, target_os = "macos")))]
mod tray_icon_backend;

use dringg_app_core::domain::CallId;
use dringg_app_core::i18n::{t, Msg};
use dringg_app_core::tr;
use dringg_app_core::platform::AppIdentity;
use dringg_app_core::presentation::menu_bar::{menu_items, MenuItem, TrayState};
use dringg_app_core::state::AppState;
use std::sync::Arc;

/// What a tray click asks the app to do.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum TrayCommand {
    ShowWindow,
    Settings,
    Quit,
    /// Hang up an active call or decline a ringing one.
    EndCall(CallId),
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum TrayEntry {
    /// `id` None = informational (disabled).
    Item { id: Option<String>, label: String },
    Separator,
}

/// Everything a backend shows.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct TrayView {
    pub state: TrayState,
    pub tooltip: String,
    pub entries: Vec<TrayEntry>,
}

pub const ID_SHOW: &str = "show";
pub const ID_SETTINGS: &str = "settings";
pub const ID_QUIT: &str = "quit";

fn end_call_id(call: CallId) -> String {
    format!("call:{}:end", call.0)
}

/// The tray view of `state` (menu from `presentation::menu_bar::menu_items`; texts there are already sanitised).
pub fn tray_view(state: &AppState) -> TrayView {
    let info = |label: String| TrayEntry::Item { id: None, label };
    let mut entries = Vec::new();
    for item in menu_items(state) {
        match item {
            MenuItem::Header(t) | MenuItem::Info(t) => entries.push(info(t)),
            MenuItem::Account { title, status } => entries.push(info(format!("{title} \u{2014} {status}"))),
            MenuItem::Call { id, title, status, action_title } => {
                entries.push(info(format!("{title} \u{2014} {status}")));
                entries.push(TrayEntry::Item { id: Some(end_call_id(id)), label: tr!(Msg::TrayCallAction, action = action_title, title = title) });
            }
            MenuItem::Separator => entries.push(TrayEntry::Separator),
            MenuItem::ShowWindow => entries.push(TrayEntry::Item { id: Some(ID_SHOW.into()), label: t(Msg::TrayShowWindow) }),
            MenuItem::Settings => entries.push(TrayEntry::Item { id: Some(ID_SETTINGS.into()), label: t(Msg::TraySettings) }),
            MenuItem::Quit => entries.push(TrayEntry::Item { id: Some(ID_QUIT.into()), label: t(Msg::TrayQuit) }),
        }
    }
    let s = TrayState::compute(state);
    TrayView { state: s, tooltip: s.accessibility_description(), entries }
}

/// The command of a menu id (anything unknown is ignored).
pub fn command_for(id: &str) -> Option<TrayCommand> {
    match id {
        ID_SHOW => Some(TrayCommand::ShowWindow),
        ID_SETTINGS => Some(TrayCommand::Settings),
        ID_QUIT => Some(TrayCommand::Quit),
        other => {
            let n = other.strip_prefix("call:")?.strip_suffix(":end")?;
            n.parse::<i32>().ok().map(|n| TrayCommand::EndCall(CallId(n)))
        }
    }
}

pub type CommandSink = Arc<dyn Fn(TrayCommand) + Send + Sync>;

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum TrayError {
    /// The OS could show a tray but nothing hosts it now (Linux: no StatusNotifierWatcher/host on the session bus).
    NoHost(String),
    Failed(String),
    /// Not provided on this OS.
    Unsupported,
}

/// A live tray icon. Lives on the thread that created it (the UI thread); `update` is cheap when nothing changed.
pub trait TrayBackend {
    fn update(&mut self, view: &TrayView);
}

/// Records the views it was given (tests).
#[derive(Default)]
pub struct FakeTray {
    pub views: std::rc::Rc<std::cell::RefCell<Vec<TrayView>>>,
}

impl TrayBackend for FakeTray {
    fn update(&mut self, view: &TrayView) {
        let mut v = self.views.borrow_mut();
        if v.last() != Some(view) {
            v.push(view.clone());
        }
    }
}

/// Creates the system tray icon. MUST be called on the UI (main) thread on Windows and macOS.
pub fn create_system_tray(identity: &AppIdentity, view: &TrayView, sink: CommandSink) -> Result<Box<dyn TrayBackend>, TrayError> {
    #[cfg(all(feature = "native-tray", any(windows, target_os = "macos")))]
    {
        let _ = identity;
        tray_icon_backend::create(view, sink)
    }
    #[cfg(all(feature = "native-tray", target_os = "linux"))]
    {
        ksni_backend::create(identity, view, sink)
    }
    #[cfg(not(all(feature = "native-tray", any(windows, target_os = "macos", target_os = "linux"))))]
    {
        let _ = (identity, view, sink);
        Err(TrayError::Unsupported)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use dringg_app_core::domain::*;
    use dringg_app_core::reducer::reduce;
    use dringg_app_core::state::AccountProfile;

    #[test]
    fn menu_model_to_tray_entries() {
        let mut s = AppState::new();
        let v = tray_view(&s);
        assert_eq!(v.state, TrayState::NoAccounts);
        assert_eq!(v.tooltip, "Dringg Phone: no accounts");
        assert_eq!(
            v.entries,
            vec![
                TrayEntry::Item { id: None, label: "Accounts".into() },
                TrayEntry::Item { id: None, label: "No accounts".into() },
                TrayEntry::Separator,
                TrayEntry::Item { id: Some("show".into()), label: t(Msg::TrayShowWindow) },
                TrayEntry::Item { id: Some("settings".into()), label: t(Msg::TraySettings) },
                TrayEntry::Item { id: Some("quit".into()), label: t(Msg::TrayQuit) },
            ]
        );
        let mut acc = StoredAccount::new(Uuid(1), "1003", "pbx");
        acc.enabled = true;
        s.profile_upserted(AccountProfile::with_engine(acc, AccountId(1)));
        let t = Timestamp(1_000_000);
        s = reduce(&s, &Event::Registration { account: AccountId(1), state: RegistrationState::Registered, sip_status: 200, reason: String::new() }, t);
        let ev = |id, st| Event::CallState { call: CallId(id), account: AccountId(1), state: st, direction: CallDirection::Incoming, remote_uri: "\"Bob\u{202E}\" <sip:bob@x>".into(), sip_status: 0, reason: String::new() };
        s = reduce(&s, &ev(4, CallState::Incoming), t);
        let v = tray_view(&s);
        assert_eq!(v.state, TrayState::Incoming);
        assert!(v.entries.contains(&TrayEntry::Item { id: None, label: "1003@pbx \u{2014} Registered".into() }));
        assert!(v.entries.contains(&TrayEntry::Item { id: Some("call:4:end".into()), label: "Decline: Bob".into() }));
        s = reduce(&s, &ev(4, CallState::Active), t);
        assert!(tray_view(&s).entries.contains(&TrayEntry::Item { id: Some("call:4:end".into()), label: "Hang Up: Bob".into() }));
        assert_eq!(tray_view(&s).state, TrayState::InCall);
    }

    #[test]
    fn menu_ids_to_commands() {
        assert_eq!(command_for("show"), Some(TrayCommand::ShowWindow));
        assert_eq!(command_for("settings"), Some(TrayCommand::Settings));
        assert_eq!(command_for("quit"), Some(TrayCommand::Quit));
        assert_eq!(command_for("call:12:end"), Some(TrayCommand::EndCall(CallId(12))));
        assert_eq!(command_for(&end_call_id(CallId(-3))), Some(TrayCommand::EndCall(CallId(-3))));
        for bad in ["", "call:x:end", "call:1", "call:1:answer", "Quit", "call::end"] {
            assert_eq!(command_for(bad), None, "{bad}");
        }
    }
}
