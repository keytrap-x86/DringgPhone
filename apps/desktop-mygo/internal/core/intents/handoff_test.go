package intents_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	. "dringgphone/desktop/internal/core/intents"
)

// Fixtures of the call handoff tests: a saved account linked to a hosted account, park settings "8{slot}" over
// 701-720, this device and one online peer. Gateway requests are recorded and answered by hand (the realtime client's
// HTTP side is tested in package realtime).

const (
	hoHosted = "acc_33333333333333333333333333333333"
	hoSelf   = "ins_11111111111111111111111111111111"
	hoPeer   = "ins_22222222222222222222222222222222"
	hoPeer2  = "ins_44444444444444444444444444444444"
	hoID     = "hof_55555555555555555555555555555555"
	hoParty  = `"Alice Martin" <sip:0612345678@pbx>`
)

type hoRig struct {
	t       *testing.T
	rig     *Rig
	m       *HandoffModel
	in      HandoffInputs
	account domain.AccountID
	reqs    []HandoffRequest
}

func newHoRig(t *testing.T) *hoRig {
	t.Helper()
	r := &hoRig{t: t, rig: newRig(), m: &HandoffModel{Rand: func(n uint64) uint64 { return min(4, n-1) }}}
	assertNoErr(t, r.rig.Store.SaveAccount(storedAcc(1, "alice"), domain.SomeSecret("pw")), "save account")
	for _, p := range r.rig.Store.State().Profiles {
		if p.ID() == uuid(1) {
			r.account = p.EngineID.Unwrap()
		}
	}
	r.in = HandoffInputs{Enrolled: true, InstallationID: hoSelf, Supported: true, PeersFresh: map[string]bool{hoHosted: true},
		Peers: map[string][]HandoffPeer{hoHosted: {
			{Device: domain.HandoffDevice{InstallationID: hoPeer, Name: "Phone", Kind: "mobile"}, Online: true},
			{Device: domain.HandoffDevice{InstallationID: hoPeer2, Name: "Old PC", Kind: "desktop"}, Online: false}}},
		Links: map[domain.UUID]string{uuid(1): hoHosted},
		Park:  map[domain.UUID]domain.ParkSettings{uuid(1): {Template: "8{slot}", Slots: "701-720"}},
	}
	return r
}

func (r *hoRig) call(id domain.CallID, st domain.CallState) {
	r.rig.Send(domain.CallStateEvent{Call: id, Account: r.account, State: st, Direction: domain.DirectionOutgoing, RemoteURI: hoParty})
}

func (r *hoRig) transfer(id domain.CallID, st domain.TransferState) {
	r.rig.Send(domain.CallTransferEvent{Call: id, Account: r.account, State: st, SipStatus: 200})
}

// calls is the engine log after the account set-up.
func (r *hoRig) calls() []string {
	return slices.DeleteFunc(r.rig.Engine.Calls(), func(c string) bool { return strings.HasPrefix(c, "addAccount:") })
}

func (r *hoRig) take(reqs []HandoffRequest) []HandoffRequest {
	r.reqs = append(r.reqs, reqs...)
	return reqs
}

func (r *hoRig) reconcile() []HandoffRequest { return r.take(r.m.Reconcile(r.rig.Store)) }

func (r *hoRig) reply(req HandoffRequest, rep domain.HandoffReply) []HandoffRequest {
	return r.take(r.m.Result(r.rig.Store, HandoffResult{Seq: req.Seq, Reply: rep}))
}

func (r *hoRig) observe(recs ...domain.HandoffRecord) []HandoffRequest {
	return r.take(r.m.Observe(r.rig.Store, recs, hoSelf, func(h string) domain.Option[domain.UUID] {
		if h == hoHosted {
			return domain.Some(uuid(1))
		}
		return domain.None[domain.UUID]()
	}))
}

func (r *hoRig) source() SourceHandoff {
	r.t.Helper()
	s, ok := r.m.Snapshot().Source.Get()
	if !ok {
		r.t.Fatal("no source handoff")
	}
	return s
}

func (r *hoRig) only(reqs []HandoffRequest, what string) HandoffRequest {
	r.t.Helper()
	if len(reqs) != 1 {
		r.t.Fatalf("%s: want one request, got %d", what, len(reqs))
	}
	return reqs[0]
}

func record(role domain.HandoffRole, st domain.HandoffState, claimer string) domain.HandoffRecord {
	rec := domain.HandoffRecord{ID: hoID, AccountID: hoHosted, Role: role, State: st, CallerName: "Alice Martin", CallerNumber: "0612345678",
		From: domain.HandoffDevice{InstallationID: hoPeer, Name: "Phone", Kind: "mobile"}, ExpiresIn: 30}
	if claimer != "" {
		rec.ClaimedBy = domain.Some(domain.HandoffDevice{InstallationID: claimer, Name: "x", Kind: "mobile"})
	}
	return rec
}

func sourceRec(st domain.HandoffState) domain.HandoffRecord {
	return record(domain.HandoffSourceRole, st, map[bool]string{true: hoPeer}[st == domain.HandoffClaimed || st == domain.HandoffCompleted])
}

// begin starts a handoff of call 1 to the peer and parks it (transfer SUCCEEDED, the core ends the call); it returns
// the offer request.
func (r *hoRig) beginParked() HandoffRequest {
	r.t.Helper()
	r.call(1, domain.CallActive)
	assertNoErr(r.t, r.m.Begin(r.rig.Store, 1, []string{hoPeer}, r.in), "begin")
	assertEq(r.t, r.source().Phase, SourceParking, "parking")
	assertEq(r.t, len(r.reconcile()), 0, "nothing before the transfer outcome")
	r.transfer(1, domain.TransferAccepted)
	assertEq(r.t, len(r.reconcile()), 0, "nothing on ACCEPTED")
	r.transfer(1, domain.TransferSucceeded)
	r.call(1, domain.CallEnded)
	offer := r.only(r.reconcile(), "offer")
	assertTrue(r.t, offer.IsOffer(), "an offer")
	return offer
}

// offered answers the offer with a handoff id.
func (r *hoRig) offered() {
	r.t.Helper()
	offer := r.beginParked()
	r.reply(offer, domain.HandoffReply{Status: domain.HandoffOK, HandoffID: hoID})
	assertEq(r.t, r.source().Phase, SourceOffering, "offering")
	assertTrue(r.t, r.source().CanCancel, "cancellable while offered")
}

// retrieved checks the retrieve call to the slot and completes it (answered and still up 2 s later).
func (r *hoRig) retrieved(why HandoffRetrieveReason) {
	r.t.Helper()
	s := r.source()
	assertEq(r.t, s.Phase, SourceRetrieving, "retrieving")
	assertEq(r.t, s.Retrieve, why, "retrieve reason")
	assertTrue(r.t, contains(r.rig.Engine.Calls(), fmt.Sprintf("makeCall:%d:705", r.account)), "the slot is called on the same account")
	id := s.RetrieveCall.Unwrap()
	r.call(id, domain.CallActive)
	r.reconcile()
	assertEq(r.t, r.source().Phase, SourceRetrieving, "not yet: an empty slot is also answered")
	assertEq(r.t, r.m.NextDeadline(), domain.Some(domain.Timestamp(r.rig.Clock.Now().Millis()+HandoffEmptySlot.Milliseconds())), "deadline at the 2 s mark")
	r.rig.Clock.AdvanceSecs(2)
	r.reconcile()
	assertEq(r.t, r.source().Phase, SourceRetrieved, "retrieved")
	assertEq(r.t, r.source().Party, hoParty, "the original party is kept for the retrieve call")
	party, ok := r.m.Snapshot().PartyFor(id)
	assertTrue(r.t, ok && party.URI == hoParty, "the retrieve call shows the original party")
}

func TestHandoffSourceHappyPathToTaken(t *testing.T) {
	r := newHoRig(t)
	offer := r.beginParked()
	assertTrue(t, contains(r.rig.Engine.Calls(), "transfer:1:8705"), "parked with the blind transfer to the template")
	assertEq(t, offer.AccountID, hoHosted, "hosted account")
	assertStrings(t, offer.Targets, []string{hoPeer}, "targets")
	assertEq(t, offer.Slot, "705", "the retrieve dial string is the slot")
	assertEq(t, offer.OfferName, "Alice Martin", "caller name")
	assertEq(t, offer.OfferNumber, "0612345678", "caller number")
	r.reply(offer, domain.HandoffReply{Status: domain.HandoffOK, HandoffID: hoID})
	assertEq(t, r.source().HandoffID, hoID, "handoff id")
	r.observe(sourceRec(domain.HandoffOffered))
	assertEq(t, r.source().Phase, SourceOffering, "still offered")
	r.observe(sourceRec(domain.HandoffClaimed))
	assertEq(t, r.source().Phase, SourceClaimed, "claimed")
	assertEq(t, r.source().ClaimedBy.Unwrap().InstallationID, hoPeer, "claimed by the peer")
	r.observe(sourceRec(domain.HandoffCompleted))
	assertEq(t, r.source().Phase, SourceTaken, "taken")
	assertTrue(t, !strings.Contains(strings.Join(r.rig.Engine.Calls(), " "), "makeCall"), "no retrieve")
	r.rig.Clock.AdvanceSecs(5)
	r.reconcile()
	assertTrue(t, r.m.Snapshot().Source.IsNone(), "the outcome lingers 5 s, then goes")
}

func TestHandoffTransferFailedLeavesTheCall(t *testing.T) {
	r := newHoRig(t)
	r.call(1, domain.CallActive)
	assertNoErr(t, r.m.Begin(r.rig.Store, 1, []string{hoPeer}, r.in), "begin")
	r.rig.Send(domain.CallTransferEvent{Call: 1, Account: r.account, State: domain.TransferFailed, SipStatus: 404, Reason: "Not Found"})
	assertEq(t, len(r.reconcile()), 0, "no offer")
	assertEq(t, r.source().Phase, SourceFailed, "failed")
	assertEq(t, r.source().Failure, FailureTransfer, "transfer failure")
	assertStrings(t, r.calls(), []string{"transfer:1:8705"}, "the call is left as it is")
	assertEq(t, r.rig.Store.State().Calls[1].State, domain.CallActive, "still active")
	// The engine refusing the transfer outright is returned and starts nothing.
	r2 := newHoRig(t)
	r2.call(1, domain.CallActive)
	r2.rig.Engine.FailNext("transfer", domain.NewEngineError(domain.ErrInvalidState, "no"), 1)
	assertErr(t, r2.m.Begin(r2.rig.Store, 1, []string{hoPeer}, r2.in), "refused transfer")
	assertTrue(t, r2.m.Snapshot().Source.IsNone(), "no session")
}

func TestHandoffOfferFailureAfterParkRetrieves(t *testing.T) {
	for _, status := range []domain.HandoffStatus{domain.HandoffUnreachable, domain.HandoffConflict, domain.HandoffRejected} {
		r := newHoRig(t)
		offer := r.beginParked()
		reqs := r.reply(offer, domain.HandoffReply{Status: status})
		if status == domain.HandoffUnreachable {
			// not a definite refusal: the listing is asked for first; it shows no offer of this device, so retrieve
			assertTrue(t, len(reqs) == 1 && reqs[0].Refresh, "listing asked for")
			assertEq(t, r.source().Phase, SourceOffering, "not retrieved before the listing")
			r.observe()
		}
		r.retrieved(RetrieveOfferFailed)
	}
}

func TestHandoffNobodyTakesItRetrieves(t *testing.T) {
	cases := []struct {
		state domain.HandoffState
		why   HandoffRetrieveReason
	}{
		{domain.HandoffDeclined, RetrieveDeclined},
		{domain.HandoffExpired, RetrieveExpired},
		{domain.HandoffFailed, RetrieveTargetFailed},
		{domain.HandoffCancelled, RetrieveCancelled},
	}
	for _, c := range cases {
		t.Run(c.state.String(), func(t *testing.T) {
			r := newHoRig(t)
			r.offered()
			if c.state == domain.HandoffFailed {
				r.observe(sourceRec(domain.HandoffClaimed))
			}
			r.observe(sourceRec(c.state))
			r.retrieved(c.why)
		})
	}
	t.Run("user cancel", func(t *testing.T) {
		r := newHoRig(t)
		r.offered()
		reqs, err := r.m.Cancel(r.rig.Store)
		assertNoErr(t, err, "cancel")
		cancel := r.only(reqs, "cancel")
		assertEq(t, cancel.Action, domain.HandoffCancel, "cancel posted")
		assertEq(t, cancel.HandoffID, hoID, "cancel id")
		_, err = r.m.Cancel(r.rig.Store)
		assertTrue(t, errors.Is(err, RefuseNotCancellable), "no second cancel in flight")
		r.reply(cancel, domain.HandoffReply{Status: domain.HandoffOK, State: domain.Some(domain.HandoffCancelled)})
		r.retrieved(RetrieveCancelled)
	})
}

func TestHandoffCancelRefusedOnceClaimed(t *testing.T) {
	r := newHoRig(t)
	r.offered()
	r.observe(sourceRec(domain.HandoffClaimed))
	_, err := r.m.Cancel(r.rig.Store)
	assertTrue(t, errors.Is(err, RefuseNotCancellable), "refused once claimed")
	// The race: cancel posted while offered, the gateway answers 409 (claimed meanwhile): no retrieve.
	r2 := newHoRig(t)
	r2.offered()
	reqs, err := r2.m.Cancel(r2.rig.Store)
	assertNoErr(t, err, "cancel")
	r2.reply(reqs[0], domain.HandoffReply{Status: domain.HandoffConflict})
	assertEq(t, r2.source().Phase, SourceOffering, "still following the gateway")
	assertTrue(t, !contains(r2.rig.Engine.Calls(), fmt.Sprintf("makeCall:%d:705", r2.account)), "no retrieve")
	r2.observe(sourceRec(domain.HandoffClaimed))
	r2.observe(sourceRec(domain.HandoffCompleted))
	assertEq(t, r2.source().Phase, SourceTaken, "taken")
}

func TestHandoffRetrieveAnsweredThenEndedIsRemoteHangUp(t *testing.T) {
	r := newHoRig(t)
	r.offered()
	r.observe(sourceRec(domain.HandoffExpired))
	id := r.source().RetrieveCall.Unwrap()
	r.call(id, domain.CallActive)
	r.rig.Clock.AdvanceSecs(1)
	r.call(id, domain.CallEnded)
	r.reconcile()
	assertEq(t, r.source().Phase, SourceFailed, "failed")
	assertEq(t, r.source().Failure, FailureRemoteHungUp, "the other party hung up while parked")
	// A retrieve call that is never answered is hung up after the setup time.
	r2 := newHoRig(t)
	r2.offered()
	r2.observe(sourceRec(domain.HandoffDeclined))
	id = r2.source().RetrieveCall.Unwrap()
	r2.call(id, domain.CallRinging)
	r2.rig.Clock.AdvanceSecs(15)
	r2.reconcile()
	assertEq(t, r2.source().Failure, FailureRetrieve, "retrieve failed")
	assertTrue(t, contains(r2.rig.Engine.Calls(), fmt.Sprintf("hangUp:%d", id)), "unanswered retrieve hung up")
}

func TestHandoffEmptySlotAfterAClaimIsNeutral(t *testing.T) {
	// A target claimed, its "complete" came too late (the gateway failed the claim), it may still have the call: the
	// source's retrieve that finds the slot empty does not claim "the other party hung up".
	r := newHoRig(t)
	r.offered()
	r.observe(sourceRec(domain.HandoffClaimed))
	r.observe(sourceRec(domain.HandoffFailed))
	id := r.source().RetrieveCall.Unwrap()
	r.call(id, domain.CallActive)
	r.rig.Clock.AdvanceSecs(1)
	r.call(id, domain.CallEnded)
	r.reconcile()
	assertEq(t, r.source().Failure, FailureTakenOrEnded, "neutral outcome")
	assertEq(t, HandoffClaimedWait > HandoffGatewayClaimDeadline, true, "the source outlasts the gateway's claim deadline")
}

func TestHandoffNoFreeLineFailsBeforeParking(t *testing.T) {
	r := newHoRig(t)
	for id := domain.CallID(1); id <= 4; id++ {
		r.call(id, domain.CallActive)
	}
	err := r.m.Begin(r.rig.Store, 1, []string{hoPeer}, r.in)
	assertTrue(t, errors.Is(err, RefuseNoLine), "no line")
	assertEq(t, len(r.calls()), 0, "nothing sent")
}

func TestHandoffGivesUpAfterTheGiveUpTime(t *testing.T) {
	r := newHoRig(t)
	r.offered()
	assertEq(t, r.m.NextDeadline(), domain.Some(domain.Timestamp(r.rig.Clock.Now().Millis()+HandoffGiveUp.Milliseconds())), "give-up deadline")
	r.rig.Clock.AdvanceSecs(int64(HandoffGiveUp.Seconds()) - 1)
	assertEq(t, len(r.reconcile()), 0, "not yet")
	r.rig.Clock.AdvanceSecs(1)
	cancel := r.only(r.reconcile(), "withdraw before retrieving")
	assertEq(t, cancel.Action, domain.HandoffCancel, "best-effort cancel")
	// an unconfirmed cancel is sent again until the blind bound (a claim may still be live); then the call comes back
	for range 60 {
		r.reply(cancel, domain.HandoffReply{Status: domain.HandoffUnreachable})
		if r.source().Phase != SourceOffering {
			break
		}
		assertTrue(t, !strings.Contains(strings.Join(r.calls(), " "), "makeCall"), "not dialled before the bound")
		d, _ := r.m.NextDeadline().Get()
		r.rig.Clock.Set(d)
		for _, q := range r.reconcile() {
			cancel = q
		}
	}
	r.retrieved(RetrieveNoAnswer)
	// Claimed but never completed: bounded too.
	r2 := newHoRig(t)
	r2.offered()
	r2.observe(sourceRec(domain.HandoffClaimed))
	r2.rig.Clock.AdvanceSecs(int64(HandoffClaimedWait.Seconds()))
	assertEq(t, len(r2.reconcile()), 0, "no cancel once claimed")
	r2.retrieved(RetrieveNoAnswer)
}

func TestHandoffAvailabilityAndRefusals(t *testing.T) {
	r := newHoRig(t)
	r.call(1, domain.CallActive)
	rules := r.rig.Store.Rules()
	av := HandoffAvailabilityFor(r.rig.Store.State(), rules, 1, r.in)
	assertTrue(t, av.Available, "available")
	assertEq(t, len(av.Candidates), 2, "the account's other devices")
	assertEq(t, av.Profile, domain.Some(uuid(1)), "profile")
	check := func(what string, want HandoffRefusal, change func(in *HandoffInputs)) {
		t.Helper()
		in := r.in
		in.Park = map[domain.UUID]domain.ParkSettings{uuid(1): r.in.Park[uuid(1)]}
		in.Peers = map[string][]HandoffPeer{hoHosted: slices.Clone(r.in.Peers[hoHosted])}
		change(&in)
		got := HandoffAvailabilityFor(r.rig.Store.State(), rules, 1, in)
		assertTrue(t, !got.Available, what)
		assertEq(t, got.Reason, want, what)
	}
	check("no settings", RefuseNotConfigured, func(in *HandoffInputs) { in.Park[uuid(1)] = domain.ParkSettings{} })
	check("template without slot", RefuseNotConfigured, func(in *HandoffInputs) { in.Park[uuid(1)] = domain.ParkSettings{Template: "8", Slots: "701-720"} })
	check("bad range", RefuseNotConfigured, func(in *HandoffInputs) { in.Park[uuid(1)] = domain.ParkSettings{Template: "8{slot}", Slots: "720-701"} })
	check("not enrolled", RefuseNotEnrolled, func(in *HandoffInputs) { in.Enrolled = false })
	check("no link", RefuseNoAccount, func(in *HandoffInputs) { in.Links = nil })
	check("gateway without handoff", RefuseUnsupported, func(in *HandoffInputs) { in.Supported = false })
	// the devices do not decide the availability (the panel fetches them); BeginHandoff needs them, fresh
	in := r.in
	in.Peers = map[string][]HandoffPeer{}
	assertTrue(t, HandoffAvailabilityFor(r.rig.Store.State(), rules, 1, in).Available, "available before the devices are fetched")
	assertTrue(t, errors.Is(r.m.Begin(r.rig.Store, 1, []string{hoPeer}, in), RefusePeersStale), "devices not fetched")
	in = r.in
	in.PeersFresh = map[string]bool{}
	assertTrue(t, errors.Is(r.m.Begin(r.rig.Store, 1, []string{hoPeer}, in), RefusePeersStale), "devices too old")
	assertEq(t, len(r.calls()), 0, "nothing sent")
	assertTrue(t, errors.Is(r.m.Begin(r.rig.Store, 1, []string{hoPeer2}, r.in), RefuseInvalidTargets), "offline target refused")
	assertTrue(t, errors.Is(r.m.Begin(r.rig.Store, 1, []string{hoSelf}, r.in), RefuseInvalidTargets), "self refused")
	assertTrue(t, errors.Is(r.m.Begin(r.rig.Store, 1, nil, r.in), RefuseInvalidTargets), "no target refused")
	// Locally held is still active and allowed; ringing or a transfer in flight is not.
	r.rig.Send(domain.CallMediaEvent{Call: 1, State: domain.MediaLocalHold})
	assertTrue(t, HandoffAvailabilityFor(r.rig.Store.State(), rules, 1, r.in).Available, "held call")
	r.transfer(1, domain.TransferRequested)
	assertEq(t, HandoffAvailabilityFor(r.rig.Store.State(), rules, 1, r.in).Reason, RefuseTransferInProgress, "transfer in flight")
	r.call(2, domain.CallRinging)
	assertEq(t, HandoffAvailabilityFor(r.rig.Store.State(), rules, 2, r.in).Reason, RefuseCallNotActive, "not active")
}

func TestHandoffEarlierFailedTransferIsNotThisParksOutcome(t *testing.T) {
	r := newHoRig(t)
	r.call(1, domain.CallActive)
	assertNoErr(t, r.rig.Store.Transfer(1, "600"), "an earlier blind transfer")
	r.transfer(1, domain.TransferRequested)
	r.transfer(1, domain.TransferFailed)
	assertNoErr(t, r.m.Begin(r.rig.Store, 1, []string{hoPeer}, r.in), "begin")
	assertEq(t, len(r.reconcile()), 0, "nothing yet")
	assertEq(t, r.source().Phase, SourceParking, "still parking: the old FAILED is not this park's outcome")
	r.transfer(1, domain.TransferRequested)
	r.transfer(1, domain.TransferSucceeded)
	assertTrue(t, r.only(r.reconcile(), "offer").IsOffer(), "offered")
}

func TestHandoffCandidatesArePerAccount(t *testing.T) {
	r := newHoRig(t)
	assertNoErr(t, r.rig.Store.SaveAccount(storedAcc(2, "bob"), domain.SomeSecret("pw")), "second account")
	var bob domain.AccountID
	for _, p := range r.rig.Store.State().Profiles {
		if p.ID() == uuid(2) {
			bob = p.EngineID.Unwrap()
		}
	}
	const hosted2, peer3 = "acc_77777777777777777777777777777777", "ins_88888888888888888888888888888888"
	r.in.Links[uuid(2)] = hosted2
	r.in.Park[uuid(2)] = domain.ParkSettings{Template: "9{slot}", Slots: "1-9"}
	r.in.Peers[hosted2] = []HandoffPeer{{Device: domain.HandoffDevice{InstallationID: peer3, Name: "Tablet", Kind: "mobile"}, Online: true}}
	r.call(1, domain.CallActive)
	r.rig.Send(domain.CallStateEvent{Call: 2, Account: bob, State: domain.CallActive, Direction: domain.DirectionOutgoing, RemoteURI: hoParty})
	a1 := HandoffAvailabilityFor(r.rig.Store.State(), r.rig.Store.Rules(), 1, r.in)
	a2 := HandoffAvailabilityFor(r.rig.Store.State(), r.rig.Store.Rules(), 2, r.in)
	assertEq(t, a1.Candidates[0].Device.InstallationID, hoPeer, "alice's devices")
	assertEq(t, len(a2.Candidates), 1, "bob's devices only")
	assertEq(t, a2.Candidates[0].Device.InstallationID, peer3, "bob's device")
	// A device of another account is refused before any engine call.
	err := r.m.Begin(r.rig.Store, 1, []string{peer3}, r.in)
	assertTrue(t, errors.Is(err, RefuseInvalidTargets), "a device of another account")
	assertTrue(t, errors.Is(r.m.Begin(r.rig.Store, 1, []string{"ins_99999999999999999999999999999999"}, r.in), RefuseInvalidTargets), "unknown device")
	assertEq(t, len(r.calls()), 0, "nothing sent")
}

func TestHandoffSlotAvoidsRecentlyUsed(t *testing.T) {
	r := newHoRig(t)
	r.m.Rand = func(uint64) uint64 { return 0 }
	r.call(1, domain.CallActive)
	assertNoErr(t, r.m.Begin(r.rig.Store, 1, []string{hoPeer}, r.in), "begin 1")
	r.transfer(1, domain.TransferFailed)
	r.reconcile()
	assertNoErr(t, r.m.Begin(r.rig.Store, 1, []string{hoPeer}, r.in), "begin 2")
	r.transfer(1, domain.TransferRequested)
	r.transfer(1, domain.TransferFailed)
	r.reconcile()
	r.rig.Clock.AdvanceSecs(60)
	r.reconcile()
	assertNoErr(t, r.m.Begin(r.rig.Store, 1, []string{hoPeer}, r.in), "begin 3")
	assertStrings(t, r.calls(), []string{"transfer:1:8701", "transfer:1:8702", "transfer:1:8701"}, "a slot is avoided for a minute")
	assertTrue(t, errors.Is(r.m.Begin(r.rig.Store, 1, []string{hoPeer}, r.in), RefuseBusy), "one handoff at a time")
}

// ---- target ----

func target(st domain.HandoffState, claimer string) domain.HandoffRecord {
	return record(domain.HandoffTargetRole, st, claimer)
}

func (r *hoRig) incoming() IncomingHandoff {
	r.t.Helper()
	in := r.m.Snapshot().Incoming
	if len(in) != 1 {
		r.t.Fatalf("want one incoming handoff, got %d", len(in))
	}
	return in[0]
}

func TestHandoffIncomingAppearsAndGoesWithTheRightOutcome(t *testing.T) {
	cases := []struct {
		state   domain.HandoffState
		claimer string
		want    HandoffLostReason
	}{
		{domain.HandoffClaimed, hoPeer2, LostTakenElsewhere},
		{domain.HandoffCancelled, "", LostCancelled},
		{domain.HandoffExpired, "", LostExpired},
		{domain.HandoffDeclined, "", LostDeclined},
	}
	for _, c := range cases {
		t.Run(c.state.String(), func(t *testing.T) {
			r := newHoRig(t)
			r.observe(target(domain.HandoffOffered, ""))
			in := r.incoming()
			assertEq(t, in.Phase, TargetIncoming, "incoming")
			assertEq(t, in.ID, hoID, "id")
			assertEq(t, in.From.Name, "Phone", "from")
			assertEq(t, in.CallerName, "Alice Martin", "caller name")
			assertEq(t, in.CallerNumber, "0612345678", "caller number")
			assertEq(t, in.Profile, domain.Some(uuid(1)), "local account")
			r.observe(target(c.state, c.claimer))
			assertEq(t, r.incoming().Phase, TargetLost, "lost")
			assertEq(t, r.incoming().Lost, c.want, "reason")
			r.rig.Clock.AdvanceSecs(5)
			r.reconcile()
			assertEq(t, len(r.m.Snapshot().Incoming), 0, "gone after the linger")
			r.observe(target(c.state, c.claimer))
			assertEq(t, len(r.m.Snapshot().Incoming), 0, "a finished handoff still listed is not shown again")
		})
	}
	t.Run("left the listing", func(t *testing.T) {
		r := newHoRig(t)
		r.observe(target(domain.HandoffOffered, ""))
		r.observe()
		assertEq(t, r.incoming().Lost, LostExpired, "gone from the listing")
	})
}

func (r *hoRig) accept() HandoffRequest {
	r.t.Helper()
	r.observe(target(domain.HandoffOffered, ""))
	reqs, err := r.m.Accept(r.rig.Store, hoID, r.in)
	assertNoErr(r.t, err, "accept")
	claim := r.only(reqs, "claim")
	assertEq(r.t, claim.Action, domain.HandoffClaim, "claim")
	assertEq(r.t, r.incoming().Phase, TargetClaiming, "claiming")
	return claim
}

func TestHandoffAcceptWinnerConnects(t *testing.T) {
	r := newHoRig(t)
	claim := r.accept()
	assertEq(t, len(r.reply(claim, domain.HandoffReply{Status: domain.HandoffOK, Slot: "705"})), 0, "nothing posted yet")
	assertTrue(t, contains(r.rig.Engine.Calls(), fmt.Sprintf("makeCall:%d:705", r.account)), "the slot is called on the handoff's account")
	in := r.incoming()
	assertEq(t, in.Phase, TargetConnecting, "connecting")
	id := in.Call.Unwrap()
	r.call(id, domain.CallRinging)
	assertEq(t, len(r.reconcile()), 0, "nothing before ACTIVE")
	r.call(id, domain.CallActive)
	assertEq(t, len(r.reconcile()), 0, "not before the empty-slot window")
	r.rig.Clock.AdvanceSecs(2)
	complete := r.only(r.reconcile(), "complete")
	assertEq(t, complete.Action, domain.HandoffComplete, "complete posted once ACTIVE for 2 s")
	assertEq(t, r.incoming().Phase, TargetConnected, "connected")
	r.observe(target(domain.HandoffCompleted, hoSelf))
	assertEq(t, r.incoming().Phase, TargetConnected, "stays connected")
}

func TestHandoffLateCompleteKeepsTheConnectedCall(t *testing.T) {
	r := newHoRig(t)
	claim := r.accept()
	r.reply(claim, domain.HandoffReply{Status: domain.HandoffOK, Slot: "705"})
	id := r.incoming().Call.Unwrap()
	r.call(id, domain.CallActive)
	r.rig.Clock.AdvanceSecs(2)
	complete := r.only(r.reconcile(), "complete")
	assertEq(t, len(r.reply(complete, domain.HandoffReply{Status: domain.HandoffConflict})), 0, "nothing more")
	r.observe(target(domain.HandoffFailed, hoSelf))
	assertEq(t, r.incoming().Phase, TargetConnected, "the call is real: still connected")
	assertTrue(t, !contains(r.rig.Engine.Calls(), fmt.Sprintf("hangUp:%d", id)), "not hung up")
	party, ok := r.m.Snapshot().PartyFor(id)
	assertTrue(t, ok && party.Name == "Alice Martin" && party.Number == "0612345678", "the takeover call shows the caller")
}

func TestHandoffAcceptLoserIsTakenElsewhere(t *testing.T) {
	r := newHoRig(t)
	claim := r.accept()
	reqs := r.reply(claim, domain.HandoffReply{Status: domain.HandoffConflict})
	assertTrue(t, len(reqs) == 1 && reqs[0].Refresh, "the listing is asked for")
	assertEq(t, r.incoming().Phase, TargetClaiming, "the listing says why")
	r.observe(target(domain.HandoffClaimed, hoPeer2))
	assertEq(t, r.incoming().Lost, LostTakenElsewhere, "taken on another device")
	assertTrue(t, !strings.Contains(strings.Join(r.rig.Engine.Calls(), " "), "makeCall"), "no call")
	// the listing says the source cancelled, or nothing comes in time
	for _, c := range []struct {
		st   domain.HandoffState
		want HandoffLostReason
	}{{domain.HandoffCancelled, LostCancelled}, {domain.HandoffExpired, LostExpired}, {0, LostExpired}} {
		r := newHoRig(t)
		claim := r.accept()
		r.reply(claim, domain.HandoffReply{Status: domain.HandoffConflict})
		if c.st != 0 {
			r.observe(target(c.st, ""))
		} else {
			r.rig.Clock.AdvanceSecs(int64(HandoffVerifyWait.Seconds()))
			r.reconcile()
		}
		assertEq(t, r.incoming().Lost, c.want, "the reason of the 409")
	}
}

func TestHandoffClaimRetriedOnceOnTransportError(t *testing.T) {
	r := newHoRig(t)
	claim := r.accept()
	retry := r.only(r.reply(claim, domain.HandoffReply{Status: domain.HandoffUnreachable}), "retry")
	assertEq(t, retry.Action, domain.HandoffClaim, "claim again")
	r.reply(retry, domain.HandoffReply{Status: domain.HandoffOK, Slot: "705"})
	assertEq(t, r.incoming().Phase, TargetConnecting, "won on the retry")
	r2 := newHoRig(t)
	claim = r2.accept()
	retry = r2.reply(claim, domain.HandoffReply{Status: domain.HandoffUnreachable})[0]
	assertEq(t, len(r2.reply(retry, domain.HandoffReply{Status: domain.HandoffUnreachable})), 0, "no third claim")
	assertEq(t, r2.incoming().Lost, LostFailed, "failed")
}

func TestHandoffTakeoverFailurePostsRelease(t *testing.T) {
	r := newHoRig(t)
	claim := r.accept()
	r.reply(claim, domain.HandoffReply{Status: domain.HandoffOK, Slot: "705"})
	id := r.incoming().Call.Unwrap()
	r.call(id, domain.CallEnded)
	release := r.only(r.reconcile(), "release")
	assertEq(t, release.Action, domain.HandoffRelease, "release")
	assertEq(t, r.incoming().Lost, LostFailed, "failed")
	// The engine refusing the call releases at once.
	r2 := newHoRig(t)
	claim = r2.accept()
	r2.rig.Engine.FailNext("makeCall", domain.NewEngineError(domain.ErrInvalidState, "no"), 1)
	assertEq(t, r2.only(r2.reply(claim, domain.HandoffReply{Status: domain.HandoffOK, Slot: "705"}), "release").Action, domain.HandoffRelease, "release")
	// Not ACTIVE within the setup time: hung up and released.
	r3 := newHoRig(t)
	claim = r3.accept()
	r3.reply(claim, domain.HandoffReply{Status: domain.HandoffOK, Slot: "705"})
	id = r3.incoming().Call.Unwrap()
	r3.call(id, domain.CallRinging)
	r3.rig.Clock.AdvanceSecs(15)
	assertEq(t, r3.only(r3.reconcile(), "release").Action, domain.HandoffRelease, "release on timeout")
	assertTrue(t, contains(r3.rig.Engine.Calls(), fmt.Sprintf("hangUp:%d", id)), "hung up")
	// The gateway dropped the claim (deadline): the takeover is hung up, the source retrieves.
	r4 := newHoRig(t)
	claim = r4.accept()
	r4.reply(claim, domain.HandoffReply{Status: domain.HandoffOK, Slot: "705"})
	id = r4.incoming().Call.Unwrap()
	r4.call(id, domain.CallRinging)
	r4.observe(target(domain.HandoffFailed, hoSelf))
	assertEq(t, r4.incoming().Lost, LostFailed, "failed")
	assertTrue(t, contains(r4.rig.Engine.Calls(), fmt.Sprintf("hangUp:%d", id)), "hung up")
}

func TestHandoffDeclinePostsDecline(t *testing.T) {
	r := newHoRig(t)
	r.observe(target(domain.HandoffOffered, ""))
	reqs, err := r.m.Decline(r.rig.Store, hoID)
	assertNoErr(t, err, "decline")
	decline := r.only(reqs, "decline")
	assertEq(t, decline.Action, domain.HandoffDecline, "decline posted")
	assertEq(t, decline.HandoffID, hoID, "id")
	assertEq(t, len(r.m.Snapshot().Incoming), 0, "gone at once")
	r.observe(target(domain.HandoffOffered, ""))
	assertEq(t, len(r.m.Snapshot().Incoming), 0, "not shown again")
	_, err = r.m.Decline(r.rig.Store, hoID)
	assertTrue(t, errors.Is(err, RefuseUnknownHandoff), "unknown")
}

func TestHandoffAcceptRefusedWithoutLineOrAccount(t *testing.T) {
	r := newHoRig(t)
	for id := domain.CallID(1); id <= 4; id++ {
		r.call(id, domain.CallActive)
	}
	r.observe(target(domain.HandoffOffered, ""))
	_, err := r.m.Accept(r.rig.Store, hoID, r.in)
	assertTrue(t, errors.Is(err, RefuseNoLine), "no line: refused before claiming")
	assertEq(t, r.incoming().Phase, TargetIncoming, "still ringing (decline remains possible)")
	r2 := newHoRig(t)
	rec := target(domain.HandoffOffered, "")
	rec.AccountID = "acc_99999999999999999999999999999999"
	r2.observe(rec)
	_, err = r2.m.Accept(r2.rig.Store, hoID, r2.in)
	assertTrue(t, errors.Is(err, RefuseNoAccount), "unlinked account")
	// Links unknown when the listing arrived, known at Accept: resolved then.
	r3 := newHoRig(t)
	r3.take(r3.m.Observe(r3.rig.Store, []domain.HandoffRecord{target(domain.HandoffOffered, "")}, hoSelf, nil))
	assertTrue(t, r3.incoming().Profile.IsNone(), "unresolved")
	_, err = r3.m.Accept(r3.rig.Store, hoID, r3.in)
	assertNoErr(t, err, "resolved at accept")
}

func TestHandoffTypesRedactPersonalData(t *testing.T) {
	r := newHoRig(t)
	offer := r.beginParked()
	r.reply(offer, domain.HandoffReply{Status: domain.HandoffOK, HandoffID: hoID})
	r.observe(target(domain.HandoffOffered, ""))
	values := []any{offer, r.m, r.m.Snapshot(), r.source(), r.incoming(), record(domain.HandoffTargetRole, domain.HandoffOffered, ""),
		domain.HandoffReply{Status: domain.HandoffOK, Slot: "705"}}
	for _, v := range values {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q"} {
			text := fmt.Sprintf(verb, v)
			for _, secret := range []string{"705", "Alice", "0612345678"} {
				if strings.Contains(text, secret) {
					t.Errorf("%T printed with %s shows %q: %s", v, verb, secret, text)
				}
			}
		}
	}
}
