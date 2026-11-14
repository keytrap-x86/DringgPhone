//! LIVE test against the shared Asterisk (account 1003, SRTP mandatory over UDP with the explicit insecure-signalling
//! opt-in). Gated: without `DRINGG_IT_SERVER` it returns early and prints SKIP (a skip, not a pass). Run it under the
//! shared lock:
//!
//! ```sh
//! set -a; . infrastructure/sip-test-server/test-accounts.env; set +a
//! DRINGG_IT_SERVER=127.0.0.1:5060 lockf <lock> cargo test --offline -p dringg-app-engine --test live -- --nocapture
//! ```
//!
//! Null audio (no sound device, no microphone, no permission prompt), a temporary database under build/desktop/, the dev
//! app id, in-memory secret store and preferences (nothing reaches the OS credential store). Removed afterwards.

use dringg_app_core::domain::*;
use dringg_app_core::engine::EngineClient;
use dringg_app_core::intents::{Store, StoreConfig};
use dringg_app_core::platform::{AppIdentity, InMemoryPreferences, InMemorySecretStore, SecretStore, SystemClock};
use dringg_app_core::state::AppState;
use dringg_app_engine::{create_engine, EngineOptions, EventPump};
use std::path::PathBuf;
use std::sync::Arc;
use std::time::{Duration, Instant};

fn wait(store: &Store, what: &str, secs: u64, pred: impl Fn(&AppState) -> bool) {
    let deadline = Instant::now() + Duration::from_secs(secs);
    while Instant::now() < deadline {
        if pred(&store.state()) {
            eprintln!("[live] {what}: ok");
            return;
        }
        std::thread::sleep(Duration::from_millis(50));
    }
    panic!("[live] {what}: timed out; state = {:#?}", store.state().calls);
}

#[test]
fn live_account_call_srtp_hold_dtmf_history_shutdown() {
    let Ok(server) = std::env::var("DRINGG_IT_SERVER") else {
        eprintln!("SKIP: DRINGG_IT_SERVER not set (live test not run)");
        return;
    };
    let password = std::env::var("EXT1003_PASSWORD").expect("EXT1003_PASSWORD (source test-accounts.env)");
    let base: PathBuf = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join(format!("../../../../build/desktop/live-engine-{}", std::process::id()));
    let identity = AppIdentity::new(Some("org.dringg.phone.desktop.dev"));
    let mut opts = EngineOptions::new(identity.clone(), Some(base.clone()));
    opts.null_audio = true;
    let created = create_engine(&opts).expect("engine");
    let client = created.client.clone();
    assert!(client.tls_status().is_available(), "TLS with the system trust store is available on macOS");
    let secrets = Arc::new(InMemorySecretStore::new());
    let prefs = Arc::new(InMemoryPreferences::new());
    let store = Arc::new(Store::new(StoreConfig { engine: client.clone(), clock: Arc::new(SystemClock), secrets: secrets.clone(), prefs, identity }));
    let pump = EventPump::start(created.events, Arc::downgrade(&store), None);
    store.start();
    assert!(store.meta().persistence.is_enabled());

    // Add account 1003 through the store intent (the Settings form's path).
    let id = Uuid::from_random_bytes(*b"dringg-live-1003");
    let mut acct = StoredAccount::new(id, "1003", server.clone());
    acct.srtp = StoredSrtp::Mandatory;
    acct.srtp_allow_insecure_signaling = true;
    assert_eq!(store.save_account(&acct, Some(&password)), None);
    assert_eq!(secrets.password(id).unwrap().as_deref(), Some(password.as_str()), "the password went to the secret store");
    wait(&store, "registered", 10, |s| !s.dialable_profiles().is_empty());

    let call = store.place_call("600", Some(id)).expect("place call");
    wait(&store, "active + media active + srtp", 10, |s| {
        s.calls.get(&call).map(|c| c.state == CallState::Active && c.media == MediaState::Active && c.srtp_active).unwrap_or(false)
    });
    store.toggle_hold(call).expect("hold");
    wait(&store, "local hold", 5, |s| s.calls.get(&call).map(|c| c.media == MediaState::LocalHold).unwrap_or(false));
    store.toggle_hold(call).expect("resume");
    wait(&store, "resumed", 5, |s| s.calls.get(&call).map(|c| c.media == MediaState::Active).unwrap_or(false));
    store.send_dtmf("1").expect("dtmf");
    std::thread::sleep(Duration::from_millis(1200));
    let stats = store.statistics(call).expect("statistics");
    eprintln!("[live] rtp rx={} tx={}", stats.rx_packets, stats.tx_packets);
    assert!(stats.tx_packets > 0);
    let rev = store.state().history_revision;
    store.hang_up(call).expect("hang up");
    wait(&store, "ended", 5, |s| s.calls.get(&call).map(|c| c.is_ended()).unwrap_or(true));
    wait(&store, "history changed", 5, |s| s.history_revision > rev);
    let rows = client.history(0, 10).expect("history");
    assert!(rows.iter().any(|r| r.remote_uri.contains("600") && r.answered && r.srtp), "history has the call: {rows:?}");

    // The saved account round-trips through the core database.
    let saved = client.saved_accounts().expect("saved accounts");
    let row = saved.iter().find(|s| s.uuid == Some(id)).expect("saved row");
    assert_eq!((row.username.as_str(), row.srtp, row.srtp_allow_insecure_signaling), ("1003", SrtpMode::Mandatory, true));
    assert_eq!(StoredAccount::from_saved(row, true).map(|a| (a.srtp, a.transport)), Some((StoredSrtp::Mandatory, StoredTransport::Udp)));

    assert_eq!(store.delete_account(id), None);
    assert!(client.saved_accounts().unwrap().is_empty());
    assert_eq!(secrets.count(), 0);

    store.shutdown();
    assert!(pump.join(Duration::from_secs(5)), "event thread ended after shutdown");
    drop(store);
    drop(client);
    std::fs::remove_dir_all(&base).expect("remove temporary data folder");
    eprintln!("[live] clean shutdown, temporary data removed");
}
