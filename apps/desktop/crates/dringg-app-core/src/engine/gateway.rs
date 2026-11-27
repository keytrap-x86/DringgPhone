//! Native-only hosted SIP routing; saved provider settings and credentials remain unchanged.
use super::EngineClient;
use crate::domain::*;
use std::{collections::{HashMap, HashSet}, sync::{Arc, Mutex}};
pub type RouteValidator = Arc<dyn Fn(&AccountConfiguration,Option<&str>,&str)->bool+Send+Sync>;

#[derive(Clone, PartialEq, Eq)]
pub struct GatewayRoute {
    pub username: String,
    pub domain: String,
    pub password: String,
    pub proof: Option<String>,
}

pub struct GatewayEngine {
    inner: Arc<dyn EngineClient>,
    // A reserved route with no readable secret must never fall back to the provider.
    pub routes: Mutex<HashMap<Uuid, Option<GatewayRoute>>>,
    hosted: Mutex<HashSet<AccountId>>,
    validator: Mutex<Option<RouteValidator>>,
}
impl GatewayEngine {
    pub fn new(inner: Arc<dyn EngineClient>, routes: HashMap<Uuid, Option<GatewayRoute>>) -> Self {
        Self { inner, routes: Mutex::new(routes), hosted: Mutex::new(HashSet::new()),validator:Mutex::new(None) }
    }
    pub fn set_route_validator(&self, validator:RouteValidator) { *self.validator.lock().unwrap_or_else(|e|e.into_inner())=Some(validator); }
}

impl EngineClient for GatewayEngine {
    fn set_availability(&self, availability: Availability) -> EngineResult<()> { self.inner.set_availability(availability) }
    fn add_account(&self, c: &AccountConfiguration, p: Option<&str>) -> EngineResult<AccountId> {
        let routes = self.routes.lock().unwrap_or_else(|e| e.into_inner());
        match c.uuid.and_then(|id| routes.get(&id)) {
            None => self.inner.add_account(c, p),
            Some(None) => Err(EngineError::new(ErrorKind::InvalidState, "Hosted credentials unavailable; direct registration is blocked")),
            Some(Some(route)) => {
                if route.proof.as_deref().is_some_and(|proof|self.validator.lock().unwrap_or_else(|e|e.into_inner()).as_ref().is_some_and(|validate|!validate(c,p,proof))) { return self.inner.add_account(c,p); }
                let mut routed = c.clone();
                routed.username = route.username.clone();
                routed.domain = route.domain.clone();
                routed.auth_username = Some(route.username.clone());
                routed.outbound_proxy = Some(route.domain.clone());
                routed.transport = Transport::Tls;
                routed.srtp = SrtpMode::Mandatory;
                routed.srtp_allow_insecure_signaling = false;
                let id = self.inner.add_account(&routed, Some(&route.password))?;
                self.hosted.lock().unwrap_or_else(|e| e.into_inner()).insert(id);
                Ok(id)
            }
        }
    }
    fn remove_account(&self, id: AccountId) -> EngineResult<()> {
        self.inner.remove_account(id)?;
        self.hosted.lock().unwrap_or_else(|e| e.into_inner()).remove(&id);
        Ok(())
    }
    fn set_registered(&self, id: AccountId, r: bool) -> EngineResult<()> { self.inner.set_registered(id, r) }
    fn remove_account_if_idle(&self, id: AccountId) -> EngineResult<()> {
        self.inner.remove_account_if_idle(id)?;
        self.hosted.lock().unwrap_or_else(|e|e.into_inner()).remove(&id);
        Ok(())
    }
    fn make_call(&self, a: AccountId, d: &str) -> EngineResult<CallId> { self.inner.make_call(a, d) }
    fn subscribe_presence(&self, a: AccountId, d: &str) -> EngineResult<PresenceId> {
        if self.hosted.lock().unwrap_or_else(|e| e.into_inner()).contains(&a) {
            return Err(EngineError::new(ErrorKind::InvalidState, "Provider presence is unavailable through hosted calling"));
        }
        self.inner.subscribe_presence(a, d)
    }
    fn unsubscribe_presence(&self, id: PresenceId) -> EngineResult<()> { self.inner.unsubscribe_presence(id) }
    fn answer(&self, c: CallId) -> EngineResult<()> { self.inner.answer(c) }
    fn hang_up(&self, c: CallId) -> EngineResult<()> { self.inner.hang_up(c) }
    fn decline_incoming(&self, c: CallId) -> EngineResult<()> { self.inner.decline_incoming(c) }
    fn set_hold(&self, c: CallId, h: bool) -> EngineResult<()> { self.inner.set_hold(c, h) }
    fn set_mute(&self, c: CallId, m: bool) -> EngineResult<()> { self.inner.set_mute(c, m) }
    fn send_dtmf(&self, c: CallId, d: &str) -> EngineResult<()> { self.inner.send_dtmf(c, d) }
    fn transfer(&self, c: CallId, d: &str) -> EngineResult<()> { self.inner.transfer(c, d) }
    fn transfer_attended(&self, c: CallId, d: CallId) -> EngineResult<()> { self.inner.transfer_attended(c, d) }
    fn handle_network_change(&self) -> EngineResult<()> { self.inner.handle_network_change() }
    fn statistics(&self, c: CallId) -> EngineResult<CallStatistics> { self.inner.statistics(c) }
    fn save_account(&self, a: &SavedAccount) -> EngineResult<Uuid> { self.inner.save_account(a) }
    fn saved_accounts(&self) -> EngineResult<Vec<SavedAccount>> { self.inner.saved_accounts() }
    fn delete_saved_account(&self, u: Uuid) -> EngineResult<()> { self.inner.delete_saved_account(u) }
    fn history(&self, o: usize, l: usize) -> EngineResult<Vec<HistoryEntry>> { self.inner.history(o, l) }
    fn history_count(&self) -> EngineResult<usize> { self.inner.history_count() }
    fn delete_history_entry(&self, id: i64) -> EngineResult<()> { self.inner.delete_history_entry(id) }
    fn clear_history(&self) -> EngineResult<()> { self.inner.clear_history() }
    fn persistence_status(&self) -> PersistenceStatus { self.inner.persistence_status() }
    fn tls_status(&self) -> TlsStatus { self.inner.tls_status() }
    fn audio_devices(&self) -> EngineResult<Vec<AudioDevice>> { self.inner.audio_devices() }
    fn selected_audio_devices(&self) -> EngineResult<(AudioDeviceSelection, AudioDeviceSelection)> { self.inner.selected_audio_devices() }
    fn set_audio_devices(&self, c: AudioDeviceSelection, p: AudioDeviceSelection) -> EngineResult<()> { self.inner.set_audio_devices(c, p) }
    fn refresh_audio_devices(&self) -> EngineResult<()> { self.inner.refresh_audio_devices() }
    fn shutdown(&self) { self.inner.shutdown() }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::engine::FakeEngine;
    #[test]
    fn reserved_hosted_route_never_registers_directly_without_secret() {
        let fake = Arc::new(FakeEngine::new());
        let engine = GatewayEngine::new(fake.clone(), HashMap::from([(Uuid(1), None)]));
        let mut config = AccountConfiguration::new("provider-user", "provider.example");
        config.uuid = Some(Uuid(1));
        assert!(engine.add_account(&config, Some("provider-secret")).is_err());
        assert!(fake.calls().is_empty());
        config.uuid = Some(Uuid(2));
        assert!(engine.add_account(&config, Some("provider-secret")).is_ok());
    }
    #[test]
    fn hosted_route_keeps_provider_configuration_and_blocks_provider_presence() {
        let fake = Arc::new(FakeEngine::new());
        let route = GatewayRoute { username: "device".into(), domain: "phone.dringg.com:5061".into(), proof: None, password: "gateway-secret".into() };
        let engine = GatewayEngine::new(fake.clone(), HashMap::from([(Uuid(1), Some(route))]));
        let mut config = AccountConfiguration::new("provider-user", "provider.example");
        config.uuid = Some(Uuid(1));
        let id = engine.add_account(&config, Some("provider-secret")).unwrap();
        assert_eq!(config.username, "provider-user");
        let routed = fake.added_configs().pop().unwrap();
        assert_eq!(routed.transport, Transport::Tls);
        assert_eq!(routed.srtp, SrtpMode::Mandatory);
        assert_eq!(routed.outbound_proxy.as_deref(), Some("phone.dringg.com:5061"));
        assert_eq!(routed.auth_username.as_deref(), Some("device"));
        assert_eq!(fake.passwords(), vec![Some("gateway-secret".into())]);
        engine.make_call(id, "sip:100@provider.example").unwrap();
        assert!(fake.calls().iter().any(|s| s.contains("device@phone.dringg.com:5061")));
        assert!(engine.subscribe_presence(id, "100").is_err());
        engine.remove_account(id).unwrap();
        assert!(engine.subscribe_presence(id, "100").is_ok());
    }
}
