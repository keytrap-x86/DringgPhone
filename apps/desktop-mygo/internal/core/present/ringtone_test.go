package present

import (
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
)

func ringCall(s *state.AppState, id domain.CallID, next domain.CallState) *state.AppState {
	dir := domain.DirectionIncoming
	if next == domain.CallRinging {
		dir = domain.DirectionOutgoing
	}
	return state.Reduce(s, domain.CallStateEvent{
		Call: id, Account: 1, State: next, Direction: dir, RemoteURI: "sip:caller@example.com",
	}, domain.Timestamp(0))
}

// Rust: ringtone.rs::rings_until_the_last_incoming_call_leaves_incoming_state
// CORE-331, CORE-332
func TestRingsUntilTheLastIncomingCallLeavesIncomingState(t *testing.T) {
	s := state.NewAppState()
	s.Engine = state.EngineRunningStatus()
	isTrue(t, !ShouldRing(s))
	s = ringCall(s, 1, domain.CallRinging)
	isTrue(t, !ShouldRing(s), "outgoing ringback is not an incoming ringtone")
	s = ringCall(s, 2, domain.CallIncoming)
	s = ringCall(s, 3, domain.CallIncoming)
	isTrue(t, ShouldRing(s))
	s.MarkUserHandled(2)
	isTrue(t, ShouldRing(s), "answering one caller must not silence another")
	s = ringCall(s, 2, domain.CallConnecting)
	isTrue(t, ShouldRing(s), "another caller still rings")
	s = ringCall(s, 3, domain.CallEnded)
	isTrue(t, !ShouldRing(s))
	s = ringCall(s, 4, domain.CallIncoming)
	isTrue(t, ShouldRing(s))
	s.MarkUserHandled(4)
	isTrue(t, !ShouldRing(s), "answer/decline silences the call before its next SIP event")
	s = ringCall(s, 5, domain.CallIncoming)
	isTrue(t, ShouldRing(s))
	s.Engine = state.EngineStoppedStatus()
	isTrue(t, !ShouldRing(s), "shutdown can leave stale call entries")
}

// new (no Rust test): CORE-331 only a Running engine rings: Starting and Failed do not.
func TestShouldRingNeedsARunningEngine(t *testing.T) {
	s := ringCall(state.NewAppState(), 1, domain.CallIncoming)
	isTrue(t, !ShouldRing(s), "engine still Starting")
	s.Engine = state.EngineFailedStatus(domain.NewPresentableError("a", "b"))
	isTrue(t, !ShouldRing(s))
	s.Engine = state.EngineRunningStatus()
	isTrue(t, ShouldRing(s))
}
