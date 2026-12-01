package intents_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	. "dringgphone/desktop/internal/core/intents"
)

// Fixes after the independent verification (2026-12-01): timer progress, the parked party ringing back, the takeover budget,
// complete's retry, a failed listing over an active takeover, the announcement of the party, the caller text sanitising.

// D5: with a cancel whose reply never comes, the deadlines only move forward: the timer never wakes on a deadline already
// past, and the handoff ends (retrieve) after a bounded number of wake-ups.
func TestHandoffTimerNeverSpinsWhileARequestIsOutstanding(t *testing.T) {
	for _, byUser := range []bool{true, false} {
		r := newHoRig(t)
		r.offered()
		if byUser {
			r.rig.Clock.AdvanceSecs(10)
			_, err := r.m.Cancel(r.rig.Store)
			assertNoErr(t, err, "cancel")
		}
		wakes := 0
		for range 100 {
			d, ok := r.m.NextDeadline().Get()
			if !ok || r.source().Phase == SourceRetrieving {
				break
			}
			if d.Millis() <= r.rig.Clock.Now().Millis() {
				t.Fatalf("a deadline in the past after %d wake-ups (the timer would spin)", wakes)
			}
			r.rig.Clock.Set(d)
			wakes++
			r.reconcile() // requests sent here are never answered
		}
		if r.source().Phase != SourceRetrieving || wakes > 6 {
			t.Fatalf("user cancel %t: %d wake-ups, phase %d", byUser, wakes, r.source().Phase)
		}
	}
}

// The provider's parking timeout fired: the parked party rings back here as an ordinary call. The model leaves it alone (it can
// be answered), and the retrieve that finds the slot empty says the neutral "taken or ended", not "the other party hung up".
func TestHandoffParkedPartyRingingBack(t *testing.T) {
	r := newHoRig(t)
	r.offered()
	r.rig.Send(domain.CallStateEvent{Call: 40, Account: r.account, State: domain.CallIncoming, Direction: domain.DirectionIncoming, RemoteURI: hoParty})
	r.reconcile()
	assertNoErr(t, r.rig.Store.Answer(40), "the returning call can be answered")
	r.rig.Send(domain.CallStateEvent{Call: 40, Account: r.account, State: domain.CallActive, Direction: domain.DirectionIncoming, RemoteURI: hoParty})
	r.reconcile()
	assertTrue(t, !contains(r.rig.Engine.Calls(), "hangUp:40"), "the model never touches it")
	r.observe(sourceRec(domain.HandoffExpired))
	id := r.source().RetrieveCall.Unwrap()
	r.call(id, domain.CallActive)
	r.rig.Clock.AdvanceSecs(1)
	r.call(id, domain.CallEnded)
	r.reconcile()
	assertEq(t, r.source().Failure, FailureTakenOrEnded, "neutral")
}

// The takeover setup is budgeted from the first claim: claim, retry, setup and the empty-slot window end before the gateway's
// claim deadline; a budget used up by slow claims does not dial (release); the budget is capped.
func TestHandoffTakeoverBudget(t *testing.T) {
	r := newHoRig(t)
	claim := r.accept()
	r.reply(claim, domain.HandoffReply{Status: domain.HandoffOK, Slot: "705"})
	d, _ := r.m.NextDeadline().Get()
	assertEq(t, d.Millis()-r.rig.Clock.Now().Millis(), HandoffTakeoverSetupMax.Milliseconds(), "capped")

	r2 := newHoRig(t)
	claim = r2.accept()
	r2.rig.Clock.AdvanceSecs(9) // a slow claim and its retry
	r2.reply(claim, domain.HandoffReply{Status: domain.HandoffOK, Slot: "705"})
	d, _ = r2.m.NextDeadline().Get()
	end := (HandoffGatewayClaimDeadline - HandoffEmptySlot - HandoffTakeoverMargin).Milliseconds() - 9000
	assertEq(t, d.Millis()-r2.rig.Clock.Now().Millis(), end, "what is left")

	r3 := newHoRig(t)
	claim = r3.accept()
	r3.rig.Clock.AdvanceSecs(10)
	release := r3.only(r3.reply(claim, domain.HandoffReply{Status: domain.HandoffOK, Slot: "705"}), "release")
	assertEq(t, release.Action, domain.HandoffRelease, "no budget left: release")
	assertTrue(t, !strings.Contains(strings.Join(r3.calls(), " "), "makeCall"), "never dialled")
	assertEq(t, HandoffClaimedWait > HandoffGatewayClaimDeadline, true, "the source outlasts the claim deadline")
	assertEq(t, HandoffGiveUp > HandoffClaimedWait, true, "give-up after the offer")
}

func (r *hoRig) connected() (domain.CallID, HandoffRequest) {
	r.t.Helper()
	claim := r.accept()
	r.reply(claim, domain.HandoffReply{Status: domain.HandoffOK, Slot: "705"})
	id := r.incoming().Call.Unwrap()
	r.call(id, domain.CallActive)
	r.rig.Clock.AdvanceSecs(2)
	return id, r.only(r.reconcile(), "complete")
}

func TestHandoffCompleteRetriedOnceOnTransportError(t *testing.T) {
	r := newHoRig(t)
	_, complete := r.connected()
	retry := r.only(r.reply(complete, domain.HandoffReply{Status: domain.HandoffUnreachable}), "retry")
	assertEq(t, retry.Action, domain.HandoffComplete, "complete again")
	assertEq(t, len(r.reply(retry, domain.HandoffReply{Status: domain.HandoffUnreachable})), 0, "once only")
	assertEq(t, r.incoming().Phase, TargetConnected, "the call stays")
}

// (c): a failed listing applied before the reconcile job never hangs up a takeover call that is already ACTIVE.
func TestHandoffFailedListingKeepsAnActiveTakeover(t *testing.T) {
	r := newHoRig(t)
	claim := r.accept()
	r.reply(claim, domain.HandoffReply{Status: domain.HandoffOK, Slot: "705"})
	id := r.incoming().Call.Unwrap()
	r.call(id, domain.CallActive) // no reconcile yet
	r.observe(target(domain.HandoffFailed, hoSelf))
	assertTrue(t, !contains(r.rig.Engine.Calls(), fmt.Sprintf("hangUp:%d", id)), "not hung up")
	assertEq(t, r.incoming().Phase, TargetConnected, "kept")
}

// (d): the party of the retrieve and takeover calls is announced before the engine places them.
func TestHandoffAnnouncesThePartyBeforePlacing(t *testing.T) {
	r := newHoRig(t)
	var announced []HandoffSnapshot
	r.m.OnAnnounce = func(s HandoffSnapshot) {
		assertTrue(t, !strings.Contains(strings.Join(r.calls(), " "), "makeCall"), "announced before the engine call")
		announced = append(announced, s)
	}
	r.offered()
	r.observe(sourceRec(domain.HandoffDeclined))
	assertEq(t, len(announced), 1, "announced")
	e := announced[0].Expected
	assertTrue(t, len(e) == 1 && e[0].Dial == "705" && e[0].URI == hoParty, "the slot and the original party")
	assertEq(t, len(r.m.Snapshot().Expected), 0, "the announcement ends with the placing")
	r2 := newHoRig(t)
	announced = nil
	r2.m.OnAnnounce = func(s HandoffSnapshot) { announced = append(announced, s) }
	claim := r2.accept()
	r2.reply(claim, domain.HandoffReply{Status: domain.HandoffOK, Slot: "705"})
	e = announced[0].Expected
	assertTrue(t, len(e) == 1 && e[0].Dial == "705" && e[0].Name == "Alice Martin" && e[0].Number == "0612345678", "the target's caller")
	assertTrue(t, !strings.Contains(fmt.Sprintf("%v %+v %#v", e, e, e), "Alice"), "redacted")
}

// The caller texts are made acceptable to the gateway before the offer: control, format and separator characters removed,
// cut to the limits on character boundaries; never a failure.
func TestHandoffCallerTextIsSanitisedBeforeTheOffer(t *testing.T) {
	got := SanitizeHandoffText("Al\u0085i\u200Dce\nMartin\u2028", 128)
	assertEq(t, got, "AliceMartin", "Cc, Cf, Zl removed")
	long := strings.Repeat("é", 200)
	assertEq(t, utf8.RuneCountInString(SanitizeHandoffText(long, 128)), 128, "cut on characters")
	assertEq(t, SanitizeHandoffText("\u200D\n", 128), "", "empty is fine")

	r := newHoRig(t)
	r.call(1, domain.CallActive)
	r.rig.Send(domain.CallStateEvent{Call: 1, Account: r.account, State: domain.CallActive, Direction: domain.DirectionOutgoing,
		RemoteURI: `"` + strings.Repeat("Z", 150) + "\u200D" + `" <sip:0612345678@pbx>`})
	assertNoErr(t, r.m.Begin(r.rig.Store, 1, []string{hoPeer}, r.in), "begin")
	r.transfer(1, domain.TransferSucceeded)
	offer := r.only(r.reconcile(), "offer")
	assertTrue(t, utf8.RuneCountInString(offer.OfferName) <= 128 && !strings.Contains(offer.OfferName, "\u200D"), "within the gateway's rule")
	assertEq(t, offer.OfferNumber, "0612345678", "number")
}

// A call this device took over (its remote URI is the slot) moved on again: the offer carries the original caller, never the
// slot; the screens' displayed party wins when they pass it.
func TestHandoffMovingATakenOverCallOffersTheRealCaller(t *testing.T) {
	r := newHoRig(t)
	id, complete := r.connected()
	r.reply(complete, domain.HandoffReply{Status: domain.HandoffOK, State: domain.Some(domain.HandoffCompleted)})
	r.rig.Send(domain.CallStateEvent{Call: id, Account: r.account, State: domain.CallActive, Direction: domain.DirectionOutgoing, RemoteURI: "sip:705@pbx"})
	assertNoErr(t, r.m.Begin(r.rig.Store, id, []string{hoPeer}, r.in), "move again")
	r.transfer(id, domain.TransferSucceeded)
	offer := r.only(r.reconcile(), "offer")
	assertEq(t, offer.OfferName, "Alice Martin", "the original caller's name")
	assertEq(t, offer.OfferNumber, "0612345678", "the original caller's number")
	assertTrue(t, offer.OfferNumber != "705" && !strings.Contains(offer.OfferName, "705"), "never the slot")

	// the screens' override (a pickup call: the model has no record of it)
	r2 := newHoRig(t)
	r2.rig.Send(domain.CallStateEvent{Call: 7, Account: r2.account, State: domain.CallActive, Direction: domain.DirectionOutgoing, RemoteURI: "sip:*8201@pbx"})
	in := r2.in
	in.Party = `"Bob Durand" <sip:+33456789012@pbx>`
	assertNoErr(t, r2.m.Begin(r2.rig.Store, 7, []string{hoPeer}, in), "begin")
	r2.transfer(7, domain.TransferSucceeded)
	offer = r2.only(r2.reconcile(), "offer")
	assertEq(t, offer.OfferName, "Bob Durand", "name from the override")
	assertEq(t, offer.OfferNumber, "+33456789012", "number from the override")
}

// Final verification: the local expiry of an incoming offer, the give-up counted from the sending of the offer, a late
// listing after the lost-reply wait, a retrieve call whose original party is empty.

func TestHandoffIncomingOfferExpiresLocallyWithoutListings(t *testing.T) {
	r := newHoRig(t)
	rec := target(domain.HandoffOffered, "")
	rec.ExpiresIn = 20
	r.observe(rec)
	want := r.rig.Clock.Now().Millis() + 20000 + HandoffExpiryMargin.Milliseconds()
	assertEq(t, r.m.NextDeadline(), domain.Some(domain.Timestamp(want)), "expires_in + margin")
	r.rig.Clock.AdvanceSecs(10)
	rec.ExpiresIn = 10 // a newer listing: the same end
	r.observe(rec)
	r.rig.Clock.AdvanceSecs(11)
	r.reconcile()
	assertEq(t, r.incoming().Phase, TargetIncoming, "not before the margin")
	r.rig.Clock.AdvanceSecs(1)
	r.reconcile()
	assertEq(t, r.incoming().Lost, LostExpired, "no longer available, the ringing stops")
	d, _ := r.m.NextDeadline().Get()
	assertTrue(t, d.Millis() > r.rig.Clock.Now().Millis(), "the next deadline is the linger, in the future")
}

func TestHandoffGiveUpCountsFromTheOfferRequest(t *testing.T) {
	r := newHoRig(t)
	offer := r.beginParked()
	sent := r.rig.Clock.Now().Millis()
	r.rig.Clock.AdvanceSecs(3) // a slow reply
	r.reply(offer, domain.HandoffReply{Status: domain.HandoffOK, HandoffID: hoID})
	assertEq(t, r.m.NextDeadline(), domain.Some(domain.Timestamp(sent+HandoffGiveUp.Milliseconds())), "from the request, not the reply")
}

// Rule 7: after a lost offer reply with no listing, the slot is not dialled before the offer has surely expired at the gateway
// (20 s + 12 s + 2 s after the offer was SENT: a claim made just before the expiry is over too); the listing is asked for again meanwhile; a listing arriving after the retrieve still
// withdraws the offer it shows.
func TestHandoffLateListingAfterTheLostReplyWaitIsCancelled(t *testing.T) {
	r := newHoRig(t)
	offer := r.beginParked()
	sent := r.rig.Clock.Now().Millis()
	r.reply(offer, domain.HandoffReply{Status: domain.HandoffUnreachable})
	for at := int64(0); r.rig.Clock.Now().Millis() < sent+HandoffBlindRetrieveAfter.Milliseconds(); at++ {
		d, _ := r.m.NextDeadline().Get()
		assertTrue(t, d.Millis() > r.rig.Clock.Now().Millis(), "never a deadline in the past")
		r.rig.Clock.Set(d)
		reqs := r.reconcile()
		if r.rig.Clock.Now().Millis() < sent+HandoffBlindRetrieveAfter.Milliseconds() {
			assertEq(t, r.source().Phase, SourceOffering, "still parked, not dialled")
			assertTrue(t, len(reqs) == 1 && reqs[0].Refresh, "the listing is asked for again")
		}
		assertTrue(t, at < 10, "bounded")
	}
	assertEq(t, r.source().Phase, SourceRetrieving, "retrieved once the offer has surely expired")
	reqs := r.observe(sourceRec(domain.HandoffOffered)) // the late listing shows the committed offer
	assertTrue(t, len(reqs) == 1 && reqs[0].Action == domain.HandoffCancel && reqs[0].HandoffID == hoID, "the late offer is withdrawn")
	assertEq(t, r.source().Phase, SourceRetrieving, "the retrieve goes on")
	assertEq(t, len(r.observe(sourceRec(domain.HandoffOffered))), 0, "once")
}

func TestHandoffRetrieveOfAnEmptyPartyIsAnnouncedAsUnknown(t *testing.T) {
	r := newHoRig(t)
	r.rig.Send(domain.CallStateEvent{Call: 1, Account: r.account, State: domain.CallActive, Direction: domain.DirectionIncoming})
	var announced []HandoffSnapshot
	r.m.OnAnnounce = func(s HandoffSnapshot) { announced = append(announced, s) }
	in := r.in
	assertNoErr(t, r.m.Begin(r.rig.Store, 1, []string{hoPeer}, in), "begin")
	r.transfer(1, domain.TransferSucceeded)
	offer := r.only(r.reconcile(), "offer")
	assertEq(t, offer.OfferName, "", "nothing invented for the gateway")
	r.reply(offer, domain.HandoffReply{Status: domain.HandoffOK, HandoffID: hoID})
	r.observe(sourceRec(domain.HandoffDeclined))
	e := announced[0].Expected[0]
	assertTrue(t, strings.Contains(e.URI, r.rig.Store.Localizer().T(i18n.UnknownCaller)), "announced as the unknown caller")
}

func TestHandoffBlindRetrieveBoundCoversALateClaim(t *testing.T) {
	assertEq(t, HandoffBlindRetrieveAfter, 37*time.Second, "offer 20 s + claim deadline 12 s + request timeout 3 s + margin 2 s")
}

// lostWithDialCheck drives a source whose offer reply was lost (the exchange started at `started`) by its deadlines, answering
// every request with `answer`, and fails if the slot is dialled before the blind bound. It returns the cancels sent.
func lostWithDialCheck(t *testing.T, r *hoRig, started domain.Timestamp, answer func(q HandoffRequest) (domain.HandoffReply, bool)) int {
	t.Helper()
	bound := started.Millis() + HandoffBlindRetrieveAfter.Milliseconds()
	cancels := 0
	feed := func(reqs []HandoffRequest) {
		for len(reqs) > 0 {
			q := reqs[0]
			reqs = reqs[1:]
			if q.Action == domain.HandoffCancel {
				cancels++
			}
			if rep, ok := answer(q); ok {
				reqs = append(reqs, r.reply(q, rep)...)
			}
		}
	}
	for range 200 {
		if r.source().Phase != SourceOffering && r.source().Phase != SourceClaimed {
			break
		}
		if strings.Contains(strings.Join(r.calls(), " "), "makeCall") {
			t.Fatalf("dialled at %d ms, bound %d", r.rig.Clock.Now().Millis(), bound)
		}
		d, ok := r.m.NextDeadline().Get()
		assertTrue(t, ok && d.Millis() > r.rig.Clock.Now().Millis(), "a future deadline")
		r.rig.Clock.Set(d)
		feed(r.reconcile())
	}
	if r.source().Phase == SourceRetrieving {
		assertTrue(t, r.rig.Clock.Now().Millis() >= bound, "not dialled before the blind bound")
	}
	return cancels
}

// The blind bound counts from the START of the offer's exchange (it may have waited in the queue), and is 37 s.
func TestHandoffBlindBoundCountsFromTheExchangeStart(t *testing.T) {
	r := newHoRig(t)
	offer := r.beginParked()
	queued := r.rig.Clock.Now()
	r.rig.Clock.AdvanceSecs(4) // the request waited 4 s before its exchange started
	started := r.rig.Clock.Now()
	r.reply(offer, domain.HandoffReply{Status: domain.HandoffUnreachable, Started: started})
	lostWithDialCheck(t, r, started, func(q HandoffRequest) (domain.HandoffReply, bool) { return domain.HandoffReply{}, false })
	assertEq(t, r.source().Phase, SourceRetrieving, "retrieved at the bound")
	assertTrue(t, r.rig.Clock.Now().Millis() >= queued.Millis()+4000+HandoffBlindRetrieveAfter.Milliseconds(), "from the start, not the queueing")
}

// An unreachable give-up cancel or user cancel never leads to a dial before the blind bound; retries are spaced (2 s, 4 s,
// 8 s ...) and honour Retry-After: about 10 cancels at most.
func TestHandoffUnreachableCancelsNeverDialBeforeTheBound(t *testing.T) {
	for _, user := range []bool{false, true} {
		r := newHoRig(t)
		offer := r.beginParked()
		started := r.rig.Clock.Now()
		r.reply(offer, domain.HandoffReply{Status: domain.HandoffOK, HandoffID: hoID, Started: started})
		if user {
			reqs, err := r.m.Cancel(r.rig.Store)
			assertNoErr(t, err, "cancel")
			r.reply(reqs[0], domain.HandoffReply{Status: domain.HandoffUnreachable})
		}
		cancels := lostWithDialCheck(t, r, started, func(q HandoffRequest) (domain.HandoffReply, bool) {
			return domain.HandoffReply{Status: domain.HandoffUnreachable}, q.Action == domain.HandoffCancel
		})
		assertEq(t, r.source().Phase, SourceRetrieving, "retrieved at the bound")
		assertTrue(t, cancels <= 10, fmt.Sprintf("%d cancels", cancels))
	}
	// 429 with Retry-After 20 s: honoured
	r := newHoRig(t)
	offer := r.beginParked()
	started := r.rig.Clock.Now()
	r.reply(offer, domain.HandoffReply{Status: domain.HandoffUnreachable, Started: started})
	reqs := r.observe(sourceRec(domain.HandoffOffered))
	at := r.rig.Clock.Now().Millis()
	r.reply(reqs[0], domain.HandoffReply{Status: domain.HandoffUnreachable, RetryAfter: 20000})
	d, _ := r.m.NextDeadline().Get()
	assertTrue(t, d.Millis()-at >= 20000, "Retry-After honoured")
}

// A: a 409 on the give-up cancel waits for the listing, but never past the blind bound.
func TestHandoffCancel409WaitIsCappedByTheBound(t *testing.T) {
	r := newHoRig(t)
	offer := r.beginParked()
	started := r.rig.Clock.Now()
	r.reply(offer, domain.HandoffReply{Status: domain.HandoffOK, HandoffID: hoID, Started: started})
	r.rig.Clock.AdvanceSecs(int64(HandoffGiveUp.Seconds()))
	cancel := r.only(r.reconcile(), "give-up cancel")
	r.reply(cancel, domain.HandoffReply{Status: domain.HandoffConflict})
	d, _ := r.m.NextDeadline().Get()
	assertTrue(t, d.Millis() <= started.Millis()+HandoffBlindRetrieveAfter.Milliseconds(), "capped by the blind bound")
	r.rig.Clock.Set(d)
	r.reconcile()
	assertEq(t, r.source().Phase, SourceRetrieving, "retrieved at the bound, not 15 s later")
}

// C: during the lost-reply recovery a listing that shows the handoff completed means another device took it: moved, no dial.
func TestHandoffLostReplyCompletedMeansTaken(t *testing.T) {
	r := newHoRig(t)
	offer := r.beginParked()
	r.reply(offer, domain.HandoffReply{Status: domain.HandoffUnreachable, Started: r.rig.Clock.Now()})
	assertEq(t, len(r.observe(sourceRec(domain.HandoffCompleted))), 0, "nothing to send")
	assertEq(t, r.source().Phase, SourceTaken, "moved")
	assertEq(t, r.source().ClaimedBy.Unwrap().InstallationID, hoPeer, "to the device that took it")
	assertTrue(t, !strings.Contains(strings.Join(r.calls(), " "), "makeCall"), "no dial")
}
