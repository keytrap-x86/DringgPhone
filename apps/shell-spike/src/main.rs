//! Runs the spike on this machine's NSH desktop backend (AppKit here; GTK 4 /
//! Win32 once their crates are allowed, see README.md).
//!
//! Environment (trial only; no secret storage in the spike):
//!   DRINGG_SPIKE_SERVER    registrar "host[:port]"; unset => no account
//!   DRINGG_SPIKE_USER      default 1002
//!   DRINGG_SPIKE_PASSWORD  the password, read from the environment only
//!   SPIKE_AUTOPILOT        a destination: drive Call / Hang up through the UI's own actions, then exit
//!   SPIKE_TRACE=1          NSH's per-commit trace lines (target nsh::perf)
use std::{
    io::Write,
    sync::Mutex,
    time::{Duration, Instant},
};

use dringg::{AccountConfig, Engine, EngineConfig, LogLevel};
use dringg_shell_spike::{WIRING, Wiring};
#[cfg(target_os = "macos")]
use nsh_platform_macos as platform;

struct StderrLog(Instant);
impl log::Log for StderrLog {
    fn enabled(&self, m: &log::Metadata) -> bool {
        m.level() <= log::Level::Info
    }
    fn log(&self, r: &log::Record) {
        if self.enabled(r.metadata()) {
            let _ = writeln!(
                std::io::stderr(),
                "[{:>7.3}s {:<5} {}] {}",
                self.0.elapsed().as_secs_f64(),
                r.level(),
                r.target(),
                r.args()
            );
        }
    }
    fn flush(&self) {}
}

fn main() -> std::process::ExitCode {
    let started = Instant::now();
    let _ = log::set_boxed_logger(Box::new(StderrLog(started)));
    log::set_max_level(log::LevelFilter::Info);

    let (tx, rx) = tokio::sync::mpsc::unbounded_channel();
    let config = EngineConfig {
        // Never open the real microphone or a sound device on this machine.
        null_audio: true,
        log_level: LogLevel::Warn,
        user_agent: Some("DringgPhone-shell-spike/0.1".into()),
        ..EngineConfig::default()
    };
    let engine = Engine::new(
        &config,
        // Core event thread: copy (done by dringg) and forward; nothing else.
        move |e| {
            let _ = tx.send(e);
        },
        Some(Box::new(|lvl, msg| log::warn!(target: "core", "{lvl:?} {msg}"))),
    )
    .expect("engine");
    log::info!(target: "spike", "core {} created in {:?}", dringg::version(), started.elapsed());

    let account = std::env::var("DRINGG_SPIKE_SERVER").ok().map(|server| {
        let mut a = AccountConfig::new(std::env::var("DRINGG_SPIKE_USER").unwrap_or_else(|_| "1002".into()), server);
        a.password = std::env::var("DRINGG_SPIKE_PASSWORD").ok();
        engine.add_account(&a).expect("add_account")
    });
    let autopilot = std::env::var("SPIKE_AUTOPILOT").ok();
    if autopilot.is_some() {
        // Watchdog: the window must never stay on the owner's screen.
        let e = engine.clone();
        std::thread::spawn(move || {
            std::thread::sleep(Duration::from_secs(14));
            eprintln!("watchdog: 14 s elapsed, exiting");
            let _ = e.shutdown();
            std::process::exit(3);
        });
    }
    let _ = WIRING.set(Wiring { engine: engine.clone(), account, events: Mutex::new(Some(rx)), autopilot });

    let code = platform::run_app(
        platform::AppSource::Rust(platform::Root::of::<dringg_shell_spike::App>()),
        platform::AppOptions {
            title: "Dringg shell spike".to_owned(),
            app_id: "org.dringg.shellspike".to_owned(),
            size: (420, 320),
            trace: std::env::var("SPIKE_TRACE").as_deref() == Ok("1"),
            ..Default::default()
        },
    );
    // run_app returns when the app quits: destroy the engine on the main thread.
    let _ = engine.shutdown();
    code
}
