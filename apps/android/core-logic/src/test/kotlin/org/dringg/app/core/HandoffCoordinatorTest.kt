package org.dringg.app.core

import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.ContactAvailability
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.TransferState
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.handoff.HandoffAction
import org.dringg.app.core.handoff.HandoffCoordinator
import org.dringg.app.core.handoff.HandoffGateway
import org.dringg.app.core.handoff.HandoffGatewayView
import org.dringg.app.core.handoff.HandoffObservation
import org.dringg.app.core.handoff.HandoffOffer
import org.dringg.app.core.handoff.HandoffPrefs
import org.dringg.app.core.handoff.HandoffRefusal
import org.dringg.app.core.handoff.HandoffReply
import org.dringg.app.core.handoff.HandoffRetrieveReason
import org.dringg.app.core.handoff.HandoffSourcePhase
import org.dringg.app.core.handoff.HandoffState
import org.dringg.app.core.handoff.HandoffStatus
import org.dringg.app.core.handoff.HandoffTargetPhase
import org.dringg.app.core.handoff.HandoffTimer
import org.dringg.app.core.handoff.HandoffTiming
import org.dringg.app.core.handoff.ParkSettings
import org.dringg.app.core.intents.IntentResult
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The glue over the real store and FakeEngine: a FIFO stand-in for the intent queue, a manual timer, a recording gateway. */
class HandoffCoordinatorTest {
    private class Env {
        val ho = HoRig()
        val jobs = ArrayDeque<() -> Unit>()
        var closedQueue = false
        var peerFetches = 0
        val timers = ArrayList<Pair<Long, () -> Unit>>()
        val logs = ArrayList<String>()
        val offers = ArrayList<Pair<HandoffOffer, (HandoffReply) -> Unit>>()
        val acts = ArrayList<Triple<HandoffAction, String, (HandoffReply) -> Unit>>()
        val lists = ArrayList<(List<org.dringg.app.core.handoff.HandoffRecord>?) -> Unit>()
        val prefs = HandoffPrefs(ho.rig.prefs, ho.store.identity)
        val c = HandoffCoordinator(ho.store, { if (closedQueue) false else { jobs.addLast(it); true } }, HandoffTimer { d, a -> val e = d to a; timers += e; { timers.remove(e) } },
            prefs, { logs += it }) { n -> minOf(4, n - 1) }

        init {
            prefs.setPark(Uuid.of(1), ParkSettings("8{slot}", "701-720"))
            c.gateway = object : HandoffGateway {
                override fun offer(offer: HandoffOffer, started: () -> Unit, done: (HandoffReply) -> Unit) { started(); offers += offer to done }
                override fun act(action: HandoffAction, handoffId: String, done: (HandoffReply) -> Unit) { acts += Triple(action, handoffId, done) }
                override fun list(done: (List<org.dringg.app.core.handoff.HandoffRecord>?) -> Unit) { lists += done }
                override fun peers(accountId: String, done: (List<org.dringg.app.core.handoff.HandoffPeer>?) -> Unit) { peerFetches++; done(ho.inputs.peers[accountId]) }
                override fun view() = HandoffGatewayView(true, HO_SELF, ho.inputs.links, supported)
            }
        }

        var supported = true
        fun drain() { while (jobs.isNotEmpty()) jobs.removeFirst()() }
        fun fireTimer() { val t = timers.removeAt(0); t.second(); drain() }
        fun observe(vararg recs: org.dringg.app.core.handoff.HandoffRecord) { c.observe(HandoffObservation(1, recs.toList())); drain() }
    }

    @Test fun sourceFlowThroughTheQueueAndTheGateway() {
        val e = Env()
        e.ho.call(1, CallState.Active)
        val av = e.c.availability(e.ho.store.state, CallId(1))
        assertTrue("available from the saved settings and the gateway view", av.available)
        var outcome: org.dringg.app.core.handoff.HandoffOutcome? = null
        e.c.fetchPeers(CallId(1))
        e.c.begin(CallId(1), listOf(HO_PEER)) { outcome = it }
        assertNull("nothing runs before the queue", outcome)
        e.drain()
        assertTrue(outcome!!.isOk)
        assertEquals(HandoffSourcePhase.Parking, e.c.snapshot.value.source?.phase)
        assertEquals("the parked call: its transfer is in flight", HandoffRefusal.TransferInProgress, e.c.availability(e.ho.store.state, CallId(1)).reason)
        e.ho.call(2, CallState.Active)
        assertEquals("another call: busy while moving", HandoffRefusal.Busy, e.c.availability(e.ho.store.state, CallId(2)).reason)
        assertNull("the parked call shows no transfer progress", e.c.display(e.ho.store.state).calls[CallId(1)]?.transfer)
        assertNotNull("the core's state still has it", e.ho.store.state.calls[CallId(1)]?.transfer)
        e.ho.transfer(1, TransferState.Succeeded)
        e.ho.call(1, CallState.Ended)
        e.drain()
        val (offer, reply) = e.offers.single()
        assertEquals("705", offer.slot)
        assertNull("the parked call's card goes", e.ho.store.state.calls[CallId(1)])
        reply(HandoffReply(HandoffStatus.Ok, handoffId = HO_ID))
        e.drain()
        assertTrue(e.c.snapshot.value.source!!.canCancel)
        assertTrue("the give-up deadline is armed", e.timers.isNotEmpty())
        e.observe(e.ho.sourceRec(HandoffState.Claimed))
        e.observe(e.ho.sourceRec(HandoffState.Completed))
        assertEquals(HandoffSourcePhase.Taken, e.c.snapshot.value.source?.phase)
        e.ho.clock.advanceSecs(5)
        e.fireTimer()
        assertNull("gone after the linger", e.c.snapshot.value.source)
        for (line in e.logs) for (secret in listOf("705", "Alice", "0612345678")) assertFalse("log shows $secret: $line", line.contains(secret))
        assertTrue(e.logs.any { it.contains("phase Taken") })
    }

    @Test fun timerRetrievesAndTheRetrieveCallShowsTheOriginalParty() {
        val e = Env()
        e.ho.call(1, CallState.Active)
        e.c.fetchPeers(CallId(1))
        e.c.begin(CallId(1), listOf(HO_PEER))
        e.drain()
        e.ho.transfer(1, TransferState.Succeeded)
        e.ho.call(1, CallState.Ended)
        e.drain()
        e.offers.single().second(HandoffReply(HandoffStatus.Ok, handoffId = HO_ID))
        e.drain()
        e.ho.clock.advanceSecs(35)
        e.fireTimer()
        val (action, _, done) = e.acts.single()
        assertEquals("withdrawn first", HandoffAction.Cancel, action)
        done(HandoffReply(HandoffStatus.Ok, state = HandoffState.Cancelled))
        e.drain()
        val src = e.c.snapshot.value.source!!
        assertEquals(HandoffRetrieveReason.NoAnswer, src.retrieve)
        val id = src.retrieveCall!!
        e.ho.call(id.raw, CallState.Active)
        e.drain()
        assertEquals("the screens show the original party, not the slot", HO_PARTY, e.c.display(e.ho.store.state).calls[id]?.remoteUri)
        e.ho.clock.advanceSecs(10)
        e.fireTimer()
        e.ho.clock.advanceSecs(10)
        while (e.timers.isNotEmpty()) e.fireTimer()
        assertNull("the handoff is gone", e.c.snapshot.value.source)
        assertEquals("the party outlives it", HO_PARTY, e.c.display(e.ho.store.state).calls[id]?.remoteUri)
    }

    @Test fun noGatewayRetrievesAtOnce() {
        val e = Env()
        e.ho.call(1, CallState.Active)
        e.c.fetchPeers(CallId(1))
        e.c.begin(CallId(1), listOf(HO_PEER))
        e.drain()
        e.c.gateway = null
        e.ho.transfer(1, TransferState.Succeeded)
        e.ho.call(1, CallState.Ended)
        e.drain()
        assertNull("a lost offer reply is not dialled at once", e.c.snapshot.value.source?.retrieveCall)
        e.ho.clock.advanceSecs(HandoffTiming.LOST_OFFER_WAIT_MS / 1000)
        while (e.timers.isNotEmpty() && e.c.snapshot.value.source?.retrieveCall == null) e.fireTimer()
        assertEquals("34 s after the offer was sent", HandoffRetrieveReason.OfferFailed, e.c.snapshot.value.source?.retrieve)
        assertEquals("an unknown call is not active", HandoffRefusal.CallNotActive, e.c.availability(e.ho.store.state, CallId(99)).reason)
    }

    @Test fun targetRingsClaimsAndConnects() {
        val e = Env()
        e.observe(e.ho.targetRec(HandoffState.Offered))
        assertEquals("rings", 1, e.c.snapshot.value.ringing.size)
        e.c.accept(HO_ID)
        e.drain()
        val (action, id, done) = e.acts.single()
        assertEquals(HandoffAction.Claim, action)
        assertEquals(HO_ID, id)
        assertTrue("no longer ringing", e.c.snapshot.value.ringing.isEmpty())
        done(HandoffReply(HandoffStatus.Ok, slot = "705"))
        e.drain()
        val inc = e.c.snapshot.value.incoming.single()
        assertEquals(HandoffTargetPhase.Connecting, inc.phase)
        val call = inc.call!!
        e.ho.call(call.raw, CallState.Active)
        e.drain()
        assertEquals("not before the empty-slot window", HandoffAction.Claim, e.acts.last().first)
        e.ho.clock.advanceSecs(2)
        e.timers.clear()
        e.c.observe(HandoffObservation(2, listOf(e.ho.targetRec(HandoffState.Claimed, HO_SELF))))
        e.drain()
        e.ho.rig.send(Event.CallMedia(call, org.dringg.app.core.domain.MediaState.Active, true, "opus"))
        e.drain()
        assertEquals(HandoffAction.Complete, e.acts.last().first)
        assertEquals("\"Alice Martin\" <tel:0612345678>", e.c.display(e.ho.store.state).calls[call]?.remoteUri)
        // A declined prompt is gone at once.
        val e2 = Env()
        e2.observe(e2.ho.targetRec(HandoffState.Offered))
        e2.c.decline(HO_ID)
        e2.drain()
        assertEquals(HandoffAction.Decline, e2.acts.single().first)
        assertTrue(e2.c.snapshot.value.incoming.isEmpty())
    }

    @Test fun pickupDialsTheCodeAndShowsTheContact() {
        val e = Env()
        e.prefs.setPickupCode(Uuid.of(1), "**")
        registered(e.ho.rig, e.ho.account.raw)
        var result: IntentResult<CallId>? = null
        e.c.pickUp("Alice Martin", "sip:1001@pbx", e.ho.account, ContactAvailability.Ringing) { result = it }
        e.drain()
        val id = result!!.getOrNull()!!
        assertTrue("the code then the extension", "makeCall:${e.ho.account.raw}:**1001" in e.ho.rig.engine.calls())
        e.ho.rig.send(Event.CallStateChanged(id, e.ho.account, CallState.Ringing, org.dringg.app.core.domain.CallDirection.Outgoing, "sip:**1001@pbx", 180, ""))
        assertEquals("\"Picked up from Alice Martin\" <tel:1001>", e.c.display(e.ho.store.state).calls[id]?.remoteUri)
        // Checked again at press time: a contact no longer ringing places nothing.
        var refused: IntentResult<CallId>? = IntentResult.Ok(CallId(0))
        e.c.pickUp("Bob", "1002", e.ho.account, ContactAvailability.Available) { refused = it }
        e.drain()
        assertNull(refused)
        assertFalse(e.ho.rig.engine.calls().any { it.endsWith(":**1002") })
        // Not registered: nothing either.
        e.ho.rig.send(Event.Registration(e.ho.account, RegistrationState.Failed, 403, ""))
        e.c.pickUp("Bob", "1002", e.ho.account, ContactAvailability.Ringing) { refused = it }
        e.drain()
        assertNull(refused)
    }

    @Test fun closeStopsEverything() {
        val e = Env()
        e.observe(e.ho.targetRec(HandoffState.Offered))
        e.c.close()
        e.drain()
        e.c.accept(HO_ID)
        e.drain()
        assertTrue("nothing runs after close", e.acts.isEmpty())
    }

    @Test fun aLostOfferReplyFetchesTheListingBeforeRetrieving() {
        val e = Env()
        e.ho.call(1, CallState.Active)
        e.c.fetchPeers(CallId(1))
        e.c.begin(CallId(1), listOf(HO_PEER))
        e.drain()
        e.ho.transfer(1, TransferState.Succeeded)
        e.ho.call(1, CallState.Ended)
        e.drain()
        e.offers.single().second(HandoffReply(HandoffStatus.Unreachable))
        e.drain()
        assertEquals("the listing is asked for", 1, e.lists.size)
        assertFalse(e.ho.rig.engine.calls().any { it.startsWith("makeCall") })
        e.lists.single()(listOf(e.ho.sourceRec(HandoffState.Offered)))
        e.drain()
        val (action, id, done) = e.acts.single()
        assertEquals(HandoffAction.Cancel, action)
        assertEquals(HO_ID, id)
        done(HandoffReply(HandoffStatus.Ok, state = HandoffState.Cancelled))
        e.drain()
        assertEquals(HandoffRetrieveReason.OfferFailed, e.c.snapshot.value.source?.retrieve)
    }

    @Test fun noTimerIsRearmedOnAPastDeadlineWithoutProgress() {
        // A user cancel in flight while the give-up deadline passes: nothing can progress until the reply arrives.
        val e = Env()
        e.ho.call(1, CallState.Active)
        e.c.fetchPeers(CallId(1))
        e.c.begin(CallId(1), listOf(HO_PEER))
        e.drain()
        e.ho.transfer(1, TransferState.Succeeded)
        e.ho.call(1, CallState.Ended)
        e.drain()
        e.offers.single().second(HandoffReply(HandoffStatus.Ok, handoffId = HO_ID))
        e.drain()
        e.c.cancel()
        e.drain()
        e.ho.clock.advanceSecs(30)
        e.fireTimer()
        assertTrue("not re-armed: ${e.timers.size}", e.timers.isEmpty())
        e.acts.single().third(HandoffReply(HandoffStatus.Ok, state = HandoffState.Cancelled))
        e.drain()
        assertEquals("the reply makes progress", HandoffSourcePhase.Retrieving, e.c.snapshot.value.source?.phase)
        assertTrue("armed again with progress", e.timers.isNotEmpty())
    }

    @Test fun theRetrieveCallShowsThePartyFromItsFirstAppearance() {
        val e = Env()
        val seen = ArrayList<String?>()
        e.ho.store.observe(org.dringg.app.core.intents.Subscriber { _, new ->
            new.calls[CallId(10)]?.let { seen += e.c.display(new).calls[CallId(10)]?.remoteUri }
        })
        // The core reports the new call before makeCall returns its id.
        e.ho.rig.engine.setEventsBeforeMakeCallReturns(listOf(Event.CallStateChanged(CallId(10), e.ho.account, CallState.Dialing,
            org.dringg.app.core.domain.CallDirection.Outgoing, "sip:705@pbx", 0, "")))
        e.ho.call(1, CallState.Active)
        e.c.fetchPeers(CallId(1))
        e.c.begin(CallId(1), listOf(HO_PEER))
        e.drain()
        e.ho.transfer(1, TransferState.Succeeded)
        e.ho.call(1, CallState.Ended)
        e.drain()
        e.offers.single().second(HandoffReply(HandoffStatus.Rejected))
        e.drain()
        assertTrue(seen.isNotEmpty())
        assertTrue("never the slot: $seen", seen.all { it == HO_PARTY })
    }

    @Test fun aLiveHandoffKeepsTheAppBusyAndItsAccountAnswerable() {
        val e = Env()
        assertFalse(e.c.holdsCall)
        e.ho.call(1, CallState.Active)
        e.c.fetchPeers(CallId(1))
        e.c.begin(CallId(1), listOf(HO_PEER))
        e.drain()
        e.ho.transfer(1, TransferState.Succeeded)
        e.ho.call(1, CallState.Ended)
        e.drain()
        assertTrue("no live call, but a parked one", e.ho.store.state.liveCalls.isEmpty() && e.c.holdsCall)
        assertEquals(Uuid.of(1), e.c.liveSourceProfile())
        val t = Env()
        t.observe(t.ho.targetRec(HandoffState.Offered))
        assertFalse("ringing is not holding a call", t.c.holdsCall)
        t.c.accept(HO_ID)
        t.drain()
        assertTrue("claiming holds the call", t.c.holdsCall)
    }

    private fun Env.offered(): Env {
        ho.call(1, CallState.Active)
        c.fetchPeers(CallId(1))
        c.begin(CallId(1), listOf(HO_PEER))
        drain()
        ho.transfer(1, TransferState.Succeeded)
        ho.call(1, CallState.Ended)
        drain()
        return this
    }

    @Test fun confirmedExitWithdrawsTheOfferAndDialsNothing() {
        val e = Env().offered()
        e.offers.single().second(HandoffReply(HandoffStatus.Ok, handoffId = HO_ID))
        e.drain()
        var exited = false
        e.c.prepareExit { exited = true }
        e.drain()
        val (action, id, done) = e.acts.single()
        assertEquals(HandoffAction.Cancel, action)
        assertEquals(HO_ID, id)
        assertFalse("waits for the answer (bounded by the caller)", exited)
        done(HandoffReply(HandoffStatus.Ok, state = HandoffState.Cancelled))
        e.drain()
        assertTrue(exited)
        assertFalse("nothing dialled while leaving", e.ho.rig.engine.calls().any { it.startsWith("makeCall") })
        e.c.close()
        e.drain()
        assertFalse(e.ho.rig.engine.calls().any { it.startsWith("makeCall") })
    }

    @Test fun anExitRefusedResumesTheHandoffAndTheFallbackRetrieve() {
        val e = Env().offered()
        e.offers.single().second(HandoffReply(HandoffStatus.Ok, handoffId = HO_ID))
        e.drain()
        var exited = false
        e.c.prepareExit { exited = true }
        e.drain()
        e.acts.single().third(HandoffReply(HandoffStatus.Ok, state = HandoffState.Cancelled))
        e.drain()
        assertTrue(exited)
        assertFalse(e.ho.rig.engine.calls().any { it.startsWith("makeCall") })
        e.c.exitRefused()
        e.drain()
        assertEquals("the held cancel applies: the call comes back", HandoffSourcePhase.Retrieving, e.c.snapshot.value.source?.phase)
    }

    @Test fun exitWithAnOfferInFlightCancelsOnceItsIdIsKnown() {
        val e = Env().offered()
        var exited = false
        e.c.prepareExit { exited = true }
        e.drain()
        assertTrue("nothing to cancel yet", e.acts.isEmpty())
        assertFalse(exited)
        e.offers.single().second(HandoffReply(HandoffStatus.Ok, handoffId = HO_ID))
        e.drain()
        assertEquals("cancelled as soon as the id is known", HandoffAction.Cancel, e.acts.single().first)
        e.acts.single().third(HandoffReply(HandoffStatus.Conflict)) // claimed meanwhile: fine
        e.drain()
        assertTrue(exited)
    }

    @Test fun aDeclinedConfirmationChangesNothing() {
        // The confirmation is shown by the screen; until it is confirmed the coordinator is untouched.
        val e = Env().offered()
        e.offers.single().second(HandoffReply(HandoffStatus.Ok, handoffId = HO_ID))
        e.drain()
        e.ho.clock.advanceSecs(HandoffTiming.GIVE_UP_MS / 1000)
        e.fireTimer()
        assertEquals("the give-up runs as usual", HandoffAction.Cancel, e.acts.single().first)
    }

    @Test fun everyIntentIsAnsweredOnceClosed() {
        val e = Env()
        e.c.close()
        e.drain()
        var out: org.dringg.app.core.handoff.HandoffOutcome? = null
        e.c.accept(HO_ID) { out = it }
        assertEquals("refused at once", HandoffRefusal.Unsupported, out?.refusal)
        var exited = false
        e.c.prepareExit { exited = true }
        assertTrue(exited)
        val e2 = Env()
        e2.closedQueue = true
        var out2: org.dringg.app.core.handoff.HandoffOutcome? = null
        e2.c.decline(HO_ID) { out2 = it }
        assertNotNull("a closed queue answers at once", out2)
        var picked: IntentResult<CallId>? = IntentResult.Ok(CallId(0))
        e2.c.pickUp("A", "1001", e2.ho.account, ContactAvailability.Ringing) { picked = it }
        assertNull(picked)
    }

    @Test fun theControlIgnoresDevicesAndAnUnsupportedGatewayHidesIt() {
        val e = Env()
        e.ho.call(1, CallState.Active)
        assertTrue("available before any device fetch", e.c.availability(e.ho.store.state, CallId(1)).available)
        assertEquals(0, e.peerFetches)
        var o: org.dringg.app.core.handoff.HandoffOutcome? = null
        e.c.begin(CallId(1), listOf(HO_PEER)) { o = it }
        e.drain()
        assertEquals("a move needs the sheet's fetch", HandoffRefusal.PeersUnknown, o?.refusal)
        e.c.fetchPeers(CallId(1))
        assertEquals(1, e.peerFetches)
        e.ho.clock.advanceSecs(16)
        e.c.begin(CallId(1), listOf(HO_PEER)) { o = it }
        e.drain()
        assertEquals("older than 15 s", HandoffRefusal.PeersUnknown, o?.refusal)
        e.supported = false
        e.c.refreshInputs()
        assertEquals(HandoffRefusal.Unsupported, e.c.availability(e.ho.store.state, CallId(1)).reason)
        assertFalse(org.dringg.app.core.presentation.HandoffPresentation.moveAction(e.c.availability(e.ho.store.state, CallId(1)), e.ho.store.state).shown)
    }

    @Test fun exitDuringALostReplyRecoveryListsAndCancelsBeforeLeaving() {
        val e = Env().offered()
        e.offers.single().second(HandoffReply(HandoffStatus.Unreachable)) // the offer's reply is lost
        e.drain()
        assertEquals("the recovery asks for the listing", 1, e.lists.size)
        var exited = false
        e.c.prepareExit { exited = true }
        e.drain()
        assertEquals("Exit reads the listing itself", 2, e.lists.size)
        e.lists.last()(listOf(e.ho.sourceRec(HandoffState.Offered)))
        e.drain()
        val (action, id, done) = e.acts.single()
        assertEquals("the live offer is withdrawn", HandoffAction.Cancel, action)
        assertEquals(HO_ID, id)
        assertFalse(exited)
        done(HandoffReply(HandoffStatus.Ok, state = HandoffState.Cancelled))
        e.drain()
        assertTrue("then it leaves", exited)
        assertFalse("nothing dialled", e.ho.rig.engine.calls().any { it.startsWith("makeCall") })
        // Nothing live in the listing: it leaves at once.
        val e2 = Env().offered()
        e2.offers.single().second(HandoffReply(HandoffStatus.Unreachable))
        e2.drain()
        var exited2 = false
        e2.c.prepareExit { exited2 = true }
        e2.drain()
        e2.lists.last()(emptyList())
        e2.drain()
        assertTrue(exited2)
        assertTrue(e2.acts.isEmpty())
    }
}
