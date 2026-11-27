//! Engine tests against the real core (null audio). One engine per process: every test takes
//! `serial()`. No SIP server is needed (see `live.rs` for those).
mod common;

use std::{
    sync::{
        atomic::{AtomicUsize, Ordering},
        mpsc, Arc, Mutex,
    },
    time::Duration,
};

use common::*;
use dringg::*;

#[test]
fn version_and_abi() {
    assert_eq!(abi_version(), sys::DG_ABI_VERSION);
    assert!(!version().is_empty());
    assert!(!status_string(sys::DG_ERR_NOT_FOUND).is_empty());
}

#[test]
fn presence_subscription_lifecycle_and_account_removal() {
    let _g = serial();
    let (engine, rx) = Engine::with_channel(&config()).unwrap();
    let account = engine.add_account(&unreachable_account(false)).unwrap();
    assert_eq!(engine.subscribe_presence(account, "600\0bad").unwrap_err().code, ErrorCode::InvalidArgument);
    let id = engine.subscribe_presence(account, "600").unwrap();
    let (seen, _) = wait_for(&rx, Duration::from_secs(3), |e| matches!(e,
        Event::Presence { subscription, account: a, state: PresenceState::Unknown, remote_uri, .. }
        if *subscription == id && *a == account && remote_uri == "sip:600@127.0.0.1:9;transport=tcp"));
    assert!(seen, "new subscriptions start unknown, even if the account is not registered");
    assert_eq!(engine.subscribe_presence(account, "600").unwrap_err().code, ErrorCode::AlreadyExists);
    engine.unsubscribe_presence(id).unwrap();
    assert_eq!(engine.unsubscribe_presence(id).unwrap_err().code, ErrorCode::NotFound);
    let next = engine.subscribe_presence(account, "600").unwrap();
    assert_ne!(id, next);
    engine.remove_account(account).unwrap();
    assert_eq!(engine.unsubscribe_presence(next).unwrap_err().code, ErrorCode::NotFound);
    engine.shutdown().unwrap();
    assert_eq!(engine.subscribe_presence(account, "600").unwrap_err().code, ErrorCode::InvalidState);
}

#[test]
fn create_and_shutdown_ten_times() {
    let _g = serial();
    for i in 0..10 {
        let (engine, rx) = Engine::with_channel(&config()).unwrap_or_else(|e| panic!("iteration {i}: {e}"));
        assert!(engine.is_alive());
        engine.shutdown().unwrap();
        engine.shutdown().unwrap(); // idempotent
        assert!(!engine.is_alive());
        // The channel is closed by shutdown.
        assert!(matches!(rx.recv_timeout(Duration::from_secs(1)), Err(mpsc::RecvTimeoutError::Disconnected)));
    }
}

#[test]
fn drop_without_shutdown_destroys_synchronously() {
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
    let err = Engine::with_channel(&config()).expect_err("second engine must fail");
    assert_eq!(err.code, ErrorCode::AlreadyExists, "{err}");
    assert!(!err.message.is_empty(), "the core explains: {err}");
    a.shutdown().unwrap();
    // After shutdown a new one is fine.
    let (b, _rx) = Engine::with_channel(&config()).unwrap();
    b.shutdown().unwrap();
}

#[test]
fn use_after_shutdown_is_an_error_everywhere() {
    let _g = serial();
    let (engine, _rx) = Engine::with_channel(&config()).unwrap();
    engine.shutdown().unwrap();
    let invalid = |e: Error| assert_eq!(e.code, ErrorCode::InvalidState, "{e}");
    invalid(engine.make_call(AccountId(1), "600").unwrap_err());
    invalid(engine.add_account(&AccountConfig::new("a", "b")).unwrap_err());
    invalid(engine.audio_devices().unwrap_err());
    invalid(engine.history_count().unwrap_err());
    invalid(engine.saved_accounts().unwrap_err());
    invalid(engine.handle_network_change().unwrap_err());
    invalid(engine.subscribe().unwrap_err());
    invalid(engine.set_event_handler(|_| {}).unwrap_err());
    invalid(engine.statistics(CallId(1)).unwrap_err());
    invalid(engine.transfer(CallId(1), "602").unwrap_err());
    invalid(engine.transfer_attended(CallId(1), CallId(2)).unwrap_err());
}

#[test]
fn concurrent_shutdowns_all_return_after_the_engine_is_gone() {
    let _g = serial();
    let (engine, _rx) = Engine::with_channel(&config()).unwrap();
    let handles: Vec<_> = (0..4)
        .map(|_| {
            let e = engine.clone();
            std::thread::spawn(move || {
                e.shutdown().unwrap();
                // Whoever returns first or last: the engine must really be gone by now,
                // so a new engine can be created at once.
            })
        })
        .collect();
    for h in handles {
        h.join().unwrap();
    }
    let (b, _rx) = Engine::with_channel(&config()).unwrap();
    b.shutdown().unwrap();
}

#[test]
fn configuration_errors_are_reported_with_messages() {
    let _g = serial();
    let bad = |cfg: EngineConfig| Engine::with_channel(&cfg).expect_err("creation must fail");

    // dns_servers: host names, too many, whitespace, wildcard addresses, garbage.
    for dns in [
        vec!["dns.example.com".to_string()],
        vec!["1.1.1.1".into(), "1.0.0.1".into(), "8.8.8.8".into(), "8.8.4.4".into(), "9.9.9.9".into()],
        vec!["1.1.1.1, 8.8.8.8".into()],
        vec!["0.0.0.0".into()],
        vec!["[::]".into()],
        vec!["not an ip".into()],
    ] {
        let e = bad(EngineConfig { dns_servers: dns.clone(), ..config() });
        assert_eq!(e.code, ErrorCode::InvalidArgument, "{dns:?}: {e}");
        assert!(e.message.contains("dns_servers"), "{dns:?}: {e}");
    }
    // A good list is accepted (and kept as given).
    let (ok, _rx) = Engine::with_channel(&EngineConfig {
        dns_servers: vec!["192.0.2.53".into(), "[2001:db8::53]:5353".into()],
        ..config()
    })
    .unwrap();
    ok.shutdown().unwrap();

    // FileOnly needs a CA file (checked when TLS is enabled and verification is on).
    let e = bad(EngineConfig { enable_tls: true, tls_trust_mode: TlsTrustMode::FileOnly, ..config() });
    assert_eq!(e.code, ErrorCode::InvalidArgument, "{e}");
    assert!(!e.message.is_empty());
    // A CA file that does not exist / holds no certificate.
    let e = bad(EngineConfig {
        enable_tls: true,
        tls_ca_file: Some("/nonexistent/dringg-ca.pem".into()),
        tls_trust_mode: TlsTrustMode::FileOnly,
        ..config()
    });
    assert_eq!(e.code, ErrorCode::InvalidArgument, "{e}");

    // Database path: control characters are an argument error, a missing directory a storage error.
    let e = bad(EngineConfig { db_path: Some("/tmp/bad\npath.db".into()), ..config() });
    assert_eq!(e.code, ErrorCode::InvalidArgument, "{e}");
    let e = bad(EngineConfig { db_path: Some("/nonexistent-dir-dringg/x.db".into()), ..config() });
    assert!(matches!(e.code, ErrorCode::Storage | ErrorCode::InvalidArgument), "{e}");
    assert!(!e.message.is_empty(), "{e}");

    // Binding-side validation: a NUL cannot cross the C boundary.
    let e = bad(EngineConfig { user_agent: Some("a\0b".into()), ..config() });
    assert_eq!(e.code, ErrorCode::InvalidArgument);
    assert!(e.message.contains("user_agent"));

    // Nothing leaked: after all those failures a normal engine still starts.
    let (engine, _rx) = Engine::with_channel(&config()).unwrap();
    engine.shutdown().unwrap();
}

#[test]
fn tls_insecure_and_ports_are_accepted_by_a_tls_engine() {
    let _g = serial();
    // tls_insecure_skip_verify avoids trust-store loading, so this works on every OS.
    let cfg = EngineConfig {
        enable_tls: true,
        tls_insecure_skip_verify: true,
        udp_port: 0,
        tcp_port: 0,
        tls_port: 0,
        user_agent: Some("dringg-binding-test/1".into()),
        stun_server: None,
        ..config()
    };
    let (engine, _rx) = Engine::with_channel(&cfg).unwrap();
    engine.shutdown().unwrap();
}

#[test]
fn account_validation_errors_carry_messages() {
    let _g = serial();
    let (engine, rx) = Engine::with_channel(&config()).unwrap();
    for (a, what) in [
        (AccountConfig::new("", ""), "empty"),
        (AccountConfig::new("a b", "example.com"), "space in user"),
        (AccountConfig::new("alice", "exa mple.com"), "space in domain"),
        (AccountConfig::new("alice", "example.com:99999"), "bad port"),
    ] {
        let e = engine.add_account(&a).unwrap_err();
        assert_eq!(e.code, ErrorCode::InvalidArgument, "{what}: {e}");
        assert!(!e.message.is_empty(), "{what}: message missing");
        assert_eq!(e.raw_status, sys::DG_ERR_INVALID_ARG);
    }
    // SRTP over UDP without the explicit insecure-signalling flag is refused ...
    let mut a = AccountConfig::new("alice", "127.0.0.1:9");
    a.srtp = SrtpMode::Optional;
    a.register_on_add = false;
    let e = engine.add_account(&a).unwrap_err();
    assert_eq!(e.code, ErrorCode::InvalidArgument, "{e}");
    // ... and accepted with it.
    a.srtp_allow_insecure_signaling = true;
    let id = engine.add_account(&a).unwrap();
    engine.remove_account(id).unwrap();
    // Bad uuid syntax; good uuid accepted.
    a.uuid = Some("not-a-uuid".into());
    assert_eq!(engine.add_account(&a).unwrap_err().code, ErrorCode::InvalidArgument);
    a.uuid = Some("123E4567-E89B-42D3-A456-426614174000".into());
    let id = engine.add_account(&a).unwrap();
    // Binding-side: NUL in any string.
    let e = engine.add_account(&AccountConfig::new("a\0b", "x")).unwrap_err();
    assert_eq!(e.code, ErrorCode::InvalidArgument);
    assert!(e.message.contains("username"));
    // Unknown ids.
    assert_eq!(engine.remove_account(AccountId(9999)).unwrap_err().code, ErrorCode::NotFound);
    assert_eq!(engine.set_registered(AccountId(9999), true).unwrap_err().code, ErrorCode::NotFound);
    assert_eq!(engine.hang_up(CallId(12345), 0).unwrap_err().code, ErrorCode::NotFound);
    assert_eq!(engine.make_call(AccountId(9999), "600").unwrap_err().code, ErrorCode::NotFound);
    engine.remove_account(id).unwrap();
    drop(rx);
    engine.shutdown().unwrap();
}

#[test]
fn unreachable_registrar_reports_in_progress_then_failed() {
    let _g = serial();
    let (engine, rx) = Engine::with_channel(&config()).unwrap();
    let id = engine.add_account(&unreachable_account(true)).unwrap();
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
fn audio_devices_with_null_audio() {
    let _g = serial();
    let (engine, rx) = Engine::with_channel(&config()).unwrap();

    // The list is the system's real list (maybe empty); reading it opens no microphone.
    let devices = engine.audio_devices().unwrap();
    eprintln!("{} audio device(s): {:?}", devices.len(), devices.iter().map(|d| (&d.name, &d.driver)).collect::<Vec<_>>());
    for d in &devices {
        assert!(d.input_channels > 0 || d.output_channels > 0, "{d:?}");
    }
    assert_eq!(engine.devices().unwrap(), devices);

    // Initial selection follows the system default; SystemDefault round-trips.
    assert_eq!(engine.selected_audio_devices().unwrap(), (DeviceSelection::SystemDefault, DeviceSelection::SystemDefault));
    engine.set_audio_devices(DeviceSelection::SystemDefault, DeviceSelection::SystemDefault).unwrap();
    assert_eq!(engine.selected_devices().unwrap(), (DeviceSelection::SystemDefault, DeviceSelection::SystemDefault));

    // A real device round-trips (capture on an input device, playback on an output device).
    if let (Some(inp), Some(out)) =
        (devices.iter().find(|d| d.input_channels > 0), devices.iter().find(|d| d.output_channels > 0))
    {
        engine.set_audio_devices(inp.selection(), out.selection()).unwrap();
        assert_eq!(engine.selected_audio_devices().unwrap(), (inp.selection(), out.selection()));
        // Back to the default.
        engine.set_audio_devices(DeviceSelection::SystemDefault, DeviceSelection::SystemDefault).unwrap();
    }

    // Unknown id => NotFound; ids below -1 => InvalidArgument; nothing changes on failure.
    let e = engine.set_audio_devices(DeviceSelection::Device(9999), DeviceSelection::SystemDefault).unwrap_err();
    assert_eq!(e.code, ErrorCode::NotFound, "{e}");
    let e = engine.set_audio_devices(DeviceSelection::SystemDefault, DeviceSelection::Device(-7)).unwrap_err();
    assert_eq!(e.code, ErrorCode::InvalidArgument, "{e}");
    assert_eq!(engine.selected_audio_devices().unwrap(), (DeviceSelection::SystemDefault, DeviceSelection::SystemDefault));

    // Refresh without a change emits no AudioDevicesChanged (and never an AudioState with null audio).
    let _ = drain_for(&rx, Duration::from_millis(200));
    engine.refresh_audio_devices().unwrap();
    engine.refresh_devices().unwrap();
    let seen = drain_for(&rx, Duration::from_millis(700));
    assert!(
        !seen.iter().any(|e| matches!(e, Event::AudioDevicesChanged | Event::AudioState { .. })),
        "spurious event after a no-op refresh: {seen:?}"
    );
    engine.shutdown().unwrap();
}

#[test]
fn audio_session_null_audio_app_controlled_succeeds_and_automatic_is_invalid_state() {
    let _g = serial();
    // AppControlled with null audio: every call succeeds (idempotent), no event.
    let cfg = EngineConfig { audio_session_mode: AudioSessionMode::AppControlled, ..config() };
    let (engine, rx) = Engine::with_channel(&cfg).unwrap();
    engine.set_audio_session_active(true).unwrap();
    engine.set_audio_session_active(true).unwrap();
    engine.set_audio_session_active(false).unwrap();
    let seen = drain_for(&rx, Duration::from_millis(400));
    assert!(!seen.iter().any(|e| matches!(e, Event::AudioState { .. })), "{seen:?}");
    engine.shutdown().unwrap();

    // Automatic (default): the session call is refused.
    let (engine, _rx) = Engine::with_channel(&config()).unwrap();
    for active in [true, false] {
        let e = engine.set_audio_session_active(active).unwrap_err();
        assert_eq!(e.code, ErrorCode::InvalidState, "{e}");
    }
    engine.shutdown().unwrap();
}

#[test]
fn transfer_and_call_errors_without_calls() {
    let _g = serial();
    let (engine, _rx) = Engine::with_channel(&config()).unwrap();
    assert_eq!(engine.transfer(CallId(4242), "602").unwrap_err().code, ErrorCode::NotFound);
    assert_eq!(engine.transfer_attended(CallId(4242), CallId(4243)).unwrap_err().code, ErrorCode::NotFound);
    assert_eq!(engine.transfer_attended(CallId(4242), CallId(4242)).unwrap_err().code, ErrorCode::InvalidArgument);
    assert_eq!(engine.transfer(CallId(4242), "sip:\0x").unwrap_err().code, ErrorCode::InvalidArgument);
    // Hostile destinations: for an unknown call the core may answer NotFound or InvalidArgument,
    // but never accept; a destination with a URI header or a space is invalid on a real call (live.rs).
    for d in ["", "sip:bob@x?header=1", "bob smith", "sip:", "<sip:a@b>;x"] {
        let e = engine.transfer(CallId(4242), d).unwrap_err();
        assert!(matches!(e.code, ErrorCode::InvalidArgument | ErrorCode::NotFound), "{d:?}: {e}");
    }
    for r in [
        engine.answer(CallId(1)),
        engine.set_hold(CallId(1), true),
        engine.set_mute(CallId(1), true),
        engine.send_dtmf(CallId(1), "1"),
    ] {
        assert_eq!(r.unwrap_err().code, ErrorCode::NotFound);
    }
    assert_eq!(engine.statistics(CallId(1)).unwrap_err().code, ErrorCode::NotFound);
    assert_eq!(engine.call_stats(CallId(1)).unwrap_err().code, ErrorCode::NotFound);
    assert_eq!(sys::DG_MAX_CALLS as usize, MAX_CALLS);
    engine.shutdown().unwrap();
}

#[test]
fn network_change_is_accepted() {
    let _g = serial();
    let (engine, _rx) = Engine::with_channel(&config()).unwrap();
    engine.handle_network_change().unwrap();
    engine.handle_network_change().unwrap(); // merged with the first
    std::thread::sleep(Duration::from_millis(700)); // the recovery runs 500 ms later
    assert!(engine.is_alive());
    engine.shutdown().unwrap();
}

#[test]
fn storage_calls_without_a_database_are_invalid_state() {
    let _g = serial();
    let (engine, _rx) = Engine::with_channel(&config()).unwrap();
    let invalid = |e: Error| assert_eq!(e.code, ErrorCode::InvalidState, "{e}");
    invalid(engine.save_account(&SavedAccount::new("a", "b")).unwrap_err());
    invalid(engine.saved_accounts().unwrap_err());
    invalid(engine.delete_saved_account("123e4567-e89b-42d3-a456-426614174000").unwrap_err());
    invalid(engine.history_count().unwrap_err());
    invalid(engine.history(0, 10).unwrap_err());
    invalid(engine.delete_history_entry(1).unwrap_err());
    invalid(engine.clear_history().unwrap_err());
    engine.shutdown().unwrap();
}

// ---- event delivery styles ------------------------------------------------------------

fn trigger_events(engine: &Engine) -> AccountId {
    engine.add_account(&unreachable_account(true)).unwrap()
}

#[test]
fn delivery_by_channel_try_recv_and_blocking() {
    let _g = serial();
    let (engine, rx) = Engine::with_channel(&config()).unwrap();
    assert!(rx.try_recv().is_err(), "nothing yet");
    trigger_events(&engine);
    // Blocking receive of the first event.
    let first = rx.recv_timeout(Duration::from_secs(10)).expect("an event");
    assert!(matches!(first, Event::Registration { state: RegistrationState::InProgress, .. }), "{first:?}");
    // try_recv eventually yields the rest (poll).
    let mut got_failed = false;
    for _ in 0..200 {
        match rx.try_recv() {
            Ok(Event::Registration { state: RegistrationState::Failed, .. }) => {
                got_failed = true;
                break;
            }
            Ok(_) => {}
            Err(_) => std::thread::sleep(Duration::from_millis(50)),
        }
    }
    assert!(got_failed);
    engine.shutdown().unwrap();
}

#[test]
fn delivery_by_callback_and_by_channel_on_the_same_engine() {
    let _g = serial();
    // Start callback-style ...
    let seen: Arc<Mutex<Vec<Event>>> = Arc::default();
    let s = Arc::clone(&seen);
    let thread_ids: Arc<Mutex<Vec<std::thread::ThreadId>>> = Arc::default();
    let t = Arc::clone(&thread_ids);
    let engine = Engine::new(
        &config(),
        move |e| {
            t.lock().unwrap().push(std::thread::current().id());
            s.lock().unwrap().push(e);
        },
        None,
    )
    .unwrap();
    // ... and add a channel receiver and replace the callback later: no second engine.
    let rx = engine.subscribe().unwrap();
    trigger_events(&engine);
    let (ok, from_channel) =
        wait_for(&rx, Duration::from_secs(20), |e| matches!(e, Event::Registration { state: RegistrationState::Failed, .. }));
    assert!(ok, "{from_channel:?}");
    let from_callback = seen.lock().unwrap().clone();
    // Same events, same order, in both styles.
    assert_eq!(from_callback, from_channel);
    // The callback ran on one core thread that is not this one.
    let ids = thread_ids.lock().unwrap().clone();
    assert!(!ids.is_empty() && ids.iter().all(|i| *i == ids[0] && *i != std::thread::current().id()));

    // Replace the callback: the old one gets nothing more.
    let count = Arc::new(AtomicUsize::new(0));
    let c = Arc::clone(&count);
    engine.set_event_handler(move |_| {
        c.fetch_add(1, Ordering::SeqCst);
    })
    .unwrap();
    let before_old = seen.lock().unwrap().len();
    engine.handle_network_change().unwrap(); // makes the failed account re-register
    let (ok, _) = wait_for(&rx, Duration::from_secs(20), |e| matches!(e, Event::Registration { state: RegistrationState::Failed, .. }));
    assert!(ok);
    assert_eq!(seen.lock().unwrap().len(), before_old, "the replaced handler must not be called");
    assert!(count.load(Ordering::SeqCst) >= 2);
    engine.clear_event_handler().unwrap();
    engine.shutdown().unwrap();
}

#[test]
fn handler_may_call_the_engine_but_not_shutdown() {
    let _g = serial();
    let slot: Arc<Mutex<Option<WeakEngine>>> = Arc::default();
    let (tx, rx) = mpsc::channel();
    let s = Arc::clone(&slot);
    let engine = Engine::new(
        &config(),
        move |e| {
            if let Some(engine) = s.lock().unwrap().as_ref().and_then(|w| w.upgrade()) {
                let shutdown = engine.shutdown().unwrap_err().code;
                let handler = engine.set_event_handler(|_| {}).unwrap_err().code;
                // Calling the engine from the handler is allowed by the ABI.
                let call = engine.hang_up(CallId(4242), 0).map_err(|e| e.code);
                let devices_ok = engine.audio_devices().is_ok();
                let _ = tx.send((shutdown, handler, call, devices_ok, e));
                // Dropping the upgraded clone here must not destroy the engine on this thread.
            }
        },
        None,
    )
    .unwrap();
    *slot.lock().unwrap() = Some(engine.downgrade());
    engine.add_account(&unreachable_account(true)).unwrap();
    let (shutdown, handler, call, devices_ok, _) = rx.recv_timeout(Duration::from_secs(20)).expect("an event");
    assert_eq!(shutdown, ErrorCode::InvalidState);
    assert_eq!(handler, ErrorCode::InvalidState);
    assert_eq!(call, Err(ErrorCode::NotFound));
    assert!(devices_ok);
    engine.shutdown().unwrap();
    assert!(!engine.is_alive());
    assert!(engine.downgrade().upgrade().is_some(), "a live Engine can still be upgraded from");
}

#[test]
fn last_handle_dropped_on_the_event_thread_is_destroyed_on_another_thread() {
    let _g = serial();
    let slot: Arc<Mutex<Option<Engine>>> = Arc::default();
    let (tx, rx) = mpsc::channel();
    let s = Arc::clone(&slot);
    let engine = Engine::new(
        &config(),
        move |_e| {
            if let Some(last) = s.lock().unwrap().take() {
                drop(last); // must not call dg_engine_destroy on this (the event) thread
                let _ = tx.send(());
            }
        },
        None,
    )
    .unwrap();
    // Hand the only strong handle to the handler's slot, then provoke an event through a
    // weak reference.
    let weak = engine.downgrade();
    *slot.lock().unwrap() = Some(engine);
    weak.upgrade().unwrap().add_account(&unreachable_account(true)).unwrap();
    rx.recv_timeout(Duration::from_secs(20)).expect("the handler ran and dropped the last handle");
    // The deferred destroy finishes on its own thread; afterwards a new engine can be made.
    let mut created = None;
    for _ in 0..100 {
        match Engine::with_channel(&config()) {
            Ok(x) => {
                created = Some(x);
                break;
            }
            Err(e) => {
                assert_eq!(e.code, ErrorCode::AlreadyExists, "{e}");
                std::thread::sleep(Duration::from_millis(100));
            }
        }
    }
    let (engine, _rx) = created.expect("the deferred destroy completed");
    engine.shutdown().unwrap();
}

#[test]
fn panic_in_a_handler_is_contained() {
    let _g = serial();
    let n = Arc::new(AtomicUsize::new(0));
    let c = Arc::clone(&n);
    let engine = Engine::new(
        &config(),
        move |_| {
            if c.fetch_add(1, Ordering::SeqCst) == 0 {
                panic!("handler panic (expected by the test)");
            }
        },
        None,
    )
    .unwrap();
    let rx = engine.subscribe().unwrap();
    engine.add_account(&unreachable_account(true)).unwrap();
    let (ok, _) = wait_for(&rx, Duration::from_secs(20), |e| matches!(e, Event::Registration { state: RegistrationState::Failed, .. }));
    assert!(ok, "events keep flowing after a handler panic");
    assert!(n.load(Ordering::SeqCst) >= 2);
    engine.shutdown().unwrap();
}

#[test]
fn log_handler_receives_lines() {
    let _g = serial();
    let lines = Arc::new(Mutex::new(Vec::<(LogLevel, String)>::new()));
    let l = Arc::clone(&lines);
    let cfg = EngineConfig { log_level: LogLevel::Debug, ..config() };
    let (engine, _rx) =
        Engine::with_channel_and_log(&cfg, Some(Box::new(move |lvl, msg| l.lock().unwrap().push((lvl, msg.to_owned())))))
            .unwrap();
    engine.shutdown().unwrap();
    let lines = lines.lock().unwrap();
    assert!(!lines.is_empty(), "the core logs during create/destroy at DEBUG");
    assert!(lines.iter().all(|(l, _)| !matches!(l, LogLevel::Unknown(_))));
}

#[test]
fn four_threads_use_the_api_concurrently() {
    let _g = serial();
    let (engine, rx) = Engine::with_channel(&config()).unwrap();
    let id = engine.add_account(&unreachable_account(false)).unwrap();
    let handles: Vec<_> = (0..4)
        .map(|t| {
            let e = engine.clone();
            std::thread::spawn(move || {
                for i in 0..50 {
                    // A mix of read-only calls, failing calls and state changes.
                    e.audio_devices().unwrap();
                    e.selected_audio_devices().unwrap();
                    assert_eq!(e.statistics(CallId(100 + t)).unwrap_err().code, ErrorCode::NotFound);
                    assert_eq!(e.hang_up(CallId(1000 + i), 0).unwrap_err().code, ErrorCode::NotFound);
                    if i % 10 == 0 {
                        e.refresh_audio_devices().unwrap();
                        e.set_registered(id, false).unwrap();
                    }
                    let _ = e.subscribe().map(drop);
                }
            })
        })
        .collect();
    for h in handles {
        h.join().unwrap();
    }
    engine.shutdown().unwrap();
    drop(rx);
}

#[test]
fn shutdown_while_other_threads_are_calling() {
    let _g = serial();
    let (engine, _rx) = Engine::with_channel(&config()).unwrap();
    let stop = Arc::new(std::sync::atomic::AtomicBool::new(false));
    let handles: Vec<_> = (0..3)
        .map(|_| {
            let (e, stop) = (engine.clone(), Arc::clone(&stop));
            std::thread::spawn(move || {
                let mut ok = 0u32;
                while !stop.load(Ordering::SeqCst) {
                    match e.audio_devices() {
                        Ok(_) => ok += 1,
                        Err(err) => {
                            assert_eq!(err.code, ErrorCode::InvalidState, "{err}");
                            break;
                        }
                    }
                }
                ok
            })
        })
        .collect();
    std::thread::sleep(Duration::from_millis(100));
    engine.shutdown().unwrap();
    stop.store(true, Ordering::SeqCst);
    for h in handles {
        h.join().unwrap();
    }
}

/// PUSH-002: RFC 8599 push parameters reach the core, which validates them; and the
/// tls_trust_mode addendum: with TLS off the trust mode and CA file are ignored.
#[test]
fn push_parameters_are_validated_by_the_core() {
    let _g = serial();
    let (engine, _rx) = Engine::with_channel(&config()).unwrap();
    let mut a = AccountConfig::new("tester", "127.0.0.1:5999");
    a.register_on_add = false;
    a.push = Some(PushParams {
        provider: "apns".into(),
        param: Some("TEAMID1234.org.example.voip".into()),
        prid: "00ff".repeat(16),
    });
    assert!(engine.add_account(&a).unwrap().0 > 0);
    for bad in [
        PushParams { provider: "apns".into(), param: None, prid: "ab;transport=tcp".into() },
        PushParams { provider: "ap ns".into(), param: None, prid: "ab".into() },
        PushParams { provider: "apns".into(), param: Some("x>\r\nVia: y".into()), prid: "ab".into() },
        PushParams { provider: String::new(), param: None, prid: "ab".into() },
    ] {
        a.push = Some(bad.clone());
        let e = engine.add_account(&a).expect_err("hostile push parameters must be refused");
        assert_eq!(e.code, ErrorCode::InvalidArgument, "{bad:?}: {e}");
        assert!(e.message.contains("push_"), "{bad:?}: {e}");
    }
    engine.shutdown().unwrap();
}

#[test]
fn tls_off_ignores_trust_mode_and_ca_file() {
    let _g = serial();
    let (engine, _rx) = Engine::with_channel(&EngineConfig {
        enable_tls: false,
        tls_trust_mode: TlsTrustMode::FileOnly,
        ..config()
    })
    .expect("FILE_ONLY without a CA file is ignored when TLS is off");
    engine.shutdown().unwrap();
}

#[test]
fn global_availability_is_validated_and_survives_future_accounts() {
    let _g = serial();
    let (engine, _) = Engine::with_channel(&config()).unwrap();
    for status in [Availability::Available, Availability::Busy, Availability::Away, Availability::DoNotDisturb] {
        engine.set_availability(status).unwrap();
    }
    for raw in [-1, 4, 123, 99] {
        assert_eq!(engine.set_availability(Availability::Unknown(raw)).unwrap_err().code, ErrorCode::InvalidArgument);
    }
    let account = engine.add_account(&unreachable_account(false)).unwrap();
    engine.set_availability(Availability::Available).unwrap();
    engine.remove_account(account).unwrap();
    engine.shutdown().unwrap();
    assert_eq!(engine.set_availability(Availability::Busy).unwrap_err().code, ErrorCode::InvalidState);
}
