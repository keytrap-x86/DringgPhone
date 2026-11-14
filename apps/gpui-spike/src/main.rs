//! Runs the GPUI spike on this machine's GPUI backend (Metal here; DirectX 11 on
//! Windows, wgpu/Vulkan-or-GL on Linux — not run, see README.md).
//!
//! Environment (trial only; no secret storage in the spike):
//!   DRINGG_SPIKE_SERVER    registrar "host[:port]"; unset => no account
//!   DRINGG_SPIKE_USER      default 1002
//!   DRINGG_SPIKE_PASSWORD  the password, read from the environment only
//!   SPIKE_AUTOPILOT        a destination: click Call / Hang up, then exit 0/1
//!   SPIKE_AUTOPILOT_MODE   click (default: GPUI-dispatched mouse events at the
//!                          buttons' laid-out bounds) | handler (call the handlers)
//!   SPIKE_THEME            system (default) | light | dark
//!   SPIKE_EXIT_AFTER       seconds: quit by itself (idle measurements)
//!   SPIKE_TRACE=1          one stderr line per event, action and render
//!   SPIKE_LOG=1            GPUI's own `log` output (info+: GPU/adapter choice, platform)
//! A watchdog ends the process after 14 s whatever happens.
use std::{
    rc::Rc,
    sync::{
        Arc,
        atomic::{AtomicI32, Ordering},
    },
    time::{Duration, Instant},
};

use dringg::{AccountConfig, AccountId, CallId, Engine, EngineConfig, LogLevel};
use dringg_gpui_spike::{Appearance, Phone, PhoneView, click_at};
use gpui_kit::*;

struct CorePhone {
    engine: Engine,
    account: Option<AccountId>,
}

impl Phone for CorePhone {
    fn make_call(&self, destination: &str) -> Result<CallId, String> {
        let account = self.account.ok_or("No account configured")?;
        self.engine.make_call(account, destination).map_err(|e| e.to_string())
    }
    fn hang_up(&self, call: CallId) -> Result<(), String> {
        self.engine.hang_up(call, 0).map_err(|e| e.to_string())
    }
}

fn log(started: Instant, msg: impl AsRef<str>) {
    eprintln!("[{:>7.3}s spike] {}", started.elapsed().as_secs_f64(), msg.as_ref());
}

/// Minimal `log` sink so GPUI's adapter/platform messages are visible (SPIKE_LOG=1).
struct StderrLog(Instant);
impl log::Log for StderrLog {
    fn enabled(&self, m: &log::Metadata) -> bool {
        m.level() <= log::Level::Info
    }
    fn log(&self, r: &log::Record) {
        if self.enabled(r.metadata()) {
            eprintln!("[{:>7.3}s {:<5} {}] {}", self.0.elapsed().as_secs_f64(), r.level(), r.target(), r.args());
        }
    }
    fn flush(&self) {}
}

fn main() {
    let started = Instant::now();
    if std::env::var("SPIKE_LOG").as_deref() == Ok("1") {
        let _ = log::set_boxed_logger(Box::new(StderrLog(started)));
        log::set_max_level(log::LevelFilter::Info);
    }
    let (tx, rx) = futures::channel::mpsc::unbounded();
    let config = EngineConfig {
        // Never open the real microphone or a sound device on this machine.
        null_audio: true,
        log_level: LogLevel::Warn,
        user_agent: Some("DringgPhone-gpui-spike/0.1".into()),
        ..EngineConfig::default()
    };
    let engine = Engine::new(
        &config,
        // Core event thread: copy (done by dringg) and forward; nothing else.
        move |e| {
            let _ = tx.unbounded_send(e);
        },
        Some(Box::new(|lvl, msg| eprintln!("[core {lvl:?}] {msg}"))),
    )
    .expect("engine");
    log(started, format!("core {} created", dringg::version()));

    let account = std::env::var("DRINGG_SPIKE_SERVER").ok().map(|server| {
        let mut a = AccountConfig::new(std::env::var("DRINGG_SPIKE_USER").unwrap_or_else(|_| "1002".into()), server);
        a.password = std::env::var("DRINGG_SPIKE_PASSWORD").ok();
        engine.add_account(&a).expect("add_account")
    });
    let autopilot = std::env::var("SPIKE_AUTOPILOT").ok();
    let click_mode = std::env::var("SPIKE_AUTOPILOT_MODE").as_deref() != Ok("handler");
    let trace = std::env::var("SPIKE_TRACE").as_deref() == Ok("1");
    let appearance = match std::env::var("SPIKE_THEME").as_deref() {
        Ok("light") => Appearance::Light,
        Ok("dark") => Appearance::Dark,
        _ => Appearance::System,
    };
    let exit_after = std::env::var("SPIKE_EXIT_AFTER").ok().and_then(|s| s.parse::<u64>().ok());

    // Watchdog: the window must never stay on the owner's screen.
    {
        let e = engine.clone();
        std::thread::spawn(move || {
            std::thread::sleep(Duration::from_secs(14));
            eprintln!("watchdog: 14 s elapsed, exiting");
            let _ = e.shutdown();
            std::process::exit(3);
        });
    }

    let exit_code = Arc::new(AtomicI32::new(0));
    let phone: Rc<dyn Phone> = Rc::new(CorePhone { engine: engine.clone(), account });
    let app = gpui_kit::application().with_assets(gpui_kit::assets::Assets);
    {
        let engine = engine.clone();
        let exit_code = exit_code.clone();
        app.run(move |cx| {
            gpui_kit::init(cx);
            let options = WindowOptions {
                window_bounds: Some(WindowBounds::centered(size(px(420.), px(320.)), cx)),
                titlebar: Some(TitlebarOptions { title: Some("Dringg GPUI spike".into()), ..Default::default() }),
                ..Default::default()
            };
            let (window, view) = gpui_kit::open_window(options, cx, |window, cx| {
                cx.new(|cx| {
                    let mut v = PhoneView::new(phone, appearance, window, cx);
                    v.trace = trace;
                    v.attach_events(rx, cx);
                    v
                })
            })
            .expect("open window");
            log(started, "window opened");

            // Engine shutdown happens on the main thread when GPUI quits.
            // On macOS GPUI's run loop never returns (the process ends inside
            // quit), so the exit code is applied here.
            {
                let engine = engine.clone();
                let exit_code = exit_code.clone();
                cx.on_app_quit(move |_| {
                    let r = engine.shutdown();
                    let code = exit_code.load(Ordering::SeqCst);
                    log(started, format!("app quit: engine shutdown {r:?}; exit {code}"));
                    std::process::exit(code);
                    #[allow(unreachable_code)]
                    async {}
                })
                .detach();
            }
            cx.on_window_closed(|cx, _| cx.quit()).detach();

            // First frame: count the first render.
            {
                let view = view.clone();
                cx.spawn(async move |cx| {
                    loop {
                        if view.read_with(cx, |v, _| v.renders) > 0 {
                            log(started, "first render done");
                            break;
                        }
                        cx.background_executor().timer(Duration::from_millis(5)).await;
                    }
                })
                .detach();
            }

            if let Some(secs) = exit_after {
                let view = view.clone();
                cx.spawn(async move |cx| {
                    for _ in 0..secs {
                        cx.background_executor().timer(Duration::from_secs(1)).await;
                        let visible = cx.update_window(window, |_, w, _| w.is_visible()).unwrap_or(false);
                        let renders = view.read_with(cx, |v, _| v.renders);
                        log(started, format!("idle: window visible={visible} renders={renders}"));
                    }
                    let renders = view.read_with(cx, |v, _| v.renders);
                    log(started, format!("SPIKE_EXIT_AFTER: {renders} renders in total; quitting"));
                    cx.update(|cx| cx.quit());
                })
                .detach();
            }

            if let Some(dest) = autopilot.clone() {
                cx.spawn(async move |cx| {
                    let ok = autopilot_run(cx, window, view, engine, dest, click_mode, started).await;
                    exit_code.store(if ok { 0 } else { 1 }, Ordering::SeqCst);
                    log(started, format!("AUTOPILOT done ok={ok}; quitting"));
                    cx.update(|cx| cx.quit());
                })
                .detach();
            }
        });
    }
    // Reached only if the platform's run loop returns after quit.
    let r = engine.shutdown();
    let code = exit_code.load(Ordering::SeqCst);
    log(started, format!("run returned; engine shutdown {r:?}; exit {code}"));
    std::process::exit(code);
}

async fn until(cx: &mut AsyncApp, max: Duration, view: &Entity<PhoneView>, pred: impl Fn(&PhoneView) -> bool) -> bool {
    let deadline = Instant::now() + max;
    loop {
        if view.read_with(cx, |v, _| pred(v)) {
            return true;
        }
        if Instant::now() >= deadline {
            return false;
        }
        cx.background_executor().timer(Duration::from_millis(50)).await;
    }
}

/// Performs what a user would: types nothing (the field is pre-filled with the
/// destination), clicks Call, waits for media, reads RTP counters, clicks Hang up.
/// "click" mode dispatches mouse events at the buttons' laid-out bounds through
/// `Window::dispatch_event` (GPUI hit testing -> Button -> on_click -> handler);
/// "handler" mode calls `PhoneView::call` / `hang_up` directly.
async fn autopilot_run(
    cx: &mut AsyncApp,
    window: AnyWindowHandle,
    view: Entity<PhoneView>,
    engine: Engine,
    dest: String,
    click_mode: bool,
    started: Instant,
) -> bool {
    let step = |s: String| log(started, format!("AUTOPILOT {s}"));
    let registered = until(cx, Duration::from_secs(8), &view, |v| v.model.registered).await;
    step(format!("registered={registered} status={:?}", view.read_with(cx, |v, _| v.model.account_status.clone())));
    if !registered {
        return false;
    }
    let press = |cx: &mut AsyncApp, which: &'static str| {
        let view = view.clone();
        let _ = cx.update_window(window, |_, window, cx| {
            if click_mode {
                // A hidden (occluded / other Space) window gets no frames from
                // the platform, so its hitboxes are stale: lay out and paint one
                // frame (not presented) before clicking. Visible windows are
                // unaffected.
                let visible = window.is_visible();
                if !visible {
                    window.refresh();
                    window.draw(cx).clear(cx);
                }
                step(format!("window visible={visible} active={}", window.is_window_active()));
                let b = view.read(cx);
                let bounds = if which == "call" { b.call_bounds.get() } else { b.hang_up_bounds.get() };
                match bounds {
                    Some(bounds) => {
                        step(format!("click {which} at {:?}", bounds.center()));
                        click_at(bounds, window, cx);
                    }
                    None => step(format!("no bounds recorded for {which}")),
                }
            } else {
                view.update(cx, |v, cx| if which == "call" { v.call(cx) } else { v.hang_up(cx) });
            }
        });
    };
    let _ = cx.update_window(window, |_, window, cx| {
        view.update(cx, |v, cx| v.destination.update(cx, |s, cx| s.set_value(dest.clone(), window, cx)));
    });
    // A click hits the last painted frame: wait until Call is drawn enabled
    // (the first live run clicked the still-disabled button 1 ms after the
    // Registered event, before GPUI had drawn the next frame).
    until(cx, Duration::from_secs(2), &view, |v| v.painted_can_call).await;
    press(cx, "call");
    let active = until(cx, Duration::from_secs(8), &view, |v| v.model.call_line.starts_with("Active, media")).await;
    step(format!("active+media={active} line={:?}", view.read_with(cx, |v, _| v.model.call_line.clone())));
    if !active {
        return false;
    }
    cx.background_executor().timer(Duration::from_millis(1500)).await;
    let mut rtp_ok = false;
    if let Some(call) = view.read_with(cx, |v, _| v.model.call) {
        let stats = engine.call_stats(call);
        step(format!("stats {stats:?}"));
        if let Ok(s) = stats {
            rtp_ok = s.rx_packets > 0 && s.tx_packets > 0;
        }
    }
    until(cx, Duration::from_secs(2), &view, |v| v.painted_can_hang_up).await;
    press(cx, "hang-up");
    let ended = until(cx, Duration::from_secs(5), &view, |v| v.model.call.is_none()).await;
    step(format!("ended={ended} line={:?}", view.read_with(cx, |v, _| v.model.call_line.clone())));
    let renders = view.read_with(cx, |v, _| v.renders);
    step(format!("renders so far: {renders}"));
    rtp_ok && ended
}
