package org.dringg.app.core

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import org.dringg.app.core.handoff.HandoffAction
import org.dringg.app.core.handoff.HandoffDevice
import org.dringg.app.core.handoff.HandoffEndpoints
import org.dringg.app.core.handoff.HandoffFetch
import org.dringg.app.core.handoff.HandoffGatewayClient
import org.dringg.app.core.handoff.HandoffObservation
import org.dringg.app.core.handoff.HandoffOffer
import org.dringg.app.core.handoff.HandoffPeer
import org.dringg.app.core.handoff.HandoffRecord
import org.dringg.app.core.handoff.HandoffReply
import org.dringg.app.core.handoff.HandoffRole
import org.dringg.app.core.handoff.HandoffState
import org.dringg.app.core.handoff.HandoffStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The handoff client under the gateway's handoff contract: capability, cadence, backoff, budget, lanes, stop. */
@OptIn(ExperimentalCoroutinesApi::class)
class HandoffGatewayClientTest {
    private val acc3 = "acc_" + "3".repeat(32)
    private val acc4 = "acc_" + "4".repeat(32)
    private val hid = "hof_" + "5".repeat(32)

    inner class Env {
        val dispatcher = StandardTestDispatcher()
        val scope = TestScope(dispatcher)
        var now = 100_000L
        var lists = 0
        val peersAsked = ArrayList<String>()
        var listAnswer: HandoffFetch<List<HandoffRecord>> = HandoffFetch.of(listOf(HandoffRecord(hid, acc3, HandoffRole.Target, HandoffState.Offered,
            HandoffDevice("ins_" + "2".repeat(32), "Phone", "mobile"), "Alice Martin", "0612345678", null, 30)))
        var peersAnswer: HandoffFetch<List<HandoffPeer>> = HandoffFetch.of(listOf(HandoffPeer(HandoffDevice("ins_" + "2".repeat(32), "Phone", "mobile"), true)))
        val sent = ArrayList<String>()
        val got = ArrayList<HandoffObservation>()
        var supportChanges = 0
        val endpoints = object : HandoffEndpoints {
            override fun peers(accountId: String): HandoffFetch<List<HandoffPeer>> { peersAsked += accountId; return peersAnswer }
            override fun list(): HandoffFetch<List<HandoffRecord>> { lists++; return listAnswer }
            override fun offer(offer: HandoffOffer): HandoffReply { sent += "offer"; return HandoffReply(HandoffStatus.Ok, handoffId = hid) }
            override fun act(action: HandoffAction, handoffId: String): HandoffReply { sent += action.path; return HandoffReply(HandoffStatus.Ok) }
        }
        val client = HandoffGatewayClient(endpoints, scope, dispatcher, { now }, { got += it }, { supportChanges++ })

        fun requests() = lists + peersAsked.size + sent.size
        fun observe(rev: Long?, accounts: List<String> = listOf(acc3, acc4)) {
            client.observe(rev, accounts, now)
            scope.testScheduler.runCurrent()
        }
        fun peers(account: String = acc3): List<HandoffPeer>? {
            var out: List<HandoffPeer>? = null
            client.fetchPeers(account) { out = it }
            scope.testScheduler.runCurrent()
            return out
        }
    }

    @Test fun noHandoffRequestWithoutCapabilityOrLinkedAccount() {
        val e = Env()
        repeat(120) { e.observe(null); e.now += 1_000 }
        assertEquals("a gateway without handoff_revision gets no handoff request", 0, e.requests())
        assertFalse(e.client.supported)
        assertNull("no peers either", e.peers())
        repeat(60) { e.observe(it.toLong(), accounts = emptyList()); e.now += 1_000 }
        assertEquals("no linked account: nothing", 0, e.requests())
        e.observe(5)
        assertTrue(e.client.supported)
        assertEquals("support seen: one listing", 1, e.lists)
        e.observe(null)
        assertFalse("re-evaluated on each sync", e.client.supported)
        assertTrue(e.supportChanges >= 2)
    }

    @Test fun listingOnlyWhenTheHandoffRevisionMoves() {
        val e = Env()
        e.observe(7)
        assertEquals(1, e.lists)
        assertEquals("never in the background", 0, e.peersAsked.size)
        assertEquals("Alice Martin", e.got.single().handoffs.single().callerName)
        repeat(30) { e.now += 1_000; e.observe(7) }
        assertEquals("same handoff revision: nothing", 1, e.lists)
        e.observe(8)
        assertEquals(2, e.lists)
        assertEquals(2, e.got.size)
    }

    @Test fun failuresBackOffWhateverTheRevisionDoes() {
        val e = Env()
        e.listAnswer = HandoffFetch.failed()
        val at = ArrayList<Long>()
        var rev = 1L
        repeat(130) {
            val before = e.lists
            e.observe(rev++) // a moving revision does not bypass the backoff
            if (e.lists > before) at += e.now
            e.now += 1_000
        }
        val gaps = at.zipWithNext { a, b -> (b - a) / 1_000 }
        assertEquals("2, 4, 8, 16, 32, 60, 60 … s", listOf(2L, 4L, 8L, 16L, 32L, 60L), gaps.take(6))
        // 429 Retry-After is honoured when longer than the backoff
        val r = Env()
        r.listAnswer = HandoffFetch(null, retryAfterMillis = 30_000)
        r.observe(1)
        repeat(29) { r.now += 1_000; r.observe(it + 2L) }
        assertEquals("waits Retry-After", 1, r.lists)
        r.now += 1_000
        r.observe(100)
        assertEquals(2, r.lists)
        // 404: unsupported, nothing for 15 minutes, then it tries again
        val u = Env()
        u.listAnswer = HandoffFetch(null, unsupported = true)
        u.observe(1)
        assertFalse(u.client.supported)
        repeat(899) { u.now += 1_000; u.observe(it + 2L) }
        assertNull(u.peers())
        assertEquals("one request in 15 minutes", 1, u.requests())
        u.now += 1_000
        u.listAnswer = HandoffFetch.of(emptyList())
        u.observe(2_000)
        assertTrue(u.client.supported)
        assertEquals(2, u.lists)
    }

    @Test fun peersOnDemandAtMostEveryFiveSeconds() {
        val e = Env()
        e.observe(1)
        assertEquals(1, e.peers()!!.size)
        e.now += 4_000
        assertNull("spaced 5 s per account", e.peers())
        assertTrue("another account is its own", e.peers(acc4) != null)
        e.now += 1_000
        assertEquals(1, e.peers()!!.size)
        assertEquals(listOf(acc3, acc4, acc3), e.peersAsked)
        assertNull("an account not linked here", e.peers("acc_" + "9".repeat(32)))
        e.peersAnswer = HandoffFetch(null, unsupported = true)
        e.now += 5_000
        assertNull("a 404 on peers: the sheet's failure state", e.peers())
        assertTrue("not a 15-minute pause", e.client.supported)
        e.now += 2_000
        e.peersAnswer = HandoffFetch.of(emptyList())
        e.now += 3_000
        assertEquals("fetched again after the ordinary backoff", 0, e.peers()!!.size)
    }

    /** One hour of syncs (one a second) with the handoff revision changing every second. */
    @Test fun aHardBudgetWhateverTheRevisionDoes() {
        val e = Env()
        val perMinute = IntArray(60)
        var syncs = 0
        for (sec in 0 until 3_600) {
            val before = e.requests()
            e.observe(sec.toLong())
            syncs++ // observe never blocks: the sync loop is unaffected
            if (sec % 10 == 0) { e.client.act(HandoffAction.Decline, hid) {}; e.scope.testScheduler.runCurrent() }
            perMinute[sec / 60] += e.requests() - before
            assertTrue("never more than 30 in a sliding minute", e.client.requestsInLastMinute() <= HandoffGatewayClient.BUDGET_PER_MINUTE)
            e.now += 1_000
        }
        assertEquals(3_600, syncs)
        assertTrue("at most 30 per minute: ${perMinute.max()}", perMinute.all { it <= HandoffGatewayClient.BUDGET_PER_MINUTE })
        assertEquals("listings use 20 per minute", HandoffGatewayClient.REFRESH_BUDGET_PER_MINUTE * 60, e.lists)
        assertEquals("every action still went through", 360, e.sent.size)
        // Idle: nothing at all.
        val idle = Env()
        idle.observe(1)
        repeat(3_600) { idle.now += 1_000; idle.observe(1) }
        assertEquals("one listing at start, then nothing for an hour", 1, idle.requests())
    }

    @Test fun requestsRunOnTheWorkerAndAreRefusedLocallyOrAfterStop() {
        val e = Env()
        val replies = ArrayList<HandoffReply>()
        e.client.offer(HandoffOffer(acc3, listOf("ins_" + "2".repeat(32)), "705", "Alice", "0612")) { replies += it }
        assertEquals("delivered on the worker, not at once", 0, replies.size)
        e.scope.testScheduler.runCurrent()
        assertEquals(HandoffStatus.Ok, replies.single().status)
        e.client.offer(HandoffOffer(acc3, listOf("ins_" + "2".repeat(32)), "70 5", "", "")) { replies += it }
        assertEquals("invalid slot refused locally", HandoffStatus.Rejected, replies.last().status)
        e.client.act(HandoffAction.Claim, "hof_nope") { replies += it }
        assertEquals("malformed id refused locally", HandoffStatus.Rejected, replies.last().status)
        for (a in HandoffAction.entries) e.client.act(a, hid) { replies += it }
        e.scope.testScheduler.runCurrent()
        assertEquals(listOf("offer", "claim", "complete", "release", "decline", "cancel"), e.sent)
        // Stop: queued and later requests are answered at once, deterministically; nothing more is sent.
        val queued = ArrayList<HandoffReply>()
        e.client.act(HandoffAction.Claim, hid) { queued += it }
        e.client.stop()
        assertEquals("a job queued before stop is answered", HandoffStatus.Unreachable, queued.single().status)
        e.client.act(HandoffAction.Claim, hid) { queued += it }
        assertEquals("a job after stop is answered at once", 2, queued.size)
        var listed: List<HandoffRecord>? = emptyList()
        e.client.fetchList { listed = it }
        assertNull(listed)
        e.scope.testScheduler.runCurrent()
        assertEquals(6, e.sent.size)
        e.observe(99)
        assertEquals("no listing after stop", 0, e.lists)
    }

    @Test fun actionsNeverWaitBehindARefresh() {
        // Real threads: a listing that hangs (slow gateway) must not hold a claim back; actions keep their order.
        val listing = java.util.concurrent.CountDownLatch(1)
        val inList = java.util.concurrent.CountDownLatch(1)
        val order = java.util.Collections.synchronizedList(ArrayList<String>())
        val endpoints = object : HandoffEndpoints {
            override fun peers(accountId: String) = HandoffFetch.of(emptyList<HandoffPeer>())
            override fun list(): HandoffFetch<List<HandoffRecord>> { inList.countDown(); listing.await(); return HandoffFetch.of(emptyList()) }
            override fun offer(offer: HandoffOffer) = HandoffReply(HandoffStatus.Ok, handoffId = hid)
            override fun act(action: HandoffAction, handoffId: String): HandoffReply { order += action.path; return HandoffReply(HandoffStatus.Ok, slot = "705") }
        }
        val actions = java.util.concurrent.Executors.newSingleThreadExecutor()
        val refreshes = java.util.concurrent.Executors.newSingleThreadExecutor()
        val scope = kotlinx.coroutines.CoroutineScope(kotlinx.coroutines.SupervisorJob())
        val client = HandoffGatewayClient(endpoints, scope, actions.asCoroutineDispatcher(), { 0L }, {}, {}, refreshes.asCoroutineDispatcher())
        try {
            client.observe(1, listOf(acc3), 0)
            assertTrue("the refresh is running", inList.await(5, java.util.concurrent.TimeUnit.SECONDS))
            val done = java.util.concurrent.CountDownLatch(3)
            for (a in listOf(HandoffAction.Claim, HandoffAction.Complete, HandoffAction.Release)) client.act(a, hid) { done.countDown() }
            assertTrue("actions answered while the listing still hangs", done.await(5, java.util.concurrent.TimeUnit.SECONDS))
            assertEquals("in order", listOf("claim", "complete", "release"), order.toList())
        } finally {
            listing.countDown()
            client.stop()
            actions.shutdown()
            refreshes.shutdown()
        }
    }

    /** Starting requests (offer, claim) and refreshes are budget-gated; finishing actions never are. */
    @Test fun finishingActionsAreNeverRefusedByTheBudget() {
        val e = Env()
        val replies = ArrayList<HandoffReply>()
        repeat(HandoffGatewayClient.BUDGET_PER_MINUTE) { e.client.act(HandoffAction.Claim, hid) { replies += it }; e.scope.testScheduler.runCurrent() }
        assertTrue("the budget is spent", replies.all { it.status == HandoffStatus.Ok })
        e.client.act(HandoffAction.Claim, hid) { replies += it }
        var started = false
        e.client.offer(HandoffOffer(acc3, listOf("ins_" + "2".repeat(32)), "705", "", ""), { started = true }) { replies += it }
        e.scope.testScheduler.runCurrent()
        assertEquals("claim refused", HandoffStatus.Unreachable, replies[replies.size - 2].status)
        assertEquals("offer refused", HandoffStatus.Unreachable, replies.last().status)
        assertFalse("a refused offer never started", started)
        for (a in listOf(HandoffAction.Cancel, HandoffAction.Complete, HandoffAction.Release, HandoffAction.Decline)) {
            e.client.act(a, hid) { replies += it }
            e.scope.testScheduler.runCurrent()
            assertEquals("$a goes through", HandoffStatus.Ok, replies.last().status)
        }
        assertEquals(listOf("cancel", "complete", "release", "decline"), e.sent.takeLast(4))
        // An offer that runs reports its start first.
        val f = Env()
        val order = ArrayList<String>()
        f.client.offer(HandoffOffer(acc3, listOf("ins_" + "2".repeat(32)), "705", "", ""), { order += "started" }) { order += "reply" }
        f.scope.testScheduler.runCurrent()
        assertEquals(listOf("started", "reply"), order)
    }
}
