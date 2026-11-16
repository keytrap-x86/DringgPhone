//! The expanded call card: the call-state table of spec section 8 as a pure mapping. Ported from
//! `CallCardPresentation.swift`.

use super::state_view::{call_presentation, StatePresentation};
use super::text::{remote_party_name, sanitize};
use super::transfer::{TransferKind, TransferPresentation};
use crate::domain::*;
use crate::i18n::{t, Msg};

#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum CardAction {
    Answer,
    Decline,
    Mute,
    Hold,
    Transfer,
    Keypad,
    HangUp,
    Dismiss,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Security {
    Hidden,
    Encrypted,
    NotEncrypted,
}

#[derive(Clone, Debug, PartialEq)]
pub struct CallCardPresentation {
    /// Sanitised (control/bidi characters removed, at most `REMOTE_NAME_LIMIT` characters).
    pub remote_name: String,
    pub remote_uri: String,
    pub account_title: Option<String>,
    pub state: StatePresentation,
    pub shows_duration: bool,
    pub codec: Option<String>,
    pub security: Security,
    /// In display order.
    pub actions: Vec<CardAction>,
    /// The hold button reads "Resume".
    pub hold_is_resume: bool,
    pub muted: bool,
    /// Progress of a blind transfer (`None` when none was started or its message was dismissed).
    pub transfer: Option<TransferPresentation>,
    /// Transfer is offered and no transfer of this call is in flight.
    pub transfer_enabled: bool,
    /// `None` = stays until dismissed (failures, missed calls and unread transfer messages are never hidden by a timer).
    pub auto_dismiss_after_secs: Option<f64>,
}

/// Longest remote name a call card or row shows.
pub const REMOTE_NAME_LIMIT: usize = 120;

impl CallCardPresentation {
    pub const ENDED_COLLAPSE_SECONDS: f64 = 3.0;

    pub fn make(c: &CallInfo, account_title: Option<String>) -> CallCardPresentation {
        use CardAction::*;
        let st = call_presentation(&c.presentation_input());
        let mut duration = false;
        let mut show_codec = false;
        let mut security = Security::Hidden;
        let mut auto_dismiss = None;
        let actions: Vec<CardAction> = match c.state {
            CallState::Dialing => vec![HangUp],
            CallState::Ringing => {
                show_codec = true; // early media only; the codec is empty otherwise
                vec![HangUp]
            }
            CallState::Incoming => vec![Answer, Decline],
            CallState::Connecting => {
                duration = true;
                vec![HangUp]
            }
            CallState::Active => {
                duration = true;
                show_codec = true;
                // Before the first media event the core has not said anything about encryption: show nothing.
                if c.media != MediaState::Inactive {
                    security = if c.srtp_active { Security::Encrypted } else { Security::NotEncrypted };
                }
                match c.media {
                    MediaState::LocalHold | MediaState::RemoteHold | MediaState::Error => vec![Hold, Transfer, HangUp],
                    _ => vec![Mute, Hold, Transfer, Keypad, HangUp],
                }
            }
            CallState::Ended => {
                duration = c.was_connected();
                let missed = !c.was_connected() && c.direction == CallDirection::Incoming;
                let failed = c.sip_status >= 400 && ![486, 600, 603, 487].contains(&c.sip_status) && !missed;
                let transfer_note = TransferPresentation::make(c.transfer.as_ref())
                    .map(|t| matches!(t.kind, TransferKind::OutcomeUnknown | TransferKind::Failed))
                    .unwrap_or(false);
                auto_dismiss = if failed || missed || transfer_note { None } else { Some(Self::ENDED_COLLAPSE_SECONDS) };
                vec![Dismiss]
            }
            CallState::Idle | CallState::Unknown(_) => vec![],
        };
        let codec = (show_codec && !c.codec.is_empty()).then(|| c.codec.clone());
        let transfer_enabled = actions.contains(&Transfer) && TransferPresentation::can_start(c.transfer.as_ref());
        CallCardPresentation {
            remote_name: sanitize(&remote_party_name(&c.remote_uri), REMOTE_NAME_LIMIT),
            remote_uri: c.remote_uri.clone(),
            account_title,
            state: st,
            shows_duration: duration,
            codec,
            security,
            actions,
            hold_is_resume: c.is_locally_held(),
            muted: c.mute_requested,
            transfer: TransferPresentation::make(c.transfer.as_ref()),
            transfer_enabled,
            auto_dismiss_after_secs: auto_dismiss,
        }
    }

    pub fn security_text(&self) -> Option<String> {
        match self.security {
            Security::Hidden => None,
            Security::Encrypted => Some(t(Msg::EncryptedSrtp)),
            Security::NotEncrypted => Some(t(Msg::NotEncrypted)),
        }
    }
}

#[cfg(test)]
pub(crate) mod tests {
    use super::*;
    use CardAction::*;

    pub fn call(state: CallState) -> CallInfo {
        CallInfo {
            id: CallId(1),
            account: Some(AccountId(1)),
            direction: CallDirection::Outgoing,
            remote_uri: "sip:600@pbx".into(),
            state,
            media: MediaState::Inactive,
            codec: String::new(),
            srtp_active: false,
            hold_requested: false,
            mute_requested: false,
            start_time: None,
            end_time: None,
            sip_status: 0,
            reason: String::new(),
            sequence: 0,
            user_handled: false,
            transfer: None,
        }
    }
    const T0: Timestamp = Timestamp(1_000_000);
    fn p(c: &CallInfo) -> CallCardPresentation {
        CallCardPresentation::make(c, Some("Acc".into()))
    }

    // From DialAndCallCardTests.CallCardPresentationTests.testStateTable.
    #[test]
    fn state_table() {
        let dialing = p(&call(CallState::Dialing));
        assert_eq!(dialing.actions, [HangUp]);
        assert!(!dialing.shows_duration);
        assert_eq!(dialing.security, Security::Hidden);
        assert_eq!(dialing.state.text, "Calling\u{2026}");
        let ringing = p(&CallInfo { codec: "opus/48000".into(), ..call(CallState::Ringing) });
        assert_eq!(ringing.actions, [HangUp]);
        assert_eq!(ringing.codec.as_deref(), Some("opus/48000"));
        assert_eq!(p(&call(CallState::Ringing)).codec, None);
        let inc = p(&CallInfo { direction: CallDirection::Incoming, ..call(CallState::Incoming) });
        assert_eq!(inc.actions, [Answer, Decline]);
        assert!(!inc.shows_duration);
        let conn = p(&call(CallState::Connecting));
        assert_eq!(conn.actions, [HangUp]);
        assert!(conn.shows_duration);
        assert_eq!(conn.security, Security::Hidden);
        let act = p(&CallInfo { media: MediaState::Active, srtp_active: true, codec: "PCMU".into(), start_time: Some(T0), ..call(CallState::Active) });
        assert_eq!(act.actions, [Mute, Hold, Transfer, Keypad, HangUp]);
        assert!(act.shows_duration);
        assert_eq!((act.codec.as_deref(), act.state.text.as_str(), act.account_title.as_deref()), (Some("PCMU"), "Connected", Some("Acc")));
        let muted = p(&CallInfo { media: MediaState::Active, mute_requested: true, ..call(CallState::Active) });
        assert_eq!(muted.state.text, "Muted");
        assert!(muted.muted);
        let lh = p(&CallInfo { media: MediaState::LocalHold, hold_requested: true, ..call(CallState::Active) });
        assert_eq!(lh.actions, [Hold, Transfer, HangUp]);
        assert!(lh.hold_is_resume);
        assert_eq!(lh.state.text, "On hold");
        let rh = p(&CallInfo { media: MediaState::RemoteHold, ..call(CallState::Active) });
        assert_eq!(rh.actions, [Hold, Transfer, HangUp]);
        assert!(!rh.hold_is_resume);
        assert_eq!(rh.state.text, "Held by remote");
        let err = p(&CallInfo { media: MediaState::Error, ..call(CallState::Active) });
        assert_eq!(err.actions, [Hold, Transfer, HangUp]);
        assert_eq!(err.state.text, "No audio");
        assert!(p(&call(CallState::Active)).actions.contains(&Mute), "active before the first media event");
        for st in [CallState::Dialing, CallState::Ringing, CallState::Incoming, CallState::Connecting, CallState::Ended] {
            assert!(!p(&call(st)).actions.contains(&Transfer), "blind transfer needs an ACTIVE call: {st:?}");
        }
        assert!(p(&call(CallState::Idle)).actions.is_empty());
        assert!(p(&call(CallState::Unknown(7))).actions.is_empty());
    }

    #[test]
    fn remote_name_is_sanitised_and_limited() {
        let hostile = CallInfo { remote_uri: format!("\"Al\u{202E}ice\u{7}\n{}\" <sip:1@pbx>", "x".repeat(300)), ..call(CallState::Active) };
        let n = p(&hostile).remote_name;
        assert!(n.starts_with("Alice "), "{n:?}");
        assert!(!n.chars().any(|c| c == '\u{202E}' || c == '\u{7}' || c == '\n'));
        assert!(n.chars().count() <= REMOTE_NAME_LIMIT + 1);
        assert_eq!(p(&call(CallState::Active)).remote_name, "600@pbx", "ordinary URIs are unchanged");
    }

    #[test]
    fn caller_name_is_formatted_without_changing_the_call_target() {
        let uri = "\"BALL Eugène\" <sip:2024-visionic@pbx;transport=tls>";
        let card = p(&CallInfo { remote_uri: uri.into(), ..call(CallState::Active) });
        assert_eq!(card.remote_name, "BALL Eugène");
        assert_eq!(card.remote_uri, uri);
    }

    // From testSecurityIndicatorNeverImpliesSecurityWithoutSRTP.
    #[test]
    fn security_indicator_never_implies_security_without_srtp() {
        let sec = |c: CallInfo| p(&c).security;
        let a = |m, srtp| CallInfo { media: m, srtp_active: srtp, ..call(CallState::Active) };
        assert_eq!(sec(a(MediaState::Active, true)), Security::Encrypted);
        assert_eq!(sec(a(MediaState::Active, false)), Security::NotEncrypted);
        assert_eq!(sec(a(MediaState::LocalHold, false)), Security::NotEncrypted);
        assert_eq!(sec(a(MediaState::Inactive, false)), Security::Hidden, "no media info yet: say nothing");
        assert_eq!(sec(a(MediaState::Inactive, true)), Security::Hidden);
        assert_eq!(sec(CallInfo { srtp_active: true, ..call(CallState::Dialing) }), Security::Hidden);
        assert_eq!(sec(CallInfo { srtp_active: true, ..call(CallState::Ended) }), Security::Hidden);
        assert_eq!(p(&a(MediaState::Active, false)).security_text(), Some("Not encrypted".to_string()));
        assert_eq!(p(&a(MediaState::Active, true)).security_text(), Some("Encrypted (SRTP)".to_string()));
        assert_eq!(p(&call(CallState::Dialing)).security_text(), None);
    }

    // From testEndedCardsAndCollapseTiming.
    #[test]
    fn ended_cards_and_collapse_timing() {
        let ended = |status, reason: &str| CallInfo { sip_status: status, reason: reason.into(), ..call(CallState::Ended) };
        let normal = p(&CallInfo { sip_status: 200, start_time: Some(T0), end_time: Some(T0.plus_secs(5.0)), ..call(CallState::Ended) });
        assert_eq!(normal.actions, [Dismiss]);
        assert!(normal.shows_duration);
        assert_eq!(normal.auto_dismiss_after_secs, Some(3.0));
        assert_eq!(normal.state.text, "Call ended");
        assert_eq!(p(&ended(486, "")).state.text, "Busy");
        assert_eq!(p(&ended(486, "")).auto_dismiss_after_secs, Some(3.0));
        assert_eq!(p(&ended(603, "")).state.text, "Declined");
        assert!(!p(&ended(486, "")).shows_duration, "never connected: no duration");
        let failed = p(&ended(404, "Not Found"));
        assert_eq!(failed.state.text, "Failed: 404 Not Found");
        assert_eq!(failed.auto_dismiss_after_secs, None, "failure reasons are never hidden by a timer");
        let missed = p(&CallInfo { direction: CallDirection::Incoming, sip_status: 487, ..call(CallState::Ended) });
        assert_eq!(missed.state.text, "Missed call");
        assert_eq!(missed.auto_dismiss_after_secs, None);
        let c = CallInfo { start_time: Some(T0), end_time: Some(T0.plus_secs(75.0)), ..call(CallState::Ended) };
        assert_eq!(c.duration_secs(T0.plus_secs(9999.0)), Some(75.0), "frozen at the end time");
    }

    #[test]
    fn hold_label_follows_requested_flag_immediately() {
        let c = CallInfo { media: MediaState::Active, hold_requested: true, ..call(CallState::Active) };
        assert!(p(&c).hold_is_resume);
    }

    // From TransferTests.testCardAndRowCarryTheTransferState (+ outcome unknown).
    #[test]
    fn card_carries_the_transfer_state() {
        let a = |t: Option<TransferProgress>| CallInfo { media: MediaState::Active, srtp_active: true, transfer: t, ..call(CallState::Active) };
        assert!(p(&a(None)).transfer_enabled);
        let busy = p(&a(Some(TransferProgress::with(TransferPhase::Progress, 180, ""))));
        assert!(busy.actions.contains(&Transfer) && !busy.transfer_enabled);
        assert_eq!(busy.transfer.unwrap().text, "Transferring: ringing\u{2026}");
        let failed = p(&a(Some(TransferProgress::with(TransferPhase::Failed, 603, "Decline"))));
        assert!(failed.transfer_enabled, "the user can retry");
        assert_eq!(failed.transfer.unwrap().text, "Transfer failed (603 Decline)");
    }

    #[test]
    fn ended_card_with_unknown_transfer_outcome_says_so_and_stays() {
        let c = CallInfo {
            sip_status: 200,
            start_time: Some(T0),
            end_time: Some(T0.plus_secs(5.0)),
            transfer: Some(TransferProgress::with(TransferPhase::OutcomeUnknown, 202, "")),
            ..call(CallState::Ended)
        };
        let card = p(&c);
        assert_eq!(card.state.text, "Call ended", "not 'Failed', not 'Transferred'");
        assert_eq!(card.transfer.as_ref().map(|t| t.kind), Some(TransferKind::OutcomeUnknown));
        assert_eq!(card.auto_dismiss_after_secs, None, "the message stays until dismissed");
        let mut dismissed = c.clone();
        dismissed.transfer.as_mut().unwrap().message_dismissed = true;
        assert_eq!(p(&dismissed).auto_dismiss_after_secs, Some(3.0));
        // From testSuccessThenEndedGivesTransferredPresentation.
        let done = CallInfo { transfer: Some(TransferProgress::with(TransferPhase::Succeeded, 200, "")), ..c };
        assert_eq!(p(&done).state.text, "Transferred");
    }
}
