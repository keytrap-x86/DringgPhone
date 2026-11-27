//! Native-only renewal cache. Slow Keychain/configuration work never owns the renewal path.
use super::*;
use std::collections::HashMap;

#[derive(Clone)]
pub(super) struct Identity {
    pub bearer: String,
    pub name: String,
    pub installation_id: String,
}

#[cfg(test)]
mod tests {
    use super::*;
    use dringg_app_core::state::{AccountProfile, AccountState};
    fn fixture() -> (AppState, Cache) {
        let mut state = AppState::new();
        state.engine = EngineStatus::Running;
        let profile = AccountProfile::with_engine(
            StoredAccount::new(Uuid(1), "a", "example.com"),
            AccountId(1),
        );
        state.profiles.push(profile.clone());
        let mut native = AccountState::new(AccountId(1));
        native.registration = RegistrationState::Registered;
        state.accounts.insert(AccountId(1), native);
        let mut cache = Cache {
            identity: Some(Identity {
                bearer: "test-only-token".into(),
                name: "Test device".into(),
                installation_id: format!("ins_{}", "1".repeat(32)),
            }),
            links: vec![Link {
                id: format!("acc_{}", "2".repeat(32)),
                client_account_id: Uuid(1).to_string(),
                label: "Line".into(),
                mode: "direct".into(),
            }],
            ..Cache::default()
        };
        cache.accounts.insert(Uuid(1), (profile, None));
        (state, cache)
    }
    #[test]
    fn a_registered_direct_alias_cannot_vouch_for_an_unregistered_gateway_alias() {
        let (mut state, mut cache) = fixture();
        let second = AccountProfile::with_engine(
            StoredAccount::new(Uuid(2), "a", "example.com"),
            AccountId(2),
        );
        state.profiles.push(second.clone());
        state
            .accounts
            .insert(AccountId(2), AccountState::new(AccountId(2)));
        cache
            .accounts
            .insert(Uuid(2), (second, Some(cache.links[0].id.clone())));
        let mut alias = cache.links[0].clone();
        alias.client_account_id = Uuid(2).to_string();
        alias.mode = "gateway".into();
        cache.links.push(alias);
        assert_eq!(cache.inputs(&state).0.len(), 1);
        assert!(cache.inputs(&state).2.is_empty());
        state.accounts.get_mut(&AccountId(2)).unwrap().registration = RegistrationState::Registered;
        assert_eq!(cache.inputs(&state).2, cache.inputs(&state).0);
    }
    #[test]
    fn applied_gateway_identity_cannot_vouch_for_a_reassociated_group_or_direct_mode() {
        let (state, mut cache) = fixture();
        let remote = cache.links[0].id.clone();
        cache.accounts.get_mut(&Uuid(1)).unwrap().1 = Some(remote);
        cache.links[0].mode = "gateway".into();
        assert_eq!(cache.inputs(&state).2.len(), 1);
        cache.links[0].mode = "direct".into();
        assert!(cache.inputs(&state).0.is_empty());
        assert_eq!(
            cache.accepted_links(&state).len(),
            1,
            "same-account authority remains useful during mode transition"
        );
        cache.links[0].id = format!("acc_{}", "6".repeat(32));
        assert!(cache.accepted_links(&state).is_empty());
        assert!(cache.inputs(&state).0.is_empty());
    }
    #[test]
    fn maintenance_projection_cannot_bind_a_stale_claim_to_an_edited_profile() {
        let (mut state, mut cache) = fixture();
        state.profiles.push(AccountProfile::with_engine(
            StoredAccount::new(Uuid(2), "edited", "different.example"),
            AccountId(2),
        ));
        let foreign = format!("acc_{}", "3".repeat(32));
        cache.links.push(Link {
            id: foreign.clone(),
            client_account_id: Uuid(2).to_string(),
            label: "Stale claim".into(),
            mode: "gateway".into(),
        });
        let own = cache.identity.as_ref().unwrap().installation_id.clone();
        let peer_a = format!("ins_{}", "4".repeat(32));
        let peer_b = format!("ins_{}", "5".repeat(32));
        let observation = Observation {
            revision: 2,
            lease_seconds: 3,
            accounts: vec![
                Account {
                    account_id: cache.links[0].id.clone(),
                    label: "Line".into(),
                    master: Some(Master {
                        installation_id: peer_a.clone(),
                        name: "A peer".into(),
                        kind: "desktop".into(),
                    }),
                },
                Account {
                    account_id: foreign,
                    label: "Stale claim".into(),
                    master: Some(Master {
                        installation_id: peer_b.clone(),
                        name: "B peer".into(),
                        kind: "desktop".into(),
                    }),
                },
            ],
            devices: [own, peer_a, peer_b]
                .into_iter()
                .map(|id| Device {
                    installation_id: id,
                    name: "Peer".into(),
                    kind: "desktop".into(),
                    online: true,
                })
                .collect(),
        };
        let (observation, links) = cache.project(observation, &state).unwrap();
        assert_eq!(observation.accounts.len(), 1);
        assert_eq!(observation.devices.len(), 2);
        assert_eq!(links.len(), 1);
        let view = View {
            connected: true,
            observation: Some(observation),
            links,
            ..View::default()
        };
        assert!(view.other_master(Uuid(1)));
        assert!(!view.other_master(Uuid(2)));
    }
    #[test]
    fn password_edit_with_reused_native_slot_invalidates_the_accepted_proof() {
        use dringg_app_core::intents::testkit::Rig;
        let rig = Rig::new();
        let settings = StoredAccount::new(Uuid(1), "a", "example.com");
        assert!(rig
            .store
            .save_account(&settings, Some("old password"))
            .is_none());
        let old = rig.store.state();
        let profile = old.profiles[0].clone();
        let id = profile.engine_id.unwrap();
        let client = crate::tests::isolated_client(View::default());
        client.heartbeat.lock().unwrap().accounts.insert(
            profile.id(),
            (profile.clone(), Some(format!("acc_{}", "2".repeat(32)))),
        );
        let observed = client.clone();
        rig.store.subscribe(Arc::new(move |old, new| {
            observed.native_changed(old, new, &|_| {})
        }));
        rig.engine.reuse_next_account_id(id);
        assert!(rig
            .store
            .save_account(&old.profiles[0].settings, Some("new password"))
            .is_none());
        let new = rig.store.state();
        assert_eq!(
            new.profiles[0], profile,
            "same settings and reused native slot reproduce the race"
        );
        assert!(new.presence_revision > old.presence_revision);
        assert!(!client
            .heartbeat
            .lock()
            .unwrap()
            .accounts
            .contains_key(&profile.id()));
    }
    #[test]
    fn unchanged_ready_account_renews_during_maintenance_longer_than_the_lease() {
        let (state, cache) = fixture();
        let client = crate::tests::isolated_client(View::default());
        *client.heartbeat.lock().unwrap() = cache;
        let sends = Arc::new(Mutex::new(Vec::<Instant>::new()));
        let times = sends.clone();
        let renewal = client.clone();
        let thread = std::thread::spawn(move || {
            renewal.renew_loop(
                || state.clone(),
                Arc::new(|_| {}),
                |_, ready, enabled, gateway| {
                    assert_eq!(ready.len(), 1);
                    assert_eq!(ready, enabled);
                    assert!(gateway.is_empty());
                    times.lock().unwrap().push(Instant::now());
                    std::thread::sleep(Duration::from_millis(35));
                    Ok(Observation {
                        revision: 1,
                        lease_seconds: 3,
                        accounts: vec![],
                        devices: vec![],
                    })
                },
            )
        });
        std::thread::sleep(Duration::from_millis(4050));
        assert!(client.view().connected);
        assert!(client.view().valid_for_ms < 3000);
        client.stop();
        thread.join().unwrap();
        let sends = sends.lock().unwrap();
        assert!(sends.len() >= 4);
        assert!(sends
            .windows(2)
            .all(|p| p[1].duration_since(p[0]) < Duration::from_millis(1600)));
    }
}

#[derive(Clone, Default)]
pub(super) struct Cache {
    pub identity: Option<Identity>,
    pub links: Vec<Link>,
    pub accounts: HashMap<Uuid, (dringg_app_core::state::AccountProfile, Option<String>)>,
}

impl Cache {
    pub fn accepted_links(&self, state: &AppState) -> Vec<Link> {
        self.links
            .iter()
            .filter(|link| {
                Uuid::parse(&link.client_account_id)
                    .and_then(|id| self.accounts.get(&id))
                    .is_some_and(|(profile, gateway)| {
                        state.profiles.iter().any(|p| p == profile)
                            && gateway.as_ref().is_none_or(|remote| remote == &link.id)
                    })
            })
            .cloned()
            .collect()
    }
    pub fn inputs(&self, state: &AppState) -> (Vec<String>, Vec<String>, Vec<String>) {
        let accepted: Vec<Link> = self
            .accepted_links(state)
            .into_iter()
            .filter(|link| {
                Uuid::parse(&link.client_account_id)
                    .and_then(|id| self.accounts.get(&id))
                    .is_none_or(|(_, gateway)| gateway.is_none() || link.mode == "gateway")
            })
            .collect();
        let (ready, enabled) = advertised(&accepted, state);
        let gateway = ready
            .iter()
            .filter(|remote| {
                accepted.iter().any(|link| {
                    &link.id == *remote
                        && Uuid::parse(&link.client_account_id)
                            .and_then(|id| self.accounts.get(&id))
                            .is_some_and(|(_, gateway)| gateway.as_ref() == Some(&link.id))
                        && advertised(std::slice::from_ref(link), state)
                            .0
                            .contains(remote)
                })
            })
            .cloned()
            .collect();
        (ready, enabled, gateway)
    }
    fn project(
        &self,
        mut observation: Observation,
        state: &AppState,
    ) -> Result<(Observation, Vec<Link>), String> {
        validate_observation_shape(&observation)?;
        let links = self.accepted_links(state);
        observation
            .accounts
            .retain(|a| links.iter().any(|l| l.id == a.account_id));
        let own = self.identity.as_ref().map(|i| &i.installation_id);
        observation.devices.retain(|d| {
            Some(&d.installation_id) == own
                || observation.accounts.iter().any(|a| {
                    a.master
                        .as_ref()
                        .is_some_and(|m| m.installation_id == d.installation_id)
                })
        });
        validate_observation(&observation, &links)?;
        Ok((observation, links))
    }
    pub fn invalidate_changed(&mut self, old: &AppState, new: &AppState) {
        for profile in &old.profiles {
            let native_changed = profile.engine_id.is_some_and(|id| {
                old.accounts.get(&id).map(|a| &a.config) != new.accounts.get(&id).map(|a| &a.config)
            });
            if native_changed || !new.profiles.iter().any(|p| p == profile) {
                self.accounts.remove(&profile.id());
            }
        }
    }
}

impl Client {
    pub(super) fn renew_during_maintenance(
        &self,
        store: Arc<Store>,
        publish: Arc<dyn Fn(View) + Send + Sync>,
    ) {
        let Ok(http) = Http::new() else {
            return;
        };
        self.renew_loop(|| store.state(), publish, |identity, ready, enabled, gateway| {
            http.post_bearer("/v1/realtime/sync", Some(&identity.bearer), Some(gateway), json!({
                "kind":"desktop","name":identity.name,"ready_accounts":ready,"enabled_accounts":enabled,"wait_seconds":0
            })).and_then(|value| serde_json::from_value::<Observation>(value).map_err(|_| FAILURE.into()))
        });
    }
    fn renew_loop(
        &self,
        native: impl Fn() -> AppState,
        publish: Arc<dyn Fn(View) + Send + Sync>,
        send: impl Fn(&Identity, &[String], &[String], &[String]) -> Result<Observation, String>,
    ) {
        while !self.stopping.load(Ordering::SeqCst) {
            std::thread::sleep(Duration::from_millis(50));
            if !self.maintenance_active.load(Ordering::SeqCst)
                && !self.renew_urgent.load(Ordering::SeqCst)
            {
                continue;
            }
            if !self.renew_urgent.load(Ordering::SeqCst)
                && self
                    .last_sync
                    .lock()
                    .unwrap_or_else(|e| e.into_inner())
                    .elapsed()
                    < Duration::from_millis(1200)
            {
                continue;
            }
            let Ok(_transport) = self.transport.try_lock() else {
                continue;
            };
            if self.stopping.load(Ordering::SeqCst) {
                break;
            }
            let epoch = self.epoch.load(Ordering::SeqCst);
            let cache = self
                .heartbeat
                .lock()
                .unwrap_or_else(|e| e.into_inner())
                .clone();
            let Some(identity) = &cache.identity else {
                continue;
            };
            let state = native();
            let (ready, enabled, gateway) = cache.inputs(&state);
            if self.epoch.load(Ordering::SeqCst) != epoch
                || native().presence_revision != state.presence_revision
            {
                continue;
            }
            let started = Instant::now();
            *self.last_sync.lock().unwrap_or_else(|e| e.into_inner()) = started;
            self.renew_urgent.store(false, Ordering::SeqCst);
            let result =
                send(identity, &ready, &enabled, &gateway).and_then(|o| cache.project(o, &state));
            if self.epoch.load(Ordering::SeqCst) != epoch
                || native().presence_revision != state.presence_revision
            {
                continue;
            }
            let mut view = View {
                enrolled: true,
                installation_id: Some(identity.installation_id.clone()),
                ..View::default()
            };
            match result {
                Ok((o, links)) => {
                    view.connected = true;
                    view.observation = Some(o);
                    view.links = links;
                }
                Err(error) => {
                    view.error = Some(error);
                }
            }
            self.publish_current_at(
                publish.as_ref(),
                view,
                epoch,
                state.presence_revision,
                started,
            );
        }
    }
}
