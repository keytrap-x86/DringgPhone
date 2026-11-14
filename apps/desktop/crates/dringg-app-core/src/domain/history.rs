use super::*;

/// One row of the call history, recorded by the core when a call ends.
#[derive(Clone, Debug, PartialEq)]
pub struct HistoryEntry {
    /// Increasing, never reused.
    pub id: i64,
    pub direction: CallDirection,
    /// The call became ACTIVE.
    pub answered: bool,
    /// An incoming call never answered that the user did not decline. The core INFERS "declined" from an end status of
    /// 480, 486, 600 or 603; any other end status counts as missed.
    pub missed: bool,
    pub srtp: bool,
    pub end_sip_status: i32,
    pub started_at: Option<Timestamp>,
    pub answered_at: Option<Timestamp>,
    pub ended_at: Option<Timestamp>,
    /// Talk time in seconds; 0 if never answered.
    pub duration_secs: f64,
    pub remote_uri: String,
    pub remote_display: String,
    pub account_uuid: Option<Uuid>,
    /// "user@domain" of the live account at call time.
    pub account_label: String,
    pub end_reason: String,
    pub codec: String,
}
