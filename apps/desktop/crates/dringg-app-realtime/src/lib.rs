//! Account-scoped presence over authenticated HTTPS. Secrets never enter a UI snapshot.
use base64::{engine::general_purpose::URL_SAFE_NO_PAD as B64, Engine as _};
use dringg_app_core::{
    domain::*,
    intents::Store,
    platform::{NetworkStatus, SecretStore},
    state::{AppState, EngineStatus},
};
use ring::{
    digest,
    rand::{SecureRandom, SystemRandom},
    signature::{EcdsaKeyPair, KeyPair, ECDSA_P256_SHA256_ASN1_SIGNING},
};
use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use std::{
    io::Read,
    sync::{
        atomic::{AtomicBool, AtomicU64, Ordering},
        mpsc, Arc, Mutex,
    },
    time::{Duration, Instant, SystemTime, UNIX_EPOCH},
};
use zeroize::Zeroize;
mod heartbeat;
pub mod routing;

const ORIGIN: &str = "https://phone.dringg.com";
const SESSION_KEY: Uuid = Uuid(0xd1607cf9_231c_4ed3_91b7_3f9de292ce11);
const FAILURE: &str = "Real time unavailable. Reconnecting automatically.";
const STORAGE: &str = "Real time credentials could not be read or saved securely.";
// Peer revisions wake held polls immediately. A short hold also bounds our own newly-ready
// registration and queued user actions without concurrent, out-of-order readiness writes.
const SYNC_WAIT_SECONDS: u8 = 1;
const AUTHORITY_SECONDS: u64 = 3;
const REALTIME_TIMEOUT: Duration = Duration::from_millis(2200);

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Master {
    pub installation_id: String,
    pub name: String,
    pub kind: String,
}
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Account {
    pub account_id: String,
    pub label: String,
    pub master: Option<Master>,
}
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Device {
    pub installation_id: String,
    pub name: String,
    pub kind: String,
    pub online: bool,
}
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Observation {
    pub revision: u64,
    pub lease_seconds: u64,
    pub accounts: Vec<Account>,
    pub devices: Vec<Device>,
}
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Link {
    pub id: String,
    pub client_account_id: String,
    pub label: String,
    pub mode: String,
}
#[derive(Clone, Default, Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct View {
    pub enrolled: bool,
    pub connected: bool,
    pub installation_id: Option<String>,
    pub observation: Option<Observation>,
    pub error: Option<String>,
    pub links: Vec<Link>,
    pub selection: Option<Selection>,
    pub valid_for_ms: u64,
}
impl PartialEq for View {
    fn eq(&self, other: &Self) -> bool {
        self.enrolled == other.enrolled
            && self.connected == other.connected
            && self.installation_id == other.installation_id
            && self.observation == other.observation
            && self.error == other.error
            && self.links == other.links
            && self.selection == other.selection
    }
}
fn fresh_view(mut view: View, started: Instant) -> View {
    let limit = view
        .observation
        .as_ref()
        .map_or(0, |o| o.lease_seconds.min(AUTHORITY_SECONDS));
    let remaining = Duration::from_secs(limit).saturating_sub(started.elapsed());
    view.valid_for_ms = if view.connected {
        remaining.as_millis() as u64
    } else {
        0
    };
    if view.valid_for_ms == 0 {
        view.connected = false;
        view.observation = None;
    }
    view
}
#[derive(Clone, Debug, PartialEq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Selection {
    pub local_account_id: String,
    pub pending: bool,
    pub error: Option<String>,
    #[serde(skip)]
    pub mode: SelectionMode,
}
#[derive(Clone, Copy, Debug, PartialEq, Deserialize, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum SelectionMode {
    ThisDevice,
    Automatic,
}
enum Request {
    Refresh,
    Select {
        local_id: Uuid,
        mode: SelectionMode,
        epoch: u64,
    },
    Stop,
}
impl View {
    pub fn other_master(&self, local_id: Uuid) -> bool {
        if !self.connected {
            return false;
        }
        let Some(link) = self
            .links
            .iter()
            .find(|l| l.client_account_id == local_id.to_string())
        else {
            return false;
        };
        self.observation
            .as_ref()
            .and_then(|o| o.accounts.iter().find(|a| a.account_id == link.id))
            .and_then(|a| a.master.as_ref())
            .is_some_and(|m| Some(&m.installation_id) != self.installation_id.as_ref())
    }
}

#[derive(Clone, Serialize, Deserialize)]
struct ProofChallenge {
    id: String,
    signature: String,
    expires: u64,
}
#[derive(Clone, Serialize, Deserialize)]
struct Session {
    key: String,
    bearer: String,
    client_nonce: String,
    name: String,
    installation_id: Option<String>,
    tenant_id: Option<String>,
    challenge: Option<ProofChallenge>,
    #[serde(default)]
    routes: Vec<routing::Route>,
}
#[derive(Clone, Serialize, PartialEq)]
struct Claim {
    client_account_id: String,
    label: String,
    proof: String,
}
fn encode_hex(raw: &[u8]) -> String {
    raw.iter().map(|b| format!("{b:02x}")).collect()
}
fn sha256(raw: &[u8]) -> String {
    encode_hex(digest::digest(&digest::SHA256, raw).as_ref())
}
fn opaque(value: &str, prefix: &str) -> bool {
    value.strip_prefix(prefix).is_some_and(|s| {
        s.len() == 32
            && s.bytes()
                .all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b))
    })
}
fn name(value: &str) -> bool {
    !value.is_empty() && value.len() <= 80 && !value.chars().any(char::is_control)
}
fn unix_now() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .unwrap_or_default()
        .as_secs()
}
fn bounded_label(value: &str) -> String {
    let mut end = value.len().min(80);
    while !value.is_char_boundary(end) {
        end -= 1;
    }
    let text: String = value[..end].chars().filter(|c| !c.is_control()).collect();
    if text.is_empty() {
        "SIP account".into()
    } else {
        text
    }
}
pub fn account_proof(settings: &StoredAccount, password: &str) -> Result<String, String> {
    let domain = settings
        .domain
        .replace(['ß', 'ẞ'], "ss")
        .replace('ς', "σ")
        .replace(['\u{200c}', '\u{200d}'], "");
    let url = reqwest::Url::parse(&format!("https://{}", domain))
        .map_err(|_| "Invalid SIP account domain")?;
    if !url.username().is_empty()
        || url.password().is_some()
        || url.path() != "/"
        || url.query().is_some()
        || url.fragment().is_some()
    {
        return Err("Invalid SIP account domain".into());
    }
    let host = url
        .host_str()
        .ok_or("Invalid SIP account domain")?
        .trim_matches(['[', ']'])
        .trim_end_matches('.')
        .to_ascii_lowercase();
    let auth = settings
        .auth_username
        .as_deref()
        .filter(|s| !s.is_empty())
        .unwrap_or(&settings.username);
    let mut bytes = b"DRINGGPHONE-ACCOUNT-V1\n".to_vec();
    for field in [host.as_str(), settings.username.as_str(), auth, password] {
        bytes.extend_from_slice(format!("{}:", field.len()).as_bytes());
        bytes.extend_from_slice(field.as_bytes());
    }
    let proof = sha256(&bytes);
    bytes.fill(0);
    Ok(proof)
}
fn claims(state: &AppState, secrets: &dyn SecretStore) -> Result<Vec<Claim>, String> {
    if state.profiles.len() > 3 {
        return Err("Real time supports up to three saved SIP accounts.".into());
    }
    let mut result = Vec::new();
    for profile in &state.profiles {
        let Some(mut password) = secrets.password(profile.id()).map_err(|_| STORAGE)? else {
            continue;
        };
        if password.is_empty() {
            continue;
        }
        let proof = account_proof(&profile.settings, &password);
        password.zeroize();
        result.push(Claim {
            client_account_id: profile.id().to_string(),
            label: bounded_label(&profile.settings.title()),
            proof: proof?,
        });
    }
    Ok(result)
}
fn advertised(links: &[Link], state: &AppState) -> (Vec<String>, Vec<String>) {
    let mut enabled = Vec::new();
    let mut ready = Vec::new();
    for link in links {
        let Some(p) = state
            .profiles
            .iter()
            .find(|p| p.id().to_string() == link.client_account_id && p.settings.enabled)
        else {
            continue;
        };
        if !enabled.contains(&link.id) {
            enabled.push(link.id.clone());
        }
        if state.engine == EngineStatus::Running
            && state.network == NetworkStatus::Online
            && state
                .registration_of(p)
                .is_some_and(|r| r.registration == RegistrationState::Registered)
            && !ready.contains(&link.id)
        {
            ready.push(link.id.clone());
        }
    }
    (ready, enabled)
}
fn validate_links(links: &[Link], claims: &[Claim]) -> Result<(), String> {
    let mut used = std::collections::HashSet::new();
    if links.len() != claims.len() {
        return Err(FAILURE.into());
    }
    for l in links {
        if !opaque(&l.id, "acc_")
            || !matches!(l.mode.as_str(), "direct" | "gateway")
            || !name(&l.label)
            || !used.insert(&l.client_account_id)
            || !claims
                .iter()
                .any(|c| c.client_account_id == l.client_account_id)
        {
            return Err(FAILURE.into());
        }
    }
    Ok(())
}
fn validate_observation(o: &Observation, links: &[Link]) -> Result<(), String> {
    validate_observation_shape(o)?;
    if o.accounts
        .iter()
        .any(|a| !links.iter().any(|l| l.id == a.account_id))
    {
        return Err(FAILURE.into());
    }
    Ok(())
}
fn validate_observation_shape(o: &Observation) -> Result<(), String> {
    let valid_device = |id: &str, label: &str, kind: &str| {
        opaque(id, "ins_") && name(label) && matches!(kind, "desktop" | "mobile")
    };
    if !matches!(o.lease_seconds, 3 | 15)
        || o.accounts.len() > 3
        || o.devices.len() > 24
        || o.devices
            .iter()
            .any(|d| !valid_device(&d.installation_id, &d.name, &d.kind))
        || o.accounts.iter().any(|a| {
            !opaque(&a.account_id, "acc_")
                || a.label.len() > 320
                || a.master
                    .as_ref()
                    .is_some_and(|m| !valid_device(&m.installation_id, &m.name, &m.kind))
        })
    {
        return Err(FAILURE.into());
    }
    Ok(())
}
struct Http(reqwest::blocking::Client);
#[derive(Clone)]
enum RemoteRoute {
    Missing,
    Paused,
    Available(routing::Account),
}
fn resolve_route(
    remote: RemoteRoute,
    link: &Link,
    proof: &str,
    previous: &[routing::Route],
) -> Result<Option<routing::Route>, String> {
    match remote {
        RemoteRoute::Available(account) => account
            .route(&link.id, &link.client_account_id, proof)
            .map(Some),
        RemoteRoute::Paused => Ok(previous
            .iter()
            .find(|r| {
                r.local_id == link.client_account_id && r.remote_id == link.id && r.proof == proof
            })
            .cloned()),
        RemoteRoute::Missing => Ok(None),
    }
}
impl Http {
    fn route(&self, s: &Session, id: &str) -> Result<RemoteRoute, String> {
        let response = self
            .0
            .post(format!("{ORIGIN}/v1/presence/route"))
            .bearer_auth(&s.bearer)
            .json(&json!({"account_id":id}))
            .send()
            .map_err(|_| FAILURE)?;
        if response.status().as_u16() == 404 {
            return Ok(RemoteRoute::Missing);
        }
        if response.status().as_u16() == 409 {
            return Ok(RemoteRoute::Paused);
        }
        if !response.status().is_success() {
            return Err(FAILURE.into());
        }
        let mut bytes = Vec::new();
        response
            .take(65537)
            .read_to_end(&mut bytes)
            .map_err(|_| FAILURE)?;
        if bytes.len() > 65536 {
            return Err(FAILURE.into());
        }
        let result = serde_json::from_slice(&bytes).map_err(|_| FAILURE.into());
        bytes.zeroize();
        result.map(RemoteRoute::Available)
    }
    fn new() -> Result<Self, String> {
        reqwest::blocking::Client::builder()
            .https_only(true)
            .no_proxy()
            .redirect(reqwest::redirect::Policy::none())
            .connect_timeout(Duration::from_secs(4))
            .timeout(Duration::from_secs(8))
            .build()
            .map(Self)
            .map_err(|_| FAILURE.into())
    }
    fn post(&self, path: &str, session: Option<&Session>, body: Value) -> Result<Value, String> {
        self.post_bearer(path, session.map(|s| s.bearer.as_str()), None, body)
    }
    fn post_bearer(
        &self,
        path: &str,
        bearer: Option<&str>,
        gateway: Option<&[String]>,
        body: Value,
    ) -> Result<Value, String> {
        let mut request = self
            .0
            .post(format!("{ORIGIN}{path}"))
            .header("Accept", "application/json")
            .json(&body);
        if matches!(path, "/v1/realtime/sync" | "/v1/realtime/master") {
            request = request
                .header("X-Dringg-Realtime-Lease", "3")
                .timeout(REALTIME_TIMEOUT);
            if path.ends_with("/sync") {
                request = request.header(
                    "X-Dringg-Realtime-Gateway-Ready",
                    gateway.unwrap_or(&[]).join(","),
                );
            }
        }
        if let Some(bearer) = bearer {
            request = request.bearer_auth(bearer);
        }
        let response = request.send().map_err(|_| FAILURE)?;
        if !response.status().is_success() {
            return Err(if matches!(response.status().as_u16(), 401 | 403) {
                "Real time authorization unavailable. Reconnecting automatically.".into()
            } else if path == "/v1/realtime/master" && response.status().as_u16() == 409 {
                "This device is not ready to receive calls. Check its account connection and try again.".into()
            } else if path == "/v1/realtime/master" {
                "Unable to change where calls ring. Reconnect and try again.".into()
            } else {
                FAILURE.into()
            });
        }
        let mut bytes = Vec::new();
        response
            .take(65537)
            .read_to_end(&mut bytes)
            .map_err(|_| FAILURE)?;
        if bytes.len() > 65536 {
            return Err(FAILURE.into());
        }
        let result = serde_json::from_slice(&bytes).map_err(|_| FAILURE.into());
        bytes.fill(0);
        result
    }
}
fn save(secrets: &dyn SecretStore, session: &Session) -> Result<(), String> {
    let data = serde_json::to_string(session).map_err(|_| STORAGE)?;
    secrets
        .set_password(&data, SESSION_KEY)
        .map_err(|_| STORAGE.into())
}
fn load_or_create(secrets: &dyn SecretStore) -> Result<Session, String> {
    if let Some(raw) = secrets.password(SESSION_KEY).map_err(|_| STORAGE)? {
        return serde_json::from_str(&raw).map_err(|_| STORAGE.into());
    }
    let rng = SystemRandom::new();
    let key =
        EcdsaKeyPair::generate_pkcs8(&ECDSA_P256_SHA256_ASN1_SIGNING, &rng).map_err(|_| STORAGE)?;
    let mut random = [0u8; 64];
    rng.fill(&mut random).map_err(|_| STORAGE)?;
    let session = Session {
        key: B64.encode(key.as_ref()),
        bearer: format!("dpi_{}", B64.encode(&random[..32])),
        client_nonce: B64.encode(&random[32..]),
        name: device_name(),
        installation_id: None,
        tenant_id: None,
        challenge: None,
        routes: Vec::new(),
    };
    random.fill(0);
    save(secrets, &session)?;
    Ok(session)
}
fn device_name() -> String {
    let host = std::env::var("COMPUTERNAME")
        .or_else(|_| std::env::var("HOSTNAME"))
        .or_else(|_| gethostname::gethostname().into_string())
        .unwrap_or_else(|_| {
            if cfg!(windows) {
                "Windows PC".into()
            } else if cfg!(target_os = "macos") {
                "Mac".into()
            } else {
                "Computer".into()
            }
        });
    bounded_label(&host)
}
fn enroll(http: &Http, secrets: &dyn SecretStore, s: &mut Session) -> Result<(), String> {
    if s.installation_id
        .as_deref()
        .is_some_and(|id| opaque(id, "ins_"))
        && s.tenant_id.as_deref().is_some_and(|id| opaque(id, "ten_"))
    {
        return Ok(());
    }
    if s.challenge.as_ref().is_none_or(|c| c.expires <= unix_now()) {
        let rng = SystemRandom::new();
        let key_bytes = B64.decode(&s.key).map_err(|_| STORAGE)?;
        let key = EcdsaKeyPair::from_pkcs8(&ECDSA_P256_SHA256_ASN1_SIGNING, &key_bytes, &rng)
            .map_err(|_| STORAGE)?;
        let mut spki = vec![
            0x30, 0x59, 0x30, 0x13, 0x06, 0x07, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x02, 0x01, 0x06,
            0x08, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x03, 0x01, 0x07, 0x03, 0x42, 0x00,
        ];
        spki.extend_from_slice(key.public_key().as_ref());
        #[derive(Deserialize)]
        struct Begin {
            challenge_id: String,
            nonce: String,
            expires_at: u64,
        }
        let b: Begin = serde_json::from_value(http.post("/v1/enrollment/begin", None, json!({"public_key":B64.encode(&spki),"client_nonce":s.client_nonce,"bearer_hash":sha256(s.bearer.as_bytes()),"installation_name":s.name}))?).map_err(|_| FAILURE)?;
        if !opaque(&b.challenge_id, "dge_")
            || B64.decode(&b.nonce).map_or(true, |v| v.len() != 32)
            || b.expires_at <= unix_now()
            || b.expires_at > unix_now() + 180
        {
            return Err(FAILURE.into());
        }
        let payload = format!(
            "DRINGGPHONE-DEVICE-ENROLLMENT-V1\n{ORIGIN}\n{}\n{}\n{}\n{}\n{}\n",
            b.challenge_id,
            b.nonce,
            sha256(&spki),
            s.client_nonce,
            sha256(s.bearer.as_bytes())
        );
        let signature = key.sign(&rng, payload.as_bytes()).map_err(|_| STORAGE)?;
        s.challenge = Some(ProofChallenge {
            id: b.challenge_id,
            signature: B64.encode(signature.as_ref()),
            expires: b.expires_at,
        });
        save(secrets, s)?;
    }
    let c = s.challenge.as_ref().ok_or(STORAGE)?;
    #[derive(Deserialize)]
    struct Complete {
        installation_id: String,
        tenant_id: String,
    }
    let result: Complete = serde_json::from_value(http.post(
        "/v1/enrollment/complete",
        None,
        json!({"challenge_id":c.id,"signature":c.signature}),
    )?)
    .map_err(|_| FAILURE)?;
    if !opaque(&result.installation_id, "ins_") || !opaque(&result.tenant_id, "ten_") {
        return Err(FAILURE.into());
    }
    s.installation_id = Some(result.installation_id);
    s.tenant_id = Some(result.tenant_id);
    s.challenge = None;
    save(secrets, s)
}

#[derive(Clone)]
pub struct Client {
    view: Arc<Mutex<(View, Instant)>>,
    request: mpsc::SyncSender<Request>,
    epoch: Arc<AtomicU64>,
    stopping: Arc<AtomicBool>,
    accepted_revision: Arc<AtomicU64>,
    transport: Arc<Mutex<()>>,
    withdrawal: Arc<Mutex<Option<(String, String)>>>,
    heartbeat: Arc<Mutex<heartbeat::Cache>>,
    maintenance_active: Arc<AtomicBool>,
    renew_urgent: Arc<AtomicBool>,
    last_sync: Arc<Mutex<Instant>>,
    observation_revision: Arc<AtomicU64>,
}
impl Client {
    pub fn start(
        store: Arc<Store>,
        secrets: Arc<dyn SecretStore>,
        routing: routing::Apply,
        publish: Arc<dyn Fn(View) + Send + Sync>,
    ) -> Self {
        let (request, rx) = mpsc::sync_channel(4);
        let client = Self {
            view: Arc::new(Mutex::new((View::default(), Instant::now()))),
            request,
            epoch: Arc::new(AtomicU64::new(0)),
            stopping: Arc::new(AtomicBool::new(false)),
            accepted_revision: Arc::new(AtomicU64::new(u64::MAX)),
            transport: Arc::new(Mutex::new(())),
            withdrawal: Arc::new(Mutex::new(None)),
            heartbeat: Arc::new(Mutex::new(heartbeat::Cache::default())),
            maintenance_active: Arc::new(AtomicBool::new(true)),
            renew_urgent: Arc::new(AtomicBool::new(false)),
            last_sync: Arc::new(Mutex::new(Instant::now())),
            observation_revision: Arc::new(AtomicU64::new(0)),
        };
        let admission = client.clone();
        let current_store = Arc::downgrade(&store);
        store.set_incoming_admission(Arc::new(move |id| {
            if current_store.upgrade().is_none_or(|s| {
                s.state().presence_revision != admission.accepted_revision.load(Ordering::SeqCst)
            }) {
                return true;
            }
            !admission.view().other_master(id)
        }));
        let changed = client.clone();
        let invalidated = publish.clone();
        store.subscribe(Arc::new(move |old, new| {
            changed.native_changed(old, new, invalidated.as_ref());
        }));
        let renewal = client.clone();
        let renewal_store = store.clone();
        let renewal_publish = publish.clone();
        std::thread::Builder::new()
            .name("dringg-renewal".into())
            .spawn(move || renewal.renew_during_maintenance(renewal_store, renewal_publish))
            .expect("start realtime renewal");
        let worker = client.clone();
        std::thread::Builder::new()
            .name("dringg-realtime".into())
            .spawn(move || worker.run(store, secrets, routing, publish, rx))
            .expect("start realtime worker");
        client
    }
    fn native_changed(&self, old: &AppState, new: &AppState, publish: &dyn Fn(View)) {
        if old.profiles != new.profiles
            || old.network != new.network
            || old.engine != new.engine
            || old.dialable_profiles() != new.dialable_profiles()
            || old.native_account_identities_changed(new)
        {
            self.epoch.fetch_add(1, Ordering::SeqCst);
            self.heartbeat
                .lock()
                .unwrap_or_else(|e| e.into_inner())
                .invalidate_changed(old, new);
            self.renew_urgent.store(true, Ordering::SeqCst);
            let mut view = self.view();
            view.connected = false;
            view.observation = None;
            self.publish(publish, view);
            self.refresh();
        }
    }
    pub fn view(&self) -> View {
        let (view, at) = self.view.lock().unwrap_or_else(|e| e.into_inner()).clone();
        fresh_view(view, at)
    }
    pub fn refresh(&self) {
        let _ = self.request.try_send(Request::Refresh);
    }
    /// Enqueue only; HTTPS and route reconciliation stay on the native worker.
    pub fn select(&self, local_id: Uuid, mode: SelectionMode) -> Result<View, String> {
        let mut current = self.view.lock().unwrap_or_else(|e| e.into_inner());
        if self.stopping.load(Ordering::SeqCst)
            || !current.0.connected
            || !fresh_view(current.0.clone(), current.1).connected
            || !current
                .0
                .links
                .iter()
                .any(|l| l.client_account_id == local_id.to_string())
        {
            return Err("Reconnect real time before choosing where calls ring.".into());
        }
        if current.0.selection.as_ref().is_some_and(|s| s.pending) {
            return Err("A device selection is already in progress.".into());
        }
        self.request
            .try_send(Request::Select {
                local_id,
                mode,
                epoch: self.epoch.load(Ordering::SeqCst),
            })
            .map_err(|_| "Real time is busy. Try again.")?;
        current.0.selection = Some(Selection {
            local_account_id: local_id.to_string(),
            pending: true,
            error: None,
            mode,
        });
        Ok(fresh_view(current.0.clone(), current.1))
    }
    pub fn stop(&self) {
        self.stopping.store(true, Ordering::SeqCst);
        let _ = self.request.try_send(Request::Stop);
    }
    /// Actual application quit only, on a native background queue. Never use for suspension.
    pub fn stop_and_withdraw(&self) {
        self.stop();
        let Ok(http) = Http::new() else {
            return;
        };
        self.withdraw_with(Duration::from_secs(2), |bearer, name, remaining| {
            let response = http.0.post(format!("{ORIGIN}/v1/realtime/sync"))
                .bearer_auth(bearer).timeout(remaining)
                .header("X-Dringg-Realtime-Lease", "3")
                .header("X-Dringg-Realtime-Gateway-Ready", "")
                .json(&json!({"kind":"desktop","name":name,"ready_accounts":[],"enabled_accounts":[],"wait_seconds":0}))
                .send().map_err(|_| ())?;
            if response.status().is_success() { Ok(true) }
            else if matches!(response.status().as_u16(), 429 | 503) { Ok(false) }
            else { Err(()) }
        });
    }
    fn withdraw_with(
        &self,
        timeout: Duration,
        mut send: impl FnMut(&str, &str, Duration) -> Result<bool, ()>,
    ) {
        self.stop();
        let Some((bearer, name)) = self
            .withdrawal
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .clone()
        else {
            return;
        };
        let deadline = Instant::now() + timeout;
        // A returning old sync must finish before the empty sync, and no new ready write
        // can pass the stop latch under this same lock. Never wait on UI/route callbacks.
        while Instant::now() < deadline {
            if let Ok(_guard) = self.transport.try_lock() {
                for _ in 0..5 {
                    let remaining = deadline.saturating_duration_since(Instant::now());
                    if remaining.is_zero() {
                        return;
                    }
                    match send(&bearer, &name, remaining) {
                        Ok(true) | Err(()) => return,
                        Ok(false) => std::thread::sleep(Duration::from_millis(25).min(remaining)),
                    }
                }
                return;
            }
            std::thread::sleep(
                Duration::from_millis(10).min(deadline.saturating_duration_since(Instant::now())),
            );
        }
    }
    fn publish(&self, publish: &dyn Fn(View), view: View) {
        let mut current = self.view.lock().unwrap_or_else(|e| e.into_inner());
        *current = (view.clone(), Instant::now());
        publish(view);
    }
    #[cfg(test)]
    fn publish_current(
        &self,
        publish: &dyn Fn(View),
        view: View,
        epoch: u64,
        revision: u64,
    ) -> bool {
        self.publish_current_at(publish, view, epoch, revision, Instant::now())
    }
    fn publish_current_at(
        &self,
        publish: &dyn Fn(View),
        mut view: View,
        epoch: u64,
        revision: u64,
        started: Instant,
    ) -> bool {
        let mut current = self.view.lock().unwrap_or_else(|e| e.into_inner());
        if self.stopping.load(Ordering::SeqCst) || self.epoch.load(Ordering::SeqCst) != epoch {
            return false;
        }
        if let Some(o) = &view.observation {
            if o.revision < self.observation_revision.load(Ordering::SeqCst) {
                return false;
            }
            self.observation_revision
                .store(o.revision, Ordering::SeqCst);
        }
        // A user can enqueue while a held sync is returning; retain that request's status.
        view.selection = current.0.selection.clone();
        self.accepted_revision.store(revision, Ordering::SeqCst);
        view = fresh_view(view, started);
        *current = (view.clone(), started);
        publish(view);
        true
    }
    fn run(
        &self,
        store: Arc<Store>,
        secrets: Arc<dyn SecretStore>,
        routing: routing::Apply,
        publish: Arc<dyn Fn(View) + Send + Sync>,
        rx: mpsc::Receiver<Request>,
    ) {
        let Ok(http) = Http::new() else {
            return;
        };
        let mut session = None;
        let mut last_claims = None;
        let mut links = Vec::new();
        let mut revision = None;
        let mut claims_at = Instant::now();
        let mut delay = Duration::ZERO;
        let mut failures = 0u32;
        loop {
            if self.stopping.load(Ordering::SeqCst) {
                break;
            }
            let selection = match rx.recv_timeout(delay) {
                Ok(Request::Stop) | Err(mpsc::RecvTimeoutError::Disconnected) => break,
                Ok(Request::Refresh) => {
                    last_claims = None;
                    None
                }
                Ok(Request::Select {
                    local_id,
                    mode,
                    epoch,
                }) => Some((local_id, mode, epoch)),
                Err(mpsc::RecvTimeoutError::Timeout) => None,
            };
            let epoch = self.epoch.load(Ordering::SeqCst);
            let native_revision = store.state().presence_revision;
            self.maintenance_active.store(true, Ordering::SeqCst);
            let mut observed_at = Instant::now();
            let mut realtime_attempted = false;
            let result = (|| -> Result<Observation, String> {
                let state = store.state();
                if session.is_none() {
                    if state.profiles.is_empty() {
                        return Err("Add a SIP account to connect automatically.".into());
                    }
                    session = Some(load_or_create(secrets.as_ref())?);
                }
                let s = session.as_mut().ok_or(STORAGE)?;
                enroll(&http, secrets.as_ref(), s)?;
                *self.withdrawal.lock().unwrap_or_else(|e| e.into_inner()) =
                    Some((s.bearer.clone(), s.name.clone()));
                self.heartbeat
                    .lock()
                    .unwrap_or_else(|e| e.into_inner())
                    .identity = Some(heartbeat::Identity {
                    bearer: s.bearer.clone(),
                    name: s.name.clone(),
                    installation_id: s.installation_id.clone().ok_or(FAILURE)?,
                });
                let next = claims(&state, secrets.as_ref())?;
                if last_claims.as_ref() != Some(&next)
                    || claims_at.elapsed() > Duration::from_secs(10)
                {
                    #[derive(Deserialize)]
                    struct List {
                        accounts: Vec<Link>,
                    }
                    let list: List = serde_json::from_value(http.post(
                        "/v1/presence/accounts",
                        Some(s),
                        json!({"accounts":next}),
                    )?)
                    .map_err(|_| FAILURE)?;
                    validate_links(&list.accounts, &next)?;
                    {
                        let mut cache = self.heartbeat.lock().unwrap_or_else(|e| e.into_inner());
                        if self.epoch.load(Ordering::SeqCst) != epoch
                            || store.state().presence_revision != native_revision
                        {
                            return Err("Account state changed".into());
                        }
                        cache.links = list.accounts.clone();
                    }
                    links = list.accounts;
                    revision = None;
                    let mut routes = Vec::new();
                    let mut responses = std::collections::HashMap::new();
                    for link in &links {
                        let claim = next
                            .iter()
                            .find(|c| c.client_account_id == link.client_account_id)
                            .ok_or(FAILURE)?;
                        if !responses.contains_key(&link.id) {
                            responses.insert(link.id.clone(), http.route(s, &link.id)?);
                        }
                        if let Some(route) = resolve_route(
                            responses.get(&link.id).cloned().ok_or(FAILURE)?,
                            link,
                            &claim.proof,
                            &s.routes,
                        )? {
                            routes.push(route);
                        }
                    }
                    if s.routes != routes {
                        s.routes = routes;
                        save(secrets.as_ref(), s)?;
                    }
                    last_claims = Some(next);
                    claims_at = Instant::now();
                }
                let pending_route = routing(routing::Plan {
                    routes: s.routes.clone(),
                    claims: last_claims
                        .as_ref()
                        .into_iter()
                        .flatten()
                        .map(|c| routing::Claim {
                            local_id: c.client_account_id.clone(),
                            proof: c.proof.clone(),
                        })
                        .collect(),
                })
                .is_err();
                if self.stopping.load(Ordering::SeqCst) {
                    return Err("Real time stopped".into());
                }
                if self.epoch.load(Ordering::SeqCst) != epoch
                    || store.state().presence_revision != native_revision
                {
                    return Err("Account state changed".into());
                }
                let _transport = self.transport.lock().unwrap_or_else(|e| e.into_inner());
                if self.stopping.load(Ordering::SeqCst)
                    || self.epoch.load(Ordering::SeqCst) != epoch
                    || store.state().presence_revision != native_revision
                {
                    return Err("Real time stopped".into());
                }
                let (ready, enabled, gateway) = {
                    let mut cache = self.heartbeat.lock().unwrap_or_else(|e| e.into_inner());
                    let state = store.state();
                    if self.epoch.load(Ordering::SeqCst) != epoch
                        || state.presence_revision != native_revision
                    {
                        return Err("Account state changed".into());
                    }
                    if !pending_route {
                        cache.accounts = state
                            .profiles
                            .iter()
                            .filter(|p| {
                                links
                                    .iter()
                                    .any(|l| l.client_account_id == p.id().to_string())
                            })
                            .map(|p| {
                                (
                                    p.id(),
                                    (
                                        p.clone(),
                                        s.routes
                                            .iter()
                                            .find(|r| r.local_id == p.id().to_string())
                                            .map(|r| r.remote_id.clone()),
                                    ),
                                )
                            })
                            .collect();
                    }
                    cache.inputs(&state)
                };
                self.maintenance_active.store(false, Ordering::SeqCst);
                self.renew_urgent.store(false, Ordering::SeqCst);
                observed_at = Instant::now();
                realtime_attempted = true;
                *self.last_sync.lock().unwrap_or_else(|e| e.into_inner()) = observed_at;
                let o:Observation=serde_json::from_value(http.post_bearer("/v1/realtime/sync",Some(&s.bearer),Some(&gateway),json!({"kind":"desktop","name":s.name,"ready_accounts":ready,"enabled_accounts":enabled,"after_revision":revision,"wait_seconds":if selection.is_some(){0}else{SYNC_WAIT_SECONDS}}))?).map_err(|_|FAILURE)?;
                validate_observation(&o, &links)?;
                Ok(o)
            })();
            if self.stopping.load(Ordering::SeqCst) {
                break;
            }
            if self.epoch.load(Ordering::SeqCst) != epoch
                || store.state().presence_revision != native_revision
            {
                if selection.is_some() {
                    self.finish_selection(Some("Account state changed. Try again.".into()));
                }
                delay = Duration::ZERO;
                continue;
            }
            let result = match (result, selection) {
                (Ok(o), Some((local_id, mode, request_epoch))) => {
                    let selected = (|| {
                        let _transport = self.transport.lock().unwrap_or_else(|e| e.into_inner());
                        if self.stopping.load(Ordering::SeqCst)
                            || request_epoch != epoch
                            || self.epoch.load(Ordering::SeqCst) != epoch
                            || store.state().presence_revision != native_revision
                        {
                            return Err("Account state changed. Try again.".into());
                        }
                        let link = links
                            .iter()
                            .find(|l| l.client_account_id == local_id.to_string())
                            .ok_or("Account unavailable")?;
                        let s = session.as_ref().ok_or(FAILURE)?;
                        let next: Observation = serde_json::from_value(http.post(
                            "/v1/realtime/master",
                            Some(s),
                            json!({"account_id":link.id,"mode":mode}),
                        )?)
                        .map_err(|_| FAILURE)?;
                        validate_observation(&next, &links)?;
                        if self.epoch.load(Ordering::SeqCst) != epoch
                            || store.state().presence_revision != native_revision
                        {
                            return Err("Account state changed. Try again.".into());
                        }
                        Ok(next)
                    })();
                    match selected {
                        Ok(next) => {
                            self.finish_selection(None);
                            Ok(next)
                        }
                        Err(e) => {
                            self.finish_selection(Some(e));
                            Ok(o)
                        }
                    }
                }
                (Err(e), Some(_)) => {
                    self.finish_selection(Some(
                        "Unable to choose this device. Reconnect and try again.".into(),
                    ));
                    Err(e)
                }
                (result, None) => result,
            };
            let mut view = View {
                enrolled: session
                    .as_ref()
                    .is_some_and(|s| s.installation_id.is_some()),
                installation_id: session.as_ref().and_then(|s| s.installation_id.clone()),
                links: links.clone(),
                selection: self.view().selection,
                ..View::default()
            };
            match result {
                Ok(o) => {
                    let mut current = self.view.lock().unwrap_or_else(|e| e.into_inner());
                    let own = session.as_ref().and_then(|s| s.installation_id.as_ref());
                    if let Some(selection) = &mut current.0.selection {
                        if !selection.pending
                            && selection.mode == SelectionMode::ThisDevice
                            && links
                                .iter()
                                .find(|l| l.client_account_id == selection.local_account_id)
                                .and_then(|l| o.accounts.iter().find(|a| a.account_id == l.id))
                                .and_then(|a| a.master.as_ref())
                                .is_some_and(|m| Some(&m.installation_id) == own)
                        {
                            selection.error = None;
                        }
                    }
                    drop(current);
                    // A hosted account enabled elsewhere can withdraw a direct desktop's
                    // authority. Discover its generated route on that transition, rather
                    // than waiting for the periodic account reconciliation.
                    let previous = self.view();
                    if o.accounts.iter().any(|account| {
                        links
                            .iter()
                            .any(|l| l.id == account.account_id && l.mode == "direct")
                            && !session.as_ref().is_some_and(|s| {
                                s.routes.iter().any(|r| r.remote_id == account.account_id)
                            })
                            && previous
                                .observation
                                .as_ref()
                                .and_then(|old| {
                                    old.accounts
                                        .iter()
                                        .find(|a| a.account_id == account.account_id)
                                })
                                .is_some_and(|old| {
                                    old.master.as_ref().map(|m| &m.installation_id)
                                        != account.master.as_ref().map(|m| &m.installation_id)
                                })
                    }) {
                        last_claims = None;
                    }
                    revision = Some(o.revision);
                    view.connected = true;
                    view.observation = Some(o);
                    failures = 0;
                    delay = Duration::from_millis(50);
                }
                Err(e) => {
                    revision = None;
                    let (cached, stamp) =
                        self.view.lock().unwrap_or_else(|e| e.into_inner()).clone();
                    let cached = fresh_view(cached, stamp);
                    if !realtime_attempted && cached.connected {
                        view = cached;
                        observed_at = stamp;
                    } else {
                        view.error = Some(e);
                    }
                    self.maintenance_active.store(true, Ordering::SeqCst);
                    failures = failures.saturating_add(1);
                    delay = Duration::from_secs(1u64 << failures.saturating_sub(1).min(3));
                }
            }
            self.publish_current_at(publish.as_ref(), view, epoch, native_revision, observed_at);
        }
        if let Some(s) = session {
            let _transport = self.transport.lock().unwrap_or_else(|e| e.into_inner());
            let _=http.post("/v1/realtime/sync",Some(&s),json!({"kind":"desktop","name":s.name,"ready_accounts":[],"enabled_accounts":[],"wait_seconds":0}));
        }
    }
    fn finish_selection(&self, error: Option<String>) {
        if let Some(selection) = &mut self
            .view
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .0
            .selection
        {
            selection.pending = false;
            selection.error = error;
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    pub(super) fn isolated_client(view: View) -> Client {
        let (request, _rx) = mpsc::sync_channel(4);
        Client {
            request,
            view: Arc::new(Mutex::new((view, Instant::now()))),
            epoch: Arc::new(AtomicU64::new(0)),
            stopping: Arc::new(AtomicBool::new(false)),
            accepted_revision: Arc::new(AtomicU64::new(u64::MAX)),
            transport: Arc::new(Mutex::new(())),
            withdrawal: Arc::new(Mutex::new(None)),
            heartbeat: Arc::new(Mutex::new(heartbeat::Cache::default())),
            maintenance_active: Arc::new(AtomicBool::new(true)),
            renew_urgent: Arc::new(AtomicBool::new(false)),
            last_sync: Arc::new(Mutex::new(Instant::now() - Duration::from_secs(2))),
            observation_revision: Arc::new(AtomicU64::new(0)),
        }
    }
    fn empty_observation() -> Observation {
        Observation {
            revision: 1,
            lease_seconds: 3,
            accounts: vec![],
            devices: vec![],
        }
    }
    #[test]
    fn lease_deadline_is_request_based_and_caps_legacy_wire_grace() {
        for lease in [3, 15] {
            let make = || View {
                connected: true,
                observation: Some(Observation {
                    lease_seconds: lease,
                    ..empty_observation()
                }),
                ..View::default()
            };
            let delayed = fresh_view(make(), Instant::now() - Duration::from_millis(1700));
            assert!(
                delayed.connected && delayed.valid_for_ms <= 1300 && delayed.valid_for_ms > 1100
            );
            assert!(!fresh_view(make(), Instant::now() - Duration::from_millis(3001)).connected);
        }
    }
    #[test]
    fn graceful_withdrawal_waits_for_old_transport_and_is_bounded_when_unavailable() {
        let (tx, _rx) = mpsc::sync_channel(1);
        let client = Client {
            request: tx,
            view: Arc::new(Mutex::new((View::default(), Instant::now()))),
            epoch: Arc::new(AtomicU64::new(0)),
            stopping: Arc::new(AtomicBool::new(false)),
            accepted_revision: Arc::new(AtomicU64::new(0)),
            transport: Arc::new(Mutex::new(())),
            withdrawal: Arc::new(Mutex::new(Some((
                "native-only-test-token".into(),
                "Test device".into(),
            )))),
            heartbeat: Arc::new(Mutex::new(heartbeat::Cache::default())),
            maintenance_active: Arc::new(AtomicBool::new(false)),
            renew_urgent: Arc::new(AtomicBool::new(false)),
            last_sync: Arc::new(Mutex::new(Instant::now())),
            observation_revision: Arc::new(AtomicU64::new(0)),
        };
        let held = client.transport.lock().unwrap();
        let began = Instant::now();
        client.withdraw_with(Duration::from_millis(35), |_, _, _| {
            panic!("must not overlap old sync")
        });
        assert!(began.elapsed() < Duration::from_millis(300));
        assert!(client.stopping.load(Ordering::SeqCst));
        drop(held);
        let mut attempts = 0;
        client.withdraw_with(Duration::from_millis(200), |_, name, remaining| {
            assert_eq!(name, "Test device");
            assert!(remaining <= Duration::from_millis(200));
            assert!(client.transport.try_lock().is_err());
            attempts += 1;
            Ok(attempts == 2) // server may release its per-installation gate just after response delivery
        });
        assert_eq!(attempts, 2);
        assert!(!client.publish_current(
            &|_| panic!("stopped clients cannot publish"),
            View::default(),
            0,
            0
        ));
    }
    #[test]
    fn selection_is_queued_without_optimistic_master_and_survives_a_held_sync() {
        let (tx, rx) = mpsc::sync_channel(1);
        let id = Uuid::parse("00000000-0000-4000-8000-000000000001").unwrap();
        let initial = View {
            connected: true,
            observation: Some(empty_observation()),
            links: vec![Link {
                id: "account".into(),
                client_account_id: id.to_string(),
                label: "Office".into(),
                mode: "direct".into(),
            }],
            ..View::default()
        };
        let client = Client {
            request: tx,
            view: Arc::new(Mutex::new((initial.clone(), Instant::now()))),
            epoch: Arc::new(AtomicU64::new(5)),
            stopping: Arc::new(AtomicBool::new(false)),
            accepted_revision: Arc::new(AtomicU64::new(0)),
            transport: Arc::new(Mutex::new(())),
            withdrawal: Arc::new(Mutex::new(None)),
            heartbeat: Arc::new(Mutex::new(heartbeat::Cache::default())),
            maintenance_active: Arc::new(AtomicBool::new(false)),
            renew_urgent: Arc::new(AtomicBool::new(false)),
            last_sync: Arc::new(Mutex::new(Instant::now())),
            observation_revision: Arc::new(AtomicU64::new(0)),
        };
        let queued = client.select(id, SelectionMode::ThisDevice).unwrap();
        assert!(queued.observation.unwrap().accounts.is_empty());
        assert!(queued.selection.unwrap().pending);
        assert!(client.select(id, SelectionMode::Automatic).is_err());
        assert!(matches!(
            rx.try_recv(),
            Ok(Request::Select {
                epoch: 5,
                mode: SelectionMode::ThisDevice,
                ..
            })
        ));
        assert!(client.publish_current(&|_| {}, initial, 5, 0));
        assert!(client.view().selection.unwrap().pending);
        client.finish_selection(Some("retry".into()));
        let failed = client.view().selection.unwrap();
        assert!(!failed.pending);
        assert_eq!(failed.error.as_deref(), Some("retry"));
        client.view.lock().unwrap().1 = Instant::now() - Duration::from_secs(11);
        assert!(client.select(id, SelectionMode::Automatic).is_err());
        assert_eq!(
            serde_json::to_value(SelectionMode::ThisDevice).unwrap(),
            "this_device"
        );
        assert_eq!(
            serde_json::to_value(SelectionMode::Automatic).unwrap(),
            "automatic"
        );
    }
    #[test]
    fn quit_cannot_be_dropped_when_refresh_queue_is_full() {
        let (tx, _rx) = mpsc::sync_channel(4);
        for _ in 0..4 {
            tx.try_send(Request::Refresh).ok().unwrap();
        }
        let client = Client {
            request: tx,
            view: Arc::new(Mutex::new((View::default(), Instant::now()))),
            epoch: Arc::new(AtomicU64::new(0)),
            stopping: Arc::new(AtomicBool::new(false)),
            accepted_revision: Arc::new(AtomicU64::new(u64::MAX)),
            transport: Arc::new(Mutex::new(())),
            withdrawal: Arc::new(Mutex::new(None)),
            heartbeat: Arc::new(Mutex::new(heartbeat::Cache::default())),
            maintenance_active: Arc::new(AtomicBool::new(false)),
            renew_urgent: Arc::new(AtomicBool::new(false)),
            last_sync: Arc::new(Mutex::new(Instant::now())),
            observation_revision: Arc::new(AtomicU64::new(0)),
        };
        client.stop();
        assert!(client.stopping.load(Ordering::SeqCst));
    }
    #[test]
    fn paused_hosted_provider_retains_only_the_matching_protected_route() {
        let link = Link {
            id: "account".into(),
            client_account_id: "local".into(),
            label: "Office".into(),
            mode: "gateway".into(),
        };
        let route = routing::Route {
            local_id: "local".into(),
            remote_id: "account".into(),
            proof: "proof".into(),
            username: "device".into(),
            password: "protected".into(),
        };
        assert!(resolve_route(
            RemoteRoute::Paused,
            &link,
            "proof",
            std::slice::from_ref(&route)
        )
        .unwrap()
        .is_some());
        assert!(resolve_route(
            RemoteRoute::Paused,
            &link,
            "changed",
            std::slice::from_ref(&route)
        )
        .unwrap()
        .is_none());
        assert!(
            resolve_route(RemoteRoute::Missing, &link, "proof", &[route])
                .unwrap()
                .is_none()
        );
    }
    #[test]
    fn response_started_before_an_account_edit_cannot_replace_invalidated_state() {
        use std::sync::atomic::AtomicBool;
        let (tx, _) = mpsc::sync_channel(1);
        let client = Client {
            request: tx,
            epoch: Arc::new(AtomicU64::new(1)),
            stopping: Arc::new(AtomicBool::new(false)),
            accepted_revision: Arc::new(AtomicU64::new(u64::MAX)),
            transport: Arc::new(Mutex::new(())),
            withdrawal: Arc::new(Mutex::new(None)),
            heartbeat: Arc::new(Mutex::new(heartbeat::Cache::default())),
            maintenance_active: Arc::new(AtomicBool::new(false)),
            renew_urgent: Arc::new(AtomicBool::new(false)),
            last_sync: Arc::new(Mutex::new(Instant::now())),
            observation_revision: Arc::new(AtomicU64::new(0)),
            view: Arc::new(Mutex::new((View::default(), Instant::now()))),
        };
        let emitted = AtomicBool::new(false);
        assert!(!client.publish_current(
            &|_| {
                emitted.store(true, Ordering::SeqCst);
            },
            View {
                connected: true,
                ..View::default()
            },
            0,
            0
        ));
        assert!(!emitted.load(Ordering::SeqCst));
        assert!(!client.view().connected);
        assert!(client.publish_current(
            &|_| {},
            View {
                connected: true,
                observation: Some(empty_observation()),
                ..View::default()
            },
            1,
            0
        ));
        assert!(client.view().connected);
    }
    #[test]
    fn proof_canonicalizes_host_only_and_preserves_password_bytes() {
        let mut a = StoredAccount::new(Uuid(1), "Alice", "SIP.Example.com.:5060");
        let first = account_proof(&a, "sëcret").unwrap();
        assert_eq!(
            first,
            "4b717a03faac0a89b3d5a4a828af8082818949ce08e0f0a9aa24ef36a798126d"
        );
        a.domain = "sip.example.com:5061".into();
        a.transport = StoredTransport::Tls;
        a.auth_username = Some("Alice".into());
        assert_eq!(account_proof(&a, "sëcret").unwrap(), first);
        assert_ne!(account_proof(&a, "Sëcret").unwrap(), first);
        a.username = "alice".into();
        assert_ne!(account_proof(&a, "sëcret").unwrap(), first);
    }
    #[test]
    fn proof_canonicalizes_ipv6_and_idna_transitional_names() {
        let mut a = StoredAccount::new(Uuid(1), "Alice", "[2001:0DB8:0:0:0:0:0:1]:5061");
        assert_eq!(
            account_proof(&a, "sëcret").unwrap(),
            "f01ab41f3e00d29663b3b8e4ccad14e6f04ad29aedeb363acbbf52cd5d54b63d"
        );
        a.domain = "faß.example".into();
        let unicode = account_proof(&a, "sëcret").unwrap();
        a.domain = "fass.example".into();
        assert_eq!(account_proof(&a, "sëcret").unwrap(), unicode);
    }
    #[test]
    fn delimiters_and_utf8_are_unambiguous() {
        let a = StoredAccount::new(Uuid(1), "a:b", "sip.example.com");
        let b = StoredAccount::new(Uuid(2), "a", "sip.example.com");
        assert_ne!(
            account_proof(&a, "c").unwrap(),
            account_proof(&b, "b:c").unwrap()
        );
        assert!(account_proof(&StoredAccount::new(Uuid(1), "a", "example.com/path"), "p").is_err());
    }
    #[test]
    fn snapshots_have_no_credential_capabilities_and_expire() {
        let (tx, _) = mpsc::sync_channel(1);
        let client = Client {
            request: tx,
            epoch: Arc::new(AtomicU64::new(0)),
            stopping: Arc::new(AtomicBool::new(false)),
            accepted_revision: Arc::new(AtomicU64::new(u64::MAX)),
            transport: Arc::new(Mutex::new(())),
            withdrawal: Arc::new(Mutex::new(None)),
            heartbeat: Arc::new(Mutex::new(heartbeat::Cache::default())),
            maintenance_active: Arc::new(AtomicBool::new(false)),
            renew_urgent: Arc::new(AtomicBool::new(false)),
            last_sync: Arc::new(Mutex::new(Instant::now())),
            observation_revision: Arc::new(AtomicU64::new(0)),
            view: Arc::new(Mutex::new((
                View {
                    connected: true,
                    observation: Some(Observation {
                        revision: 1,
                        lease_seconds: 15,
                        accounts: vec![],
                        devices: vec![],
                    }),
                    ..View::default()
                },
                Instant::now() - Duration::from_secs(11),
            ))),
        };
        assert!(!client.view().connected);
        assert!(client.view().observation.is_none());
        let safe = serde_json::to_string(&client.view()).unwrap();
        assert!(!safe.contains("bearer"));
        assert!(!safe.contains("proof"));
        assert!(!safe.contains("password"));
    }
    #[test]
    fn missing_engine_or_network_cannot_claim_master() {
        use dringg_app_core::state::{AccountProfile, AccountState};
        let mut state = AppState::new();
        state.engine = EngineStatus::Running;
        state.profiles.push(AccountProfile::with_engine(
            StoredAccount::new(Uuid(1), "a", "example.com"),
            AccountId(1),
        ));
        let mut account = AccountState::new(AccountId(1));
        account.registration = RegistrationState::Registered;
        state.accounts.insert(AccountId(1), account);
        let links = vec![Link {
            id: "remote".into(),
            client_account_id: Uuid(1).to_string(),
            label: "Office".into(),
            mode: "direct".into(),
        }];
        assert_eq!(advertised(&links, &state).0, vec!["remote"]);
        state.network = NetworkStatus::Offline;
        assert!(advertised(&links, &state).0.is_empty());
        assert_eq!(advertised(&links, &state).1, vec!["remote"]);
    }
}
