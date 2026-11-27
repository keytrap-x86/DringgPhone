use super::EngineClient;
use crate::domain::*;
use std::collections::HashMap;
use std::sync::{Arc, Mutex};

#[derive(Default)]
struct Inner {
    /// Operation log, e.g. "makeCall:1:600", "answer:2", "hold:1:false", "dtmf:10:5", "transfer:10:602".
    calls: Vec<String>,
    /// Persistence/audio operations, e.g. "history:0:50", "deleteHistoryEntry:2", "clearHistory".
    db_calls: Vec<String>,
    next_account: i32,
    next_call: i32,
    next_presence: i32,
    fail_all: Option<EngineError>,
    fail_ops: HashMap<String, EngineError>,
    /// The next `n` calls of an operation fail, then it works again.
    fail_counts: HashMap<String, (EngineError, usize)>,
    events_before_return: Vec<Event>,
    presence_events_before_return: Vec<Event>,
    sink: Option<Arc<dyn Fn(Event) + Send + Sync>>,
    /// Passwords handed to `add_account`, in order (so tests can assert they travel to the engine only).
    passwords: Vec<Option<String>>,
    added: Vec<AccountConfiguration>,
    saved: Vec<SavedAccount>,
    history_rows: Vec<HistoryEntry>,
    devices: Vec<AudioDevice>,
    devices_after_refresh: Option<Vec<AudioDevice>>,
    selected: Option<(AudioDeviceSelection, AudioDeviceSelection)>,
    persistence: Option<PersistenceStatus>,
    tls: Option<TlsStatus>,
    shutdown_calls: usize,
}

/// Records every call and returns scripted results. Ids start at 1 and increase.
pub struct FakeEngine {
    inner: Mutex<Inner>,
}

impl Default for FakeEngine {
    fn default() -> Self {
        Self::new()
    }
}

impl FakeEngine {
    pub fn new() -> FakeEngine {
        FakeEngine { inner: Mutex::new(Inner { next_account: 1, next_call: 1, ..Inner::default() }) }
    }
    /// Models the native SIP stack reusing a removed account slot in integration fixtures.
    pub fn reuse_next_account_id(&self, id: AccountId) { self.g().next_account = id.0; }
    fn g(&self) -> std::sync::MutexGuard<'_, Inner> {
        self.inner.lock().unwrap_or_else(|p| p.into_inner())
    }
    /// Every engine operation fails with `e` until cleared with `None`.
    pub fn fail_with(&self, e: Option<EngineError>) {
        self.g().fail_all = e;
    }
    /// The named operation (the method name in camelCase as logged, e.g. "makeCall", "saveAccount") fails with `e`.
    pub fn fail_op(&self, op: &str, e: Option<EngineError>) {
        let mut g = self.g();
        match e {
            Some(e) => g.fail_ops.insert(op.to_string(), e),
            None => g.fail_ops.remove(op),
        };
    }
    /// The next `count` calls of the named operation fail with `e`.
    pub fn fail_next(&self, op: &str, e: EngineError, count: usize) {
        self.g().fail_counts.insert(op.to_string(), (e, count));
    }
    /// Where the fake delivers events (the store's `apply_event`).
    pub fn set_event_sink(&self, sink: Arc<dyn Fn(Event) + Send + Sync>) {
        self.g().sink = Some(sink);
    }
    /// Events delivered (through the sink) BEFORE `make_call` returns, as the core may do.
    pub fn set_events_before_make_call_returns(&self, events: Vec<Event>) {
        self.g().events_before_return = events;
    }
    pub fn set_events_before_presence_returns(&self, events: Vec<Event>) {
        self.g().presence_events_before_return = events;
    }
    pub fn calls(&self) -> Vec<String> {
        self.g().calls.clone()
    }
    pub fn db_calls(&self) -> Vec<String> {
        self.g().db_calls.clone()
    }
    pub fn passwords(&self) -> Vec<Option<String>> {
        self.g().passwords.clone()
    }
    pub fn added_configs(&self) -> Vec<AccountConfiguration> {
        self.g().added.clone()
    }
    pub fn saved(&self) -> Vec<SavedAccount> {
        self.g().saved.clone()
    }
    pub fn seed_saved(&self, rows: Vec<SavedAccount>) {
        self.g().saved = rows;
    }
    pub fn set_history(&self, rows: Vec<HistoryEntry>) {
        self.g().history_rows = rows;
    }
    pub fn set_devices(&self, devices: Vec<AudioDevice>) {
        self.g().devices = devices;
    }
    /// The device list the next `refresh_audio_devices` switches to (a plug/unplug). Like the core, a selected device that
    /// is gone falls back to the system default and one that moved keeps pointing at the same device.
    pub fn set_devices_after_refresh(&self, devices: Vec<AudioDevice>) {
        self.g().devices_after_refresh = Some(devices);
    }
    pub fn set_selected(&self, capture: AudioDeviceSelection, playback: AudioDeviceSelection) {
        self.g().selected = Some((capture, playback));
    }
    pub fn set_persistence(&self, p: PersistenceStatus) {
        self.g().persistence = Some(p);
    }
    pub fn set_tls(&self, t: TlsStatus) {
        self.g().tls = Some(t);
    }
    pub fn shutdown_count(&self) -> usize {
        self.g().shutdown_calls
    }
    fn check(&self, op: &str) -> EngineResult<()> {
        let mut g = self.g();
        if let Some((e, n)) = g.fail_counts.get_mut(op) {
            if *n > 0 {
                *n -= 1;
                return Err(e.clone());
            }
        }
        if let Some(e) = g.fail_ops.get(op) {
            return Err(e.clone());
        }
        match &g.fail_all {
            Some(e) => Err(e.clone()),
            None => Ok(()),
        }
    }
    fn log(&self, entry: String) {
        self.g().calls.push(entry);
    }
    fn log_db(&self, entry: String) {
        self.g().db_calls.push(entry);
    }
    fn persistence_enabled(&self) -> EngineResult<()> {
        if self.persistence_status().is_enabled() {
            Ok(())
        } else {
            Err(EngineError::new(ErrorKind::InvalidState, "persistence is not enabled"))
        }
    }
}

impl EngineClient for FakeEngine {
    fn subscribe_presence(&self, account: AccountId, destination: &str) -> EngineResult<PresenceId> {
        self.log_db(format!("subscribePresence:{}:{destination}", account.0));
        self.check("subscribePresence")?;
        let mut g = self.g();
        g.next_presence += 1;
        let id = PresenceId(g.next_presence);
        let events = std::mem::take(&mut g.presence_events_before_return);
        let sink = g.sink.clone();
        drop(g);
        if let Some(sink) = sink { for event in events { sink(event); } }
        Ok(id)
    }
    fn unsubscribe_presence(&self, id: PresenceId) -> EngineResult<()> {
        self.log_db(format!("unsubscribePresence:{}", id.0));
        self.check("unsubscribePresence")
    }
    fn add_account(&self, config: &AccountConfiguration, password: Option<&str>) -> EngineResult<AccountId> {
        self.check("addAccount")?;
        let mut g = self.g();
        let id = g.next_account;
        g.next_account += 1;
        g.calls.push(format!("addAccount:{}@{}", config.username, config.domain));
        g.passwords.push(password.map(str::to_string));
        g.added.push(config.clone());
        Ok(AccountId(id))
    }
    fn remove_account(&self, id: AccountId) -> EngineResult<()> {
        self.check("removeAccount")?;
        self.log(format!("removeAccount:{}", id.0));
        Ok(())
    }
    fn remove_account_if_idle(&self, id: AccountId) -> EngineResult<()> {
        self.check("removeAccountIfIdle")?;
        self.log(format!("removeAccountIfIdle:{}",id.0));
        Ok(())
    }
    fn set_registered(&self, id: AccountId, registered: bool) -> EngineResult<()> {
        self.check("setRegistered")?;
        self.log(format!("setRegistered:{}:{registered}", id.0));
        Ok(())
    }
    fn make_call(&self, account: AccountId, destination: &str) -> EngineResult<CallId> {
        self.check("makeCall")?;
        let mut g = self.g();
        let id = g.next_call + 9; // call ids start at 10 so they differ from account ids in logs
        g.next_call += 1;
        g.calls.push(format!("makeCall:{}:{destination}", account.0));
        let (sink, events) = (g.sink.clone(), std::mem::take(&mut g.events_before_return));
        drop(g);
        if let Some(sink) = sink {
            for e in events {
                sink(e);
            }
        }
        Ok(CallId(id))
    }
    fn answer(&self, call: CallId) -> EngineResult<()> {
        self.check("answer")?;
        self.log(format!("answer:{}", call.0));
        Ok(())
    }
    fn hang_up(&self, call: CallId) -> EngineResult<()> {
        self.check("hangUp")?;
        self.log(format!("hangUp:{}", call.0));
        Ok(())
    }
    fn set_hold(&self, call: CallId, hold: bool) -> EngineResult<()> {
        self.check("setHold")?;
        self.log(format!("hold:{}:{hold}", call.0));
        Ok(())
    }
    fn set_mute(&self, call: CallId, mute: bool) -> EngineResult<()> {
        self.check("setMute")?;
        self.log(format!("mute:{}:{mute}", call.0));
        Ok(())
    }
    fn send_dtmf(&self, call: CallId, digits: &str) -> EngineResult<()> {
        self.check("sendDtmf")?;
        self.log(format!("dtmf:{}:{digits}", call.0));
        Ok(())
    }
    fn transfer(&self, call: CallId, destination: &str) -> EngineResult<()> {
        self.check("transfer")?;
        self.log(format!("transfer:{}:{destination}", call.0));
        Ok(())
    }
    fn transfer_attended(&self, call: CallId, consultation: CallId) -> EngineResult<()> {
        self.check("transferAttended")?;
        self.log(format!("transferAttended:{}:{}", call.0, consultation.0));
        Ok(())
    }
    fn handle_network_change(&self) -> EngineResult<()> {
        self.check("handleNetworkChange")?;
        self.log("handleNetworkChange".to_string());
        Ok(())
    }
    fn statistics(&self, _call: CallId) -> EngineResult<CallStatistics> {
        self.check("statistics")?;
        Ok(CallStatistics::default())
    }
    fn save_account(&self, account: &SavedAccount) -> EngineResult<Uuid> {
        self.check("saveAccount")?;
        self.persistence_enabled()?;
        let uuid = account.uuid.unwrap_or(Uuid(0x1000 + self.g().saved.len() as u128));
        self.log_db(format!("saveAccount:{uuid}"));
        let mut row = account.clone();
        row.uuid = Some(uuid);
        let mut g = self.g();
        match g.saved.iter().position(|s| s.uuid == Some(uuid)) {
            Some(i) => g.saved[i] = row,
            None => g.saved.push(row),
        }
        Ok(uuid)
    }
    fn saved_accounts(&self) -> EngineResult<Vec<SavedAccount>> {
        self.check("savedAccounts")?;
        self.persistence_enabled()?;
        self.log_db("savedAccounts".to_string());
        let mut rows = self.g().saved.clone();
        rows.sort_by_key(|r| r.sort_order); // stable: ties keep creation order
        Ok(rows)
    }
    fn delete_saved_account(&self, uuid: Uuid) -> EngineResult<()> {
        self.check("deleteSavedAccount")?;
        self.persistence_enabled()?;
        self.log_db(format!("deleteSavedAccount:{uuid}"));
        let mut g = self.g();
        let before = g.saved.len();
        g.saved.retain(|s| s.uuid != Some(uuid));
        if g.saved.len() == before {
            return Err(EngineError::from_status(3, "no such account"));
        }
        Ok(())
    }
    fn history(&self, offset: usize, limit: usize) -> EngineResult<Vec<HistoryEntry>> {
        self.check("history")?;
        self.persistence_enabled()?;
        self.log_db(format!("history:{offset}:{limit}"));
        Ok(self.g().history_rows.iter().skip(offset).take(limit).cloned().collect())
    }
    fn history_count(&self) -> EngineResult<usize> {
        self.check("historyCount")?;
        self.persistence_enabled()?;
        Ok(self.g().history_rows.len())
    }
    fn delete_history_entry(&self, id: i64) -> EngineResult<()> {
        self.check("deleteHistoryEntry")?;
        self.persistence_enabled()?;
        self.log_db(format!("deleteHistoryEntry:{id}"));
        let mut g = self.g();
        let before = g.history_rows.len();
        g.history_rows.retain(|r| r.id != id);
        if g.history_rows.len() == before {
            return Err(EngineError::from_status(3, "no such history entry"));
        }
        Ok(())
    }
    fn clear_history(&self) -> EngineResult<()> {
        self.check("clearHistory")?;
        self.persistence_enabled()?;
        self.log_db("clearHistory".to_string());
        self.g().history_rows.clear();
        Ok(())
    }
    fn persistence_status(&self) -> PersistenceStatus {
        self.g().persistence.clone().unwrap_or(PersistenceStatus::Enabled { path: "/fake/dringg.sqlite".to_string() })
    }
    fn tls_status(&self) -> TlsStatus {
        self.g().tls.clone().unwrap_or(TlsStatus::Available)
    }
    fn audio_devices(&self) -> EngineResult<Vec<AudioDevice>> {
        self.check("audioDevices")?;
        Ok(self.g().devices.clone())
    }
    fn selected_audio_devices(&self) -> EngineResult<(AudioDeviceSelection, AudioDeviceSelection)> {
        self.check("selectedAudioDevices")?;
        Ok(self.g().selected.unwrap_or((AudioDeviceSelection::SystemDefault, AudioDeviceSelection::SystemDefault)))
    }
    fn set_audio_devices(&self, capture: AudioDeviceSelection, playback: AudioDeviceSelection) -> EngineResult<()> {
        self.check("setAudioDevices")?;
        let fmt = |s: AudioDeviceSelection| match s {
            AudioDeviceSelection::SystemDefault => "default".to_string(),
            AudioDeviceSelection::Device(i) => i.to_string(),
        };
        self.log_db(format!("setAudioDevices:{}:{}", fmt(capture), fmt(playback)));
        self.g().selected = Some((capture, playback));
        Ok(())
    }
    fn refresh_audio_devices(&self) -> EngineResult<()> {
        self.check("refreshAudioDevices")?;
        self.log_db("refreshAudioDevices".to_string());
        let mut g = self.g();
        if let Some(new_list) = g.devices_after_refresh.take() {
            let old_list = std::mem::replace(&mut g.devices, new_list);
            let remap = |sel: AudioDeviceSelection| match sel {
                AudioDeviceSelection::SystemDefault => AudioDeviceSelection::SystemDefault,
                AudioDeviceSelection::Device(i) => old_list
                    .iter()
                    .find(|d| d.id == i)
                    .and_then(|o| g.devices.iter().find(|n| n.name == o.name && n.driver == o.driver))
                    .map(|n| AudioDeviceSelection::Device(n.id))
                    .unwrap_or(AudioDeviceSelection::SystemDefault),
            };
            if let Some((c, p)) = g.selected {
                let sel = (remap(c), remap(p));
                g.selected = Some(sel);
            }
        }
        Ok(())
    }
    fn shutdown(&self) {
        self.g().shutdown_calls += 1;
    }
}
