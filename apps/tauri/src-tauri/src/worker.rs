//! The only executor for blocking intents, persisted models and engine lifecycle.
#[cfg(target_os = "macos")]
use crate::macos::NativeNotifications as NativeNotifier;
#[cfg(not(target_os = "macos"))]
use crate::notifications::NativeNotifier;
use crate::{
    clock::LocalClock,
    contacts_file::FileContactsRepository,
    dto,
    ids::RandomIds,
    prefs_file::FilePreferences,
    services::{NativeSecrets, Ringtone},
};
use dringg_app_core::{
    contacts::{ContactDraft, ContactsModel},
    domain::*,
    engine::EngineClient,
    intents::{
        AudioDeviceModel, ContactsPresence, HistoryModel, NetworkCoordinator, Store, StoreConfig,
    },
    platform::{self, Clock, IdGenerator, Preferences as _},
    presentation::{
        account_form::AccountForm,
        audio::AudioChoice,
        call_card::{CallCardPresentation, CardAction},
        ringtone::should_ring,
        transfer::TransferPresentation,
    },
    state::{AppState, EngineStatus},
};
use dringg_app_engine::{create_engine, DeferredEngine, EngineOptions, EventPump};
use std::{
    sync::{mpsc, Arc, Mutex},
    time::{Duration, Instant},
};
use tauri::{AppHandle, Emitter, Manager};
use tauri_plugin_autostart::ManagerExt;

pub type Reply = mpsc::SyncSender<Result<dto::Snapshot, String>>;
pub enum Message {
    HostedRoutes(dringg_app_realtime::routing::Plan, mpsc::SyncSender<Result<(),String>>),
    Snapshot(Reply),
    Action(dto::Action, Reply),
    Export(mpsc::SyncSender<Result<String, String>>),
    Changed,
    #[cfg(target_os = "macos")]
    AudioChanged,
    Event(Event),
    Path(platform::NetworkPathSnapshot),
    Wake,
    Shutdown,
    #[cfg(target_os = "macos")]
    ImportMacos(mpsc::SyncSender<Result<serde_json::Value, String>>),
}
#[derive(Clone)]
pub struct Backend {
    pub tx: mpsc::Sender<Message>,
    pub preferences: Arc<Mutex<dto::Preferences>>,
    pub hosted: crate::hosted::Client,
}
impl Backend {
    pub fn start(app: AppHandle) -> Self {
        let (tx, rx) = mpsc::channel();
        let preferences = Arc::new(Mutex::new(dto::Preferences::default()));
        let (hosted, hosted_start) = crate::hosted::Client::new();
        let backend = Self {
            tx: tx.clone(),
            preferences: preferences.clone(),
            hosted: hosted.clone(),
        };
        std::thread::Builder::new()
            .name("dringg-intents".into())
            .spawn(move || run(app, tx, rx, preferences, hosted, hosted_start))
            .expect("start intent worker");
        backend
    }
    pub fn send(&self, action: dto::Action) {
        let (reply, _) = mpsc::sync_channel(1);
        let _ = self.tx.send(Message::Action(action, reply));
    }
}
struct Session {
    app: AppHandle,
    store: Arc<Store>,
    deferred: Arc<DeferredEngine>,
    gateway: Arc<dringg_app_core::engine::gateway::GatewayEngine>,
    options: EngineOptions,
    pump: Option<EventPump>,
    prefs_file: Arc<FilePreferences>,
    preferences: Arc<Mutex<dto::Preferences>>,
    ids: Arc<RandomIds>,
    audio: AudioDeviceModel,
    history: HistoryModel,
    contacts: ContactsModel,
    presence: ContactsPresence,
    view: String,
    query: String,
    active: bool,
    selected_account: Option<Uuid>,
    previous: AppState,
    notifier: dringg_app_platform::notify::NotificationWorker,
    #[cfg(target_os = "macos")]
    native_notifier: Arc<NativeNotifier>,
    ringtone: Ringtone,
    error: Option<String>,
    consultation: Option<ConsultationSession>,
}
#[derive(Clone)]
struct ConsultationSession {
    source: CallId,
    call: CallId,
    destination: String,
    completing: bool,
    failed: bool,
}
impl ConsultationSession {
    fn phase(&self, state: &AppState) -> &'static str {
        if self.completing {
            "transferring"
        } else if self.failed {
            "failed"
        } else {
            match state.calls.get(&self.call) {
                Some(call) if call.is_ended() => "failed",
                Some(call) if call.state == CallState::Active => "ready",
                _ => "dialing",
            }
        }
    }
}
fn has_new_live_call(previous: &AppState, next: &AppState) -> bool {
    next.calls.values().any(|call| {
        !call.is_ended()
            && previous
                .calls
                .get(&call.id)
                .is_none_or(|old| old.is_ended())
    })
}
fn error(e: PresentableError) -> String {
    format!("{}: {}", e.title, e.detail)
}
fn uuid(s: &str) -> Result<Uuid, String> {
    Uuid::parse(s).ok_or_else(|| "Invalid account/contact ID".into())
}
fn debug_name<T: std::fmt::Debug>(v: T) -> String {
    format!("{v:?}").to_lowercase()
}
fn availability(value: dto::OwnAvailability) -> Availability {
    match value {
        dto::OwnAvailability::Available => Availability::Available,
        dto::OwnAvailability::Busy => Availability::Busy,
        dto::OwnAvailability::Away => Availability::Away,
        dto::OwnAvailability::DoNotDisturb => Availability::DoNotDisturb,
    }
}
fn history_entry(e: &HistoryEntry) -> dto::HistoryEntry {
    dto::HistoryEntry {
        id: e.id,
        remote: e.remote_uri.clone(),
        display_name: {
            let name = dringg_app_core::presentation::text::sanitize_default(&e.remote_display);
            (!name.is_empty()).then_some(name)
        },
        account: e.account_label.clone(),
        account_id: e.account_uuid.map(|u| u.to_string()),
        incoming: e.direction == CallDirection::Incoming,
        missed: e.missed,
        answered: e.answered,
        duration: e.duration_secs,
        timestamp: e
            .started_at
            .or(e.ended_at)
            .map(|t| t.millis() / 1000)
            .unwrap_or(0),
        codec: e.codec.clone(),
        secure: e.srtp,
        reason: e.end_reason.clone(),
        sip_status: e.end_sip_status,
    }
}
fn begin_consultation(
    store: &Store,
    consultation: &mut Option<ConsultationSession>,
    source: CallId,
    destination: &str,
) -> Result<(), String> {
    if consultation.is_some() {
        return Err("Finish or cancel the current supervised transfer first".into());
    }
    let destination = destination.trim();
    if destination.is_empty()
        || destination.len() > 4096
        || destination.chars().any(char::is_control)
    {
        return Err("Enter a valid transfer destination of at most 4096 bytes".into());
    }
    let state = store.state();
    let call = state
        .calls
        .get(&source)
        .ok_or("Call is no longer available")?;
    if call.state != CallState::Active || !TransferPresentation::can_start(call.transfer.as_ref()) {
        return Err(
            "Only a connected call without a transfer in progress can be transferred".into(),
        );
    }
    if state.live_calls().len() >= dringg_app_core::engine::MAX_CALLS {
        return Err("End another call before starting a consultation".into());
    }
    let account = call
        .account
        .ok_or("This call has no available SIP account")?;
    let was_held = call.is_locally_held();
    if !was_held {
        store.hold(source).map_err(error)?;
    }
    match store.place_call_on(account, destination) {
        Ok(call) => {
            *consultation = Some(ConsultationSession {
                source,
                call,
                destination: destination.into(),
                completing: false,
                failed: false,
            });
            Ok(())
        }
        Err(e) => {
            if !was_held {
                if let Err(resume) = store.switch_to(source) {
                    return Err(format!("{}; {}", error(e), error(resume)));
                }
            }
            Err(error(e))
        }
    }
}

fn complete_consultation(
    store: &Store,
    consultation: &mut Option<ConsultationSession>,
    source: CallId,
) -> Result<(), String> {
    let session = consultation
        .as_ref()
        .filter(|session| session.source == source)
        .ok_or("No supervised transfer for this call")?;
    if session.completing || session.phase(&store.state()) != "ready" {
        return Err(
            "Wait for the consultation call to answer before completing the transfer".into(),
        );
    }
    store
        .transfer_attended(session.source, session.call)
        .map_err(error)?;
    if let Some(session) = consultation {
        session.completing = true;
    }
    Ok(())
}

fn cancel_consultation(
    store: &Store,
    consultation: &mut Option<ConsultationSession>,
    source: CallId,
) -> Result<(), String> {
    let session = consultation
        .as_ref()
        .filter(|session| session.source == source)
        .ok_or("No supervised transfer for this call")?
        .clone();
    if session.completing {
        return Err("The transfer has been sent; wait for its outcome".into());
    }
    let state = store.state();
    if state
        .calls
        .get(&session.call)
        .map_or(!session.failed, |call| !call.is_ended())
    {
        store.hang_up(session.call).map_err(error)?;
    }
    if state
        .calls
        .get(&source)
        .is_some_and(|call| call.state == CallState::Active)
    {
        store.switch_to(source).map_err(error)?;
    }
    *consultation = None;
    Ok(())
}

fn reconcile_consultation(
    store: &Store,
    consultation: &mut Option<ConsultationSession>,
) -> Option<String> {
    let session = consultation.clone()?;
    let mut failure = None;
    let state = store.state();
    let source = state.calls.get(&session.source);
    let succeeded = source
        .and_then(|call| call.transfer.as_ref())
        .is_some_and(|transfer| transfer.phase == TransferPhase::Succeeded);
    if succeeded || source.is_none_or(CallInfo::is_ended) {
        // An unknown REFER outcome leaves the consultation available as an ordinary call.
        if (succeeded || !session.completing)
            && state
                .calls
                .get(&session.call)
                .map_or(!session.failed, |call| !call.is_ended())
        {
            if let Err(e) = store.hang_up(session.call) {
                failure = Some(error(e));
            }
        }
        *consultation = None;
    } else if session.completing
        && source
            .and_then(|call| call.transfer.as_ref())
            .is_some_and(|transfer| transfer.phase == TransferPhase::Failed)
    {
        if let Some(session) = consultation {
            session.completing = false;
            session.failed = true;
        }
    } else if !session.completing
        && state
            .calls
            .get(&session.call)
            .is_some_and(CallInfo::is_ended)
    {
        if let Some(session) = consultation {
            session.failed = true;
        }
    }
    failure
}

impl Session {
    fn guard_consultation_source(&self, call: CallId) -> Result<(), String> {
        if self
            .consultation
            .as_ref()
            .is_some_and(|session| session.source == call)
        {
            return Err(
                "Complete or cancel the supervised transfer before resuming this call".into(),
            );
        }
        Ok(())
    }

    fn begin_consultation(&mut self, source: CallId, destination: &str) -> Result<(), String> {
        if !self.options.null_audio {
            crate::services::prepare_microphone()?;
        }
        begin_consultation(&self.store, &mut self.consultation, source, destination)
    }

    fn cancel_consultation(&mut self, source: CallId) -> Result<(), String> {
        cancel_consultation(&self.store, &mut self.consultation, source)
    }

    fn reconcile_consultation(&mut self) {
        if let Some(failure) = reconcile_consultation(&self.store, &mut self.consultation) {
            self.error = Some(failure);
        }
    }

    fn start_engine(&mut self) {
        if self.deferred.is_set() {
            return;
        }
        match create_engine(&self.options) {
            Ok(created) => {
                let selected = self
                    .preferences
                    .lock()
                    .unwrap_or_else(|e| e.into_inner())
                    .own_availability;
                if let Err(e) = created.client.set_availability(availability(selected)) {
                    created.client.shutdown();
                    self.store.fail_start(PresentableError::new(
                        "Availability could not be applied",
                        e.to_string(),
                    ));
                    return;
                }
                self.deferred.set(created.client);
                self.pump = Some(EventPump::start(
                    created.events,
                    Arc::downgrade(&self.store),
                    None,
                ));
                self.store.start();
                self.audio.engine_started(&self.store);
                self.history.reload(&self.store);
            }
            Err(e) => {
                self.store.fail_start(e);
            }
        }
    }
    fn changed(&mut self) {
        self.reconcile_consultation();
        let state = self.store.state();
        if has_new_live_call(&self.previous, &state) {
            if let Err(e) = crate::show_call_window(self.app.clone()) {
                self.error = Some(e);
            }
        } else if state.calls.is_empty() && !self.previous.calls.is_empty() {
            if let Some(window) = self.app.get_webview_window("call") {
                let _ = window.hide();
            }
        }
        if HistoryModel::needs_reload(&self.previous, &state) {
            self.history.reload(&self.store);
        }
        if self.audio.needs_reload(&self.previous, &state) {
            self.audio.reload(&self.store, false);
        }
        self.notifier.state_changed(&self.previous, &state);
        self.ringtone.update(should_ring(&state));
        #[cfg(target_os = "macos")]
        if self.previous.missed_calls.len() != state.missed_calls.len() {
            crate::macos::set_dock_badge(state.missed_calls.len());
        }
        self.previous = state;
        let visible = self.contacts.search(&self.query);
        self.presence.reconcile(
            &self.store,
            &visible,
            self.selected_account,
            self.active && self.view == "contacts",
        );
    }
    fn snapshot(&self) -> dto::Snapshot {
        let state = self.store.state();
        let meta = self.store.meta();
        let now = self.store.clock().now();
        let choices = |v: Vec<AudioChoice>| {
            v.into_iter()
                .map(|c| dto::AudioChoice {
                    id: c.id(),
                    label: c.title,
                })
                .collect()
        };
        let selected = |k: &Option<dringg_app_core::presentation::audio::AudioDeviceKey>| {
            k.as_ref()
                .map(|k| format!("{}\u{1f}{}", k.driver, k.name))
                .unwrap_or_else(|| "default".into())
        };
        let presence = self.presence.snapshot();
        dto::Snapshot {
            engine: match state.engine {
                EngineStatus::Starting => "starting",
                EngineStatus::Running => "running",
                EngineStatus::Failed(_) => "failed",
                EngineStatus::Stopped => "stopped",
            }
            .into(),
            network: debug_name(state.network),
            tls: matches!(meta.tls, TlsStatus::Available),
            persistence: match meta.persistence {
                PersistenceStatus::Enabled { .. } => "enabled",
                PersistenceStatus::Disabled => "disabled",
                PersistenceStatus::Unavailable { .. } => "unavailable",
                PersistenceStatus::Unknown => "unknown",
            }
            .into(),
            notification_authorization: debug_name(self.notifier.authorization()),
            error: self
                .error
                .clone()
                .or_else(|| state.last_error.clone().map(error))
                .or_else(|| self.history.error().cloned().map(error))
                .or_else(|| self.audio.error().cloned().map(error))
                .or_else(|| {
                    if let EngineStatus::Failed(e) = &state.engine {
                        Some(error(e.clone()))
                    } else {
                        None
                    }
                }),
            accounts: state
                .profiles
                .iter()
                .map(|p| {
                    let a = &p.settings;
                    let reg = state.registration_of(p);
                    dto::Account {
                        id: a.id.to_string(),
                        title: a.title(),
                        username: a.username.clone(),
                        domain: a.domain.clone(),
                        display_name: a.display_name.clone().unwrap_or_default(),
                        auth_username: a.auth_username.clone().unwrap_or_default(),
                        outbound_proxy: a.outbound_proxy.clone().unwrap_or_default(),
                        transport: a.transport.label().to_lowercase(),
                        srtp: a.srtp.id_str().into(),
                        expiry: if a.registration_expiry_seconds == 0 {
                            String::new()
                        } else {
                            a.registration_expiry_seconds.to_string()
                        },
                        allow_insecure_srtp: a.srtp_allow_insecure_signaling,
                        enabled: a.enabled,
                        has_password: a.has_password,
                        registration: reg
                            .map(|r| format!("{:?}", r.registration))
                            .unwrap_or_else(|| "Unregistered".into()),
                        error: p
                            .engine_error
                            .clone()
                            .or_else(|| {
                                p.password_required
                                    .then(|| "Saved password unavailable; enter it again".into())
                            })
                            .or_else(|| {
                                reg.filter(|r| r.registration == RegistrationState::Failed)
                                    .map(|r| r.last_reason.clone())
                            }),
                    }
                })
                .collect(),
            calls: {
                let mut calls: Vec<_> = state.calls.values().collect();
                calls.sort_by_key(|c| c.sequence);
                calls
                    .into_iter()
                    .map(|c| {
                        let card = CallCardPresentation::make(c, self.store.account_title(c));
                        let source = self.consultation.as_ref().is_some_and(|s| s.source == c.id);
                        dto::Call {
                            id: c.id.0,
                            remote: dringg_app_core::presentation::text::sanitize_default(
                                &c.remote_uri,
                            ),
                            account: self.store.account_title(c).unwrap_or_default(),
                            state: debug_name(c.state),
                            status: card.state.text,
                            incoming: c.direction == CallDirection::Incoming,
                            active: c.state == CallState::Active,
                            ended: c.is_ended(),
                            held: c.is_locally_held(),
                            muted: c.mute_requested,
                            secure: c.srtp_active,
                            codec: c.codec.clone(),
                            duration: c.duration_secs(now).unwrap_or(0.0),
                            reason: c.reason.clone(),
                            transfer: TransferPresentation::make(c.transfer.as_ref())
                                .map(|p| p.text),
                            focused: state.audio_focus == Some(c.id),
                            can_mute: card.actions.contains(&CardAction::Mute),
                            can_hold: card.actions.contains(&CardAction::Hold) && !source,
                            can_transfer: card.transfer_enabled && self.consultation.is_none(),
                            can_dtmf: dringg_app_core::presentation::dial::dtmf_target(
                                state.audio_focus_call(),
                            ) == Some(c.id),
                            transfer_pending: c
                                .transfer
                                .as_ref()
                                .is_some_and(TransferProgress::is_in_progress),
                            consultation: self
                                .consultation
                                .as_ref()
                                .filter(|s| s.source == c.id)
                                .map(|s| dto::Consultation {
                                    call_id: s.call.0,
                                    phase: s.phase(&state).into(),
                                    destination: s.destination.clone(),
                                }),
                        }
                    })
                    .collect()
            },
            history: self.history.entries().iter().map(history_entry).collect(),
            history_total: self.history.total(),
            contacts: self
                .contacts
                .contacts()
                .iter()
                .map(|c| dto::Contact {
                    id: c.id.to_string(),
                    name: c.name.clone(),
                    address: c.address.clone(),
                    email: c.email.clone(),
                    notes: c.notes.clone(),
                    presence: debug_name(
                        presence
                            .get(&c.id)
                            .copied()
                            .unwrap_or(PresenceState::Unknown),
                    ),
                })
                .collect(),
            input_choices: choices(self.audio.input_choices()),
            output_choices: choices(self.audio.output_choices()),
            input: selected(&self.audio.preference().input),
            output: selected(&self.audio.preference().output),
            audio_notices: {
                let mut notices = self.audio.notices().to_vec();
                if let Some(n) = crate::services::microphone_notice() {
                    notices.push(n);
                }
                if let Some(n) =
                    dringg_app_core::presentation::audio_notice::AudioNotice::make(&state)
                {
                    notices.push(n.text);
                    if let Some(d) = n.detail {
                        notices.push(d);
                    }
                }
                notices
            },
            missed: state.missed_calls.len(),
            preferences: self
                .preferences
                .lock()
                .unwrap_or_else(|e| e.into_inner())
                .clone(),
            version: env!("CARGO_PKG_VERSION").into(),
            platform: std::env::consts::OS.into(),
        }
    }
    fn act(&mut self, action: dto::Action) -> Result<(), String> {
        use dto::Action::*;
        match action {
            Availability {
                availability: selected,
            } => {
                if self.deferred.is_set() {
                    self.deferred
                        .set_availability(availability(selected))
                        .map_err(|e| e.to_string())?;
                }
                let mut preferences = self.preferences.lock().unwrap_or_else(|e| e.into_inner());
                preferences.own_availability = selected;
                self.prefs_file.set_string(
                    &self.store.identity().pref_key("tauriPreferences"),
                    &serde_json::to_string(&*preferences).map_err(|e| e.to_string())?,
                );
            }
            Call {
                destination,
                account_id,
            } => {
                if !self.options.null_audio {
                    crate::services::prepare_microphone()?;
                }
                self.store
                    .place_call(&destination, account_id.as_deref().map(uuid).transpose()?)
                    .map_err(error)?;
            }
            Answer { call_id } => {
                if !self.options.null_audio {
                    crate::services::prepare_microphone()?;
                }
                self.store.answer(CallId(call_id)).map_err(error)?;
                crate::show_call_window(self.app.clone())?;
            }
            Hangup { call_id } => self.store.hang_up(CallId(call_id)).map_err(error)?,
            Hold { call_id } => {
                self.guard_consultation_source(CallId(call_id))?;
                self.store.toggle_hold(CallId(call_id)).map_err(error)?;
            }
            Mute { call_id } => self.store.toggle_mute(CallId(call_id)).map_err(error)?,
            Focus { call_id } => {
                self.guard_consultation_source(CallId(call_id))?;
                self.store.switch_to(CallId(call_id)).map_err(error)?;
            }
            DismissCall { call_id } => self.store.dismiss_call(CallId(call_id)),
            DismissTransfer { call_id } => self.store.dismiss_transfer_message(CallId(call_id)),
            Transfer {
                call_id,
                destination,
            } => {
                if self.consultation.is_some() {
                    return Err("Finish or cancel the supervised transfer first".into());
                }
                self.store
                    .transfer(CallId(call_id), &destination)
                    .map_err(error)?;
            }
            Dtmf { call_id, digits } => {
                if digits.len() > 32 {
                    return Err("Send at most 32 keypad digits at a time".into());
                }
                if let Some(id) = call_id {
                    self.store
                        .send_dtmf_to(CallId(id), &digits)
                        .map_err(error)?;
                } else {
                    self.store.send_dtmf(&digits).map_err(error)?;
                }
            }
            BeginSupervisedTransfer {
                call_id,
                destination,
            } => {
                self.begin_consultation(CallId(call_id), &destination)?;
            }
            CompleteSupervisedTransfer { call_id } => {
                complete_consultation(&self.store, &mut self.consultation, CallId(call_id))?;
            }
            CancelSupervisedTransfer { call_id } => {
                self.cancel_consultation(CallId(call_id))?;
            }
            SaveAccount { account: a } => {
                let editing = a.id.as_deref().map(uuid).transpose()?;
                let state = self.store.state();
                let existing = editing
                    .map(|id| {
                        state
                            .profiles
                            .iter()
                            .find(|p| p.id() == id)
                            .ok_or_else(|| "Account no longer exists".to_string())
                    })
                    .transpose()?;
                let meta = self.store.meta();
                let tls = matches!(meta.tls, TlsStatus::Available);
                let reason = meta.tls_unavailable_reason();
                let mut f = existing
                    .map(|p| AccountForm::editing(&p.settings, tls, reason.clone()))
                    .unwrap_or_else(|| AccountForm::new(tls, reason));
                f.username = a.username;
                f.domain = a.domain;
                f.display_name = a.display_name;
                f.auth_username = a.auth_username;
                f.outbound_proxy = a.outbound_proxy;
                f.transport = match a.transport.as_str() {
                    "udp" => StoredTransport::Udp,
                    "tcp" => StoredTransport::Tcp,
                    "tls" => StoredTransport::Tls,
                    _ => return Err("Invalid transport".into()),
                };
                f.srtp = match a.srtp.as_str() {
                    "off" => StoredSrtp::Disabled,
                    "optional" => StoredSrtp::Optional,
                    "mandatory" => StoredSrtp::Mandatory,
                    _ => return Err("Invalid SRTP mode".into()),
                };
                f.expiry = a.expiry;
                f.allow_insecure_srtp = a.allow_insecure_srtp;
                f.enabled = a.enabled;
                f.password = a.password;
                if let Some(reason) = f.save_blocked_reason() {
                    return Err(reason);
                }
                let settings = f.settings(self.ids.new_uuid());
                if let Some(e) = self.store.save_account(
                    &settings,
                    (!f.password.is_empty()).then_some(f.password.as_str()),
                ) {
                    return Err(error(e));
                }
            }
            DeleteAccount { id } => {
                if let Some(e) = self.store.delete_account(uuid(&id)?) {
                    return Err(error(e));
                }
            }
            EnableAccount { id, enabled } => {
                if let Some(e) = self.store.set_account_enabled(enabled, uuid(&id)?) {
                    return Err(error(e));
                }
            }
            HistoryMore => self.history.load_more(&self.store),
            HistoryClear => self.history.clear(&self.store),
            HistoryDelete { id } => self.history.delete(&self.store, id),
            HistoryCall { id } => {
                let entry = self
                    .history
                    .entry(id)
                    .cloned()
                    .ok_or("History entry no longer exists")?;
                if let Some(reason) = self.history.call_back_disabled_reason(&self.store, &entry) {
                    return Err(reason);
                }
                if !self.options.null_audio {
                    crate::services::prepare_microphone()?;
                }
                self.history.call_back(&self.store, &entry);
            }
            ClearMissed => self.store.clear_missed_calls(),
            DismissError => {
                self.error = None;
                self.store.dismiss_error();
                self.audio.dismiss_error();
                self.history.dismiss_error();
            }
            Refresh => {
                self.audio.reload(&self.store, true);
                self.history.reload(&self.store);
                self.notifier.refresh();
            }
            RetryEngine => self.start_engine(),
            Audio { input, output } => {
                let i = self
                    .audio
                    .input_choices()
                    .into_iter()
                    .find(|c| c.id() == input)
                    .ok_or("Unknown input device")?
                    .key;
                let o = self
                    .audio
                    .output_choices()
                    .into_iter()
                    .find(|c| c.id() == output)
                    .ok_or("Unknown output device")?
                    .key;
                self.audio.select_input(&self.store, i);
                self.audio.select_output(&self.store, o);
            }
            Preferences { preferences } => {
                let previous = self
                    .preferences
                    .lock()
                    .unwrap_or_else(|e| e.into_inner())
                    .clone();
                let preferences = dto::Preferences {
                    // Availability has a separate engine-backed command; stale settings cannot undo DND.
                    own_availability: previous.own_availability,
                    show_tray_icon: preferences.show_tray_icon
                        || (!cfg!(target_os = "macos") && preferences.keep_running_in_tray),
                    ..preferences
                };
                if !["system", "light", "dark"].contains(&preferences.theme.as_str())
                    || !["system", "en", "fr"].contains(&preferences.language.as_str())
                {
                    return Err("Invalid preference value".into());
                }
                // Windows/Linux need a visible tray to restore hidden windows; macOS also has Dock reopen.
                if previous.launch_at_login != preferences.launch_at_login {
                    let a = self.app.autolaunch();
                    if preferences.launch_at_login {
                        a.enable()
                    } else {
                        a.disable()
                    }
                    .map_err(|e| e.to_string())?;
                }
                set_language(&preferences.language);
                self.prefs_file.set_string(
                    &self.store.identity().pref_key("tauriPreferences"),
                    &serde_json::to_string(&preferences).map_err(|e| e.to_string())?,
                );
                if let Some(tray) = self.app.tray_by_id("phone") {
                    let _ = tray.set_visible(preferences.show_tray_icon);
                }
                let theme = match preferences.theme.as_str() {
                    "light" => Some(tauri::Theme::Light),
                    "dark" => Some(tauri::Theme::Dark),
                    _ => None,
                };
                self.app.set_theme(theme);
                *self.preferences.lock().unwrap_or_else(|e| e.into_inner()) = preferences;
            }
            SaveContact { contact: c } => {
                let draft = ContactDraft {
                    name: c.name,
                    address: c.address,
                    email: c.email,
                    notes: c.notes,
                };
                if c.id.is_empty() {
                    self.contacts.create(draft).map_err(|e| e.to_string())?;
                } else {
                    self.contacts
                        .update(uuid(&c.id)?, draft)
                        .map_err(|e| e.to_string())?;
                }
            }
            DeleteContact { id } => self
                .contacts
                .delete(uuid(&id)?)
                .map_err(|e| e.to_string())?,
            ContactsImport { csv } => {
                self.contacts.import_csv(&csv).map_err(|e| e.to_string())?;
            }
            View {
                view,
                query,
                active,
                account_id,
            } => {
                if active && !self.active {
                    self.notifier.refresh();
                }
                self.view = view;
                self.query = query;
                self.active = active;
                self.selected_account = account_id.as_deref().map(uuid).transpose()?;
            }
            Quit => {
                crate::request_quit(&self.app);
            }
        }
        Ok(())
    }
}
fn set_language(language: &str) {
    let preferred = dringg_app_platform::locale::os_languages();
    let l = dringg_app_core::i18n::choose_language(
        (language != "system").then_some(language),
        &preferred,
    );
    dringg_app_core::i18n::set_language(l);
}
fn run(
    app: AppHandle,
    tx: mpsc::Sender<Message>,
    rx: mpsc::Receiver<Message>,
    preferences: Arc<Mutex<dto::Preferences>>,
    hosted: crate::hosted::Client,
    hosted_start: crate::hosted::Starter,
) {
    let identity = platform::AppIdentity::new(Some(&app.config().identifier));
    // This independent Tauri identity deliberately cannot modify the existing Swift/GPUI data.
    let base = app
        .path()
        .app_data_dir()
        .unwrap_or_else(|_| std::env::temp_dir().join(app.config().identifier.clone()));
    let prefs_file = Arc::new(FilePreferences::open(&base));
    let mut prefs: dto::Preferences = prefs_file
        .get_string(&identity.pref_key("tauriPreferences"))
        .and_then(|s| serde_json::from_str(&s).ok())
        .unwrap_or_default();
    prefs.launch_at_login = app.autolaunch().is_enabled().unwrap_or(false);
    #[cfg(not(target_os = "macos"))]
    if prefs.keep_running_in_tray {
        prefs.show_tray_icon = true;
    }
    set_language(&prefs.language);
    let theme = match prefs.theme.as_str() {
        "light" => Some(tauri::Theme::Light),
        "dark" => Some(tauri::Theme::Dark),
        _ => None,
    };
    app.set_theme(theme);
    if let Some(tray) = app.tray_by_id("phone") {
        let _ = tray.set_visible(prefs.show_tray_icon);
    }
    *preferences.lock().unwrap_or_else(|e| e.into_inner()) = prefs;
    let ids = Arc::new(RandomIds::new());
    let deferred = Arc::new(DeferredEngine::new());
    let hosted_service = format!("{}.hosted", app.config().identifier);
    let routes = dringg_app_realtime::routing::reservations(prefs_file.get_string(&identity.pref_key("hostedProfileIDs")));
    let gateway = Arc::new(dringg_app_core::engine::gateway::GatewayEngine::new(
        deferred.clone(),
        routes,
    ));
    dringg_app_realtime::routing::install_validator(&gateway);
    let store = Arc::new(Store::new(StoreConfig {
        engine: gateway.clone(),
        clock: Arc::new(LocalClock),
        secrets: Arc::new(NativeSecrets {
            service: identity.credential_service(),
        }),
        prefs: prefs_file.clone(),
        identity: identity.clone(),
    }));
    let changed = tx.clone();
    store.subscribe(Arc::new(move |_, _| {
        let _ = changed.send(Message::Changed);
    }));
    let events = tx.clone();
    store.subscribe_events(Arc::new(move |e| {
        events.send(Message::Event(e.clone())).is_ok()
    }));
    let mut contacts = ContactsModel::new(
        Arc::new(FileContactsRepository::new(base.join("contacts.csv"))),
        ids.clone(),
    );
    let contact_error = contacts.load().err().map(|e| e.to_string());
    #[cfg(target_os = "macos")]
    let migration_error_path = base.join("migration-error.txt");
    #[cfg(target_os = "macos")]
    let migration_error = std::fs::read_to_string(&migration_error_path).ok();
    #[cfg(not(target_os = "macos"))]
    let migration_error: Option<String> = None;
    #[cfg(target_os = "macos")]
    if migration_error.is_some() {
        let _ = std::fs::remove_file(&migration_error_path);
    }
    let native_notifier = Arc::new(NativeNotifier::new(app.clone(), preferences.clone()));
    let mut session = Session {
        app: app.clone(),
        audio: AudioDeviceModel::new(&store),
        history: HistoryModel::new(),
        contacts,
        presence: ContactsPresence::default(),
        view: "dial".into(),
        query: String::new(),
        active: false,
        selected_account: None,
        previous: store.state(),
        notifier: dringg_app_platform::notify::NotificationWorker::start(native_notifier.clone()),
        #[cfg(target_os = "macos")]
        native_notifier,
        ringtone: Ringtone::new(),
        error: migration_error.or(contact_error),
        consultation: None,
        options: EngineOptions::new(identity, Some(base)),
        store,
        deferred,
        gateway,
        prefs_file,
        preferences,
        ids,
        pump: None,
    };
    session.options.null_audio = std::env::var_os("DRINGG_NULL_AUDIO").is_some();
    session.start_engine();
    hosted_start(
        app.clone(),
        hosted_service,
        session.store.clone(),
        tx.clone(),
    );
    #[cfg(not(target_os = "macos"))]
    let paths = dringg_app_platform::network::system_path_source();
    #[cfg(not(target_os = "macos"))]
    let wakes = dringg_app_platform::wake::system_wake_source();
    #[cfg(target_os = "macos")]
    let audio_tx = tx.clone();
    #[cfg(target_os = "macos")]
    let audio_source = crate::macos::start_audio(Box::new(move || {
        let _ = audio_tx.send(Message::AudioChanged);
    }));
    let path_tx = tx.clone();
    let on_path = Box::new(move |p| {
        let _ = path_tx.send(Message::Path(p));
    });
    let on_wake = Box::new(move || {
        let _ = tx.send(Message::Wake);
    });
    #[cfg(target_os = "macos")]
    let sources = crate::macos::start_sources(on_path, on_wake);
    #[cfg(not(target_os = "macos"))]
    {
        paths.start(on_path);
        wakes.start(on_wake);
    }
    let mut network = NetworkCoordinator::new(1.0);
    network.start();
    #[cfg(target_os = "macos")]
    let should_poll_audio = !audio_source.is_available();
    #[cfg(not(target_os = "macos"))]
    let should_poll_audio = true;
    let mut last_audio = Instant::now();
    let mut last_emit = Instant::now();
    session.changed();
    #[cfg(target_os = "macos")]
    crate::macos::set_dock_badge(session.store.state().missed_calls.len());
    let _ = app.emit("dringg://state", session.snapshot());
    #[cfg(target_os = "macos")]
    let mut pending_migration = None;
    loop {
        let mut emit = false;
        match rx.recv_timeout(Duration::from_millis(250)) {
            Ok(Message::HostedRoutes(routes, reply)) => {
                let secrets=NativeSecrets {service:session.store.identity().credential_service()};
                let result=dringg_app_realtime::routing::apply(&session.store,&secrets,&session.gateway,|ids| {
                    let value=serde_json::to_string(ids).map_err(|_|"Hosted routing could not be saved")?;
                    session.prefs_file.try_set_string(&session.store.identity().pref_key("hostedProfileIDs"),&value).map_err(|_|"Hosted routing could not be saved".to_string())
                },routes);
                let _=reply.send(result);
            }
            Ok(Message::Snapshot(reply)) => {
                session.changed();
                let _ = reply.send(Ok(session.snapshot()));
            }
            Ok(Message::Action(action, reply)) => {
                session.error = None;
                session.store.dismiss_error();
                session.history.dismiss_error();
                session.audio.dismiss_error();
                let result = session.act(action).and_then(|()| {
                    if let Some(e) = session
                        .history
                        .error()
                        .or(session.audio.error())
                        .cloned()
                        .or(session.store.state().last_error)
                    {
                        Err(error(e))
                    } else {
                        Ok(())
                    }
                });
                if let Err(e) = &result {
                    session.error = Some(e.clone());
                }
                session.changed();
                let _ = reply.send(result.map(|()| session.snapshot()));
                emit = true;
            }
            #[cfg(target_os = "macos")]
            Ok(Message::ImportMacos(reply)) => {
                session.history.reload(&session.store);
                let snapshot = session.snapshot();
                if !snapshot.accounts.is_empty()
                    || snapshot.history_total > 0
                    || !snapshot.contacts.is_empty()
                    || !snapshot.calls.is_empty()
                {
                    let _ = reply.send(Err(
                        "Import requires an empty Dringg Phone workspace with no calls".into(),
                    ));
                } else {
                    match crate::migration::prepare(&app) {
                        Ok(prepared) => {
                            pending_migration = Some((prepared, reply));
                            break;
                        }
                        Err(e) => {
                            session.error = Some(e.clone());
                            let _ = reply.send(Err(e));
                            emit = true;
                        }
                    }
                }
            }
            Ok(Message::Export(reply)) => {
                let _ = reply.send(session.contacts.export_csv().map_err(|e| e.to_string()));
            }
            #[cfg(target_os = "macos")]
            Ok(Message::AudioChanged) => {
                session.audio.hardware_changed(&session.store);
                emit = true;
            }
            Ok(Message::Changed) => {
                session.changed();
                emit = true;
            }
            Ok(Message::Event(e)) => {
                session.presence.apply(&session.store, &e);
                emit = true;
            }
            Ok(Message::Path(p)) => network.receive_path(&session.store, p, LocalClock.now()),
            Ok(Message::Wake) => network.receive_wake(LocalClock.now()),
            Ok(Message::Shutdown) | Err(mpsc::RecvTimeoutError::Disconnected) => break,
            Err(mpsc::RecvTimeoutError::Timeout) => {}
        }
        network.poll_and_run(&session.store, LocalClock.now());
        if should_poll_audio && last_audio.elapsed() >= Duration::from_secs(3) {
            session.audio.hardware_changed(&session.store);
            last_audio = Instant::now();
            emit = true;
        }
        if last_emit.elapsed() >= Duration::from_secs(1) {
            emit = true;
        }
        if emit {
            let snapshot = session.snapshot();
            let _ = app.emit("dringg://state", &snapshot);
            crate::update_tray(&app, &snapshot);
            last_emit = Instant::now();
        }
    }
    hosted.stop();
    #[cfg(target_os = "macos")]
    {
        sources.stop();
        audio_source.stop();
    }
    #[cfg(not(target_os = "macos"))]
    {
        paths.stop();
        wakes.stop();
    }
    session.ringtone.update(false);
    session.presence.clear(&session.store);
    session.audio.will_shutdown();
    session.store.shutdown();
    #[cfg(target_os = "macos")]
    session.native_notifier.shutdown();
    if let Some(pump) = session.pump.take() {
        pump.join(Duration::from_secs(5));
    }
    drop(session);
    #[cfg(target_os = "macos")]
    {
        if let Some((prepared, reply)) = pending_migration {
            let summary = serde_json::to_value(prepared.summary()).map_err(|e| e.to_string());
            let result = crate::migration::commit(prepared).and(summary);
            if let Err(e) = &result {
                let _ = std::fs::write(&migration_error_path, e);
            }
            let _ = reply.send(result);
            // Give the completed IPC reply time to reach the webview before replacing the process.
            std::thread::sleep(Duration::from_millis(750));
            crate::restart_after_import(&app);
        } else {
            crate::finish_quit(&app);
        }
    }
    #[cfg(not(target_os = "macos"))]
    crate::finish_quit(&app);
}

#[cfg(test)]
mod tests {
    use super::*;
    use dringg_app_core::intents::testkit::Rig;

    fn call(rig: &Rig, id: i32, state: CallState) {
        rig.send(Event::CallState {
            call: CallId(id),
            account: AccountId(7),
            state,
            direction: CallDirection::Outgoing,
            remote_uri: "sip:600@pbx.example".into(),
            sip_status: 200,
            reason: String::new(),
        });
    }

    fn transfer(rig: &Rig, state: TransferState) {
        rig.send(Event::CallTransfer {
            call: CallId(1),
            account: AccountId(7),
            state,
            sip_status: 200,
            reason: String::new(),
        });
    }

    #[test]
    fn call_window_pops_for_each_new_live_call_without_refocusing_on_ticks() {
        let rig = Rig::new();
        let empty = rig.store.state();
        call(&rig, 1, CallState::Incoming);
        let incoming = rig.store.state();
        assert!(has_new_live_call(&empty, &incoming));
        assert!(!has_new_live_call(&incoming, &incoming));
        call(&rig, 1, CallState::Active);
        let connected = rig.store.state();
        assert!(!has_new_live_call(&incoming, &connected));
        call(&rig, 2, CallState::Dialing);
        assert!(has_new_live_call(&connected, &rig.store.state()));
        call(&rig, 2, CallState::Ended);
        assert!(!has_new_live_call(&connected, &rig.store.state()));
    }

    #[test]
    fn consultation_holds_original_uses_its_account_and_cancels_before_first_event() {
        let rig = Rig::new();
        call(&rig, 1, CallState::Active);
        let mut session = None;
        begin_consultation(&rig.store, &mut session, CallId(1), " 601 ").unwrap();
        assert_eq!(
            session.as_ref().unwrap().phase(&rig.store.state()),
            "dialing"
        );
        assert!(begin_consultation(&rig.store, &mut session, CallId(1), "602").is_err());
        cancel_consultation(&rig.store, &mut session, CallId(1)).unwrap();
        assert!(session.is_none());
        assert_eq!(
            rig.engine.calls(),
            ["hold:1:true", "makeCall:7:601", "hangUp:10", "hold:1:false"]
        );
        assert!(!rig.store.state().calls[&CallId(1)].is_locally_held());
    }

    #[test]
    fn failed_consultation_dial_restores_original_and_invalid_destinations_do_not_hold() {
        let rig = Rig::new();
        call(&rig, 1, CallState::Active);
        let mut session = None;
        assert!(begin_consultation(&rig.store, &mut session, CallId(1), "\n").is_err());
        assert!(rig.engine.calls().is_empty());
        rig.engine
            .fail_next("makeCall", EngineError::from_status(6, "dial failed"), 1);
        assert!(begin_consultation(&rig.store, &mut session, CallId(1), "601").is_err());
        assert!(session.is_none());
        assert_eq!(rig.engine.calls(), ["hold:1:true", "hold:1:false"]);
    }

    #[test]
    fn dismissing_failed_consultation_keeps_return_to_caller_available() {
        let rig = Rig::new();
        call(&rig, 1, CallState::Active);
        let mut session = None;
        begin_consultation(&rig.store, &mut session, CallId(1), "601").unwrap();
        call(&rig, 10, CallState::Ended);
        reconcile_consultation(&rig.store, &mut session);
        rig.store.dismiss_call(CallId(10));
        assert_eq!(
            session.as_ref().unwrap().phase(&rig.store.state()),
            "failed"
        );
        cancel_consultation(&rig.store, &mut session, CallId(1)).unwrap();
        assert!(!rig.store.state().calls[&CallId(1)].is_locally_held());
        assert!(!rig.engine.calls().contains(&"hangUp:10".into()));
    }

    #[test]
    fn supervised_completion_requires_answer_and_success_ends_consultation() {
        let rig = Rig::new();
        call(&rig, 1, CallState::Active);
        let mut session = None;
        begin_consultation(&rig.store, &mut session, CallId(1), "601").unwrap();
        call(&rig, 10, CallState::Ringing);
        assert!(complete_consultation(&rig.store, &mut session, CallId(1)).is_err());
        call(&rig, 10, CallState::Active);
        assert_eq!(session.as_ref().unwrap().phase(&rig.store.state()), "ready");
        complete_consultation(&rig.store, &mut session, CallId(1)).unwrap();
        assert!(complete_consultation(&rig.store, &mut session, CallId(1)).is_err());
        assert!(cancel_consultation(&rig.store, &mut session, CallId(1)).is_err());
        assert_eq!(
            session.as_ref().unwrap().phase(&rig.store.state()),
            "transferring"
        );
        transfer(&rig, TransferState::Requested);
        transfer(&rig, TransferState::Succeeded);
        assert!(reconcile_consultation(&rig.store, &mut session).is_none());
        assert!(session.is_none());
        assert_eq!(
            rig.engine.calls(),
            [
                "hold:1:true",
                "makeCall:7:601",
                "transferAttended:1:10",
                "hangUp:10"
            ]
        );
    }

    #[test]
    fn failed_transfer_keeps_both_legs_for_return_and_unknown_outcome_keeps_consultation() {
        let rig = Rig::new();
        call(&rig, 1, CallState::Active);
        let mut session = None;
        begin_consultation(&rig.store, &mut session, CallId(1), "601").unwrap();
        call(&rig, 10, CallState::Active);
        complete_consultation(&rig.store, &mut session, CallId(1)).unwrap();
        transfer(&rig, TransferState::Requested);
        transfer(&rig, TransferState::Failed);
        reconcile_consultation(&rig.store, &mut session);
        assert_eq!(
            session.as_ref().unwrap().phase(&rig.store.state()),
            "failed"
        );
        assert!(!rig
            .engine
            .calls()
            .iter()
            .any(|entry| entry.starts_with("hangUp")));
        cancel_consultation(&rig.store, &mut session, CallId(1)).unwrap();
        assert!(session.is_none());

        let rig = Rig::new();
        call(&rig, 1, CallState::Active);
        let mut session = None;
        begin_consultation(&rig.store, &mut session, CallId(1), "601").unwrap();
        call(&rig, 10, CallState::Active);
        complete_consultation(&rig.store, &mut session, CallId(1)).unwrap();
        transfer(&rig, TransferState::Requested);
        transfer(&rig, TransferState::Accepted);
        call(&rig, 1, CallState::Ended);
        reconcile_consultation(&rig.store, &mut session);
        assert!(session.is_none());
        assert!(!rig
            .engine
            .calls()
            .iter()
            .any(|entry| entry.starts_with("hangUp")));
    }

    #[test]
    fn history_preserves_long_copy_uri_and_separates_safe_display_name() {
        let uri = format!("sip:{}@pbx.example;transport=tls", "alice".repeat(20));
        let mut entry = HistoryEntry {
            id: 1,
            direction: CallDirection::Incoming,
            answered: true,
            missed: false,
            srtp: true,
            end_sip_status: 200,
            started_at: Some(Timestamp(1_700_000_000_123)),
            answered_at: None,
            ended_at: None,
            duration_secs: 12.0,
            remote_uri: uri.clone(),
            remote_display: "Alice\u{202e}".into(),
            account_uuid: Some(Uuid(1)),
            account_label: "1001@pbx.example".into(),
            end_reason: String::new(),
            codec: "opus".into(),
        };
        let projected = history_entry(&entry);
        assert!(uri.len() > 64);
        assert_eq!(
            projected.remote, uri,
            "Copy must receive the complete SIP URI"
        );
        let json = serde_json::to_value(projected).unwrap();
        assert_eq!(json["displayName"], "Alice");
        assert_eq!(json["timestamp"], 1_700_000_000_i64);
        entry.remote_display.clear();
        assert!(serde_json::to_value(history_entry(&entry))
            .unwrap()
            .get("displayName")
            .is_none());
    }
}
