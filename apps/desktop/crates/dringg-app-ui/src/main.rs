//! `dringg-desktop`: the Dringg softphone for Windows and Linux (also runs on macOS for development).
//!
//! Flags (environment equivalents in brackets):
//!   --null-audio           never open a sound device or the microphone [DRINGG_NULL_AUDIO=1]
//!   --autopilot <dest>     scripted live run through the UI (see `autopilot.rs`); needs DRINGG_IT_SERVER,
//!                          DRINGG_AUTOPILOT_PASSWORD (or EXT1003_PASSWORD), DRINGG_AUTOPILOT_USER (default 1003);
//!                          implies --null-audio and a 15 s watchdog; exits 0 (ok) / 1 (failed) / 3 (watchdog)
//!   --watchdog <secs>      end the process after <secs> whatever happens
//!   --exit-after <secs>    quit normally after <secs> (startup / idle measurements); prints render counts
//!   --trace                one stderr line per core event and autopilot step
//! The application id (and with it every data folder, preference key and credential item) is the dev id
//! `org.dringg.phone.desktop.dev` in debug builds, production in release builds; `DRINGG_APP_ID` overrides it.
//! `DRINGG_DATA_DIR` moves data + preferences below another base folder.

use dringg_app_core::intents::{Store, StoreConfig};
use dringg_app_core::platform::{Preferences, SecretStore, SystemClock};
use dringg_app_engine::{DeferredEngine, EngineOptions};
use dringg_app_ui::app::{self, identity, startup, AppServices, DringgApp};
use dringg_app_ui::platform::{dirs, CredentialSecretStore, FilePreferences, RandomIds};
use dringg_app_ui::widgets::{AppAssets, Probes};
use dringg_app_ui::autopilot;
use gpui_kit::*;
use std::sync::atomic::{AtomicI32, Ordering};
use std::sync::Arc;
use std::time::{Duration, Instant};

static EXIT_CODE: AtomicI32 = AtomicI32::new(0);

struct Args {
    null_audio: bool,
    autopilot: Option<String>,
    watchdog: Option<u64>,
    exit_after: Option<u64>,
    trace: bool,
}

fn parse_args() -> Args {
    let mut a = Args { null_audio: std::env::var("DRINGG_NULL_AUDIO").as_deref() == Ok("1"), autopilot: None, watchdog: None, exit_after: None, trace: false };
    let mut it = std::env::args().skip(1);
    while let Some(arg) = it.next() {
        match arg.as_str() {
            "--null-audio" => a.null_audio = true,
            "--autopilot" => a.autopilot = it.next(),
            "--watchdog" => a.watchdog = it.next().and_then(|s| s.parse().ok()),
            "--exit-after" => a.exit_after = it.next().and_then(|s| s.parse().ok()),
            "--trace" => a.trace = true,
            "--help" | "-h" => {
                println!("dringg-desktop [--null-audio] [--autopilot <destination>] [--watchdog <secs>] [--exit-after <secs>] [--trace]");
                std::process::exit(0);
            }
            other => eprintln!("[dringg] unknown argument ignored: {other}"),
        }
    }
    if a.autopilot.is_some() {
        a.null_audio = true;
        a.watchdog = Some(a.watchdog.unwrap_or(15).min(15));
    }
    a
}

fn main() {
    let started = Instant::now();
    let args = parse_args();
    let log = move |s: &str| eprintln!("[{:>6.3}s dringg] {s}", started.elapsed().as_secs_f64());
    let identity = identity::from_environment();
    log(&format!("app id {} (null audio: {})", identity.app_id(), args.null_audio));

    let script = match &args.autopilot {
        Some(dest) => {
            let server = std::env::var("DRINGG_IT_SERVER").unwrap_or_else(|_| {
                eprintln!("--autopilot needs DRINGG_IT_SERVER");
                std::process::exit(2)
            });
            let password = std::env::var("DRINGG_AUTOPILOT_PASSWORD").or_else(|_| std::env::var("EXT1003_PASSWORD")).unwrap_or_else(|_| {
                eprintln!("--autopilot needs DRINGG_AUTOPILOT_PASSWORD or EXT1003_PASSWORD");
                std::process::exit(2)
            });
            let user = std::env::var("DRINGG_AUTOPILOT_USER").unwrap_or_else(|_| "1003".into());
            Some(autopilot::Script { user, server, password, destination: dest.clone() })
        }
        None => None,
    };

    if let Some(secs) = args.watchdog {
        std::thread::spawn(move || {
            std::thread::sleep(Duration::from_secs(secs));
            eprintln!("watchdog: {secs} s elapsed, exiting");
            std::process::exit(3);
        });
    }

    let prefs: Arc<dyn Preferences> = match dirs::config_base_dir() {
        Some(base) => Arc::new(FilePreferences::open(&identity.data_directory(&base))),
        None => Arc::new(dringg_app_core::platform::InMemoryPreferences::new()),
    };
    let mut opts = EngineOptions::new(identity.clone(), dirs::data_base_dir());
    opts.null_audio = args.null_audio;
    let deferred = Arc::new(DeferredEngine::new());
    let trace: Option<startup::TraceSink> = args.trace.then(|| Arc::new(move |s: &str| eprintln!("[{:>6.3}s trace] {s}", started.elapsed().as_secs_f64())) as startup::TraceSink);

    let application = gpui_kit::application().with_assets(AppAssets);
    application.run(move |cx| {
        gpui_kit::init(cx);
        cx.set_global(Probes { enabled: script.is_some(), ..Default::default() });
        let secrets: Arc<dyn SecretStore> = Arc::new(CredentialSecretStore::install(&identity, cx));
        let store = Arc::new(Store::new(StoreConfig { engine: deferred.clone(), clock: Arc::new(SystemClock), secrets, prefs: prefs.clone(), identity: identity.clone() }));
        let model = app::init(AppServices { store: store.clone(), raw_prefs: prefs, identity: identity.clone(), ids: Arc::new(RandomIds::new()) }, cx);
        let (window, view) = match app::open_main_window(cx) {
            Ok(w) => w,
            Err(e) => {
                eprintln!("[dringg] the main window could not be opened: {e}");
                std::process::exit(1);
            }
        };
        log("main window opened");
        startup::start_engine(deferred.clone(), opts.clone(), trace.clone(), cx);

        // A quit from the OS (menu, logout) while the engine runs: the normal path (`app::request_quit`) shuts it down
        // on the intent queue first; this is the last resort and blocks the UI thread for about a second.
        cx.on_app_quit(move |cx| {
            let store = cx.global::<DringgApp>().store.clone();
            if store.state().engine == dringg_app_core::state::EngineStatus::Running {
                store.shutdown();
            }
            let joined = startup::join_event_thread();
            let code = EXIT_CODE.load(Ordering::SeqCst);
            eprintln!("[{:>6.3}s dringg] quit: engine stopped, event thread joined={joined}; exit {code}", started.elapsed().as_secs_f64());
            std::process::exit(code);
            #[allow(unreachable_code)]
            async {}
        })
        .detach();

        {
            let view = view.clone();
            cx.spawn(async move |cx| loop {
                if view.read_with(cx, |v, _| v.renders) > 0 {
                    log("first render");
                    break;
                }
                cx.background_executor().timer(Duration::from_millis(5)).await;
            })
            .detach();
        }
        if let Some(secs) = args.exit_after {
            let view = view.clone();
            cx.spawn(async move |cx| {
                cx.background_executor().timer(Duration::from_secs(secs)).await;
                let renders = view.read_with(cx, |v, _| v.renders);
                let visible = cx.update_window(window, |_, w, _| w.is_visible()).unwrap_or(false);
                log(&format!("--exit-after: {renders} renders, window visible={visible}; quitting"));
                cx.update(app::request_quit);
            })
            .detach();
        }
        if let Some(script) = script {
            if let Some(t) = trace.clone() {
                model.update(cx, |m, _| m.trace = Some(std::rc::Rc::new(move |s: &str| t(s))));
            }
            cx.spawn(async move |cx| {
                let ok = autopilot::run(script, cx).await;
                EXIT_CODE.store(if ok { 0 } else { 1 }, Ordering::SeqCst);
                if !ok {
                    cx.update(autopilot::cleanup_direct);
                }
                log(&format!("AUTOPILOT done ok={ok}; quitting"));
                cx.update(app::request_quit);
            })
            .detach();
        }
    });
}
