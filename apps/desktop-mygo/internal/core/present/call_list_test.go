package present

import (
	"reflect"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
)

const (
	cA   = domain.CallID(1)
	cB   = domain.CallID(2)
	cC   = domain.CallID(3)
	cAcc = domain.AccountID(1)
)

func clUri(id domain.CallID) string { return "sip:" + string(rune('0'+int(id))) + "@x" }

func cs(id domain.CallID, st domain.CallState, dir domain.CallDirection, status int32) domain.Event {
	return domain.CallStateEvent{Call: id, Account: cAcc, State: st, Direction: dir, RemoteURI: clUri(id), SipStatus: status}
}
func csOut(id domain.CallID, st domain.CallState) domain.Event {
	return cs(id, st, domain.DirectionOutgoing, 0)
}
func csIn(id domain.CallID, st domain.CallState) domain.Event {
	return cs(id, st, domain.DirectionIncoming, 0)
}
func media(id domain.CallID, m domain.MediaState) domain.Event { return mediaEvent(id, m) }

func rowOf(rs []CallRowPresentation, id domain.CallID) CallRowPresentation {
	for _, r := range rs {
		if r.ID == id {
			return r
		}
	}
	panic("row not found")
}

func rowIDs(rs []CallRowPresentation) []domain.CallID {
	ids := []domain.CallID{}
	for _, r := range rs {
		ids = append(ids, r.ID)
	}
	return ids
}

// Rust: call_list.rs::focus_table
// CORE-236 CORE-243
func TestFocusTable(t *testing.T) {
	d, a := domain.CallDialing, domain.CallActive
	type row struct {
		name            string
		events          []domain.Event
		focus           domain.Option[domain.CallID]
		held            []domain.CallID
		unfocusedActive []domain.CallID
	}
	some := domain.Some[domain.CallID]
	none := domain.None[domain.CallID]()
	rows := []row{
		{"first call answered", []domain.Event{csOut(cA, d), csOut(cA, a), media(cA, domain.MediaActive)}, some(cA), nil, nil},
		{"dialling alone never takes the focus",
			[]domain.Event{csOut(cA, a), media(cA, domain.MediaActive), csOut(cB, d), csOut(cB, domain.CallRinging)}, some(cA), nil, nil},
		{"answer during active call: other becomes localHold, answered call focused",
			[]domain.Event{csOut(cA, a), media(cA, domain.MediaActive), csIn(cB, domain.CallIncoming), csIn(cB, a), media(cB, domain.MediaActive), media(cA, domain.MediaLocalHold)},
			some(cB), []domain.CallID{cA}, nil},
		{"call waiting that only rings does not take the focus",
			[]domain.Event{csOut(cA, a), media(cA, domain.MediaActive), csIn(cB, domain.CallIncoming)}, some(cA), nil, nil},
		{"resume swap: resumed call focused, the other held",
			[]domain.Event{csOut(cA, a), media(cA, domain.MediaActive), csOut(cB, a), media(cB, domain.MediaActive), media(cA, domain.MediaLocalHold), media(cA, domain.MediaActive), media(cB, domain.MediaLocalHold)},
			some(cA), []domain.CallID{cB}, nil},
		{"swap events in the other order",
			[]domain.Event{csOut(cA, a), media(cA, domain.MediaActive), csOut(cB, a), media(cB, domain.MediaActive), media(cA, domain.MediaLocalHold), media(cB, domain.MediaLocalHold), media(cA, domain.MediaActive)},
			some(cA), []domain.CallID{cB}, nil},
		{"focused call ends: nothing resumes, no focus",
			[]domain.Event{csOut(cA, a), media(cA, domain.MediaActive), csOut(cB, a), media(cB, domain.MediaActive), media(cA, domain.MediaLocalHold), cs(cB, domain.CallEnded, domain.DirectionOutgoing, 200)},
			none, []domain.CallID{cA}, nil},
		{"automatic hold refused: first call stays ACTIVE but is no longer focused",
			[]domain.Event{csOut(cA, a), media(cA, domain.MediaActive), csOut(cB, a), media(cB, domain.MediaActive)}, some(cB), nil, []domain.CallID{cA}},
		{"early media of a second outgoing call takes the focus while it is still ringing",
			[]domain.Event{csOut(cA, a), media(cA, domain.MediaActive), csOut(cB, d), csOut(cB, domain.CallRinging), media(cB, domain.MediaActive), media(cA, domain.MediaLocalHold)},
			some(cB), []domain.CallID{cA}, nil},
		{"user holds the focused call: it stays 'focused' but is held",
			[]domain.Event{csOut(cA, a), media(cA, domain.MediaActive), media(cA, domain.MediaLocalHold)}, some(cA), []domain.CallID{cA}, nil},
		{"repeated ACTIVE for the unfocused call does not steal the focus",
			[]domain.Event{csOut(cA, a), media(cA, domain.MediaActive), csOut(cB, a), media(cB, domain.MediaActive), media(cA, domain.MediaActive)}, some(cB), nil, []domain.CallID{cA}},
		{"remote resume does not take the focus",
			[]domain.Event{csOut(cA, a), media(cA, domain.MediaActive), csOut(cB, a), media(cB, domain.MediaActive), media(cA, domain.MediaRemoteHold), media(cA, domain.MediaActive)},
			some(cB), nil, []domain.CallID{cA}},
		{"media ACTIVE before call state ACTIVE (core order) still focuses",
			[]domain.Event{media(cA, domain.MediaActive), csOut(cA, a)}, some(cA), nil, nil},
	}
	contains := func(ids []domain.CallID, id domain.CallID) bool {
		for _, v := range ids {
			if v == id {
				return true
			}
		}
		return false
	}
	for _, r := range rows {
		s := foldEvents(r.events...)
		eq(t, s.AudioFocus, r.focus, r.name)
		for _, id := range []domain.CallID{cA, cB} {
			call, ok := s.Calls[id]
			if !ok || call.IsEnded() {
				continue
			}
			eq(t, call.Media == domain.MediaLocalHold, contains(r.held, id), r.name+": held")
			badge := StateFor(en, call, s.AudioFocus)
			eq(t, badge.Text == "Active (not on speaker)", contains(r.unfocusedActive, id), r.name+": unfocused")
		}
	}
}

// Rust: call_list.rs::focused_call_ended_then_held_calls_list_switch_prominent
// CORE-222 CORE-240
func TestFocusedCallEndedThenHeldCallsListSwitchProminent(t *testing.T) {
	s := foldEvents(csOut(cA, domain.CallActive), media(cA, domain.MediaActive), csOut(cB, domain.CallActive), media(cB, domain.MediaActive), media(cA, domain.MediaLocalHold), csOut(cB, domain.CallEnded))
	isTrue(t, s.AudioFocus.IsNone())
	isTrue(t, !s.HasCallOnSpeaker())
	r := Rows(en, s)
	ra := rowOf(r, cA)
	eqSlice(t, ra.Actions, []CallRowAction{RowSwitchTo, RowTransfer, RowHangUp})
	eq(t, ra.Prominent, domain.Some(RowSwitchTo))
	isTrue(t, NothingOnSpeakerHint(en, s).IsSome())
	isTrue(t, ExpandedCallID(s).IsNone(), "a held call stays a row so Switch is visible")
	eq(t, ExpandedCallID(foldEvents(csOut(cA, domain.CallDialing))), domain.Some(cA))
}

// Rust: call_list.rs::row_action_mapping
// CORE-225 CORE-226 CORE-227 CORE-228 CORE-229 CORE-230 CORE-231 CORE-234
func TestRowActionMapping(t *testing.T) {
	info := func(st domain.CallState, m domain.MediaState) domain.CallInfo {
		c := foldEvents(csOut(cA, st), media(cA, m)).Calls[cA]
		c.State = st
		c.Media = m
		return c
	}
	a := func(st domain.CallState, m domain.MediaState, focus domain.Option[domain.CallID]) []CallRowAction {
		return ActionsFor(info(st, m), focus)
	}
	S := struct{ Incoming, Dialing, Ringing, Connecting, Active, Ended domain.CallState }{domain.CallIncoming, domain.CallDialing, domain.CallRinging, domain.CallConnecting, domain.CallActive, domain.CallEnded}
	const (
		inactive = domain.MediaInactive
		active   = domain.MediaActive
		lhold    = domain.MediaLocalHold
		rhold    = domain.MediaRemoteHold
		merr     = domain.MediaError
	)
	fA, fB, fN := domain.Some(cA), domain.Some(cB), domain.None[domain.CallID]()
	eqSlice(t, a(S.Incoming, inactive, fN), []CallRowAction{RowAnswer, RowDecline})
	eqSlice(t, a(S.Dialing, inactive, fN), []CallRowAction{RowHangUp})
	eqSlice(t, a(S.Ringing, active, fA), []CallRowAction{RowHangUp})
	eqSlice(t, a(S.Connecting, inactive, fN), []CallRowAction{RowHangUp})
	eqSlice(t, a(S.Active, active, fA), []CallRowAction{RowHold, RowTransfer, RowHangUp})
	eqSlice(t, a(S.Active, active, fB), []CallRowAction{RowSwitchTo, RowHold, RowTransfer, RowHangUp})
	eqSlice(t, a(S.Active, active, fN), []CallRowAction{RowSwitchTo, RowHold, RowTransfer, RowHangUp})
	eqSlice(t, a(S.Active, lhold, fB), []CallRowAction{RowSwitchTo, RowTransfer, RowHangUp})
	eqSlice(t, a(S.Active, lhold, fA), []CallRowAction{RowSwitchTo, RowTransfer, RowHangUp})
	eqSlice(t, a(S.Active, rhold, fA), []CallRowAction{RowTransfer, RowHangUp})
	eqSlice(t, a(S.Active, rhold, fB), []CallRowAction{RowSwitchTo, RowTransfer, RowHangUp})
	eqSlice(t, a(S.Active, merr, fA), []CallRowAction{RowTransfer, RowHangUp})
	eqSlice(t, a(S.Ended, inactive, fN), []CallRowAction{RowDismiss})
	for _, st := range []domain.CallState{S.Incoming, S.Dialing, S.Ringing, S.Connecting, S.Active, S.Ended} {
		for _, m := range []domain.MediaState{inactive, active, lhold, rhold, merr} {
			acts := a(st, m, fA)
			eq(t, containsRowAction(acts, RowTransfer), st == S.Active, "blind transfer only on ACTIVE calls", st, m)
		}
	}
	isTrue(t, len(a(domain.CallState(9), active, fN)) == 0)
}

// Rust: call_list.rs::incoming_row_is_answer_decline_and_answer_prominent
// CORE-222 CORE-223 CORE-240
func TestIncomingRowIsAnswerDeclineAndAnswerProminent(t *testing.T) {
	s := foldEvents(csOut(cA, domain.CallActive), media(cA, domain.MediaActive), csIn(cB, domain.CallIncoming))
	r := Rows(en, s)
	rb := rowOf(r, cB)
	eqSlice(t, rb.Actions, []CallRowAction{RowAnswer, RowDecline})
	eq(t, rb.Prominent, domain.Some(RowAnswer))
	ra := rowOf(r, cA)
	eqSlice(t, ra.Actions, []CallRowAction{RowHold, RowTransfer, RowHangUp})
	isTrue(t, ra.Prominent.IsNone())
	isTrue(t, ra.OnSpeaker)
	eq(t, ExpandedCallID(s), domain.Some(cA))
}

// Rust: call_list.rs::banner_call_has_no_duplicate_row_but_other_calls_remain
// CORE-224
func TestBannerCallHasNoDuplicateRowButOtherCallsRemain(t *testing.T) {
	onlyIncoming := foldEvents(csIn(cB, domain.CallIncoming))
	isTrue(t, len(RowsBelowIncomingBanner(en, onlyIncoming)) == 0)
	eq(t, len(Rows(en, onlyIncoming)), 1, "the complete list remains available to other consumers")

	waiting := foldEvents(csOut(cA, domain.CallActive), media(cA, domain.MediaActive), csIn(cB, domain.CallIncoming))
	visible := RowsBelowIncomingBanner(en, waiting)
	eqSlice(t, rowIDs(visible), []domain.CallID{cA})
	isTrue(t, visible[0].OnSpeaker)
	eq(t, ExpandedCallID(waiting), domain.Some(cA))

	multiple := state.Reduce(waiting, csIn(cC, domain.CallIncoming), t0)
	visible = RowsBelowIncomingBanner(en, multiple)
	eqSlice(t, rowIDs(visible), []domain.CallID{cA, cC})
	eqSlice(t, visible[1].Actions, []CallRowAction{RowAnswer, RowDecline})

	held := state.Reduce(multiple, media(cA, domain.MediaLocalHold), t0)
	eqSlice(t, RowsBelowIncomingBanner(en, held)[0].Actions, []CallRowAction{RowSwitchTo, RowTransfer, RowHangUp})

	firstEnded := state.Reduce(multiple, csIn(cB, domain.CallEnded), t0)
	eq(t, incomingBannerCall(firstEnded).Unwrap(), cC)
	visible = RowsBelowIncomingBanner(en, firstEnded)
	eqSlice(t, rowIDs(visible), []domain.CallID{cA, cB})
	eqSlice(t, visible[1].Actions, []CallRowAction{RowDismiss})
	one := foldEvents(csOut(cA, domain.CallActive))
	isTrue(t, reflect.DeepEqual(RowsBelowIncomingBanner(en, one), Rows(en, one)))
}

// Rust: call_list.rs::unfocused_active_badge_is_truthful
// CORE-235
func TestUnfocusedActiveBadgeIsTruthful(t *testing.T) {
	s := foldEvents(csOut(cA, domain.CallActive), media(cA, domain.MediaActive), csOut(cB, domain.CallActive), media(cB, domain.MediaActive))
	ra := rowOf(Rows(en, s), cA)
	eq(t, ra.State.Text, "Active (not on speaker)")
	isTrue(t, containsStr(ra.State.Detail.Unwrap(), "silence"))
	eqSlice(t, ra.Actions, []CallRowAction{RowSwitchTo, RowHold, RowTransfer, RowHangUp})
}

func containsStr(s, sub string) bool { return len(sub) == 0 || indexOf(s, sub) >= 0 }

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// Rust: call_list.rs::dtmf_target_is_focused_call_only
// CORE-255
func TestDtmfTargetIsFocusedCallOnly(t *testing.T) {
	s := foldEvents(csOut(cA, domain.CallActive), media(cA, domain.MediaActive), csOut(cB, domain.CallActive), media(cB, domain.MediaActive))
	eq(t, DTMFTarget(s.AudioFocusCall()), domain.Some(cB))
	s = state.Reduce(s, media(cB, domain.MediaLocalHold), t0)
	isTrue(t, DTMFTarget(s.AudioFocusCall()).IsNone(), "focused but held: no tones")
	s = state.Reduce(s, csOut(cB, domain.CallEnded), t0)
	isTrue(t, DTMFTarget(s.AudioFocusCall()).IsNone(), "focused call ended: tones go nowhere, not to another call")
}

// Rust: call_list.rs::four_call_limit_in_state
// CORE-221 CORE-244
func TestFourCallLimitInState(t *testing.T) {
	s := state.NewAppState()
	for i := 1; i <= 4; i++ {
		s = state.Reduce(s, csOut(domain.CallID(i), domain.CallRinging), t0)
	}
	eq(t, len(s.LiveCalls()), 4)
	isTrue(t, !s.CanPlaceCall())
	s = state.Reduce(s, csOut(1, domain.CallEnded), t0)
	isTrue(t, s.CanPlaceCall())
	eq(t, len(Rows(en, s)), 4, "the ended call stays listed until dismissed")
}

// Rust: call_list.rs::hint_texts_and_row_flags_for_unknown_values
// CORE-238 CORE-239 CORE-245
func TestHintTextsAndRowFlagsForUnknownValues(t *testing.T) {
	one := foldEvents(csOut(cA, domain.CallActive), media(cA, domain.MediaLocalHold))
	eq(t, optStr(NothingOnSpeakerHint(en, one)), "Some(This call is not on the speaker. Switch to it to talk.)")
	two := foldEvents(csOut(cA, domain.CallActive), media(cA, domain.MediaLocalHold), csOut(cC, domain.CallActive), media(cC, domain.MediaLocalHold))
	eq(t, optStr(NothingOnSpeakerHint(en, two)), "Some(No call is on the speaker. Switch to the call you want to talk to.)")
	eq(t, optStr(NothingOnSpeakerHint(en, state.NewAppState())), "None")
	u := foldEvents(cs(cA, domain.CallState(9), domain.CallDirection(3), 0))
	isTrue(t, len(Rows(en, u)[0].Actions) == 0)
}

// Rust: call_list.rs::remote_name_of_a_row_is_sanitised
// CORE-223
func TestRemoteNameOfARowIsSanitised(t *testing.T) {
	s := foldEvents(domain.CallStateEvent{Call: cA, Account: 1, State: domain.CallActive, Direction: domain.DirectionOutgoing, RemoteURI: "\"Bo\u202Eb\u0007\" <sip:2@pbx>"})
	eq(t, Rows(en, s)[0].RemoteName, "Bob")
}

// new (no Rust test) CORE-237
func TestRowShowsDuration(t *testing.T) {
	for _, tc := range []struct {
		st   domain.CallState
		conn bool
		want bool
	}{
		{domain.CallConnecting, false, true}, {domain.CallActive, false, true},
		{domain.CallEnded, true, true}, {domain.CallEnded, false, false},
		{domain.CallDialing, false, false}, {domain.CallRinging, false, false}, {domain.CallIncoming, false, false}, {domain.CallIdle, false, false},
	} {
		c := call(tc.st)
		if tc.conn {
			c.StartTime = domain.Some(T0)
		}
		eq(t, rowShowsDuration(c), tc.want, tc.st, tc.conn)
	}
}
