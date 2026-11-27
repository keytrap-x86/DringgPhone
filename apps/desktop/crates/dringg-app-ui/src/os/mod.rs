//! `OsIntegration`: the ONE place the UI crate wires the OS integrations of `dringg-app-platform` into the app (see
//! ARCHITECTURE.md, "OS integration"). Created once at startup by `main.rs` (`install`), never in headless tests unless a
//! test installs fake backends; `--no-os-integration` skips it entirely (no tray icon, notification, autostart or
//! handler write, no single-instance socket) and Settings ▸ General says so.
//!
//! Threads: every OS callback (tray click, notification action, forwarded launch, network path, wake, audio poll) only
//! sends an [`OsEvent`] into ONE futures channel; a GPUI foreground task (`cx.spawn`) drains it on the UI thread — the
//! same mechanism GPUI itself uses to wake the main thread from another thread (`ForegroundExecutor::spawn`; on
//! Windows `PlatformDispatcher::dispatch_on_main_thread` posts `WM_GPUI_TASK_DISPATCHED_ON_MAIN_THREAD`,
//! `gpui-pre-windows-0.3.12/src/dispatcher.rs` lines 118-131). Store intents still go through the intent queue.

use crate::app::{self, intents, DringgApp, IntentContext};
use dringg_app_core::intents::{NetworkCoordinator, NotificationRoute};
use dringg_app_core::platform::{AppIdentity, NetworkPathSnapshot, NetworkPathSource, NotificationAction, NotificationAuthorization, Notifier, WakeSource};
use dringg_app_core::presentation::settings::SettingsPane;
use dringg_app_core::state::AppState;
use dringg_app_platform::audio::{MicrophoneAccess, PollingAudioHardwareSource};
use dringg_app_platform::autostart::{Autostart, AutostartState};
use dringg_app_platform::instance::{Forwarded, InstanceServer};
use dringg_app_platform::links::parse_call_link;
use dringg_app_platform::notify::{ChannelNotifier, GatedNotifier, NotificationWorker, NotifierOp, UnavailableNotifier};
use dringg_app_platform::ringtone::RingtonePlayer;
use dringg_app_platform::tray::{tray_view, FakeTray, TrayBackend, TrayCommand, TrayError, TrayView};
use dringg_app_platform::url_handler::{HandlerStatus, UrlHandlerRegistrar};
use dringg_app_core::platform::AudioHardwareSource;
use futures::channel::mpsc::{unbounded, UnboundedSender};
use futures::StreamExt;
use gpui_kit::{App, Global};
use std::cell::RefCell;
use std::path::PathBuf;
use std::rc::Rc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

/// Everything OS callbacks hand to the UI thread.
#[derive(Debug)]
pub enum OsEvent {
    Tray(TrayCommand),
    Notification(NotificationAction),
    /// For the GPUI notification path (Windows): run on the UI thread.
    NotifierOp(NotifierOp),
    Forwarded(Forwarded),
    Path(NetworkPathSnapshot),
    Wake,
    AudioPoll,
}

/// How notifications are delivered.
pub enum NotifierKind {
    /// No system notifications (macOS development build; Settings shows no notification row).
    None,
    /// Linux: `org.freedesktop.Notifications` through notify-rust.
    #[cfg(target_os = "linux")]
    Freedesktop,
    /// Windows: GPUI's `SystemNotification` (WinRT toast) on the UI thread.
    Gpui,
    /// Tests: every operation recorded, authorised.
    Recorder(Arc<Mutex<Vec<NotifierOp>>>),
}

pub enum TrayKind {
    None,
    System,
    /// Tests: the views the tray would show.
    Fake(Rc<RefCell<Vec<TrayView>>>),
}

/// The OS pieces `install` wires in (production: [`OsBackends::system`]; tests: fakes).
pub struct OsBackends {
    pub autostart: Option<Arc<dyn Autostart>>,
    pub handler: Option<Arc<dyn UrlHandlerRegistrar>>,
    pub notifier: NotifierKind,
    pub tray: TrayKind,
    pub network: Option<Box<dyn NetworkPathSource>>,
    pub wake: Option<Box<dyn WakeSource>>,
    pub audio_poll: Option<Arc<PollingAudioHardwareSource>>,
    pub ringtone: Option<Box<dyn RingtonePlayer>>,
    pub microphone: MicrophoneAccess,
    pub instance: Option<InstanceServer>,
    /// The DNS servers the engine was created with (Windows; empty elsewhere).
    pub dns_at_start: Vec<String>,
}

impl OsBackends {
    /// Nothing at all (tests add what they need).
    pub fn none() -> OsBackends {
        OsBackends {
            autostart: None,
            handler: None,
            notifier: NotifierKind::None,
            tray: TrayKind::None,
            network: None,
            wake: None,
            audio_poll: None,
            ringtone: None,
            microphone: MicrophoneAccess::NotApplicable,
            instance: None,
            dns_at_start: Vec::new(),
        }
    }

    /// The real integrations of this OS.
    pub fn system(identity: &AppIdentity, exe: PathBuf, instance: Option<InstanceServer>) -> OsBackends {
        use dringg_app_platform::{fsutil, HostOs, HOST_OS};
        #[cfg(target_os = "linux")]
        if let Some(data_home) = fsutil::xdg_data_home() {
            if let Err(error) = dringg_app_platform::linux_desktop::install(identity, &exe, &data_home) {
                eprintln!("[dringg] could not install the app launcher and icon: {error}");
            }
        }
        let offered = matches!(HOST_OS, HostOs::Windows | HostOs::Linux);
        let autostart: Option<Arc<dyn Autostart>> =
            offered.then(|| Arc::new(dringg_app_platform::autostart::SystemAutostart::new(identity.clone(), exe.clone(), fsutil::xdg_config_home())) as Arc<dyn Autostart>);
        let handler: Option<Arc<dyn UrlHandlerRegistrar>> = offered.then(|| {
            Arc::new(dringg_app_platform::url_handler::SystemRegistrar::new(identity.clone(), exe.clone(), fsutil::xdg_data_home(), fsutil::xdg_config_home())) as Arc<dyn UrlHandlerRegistrar>
        });
        #[cfg(target_os = "linux")]
        let notifier = NotifierKind::Freedesktop;
        #[cfg(windows)]
        let notifier = NotifierKind::Gpui;
        #[cfg(not(any(target_os = "linux", windows)))]
        let notifier = NotifierKind::None;
        OsBackends {
            autostart,
            handler,
            notifier,
            tray: TrayKind::System,
            network: Some(dringg_app_platform::network::system_path_source()),
            wake: Some(dringg_app_platform::wake::system_wake_source()),
            audio_poll: Some(Arc::new(PollingAudioHardwareSource::new(Duration::from_secs(3)))),
            ringtone: offered.then(dringg_app_platform::ringtone::system_ringtone),
            microphone: dringg_app_platform::audio::microphone_access(),
            instance,
            dns_at_start: dringg_app_platform::dns::system_dns_servers(),
        }
    }
}

/// What Settings ▸ General shows for the tray.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum TrayAvailability {
    Shown,
    /// The user turned it off.
    Hidden,
    /// The OS could show one but nothing hosts it (Linux without a StatusNotifierItem host).
    NoHost(String),
    Failed(String),
    /// Not offered (no row).
    NotOffered,
}

/// Marks a run with `--no-os-integration` (Settings ▸ General says so).
pub struct OsIntegrationDisabled;
impl Global for OsIntegrationDisabled {}

pub struct OsIntegration {
    identity: AppIdentity,
    tray_kind: TrayKind,
    tray: Option<Box<dyn TrayBackend>>,
    pub tray_availability: TrayAvailability,
    autostart: Option<Arc<dyn Autostart>>,
    handler: Option<Arc<dyn UrlHandlerRegistrar>>,
    pub autostart_state: Option<AutostartState>,
    pub handler_status: Option<HandlerStatus>,
    /// Shown under the row that failed (`autostart` / `handler`).
    pub last_error: Option<(&'static str, String)>,
    notifications: NotificationWorker,
    foreground: Arc<AtomicBool>,
    audio_poll: Option<Arc<PollingAudioHardwareSource>>,
    ringtone: Option<Box<dyn RingtonePlayer>>,
    ringtone_requested: bool,
    audio_pane_open: bool,
    pub microphone: MicrophoneAccess,
    coordinator: Arc<Mutex<NetworkCoordinator>>,
    last_state: AppState,
    tx: UnboundedSender<OsEvent>,
    network: Option<Box<dyn NetworkPathSource>>,
    wake: Option<Box<dyn WakeSource>>,
    _instance: Option<InstanceServer>,
    dns_at_start: Vec<String>,
    dns_change_logged: bool,
}

impl Global for OsIntegration {}

fn sender_sink<T: Send + 'static>(tx: &UnboundedSender<OsEvent>, f: impl Fn(T) -> OsEvent + Send + Sync + 'static) -> Arc<dyn Fn(T) + Send + Sync> {
    let tx = tx.clone();
    Arc::new(move |v| {
        let _ = tx.unbounded_send(f(v));
    })
}

fn create_tray(kind: &TrayKind, identity: &AppIdentity, view: &TrayView, tx: &UnboundedSender<OsEvent>) -> Result<Box<dyn TrayBackend>, TrayError> {
    match kind {
        TrayKind::None => Err(TrayError::Unsupported),
        TrayKind::System => dringg_app_platform::tray::create_system_tray(identity, view, sender_sink(tx, OsEvent::Tray)),
        TrayKind::Fake(views) => {
            let mut f = FakeTray { views: views.clone() };
            f.update(view);
            Ok(Box::new(f))
        }
    }
}

fn availability(r: &Result<Box<dyn TrayBackend>, TrayError>) -> TrayAvailability {
    match r {
        Ok(_) => TrayAvailability::Shown,
        Err(TrayError::NoHost(why)) => TrayAvailability::NoHost(why.clone()),
        Err(TrayError::Failed(why)) => TrayAvailability::Failed(why.clone()),
        Err(TrayError::Unsupported) => TrayAvailability::NotOffered,
    }
}

/// Wires the backends in. Call once, after `app::init`, on the UI thread (the tray must be created there).
pub fn install(backends: OsBackends, cx: &mut App) {
    let (tx, mut rx) = unbounded::<OsEvent>();
    let (store, identity, prefs, model) = {
        let a = cx.global::<DringgApp>();
        (a.store.clone(), a.identity.clone(), a.prefs.clone(), a.model.clone())
    };
    // GPUI quits on its own when the last window closes on Windows/Linux (`QuitMode::Default`); the app decides itself
    // (close-to-tray, or `app::request_quit`, which stops the engine first).
    cx.set_quit_mode(gpui_kit::QuitMode::Explicit);

    let foreground = Arc::new(AtomicBool::new(false));
    let notifier: Arc<dyn Notifier> = match &backends.notifier {
        NotifierKind::None => Arc::new(UnavailableNotifier),
        #[cfg(target_os = "linux")]
        NotifierKind::Freedesktop => {
            Arc::new(dringg_app_platform::notify::freedesktop::FreedesktopNotifier::new("Dringg Phone", sender_sink(&tx, OsEvent::Notification)))
        }
        NotifierKind::Gpui => {
            #[cfg(windows)]
            cx.set_app_identity(identity.app_id(), "Dringg Phone");
            let action_tx = tx.clone();
            cx.on_system_notification_response(move |r, _| {
                if let Some(a) = dringg_app_platform::notify::action_for(&r.tag, r.action_id.as_deref()) {
                    let _ = action_tx.unbounded_send(OsEvent::Notification(a));
                }
            });
            let op_tx = tx.clone();
            Arc::new(ChannelNotifier::new(NotificationAuthorization::Authorized, Box::new(move |op| {
                let _ = op_tx.unbounded_send(OsEvent::NotifierOp(op));
            })))
        }
        NotifierKind::Recorder(rec) => {
            let rec = rec.clone();
            Arc::new(ChannelNotifier::new(NotificationAuthorization::Authorized, Box::new(move |op| rec.lock().unwrap_or_else(|p| p.into_inner()).push(op))))
        }
    };
    let notifications = NotificationWorker::start(Arc::new(
        GatedNotifier::new(notifier, foreground.clone()).with_custom_ringtone(backends.ringtone.is_some()),
    ));

    let state = store.state();
    let (tray, tray_availability) = if prefs.show_tray_item() {
        let r = create_tray(&backends.tray, &identity, &tray_view(&state), &tx);
        let a = availability(&r);
        (r.ok(), a)
    } else if matches!(backends.tray, TrayKind::None) {
        (None, TrayAvailability::NotOffered)
    } else {
        (None, TrayAvailability::Hidden)
    };

    let coordinator = Arc::new(Mutex::new(NetworkCoordinator::new(1.0)));
    coordinator.lock().unwrap_or_else(|p| p.into_inner()).start();
    if let Some(n) = &backends.network {
        let t = tx.clone();
        n.start(Box::new(move |s| {
            let _ = t.unbounded_send(OsEvent::Path(s));
        }));
    }
    if let Some(w) = &backends.wake {
        let t = tx.clone();
        w.start(Box::new(move || {
            let _ = t.unbounded_send(OsEvent::Wake);
        }));
    }
    if let Some(p) = &backends.audio_poll {
        let t = tx.clone();
        p.start(Box::new(move || {
            let _ = t.unbounded_send(OsEvent::AudioPoll);
        }));
    }
    let mut instance = backends.instance;
    if let Some(server) = instance.as_mut() {
        let t = tx.clone();
        server.serve(Box::new(move |m| {
            let _ = t.unbounded_send(OsEvent::Forwarded(m));
        }));
    }

    cx.set_global(OsIntegration {
        identity,
        tray_kind: backends.tray,
        tray,
        tray_availability,
        autostart_state: backends.autostart.as_ref().map(|a| a.state()),
        handler_status: backends.handler.as_ref().map(|h| h.status()),
        autostart: backends.autostart,
        handler: backends.handler,
        last_error: None,
        notifications,
        foreground,
        audio_poll: backends.audio_poll,
        ringtone: backends.ringtone,
        ringtone_requested: false,
        audio_pane_open: false,
        microphone: backends.microphone,
        coordinator,
        last_state: AppState::new(),
        tx,
        network: backends.network,
        wake: backends.wake,
        _instance: instance,
        dns_at_start: backends.dns_at_start,
        dns_change_logged: false,
    });

    cx.observe(&model, |model, cx| {
        let state = model.read(cx).state.clone();
        state_changed(state, cx);
    })
    .detach();
    let initial = model.read(cx).state.clone();
    state_changed(initial, cx);

    cx.spawn(async move |cx| {
        while let Some(ev) = rx.next().await {
            cx.update(|cx| handle(ev, cx));
        }
    })
    .detach();
}

/// Stops the OS sources (on quit).
pub fn shutdown(cx: &mut App) {
    if let Some(os) = cx.try_global::<OsIntegration>() {
        if let Some(n) = &os.network {
            n.stop();
        }
        if let Some(w) = &os.wake {
            w.stop();
        }
        if let Some(p) = &os.audio_poll {
            p.stop();
        }
    }
    if cx.has_global::<OsIntegration>() {
        let os = cx.global_mut::<OsIntegration>();
        if let Some(mut ringtone) = os.ringtone.take() {
            ringtone.stop();
        }
        os.ringtone_requested = false;
        os.tray = None;
        // Unix: removes the instance socket (the quit path ends with `process::exit`, which runs no destructors).
        os._instance = None;
    }
}

fn state_changed(state: AppState, cx: &mut App) {
    if !cx.has_global::<OsIntegration>() {
        return;
    }
    let os = cx.global_mut::<OsIntegration>();
    let should_ring = dringg_app_core::presentation::ringtone::should_ring(&state);
    if should_ring != os.ringtone_requested {
        os.ringtone_requested = should_ring;
        if let Some(ringtone) = os.ringtone.as_mut() {
            if should_ring {
                if let Err(error) = ringtone.start() {
                    eprintln!("[dringg] ringtone unavailable: {error}");
                }
            } else {
                ringtone.stop();
            }
        }
    }
    os.notifications.state_changed(&os.last_state, &state);
    // An incoming call brings the main window in front of everything and keeps it there while it rings; deferred
    // because this may run inside a window update.
    match dringg_app_core::presentation::app_status::incoming_attention(&os.last_state, &state) {
        dringg_app_core::presentation::app_status::IncomingAttention::Raise => cx.defer(|cx| {
            app::show_call_window(cx);
            let _ = dringg_app_platform::foreground::raise(crate::call_window::CALL_WINDOW_TITLE, true);
        }),
        dringg_app_core::presentation::app_status::IncomingAttention::Release => {
            cx.defer(|_| dringg_app_platform::foreground::release(crate::call_window::CALL_WINDOW_TITLE))
        }
        dringg_app_core::presentation::app_status::IncomingAttention::Unchanged => {}
    }
    let os = cx.global_mut::<OsIntegration>();
    if let Some(t) = os.tray.as_mut() {
        t.update(&tray_view(&state));
    }
    let live = state.calls.values().any(|c| !c.is_ended());
    if let Some(p) = &os.audio_poll {
        p.set_active(live || os.audio_pane_open);
    }
    os.last_state = state;
}

fn schedule_network_poll(cx: &mut App) {
    let coord = cx.global::<OsIntegration>().coordinator.clone();
    cx.spawn(async move |cx| {
        cx.background_executor().timer(Duration::from_millis(1100)).await;
        cx.update(|cx| {
            intents::submit(cx, move |s| {
                let now = s.clock().now();
                coord.lock().unwrap_or_else(|p| p.into_inner()).poll_and_run(s, now);
            })
        });
    })
    .detach();
}

/// Handles one OS event on the UI thread (public for tests that inject events).
pub fn handle(ev: OsEvent, cx: &mut App) {
    match ev {
        OsEvent::Tray(TrayCommand::ShowWindow) => {
            if cx.global::<DringgApp>().model.read(cx).state.live_calls().is_empty() { app::show_main_window(cx); }
            else { app::show_call_window(cx); }
        },
        OsEvent::Tray(TrayCommand::Settings) => app::open_settings(None, cx),
        OsEvent::Tray(TrayCommand::Quit) => app::quit_confirming_calls(cx),
        OsEvent::Tray(TrayCommand::EndCall(id)) => intents::submit(cx, move |s| {
            let _ = s.hang_up(id);
        }),
        OsEvent::Notification(action) => {
            let (store, queue) = {
                let c = cx.global::<IntentContext>();
                (c.store.clone(), c.queue.clone())
            };
            let (otx, orx) = futures::channel::oneshot::channel();
            queue.submit(move || {
                let _ = otx.send(store.handle_notification_action(action));
            });
            cx.spawn(async move |cx| {
                if let Ok(NotificationRoute::ShowCalls) = orx.await {
                    cx.update(|cx| {
                        app::show_call_window(cx);
                    });
                }
            })
            .detach();
        }
        OsEvent::NotifierOp(op) => gpui_notification(op, cx),
        OsEvent::Forwarded(msg) => open_call_links(&msg.links, cx),
        OsEvent::Path(snapshot) => {
            let coord = cx.global::<OsIntegration>().coordinator.clone();
            intents::submit(cx, move |s| {
                let now = s.clock().now();
                coord.lock().unwrap_or_else(|p| p.into_inner()).receive_path(s, snapshot, now);
            });
            schedule_network_poll(cx);
            check_dns(cx);
        }
        OsEvent::Wake => {
            let coord = cx.global::<OsIntegration>().coordinator.clone();
            intents::submit(cx, move |s| {
                let now = s.clock().now();
                coord.lock().unwrap_or_else(|p| p.into_inner()).receive_wake(now);
            });
            schedule_network_poll(cx);
        }
        OsEvent::AudioPoll => {
            let model = cx.global::<DringgApp>().model.clone();
            model.update(cx, |m, cx| m.audio_job(cx, |am, s| am.hardware_changed(s)));
        }
    }
}

/// Windows: the engine keeps the DNS servers it was created with (core limitation); say so once when they changed.
fn check_dns(cx: &mut App) {
    if !cfg!(windows) {
        return;
    }
    let os = cx.global_mut::<OsIntegration>();
    if os.dns_change_logged {
        return;
    }
    let now = dringg_app_platform::dns::system_dns_servers();
    if now != os.dns_at_start {
        os.dns_change_logged = true;
        eprintln!("[dringg] the system's DNS servers changed since start; the engine keeps the previous ones until the app restarts (core limitation)");
    }
}

fn gpui_notification(op: NotifierOp, cx: &mut App) {
    match op {
        NotifierOp::Post(c) => {
            let actions = dringg_app_platform::notify::buttons(c.kind)
                .iter()
                .map(|(id, label)| gpui_kit::SystemNotificationAction { id: (*id).into(), label: label.clone().into() })
                .collect();
            cx.show_system_notification(gpui_kit::SystemNotification { tag: c.identifier.into(), title: c.title.into(), body: c.body.into(), actions });
        }
        NotifierOp::Remove(ids) => {
            for id in ids {
                cx.dismiss_system_notification(&id);
            }
        }
    }
}

/// Call links from this launch or a forwarded one: the window comes forward and the FIRST valid link pre-fills the
/// dial field. Nothing is dialled; invalid links are ignored.
pub fn open_call_links(links: &[String], cx: &mut App) {
    app::show_main_window(cx);
    if let Some(req) = links.iter().find_map(|l| parse_call_link(l).ok()) {
        eprintln!("[dringg] {} link received: the dial field is pre-filled (nothing is dialled)", req.scheme.as_str());
        let dest = req.destination;
        app::with_main(cx, move |m, window, cx| m.prefill_dial(dest, window, cx));
    }
}

/// The main window gained or lost focus (incoming-call notifications are suppressed while it is focused).
pub fn set_foreground(active: bool, cx: &App) {
    if let Some(os) = cx.try_global::<OsIntegration>() {
        os.foreground.store(active, Ordering::SeqCst);
    }
}

/// Whether closing the main window keeps the app running (a tray icon is shown and the preference is on).
pub fn keeps_running_after_close(cx: &App) -> bool {
    let Some(os) = cx.try_global::<OsIntegration>() else { return false };
    os.tray.is_some() && cx.global::<DringgApp>().prefs.keep_running_in_tray()
}

/// The settings window shows `pane` (`None` = closed): arms audio polling for the Audio pane, re-reads the statuses
/// for General.
pub fn settings_pane_shown(pane: Option<SettingsPane>, cx: &mut App) {
    if !cx.has_global::<OsIntegration>() {
        return;
    }
    let os = cx.global_mut::<OsIntegration>();
    os.audio_pane_open = pane == Some(SettingsPane::Audio);
    let live = os.last_state.calls.values().any(|c| !c.is_ended());
    if let Some(p) = &os.audio_poll {
        p.set_active(live || os.audio_pane_open);
    }
    if pane == Some(SettingsPane::General) {
        refresh_statuses(cx);
    }
}

/// Re-reads autostart / handler / notification status from the system.
pub fn refresh_statuses(cx: &mut App) {
    if !cx.has_global::<OsIntegration>() {
        return;
    }
    let os = cx.global_mut::<OsIntegration>();
    os.autostart_state = os.autostart.as_ref().map(|a| a.state());
    os.handler_status = os.handler.as_ref().map(|h| h.status());
    os.notifications.refresh();
}

pub fn notification_status(cx: &App) -> Option<NotificationAuthorization> {
    cx.try_global::<OsIntegration>().map(|os| os.notifications.authorization())
}

pub fn set_show_tray(on: bool, cx: &mut App) {
    if !cx.has_global::<OsIntegration>() {
        return;
    }
    cx.global::<DringgApp>().prefs.set_show_tray_item(on);
    let state = cx.global::<DringgApp>().store.state();
    let os = cx.global_mut::<OsIntegration>();
    if on && os.tray.is_none() {
        let r = create_tray(&os.tray_kind, &os.identity, &tray_view(&state), &os.tx);
        os.tray_availability = availability(&r);
        os.tray = r.ok();
    } else if !on {
        os.tray = None;
        os.tray_availability = TrayAvailability::Hidden;
    }
}

pub fn set_keep_running(on: bool, cx: &mut App) {
    cx.global::<DringgApp>().prefs.set_keep_running_in_tray(on);
}

pub fn set_autostart(on: bool, cx: &mut App) {
    if !cx.has_global::<OsIntegration>() {
        return;
    }
    let os = cx.global_mut::<OsIntegration>();
    if let Some(a) = os.autostart.clone() {
        os.last_error = a.set_enabled(on).err().map(|e| ("autostart", e));
        os.autostart_state = Some(a.state());
    }
}

pub fn register_handler(cx: &mut App) {
    if !cx.has_global::<OsIntegration>() {
        return;
    }
    let os = cx.global_mut::<OsIntegration>();
    if let Some(h) = os.handler.clone() {
        match h.register() {
            Ok(s) => {
                os.handler_status = Some(s);
                os.last_error = None;
            }
            Err(e) => {
                os.last_error = Some(("handler", e));
                os.handler_status = Some(h.status());
            }
        }
    }
}

/// The settings page where Windows asks the user to confirm a default app.
pub fn handler_settings_uri(cx: &App) -> Option<&'static str> {
    cx.try_global::<OsIntegration>().and_then(|os| os.handler.as_ref()).and_then(|h| h.system_settings_uri())
}
