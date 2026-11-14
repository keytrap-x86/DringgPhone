//! How a state is shown: colour + icon + text, never colour alone (spec 1.3, 5.2). Ported from `StatePresentation.swift`
//! (call state table of spec section 8).

use super::registration::CallEndReason;
use crate::design::{color, ColorToken};
use crate::domain::*;

/// Semantic icon names; the GUI maps them to its icon set.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum Icon {
    Phone,
    PhoneFilled,
    PhoneDown,
    PhoneDownFilled,
    PhoneIncoming,
    PhoneOutgoing,
    PhoneForwarded,
    CheckCircleFilled,
    WarningFilled,
    QuestionCircle,
    WifiOff,
    WifiWarning,
    Pause,
    MicOff,
    SpeakerOff,
    Lock,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum StateIcon {
    Static(Icon),
    Spinner,
    /// The icon with the ring pulse (static under reduced motion).
    Ringing(Icon),
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct StatePresentation {
    pub color: ColorToken,
    pub icon: StateIcon,
    pub text: String,
    /// Tooltip text.
    pub detail: Option<String>,
}

impl StatePresentation {
    pub fn new(color: ColorToken, icon: StateIcon, text: impl Into<String>, detail: Option<String>) -> Self {
        StatePresentation { color, icon, text: text.into(), detail }
    }
}

/// Inputs for the call-state table of spec section 8.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct CallPresentationInput {
    pub state: CallState,
    pub media: MediaState,
    pub direction: CallDirection,
    pub muted: bool,
    pub sip_status: i32,
    pub reason: String,
    /// True once the call reached ACTIVE (distinguishes "Missed call" from a normal end).
    pub was_connected: bool,
    /// Our blind transfer succeeded: the call ended because it was handed over.
    pub transferred: bool,
}

impl CallPresentationInput {
    pub fn new(state: CallState) -> Self {
        CallPresentationInput {
            state,
            media: MediaState::Inactive,
            direction: CallDirection::Outgoing,
            muted: false,
            sip_status: 0,
            reason: String::new(),
            was_connected: false,
            transferred: false,
        }
    }
}

impl CallInfo {
    pub fn presentation_input(&self) -> CallPresentationInput {
        CallPresentationInput {
            state: self.state,
            media: self.media,
            direction: self.direction,
            muted: self.mute_requested,
            sip_status: self.sip_status,
            reason: self.reason.clone(),
            was_connected: self.was_connected(),
            transferred: self.transfer.as_ref().map(|t| t.phase == TransferPhase::Succeeded).unwrap_or(false),
        }
    }
}

pub fn call_presentation(i: &CallPresentationInput) -> StatePresentation {
    use StateIcon::*;
    fn sp(c: ColorToken, i: StateIcon, t: impl Into<String>, d: Option<String>) -> StatePresentation {
        StatePresentation::new(c, i, t, d)
    }
    match i.state {
        CallState::Idle => sp(color::STATE_ENDED, Static(Icon::Phone), "Idle", None),
        CallState::Dialing => sp(color::STATE_WARN, Spinner, "Calling\u{2026}", None),
        CallState::Ringing => sp(color::STATE_WARN, Ringing(Icon::PhoneFilled), "Ringing\u{2026}", None),
        CallState::Incoming => sp(color::STATE_INCOMING, Ringing(Icon::PhoneIncoming), "Incoming call", None),
        CallState::Connecting => sp(color::STATE_WARN, Spinner, "Connecting\u{2026}", None),
        CallState::Active => match i.media {
            MediaState::LocalHold => sp(color::STATE_WARN, Static(Icon::Pause), "On hold", None),
            MediaState::RemoteHold => sp(color::STATE_WARN, Static(Icon::Pause), "Held by remote", None),
            MediaState::Error => {
                let r = super::text::sanitize(&i.reason, 120);
                let d = (!r.is_empty()).then_some(r);
                sp(color::STATE_ERROR, Static(Icon::WarningFilled), "No audio", d)
            }
            _ if i.muted => sp(color::STATE_WARN, Static(Icon::MicOff), "Muted", None),
            _ => sp(color::STATE_OK, Static(Icon::PhoneFilled), "Connected", None),
        },
        CallState::Ended => {
            if i.transferred {
                return sp(color::STATE_ENDED, Static(Icon::PhoneForwarded), "Transferred", None);
            }
            if !i.was_connected && i.direction == CallDirection::Incoming {
                return sp(color::STATE_ERROR, Static(Icon::PhoneIncoming), "Missed call", None);
            }
            if CallEndReason::is_connection_lost(i.sip_status, &i.reason) {
                return sp(color::STATE_ERROR, Static(Icon::WifiWarning), "Call ended \u{2014} connection lost", None);
            }
            match i.sip_status {
                486 => sp(color::STATE_ENDED, Static(Icon::PhoneDownFilled), "Busy", None),
                600 | 603 => sp(color::STATE_ENDED, Static(Icon::PhoneDownFilled), "Declined", None),
                // request terminated: the caller cancelled, a normal end
                487 => sp(color::STATE_ENDED, Static(Icon::PhoneDownFilled), "Call ended", None),
                s if s >= 400 => {
                    let reason = super::text::sanitize(&i.reason, 80); // remote text: untrusted
                    let t = format!("Failed: {s}{}", if reason.is_empty() { String::new() } else { format!(" {reason}") });
                    sp(color::STATE_ERROR, Static(Icon::WarningFilled), t, None)
                }
                _ => sp(color::STATE_ENDED, Static(Icon::PhoneDownFilled), "Call ended", None),
            }
        }
        CallState::Unknown(_) => sp(color::STATE_ENDED, Static(Icon::QuestionCircle), "Unknown", None),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn p(i: CallPresentationInput) -> StatePresentation {
        call_presentation(&i)
    }
    fn inp(state: CallState) -> CallPresentationInput {
        CallPresentationInput::new(state)
    }

    // From PresentationTests.testCallStateTable.
    #[test]
    fn call_state_table() {
        use CallState::*;
        let active = |m| CallPresentationInput { media: m, ..inp(Active) };
        assert_eq!(p(inp(Dialing)).text, "Calling\u{2026}");
        assert_eq!(p(inp(Ringing)).text, "Ringing\u{2026}");
        assert_eq!(p(inp(Incoming)).color, color::STATE_INCOMING);
        assert_eq!(p(active(MediaState::Active)).text, "Connected");
        assert_eq!(p(active(MediaState::Active)).color, color::STATE_OK);
        assert_eq!(p(CallPresentationInput { muted: true, ..active(MediaState::Active) }).text, "Muted");
        assert_eq!(p(active(MediaState::LocalHold)).text, "On hold");
        assert_eq!(p(active(MediaState::RemoteHold)).text, "Held by remote");
        assert_eq!(p(active(MediaState::Error)).color, color::STATE_ERROR);
        assert_eq!(p(CallPresentationInput { sip_status: 486, ..inp(Ended) }).text, "Busy");
        assert_eq!(p(CallPresentationInput { sip_status: 603, ..inp(Ended) }).text, "Declined");
        assert_eq!(p(CallPresentationInput { sip_status: 404, reason: "Not Found".into(), ..inp(Ended) }).text, "Failed: 404 Not Found");
        assert_eq!(p(CallPresentationInput { direction: CallDirection::Incoming, ..inp(Ended) }).text, "Missed call");
        assert_eq!(p(CallPresentationInput { direction: CallDirection::Incoming, was_connected: true, ..inp(Ended) }).text, "Call ended");
        assert_eq!(p(CallPresentationInput { sip_status: 200, was_connected: true, ..inp(Ended) }).color, color::STATE_ENDED);
    }

    #[test]
    fn remote_reasons_are_sanitised() {
        let t = p(CallPresentationInput { sip_status: 500, reason: "Bad\u{202E}\u{7}\nthing".into(), ..inp(CallState::Ended) }).text;
        assert_eq!(t, "Failed: 500 Bad thing");
        let d = p(CallPresentationInput { media: MediaState::Error, reason: "x\u{202E}y".into(), ..inp(CallState::Active) }).detail;
        assert_eq!(d.as_deref(), Some("xy"));
    }

    #[test]
    fn remaining_states_and_unknown_values() {
        use CallState::*;
        assert_eq!(p(inp(Idle)).text, "Idle");
        assert_eq!(p(inp(Connecting)).text, "Connecting\u{2026}");
        assert_eq!(p(inp(Unknown(99))).text, "Unknown");
        assert_eq!(p(CallPresentationInput { media: MediaState::Unknown(9), ..inp(Active) }).text, "Connected");
        assert_eq!(p(CallPresentationInput { media: MediaState::Error, reason: "boom".into(), ..inp(Active) }).detail.as_deref(), Some("boom"));
        assert_eq!(p(CallPresentationInput { transferred: true, ..inp(Ended) }).text, "Transferred");
        assert_eq!(p(CallPresentationInput { sip_status: 487, ..inp(Ended) }).text, "Call ended");
        assert_eq!(p(CallPresentationInput { sip_status: 600, ..inp(Ended) }).text, "Declined");
    }

    // From NetworkTests.testMediaGuardEndIsConnectionLost / testOtherEndsAreUnchanged.
    #[test]
    fn media_guard_end_is_connection_lost() {
        let lost = CallPresentationInput { sip_status: 408, reason: "no media after network change".into(), was_connected: true, ..inp(CallState::Ended) };
        assert_eq!(p(lost.clone()).text, "Call ended \u{2014} connection lost");
        assert_eq!(p(lost).color, color::STATE_ERROR);
        let plain408 = CallPresentationInput { sip_status: 408, reason: "Request Timeout".into(), was_connected: true, ..inp(CallState::Ended) };
        assert_eq!(p(plain408).text, "Failed: 408 Request Timeout");
        let a = CallPresentationInput { sip_status: 200, was_connected: true, ..inp(CallState::Ended) };
        assert_eq!(p(a).text, "Call ended");
    }
}
