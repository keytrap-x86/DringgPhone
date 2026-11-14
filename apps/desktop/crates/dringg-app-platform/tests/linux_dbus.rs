//! Linux D-Bus integrations against FAKE session services (no desktop): the ksni tray against a minimal
//! `org.kde.StatusNotifierWatcher`, the freedesktop notifier against a minimal `org.freedesktop.Notifications`.
//! The fakes are `tests/fake_dbus_services.py` (python3-dbus); the container script starts them inside
//! `dbus-run-session`. Every test returns immediately unless `DRINGG_DBUS_FAKES` names the scenario, so a normal
//! `cargo test` (macOS, CI, the container's plain test run) skips them.
//! Verification: RUN in the Linux container only (see README "Linux").
#![cfg(target_os = "linux")]

use dringg_app_core::domain::CallId;
use dringg_app_core::platform::{AppIdentity, NotificationAction, NotificationAuthorization, NotificationContent, NotificationKind, NotificationLevel, Notifier};
use dringg_app_core::presentation::menu_bar::TrayState;
use dringg_app_core::state::AppState;
use dringg_app_platform::notify::freedesktop::FreedesktopNotifier;
use dringg_app_platform::tray::{create_system_tray, tray_view, TrayCommand, TrayError};
use std::process::Command;
use std::sync::{mpsc, Arc, Mutex};
use std::time::{Duration, Instant};

fn scenario() -> String {
    std::env::var("DRINGG_DBUS_FAKES").unwrap_or_default()
}

fn dbus_send(args: &[&str]) -> String {
    let out = Command::new("dbus-send").arg("--session").arg("--print-reply").args(args).output().expect("dbus-send");
    String::from_utf8_lossy(&out.stdout).into_owned() + &String::from_utf8_lossy(&out.stderr)
}

fn wait_for(mut f: impl FnMut() -> bool) {
    let t = Instant::now();
    while !f() {
        assert!(t.elapsed() < Duration::from_secs(10), "timed out");
        std::thread::sleep(Duration::from_millis(50));
    }
}

#[test]
fn tray_registers_and_its_activate_and_status_work() {
    if scenario() != "full" {
        return;
    }
    let (tx, rx) = mpsc::channel();
    let tx = Mutex::new(tx);
    let id = AppIdentity::new(Some("org.dringg.phone.desktop.dev"));
    let mut tray = create_system_tray(&id, &tray_view(&AppState::new()), Arc::new(move |c| {
        let _ = tx.lock().unwrap().send(c);
    }))
    .expect("tray registered with the fake watcher");
    // Find the item's bus name (ksni owns org.kde.StatusNotifierItem-<pid>-<n>).
    let mut name = String::new();
    wait_for(|| {
        let names = dbus_send(&["--dest=org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus.ListNames"]);
        name = names.split('"').find(|s| s.starts_with("org.kde.StatusNotifierItem-")).unwrap_or_default().to_string();
        !name.is_empty()
    });
    let watcher = dbus_send(&["--dest=org.kde.StatusNotifierWatcher", "/StatusNotifierWatcher", "org.freedesktop.DBus.Properties.Get", "string:org.kde.StatusNotifierWatcher", "string:RegisteredStatusNotifierItems"]);
    assert!(watcher.contains("StatusNotifierItem"), "watcher saw the registration: {watcher}");
    let tip = dbus_send(&[&format!("--dest={name}"), "/StatusNotifierItem", "org.freedesktop.DBus.Properties.Get", "string:org.kde.StatusNotifierItem", "string:ToolTip"]);
    assert!(tip.contains("Dringg Phone: no accounts"), "{tip}");
    // A click on the icon (the host calls Activate) -> ShowWindow in the sink.
    dbus_send(&[&format!("--dest={name}"), "/StatusNotifierItem", "org.kde.StatusNotifierItem.Activate", "int32:0", "int32:0"]);
    assert_eq!(rx.recv_timeout(Duration::from_secs(5)).unwrap(), TrayCommand::ShowWindow);
    // The menu is exported (dbusmenu layout contains our labels).
    let layout = dbus_send(&[&format!("--dest={name}"), "/MenuBar", "com.canonical.dbusmenu.GetLayout", "int32:0", "int32:-1", "array:string:"]);
    assert!(layout.contains("Quit Dringg Phone") && layout.contains("Show Dringg Phone"), "{layout}");
    // A state change reaches the bus: an incoming call -> NeedsAttention.
    let mut view = tray_view(&AppState::new());
    view.state = TrayState::Incoming;
    view.tooltip = TrayState::Incoming.accessibility_description().into();
    tray.update(&view);
    wait_for(|| {
        dbus_send(&[&format!("--dest={name}"), "/StatusNotifierItem", "org.freedesktop.DBus.Properties.Get", "string:org.kde.StatusNotifierItem", "string:Status"]).contains("NeedsAttention")
    });
    drop(tray);
}

#[test]
fn tray_without_a_watcher_reports_no_host() {
    if scenario() != "no-watcher" {
        return;
    }
    let id = AppIdentity::new(Some("org.dringg.phone.desktop.dev"));
    match create_system_tray(&id, &tray_view(&AppState::new()), Arc::new(|_| {})) {
        Err(TrayError::NoHost(why)) => eprintln!("NoHost as expected: {why}"),
        Err(e) => panic!("expected NoHost, got {e:?}"),
        Ok(_) => panic!("expected NoHost, got a tray"),
    }
}

fn incoming(call: i32) -> NotificationContent {
    NotificationContent {
        identifier: format!("incoming.{call}"),
        title: "Alice".into(),
        body: "Incoming call on Work".into(),
        kind: NotificationKind::IncomingCall,
        call: CallId(call),
        level: NotificationLevel::Active,
        plays_sound: true,
    }
}

fn fake_log() -> String {
    std::fs::read_to_string(std::env::var("DRINGG_FAKE_NOTIFY_LOG").expect("log path")).unwrap_or_default()
}

#[test]
fn notifications_post_with_actions_route_answer_and_close() {
    if scenario() != "full" {
        return;
    }
    let (tx, rx) = mpsc::channel();
    let tx = Mutex::new(tx);
    let n = FreedesktopNotifier::new("Dringg Phone", Arc::new(move |a| {
        let _ = tx.lock().unwrap().send(a);
    }));
    assert_eq!(n.authorization(), NotificationAuthorization::Authorized);
    n.post(&incoming(7));
    wait_for(|| fake_log().contains("NOTIFY"));
    let log = fake_log();
    assert!(log.contains("summary=Alice") && log.contains("actions=answer,Answer,decline,Decline,default,Show"), "{log}");
    assert!(log.contains("urgency=2"), "critical urgency for a ringing call: {log}");
    let id: String = log.lines().find(|l| l.starts_with("NOTIFY")).unwrap().split("id=").nth(1).unwrap().split_whitespace().next().unwrap().to_string();
    // The user presses Answer: the fake service emits ActionInvoked(id, "answer").
    dbus_send(&["--dest=org.freedesktop.Notifications", "/org/freedesktop/Notifications", "org.dringg.FakeNotifications.Invoke", &format!("uint32:{id}"), "string:answer"]);
    assert_eq!(rx.recv_timeout(Duration::from_secs(5)).unwrap(), NotificationAction::Answer(CallId(7)));
    // A second ringing call that stops ringing: CloseNotification.
    n.post(&incoming(8));
    wait_for(|| fake_log().matches("NOTIFY").count() >= 2);
    n.remove(&["incoming.8".into()]);
    wait_for(|| fake_log().contains("CLOSE"));
    // The body click ("default") opens the window.
    n.post(&incoming(9));
    wait_for(|| fake_log().matches("NOTIFY").count() >= 3);
    let id9: String = fake_log().lines().filter(|l| l.starts_with("NOTIFY")).nth(2).unwrap().split("id=").nth(1).unwrap().split_whitespace().next().unwrap().to_string();
    dbus_send(&["--dest=org.freedesktop.Notifications", "/org/freedesktop/Notifications", "org.dringg.FakeNotifications.Invoke", &format!("uint32:{id9}"), "string:default"]);
    assert_eq!(rx.recv_timeout(Duration::from_secs(5)).unwrap(), NotificationAction::Open);
}

#[test]
fn notifications_unavailable_without_a_service() {
    if scenario() != "no-watcher" {
        return;
    }
    let n = FreedesktopNotifier::new("Dringg Phone", Arc::new(|_| {}));
    assert_eq!(n.authorization(), NotificationAuthorization::Unavailable);
}
