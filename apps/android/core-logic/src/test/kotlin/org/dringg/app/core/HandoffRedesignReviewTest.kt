package org.dringg.app.core

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import org.dringg.app.core.handoff.HandoffAction
import org.dringg.app.core.handoff.HandoffEndpoints
import org.dringg.app.core.handoff.HandoffFetch
import org.dringg.app.core.handoff.HandoffGatewayClient
import org.dringg.app.core.handoff.HandoffOffer
import org.dringg.app.core.handoff.HandoffPeer
import org.dringg.app.core.handoff.HandoffRecord
import org.dringg.app.core.handoff.HandoffReply
import org.dringg.app.core.handoff.HandoffStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Independent review (2026-12-01, second pass) of the redesigned handoff client: cadence, budget, rollback. Updated to the
 * aligned budget: refreshes capped at 20 per minute, starting requests (offer, claim) at 30 in total, finishing actions
 * (cancel, complete, release, decline) counted but never refused.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class HandoffRedesignReviewTest {
    private val acc = listOf("acc_" + "3".repeat(32))
    private val hid = "hof_" + "5".repeat(32)

    private inner class Env {
        val dispatcher = StandardTestDispatcher()
        val scope = TestScope(dispatcher)
        var now = 100_000L
        var lists = 0
        var peers = 0
        var acts = 0
        var listAnswer: () -> HandoffFetch<List<HandoffRecord>> = { HandoffFetch.of(emptyList()) }
        val endpoints = object : HandoffEndpoints {
            override fun peers(accountId: String): HandoffFetch<List<HandoffPeer>> { peers++; return HandoffFetch.of(emptyList()) }
            override fun list(): HandoffFetch<List<HandoffRecord>> { lists++; return listAnswer() }
            override fun offer(offer: HandoffOffer): HandoffReply { acts++; return HandoffReply(HandoffStatus.Ok, handoffId = hid) }
            override fun act(action: HandoffAction, handoffId: String): HandoffReply { acts++; return HandoffReply(HandoffStatus.Ok) }
        }
        val client = HandoffGatewayClient(endpoints, scope, dispatcher, { now }, { })
        fun sync(rev: Long?) { client.observe(rev, acc, now); scope.testScheduler.runCurrent() }
        fun act(): HandoffStatus {
            var st: HandoffStatus? = null
            client.act(HandoffAction.Complete, hid) { st = it.status }
            scope.testScheduler.runCurrent()
            return st!!
        }
    }

    /** handoff_revision moving on every 1 s sync: listings are capped at 20 per sliding minute. */
    @Test fun aHandoffRevisionMovingEverySecondCostsAtMost20ListingsPerMinute() {
        val e = Env()
        repeat(120) { e.sync(it.toLong()); e.now += 1_000 }
        assertTrue("<= 20 per minute over 2 minutes: ${e.lists}", e.lists <= 40)
        assertTrue("but it does list: ${e.lists}", e.lists >= 36)
        assertEquals(0, e.peers)
    }

    /**
     * Refreshes stop at 20; finishing actions always go through (counted); a starting request past 30 in total is answered
     * Unreachable WITHOUT a request.
     */
    @Test fun startingRequestsPastTheBudgetAreAnsweredUnreachableUnsent() {
        val e = Env()
        repeat(30) { e.sync(it.toLong()); e.now += 100 } // 3 s: 20 listings, then refused
        assertEquals(20, e.lists)
        val finishing = (1..12).map { e.act() }
        assertTrue("finishing actions are never refused", finishing.all { it == HandoffStatus.Ok })
        assertEquals(12, e.acts)
        var claim: HandoffStatus? = null
        e.client.act(HandoffAction.Claim, hid) { claim = it.status }
        e.scope.testScheduler.runCurrent()
        assertEquals("a claim past 30: refused", HandoffStatus.Unreachable, claim)
        assertEquals("and not sent", 12, e.acts)
        assertEquals(32, e.client.requestsInLastMinute())
    }

    /** Retry-After on 429 is honoured even when the handoff revision keeps moving. */
    @Test fun retryAfterIsHonoured() {
        val e = Env()
        e.listAnswer = { HandoffFetch(null, retryAfterMillis = 30_000) }
        repeat(29) { e.sync(it.toLong()); e.now += 1_000 }
        assertEquals("one attempt inside the 30 s Retry-After", 1, e.lists)
        e.listAnswer = { HandoffFetch.of(emptyList()) }
        repeat(3) { e.sync(100L + it); e.now += 1_000 }
        assertEquals("first retry at 30 s, then one per moved revision", 3, e.lists)
    }

    /** Rollback: syncs stop carrying handoff_revision: feature hidden, no refresh, but actions are NOT gated. */
    @Test fun rollbackStopsRefreshesButLetsActionsThrough() {
        val e = Env()
        e.sync(5)
        assertTrue(e.client.supported)
        repeat(60) { e.sync(null); e.now += 1_000 }
        assertFalse(e.client.supported)
        assertEquals(1, e.lists)
        var peers: List<HandoffPeer>? = emptyList()
        e.client.fetchPeers(acc[0]) { peers = it }
        e.scope.testScheduler.runCurrent()
        assertEquals(null, peers)
        assertEquals(0, e.peers)
        assertEquals("in-flight actions still reach the (old) gateway", HandoffStatus.Ok, e.act())
    }

    /** A restored gateway DB moving handoff_revision BACKWARDS still triggers a listing (compared with !=). */
    @Test fun aBackwardsHandoffRevisionIsListed() {
        val e = Env()
        e.sync(50); e.now += 1_000
        e.sync(7)
        assertEquals(2, e.lists)
    }
}
