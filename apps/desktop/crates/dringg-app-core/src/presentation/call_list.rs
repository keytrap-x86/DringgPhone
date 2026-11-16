//! Per-row actions of the multi-call list. Only operations the core supports exist: blind transfer yes; attended
//! transfer, transfer to another call and conference/merge do not exist. Ported from `CallListPresentation.swift`.

use super::state_view::{call_presentation, Icon, StateIcon, StatePresentation};
use super::call_card::REMOTE_NAME_LIMIT;
use super::text::{remote_party_name, sanitize};
use super::transfer::TransferPresentation;
use crate::design::color;
use crate::domain::*;
use crate::i18n::{t, Msg};
use crate::state::AppState;

#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum CallRowAction {
    Answer,
    Decline,
    SwitchTo,
    Hold,
    Transfer,
    HangUp,
    Dismiss,
}

#[derive(Clone, Debug, PartialEq)]
pub struct CallRowPresentation {
    pub id: CallId,
    /// Sanitised, like `CallCardPresentation::remote_name`.
    pub remote_name: String,
    pub state: StatePresentation,
    pub shows_duration: bool,
    /// Display order, left to right; hang up / decline last.
    pub actions: Vec<CallRowAction>,
    /// The action to emphasise, if any.
    pub prominent: Option<CallRowAction>,
    /// This call is connected to the speaker and microphone.
    pub on_speaker: bool,
    pub transfer: Option<TransferPresentation>,
    /// The Transfer action is present and no transfer of this call is in flight.
    pub transfer_enabled: bool,
}

/// All calls in creation order, at most `MAX_CALLS` live ones plus ended ones awaiting dismissal.
pub fn rows(s: &AppState) -> Vec<CallRowPresentation> {
    let nothing_on_speaker = !s.has_call_on_speaker();
    s.call_list()
        .into_iter()
        .map(|c| {
            let actions = actions_for(c, s.audio_focus);
            // With nothing on the speaker (the focused call ended or was put on hold) the user must choose: Switch leads.
            let prominent = if c.state == CallState::Incoming {
                Some(CallRowAction::Answer)
            } else if actions.contains(&CallRowAction::SwitchTo) && nothing_on_speaker {
                Some(CallRowAction::SwitchTo)
            } else {
                None
            };
            CallRowPresentation {
                id: c.id,
                remote_name: sanitize(&remote_party_name(&c.remote_uri), REMOTE_NAME_LIMIT),
                state: state_for(c, s.audio_focus),
                shows_duration: shows_duration(c),
                prominent,
                on_speaker: s.is_on_speaker(c),
                transfer: TransferPresentation::make(c.transfer.as_ref()),
                transfer_enabled: actions.contains(&CallRowAction::Transfer) && TransferPresentation::can_start(c.transfer.as_ref()),
                actions,
            }
        })
        .collect()
}

/// Calls below the shell's incoming banner. The banner already exposes Answer / Decline for its call, so that call
/// has no second row. Further incoming calls remain actionable here until they become the banner's call.
pub fn rows_below_incoming_banner(s: &AppState) -> Vec<CallRowPresentation> {
    let banner_call = super::app_status::incoming_banner(s).map(|banner| banner.call);
    rows(s).into_iter().filter(|row| Some(row.id) != banner_call).collect()
}

/// Row actions per call, given which call holds the audio focus.
///
/// - incoming (call waiting): Answer, Decline. Answering holds the others (core policy), nothing is held beforehand.
/// - active, media ACTIVE and focused: Hold, Transfer, Hang up.
/// - active, media ACTIVE, not focused (automatic hold refused): Switch, Hold, Transfer, Hang up.
/// - local hold: Switch, Transfer, Hang up. Held by the remote: Switch unless it is the focused call.
/// - Transfer (blind, REFER) is offered on every ACTIVE call, focused or held; the core refuses other states.
/// - dialling, ringing, connecting: Hang up. Ended: Dismiss.
pub fn actions_for(c: &CallInfo, audio_focus: Option<CallId>) -> Vec<CallRowAction> {
    use CallRowAction::*;
    let focused = audio_focus == Some(c.id);
    match c.state {
        CallState::Incoming => vec![Answer, Decline],
        CallState::Ended => vec![Dismiss],
        CallState::Dialing | CallState::Ringing | CallState::Connecting => vec![HangUp],
        CallState::Active => match c.media {
            MediaState::Active => {
                if focused { vec![Hold, Transfer, HangUp] } else { vec![SwitchTo, Hold, Transfer, HangUp] }
            }
            MediaState::LocalHold => vec![SwitchTo, Transfer, HangUp],
            MediaState::RemoteHold => {
                if focused { vec![Transfer, HangUp] } else { vec![SwitchTo, Transfer, HangUp] }
            }
            _ => vec![Transfer, HangUp],
        },
        CallState::Idle | CallState::Unknown(_) => vec![],
    }
}

/// The badge. An ACTIVE call that is not the focused one says so, because its party hears silence.
pub fn state_for(c: &CallInfo, audio_focus: Option<CallId>) -> StatePresentation {
    if c.state == CallState::Active && c.media == MediaState::Active && audio_focus != Some(c.id) && !c.is_locally_held() {
        return StatePresentation::new(
            color::STATE_WARN,
            StateIcon::Static(Icon::SpeakerOff),
            t(Msg::CallActiveNotOnSpeaker),
            Some(t(Msg::CallActiveNotOnSpeakerDetail)),
        );
    }
    call_presentation(&c.presentation_input())
}

fn shows_duration(c: &CallInfo) -> bool {
    match c.state {
        CallState::Connecting | CallState::Active => true,
        CallState::Ended => c.was_connected(),
        _ => false,
    }
}

/// Hint above the list when connected calls exist but none is on the speaker.
pub fn nothing_on_speaker_hint(s: &AppState) -> Option<String> {
    let connected = s.live_calls().into_iter().filter(|c| c.state == CallState::Active).count();
    if connected == 0 || s.has_call_on_speaker() {
        return None;
    }
    Some(t(if connected == 1 { Msg::CallNotOnSpeakerHint } else { Msg::NoCallOnSpeakerHint }))
}

/// The call shown as the expanded card: the focused call unless the user put it on hold, or the only call while it is
/// not connected yet or already over. Held calls and unfocused ACTIVE calls are always rows, so "Switch to this call"
/// is visible; `None` when the user must choose.
pub fn expanded_call_id(s: &AppState) -> Option<CallId> {
    if let Some(c) = s.audio_focus_call() {
        if c.state != CallState::Incoming && c.media != MediaState::LocalHold {
            return Some(c.id);
        }
    }
    let candidates: Vec<&CallInfo> = s.call_list().into_iter().filter(|c| c.state != CallState::Incoming).collect();
    if candidates.len() != 1 {
        return None;
    }
    let c = candidates[0];
    if c.state == CallState::Active && matches!(c.media, MediaState::LocalHold | MediaState::Active) {
        return None;
    }
    Some(c.id)
}

#[cfg(test)]
mod tests {
    use super::CallRowAction::*;
    use super::*;
    use crate::reducer::reduce;

    const T0: Timestamp = Timestamp(1_000_000);
    const A: CallId = CallId(1);
    const B: CallId = CallId(2);
    const C: CallId = CallId(3);
    const ACC: AccountId = AccountId(1);

    fn cs(id: CallId, st: CallState, dir: CallDirection, status: i32) -> Event {
        Event::CallState { call: id, account: ACC, state: st, direction: dir, remote_uri: format!("sip:{}@x", id.0), sip_status: status, reason: String::new() }
    }
    fn cs_out(id: CallId, st: CallState) -> Event {
        cs(id, st, CallDirection::Outgoing, 0)
    }
    fn cs_in(id: CallId, st: CallState) -> Event {
        cs(id, st, CallDirection::Incoming, 0)
    }
    fn media(id: CallId, m: MediaState) -> Event {
        Event::CallMedia { call: id, state: m, srtp_active: true, codec: "opus".into() }
    }
    fn fold(events: &[Event]) -> AppState {
        events.iter().fold(AppState::new(), |s, e| reduce(&s, e, T0))
    }

    // From MultiCallTests.MultiCallReducerTests.testFocusTable.
    #[test]
    fn focus_table() {
        use CallState::*;
        struct Row { name: &'static str, events: Vec<Event>, focus: Option<CallId>, held: Vec<CallId>, unfocused_active: Vec<CallId> }
        let rows = vec![
            Row { name: "first call answered", events: vec![cs_out(A, Dialing), cs_out(A, Active), media(A, MediaState::Active)], focus: Some(A), held: vec![], unfocused_active: vec![] },
            Row { name: "dialling alone never takes the focus",
                events: vec![cs_out(A, Active), media(A, MediaState::Active), cs_out(B, Dialing), cs_out(B, Ringing)], focus: Some(A), held: vec![], unfocused_active: vec![] },
            Row { name: "answer during active call: other becomes localHold, answered call focused",
                events: vec![cs_out(A, Active), media(A, MediaState::Active), cs_in(B, Incoming), cs_in(B, Active), media(B, MediaState::Active), media(A, MediaState::LocalHold)],
                focus: Some(B), held: vec![A], unfocused_active: vec![] },
            Row { name: "call waiting that only rings does not take the focus",
                events: vec![cs_out(A, Active), media(A, MediaState::Active), cs_in(B, Incoming)], focus: Some(A), held: vec![], unfocused_active: vec![] },
            Row { name: "resume swap: resumed call focused, the other held",
                events: vec![cs_out(A, Active), media(A, MediaState::Active), cs_out(B, Active), media(B, MediaState::Active), media(A, MediaState::LocalHold), media(A, MediaState::Active), media(B, MediaState::LocalHold)],
                focus: Some(A), held: vec![B], unfocused_active: vec![] },
            Row { name: "swap events in the other order",
                events: vec![cs_out(A, Active), media(A, MediaState::Active), cs_out(B, Active), media(B, MediaState::Active), media(A, MediaState::LocalHold), media(B, MediaState::LocalHold), media(A, MediaState::Active)],
                focus: Some(A), held: vec![B], unfocused_active: vec![] },
            Row { name: "focused call ends: nothing resumes, no focus",
                events: vec![cs_out(A, Active), media(A, MediaState::Active), cs_out(B, Active), media(B, MediaState::Active), media(A, MediaState::LocalHold), cs(B, Ended, CallDirection::Outgoing, 200)],
                focus: None, held: vec![A], unfocused_active: vec![] },
            Row { name: "automatic hold refused: first call stays ACTIVE but is no longer focused",
                events: vec![cs_out(A, Active), media(A, MediaState::Active), cs_out(B, Active), media(B, MediaState::Active)], focus: Some(B), held: vec![], unfocused_active: vec![A] },
            Row { name: "early media of a second outgoing call takes the focus while it is still ringing",
                events: vec![cs_out(A, Active), media(A, MediaState::Active), cs_out(B, Dialing), cs_out(B, Ringing), media(B, MediaState::Active), media(A, MediaState::LocalHold)],
                focus: Some(B), held: vec![A], unfocused_active: vec![] },
            Row { name: "user holds the focused call: it stays 'focused' but is held",
                events: vec![cs_out(A, Active), media(A, MediaState::Active), media(A, MediaState::LocalHold)], focus: Some(A), held: vec![A], unfocused_active: vec![] },
            Row { name: "repeated ACTIVE for the unfocused call does not steal the focus",
                events: vec![cs_out(A, Active), media(A, MediaState::Active), cs_out(B, Active), media(B, MediaState::Active), media(A, MediaState::Active)], focus: Some(B), held: vec![], unfocused_active: vec![A] },
            Row { name: "remote resume does not take the focus",
                events: vec![cs_out(A, Active), media(A, MediaState::Active), cs_out(B, Active), media(B, MediaState::Active), media(A, MediaState::RemoteHold), media(A, MediaState::Active)],
                focus: Some(B), held: vec![], unfocused_active: vec![A] },
            Row { name: "media ACTIVE before call state ACTIVE (core order) still focuses",
                events: vec![media(A, MediaState::Active), cs_out(A, Active)], focus: Some(A), held: vec![], unfocused_active: vec![] },
        ];
        for r in rows {
            let s = fold(&r.events);
            assert_eq!(s.audio_focus, r.focus, "{}", r.name);
            for id in [A, B] {
                let Some(call) = s.calls.get(&id).filter(|c| !c.is_ended()) else { continue };
                assert_eq!(call.media == MediaState::LocalHold, r.held.contains(&id), "{}: held {id:?}", r.name);
                let badge = state_for(call, s.audio_focus);
                assert_eq!(badge.text == "Active (not on speaker)", r.unfocused_active.contains(&id), "{}: unfocused {id:?}", r.name);
            }
        }
    }

    // From testFocusedCallEndedThenHeldCallsListSwitchProminent.
    #[test]
    fn focused_call_ended_then_held_calls_list_switch_prominent() {
        use CallState::*;
        let s = fold(&[cs_out(A, Active), media(A, MediaState::Active), cs_out(B, Active), media(B, MediaState::Active), media(A, MediaState::LocalHold), cs_out(B, Ended)]);
        assert_eq!(s.audio_focus, None);
        assert!(!s.has_call_on_speaker());
        let r = rows(&s);
        let ra = r.iter().find(|r| r.id == A).unwrap();
        assert_eq!(ra.actions, [SwitchTo, Transfer, HangUp]);
        assert_eq!(ra.prominent, Some(SwitchTo));
        assert!(nothing_on_speaker_hint(&s).is_some());
        assert_eq!(expanded_call_id(&s), None, "a held call stays a row so Switch is visible");
        assert_eq!(expanded_call_id(&fold(&[cs_out(A, Dialing)])), Some(A));
    }

    // From testRowActionMapping.
    #[test]
    fn row_action_mapping() {
        let info = |st: CallState, m: MediaState| {
            let mut c = fold(&[cs_out(A, st), media(A, m)]).calls[&A].clone();
            c.state = st;
            c.media = m;
            c
        };
        let a = |st, m, focus| actions_for(&info(st, m), focus);
        use CallState as S;
        use MediaState as M;
        assert_eq!(a(S::Incoming, M::Inactive, None), [Answer, Decline]);
        assert_eq!(a(S::Dialing, M::Inactive, None), [HangUp]);
        assert_eq!(a(S::Ringing, M::Active, Some(A)), [HangUp]);
        assert_eq!(a(S::Connecting, M::Inactive, None), [HangUp]);
        assert_eq!(a(S::Active, M::Active, Some(A)), [Hold, Transfer, HangUp]);
        assert_eq!(a(S::Active, M::Active, Some(B)), [SwitchTo, Hold, Transfer, HangUp]);
        assert_eq!(a(S::Active, M::Active, None), [SwitchTo, Hold, Transfer, HangUp]);
        assert_eq!(a(S::Active, M::LocalHold, Some(B)), [SwitchTo, Transfer, HangUp]);
        assert_eq!(a(S::Active, M::LocalHold, Some(A)), [SwitchTo, Transfer, HangUp]);
        assert_eq!(a(S::Active, M::RemoteHold, Some(A)), [Transfer, HangUp]);
        assert_eq!(a(S::Active, M::RemoteHold, Some(B)), [SwitchTo, Transfer, HangUp]);
        assert_eq!(a(S::Active, M::Error, Some(A)), [Transfer, HangUp]);
        assert_eq!(a(S::Ended, M::Inactive, None), [Dismiss]);
        for st in [S::Incoming, S::Dialing, S::Ringing, S::Connecting, S::Active, S::Ended] {
            for m in [M::Inactive, M::Active, M::LocalHold, M::RemoteHold, M::Error] {
                let acts = a(st, m, Some(A));
                assert_eq!(acts.contains(&Transfer), st == S::Active, "blind transfer only on ACTIVE calls: {st:?} {m:?}");
            }
        }
        assert!(a(S::Unknown(9), M::Active, None).is_empty());
    }

    // From testIncomingRowIsAnswerDeclineAndAnswerProminent.
    #[test]
    fn incoming_row_is_answer_decline_and_answer_prominent() {
        use CallState::*;
        let s = fold(&[cs_out(A, Active), media(A, MediaState::Active), cs_in(B, Incoming)]);
        let r = rows(&s);
        let rb = r.iter().find(|r| r.id == B).unwrap();
        assert_eq!((rb.actions.clone(), rb.prominent), (vec![Answer, Decline], Some(Answer)));
        let ra = r.iter().find(|r| r.id == A).unwrap();
        assert_eq!((ra.actions.clone(), ra.prominent, ra.on_speaker), (vec![Hold, Transfer, HangUp], None, true));
        assert_eq!(expanded_call_id(&s), Some(A));
    }

    #[test]
    fn banner_call_has_no_duplicate_row_but_other_calls_remain() {
        use CallState::*;
        let only_incoming = fold(&[cs_in(B, Incoming)]);
        assert!(rows_below_incoming_banner(&only_incoming).is_empty());
        assert_eq!(rows(&only_incoming).len(), 1, "the complete list remains available to other consumers");

        let waiting = fold(&[cs_out(A, Active), media(A, MediaState::Active), cs_in(B, Incoming)]);
        let visible = rows_below_incoming_banner(&waiting);
        assert_eq!(visible.iter().map(|r| r.id).collect::<Vec<_>>(), [A]);
        assert!(visible[0].on_speaker);
        assert_eq!(expanded_call_id(&waiting), Some(A));

        let multiple = reduce(&waiting, &cs_in(C, Incoming), T0);
        let visible = rows_below_incoming_banner(&multiple);
        assert_eq!(visible.iter().map(|r| r.id).collect::<Vec<_>>(), [A, C]);
        assert_eq!(visible[1].actions, [Answer, Decline]);

        let held = reduce(&multiple, &media(A, MediaState::LocalHold), T0);
        assert_eq!(rows_below_incoming_banner(&held)[0].actions, [SwitchTo, Transfer, HangUp]);

        let first_ended = reduce(&multiple, &cs_in(B, Ended), T0);
        assert_eq!(super::super::app_status::incoming_banner(&first_ended).unwrap().call, C);
        let visible = rows_below_incoming_banner(&first_ended);
        assert_eq!(visible.iter().map(|r| r.id).collect::<Vec<_>>(), [A, B]);
        assert_eq!(visible[1].actions, [Dismiss]);
        assert_eq!(rows_below_incoming_banner(&fold(&[cs_out(A, Active)])), rows(&fold(&[cs_out(A, Active)])));
    }

    // From testUnfocusedActiveBadgeIsTruthful.
    #[test]
    fn unfocused_active_badge_is_truthful() {
        use CallState::*;
        let s = fold(&[cs_out(A, Active), media(A, MediaState::Active), cs_out(B, Active), media(B, MediaState::Active)]);
        let r = rows(&s);
        let ra = r.iter().find(|r| r.id == A).unwrap();
        assert_eq!(ra.state.text, "Active (not on speaker)");
        assert!(ra.state.detail.as_deref().unwrap().contains("silence"));
        assert_eq!(ra.actions, [SwitchTo, Hold, Transfer, HangUp]);
    }

    // From testDTMFTargetIsFocusedCallOnly (via dial::dtmf_target).
    #[test]
    fn dtmf_target_is_focused_call_only() {
        use super::super::dial::dtmf_target;
        use CallState::*;
        let mut s = fold(&[cs_out(A, Active), media(A, MediaState::Active), cs_out(B, Active), media(B, MediaState::Active)]);
        assert_eq!(dtmf_target(s.audio_focus_call()), Some(B));
        s = reduce(&s, &media(B, MediaState::LocalHold), T0);
        assert_eq!(dtmf_target(s.audio_focus_call()), None, "focused but held: no tones");
        s = reduce(&s, &cs_out(B, Ended), T0);
        assert_eq!(dtmf_target(s.audio_focus_call()), None, "focused call ended: tones go nowhere, not to another call");
    }

    // From testFourCallLimitInState.
    #[test]
    fn four_call_limit_in_state() {
        use CallState::*;
        let mut s = AppState::new();
        for i in 1..=4 {
            s = reduce(&s, &cs_out(CallId(i), Ringing), T0);
        }
        assert_eq!(s.live_calls().len(), 4);
        assert!(!s.can_place_call());
        s = reduce(&s, &cs_out(CallId(1), Ended), T0);
        assert!(s.can_place_call());
        assert_eq!(rows(&s).len(), 4, "the ended call stays listed until dismissed");
    }

    #[test]
    fn hint_texts_and_row_flags_for_unknown_values() {
        use CallState::*;
        let one = fold(&[cs_out(A, Active), media(A, MediaState::LocalHold)]);
        assert_eq!(nothing_on_speaker_hint(&one), Some("This call is not on the speaker. Switch to it to talk.".to_string()));
        let two = fold(&[cs_out(A, Active), media(A, MediaState::LocalHold), cs_out(C, Active), media(C, MediaState::LocalHold)]);
        assert_eq!(nothing_on_speaker_hint(&two), Some("No call is on the speaker. Switch to the call you want to talk to.".to_string()));
        assert_eq!(nothing_on_speaker_hint(&AppState::new()), None);
        let u = fold(&[cs(A, Unknown(9), CallDirection::Unknown(3), 0)]);
        assert!(rows(&u)[0].actions.is_empty());
    }

    #[test]
    fn remote_name_of_a_row_is_sanitised() {
        let s = fold(&[Event::CallState {
            call: A,
            account: AccountId(1),
            state: CallState::Active,
            direction: CallDirection::Outgoing,
            remote_uri: "\"Bo\u{202E}b\u{7}\" <sip:2@pbx>".into(),
            sip_status: 0,
            reason: String::new(),
        }]);
        assert_eq!(rows(&s)[0].remote_name, "Bob");
    }
}
