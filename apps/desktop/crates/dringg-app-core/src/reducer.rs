//! Pure event reducer. No clocks (`now` is injected), no engine, no I/O.
//!
//! Tolerances (tested):
//! - events for ids not yet known create the entry (events may precede `add_account`/`make_call` returning);
//! - duplicate events are idempotent;
//! - once a call is ENDED, further events for it are ignored;
//! - unknown enum values are stored as-is; an unknown direction or empty URI never overwrites a known value;
//! - DTMF and unknown event types do not change state;
//! - transfer events are folded per call (forward-only); when the call ends before a final transfer state the outcome
//!   becomes `OutcomeUnknown` (never "failed");
//! - the audio focus is derived here (see `AppState::audio_focus`); `AudioDevicesChanged` bumps a revision;
//! - `Event::AudioState` is folded into `AppState::audio`.

use crate::domain::*;
use crate::state::*;

pub fn reduce(state: &AppState, event: &Event, now: Timestamp) -> AppState {
    let mut s = state.clone();
    if apply(&mut s, event, now) {
        s
    } else {
        state.clone()
    }
}

/// Returns whether the event changed anything (a `false` result may leave `s` dirty: `reduce` discards it).
fn apply(s: &mut AppState, event: &Event, now: Timestamp) -> bool {
    match event {
        Event::Registration { account, state, sip_status, reason } => {
            if s.removed_accounts.contains(account) {
                return false;
            }
            let a = s.accounts.entry(*account).or_insert_with(|| AccountState::new(*account));
            a.registration = *state;
            a.last_sip_status = *sip_status;
            a.last_reason = reason.clone();
            true
        }
        Event::CallState { call, account, state, direction, remote_uri, sip_status, reason } => {
            if s.calls.get(call).map(|c| c.is_ended()).unwrap_or(false) {
                return false;
            }
            let mut c = s.calls.get(call).cloned().unwrap_or_else(|| new_call(*call, s));
            let prior = c.state;
            c.account = Some(*account);
            c.state = *state;
            if !matches!(direction, CallDirection::Unknown(_)) {
                c.direction = *direction;
            }
            if !remote_uri.is_empty() {
                c.remote_uri = remote_uri.clone();
            }
            c.sip_status = *sip_status;
            c.reason = reason.clone();
            if *state == CallState::Active && c.start_time.is_none() {
                c.start_time = Some(now);
            }
            if *state == CallState::Ended {
                c.end_time = Some(now);
                if s.audio_focus == Some(*call) {
                    s.audio_focus = None;
                }
                // The core reports no transfer event after ENDED. A transfer that was requested or accepted but never
                // reached a final state has an UNKNOWN outcome (RFC 3515): the transferee proceeds on its own.
                if let Some(t) = c.transfer.as_mut() {
                    if t.is_in_progress() {
                        t.phase = TransferPhase::OutcomeUnknown;
                        t.message_dismissed = false;
                    }
                }
            }
            let missed = *state == CallState::Ended
                && prior == CallState::Incoming
                && c.direction == CallDirection::Incoming
                && !c.user_handled
                && c.start_time.is_none()
                && !s.missed_calls.iter().any(|m| m.id == *call);
            if missed {
                s.missed_calls.push(MissedCall { id: *call, account: c.account, remote_uri: c.remote_uri.clone(), time: now });
                if s.missed_calls.len() > AppState::MISSED_CALL_LIMIT {
                    let excess = s.missed_calls.len() - AppState::MISSED_CALL_LIMIT;
                    s.missed_calls.drain(..excess);
                }
            }
            s.calls.insert(*call, c);
            true
        }
        Event::CallMedia { call, state, srtp_active, codec } => {
            if s.calls.get(call).map(|c| c.is_ended()).unwrap_or(false) {
                return false;
            }
            let mut c = s.calls.get(call).cloned().unwrap_or_else(|| new_call(*call, s));
            let prior = c.media;
            c.media = *state;
            c.srtp_active = *srtp_active;
            if !codec.is_empty() {
                c.codec = codec.clone();
            }
            if *state == MediaState::LocalHold {
                c.hold_requested = true;
            } else if *state == MediaState::Active {
                c.hold_requested = false;
            }
            s.calls.insert(*call, c);
            // Audio focus (core policy): media becoming ACTIVE from nothing or from local hold = answered, resumed or a
            // dialled call whose media started. A remote resume or a repeated ACTIVE does not move it. Another call
            // that stays ACTIVE (its automatic hold was refused) simply stops being the focused one.
            if *state == MediaState::Active && matches!(prior, MediaState::Inactive | MediaState::LocalHold) {
                s.audio_focus = Some(*call);
            }
            true
        }
        Event::AudioDevicesChanged => {
            s.audio_devices_revision += 1;
            true
        }
        Event::CallTransfer { call, state, sip_status, reason, .. } => {
            // States only move forward (ACCEPTED may be skipped, PROGRESS repeats); SUCCEEDED is final; FAILED is final
            // until the user starts a new transfer (REQUESTED). Nothing counts after the call ended.
            let Some(phase) = TransferPhase::from_state(*state) else { return false };
            if s.calls.get(call).map(|c| c.is_ended()).unwrap_or(false) {
                return false;
            }
            let mut c = s.calls.get(call).cloned().unwrap_or_else(|| new_call(*call, s));
            if let Some(cur) = &c.transfer {
                let ok = match cur.phase {
                    TransferPhase::Succeeded | TransferPhase::OutcomeUnknown => false,
                    TransferPhase::Failed => phase == TransferPhase::Requested,
                    _ => phase >= cur.phase,
                };
                if !ok {
                    return false;
                }
            }
            c.transfer = Some(TransferProgress::with(phase, *sip_status, reason));
            s.calls.insert(*call, c);
            true
        }
        Event::HistoryChanged => {
            s.history_revision += 1;
            true
        }
        Event::AudioState { state, reason } => {
            // opening -> "Connecting audio...", failed -> message with reason, open/closed clear the notice.
            s.audio = match state {
                AudioState::Opening => AudioStatus::Opening,
                AudioState::Open => AudioStatus::Open,
                AudioState::Failed => AudioStatus::Failed { reason: reason.clone() },
                AudioState::Closed => AudioStatus::Idle,
                AudioState::WaitingForSession => AudioStatus::WaitingForSession,
                AudioState::NotAnAudioState | AudioState::Unknown(_) => return false,
            };
            true
        }
        Event::Presence { .. } | Event::Dtmf { .. } | Event::Unknown { .. } => false,
    }
}

fn new_call(id: CallId, s: &mut AppState) -> CallInfo {
    let sequence = s.next_sequence;
    s.next_sequence += 1;
    CallInfo {
        id,
        account: None,
        direction: CallDirection::Unknown(-1),
        remote_uri: String::new(),
        state: CallState::Idle,
        media: MediaState::Inactive,
        codec: String::new(),
        srtp_active: false,
        hold_requested: false,
        mute_requested: false,
        start_time: None,
        end_time: None,
        sip_status: 0,
        reason: String::new(),
        sequence,
        user_handled: false,
        transfer: None,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::presentation::call_card::CallCardPresentation;

    const T0: Timestamp = Timestamp::from_secs(1_000);
    const ACC: AccountId = AccountId(1);
    const CALL: CallId = CallId(7);

    fn at(secs: i64) -> Timestamp {
        T0.plus_secs(secs as f64)
    }
    fn cs_full(call: CallId, st: CallState, dir: CallDirection, uri: &str, status: i32, reason: &str) -> Event {
        Event::CallState { call, account: ACC, state: st, direction: dir, remote_uri: uri.into(), sip_status: status, reason: reason.into() }
    }
    fn cs(st: CallState) -> Event {
        cs_full(CALL, st, CallDirection::Outgoing, "sip:600@x", 0, "")
    }
    fn media(m: MediaState) -> Event {
        Event::CallMedia { call: CALL, state: m, srtp_active: false, codec: String::new() }
    }
    fn fold(events: &[(Event, i64)]) -> AppState {
        events.iter().fold(AppState::new(), |s, (e, t)| reduce(&s, e, at(*t)))
    }
    fn reg(state: RegistrationState, status: i32, reason: &str) -> Event {
        Event::Registration { account: ACC, state, sip_status: status, reason: reason.into() }
    }

    // ---- registration (From ReducerTests) ----

    #[test]
    fn registration_creates_account_from_event_before_add_returns() {
        let mut s = reduce(&AppState::new(), &reg(RegistrationState::InProgress, 0, ""), T0);
        assert_eq!(s.accounts[&ACC].registration, RegistrationState::InProgress);
        assert!(s.accounts[&ACC].config.is_none());
        s.account_added(ACC, AccountSummary::from_config(&AccountConfiguration::new("1003", "127.0.0.1")));
        assert_eq!(s.accounts[&ACC].config.as_ref().unwrap().username, "1003");
        assert_eq!(s.accounts[&ACC].registration, RegistrationState::InProgress, "config merge keeps event state");
    }

    #[test]
    fn registration_transitions_and_duplicates() {
        let r = reg(RegistrationState::Registered, 200, "OK");
        let once = fold(&[(r.clone(), 0)]);
        let twice = fold(&[(r.clone(), 0), (r, 1)]);
        assert_eq!(once, twice);
        let failed = reduce(&twice, &reg(RegistrationState::Failed, 403, "Forbidden"), T0);
        let a = &failed.accounts[&ACC];
        assert_eq!((a.registration, a.last_sip_status, a.last_reason.as_str()), (RegistrationState::Failed, 403, "Forbidden"));
    }

    #[test]
    fn unknown_registration_state_is_stored() {
        let s = reduce(&AppState::new(), &reg(RegistrationState::Unknown(42), 0, ""), T0);
        assert_eq!(s.accounts[&ACC].registration, RegistrationState::Unknown(42));
    }

    #[test]
    fn late_registration_event_for_removed_account_ignored() {
        let mut s = fold(&[(reg(RegistrationState::Registered, 200, ""), 0)]);
        s.account_removed(ACC);
        assert!(!s.accounts.contains_key(&ACC));
        s = reduce(&s, &reg(RegistrationState::Unregistered, 0, ""), T0);
        assert!(!s.accounts.contains_key(&ACC), "no ghost account");
        s.account_added(ACC, AccountSummary::from_config(&AccountConfiguration::new("a", "d"))); // id reuse
        s = reduce(&s, &reg(RegistrationState::Registered, 200, ""), T0);
        assert_eq!(s.accounts[&ACC].registration, RegistrationState::Registered);
    }

    // ---- calls ----

    #[test]
    fn outgoing_lifecycle_and_start_time() {
        let s = fold(&[
            (cs(CallState::Dialing), 0), (cs(CallState::Ringing), 1), (cs(CallState::Connecting), 2), (cs(CallState::Active), 3),
            (Event::CallMedia { call: CALL, state: MediaState::Active, srtp_active: true, codec: "opus".into() }, 3),
        ]);
        let c = &s.calls[&CALL];
        assert_eq!((c.state, c.direction, c.start_time), (CallState::Active, CallDirection::Outgoing, Some(at(3))));
        assert_eq!((c.media, c.srtp_active, c.codec.as_str()), (MediaState::Active, true, "opus"));
        assert_eq!(c.duration_secs(at(10)), Some(7.0));
        let d = reduce(&s, &cs(CallState::Active), at(50));
        assert_eq!(d.calls[&CALL].start_time, Some(at(3)), "duplicate ACTIVE does not move the start time");
    }

    #[test]
    fn media_event_before_call_state_creates_entry() {
        let mut s = reduce(&AppState::new(), &Event::CallMedia { call: CALL, state: MediaState::Active, srtp_active: true, codec: "PCMU".into() }, T0);
        assert_eq!(s.calls[&CALL].codec, "PCMU");
        assert_eq!(s.calls[&CALL].state, CallState::Idle);
        assert_eq!(s.calls[&CALL].direction, CallDirection::Unknown(-1));
        s = reduce(&s, &cs_full(CALL, CallState::Active, CallDirection::Outgoing, "sip:a@b", 0, ""), T0);
        let c = &s.calls[&CALL];
        assert_eq!((c.remote_uri.as_str(), c.direction, c.codec.as_str()), ("sip:a@b", CallDirection::Outgoing, "PCMU"));
        assert_eq!(s.calls.len(), 1);
        assert_eq!(s.audio_focus, Some(CALL), "media ACTIVE before call state ACTIVE keeps the media line and the focus");
    }

    #[test]
    fn events_after_ended_are_ignored() {
        let ended = fold(&[(cs(CallState::Active), 0), (cs_full(CALL, CallState::Ended, CallDirection::Outgoing, "sip:600@x", 200, ""), 5)]);
        assert_eq!(ended.calls[&CALL].end_time, Some(at(5)));
        assert_eq!(ended.calls[&CALL].duration_secs(at(99)), Some(5.0), "duration frozen");
        let later = [
            cs(CallState::Active),
            cs(CallState::Ringing),
            cs_full(CALL, CallState::Ended, CallDirection::Outgoing, "sip:600@x", 486, ""),
            Event::CallMedia { call: CALL, state: MediaState::Error, srtp_active: false, codec: "x".into() },
            Event::Dtmf { call: CALL, digit: '5' },
            Event::CallTransfer { account: ACC, call: CALL, state: TransferState::Requested, sip_status: 0, reason: String::new() },
        ];
        for e in later {
            assert_eq!(reduce(&ended, &e, at(60)), ended, "{e:?}");
        }
    }

    #[test]
    fn duplicate_events_are_idempotent() {
        let evs = [cs(CallState::Dialing), cs(CallState::Ringing), Event::CallMedia { call: CALL, state: MediaState::Active, srtp_active: false, codec: "a".into() }];
        let once = fold(&evs.iter().cloned().map(|e| (e, 0)).collect::<Vec<_>>());
        let twice = fold(&evs.iter().cloned().flat_map(|e| [(e.clone(), 0), (e, 0)]).collect::<Vec<_>>());
        assert_eq!(once, twice);
    }

    #[test]
    fn unknown_enums_and_event_types() {
        let mut s = reduce(&AppState::new(), &cs_full(CALL, CallState::Unknown(99), CallDirection::Unknown(5), "sip:600@x", 0, ""), T0);
        assert_eq!(s.calls[&CALL].state, CallState::Unknown(99));
        s = reduce(&s, &cs_full(CALL, CallState::Active, CallDirection::Incoming, "sip:600@x", 0, ""), T0);
        s = reduce(&s, &cs_full(CALL, CallState::Active, CallDirection::Unknown(5), "", 0, ""), T0);
        assert_eq!(s.calls[&CALL].direction, CallDirection::Incoming, "unknown direction does not erase a known one");
        assert_eq!(s.calls[&CALL].remote_uri, "sip:600@x", "empty URI does not erase a known one");
        assert_eq!(reduce(&s, &Event::Unknown { type_id: 77 }, T0), s);
        let m = reduce(&s, &Event::CallMedia { call: CALL, state: MediaState::Unknown(9), srtp_active: false, codec: String::new() }, T0);
        assert_eq!(m.calls[&CALL].media, MediaState::Unknown(9));
    }

    #[test]
    fn dtmf_for_unknown_call_does_not_create_entry() {
        assert!(reduce(&AppState::new(), &Event::Dtmf { call: CALL, digit: '1' }, T0).calls.is_empty());
    }

    #[test]
    fn call_that_ends_without_being_seen_is_recorded_as_ended() {
        let s = reduce(&AppState::new(), &cs_full(CALL, CallState::Ended, CallDirection::Outgoing, "sip:600@x", 486, "Busy Here"), T0);
        let c = &s.calls[&CALL];
        assert_eq!((c.state, c.sip_status, c.start_time), (CallState::Ended, 486, None));
    }

    #[test]
    fn media_local_hold_mirrors_into_hold_flag() {
        let mut s = fold(&[(cs(CallState::Active), 0), (media(MediaState::LocalHold), 1)]);
        assert!(s.calls[&CALL].is_locally_held());
        s = reduce(&s, &media(MediaState::Active), T0);
        assert!(!s.calls[&CALL].is_locally_held());
    }

    // ---- focused call ----

    #[test]
    fn focused_call_priority() {
        let (a, b, c) = (CallId(1), CallId(2), CallId(3));
        let ev = |id, st, dir| cs_full(id, st, dir, "sip:x@y", 0, "");
        let m = |id, m| Event::CallMedia { call: id, state: m, srtp_active: false, codec: String::new() };
        let mut s = fold(&[(ev(a, CallState::Active, CallDirection::Outgoing), 0), (m(a, MediaState::Active), 0)]);
        assert_eq!(s.focused_call().map(|c| c.id), Some(a));
        s = reduce(&s, &ev(b, CallState::Incoming, CallDirection::Incoming), T0);
        assert_eq!(s.focused_call().map(|c| c.id), Some(b), "incoming call wins");
        s = reduce(&s, &ev(b, CallState::Ended, CallDirection::Incoming), T0);
        assert_eq!(s.focused_call().map(|c| c.id), Some(a), "ended calls lose to live ones");
        s = reduce(&s, &m(a, MediaState::LocalHold), T0);
        s = reduce(&s, &ev(c, CallState::Active, CallDirection::Outgoing), T0);
        assert_eq!(s.focused_call().map(|c| c.id), Some(c), "unheld active beats held");
        s = reduce(&reduce(&s, &ev(a, CallState::Ended, CallDirection::Outgoing), T0), &ev(c, CallState::Ended, CallDirection::Outgoing), T0);
        assert_eq!(s.focused_call().map(|c| c.id), Some(c), "all ended: most recently created");
        s.dismiss_call(c);
        s.dismiss_call(a);
        s.dismiss_call(b);
        assert!(s.focused_call().is_none());
    }

    #[test]
    fn call_list_is_in_creation_order() {
        let ids = [5, 3, 9].map(CallId);
        let s = ids.iter().fold(AppState::new(), |s, id| reduce(&s, &cs_full(*id, CallState::Dialing, CallDirection::Outgoing, "sip:x@y", 0, ""), T0));
        let got: Vec<_> = s.call_list().iter().map(|c| c.id).collect();
        assert_eq!(got, ids);
    }

    #[test]
    fn audio_devices_changed_bumps_revision_only() {
        let s = fold(&[(cs(CallState::Active), 0), (media(MediaState::Active), 0)]);
        let n = reduce(&s, &Event::AudioDevicesChanged, T0);
        let mut expected = s.clone();
        expected.audio_devices_revision = 1;
        assert_eq!(n, expected);
    }

    #[test]
    fn history_changed_bumps_revision_only() {
        let s0 = AppState::new();
        let s1 = reduce(&s0, &Event::HistoryChanged, T0);
        assert_eq!(s1.history_revision, 1);
        assert_eq!(reduce(&s1, &Event::HistoryChanged, T0).history_revision, 2);
        assert_eq!(s1.calls, s0.calls);
    }

    // ---- missed calls (From MenuBarTests.MissedCallReducerTests) ----

    fn mc(id: i32, st: CallState, dir: CallDirection) -> Event {
        cs_full(CallId(id), st, dir, &format!("sip:a{id}@x"), 0, "")
    }
    fn foldm(events: &[Event], from: AppState) -> AppState {
        events.iter().fold(from, |s, e| reduce(&s, e, T0))
    }
    const IN: CallDirection = CallDirection::Incoming;

    #[test]
    fn ringing_then_ended_is_missed() {
        let s = foldm(&[mc(1, CallState::Incoming, IN), mc(1, CallState::Ended, IN)], AppState::new());
        assert_eq!(s.missed_calls.iter().map(|m| m.id).collect::<Vec<_>>(), [CallId(1)]);
        assert_eq!((s.missed_calls[0].remote_uri.as_str(), s.missed_calls[0].time), ("sip:a1@x", T0));
    }

    #[test]
    fn answered_or_outgoing_or_handled_or_unseen_is_not_missed() {
        let none = |evs: &[Event], from| foldm(evs, from).missed_calls.is_empty();
        assert!(none(&[mc(1, CallState::Incoming, IN), mc(1, CallState::Connecting, IN), mc(1, CallState::Active, IN), mc(1, CallState::Ended, IN)], AppState::new()));
        assert!(none(&[mc(1, CallState::Incoming, IN), mc(1, CallState::Connecting, IN), mc(1, CallState::Ended, IN)], AppState::new()), "failed after answering");
        let out = CallDirection::Outgoing;
        assert!(none(&[mc(1, CallState::Dialing, out), mc(1, CallState::Ringing, out), mc(1, CallState::Ended, out)], AppState::new()));
        let mut s = foldm(&[mc(1, CallState::Incoming, IN)], AppState::new());
        s.mark_user_handled(CallId(1));
        assert!(none(&[mc(1, CallState::Ended, IN)], s));
        assert!(none(&[mc(1, CallState::Ended, IN)], AppState::new()), "ended without prior ringing");
    }

    #[test]
    fn duplicate_ended_events_count_once_and_cap_keeps_newest() {
        assert_eq!(foldm(&[mc(1, CallState::Incoming, IN), mc(1, CallState::Ended, IN), mc(1, CallState::Ended, IN)], AppState::new()).missed_calls.len(), 1);
        let evs: Vec<Event> = (1..=150).flat_map(|i| [mc(i, CallState::Incoming, IN), mc(i, CallState::Ended, IN)]).collect();
        let mut s = foldm(&evs, AppState::new());
        assert_eq!(s.missed_calls.len(), AppState::MISSED_CALL_LIMIT);
        assert_eq!(s.missed_calls.last().map(|m| m.id), Some(CallId(150)), "newest kept");
        s.clear_missed_calls();
        assert!(s.missed_calls.is_empty());
    }

    // ---- transfer (From TransferTests.TransferReducerTests) ----

    fn tr(s: TransferState, status: i32, reason: &str) -> Event {
        Event::CallTransfer { account: ACC, call: CALL, state: s, sip_status: status, reason: reason.into() }
    }
    fn tfold(events: &[Event]) -> Option<CallInfo> {
        events.iter().fold(AppState::new(), |s, e| reduce(&s, e, T0)).calls.get(&CALL).cloned()
    }
    fn phase(events: &[Event]) -> Option<TransferPhase> {
        tfold(events)?.transfer.map(|t| t.phase)
    }
    use TransferState as TS;

    #[test]
    fn transfer_forward_progression_and_status_follows_the_latest_event() {
        let base = vec![cs(CallState::Active)];
        let with = |extra: Vec<Event>| [base.clone(), extra].concat();
        assert!(tfold(&base).unwrap().transfer.is_none());
        assert_eq!(phase(&with(vec![tr(TS::Requested, 0, "")])), Some(TransferPhase::Requested));
        assert_eq!(phase(&with(vec![tr(TS::Requested, 0, ""), tr(TS::Accepted, 202, "Accepted")])), Some(TransferPhase::Accepted));
        let prog = tfold(&with(vec![tr(TS::Requested, 0, ""), tr(TS::Accepted, 202, ""), tr(TS::Progress, 100, "Trying"), tr(TS::Progress, 180, "Ringing")])).unwrap();
        let t = prog.transfer.unwrap();
        assert_eq!((t.phase, t.sip_status, t.reason.as_str()), (TransferPhase::Progress, 180, "Ringing"), "progress repeats and the newest status wins");
        let done = tfold(&with(vec![tr(TS::Requested, 0, ""), tr(TS::Accepted, 0, ""), tr(TS::Progress, 180, ""), tr(TS::Succeeded, 200, "OK")])).unwrap();
        assert_eq!(done.transfer.unwrap().phase, TransferPhase::Succeeded);
        assert_eq!(done.state, CallState::Active, "the core ends our leg later with its own call state event");
    }

    #[test]
    fn transfer_accepted_may_be_skipped_and_states_never_move_backwards() {
        let a = cs(CallState::Active);
        assert_eq!(phase(&[a.clone(), tr(TS::Requested, 0, ""), tr(TS::Progress, 100, "")]), Some(TransferPhase::Progress));
        assert_eq!(phase(&[a.clone(), tr(TS::Requested, 0, ""), tr(TS::Succeeded, 200, "")]), Some(TransferPhase::Succeeded));
        assert_eq!(phase(&[a.clone(), tr(TS::Progress, 180, "")]), Some(TransferPhase::Progress), "a missing REQUESTED does not lose the transfer");
        assert_eq!(phase(&[a.clone(), tr(TS::Progress, 180, ""), tr(TS::Accepted, 202, "")]), Some(TransferPhase::Progress));
        assert_eq!(phase(&[a.clone(), tr(TS::Progress, 180, ""), tr(TS::Requested, 0, "")]), Some(TransferPhase::Progress));
        assert_eq!(phase(&[a.clone(), tr(TS::Accepted, 0, ""), tr(TS::Requested, 0, "")]), Some(TransferPhase::Accepted));
        assert_eq!(tfold(&[a.clone(), tr(TS::Progress, 180, ""), tr(TS::Accepted, 202, "")]).unwrap().transfer.unwrap().sip_status, 180);
        assert_eq!(phase(&[a, tr(TS::Requested, 0, ""), tr(TS::Requested, 0, "")]), Some(TransferPhase::Requested), "duplicates are idempotent");
    }

    #[test]
    fn transfer_succeeded_is_final() {
        let base = vec![cs(CallState::Active), tr(TS::Requested, 0, ""), tr(TS::Succeeded, 200, "")];
        for later in [tr(TS::Failed, 603, ""), tr(TS::Progress, 180, ""), tr(TS::Requested, 0, ""), tr(TS::Accepted, 0, "")] {
            assert_eq!(phase(&[base.clone(), vec![later]].concat()), Some(TransferPhase::Succeeded));
        }
    }

    #[test]
    fn transfer_failed_is_final_until_a_new_transfer_starts() {
        let failed = vec![cs(CallState::Active), tr(TS::Requested, 0, ""), tr(TS::Accepted, 202, ""), tr(TS::Failed, 486, "Busy Here")];
        let f = tfold(&failed).unwrap();
        let t = f.transfer.clone().unwrap();
        assert_eq!((t.phase, t.sip_status, t.reason.as_str()), (TransferPhase::Failed, 486, "Busy Here"));
        assert_eq!(f.state, CallState::Active, "a failed transfer leaves the call as it was");
        for stray in [tr(TS::Progress, 180, ""), tr(TS::Succeeded, 200, ""), tr(TS::Accepted, 202, "")] {
            assert_eq!(phase(&[failed.clone(), vec![stray]].concat()), Some(TransferPhase::Failed), "stray events after a failure are ignored");
        }
        let mut s = failed.iter().fold(AppState::new(), |s, e| reduce(&s, e, T0));
        s.dismiss_transfer_message(CALL);
        assert!(s.calls[&CALL].transfer.as_ref().unwrap().message_dismissed);
        s = reduce(&s, &tr(TS::Requested, 0, ""), T0);
        let t = s.calls[&CALL].transfer.clone().unwrap();
        assert_eq!((t.phase, t.message_dismissed), (TransferPhase::Requested, false), "a retry starts over and resets the dismissed flag");
        s = reduce(&s, &tr(TS::Succeeded, 200, ""), T0);
        assert_eq!(s.calls[&CALL].transfer.as_ref().unwrap().phase, TransferPhase::Succeeded);
    }

    // Core: "our call ends before a final status: FAILED with sip_status 0 right before ENDED".
    #[test]
    fn transfer_failed_right_before_ended_and_nothing_after_ended() {
        let ended = tfold(&[cs(CallState::Active), tr(TS::Requested, 0, ""), tr(TS::Failed, 0, "call ended"), cs(CallState::Ended)]).unwrap();
        let t = ended.transfer.unwrap();
        assert_eq!((ended.state, t.phase, t.sip_status), (CallState::Ended, TransferPhase::Failed, 0), "a reported failure stays a failure");
        assert_eq!(tfold(&[cs(CallState::Active), cs(CallState::Ended), tr(TS::Requested, 0, "")]).unwrap().transfer, None, "nothing counts after ENDED");
    }

    // NEW: after ACCEPTED/PROGRESS the call simply ENDS: the outcome is unknown, never "failed".
    #[test]
    fn transfer_outcome_unknown_when_the_call_ends_after_accepted_or_progress() {
        for mid in [vec![tr(TS::Requested, 0, ""), tr(TS::Accepted, 202, "Accepted")], vec![tr(TS::Requested, 0, ""), tr(TS::Accepted, 202, ""), tr(TS::Progress, 180, "Ringing")], vec![tr(TS::Progress, 100, "")]] {
            let mut evs = vec![cs(CallState::Active)];
            evs.extend(mid);
            evs.push(cs_full(CALL, CallState::Ended, CallDirection::Outgoing, "sip:600@x", 200, "Normal call clearing"));
            let c = tfold(&evs).unwrap();
            let t = c.transfer.clone().unwrap();
            assert_eq!(t.phase, TransferPhase::OutcomeUnknown, "{evs:?}");
            assert!(!t.is_in_progress());
            let card = CallCardPresentation::make(&c, None);
            assert_eq!(card.state.text, "Call ended", "not 'Failed', not 'Transferred'");
            let tp = card.transfer.unwrap();
            assert!(!tp.text.to_lowercase().contains("fail") && !tp.text.contains("Transferring"), "{}", tp.text);
            // Nothing after ENDED changes it.
            for later in [tr(TS::Failed, 603, ""), tr(TS::Succeeded, 200, ""), tr(TS::Requested, 0, "")] {
                assert_eq!(phase(&[evs.clone(), vec![later]].concat()), Some(TransferPhase::OutcomeUnknown));
            }
        }
        // A transfer that already succeeded or failed is not touched by the end of the call.
        let ok = tfold(&[cs(CallState::Active), tr(TS::Requested, 0, ""), tr(TS::Succeeded, 200, ""), cs(CallState::Ended)]).unwrap();
        assert_eq!(ok.transfer.unwrap().phase, TransferPhase::Succeeded);
        let plain = tfold(&[cs(CallState::Active), cs(CallState::Ended)]).unwrap();
        assert_eq!(plain.transfer, None, "no transfer was started: nothing to report");
    }

    #[test]
    fn success_then_ended_gives_transferred_presentation() {
        let c = tfold(&[cs(CallState::Active), tr(TS::Requested, 0, ""), tr(TS::Succeeded, 200, ""), cs_full(CALL, CallState::Ended, CallDirection::Outgoing, "sip:600@x", 200, "Normal call clearing")]).unwrap();
        assert_eq!(CallCardPresentation::make(&c, None).state.text, "Transferred");
        let plain = tfold(&[cs(CallState::Active), cs_full(CALL, CallState::Ended, CallDirection::Outgoing, "sip:600@x", 200, "")]).unwrap();
        assert_eq!(CallCardPresentation::make(&plain, None).state.text, "Call ended");
    }

    #[test]
    fn ignored_non_transfer_values_and_unknown_call_creates_entry() {
        assert!(tfold(&[cs(CallState::Active), tr(TS::NotATransfer, 0, "")]).unwrap().transfer.is_none());
        assert!(tfold(&[cs(CallState::Active), tr(TS::Unknown(42), 0, "")]).unwrap().transfer.is_none());
        assert_eq!(phase(&[tr(TS::Requested, 0, "")]), Some(TransferPhase::Requested));
    }

    // ---- audio state (NEW) ----

    #[test]
    fn audio_state_is_folded_and_is_idempotent() {
        let ev = |s, r: &str| Event::AudioState { state: s, reason: r.into() };
        let s = reduce(&AppState::new(), &ev(AudioState::Opening, ""), T0);
        assert_eq!(s.audio, AudioStatus::Opening);
        assert_eq!(reduce(&s, &ev(AudioState::Opening, ""), T0), s);
        let f = reduce(&s, &ev(AudioState::Failed, "no microphone"), T0);
        assert_eq!(f.audio, AudioStatus::Failed { reason: "no microphone".into() });
        assert_eq!(reduce(&f, &ev(AudioState::Open, ""), T0).audio, AudioStatus::Open);
        assert_eq!(reduce(&f, &ev(AudioState::Closed, ""), T0).audio, AudioStatus::Idle);
        let w = reduce(&f, &ev(AudioState::WaitingForSession, ""), T0);
        assert_eq!(w.audio, AudioStatus::WaitingForSession);
        assert_eq!(reduce(&w, &ev(AudioState::WaitingForSession, ""), T0), w);
        assert_eq!(f.calls, s.calls, "the audio state never touches calls");
    }
}
