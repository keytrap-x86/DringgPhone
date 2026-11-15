//! How the progress of a blind transfer is shown on a call card or row. Ported from `TransferPresentation.swift`,
//! extended with the "outcome unknown" case (dringg.h `dg_call_transfer`): after ACCEPTED a call may simply end with
//! no final transfer state, and that must never read as a failure.

use super::text::sanitize;
use crate::i18n::{t, Msg};
use crate::tr;
use crate::domain::{TransferPhase, TransferProgress};

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum TransferKind {
    InProgress,
    Succeeded,
    Failed,
    /// The call ended after the transfer was requested/accepted without a final state. Neutral, not an error.
    OutcomeUnknown,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct TransferPresentation {
    pub kind: TransferKind,
    pub text: String,
    /// Longer explanation (tooltip) where the short text needs one.
    pub detail: Option<String>,
}

impl TransferPresentation {
    /// Failures and unknown outcomes can be dismissed (the user may also just retry a failure).
    pub fn is_dismissible(&self) -> bool {
        matches!(self.kind, TransferKind::Failed | TransferKind::OutcomeUnknown)
    }

    pub fn outcome_unknown_text() -> String {
        t(Msg::TransferOutcomeUnknown)
    }
    pub fn outcome_unknown_detail() -> String {
        t(Msg::TransferOutcomeUnknownDetail)
    }

    fn new(kind: TransferKind, text: impl Into<String>) -> Self {
        TransferPresentation { kind, text: text.into(), detail: None }
    }

    /// `None` when no transfer was started, or when the failure / unknown-outcome message was dismissed.
    pub fn make(progress: Option<&TransferProgress>) -> Option<TransferPresentation> {
        let p = progress?;
        use TransferKind::*;
        Some(match p.phase {
            TransferPhase::Requested => Self::new(InProgress, t(Msg::TransferRequested)),
            TransferPhase::Accepted => Self::new(InProgress, t(Msg::TransferAccepted)),
            TransferPhase::Progress => match p.sip_status {
                100 => Self::new(InProgress, t(Msg::TransferringTrying)),
                180 | 183 => Self::new(InProgress, t(Msg::TransferringRinging)),
                0 => Self::new(InProgress, t(Msg::Transferring)),
                s => Self::new(InProgress, tr!(Msg::TransferringStatus, status = s)),
            },
            TransferPhase::Succeeded => Self::new(Succeeded, t(Msg::CallTransferred)),
            TransferPhase::Failed => {
                if p.message_dismissed {
                    return None;
                }
                Self::new(Failed, Self::failure_text(p.sip_status, &p.reason))
            }
            TransferPhase::OutcomeUnknown => {
                if p.message_dismissed {
                    return None;
                }
                TransferPresentation {
                    kind: OutcomeUnknown,
                    text: Self::outcome_unknown_text(),
                    detail: Some(Self::outcome_unknown_detail()),
                }
            }
        })
    }

    /// "Transfer failed (486 Busy Here)". The reason comes from the network, so it is sanitised and shortened.
    pub fn failure_text(status: i32, reason: &str) -> String {
        let r = sanitize(reason, 80);
        let inner = if status > 0 {
            format!("{status}{}", if r.is_empty() { String::new() } else { format!(" {r}") })
        } else {
            r
        };
        if inner.is_empty() {
            t(Msg::TransferFailed)
        } else {
            tr!(Msg::TransferFailedDetail, detail = inner)
        }
    }

    /// A new transfer can be started: nothing is in flight. (The core also refuses a second one.)
    pub fn can_start(t: Option<&TransferProgress>) -> bool {
        !t.map(|t| t.is_in_progress()).unwrap_or(false)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use TransferPhase::*;

    fn p(phase: TransferPhase, status: i32, reason: &str, dismissed: bool) -> Option<TransferPresentation> {
        TransferPresentation::make(Some(&TransferProgress { phase, sip_status: status, reason: reason.into(), message_dismissed: dismissed }))
    }
    fn text(phase: TransferPhase, status: i32) -> String {
        p(phase, status, "", false).unwrap().text
    }

    // From TransferTests.TransferPresentationTests.testStateMapping.
    #[test]
    fn state_mapping() {
        assert_eq!(TransferPresentation::make(None), None);
        assert_eq!(text(Requested, 0), "Transfer requested\u{2026}");
        assert_eq!(text(Accepted, 202), "Transfer accepted\u{2026}");
        assert_eq!(text(Progress, 100), "Transferring: trying\u{2026}");
        assert_eq!(text(Progress, 180), "Transferring: ringing\u{2026}");
        assert_eq!(text(Progress, 183), "Transferring: ringing\u{2026}");
        assert_eq!(text(Progress, 0), "Transferring\u{2026}");
        assert_eq!(text(Progress, 182), "Transferring (182)\u{2026}");
        assert_eq!(text(Succeeded, 200), "Transferred");
        for ph in [Requested, Accepted, Progress] {
            assert_eq!(p(ph, 0, "", false).unwrap().kind, TransferKind::InProgress);
        }
        assert_eq!(p(Succeeded, 0, "", false).unwrap().kind, TransferKind::Succeeded);
        assert!(!p(Succeeded, 0, "", false).unwrap().is_dismissible());
    }

    // From TransferTests.testFailureMessageHasStatusAndReasonAndIsDismissible.
    #[test]
    fn failure_message_has_status_and_reason_and_is_dismissible() {
        let f = p(Failed, 400, "Bad Request", false).unwrap();
        assert_eq!(f.text, "Transfer failed (400 Bad Request)");
        assert_eq!(f.kind, TransferKind::Failed);
        assert!(f.is_dismissible());
        assert_eq!(p(Failed, 486, "", false).unwrap().text, "Transfer failed (486)");
        assert_eq!(p(Failed, 0, "no final status in time", false).unwrap().text, "Transfer failed (no final status in time)");
        assert_eq!(p(Failed, 0, "", false).unwrap().text, "Transfer failed");
        assert_eq!(p(Failed, 486, "Busy", true), None, "a dismissed failure is gone");
    }

    // From TransferTests.testFailureReasonFromTheNetworkIsSanitised.
    #[test]
    fn failure_reason_from_the_network_is_sanitised() {
        let hostile = format!("Busy\u{202E}\u{7}\nHere{}", "x".repeat(500));
        let t = p(Failed, 486, &hostile, false).unwrap().text;
        assert!(!t.chars().any(|c| c == '\u{202E}' || c == '\u{7}' || c == '\n'));
        assert!(t.chars().count() < 120);
        assert!(t.starts_with("Transfer failed (486 Busy"));
    }

    // From TransferTests.testSecondTransferDisabledWhileOneIsInFlight (+ outcome unknown).
    #[test]
    fn second_transfer_disabled_while_one_is_in_flight() {
        assert!(TransferPresentation::can_start(None));
        for ph in [Requested, Accepted, Progress] {
            assert!(!TransferPresentation::can_start(Some(&TransferProgress::new(ph))), "{ph:?}");
        }
        for ph in [Failed, Succeeded, OutcomeUnknown] {
            assert!(TransferPresentation::can_start(Some(&TransferProgress::new(ph))), "{ph:?}");
        }
    }

    // NEW: outcome unknown is neutral, explained, dismissible, and never says "failed".
    #[test]
    fn outcome_unknown_is_never_a_failure() {
        let u = p(OutcomeUnknown, 202, "Accepted", false).unwrap();
        assert_eq!(u.kind, TransferKind::OutcomeUnknown);
        assert_eq!(u.text, "Transfer outcome unknown");
        assert!(!u.text.to_lowercase().contains("fail"));
        assert!(!u.detail.as_deref().unwrap_or("").to_lowercase().contains("fail"));
        assert!(u.is_dismissible());
        assert_eq!(p(OutcomeUnknown, 0, "", true), None);
    }
}
