package present

import (
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
)

// Rust: call_window.rs::pops_once_per_new_live_call_then_closes_only_after_last_card_is_dismissed
// CORE-246 CORE-247 CORE-248
func TestPopsOncePerNewLiveCallThenClosesOnlyAfterLastCardIsDismissed(t *testing.T) {
	s := state.NewAppState()
	var policy CallWindowPolicy
	eq(t, policy.Observe(s), CallWindowChange{Show: false, Close: false})
	event := func(id domain.CallID, st domain.CallState) domain.Event {
		return domain.CallStateEvent{Call: id, Account: 1, State: st, Direction: domain.DirectionIncoming, RemoteURI: "sip:600@pbx.test"}
	}
	send := func(e domain.Event) { s = state.Reduce(s, e, t0) }
	send(event(1, domain.CallIncoming))
	isTrue(t, policy.Observe(s).Show)
	isTrue(t, !policy.Observe(s).Show)
	send(event(1, domain.CallActive))
	isTrue(t, !policy.Observe(s).Show)
	send(event(2, domain.CallDialing))
	isTrue(t, policy.Observe(s).Show)
	send(event(1, domain.CallEnded))
	send(event(2, domain.CallEnded))
	isTrue(t, !policy.Observe(s).Close)
	s = s.Clone()
	s.DismissCall(1)
	s.DismissCall(2)
	isTrue(t, policy.Observe(s).Close)
}
