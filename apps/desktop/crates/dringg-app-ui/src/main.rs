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
//!   --lang <code>          user interface language, e.g. fr [DRINGG_LANG=fr]; by default the OS preferred language
//!                          (first supported one, English when none; see `dringg_app_core::i18n`)
//!   --no-os-integration    no tray icon, notifications, single-instance socket/pipe, network/wake/audio sources;
//!                          start-at-login and call-link registration are not offered (development and test runs)
//!   --start-in-tray        start without a window when a tray icon is available (the autostart entry passes it)
//!   sip:… / sips:… / tel:…  call links: a running instance gets them (single instance) and PRE-FILLS the dial field
//! The application id (and with it every data folder, preference key and credential item) is the dev id
//! `org.dringg.phone.desktop.dev` in debug builds, production in release builds; `DRINGG_APP_ID` overrides it.
//! `DRINGG_DATA_DIR` moves data + preferences below another base folder.

// Release builds are GUI applications; keep the console for development builds.
#![cfg_attr(all(windows, not(debug_assertions)), windows_subsystem = "windows")]

use dringg_app_core::intents::{Store, StoreConfig};
use dringg_app_core::platform::{Preferences, SecretStore};
use dringg_app_engine::{DeferredEngine, EngineOptions};
use dringg_app_ui::app::{self, identity, startup, AppServices, DringgApp};
use dringg_app_ui::os;
use dringg_app_ui::platform::{dirs, CredentialSecretStore, FilePreferences, LocalClock, RandomIds};
use dringg_app_ui::platform::contacts_file::FileContactsRepository;
use dringg_app_ui::widgets::{AppAssets, Probes};
use dringg_app_ui::autopilot;
use gpui_kit::*;
use std::sync::atomic::{AtomicI32, Ordering};
use std::sync::Arc;
use std::time::{Duration, Instant};

static EXIT_CODE: AtomicI32 = AtomicI32::new(0);

struct Args {
    null_audio: bool,
    no_os_integration: bool,
    start_in_tray: bool,
    links: Vec<String>,
    autopilot: Option<String>,
    watchdog: Option<u64>,
    exit_after: Option<u64>,
    trace: bool,
    lang: Option<String>,
}

fn parse_args() -> Args {
    let mut a = Args {
        null_audio: std::env::var("DRINGG_NULL_AUDIO").as_deref() == Ok("1"),
        no_os_integration: false,
        start_in_tray: false,
        links: Vec::new(),
        autopilot: None,
        watchdog: None,
        exit_after: None,
        trace: false,
        lang: None,
    };
    let mut it = std::env::args().skip(1);
    while let Some(arg) = it.next() {
        match arg.as_str() {
            "--null-audio" => a.null_audio = true,
            "--autopilot" => a.autopilot = it.next(),
            "--watchdog" => a.watchdog = it.next().and_then(|s| s.parse().ok()),
            "--exit-after" => a.exit_after = it.next().and_then(|s| s.parse().ok()),
            "--trace" => a.trace = true,
            "--lang" => a.lang = it.next(),
            "--no-os-integration" => a.no_os_integration = true,
            "--start-in-tray" => a.start_in_tray = true,
            link if dringg_app_platform::links::looks_like_call_link(link) => {
                if a.links.len() < dringg_app_platform::instance::MAX_LINKS {
                    a.links.push(link.to_string());
                }
            }
            "--help" | "-h" => {
                println!("dringg-desktop [--null-audio] [--no-os-integration] [--start-in-tray] [--autopilot <destination>] [--watchdog <secs>] [--exit-after <secs>] [--trace] [--lang <code>] [sip:…|sips:…|tel:…]");
                std::process::exit(0);
            }
            other => eprintln!("[dringg] unknown argument ignored: {other}"),
        }
    }
    if a.autopilot.is_some() {
        a.null_audio = true;
        a.no_os_integration = true;
        a.watchdog = Some(a.watchdog.unwrap_or(15).min(15));
    }
    a
}

fn main() {
    let started = Instant::now();
    let args = parse_args();
    // The language first: every user-visible string below is looked up in it.
    let language = dringg_app_platform::locale::init_language(args.lang.as_deref());
    let log = move |s: &str| eprintln!("[{:>6.3}s dringg] {s}", started.elapsed().as_secs_f64());
    let identity = identity::from_environment();
    log(&format!("language {} (OS: {:?})", language.code, dringg_app_platform::locale::os_languages()));
    log(&format!("app id {} (null audio: {}, OS integration: {})", identity.app_id(), args.null_audio, !args.no_os_integration));

    // Single instance (before any window): a second launch hands its call links to the running one and exits.
    let mut instance = None;
    if !args.no_os_integration {
        let data_dir = identity.data_directory(&dirs::data_base_dir().unwrap_or_else(std::env::temp_dir));
        let endpoint = dringg_app_platform::instance::Endpoint::from_environment(&identity, &data_dir);
        match dringg_app_platform::instance::acquire(&endpoint, &dringg_app_platform::instance::Forwarded { links: args.links.clone() }) {
            dringg_app_platform::instance::Acquired::Primary(server) => instance = Some(server),
            dringg_app_platform::instance::Acquired::Forwarded => {
                log("another instance is running: launch forwarded to it; exiting");
                std::process::exit(0);
            }
            dringg_app_platform::instance::Acquired::Unavailable(why) => log(&format!("single instance unavailable: {why}")),
        }
    }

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
    let contacts = Arc::new(FileContactsRepository::for_identity(&identity, dirs::data_base_dir()));
    opts.null_audio = args.null_audio;
    let deferred = Arc::new(DeferredEngine::new());
    let trace: Option<startup::TraceSink> = args.trace.then(|| Arc::new(move |s: &str| eprintln!("[{:>6.3}s trace] {s}", started.elapsed().as_secs_f64())) as startup::TraceSink);

    let application = gpui_kit::application().with_assets(AppAssets);
    application.run(move |cx| {
        gpui_kit::init(cx);
        cx.set_global(Probes { enabled: script.is_some(), ..Default::default() });
        let secrets: Arc<dyn SecretStore> = Arc::new(CredentialSecretStore::install(&identity, cx));
        let gateway=Arc::new(dringg_app_core::engine::gateway::GatewayEngine::new(deferred.clone(),dringg_app_realtime::routing::reservations(prefs.get_string(&identity.pref_key("hostedProfileIDs")))));
        dringg_app_realtime::routing::install_validator(&gateway);
        let store = Arc::new(Store::new(StoreConfig { engine: gateway.clone(), clock: Arc::new(LocalClock), secrets: secrets.clone(), prefs: prefs.clone(), identity: identity.clone() }));
        let model = app::init(AppServices { store: store.clone(), contacts, raw_prefs: prefs.clone(), identity: identity.clone(), ids: Arc::new(RandomIds::new()) }, cx);
        if !args.no_os_integration {
            let queue=cx.global::<app::IntentContext>().queue.clone();
            let routing_store=store.clone();let routing_secrets=secrets.clone();let routing_key=identity.pref_key("hostedProfileIDs");
            let apply=Arc::new(move|routes| {
                let (tx,rx)=std::sync::mpsc::sync_channel(1);
                let store=routing_store.clone();let secrets=routing_secrets.clone();let prefs=prefs.clone();let gateway=gateway.clone();let key=routing_key.clone();
                queue.submit(move|| {
                    let result=dringg_app_realtime::routing::apply(&store,secrets.as_ref(),&gateway,|ids| {
                        let raw=serde_json::to_string(ids).map_err(|_|"Hosted routing could not be saved")?;
                        prefs.try_set_string(&key,&raw)
                    },routes);
                    let _=tx.send(result);
                });
                rx.recv_timeout(std::time::Duration::from_secs(28)).map_err(|_|"Native routing unavailable".to_string())?
            });
            let realtime = dringg_app_realtime::Client::start(store.clone(), secrets, apply, Arc::new(|_| {}));
            model.update(cx, |m, cx| m.attach_realtime(realtime, cx));
        }
        if args.no_os_integration {
            cx.set_global(os::OsIntegrationDisabled);
        } else {
            let exe = std::env::current_exe().unwrap_or_default();
            let mut backends = os::OsBackends::system(&identity, exe, instance.take());
            if args.null_audio {
                backends.ringtone = None;
            }
            os::install(backends, cx);
        }
        // Started by the autostart entry: stay in the tray (no window) when there is one.
        let opened = if args.start_in_tray && os::keeps_running_after_close(cx) {
            log("started in the tray (no window)");
            None
        } else {
            match app::open_main_window(cx) {
                Ok(w) => Some(w),
                Err(e) => {
                    eprintln!("[dringg] the main window could not be opened: {e}");
                    std::process::exit(1);
                }
            }
        };
        if opened.is_some() {
            log("main window opened");
        }
        if !args.links.is_empty() && !args.no_os_integration {
            os::open_call_links(&args.links, cx);
        }
        startup::start_engine(deferred.clone(), opts.clone(), trace.clone(), cx);

        // A quit from the OS (menu, logout) while the engine runs: the normal path (`app::request_quit`) shuts it down
        // on the intent queue first; the last resort also keeps native shutdown off the event thread.
        cx.on_app_quit(move |cx| {
            let realtime = if cx.global::<DringgApp>().quitting { None } else { cx.global::<DringgApp>().model.read(cx).realtime_client.clone() };
            if let Some(client) = &realtime { client.stop(); }
            os::shutdown(cx);
            let store = cx.global::<DringgApp>().store.clone();
            cx.background_executor().spawn(async move {
                if let Some(client) = realtime { client.stop_and_withdraw(); }
                if store.state().engine == dringg_app_core::state::EngineStatus::Running { store.shutdown(); }
                let joined = startup::join_event_thread();
                let code = EXIT_CODE.load(Ordering::SeqCst);
                eprintln!("[{:>6.3}s dringg] quit: engine stopped, event thread joined={joined}; exit {code}", started.elapsed().as_secs_f64());
                std::process::exit(code);
            })
        })
        .detach();

        if let Some((_, view)) = opened.clone() {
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
            let opened = opened.clone();
            cx.spawn(async move |cx| {
                cx.background_executor().timer(Duration::from_secs(secs)).await;
                let (renders, visible) = match &opened {
                    Some((window, view)) => (view.read_with(cx, |v, _| v.renders), cx.update_window(*window, |_, w, _| w.is_visible()).unwrap_or(false)),
                    None => (0, false),
                };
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
