use super::IntentResult;
use crate::i18n::{t, Msg};
use crate::domain::*;
use crate::engine::EngineClient;
use crate::platform::{AppIdentity, Clock, NetworkStatus, Preferences, SecretStore};
use crate::reducer::reduce;
use crate::state::*;
use crate::storage::{AccountStorageIssue, AccountStorageMode};
use std::collections::HashSet;
use std::sync::{Arc, Mutex, MutexGuard};

/// Called after every change with the previous and the new state (notifications, tray, badge, rendering). Runs on the
/// thread that caused the change, serialised, with no store lock held: it may read the store but must NOT call a
/// mutating method of the store synchronously (hand off to a queue instead).
pub type Subscriber = Arc<dyn Fn(&AppState, &AppState) + Send + Sync>;

/// Enqueues transient events for a model. Must not block or call back into Store. False removes a closed consumer.
pub type EventSubscriber = Arc<dyn Fn(&Event) -> bool + Send + Sync>;
pub type IncomingAdmission = Arc<dyn Fn(Uuid) -> bool + Send + Sync>;

pub(super) fn lock<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(|p| p.into_inner())
}

/// Everything the store needs from outside.
#[derive(Clone)]
pub struct StoreConfig {
    pub engine: Arc<dyn EngineClient>,
    pub clock: Arc<dyn Clock>,
    pub secrets: Arc<dyn SecretStore>,
    pub prefs: Arc<dyn Preferences>,
    pub identity: AppIdentity,
}

/// Session facts that are not part of `AppState` (the views read them through accessors).
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Meta {
    pub persistence: PersistenceStatus,
    pub account_storage_mode: AccountStorageMode,
    pub storage_issues: Vec<AccountStorageIssue>,
    pub tls: TlsStatus,
}

impl Meta {
    /// Why TLS cannot be selected, `None` when it can.
    pub fn tls_unavailable_reason(&self) -> Option<String> {
        match &self.tls {
            TlsStatus::Unavailable { reason } => Some(reason.clone()),
            TlsStatus::Unknown => Some(t(Msg::TlsEngineNotStarted)),
            TlsStatus::Available => None,
        }
    }
}

/// Single source of truth for the UI. Owns the engine client, folds core events into `AppState` and exposes the user
/// intents. No SIP logic. Passwords live only in the `SecretStore` and are passed through to the engine; they are never
/// retained in the state.
pub struct Store {
    event_subs: Mutex<Vec<EventSubscriber>>,
    pub(super) cfg: StoreConfig,
    state: Mutex<AppState>,
    pub(super) meta: Mutex<Meta>,
    subs: Mutex<Vec<Subscriber>>,
    /// Serialises change notifications so subscribers see changes in order.
    notify: Mutex<()>,
    pub(super) answering: Mutex<HashSet<CallId>>,
    incoming_admission: Mutex<Option<IncomingAdmission>>,
    suppressed_incoming: Mutex<HashSet<CallId>>,
}

impl Store {
    pub fn new(cfg: StoreConfig) -> Store {
        Store {
            event_subs: Mutex::new(Vec::new()),
            cfg,
            state: Mutex::new(AppState::new()),
            meta: Mutex::new(Meta {
                persistence: PersistenceStatus::Unknown,
                account_storage_mode: AccountStorageMode::SessionOnly,
                storage_issues: vec![],
                tls: TlsStatus::Unknown,
            }),
            subs: Mutex::new(Vec::new()),
            notify: Mutex::new(()),
            answering: Mutex::new(HashSet::new()),
            incoming_admission: Mutex::new(None),
            suppressed_incoming: Mutex::new(HashSet::new()),
        }
    }

    // ---- observation ----

    /// A copy of the current state.
    pub fn state(&self) -> AppState {
        lock(&self.state).clone()
    }
    pub fn meta(&self) -> Meta {
        lock(&self.meta).clone()
    }
    pub fn subscribe(&self, s: Subscriber) {
        lock(&self.subs).push(s);
    }
    pub fn subscribe_events(&self, s: EventSubscriber) {
        lock(&self.event_subs).push(s);
    }
    pub fn set_incoming_admission(&self, admission: IncomingAdmission) {
        *lock(&self.incoming_admission) = Some(admission);
    }

    pub(crate) fn subscribe_presence(&self, account: AccountId, destination: &str) -> EngineResult<PresenceId> {
        self.cfg.engine.subscribe_presence(account, destination)
    }
    pub(crate) fn unsubscribe_presence(&self, id: PresenceId) -> EngineResult<()> {
        self.cfg.engine.unsubscribe_presence(id)
    }
    pub fn clock(&self) -> &Arc<dyn Clock> {
        &self.cfg.clock
    }
    pub fn identity(&self) -> &AppIdentity {
        &self.cfg.identity
    }

    /// Applies `f` to the state and notifies subscribers when it changed something.
    pub(super) fn update<R>(&self, f: impl FnOnce(&mut AppState) -> R) -> R {
        let _order = lock(&self.notify);
        let (old, new, r) = {
            let mut g = lock(&self.state);
            let old = g.clone();
            let r = f(&mut g);
            if old.engine != g.engine || old.network != g.network || old.profiles != g.profiles || old.dialable_profiles() != g.dialable_profiles() || old.native_account_identities_changed(&g) {
                g.presence_revision = old.presence_revision.wrapping_add(1);
            }
            (old, g.clone(), r)
        };
        if old != new {
            let subs: Vec<Subscriber> = lock(&self.subs).clone();
            for s in subs {
                s(&old, &new);
            }
        }
        r
    }

    /// Folds one core event into the state. Call from the adapter's event thread, in order.
    pub fn apply_event(&self, event: &Event) {
        if let Event::CallState { call, account, state, direction: CallDirection::Incoming, .. } = event {
            let already_live = self.state().calls.get(call).is_some_and(|c| !matches!(c.state, CallState::Idle | CallState::Ended | CallState::Unknown(_)));
            let profile = self.state().profiles.iter().find(|p| p.engine_id == Some(*account)).map(|p| p.id());
            let admission = lock(&self.incoming_admission).clone();
            if !already_live && matches!(state, CallState::Incoming | CallState::Ringing) && profile.is_some_and(|id| admission.is_some_and(|f| !f(id))) {
                lock(&self.suppressed_incoming).insert(*call);
                let _ = self.cfg.engine.decline_incoming(*call);
            }
        }
        let call = match event {
            Event::CallState { call, .. } | Event::CallMedia { call, .. } | Event::Dtmf { call, .. } | Event::CallTransfer { call, .. } => Some(*call),
            _ => None,
        };
        if call.is_some_and(|id| lock(&self.suppressed_incoming).contains(&id)) {
            if let Event::CallState { call, state: CallState::Ended, .. } = event {
                lock(&self.suppressed_incoming).remove(call);
            }
            return;
        }
        let now = self.cfg.clock.now();
        self.update(|s| *s = reduce(s, event, now));
        lock(&self.event_subs).retain(|subscriber| subscriber(event));
    }

    // ---- lifecycle ----

    /// The engine exists: mark it running, read its capabilities and restore the saved accounts. Idempotent.
    pub fn start(&self) {
        let first = self.update(|s| {
            if matches!(s.engine, EngineStatus::Starting | EngineStatus::Failed(_)) {
                s.engine = EngineStatus::Running;
                true
            } else {
                false
            }
        });
        if !first {
            return;
        }
        {
            let mut m = lock(&self.meta);
            m.tls = self.cfg.engine.tls_status();
            m.persistence = self.cfg.engine.persistence_status();
        }
        self.restore_accounts();
    }

    /// The engine could not be created (`error` is shown by the views).
    pub fn fail_start(&self, error: PresentableError) {
        self.update(|s| s.engine = EngineStatus::Failed(error));
    }

    /// Stops the engine (blocks about a second: never on the UI thread).
    pub fn shutdown(&self) {
        let was_running = self.update(|s| {
            let r = s.engine == EngineStatus::Running;
            s.engine = EngineStatus::Stopped;
            r
        });
        if was_running {
            self.cfg.engine.shutdown();
        }
    }

    // ---- plumbing for intents ----

    /// Runs an engine call and returns its error in presentable form (no global error).
    pub(super) fn perform_result<T>(&self, action: Msg, f: impl FnOnce(&dyn EngineClient) -> EngineResult<T>) -> IntentResult<T> {
        if lock(&self.state).engine != EngineStatus::Running {
            return Err(PresentableError::engine_not_running(action));
        }
        f(self.cfg.engine.as_ref()).map_err(|e| PresentableError::from_engine(&e, action))
    }

    /// Like `perform_result`, but also surfaces failures as `AppState::last_error` (the global banner).
    pub(super) fn perform<T>(&self, action: Msg, f: impl FnOnce(&dyn EngineClient) -> EngineResult<T>) -> IntentResult<T> {
        self.perform_result(action, f).inspect_err(|e| {
            self.update(|s| s.last_error = Some(e.clone()));
        })
    }

    pub fn dismiss_error(&self) {
        self.update(|s| s.last_error = None);
    }

    /// Records the network status (from the path source); views and the tray react to it.
    pub fn set_network(&self, status: NetworkStatus) {
        self.update(|s| {
            if s.network != status {
                s.set_network(status);
            }
        });
    }

    /// The Calls view was shown: missed calls are acknowledged (badge clears).
    pub fn clear_missed_calls(&self) {
        self.update(|s| s.clear_missed_calls());
    }

    pub fn dismiss_call(&self, id: CallId) {
        self.update(|s| s.dismiss_call(id));
    }

    pub fn dismiss_transfer_message(&self, id: CallId) {
        self.update(|s| s.dismiss_transfer_message(id));
    }

    /// Name of the account a call belongs to, for the call card.
    pub fn account_title(&self, call: &CallInfo) -> Option<String> {
        account_title_in(&self.state(), call)
    }

    /// Tells the core the network changed (or the machine woke up). Best effort: a failure is returned, not shown; the
    /// core keeps its own retry policy.
    pub fn handle_network_change(&self) -> IntentResult {
        self.perform_result(Msg::ActionHandleNetworkChange, |e| e.handle_network_change())
    }

    /// RTP counters of a live call, `None` when unavailable.
    pub fn statistics(&self, call: CallId) -> Option<CallStatistics> {
        self.perform_result(Msg::ActionReadStatistics, |e| e.statistics(call)).ok()
    }
}

/// Name of the account a call belongs to (the saved profile's title, else the engine account's).
pub fn account_title_in(state: &AppState, call: &CallInfo) -> Option<String> {
    let aid = call.account?;
    state
        .profiles
        .iter()
        .find(|p| p.engine_id == Some(aid))
        .map(|p| p.settings.title())
        .or_else(|| state.accounts.get(&aid).and_then(|a| a.config.as_ref()).map(|c| c.title()))
}
