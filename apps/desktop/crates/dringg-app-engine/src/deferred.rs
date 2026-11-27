//! An `EngineClient` whose real engine arrives later. The GUI opens its window first (theme applied, "Engine starting…")
//! and creates the core engine on a worker; until then every operation fails like `NoEngine` ("not running").

use dringg_app_core::domain::*;
use dringg_app_core::engine::{EngineClient, NoEngine};
use std::sync::{Arc, OnceLock};

#[derive(Default)]
pub struct DeferredEngine {
    inner: OnceLock<Arc<dyn EngineClient>>,
}

impl DeferredEngine {
    pub fn new() -> Self {
        Self::default()
    }
    /// Installs the real engine (once; a second call is ignored and returns false).
    pub fn set(&self, engine: Arc<dyn EngineClient>) -> bool {
        self.inner.set(engine).is_ok()
    }
    pub fn is_set(&self) -> bool {
        self.inner.get().is_some()
    }
    fn e(&self) -> &dyn EngineClient {
        match self.inner.get() {
            Some(e) => e.as_ref(),
            None => &NoEngine,
        }
    }
}

impl EngineClient for DeferredEngine {
    fn set_availability(&self, availability: Availability) -> EngineResult<()> { self.e().set_availability(availability) }
    fn add_account(&self, c: &AccountConfiguration, p: Option<&str>) -> EngineResult<AccountId> { self.e().add_account(c, p) }
    fn remove_account(&self, id: AccountId) -> EngineResult<()> { self.e().remove_account(id) }
    fn remove_account_if_idle(&self, id: AccountId) -> EngineResult<()> { self.e().remove_account_if_idle(id) }
    fn set_registered(&self, id: AccountId, r: bool) -> EngineResult<()> { self.e().set_registered(id, r) }
    fn make_call(&self, a: AccountId, d: &str) -> EngineResult<CallId> { self.e().make_call(a, d) }
    fn subscribe_presence(&self, a: AccountId, d: &str) -> EngineResult<PresenceId> { self.e().subscribe_presence(a, d) }
    fn unsubscribe_presence(&self, id: PresenceId) -> EngineResult<()> { self.e().unsubscribe_presence(id) }
    fn answer(&self, c: CallId) -> EngineResult<()> { self.e().answer(c) }
    fn hang_up(&self, c: CallId) -> EngineResult<()> { self.e().hang_up(c) }
    fn decline_incoming(&self, c: CallId) -> EngineResult<()> { self.e().decline_incoming(c) }
    fn set_hold(&self, c: CallId, h: bool) -> EngineResult<()> { self.e().set_hold(c, h) }
    fn set_mute(&self, c: CallId, m: bool) -> EngineResult<()> { self.e().set_mute(c, m) }
    fn send_dtmf(&self, c: CallId, d: &str) -> EngineResult<()> { self.e().send_dtmf(c, d) }
    fn transfer(&self, c: CallId, d: &str) -> EngineResult<()> { self.e().transfer(c, d) }
    fn transfer_attended(&self, c: CallId, d: CallId) -> EngineResult<()> { self.e().transfer_attended(c, d) }
    fn handle_network_change(&self) -> EngineResult<()> { self.e().handle_network_change() }
    fn statistics(&self, c: CallId) -> EngineResult<CallStatistics> { self.e().statistics(c) }
    fn save_account(&self, a: &SavedAccount) -> EngineResult<Uuid> { self.e().save_account(a) }
    fn saved_accounts(&self) -> EngineResult<Vec<SavedAccount>> { self.e().saved_accounts() }
    fn delete_saved_account(&self, u: Uuid) -> EngineResult<()> { self.e().delete_saved_account(u) }
    fn history(&self, o: usize, l: usize) -> EngineResult<Vec<HistoryEntry>> { self.e().history(o, l) }
    fn history_count(&self) -> EngineResult<usize> { self.e().history_count() }
    fn delete_history_entry(&self, id: i64) -> EngineResult<()> { self.e().delete_history_entry(id) }
    fn clear_history(&self) -> EngineResult<()> { self.e().clear_history() }
    fn persistence_status(&self) -> PersistenceStatus { self.e().persistence_status() }
    fn tls_status(&self) -> TlsStatus { self.e().tls_status() }
    fn audio_devices(&self) -> EngineResult<Vec<AudioDevice>> { self.e().audio_devices() }
    fn selected_audio_devices(&self) -> EngineResult<(AudioDeviceSelection, AudioDeviceSelection)> { self.e().selected_audio_devices() }
    fn set_audio_devices(&self, c: AudioDeviceSelection, p: AudioDeviceSelection) -> EngineResult<()> { self.e().set_audio_devices(c, p) }
    fn refresh_audio_devices(&self) -> EngineResult<()> { self.e().refresh_audio_devices() }
    fn shutdown(&self) { self.e().shutdown() }
}

#[cfg(test)]
mod tests {
    use super::*;
    use dringg_app_core::engine::FakeEngine;

    #[test]
    fn behaves_like_no_engine_until_set_then_forwards() {
        let d = DeferredEngine::new();
        assert_eq!(d.make_call(AccountId(1), "600").unwrap_err().kind, ErrorKind::InvalidState);
        assert_eq!(d.tls_status(), TlsStatus::Unknown);
        let fake = Arc::new(FakeEngine::new());
        assert!(d.set(fake.clone()));
        assert!(!d.set(Arc::new(NoEngine)), "set once");
        assert_eq!(d.make_call(AccountId(1), "600"), Ok(CallId(10)));
        assert_eq!(fake.calls(), vec!["makeCall:1:600".to_string()]);
        assert_eq!(d.tls_status(), TlsStatus::Available);
    }
}
