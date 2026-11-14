use super::*;

/// Progress of a blind transfer we started on a call, folded from `Event::CallTransfer` by the reducer.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct TransferProgress {
    pub phase: TransferPhase,
    /// SIP status of the last event (0 = none yet, or no final status for a failure).
    pub sip_status: i32,
    pub reason: String,
    /// The user dismissed the failure / outcome-unknown message.
    pub message_dismissed: bool,
}

/// Forward-only (`Progress` may repeat); `Succeeded`, `Failed` and `OutcomeUnknown` are final.
#[derive(Clone, Copy, Debug, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub enum TransferPhase {
    Requested = 1,
    Accepted,
    Progress,
    Succeeded,
    Failed,
    /// The call ended after the transfer was requested/accepted but before the core reported a final state. The core
    /// documents this as UNKNOWN (the transferee proceeds on its own, RFC 3515): never shown as a failure.
    OutcomeUnknown,
}

impl TransferPhase {
    pub fn from_state(s: TransferState) -> Option<TransferPhase> {
        match s {
            TransferState::Requested => Some(Self::Requested),
            TransferState::Accepted => Some(Self::Accepted),
            TransferState::Progress => Some(Self::Progress),
            TransferState::Succeeded => Some(Self::Succeeded),
            TransferState::Failed => Some(Self::Failed),
            TransferState::NotATransfer | TransferState::Unknown(_) => None,
        }
    }
}

impl TransferProgress {
    pub fn new(phase: TransferPhase) -> Self {
        TransferProgress { phase, sip_status: 0, reason: String::new(), message_dismissed: false }
    }
    pub fn with(phase: TransferPhase, sip_status: i32, reason: &str) -> Self {
        TransferProgress { phase, sip_status, reason: reason.to_string(), message_dismissed: false }
    }
    /// Still waiting for the outcome (no final state yet).
    pub fn is_in_progress(&self) -> bool {
        self.phase < TransferPhase::Succeeded
    }
}

/// One call as the state holds it.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct CallInfo {
    pub id: CallId,
    pub account: Option<AccountId>,
    pub direction: CallDirection,
    pub remote_uri: String,
    pub state: CallState,
    pub media: MediaState,
    pub codec: String,
    pub srtp_active: bool,
    /// Hold/mute as requested by the user through the intents (the core reports hold via `media`).
    pub hold_requested: bool,
    pub mute_requested: bool,
    /// Set when the call first becomes ACTIVE.
    pub start_time: Option<Timestamp>,
    pub end_time: Option<Timestamp>,
    pub sip_status: i32,
    pub reason: String,
    /// Monotonic creation order, for stable listing.
    pub sequence: u64,
    /// The user answered or declined this call (so its end is not a missed call).
    pub user_handled: bool,
    pub transfer: Option<TransferProgress>,
}

impl CallInfo {
    pub fn is_ended(&self) -> bool {
        self.state == CallState::Ended
    }
    pub fn was_connected(&self) -> bool {
        self.start_time.is_some()
    }
    pub fn is_locally_held(&self) -> bool {
        self.media == MediaState::LocalHold || self.hold_requested
    }
    /// Connected duration in seconds; frozen at `end_time` once ended.
    pub fn duration_secs(&self, now: Timestamp) -> Option<f64> {
        let s = self.start_time?;
        Some(self.end_time.unwrap_or(now).secs_since(s).max(0.0))
    }
}
