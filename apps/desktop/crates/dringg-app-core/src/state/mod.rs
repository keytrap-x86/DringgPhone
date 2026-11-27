//! Everything the views read. A pure value type: [`crate::reducer::reduce`] and the user-flag helpers are the only
//! writers. No passwords, ever.

use crate::domain::*;
use crate::engine::MAX_CALLS;
use crate::platform::NetworkStatus;
use std::collections::{BTreeMap, BTreeSet};

/// Account configuration minus the password. The state never retains secrets.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct AccountSummary {
    pub display_name: Option<String>,
    pub username: String,
    pub domain: String,
    pub auth_username: Option<String>,
    pub outbound_proxy: Option<String>,
    pub transport: Transport,
    pub srtp: SrtpMode,
    pub registration_expiry_seconds: u32,
    pub srtp_allow_insecure_signaling: bool,
}

impl AccountSummary {
    pub fn from_config(c: &AccountConfiguration) -> Self {
        AccountSummary {
            display_name: c.display_name.clone(),
            username: c.username.clone(),
            domain: c.domain.clone(),
            auth_username: c.auth_username.clone(),
            outbound_proxy: c.outbound_proxy.clone(),
            transport: c.transport,
            srtp: c.srtp,
            registration_expiry_seconds: c.registration_expiry_seconds,
            srtp_allow_insecure_signaling: c.srtp_allow_insecure_signaling,
        }
    }
    /// "user@domain", or the display name when set.
    pub fn title(&self) -> String {
        match &self.display_name {
            Some(n) if !n.is_empty() => n.clone(),
            _ => format!("{}@{}", self.username, self.domain),
        }
    }
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct AccountState {
    pub id: AccountId,
    /// `None` until `add_account` returned (events may arrive earlier) or when the id is unknown to the app.
    pub config: Option<AccountSummary>,
    pub registration: RegistrationState,
    pub last_sip_status: i32,
    pub last_reason: String,
}

impl AccountState {
    pub fn new(id: AccountId) -> Self {
        AccountState { id, config: None, registration: RegistrationState::Unregistered, last_sip_status: 0, last_reason: String::new() }
    }
}

/// An incoming call that ended while it was ringing without the user answering or declining it.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct MissedCall {
    pub id: CallId,
    pub account: Option<AccountId>,
    pub remote_uri: String,
    pub time: Timestamp,
}

/// A saved account (non-secret settings) and its link to the running engine.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct AccountProfile {
    pub settings: StoredAccount,
    /// `None` while the account is not known to the engine (password required, engine error, engine not running).
    pub engine_id: Option<AccountId>,
    /// The password was saved but the secret store has no usable item: the user must enter it again.
    pub password_required: bool,
    /// Why the account could not be handed to the engine, if that failed.
    pub engine_error: Option<String>,
}

impl AccountProfile {
    pub fn new(settings: StoredAccount) -> Self {
        AccountProfile { settings, engine_id: None, password_required: false, engine_error: None }
    }
    pub fn with_engine(settings: StoredAccount, id: AccountId) -> Self {
        AccountProfile { engine_id: Some(id), ..Self::new(settings) }
    }
    pub fn id(&self) -> Uuid {
        self.settings.id
    }
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum EngineStatus {
    Starting,
    Running,
    Failed(PresentableError),
    Stopped,
}

/// State of the sound device as the core last reported it (`Event::AudioState`).
///
/// Design: `Closed` and "never reported" are the same (`Idle`); the notice shown to the user is derived from this
/// together with the live calls (see `presentation::audio_notice`), so a stale `Failed` never shows without a call.
#[derive(Clone, Debug, PartialEq, Eq, Default)]
pub enum AudioStatus {
    #[default]
    Idle,
    Opening,
    Open,
    Failed { reason: String },
    /// `AppControlled` audio session only (mobile; the desktop app never sets it): a call needs the device but the
    /// session is not active yet. Shown like `Opening`.
    WaitingForSession,
}

/// Everything the views read.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct AppState {
    pub accounts: BTreeMap<AccountId, AccountState>,
    pub calls: BTreeMap<CallId, CallInfo>,
    pub engine: EngineStatus,
    pub last_error: Option<PresentableError>,
    /// Whether the machine has a usable network path (`Online` until a path report says otherwise).
    pub network: NetworkStatus,
    /// Saved accounts in creation order. Never holds passwords.
    pub profiles: Vec<AccountProfile>,
    /// Missed incoming calls not yet seen by the user (badge). Capped; cleared when the Calls view is shown.
    pub missed_calls: Vec<MissedCall>,
    /// Accounts removed by the user; late registration events for them are ignored.
    pub(crate) removed_accounts: BTreeSet<AccountId>,
    pub(crate) next_sequence: u64,
    /// The call connected to the sound device (the core's "focused" call, see "Multiple calls and audio focus" in
    /// dringg.h), derived by the reducer from the media events: a call takes the focus when its media becomes ACTIVE
    /// from nothing or from local hold. Cleared when that call ends and never moves by itself.
    pub audio_focus: Option<CallId>,
    /// State of the sound device (opening/open/failed/closed).
    pub audio: AudioStatus,
    /// Bumped by `Event::AudioDevicesChanged`; the audio device model reloads its list when it changes.
    pub audio_devices_revision: u64,
    /// Bumped by `Event::HistoryChanged`; the history model re-reads the pages it shows when it changes.
    pub history_revision: u64,
    /// Invalidation survives coalesced UI updates, including offline -> online within one frame.
    pub presence_revision: u64,
}

impl Default for AppState {
    fn default() -> Self {
        AppState {
            accounts: BTreeMap::new(),
            calls: BTreeMap::new(),
            engine: EngineStatus::Starting,
            last_error: None,
            network: NetworkStatus::Online,
            profiles: Vec::new(),
            missed_calls: Vec::new(),
            removed_accounts: BTreeSet::new(),
            next_sequence: 0,
            audio_focus: None,
            audio: AudioStatus::Idle,
            audio_devices_revision: 0,
            history_revision: 0,
            presence_revision: 0,
        }
    }
}

impl AppState {
    /// Registration-state changes keep an identity; removal/replacement must invalidate proof caches.
    pub fn native_account_identities_changed(&self, other: &Self) -> bool {
        self.accounts.len() != other.accounts.len() || self.accounts.iter().any(|(id, account)| {
            other.accounts.get(id).is_none_or(|next| account.config != next.config)
        })
    }
    pub const MISSED_CALL_LIMIT: usize = 99;

    pub fn new() -> Self {
        Self::default()
    }

    /// Accounts in id order (ids are assigned increasingly by the core).
    pub fn account_list(&self) -> Vec<&AccountState> {
        self.accounts.values().collect()
    }

    /// Profiles that can place calls right now: known to the engine and registered.
    pub fn dialable_profiles(&self) -> Vec<&AccountProfile> {
        self.profiles
            .iter()
            .filter(|p| p.engine_id.and_then(|id| self.accounts.get(&id)).map(|a| a.registration) == Some(RegistrationState::Registered))
            .collect()
    }

    pub fn registration_of(&self, p: &AccountProfile) -> Option<&AccountState> {
        p.engine_id.and_then(|id| self.accounts.get(&id))
    }

    /// Calls in creation order.
    pub fn call_list(&self) -> Vec<&CallInfo> {
        let mut v: Vec<&CallInfo> = self.calls.values().collect();
        v.sort_by_key(|c| c.sequence);
        v
    }

    /// Calls that are not ended (they count against the core's limit of `MAX_CALLS`).
    pub fn live_calls(&self) -> Vec<&CallInfo> {
        self.call_list().into_iter().filter(|c| !c.is_ended()).collect()
    }

    pub fn can_place_call(&self) -> bool {
        self.live_calls().len() < MAX_CALLS
    }

    /// The call currently chosen as audio focus, if it is still live. It may be on hold (the user held it).
    pub fn audio_focus_call(&self) -> Option<&CallInfo> {
        let c = self.calls.get(&self.audio_focus?)?;
        (!c.is_ended()).then_some(c)
    }

    /// True when this call is the focused call AND its media flows: it is what the speaker and microphone are connected to.
    pub fn is_on_speaker(&self, c: &CallInfo) -> bool {
        self.audio_focus == Some(c.id) && c.state == CallState::Active && c.media == MediaState::Active
    }

    /// True when some live call is connected to the sound device.
    pub fn has_call_on_speaker(&self) -> bool {
        self.audio_focus_call().map(|c| self.is_on_speaker(c)).unwrap_or(false)
    }

    /// The call the UI should concentrate on: an incoming call first, then the call on the speaker, then a live call that
    /// is not held, then any other live call (oldest first); if all calls ended, the most recently created one.
    pub fn focused_call(&self) -> Option<&CallInfo> {
        let live = self.live_calls();
        if let Some(c) = live.iter().find(|c| c.state == CallState::Incoming) {
            return Some(c);
        }
        if let Some(c) = self.audio_focus_call() {
            if self.is_on_speaker(c) {
                return Some(c);
            }
        }
        if let Some(c) = live
            .iter()
            .find(|c| c.state == CallState::Active && !c.is_locally_held() && c.media != MediaState::RemoteHold)
        {
            return Some(c);
        }
        if let Some(c) = live.first() {
            return Some(c);
        }
        self.call_list().last().copied()
    }

    // ---- user-requested flags and bookkeeping (not events) ----

    /// Records the config of an account after `add_account` returned its id.
    pub fn account_added(&mut self, id: AccountId, config: AccountSummary) {
        self.removed_accounts.remove(&id);
        self.accounts.entry(id).or_insert_with(|| AccountState::new(id)).config = Some(config);
    }

    pub fn account_removed(&mut self, id: AccountId) {
        self.accounts.remove(&id);
        self.removed_accounts.insert(id);
    }

    /// Inserts or replaces a profile, keeping its position.
    pub fn profile_upserted(&mut self, p: AccountProfile) {
        match self.profiles.iter().position(|x| x.id() == p.id()) {
            Some(i) => self.profiles[i] = p,
            None => self.profiles.push(p),
        }
    }
    pub fn profile_removed(&mut self, id: Uuid) {
        self.profiles.retain(|p| p.id() != id);
    }
    pub fn set_network(&mut self, s: NetworkStatus) {
        self.network = s;
    }
    pub fn set_hold_requested(&mut self, id: CallId, on: bool) {
        if let Some(c) = self.calls.get_mut(&id) {
            c.hold_requested = on;
        }
    }
    pub fn set_mute_requested(&mut self, id: CallId, on: bool) {
        if let Some(c) = self.calls.get_mut(&id) {
            c.mute_requested = on;
        }
    }
    /// The user answered or declined this ringing call: its end is not a missed call.
    pub fn mark_user_handled(&mut self, id: CallId) {
        if let Some(c) = self.calls.get_mut(&id) {
            c.user_handled = true;
        }
    }
    pub fn clear_missed_calls(&mut self) {
        self.missed_calls.clear();
    }
    /// The user asked the core to move the focus to this live call (`set_hold(false)` succeeded).
    pub fn set_audio_focus(&mut self, id: CallId) {
        if self.calls.get(&id).map(|c| !c.is_ended()).unwrap_or(false) {
            self.audio_focus = Some(id);
        }
    }
    pub fn dismiss_call(&mut self, id: CallId) {
        if self.calls.get(&id).map(|c| c.is_ended()).unwrap_or(false) {
            self.calls.remove(&id);
        }
    }
    /// The user dismissed the failure / outcome-unknown message of this call's transfer.
    pub fn dismiss_transfer_message(&mut self, id: CallId) {
        if let Some(t) = self.calls.get_mut(&id).and_then(|c| c.transfer.as_mut()) {
            if matches!(t.phase, TransferPhase::Failed | TransferPhase::OutcomeUnknown) {
                t.message_dismissed = true;
            }
        }
    }
}
