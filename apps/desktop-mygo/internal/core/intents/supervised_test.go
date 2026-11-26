package intents_test

import (
	. "dringgphone/desktop/internal/core/intents"
	"testing"

	"dringgphone/desktop/internal/core/domain"
)

func supCall(r *Rig, id int32, st domain.CallState) {
	r.Send(domain.CallStateEvent{Call: domain.CallID(id), Account: 7, State: st, Direction: domain.DirectionOutgoing, RemoteURI: "sip:600@pbx.test"})
}

// Rust: supervised.rs::begin_holds_uses_same_account_and_early_cancel_returns_original
// Pins CORE-607, CORE-610, CORE-612, CORE-615.
func TestBeginHoldsUsesSameAccountAndEarlyCancelReturnsOriginal(t *testing.T) {
	rig := newRig()
	supCall(rig, 1, domain.CallActive)
	var model SupervisedTransferModel
	assertNoErr(t, model.Begin(rig.Store, 1, " 601 "), "begin")
	assertErr(t, model.Begin(rig.Store, 1, "602"), "second begin")
	assertErr(t, model.Complete(rig.Store, 1), "complete too early")
	assertNoErr(t, model.Cancel(rig.Store, 1), "cancel")
	assertTrue(t, model.Snapshot(rig.Store.State()).IsNone(), "no session")
	assertStrings(t, rig.Engine.Calls(), []string{"hold:1:true", "makeCall:7:601", "hangUp:10", "hold:1:false"}, "calls")
}

// Rust: supervised.rs::invalid_destination_and_dial_failure_do_not_strand_original_on_hold
// Pins CORE-608, CORE-613.
func TestInvalidDestinationAndDialFailureDoNotStrandOriginalOnHold(t *testing.T) {
	rig := newRig()
	supCall(rig, 1, domain.CallActive)
	var model SupervisedTransferModel
	assertErr(t, model.Begin(rig.Store, 1, "\n"), "invalid destination")
	assertEq(t, len(rig.Engine.Calls()), 0, "nothing sent")
	rig.Engine.FailNext("makeCall", domain.NewEngineError(domain.ErrInvalidState, "failed"), 1)
	assertErr(t, model.Begin(rig.Store, 1, "601"), "dial failure")
	assertStrings(t, rig.Engine.Calls(), []string{"hold:1:true", "hold:1:false"}, "calls")
}

// Rust: supervised.rs::answered_completion_waits_for_outcome_and_success_cleans_consultation
// Pins CORE-607, CORE-614, CORE-616.
func TestAnsweredCompletionWaitsForOutcomeAndSuccessCleansConsultation(t *testing.T) {
	rig := newRig()
	supCall(rig, 1, domain.CallActive)
	var model SupervisedTransferModel
	assertNoErr(t, model.Begin(rig.Store, 1, "601"), "begin")
	supCall(rig, 10, domain.CallActive)
	assertEq(t, model.Snapshot(rig.Store.State()).Unwrap().Phase, ConsultReady, "ready")
	assertNoErr(t, model.Complete(rig.Store, 1), "complete")
	assertErr(t, model.Complete(rig.Store, 1), "complete again")
	assertErr(t, model.Cancel(rig.Store, 1), "cancel while completing")
	rig.Send(domain.CallTransferEvent{Call: 1, Account: 7, State: domain.TransferSucceeded, SipStatus: 200})
	assertNoErr(t, model.Reconcile(rig.Store), "reconcile")
	assertTrue(t, model.Snapshot(rig.Store.State()).IsNone(), "session ended")
	assertTrue(t, contains(rig.Engine.Calls(), "transferAttended:1:10"), "transferAttended")
	assertTrue(t, contains(rig.Engine.Calls(), "hangUp:10"), "consultation hung up")
}

// Rust: supervised.rs::ended_dismissed_consultation_keeps_return_available_without_invalid_hangup
// Pins CORE-607, CORE-618.
func TestEndedDismissedConsultationKeepsReturnAvailableWithoutInvalidHangup(t *testing.T) {
	rig := newRig()
	supCall(rig, 1, domain.CallActive)
	var model SupervisedTransferModel
	assertNoErr(t, model.Begin(rig.Store, 1, "601"), "begin")
	supCall(rig, 10, domain.CallEnded)
	assertNoErr(t, model.Reconcile(rig.Store), "reconcile")
	rig.Store.DismissCall(10)
	assertEq(t, model.Snapshot(rig.Store.State()).Unwrap().Phase, ConsultFailed, "failed")
	assertNoErr(t, model.Cancel(rig.Store, 1), "cancel")
	assertTrue(t, !contains(rig.Engine.Calls(), "hangUp:10"), "no invalid hang-up")
	assertTrue(t, contains(rig.Engine.Calls(), "hold:1:false"), "source resumed")
}

// Rust: supervised.rs::failed_refer_retains_calls_and_unknown_outcome_does_not_hangup_consultation
// Pins CORE-616, CORE-617.
func TestFailedReferRetainsCallsAndUnknownOutcomeDoesNotHangupConsultation(t *testing.T) {
	rig := newRig()
	supCall(rig, 1, domain.CallActive)
	var model SupervisedTransferModel
	assertNoErr(t, model.Begin(rig.Store, 1, "601"), "begin")
	supCall(rig, 10, domain.CallActive)
	assertNoErr(t, model.Complete(rig.Store, 1), "complete")
	rig.Send(domain.CallTransferEvent{Call: 1, Account: 7, State: domain.TransferFailed, SipStatus: 403, Reason: "Forbidden"})
	assertNoErr(t, model.Reconcile(rig.Store), "reconcile")
	assertEq(t, model.Snapshot(rig.Store.State()).Unwrap().Phase, ConsultFailed, "failed")
	assertTrue(t, !contains(rig.Engine.Calls(), "hangUp:10"), "consultation kept")
	assertNoErr(t, model.Cancel(rig.Store, 1), "cancel")
	assertNoErr(t, model.Begin(rig.Store, 1, "602"), "a later begin works")
	supCall(rig, 11, domain.CallActive)
	assertNoErr(t, model.Complete(rig.Store, 1), "complete 2")
	supCall(rig, 1, domain.CallEnded)
	assertNoErr(t, model.Reconcile(rig.Store), "reconcile 2")
	assertTrue(t, model.Snapshot(rig.Store.State()).IsNone(), "session ended")
	assertTrue(t, !contains(rig.Engine.Calls(), "hangUp:11"), "unknown outcome: consultation not hung up")
}
