//! Adapter between the `dringg` binding (the core's safe Rust API) and the GUI-independent `dringg-app-core` crate.
//!
//! - [`CoreEngine`] implements [`EngineClient`] over `dringg::Engine` (errors mapped to `EngineError`).
//! - [`create_engine`] builds the engine as the macOS `EngineSetup` does: TLS on with the system trust store; when TLS
//!   setup fails the engine is created WITHOUT TLS and the reason is kept (`TlsStatus::Unavailable`) — verification is
//!   never switched off; the database lives at `AppIdentity::database_path`; when it cannot be opened the engine runs
//!   without it (`PersistenceStatus::Unavailable`).
//! - [`EventPump`] owns a dedicated thread that receives the binding's events (std channel), maps them and calls
//!   `Store::apply_event` in order. It ends when the engine shuts down (the channel disconnects).
//!
//! Threading: every `EngineClient` method blocks briefly on the core's engine thread; callers (the GUI) run them on a
//! worker, never on the UI thread.
#![forbid(unsafe_code)]

pub mod deferred;
pub mod map;
#[cfg(windows)]
mod windows_trust;

pub use deferred::DeferredEngine;

use dringg_app_core::domain::*;
use dringg_app_core::engine::EngineClient;
use dringg_app_core::i18n::Msg;
use dringg_app_core::intents::Store;
use dringg_app_core::platform::AppIdentity;
use std::path::{Path, PathBuf};
use std::sync::mpsc::Receiver;
use std::sync::{Arc, Weak};
use std::thread::JoinHandle;
use std::time::{Duration, Instant};

/// `EngineClient` over the real core.
pub struct CoreEngine {
    engine: dringg::Engine,
    tls: TlsStatus,
    persistence: PersistenceStatus,
}

impl CoreEngine {
    /// The binding's engine (for diagnostics such as RTP statistics in the live tests).
    pub fn engine(&self) -> &dringg::Engine {
        &self.engine
    }
}

impl EngineClient for CoreEngine {
    fn set_availability(&self, availability: Availability) -> EngineResult<()> {
        let availability = match availability {
            Availability::Available => dringg::Availability::Available,
            Availability::Busy => dringg::Availability::Busy,
            Availability::Away => dringg::Availability::Away,
            Availability::DoNotDisturb => dringg::Availability::DoNotDisturb,
        };
        map::result(self.engine.set_availability(availability))
    }
    fn add_account(&self, config: &AccountConfiguration, password: Option<&str>) -> EngineResult<AccountId> {
        map::result(self.engine.add_account(&map::account_config(config, password))).map(map::account_id)
    }
    fn remove_account(&self, id: AccountId) -> EngineResult<()> {
        map::result(self.engine.remove_account(dringg::AccountId(id.0)))
    }
    fn remove_account_if_idle(&self, id: AccountId) -> EngineResult<()> {
        map::result(self.engine.remove_account_if_idle(dringg::AccountId(id.0)))
    }
    fn set_registered(&self, id: AccountId, registered: bool) -> EngineResult<()> {
        map::result(self.engine.set_registered(dringg::AccountId(id.0), registered))
    }
    fn make_call(&self, account: AccountId, destination: &str) -> EngineResult<CallId> {
        map::result(self.engine.make_call(dringg::AccountId(account.0), destination)).map(map::call_id)
    }
    fn subscribe_presence(&self, account: AccountId, destination: &str) -> EngineResult<PresenceId> {
        map::result(self.engine.subscribe_presence(dringg::AccountId(account.0), destination)).map(|id| PresenceId(id.0))
    }
    fn unsubscribe_presence(&self, id: PresenceId) -> EngineResult<()> {
        map::result(self.engine.unsubscribe_presence(dringg::PresenceId(id.0)))
    }
    fn answer(&self, call: CallId) -> EngineResult<()> {
        map::result(self.engine.answer(dringg::CallId(call.0)))
    }
    fn hang_up(&self, call: CallId) -> EngineResult<()> {
        // 0 = the core's default (BYE / CANCEL / 603 for a ringing incoming call).
        map::result(self.engine.hang_up(dringg::CallId(call.0), 0))
    }
    fn decline_incoming(&self, call: CallId) -> EngineResult<()> {
        map::result(self.engine.hang_up(dringg::CallId(call.0), 486))
    }
    fn set_hold(&self, call: CallId, hold: bool) -> EngineResult<()> {
        map::result(self.engine.set_hold(dringg::CallId(call.0), hold))
    }
    fn set_mute(&self, call: CallId, mute: bool) -> EngineResult<()> {
        map::result(self.engine.set_mute(dringg::CallId(call.0), mute))
    }
    fn send_dtmf(&self, call: CallId, digits: &str) -> EngineResult<()> {
        map::result(self.engine.send_dtmf(dringg::CallId(call.0), digits))
    }
    fn transfer(&self, call: CallId, destination: &str) -> EngineResult<()> {
        map::result(self.engine.transfer(dringg::CallId(call.0), destination))
    }
    fn transfer_attended(&self, call: CallId, consultation: CallId) -> EngineResult<()> {
        map::result(self.engine.transfer_attended(dringg::CallId(call.0), dringg::CallId(consultation.0)))
    }
    fn handle_network_change(&self) -> EngineResult<()> {
        map::result(self.engine.handle_network_change())
    }
    fn statistics(&self, call: CallId) -> EngineResult<CallStatistics> {
        map::result(self.engine.statistics(dringg::CallId(call.0))).map(|s| map::statistics(&s))
    }
    fn save_account(&self, account: &SavedAccount) -> EngineResult<Uuid> {
        let uuid = map::result(self.engine.save_account(&map::saved_to_binding(account)))?;
        Uuid::parse(&uuid).ok_or_else(|| EngineError::new(ErrorKind::Internal, "the core returned an invalid uuid"))
    }
    fn saved_accounts(&self) -> EngineResult<Vec<SavedAccount>> {
        map::result(self.engine.saved_accounts()).map(|v| v.iter().map(map::saved_from_binding).collect())
    }
    fn delete_saved_account(&self, uuid: Uuid) -> EngineResult<()> {
        map::result(self.engine.delete_saved_account(&uuid.to_string()))
    }
    fn history(&self, offset: usize, limit: usize) -> EngineResult<Vec<HistoryEntry>> {
        map::result(self.engine.history(offset, limit)).map(|v| v.iter().map(map::history).collect())
    }
    fn history_count(&self) -> EngineResult<usize> {
        map::result(self.engine.history_count())
    }
    fn delete_history_entry(&self, id: i64) -> EngineResult<()> {
        map::result(self.engine.delete_history_entry(id))
    }
    fn clear_history(&self) -> EngineResult<()> {
        map::result(self.engine.clear_history())
    }
    fn persistence_status(&self) -> PersistenceStatus {
        self.persistence.clone()
    }
    fn tls_status(&self) -> TlsStatus {
        self.tls.clone()
    }
    fn audio_devices(&self) -> EngineResult<Vec<AudioDevice>> {
        map::result(self.engine.audio_devices()).map(|v| v.iter().map(map::device).collect())
    }
    fn selected_audio_devices(&self) -> EngineResult<(AudioDeviceSelection, AudioDeviceSelection)> {
        map::result(self.engine.selected_audio_devices()).map(|(c, p)| (map::selection_from_binding(c), map::selection_from_binding(p)))
    }
    fn set_audio_devices(&self, capture: AudioDeviceSelection, playback: AudioDeviceSelection) -> EngineResult<()> {
        map::result(self.engine.set_audio_devices(map::selection_to_binding(capture), map::selection_to_binding(playback)))
    }
    fn refresh_audio_devices(&self) -> EngineResult<()> {
        map::result(self.engine.refresh_audio_devices())
    }
    fn shutdown(&self) {
        let _ = self.engine.shutdown(); // idempotent; errors only when called from the event thread (never here)
    }
}

/// What the app asks for when it creates the engine.
#[derive(Clone, Debug)]
pub struct EngineOptions {
    pub identity: AppIdentity,
    /// The per-user data base directory (the identity's folder is created below it). `None` = no database.
    pub data_base_dir: Option<PathBuf>,
    /// Never open a sound device (tests, autopilot, CI). No microphone, no OS permission prompt.
    pub null_audio: bool,
    pub user_agent: String,
    pub log_level: dringg::LogLevel,
    /// A CA file to trust in addition to the system store (tests). Never a verification bypass.
    pub extra_ca_file: Option<PathBuf>,
}

impl EngineOptions {
    pub fn new(identity: AppIdentity, data_base_dir: Option<PathBuf>) -> Self {
        EngineOptions {
            identity,
            data_base_dir,
            null_audio: false,
            user_agent: format!("DringgPhone-desktop/{}", env!("CARGO_PKG_VERSION")),
            log_level: dringg::LogLevel::Warn,
            extra_ca_file: None,
        }
    }

    pub fn database_path(&self) -> Option<PathBuf> {
        self.data_base_dir.as_deref().map(|b| self.identity.database_path(b))
    }

    /// The binding configuration (TLS on, system trust, DNS servers per platform). `tls_insecure_skip_verify` is never set.
    pub fn engine_config(&self) -> dringg::EngineConfig {
        dringg::EngineConfig {
            user_agent: Some(self.user_agent.clone()),
            log_level: self.log_level,
            enable_tls: true,
            tls_trust_mode: dringg::TlsTrustMode::System,
            tls_ca_file: self.extra_ca_file.clone(),
            tls_insecure_skip_verify: false,
            dns_servers: dns::system_dns_servers(),
            db_path: self.database_path(),
            null_audio: self.null_audio,
            ..dringg::EngineConfig::default()
        }
    }
}

/// DNS servers handed to the core.
pub mod dns {
    /// macOS and Linux: empty — the core discovers the system resolvers itself (`/etc/resolv.conf`).
    ///
    /// Windows: the adapters' DNS servers from `GetAdaptersAddresses` (up to 4, filtered and formatted for the core's
    /// `dns_servers` parser) by `dringg_app_platform::dns`. TYPE-CHECKED for x86_64-pc-windows-msvc, UNVERIFIED AT
    /// RUNTIME. Known gap (core): an explicit list is read once at engine creation and never refreshed on network change
    /// (`docs/architecture/sip-engine.md` S-4); the UI logs when the system's list changed, a restart applies it.
    pub fn system_dns_servers() -> Vec<String> {
        dringg_app_platform::dns::system_dns_servers()
    }
}

/// A created engine plus the receiver of its events (hand it to [`EventPump::start`]).
pub struct CreatedEngine {
    pub client: Arc<CoreEngine>,
    pub events: Receiver<dringg::Event>,
}

/// Reason text of a binding error (the core's message, else the code).
fn reason(e: &dringg::Error) -> String {
    if e.message.is_empty() {
        format!("{:?}", e.code)
    } else {
        e.message.clone()
    }
}

/// Creates the engine (blocking: never on the UI thread). Falls back as described in the crate docs; `AlreadyExists`
/// right after a previous engine was dropped is retried for up to 5 s (the binding documents a deferred destroy).
pub fn create_engine(opts: &EngineOptions) -> Result<CreatedEngine, PresentableError> {
    let config = opts.engine_config();
    #[cfg(windows)]
    let config = windows_trust::configure(config);
    if let Some(path) = &config.db_path {
        prepare_data_dir(path);
    }
    let deadline = Instant::now() + Duration::from_secs(5);
    loop {
        match create_with_fallbacks(&config, &|c| dringg::Engine::with_channel(c)) {
            Ok((engine, events, tls, persistence)) => {
                return Ok(CreatedEngine { client: Arc::new(CoreEngine { engine, tls, persistence }), events });
            }
            Err(e) if e.code == dringg::ErrorCode::AlreadyExists && Instant::now() < deadline => {
                std::thread::sleep(Duration::from_millis(50));
            }
            Err(e) => {
                let mapped = map::error(&e);
                return Err(PresentableError::from_engine(&mapped, Msg::ActionStartEngine));
            }
        }
    }
}

type Made<E> = (E, Receiver<dringg::Event>, TlsStatus, PersistenceStatus);
/// Creates one engine from a configuration (the binding's `Engine::with_channel`, or a fake in tests).
pub type EngineFactory<'a, E> = &'a dyn Fn(&dringg::EngineConfig) -> dringg::Result<(E, Receiver<dringg::Event>)>;
/// Sees every mapped event after the store applied it.
pub type EventObserver = Box<dyn Fn(&Event) + Send>;

/// The fallback policy, generic over the factory so it is testable without a core: database first (Storage error =>
/// again without database), within that TLS first (any error except AlreadyExists/Storage => again without TLS).
pub fn create_with_fallbacks<E>(
    config: &dringg::EngineConfig,
    make: EngineFactory<'_, E>,
) -> dringg::Result<Made<E>> {
    let with_tls = |c: &dringg::EngineConfig, p: PersistenceStatus| -> dringg::Result<Made<E>> {
        if !c.enable_tls {
            let (e, rx) = make(c)?;
            return Ok((e, rx, TlsStatus::Unavailable { reason: dringg_app_core::i18n::t(Msg::TlsDisabledInConfiguration) }, p));
        }
        match make(c) {
            Ok((e, rx)) => Ok((e, rx, TlsStatus::Available, p)),
            Err(err) if matches!(err.code, dringg::ErrorCode::AlreadyExists | dringg::ErrorCode::Storage) => Err(err),
            Err(err) => {
                let mut f = c.clone();
                f.enable_tls = false;
                f.tls_ca_file = None;
                f.tls_insecure_skip_verify = false;
                let (e, rx) = make(&f)?;
                Ok((e, rx, TlsStatus::Unavailable { reason: reason(&err) }, p))
            }
        }
    };
    let Some(path) = config.db_path.clone() else {
        return with_tls(config, PersistenceStatus::Disabled);
    };
    let path_text = path.display().to_string();
    match with_tls(config, PersistenceStatus::Enabled { path: path_text.clone() }) {
        Err(e) if e.code == dringg::ErrorCode::Storage => {
            let mut c = config.clone();
            c.db_path = None;
            with_tls(&c, PersistenceStatus::Unavailable { path: path_text, reason: reason(&e) })
        }
        other => other,
    }
}

/// The core needs the database's folder; the file itself is created by the core (mode 0600). Folder mode 0700.
fn prepare_data_dir(db_path: &Path) {
    if let Some(dir) = db_path.parent() {
        let _ = std::fs::create_dir_all(dir);
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            let _ = std::fs::set_permissions(dir, std::fs::Permissions::from_mode(0o700));
        }
    }
}

/// Dedicated thread: binding events -> `Store::apply_event`, in order. Holds the store weakly.
pub struct EventPump {
    thread: Option<JoinHandle<()>>,
}

impl EventPump {
    /// `observer` sees every mapped event after it was applied (trace output of the autopilot; `None` normally).
    pub fn start(events: Receiver<dringg::Event>, store: Weak<Store>, observer: Option<EventObserver>) -> EventPump {
        let thread = std::thread::Builder::new()
            .name("dringg-app-events".into())
            .spawn(move || {
                while let Ok(e) = events.recv() {
                    let mapped = map::event(&e);
                    let Some(store) = store.upgrade() else { break };
                    store.apply_event(&mapped);
                    if let Some(o) = &observer {
                        o(&mapped);
                    }
                }
            })
            .expect("spawn event thread");
        EventPump { thread: Some(thread) }
    }

    /// Waits for the thread to end (after the engine shut down). Bounded so a stuck handler never hangs quitting.
    pub fn join(mut self, timeout: Duration) -> bool {
        let Some(t) = self.thread.take() else { return true };
        let deadline = Instant::now() + timeout;
        while !t.is_finished() {
            if Instant::now() >= deadline {
                return false;
            }
            std::thread::sleep(Duration::from_millis(10));
        }
        t.join().is_ok()
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::cell::RefCell;
    use std::sync::mpsc::channel;

    fn err(code: dringg::ErrorCode, msg: &str) -> dringg::Error {
        dringg::Error { code, raw_status: code.raw(), message: msg.into() }
    }

    fn opts() -> EngineOptions {
        EngineOptions::new(AppIdentity::new(Some("org.dringg.phone.desktop.dev")), Some(PathBuf::from("/base")))
    }

    #[test]
    fn config_has_tls_with_system_trust_never_skip_verify_and_identity_database() {
        let c = opts().engine_config();
        assert!(c.enable_tls && !c.tls_insecure_skip_verify);
        assert_eq!(c.tls_trust_mode, dringg::TlsTrustMode::System);
        assert_eq!(c.db_path.as_deref(), Some(Path::new("/base/DringgPhoneDesktop.dev/dringg.sqlite")));
        if cfg!(not(windows)) {
            assert!(c.dns_servers.is_empty(), "macOS/Linux: the core discovers DNS servers");
        }
        let mut o = opts();
        o.data_base_dir = None;
        assert_eq!(o.engine_config().db_path, None);
    }

    #[test]
    fn tls_failure_falls_back_without_tls_and_keeps_the_reason() {
        let seen = RefCell::new(Vec::new());
        let make = |c: &dringg::EngineConfig| {
            seen.borrow_mut().push((c.enable_tls, c.db_path.is_some(), c.tls_insecure_skip_verify));
            if c.enable_tls {
                Err(err(dringg::ErrorCode::InvalidState, "no system trust store"))
            } else {
                Ok(((), channel().1))
            }
        };
        let (_, _, tls, p) = create_with_fallbacks(&opts().engine_config(), &make).unwrap();
        assert_eq!(tls, TlsStatus::Unavailable { reason: "no system trust store".into() });
        assert!(p.is_enabled());
        assert_eq!(*seen.borrow(), vec![(true, true, false), (false, true, false)], "never skip-verify");
    }

    #[test]
    fn storage_failure_falls_back_without_database() {
        let make = |c: &dringg::EngineConfig| if c.db_path.is_some() { Err(err(dringg::ErrorCode::Storage, "file is not a database")) } else { Ok(((), channel().1)) };
        let (_, _, tls, p) = create_with_fallbacks(&opts().engine_config(), &make).unwrap();
        assert_eq!(tls, TlsStatus::Available);
        // The path text uses the platform's separator ("/base\DringgPhoneDesktop.dev\dringg.sqlite" on Windows).
        let path = Path::new("/base").join("DringgPhoneDesktop.dev").join("dringg.sqlite").display().to_string();
        assert_eq!(p, PersistenceStatus::Unavailable { path, reason: "file is not a database".into() });
    }

    #[test]
    fn already_exists_is_not_masked() {
        let make = |_: &dringg::EngineConfig| -> dringg::Result<((), Receiver<dringg::Event>)> { Err(err(dringg::ErrorCode::AlreadyExists, "")) };
        assert_eq!(create_with_fallbacks(&opts().engine_config(), &make).unwrap_err().code, dringg::ErrorCode::AlreadyExists);
    }

    #[test]
    fn event_pump_applies_in_order_and_ends_on_disconnect() {
        let rig = dringg_app_core::intents::testkit::Rig::new();
        let (tx, rx) = channel();
        let pump = EventPump::start(rx, Arc::downgrade(&rig.store), None);
        tx.send(dringg::Event::Registration { account: dringg::AccountId(5), state: dringg::RegistrationState::InProgress, sip_status: 0, reason: String::new() }).unwrap();
        tx.send(dringg::Event::Registration { account: dringg::AccountId(5), state: dringg::RegistrationState::Registered, sip_status: 200, reason: "OK".into() }).unwrap();
        drop(tx);
        assert!(pump.join(Duration::from_secs(5)));
        assert_eq!(rig.store.state().accounts[&AccountId(5)].registration, RegistrationState::Registered);
    }
}
