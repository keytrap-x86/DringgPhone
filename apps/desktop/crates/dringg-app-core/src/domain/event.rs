use super::*;

/// An event of the core. Events may arrive BEFORE the call that creates their subject returns, and
/// `CallMedia` ACTIVE may arrive BEFORE `CallState` ACTIVE: the reducer tolerates both.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Event {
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
