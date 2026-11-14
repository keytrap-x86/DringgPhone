//! Engine tests against the real core (null audio: no sound device, no microphone).
//! One engine per process: every test takes `serial()`.
//!
//! The LIVE test runs only when `DRINGG_IT_SERVER` is set (e.g. 127.0.0.1:5060) and reads
//! the password of account 1002 from `EXT1002_PASSWORD`; wrap it in the shared lockf
//! lock (bindings/rust/README.md).
use std::{
    sync::{mpsc, Arc, Mutex, MutexGuard},
    time::{Duration, Instant},
};

use dringg::*;

fn serial() -> MutexGuard<'static, ()> {
    static LOCK: Mutex<()> = Mutex::new(());
    LOCK.lock().unwrap_or_else(|e| e.into_inner())
}

fn config() -> EngineConfig {
    EngineConfig { null_audio: true, log_level: LogLevel::Warn, ..EngineConfig::default() }
}

/// Waits for the first event matching `pred`, returning every event seen.
fn wait_for(rx: &mpsc::Receiver<Event>, timeout: Duration, mut pred: impl FnMut(&Event) -> bool) -> (bool, Vec<Event>) {
    let deadline = Instant::now() + timeout;
    let mut seen = Vec::new();
    while let Some(left) = deadline.checked_duration_since(Instant::now()) {
        match rx.recv_timeout(left) {
            Ok(e) => {
                let hit = pred(&e);
                seen.push(e);
                if hit {
                    return (true, seen);
                }
            }
            Err(_) => break,
        }
    }
    (false, seen)
}

#[test]
fn version_and_abi() {
    assert_eq!(abi_version(), sys::DG_ABI_VERSION);
    assert!(!version().is_empty());
}

#[test]
fn create_and_shutdown_ten_times() {
    let _g = serial();
    for i in 0..10 {
        let (engine, _rx) = Engine::with_channel(&config()).unwrap_or_else(|e| panic!("iteration {i}: {e}"));
        assert!(engine.is_alive());
        engine.shutdown().unwrap();
        engine.shutdown().unwrap(); // idempotent
        assert!(!engine.is_alive());
    }
}

#[test]
fn drop_destroys_synchronously() {
    let _g = serial();
    for _ in 0..3 {
        let (engine, _rx) = Engine::with_channel(&config()).unwrap();
        let clone = engine.clone();
        drop(engine);
        assert!(clone.is_alive(), "a clone keeps the engine");
        drop(clone);
        // The last drop destroyed it on this thread: a new engine can be made at once.
    }
    let (engine, _rx) = Engine::with_channel(&config()).unwrap();
    engine.shutdown().unwrap();
}

#[test]
fn second_engine_is_refused() {
    let _g = serial();
    let (a, _rx) = Engine::with_channel(&config()).unwrap();
    let err = Engine::with_channel(&config()).err().expect("second engine must fail");
    assert_eq!(err.code, ErrorCode::AlreadyExists, "{err}");
    a.shutdown().unwrap();
}

#[test]
fn calls_after_shutdown_are_invalid_state() {
    let _g = serial();
    let (engine, _rx) = Engine::with_channel(&config()).unwrap();
    engine.shutdown().unwrap();
    let err = engine.make_call(AccountId(1), "600").unwrap_err();
    assert_eq!(err.code, ErrorCode::InvalidState);
}

#[test]
fn invalid_arguments_are_reported() {
    let _g = serial();
    let (engine, _rx) = Engine::with_channel(&config()).unwrap();
    let err = engine.add_account(&AccountConfig::new("", "")).unwrap_err();
    assert_eq!(err.code, ErrorCode::InvalidArgument, "{err}");
    let err = engine.add_account(&AccountConfig::new("a\0b", "x")).unwrap_err();
    assert_eq!(err.code, ErrorCode::InvalidArgument);
    let err = engine.hang_up(CallId(12345), 0).unwrap_err();
    assert_eq!(err.code, ErrorCode::NotFound, "{err}");
    engine.shutdown().unwrap();
}

#[test]
fn unreachable_registrar_reports_in_progress_then_failed() {
    let _g = serial();
    let (engine, rx) = Engine::with_channel(&config()).unwrap();
    // TCP to a closed local port: the connection is refused at once.
    let mut a = AccountConfig::new("1002", "127.0.0.1:9");
    a.transport = Transport::Tcp;
    a.password = Some("not-a-real-password".into());
    let id = engine.add_account(&a).unwrap();
    let (ok, seen) = wait_for(&rx, Duration::from_secs(20), |e| {
        matches!(e, Event::Registration { state: RegistrationState::Failed, .. })
    });
    assert!(ok, "no FAILED registration event; saw {seen:?}");
    let states: Vec<_> = seen
        .iter()
        .filter_map(|e| match e {
            Event::Registration { account, state, .. } if *account == id => Some(*state),
            _ => None,
        })
        .collect();
    assert_eq!(states.first(), Some(&RegistrationState::InProgress), "{seen:?}");
    assert_eq!(states.last(), Some(&RegistrationState::Failed), "{seen:?}");
    engine.shutdown().unwrap();
}

#[test]
fn shutdown_from_event_handler_is_refused_not_deadlocked() {
    let _g = serial();
    let slot: Arc<Mutex<Option<Engine>>> = Arc::new(Mutex::new(None));
    let (tx, rx) = mpsc::channel();
    let s = Arc::clone(&slot);
    let engine = Engine::new(
        &config(),
        move |e| {
            if let Some(engine) = s.lock().unwrap().as_ref() {
                let refused = engine.shutdown().unwrap_err().code == ErrorCode::InvalidState;
                // Calling the engine from the handler is allowed by the ABI.
                let call = engine.hang_up(CallId(4242), 0).map_err(|e| e.code);
                let _ = tx.send((refused, call, e));
            }
        },
        None,
    )
    .unwrap();
    *slot.lock().unwrap() = Some(engine.clone());
    let mut a = AccountConfig::new("1002", "127.0.0.1:9");
    a.transport = Transport::Tcp;
    engine.add_account(&a).unwrap();
    let (refused, call, _) = rx.recv_timeout(Duration::from_secs(20)).expect("an event");
    assert!(refused);
    assert_eq!(call, Err(ErrorCode::NotFound));
    // Break the cycle (handler -> slot -> Engine) and stop from this thread.
    slot.lock().unwrap().take();
    engine.shutdown().unwrap();
    assert!(!engine.is_alive());
}

#[test]
fn log_handler_receives_lines() {
    let _g = serial();
    let lines = Arc::new(Mutex::new(Vec::<String>::new()));
    let l = Arc::clone(&lines);
    let cfg = EngineConfig { log_level: LogLevel::Debug, ..config() };
    let engine = Engine::new(&cfg, |_| {}, Some(Box::new(move |_lvl, msg| l.lock().unwrap().push(msg.to_owned()))))
        .unwrap();
    engine.shutdown().unwrap();
    assert!(!lines.lock().unwrap().is_empty(), "the core logs during create/destroy at DEBUG");
}

/// LIVE: register 1002, call the echo test (600), check media and RTP counters, hang up.
#[test]
fn live_register_and_echo_call() {
    let Ok(server) = std::env::var("DRINGG_IT_SERVER") else {
        eprintln!("skipped: DRINGG_IT_SERVER not set");
        return;
    };
    let password = std::env::var("EXT1002_PASSWORD").expect("EXT1002_PASSWORD (source test-accounts.env)");
    let _g = serial();
    let (engine, rx) = Engine::with_channel(&config()).unwrap();
    let mut a = AccountConfig::new("1002", server.clone());
    a.password = Some(password);
    let account = engine.add_account(&a).unwrap();

    let t0 = Instant::now();
    let (ok, seen) = wait_for(&rx, Duration::from_secs(10), |e| {
        matches!(e, Event::Registration { state: RegistrationState::Registered, .. })
    });
    assert!(ok, "not registered: {seen:?}");
    eprintln!("registered in {:?}", t0.elapsed());

    let call = engine.make_call(account, "600").unwrap();
    let (mut active, mut media) = (false, false);
    let (ok, seen) = wait_for(&rx, Duration::from_secs(10), |e| {
        match e {
            Event::CallState { call: c, state: CallState::Active, .. } if *c == call => active = true,
            Event::CallMedia { call: c, state: MediaState::Active, .. } if *c == call => media = true,
            _ => {}
        }
        active && media
    });
    assert!(ok, "call not active with media: {seen:?}");
    let codec = seen.iter().find_map(|e| match e {
        Event::CallMedia { codec, .. } => Some(codec.clone()),
        _ => None,
    });
    std::thread::sleep(Duration::from_millis(1500));
    let stats = engine.call_stats(call).unwrap();
    eprintln!("codec {codec:?}, stats {stats:?}");
    assert!(stats.rx_packets > 0 && stats.tx_packets > 0, "{stats:?}");

    engine.hang_up(call, 0).unwrap();
    let (ok, seen) = wait_for(&rx, Duration::from_secs(10), |e| {
        matches!(e, Event::CallState { call: c, state: CallState::Ended, .. } if *c == call)
    });
    assert!(ok, "no ENDED: {seen:?}");
    engine.shutdown().unwrap();
}
