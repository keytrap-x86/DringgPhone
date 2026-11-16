use super::*;

/// An event of the core. Events may arrive BEFORE the call that creates their subject returns, and
/// `CallMedia` ACTIVE may arrive BEFORE `CallState` ACTIVE: the reducer tolerates both.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Event {
    Presence { subscription: PresenceId, account: AccountId, state: PresenceState, remote_uri: String, sip_status: i32, reason: String },
    Registration { account: AccountId, state: RegistrationState, sip_status: i32, reason: String },
    CallState {
        call: CallId,
        account: AccountId,
        state: CallState,
        direction: CallDirection,
        remote_uri: String,
        sip_status: i32,
        reason: String,
    },
    CallMedia { call: CallId, state: MediaState, srtp_active: bool, codec: String },
    Dtmf { call: CallId, digit: char },
    /// The audio device list or the effective devices changed; re-read the list.
    AudioDevicesChanged,
    /// Progress of a transfer we started.
    CallTransfer { account: AccountId, call: CallId, state: TransferState, sip_status: i32, reason: String },
    /// Call history rows were added or deleted; re-read the pages you display.
    HistoryChanged,
    /// State of the sound device (`DG_EVENT_AUDIO_STATE`). `reason` says why when `Failed`.
    AudioState { state: AudioState, reason: String },
    /// Event type from a newer core.
    Unknown { type_id: i32 },
}

/// Remote availability supplied by the server; absence or failure is Unknown, never Offline.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum PresenceState {
    #[default]
    Unknown,
    Available,
    Busy,
    Away,
    Offline,
}

impl PresenceState {
    pub fn from_raw(raw: i32) -> Self {
        match raw { 1 => Self::Available, 2 => Self::Busy, 3 => Self::Away, 4 => Self::Offline, _ => Self::Unknown }
    }
}
