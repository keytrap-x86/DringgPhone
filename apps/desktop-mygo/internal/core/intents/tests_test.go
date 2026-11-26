package intents_test

// Port of dringg-app-core/src/intents/tests.rs (74 tests). They run against the real presentation rules and account
// storage through package wiring, so the presentation assertions Rust makes inside them are checked here too.

import (
	. "dringgphone/desktop/internal/core/intents"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/store"
	"dringgphone/desktop/internal/core/wiring"
)

const acc1 domain.AccountID = 1

func callEv(id int32, st domain.CallState, dir domain.CallDirection, uri string, status int32) domain.Event {
	return domain.CallStateEvent{Call: domain.CallID(id), Account: acc1, State: st, Direction: dir, RemoteURI: uri, SipStatus: status}
}

func active(r *Rig, id int32) {
	r.Send(callEv(id, domain.CallActive, domain.DirectionOutgoing, "sip:600@x", 200))
	r.Send(domain.CallMediaEvent{Call: domain.CallID(id), State: domain.MediaActive, SrtpActive: true, Codec: "opus"})
}

func registered(r *Rig, acc int32) {
	r.Send(domain.RegistrationEvent{Account: domain.AccountID(acc), State: domain.RegistrationRegistered, SipStatus: 200, Reason: "OK"})
}

func engineErr(status int32, msg string) domain.Option[domain.EngineError] {
	return domain.Some(domain.EngineErrorFromStatus(status, msg))
}

func noEngineErr() domain.Option[domain.EngineError] { return domain.None[domain.EngineError]() }

func hasPrefix(calls []string, prefix string) []string {
	var out []string
	for _, c := range calls {
		if strings.HasPrefix(c, prefix) {
			out = append(out, c)
		}
	}
	return out
}

func contains(calls []string, s string) bool { return slices.Contains(calls, s) }

// ---- From StoreTests ----

// Rust: tests.rs::authoritative_master_suppresses_new_incoming_forks_without_preempting_existing_calls
// Pins CORE-541, CORE-542, CORE-545, CORE-565.
func TestAuthoritativeMasterSuppressesNewIncomingForksWithoutPreemptingExistingCalls(t *testing.T) {
	r := newRig()
	assertNoErr(t, r.Store.SaveAccount(storedAcc(1, "alice"), domain.SomeSecret("secret")), "save")
	var allowed atomic.Bool
	allowed.Store(true)
	r.Store.SetIncomingAdmission(func(domain.UUID) bool { return allowed.Load() })
	r.Send(callEv(10, domain.CallIncoming, domain.DirectionIncoming, "sip:first@x", 0))
	allowed.Store(false)
	r.Send(callEv(10, domain.CallActive, domain.DirectionIncoming, "sip:first@x", 200))
	assertEq(t, r.Store.State().Calls[10].State, domain.CallActive, "existing call keeps its state")
	r.Send(callEv(11, domain.CallIncoming, domain.DirectionIncoming, "sip:second@x", 0))
	r.Send(domain.CallMediaEvent{Call: 11, State: domain.MediaActive, SrtpActive: false, Codec: "PCMU"})
	r.Send(callEv(11, domain.CallEnded, domain.DirectionIncoming, "sip:second@x", 486))
	_, present := r.Store.State().Calls[11]
	assertTrue(t, !present, "suppressed call never reaches the state")
	allowed.Store(true)
	r.Send(callEv(12, domain.CallIncoming, domain.DirectionIncoming, "sip:third@x", 0))
	_, present = r.Store.State().Calls[12]
	assertTrue(t, present, "admission is consulted per new call")
}

// Rust: tests.rs::engine_creation_failure_is_visible_state_and_intents_degrade
// Pins CORE-437, CORE-509, CORE-554, CORE-556.
func TestEngineCreationFailureIsVisibleStateAndIntentsDegrade(t *testing.T) {
	r := newUnstartedRig()
	assertEq(t, r.Store.State().Engine.Kind, state.EngineStarting, "starting")
	e := domain.PresentableErrorFromEngine(r.Store.Localizer(), domain.EngineErrorFromStatus(4, "engine already exists"), i18n.ActionStartEngine)
	r.Store.FailStart(e)
	st := r.Store.State()
	assertEq(t, st.Engine.Kind, state.EngineFailed, "failed")
	assertEq(t, st.Engine.Err.Code, domain.Some(domain.ErrAlreadyExists), "code")
	assertTrue(t, strings.Contains(st.Engine.Err.Detail, "engine already exists"), "detail")
	_, err := r.Store.PlaceCallOn(acc1, "600")
	assertErr(t, err, "place_call_on")
	assertEq(t, len(r.Engine.Calls()), 0, "the engine is not touched")
	assertErr(t, r.Store.Answer(1), "answer")
	assertTrue(t, r.Store.State().LastError.IsSome(), "answer fills the banner")
}

// Rust: tests.rs::intents_map_to_engine_calls
// Pins CORE-408, CORE-409, CORE-410, CORE-423, CORE-438, CORE-505, CORE-510, CORE-567.
func TestIntentsMapToEngineCalls(t *testing.T) {
	r := newRig()
	assertEq(t, r.Store.State().Engine.Kind, state.EngineRunning, "running")
	cfg := domain.NewAccountConfiguration("1003", "127.0.0.1")
	cfg.Srtp = domain.SrtpMandatory
	acc, err := r.Store.AddAccount(cfg, domain.SomeSecret("pw"))
	assertNoErr(t, err, "add")
	assertEq(t, acc, domain.AccountID(1), "account id")
	assertTrue(t, passwordsEqual(r.Engine.Passwords(), []domain.Option[domain.Secret]{domain.SomeSecret("pw")}), "the password reaches the engine")
	assertEq(t, r.Store.State().Accounts[acc].Config.Unwrap().Srtp, domain.SrtpMandatory, "srtp")
	assertNoErr(t, r.Store.SetRegistered(false, acc), "set_registered")
	call, err := r.Store.PlaceCallOn(acc, "600")
	assertNoErr(t, err, "place")
	assertEq(t, call, domain.CallID(10), "call id")
	r.Send(callEv(10, domain.CallIncoming, domain.DirectionIncoming, "sip:x@y", 0))
	assertNoErr(t, r.Store.Answer(call), "answer")
	active(r, 10)
	assertNoErr(t, r.Store.SendDTMF("12#"), "dtmf")
	assertNoErr(t, r.Store.HangUp(call), "hang up")
	assertNoErr(t, r.Store.RemoveAccount(acc), "remove")
	assertStrings(t, r.Engine.Calls(),
		[]string{"addAccount:1003@127.0.0.1", "setRegistered:1:false", "makeCall:1:600", "answer:10", "dtmf:10:12#", "hangUp:10", "removeAccount:1"}, "engine calls")
	_, present := r.Store.State().Accounts[acc]
	assertTrue(t, !present, "account removed from the state")
	assertTrue(t, r.Store.State().LastError.IsNone(), "no error")
}

// Rust: tests.rs::password_not_retained_in_state
// Pins CORE-408, CORE-550.
func TestPasswordNotRetainedInState(t *testing.T) {
	r := newRig()
	_, err := r.Store.AddAccount(domain.NewAccountConfiguration("u", "d"), domain.SomeSecret("hunter2-secret"))
	assertNoErr(t, err, "add")
	for _, f := range []string{"%v", "%+v", "%#v"} {
		assertTrue(t, !strings.Contains(fmt.Sprintf(f, r.Store.State()), "hunter2-secret"), "state "+f)
		assertTrue(t, !strings.Contains(fmt.Sprintf(f, r.Store.Meta()), "hunter2-secret"), "meta "+f)
	}
}

// Rust: tests.rs::hold_and_mute_toggle_track_requested_flags
// Pins CORE-439, CORE-442, CORE-511, CORE-514.
func TestHoldAndMuteToggleTrackRequestedFlags(t *testing.T) {
	r := newRig()
	call := domain.CallID(10)
	r.Send(callEv(10, domain.CallActive, domain.DirectionOutgoing, "sip:600@x", 200))
	assertNoErr(t, r.Store.ToggleHold(call), "hold")
	assertNoErr(t, r.Store.ToggleMute(call), "mute")
	c := r.Store.State().Calls[call]
	assertTrue(t, c.HoldRequested && c.MuteRequested, "flags set")
	assertNoErr(t, r.Store.ToggleHold(call), "unhold")
	assertNoErr(t, r.Store.ToggleMute(call), "unmute")
	c = r.Store.State().Calls[call]
	assertTrue(t, !c.HoldRequested && !c.MuteRequested, "flags cleared")
	assertStrings(t, r.Engine.Calls(), []string{"hold:10:true", "mute:10:true", "hold:10:false", "mute:10:false"}, "engine calls")
	assertNoErr(t, r.Store.ToggleHold(999), "unknown call") // unknown call: no engine call
	assertEq(t, len(r.Engine.Calls()), 4, "no extra engine call")
}

// Rust: tests.rs::engine_errors_surface_and_flags_stay_unchanged
// Pins CORE-442, CORE-514, CORE-558, CORE-559, CORE-568.
func TestEngineErrorsSurfaceAndFlagsStayUnchanged(t *testing.T) {
	r := newRig()
	call := domain.CallID(10)
	r.Send(callEv(10, domain.CallActive, domain.DirectionOutgoing, "sip:x", 0))
	r.Engine.FailWith(engineErr(3, "no such call"))
	assertErr(t, r.Store.ToggleMute(call), "mute")
	assertTrue(t, !r.Store.State().Calls[call].MuteRequested, "flag unchanged")
	e := r.Store.State().LastError.Unwrap()
	assertEq(t, e.Title, "Mute failed", "title")
	assertEq(t, e.Code, domain.Some(domain.ErrNotFound), "code")
	assertTrue(t, strings.Contains(e.Detail, "no such call"), "detail")
	r.Store.DismissError()
	assertTrue(t, r.Store.State().LastError.IsNone(), "dismissed")
	_, err := r.Store.AddAccount(domain.NewAccountConfiguration("", ""), domain.NoSecret())
	assertErr(t, err, "add")
	assertEq(t, len(r.Store.State().Accounts), 0, "no account")
	r.Engine.FailWith(noEngineErr())
}

// Rust: tests.rs::events_before_call_returns_create_entry_once
// Pins CORE-505, CORE-506.
func TestEventsBeforeCallReturnsCreateEntryOnce(t *testing.T) {
	r := newRig()
	r.Engine.SetEventsBeforeMakeCallReturns([]domain.Event{callEv(10, domain.CallDialing, domain.DirectionOutgoing, "sip:600@x", 0)})
	id, err := r.Store.PlaceCallOn(acc1, "600")
	assertNoErr(t, err, "place")
	s := r.Store.State()
	assertEq(t, s.Calls[id].State, domain.CallDialing, "state")
	assertEq(t, len(s.Calls), 1, "one call")
	assertEq(t, s.FocusedCall().Unwrap().ID, id, "focused")
}

// Rust: tests.rs::shutdown_stops_engine_once_and_start_does_not_restart
// Pins CORE-552.
func TestShutdownStopsEngineOnceAndStartDoesNotRestart(t *testing.T) {
	r := newRig()
	r.Store.Shutdown()
	assertEq(t, r.Store.State().Engine.Kind, state.EngineStopped, "stopped")
	assertEq(t, r.Engine.ShutdownCount(), 1, "shutdown count")
	r.Store.Shutdown()
	assertEq(t, r.Engine.ShutdownCount(), 1, "idempotent")
	r.Store.Start()
	assertEq(t, r.Store.State().Engine.Kind, state.EngineStopped, "no restart after shutdown")
}

// Rust: tests.rs::successful_retry_after_creation_failure_restores_accounts_once
// Pins CORE-552, CORE-553.
func TestSuccessfulRetryAfterCreationFailureRestoresAccountsOnce(t *testing.T) {
	r := newUnstartedRig()
	account := storedAcc(1, "1001")
	r.Engine.SeedSaved([]domain.SavedAccount{account.Saved()})
	r.Store.FailStart(domain.NewPresentableError("Availability failed", "Try again"))
	assertEq(t, len(r.Engine.Calls()), 0, "nothing yet")
	r.Store.Start()
	assertEq(t, r.Store.State().Engine.Kind, state.EngineRunning, "running")
	assertEq(t, len(r.Store.State().Profiles), 1, "profile restored")
	assertStrings(t, r.Engine.Calls(), []string{"addAccount:1001@pbx"}, "calls")
	r.Store.Start()
	assertStrings(t, r.Engine.Calls(), []string{"addAccount:1001@pbx"}, "calls after second start")
}

// Rust: tests.rs::dismiss_ended_call
// Pins CORE-539.
func TestDismissEndedCall(t *testing.T) {
	r := newRig()
	r.Send(callEv(10, domain.CallActive, domain.DirectionOutgoing, "sip:x", 0))
	r.Store.DismissCall(10)
	assertEq(t, len(r.Store.State().Calls), 1, "a live call is never dismissed")
	r.Send(callEv(10, domain.CallEnded, domain.DirectionOutgoing, "sip:x", 200))
	r.Store.DismissCall(10)
	assertEq(t, len(r.Store.State().Calls), 0, "ended call dismissed")
}

// Rust: tests.rs::tls_status_comes_from_the_engine_and_the_form_follows
// Pins CORE-552, CORE-562, CORE-563.
func TestTlsStatusComesFromTheEngineAndTheFormFollows(t *testing.T) {
	r := newUnstartedRig()
	r.Engine.SetTLS(domain.TLSUnavailable("no system anchors could be loaded"))
	r.Store.Start()
	m := r.Store.Meta()
	assertEq(t, m.TLSUnavailableReason(r.Store.Localizer()), domain.Some("no system anchors could be loaded"), "reason")
	assertTrue(t, m.TLS.IsUnavailable(), "tls unavailable")
	form := present.NewAccountForm(m.TLS.IsAvailable(), m.TLSUnavailableReason(r.Store.Localizer()))
	assertTrue(t, !form.IsTransportSelectable(domain.StoredTLS), "the form does not offer TLS")
	assertTrue(t, present.NewAccountForm(newRig().Store.Meta().TLS.IsAvailable(), domain.None[string]()).IsTransportSelectable(domain.StoredTLS), "the form offers TLS when the engine has anchors")
	assertEq(t, newRig().Store.Meta().TLSUnavailableReason(r.Store.Localizer()), domain.None[string](), "available engine")
}

// ---- store plumbing ----

// Rust: tests.rs::subscribers_see_ordered_changes_and_not_no_ops
// Pins CORE-546, CORE-547, CORE-548, CORE-549.
func TestSubscribersSeeOrderedChangesAndNotNoOps(t *testing.T) {
	r := newRig()
	var mu sync.Mutex
	var seen [][2]uint64
	r.Store.Subscribe(func(old, new *state.AppState) {
		mu.Lock()
		seen = append(seen, [2]uint64{old.HistoryRevision, new.HistoryRevision})
		mu.Unlock()
	})
	r.Send(domain.HistoryChangedEvent{})
	r.Send(domain.UnknownEvent{TypeID: 1}) // changes nothing
	r.Send(domain.HistoryChangedEvent{})
	r.Store.SetNetwork(platform.NetworkOnline) // already online
	mu.Lock()
	assertTrue(t, slices.Equal(seen, [][2]uint64{{0, 1}, {1, 2}}), fmt.Sprintf("seen %v", seen))
	mu.Unlock()
	r.Store.SetNetwork(platform.NetworkOffline)
	mu.Lock()
	assertEq(t, len(seen), 3, "offline notified")
	mu.Unlock()
}

// Rust: tests.rs::missed_calls_are_cleared_once_with_one_notification
// Pins CORE-438, CORE-538.
func TestMissedCallsAreClearedOnceWithOneNotification(t *testing.T) {
	r := newRig()
	var n atomic.Int32
	r.Send(callEv(1, domain.CallIncoming, domain.DirectionIncoming, "sip:a@b", 0))
	r.Send(callEv(2, domain.CallIncoming, domain.DirectionIncoming, "sip:c@d", 0))
	assertNoErr(t, r.Store.HangUp(1), "hang up")
	r.Send(callEv(1, domain.CallEnded, domain.DirectionIncoming, "sip:a@b", 0))
	r.Send(callEv(2, domain.CallEnded, domain.DirectionIncoming, "sip:c@d", 0))
	var ids []domain.CallID
	for _, m := range r.Store.State().MissedCalls {
		ids = append(ids, m.ID)
	}
	assertTrue(t, slices.Equal(ids, []domain.CallID{2}), "declining is not missed")
	r.Store.Subscribe(func(_, _ *state.AppState) { n.Add(1) })
	r.Store.ClearMissedCalls()
	assertEq(t, len(r.Store.State().MissedCalls), 0, "cleared")
	r.Store.ClearMissedCalls()
	assertEq(t, n.Load(), int32(1), "no change, no callback")
}

// Rust: tests.rs::answer_marks_handled_skips_calls_that_stopped_ringing_and_is_not_reentrant
// Pins CORE-437, CORE-509.
func TestAnswerMarksHandledSkipsCallsThatStoppedRingingAndIsNotReentrant(t *testing.T) {
	r := newRig()
	r.Send(callEv(1, domain.CallIncoming, domain.DirectionIncoming, "sip:a@b", 0))
	assertNoErr(t, r.Store.Answer(1), "answer")
	assertStrings(t, r.Engine.Calls(), []string{"answer:1"}, "calls")
	assertTrue(t, r.Store.State().Calls[1].UserHandled, "handled")
	// The caller hung up meanwhile: no answer is sent.
	r.Send(callEv(2, domain.CallIncoming, domain.DirectionIncoming, "sip:a@b", 0))
	r.Send(callEv(2, domain.CallConnecting, domain.DirectionIncoming, "sip:a@b", 0))
	assertNoErr(t, r.Store.Answer(2), "answer 2")
	assertStrings(t, r.Engine.Calls(), []string{"answer:1"}, "calls after stopped ringing")
	// A second concurrent answer for the same call is ignored.
	r.Store.MarkAnsweringForTest(1)
	assertNoErr(t, r.Store.Answer(1), "answer 1 again")
	assertStrings(t, r.Engine.Calls(), []string{"answer:1"}, "calls after re-entry")
}

// Rust: tests.rs::notification_actions_are_routed
// Pins CORE-446, CORE-537.
func TestNotificationActionsAreRouted(t *testing.T) {
	r := newRig()
	r.Send(callEv(1, domain.CallIncoming, domain.DirectionIncoming, "sip:a@b", 0))
	r.Send(callEv(2, domain.CallIncoming, domain.DirectionIncoming, "sip:a@b", 0))
	assertEq(t, r.Store.HandleNotificationAction(platform.AnswerAction(1)), RouteDone, "answer")
	assertEq(t, r.Store.HandleNotificationAction(platform.DeclineAction(2)), RouteDone, "decline")
	assertEq(t, r.Store.HandleNotificationAction(platform.OpenAction()), RouteShowCalls, "open")
	assertStrings(t, r.Engine.Calls(), []string{"answer:1", "hangUp:2"}, "calls")
}

// ---- From MultiCallTests.MultiCallStoreTests ----

// Rust: tests.rs::switch_sends_resume_and_moves_focus_answer_does_not_hold_first
// Pins CORE-440, CORE-441, CORE-512, CORE-513.
func TestSwitchSendsResumeAndMovesFocusAnswerDoesNotHoldFirst(t *testing.T) {
	r := newRig()
	a, b := domain.CallID(1), domain.CallID(2)
	r.Send(callEv(1, domain.CallActive, domain.DirectionOutgoing, "sip:x", 0))
	r.Send(callEv(2, domain.CallIncoming, domain.DirectionIncoming, "sip:x", 0))
	r.Send(domain.CallMediaEvent{Call: a, State: domain.MediaActive, SrtpActive: true, Codec: "opus"})
	assertEq(t, r.Store.State().AudioFocus, domain.Some(a), "focus a")
	assertNoErr(t, r.Store.Answer(b), "answer")
	assertStrings(t, r.Engine.Calls(), []string{"answer:2"}, "no app-side hold before answering: the core holds the other call")
	r.Send(callEv(2, domain.CallActive, domain.DirectionIncoming, "sip:x", 200))
	r.Send(domain.CallMediaEvent{Call: b, State: domain.MediaActive, SrtpActive: true, Codec: "opus"})
	r.Send(domain.CallMediaEvent{Call: a, State: domain.MediaLocalHold, SrtpActive: true, Codec: "opus"})
	assertEq(t, r.Store.State().AudioFocus, domain.Some(b), "focus b")
	assertNoErr(t, r.Store.SwitchTo(a), "switch")
	calls := r.Engine.Calls()
	assertEq(t, calls[len(calls)-1], "hold:1:false", "Switch = set_hold(false)")
	assertEq(t, r.Store.State().AudioFocus, domain.Some(a), "focus back on a")
	assertNoErr(t, r.Store.Hold(a), "hold")
	calls = r.Engine.Calls()
	assertEq(t, calls[len(calls)-1], "hold:1:true", "hold")
	assertTrue(t, r.Store.State().Calls[a].HoldRequested, "hold requested")
}

// Rust: tests.rs::switch_on_unfocused_active_call_moves_focus_without_event
// Pins CORE-441, CORE-513.
func TestSwitchOnUnfocusedActiveCallMovesFocusWithoutEvent(t *testing.T) {
	r := newRig()
	active(r, 1)
	active(r, 2)
	assertEq(t, r.Store.State().AudioFocus, domain.Some(domain.CallID(2)), "focus 2")
	assertNoErr(t, r.Store.SwitchTo(1), "switch")
	assertEq(t, r.Store.State().AudioFocus, domain.Some(domain.CallID(1)), "focus 1")
}

// Rust: tests.rs::failed_switch_changes_nothing
// Pins CORE-441, CORE-513.
func TestFailedSwitchChangesNothing(t *testing.T) {
	r := newRig()
	active(r, 1)
	active(r, 2)
	r.Engine.FailOp("setHold", engineErr(2, "invalid state"))
	assertErr(t, r.Store.SwitchTo(1), "switch")
	assertEq(t, r.Store.State().AudioFocus, domain.Some(domain.CallID(2)), "focus unchanged")
}

// ---- DTMF routing and place_call rules ----

// Rust: tests.rs::dtmf_goes_to_the_focused_connected_call_only
// Pins CORE-434, CORE-515, CORE-516.
func TestDtmfGoesToTheFocusedConnectedCallOnly(t *testing.T) {
	r := newRig()
	active(r, 1)
	active(r, 2) // 2 takes the focus; 1 stays ACTIVE (automatic hold refused)
	assertNoErr(t, r.Store.SendDTMF("7"), "dtmf")
	assertStrings(t, r.Engine.Calls(), []string{"dtmf:2:7"}, "calls")
	r.Send(domain.CallMediaEvent{Call: 2, State: domain.MediaLocalHold, SrtpActive: true})
	assertErr(t, r.Store.SendDTMF("8"), "focused but held: no tones, and never to another call")
	assertEq(t, len(r.Engine.Calls()), 1, "no extra call")
	assertTrue(t, r.Store.DTMFTarget().IsNone(), "no target")
	assertErr(t, r.Store.SendDTMF(""), "empty")
	assertErr(t, r.Store.SendDTMF("+"), "'+' is not a DTMF character")
	assertErr(t, r.Store.SendDTMF("1a"), "letter")
}

// Rust: tests.rs::place_call_applies_the_dial_rules
// Pins CORE-424, CORE-507.
func TestPlaceCallAppliesTheDialRules(t *testing.T) {
	r := newRig()
	none := domain.None[domain.UUID]()
	_, err := r.Store.PlaceCall("600", none)
	assertEq(t, assertErr(t, err, "no account").Detail, "Add an account first.", "no account")
	_ = r.Store.SaveAccount(storedAcc(1, "1003"), domain.NoSecret())
	_, err = r.Store.PlaceCall("600", none)
	assertEq(t, assertErr(t, err, "not registered").Detail, "No account is registered.", "not registered")
	registered(r, 1)
	_, err = r.Store.PlaceCall("  ", none)
	assertEq(t, assertErr(t, err, "empty").Detail, "Enter a number or address.", "empty")
	assertEq(t, len(hasPrefix(r.Engine.Calls(), "makeCall")), 0, "no makeCall yet")
	id, err := r.Store.PlaceCall("  600 ", none)
	assertNoErr(t, err, "place")
	assertEq(t, id, domain.CallID(10), "call id")
	calls := r.Engine.Calls()
	assertEq(t, calls[len(calls)-1], "makeCall:1:600", "trimmed, nothing else changed")
	for i := int32(0); i < 3; i++ {
		r.Send(callEv(20+i, domain.CallRinging, domain.DirectionOutgoing, "sip:x", 0))
	}
	r.Send(callEv(10, domain.CallRinging, domain.DirectionOutgoing, "sip:x", 0))
	_, err = r.Store.PlaceCall("600", none)
	assertEq(t, assertErr(t, err, "limit").Detail, "Maximum of 4 calls reached. End a call first.", "limit")
	assertTrue(t, r.Store.State().LastError.IsNone(), "inline, not the global banner")
}

// Rust: tests.rs::place_call_uses_the_selected_account_when_dialable_else_the_first_registered
// Pins CORE-424, CORE-508.
func TestPlaceCallUsesTheSelectedAccountWhenDialableElseTheFirstRegistered(t *testing.T) {
	r := newRig()
	_ = r.Store.SaveAccount(storedAcc(1, "1003"), domain.NoSecret())
	_ = r.Store.SaveAccount(storedAcc(2, "1004"), domain.NoSecret())
	registered(r, 1)
	registered(r, 2)
	last := func() string { c := r.Engine.Calls(); return c[len(c)-1] }
	_, err := r.Store.PlaceCall("600", domain.Some(uuid(2)))
	assertNoErr(t, err, "place 2")
	assertEq(t, last(), "makeCall:2:600", "selected")
	_, err = r.Store.PlaceCall("600", domain.Some(uuid(99)))
	assertNoErr(t, err, "place 99")
	assertEq(t, last(), "makeCall:1:600", "unknown selection: first")
	r.Send(domain.RegistrationEvent{Account: 2, State: domain.RegistrationFailed, SipStatus: 403})
	_, err = r.Store.PlaceCall("600", domain.Some(uuid(2)))
	assertNoErr(t, err, "place failed account")
	assertEq(t, last(), "makeCall:1:600", "an unregistered selection is not used silently... the first registered is")
}

// ---- From AccountTests (store level) ----

// Rust: tests.rs::restore_on_launch_reads_core_hands_password_to_engine_and_uses_secret_store_as_truth
// Pins CORE-413, CORE-569, CORE-585.
func TestRestoreOnLaunchReadsCoreHandsPasswordToEngineAndUsesSecretStoreAsTruth(t *testing.T) {
	r := newUnstartedRig()
	ok := storedAcc(1, "1001")
	ok.Domain = "d1"
	open := storedAcc(2, "1003")
	open.Domain = "d3"
	open.Enabled = false
	r.Engine.SeedSaved([]domain.SavedAccount{ok.Saved(), open.Saved()})
	assertNoErr(t, r.Secrets.SetPassword(domain.NewSecret("pw-ok"), ok.ID), "secret")
	r.Store.Start()
	assertEq(t, r.Store.Meta().AccountStorageMode, store.StorageCore, "mode")
	assertStrings(t, r.Engine.Calls(), []string{"addAccount:1001@d1", "addAccount:1003@d3"}, "calls")
	cfgs := r.Engine.AddedConfigs()
	assertTrue(t, passwordsEqual(r.Engine.Passwords(), []domain.Option[domain.Secret]{domain.SomeSecret("pw-ok"), domain.NoSecret()}), "passwords")
	assertEq(t, cfgs[0].UUID, domain.Some(ok.ID), "history rows link to the saved account")
	assertTrue(t, !cfgs[1].RegisterOnAdd, "disabled account is added unregistered")
	s := r.Store.State()
	var names []string
	for _, p := range s.Profiles {
		names = append(names, p.Settings.Username)
	}
	assertStrings(t, names, []string{"1001", "1003"}, "profiles")
	assertTrue(t, s.Profiles[0].Settings.HasPassword, "derived from the secret store")
	assertTrue(t, !s.Profiles[1].Settings.HasPassword, "no password")
	assertTrue(t, s.LastError.IsNone(), "no error")
	assertTrue(t, !strings.Contains(fmt.Sprintf("%+v", s), "pw-ok"), "no password in the state")
}

// Rust: tests.rs::restore_password_required_when_hint_says_so_and_unreadable_store_surfaces_error
// Pins CORE-413, CORE-570, CORE-571.
func TestRestorePasswordRequiredWhenHintSaysSoAndUnreadableStoreSurfacesError(t *testing.T) {
	r := newUnstartedRig()
	r.Engine.SeedSaved([]domain.SavedAccount{storedAcc(1, "a").Saved()})
	platform.SetBool(r.Prefs, r.Store.Identity().PrefKey("hasPassword."+uuid(1).String()), true)
	r.Store.Start()
	assertTrue(t, r.Store.State().Profiles[0].PasswordRequired, "password required")
	assertEq(t, len(r.Engine.Calls()), 0, "not handed to the engine without its password")
	r2 := newUnstartedRig()
	r2.Engine.SeedSaved([]domain.SavedAccount{storedAcc(1, "a").Saved()})
	r2.Secrets.SetFailingOp("read", "authorization failed")
	r2.Store.Start()
	assertTrue(t, r2.Store.State().Profiles[0].PasswordRequired, "unreadable: password required")
	assertTrue(t, strings.Contains(r2.Store.State().LastError.Unwrap().Detail, "authorization failed"), "error surfaced")
}

// Rust: tests.rs::restore_engine_rejection_keeps_account_visible_with_reason
// Pins CORE-413, CORE-572.
func TestRestoreEngineRejectionKeepsAccountVisibleWithReason(t *testing.T) {
	r := newUnstartedRig()
	r.Engine.SeedSaved([]domain.SavedAccount{storedAcc(1, "1001").Saved()})
	r.Engine.FailOp("addAccount", engineErr(1, "bad domain"))
	r.Store.Start()
	p := r.Store.State().Profiles[0]
	assertTrue(t, p.EngineID.IsNone(), "no engine id")
	assertTrue(t, strings.Contains(p.EngineError.Unwrap(), "bad domain"), "reason")
}

// Rust: tests.rs::unreadable_database_list_is_reported_not_silent_store
// Pins CORE-413, CORE-573.
func TestUnreadableDatabaseListIsReportedNotSilentStore(t *testing.T) {
	r := newUnstartedRig()
	r.Engine.FailOp("savedAccounts", engineErr(8, "disk I/O error"))
	r.Store.Start()
	assertEq(t, len(r.Store.State().Profiles), 0, "no profiles")
	issues := r.Store.Meta().StorageIssues
	assertTrue(t, strings.Contains(issues[0].Detail, "disk I/O error"), "issue detail")
}

// Rust: tests.rs::save_new_account_stores_password_in_secret_store_only_and_settings_in_core
// Pins CORE-420, CORE-574.
func TestSaveNewAccountStoresPasswordInSecretStoreOnlyAndSettingsInCore(t *testing.T) {
	r := newRig()
	s := storedAcc(1, "1003")
	s.HasPassword = true
	assertNoErr(t, r.Store.SaveAccount(s, domain.SomeSecret("hunter2")), "save")
	got, _ := r.Secrets.Password(s.ID)
	assertSecretOpt(t, got, domain.SomeSecret("hunter2"), "secret store")
	pws := r.Engine.Passwords()
	assertSecretOpt(t, pws[len(pws)-1], domain.SomeSecret("hunter2"), "engine password")
	cfgs := r.Engine.AddedConfigs()
	assertEq(t, cfgs[len(cfgs)-1].UUID, domain.Some(s.ID), "uuid in the config")
	assertTrue(t, r.Store.State().Profiles[0].Settings.HasPassword, "has password")
	assertTrue(t, !strings.Contains(fmt.Sprintf("%+v", r.Store.State()), "hunter2"), "no password in the state")
	rows := r.Engine.Saved()
	assertEq(t, len(rows), 1, "one row")
	assertEq(t, rows[0].UUID, domain.Some(s.ID), "settings are in the core database with the same uuid")
	assertTrue(t, !strings.Contains(fmt.Sprintf("%+v", rows), "hunter2"), "no password anywhere in what the database holds")
	// The has-password hint is remembered (the core has no such field).
	assertEq(t, platform.GetBool(r.Prefs, r.Store.Identity().PrefKey("hasPassword."+s.ID.String())), domain.Some(true), "hint")
}

// Rust: tests.rs::core_validation_error_is_returned_inline_and_nothing_persisted
// Pins CORE-575.
func TestCoreValidationErrorIsReturnedInlineAndNothingPersisted(t *testing.T) {
	r := newRig()
	r.Engine.FailOp("addAccount", engineErr(1, "SDES keys over non-TLS signalling refused"))
	s := storedAcc(1, "u")
	s.Srtp = domain.StoredSrtpMandatory
	e := assertErr(t, r.Store.SaveAccount(s, domain.SomeSecret("pw")), "save")
	assertTrue(t, strings.Contains(e.Detail, "SDES keys"), "detail")
	assertTrue(t, r.Store.State().LastError.IsNone(), "inline, not the global banner")
	assertEq(t, len(r.Store.State().Profiles), 0, "no profile")
	assertEq(t, r.Secrets.Count(), 0, "no password stored for a rejected account")
	assertEq(t, len(r.Engine.Saved()), 0, "nothing persisted")
}

// Rust: tests.rs::database_write_failure_is_reported
// Pins CORE-411, CORE-576.
func TestDatabaseWriteFailureIsReported(t *testing.T) {
	r := newRig()
	r.Engine.FailOp("saveAccount", engineErr(8, "disk I/O error"))
	e := assertErr(t, r.Store.SaveAccount(storedAcc(1, "u"), domain.NoSecret()), "save")
	assertEq(t, e.Title, "Save account failed", "title")
	assertTrue(t, strings.Contains(e.Detail, "disk I/O error"), "detail")
}

// Rust: tests.rs::secret_store_write_failure_rolls_back_engine_account
// Pins CORE-419, CORE-577.
func TestSecretStoreWriteFailureRollsBackEngineAccount(t *testing.T) {
	r := newRig()
	r.Secrets.SetFailingOp("write", "interaction not allowed")
	e := assertErr(t, r.Store.SaveAccount(storedAcc(1, "u"), domain.SomeSecret("pw")), "save")
	assertTrue(t, strings.Contains(e.Detail, "interaction not allowed"), "detail")
	assertEq(t, len(r.Store.State().Profiles), 0, "no profile")
	assertTrue(t, contains(r.Engine.Calls(), "removeAccount:1"), "engine account rolled back")
	assertEq(t, len(r.Engine.Saved()), 0, "nothing persisted")
}

// Rust: tests.rs::edit_keeps_saved_password_when_blank_replaces_engine_account_and_keeps_order
// Pins CORE-416, CORE-417, CORE-578.
func TestEditKeepsSavedPasswordWhenBlankReplacesEngineAccountAndKeepsOrder(t *testing.T) {
	r := newRig()
	first := storedAcc(1, "first")
	s := storedAcc(2, "u")
	assertNoErr(t, r.Store.SaveAccount(first, domain.NoSecret()), "save first")
	assertNoErr(t, r.Store.SaveAccount(s, domain.SomeSecret("pw1")), "save s")
	var orders []int32
	for _, p := range r.Store.State().Profiles {
		orders = append(orders, p.Settings.SortOrder)
	}
	assertTrue(t, slices.Equal(orders, []int32{0, 1}), "orders")
	edited := r.Store.State().Profiles[1].Settings
	edited.DisplayName = domain.Some("Work")
	edited.SortOrder = 0
	assertNoErr(t, r.Store.SaveAccount(edited, domain.SomeSecret("")), "edit")
	pws := r.Engine.Passwords()
	assertSecretOpt(t, pws[len(pws)-1], domain.SomeSecret("pw1"), "saved password re-read from the secret store")
	cfgs := r.Engine.AddedConfigs()
	assertEq(t, cfgs[len(cfgs)-1].DisplayName, domain.Some("Work"), "display name")
	assertEq(t, len(r.Store.State().Profiles), 2, "two profiles")
	assertEq(t, r.Store.State().Profiles[1].Settings.SortOrder, int32(1), "the account keeps its position")
	assertEq(t, len(r.Engine.Saved()), 2, "same uuid is updated, not duplicated")
	for _, row := range r.Engine.Saved() {
		if row.UUID == domain.Some(s.ID) {
			assertEq(t, row.DisplayName, domain.Some("Work"), "saved display name")
		}
	}
	assertNoErr(t, r.Store.SaveAccount(edited, domain.SomeSecret("pw2")), "edit with new password")
	got, _ := r.Secrets.Password(s.ID)
	assertSecretOpt(t, got, domain.SomeSecret("pw2"), "new password")
}

// Rust: tests.rs::failed_edit_restores_previous_engine_account
// Pins CORE-418, CORE-579.
func TestFailedEditRestoresPreviousEngineAccount(t *testing.T) {
	r := newRig()
	s := storedAcc(1, "u")
	s.HasPassword = true
	assertNoErr(t, r.Store.SaveAccount(s, domain.SomeSecret("pw1")), "save")
	edited := r.Store.State().Profiles[0].Settings
	edited.DisplayName = domain.Some("Broken")
	r.Engine.FailNext("addAccount", domain.EngineErrorFromStatus(1, "rejected"), 1) // the edit's add fails, the rollback add succeeds
	e := assertErr(t, r.Store.SaveAccount(edited, domain.NoSecret()), "edit")
	assertTrue(t, strings.Contains(e.Detail, "rejected"), "detail")
	st := r.Store.State()
	assertEq(t, len(st.Profiles), 1, "one profile")
	assertTrue(t, st.Profiles[0].EngineID.IsSome(), "previous account is back in the engine")
	assertEq(t, st.Profiles[0].Settings.DisplayName, domain.None[string](), "old settings kept")
	pws := r.Engine.Passwords()
	assertSecretOpt(t, pws[len(pws)-1], domain.SomeSecret("pw1"), "rollback re-supplies the old password")
	assertEq(t, r.Engine.Saved()[0].DisplayName, domain.None[string](), "the database still has the old settings")
}

// Rust: tests.rs::edit_with_missing_saved_password_asks_again
// Pins CORE-417, CORE-580.
func TestEditWithMissingSavedPasswordAsksAgain(t *testing.T) {
	r := newUnstartedRig()
	s := storedAcc(1, "u")
	s.HasPassword = true
	r.Engine.SeedSaved([]domain.SavedAccount{s.Saved()})
	platform.SetBool(r.Prefs, r.Store.Identity().PrefKey("hasPassword."+s.ID.String()), true)
	r.Store.Start()
	assertTrue(t, r.Store.State().Profiles[0].PasswordRequired, "password required")
	e := assertErr(t, r.Store.SaveAccount(s, domain.NoSecret()), "save without password")
	assertTrue(t, strings.Contains(e.Detail, "password is missing"), "detail")
	assertNoErr(t, r.Store.SaveAccount(s, domain.SomeSecret("new")), "save with password")
	p := r.Store.State().Profiles[0]
	assertTrue(t, !p.PasswordRequired && p.EngineID.IsSome(), "restored")
}

// Rust: tests.rs::enable_disable_registers_and_persists
// Pins CORE-421, CORE-581.
func TestEnableDisableRegistersAndPersists(t *testing.T) {
	r := newRig()
	s := storedAcc(1, "u")
	_ = r.Store.SaveAccount(s, domain.NoSecret())
	assertNoErr(t, r.Store.SetAccountEnabled(false, s.ID), "disable")
	assertTrue(t, contains(r.Engine.Calls(), "setRegistered:1:false"), "unregistered")
	assertTrue(t, !r.Engine.Saved()[0].Enabled, "persisted disabled")
	_ = r.Store.SetAccountEnabled(true, s.ID)
	assertTrue(t, contains(r.Engine.Calls(), "setRegistered:1:true"), "registered")
	assertTrue(t, r.Engine.Saved()[0].Enabled, "persisted enabled")
	assertErr(t, r.Store.SetAccountEnabled(true, uuid(99)), "unknown account")
}

// Rust: tests.rs::delete_removes_engine_account_secret_and_settings
// Pins CORE-422, CORE-582.
func TestDeleteRemovesEngineAccountSecretAndSettings(t *testing.T) {
	r := newRig()
	s := storedAcc(1, "u")
	_ = r.Store.SaveAccount(s, domain.SomeSecret("pw"))
	assertEq(t, r.Secrets.Count(), 1, "secret saved")
	assertNoErr(t, r.Store.DeleteAccount(s.ID), "delete")
	assertEq(t, r.Secrets.Count(), 0, "secret deleted")
	assertTrue(t, contains(r.Engine.Calls(), "removeAccount:1"), "engine account removed")
	assertEq(t, len(r.Store.State().Profiles), 0, "no profile")
	assertEq(t, len(r.Engine.Saved()), 0, "settings deleted")
	assertNoErr(t, r.Store.DeleteAccount(s.ID), "deleting an unknown account is a no-op")
}

// Rust: tests.rs::delete_aborts_when_secret_delete_fails
// Pins CORE-422, CORE-582.
func TestDeleteAbortsWhenSecretDeleteFails(t *testing.T) {
	r := newRig()
	s := storedAcc(1, "u")
	_ = r.Store.SaveAccount(s, domain.SomeSecret("pw"))
	r.Secrets.SetFailingOp("delete", "denied")
	assertErr(t, r.Store.DeleteAccount(s.ID), "delete")
	assertEq(t, len(r.Store.State().Profiles), 1, "nothing removed when the secret cannot be deleted")
	assertTrue(t, !contains(r.Engine.Calls(), "removeAccount:1"), "engine untouched")
	assertEq(t, len(r.Engine.Saved()), 1, "settings kept")
}

// Rust: tests.rs::dialable_profiles_need_registration
func TestDialableProfilesNeedRegistration(t *testing.T) {
	r := newRig()
	s := storedAcc(1, "u")
	_ = r.Store.SaveAccount(s, domain.NoSecret())
	assertEq(t, len(r.Store.State().DialableProfiles()), 0, "not registered")
	registered(r, 1)
	d := r.Store.State().DialableProfiles()
	assertTrue(t, len(d) == 1 && d[0].ID() == s.ID, "registered")
}

// Rust: tests.rs::without_database_the_list_is_session_only
// Pins CORE-411, CORE-584.
func TestWithoutDatabaseTheListIsSessionOnly(t *testing.T) {
	r := newUnstartedRig()
	r.Engine.SetPersistence(domain.PersistenceDisabled())
	r.Store.Start()
	assertNoErr(t, r.Store.SaveAccount(storedAcc(1, "u"), domain.NoSecret()), "save")
	assertEq(t, r.Store.Meta().AccountStorageMode, store.StorageSessionOnly, "mode")
	assertEq(t, len(r.Store.State().Profiles), 1, "profile")
	assertEq(t, len(r.Engine.DBCalls()), 0, "nothing is written anywhere")
}

// ---- From DialAndCallCardTests.DialPadModelTests ----

func dialRig() (*Rig, *DialPadModel) {
	r := newRig()
	_ = r.Store.SaveAccount(storedAcc(1, "1003"), domain.NoSecret())
	registered(r, 1)
	return r, NewDialPadModel(r.Store)
}

// Rust: tests.rs::digits_are_appended_and_call_passes_trimmed_destination
// Pins CORE-426, CORE-530.
func TestDigitsAreAppendedAndCallPassesTrimmedDestination(t *testing.T) {
	r, m := dialRig()
	for _, k := range " 600" {
		m.Press(r.Store, k)
	}
	assertEq(t, m.Text, " 600", "text")
	assertEq(t, m.DisabledReason(r.Store.State()), domain.None[string](), "enabled")
	assertTrue(t, m.Call(r.Store).IsSome(), "call placed")
	assertTrue(t, contains(r.Engine.Calls(), "makeCall:1:600"), "trimmed destination")
	assertEq(t, m.Text, "", "cleared after the call was placed")
	assertTrue(t, m.Error().IsNone(), "no error")
}

// Rust: tests.rs::core_error_shown_inline_and_input_kept
// Pins CORE-426, CORE-427, CORE-530.
func TestCoreErrorShownInlineAndInputKept(t *testing.T) {
	r, m := dialRig()
	m.Text = "bad dest"
	r.Engine.FailWith(engineErr(1, "invalid destination"))
	assertTrue(t, m.Call(r.Store).IsNone(), "no call")
	assertTrue(t, strings.Contains(m.Error().Unwrap().Detail, "invalid destination"), "inline error")
	assertEq(t, m.Text, "bad dest", "input kept so the user can fix it")
	assertTrue(t, r.Store.State().LastError.IsNone(), "inline, not the global banner")
	m.TextChanged("bad dest", "bad destx")
	assertTrue(t, m.Error().IsNone(), "editing clears the error")
}

// Rust: tests.rs::pad_sends_dtmf_during_active_call_instead_of_editing_field
// Pins CORE-431, CORE-432, CORE-518.
func TestPadSendsDtmfDuringActiveCallInsteadOfEditingField(t *testing.T) {
	r, m := dialRig()
	active(r, 10)
	m.Press(r.Store, '5')
	m.Press(r.Store, '#')
	assertStrings(t, hasPrefix(r.Engine.Calls(), "dtmf"), []string{"dtmf:10:5", "dtmf:10:#"}, "dtmf")
	assertEq(t, m.Text, "", "field untouched")
	assertEq(t, m.SentTones(), "5#", "sent tones")
	m.LongPressZero(r.Store)
	assertEq(t, m.Text, "", "+ is not a DTMF character and is not typed during a call")
}

// Rust: tests.rs::pad_can_dial_second_call_when_mode_is_dial_and_tones_go_to_focused_call_only
// Pins CORE-431, CORE-433, CORE-536.
func TestPadCanDialSecondCallWhenModeIsDialAndTonesGoToFocusedCallOnly(t *testing.T) {
	r, m := dialRig()
	active(r, 10)
	active(r, 11) // 11 takes the focus
	r.Send(domain.CallMediaEvent{Call: 10, State: domain.MediaLocalHold})
	assertEq(t, r.Store.DTMFTarget(), domain.Some(domain.CallID(11)), "target")
	m.Press(r.Store, '7')
	assertStrings(t, hasPrefix(r.Engine.Calls(), "dtmf"), []string{"dtmf:11:7"}, "tones go to the focused call only")
	m.PadMode = PadDial
	assertTrue(t, !m.PadSendsTones(r.Store.State()), "dial mode")
	for _, k := range "600" {
		m.Press(r.Store, k)
	}
	assertEq(t, m.Text, "600", "text")
	assertEq(t, m.DisabledReason(r.Store.State()), domain.None[string](), "dial pad stays usable during a call")
}

// Rust: tests.rs::call_disabled_at_four_calls_with_reason
func TestCallDisabledAtFourCallsWithReason(t *testing.T) {
	r, m := dialRig()
	for i := int32(0); i < 4; i++ {
		r.Send(callEv(20+i, domain.CallRinging, domain.DirectionOutgoing, "sip:600@pbx", 0))
	}
	m.Text = "600"
	assertEq(t, m.DisabledReason(r.Store.State()), domain.Some("Maximum of 4 calls reached. End a call first."), "limit")
	r.Send(callEv(20, domain.CallEnded, domain.DirectionOutgoing, "sip:600@pbx", 487))
	assertEq(t, m.DisabledReason(r.Store.State()), domain.None[string](), "enabled again")
}

// Rust: tests.rs::pad_edits_field_when_no_call_and_backspace
// Pins CORE-429, CORE-532.
func TestPadEditsFieldWhenNoCallAndBackspace(t *testing.T) {
	r, m := dialRig()
	m.Press(r.Store, '1')
	m.Press(r.Store, '*')
	assertEq(t, m.Text, "1*", "text")
	assertEq(t, len(hasPrefix(r.Engine.Calls(), "dtmf")), 0, "no dtmf")
	m.Backspace()
	assertEq(t, m.Text, "1", "backspace")
	m.Backspace()
	m.Backspace()
	assertEq(t, m.Text, "", "empty")
}

// Rust: tests.rs::long_press_zero_yields_plus_and_suppresses_digit
// Pins CORE-432, CORE-533.
func TestLongPressZeroYieldsPlusAndSuppressesDigit(t *testing.T) {
	r, m := dialRig()
	m.LongPressZero(r.Store)
	m.Press(r.Store, '0')
	assertEq(t, m.Text, "+", "plus")
	m.Press(r.Store, '0')
	assertEq(t, m.Text, "+0", "zero")
	m.LongPressZero(r.Store)
	m.ClearZeroSuppression() // the release never arrived
	m.Press(r.Store, '0')
	assertEq(t, m.Text, "+0+0", "suppression cleared")
}

// Rust: tests.rs::account_selector_only_with_several_registered_accounts
// Pins CORE-428, CORE-535.
func TestAccountSelectorOnlyWithSeveralRegisteredAccounts(t *testing.T) {
	r, m := dialRig()
	assertTrue(t, !m.ShowsAccountSelector(r.Store.State()), "one account")
	second := storedAcc(2, "1004")
	_ = r.Store.SaveAccount(second, domain.NoSecret())
	assertTrue(t, !m.ShowsAccountSelector(r.Store.State()), "second is not registered yet")
	registered(r, 2)
	s := r.Store.State()
	assertTrue(t, m.ShowsAccountSelector(s), "two registered")
	assertEq(t, m.EffectiveProfile(s).Unwrap().ID(), uuid(1), "first")
	m.SelectedProfile = domain.Some(second.ID)
	assertEq(t, m.EffectiveProfile(s).Unwrap().ID(), second.ID, "selected")
	m.Text = "600"
	m.Call(r.Store)
	assertTrue(t, contains(r.Engine.Calls(), "makeCall:2:600"), "second account used")
}

// Rust: tests.rs::call_disabled_without_registered_account_and_call_is_a_no_op
// Pins CORE-427.
func TestCallDisabledWithoutRegisteredAccountAndCallIsANoOp(t *testing.T) {
	r := newRig()
	m := NewDialPadModel(r.Store)
	m.Text = "600"
	assertEq(t, m.DisabledReason(r.Store.State()), domain.Some("Add an account first."), "reason")
	assertTrue(t, m.Call(r.Store).IsNone(), "no call")
	assertTrue(t, m.Error().IsNone(), "no error")
	// Paste is sanitised, typing is not.
	m.TextChanged("", "(555) 123-4567\n")
	assertEq(t, m.Text, "5551234567", "paste sanitised")
}

// ---- From TransferTests.TransferSheetModel / TransferStoreTests ----

func transferRig() *Rig {
	r := newRig()
	r.Send(callEv(10, domain.CallActive, domain.DirectionOutgoing, "sip:600@x", 200))
	return r
}

func trEv(st domain.TransferState, status int32, reason string) domain.Event {
	return domain.CallTransferEvent{Account: acc1, Call: 10, State: st, SipStatus: status, Reason: reason}
}

// Rust: tests.rs::sheet_validation_and_submit_maps_to_engine_call
// Pins CORE-451, CORE-453, CORE-519, CORE-521.
func TestSheetValidationAndSubmitMapsToEngineCall(t *testing.T) {
	r := transferRig()
	m := NewTransferSheetModel(r.Store, 10, "600")
	assertEq(t, m.DisabledReason(r.Store.State()), domain.Some("Enter a number or address."), "empty")
	m.Destination = "  602 "
	assertEq(t, m.DisabledReason(r.Store.State()), domain.None[string](), "enabled")
	assertTrue(t, m.Submit(r.Store), "submit")
	calls := r.Engine.Calls()
	assertEq(t, calls[len(calls)-1], "transfer:10:602", "trimmed, nothing else changed: the core validates")
	assertTrue(t, m.Error().IsNone(), "no error")
}

// Rust: tests.rs::transfer_core_error_is_shown_inline_and_sheet_stays_open
// Pins CORE-453.
func TestTransferCoreErrorIsShownInlineAndSheetStaysOpen(t *testing.T) {
	r := transferRig()
	m := NewTransferSheetModel(r.Store, 10, "600")
	m.Destination = "bad dest"
	r.Engine.FailWith(engineErr(1, "invalid transfer destination"))
	assertTrue(t, !m.Submit(r.Store), "submit refused")
	assertTrue(t, strings.Contains(m.Error().Unwrap().Detail, "invalid transfer destination"), "inline error")
	assertTrue(t, r.Store.State().LastError.IsNone(), "inline, not the global banner")
	assertEq(t, m.Destination, "bad dest", "input kept so the user can fix it")
	m.DestinationChanged("bad dest", "bad destx")
	assertTrue(t, m.Error().IsNone(), "editing clears the error")
}

// Rust: tests.rs::transfer_paste_is_sanitised_like_the_dial_field
// Pins CORE-528.
func TestTransferPasteIsSanitisedLikeTheDialField(t *testing.T) {
	r := newRig()
	m := NewTransferSheetModel(r.Store, 10, "6\u202E00")
	m.DestinationChanged("", "(555) 123-4567\n")
	assertEq(t, m.Destination, "5551234567", "destination")
	assertEq(t, m.RemoteName, "600", "the name shown is sanitised")
}

// Rust: tests.rs::transfer_disabled_while_one_runs_or_call_ended_and_retry_after_failure
// Pins CORE-443, CORE-451, CORE-519, CORE-521.
func TestTransferDisabledWhileOneRunsOrCallEndedAndRetryAfterFailure(t *testing.T) {
	r := transferRig()
	m := NewTransferSheetModel(r.Store, 10, "600")
	m.Destination = "602"
	r.Send(trEv(domain.TransferRequested, 0, ""))
	assertEq(t, m.DisabledReason(r.Store.State()), domain.Some("A transfer of this call is already in progress."), "in progress")
	assertTrue(t, !m.Submit(r.Store), "submit refused")
	assertEq(t, len(hasPrefix(r.Engine.Calls(), "transfer:")), 0, "no second transfer reaches the core")
	assertErr(t, r.Store.Transfer(10, "602"), "the store refuses it too")
	r.Send(trEv(domain.TransferFailed, 400, "Bad Request"))
	assertEq(t, m.DisabledReason(r.Store.State()), domain.None[string](), "retry is possible after a failure")
	r.Send(callEv(10, domain.CallEnded, domain.DirectionOutgoing, "sip:600@x", 200))
	assertEq(t, m.DisabledReason(r.Store.State()), domain.Some("The call is no longer active."), "ended")
}

// Rust: tests.rs::transfer_failure_message_can_be_dismissed_and_call_stays_active
// Pins CORE-522.
func TestTransferFailureMessageCanBeDismissedAndCallStaysActive(t *testing.T) {
	r := transferRig()
	r.Send(trEv(domain.TransferFailed, 400, "Bad Request"))
	c := r.Store.State().Calls[10]
	tp := c.Transfer.Unwrap()
	assertTrue(t, tp.Phase == domain.PhaseFailed && tp.SipStatus == 400 && tp.Reason == "Bad Request" && !tp.MessageDismissed, "failed progress")
	assertEq(t, c.State, domain.CallActive, "active")
	loc := r.Store.Localizer()
	assertEq(t, present.MakeCallCardPresentation(loc, c, domain.None[string]()).Transfer.Unwrap().Text, "Transfer failed (400 Bad Request)", "card text")
	r.Store.DismissTransferMessage(10)
	c = r.Store.State().Calls[10]
	assertTrue(t, c.Transfer.Unwrap().MessageDismissed, "dismissed")
	assertTrue(t, present.MakeCallCardPresentation(loc, c, domain.None[string]()).Transfer.IsNone(), "no transfer line after dismiss")
	assertEq(t, c.State, domain.CallActive, "still active")
}

// Rust: tests.rs::attended_transfer_requires_distinct_active_same_account_calls_and_no_pending_transfer
// Pins CORE-444, CORE-523.
func TestAttendedTransferRequiresDistinctActiveSameAccountCallsAndNoPendingTransfer(t *testing.T) {
	r := transferRig()
	assertErr(t, r.Store.TransferAttended(10, 10), "same call")
	assertErr(t, r.Store.TransferAttended(10, 11), "unknown consultation")
	r.Send(callEv(11, domain.CallRinging, domain.DirectionOutgoing, "sip:602@x", 180))
	assertErr(t, r.Store.TransferAttended(10, 11), "ringing consultation")
	r.Send(callEv(11, domain.CallActive, domain.DirectionOutgoing, "sip:602@x", 200))
	assertNoErr(t, r.Store.TransferAttended(10, 11), "attended")
	calls := r.Engine.Calls()
	assertEq(t, calls[len(calls)-1], "transferAttended:10:11", "engine call")
	assertEq(t, r.Store.State().Calls[10].Transfer.Unwrap().Phase, domain.PhaseRequested, "requested")
	r.Send(trEv(domain.TransferRequested, 0, ""))
	assertErr(t, r.Store.TransferAttended(10, 11), "in flight")
	r.Send(trEv(domain.TransferFailed, 486, "Busy"))
	previous := r.Store.State().Calls[10].Transfer
	r.Engine.FailWith(engineErr(1, "cannot send REFER"))
	assertErr(t, r.Store.TransferAttended(10, 11), "refused by the engine")
	assertEq(t, r.Store.State().Calls[10].Transfer, previous, "previous progress restored")
	r.Engine.FailWith(noEngineErr())
	assertNoErr(t, r.Store.TransferAttended(10, 11), "retry")
	r.Send(domain.CallStateEvent{Call: 12, Account: 2, State: domain.CallActive, Direction: domain.DirectionOutgoing, RemoteURI: "sip:603@x", SipStatus: 200})
	assertErr(t, r.Store.TransferAttended(10, 12), "other account")
}

// Rust: tests.rs::explicit_dtmf_target_cannot_send_to_another_or_held_call
// Pins CORE-435, CORE-515, CORE-517.
func TestExplicitDtmfTargetCannotSendToAnotherOrHeldCall(t *testing.T) {
	r := transferRig()
	active(r, 10)
	assertNoErr(t, r.Store.SwitchTo(10), "switch")
	before := r.Engine.Calls()
	assertErr(t, r.Store.SendDTMFTo(11, "1"), "another call")
	assertErr(t, r.Store.SendDTMFTo(10, strings.Repeat("1", 33)), "too long")
	assertErr(t, r.Store.SendDTMFTo(10, "1\r\n"), "control characters")
	assertTrue(t, slices.Equal(r.Engine.Calls(), before), "nothing reached the engine")
	assertNoErr(t, r.Store.SendDTMFTo(10, "12*#"), "valid")
	calls := r.Engine.Calls()
	assertEq(t, calls[len(calls)-1], "dtmf:10:12*#", "engine call")
	r.Send(domain.CallMediaEvent{Call: 10, State: domain.MediaLocalHold, SrtpActive: true, Codec: "opus"})
	assertErr(t, r.Store.SendDTMFTo(10, "1"), "held")
}

// ---- From HistoryTests.HistoryModelTests ----

func historyEntry(id int64) domain.HistoryEntry {
	return domain.HistoryEntry{
		ID: id, Direction: domain.DirectionOutgoing, Answered: true, EndSipStatus: 200,
		StartedAt:    domain.Some(domain.TimestampFromSecs(1_600_000_000)),
		AnsweredAt:   domain.Some(domain.TimestampFromSecs(1_600_000_000)),
		EndedAt:      domain.Some(domain.TimestampFromSecs(1_600_000_012)),
		DurationSecs: 12, RemoteURI: "sip:600@pbx.example", AccountLabel: "1003@pbx.example",
	}
}

func historyRig(n int) (*Rig, *HistoryModel) {
	r := newRig()
	rows := make([]domain.HistoryEntry, n)
	for i := range rows {
		rows[i] = historyEntry(int64(n - i)) // ids n...1 newest first
	}
	r.Engine.SetHistory(rows)
	return r, NewHistoryModel()
}

func historyReads(r *Rig) []string { return hasPrefix(r.Engine.DBCalls(), "history:") }

// Rust: tests.rs::history_first_page_then_paging_on_scroll
// Pins CORE-475, CORE-476, CORE-483, CORE-485, CORE-486.
func TestHistoryFirstPageThenPagingOnScroll(t *testing.T) {
	r, m := historyRig(120)
	m.Reload(r.Store)
	assertEq(t, len(m.Entries()), 50, "page size 50")
	assertTrue(t, m.Total() == 120 && m.CanLoadMore(), "total")
	assertEq(t, m.Entries()[0].ID, int64(120), "newest first")
	mid := m.Entries()[10].ID
	m.LoadMoreIfNeeded(r.Store, mid)
	assertEq(t, len(m.Entries()), 50, "a row in the middle does not load more")
	last := m.Entries()[len(m.Entries())-1].ID
	m.LoadMoreIfNeeded(r.Store, last)
	assertEq(t, len(m.Entries()), 100, "second page")
	last = m.Entries()[len(m.Entries())-1].ID
	m.LoadMoreIfNeeded(r.Store, last)
	assertTrue(t, len(m.Entries()) == 120 && !m.CanLoadMore(), "all loaded")
	ids := map[int64]struct{}{}
	for _, e := range m.Entries() {
		ids[e.ID] = struct{}{}
	}
	assertEq(t, len(ids), 120, "no duplicates")
	assertStrings(t, historyReads(r), []string{"history:0:50", "history:50:50", "history:100:50"}, "reads")
	m.LoadMore(r.Store)
	assertEq(t, len(historyReads(r)), 3, "nothing to load: no extra read")
}

// Rust: tests.rs::history_empty_and_reload_follows_revision
// Pins CORE-477, CORE-481, CORE-483.
func TestHistoryEmptyAndReloadFollowsRevision(t *testing.T) {
	r, m := historyRig(0)
	m.Reload(r.Store)
	assertTrue(t, m.Loaded() && len(m.Entries()) == 0 && m.Total() == 0, "empty")
	assertEq(t, HistoryUnavailableReason(r.Store), domain.None[string](), "available")
	r, m = historyRig(120)
	m.Reload(r.Store)
	m.LoadMore(r.Store)
	assertEq(t, len(m.Entries()), 100, "two pages")
	before := r.Store.State()
	rows := []domain.HistoryEntry{historyEntry(121)}
	for i := 0; i < 120; i++ {
		rows = append(rows, historyEntry(int64(120-i)))
	}
	r.Engine.SetHistory(rows)
	r.Send(domain.HistoryChangedEvent{})
	assertTrue(t, HistoryNeedsReload(before, r.Store.State()), "needs reload")
	m.Reload(r.Store)
	assertTrue(t, m.Total() == 121 && m.Entries()[0].ID == 121, "reloaded")
	assertEq(t, len(m.Entries()), 100, "the pages already shown are re-read, not reset to one page")
	// From testNoReadIsMadeWithoutAChangeEvent.
	s := r.Store.State()
	r.Send(callEv(1, domain.CallActive, domain.DirectionOutgoing, "sip:x", 0))
	assertTrue(t, !HistoryNeedsReload(s, r.Store.State()), "no change event, no reload")
}

// Rust: tests.rs::history_read_error_is_surfaced
// Pins CORE-484, CORE-492, CORE-493.
func TestHistoryReadErrorIsSurfaced(t *testing.T) {
	r, m := historyRig(0)
	r.Engine.FailOp("history", engineErr(8, "disk I/O error"))
	m.Reload(r.Store)
	assertTrue(t, strings.Contains(m.Error().Unwrap().Detail, "disk I/O error"), "error")
	assertTrue(t, m.Loaded(), "loaded")
	m.DismissError()
	assertTrue(t, m.Error().IsNone(), "dismissed")
}

// Rust: tests.rs::no_persistence_means_an_explanation_not_an_error
// Pins CORE-479, CORE-480, CORE-482.
func TestNoPersistenceMeansAnExplanationNotAnError(t *testing.T) {
	r := newUnstartedRig()
	r.Engine.SetPersistence(domain.PersistenceUnavailable("/x/dringg.sqlite", "file is not a database"))
	r.Store.Start()
	m := NewHistoryModel()
	m.Reload(r.Store)
	assertTrue(t, strings.Contains(HistoryUnavailableReason(r.Store).Unwrap(), "/x/dringg.sqlite"), "path in the explanation")
	assertTrue(t, m.Error().IsNone() && len(m.Entries()) == 0, "no error, no entries")
	assertEq(t, len(hasPrefix(r.Engine.DBCalls(), "history")), 0, "the engine is not asked")
	r2 := newUnstartedRig()
	r2.Engine.SetPersistence(domain.PersistenceDisabled())
	r2.Store.Start()
	assertTrue(t, strings.Contains(HistoryUnavailableReason(r2.Store).Unwrap(), "not recorded"), "disabled explanation")
}

// Rust: tests.rs::history_delete_and_clear_map_to_engine_calls_and_reload
// Pins CORE-490, CORE-491.
func TestHistoryDeleteAndClearMapToEngineCallsAndReload(t *testing.T) {
	r, m := historyRig(3)
	m.Reload(r.Store)
	m.Delete(r.Store, 2)
	assertStrings(t, hasPrefix(r.Engine.DBCalls(), "deleteHistoryEntry"), []string{"deleteHistoryEntry:2"}, "delete")
	var ids []int64
	for _, e := range m.Entries() {
		ids = append(ids, e.ID)
	}
	assertTrue(t, slices.Equal(ids, []int64{3, 1}), fmt.Sprintf("ids %v", ids))
	m.Delete(r.Store, 2) // already gone: not an error
	assertTrue(t, m.Error().IsNone(), "not an error")
	m.Clear(r.Store)
	assertTrue(t, contains(r.Engine.DBCalls(), "clearHistory"), "clear")
	assertTrue(t, len(m.Entries()) == 0 && m.Total() == 0, "empty")
}

// Rust: tests.rs::call_back_account_resolution_table
// Pins CORE-498, CORE-501, CORE-502, CORE-503, CORE-504.
func TestCallBackAccountResolutionTable(t *testing.T) {
	loc := newRig().Store.Localizer()
	w := state.AccountProfileWithEngine(storedAcc(1, "w"), 1)
	home := storedAcc(2, "h")
	home.DisplayName = domain.Some("Home")
	h := state.AccountProfileWithEngine(home, 2)
	resolve := func(u domain.Option[domain.UUID], profiles, dialable []state.AccountProfile) domain.Option[domain.UUID] {
		p, err := AccountForCallBack(loc, wiring.Rules{}, u, profiles, dialable)
		if err != nil {
			return domain.None[domain.UUID]()
		}
		return domain.Some(p.ID())
	}
	both := []state.AccountProfile{w, h}
	assertEq(t, resolve(domain.Some(uuid(2)), both, []state.AccountProfile{w, h}), domain.Some(uuid(2)), "the entry's own account")
	assertEq(t, resolve(domain.None[domain.UUID](), both, []state.AccountProfile{w, h}), domain.Some(uuid(1)), "no account on the entry: default")
	assertEq(t, resolve(domain.Some(uuid(99)), both, []state.AccountProfile{w, h}), domain.Some(uuid(1)), "deleted account: default")
	assertEq(t, resolve(domain.Some(uuid(99)), both, []state.AccountProfile{h}), domain.Some(uuid(2)), "default = first registered")
	assertEq(t, resolve(domain.Some(uuid(2)), both, []state.AccountProfile{w}), domain.None[domain.UUID](), "the entry's account exists but is not registered: no silent switch")
	_, err := AccountForCallBack(loc, wiring.Rules{}, domain.Some(uuid(2)), both, []state.AccountProfile{w})
	e := assertErr(t, err, "not registered")
	assertTrue(t, strings.Contains(e.Detail, "not registered") && strings.Contains(e.Detail, "Home"), "detail "+e.Detail)
	assertEq(t, resolve(domain.None[domain.UUID](), []state.AccountProfile{w}, nil), domain.None[domain.UUID](), "no dialable account")
}

func withEntry(uri string, acc domain.Option[domain.UUID]) domain.HistoryEntry {
	e := historyEntry(1)
	e.RemoteURI = uri
	e.AccountUUID = acc
	return e
}

// Rust: tests.rs::call_back_uses_the_entrys_account_or_the_default
// Pins CORE-500, CORE-503.
func TestCallBackUsesTheEntrysAccountOrTheDefault(t *testing.T) {
	r, m := historyRig(0)
	_ = r.Store.SaveAccount(storedAcc(1, "work"), domain.NoSecret())
	_ = r.Store.SaveAccount(storedAcc(2, "home"), domain.NoSecret())
	registered(r, 1)
	registered(r, 2)
	last := func() string { c := r.Engine.Calls(); return c[len(c)-1] }
	assertTrue(t, m.CallBack(r.Store, withEntry("sip:alice@pbx.example", domain.Some(uuid(2)))).IsSome(), "call back")
	assertEq(t, last(), "makeCall:2:sip:alice@pbx.example", "the entry's account (engine id 2), full URI")
	m.CallBack(r.Store, withEntry("sip:alice@pbx.example", domain.Some(uuid(77))))
	assertEq(t, last(), "makeCall:1:sip:alice@pbx.example", "deleted account: default")
	m.CallBack(r.Store, withEntry("sip:bob@pbx.example", domain.None[domain.UUID]()))
	assertEq(t, last(), "makeCall:1:sip:bob@pbx.example", "no account: default")
	assertTrue(t, m.Error().IsNone(), "no error")
}

// Rust: tests.rs::call_back_errors_are_shown_not_thrown
// Pins CORE-497, CORE-498, CORE-500.
func TestCallBackErrorsAreShownNotThrown(t *testing.T) {
	r, m := historyRig(0)
	_ = r.Store.SaveAccount(storedAcc(1, "work"), domain.NoSecret())
	_ = r.Store.SaveAccount(storedAcc(2, "home"), domain.NoSecret())
	registered(r, 1)
	assertTrue(t, m.CallBack(r.Store, withEntry("sip:alice@pbx.example", domain.Some(uuid(2)))).IsNone(), "not registered")
	assertTrue(t, strings.Contains(m.Error().Unwrap().Detail, "not registered"), "detail")
	assertEq(t, len(hasPrefix(r.Engine.Calls(), "makeCall")), 0, "no call")
	m.DismissError()
	r.Engine.FailWith(engineErr(1, "invalid destination"))
	m.CallBack(r.Store, withEntry("sip:???", domain.Some(uuid(1))))
	assertTrue(t, strings.Contains(m.Error().Unwrap().Detail, "invalid destination"), "core error")
	r.Engine.FailWith(noEngineErr())
	m.CallBack(r.Store, withEntry("", domain.None[domain.UUID]()))
	assertEq(t, m.Error().Unwrap().Detail, "Enter a number or address.", "empty destination")
}

// Rust: tests.rs::call_back_disabled_at_the_call_limit_like_the_dial_view
// Pins CORE-496.
func TestCallBackDisabledAtTheCallLimitLikeTheDialView(t *testing.T) {
	r, m := historyRig(0)
	_ = r.Store.SaveAccount(storedAcc(1, "work"), domain.NoSecret())
	registered(r, 1)
	for i := int32(1); i <= 4; i++ {
		r.Send(callEv(i, domain.CallActive, domain.DirectionOutgoing, "sip:x", 0))
	}
	assertEq(t, m.CallBackDisabledReason(r.Store, historyEntry(1)), domain.Some("Maximum of 4 calls reached. End a call first."), "limit")
}

// Rust: tests.rs::history_is_a_read_through_not_mirrored_into_app_state
// Pins CORE-494.
func TestHistoryIsAReadThroughNotMirroredIntoAppState(t *testing.T) {
	r, m := historyRig(5)
	m.Reload(r.Store)
	assertEq(t, len(m.Entries()), 5, "entries")
	assertEq(t, r.Store.State().HistoryRevision, uint64(0), "revision")
	assertTrue(t, !strings.Contains(fmt.Sprintf("%#v", r.Store.State()), "HistoryEntry"), "not mirrored")
}

// ---- From AudioTests.AudioDeviceModelTests ----

func dev(id int32, name, driver string, inp, out int32, di, dOut bool) domain.AudioDevice {
	return domain.AudioDevice{ID: id, Name: name, Driver: driver, InputChannels: inp, OutputChannels: out, IsDefaultInput: di, IsDefaultOutput: dOut}
}

func devices() []domain.AudioDevice {
	return []domain.AudioDevice{
		dev(0, "Built-in Mic", "WASAPI", 2, 0, true, false),
		dev(1, "Built-in Speakers", "WASAPI", 0, 2, false, true),
		dev(2, "USB Headset", "WASAPI", 1, 2, false, false),
	}
}

func audioRig(devs []domain.AudioDevice, pref present.AudioPreference) (*Rig, *AudioDeviceModel) {
	r := newUnstartedRig()
	r.Engine.SetDevices(devs)
	wiring.Audio{}.SavePreference(pref, r.Prefs, r.Store.Identity())
	r.Store.Start()
	m := NewAudioDeviceModel(r.Store, wiring.Audio{})
	m.EngineStarted(r.Store)
	return r, m
}

func headsetKey() domain.Option[present.AudioDeviceKey] {
	return domain.Some(present.NewAudioDeviceKey("USB Headset", "WASAPI"))
}

// Rust: tests.rs::launch_applies_saved_preference
// Pins CORE-465, CORE-586.
func TestLaunchAppliesSavedPreference(t *testing.T) {
	r, m := audioRig(devices(), present.AudioPreference{Input: headsetKey(), Output: headsetKey()})
	assertEq(t, m.Capture(), domain.DeviceSelection(2), "capture")
	assertEq(t, m.Playback(), domain.DeviceSelection(2), "playback")
	assertTrue(t, contains(r.Engine.DBCalls(), "setAudioDevices:2:2"), "applied")
	assertEq(t, len(m.Devices()), 3, "devices")
	assertEq(t, len(m.Notices()), 0, "no notices")
}

// Rust: tests.rs::saved_device_absent_uses_default_keeps_preference_and_comes_back
// Pins CORE-464, CORE-587.
func TestSavedDeviceAbsentUsesDefaultKeepsPreferenceAndComesBack(t *testing.T) {
	two := slices.Clone(devices()[:2])
	r, m := audioRig(two, present.AudioPreference{Input: headsetKey()})
	assertTrue(t, len(m.Notices()) > 0, "notice")
	assertEq(t, m.Capture(), domain.SystemDefaultSelection(), "default in use")
	assertEq(t, m.Preference().Input, headsetKey(), "preference kept")
	choices := m.InputChoices()
	assertEq(t, choices[len(choices)-1].Title, "USB Headset (not connected)", "the saved device is listed as not connected")
	// re-plugged (hardware change -> refresh)
	r.Engine.SetDevicesAfterRefresh(devices())
	m.HardwareChanged(r.Store)
	assertEq(t, m.Capture(), domain.DeviceSelection(2), "back on the headset")
	assertEq(t, len(m.Notices()), 0, "notice gone")
	assertTrue(t, contains(r.Engine.DBCalls(), "refreshAudioDevices"), "refreshed")
}

// Rust: tests.rs::unplug_selected_device_falls_back_and_preference_is_reapplied_after_refresh
// Pins CORE-465, CORE-588.
func TestUnplugSelectedDeviceFallsBackAndPreferenceIsReappliedAfterRefresh(t *testing.T) {
	r, m := audioRig(devices(), present.AudioPreference{Input: headsetKey()})
	assertEq(t, m.Capture(), domain.DeviceSelection(2), "on the headset")
	r.Engine.SetDevicesAfterRefresh(slices.Clone(devices()[:2])) // the core also clears the vanished selection itself
	m.HardwareChanged(r.Store)
	assertTrue(t, len(m.Devices()) == 2 && m.Capture() == domain.SystemDefaultSelection(), "fallback")
	assertEq(t, len(m.Notices()), 1, "one notice")
	assertEq(t, m.Preference().Input, headsetKey(), "kept for the next plug-in")
	// plugged in again; ids shifted
	shifted := []domain.AudioDevice{dev(0, "Built-in Mic", "WASAPI", 2, 0, true, false), dev(1, "USB Headset", "WASAPI", 1, 2, false, false), dev(2, "Built-in Speakers", "WASAPI", 0, 2, false, true)}
	r.Engine.SetDevicesAfterRefresh(shifted)
	m.HardwareChanged(r.Store)
	assertEq(t, m.Capture(), domain.DeviceSelection(1), "re-selected at the new index")
}

// Rust: tests.rs::core_event_reloads_list_and_shutdown_stops_following
// Pins CORE-463, CORE-464, CORE-589.
func TestCoreEventReloadsListAndShutdownStopsFollowing(t *testing.T) {
	r, m := audioRig(slices.Clone(devices()[:2]), present.AudioPreference{})
	assertEq(t, len(m.Devices()), 2, "devices")
	before := r.Store.State()
	r.Engine.SetDevices(devices())
	r.Send(domain.AudioDevicesChangedEvent{})
	assertTrue(t, m.NeedsReload(before, r.Store.State()), "needs reload")
	m.Reload(r.Store, false)
	assertEq(t, len(m.Devices()), 3, "reloaded")
	assertEq(t, r.Store.State().AudioDevicesRevision, uint64(1), "revision")
	m.WillShutdown()
	b := r.Store.State()
	r.Send(domain.AudioDevicesChangedEvent{})
	assertTrue(t, !m.NeedsReload(b, r.Store.State()), "stopped following")
	m.HardwareChanged(r.Store)
	assertEq(t, len(m.Devices()), 3, "no work after shutdown")
}

// Rust: tests.rs::user_selection_applies_persists_and_reflects_core_selection
// Pins CORE-466, CORE-467, CORE-590.
func TestUserSelectionAppliesPersistsAndReflectsCoreSelection(t *testing.T) {
	r, m := audioRig(devices(), present.AudioPreference{})
	m.SelectOutput(r.Store, headsetKey())
	assertEq(t, m.Playback(), domain.DeviceSelection(2), "playback")
	_, playback, err := r.Engine.SelectedAudioDevices()
	assertNoErr(t, err, "selected")
	assertEq(t, playback, domain.DeviceSelection(2), "core playback")
	assertEq(t, wiring.Audio{}.LoadPreference(r.Prefs, r.Store.Identity()).Output, headsetKey(), "persisted")
	m.SelectOutput(r.Store, domain.None[present.AudioDeviceKey]())
	assertEq(t, m.Playback(), domain.SystemDefaultSelection(), "default")
	assertEq(t, wiring.Audio{}.LoadPreference(r.Prefs, r.Store.Identity()).Output, domain.None[present.AudioDeviceKey](), "persisted default")
}

// Rust: tests.rs::failed_selection_is_not_persisted_and_shows_error
// Pins CORE-467, CORE-471, CORE-473, CORE-591.
func TestFailedSelectionIsNotPersistedAndShowsError(t *testing.T) {
	r, m := audioRig(devices(), present.AudioPreference{})
	r.Engine.FailOp("setAudioDevices", engineErr(3, "no such device"))
	m.SelectInput(r.Store, headsetKey())
	r.Engine.FailOp("setAudioDevices", noEngineErr())
	assertTrue(t, m.Error().IsSome(), "error shown")
	assertEq(t, m.Preference().Input, domain.None[present.AudioDeviceKey](), "preference unchanged")
	assertEq(t, wiring.Audio{}.LoadPreference(r.Prefs, r.Store.Identity()).Input, domain.None[present.AudioDeviceKey](), "not persisted")
	m.DismissError()
	assertTrue(t, m.Error().IsNone(), "dismissed")
}

// Rust: tests.rs::unreadable_device_list_leaves_the_model_unchanged
// Pins CORE-465, CORE-592.
func TestUnreadableDeviceListLeavesTheModelUnchanged(t *testing.T) {
	r, m := audioRig(devices(), present.AudioPreference{})
	r.Engine.FailOp("audioDevices", engineErr(2, "x"))
	m.Reload(r.Store, true)
	assertEq(t, len(m.Devices()), 3, "devices unchanged")
}

// ---- Transfer sheet: contact picker (same rules as TransferContactTests.swift) ----

func cuuid(n uint64) contacts.Uuid { return contacts.Uuid(domain.UUIDFromUint64(n)) }

func bookEntry(id uint64, name, address, notes string) contacts.Contact {
	return contacts.Contact{ID: cuuid(id), Name: name, Address: address, Notes: notes}
}

func transferBook() []contacts.Contact {
	return []contacts.Contact{
		bookEntry(1, "Alice Martin", "602", "Desk\nsecond line"),
		bookEntry(2, "alice martin", "sip:alice@example.invalid", "Mobile"),
		bookEntry(3, "Bob", "sip:Bob@example.invalid", ""),
		bookEntry(4, "Carol", "+33123456789", ""),
	}
}

// Rust: tests.rs::transfer_contacts_sharing_a_name_are_one_person_with_several_numbers
// Pins CORE-454, CORE-455, CORE-456, CORE-524.
func TestTransferContactsSharingANameAreOnePersonWithSeveralNumbers(t *testing.T) {
	loc := newRig().Store.Localizer()
	book := transferBook()
	people := GroupTransferContacts(book, book, math.MaxInt)
	var names []string
	for _, p := range people {
		names = append(names, p.Name)
	}
	assertStrings(t, names, []string{"Alice Martin", "Bob", "Carol"}, "names")
	assertTrue(t, people[0].NeedsNumberChoice(), "alice needs a choice")
	assertEq(t, people[0].ID, cuuid(1), "id of the first entry")
	var labels []string
	for _, n := range people[0].Numbers {
		labels = append(labels, TransferNumberLabel(wiring.Rules{}, n))
	}
	assertStrings(t, labels, []string{"602 · Desk", "sip:alice@example.invalid · Mobile"}, "number labels")
	assertEq(t, people[0].Label(loc, wiring.Rules{}), "Alice Martin · 2 numbers", "label")
	assertTrue(t, !people[1].NeedsNumberChoice(), "bob has one number")
	assertEq(t, people[1].Label(loc, wiring.Rules{}), "Bob · sip:Bob@example.invalid", "bob label")
	// One matching entry lists the person with all their numbers; no match lists nobody.
	onlyMobile := GroupTransferContacts(book[1:2], book, math.MaxInt)
	assertEq(t, len(onlyMobile), 1, "one person")
	assertEq(t, len(onlyMobile[0].Numbers), 2, "all numbers")
	assertEq(t, len(GroupTransferContacts(nil, book, math.MaxInt)), 0, "nobody")
	capped := GroupTransferContacts(book, book, 2)
	names = nil
	for _, p := range capped {
		names = append(names, p.Name)
	}
	assertStrings(t, names, []string{"Alice Martin", "Bob"}, "the limit counts people, not entries")
	assertEq(t, len(capped[0].Numbers), 2, "numbers of the first")
}

// Rust: tests.rs::transfer_single_number_contact_fills_destination_and_is_sent_unchanged
// Pins CORE-448, CORE-452, CORE-525.
func TestTransferSingleNumberContactFillsDestinationAndIsSentUnchanged(t *testing.T) {
	r := transferRig()
	book := transferBook()
	bob := GroupTransferContacts(book[2:3], book, math.MaxInt)[0]
	m := NewTransferSheetModel(r.Store, 10, "600")
	m.SelectContact(bob)
	// The field reports the programmatic change: a saved address is not a paste to sanitise.
	m.DestinationChanged("", "sip:Bob@example.invalid")
	assertTrue(t, m.SelectedContact != nil && m.SelectedContact.Equal(bob), "contact kept")
	assertEq(t, m.SelectedNumber, domain.Some(cuuid(3)), "number")
	assertEq(t, m.Destination, "sip:Bob@example.invalid", "destination")
	assertEq(t, m.DisabledReason(r.Store.State()), domain.None[string](), "enabled")
	assertTrue(t, m.Submit(r.Store), "submit")
	calls := r.Engine.Calls()
	assertEq(t, calls[len(calls)-1], "transfer:10:sip:Bob@example.invalid", "engine call")
}

// Rust: tests.rs::transfer_several_numbers_require_a_choice_for_blind_and_supervised
// Pins CORE-448, CORE-449, CORE-451, CORE-521, CORE-526.
func TestTransferSeveralNumbersRequireAChoiceForBlindAndSupervised(t *testing.T) {
	book := transferBook()
	alice := GroupTransferContacts(book[:1], book, math.MaxInt)[0]
	// Blind.
	r := transferRig()
	m := NewTransferSheetModel(r.Store, 10, "600")
	m.SelectContact(alice)
	assertEq(t, m.Destination, "", "destination empty")
	assertTrue(t, m.SelectedNumber.IsNone(), "no number")
	assertEq(t, m.DisabledReason(r.Store.State()), domain.Some("Choose which number to use."), "choose")
	assertTrue(t, !m.Submit(r.Store), "submit refused")
	assertEq(t, len(r.Engine.Calls()), 0, "nothing reaches the core without a chosen number")
	m.SelectNumber(cuuid(3))
	assertTrue(t, m.SelectedNumber.IsNone(), "an entry of another person is ignored")
	m.SelectNumber(cuuid(2))
	m.DestinationChanged("", "sip:alice@example.invalid")
	assertEq(t, m.Destination, "sip:alice@example.invalid", "destination")
	assertTrue(t, m.SelectedContact != nil, "still selected")
	m.SelectNumber(cuuid(1))
	assertEq(t, m.Destination, "602", "the choice can be changed")
	assertEq(t, m.DisabledReason(r.Store.State()), domain.None[string](), "enabled")
	assertTrue(t, m.Submit(r.Store), "submit")
	assertStrings(t, r.Engine.Calls(), []string{"transfer:10:602"}, "calls")

	// Supervised: the same chosen number is called for the consultation, then completed or cancelled.
	r = transferRig()
	m = NewTransferSheetModel(r.Store, 10, "600")
	m.SelectContact(alice)
	var supervisor SupervisedTransferModel
	assertErr(t, supervisor.Begin(r.Store, m.Call, m.Destination), "no number chosen: no consultation")
	assertEq(t, len(r.Engine.Calls()), 0, "nothing sent")
	m.SelectNumber(cuuid(2))
	assertNoErr(t, supervisor.Begin(r.Store, m.Call, m.Destination), "begin")
	calls := r.Engine.Calls()
	assertEq(t, calls[0], "hold:10:true", "hold first")
	assertTrue(t, strings.HasPrefix(calls[1], "makeCall:") && strings.HasSuffix(calls[1], ":sip:alice@example.invalid"), fmt.Sprint(calls))
	assertEq(t, len(hasPrefix(calls, "transfer:")), 0, "supervised never falls back to blind")
	assertErr(t, supervisor.Complete(r.Store, m.Call), "not answered yet")
	assertNoErr(t, supervisor.Cancel(r.Store, m.Call), "cancel")
	assertTrue(t, supervisor.Snapshot(r.Store.State()).IsNone(), "no consultation")
	calls = r.Engine.Calls()
	assertEq(t, calls[len(calls)-1], "hold:10:false", "source resumed")
}

// Rust: tests.rs::transfer_typing_after_a_pick_ends_the_selection_and_clear_returns_to_typing
// Pins CORE-450, CORE-452, CORE-527.
func TestTransferTypingAfterAPickEndsTheSelectionAndClearReturnsToTyping(t *testing.T) {
	r := transferRig()
	book := transferBook()
	people := GroupTransferContacts(book, book, math.MaxInt)
	bob := people[1]
	alice := people[0]
	m := NewTransferSheetModel(r.Store, 10, "600")
	m.SelectContact(bob)
	m.DestinationChanged("sip:Bob@example.invalid", "sip:Bob@example.invalidx")
	assertTrue(t, m.SelectedContact == nil, "selection ended")
	assertTrue(t, m.SelectedNumber.IsNone(), "number cleared")
	assertEq(t, m.Destination, "sip:Bob@example.invalidx", "the edited text is kept")
	m.SelectContact(alice)
	assertEq(t, m.Destination, "", "switching to a person with several numbers clears the old number")
	m.ClearContact()
	assertTrue(t, m.SelectedContact == nil, "cleared")
	assertEq(t, m.DisabledReason(r.Store.State()), domain.Some("Enter a number or address."), "typing again")
	m.DestinationChanged("", "(555) 123-4567")
	assertEq(t, m.Destination, "5551234567", "a typed or pasted number keeps the dial field's rules")
	assertTrue(t, m.Submit(r.Store), "submit")
	assertStrings(t, r.Engine.Calls(), []string{"transfer:10:5551234567"}, "calls")
}

// new: firstLine is Rust `lines().next()`: a bare trailing CR stays, CRLF is stripped.
func TestFirstLineMatchesRustLines(t *testing.T) {
	for in, want := range map[string]string{"": "", "x": "x", "x\r": "x\r", "x\r\ny": "x", "x\ny": "x", "\r\n": "", "\nx": "", "a\rb": "a\rb"} {
		assertEq(t, FirstLine(in), want, in)
	}
}

// new: SelectContact keeps its own copy of the caller's numbers.
func TestSelectContactCopiesTheCallersSlice(t *testing.T) {
	r := newRig()
	book := transferBook()
	person := GroupTransferContacts(book, book, math.MaxInt)[0]
	m := NewTransferSheetModel(r.Store, 1, "x")
	m.SelectContact(person)
	orig := person.Numbers[0].Address
	person.Numbers[0].Address = "mutated"
	person.Numbers[1].ID = cuuid(99)
	assertEq(t, m.SelectedContact.Numbers[0].Address, orig, "the model has its own copy")
	assertEq(t, m.SelectedContact.Numbers[1].ID, cuuid(2), "ids too")
}
