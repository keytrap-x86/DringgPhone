package org.dringg.phone

import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import org.junit.Assert.*
import org.junit.Test

class ManualExitPolicyTest {
    @Test fun coldExitSuppressesEveryEntryUntilAnExplicitLauncherOpen() {
        val writes = mutableListOf<Boolean>()
        val policy = ManualExitPolicy(true) { writes += it; true }
        assertTrue(policy.blocked())
        repeat(3) { assertFalse(policy.explicitLaunch(false)); assertTrue(policy.blocked()) }
        assertTrue(writes.isEmpty())
        assertTrue(policy.explicitLaunch(true))
        assertFalse(policy.blocked())
        assertEquals(listOf(false), writes)
    }

    @Test fun failedPersistenceDoesNotPretendToExitOrStopTheRunningSession() {
        val policy = ManualExitPolicy(false) { false }
        assertFalse(policy.requestExit())
        assertFalse(policy.blocked())
        val cold = ManualExitPolicy(true) { false }
        assertFalse(cold.explicitLaunch(true))
        assertTrue(cold.blocked())
    }

    @Test fun launcherAndRepeatedExitCannotUndoAnExitAlreadyInProgress() {
        val writes = mutableListOf<Boolean>()
        val policy = ManualExitPolicy(false) { writes += it; true }
        assertTrue(policy.requestExit())
        assertFalse(policy.requestExit())
        assertFalse(policy.explicitLaunch(true))
        assertTrue(policy.blocked())
        assertEquals(listOf(true), writes)
    }

    @Test fun durableGatePrecedesSourcesAndCleanupErrorsStillTerminate() {
        val order = CopyOnWriteArrayList<String>()
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val terminated = CountDownLatch(1)
        try {
            val policy = ManualExitPolicy(false) { order += "persist"; true }
            val coordinator = ManualExitCoordinator(policy, scope,
                listOf({ assertTrue(policy.blocked()); order += "source"; error("source fixture") }, { order += "next source" }),
                listOf({ order += "cleanup"; error("cleanup fixture") }),
                { order += "terminate"; terminated.countDown() }, deadlineMillis = 500)
            assertTrue(coordinator.requestExit())
            assertTrue(terminated.await(2, TimeUnit.SECONDS))
            assertEquals(listOf("persist", "source", "next source", "cleanup", "terminate"), order.toList())
        } finally { scope.cancel() }
    }

    @Test fun blockedNativeCleanupCannotPostponeTheIndependentProcessDeadline() {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val entered = CountDownLatch(1)
        val release = CountDownLatch(1)
        val terminated = CountDownLatch(1)
        try {
            val coordinator = ManualExitCoordinator(ManualExitPolicy(false) { true }, scope, emptyList(),
                listOf<suspend () -> Unit>({ entered.countDown(); release.await(2, TimeUnit.SECONDS) }),
                { terminated.countDown() }, deadlineMillis = 80)
            assertTrue(coordinator.requestExit())
            assertTrue(entered.await(2, TimeUnit.SECONDS))
            assertTrue(terminated.await(2, TimeUnit.SECONDS))
            assertEquals(1L, release.count) // termination happened while cleanup was still blocked
        } finally { release.countDown(); scope.cancel() }
    }

    @Test fun blockedPlatformSourceCannotPostponeTheIndependentProcessDeadline() {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val sourceEntered = CountDownLatch(1)
        val release = CountDownLatch(1)
        val terminated = CountDownLatch(1)
        val thread = Thread {
            ManualExitCoordinator(ManualExitPolicy(false) { true }, scope,
                listOf<() -> Unit>({ sourceEntered.countDown(); release.await(2, TimeUnit.SECONDS) }), listOf({ }),
                { terminated.countDown() }, deadlineMillis = 80).requestExit()
        }
        try {
            thread.start()
            assertTrue(sourceEntered.await(2, TimeUnit.SECONDS))
            assertTrue(terminated.await(2, TimeUnit.SECONDS))
            assertEquals(1L, release.count)
        } finally { release.countDown(); thread.join(2_000); scope.cancel() }
    }

    @Test fun explicitUserLaunchAcceptsLauncherAndCallLinksOnly() {
        assertTrue(isExplicitUserLaunch("android.intent.action.MAIN", isLauncherCategory = true, scheme = null))
        assertFalse(isExplicitUserLaunch("android.intent.action.MAIN", isLauncherCategory = false, scheme = null))
        assertTrue(isExplicitUserLaunch("android.intent.action.VIEW", isLauncherCategory = false, scheme = "tel"))
        assertTrue(isExplicitUserLaunch("android.intent.action.DIAL", isLauncherCategory = false, scheme = "SIP"))
        assertTrue(isExplicitUserLaunch("android.intent.action.VIEW", isLauncherCategory = false, scheme = "sips"))
        assertFalse(isExplicitUserLaunch("android.intent.action.VIEW", isLauncherCategory = false, scheme = "https"))
        assertFalse(isExplicitUserLaunch("org.dringg.phone.SHOW_CALLS", isLauncherCategory = false, scheme = null))
        assertFalse(isExplicitUserLaunch(null, isLauncherCategory = false, scheme = null))
    }
}
