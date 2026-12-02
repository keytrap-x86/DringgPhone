package org.dringg.app.core

import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.ErrorKind
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.TransferState
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.handoff.HandoffAction
import org.dringg.app.core.handoff.HandoffDevice
import org.dringg.app.core.handoff.HandoffFailure
import org.dringg.app.core.handoff.HandoffInputs
import org.dringg.app.core.handoff.HandoffLostReason
import org.dringg.app.core.handoff.HandoffModel
import org.dringg.app.core.handoff.HandoffPeer
import org.dringg.app.core.handoff.HandoffRecord
import org.dringg.app.core.handoff.HandoffRefusal
import org.dringg.app.core.handoff.HandoffReply
import org.dringg.app.core.handoff.HandoffRequest
import org.dringg.app.core.handoff.HandoffResult
import org.dringg.app.core.handoff.HandoffRetrieveReason
import org.dringg.app.core.handoff.HandoffRole
import org.dringg.app.core.handoff.HandoffSourcePhase
import org.dringg.app.core.handoff.HandoffState
import org.dringg.app.core.handoff.HandoffStatus
import org.dringg.app.core.handoff.HandoffTargetPhase
import org.dringg.app.core.handoff.HandoffTiming
import org.dringg.app.core.handoff.IncomingHandoff
import org.dringg.app.core.handoff.ParkSettings
import org.dringg.app.core.handoff.SourceHandoff
import org.dringg.app.core.handoff.handoffAvailability
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

// Port of the desktop intents/handoff_test.go: a saved account linked to a hosted account, park settings "8{slot}" over
// 701-720, this device and one online peer. Gateway requests are recorded and answered by hand.

const val HO_HOSTED = "acc_33333333333333333333333333333333"
const val HO_SELF = "ins_11111111111111111111111111111111"
const val HO_PEER = "ins_22222222222222222222222222222222"
const val HO_PEER2 = "ins_44444444444444444444444444444444"
const val HO_ID = "hof_55555555555555555555555555555555"
const val HO_PARTY = "\"Alice Martin\" <sip:0612345678@pbx>"

fun hoRecord(role: HandoffRole, st: HandoffState, claimer: String = "") = HandoffRecord(
    HO_ID, HO_HOSTED, role, st, HandoffDevice(HO_PEER, "Phone", "mobile"), "Alice Martin", "0612345678",
    if (claimer.isEmpty()) null else HandoffDevice(claimer, "x", "mobile"), 30,
)

class HoRig {
    val rig = Rig.started()
    val m = HandoffModel(random = { n -> minOf(4, n - 1) })
    /** The sheet's devices count as fetched "now" unless a test sets peersAt itself. */
    var inputs: HandoffInputs
        get() = field.copy(peersAt = field.peersAt.ifEmpty { field.peers.keys.associateWith { clock.now() } })
    val account: AccountId
    val reqs = ArrayList<HandoffRequest>()

    init {
        assertNull(rig.store.saveAccount(stored(1, "alice"), "pw"))
        account = rig.store.state.profiles.first { it.id == Uuid.of(1) }.engineId!!
        inputs = HandoffInputs(
            enrolled = true, installationId = HO_SELF,
            peers = mapOf(HO_HOSTED to listOf(
                HandoffPeer(HandoffDevice(HO_PEER, "Phone", "mobile"), true),
                HandoffPeer(HandoffDevice(HO_PEER2, "Old PC", "desktop"), false))),
            links = mapOf(Uuid.of(1) to HO_HOSTED),
            park = mapOf(Uuid.of(1) to ParkSettings("8{slot}", "701-720")),
        )
    }

    val store get() = rig.store
    val clock get() = rig.clock

    fun call(id: Int, st: CallState, acc: AccountId = account) =
        rig.send(Event.CallStateChanged(CallId(id), acc, st, CallDirection.Outgoing, HO_PARTY, 200, ""))

    fun transfer(id: Int, st: TransferState, status: Int = 200, reason: String = "") =
        rig.send(Event.CallTransfer(account, CallId(id), st, status, reason))

    /** The engine log after the account set-up. */
    fun calls(): List<String> = rig.engine.calls().filterNot { it.startsWith("addAccount:") }

    fun take(r: List<HandoffRequest>): List<HandoffRequest> { reqs += r; return r }
    fun reconcile() = take(m.reconcile(store))
    fun reply(req: HandoffRequest, rep: HandoffReply) = take(m.result(store, HandoffResult(req.seq, rep)))
    fun observe(vararg recs: HandoffRecord) = take(m.observe(store, recs.toList(), HO_SELF) { h -> if (h == HO_HOSTED) Uuid.of(1) else null })

    fun source(): SourceHandoff = m.snapshot().source ?: run { fail("no source handoff"); throw AssertionError() }
    fun incoming(): IncomingHandoff = m.snapshot().incoming.singleOrNull() ?: run { fail("want one incoming handoff"); throw AssertionError() }

    fun only(r: List<HandoffRequest>, what: String): HandoffRequest { assertEquals(what, 1, r.size); return r[0] }

    fun sourceRec(st: HandoffState) = hoRecord(HandoffRole.Source, st, if (st == HandoffState.Claimed || st == HandoffState.Completed) HO_PEER else "")
    fun targetRec(st: HandoffState, claimer: String = "") = hoRecord(HandoffRole.Target, st, claimer)

    /** Starts a handoff of call 1 to the peer and parks it (transfer SUCCEEDED, the core ends the call); the offer. */
    fun beginParked(): HandoffRequest {
        call(1, CallState.Active)
        assertTrue("begin", m.begin(store, CallId(1), listOf(HO_PEER), inputs).isOk)
        assertEquals("parking", HandoffSourcePhase.Parking, source().phase)
        assertEquals("nothing before the transfer outcome", 0, reconcile().size)
        transfer(1, TransferState.Accepted)
        assertEquals("nothing on ACCEPTED", 0, reconcile().size)
        transfer(1, TransferState.Succeeded)
        call(1, CallState.Ended)
        val offer = only(reconcile(), "offer")
        assertTrue("an offer", offer.isOffer)
        return offer
    }

    fun offered() {
        val offer = beginParked()
        reply(offer, HandoffReply(HandoffStatus.Ok, handoffId = HO_ID))
        assertEquals("offering", HandoffSourcePhase.Offering, source().phase)
        assertTrue("cancellable while offered", source().canCancel)
    }

    /** Checks the retrieve call to the slot and completes it (answered and still up 2 s later). */
    fun retrieved(why: HandoffRetrieveReason) {
        val s = source()
        assertEquals("retrieving", HandoffSourcePhase.Retrieving, s.phase)
        assertEquals("retrieve reason", why, s.retrieve)
        assertTrue("the slot is called on the same account", "makeCall:${account.raw}:705" in rig.engine.calls())
        val id = s.retrieveCall!!
        call(id.raw, CallState.Active)
        reconcile()
        assertEquals("not yet: an empty slot is also answered", HandoffSourcePhase.Retrieving, source().phase)
        assertEquals("deadline at the 2 s mark", Timestamp(clock.now().millis + HandoffTiming.EMPTY_SLOT_MS), m.nextDeadline())
        clock.advanceSecs(2)
        reconcile()
        assertEquals("retrieved", HandoffSourcePhase.Retrieved, source().phase)
        assertEquals("the original party is kept", HO_PARTY, source().party)
        assertEquals("the retrieve call shows the original party", HO_PARTY, m.snapshot().partyFor(id)?.uri)
    }

    fun accept(): HandoffRequest {
        observe(targetRec(HandoffState.Offered))
        val out = m.accept(store, HO_ID, inputs)
        assertTrue("accept", out.isOk)
        val claim = only(take(out.requests), "claim")
        assertEquals("claim", HandoffAction.Claim, claim.action)
        assertEquals("claiming", HandoffTargetPhase.Claiming, incoming().phase)
        return claim
    }
}

class HandoffModelTest {
    @Test fun sourceHappyPathToTaken() {
        val r = HoRig()
        val offer = r.beginParked()
        assertTrue("parked with the blind transfer to the template", "transfer:1:8705" in r.rig.engine.calls())
        assertEquals(HO_HOSTED, offer.accountId)
        assertEquals(listOf(HO_PEER), offer.targets)
        assertEquals("the retrieve dial string is the slot", "705", offer.slot)
        assertEquals("Alice Martin", offer.offerName)
        assertEquals("0612345678", offer.offerNumber)
        r.reply(offer, HandoffReply(HandoffStatus.Ok, handoffId = HO_ID))
        assertEquals(HO_ID, r.source().handoffId)
        r.observe(r.sourceRec(HandoffState.Offered))
        assertEquals(HandoffSourcePhase.Offering, r.source().phase)
        r.observe(r.sourceRec(HandoffState.Claimed))
        assertEquals(HandoffSourcePhase.Claimed, r.source().phase)
        assertEquals(HO_PEER, r.source().claimedBy?.installationId)
        r.observe(r.sourceRec(HandoffState.Completed))
        assertEquals(HandoffSourcePhase.Taken, r.source().phase)
        assertFalse("no retrieve", r.rig.engine.calls().any { it.startsWith("makeCall") })
        r.clock.advanceSecs(5)
        r.reconcile()
        assertNull("the outcome lingers 5 s, then goes", r.m.snapshot().source)
    }

    @Test fun transferFailedLeavesTheCall() {
        val r = HoRig()
        r.call(1, CallState.Active)
        assertTrue(r.m.begin(r.store, CallId(1), listOf(HO_PEER), r.inputs).isOk)
        r.transfer(1, TransferState.Failed, 404, "Not Found")
        assertEquals("no offer", 0, r.reconcile().size)
        assertEquals(HandoffSourcePhase.Failed, r.source().phase)
        assertEquals(HandoffFailure.Transfer, r.source().failure)
        assertEquals("the call is left as it is", listOf("transfer:1:8705"), r.calls())
        assertEquals(CallState.Active, r.store.state.calls[CallId(1)]?.state)
        // The engine refusing the transfer outright is returned and starts nothing.
        val r2 = HoRig()
        r2.call(1, CallState.Active)
        r2.rig.engine.failNext("transfer", EngineException.of(ErrorKind.InvalidState, "no"), 1)
        val out = r2.m.begin(r2.store, CallId(1), listOf(HO_PEER), r2.inputs)
        assertNotNull("refused transfer", out.error)
        assertNull("no session", r2.m.snapshot().source)
    }

    @Test fun offerFailureAfterParkRetrieves() {
        // A definite refusal retrieves at once.
        for (status in listOf(HandoffStatus.Conflict, HandoffStatus.Rejected)) {
            val r = HoRig()
            val offer = r.beginParked()
            assertEquals(0, r.reply(offer, HandoffReply(status)).size)
            r.retrieved(HandoffRetrieveReason.OfferFailed)
        }
    }

    /**
     * A lost offer reply (transport error, timeout): the slot is not dialled until a listing showed no live offer of ours
     * (or our cancel of it was confirmed), or 22 s after the offer was SENT; listing and cancel are retried meanwhile.
     */
    @Test fun lostOfferReplyReadsTheListingFirst() {
        fun lost(r: HoRig): HandoffRequest {
            val list = r.only(r.reply(r.beginParked(), HandoffReply(HandoffStatus.Unreachable)), "listing")
            assertTrue("a listing, not an offer", list.listing && !list.isOffer)
            assertFalse("nothing retrieved yet", r.rig.engine.calls().any { it.startsWith("makeCall") })
            return list
        }
        fun dialled(r: HoRig) = r.rig.engine.calls().any { it.startsWith("makeCall") }
        // a listing that shows nothing live of ours: retrieve
        val r0 = HoRig()
        r0.take(r0.m.listed(r0.store, lost(r0).seq, emptyList()))
        r0.retrieved(HandoffRetrieveReason.OfferFailed)
        // no listing ever arrives: retried every 2 s, dialled only 37 s (20 + 12 + 3 + 2) after the offer exchange started
        val r1 = HoRig()
        var seq = lost(r1).seq
        var lists = 1
        assertEquals("20 + 12 + 3 + 2 s", 37_000L, HandoffTiming.LOST_OFFER_WAIT_MS)
        repeat(18) {
            assertEquals(0, r1.m.listed(r1.store, seq, null).size)
            r1.clock.advanceSecs(2)
            val again = r1.reconcile()
            if (again.isNotEmpty()) { seq = r1.only(again, "listing again").also { assertTrue(it.listing) }.seq; lists++ }
            assertFalse("not dialled before 37 s", dialled(r1))
        }
        assertTrue("the listing is retried: $lists", lists >= 10)
        r1.m.listed(r1.store, seq, null)
        r1.clock.advanceSecs(2) // past 37 s after the offer exchange started
        r1.reconcile()
        r1.retrieved(HandoffRetrieveReason.OfferFailed)
        // the offer was applied: cancelled first, confirmed, then retrieved
        val r = HoRig()
        val cancel = r.only(r.take(r.m.listed(r.store, lost(r).seq, listOf(r.sourceRec(HandoffState.Offered)))), "cancel")
        assertEquals(HandoffAction.Cancel, cancel.action)
        assertEquals(HO_ID, cancel.handoffId)
        r.reply(cancel, HandoffReply(HandoffStatus.Ok, state = HandoffState.Cancelled))
        r.retrieved(HandoffRetrieveReason.OfferFailed)
        // the cancel is unreachable: retried, not dialled before 37 s
        val ru = HoRig()
        var c = ru.m.listed(ru.store, lost(ru).seq, listOf(ru.sourceRec(HandoffState.Offered))).single()
        repeat(3) {
            assertEquals(0, ru.reply(c, HandoffReply(HandoffStatus.Unreachable)).size)
            assertFalse(dialled(ru))
            ru.clock.advanceSecs(2)
            c = ru.only(ru.reconcile(), "cancel again").also { assertEquals(HandoffAction.Cancel, it.action) }
        }
        ru.reply(c, HandoffReply(HandoffStatus.Ok, state = HandoffState.Cancelled))
        ru.retrieved(HandoffRetrieveReason.OfferFailed)
        // the cancel answers 409 (claimed meanwhile): the claimed path, no retrieve
        val r2 = HoRig()
        val cancel2 = r2.m.listed(r2.store, lost(r2).seq, listOf(r2.sourceRec(HandoffState.Offered))).single()
        r2.reply(cancel2, HandoffReply(HandoffStatus.Conflict))
        assertFalse(dialled(r2))
        r2.observe(r2.sourceRec(HandoffState.Completed))
        assertEquals(HandoffSourcePhase.Taken, r2.source().phase)
        // already claimed in the listing: followed
        val r3 = HoRig()
        assertEquals(0, r3.m.listed(r3.store, lost(r3).seq, listOf(r3.sourceRec(HandoffState.Claimed))).size)
        assertEquals(HandoffSourcePhase.Claimed, r3.source().phase)
        assertEquals(HO_ID, r3.source().handoffId)
        // a stale listing reply is ignored
        val r4 = HoRig()
        val s4 = lost(r4).seq
        assertEquals(0, r4.m.listed(r4.store, s4 + 100, null).size)
        assertEquals(HandoffSourcePhase.Offering, r4.source().phase)
    }

    @Test fun exitCancelsAPendingOrClaimedOffer() {
        val r = HoRig()
        r.beginParked()
        assertTrue("offer in flight: exit waits for its id", r.m.exitMustWait && r.m.cancelForExit().isEmpty())
        val r2 = HoRig()
        r2.offered()
        r2.observe(r2.sourceRec(HandoffState.Claimed))
        val c = r2.only(r2.m.cancelForExit(), "cancel while claimed")
        assertEquals(HandoffAction.Cancel, c.action)
        assertEquals("409 is fine", 0, r2.reply(c, HandoffReply(HandoffStatus.Conflict)).size)
        assertEquals("nothing twice", 0, r2.m.cancelForExit().size)
    }

    @Test fun anUnknownLiveSourceHandoffIsCancelled() {
        // A restart or a lost reply left a live offer of this device that no session knows: withdrawn once, not ignored.
        val r = HoRig()
        val cancel = r.only(r.observe(r.sourceRec(HandoffState.Offered)), "cancel")
        assertEquals(HandoffAction.Cancel, cancel.action)
        assertEquals(HO_ID, cancel.handoffId)
        assertEquals("only once", 0, r.observe(r.sourceRec(HandoffState.Offered)).size)
        assertEquals("a claimed one cannot be cancelled", 0, HoRig().observe(HoRig().sourceRec(HandoffState.Claimed)).size)
        // The current session's own offer in flight is not touched.
        val r2 = HoRig()
        r2.beginParked()
        assertEquals(0, r2.observe(r2.sourceRec(HandoffState.Offered)).size)
    }

    @Test fun parkRingBackStaysAnswerableAndAnEmptySlotIsNeutral() {
        // The provider's parking timeout rings the parked party back as an ordinary incoming call.
        val r = HoRig()
        r.offered()
        r.rig.send(Event.CallStateChanged(CallId(50), r.account, CallState.Incoming, CallDirection.Incoming, HO_PARTY, 0, ""))
        r.reconcile()
        assertTrue("the ring-back is an ordinary incoming call", r.store.answer(CallId(50)).isOk)
        r.observe(r.sourceRec(HandoffState.Expired))
        val id = r.source().retrieveCall!!
        r.call(id.raw, CallState.Active)
        r.clock.advanceSecs(1)
        r.call(id.raw, CallState.Ended)
        r.reconcile()
        assertEquals("the slot was empty: neutral", HandoffFailure.TakenOrEnded, r.source().failure)
    }

    @Test fun nobodyTakesItRetrieves() {
        for ((state, why) in listOf(
            HandoffState.Declined to HandoffRetrieveReason.Declined,
            HandoffState.Expired to HandoffRetrieveReason.Expired,
            HandoffState.Failed to HandoffRetrieveReason.TargetFailed,
            HandoffState.Cancelled to HandoffRetrieveReason.Cancelled,
        )) {
            val r = HoRig()
            r.offered()
            if (state == HandoffState.Failed) r.observe(r.sourceRec(HandoffState.Claimed))
            r.observe(r.sourceRec(state))
            r.retrieved(why)
        }
        // the user's cancel
        val r = HoRig()
        r.offered()
        val out = r.m.cancel()
        assertTrue(out.isOk)
        val cancel = r.only(r.take(out.requests), "cancel")
        assertEquals(HandoffAction.Cancel, cancel.action)
        assertEquals(HO_ID, cancel.handoffId)
        assertEquals("no second cancel in flight", HandoffRefusal.NotCancellable, r.m.cancel().refusal)
        r.reply(cancel, HandoffReply(HandoffStatus.Ok, state = HandoffState.Cancelled))
        r.retrieved(HandoffRetrieveReason.Cancelled)
    }

    @Test fun cancelRefusedOnceClaimed() {
        val r = HoRig()
        r.offered()
        r.observe(r.sourceRec(HandoffState.Claimed))
        assertEquals("refused once claimed", HandoffRefusal.NotCancellable, r.m.cancel().refusal)
        // The race: cancel posted while offered, the gateway answers 409 (claimed meanwhile): no retrieve.
        val r2 = HoRig()
        r2.offered()
        val out = r2.m.cancel()
        val refresh = r2.only(r2.reply(out.requests[0], HandoffReply(HandoffStatus.Conflict)), "a listing is asked for")
        assertTrue(refresh.listing)
        assertEquals("claimed: the claimed path", HandoffSourcePhase.Claimed, r2.source().phase)
        assertFalse("never cancellable again", r2.source().canCancel)
        assertFalse("no retrieve", "makeCall:${r2.account.raw}:705" in r2.rig.engine.calls())
        r2.observe(r2.sourceRec(HandoffState.Claimed))
        r2.observe(r2.sourceRec(HandoffState.Completed))
        assertEquals(HandoffSourcePhase.Taken, r2.source().phase)
        // An unconfirmed user cancel: the client retries it by itself (no dial before the blind bound).
        val r3 = HoRig()
        r3.offered()
        r3.reply(r3.m.cancel().requests[0], HandoffReply(HandoffStatus.Unreachable))
        assertFalse("retried automatically, not by the user", r3.source().canCancel)
        assertEquals(HandoffSourcePhase.Offering, r3.source().phase)
        r3.clock.advanceSecs(2)
        assertEquals(HandoffAction.Cancel, r3.only(r3.reconcile(), "retry").action)
    }

    @Test fun retrieveAnsweredThenEndedIsRemoteHangUp() {
        val r = HoRig()
        r.offered()
        r.observe(r.sourceRec(HandoffState.Expired))
        val id = r.source().retrieveCall!!
        r.call(id.raw, CallState.Active)
        r.clock.advanceSecs(1)
        r.call(id.raw, CallState.Ended)
        r.reconcile()
        assertEquals(HandoffSourcePhase.Failed, r.source().phase)
        assertEquals("the other party hung up while parked", HandoffFailure.RemoteHungUp, r.source().failure)
        // A retrieve call that is never answered is hung up after the setup time.
        val r2 = HoRig()
        r2.offered()
        r2.observe(r2.sourceRec(HandoffState.Declined))
        val id2 = r2.source().retrieveCall!!
        r2.call(id2.raw, CallState.Ringing)
        r2.clock.advanceSecs(15)
        r2.reconcile()
        assertEquals(HandoffFailure.Retrieve, r2.source().failure)
        assertTrue("unanswered retrieve hung up", "hangUp:${id2.raw}" in r2.rig.engine.calls())
        // A retrieve call that ends unanswered failed.
        val r3 = HoRig()
        r3.offered()
        r3.observe(r3.sourceRec(HandoffState.Declined))
        r3.call(r3.source().retrieveCall!!.raw, CallState.Ended)
        r3.reconcile()
        assertEquals(HandoffFailure.Retrieve, r3.source().failure)
    }

    @Test fun emptySlotAfterAClaimIsNeutral() {
        val r = HoRig()
        r.offered()
        r.observe(r.sourceRec(HandoffState.Claimed))
        r.observe(r.sourceRec(HandoffState.Failed))
        val id = r.source().retrieveCall!!
        r.call(id.raw, CallState.Active)
        r.clock.advanceSecs(1)
        r.call(id.raw, CallState.Ended)
        r.reconcile()
        assertEquals("neutral outcome", HandoffFailure.TakenOrEnded, r.source().failure)
        assertTrue("the source outlasts the gateway's 12 s claim deadline", HandoffTiming.CLAIMED_WAIT_MS > HandoffTiming.CLAIM_DEADLINE_MS)
    }

    @Test fun noFreeLineFailsBeforeParking() {
        val r = HoRig()
        for (id in 1..4) r.call(id, CallState.Active)
        assertEquals(HandoffRefusal.NoLine, r.m.begin(r.store, CallId(1), listOf(HO_PEER), r.inputs).refusal)
        assertEquals("nothing sent", 0, r.calls().size)
        // No line for the retrieve call later: failed, still waiting at the provider.
        val r2 = HoRig()
        r2.offered()
        for (id in 2..5) r2.call(id, CallState.Active)
        r2.observe(r2.sourceRec(HandoffState.Declined))
        assertEquals(HandoffFailure.NoLine, r2.source().failure)
        assertFalse(r2.rig.engine.calls().any { it.startsWith("makeCall") })
    }

    @Test fun givesUpAfter25Seconds() {
        val r = HoRig()
        r.offered()
        assertEquals("give-up deadline", Timestamp(r.clock.now().millis + HandoffTiming.GIVE_UP_MS), r.m.nextDeadline())
        r.clock.advanceSecs(HandoffTiming.GIVE_UP_MS / 1000 - 1)
        assertEquals("not yet", 0, r.reconcile().size)
        r.clock.advanceSecs(1)
        val cancel = r.only(r.reconcile(), "withdraw before retrieving")
        assertEquals("best-effort cancel", HandoffAction.Cancel, cancel.action)
        r.reply(cancel, HandoffReply(HandoffStatus.Ok, state = HandoffState.Cancelled))
        r.retrieved(HandoffRetrieveReason.NoAnswer)
        // Claimed but never completed: bounded too.
        val r2 = HoRig()
        r2.offered()
        r2.observe(r2.sourceRec(HandoffState.Claimed))
        r2.clock.advanceSecs(HandoffTiming.CLAIMED_WAIT_MS / 1000)
        assertEquals("no cancel once claimed", 0, r2.reconcile().size)
        r2.retrieved(HandoffRetrieveReason.NoAnswer)
    }

    @Test fun parkOutcomeUnknownRetrieves() {
        // The call ended before the core reported the park transfer's outcome: probably parked, so retrieved (not offered).
        val r = HoRig()
        r.call(1, CallState.Active)
        assertTrue(r.m.begin(r.store, CallId(1), listOf(HO_PEER), r.inputs).isOk)
        r.transfer(1, TransferState.Accepted)
        r.call(1, CallState.Ended)
        assertEquals("no offer", 0, r.reconcile().size)
        r.retrieved(HandoffRetrieveReason.ParkUnknown)
        // A call that is gone before any outcome is a plain end.
        val r2 = HoRig()
        r2.call(1, CallState.Active)
        assertTrue(r2.m.begin(r2.store, CallId(1), listOf(HO_PEER), r2.inputs).isOk)
        r2.call(1, CallState.Ended)
        r2.store.dismissCall(CallId(1))
        r2.reconcile()
        assertEquals(HandoffFailure.CallEnded, r2.source().failure)
    }

    @Test fun availabilityAndRefusals() {
        val r = HoRig()
        r.call(1, CallState.Active)
        val av = handoffAvailability(r.store.state, CallId(1), r.inputs)
        assertTrue("available", av.available)
        assertEquals("the account's other devices", 2, av.candidates.size)
        assertEquals(Uuid.of(1), av.profile)
        fun check(what: String, want: HandoffRefusal, change: (HandoffInputs) -> HandoffInputs) {
            val got = handoffAvailability(r.store.state, CallId(1), change(r.inputs))
            assertFalse(what, got.available)
            assertEquals(what, want, got.reason)
        }
        val u = Uuid.of(1)
        check("no settings", HandoffRefusal.NotConfigured) { it.copy(park = mapOf(u to ParkSettings())) }
        check("template without slot", HandoffRefusal.NotConfigured) { it.copy(park = mapOf(u to ParkSettings("8", "701-720"))) }
        check("bad range", HandoffRefusal.NotConfigured) { it.copy(park = mapOf(u to ParkSettings("8{slot}", "720-701"))) }
        check("not enrolled", HandoffRefusal.NotEnrolled) { it.copy(enrolled = false) }
        check("no link", HandoffRefusal.NoAccount) { it.copy(links = emptyMap()) }
        check("gateway without handoff support (hidden)", HandoffRefusal.Unsupported) { it.copy(supported = false) }
        // The control does not depend on the devices: without them it is available; the move itself is refused.
        assertTrue("available before any device fetch", handoffAvailability(r.store.state, CallId(1), r.inputs.copy(peers = emptyMap())).available)
        assertEquals("nobody online", HandoffRefusal.NoDevice, r.m.begin(r.store, CallId(1), listOf(HO_PEER),
            r.inputs.let { i -> i.copy(peers = mapOf(HO_HOSTED to i.peers.getValue(HO_HOSTED).map { it.copy(online = false) })) }).refusal)
        assertEquals("devices not fetched", HandoffRefusal.PeersUnknown, r.m.begin(r.store, CallId(1), listOf(HO_PEER), r.inputs.copy(peers = emptyMap(), peersAt = emptyMap())).refusal)
        assertEquals("the sheet's fetch is older than 15 s", HandoffRefusal.PeersUnknown, r.m.begin(r.store, CallId(1), listOf(HO_PEER),
            r.inputs.copy(peersAt = mapOf(HO_HOSTED to Timestamp(r.clock.now().millis - HandoffTiming.PEERS_FRESH_MS - 1)))).refusal)
        assertTrue("15 s exactly is still fresh", handoffAvailability(r.store.state, CallId(1), r.inputs).available)
        assertEquals("offline target refused", HandoffRefusal.InvalidTargets, r.m.begin(r.store, CallId(1), listOf(HO_PEER2), r.inputs).refusal)
        assertEquals("self refused", HandoffRefusal.InvalidTargets, r.m.begin(r.store, CallId(1), listOf(HO_SELF), r.inputs).refusal)
        assertEquals("no target refused", HandoffRefusal.InvalidTargets, r.m.begin(r.store, CallId(1), emptyList(), r.inputs).refusal)
        assertEquals("repeated target refused", HandoffRefusal.InvalidTargets, r.m.begin(r.store, CallId(1), listOf(HO_PEER, HO_PEER), r.inputs).refusal)
        assertEquals("nothing sent", 0, r.calls().size)
        // Locally held is still active and allowed; ringing or a transfer in flight is not.
        r.rig.send(Event.CallMedia(CallId(1), MediaState.LocalHold, false, ""))
        assertTrue("held call", handoffAvailability(r.store.state, CallId(1), r.inputs).available)
        r.transfer(1, TransferState.Requested)
        assertEquals("transfer in flight", HandoffRefusal.TransferInProgress, handoffAvailability(r.store.state, CallId(1), r.inputs).reason)
        r.call(2, CallState.Ringing)
        assertEquals("not active", HandoffRefusal.CallNotActive, handoffAvailability(r.store.state, CallId(2), r.inputs).reason)
    }

    @Test fun earlierFailedTransferIsNotThisParksOutcome() {
        val r = HoRig()
        r.call(1, CallState.Active)
        assertTrue(r.store.transfer(CallId(1), "600").isOk)
        r.transfer(1, TransferState.Requested)
        r.transfer(1, TransferState.Failed)
        assertTrue(r.m.begin(r.store, CallId(1), listOf(HO_PEER), r.inputs).isOk)
        assertEquals("nothing yet", 0, r.reconcile().size)
        assertEquals("still parking: the old FAILED is not this park's outcome", HandoffSourcePhase.Parking, r.source().phase)
        r.transfer(1, TransferState.Requested)
        r.transfer(1, TransferState.Succeeded)
        assertTrue("offered", r.only(r.reconcile(), "offer").isOffer)
    }

    @Test fun candidatesArePerAccount() {
        val r = HoRig()
        assertNull(r.store.saveAccount(stored(2, "bob"), "pw"))
        val bob = r.store.state.profiles.first { it.id == Uuid.of(2) }.engineId!!
        val hosted2 = "acc_77777777777777777777777777777777"
        val peer3 = "ins_88888888888888888888888888888888"
        r.inputs = r.inputs.copy(
            links = r.inputs.links + (Uuid.of(2) to hosted2),
            park = r.inputs.park + (Uuid.of(2) to ParkSettings("9{slot}", "1-9")),
            peers = r.inputs.peers + (hosted2 to listOf(HandoffPeer(HandoffDevice(peer3, "Tablet", "mobile"), true))),
        )
        r.call(1, CallState.Active)
        r.call(2, CallState.Active, bob)
        val a1 = handoffAvailability(r.store.state, CallId(1), r.inputs)
        val a2 = handoffAvailability(r.store.state, CallId(2), r.inputs)
        assertEquals("alice's devices", HO_PEER, a1.candidates[0].device.installationId)
        assertEquals("bob's devices only", 1, a2.candidates.size)
        assertEquals(peer3, a2.candidates[0].device.installationId)
        assertEquals("a device of another account", HandoffRefusal.InvalidTargets, r.m.begin(r.store, CallId(1), listOf(peer3), r.inputs).refusal)
        assertEquals("unknown device", HandoffRefusal.InvalidTargets,
            r.m.begin(r.store, CallId(1), listOf("ins_99999999999999999999999999999999"), r.inputs).refusal)
        assertEquals("nothing sent", 0, r.calls().size)
    }

    @Test fun slotAvoidsRecentlyUsed() {
        val r = HoRig()
        val m = HandoffModel(random = { 0 })
        r.call(1, CallState.Active)
        assertTrue("begin 1", m.begin(r.store, CallId(1), listOf(HO_PEER), r.inputs).isOk)
        r.transfer(1, TransferState.Failed)
        m.reconcile(r.store)
        assertTrue("begin 2", m.begin(r.store, CallId(1), listOf(HO_PEER), r.inputs).isOk)
        r.transfer(1, TransferState.Requested)
        r.transfer(1, TransferState.Failed)
        m.reconcile(r.store)
        r.clock.advanceSecs(60)
        m.reconcile(r.store)
        assertTrue("begin 3", m.begin(r.store, CallId(1), listOf(HO_PEER), r.inputs).isOk)
        assertEquals("a slot is avoided for a minute", listOf("transfer:1:8701", "transfer:1:8702", "transfer:1:8701"), r.calls())
        assertEquals("one handoff at a time", HandoffRefusal.Busy, m.begin(r.store, CallId(1), listOf(HO_PEER), r.inputs).refusal)
    }

    // ---- target ----

    @Test fun incomingAppearsAndGoesWithTheRightOutcome() {
        for ((state, claimer, want) in listOf(
            Triple(HandoffState.Claimed, HO_PEER2, HandoffLostReason.TakenElsewhere),
            Triple(HandoffState.Cancelled, "", HandoffLostReason.Cancelled),
            Triple(HandoffState.Expired, "", HandoffLostReason.Expired),
            Triple(HandoffState.Declined, "", HandoffLostReason.Declined),
        )) {
            val r = HoRig()
            r.observe(r.targetRec(HandoffState.Offered))
            val inc = r.incoming()
            assertEquals(HandoffTargetPhase.Incoming, inc.phase)
            assertEquals(HO_ID, inc.id)
            assertEquals("Phone", inc.from.name)
            assertEquals("Alice Martin", inc.callerName)
            assertEquals("0612345678", inc.callerNumber)
            assertEquals("local account", Uuid.of(1), inc.profile)
            r.observe(r.targetRec(state, claimer))
            assertEquals("$state lost", HandoffTargetPhase.Lost, r.incoming().phase)
            assertEquals("$state reason", want, r.incoming().lost)
            r.clock.advanceSecs(5)
            r.reconcile()
            assertEquals("gone after the linger", 0, r.m.snapshot().incoming.size)
            r.observe(r.targetRec(state, claimer))
            assertEquals("a finished handoff still listed is not shown again", 0, r.m.snapshot().incoming.size)
        }
        val r = HoRig()
        r.observe(r.targetRec(HandoffState.Offered))
        r.observe()
        assertEquals("gone from the listing", HandoffLostReason.Expired, r.incoming().lost)
    }

    @Test fun acceptWinnerConnects() {
        val r = HoRig()
        val claim = r.accept()
        assertEquals("nothing posted yet", 0, r.reply(claim, HandoffReply(HandoffStatus.Ok, slot = "705")).size)
        assertTrue("the slot is called on the handoff's account", "makeCall:${r.account.raw}:705" in r.rig.engine.calls())
        val inc = r.incoming()
        assertEquals(HandoffTargetPhase.Connecting, inc.phase)
        val id = inc.call!!
        r.call(id.raw, CallState.Ringing)
        assertEquals("nothing before ACTIVE", 0, r.reconcile().size)
        r.call(id.raw, CallState.Active)
        assertEquals("not before it stayed up 2 s (an empty slot is answered too)", 0, r.reconcile().size)
        assertEquals(Timestamp(r.clock.now().millis + HandoffTiming.EMPTY_SLOT_MS), r.m.nextDeadline())
        r.clock.advanceSecs(2)
        val complete = r.only(r.reconcile(), "complete")
        assertEquals("complete posted once ACTIVE for 2 s", HandoffAction.Complete, complete.action)
        assertEquals(HandoffTargetPhase.Connected, r.incoming().phase)
        r.observe(r.targetRec(HandoffState.Completed, HO_SELF))
        assertEquals("stays connected", HandoffTargetPhase.Connected, r.incoming().phase)
    }

    @Test fun lateCompleteKeepsTheConnectedCall() {
        val r = HoRig()
        val claim = r.accept()
        r.reply(claim, HandoffReply(HandoffStatus.Ok, slot = "705"))
        val id = r.incoming().call!!
        r.call(id.raw, CallState.Active)
        r.clock.advanceSecs(2)
        val complete = r.only(r.reconcile(), "complete")
        assertEquals("nothing more", 0, r.reply(complete, HandoffReply(HandoffStatus.Conflict)).size)
        r.observe(r.targetRec(HandoffState.Failed, HO_SELF))
        assertEquals("the call is real: still connected", HandoffTargetPhase.Connected, r.incoming().phase)
        assertFalse("not hung up", "hangUp:${id.raw}" in r.rig.engine.calls())
        val party = r.m.snapshot().partyFor(id)
        assertEquals("the takeover call shows the caller", "Alice Martin", party?.name)
        assertEquals("0612345678", party?.number)
    }

    @Test fun acceptLoserTakesTheReasonFromTheNextListing() {
        for ((state, claimer, want) in listOf(
            Triple(HandoffState.Claimed, HO_PEER2, HandoffLostReason.TakenElsewhere),
            Triple(HandoffState.Cancelled, "", HandoffLostReason.Cancelled),
            Triple(HandoffState.Expired, "", HandoffLostReason.Expired),
        )) {
            val r = HoRig()
            r.reply(r.accept(), HandoffReply(HandoffStatus.Conflict))
            assertEquals("waiting for the listing", HandoffTargetPhase.Claiming, r.incoming().phase)
            r.observe(r.targetRec(state, claimer))
            assertEquals("$state", want, r.incoming().lost)
            assertFalse("no call", r.rig.engine.calls().any { it.startsWith("makeCall") })
        }
        val gone = HoRig()
        gone.reply(gone.accept(), HandoffReply(HandoffStatus.Conflict))
        gone.observe()
        assertEquals("left the listing", HandoffLostReason.Expired, gone.incoming().lost)
        val silent = HoRig()
        silent.reply(silent.accept(), HandoffReply(HandoffStatus.Conflict))
        silent.clock.advanceSecs(HandoffTiming.CONFLICT_WAIT_MS / 1000)
        silent.reconcile()
        assertEquals("no listing in time", HandoffLostReason.TakenElsewhere, silent.incoming().lost)
    }

    @Test fun takeoverEndingInsideTheEmptySlotWindowIsReleased() {
        val r = HoRig()
        r.reply(r.accept(), HandoffReply(HandoffStatus.Ok, slot = "705"))
        val id = r.incoming().call!!
        r.call(id.raw, CallState.Active)
        r.reconcile()
        r.clock.advanceSecs(1)
        r.call(id.raw, CallState.Ended)
        val release = r.only(r.reconcile(), "release")
        assertEquals(HandoffAction.Release, release.action)
        assertEquals("the call had ended", HandoffLostReason.CallEnded, r.incoming().lost)
        assertFalse("never completed", r.reqs.any { it.action == HandoffAction.Complete })
    }

    @Test fun takeoverSetupIsBudgetedFromTheClaim() {
        // The setup ends before the gateway's claim deadline (claim + retry + setup + empty-slot window), at most 8 s.
        val r = HoRig()
        val claim = r.accept()
        r.reply(claim, HandoffReply(HandoffStatus.Ok, slot = "705"))
        assertEquals(Timestamp(r.clock.now().millis + HandoffTiming.TAKEOVER_SETUP_MAX_MS), r.m.nextDeadline())
        val r2 = HoRig()
        val claim2 = r2.accept()
        r2.clock.advanceSecs(6)
        val retry = r2.only(r2.reply(claim2, HandoffReply(HandoffStatus.Unreachable)), "retry")
        r2.reply(retry, HandoffReply(HandoffStatus.Ok, slot = "705"))
        assertEquals("the rest of the budget", Timestamp(r2.clock.now().millis + 12_000 - 500 - 2_000 - 6_000), r2.m.nextDeadline())
        // No budget left: no call, release.
        val r3 = HoRig()
        val claim3 = r3.accept()
        r3.clock.advanceSecs(10)
        assertEquals(HandoffAction.Release, r3.only(r3.reply(claim3, HandoffReply(HandoffStatus.Ok, slot = "705")), "release").action)
        assertFalse(r3.rig.engine.calls().any { it.startsWith("makeCall") })
        assertEquals(HandoffLostReason.Failed, r3.incoming().lost)
    }

    @Test fun completeIsRetriedOnceOnTransportError() {
        val r = HoRig()
        r.reply(r.accept(), HandoffReply(HandoffStatus.Ok, slot = "705"))
        val id = r.incoming().call!!
        r.call(id.raw, CallState.Active)
        r.clock.advanceSecs(2)
        val complete = r.only(r.reconcile(), "complete")
        val again = r.only(r.reply(complete, HandoffReply(HandoffStatus.Unreachable)), "retry")
        assertEquals(HandoffAction.Complete, again.action)
        assertEquals("only once", 0, r.reply(again, HandoffReply(HandoffStatus.Unreachable)).size)
        assertEquals(HandoffTargetPhase.Connected, r.incoming().phase)
    }

    @Test fun anActiveTakeoverIsNeverHungUpByALateListing() {
        val r = HoRig()
        r.reply(r.accept(), HandoffReply(HandoffStatus.Ok, slot = "705"))
        val id = r.incoming().call!!
        r.call(id.raw, CallState.Active)
        r.reconcile()
        r.observe(r.targetRec(HandoffState.Failed, HO_SELF))
        assertFalse("not hung up", "hangUp:${id.raw}" in r.rig.engine.calls())
        r.clock.advanceSecs(2)
        r.reconcile()
        assertEquals("the call is real", HandoffTargetPhase.Connected, r.incoming().phase)
    }

    @Test fun claimRetriedOnceOnTransportError() {
        val r = HoRig()
        val claim = r.accept()
        val retry = r.only(r.reply(claim, HandoffReply(HandoffStatus.Unreachable)), "retry")
        assertEquals("claim again", HandoffAction.Claim, retry.action)
        r.reply(retry, HandoffReply(HandoffStatus.Ok, slot = "705"))
        assertEquals("won on the retry", HandoffTargetPhase.Connecting, r.incoming().phase)
        val r2 = HoRig()
        val claim2 = r2.accept()
        val retry2 = r2.reply(claim2, HandoffReply(HandoffStatus.Unreachable))[0]
        assertEquals("no third claim", 0, r2.reply(retry2, HandoffReply(HandoffStatus.Unreachable)).size)
        assertEquals("failed", HandoffLostReason.Failed, r2.incoming().lost)
        // A rejected claim fails at once; an invalid slot is released.
        val r3 = HoRig()
        r3.reply(r3.accept(), HandoffReply(HandoffStatus.Rejected))
        assertEquals(HandoffLostReason.Failed, r3.incoming().lost)
        val r4 = HoRig()
        assertEquals(HandoffAction.Release, r4.only(r4.reply(r4.accept(), HandoffReply(HandoffStatus.Ok, slot = "70 5")), "release").action)
        assertFalse(r4.rig.engine.calls().any { it.startsWith("makeCall") })
    }

    @Test fun takeoverFailurePostsRelease() {
        val r = HoRig()
        r.reply(r.accept(), HandoffReply(HandoffStatus.Ok, slot = "705"))
        val id = r.incoming().call!!
        r.call(id.raw, CallState.Ended)
        assertEquals(HandoffAction.Release, r.only(r.reconcile(), "release").action)
        assertEquals(HandoffLostReason.Failed, r.incoming().lost)
        // The engine refusing the call releases at once.
        val r2 = HoRig()
        val claim = r2.accept()
        r2.rig.engine.failNext("makeCall", EngineException.of(ErrorKind.InvalidState, "no"), 1)
        assertEquals(HandoffAction.Release, r2.only(r2.reply(claim, HandoffReply(HandoffStatus.Ok, slot = "705")), "release").action)
        // Not ACTIVE within the setup time: hung up and released.
        val r3 = HoRig()
        r3.reply(r3.accept(), HandoffReply(HandoffStatus.Ok, slot = "705"))
        val id3 = r3.incoming().call!!
        r3.call(id3.raw, CallState.Ringing)
        r3.clock.advanceSecs(15)
        assertEquals("release on timeout", HandoffAction.Release, r3.only(r3.reconcile(), "release").action)
        assertTrue("hung up", "hangUp:${id3.raw}" in r3.rig.engine.calls())
        // The gateway dropped the claim (deadline): the takeover is hung up, the source retrieves.
        val r4 = HoRig()
        r4.reply(r4.accept(), HandoffReply(HandoffStatus.Ok, slot = "705"))
        val id4 = r4.incoming().call!!
        r4.call(id4.raw, CallState.Ringing)
        r4.observe(r4.targetRec(HandoffState.Failed, HO_SELF))
        assertEquals(HandoffLostReason.Failed, r4.incoming().lost)
        assertTrue("hung up", "hangUp:${id4.raw}" in r4.rig.engine.calls())
    }

    @Test fun declinePostsDecline() {
        val r = HoRig()
        r.observe(r.targetRec(HandoffState.Offered))
        val out = r.m.decline(HO_ID)
        val decline = r.only(r.take(out.requests), "decline")
        assertEquals(HandoffAction.Decline, decline.action)
        assertEquals(HO_ID, decline.handoffId)
        assertEquals("gone at once", 0, r.m.snapshot().incoming.size)
        r.observe(r.targetRec(HandoffState.Offered))
        assertEquals("not shown again", 0, r.m.snapshot().incoming.size)
        assertEquals("unknown", HandoffRefusal.UnknownHandoff, r.m.decline(HO_ID).refusal)
    }

    @Test fun acceptRefusedWithoutLineOrAccount() {
        val r = HoRig()
        for (id in 1..4) r.call(id, CallState.Active)
        r.observe(r.targetRec(HandoffState.Offered))
        assertEquals("no line: refused before claiming", HandoffRefusal.NoLine, r.m.accept(r.store, HO_ID, r.inputs).refusal)
        assertEquals("still ringing (decline remains possible)", HandoffTargetPhase.Incoming, r.incoming().phase)
        val r2 = HoRig()
        r2.observe(r2.targetRec(HandoffState.Offered).copy(accountId = "acc_99999999999999999999999999999999"))
        assertEquals("unlinked account", HandoffRefusal.NoAccount, r2.m.accept(r2.store, HO_ID, r2.inputs).refusal)
        // Links unknown when the listing arrived, known at accept: resolved then.
        val r3 = HoRig()
        r3.take(r3.m.observe(r3.store, listOf(r3.targetRec(HandoffState.Offered)), HO_SELF, null))
        assertNull("unresolved", r3.incoming().profile)
        assertTrue("resolved at accept", r3.m.accept(r3.store, HO_ID, r3.inputs).isOk)
        // The account need not be registered: the takeover call is placed on it anyway.
        assertEquals(HandoffRefusal.UnknownHandoff, r3.m.accept(r3.store, "hof_00000000000000000000000000000000", r3.inputs).refusal)
    }

    @Test fun typesRedactPersonalData() {
        val r = HoRig()
        val offer = r.beginParked()
        r.reply(offer, HandoffReply(HandoffStatus.Ok, handoffId = HO_ID))
        r.observe(r.targetRec(HandoffState.Offered))
        val values = listOf<Any>(offer, offer.offer(), r.m, r.m.snapshot(), r.source(), r.incoming(),
            hoRecord(HandoffRole.Target, HandoffState.Offered), HandoffReply(HandoffStatus.Ok, slot = "705"),
            r.m.snapshot().partyFor(CallId(1)) ?: org.dringg.app.core.handoff.HandoffParty(HO_PARTY, "Alice", "0612345678"))
        for (v in values) {
            val text = v.toString()
            for (secret in listOf("705", "Alice", "0612345678")) assertFalse("${v.javaClass.simpleName} shows $secret: $text", text.contains(secret))
        }
    }

    @Test fun partyOfOffersTheNameAndTheUserPart() {
        assertEquals("Alice Martin" to "0612345678", HandoffModel.partyOf(HO_PARTY))
        assertEquals("" to "600", HandoffModel.partyOf("sip:600@pbx"))
        assertEquals("" to "600", HandoffModel.partyOf("<sips:600@pbx;transport=tls>"))
        assertEquals("" to "", HandoffModel.partyOf(""))
    }

    @Test fun anOfferedPromptExpiresLocallyFromExpiresIn() {
        val r = HoRig()
        r.observe(r.targetRec(HandoffState.Offered)) // expires_in 30 in the fixture
        assertEquals("expires_in + 2 s", Timestamp(r.clock.now().millis + 32_000), r.m.nextDeadline())
        r.clock.advanceSecs(20)
        r.observe(r.targetRec(HandoffState.Offered).copy(expiresIn = 10)) // a newer listing moves it
        assertEquals(Timestamp(r.clock.now().millis + 12_000), r.m.nextDeadline())
        r.clock.advanceSecs(12)
        r.reconcile()
        assertEquals("no longer available", HandoffLostReason.Expired, r.incoming().lost)
        assertTrue("stops ringing", r.m.snapshot().ringing.isEmpty())
        r.clock.advanceSecs(5)
        r.reconcile()
        assertNull("nothing left to time", r.m.nextDeadline())
    }

    @Test fun giveUpCountsFromTheOfferSent() {
        val r = HoRig()
        val offer = r.beginParked()
        val sent = r.clock.now()
        r.clock.advanceSecs(3) // a slow reply
        r.reply(offer, HandoffReply(HandoffStatus.Ok, handoffId = HO_ID))
        assertEquals(Timestamp(sent.millis + HandoffTiming.GIVE_UP_MS), r.m.nextDeadline())
    }

    @Test fun anEmptyCallerIsAnnouncedAsUnknownNotTheSlot() {
        val r = HoRig()
        val announced = ArrayList<String>()
        r.m.partyHook = object : org.dringg.app.core.handoff.HandoffPartyHook {
            override fun expect(dial: String, party: String) { announced += party }
            override fun bind(call: CallId, dial: String, party: String) = Unit
            override fun unexpect(dial: String) = Unit
        }
        r.observe(r.targetRec(HandoffState.Offered).copy(callerName = "", callerNumber = ""))
        r.reply(r.only(r.m.accept(r.store, HO_ID, r.inputs).requests, "claim"), HandoffReply(HandoffStatus.Ok, slot = "705"))
        assertEquals(listOf("\"Unknown caller\" <tel:>"), announced)
        assertEquals("Unknown caller", org.dringg.app.core.presentation.Text.remotePartyName(announced.single()))
        val (name, number) = HandoffModel.partyOf("\"Al\u200Bice\u2028\" <sip:06\u202E12@pbx>")
        assertEquals("Alice", name)
        assertEquals("0612", number)
        assertEquals(64, HandoffModel.partyOf("<sip:" + "1".repeat(80) + "@pbx>").second.length)
    }

    @Test fun aLostOfferReplyEndsOnA404Cancel() {
        val r = HoRig()
        val list = r.only(r.reply(r.beginParked(), HandoffReply(HandoffStatus.Unreachable)), "listing")
        val cancel = r.m.listed(r.store, list.seq, listOf(r.sourceRec(HandoffState.Offered))).single()
        r.reply(cancel, HandoffReply(HandoffStatus.Rejected)) // 404: the handoff is gone
        r.retrieved(HandoffRetrieveReason.OfferFailed)
    }

    /** An unconfirmed give-up or user cancel (unreachable or budget-refused): retried, never dialled before the bound. */
    @Test fun anUnconfirmedCancelWaitsForTheBlindBound() {
        for (byUser in listOf(false, true)) {
            val r = HoRig()
            r.offered()
            val started = r.clock.now()
            val cancel = if (byUser) r.only(r.m.cancel().requests, "user cancel") else {
                r.clock.advanceSecs(HandoffTiming.GIVE_UP_MS / 1000)
                r.only(r.reconcile(), "give-up cancel")
            }
            var c = cancel
            var retries = 0
            while (r.clock.now().millis - started.millis < HandoffTiming.LOST_OFFER_WAIT_MS) {
                assertEquals(0, r.reply(c, HandoffReply(HandoffStatus.Unreachable)).size)
                assertFalse("$byUser: not dialled before the bound", r.rig.engine.calls().any { it.startsWith("makeCall") })
                assertFalse("no longer user-cancellable", r.source().canCancel)
                r.clock.advanceSecs(2)
                val next = r.reconcile()
                if (next.isEmpty()) break
                c = r.only(next, "cancel again").also { assertEquals(HandoffAction.Cancel, it.action) }
                retries++
            }
            assertTrue("retried: $retries", retries >= 3)
            r.reply(c, HandoffReply(HandoffStatus.Unreachable))
            r.clock.advanceSecs(2)
            r.reconcile()
            r.retrieved(if (byUser) HandoffRetrieveReason.Cancelled else HandoffRetrieveReason.NoAnswer)
        }
        // A confirmed cancel ends it at once; a 409 follows the claimed path.
        val ok = HoRig()
        ok.offered()
        ok.reply(ok.m.cancel().requests.single(), HandoffReply(HandoffStatus.Ok, state = HandoffState.Cancelled))
        ok.retrieved(HandoffRetrieveReason.Cancelled)
    }

    /** The give-up and the blind bound count from when the offer exchange STARTED, not when it was queued. */
    @Test fun theBoundsCountFromTheExchangeStart() {
        val r = HoRig()
        val offer = r.beginParked()
        r.clock.advanceSecs(5) // waited in the client's queue
        r.m.offerStarted(offer.seq, r.clock.now())
        val started = r.clock.now()
        assertEquals(Timestamp(started.millis + HandoffTiming.GIVE_UP_MS), r.m.nextDeadline())
        r.reply(offer, HandoffReply(HandoffStatus.Unreachable))
        assertEquals("the blind bound from the start", Timestamp(started.millis + HandoffTiming.LOST_OFFER_WAIT_MS), r.m.nextDeadline())
    }
}
