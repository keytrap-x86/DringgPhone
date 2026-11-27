use crate::{account_proof, opaque};
use dringg_app_core::{
    domain::*,
    engine::gateway::{GatewayEngine, GatewayRoute},
    intents::Store,
    platform::SecretStore,
};
use serde::{Deserialize, Serialize};
use std::{collections::HashMap, sync::Arc};

pub type Apply = Arc<dyn Fn(Plan) -> Result<(), String> + Send + Sync>;
#[derive(Clone)]
pub struct Claim {
    pub local_id: String,
    pub proof: String,
}
#[derive(Clone)]
pub struct Plan {
    pub routes: Vec<Route>,
    pub claims: Vec<Claim>,
}
pub fn install_validator(gateway: &GatewayEngine) {
    gateway.set_route_validator(Arc::new(|config, password, proof| {
        let mut settings = StoredAccount::new(
            config.uuid.unwrap_or(Uuid(0)),
            config.username.clone(),
            config.domain.clone(),
        );
        settings.auth_username = config.auth_username.clone();
        password.is_some_and(|p| account_proof(&settings, p).is_ok_and(|actual| actual == proof))
    }));
}
#[derive(Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct Route {
    pub local_id: String,
    pub remote_id: String,
    pub proof: String,
    pub username: String,
    pub password: String,
}
#[derive(Clone, Deserialize)]
pub(crate) struct Account {
    pub id: String,
    pub gateway: Gateway,
}
#[derive(Clone, Deserialize)]
pub(crate) struct Gateway {
    pub host: String,
    pub port: u16,
    pub transport: String,
    pub srtp: String,
    pub username: String,
    pub password: String,
}
impl Account {
    pub(crate) fn route(self, id: &str, local_id: &str, proof: &str) -> Result<Route, String> {
        if self.id != id
            || !opaque(&self.id, "acc_")
            || self.gateway.host != "phone.dringg.com"
            || self.gateway.port != 5061
            || self.gateway.transport != "tls"
            || self.gateway.srtp != "mandatory"
            || !opaque(&self.gateway.username, "dgp_")
            || self.gateway.password.len() != 43
            || !self
                .gateway
                .password
                .bytes()
                .all(|c| c.is_ascii_alphanumeric() || c == b'-' || c == b'_')
        {
            return Err("Invalid hosted route response".into());
        }
        Ok(Route {
            local_id: local_id.into(),
            remote_id: self.id,
            proof: proof.into(),
            username: self.gateway.username,
            password: self.gateway.password,
        })
    }
}
pub fn reservations(raw: Option<String>) -> HashMap<Uuid, Option<GatewayRoute>> {
    raw.and_then(|s| serde_json::from_str::<Vec<String>>(&s).ok())
        .unwrap_or_default()
        .iter()
        .filter_map(|s| Uuid::parse(s).map(|id| (id, None)))
        .collect()
}
/// Call only on the same serial queue that handles account edits and call intents.
pub fn apply(
    store: &Store,
    secrets: &dyn SecretStore,
    gateway: &GatewayEngine,
    reserve: impl FnOnce(&[String]) -> Result<(), String>,
    plan: Plan,
) -> Result<(), String> {
    let routes = plan.routes;
    let state = store.state();
    for claim in &plan.claims {
        let id = Uuid::parse(&claim.local_id).ok_or("Invalid account claim")?;
        let profile = state
            .profiles
            .iter()
            .find(|p| p.id() == id)
            .ok_or("SIP account changed during connection")?;
        let mut password = secrets
            .password(id)
            .map_err(|_| "Saved SIP password unavailable")?
            .ok_or("Saved SIP password unavailable")?;
        let proof = account_proof(&profile.settings, &password);
        use zeroize::Zeroize;
        password.zeroize();
        if proof? != claim.proof {
            return Err("SIP account changed during connection".into());
        }
    }
    if !routes.is_empty() && !matches!(store.meta().tls, TlsStatus::Available) {
        return Err("Verified SIP TLS is required for hosted calling".into());
    }
    let previous = gateway
        .routes
        .lock()
        .unwrap_or_else(|e| e.into_inner())
        .clone();
    let mut desired = previous
        .iter()
        .filter(|(id, v)| v.is_none() && !plan.claims.iter().any(|c| c.local_id == id.to_string()))
        .map(|(k, _)| (*k, None))
        .collect::<HashMap<_, _>>();
    for route in routes {
        let id = Uuid::parse(&route.local_id).ok_or("Invalid hosted profile")?;
        let profile = state
            .profiles
            .iter()
            .find(|p| p.id() == id)
            .ok_or("SIP account changed during hosted connection")?;
        let mut password = secrets
            .password(id)
            .map_err(|_| "Saved SIP password unavailable")?
            .ok_or("Saved SIP password unavailable")?;
        let proof = account_proof(&profile.settings, &password);
        use zeroize::Zeroize;
        password.zeroize();
        if proof? != route.proof {
            return Err("SIP account changed during hosted connection".into());
        }
        desired.insert(
            id,
            Some(GatewayRoute {
                username: route.username,
                domain: "phone.dringg.com:5061".into(),
                password: route.password,
                proof: Some(route.proof),
            }),
        );
    }
    let changed = state
        .profiles
        .iter()
        .filter(|p| {
            previous.get(&p.id()) != desired.get(&p.id())
                || p.engine_id.is_none() && desired.get(&p.id()).is_some_and(Option::is_some)
        })
        .map(|p| p.id())
        .collect::<Vec<_>>();
    if changed.is_empty() && previous == desired {
        return Ok(());
    }
    if !state.live_calls().is_empty() {
        return Err("Waiting for current calls before updating hosted routing".into());
    }
    let ids = desired.keys().map(ToString::to_string).collect::<Vec<_>>();
    reserve(&ids)?;
    *gateway.routes.lock().unwrap_or_else(|e| e.into_inner()) = desired.clone();
    for id in changed {
        if let Err(error) = store.refresh_account_route_if_idle(id) {
            *gateway.routes.lock().unwrap_or_else(|e| e.into_inner()) = previous;
            return Err(error.title);
        }
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use dringg_app_core::{
        engine::FakeEngine,
        intents::StoreConfig,
        platform::{AppIdentity, InMemoryPreferences, InMemorySecretStore, SystemClock},
    };
    fn rig() -> (
        Store,
        Arc<FakeEngine>,
        Arc<InMemorySecretStore>,
        Arc<GatewayEngine>,
        Route,
    ) {
        let native = Arc::new(FakeEngine::new());
        native.set_tls(TlsStatus::Available);
        let secrets = Arc::new(InMemorySecretStore::new());
        let gateway = Arc::new(GatewayEngine::new(native.clone(), HashMap::new()));
        install_validator(&gateway);
        let store = Store::new(StoreConfig {
            engine: gateway.clone(),
            clock: Arc::new(SystemClock),
            secrets: secrets.clone(),
            prefs: Arc::new(InMemoryPreferences::new()),
            identity: AppIdentity::production(),
        });
        store.start();
        let settings = StoredAccount::new(Uuid(1), "Alice", "sip.example.com");
        assert!(store.save_account(&settings, Some("sëcret")).is_none());
        let route = Route {
            local_id: Uuid(1).to_string(),
            remote_id: format!("acc_{}", "a".repeat(32)),
            proof: account_proof(&settings, "sëcret").unwrap(),
            username: format!("dgp_{}", "b".repeat(32)),
            password: "c".repeat(43),
        };
        (store, native, secrets, gateway, route)
    }
    #[test]
    fn edited_provider_credentials_never_use_an_old_gateway_route() {
        let (store, native, secrets, gateway, route) = rig();
        apply(
            &store,
            secrets.as_ref(),
            &gateway,
            |_| Ok(()),
            Plan {
                routes: vec![route],
                claims: vec![],
            },
        )
        .unwrap();
        let mut changed = store.state().profiles[0].settings.clone();
        changed.username = "Other".into();
        assert!(store.save_account(&changed, Some("new password")).is_none());
        assert_eq!(native.added_configs().last().unwrap().username, "Other");
        assert_eq!(
            native.passwords().last().unwrap().as_deref(),
            Some("new password")
        );
        let proof = account_proof(&changed, "new password").unwrap();
        apply(
            &store,
            secrets.as_ref(),
            &gateway,
            |_| Ok(()),
            Plan {
                routes: vec![],
                claims: vec![Claim {
                    local_id: changed.id.to_string(),
                    proof,
                }],
            },
        )
        .unwrap();
        assert!(gateway.routes.lock().unwrap().is_empty());
        assert_eq!(
            secrets.password(changed.id).unwrap().as_deref(),
            Some("new password")
        );
    }
    #[test]
    fn failed_marker_or_native_handoff_never_commits_a_route_and_retry_can_recover() {
        let (store, native, secrets, gateway, route) = rig();
        assert!(apply(
            &store,
            secrets.as_ref(),
            &gateway,
            |_| Err("disk full".into()),
            Plan {
                routes: vec![route.clone()],
                claims: vec![]
            }
        )
        .is_err());
        assert!(gateway.routes.lock().unwrap().is_empty());
        native.fail_op(
            "removeAccountIfIdle",
            Some(EngineError::new(ErrorKind::InvalidState, "busy")),
        );
        assert!(apply(
            &store,
            secrets.as_ref(),
            &gateway,
            |_| Ok(()),
            Plan {
                routes: vec![route.clone()],
                claims: vec![]
            }
        )
        .is_err());
        assert!(gateway.routes.lock().unwrap().is_empty());
        assert!(store.state().profiles[0].engine_id.is_some());
        native.fail_op("removeAccountIfIdle", None);
        native.fail_next(
            "addAccount",
            EngineError::new(ErrorKind::Internal, "try again"),
            1,
        );
        assert!(apply(
            &store,
            secrets.as_ref(),
            &gateway,
            |_| Ok(()),
            Plan {
                routes: vec![route.clone()],
                claims: vec![]
            }
        )
        .is_err());
        assert!(store.state().profiles[0].engine_id.is_none());
        assert!(gateway.routes.lock().unwrap().is_empty());
        apply(
            &store,
            secrets.as_ref(),
            &gateway,
            |_| Ok(()),
            Plan {
                routes: vec![route],
                claims: vec![],
            },
        )
        .unwrap();
        assert!(store.state().profiles[0].engine_id.is_some());
        assert_eq!(
            native.passwords().last().unwrap().as_deref(),
            Some("c".repeat(43).as_str())
        );
        assert_eq!(
            secrets.password(Uuid(1)).unwrap().as_deref(),
            Some("sëcret")
        );
        assert_eq!(store.state().profiles[0].settings.domain, "sip.example.com");
    }
}
