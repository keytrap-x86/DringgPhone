package state

import (
	"fmt"
	"maps"
	"testing"

	"dringgphone/desktop/internal/core/domain"
)

var (
	t0   = domain.TimestampFromSecs(1_000)
	acc  = domain.AccountID(1)
	call = domain.CallID(7)
)

func at(secs int64) domain.Timestamp { return t0.PlusSecs(float64(secs)) }

func csFull(c domain.CallID, st domain.CallState, dir domain.CallDirection, uri string, status int32, reason string) domain.Event {
	return domain.CallStateEvent{Call: c, Account: acc, State: st, Direction: dir, RemoteURI: uri, SipStatus: status, Reason: reason}
}
func cs(st domain.CallState) domain.Event {
	return csFull(call, st, domain.DirectionOutgoing, "sip:600@x", 0, "")
}
func media(m domain.MediaState) domain.Event {
	return domain.CallMediaEvent{Call: call, State: m}
}

type timed struct {
	e domain.Event
	t int64
}

func fold(events ...timed) *AppState {
	s := NewAppState()
	for _, x := range events {
		s = Reduce(s, x.e, at(x.t))
	}
	return s
}
func reg(state domain.RegistrationState, status int32, reason string) domain.Event {
	return domain.RegistrationEvent{Account: acc, State: state, SipStatus: status, Reason: reason}
}

func mustEqual(t *testing.T, got, want *AppState, msg string, args ...any) {
	t.Helper()
	if !got.Equal(want) {
		t.Fatalf("states differ: %s", fmt.Sprintf(msg, args...))
	}
}

// ---- registration (From ReducerTests) ----

// Rust: reducer.rs::registration_creates_account_from_event_before_add_returns
// Parity: CORE-006.
func TestRegistrationCreatesAccountFromEventBeforeAddReturns(t *testing.T) {
	s := Reduce(NewAppState(), reg(domain.RegistrationInProgress, 0, ""), t0)
	if s.Accounts[acc].Registration != domain.RegistrationInProgress {
		t.Error("registration")
	}
	if s.Accounts[acc].Config.IsSome() {
		t.Error("config")
	}
	s.AccountAdded(acc, AccountSummaryFromConfig(domain.NewAccountConfiguration("1003", "127.0.0.1")))
	if s.Accounts[acc].Config.Unwrap().Username != "1003" {
		t.Error("username")
	}
	if s.Accounts[acc].Registration != domain.RegistrationInProgress {
		t.Error("config merge keeps event state")
	}
}

// Rust: reducer.rs::registration_transitions_and_duplicates
// Parity: CORE-003, CORE-004.
func TestRegistrationTransitionsAndDuplicates(t *testing.T) {
	r := reg(domain.RegistrationRegistered, 200, "OK")
	once := fold(timed{r, 0})
	twice := fold(timed{r, 0}, timed{r, 1})
	mustEqual(t, once, twice, "duplicate registration")
	failed := Reduce(twice, reg(domain.RegistrationFailed, 403, "Forbidden"), t0)
	a := failed.Accounts[acc]
	if a.Registration != domain.RegistrationFailed || a.LastSipStatus != 403 || a.LastReason != "Forbidden" {
		t.Errorf("%+v", a)
	}
}

// Rust: reducer.rs::unknown_registration_state_is_stored
// Parity: CORE-005.
func TestUnknownRegistrationStateIsStored(t *testing.T) {
	s := Reduce(NewAppState(), reg(domain.RegistrationStateFromRaw(42), 0, ""), t0)
	if s.Accounts[acc].Registration != domain.RegistrationStateFromRaw(42) {
		t.Error("not stored")
	}
}

// Rust: reducer.rs::late_registration_event_for_removed_account_ignored
// Parity: CORE-003.
func TestLateRegistrationEventForRemovedAccountIgnored(t *testing.T) {
	s := fold(timed{reg(domain.RegistrationRegistered, 200, ""), 0})
	s.AccountRemoved(acc)
	if _, ok := s.Accounts[acc]; ok {
		t.Fatal("still present")
	}
	s = Reduce(s, reg(domain.RegistrationUnregistered, 0, ""), t0)
	if _, ok := s.Accounts[acc]; ok {
		t.Fatal("no ghost account")
	}
	s.AccountAdded(acc, AccountSummaryFromConfig(domain.NewAccountConfiguration("a", "d"))) // id reuse
	s = Reduce(s, reg(domain.RegistrationRegistered, 200, ""), t0)
	if s.Accounts[acc].Registration != domain.RegistrationRegistered {
		t.Error("id reuse")
	}
}

// ---- calls ----

// Rust: reducer.rs::outgoing_lifecycle_and_start_time
// Parity: CORE-010, CORE-018.
func TestOutgoingLifecycleAndStartTime(t *testing.T) {
	s := fold(
		timed{cs(domain.CallDialing), 0}, timed{cs(domain.CallRinging), 1}, timed{cs(domain.CallConnecting), 2}, timed{cs(domain.CallActive), 3},
		timed{domain.CallMediaEvent{Call: call, State: domain.MediaActive, SrtpActive: true, Codec: "opus"}, 3},
	)
	c := s.Calls[call]
	if c.State != domain.CallActive || c.Direction != domain.DirectionOutgoing || c.StartTime != domain.Some(at(3)) {
		t.Errorf("%+v", c)
	}
	if c.Media != domain.MediaActive || !c.SrtpActive || c.Codec != "opus" {
		t.Errorf("media %+v", c)
	}
	if c.DurationSecs(at(10)) != domain.Some(7.0) {
		t.Errorf("duration %v", c.DurationSecs(at(10)))
	}
	d := Reduce(s, cs(domain.CallActive), at(50))
	if d.Calls[call].StartTime != domain.Some(at(3)) {
		t.Error("duplicate ACTIVE does not move the start time")
	}
}

// Rust: reducer.rs::media_event_before_call_state_creates_entry
// Parity: CORE-008, CORE-020.
func TestMediaEventBeforeCallStateCreatesEntry(t *testing.T) {
	s := Reduce(NewAppState(), domain.CallMediaEvent{Call: call, State: domain.MediaActive, SrtpActive: true, Codec: "PCMU"}, t0)
	if s.Calls[call].Codec != "PCMU" || s.Calls[call].State != domain.CallIdle || s.Calls[call].Direction != domain.CallDirectionFromRaw(-1) {
		t.Errorf("%+v", s.Calls[call])
	}
	s = Reduce(s, csFull(call, domain.CallActive, domain.DirectionOutgoing, "sip:a@b", 0, ""), t0)
	c := s.Calls[call]
	if c.RemoteURI != "sip:a@b" || c.Direction != domain.DirectionOutgoing || c.Codec != "PCMU" {
		t.Errorf("%+v", c)
	}
	if len(s.Calls) != 1 {
		t.Error("one call")
	}
	if s.AudioFocus != domain.Some(call) {
		t.Error("media ACTIVE before call state ACTIVE keeps the media line and the focus")
	}
}

// Rust: reducer.rs::events_after_ended_are_ignored
// Parity: CORE-007, CORE-011, CORE-018, CORE-025.
func TestEventsAfterEndedAreIgnored(t *testing.T) {
	ended := fold(timed{cs(domain.CallActive), 0}, timed{csFull(call, domain.CallEnded, domain.DirectionOutgoing, "sip:600@x", 200, ""), 5})
	if ended.Calls[call].EndTime != domain.Some(at(5)) {
		t.Error("end time")
	}
	if ended.Calls[call].DurationSecs(at(99)) != domain.Some(5.0) {
		t.Error("duration frozen")
	}
	later := []domain.Event{
		cs(domain.CallActive),
		cs(domain.CallRinging),
		csFull(call, domain.CallEnded, domain.DirectionOutgoing, "sip:600@x", 486, ""),
		domain.CallMediaEvent{Call: call, State: domain.MediaError, Codec: "x"},
		domain.DtmfEvent{Call: call, Digit: '5'},
		domain.CallTransferEvent{Account: acc, Call: call, State: domain.TransferRequested},
	}
	for _, e := range later {
		mustEqual(t, Reduce(ended, e, at(60)), ended, "%v", e)
	}
}

// Rust: reducer.rs::duplicate_events_are_idempotent
func TestDuplicateEventsAreIdempotent(t *testing.T) {
	evs := []domain.Event{cs(domain.CallDialing), cs(domain.CallRinging), domain.CallMediaEvent{Call: call, State: domain.MediaActive, Codec: "a"}}
	var once, twice []timed
	for _, e := range evs {
		once = append(once, timed{e, 0})
		twice = append(twice, timed{e, 0}, timed{e, 0})
	}
	mustEqual(t, fold(once...), fold(twice...), "duplicates")
}

// Rust: reducer.rs::unknown_enums_and_event_types
// Parity: CORE-002, CORE-009, CORE-017, CORE-021, CORE-035.
func TestUnknownEnumsAndEventTypes(t *testing.T) {
	s := Reduce(NewAppState(), csFull(call, domain.CallStateFromRaw(99), domain.CallDirectionFromRaw(5), "sip:600@x", 0, ""), t0)
	if s.Calls[call].State != domain.CallStateFromRaw(99) {
		t.Error("unknown state")
	}
	s = Reduce(s, csFull(call, domain.CallActive, domain.DirectionIncoming, "sip:600@x", 0, ""), t0)
	s = Reduce(s, csFull(call, domain.CallActive, domain.CallDirectionFromRaw(5), "", 0, ""), t0)
	if s.Calls[call].Direction != domain.DirectionIncoming {
		t.Error("unknown direction does not erase a known one")
	}
	if s.Calls[call].RemoteURI != "sip:600@x" {
		t.Error("empty URI does not erase a known one")
	}
	mustEqual(t, Reduce(s, domain.UnknownEvent{TypeID: 77}, t0), s, "unknown event type")
	m := Reduce(s, domain.CallMediaEvent{Call: call, State: domain.MediaStateFromRaw(9)}, t0)
	if m.Calls[call].Media != domain.MediaStateFromRaw(9) {
		t.Error("unknown media")
	}
}

// Rust: reducer.rs::dtmf_for_unknown_call_does_not_create_entry
// Parity: CORE-036.
func TestDtmfForUnknownCallDoesNotCreateEntry(t *testing.T) {
	if len(Reduce(NewAppState(), domain.DtmfEvent{Call: call, Digit: '1'}, t0).Calls) != 0 {
		t.Error("created an entry")
	}
}

// Rust: reducer.rs::call_that_ends_without_being_seen_is_recorded_as_ended
// Parity: CORE-009, CORE-037.
func TestCallThatEndsWithoutBeingSeenIsRecordedAsEnded(t *testing.T) {
	s := Reduce(NewAppState(), csFull(call, domain.CallEnded, domain.DirectionOutgoing, "sip:600@x", 486, "Busy Here"), t0)
	c := s.Calls[call]
	if c.State != domain.CallEnded || c.SipStatus != 486 || c.StartTime.IsSome() {
		t.Errorf("%+v", c)
	}
}

// Rust: reducer.rs::media_local_hold_mirrors_into_hold_flag
// Parity: CORE-019.
func TestMediaLocalHoldMirrorsIntoHoldFlag(t *testing.T) {
	s := fold(timed{cs(domain.CallActive), 0}, timed{media(domain.MediaLocalHold), 1})
	if !s.Calls[call].IsLocallyHeld() {
		t.Error("held")
	}
	s = Reduce(s, media(domain.MediaActive), t0)
	if s.Calls[call].IsLocallyHeld() {
		t.Error("resumed")
	}
}

// ---- focused call ----

// Rust: reducer.rs::focused_call_priority
// Parity: CORE-038, CORE-040, CORE-540.
func TestFocusedCallPriority(t *testing.T) {
	a, b, c := domain.CallID(1), domain.CallID(2), domain.CallID(3)
	ev := func(id domain.CallID, st domain.CallState, dir domain.CallDirection) domain.Event {
		return csFull(id, st, dir, "sip:x@y", 0, "")
	}
	m := func(id domain.CallID, m domain.MediaState) domain.Event {
		return domain.CallMediaEvent{Call: id, State: m}
	}
	focused := func(s *AppState) domain.Option[domain.CallID] {
		f, ok := s.FocusedCall().Get()
		if !ok {
			return domain.None[domain.CallID]()
		}
		return domain.Some(f.ID)
	}
	s := fold(timed{ev(a, domain.CallActive, domain.DirectionOutgoing), 0}, timed{m(a, domain.MediaActive), 0})
	if focused(s) != domain.Some(a) {
		t.Error("a")
	}
	s = Reduce(s, ev(b, domain.CallIncoming, domain.DirectionIncoming), t0)
	if focused(s) != domain.Some(b) {
		t.Error("incoming call wins")
	}
	s = Reduce(s, ev(b, domain.CallEnded, domain.DirectionIncoming), t0)
	if focused(s) != domain.Some(a) {
		t.Error("ended calls lose to live ones")
	}
	s = Reduce(s, m(a, domain.MediaLocalHold), t0)
	s = Reduce(s, ev(c, domain.CallActive, domain.DirectionOutgoing), t0)
	if focused(s) != domain.Some(c) {
		t.Error("unheld active beats held")
	}
	s = Reduce(Reduce(s, ev(a, domain.CallEnded, domain.DirectionOutgoing), t0), ev(c, domain.CallEnded, domain.DirectionOutgoing), t0)
	if focused(s) != domain.Some(c) {
		t.Error("all ended: most recently created")
	}
	s.DismissCall(c)
	s.DismissCall(a)
	s.DismissCall(b)
	if s.FocusedCall().IsSome() {
		t.Error("no calls left")
	}
}

// Rust: reducer.rs::call_list_is_in_creation_order
// Parity: CORE-008, CORE-039.
func TestCallListIsInCreationOrder(t *testing.T) {
	ids := []domain.CallID{5, 3, 9}
	s := NewAppState()
	for _, id := range ids {
		s = Reduce(s, csFull(id, domain.CallDialing, domain.DirectionOutgoing, "sip:x@y", 0, ""), t0)
	}
	var got []domain.CallID
	for _, c := range s.CallList() {
		got = append(got, c.ID)
	}
	if fmt.Sprint(got) != fmt.Sprint(ids) {
		t.Errorf("got %v", got)
	}
}

// Rust: reducer.rs::audio_devices_changed_bumps_revision_only
// Parity: CORE-022.
func TestAudioDevicesChangedBumpsRevisionOnly(t *testing.T) {
	s := fold(timed{cs(domain.CallActive), 0}, timed{media(domain.MediaActive), 0})
	n := Reduce(s, domain.AudioDevicesChangedEvent{}, t0)
	expected := s.Clone()
	expected.AudioDevicesRevision = 1
	mustEqual(t, n, expected, "revision")
}

// Rust: reducer.rs::history_changed_bumps_revision_only
// Parity: CORE-023.
func TestHistoryChangedBumpsRevisionOnly(t *testing.T) {
	s0 := fold(timed{cs(domain.CallActive), 0}, timed{reg(domain.RegistrationRegistered, 200, ""), 0})
	if len(s0.Calls) == 0 || len(s0.Accounts) == 0 {
		t.Fatal("the state must hold a call and an account for this test to mean anything")
	}
	s1 := Reduce(s0, domain.HistoryChangedEvent{}, t0)
	if s1.HistoryRevision != 1 {
		t.Error("first bump")
	}
	if Reduce(s1, domain.HistoryChangedEvent{}, t0).HistoryRevision != 2 {
		t.Error("second bump")
	}
	if !maps.Equal(s1.Calls, s0.Calls) || !maps.Equal(s1.Accounts, s0.Accounts) {
		t.Error("calls or accounts changed")
	}
	want := s0.Clone()
	want.HistoryRevision = 1
	mustEqual(t, s1, want, "only the revision changes")
}

// ---- missed calls (From MenuBarTests.MissedCallReducerTests) ----

func mc(id int32, st domain.CallState, dir domain.CallDirection) domain.Event {
	return csFull(domain.CallID(id), st, dir, fmt.Sprintf("sip:a%d@x", id), 0, "")
}
func foldm(events []domain.Event, from *AppState) *AppState {
	for _, e := range events {
		from = Reduce(from, e, t0)
	}
	return from
}

const in = domain.DirectionIncoming

// Rust: reducer.rs::ringing_then_ended_is_missed
// Parity: CORE-013.
func TestRingingThenEndedIsMissed(t *testing.T) {
	s := foldm([]domain.Event{mc(1, domain.CallIncoming, in), mc(1, domain.CallEnded, in)}, NewAppState())
	if len(s.MissedCalls) != 1 || s.MissedCalls[0].ID != 1 {
		t.Fatalf("%+v", s.MissedCalls)
	}
	if s.MissedCalls[0].RemoteURI != "sip:a1@x" || s.MissedCalls[0].Time != t0 {
		t.Errorf("%+v", s.MissedCalls[0])
	}
}

// Rust: reducer.rs::answered_or_outgoing_or_handled_or_unseen_is_not_missed
// Parity: CORE-015.
func TestAnsweredOrOutgoingOrHandledOrUnseenIsNotMissed(t *testing.T) {
	none := func(evs []domain.Event, from *AppState) bool { return len(foldm(evs, from).MissedCalls) == 0 }
	if !none([]domain.Event{mc(1, domain.CallIncoming, in), mc(1, domain.CallConnecting, in), mc(1, domain.CallActive, in), mc(1, domain.CallEnded, in)}, NewAppState()) {
		t.Error("answered")
	}
	if !none([]domain.Event{mc(1, domain.CallIncoming, in), mc(1, domain.CallConnecting, in), mc(1, domain.CallEnded, in)}, NewAppState()) {
		t.Error("failed after answering")
	}
	out := domain.DirectionOutgoing
	if !none([]domain.Event{mc(1, domain.CallDialing, out), mc(1, domain.CallRinging, out), mc(1, domain.CallEnded, out)}, NewAppState()) {
		t.Error("outgoing")
	}
	s := foldm([]domain.Event{mc(1, domain.CallIncoming, in)}, NewAppState())
	s.MarkUserHandled(1)
	if !none([]domain.Event{mc(1, domain.CallEnded, in)}, s) {
		t.Error("handled")
	}
	if !none([]domain.Event{mc(1, domain.CallEnded, in)}, NewAppState()) {
		t.Error("ended without prior ringing")
	}
}

// Rust: reducer.rs::duplicate_ended_events_count_once_and_cap_keeps_newest
// Parity: CORE-014, CORE-016.
func TestDuplicateEndedEventsCountOnceAndCapKeepsNewest(t *testing.T) {
	if n := len(foldm([]domain.Event{mc(1, domain.CallIncoming, in), mc(1, domain.CallEnded, in), mc(1, domain.CallEnded, in)}, NewAppState()).MissedCalls); n != 1 {
		t.Errorf("duplicates counted %d times", n)
	}
	var evs []domain.Event
	for i := int32(1); i <= 150; i++ {
		evs = append(evs, mc(i, domain.CallIncoming, in), mc(i, domain.CallEnded, in))
	}
	s := foldm(evs, NewAppState())
	if len(s.MissedCalls) != MissedCallLimit {
		t.Fatalf("len %d", len(s.MissedCalls))
	}
	if s.MissedCalls[len(s.MissedCalls)-1].ID != 150 {
		t.Error("newest kept")
	}
	s.ClearMissedCalls()
	if len(s.MissedCalls) != 0 {
		t.Error("clear")
	}
}

// ---- transfer (From TransferTests.TransferReducerTests) ----

func tr(s domain.TransferState, status int32, reason string) domain.Event {
	return domain.CallTransferEvent{Account: acc, Call: call, State: s, SipStatus: status, Reason: reason}
}
func tfold(events ...domain.Event) domain.Option[domain.CallInfo] {
	s := NewAppState()
	for _, e := range events {
		s = Reduce(s, e, t0)
	}
	c, ok := s.Calls[call]
	if !ok {
		return domain.None[domain.CallInfo]()
	}
	return domain.Some(c)
}
func phase(events ...domain.Event) domain.Option[domain.TransferPhase] {
	c, ok := tfold(events...).Get()
	if !ok {
		return domain.None[domain.TransferPhase]()
	}
	tp, ok := c.Transfer.Get()
	if !ok {
		return domain.None[domain.TransferPhase]()
	}
	return domain.Some(tp.Phase)
}
func cat(a []domain.Event, b ...domain.Event) []domain.Event {
	return append(append([]domain.Event{}, a...), b...)
}

const (
	reqd  = domain.TransferRequested
	accd  = domain.TransferAccepted
	prog  = domain.TransferProgressing
	succd = domain.TransferSucceeded
	fail  = domain.TransferFailed
)

// Rust: reducer.rs::transfer_forward_progression_and_status_follows_the_latest_event
// Parity: CORE-026, CORE-027.
func TestTransferForwardProgressionAndStatusFollowsTheLatestEvent(t *testing.T) {
	base := []domain.Event{cs(domain.CallActive)}
	with := func(extra ...domain.Event) []domain.Event { return cat(base, extra...) }
	if tfold(base...).Unwrap().Transfer.IsSome() {
		t.Error("no transfer yet")
	}
	if phase(with(tr(reqd, 0, ""))...) != domain.Some(domain.PhaseRequested) {
		t.Error("requested")
	}
	if phase(with(tr(reqd, 0, ""), tr(accd, 202, "Accepted"))...) != domain.Some(domain.PhaseAccepted) {
		t.Error("accepted")
	}
	p := tfold(with(tr(reqd, 0, ""), tr(accd, 202, ""), tr(prog, 100, "Trying"), tr(prog, 180, "Ringing"))...).Unwrap()
	tp := p.Transfer.Unwrap()
	if tp.Phase != domain.PhaseProgress || tp.SipStatus != 180 || tp.Reason != "Ringing" {
		t.Errorf("progress repeats and the newest status wins: %+v", tp)
	}
	done := tfold(with(tr(reqd, 0, ""), tr(accd, 0, ""), tr(prog, 180, ""), tr(succd, 200, "OK"))...).Unwrap()
	if done.Transfer.Unwrap().Phase != domain.PhaseSucceeded {
		t.Error("succeeded")
	}
	if done.State != domain.CallActive {
		t.Error("the core ends our leg later with its own call state event")
	}
}

// Rust: reducer.rs::transfer_accepted_may_be_skipped_and_states_never_move_backwards
// Parity: CORE-026, CORE-027.
func TestTransferAcceptedMayBeSkippedAndStatesNeverMoveBackwards(t *testing.T) {
	a := cs(domain.CallActive)
	check := func(want domain.TransferPhase, msg string, events ...domain.Event) {
		t.Helper()
		if got := phase(events...); got != domain.Some(want) {
			t.Errorf("%s: %v", msg, got)
		}
	}
	check(domain.PhaseProgress, "requested then progress (accepted skipped)", a, tr(reqd, 0, ""), tr(prog, 100, ""))
	check(domain.PhaseSucceeded, "requested then succeeded", a, tr(reqd, 0, ""), tr(succd, 200, ""))
	check(domain.PhaseProgress, "a missing REQUESTED does not lose the transfer", a, tr(prog, 180, ""))
	check(domain.PhaseProgress, "accepted after progress", a, tr(prog, 180, ""), tr(accd, 202, ""))
	check(domain.PhaseProgress, "requested after progress", a, tr(prog, 180, ""), tr(reqd, 0, ""))
	check(domain.PhaseAccepted, "requested after accepted", a, tr(accd, 0, ""), tr(reqd, 0, ""))
	if tfold(a, tr(prog, 180, ""), tr(accd, 202, "")).Unwrap().Transfer.Unwrap().SipStatus != 180 {
		t.Error("a rejected event does not change the status")
	}
	check(domain.PhaseRequested, "duplicates are idempotent", a, tr(reqd, 0, ""), tr(reqd, 0, ""))
}

// Rust: reducer.rs::transfer_succeeded_is_final
// Parity: CORE-026, CORE-028.
func TestTransferSucceededIsFinal(t *testing.T) {
	base := []domain.Event{cs(domain.CallActive), tr(reqd, 0, ""), tr(succd, 200, "")}
	for _, later := range []domain.Event{tr(fail, 603, ""), tr(prog, 180, ""), tr(reqd, 0, ""), tr(accd, 0, "")} {
		if phase(cat(base, later)...) != domain.Some(domain.PhaseSucceeded) {
			t.Errorf("%v changed a final success", later)
		}
	}
}

// Rust: reducer.rs::transfer_failed_is_final_until_a_new_transfer_starts
// Parity: CORE-026, CORE-029, CORE-051.
func TestTransferFailedIsFinalUntilANewTransferStarts(t *testing.T) {
	failed := []domain.Event{cs(domain.CallActive), tr(reqd, 0, ""), tr(accd, 202, ""), tr(fail, 486, "Busy Here")}
	f := tfold(failed...).Unwrap()
	tp := f.Transfer.Unwrap()
	if tp.Phase != domain.PhaseFailed || tp.SipStatus != 486 || tp.Reason != "Busy Here" {
		t.Errorf("%+v", tp)
	}
	if f.State != domain.CallActive {
		t.Error("a failed transfer leaves the call as it was")
	}
	for _, stray := range []domain.Event{tr(prog, 180, ""), tr(succd, 200, ""), tr(accd, 202, "")} {
		if phase(cat(failed, stray)...) != domain.Some(domain.PhaseFailed) {
			t.Errorf("stray event %v after a failure was not ignored", stray)
		}
	}
	s := NewAppState()
	for _, e := range failed {
		s = Reduce(s, e, t0)
	}
	s.DismissTransferMessage(call)
	if !s.Calls[call].Transfer.Unwrap().MessageDismissed {
		t.Error("dismissed")
	}
	s = Reduce(s, tr(reqd, 0, ""), t0)
	tp = s.Calls[call].Transfer.Unwrap()
	if tp.Phase != domain.PhaseRequested || tp.MessageDismissed {
		t.Errorf("a retry starts over and resets the dismissed flag: %+v", tp)
	}
	s = Reduce(s, tr(succd, 200, ""), t0)
	if s.Calls[call].Transfer.Unwrap().Phase != domain.PhaseSucceeded {
		t.Error("retry succeeded")
	}
}

// Core: "our call ends before a final status: FAILED with sip_status 0 right before ENDED".
//
// Rust: reducer.rs::transfer_failed_right_before_ended_and_nothing_after_ended
// Parity: CORE-025, CORE-032.
func TestTransferFailedRightBeforeEndedAndNothingAfterEnded(t *testing.T) {
	ended := tfold(cs(domain.CallActive), tr(reqd, 0, ""), tr(fail, 0, "call ended"), cs(domain.CallEnded)).Unwrap()
	tp := ended.Transfer.Unwrap()
	if ended.State != domain.CallEnded || tp.Phase != domain.PhaseFailed || tp.SipStatus != 0 {
		t.Errorf("a reported failure stays a failure: %+v", tp)
	}
	if tfold(cs(domain.CallActive), cs(domain.CallEnded), tr(reqd, 0, "")).Unwrap().Transfer.IsSome() {
		t.Error("nothing counts after ENDED")
	}
}

// NEW: after ACCEPTED/PROGRESS the call simply ENDS: the outcome is unknown, never "failed".
//
// Rust: reducer.rs::transfer_outcome_unknown_when_the_call_ends_after_accepted_or_progress
//
// The Rust test also renders the call card (presentation::call_card::CallCardPresentation: "Call ended", transfer
// text without "fail"/"Transferring"). state cannot import presentation (which imports state): those assertions
// belong to the presentation lot's test of the same name; the state assertions are ported here in full.
// Parity: CORE-012.
func TestTransferOutcomeUnknownWhenTheCallEndsAfterAcceptedOrProgress(t *testing.T) {
	mids := [][]domain.Event{
		{tr(reqd, 0, ""), tr(accd, 202, "Accepted")},
		{tr(reqd, 0, ""), tr(accd, 202, ""), tr(prog, 180, "Ringing")},
		{tr(prog, 100, "")},
	}
	for _, mid := range mids {
		evs := cat([]domain.Event{cs(domain.CallActive)}, mid...)
		evs = append(evs, csFull(call, domain.CallEnded, domain.DirectionOutgoing, "sip:600@x", 200, "Normal call clearing"))
		c := tfold(evs...).Unwrap()
		tp := c.Transfer.Unwrap()
		if tp.Phase != domain.PhaseOutcomeUnknown {
			t.Errorf("%v: phase %v", evs, tp.Phase)
		}
		if tp.IsInProgress() {
			t.Error("is_in_progress")
		}
		// Nothing after ENDED changes it.
		for _, later := range []domain.Event{tr(fail, 603, ""), tr(succd, 200, ""), tr(reqd, 0, "")} {
			if phase(cat(evs, later)...) != domain.Some(domain.PhaseOutcomeUnknown) {
				t.Errorf("%v changed OutcomeUnknown", later)
			}
		}
	}
	// A transfer that already succeeded or failed is not touched by the end of the call.
	ok := tfold(cs(domain.CallActive), tr(reqd, 0, ""), tr(succd, 200, ""), cs(domain.CallEnded)).Unwrap()
	if ok.Transfer.Unwrap().Phase != domain.PhaseSucceeded {
		t.Error("succeeded kept")
	}
	plain := tfold(cs(domain.CallActive), cs(domain.CallEnded)).Unwrap()
	if plain.Transfer.IsSome() {
		t.Error("no transfer was started: nothing to report")
	}
}

// Rust: reducer.rs::success_then_ended_gives_transferred_presentation
//
// The Rust test asserts the call card text ("Transferred" / "Call ended") through presentation, which state cannot
// import; the presentation lot owns those assertions. What state guarantees is ported here: a succeeded transfer stays
// Succeeded after the call ends, and a plain call has no transfer at all.
func TestSuccessThenEndedGivesTransferredPresentation(t *testing.T) {
	c := tfold(cs(domain.CallActive), tr(reqd, 0, ""), tr(succd, 200, ""), csFull(call, domain.CallEnded, domain.DirectionOutgoing, "sip:600@x", 200, "Normal call clearing")).Unwrap()
	if c.Transfer.Unwrap().Phase != domain.PhaseSucceeded || c.State != domain.CallEnded {
		t.Errorf("%+v", c)
	}
	plain := tfold(cs(domain.CallActive), csFull(call, domain.CallEnded, domain.DirectionOutgoing, "sip:600@x", 200, "")).Unwrap()
	if plain.Transfer.IsSome() {
		t.Error("plain call has no transfer")
	}
}

// Rust: reducer.rs::ignored_non_transfer_values_and_unknown_call_creates_entry
// Parity: CORE-024, CORE-031.
func TestIgnoredNonTransferValuesAndUnknownCallCreatesEntry(t *testing.T) {
	if tfold(cs(domain.CallActive), tr(domain.TransferNotATransfer, 0, "")).Unwrap().Transfer.IsSome() {
		t.Error("NotATransfer")
	}
	if tfold(cs(domain.CallActive), tr(domain.TransferStateFromRaw(42), 0, "")).Unwrap().Transfer.IsSome() {
		t.Error("unknown transfer state")
	}
	if phase(tr(reqd, 0, "")) != domain.Some(domain.PhaseRequested) {
		t.Error("unknown call creates an entry")
	}
}

// ---- audio state (NEW) ----

// Rust: reducer.rs::audio_state_is_folded_and_is_idempotent
// Parity: CORE-034.
func TestAudioStateIsFoldedAndIsIdempotent(t *testing.T) {
	ev := func(s domain.AudioState, r string) domain.Event { return domain.AudioStateEvent{State: s, Reason: r} }
	base := fold(timed{cs(domain.CallActive), 0})
	if len(base.Calls) != 1 {
		t.Fatal("the state must hold a call for this test to mean anything")
	}
	s := Reduce(base, ev(domain.AudioOpening, ""), t0)
	if s.Audio != AudioOpeningStatus() {
		t.Error("opening")
	}
	mustEqual(t, Reduce(s, ev(domain.AudioOpening, ""), t0), s, "opening twice")
	f := Reduce(s, ev(domain.AudioFailed, "no microphone"), t0)
	if f.Audio != AudioFailedStatus("no microphone") {
		t.Error("failed")
	}
	if Reduce(f, ev(domain.AudioOpen, ""), t0).Audio != AudioOpenStatus() {
		t.Error("open")
	}
	if Reduce(f, ev(domain.AudioClosed, ""), t0).Audio != AudioIdleStatus() {
		t.Error("closed")
	}
	w := Reduce(f, ev(domain.AudioWaitingForSession, ""), t0)
	if w.Audio != AudioWaitingForSessionStatus() {
		t.Error("waiting")
	}
	mustEqual(t, Reduce(w, ev(domain.AudioWaitingForSession, ""), t0), w, "waiting twice")
	for name, got := range map[string]*AppState{"opening": s, "failed": f, "waiting": w} {
		if !maps.Equal(got.Calls, base.Calls) {
			t.Errorf("the audio state never touches calls (%s)", name)
		}
	}
}
