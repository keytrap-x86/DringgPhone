package org.dringg.app.core

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import org.dringg.app.core.handoff.HandoffAction
import org.dringg.app.core.handoff.HandoffEndpoints
import org.dringg.app.core.handoff.HandoffFetch
import org.dringg.app.core.handoff.HandoffGatewayClient
import org.dringg.app.core.handoff.HandoffObservation
import org.dringg.app.core.handoff.HandoffOffer
import org.dringg.app.core.handoff.HandoffPeer
import org.dringg.app.core.handoff.HandoffRecord
import org.dringg.app.core.handoff.HandoffReply
import org.dringg.app.core.handoff.HandoffStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Independent rollout review (2026-12-01), rewritten for the handoff contract: the client only talks to /v1/handoff/ endpoints when
 * the sync answers carry `handoff_revision`, lists only when that revision moves (never on the global revision), never
 * fetches peers in the background, backs off on failures whatever the revisions do and latches a 404 as "unsupported".
 */
@OptIn(ExperimentalCoroutinesApi::class)
class HandoffRolloutReviewTest {
    private val acc = listOf("acc_" + "3".repeat(32), "acc_" + "4".repeat(32))

    private inner class Gateway(val answer404: Boolean) {
        val dispatcher = StandardTestDispatcher()
        val scope = TestScope(dispatcher)
        var now = 100_000L
        var requests = 0
        var lists = 0
        var peers = 0
        val got = ArrayList<HandoffObservation>()
        val endpoints = object : HandoffEndpoints {
            override fun peers(accountId: String): HandoffFetch<List<HandoffPeer>> { requests++; peers++; return HandoffFetch(null, unsupported = answer404) }
            override fun list(): HandoffFetch<List<HandoffRecord>> { requests++; lists++; return if (answer404) HandoffFetch(null, unsupported = true) else HandoffFetch.of(emptyList()) }
            override fun offer(offer: HandoffOffer) = HandoffReply(HandoffStatus.Rejected)
            override fun act(action: HandoffAction, handoffId: String) = HandoffReply(HandoffStatus.Rejected)
        }
        val client = HandoffGatewayClient(endpoints, scope, dispatcher, { now }, { got += it })

        /** One accepted sync per second; `handoffRevision` gives the sync's field (null: an old gateway sends none). */
        fun syncs(seconds: Int, accounts: List<String> = acc, handoffRevision: (Int) -> Long?) {
            repeat(seconds) {
                client.observe(handoffRevision(it), accounts, now)
                scope.testScheduler.runCurrent()
                now += 1_000
            }
        }
    }

    /** The gateway deployed today (no handoff_revision, 404 on /v1/handoff/ endpoints): zero handoff requests, whatever the revision does. */
    @Test fun anOldGatewayGetsNoHandoffRequestAtAll() {
        val g = Gateway(answer404 = true)
        g.syncs(600) { null }
        assertEquals(0, g.requests)
        assertTrue(g.got.isEmpty())
    }

    /** A gateway that sends handoff_revision but 404s the endpoints: one request, then 15 minutes of silence. */
    @Test fun a404LatchesUnsupportedForFifteenMinutes() {
        val g = Gateway(answer404 = true)
        g.syncs(899) { it.toLong() }
        assertEquals("one attempt in 15 minutes even with a revision every second", 1, g.requests)
        assertEquals(0, g.peers)
        var fetched: List<org.dringg.app.core.handoff.HandoffPeer>? = emptyList()
        g.client.fetchPeers(acc[0]) { fetched = it }
        g.scope.testScheduler.runCurrent()
        assertEquals("paused: no device fetch either", 1, g.requests)
        assertEquals(null, fetched)
    }

    /** No hosted account linked: no handoff request at all. */
    @Test fun nothingWithoutAnyHostedAccount() {
        val g = Gateway(answer404 = false)
        g.syncs(60, accounts = emptyList()) { it.toLong() }
        assertEquals(0, g.requests)
    }

    /** A moving GLOBAL revision with a stable handoff revision costs one listing, then nothing; no background peers. */
    @Test fun onlyTheHandoffRevisionDrivesTheListing() {
        val g = Gateway(answer404 = false)
        g.syncs(600) { 42 }
        assertEquals(1, g.lists)
        assertEquals(0, g.peers)
    }

    /** Failures are bounded in time whatever the revision (backoff 2, 4, 8, 16, 32 s within the first minute). */
    @Test fun failuresAreBoundedInTimeWhateverTheRevision() {
        val g = Gateway(answer404 = false)
        val failing = object : HandoffEndpoints by g.endpoints {
            override fun list(): HandoffFetch<List<HandoffRecord>> { g.requests++; g.lists++; return HandoffFetch.failed() }
        }
        val client = HandoffGatewayClient(failing, g.scope, g.dispatcher, { g.now }, { })
        repeat(60) {
            client.observe(it.toLong(), acc, g.now)
            g.scope.testScheduler.runCurrent()
            g.now += 1_000
        }
        assertTrue("at most 6 attempts in the first minute: ${g.lists}", g.lists <= 6)
    }
}
