//! `--autopilot <destination>`: drives the real app through its own UI handlers, like a user, and quits with 0 (ok) or
//! 1 (failed). Clicks are GPUI-dispatched mouse events (`Window::dispatch_event`: hit testing -> the button's own
//! `on_click`) at the laid-out centre of the control in the last painted frame (`widgets::probed` records it); text is
//! typed with `Window::dispatch_keystroke` into the focused input. A hidden window gets no frames from the platform, so
//! one unpresented frame is drawn before clicking (trial finding: a click hits the last painted frame).
//!
//! Script: Add account… (main window) -> Settings ▸ Accounts, form open -> user, server, password, SRTP Mandatory,
//! opt-in -> Save -> wait Registered -> type destination -> Call -> wait Active + media + SRTP -> RTP counters ->
//! Hang up -> Ended -> Delete… -> Delete (removes the saved account and its credential item) -> Quit.
//! The password comes from the environment and is never printed.

use crate::app::{self, AppModel, DringgApp};
use crate::widgets::Probes;
use dringg_app_core::domain::{CallState, MediaState};
use dringg_app_core::state::{AppState, EngineStatus};
use gpui_kit::*;
use std::time::{Duration, Instant};

pub struct Script {
    pub user: String,
    pub server: String,
    pub password: String,
    pub destination: String,
}

impl std::fmt::Debug for Script {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("Script").field("user", &self.user).field("server", &self.server).field("destination", &self.destination).finish_non_exhaustive()
    }
}

fn log(started: Instant, s: &str) {
    eprintln!("[{:>6.3}s autopilot] {s}", started.elapsed().as_secs_f64());
}

async fn until(cx: &mut AsyncApp, max: Duration, model: &Entity<AppModel>, pred: impl Fn(&AppState) -> bool) -> bool {
    let deadline = Instant::now() + max;
    loop {
        if model.read_with(cx, |m, _| pred(&m.state)) {
            return true;
        }
        if Instant::now() >= deadline {
            return false;
        }
        cx.background_executor().timer(Duration::from_millis(40)).await;
    }
}

async fn pause(cx: &mut AsyncApp, ms: u64) {
    cx.background_executor().timer(Duration::from_millis(ms)).await;
}

fn main_handle(cx: &mut AsyncApp) -> Option<AnyWindowHandle> {
    cx.update(|cx| cx.global::<DringgApp>().main_window.as_ref().map(|(h, _)| *h))
}

fn settings_handle(cx: &mut AsyncApp) -> Option<AnyWindowHandle> {
    cx.update(|cx| cx.global::<DringgApp>().settings_window.as_ref().map(|(h, _)| *h))
}

/// Clicks the probed control `name` in `handle` through GPUI's hit testing. Returns whether bounds were known.
fn click(cx: &mut AsyncApp, handle: AnyWindowHandle, name: &str, started: Instant) -> bool {
    let name: SharedString = name.to_string().into();
    cx.update_window(handle, |_, window, cx| {
        if !window.is_visible() {
            window.refresh();
            window.draw(cx).clear(cx);
        }
        let key = (handle.window_id(), name.clone());
        let bounds = cx.global::<Probes>().bounds.borrow().get(&key).copied();
        match bounds {
            Some(b) => {
                let position = b.center();
                let modifiers = Modifiers::default();
                window.dispatch_event(PlatformInput::MouseMove(MouseMoveEvent { position, pressed_button: None, modifiers }), cx);
                window.dispatch_event(PlatformInput::MouseDown(MouseDownEvent { button: MouseButton::Left, position, modifiers, click_count: 1, first_mouse: false }), cx);
                window.dispatch_event(PlatformInput::MouseUp(MouseUpEvent { button: MouseButton::Left, position, modifiers, click_count: 1 }), cx);
                log(started, &format!("click {name} at ({:.0}, {:.0}) visible={}", f32::from(position.x), f32::from(position.y), window.is_visible()));
                true
            }
            None => {
                log(started, &format!("no painted bounds for {name}"));
                false
            }
        }
    })
    .unwrap_or(false)
}

/// Types `text` into the focused element of `handle` (secret: do not log the text).
fn type_text(cx: &mut AsyncApp, handle: AnyWindowHandle, text: &str) {
    let _ = cx.update_window(handle, |_, window, cx| {
        for ch in text.chars() {
            let s = ch.to_string();
            window.dispatch_keystroke(Keystroke { modifiers: Modifiers::default(), key: s.clone(), key_char: Some(s) }, cx);
        }
    });
}

/// Waits a frame (visible windows draw by themselves; hidden ones get one forced frame in `click`).
async fn frame(cx: &mut AsyncApp) {
    pause(cx, 120).await;
}

pub async fn run(script: Script, cx: &mut AsyncApp) -> bool {
    let started = Instant::now();
    let model = cx.update(|cx| cx.global::<DringgApp>().model.clone());
    log(started, &format!("start {script:?}"));
    if !until(cx, Duration::from_secs(5), &model, |s| s.engine == EngineStatus::Running).await {
        log(started, "engine did not start");
        return false;
    }
    frame(cx).await;
    let Some(main) = main_handle(cx) else { return false };
    if !click(cx, main, "add-account", started) {
        return false;
    }
    frame(cx).await;
    let Some(settings) = settings_handle(cx) else {
        log(started, "settings window did not open");
        return false;
    };
    frame(cx).await;
    // "Add account…" on the Dial tab opens Settings with the (empty) account form already open.
    frame(cx).await;
    for (field, value, secret) in [("field-username", script.user.as_str(), false), ("field-domain", script.server.as_str(), false), ("field-password", script.password.as_str(), true)] {
        if !click(cx, settings, field, started) {
            return false;
        }
        type_text(cx, settings, value);
        log(started, &format!("typed into {field}: {}", if secret { "<redacted>".to_string() } else { value.to_string() }));
    }
    frame(cx).await;
    if !click(cx, settings, "srtp-mandatory", started) {
        return false;
    }
    frame(cx).await;
    if !click(cx, settings, "srtp-optin", started) {
        return false;
    }
    frame(cx).await;
    if !click(cx, settings, "form-save", started) {
        return false;
    }
    let registered = until(cx, Duration::from_secs(6), &model, |s| !s.dialable_profiles().is_empty()).await;
    let pill = model.read_with(cx, |m, _| dringg_app_core::presentation::app_status::account_statuses(&m.state).first().map(|a| a.pill.text.clone()));
    log(started, &format!("registered={registered} pill={pill:?}"));
    if !registered {
        return false;
    }
    frame(cx).await;
    if !click(cx, main, "dial-field", started) {
        return false;
    }
    type_text(cx, main, &script.destination);
    pause(cx, 200).await; // the dial model job runs, the Call button is drawn enabled
    if !click(cx, main, "call", started) {
        return false;
    }
    let active = until(cx, Duration::from_secs(6), &model, |s| {
        s.calls.values().any(|c| c.state == CallState::Active && c.media == MediaState::Active && c.srtp_active)
    })
    .await;
    let line = model.read_with(cx, |m, _| m.state.calls.values().last().map(|c| format!("state={:?} media={:?} srtp={} codec={}", c.state, c.media, c.srtp_active, c.codec)));
    log(started, &format!("active+media+srtp={active} {line:?}"));
    if !active {
        return false;
    }
    pause(cx, 1200).await;
    let (store, call) = model.read_with(cx, |m, _| (m.store.clone(), m.state.live_calls().first().map(|c| c.id)));
    let stats = call.and_then(|c| store.statistics(c));
    log(started, &format!("rtp {:?}", stats.map(|s| (s.rx_packets, s.tx_packets))));
    let rtp_ok = stats.map(|s| s.rx_packets > 0 && s.tx_packets > 0).unwrap_or(false);
    frame(cx).await;
    if !click(cx, main, "hang-up", started) {
        return false;
    }
    let ended = until(cx, Duration::from_secs(4), &model, |s| s.live_calls().is_empty()).await;
    log(started, &format!("ended={ended}"));
    let cleaned = cleanup_via_ui(cx, settings, &model, started).await;
    rtp_ok && ended && cleaned
}

/// Deletes the account through Settings ▸ Accounts (removes the database row and the credential item).
pub async fn cleanup_via_ui(cx: &mut AsyncApp, settings: AnyWindowHandle, model: &Entity<AppModel>, started: Instant) -> bool {
    frame(cx).await;
    let _ = click(cx, settings, "account-delete-0", started);
    frame(cx).await;
    let _ = click(cx, settings, "confirm-delete", started);
    let gone = until(cx, Duration::from_secs(3), model, |s| s.profiles.is_empty()).await;
    log(started, &format!("account deleted through the UI={gone}"));
    gone
}

/// Last-resort cleanup when the script failed mid-way: delete every saved account through the store intent (same code
/// path as the Delete button, without the click).
pub fn cleanup_direct(cx: &mut App) {
    let store = cx.global::<DringgApp>().store.clone();
    app::intents::submit(cx, move |_| {
        for p in store.state().profiles {
            let _ = store.delete_account(p.id());
        }
    });
}
