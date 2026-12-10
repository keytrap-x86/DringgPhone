package org.dringg.app.core

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.intents.IntentQueue
import org.dringg.app.core.intents.NetworkCoordinator
import org.dringg.app.core.intents.PathChangePolicy
import org.dringg.app.core.platform.InterfaceKind
import org.dringg.app.core.platform.NetworkPathSnapshot
import org.dringg.app.core.platform.NetworkStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.Collections

/** Port of intents/network.rs tests (From NetworkTests) and tests of the serial intent queue. */
class NetworkAndQueueTest {
    private fun snap(sat: Boolean, primary: InterfaceKind?, names: Set<String>, v4: Boolean, v6: Boolean) =
        NetworkPathSnapshot(sat, primary, names, v4, v6)
    private fun wifi() = snap(true, InterfaceKind.Wifi, setOf("wlan0"), true, true)
    private fun wifiOtherNames() = snap(true, InterfaceKind.Wifi, setOf("wlan0", "tun0"), true, true)
    private fun cellular() = snap(true, InterfaceKind.Cellular, setOf("rmnet0"), true, true)
    private fun down() = snap(false, null, emptySet(), true, true)
    private fun wifiV4() = snap(true, InterfaceKind.Wifi, setOf("wlan0"), true, false)
    private fun wifiV6() = snap(true, InterfaceKind.Wifi, setOf("wlan0"), false, true)

    @Test
    fun classifierTable() {
        val rows = listOf(
            listOf("identical update", wifi(), wifi(), false),
            listOf("unsatisfied -> satisfied", down(), wifi(), true),
            listOf("satisfied -> unsatisfied", wifi(), down(), false),
            listOf("unsatisfied -> unsatisfied", down(), down(), false),
            listOf("unsatisfied (other interfaces) -> unsatisfied", down(), snap(false, InterfaceKind.Wifi, setOf("wlan0"), true, true), false),
            listOf("wifi -> cellular (type and names)", wifi(), cellular(), true),
            listOf("same type, other interface set (VPN up)", wifi(), wifiOtherNames(), true),
            listOf("same names, other primary type", wifi(), snap(true, InterfaceKind.Other, setOf("wlan0"), true, true), true),
            listOf("IPv6 lost", wifi(), wifiV4(), true),
            listOf("IPv4 lost (IPv6-only cellular)", wifi(), wifiV6(), true),
            listOf("IPv6 regained", wifiV4(), wifi(), true),
        )
        for ((name, old, new, expected) in rows) {
            assertEquals(name as String, expected, PathChangePolicy.shouldTrigger(old as NetworkPathSnapshot, new as NetworkPathSnapshot))
        }
        assertEquals(NetworkStatus.Online, wifi().status)
        assertEquals(NetworkStatus.Offline, down().status)
    }

    private val t0 = Timestamp.fromSecs(1_000)
    private fun make() = Rig.started() to NetworkCoordinator(1.0).also { it.start() }
    private fun changes(r: Rig) = r.engine.calls().count { it == "handleNetworkChange" }

    @Test
    fun firstReportNeverTriggers() {
        val (r, c) = make()
        c.receivePath(r.store, wifi(), t0)
        assertEquals(NetworkStatus.Online, r.store.state.network)
        assertFalse(c.pollAndRun(r.store, t0.plusSecs(10.0)))
        assertEquals(0, changes(r))
        val (r2, c2) = make()
        c2.receivePath(r2.store, down(), t0)
        assertEquals(NetworkStatus.Offline, r2.store.state.network)
        assertFalse(c2.pollAndRun(r2.store, t0.plusSecs(10.0)))
        assertEquals(0, changes(r2))
    }

    @Test
    fun identicalUpdatesDoNotTrigger() {
        val (r, c) = make()
        repeat(3) { c.receivePath(r.store, wifi(), t0) }
        assertNull(c.nextDeadline)
        assertFalse(c.pollAndRun(r.store, t0.plusSecs(10.0)))
        assertEquals(0, changes(r))
    }

    @Test
    fun offlineThenOnlineSetsStateAndTriggersOnce() {
        val (r, c) = make()
        c.receivePath(r.store, wifi(), t0)
        c.receivePath(r.store, down(), t0.plusSecs(1.0))
        assertEquals(NetworkStatus.Offline, r.store.state.network)
        assertFalse(c.pollAndRun(r.store, t0.plusSecs(10.0)))
        assertEquals("going offline does not call the core", 0, changes(r))
        c.receivePath(r.store, wifi(), t0.plusSecs(20.0))
        assertEquals(NetworkStatus.Online, r.store.state.network)
        assertFalse("the window is still open", c.pollAndRun(r.store, t0.plusSecs(20.5)))
        assertTrue(c.pollAndRun(r.store, t0.plusSecs(21.0)))
        assertFalse(c.pollAndRun(r.store, t0.plusSecs(30.0)))
        assertEquals(1, changes(r))
        assertEquals(1, c.triggerCount)
    }

    @Test
    fun burstIsCoalescedIntoOneCall() {
        val (r, c) = make()
        c.receivePath(r.store, wifi(), t0)
        listOf(cellular(), wifi(), wifiV4(), wifi()).forEachIndexed { i, s -> c.receivePath(r.store, s, t0.plusSecs(0.1 * (i + 1))) }
        c.receiveWake(t0.plusSecs(0.6))
        assertEquals("the window opened by the first trigger", t0.plusSecs(1.1), c.nextDeadline)
        assertTrue(c.pollAndRun(r.store, t0.plusSecs(1.2)))
        assertFalse(c.pollAndRun(r.store, t0.plusSecs(5.0)))
        assertEquals(1, changes(r))
        c.receivePath(r.store, cellular(), t0.plusSecs(6.0))
        assertTrue(c.pollAndRun(r.store, t0.plusSecs(7.0)))
        assertEquals(2, changes(r))
    }

    @Test
    fun wakeCallsOnceIsSkippedOfflineAndStopStops() {
        val (r, c) = make()
        c.receivePath(r.store, wifi(), t0)
        c.receiveWake(t0.plusSecs(1.0))
        assertTrue(c.pollAndRun(r.store, t0.plusSecs(3.0)))
        assertEquals(1, changes(r))
        val (r2, c2) = make()
        c2.receivePath(r2.store, wifi(), t0)
        c2.receivePath(r2.store, down(), t0.plusSecs(0.1))
        c2.receiveWake(t0.plusSecs(0.2))
        assertFalse("wake while offline is skipped", c2.pollAndRun(r2.store, t0.plusSecs(5.0)))
        assertEquals(0, changes(r2))
        val (r3, c3) = make()
        c3.receivePath(r3.store, wifi(), t0)
        c3.stop()
        c3.receiveWake(t0)
        c3.receivePath(r3.store, cellular(), t0)
        assertFalse(c3.pollAndRun(r3.store, t0.plusSecs(5.0)))
        assertEquals(0, changes(r3))
    }

    @Test
    fun networkChangeWithoutEngineIsHarmless() {
        val r = Rig.unstarted()
        val c = NetworkCoordinator(1.0).also { it.start() }
        c.receivePath(r.store, wifi(), t0)
        c.receivePath(r.store, cellular(), t0)
        assertTrue("the decision is made; the engine call fails quietly", c.pollAndRun(r.store, t0.plusSecs(2.0)))
        assertTrue(r.engine.calls().isEmpty())
        assertNull("not shown: best-effort nudge", r.store.state.lastError)
    }

    @Test
    fun foregroundWakeQueuedBeforeIncomingDoesNotResetCallSetup() {
        for (state in listOf(CallState.Incoming, CallState.Dialing, CallState.Ringing, CallState.Connecting)) {
            val (r, c) = make()
            c.receivePath(r.store, wifi(), t0)
            c.receiveWake(t0.plusSecs(0.1))
            r.send(callEv(1, state, CallDirection.Incoming, "sip:fixture@example.test", 180))
            assertFalse(c.pollAndRun(r.store, t0.plusSecs(2.0)))
            assertNull(c.nextDeadline)
            assertEquals(0, changes(r))
            assertEquals(0, c.lastTriggerCause)
            assertEquals(state, r.store.state.calls.values.single().state)
        }
    }

    @Test
    fun actualPathChangeCoalescedWithForegroundStillRecoversDuringSetup() {
        for (pathFirst in listOf(false, true)) {
            val (r, c) = make()
            c.receivePath(r.store, wifi(), t0)
            r.send(callEv(1, CallState.Incoming, CallDirection.Incoming, "sip:fixture@example.test", 180))
            if (pathFirst) c.receivePath(r.store, cellular(), t0.plusSecs(0.1))
            c.receiveWake(t0.plusSecs(0.2))
            if (!pathFirst) c.receivePath(r.store, cellular(), t0.plusSecs(0.3))
            assertTrue(c.pollAndRun(r.store, t0.plusSecs(2.0)))
            assertFalse(c.pollAndRun(r.store, t0.plusSecs(3.0)))
            assertEquals(1, changes(r))
            assertEquals(2, c.lastTriggerCause)
            assertEquals(6, c.lastPathChangeMask)
        }
    }

    @Test
    fun confirmedCallKeepsForegroundRecoveryAndSkippedWakeDoesNotLeakPathReason() {
        val (r, c) = make()
        c.receivePath(r.store, wifi(), t0)
        active(r, 1)
        c.receiveWake(t0.plusSecs(0.1))
        assertTrue(c.pollAndRun(r.store, t0.plusSecs(2.0)))
        assertEquals(1, c.lastTriggerCause)
        assertEquals(0, c.lastPathChangeMask)
        r.send(callEv(2, CallState.Incoming, CallDirection.Incoming, "sip:fixture@example.test", 180))
        c.receivePath(r.store, cellular(), t0.plusSecs(3.0))
        assertTrue(c.pollAndRun(r.store, t0.plusSecs(5.0)))
        c.receiveWake(t0.plusSecs(6.0))
        assertFalse(c.pollAndRun(r.store, t0.plusSecs(8.0)))
        assertEquals(2, changes(r))
        assertEquals(2, c.lastTriggerCause)
        assertEquals(6, c.lastPathChangeMask)
    }

    @Test
    fun dnsOnlyChangeOnSameSatisfiedInterfaceTriggersRecovery() {
        val (r, c) = make()
        c.receivePath(r.store, wifi(), t0)
        assertFalse(c.pollAndRun(r.store, t0.plusSecs(2.0)))

        // Same interface and IP families, but DNS servers changed (e.g. VPN or DHCP renewal).
        c.receivePath(r.store, wifi(), t0.plusSecs(3.0), dnsChanged = true)
        assertEquals(t0.plusSecs(4.0), c.nextDeadline)
        assertTrue(c.pollAndRun(r.store, t0.plusSecs(4.0)))
        assertEquals(1, changes(r))
        assertEquals(2, c.lastTriggerCause)
        assertEquals(32, c.lastPathChangeMask)

        // DNS change flag while unsatisfied must not trigger recovery.
        c.receivePath(r.store, down(), t0.plusSecs(5.0), dnsChanged = true)
        assertNull(c.nextDeadline)
        assertFalse(c.pollAndRun(r.store, t0.plusSecs(7.0)))
        assertEquals(1, changes(r))
    }

    // ---- serial intent queue ----

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun intentsRunOneAtATimeInSubmissionOrder() = runTest {
        val dispatcher = StandardTestDispatcher(testScheduler)
        val queue = IntentQueue(TestScope(dispatcher), dispatcher)
        val order = Collections.synchronizedList(mutableListOf<String>())
        var running = 0
        var maxConcurrent = 0
        val results = (1..5).map { i ->
            queue.submit {
                running++
                maxConcurrent = maxOf(maxConcurrent, running)
                order += "start $i"
                order += "end $i"
                running--
                i * 10
            }
        }
        advanceUntilIdle()
        assertEquals((1..5).flatMap { listOf("start $it", "end $it") }, order)
        assertEquals(1, maxConcurrent)
        assertEquals(listOf(10, 20, 30, 40, 50), results.map { it.await() })
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun aFailingIntentDoesNotStopTheQueue() = runTest {
        val dispatcher = StandardTestDispatcher(testScheduler)
        val queue = IntentQueue(TestScope(dispatcher), dispatcher)
        val bad = queue.submit<Int> { error("boom") }
        val good = queue.submit { 7 }
        advanceUntilIdle()
        assertTrue(runCatching { bad.await() }.isFailure)
        assertEquals(7, good.await())
        queue.close()
        val late = queue.submit { 1 }
        assertTrue("a closed queue refuses new work", runCatching { late.await() }.isFailure)
    }

    @Test
    fun doubleAnswerThroughTheQueueSendsOneAnswer() {
        // Two taps on Answer queue behind each other; the second finds the call no longer ringing.
        val r = Rig.started()
        r.send(callEv(1, org.dringg.app.core.domain.CallState.Incoming, org.dringg.app.core.domain.CallDirection.Incoming, "sip:a@b", 0))
        r.store.answer(org.dringg.app.core.domain.CallId(1))
        r.send(callEv(1, org.dringg.app.core.domain.CallState.Connecting, org.dringg.app.core.domain.CallDirection.Incoming, "sip:a@b", 0))
        r.store.answer(org.dringg.app.core.domain.CallId(1))
        assertEquals(listOf("answer:1"), r.engine.calls())
    }
}
