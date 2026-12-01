package intents_test

import (
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	. "dringgphone/desktop/internal/core/intents"
)

// Cross-client checks from the independent verification of 2026-12-01. The Android and iOS models have the same cases
// (HandoffKnownDefectsTest.kt / HandoffKnownDefectsTests.swift).

// R3/R4/R7: the give-up cancel answered 409 (claimed meanwhile) and no listing arrives: one bounded claimed wait, no second
// cancel, then retrieve; an empty slot is then the neutral "taken or ended". Android and iOS send another cancel instead.
func TestHandoffCancel409FollowsTheClaimedPathEvenWithoutAListing(t *testing.T) {
	r := newHoRig(t)
	r.offered()
	r.rig.Clock.AdvanceSecs(int64(HandoffGiveUp.Seconds()))
	cancel := r.only(r.reconcile(), "give-up cancel")
	assertEq(t, cancel.Action, domain.HandoffCancel, "cancel")
	r.reply(cancel, domain.HandoffReply{Status: domain.HandoffConflict})
	r.rig.Clock.AdvanceSecs(int64(HandoffClaimedWait.Seconds()))
	for _, q := range r.reconcile() {
		assertTrue(t, q.Action != domain.HandoffCancel || q.Refresh, "no second cancel after a 409")
	}
	assertEq(t, r.source().Phase, SourceRetrieving, "bounded: retrieves")
	id := r.source().RetrieveCall.Unwrap()
	r.call(id, domain.CallActive)
	r.rig.Clock.AdvanceSecs(1)
	r.call(id, domain.CallEnded)
	r.reconcile()
	assertEq(t, r.source().Failure, FailureTakenOrEnded, "a claim happened: neutral outcome")
}

// R10: a gateway record may carry an empty caller name AND number (the gateway accepts both empty). The takeover call must
// still be shown with a party, never with the slot (was a defect on all three clients: vm.NameAddr("", "")
// declined, the slot was shown). Fixed: the party is the localized "Unknown caller".
func TestHandoffTakeoverWithoutCallerDetailsStillHidesTheSlot(t *testing.T) {
	r := newHoRig(t)
	rec := record(domain.HandoffTargetRole, domain.HandoffOffered, "")
	rec.CallerName, rec.CallerNumber = "", ""
	r.observe(rec)
	reqs, err := r.m.Accept(r.rig.Store, hoID, r.in)
	assertNoErr(t, err, "accept")
	r.reply(r.only(reqs, "claim"), domain.HandoffReply{Status: domain.HandoffOK, Slot: "705"})
	id := r.incoming().Call.Unwrap()
	p, ok := r.m.Snapshot().PartyFor(id)
	assertTrue(t, ok, "the takeover call is the handoff's")
	assertTrue(t, p.URI != "" || p.Name != "" || p.Number != "", "a party, never the slot")
	assertEq(t, p.Name, r.rig.Store.Localizer().T(i18n.UnknownCaller), "Unknown caller")
}
