package intents_test

import (
	"errors"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	. "dringgphone/desktop/internal/core/intents"
)

// Independent verification of the call handoff model (2026-12-01): edge cases the other tests do not cover, and the
// defects found then (D1, D2, D5), fixed since and pinned here.

func TestHandoffSecondBeginWhileOneIsLiveIsRefused(t *testing.T) {
	r := newHoRig(t)
	r.offered()
	r.call(2, domain.CallActive)
	err := r.m.Begin(r.rig.Store, 2, []string{hoPeer}, r.in)
	assertTrue(t, errors.Is(err, RefuseBusy), "busy while the first handoff is live")
	assertStrings(t, r.calls(), []string{"transfer:1:8705"}, "the second call is not parked")
}

func TestHandoffCancelRefusedWhileParkingAndAfterTheOutcome(t *testing.T) {
	r := newHoRig(t)
	r.call(1, domain.CallActive)
	assertNoErr(t, r.m.Begin(r.rig.Store, 1, []string{hoPeer}, r.in), "begin")
	_, err := r.m.Cancel(r.rig.Store)
	assertTrue(t, errors.Is(err, RefuseNotCancellable), "nothing offered yet")
	r2 := newHoRig(t)
	r2.offered()
	r2.observe(sourceRec(domain.HandoffExpired))
	_, err = r2.m.Cancel(r2.rig.Store)
	assertTrue(t, errors.Is(err, RefuseNotCancellable), "not once retrieving")
}

func TestHandoffRetrieveWithoutAFreeLineFails(t *testing.T) {
	r := newHoRig(t)
	r.offered()
	for id := domain.CallID(2); id <= 5; id++ {
		r.call(id, domain.CallActive) // four other calls arrived while the call was parked
	}
	r.observe(sourceRec(domain.HandoffExpired))
	assertEq(t, r.source().Phase, SourceFailed, "failed")
	assertEq(t, r.source().Failure, FailureNoLine, "no line for the retrieve")
	assertTrue(t, !contains(r.rig.Engine.Calls(), "makeCall"), "no fifth call attempted")
}

func TestHandoffTargetNeverDialsWhenTheClaimIsLostOrTheOfferWentAway(t *testing.T) {
	for _, st := range []domain.HandoffState{domain.HandoffClaimed, domain.HandoffCancelled, domain.HandoffExpired} {
		r := newHoRig(t)
		claim := r.accept()
		// the listing moves on before the claim's reply arrives: nothing happens until the reply
		r.observe(target(st, hoPeer2))
		assertEq(t, r.incoming().Phase, TargetClaiming, "the reply decides")
		r.reply(claim, domain.HandoffReply{Status: domain.HandoffConflict})
		assertEq(t, r.incoming().Phase, TargetLost, "lost")
		assertTrue(t, !contains(r.rig.Engine.Calls(), "makeCall"), "never dials")
	}
}

func TestHandoffRepeatedListingsDoNotRingAgain(t *testing.T) {
	r := newHoRig(t)
	r.observe(target(domain.HandoffOffered, ""))
	_, err := r.m.Decline(r.rig.Store, hoID)
	assertNoErr(t, err, "decline")
	r.observe(target(domain.HandoffOffered, ""))
	assertEq(t, len(r.m.Snapshot().Incoming), 0, "a declined offer never comes back while listed")
}

// ---- defects found by the verification, fixed since ----

// D1: after a successful park, an offer POST whose reply is lost (the gateway committed it) must not be retrieved at once:
// the source asks for the listing, withdraws the offer it finds there, and retrieves only once the cancel is confirmed; a
// cancel refused because a target claimed it meanwhile follows the claimed path instead.
func TestHandoffALostOfferReplyIsWithdrawnBeforeTheRetrieve(t *testing.T) {
	r := newHoRig(t)
	offer := r.beginParked()
	reqs := r.reply(offer, domain.HandoffReply{Status: domain.HandoffUnreachable})
	assertTrue(t, len(reqs) == 1 && reqs[0].Refresh, "the listing is asked for first")
	assertEq(t, r.source().Phase, SourceOffering, "not retrieved before the listing")
	reqs = r.observe(sourceRec(domain.HandoffOffered)) // the listing shows the offer the gateway did create
	var cancel HandoffRequest
	for _, q := range reqs {
		if q.Action == domain.HandoffCancel && q.HandoffID == hoID {
			cancel = q
		}
	}
	assertTrue(t, cancel.Seq != 0, "the committed offer is withdrawn")
	assertTrue(t, !strings.Contains(strings.Join(r.calls(), " "), "makeCall"), "no retrieve before the cancel is confirmed")
	r.reply(cancel, domain.HandoffReply{Status: domain.HandoffOK, State: domain.Some(domain.HandoffCancelled)})
	r.retrieved(RetrieveOfferFailed)

	// the cancel answers 409: a target claimed it: the claimed path, no retrieve
	r2 := newHoRig(t)
	offer = r2.beginParked()
	r2.reply(offer, domain.HandoffReply{Status: domain.HandoffUnreachable})
	for _, q := range r2.observe(sourceRec(domain.HandoffOffered)) {
		if q.Action == domain.HandoffCancel {
			r2.reply(q, domain.HandoffReply{Status: domain.HandoffConflict})
		}
	}
	r2.observe(sourceRec(domain.HandoffClaimed))
	assertEq(t, r2.source().Phase, SourceClaimed, "claimed path")
	r2.observe(sourceRec(domain.HandoffCompleted))
	assertEq(t, r2.source().Phase, SourceTaken, "taken")

	// no listing at all: the slot is not dialled before the offer has surely expired (20 s + 12 s + 2 s from its sending)
	r4 := newHoRig(t)
	offer = r4.beginParked()
	sent := r4.rig.Clock.Now()
	r4.reply(offer, domain.HandoffReply{Status: domain.HandoffUnreachable})
	r4.rig.Clock.Set(domain.Timestamp(sent.Millis() + HandoffBlindRetrieveAfter.Milliseconds() - 1000))
	r4.reconcile()
	assertTrue(t, !strings.Contains(strings.Join(r4.calls(), " "), "makeCall"), "not dialled while the offer may live")
	r4.rig.Clock.Set(domain.Timestamp(sent.Millis() + HandoffBlindRetrieveAfter.Milliseconds()))
	r4.reconcile()
	assertEq(t, r4.source().Phase, SourceRetrieving, "retrieved after the blind bound")

	// the cancel of the found offer is unreachable: sent again, the slot not dialled, until the offer's lifetime has passed
	r5 := newHoRig(t)
	offer = r5.beginParked()
	sent = r5.rig.Clock.Now()
	r5.reply(offer, domain.HandoffReply{Status: domain.HandoffUnreachable})
	var cancel5 HandoffRequest
	for _, q := range r5.observe(sourceRec(domain.HandoffOffered)) {
		if q.Action == domain.HandoffCancel {
			cancel5 = q
		}
	}
	cancels := 1
	for range 80 {
		r5.reply(cancel5, domain.HandoffReply{Status: domain.HandoffUnreachable})
		if r5.source().Phase != SourceOffering {
			break
		}
		assertTrue(t, !strings.Contains(strings.Join(r5.calls(), " "), "makeCall"), "not dialled while the cancel is unconfirmed")
		d, _ := r5.m.NextDeadline().Get()
		assertTrue(t, d.Millis() > r5.rig.Clock.Now().Millis(), "never a deadline in the past")
		r5.rig.Clock.Set(d)
		for _, q := range r5.reconcile() {
			if q.Action == domain.HandoffCancel {
				cancel5, cancels = q, cancels+1
			}
		}
	}
	assertTrue(t, cancels > 1, "the cancel is sent again")
	assertTrue(t, r5.rig.Clock.Now().Millis() >= sent.Millis()+HandoffBlindRetrieveAfter.Milliseconds(), "not before the blind bound")
	assertEq(t, r5.source().Phase, SourceRetrieving, "then retrieved")
	assertTrue(t, !strings.Contains(strings.Join(r2.calls(), " "), "makeCall"), "never retrieved")

	// a live offer of this device that this device does not know (a restart) is withdrawn, once, with a neutral notice
	r3 := newHoRig(t)
	reqs = r3.observe(sourceRec(domain.HandoffOffered))
	assertTrue(t, len(reqs) == 1 && reqs[0].Action == domain.HandoffCancel && reqs[0].HandoffID == hoID, "orphan withdrawn")
	assertEq(t, r3.source().Failure, FailureOrphan, "neutral notice")
	assertEq(t, len(r3.observe(sourceRec(domain.HandoffOffered))), 0, "once")
}

// D2: the target posts complete only once the takeover call survived the empty-slot window (the provider answers an empty
// slot and hangs up at once); a call that ends within it is released, with the "call ended" outcome.
func TestHandoffTakeoverOfAnEmptySlotIsNotReportedCompleted(t *testing.T) {
	r := newHoRig(t)
	claim := r.accept()
	r.reply(claim, domain.HandoffReply{Status: domain.HandoffOK, Slot: "705"})
	id := r.incoming().Call.Unwrap()
	r.call(id, domain.CallActive)
	reqs := r.reconcile()
	for _, q := range reqs {
		assertTrue(t, q.Action != domain.HandoffComplete, "no complete before the call survived the empty-slot window")
	}
	r.rig.Clock.AdvanceSecs(1)
	r.call(id, domain.CallEnded)
	release := r.only(r.reconcile(), "release")
	assertEq(t, release.Action, domain.HandoffRelease, "released")
	assertEq(t, r.incoming().Lost, LostEnded, "the call ended")
}

// D5: a cancel whose reply is outstanding when the give-up deadline passes must not leave NextDeadline in the past (the app
// would re-arm its timer every 10 ms).
func TestHandoffDeadlineStaysInTheFutureWhileACancelIsInFlight(t *testing.T) {
	r := newHoRig(t)
	r.offered()
	r.rig.Clock.AdvanceSecs(34)
	_, err := r.m.Cancel(r.rig.Store)
	assertNoErr(t, err, "cancel")
	r.rig.Clock.AdvanceSecs(2)
	assertEq(t, len(r.reconcile()), 0, "waits for the cancel's reply")
	d, ok := r.m.NextDeadline().Get()
	assertTrue(t, !ok || d.Millis() > r.rig.Clock.Now().Millis(), "the next deadline is in the future")
}
