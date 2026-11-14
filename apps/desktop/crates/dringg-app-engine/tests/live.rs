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
use dringg_app_core::intents::{HistoryModel, Store, StoreConfig};
use dringg_app_core::platform::{AppIdentity, InMemoryPreferences, InMemorySecretStore, SecretStore, SystemClock};
use dringg_app_core::presentation::history_row::TimeContext;
use dringg_app_core::presentation::transfer::TransferPresentation;
use dringg_app_core::state::AppState;
use dringg_app_engine::{create_engine, EngineOptions, EventPump};
use std::path::PathBuf;
use std::sync::{Arc, Mutex};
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

/// Both live tests register account 1003: one at a time.
static ONE_AT_A_TIME: Mutex<()> = Mutex::new(());

/// Engine + store + event pump over the real core, as the app builds them (null audio, temporary data folder).
struct Env {
    server: String,
    password: String,
    base: PathBuf,
    client: Arc<dyn EngineClient>,
    secrets: Arc<InMemorySecretStore>,
    store: Arc<Store>,
    pump: EventPump,
}

impl Env {
    fn start(name: &str) -> Option<Env> {
        let Ok(server) = std::env::var("DRINGG_IT_SERVER") else {
            eprintln!("SKIP: DRINGG_IT_SERVER not set (live test not run)");
            return None;
        };
        let password = std::env::var("EXT1003_PASSWORD").expect("EXT1003_PASSWORD (source test-accounts.env)");
        let base: PathBuf = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join(format!("../../../../build/desktop/live-engine-{name}-{}", std::process::id()));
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
        Some(Env { server, password, base, client, secrets, store, pump })
    }

    /// Adds account 1003 through the store intent (the Settings form's path) and waits until it is registered.
    fn add_registered_account(&self) -> Uuid {
        let id = Uuid::from_random_bytes(*b"dringg-live-1003");
        let mut acct = StoredAccount::new(id, "1003", self.server.clone());
        acct.srtp = StoredSrtp::Mandatory;
        acct.srtp_allow_insecure_signaling = true;
        assert_eq!(self.store.save_account(&acct, Some(&self.password)), None);
        assert_eq!(self.secrets.password(id).unwrap().as_deref(), Some(self.password.as_str()), "the password went to the secret store");
        wait(&self.store, "registered", 10, |s| !s.dialable_profiles().is_empty());
        id
    }

    /// Deletes the account, shuts the engine down and removes the temporary data folder.
    fn finish(self, id: Uuid) {
        assert_eq!(self.store.delete_account(id), None);
        assert!(self.client.saved_accounts().unwrap().is_empty());
        assert_eq!(self.secrets.count(), 0);
        self.store.shutdown();
        let base = self.base.clone();
        let (pump, store, client) = (self.pump, self.store, self.client);
        assert!(pump.join(Duration::from_secs(5)), "event thread ended after shutdown");
        drop(store);
        drop(client);
        std::fs::remove_dir_all(&base).expect("remove temporary data folder");
        eprintln!("[live] clean shutdown, temporary data removed");
    }
}

#[test]
fn live_blind_transfer_failure_keeps_the_call_then_history_shows_the_row() {
    let _one = ONE_AT_A_TIME.lock().unwrap_or_else(|p| p.into_inner());
    let Some(env) = Env::start("transfer") else { return };
    let store = env.store.clone();
    let id = env.add_registered_account();
    let call = store.place_call("600", Some(id)).expect("place call");
    wait(&store, "active + media active", 10, |s| s.calls.get(&call).map(|c| c.state == CallState::Active && c.media == MediaState::Active).unwrap_or(false));
    // Asterisk's echo application has no second party: the REFER to 602 is refused.
    store.transfer(call, "602").expect("the core accepts the request");
    wait(&store, "transfer failed", 10, |s| s.calls.get(&call).and_then(|c| c.transfer.as_ref()).map(|t| t.phase == TransferPhase::Failed).unwrap_or(false));
    let s = store.state();
    let c = s.calls.get(&call).unwrap();
    let shown = TransferPresentation::make(c.transfer.as_ref()).expect("a failure message");
    eprintln!("[live] transfer shows: {:?} (status {} reason {:?})", shown.text, c.transfer.as_ref().unwrap().sip_status, c.transfer.as_ref().unwrap().reason);
    assert!(shown.text.starts_with("Transfer failed ("), "{}", shown.text);
    assert!(shown.is_dismissible());
    assert_eq!(c.state, CallState::Active, "a failed transfer leaves the call active");
    assert!(TransferPresentation::can_start(c.transfer.as_ref()), "a retry is possible");
    store.dismiss_transfer_message(call);
    assert_eq!(TransferPresentation::make(store.state().calls.get(&call).unwrap().transfer.as_ref()), None, "dismissed");

    let rev = store.state().history_revision;
    store.hang_up(call).expect("hang up");
    wait(&store, "ended", 5, |s| s.calls.get(&call).map(|c| c.is_ended()).unwrap_or(true));
    wait(&store, "history changed", 5, |s| s.history_revision > rev);
    let mut hm = HistoryModel::new();
    hm.reload(&store);
    let now = store.clock().now();
    let rows = hm.rows(TimeContext { now, utc_offset_minutes: 0 });
    assert!(rows.iter().any(|r| r.title.contains("600") && r.duration_text.is_some() && r.srtp), "the History model shows the call: {rows:?}");
    drop(store);
    env.finish(id);
}

#[test]
fn live_account_call_srtp_hold_dtmf_history_shutdown() {
    let _one = ONE_AT_A_TIME.lock().unwrap_or_else(|p| p.into_inner());
    let Some(env) = Env::start("basic") else { return };
    let (store, client) = (env.store.clone(), env.client.clone());
    let id = env.add_registered_account();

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

    drop((store, client));
    env.finish(id);
}
