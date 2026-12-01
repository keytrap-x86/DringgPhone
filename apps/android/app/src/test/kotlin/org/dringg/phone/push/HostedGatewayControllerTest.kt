package org.dringg.phone.push

import kotlinx.coroutines.cancel
import kotlinx.coroutines.Job
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.launch
import kotlinx.coroutines.flow.collect
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.StoredTransport
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.state.EngineStatus
import org.dringg.app.core.platform.SecretStore
import org.dringg.app.core.platform.InMemorySecretStore
import org.dringg.phone.AppContainer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.Assert.fail
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger

class HostedGatewayControllerTest {
    private val id = Uuid.of(9)
    private val domain = "phone.dringg.com:5061"
    private val original = StoredAccount(id, "alice", "provider.example:5061", transport = StoredTransport.Tls)
    private val session = HostedGatewaySession("ins_" + "1".repeat(32), "ten_" + "2".repeat(32), "dpi_" + "a".repeat(43))
    private val created = HostedCreatedAccount("acc_" + "3".repeat(32), 1, GatewayRoute("dgp_" + "4".repeat(32), domain, "route-fixture"))

    private inner class Api : HostedGatewayApi {
        val requests = mutableListOf<String>()
        var receivedPassword: String? = null
        var deleteFails = false
        var onCreate: (() -> Unit)? = null
        var onRegisterToken: (() -> Unit)? = null
        var onAvailability: ((Boolean) -> Unit)? = null
        var availabilityFails = false
        var tokenDeleteFails = false
        var available = true
        var revision = 1
        @Volatile var statusOverride: HostedAccountStatus? = null
        @Volatile var statusFails = false
        @Volatile var onStatus: (() -> HostedAccountStatus?)? = null
        val statusCalls = AtomicInteger()
        val realtimeReady = java.util.concurrent.ConcurrentLinkedQueue<Set<String>>()
        val realtimeEnabled = java.util.concurrent.ConcurrentLinkedQueue<Set<String>>()
        val realtimeGatewayReady = java.util.concurrent.ConcurrentLinkedQueue<Set<String>>()
        val realtimeStarts = java.util.concurrent.ConcurrentLinkedQueue<Long>()
        val syncInFlight = AtomicInteger()
        val maxSyncInFlight = AtomicInteger()
        @Volatile var leaseSeconds = 3
        @Volatile var realtimeFails = false
        @Volatile var onRealtime: (() -> Unit)? = null
        @Volatile var realtimeMaster: HostedMasterDevice? = HostedMasterDevice("ins_" + "9".repeat(32), "Office computer", HostedDeviceKind.Desktop)
        @Volatile var realtimeRevision = 1L
        @Volatile var directRegistrationEpoch: Long? = null
        /** Sent on sync answers only, as the gateway does (the master answer never carries it). */
        @Volatile var handoffRevision: Long? = null
        @Volatile var onRealtimeResponse: ((Long?) -> HostedRealtimeSnapshot?)? = null
        val masterRequests = java.util.concurrent.ConcurrentLinkedQueue<Boolean>()
        @Volatile var onMasterPreference: (() -> Unit)? = null
        @Volatile var afterMasterCommit: (() -> Unit)? = null
        @Volatile var masterFails: HostedGatewayProblem? = null
        @Volatile var requiresGatewayRoute = false
        @Volatile var routeProvided = false
        @Volatile var onExistingRoute: (() -> Unit)? = null
        override fun realtimeSync(session: HostedGatewaySession, name: String, readyAccounts: Set<String>, afterRevision: Long?, enabledAccounts: Set<String>, gatewayReadyAccounts: Set<String>): HostedRealtimeSnapshot {
            val active = syncInFlight.incrementAndGet()
            maxSyncInFlight.updateAndGet { maxOf(it, active) }
            try {
            realtimeStarts.add(System.nanoTime() / 1_000_000)
            realtimeReady.add(readyAccounts)
            realtimeEnabled.add(enabledAccounts)
            realtimeGatewayReady.add(gatewayReadyAccounts)
            onRealtime?.invoke()
            if (realtimeFails) throw HostedGatewayFailure(HostedGatewayProblem.Network)
            return onRealtimeResponse?.invoke(afterRevision) ?: snapshot().copy(handoffRevision = handoffRevision)
            } finally { syncInFlight.decrementAndGet() }
        }
        private fun snapshot() = HostedRealtimeSnapshot(realtimeRevision, leaseSeconds,
            listOf(HostedRealtimeAccount(created.remoteId, "Office", realtimeMaster, directRegistrationEpoch)) +
                listOfNotNull(presenceRemoteOverride?.takeIf { it != created.remoteId }?.let {
                    HostedRealtimeAccount(it, "Different account", HostedMasterDevice("ins_" + "8".repeat(32), "Different account computer", HostedDeviceKind.Desktop))
                }), emptyList())
        override fun setMasterPreference(session: HostedGatewaySession, remoteId: String, receiveHere: Boolean): HostedRealtimeSnapshot {
            assertEquals(created.remoteId, remoteId)
            masterRequests.add(receiveHere)
            onMasterPreference?.invoke()
            masterFails?.let { throw HostedGatewayFailure(it) }
            if (receiveHere && requiresGatewayRoute && !routeProvided) throw HostedGatewayFailure(HostedGatewayProblem.GatewayRouteRequired)
            if (receiveHere && requiresGatewayRoute && created.remoteId !in realtimeGatewayReady.last())
                throw HostedGatewayFailure(HostedGatewayProblem.DeviceNotReady)
            realtimeRevision++
            realtimeMaster = if (receiveHere) HostedMasterDevice(session.installationId, "This phone", HostedDeviceKind.Mobile)
                else HostedMasterDevice("ins_" + "9".repeat(32), "Office computer", HostedDeviceKind.Desktop)
            afterMasterCommit?.invoke()
            return snapshot()
        }
        override fun existingAccountRoute(session: HostedGatewaySession, remoteId: String): HostedCreatedAccount {
            assertEquals(created.remoteId, remoteId)
            onExistingRoute?.invoke()
            routeProvided = true
            requests += "existingRoute"
            return created
        }
        val presenceClaims = java.util.concurrent.ConcurrentLinkedQueue<List<HostedPresenceClaim>>()
        @Volatile var onPresenceReplace: (() -> Unit)? = null
        @Volatile var presenceRemoteOverride: String? = null
        @Volatile var presenceGateway = false
        @Volatile var presenceFails = false
        val presenceSuccesses = AtomicInteger()
        override fun replacePresenceAccounts(session: HostedGatewaySession, accounts: List<HostedPresenceClaim>): List<HostedPresenceAccount> {
            presenceClaims.add(accounts)
            onPresenceReplace?.invoke()
            if (presenceFails) throw HostedGatewayFailure(HostedGatewayProblem.Network)
            presenceSuccesses.incrementAndGet()
            return accounts.map { HostedPresenceAccount(presenceRemoteOverride ?: created.remoteId, it.account, it.label, presenceGateway) }
        }
        override fun createAccount(session: HostedGatewaySession, id: Uuid, label: String, provider: HostedProviderUpload): HostedCreatedAccount {
            requests += "account:$id"
            receivedPassword = provider.password
            onCreate?.invoke()
            return created
        }
        override fun setAccountEnabled(session: HostedGatewaySession, remoteId: String, enabled: Boolean): HostedAccountStatus {
            requests += "availability:$enabled"
            onAvailability?.invoke(enabled)
            if (availabilityFails) throw HostedGatewayFailure(HostedGatewayProblem.Network)
            if (available != enabled) revision++
            available = enabled
            return accountStatusValue()
        }
        private fun accountStatusValue() = statusOverride ?: HostedAccountStatus(created.remoteId, revision, available,
            if (available) HostedProviderStatus.Registered else HostedProviderStatus.Disabled, 1_794_851_468, true)
        override fun accountStatus(session: HostedGatewaySession, remoteId: String): HostedAccountStatus {
            requests += "status"
            statusCalls.incrementAndGet()
            if (statusFails) throw HostedGatewayFailure(HostedGatewayProblem.Network)
            return onStatus?.invoke() ?: accountStatusValue()
        }
        override fun deleteAccount(session: HostedGatewaySession, remoteId: String) {
            requests += "delete"
            if (deleteFails) throw HostedGatewayFailure(HostedGatewayProblem.Network)
        }
        override fun registerToken(session: HostedGatewaySession, token: String) { requests += "token"; onRegisterToken?.invoke() }
        override fun deleteToken(session: HostedGatewaySession) {
            requests += "deleteToken"
            if (tokenDeleteFails) throw HostedGatewayFailure(HostedGatewayProblem.Network)
        }
        override fun revokeInstallation(session: HostedGatewaySession) {
            requests += "revoke"
            if (deleteFails) throw HostedGatewayFailure(HostedGatewayProblem.Network)
        }
    }

    private suspend fun Fixture.readyRealtime(): kotlinx.coroutines.Job {
        loaded(); refreshed()
        val native = container.store.state.profiles.single().engineId!!
        if (controller.isRouted(id)) engine.markGatewayRouted(native, true)
        if (controller.isRouted(id)) engine.markGatewayIdentity(native,
            org.dringg.app.core.engine.AppliedGatewayIdentity(created.remoteId, created.route.username, created.route.domain))
        engine.emit(Event.Registration(native, org.dringg.app.core.domain.RegistrationState.Registered, 200, "OK"))
        val job = controller.startRealtime("Phone")
        withTimeout(5_000) { controller.state.first { it.realtimeConnected && id in it.readyAccounts } }
        return job
    }

    private fun Fixture.recoveryCalls() = engine.calls().count { it.startsWith("setRegistered:") && it.endsWith(":true") }
    private suspend fun Fixture.rounds(count: Int = 3) {
        val target = api.realtimeReady.size + count
        withTimeout(5_000) { while (api.realtimeReady.size < target) kotlinx.coroutines.delay(5) }
        container.queue.submit { Unit }.await()
    }
    private suspend fun Fixture.directReady(epoch: Long? = 0): Job {
        api.directRegistrationEpoch = epoch
        api.realtimeMaster = HostedMasterDevice(session.installationId, "This phone", HostedDeviceKind.Mobile)
        return readyRealtime()
    }
    private suspend fun Fixture.awaitRecovery(count: Int) {
        withTimeout(5_000) { while (recoveryCalls() < count) kotlinx.coroutines.delay(5) }
        rounds()
        assertEquals(count, recoveryCalls())
    }

    @Test fun directRecoveryRepairsUnchangedMasterOnceAndNeverRebuildsItsAccount() = runBlocking {
        Fixture(initialToken = null, automatic = true).use { fixture ->
            val job = fixture.directReady(7)
            try {
                fixture.rounds()
                val previous = fixture.container.store.state.profiles.single()
                val native = previous.engineId!!
                val identity = fixture.engine.accountIdentity(native)
                val adds = fixture.engine.addedConfigs().size
                val claims = fixture.api.presenceClaims.size
                val before = fixture.recoveryCalls()
                fixture.engine.afterRegistered = { account, registered -> if (registered) {
                    fixture.engine.emit(Event.Registration(account, org.dringg.app.core.domain.RegistrationState.InProgress, 0, ""))
                    fixture.engine.emit(Event.Registration(account, org.dringg.app.core.domain.RegistrationState.Registered, 200, "OK"))
                } }
                assertEquals(0, before) // first nonzero epoch is only a baseline
                fixture.api.directRegistrationEpoch = 8
                fixture.awaitRecovery(before + 1)
                assertTrue("Epoch must reconcile the current direct plan first", fixture.api.presenceClaims.size > claims)
                fixture.api.realtimeRevision += 10
                fixture.engine.emit(Event.Registration(native, org.dringg.app.core.domain.RegistrationState.Unregistered, 0, ""))
                fixture.rounds()
                fixture.engine.emit(Event.Registration(native, org.dringg.app.core.domain.RegistrationState.Registered, 200, "OK"))
                fixture.rounds()
                assertEquals(before + 1, fixture.recoveryCalls()) // global revision/readiness changes are not withdrawal
                fixture.api.directRegistrationEpoch = 9 // reciprocal later peer withdrawal is a new one-shot
                fixture.awaitRecovery(before + 2)
                assertEquals(previous.settings, fixture.container.store.state.profiles.single().settings)
                assertEquals(native, fixture.container.store.state.profiles.single().engineId)
                assertEquals(identity, fixture.engine.accountIdentity(native))
                assertEquals(adds, fixture.engine.addedConfigs().size)
                assertFalse(fixture.engine.calls().any { it.startsWith("removeAccount") || it == "networkChange" })
            } finally { job.cancel() }
        }
    }

    @Test fun directRecoveryDiscardsOtherMasterEpochAndDefersWhileCallIsActive() = runBlocking {
        Fixture(initialToken = null, automatic = true).use { fixture ->
            val job = fixture.directReady()
            try {
                fixture.rounds()
                val native = fixture.container.store.state.profiles.single().engineId!!
                fixture.api.realtimeMaster = HostedMasterDevice("ins_" + "9".repeat(32), "Computer", HostedDeviceKind.Desktop)
                fixture.api.directRegistrationEpoch = 1
                fixture.rounds()
                fixture.api.realtimeMaster = HostedMasterDevice(session.installationId, "This phone", HostedDeviceKind.Mobile)
                fixture.rounds()
                assertEquals(0, fixture.recoveryCalls()) // same epoch after ownership returns is not a repair signal
                val call = CallId(88)
                fixture.engine.emit(Event.CallStateChanged(call, native, CallState.Active, CallDirection.Outgoing, "sip:fixture@example.test", 200, ""))
                fixture.api.directRegistrationEpoch = 2
                fixture.rounds()
                assertEquals(0, fixture.recoveryCalls())
                fixture.engine.emit(Event.CallStateChanged(call, native, CallState.Ended, CallDirection.Outgoing, "sip:fixture@example.test", 200, ""))
                fixture.awaitRecovery(1)
                // A later pending epoch loses authority while another call is active.
                fixture.engine.emit(Event.CallStateChanged(CallId(89), native, CallState.Active, CallDirection.Outgoing, "sip:fixture@example.test", 200, ""))
                fixture.api.directRegistrationEpoch = 3; fixture.rounds()
                fixture.api.realtimeMaster = HostedMasterDevice("ins_" + "9".repeat(32), "Computer", HostedDeviceKind.Desktop)
                fixture.rounds()
                fixture.api.realtimeMaster = HostedMasterDevice(session.installationId, "This phone", HostedDeviceKind.Mobile)
                fixture.engine.emit(Event.CallStateChanged(CallId(89), native, CallState.Ended, CallDirection.Outgoing, "sip:fixture@example.test", 200, ""))
                fixture.rounds()
                assertEquals(1, fixture.recoveryCalls())
                fixture.api.directRegistrationEpoch = 4; fixture.awaitRecovery(2) // new epoch plus current owner
            } finally { job.cancel() }
        }
    }

    @Test fun directRecoveryOldServerAndDecreasedEpochOnlyEstablishNewBaselines() = runBlocking {
        Fixture(initialToken = null, automatic = true).use { fixture ->
            val job = fixture.directReady(null)
            try {
                fixture.api.realtimeRevision += 20; fixture.rounds(); assertEquals(0, fixture.recoveryCalls())
                fixture.api.directRegistrationEpoch = 10; fixture.rounds(); assertEquals(0, fixture.recoveryCalls())
                fixture.api.directRegistrationEpoch = 11; fixture.awaitRecovery(1)
                fixture.api.directRegistrationEpoch = 2; fixture.rounds(); assertEquals(1, fixture.recoveryCalls())
                fixture.api.directRegistrationEpoch = 3; fixture.awaitRecovery(2)
                fixture.api.directRegistrationEpoch = null; fixture.rounds()
                fixture.api.directRegistrationEpoch = 30; fixture.rounds(); assertEquals(2, fixture.recoveryCalls())
                fixture.api.directRegistrationEpoch = 31; fixture.awaitRecovery(3)
            } finally { job.cancel() }
        }
    }

    @Test fun directRecoveryRequiresFreshPlanAndDoesNotBlockHeartbeats() = runBlocking {
        Fixture(initialToken = null, automatic = true).use { fixture ->
            val job = fixture.directReady()
            val entered = CountDownLatch(1); val release = CountDownLatch(1)
            try {
                fixture.rounds()
                fixture.api.onPresenceReplace = { entered.countDown(); assertTrue(release.await(5, TimeUnit.SECONDS)) }
                fixture.api.directRegistrationEpoch = 1
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                val before = fixture.api.realtimeReady.size
                withTimeout(2_000) { while (fixture.api.realtimeReady.size < before + 3) kotlinx.coroutines.delay(5) }
                assertTrue(fixture.controller.state.value.realtimeConnected)
                assertEquals(0, fixture.recoveryCalls())
                // A current server-confirmed hosted plan cannot be repaired as a provider-shaped native account.
                fixture.api.presenceGateway = true; release.countDown()
                fixture.rounds(); assertEquals(0, fixture.recoveryCalls())
            } finally { release.countDown(); job.cancel() }
        }
    }

    @Test fun queuedDirectRecoveryRechecksDisabledEditedAndNativeRouteIdentities() = runBlocking {
        for (mutation in listOf("disabled", "disabled-enabled", "edited", "deleted", "native-route", "reused-native-id")) {
            Fixture(initialToken = null, automatic = true).use { fixture ->
                val job = fixture.directReady()
                val entered = CountDownLatch(1); val release = CountDownLatch(1)
                try {
                    fixture.rounds()
                    val originalProfile = fixture.container.store.state.profiles.single()
                    val native = originalProfile.engineId!!
                    fixture.api.onPresenceReplace = {
                        fixture.container.queue.submit {
                            entered.countDown(); assertTrue(release.await(5, TimeUnit.SECONDS))
                            when (mutation) {
                                "disabled" -> assertNull(fixture.container.store.setAccountEnabled(false, id))
                                "disabled-enabled" -> {
                                    assertNull(fixture.container.store.setAccountEnabled(false, id))
                                    assertNull(fixture.container.store.setAccountEnabled(true, id))
                                }
                                "edited" -> assertNull(fixture.container.store.saveAccount(originalProfile.settings.copy(username = "edited"), null))
                                "deleted" -> assertNull(fixture.container.store.deleteAccount(id))
                                "native-route" -> fixture.engine.markGatewayRouted(native, true)
                                "reused-native-id" -> {
                                    fixture.engine.reuseNextAccountId(native)
                                    assertNull(fixture.container.store.saveAccount(originalProfile.settings, null))
                                }
                            }
                        }
                        assertTrue(entered.await(5, TimeUnit.SECONDS))
                    }
                    fixture.api.directRegistrationEpoch = 1
                    assertTrue(entered.await(5, TimeUnit.SECONDS))
                    val before = fixture.api.realtimeReady.size
                    withTimeout(2_000) { while (fixture.api.realtimeReady.size < before + 3) kotlinx.coroutines.delay(5) }
                    assertEquals(0, fixture.recoveryCalls())
                    fixture.api.onPresenceReplace = null
                    release.countDown(); fixture.rounds()
                    assertEquals("$mutation must invalidate the queued repair", if (mutation == "disabled-enabled") 1 else 0, fixture.recoveryCalls())
                } finally { release.countDown(); job.cancel() }
            }
        }
    }

    @Test fun directRecoveryKeepsHeartbeatsRunningDuringTheNativeRegistration() = runBlocking {
        Fixture(initialToken = null, automatic = true).use { fixture ->
            val job = fixture.directReady()
            val entered = CountDownLatch(1); val release = CountDownLatch(1)
            try {
                fixture.rounds()
                fixture.engine.beforeRegistered = { _, registered -> if (registered) {
                    entered.countDown(); assertTrue(release.await(5, TimeUnit.SECONDS))
                } }
                fixture.api.directRegistrationEpoch = 1
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                val before = fixture.api.realtimeReady.size
                withTimeout(2_000) { while (fixture.api.realtimeReady.size < before + 3) kotlinx.coroutines.delay(5) }
                assertTrue(fixture.controller.state.value.realtimeConnected)
                assertEquals(1, fixture.engine.registrationAttempts.get())
                release.countDown(); fixture.awaitRecovery(1)
            } finally { release.countDown(); job.cancel() }
        }
    }

    @Test fun directRecoveryWaitsThroughRegistrationBusyAndAttemptsFailureOnlyOnce() = runBlocking {
        Fixture(initialToken = null, automatic = true).use { fixture ->
            val job = fixture.directReady()
            try {
                fixture.rounds()
                val native = fixture.container.store.state.profiles.single().engineId!!
                fixture.engine.emit(Event.Registration(native, org.dringg.app.core.domain.RegistrationState.InProgress, 0, ""))
                fixture.api.directRegistrationEpoch = 1; fixture.rounds()
                assertEquals(0, fixture.engine.registrationAttempts.get())
                fixture.engine.failNext("setRegistered", EngineException.fromStatus(8, "synthetic registration failure"), 1)
                fixture.engine.emit(Event.Registration(native, org.dringg.app.core.domain.RegistrationState.Registered, 200, "OK"))
                withTimeout(5_000) { while (fixture.engine.registrationAttempts.get() < 1) kotlinx.coroutines.delay(5) }
                fixture.rounds(); assertEquals(1, fixture.engine.registrationAttempts.get())
                assertEquals(0, fixture.recoveryCalls())
                fixture.api.directRegistrationEpoch = 2; fixture.awaitRecovery(1)
                assertEquals(2, fixture.engine.registrationAttempts.get())
            } finally { job.cancel() }
        }
    }

    @Test fun directRecoveryCannotUseFailedPlanReconciliation() = runBlocking {
        Fixture(initialToken = null, automatic = true).use { fixture ->
            val job = fixture.directReady()
            try {
                fixture.rounds()
                val before = fixture.api.presenceClaims.size
                fixture.api.presenceFails = true; fixture.api.directRegistrationEpoch = 1
                withTimeout(5_000) { while (fixture.api.presenceClaims.size < before + 2) kotlinx.coroutines.delay(5) }
                fixture.rounds(); assertEquals(0, fixture.recoveryCalls())
                val applied = fixture.api.presenceSuccesses.get()
                fixture.api.presenceGateway = true; fixture.api.presenceFails = false
                withTimeout(5_000) { while (fixture.api.presenceSuccesses.get() <= applied) kotlinx.coroutines.delay(5) }
                fixture.rounds(); assertEquals(0, fixture.recoveryCalls())
            } finally { job.cancel() }
        }
    }

    @Test fun stoppedHeartbeatsLoseAuthorityWithinThreeSecondsEvenForLegacyLeaseEcho() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            fixture.api.leaseSeconds = 15
            fixture.readyRealtime().cancel()
            assertFalse(fixture.controller.acceptsIncoming(id))
            val started = System.nanoTime()
            withTimeout(3_200) { fixture.controller.state.first { !it.realtimeConnected } }
            val elapsed = (System.nanoTime() - started) / 1_000_000
            assertTrue("Legacy echo must not extend the3s local lease: ${elapsed}ms", elapsed <= 3_150)
            assertTrue(fixture.controller.acceptsIncoming(id))
            assertTrue(fixture.controller.state.value.masterDevices.isEmpty())
            println("Android stopped heartbeat expired authority in${elapsed}ms (legacy15 echo capped3s)")
        }
    }

    @Test fun delayedSyncReplyPastItsRequestDeadlineCannotRestoreExpiredAuthority() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            val realtime = fixture.readyRealtime()
            val entered = CountDownLatch(1); val release = CountDownLatch(1)
            val next = CountDownLatch(1); val releaseNext = CountDownLatch(1)
            val calls = AtomicInteger()
            fixture.api.onRealtimeResponse = {
                when (calls.incrementAndGet()) {
                    1 -> { entered.countDown(); assertTrue(release.await(5, TimeUnit.SECONDS)) }
                    2 -> { next.countDown(); assertTrue(releaseNext.await(5, TimeUnit.SECONDS)) }
                }
                null
            }
            try {
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                fixture.realtimeOffsetMillis.addAndGet(3_100)
                fixture.controller.expireRealtimeOnResume()
                assertTrue(fixture.controller.acceptsIncoming(id))
                release.countDown()
                assertTrue(next.await(5, TimeUnit.SECONDS))
                assertFalse(fixture.controller.state.value.realtimeConnected)
                assertTrue(fixture.controller.state.value.masterDevices.isEmpty())
                assertTrue(fixture.controller.acceptsIncoming(id))
            } finally { release.countDown(); releaseNext.countDown(); realtime.cancel() }
        }
    }

    @Test fun oldManualAcknowledgementDoesNotExtendOrReplaceNewerHeartbeatAuthority() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            val realtime = fixture.readyRealtime()
            val committed = CountDownLatch(1); val release = CountDownLatch(1)
            fixture.api.afterMasterCommit = { committed.countDown(); assertTrue(release.await(5, TimeUnit.SECONDS)) }
            val request = fixture.controller.receiveCallsHere(id)
            try {
                assertTrue(committed.await(5, TimeUnit.SECONDS))
                fixture.realtimeOffsetMillis.addAndGet(3_500)
                fixture.controller.expireRealtimeOnResume()
                withTimeout(5_000) { fixture.controller.state.first { it.realtimeConnected && it.masterDevices[id]?.installationId == session.installationId } }
                realtime.cancel()
                fixture.realtimeOffsetMillis.addAndGet(600)
                release.countDown()
                withTimeout(5_000) { request.join() }
                assertTrue(fixture.controller.state.value.realtimeConnected)
                assertTrue(fixture.controller.state.value.masterChangeProblems.isEmpty())
                fixture.realtimeOffsetMillis.addAndGet(2_500)
                fixture.controller.expireRealtimeOnResume()
                assertFalse(fixture.controller.state.value.realtimeConnected)
                assertTrue(fixture.controller.acceptsIncoming(id))
            } finally { release.countDown(); request.cancel(); realtime.cancel() }
        }
    }

    @Test fun blockedProviderMaintenanceCannotStarveUnchangedReadyHeartbeats() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            val realtime = fixture.readyRealtime()
            fixture.api.onRealtimeResponse = { after -> if (after != null) Thread.sleep(1_000); null }
            val disconnected = java.util.concurrent.atomic.AtomicBoolean()
            val observation = fixture.container.scope.launch { fixture.controller.state.collect { if (!it.realtimeConnected) disconnected.set(true) } }
            val entered = CountDownLatch(1); val release = CountDownLatch(1)
            fixture.api.onStatus = { entered.countDown(); assertTrue(release.await(8, TimeUnit.SECONDS)); null }
            val maintenance = fixture.controller.refreshStatuses()
            try {
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                val before = fixture.api.realtimeReady.size
                kotlinx.coroutines.delay(3_400)
                assertTrue(fixture.api.realtimeReady.size >= before + 2)
                assertTrue(fixture.controller.state.value.realtimeConnected)
                assertFalse(disconnected.get())
                assertFalse(fixture.controller.acceptsIncoming(id))
                assertEquals(1, fixture.api.maxSyncInFlight.get())
                println("Android kept3s authority across3400ms blocked provider RPC")
            } finally { release.countDown(); maintenance.cancel(); observation.cancel(); realtime.cancel() }
        }
    }

    @Test fun blockedPresenceReplacementKeepsExistingAccountReadyAndConnected() = runBlocking {
        Fixture { enrolled = session }.use { fixture ->
            val realtime = fixture.readyRealtime()
            fixture.api.onRealtimeResponse = { after -> if (after != null) Thread.sleep(1_000); null }
            val disconnected = java.util.concurrent.atomic.AtomicBoolean()
            val observation = fixture.container.scope.launch { fixture.controller.state.collect { if (!it.realtimeConnected) disconnected.set(true) } }
            val entered = CountDownLatch(1); val release = CountDownLatch(1)
            fixture.api.onPresenceReplace = { entered.countDown(); assertTrue(release.await(8, TimeUnit.SECONDS)) }
            try {
                assertNull(fixture.container.queue.submit { fixture.container.store.saveAccount(original.copy(id = Uuid.of(10), username = "second"), "second-fixture") }.await())
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                val before = fixture.api.realtimeReady.size
                kotlinx.coroutines.delay(3_400)
                assertTrue(fixture.api.realtimeReady.size >= before + 2)
                assertTrue(fixture.controller.state.value.realtimeConnected)
                assertFalse(disconnected.get())
                assertFalse(fixture.controller.acceptsIncoming(id))
                assertEquals(setOf(created.remoteId), fixture.api.realtimeReady.last())
                assertEquals(1, fixture.api.maxSyncInFlight.get())
            } finally { release.countDown(); observation.cancel(); realtime.cancel() }
        }
    }

    @Test fun healthyHeldJitterAndOneTransientFailureDoNotFlapWithinTheLease() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            val realtime = fixture.readyRealtime()
            val disconnected = java.util.concurrent.atomic.AtomicBoolean()
            val observation = fixture.container.scope.launch { fixture.controller.state.collect { if (!it.realtimeConnected) disconnected.set(true) } }
            val attempts = AtomicInteger()
            fixture.api.onRealtimeResponse = { after ->
                if (after != null) when (attempts.incrementAndGet()) {
                    2 -> { Thread.sleep(150); throw HostedGatewayFailure(HostedGatewayProblem.Network) }
                    else -> Thread.sleep(1_300)
                }
                null
            }
            try {
                withTimeout(5_000) { while (attempts.get() < 4) kotlinx.coroutines.delay(10) }
                assertFalse(disconnected.get())
                assertTrue(fixture.controller.state.value.realtimeConnected)
                assertEquals(1, fixture.api.maxSyncInFlight.get())
            } finally { observation.cancel(); realtime.cancel() }
        }
    }

    @Test fun knownOfflineWithdrawsOnlyReadinessAndRetainsSleepingPhoneFallbackIntent() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            val realtime = fixture.readyRealtime()
            try {
                val before = fixture.api.realtimeReady.size
                fixture.container.store.setNetwork(org.dringg.app.core.platform.NetworkStatus.Offline)
                withTimeout(1_250) { fixture.controller.state.first { !it.realtimeConnected } }
                withTimeout(1_250) { while (fixture.api.realtimeReady.size <= before) kotlinx.coroutines.delay(5) }
                assertTrue(fixture.api.realtimeReady.last().isEmpty())
                assertEquals(setOf(created.remoteId), fixture.api.realtimeEnabled.last())
                assertTrue(fixture.api.realtimeGatewayReady.last().isEmpty())
                assertFalse(fixture.api.requests.contains("deleteToken"))
                assertTrue(fixture.controller.acceptsIncoming(id))
            } finally { realtime.cancel() }
        }
    }

    @Test fun gatewayReadyRequiresAppliedNativeGatewayRouteAndSuccessfulRegistration() = runBlocking {
        Fixture { enrolled = session }.use { fixture ->
            val realtime = fixture.readyRealtime()
            fixture.api.requiresGatewayRoute = true
            val originalNative = fixture.container.store.state.profiles.single().engineId!!
            val call = CallId(96)
            fixture.engine.emit(Event.CallStateChanged(call, originalNative, CallState.Active, CallDirection.Incoming, "sip:fixture@example.test", 200, ""))
            val request = fixture.controller.receiveCallsHere(id)
            try {
                withTimeout(5_000) { while (!fixture.api.routeProvided || id !in fixture.storage.values) kotlinx.coroutines.delay(5) }
                assertFalse(fixture.engine.isGatewayRoutedAccount(originalNative))
                assertTrue(fixture.api.realtimeGatewayReady.last().isEmpty())
                assertEquals(originalNative, fixture.container.store.state.profiles.single().engineId)
                fixture.engine.emit(Event.CallStateChanged(call, originalNative, CallState.Ended, CallDirection.Incoming, "sip:fixture@example.test", 200, ""))
                val replacement = withTimeout(5_000) { fixture.container.store.stateFlow.first { it.profiles.single().engineId != originalNative }.profiles.single() }
                val native = replacement.engineId!!
                assertTrue(fixture.engine.isGatewayRoutedAccount(native))
                assertTrue(fixture.api.realtimeGatewayReady.last().isEmpty())
                fixture.engine.emit(Event.Registration(native, org.dringg.app.core.domain.RegistrationState.Registered, 200, "OK"))
                withTimeout(5_000) { request.join() }
                assertEquals(setOf(created.remoteId), fixture.api.realtimeGatewayReady.last())
                assertEquals(session.installationId, fixture.controller.state.value.masterDevices[id]?.installationId)
                assertEquals(1, fixture.api.maxSyncInFlight.get())
            } finally { request.cancel(); realtime.cancel() }
        }
    }

    @Test fun reusedNativeIdAndIdenticalSettingsCannotReuseTheOldPasswordProofOrMaster() = runBlocking {
        Fixture { enrolled = session }.use { fixture ->
            val realtime = fixture.readyRealtime()
            val old = fixture.container.store.state.profiles.single()
            val native = old.engineId!!
            val oldInstance = fixture.engine.accountIdentity(native)!!.instanceId
            val oldProof = fixture.api.presenceClaims.last().single().proof
            val replacementGroup = "acc_" + "5".repeat(32)
            fixture.api.presenceRemoteOverride = replacementGroup
            val entered = CountDownLatch(1); val release = CountDownLatch(1)
            fixture.api.onPresenceReplace = { entered.countDown(); assertTrue(release.await(8, TimeUnit.SECONDS)) }
            try {
                fixture.engine.reuseNextAccountId(native)
                assertNull(fixture.container.queue.submit { fixture.container.store.saveAccount(old.settings, "new-password-fixture") }.await())
                fixture.engine.emit(Event.Registration(native, org.dringg.app.core.domain.RegistrationState.Registered, 200, "OK"))
                assertEquals(native, fixture.container.store.state.profiles.single().engineId)
                assertEquals(old.settings, fixture.container.store.state.profiles.single().settings)
                assertTrue(fixture.engine.accountIdentity(native)!!.instanceId > oldInstance)
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                assertTrue(oldProof != fixture.api.presenceClaims.last().single().proof)
                withTimeout(1_250) { fixture.controller.state.first { id !in it.masterDevices } }
                assertEquals(HostedRingingDestination.Unknown, HostedRingingPresentation.notice(id, fixture.controller.state.value, true).destination)
                assertTrue(fixture.controller.acceptsIncoming(id))
                withTimeout(1_250) { while (fixture.api.realtimeReady.last().isNotEmpty()) kotlinx.coroutines.delay(5) }
                release.countDown()
                withTimeout(5_000) { fixture.controller.state.first { it.masterDevices[id]?.name == "Different account computer" } }
                assertEquals(setOf(replacementGroup), fixture.api.realtimeReady.last())
            } finally { release.countDown(); realtime.cancel() }
        }
    }

    @Test fun freshProofConflictingWithRetainedRouteAdvertisesNeitherGroupAndNoFalseMaster() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            fixture.api.presenceRemoteOverride = "acc_" + "5".repeat(32)
            fixture.loaded(); fixture.refreshed()
            val native = fixture.container.store.state.profiles.single().engineId!!
            fixture.engine.markGatewayRouted(native, true)
            fixture.engine.markGatewayIdentity(native, org.dringg.app.core.engine.AppliedGatewayIdentity(created.remoteId, created.route.username, created.route.domain))
            fixture.engine.emit(Event.Registration(native, org.dringg.app.core.domain.RegistrationState.Registered, 200, "OK"))
            val realtime = fixture.controller.startRealtime("Phone")
            try {
                withTimeout(5_000) { fixture.controller.state.first { id in it.presenceAccounts } }
                withTimeout(1_250) { fixture.controller.state.first { id !in it.masterDevices } }
                withTimeout(1_250) { while (fixture.api.realtimeReady.last().isNotEmpty() || fixture.api.realtimeEnabled.last().isNotEmpty()) kotlinx.coroutines.delay(5) }
                assertTrue(fixture.api.realtimeGatewayReady.last().isEmpty())
                assertTrue(fixture.controller.acceptsIncoming(id))
                assertEquals(HostedRingingDestination.Unknown, HostedRingingPresentation.notice(id, fixture.controller.state.value, true).destination)
            } finally { realtime.cancel() }
        }
    }

    @Test fun genericGatewayBooleanCannotVouchForAnotherAppliedRemoteGroup() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            val realtime = fixture.readyRealtime()
            try {
                val native = fixture.container.store.state.profiles.single().engineId!!
                assertTrue(fixture.engine.isGatewayRoutedAccount(native))
                fixture.engine.markGatewayIdentity(native, org.dringg.app.core.engine.AppliedGatewayIdentity("acc_" + "6".repeat(32), "other-generated-user", domain))
                fixture.container.holder.target = fixture.engine // native-instance observation pulse
                withTimeout(1_250) { fixture.controller.state.first { id !in it.masterDevices } }
                withTimeout(1_250) { while (fixture.api.realtimeReady.last().isNotEmpty()) kotlinx.coroutines.delay(5) }
                assertTrue(fixture.api.realtimeGatewayReady.last().isEmpty())
                assertEquals(setOf(created.remoteId), fixture.api.realtimeEnabled.last()) // desired sleeping-phone fallback remains independent
                assertTrue(fixture.controller.acceptsIncoming(id))
            } finally { realtime.cancel() }
        }
    }

    @Test fun staleColdRefreshCannotReplaceANewNativeInstanceThatReusesTheSameNumber() = runBlocking {
        val entered = CountDownLatch(1); val release = CountDownLatch(1)
        Fixture { enrolled = session; values[id] = created; this.entered = entered; this.release = release }.use { fixture ->
            try {
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                val profile = fixture.container.store.state.profiles.single()
                val native = profile.engineId!!
                val previous = fixture.engine.accountIdentity(native)
                fixture.engine.reuseNextAccountId(native)
                assertNull(fixture.container.store.saveAccount(profile.settings, "changed-while-loading"))
                val replacement = fixture.engine.accountIdentity(native)
                assertTrue(previous != replacement)
                release.countDown()
                fixture.loaded(); fixture.refreshed()
                assertEquals(replacement, fixture.engine.accountIdentity(native))
                assertEquals(2, fixture.engine.addedConfigs().size)
                assertEquals("changed-while-loading", fixture.container.secrets.password(id))
            } finally { release.countDown() }
        }
    }

    @Test fun reusedNativeInstanceDuringUploadCannotAttachStaleConsentedCredentials() = runBlocking {
        Fixture { enrolled = session }.use { fixture ->
            fixture.loaded()
            fixture.api.onCreate = {
                val profile = fixture.container.store.state.profiles.single()
                fixture.engine.reuseNextAccountId(profile.engineId!!)
                assertNull(fixture.container.store.saveAccount(profile.settings, "newer-local-password"))
            }
            fixture.controller.enableAccount(id).join()
            assertFalse(fixture.controller.isRouted(id))
            assertEquals(HostedGatewayProblem.Cleanup, fixture.controller.state.value.problem)
            assertEquals("newer-local-password", fixture.container.secrets.password(id))
        }
    }

    @Test fun receiveHereShowsPendingWithoutOptimisticMasterAndPreservesExistingCalls() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            val realtime = fixture.readyRealtime()
            val entered = CountDownLatch(1); val release = CountDownLatch(1)
            val native = fixture.container.store.state.profiles.single().engineId!!
            fixture.engine.emit(Event.CallStateChanged(CallId(88), native, CallState.Active, CallDirection.Incoming, "sip:fixture@example.test", 200, ""))
            fixture.api.onMasterPreference = { entered.countDown(); assertTrue(release.await(5, TimeUnit.SECONDS)) }
            val before = fixture.engine.calls().toList()
            val request = fixture.controller.receiveCallsHere(id)
            try {
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                assertTrue(id in fixture.controller.state.value.pendingMasterChanges)
                assertEquals("Office computer", fixture.controller.state.value.masterDevices[id]?.name)
                assertEquals(before, fixture.engine.calls())
                assertEquals(CallState.Active, fixture.container.store.state.calls[CallId(88)]?.state)
                release.countDown()
                withTimeout(5_000) { request.join() }
                assertEquals(session.installationId, fixture.controller.state.value.masterDevices[id]?.installationId)
                assertFalse(id in fixture.controller.state.value.pendingMasterChanges)
                assertTrue(fixture.controller.state.value.masterChangeProblems.isEmpty())
                fixture.controller.useAutomaticRinging(id).join()
                assertEquals(listOf(true, false), fixture.api.masterRequests.toList())
                assertEquals("Office computer", fixture.controller.state.value.masterDevices[id]?.name)
                assertEquals(before, fixture.engine.calls())
            } finally { release.countDown(); realtime.cancel() }
        }
    }

    @Test fun nativeReadinessChangeDuringHeldPollRefreshesWithinOneSecondWithoutRetryBackoff() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            val realtime = fixture.readyRealtime()
            val entered = CountDownLatch(1)
            val once = java.util.concurrent.atomic.AtomicBoolean()
            fixture.api.onRealtimeResponse = { after ->
                if (after != null && once.compareAndSet(false, true)) {
                    entered.countDown()
                    Thread.sleep(600) // a healthy one-second server hold; no client-side disconnect/replacement
                }
                null
            }
            try {
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                val before = fixture.api.realtimeReady.size
                val native = fixture.container.store.state.profiles.single().engineId!!
                val started = System.nanoTime()
                fixture.engine.emit(Event.Registration(native, org.dringg.app.core.domain.RegistrationState.Failed, 503, "Fixture"))
                withTimeout(1_100) { while (fixture.api.realtimeReady.size == before || fixture.api.realtimeReady.last().isNotEmpty()) kotlinx.coroutines.delay(5) }
                val elapsed = (System.nanoTime() - started) / 1_000_000
                assertTrue("Held-poll readiness update must not enter a two-second retry: ${elapsed}ms", elapsed < 1_100)
                println("Android realtime readiness changed during600ms held poll: ${elapsed}ms")
            } finally { realtime.cancel() }
        }
    }

    @Test fun existingRouteRefreshDefersForLiveCallsAndAtomicNativeRejectionWithoutSelectingEarly() = runBlocking {
        Fixture(initialToken = null) { enrolled = session }.use { fixture ->
            val realtime = fixture.readyRealtime()
            fixture.api.requiresGatewayRoute = true
            val previous = fixture.container.store.state.profiles.single()
            val call = CallId(89)
            fixture.engine.emit(Event.CallStateChanged(call, previous.engineId!!, CallState.Active, CallDirection.Incoming, "sip:fixture@example.test", 200, ""))
            val request = fixture.controller.receiveCallsHere(id)
            try {
                withTimeout(5_000) { while (!fixture.api.routeProvided || id !in fixture.storage.values) kotlinx.coroutines.delay(5) }
                assertTrue(fixture.api.routeProvided)
                assertEquals(previous.engineId, fixture.container.store.state.profiles.single().engineId)
                assertFalse(fixture.engine.calls().any { it.startsWith("removeAccount") })
                assertEquals(1, fixture.api.masterRequests.size)
                fixture.engine.failNext("removeAccountIfIdle", EngineException.fromStatus(2, "A native ringing call won the race"), 1)
                fixture.engine.emit(Event.CallStateChanged(call, previous.engineId!!, CallState.Ended, CallDirection.Incoming, "sip:fixture@example.test", 200, ""))
                kotlinx.coroutines.delay(100)
                assertEquals(previous.engineId, fixture.container.store.state.profiles.single().engineId)
                assertEquals(1, fixture.api.masterRequests.size)
                assertFalse(fixture.engine.calls().any { it.startsWith("hangUp") || it.startsWith("removeAccount:") })
                // The subsequent native callback wakes the deferred retry after the atomic refusal.
                fixture.engine.emit(Event.Registration(previous.engineId!!, org.dringg.app.core.domain.RegistrationState.Registered, 200, "Race ended"))
                val replacement = withTimeout(5_000) { fixture.container.store.stateFlow.first {
                    it.profiles.single().engineId != previous.engineId
                }.profiles.single() }
                fixture.engine.emit(Event.Registration(replacement.engineId!!, org.dringg.app.core.domain.RegistrationState.Registered, 200, "OK"))
                withTimeout(5_000) { request.join() }
                assertEquals(session.installationId, fixture.controller.state.value.masterDevices[id]?.installationId)
            } finally { request.cancel(); realtime.cancel() }
        }
    }

    @Test fun adoptedRouteOnOffChangesOnlyThisDeviceWithoutProviderPauseOrPushConsent() = runBlocking {
        Fixture(initialToken = null) {
            enrolled = session
            values[id] = HostedCreatedAccount(created.remoteId, created.revision, created.route, localAvailabilityOnly = true)
        }.use { fixture ->
            val realtime = fixture.readyRealtime()
            try {
                assertTrue(id in fixture.controller.state.value.localAvailabilityOnly)
                fixture.controller.setAccountEnabled(id, false).join()
                assertFalse(fixture.container.store.state.profiles.single().settings.enabled)
                assertFalse(fixture.controller.state.value.desiredEnabled[id]!!)
                assertTrue(fixture.api.available)
                assertFalse(fixture.api.requests.any { it.startsWith("availability:") })
                withTimeout(1_100) { while (fixture.api.realtimeEnabled.last().isNotEmpty()) kotlinx.coroutines.delay(5) }
                fixture.controller.setAccountEnabled(id, true).join()
                assertTrue(fixture.container.store.state.profiles.single().settings.enabled)
                assertFalse(fixture.pushEnabled)
                assertFalse(fixture.api.requests.any { it == "token" || it.startsWith("availability:") })
                assertTrue(fixture.storage.routes().getValue(id).localAvailabilityOnly)
                assertFalse(id in fixture.controller.state.value.pendingAvailability)
            } finally { realtime.cancel() }
        }
    }

    @Test fun failedOrUnavailableMasterRequestNeverClaimsSuccess() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            val realtime = fixture.readyRealtime()
            try {
                fixture.api.masterFails = HostedGatewayProblem.Network
                fixture.controller.receiveCallsHere(id).join()
                assertEquals(HostedGatewayProblem.Network, fixture.controller.state.value.masterChangeProblems[id])
                assertTrue(fixture.controller.state.value.realtimeConnected)
                assertEquals("Office computer", fixture.controller.state.value.masterDevices[id]?.name)
                realtime.cancel()
                fixture.realtimeOffsetMillis.addAndGet(3_000)
                fixture.controller.expireRealtimeOnResume()
                val before = fixture.api.masterRequests.size
                fixture.controller.receiveCallsHere(id).join()
                assertEquals(before, fixture.api.masterRequests.size)
                assertFalse(id in fixture.controller.state.value.pendingMasterChanges)
            } finally { realtime.cancel() }
        }
    }

    @Test fun heldManualResponseAfterRegistrationLossIsDiscardedEvenIfServerAcceptedPreference() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            val realtime = fixture.readyRealtime()
            realtime.cancel()
            val entered = CountDownLatch(1); val release = CountDownLatch(1)
            fixture.api.onMasterPreference = { entered.countDown(); assertTrue(release.await(5, TimeUnit.SECONDS)) }
            val request = fixture.controller.receiveCallsHere(id)
            try {
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                val native = fixture.container.store.state.profiles.single().engineId!!
                fixture.engine.emit(Event.Registration(native, org.dringg.app.core.domain.RegistrationState.Failed, 503, "Lost registration"))
                release.countDown()
                withTimeout(5_000) { request.join() }
                assertEquals(session.installationId, fixture.api.realtimeMaster?.installationId) // server may already have committed
                assertEquals(HostedGatewayProblem.Conflict, fixture.controller.state.value.masterChangeProblems[id])
                assertFalse(fixture.controller.state.value.realtimeConnected)
                assertTrue(fixture.controller.state.value.masterDevices.isEmpty())
                assertFalse(id in fixture.controller.state.value.pendingMasterChanges)
            } finally { release.countDown(); request.cancel(); realtime.cancel() }
        }
    }

    @Test fun theMainReceiverAnswerNeverChangesTheHandoffCapability() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            fixture.api.handoffRevision = 5
            val realtime = fixture.readyRealtime()
            withTimeout(5_000) { while (!fixture.controller.handoffGateway.view().supported) kotlinx.coroutines.delay(10) }
            realtime.cancel()
            // The master answer has no handoff_revision (no header on that request): the capability is untouched.
            fixture.controller.receiveCallsHere(id).join()
            assertTrue("still supported after the main-receiver answer", fixture.controller.handoffGateway.view().supported)
        }
    }

    @Test fun freshOwnMasterObservationResolvesAnOldReceiveHereErrorWithoutOptimisticSuccess() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            fixture.readyRealtime().cancel()
            fixture.api.masterFails = HostedGatewayProblem.Network
            fixture.controller.receiveCallsHere(id).join()
            assertEquals(HostedGatewayProblem.Network, fixture.controller.state.value.masterChangeProblems[id])
            assertEquals("Office computer", fixture.controller.state.value.masterDevices[id]?.name)
            fixture.api.realtimeMaster = HostedMasterDevice(session.installationId, "This phone", HostedDeviceKind.Mobile)
            val realtime = fixture.controller.startRealtime("Phone")
            try {
                withTimeout(5_000) { fixture.controller.state.first { it.realtimeConnected && it.masterDevices[id]?.installationId == session.installationId } }
                assertNull(fixture.controller.state.value.masterChangeProblems[id])
            } finally { realtime.cancel() }
        }
    }

    @Test fun automaticSelectionFailureCannotBeInferredResolvedFromCurrentDestinationAlone() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            fixture.readyRealtime().cancel()
            fixture.api.masterFails = HostedGatewayProblem.Network
            fixture.controller.useAutomaticRinging(id).join()
            assertEquals(HostedGatewayProblem.Network, fixture.controller.state.value.masterChangeProblems[id])
            val realtime = fixture.controller.startRealtime("Phone")
            try {
                withTimeout(5_000) { fixture.controller.state.first { it.realtimeConnected } }
                assertEquals("Office computer", fixture.controller.state.value.masterDevices[id]?.name)
                assertEquals(HostedGatewayProblem.Network, fixture.controller.state.value.masterChangeProblems[id])
            } finally { realtime.cancel() }
        }
    }

    @Test fun heldManualResponseAfterCredentialProfileReplacementCannotPublishOldAccountAuthority() = runBlocking {
        Fixture { enrolled = session }.use { fixture ->
            val realtime = fixture.readyRealtime()
            realtime.cancel()
            val entered = CountDownLatch(1); val release = CountDownLatch(1)
            fixture.api.onMasterPreference = { entered.countDown(); assertTrue(release.await(5, TimeUnit.SECONDS)) }
            val request = fixture.controller.receiveCallsHere(id)
            try {
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                val previous = fixture.container.store.state.profiles.single()
                assertNull(fixture.container.queue.submit {
                    fixture.container.store.saveAccount(previous.settings.copy(username = "replacement"), "replacement-fixture")
                }.await())
                release.countDown()
                withTimeout(5_000) { request.join() }
                assertEquals(HostedGatewayProblem.Conflict, fixture.controller.state.value.masterChangeProblems[id])
                assertFalse(fixture.controller.state.value.realtimeConnected)
                assertTrue(fixture.controller.state.value.masterDevices.isEmpty())
                assertFalse(id in fixture.controller.state.value.pendingMasterChanges)
                assertEquals("replacement", fixture.container.store.state.profiles.single().settings.username)
                assertEquals("replacement-fixture", fixture.container.secrets.password(id))
            } finally { release.countDown(); request.cancel(); realtime.cancel() }
        }
    }

    @Test fun heldPostAdoptionManualResponseIsAlsoFencedByNativeRegistrationInputs() = runBlocking {
        Fixture(initialToken = null) { enrolled = session }.use { fixture ->
            val realtime = fixture.readyRealtime()
            fixture.api.requiresGatewayRoute = true
            val previous = fixture.container.store.state.profiles.single()
            val entered = CountDownLatch(1); val release = CountDownLatch(1)
            fixture.api.onMasterPreference = {
                if (fixture.api.routeProvided) { entered.countDown(); assertTrue(release.await(5, TimeUnit.SECONDS)) }
            }
            val request = fixture.controller.receiveCallsHere(id)
            try {
                val replacement = withTimeout(5_000) { fixture.container.store.stateFlow.first {
                    it.profiles.single().engineId != previous.engineId
                }.profiles.single() }
                val native = replacement.engineId!!
                fixture.engine.emit(Event.Registration(native, org.dringg.app.core.domain.RegistrationState.Registered, 200, "OK"))
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                realtime.cancel()
                fixture.engine.emit(Event.Registration(native, org.dringg.app.core.domain.RegistrationState.Failed, 503, "Lost gateway registration"))
                release.countDown()
                withTimeout(5_000) { request.join() }
                assertTrue(fixture.controller.isRouted(id))
                assertTrue(id in fixture.controller.state.value.localAvailabilityOnly)
                assertEquals(HostedGatewayProblem.Conflict, fixture.controller.state.value.masterChangeProblems[id])
                assertTrue(fixture.controller.state.value.masterDevices.isEmpty())
                assertFalse(id in fixture.controller.state.value.pendingMasterChanges)
            } finally { release.countDown(); request.cancel(); realtime.cancel() }
        }
    }

    @Test fun oldHeldReplyCannotReplaceConfirmedManualMasterAndNativeChangesWakeWithoutBackoff() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            val realtime = fixture.readyRealtime()
            val entered = CountDownLatch(1); val release = CountDownLatch(1)
            val once = java.util.concurrent.atomic.AtomicBoolean()
            fixture.api.onRealtimeResponse = { after ->
                if (after != null && once.compareAndSet(false, true)) {
                    val old = HostedRealtimeSnapshot(1, 3, listOf(HostedRealtimeAccount(created.remoteId, "Office", fixture.api.realtimeMaster)), emptyList())
                    entered.countDown(); assertTrue(release.await(5, TimeUnit.SECONDS)); old
                } else null
            }
            try {
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                val request = fixture.controller.receiveCallsHere(id)
                assertTrue(id in fixture.controller.state.value.pendingMasterChanges)
                release.countDown()
                withTimeout(5_000) { request.join() }
                withTimeout(2_000) { while (fixture.api.realtimeReady.size < 4) kotlinx.coroutines.delay(10) }
                assertEquals(session.installationId, fixture.controller.state.value.masterDevices[id]?.installationId)
                val before = fixture.api.realtimeReady.size
                val native = fixture.container.store.state.profiles.single().engineId!!
                val started = System.nanoTime()
                fixture.engine.emit(Event.Registration(native, org.dringg.app.core.domain.RegistrationState.Failed, 503, "Fixture"))
                withTimeout(1_100) { while (fixture.api.realtimeReady.size == before || fixture.api.realtimeReady.last().isNotEmpty()) kotlinx.coroutines.delay(5) }
                val elapsed = (System.nanoTime() - started) / 1_000_000
                assertTrue("Native readiness refresh must bypass network backoff: ${elapsed}ms", elapsed < 1_100)
                println("Android realtime native-readiness wake: ${elapsed}ms")
            } finally { release.countDown(); realtime.cancel() }
        }
    }

    @Test fun receiveHereAdoptsOnlyExistingRouteAndWaitsForNativeRegistrationBeforeSelecting() = runBlocking {
        Fixture(initialToken = null) { enrolled = session }.use { fixture ->
            val realtime = fixture.readyRealtime()
            fixture.api.requiresGatewayRoute = true
            val previous = fixture.container.store.state.profiles.single()
            fixture.api.onExistingRoute = { assertTrue(fixture.api.realtimeReady.last().isEmpty()) }
            val request = fixture.controller.receiveCallsHere(id)
            try {
                val replacement = withTimeout(5_000) { fixture.container.store.stateFlow.first {
                    it.profiles.single().engineId != previous.engineId
                }.profiles.single() }
                assertEquals(1, fixture.api.masterRequests.size)
                withTimeout(1_250) { fixture.controller.state.first { it.masterDevices[id]?.name == "Office computer" } }
                assertEquals("Office computer", fixture.controller.state.value.masterDevices[id]?.name)
                assertTrue(id in fixture.controller.state.value.pendingMasterChanges)
                assertTrue(fixture.engine.calls().contains("removeAccountIfIdle:${previous.engineId!!.raw}"))
                assertFalse(fixture.engine.calls().contains("removeAccount:${previous.engineId!!.raw}"))
                assertEquals(previous.settings, replacement.settings)
                assertEquals("provider-fixture", fixture.container.secrets.password(id))
                assertFalse(fixture.pushEnabled)
                assertFalse(fixture.api.requests.any { it == "token" || it.startsWith("account:") })
                fixture.engine.emit(Event.Registration(replacement.engineId!!, org.dringg.app.core.domain.RegistrationState.Registered, 200, "OK"))
                withTimeout(5_000) { request.join() }
                assertEquals(2, fixture.api.masterRequests.size)
                assertEquals(session.installationId, fixture.controller.state.value.masterDevices[id]?.installationId)
                assertTrue(fixture.controller.isRouted(id))
            } finally { realtime.cancel(); request.cancel() }
        }
    }

    private inner class Storage : HostedGatewayStorage {
        var enrolled: HostedGatewaySession? = null
        val values = mutableMapOf<Uuid, HostedCreatedAccount>()
        var entered: CountDownLatch? = null
        var release: CountDownLatch? = null
        var readFails = false
        var failSessionRemovalOnce = false
        var tokenRemovalPending = false
        val availability = mutableMapOf<Uuid, Pair<Boolean, Boolean>>()
        val revisions = mutableMapOf<Uuid, Int>()
        override fun session(): HostedGatewaySession? = enrolled
        override fun saveSession(session: HostedGatewaySession) { enrolled = session }
        override fun routes(): Map<Uuid, HostedRouteMetadata> {
            entered?.countDown()
            release?.await(5, TimeUnit.SECONDS)
            if (readFails) throw HostedGatewayFailure(HostedGatewayProblem.Storage)
            return values.mapValues { (id, value) ->
                HostedRouteMetadata(id, value.remoteId, revisions[id] ?: value.revision, value.route.username, value.route.domain,
                    availability[id]?.first ?: true, availability[id]?.second ?: false, value.localAvailabilityOnly)
            }
        }
        override fun saveRoute(account: Uuid, created: HostedCreatedAccount) { values[account] = created }
        override fun route(account: Uuid): GatewayRoute? = values[account]?.let { value -> GatewayRoute(value.route.username, value.route.domain, value.route.password,
            availability[account]?.first ?: true, value.remoteId) }
        override fun saveAvailability(account: Uuid, enabled: Boolean, pending: Boolean, revision: Int?) {
            availability[account] = enabled to pending
            revision?.let { revisions[account] = it }
        }
        override fun pendingTokenRemoval() = tokenRemovalPending
        override fun setPendingTokenRemoval(pending: Boolean) { tokenRemovalPending = pending }
        override fun removeRoute(account: Uuid) { values.remove(account) }
        override fun clearRoutes() { values.clear() }
        override fun removeSession() {
            if (failSessionRemovalOnce) {
                failSessionRemovalOnce = false
                throw HostedGatewayFailure(HostedGatewayProblem.Storage)
            }
            enrolled = null
        }
    }

    private class CountingSecrets : SecretStore {
        private val contents = InMemorySecretStore()
        val reads = AtomicInteger()
        override fun password(account: Uuid): String? { reads.incrementAndGet(); return contents.password(account) }
        override fun setPassword(password: String, account: Uuid) { contents.setPassword(password, account) }
        override fun deletePassword(account: Uuid) { contents.deletePassword(account) }
    }

    private class ControllerEngine : FakeEngine() {
        val registrationAttempts = AtomicInteger()
        @Volatile var beforeRegistered: ((AccountId, Boolean) -> Unit)? = null
        @Volatile var afterRegistered: ((AccountId, Boolean) -> Unit)? = null
        override fun setRegistered(id: AccountId, registered: Boolean) {
            if (registered) registrationAttempts.incrementAndGet()
            beforeRegistered?.invoke(id, registered)
            super.setRegistered(id, registered)
            afterRegistered?.invoke(id, registered)
        }
    }

    private inner class Fixture(initialToken: String? = "fixture-token", initiallyRunning: Boolean = true,
        automatic: Boolean = false, refreshMillis: Long = 15_000, configure: Storage.() -> Unit = {}) : AutoCloseable {
        val engine = ControllerEngine()
        val secrets = CountingSecrets()
        val container = AppContainer.injected(engine, { sink -> engine.setEventSink(sink) }, secrets = secrets)
        val api = Api()
        val storage = Storage().apply(configure)
        var pushEnabled = false
        var registrationToken = initialToken
        val nowSeconds = java.util.concurrent.atomic.AtomicLong(1_794_851_468)
        val realtimeOffsetMillis = java.util.concurrent.atomic.AtomicLong()
        private val realtimeOrigin = System.nanoTime() / 1_000_000
        fun realtimeMillis() = System.nanoTime() / 1_000_000 - realtimeOrigin + 1_000 + realtimeOffsetMillis.get()
        var identityClears = 0
        var identityClearFails = false
        val controller: HostedGatewayController
        private val controllerAttached = CountDownLatch(1)
        private fun appliedGatewayForFake(config: org.dringg.app.core.domain.AccountConfiguration): org.dringg.app.core.engine.AppliedGatewayIdentity? {
            assertTrue(controllerAttached.await(5, TimeUnit.SECONDS))
            return config.uuid?.takeIf(controller::isRouted)?.let { id -> storage.route(id)?.let { route ->
                org.dringg.app.core.engine.AppliedGatewayIdentity(route.remoteId!!, route.username, route.domain)
            } }
        }
        init {
            container.holder.target = engine
            engine.setEventSink(container.store::applyEvent)
            if (initiallyRunning) {
                container.store.start()
                assertNull(container.store.saveAccount(original, "provider-fixture"))
            }
            engine.gatewayRouteOnAdd = { appliedGatewayForFake(it) != null }
            engine.gatewayIdentityOnAdd = ::appliedGatewayForFake
            controller = HostedGatewayController(container, api, storage, domain, { pushEnabled },
                { pushEnabled = true; true }, { pushEnabled = false; true }, { registrationToken },
                automaticEnrollment = { api.requests += if (automatic) "automaticEnrollment" else "enroll"; session },
                clearEnrollmentIdentity = { if (identityClearFails) throw HostedGatewayFailure(HostedGatewayProblem.Storage); identityClears++ },
                statusClockSeconds = nowSeconds::get, visibleRefreshMillis = refreshMillis, realtimeClockMillis = ::realtimeMillis)
            controllerAttached.countDown()
        }
        suspend fun enroll() { controller.connectRealtime().join(); controller.startPush().join() }
        suspend fun loaded() { withTimeout(5000) { controller.state.first { it.loaded } } }
        suspend fun refreshed() { withTimeout(5000) { controller.state.first { it.awaitingReconfiguration.isEmpty() } } }
        override fun close() { container.queue.close(); container.scope.cancel() }
    }

    @Test fun coldRouteLoadingDoesNotReaddAnAccountRestoredWhileVaultWasLoading() = runBlocking {
        val entered = CountDownLatch(1)
        val release = CountDownLatch(1)
        Fixture(initiallyRunning = false) {
            enrolled = session
            values[id] = created
            this.entered = entered
            this.release = release
        }.use { fixture ->
            try {
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                fixture.container.store.start()
                assertNull(fixture.container.store.saveAccount(original, "provider-fixture"))
                val firstAdds = fixture.engine.addedConfigs().size
                release.countDown()
                withContext(Dispatchers.IO) { fixture.controller.route(original.configuration()) }
                fixture.loaded()
                fixture.refreshed()
                assertEquals("Loading cached routes must not replace a correctly restored native account", firstAdds, fixture.engine.addedConfigs().size)
            } finally { release.countDown() }
        }
    }

    @Test fun attachingHostedControllerToAlreadyRunningAccountsStillRefreshesTheirRoutes() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            withContext(Dispatchers.IO) { fixture.controller.route(original.configuration()) }
            fixture.loaded()
            fixture.refreshed()
            assertEquals(2, fixture.engine.addedConfigs().size)
        }
    }

    @Test fun replacementCreatedDuringVaultLoadingDoesNotReceiveAnOldAccountRefresh() = runBlocking {
        val entered = CountDownLatch(1)
        val release = CountDownLatch(1)
        Fixture {
            enrolled = session
            values[id] = created
            this.entered = entered
            this.release = release
        }.use { fixture ->
            try {
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                assertNull(fixture.container.store.saveAccount(original, null))
                val replacementAdds = fixture.engine.addedConfigs().size
                release.countDown()
                withContext(Dispatchers.IO) { fixture.controller.route(original.configuration()) }
                fixture.loaded()
                fixture.refreshed()
                assertEquals(replacementAdds, fixture.engine.addedConfigs().size)
            } finally { release.countDown() }
        }
    }

    @Test fun automaticEnrollmentAndConsentedAccountUploadPreserveOriginalProviderAndPassword() = runBlocking {
        Fixture().use { fixture ->
            fixture.loaded()
            assertTrue(fixture.api.requests.isEmpty())
            fixture.enroll()
            assertEquals(listOf("enroll", "token"), fixture.api.requests)
            fixture.controller.enableAccount(id).join()
            fixture.refreshed()
            assertEquals("provider-fixture", fixture.api.receivedPassword)
            assertEquals("provider-fixture", fixture.container.secrets.password(id))
            assertEquals(original.domain, fixture.container.store.state.profiles.single().settings.domain)
            assertEquals("route-fixture", fixture.controller.route(original.configuration())!!.password)
            assertFalse(fixture.controller.state.value.toString().contains("provider-fixture"))
            assertFalse(fixture.controller.state.value.toString().contains("route-fixture"))
            assertFalse(session.toString().contains(session.bearer))
        }
    }

    @Test fun failingRemoteRemovalKeepsRouteAndSecretUntilExplicitRetrySucceeds() = runBlocking {
        Fixture().use { fixture ->
            fixture.loaded()
            fixture.enroll()
            fixture.controller.enableAccount(id).join()
            fixture.refreshed()
            fixture.api.deleteFails = true
            fixture.controller.disableAccount(id).join()
            assertTrue(fixture.controller.isRouted(id))
            assertEquals(HostedGatewayProblem.Network, fixture.controller.state.value.problem)
            assertTrue(fixture.storage.values.containsKey(id))
            fixture.api.deleteFails = false
            fixture.controller.disableAccount(id).join()
            fixture.refreshed()
            assertFalse(fixture.controller.isRouted(id))
            assertFalse(fixture.storage.values.containsKey(id))
            assertEquals("provider-fixture", fixture.container.secrets.password(id))
            assertNull(fixture.controller.route(original.configuration()))
        }
    }

    @Test fun gatewayReconfigurationWaitsForLiveCallToEnd() = runBlocking {
        Fixture().use { fixture ->
            fixture.loaded()
            fixture.enroll()
            fixture.api.onCreate = {
                fixture.engine.emit(Event.CallStateChanged(CallId(90), AccountId(1), CallState.Active, CallDirection.Incoming, "sip:caller@example.com", 200, ""))
            }
            val before = fixture.engine.addedConfigs().size
            fixture.controller.enableAccount(id).join()
            assertEquals(before, fixture.engine.addedConfigs().size)
            assertTrue(id in fixture.controller.state.value.awaitingReconfiguration)
            fixture.engine.emit(Event.CallStateChanged(CallId(90), AccountId(1), CallState.Ended, CallDirection.Incoming, "sip:caller@example.com", 200, ""))
            fixture.refreshed()
            assertTrue(fixture.engine.addedConfigs().size > before)
        }
    }

    @Test fun tokenPostingRequiresEnrollmentAndDisconnectRetainsLocalStateOnNetworkFailure() = runBlocking {
        Fixture().use { fixture ->
            fixture.loaded()
            fixture.controller.synchronizeToken("fixture-token")
            fixture.enroll()
            withTimeout(5000) { fixture.controller.state.first { !it.busy && it.enrolled } }
            assertEquals("enroll", fixture.api.requests.first())
            assertTrue(fixture.api.requests.contains("token"))
            fixture.controller.enableAccount(id).join()
            fixture.refreshed()
            fixture.api.deleteFails = true
            fixture.controller.disconnect().join()
            assertTrue(fixture.controller.state.value.enrolled)
            assertTrue(fixture.controller.isRouted(id))
            fixture.api.deleteFails = false
            fixture.controller.disconnect().join()
            fixture.refreshed()
            assertFalse(fixture.controller.state.value.enrolled)
            assertFalse(fixture.controller.isRouted(id))
            assertNull(fixture.storage.enrolled)
            assertEquals("provider-fixture", fixture.container.secrets.password(id))
        }
    }

    @Test fun nativeRouteResolutionWaitsForStoredMetadataInsteadOfRegisteringDirect() = runBlocking {
        val entered = CountDownLatch(1)
        val release = CountDownLatch(1)
        val worker = Executors.newSingleThreadExecutor()
        try {
            Fixture {
                enrolled = session
                values[id] = created
                this.entered = entered
                this.release = release
            }.use { fixture ->
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                val started = CountDownLatch(1)
                val route = worker.submit<GatewayRoute?> { started.countDown(); fixture.controller.route(original.configuration()) }
                assertTrue(started.await(5, TimeUnit.SECONDS))
                assertFalse("Must not fall back to direct SIP while secure routing is loading", route.isDone)
                release.countDown()
                assertEquals(domain, route.get(5, TimeUnit.SECONDS)!!.domain)
                fixture.loaded()
            }
        } finally {
            release.countDown()
            worker.shutdownNow()
        }
    }

    @Test fun unreadableRoutingMetadataFailsClosedInsteadOfRegisteringDirect() = runBlocking {
        Fixture { readFails = true }.use { fixture ->
            fixture.loaded()
            assertFalse(fixture.controller.isRouted(id))
            assertTrue("Unknown hosted routing must protect the original account and credential", fixture.controller.requiresHostedCleanup(id))
            try { fixture.controller.route(original.configuration()); fail("Unreadable hosted routing fell back to direct SIP") }
            catch (_: EngineException) { }
            assertEquals(HostedGatewayProblem.Storage, fixture.controller.state.value.problem)
        }
    }

    @Test fun choosingHostedRoutingForAnOffAccountKeepsItOff() = runBlocking {
        Fixture().use { fixture ->
            fixture.loaded()
            fixture.enroll()
            fixture.container.queue.submit { fixture.container.store.setAccountEnabled(false, id) }.await()
            fixture.controller.enableAccount(id).join()
            fixture.refreshed()
            assertTrue(fixture.controller.isRouted(id))
            assertFalse(fixture.controller.route(original.configuration())!!.desiredEnabled)
            assertFalse(fixture.container.store.state.profiles.single().settings.enabled)
            assertTrue(fixture.api.requests.contains("availability:false"))
        }
    }

    @Test fun idempotentRemoteRevocationCanRetryAfterLocalSecureCleanupFails() = runBlocking {
        Fixture().use { fixture ->
            fixture.loaded()
            fixture.enroll()
            fixture.controller.enableAccount(id).join()
            fixture.refreshed()
            fixture.storage.failSessionRemovalOnce = true
            fixture.controller.disconnect().join()
            assertEquals(HostedGatewayProblem.Storage, fixture.controller.state.value.problem)
            assertTrue(fixture.controller.state.value.enrolled)
            fixture.controller.disconnect().join()
            fixture.refreshed()
            assertEquals(2, fixture.api.requests.count { it == "revoke" })
            assertFalse(fixture.controller.state.value.enrolled)
            assertFalse(fixture.controller.isRouted(id))
            assertNull(fixture.storage.enrolled)
            assertEquals("provider-fixture", fixture.container.secrets.password(id))
        }
    }

    @Test fun staleConfirmationCannotMutateRemoteHostedAccountsDuringACall() = runBlocking {
        Fixture().use { fixture ->
            fixture.loaded()
            fixture.enroll()
            fixture.engine.emit(Event.CallStateChanged(CallId(91), AccountId(1), CallState.Active, CallDirection.Incoming, "sip:caller@example.com", 200, ""))
            val beforeEnable = fixture.api.requests.size
            fixture.controller.enableAccount(id).join()
            assertEquals(beforeEnable, fixture.api.requests.size)
            assertEquals(HostedGatewayProblem.CallInProgress, fixture.controller.state.value.problem)
            assertFalse(fixture.controller.isRouted(id))
            fixture.engine.emit(Event.CallStateChanged(CallId(91), AccountId(1), CallState.Ended, CallDirection.Incoming, "sip:caller@example.com", 200, ""))
            fixture.controller.enableAccount(id).join()
            fixture.refreshed()
            fixture.engine.emit(Event.CallStateChanged(CallId(92), AccountId(1), CallState.Active, CallDirection.Incoming, "sip:caller@example.com", 200, ""))
            val beforeRemoval = fixture.api.requests.filter { it != "status" }
            fixture.controller.disableAccount(id).join()
            fixture.controller.disconnect().join()
            assertEquals(beforeRemoval, fixture.api.requests.filter { it != "status" })
            assertTrue(fixture.controller.isRouted(id))
            assertTrue(fixture.controller.state.value.enrolled)
            assertEquals(HostedGatewayProblem.CallInProgress, fixture.controller.state.value.problem)
        }
    }

    @Test fun providerUploadWaitsForCurrentTokenAcknowledgementWithoutReadingProviderSecret() = runBlocking {
        Fixture(initialToken = null).use { fixture ->
            fixture.loaded()
            fixture.enroll()
            assertTrue(fixture.controller.state.value.enrolled)
            assertFalse(fixture.controller.state.value.pushRegistered)
            val readsBefore = fixture.secrets.reads.get()
            fixture.controller.enableAccount(id).join()
            assertEquals(HostedGatewayProblem.PushRegistrationPending, fixture.controller.state.value.problem)
            assertEquals(readsBefore, fixture.secrets.reads.get())
            assertFalse(fixture.api.requests.any { it.startsWith("account:") })

            fixture.registrationToken = "fixture-token"
            fixture.controller.synchronizeToken("fixture-token")
            withTimeout(5000) { fixture.controller.state.first { it.pushRegistered } }
            assertNull(fixture.controller.state.value.problem)
            fixture.controller.enableAccount(id).join()
            fixture.refreshed()
            assertTrue(fixture.controller.isRouted(id))

            val entered = CountDownLatch(1)
            val release = CountDownLatch(1)
            fixture.api.onRegisterToken = { entered.countDown(); release.await(5, TimeUnit.SECONDS) }
            fixture.registrationToken = "rotated-fixture"
            fixture.controller.synchronizeToken("rotated-fixture")
            try {
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                assertFalse("A rotated token must await a new server acknowledgement", fixture.controller.state.value.pushRegistered)
            } finally { release.countDown() }
            withTimeout(5000) { fixture.controller.state.first { it.pushRegistered } }
            fixture.pushEnabled = false
            fixture.controller.pushDisabled()
            assertFalse(fixture.controller.state.value.pushRegistered)
            assertFalse(fixture.controller.state.value.pushEnabled)
        }
    }
    @Test fun oneConsentAutomaticallyEnrollsAndAcknowledgesTokenBeforeReadingProviderSecret() = runBlocking {
        Fixture(automatic = true).use { fixture ->
            fixture.loaded()
            fixture.controller.enableAccount(id).join()
            fixture.refreshed()
            assertEquals(listOf("automaticEnrollment", "token", "account:$id", "status"), fixture.api.requests)
            assertTrue(fixture.controller.state.value.enrolled)
            assertEquals("provider-fixture", fixture.container.secrets.password(id))
            assertFalse(fixture.controller.state.value.toString().contains(session.bearer))
        }
    }

    @Test fun offUnregistersAndPersistsLocallyBeforeRemotePauseAndRetainsRouteOnFailure() = runBlocking {
        Fixture().use { fixture ->
            fixture.loaded(); fixture.enroll(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
            fixture.api.availabilityFails = true
            fixture.api.onAvailability = { enabled ->
                assertFalse(enabled)
                assertFalse(fixture.container.store.state.profiles.single().settings.enabled)
                assertTrue(fixture.engine.calls().any { it.startsWith("setRegistered:") && it.endsWith(":false") })
                assertEquals(false to true, fixture.storage.availability[id])
            }
            fixture.controller.setAccountEnabled(id, false).join()
            assertTrue(fixture.controller.isRouted(id))
            assertFalse(fixture.controller.route(original.configuration())!!.desiredEnabled)
            assertTrue(id in fixture.controller.state.value.pendingAvailability)
            assertEquals(HostedGatewayProblem.Network, fixture.controller.state.value.problem)
            fixture.api.availabilityFails = false
            fixture.controller.retryAvailability(id).join()
            assertFalse(id in fixture.controller.state.value.pendingAvailability)
            assertEquals(HostedProviderStatus.Disabled, fixture.controller.state.value.accountStatuses[id]?.providerStatus)
            assertTrue(fixture.controller.isRouted(id))
        }
    }

    @Test fun lateRegisteredEventsCannotChangeDesiredOffOrMakeProviderAppearRegistered() = runBlocking {
        Fixture().use { fixture ->
            fixture.loaded(); fixture.enroll(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
            fixture.controller.setAccountEnabled(id, false).join()
            val native = fixture.container.store.state.profiles.single().engineId!!
            fixture.engine.emit(Event.Registration(native, org.dringg.app.core.domain.RegistrationState.Registered, 200, "OK"))
            assertFalse(fixture.controller.state.value.desiredEnabled[id]!!)
            assertEquals(HostedPhoneConnection.Off, HostedAccountPresentation.phone(false, org.dringg.app.core.domain.RegistrationState.Registered))
            fixture.api.statusOverride = HostedAccountStatus(created.remoteId, 1, true, HostedProviderStatus.Registered, 1_794_851_468, true)
            fixture.controller.refreshStatuses().join()
            assertEquals(HostedProviderStatus.Disabled, fixture.controller.state.value.accountStatuses[id]?.providerStatus)
        }
    }

    @Test fun disconnectDisablesHostedProfilesBeforeRevocationAndRetriedIdentityCleanupIsSafe() = runBlocking {
        Fixture().use { fixture ->
            fixture.loaded(); fixture.enroll(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
            fixture.identityClearFails = true
            fixture.controller.disconnect().join()
            assertFalse(fixture.container.store.state.profiles.single().settings.enabled)
            assertTrue(fixture.controller.isRouted(id))
            assertTrue(fixture.storage.enrolled != null)
            fixture.identityClearFails = false
            fixture.controller.disconnect().join(); fixture.refreshed()
            assertFalse(fixture.controller.state.value.enrolled)
            assertFalse(fixture.container.store.state.profiles.single().settings.enabled)
            assertEquals(1, fixture.identityClears)
            assertEquals("provider-fixture", fixture.container.secrets.password(id))
        }
    }

    @Test fun lastRouteTokenCleanupCanRetryAfterRouteWasAlreadyRemoved() = runBlocking {
        Fixture().use { fixture ->
            fixture.loaded(); fixture.enroll(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
            fixture.api.tokenDeleteFails = true
            fixture.controller.disableAccount(id).join()
            assertFalse(fixture.controller.isRouted(id))
            assertTrue(fixture.controller.state.value.cleanupPending)
            assertTrue(fixture.storage.tokenRemovalPending)
            fixture.api.tokenDeleteFails = false
            fixture.controller.retryCleanup().join()
            assertFalse(fixture.controller.state.value.cleanupPending)
            assertFalse(fixture.pushEnabled)
        }
    }

    @Test fun preexistingCallBlocksAvailabilityBeforeLocalOrRemoteChanges() = runBlocking {
        Fixture().use { fixture ->
            fixture.loaded(); fixture.enroll(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
            fixture.engine.emit(Event.CallStateChanged(CallId(51), AccountId(1), CallState.Incoming, CallDirection.Incoming, "sip:fixture@example.test", 0, ""))
            val requests = fixture.api.requests.filter { it != "status" }
            fixture.controller.setAccountEnabled(id, false).join()
            assertEquals(requests, fixture.api.requests.filter { it != "status" })
            assertTrue(fixture.container.store.state.profiles.single().settings.enabled)
            assertTrue(fixture.controller.state.value.desiredEnabled[id]!!)
        }
    }

    @Test fun pendingOffIntentSurvivesColdLoadingAndIsRetriedWithoutDirectFallback() = runBlocking {
        Fixture {
            enrolled = session
            values[id] = created
            availability[id] = false to true
        }.use { fixture ->
            fixture.loaded()
            withTimeout(5_000) { fixture.controller.state.first { id !in it.pendingAvailability && it.desiredEnabled[id] == false } }
            assertFalse(fixture.container.store.state.profiles.single().settings.enabled)
            assertFalse(fixture.controller.route(original.configuration())!!.desiredEnabled)
            assertTrue(fixture.controller.isRouted(id))
            assertTrue(fixture.api.requests.contains("availability:false"))
        }
    }

    @Test fun resumeRebuildsPausedNativeAccountBeforeEnablingProvider() = runBlocking {
        Fixture().use { fixture ->
            fixture.loaded(); fixture.enroll(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
            fixture.controller.setAccountEnabled(id, false).join()
            val before = fixture.engine.addedConfigs().size
            fixture.api.onAvailability = { enabled ->
                if (enabled) {
                    assertTrue(fixture.container.store.state.profiles.single().settings.enabled)
                    assertEquals(before + 1, fixture.engine.addedConfigs().size)
                }
            }
            fixture.controller.setAccountEnabled(id, true).join()
            assertTrue(fixture.controller.route(original.configuration())!!.desiredEnabled)
            assertTrue(fixture.controller.state.value.desiredEnabled[id]!!)
        }
    }

    @Test fun nativeUnregisterFailureKeepsEncryptedOffIntentAndDoesNotPretendProviderIsPaused() = runBlocking {
        Fixture().use { fixture ->
            fixture.loaded(); fixture.enroll(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
            fixture.engine.failOp("setRegistered", org.dringg.app.core.domain.EngineException.fromStatus(2, "fixture"))
            fixture.controller.setAccountEnabled(id, false).join()
            assertEquals(false to true, fixture.storage.availability[id])
            assertTrue(fixture.controller.isRouted(id))
            assertFalse(fixture.controller.route(original.configuration())!!.desiredEnabled)
            assertTrue(fixture.container.store.state.profiles.single().settings.enabled)
            assertFalse(fixture.api.requests.contains("availability:false"))
            assertEquals(HostedPhoneConnection.Disconnecting, HostedAccountPresentation.phone(false,
                org.dringg.app.core.domain.RegistrationState.Registered, true))
            assertEquals(HostedProviderDisplay.PausePending, HostedAccountPresentation.provider(false, true,
                fixture.controller.state.value.accountStatuses[id]))
        }
    }

    @Test fun coldPendingPauseWaitsForProfilesRestoredAfterRunningWasPublished() = runBlocking {
        val entered = CountDownLatch(1)
        val release = CountDownLatch(1)
        val engine = object : FakeEngine() {
            override fun savedAccounts(): List<org.dringg.app.core.domain.SavedAccount> {
                entered.countDown()
                assertTrue(release.await(5, TimeUnit.SECONDS))
                return listOf(original.saved())
            }
        }
        val secrets = InMemorySecretStore().apply { setPassword("provider-fixture", id) }
        val container = AppContainer.injected(engine, engine::setEventSink, secrets = secrets)
        container.holder.target = engine
        val storage = Storage().apply {
            enrolled = session; values[id] = created; availability[id] = false to true
        }
        val api = Api()
        val controller = HostedGatewayController(container, api, storage, domain, { false }, { true }, { true }, { "fixture-token" })
        try {
            container.queue.submit { container.store.start() }
            assertTrue(entered.await(5, TimeUnit.SECONDS))
            withTimeout(5_000) { controller.state.first { it.loaded } }
            assertEquals(EngineStatus.Running, container.store.state.engine)
            assertTrue(container.store.state.profiles.isEmpty())
            assertFalse(api.requests.contains("availability:false"))
            release.countDown()
            withTimeout(5_000) { controller.state.first { id !in it.pendingAvailability && it.desiredEnabled[id] == false } }
            assertFalse(container.store.state.profiles.single().settings.enabled)
            assertEquals(1, api.requests.count { it == "availability:false" })
            assertTrue(controller.isRouted(id))
        } finally { release.countDown(); container.queue.close(); container.scope.cancel() }
    }

    @Test fun asynchronousTokenCompletesTheSingleConsentedSetupWithoutAnotherTap() = runBlocking {
        Fixture(initialToken = null, automatic = true).use { fixture ->
            fixture.loaded()
            val reads = fixture.secrets.reads.get()
            fixture.controller.enableAccount(id).join()
            assertTrue(id in fixture.controller.state.value.setupPending)
            assertEquals(reads, fixture.secrets.reads.get())
            assertFalse(fixture.api.requests.any { it.startsWith("account:") })
            fixture.registrationToken = "fixture-token"
            fixture.controller.synchronizeToken("fixture-token")
            withTimeout(5_000) { fixture.controller.state.first { id in it.routed && id !in it.setupPending } }
            assertEquals(1, fixture.api.requests.count { it.startsWith("account:") })
            assertEquals(1, fixture.api.requests.count { it == "automaticEnrollment" })
        }
    }

    @Test fun cancelledPendingConsentCannotUploadWhenTokenArrivesLater() = runBlocking {
        Fixture(initialToken = null, automatic = true).use { fixture ->
            fixture.loaded(); fixture.controller.enableAccount(id).join()
            fixture.controller.cancelSetup(id).join()
            fixture.registrationToken = "fixture-token"
            fixture.controller.synchronizeToken("fixture-token")
            withTimeout(5_000) { fixture.controller.state.first { it.pushRegistered } }
            assertFalse(fixture.api.requests.any { it.startsWith("account:") })
            assertFalse(fixture.controller.isRouted(id))
        }
    }

    @Test fun editingSavedAccountWhileTokenIsPendingRequiresFreshConsent() = runBlocking {
        Fixture(initialToken = null, automatic = true).use { fixture ->
            fixture.loaded(); fixture.controller.enableAccount(id).join()
            fixture.container.queue.submit { fixture.container.store.saveAccount(original.copy(domain = "changed.example:5061"), "new-private-fixture") }.await()
            fixture.registrationToken = "fixture-token"
            fixture.controller.synchronizeToken("fixture-token")
            withTimeout(5_000) { fixture.controller.state.first { id !in it.setupPending } }
            assertFalse(fixture.api.requests.any { it.startsWith("account:") })
            assertEquals(HostedGatewayProblem.Conflict, fixture.controller.state.value.problem)
            assertFalse(fixture.controller.state.value.toString().contains("new-private-fixture"))
        }
    }

    @Test fun changedSettingsDuringUploadNeverAttachStaleReturnedGatewayCredentials() = runBlocking {
        Fixture(automatic = true).use { fixture ->
            fixture.loaded()
            fixture.api.onCreate = {
                assertNull(fixture.container.store.saveAccount(original.copy(domain = "changed.example:5061"), "new-private-fixture"))
            }
            fixture.controller.enableAccount(id).join()
            assertFalse(fixture.controller.isRouted(id))
            assertFalse(fixture.storage.values.containsKey(id))
            assertEquals(HostedGatewayProblem.Cleanup, fixture.controller.state.value.problem)
            assertEquals("changed.example:5061", fixture.container.store.state.profiles.single().settings.domain)
            assertFalse("A shared remote account must not be auto-deleted", fixture.api.requests.contains("delete"))
        }
    }

    @Test fun replacedNativeIdentityDuringUploadNeverAttachesStaleRouteEvenWithSameSettings() = runBlocking {
        Fixture(automatic = true).use { fixture ->
            fixture.loaded()
            val before = fixture.container.store.state.profiles.single().engineId
            fixture.api.onCreate = {
                val settings = fixture.container.store.state.profiles.single().settings
                assertNull(fixture.container.store.saveAccount(settings, null))
            }
            fixture.controller.enableAccount(id).join()
            assertFalse(fixture.controller.isRouted(id))
            assertTrue(before != fixture.container.store.state.profiles.single().engineId)
            assertEquals(HostedGatewayProblem.Cleanup, fixture.controller.state.value.problem)
            assertFalse(fixture.api.requests.contains("delete"))
        }
    }

    @Test fun resumeDiscardsAnExpiredMasterEvenWhenTheNetworkRequestIsStillBlocked() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            fixture.loaded(); fixture.refreshed()
            val entered = CountDownLatch(1)
            val release = CountDownLatch(1)
            val job = fixture.controller.startRealtime("Phone")
            try {
                withTimeout(5_000) { fixture.controller.state.first { it.realtimeConnected } }
                fixture.api.onRealtime = { entered.countDown(); release.await(5, TimeUnit.SECONDS) }
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                fixture.realtimeOffsetMillis.addAndGet(3_000)
                fixture.controller.expireRealtimeOnResume()
                assertFalse(fixture.controller.state.value.realtimeConnected)
                assertTrue(fixture.controller.state.value.masterDevices.isEmpty())
            } finally { job.cancel(); release.countDown() }
        }
    }

    @OptIn(kotlinx.coroutines.ExperimentalCoroutinesApi::class)
    @Test fun actualViewModelBlocksPendingSetupEditsDeleteAvailabilityAndAlreadyOpenFormSave() = runBlocking {
        kotlinx.coroutines.Dispatchers.setMain(kotlinx.coroutines.test.UnconfinedTestDispatcher())
        try {
            Fixture(initialToken = null, automatic = true).use { fixture ->
                fixture.loaded()
                val models = androidx.lifecycle.ViewModelStore()
                val vm = androidx.lifecycle.ViewModelProvider(models, object : androidx.lifecycle.ViewModelProvider.Factory {
                    @Suppress("UNCHECKED_CAST")
                    override fun <T : androidx.lifecycle.ViewModel> create(modelClass: Class<T>): T =
                        org.dringg.phone.ui.AppViewModel(fixture.container, fixture.controller) as T
                })[org.dringg.phone.ui.AppViewModel::class.java]
                try {
                    vm.startEditAccount(id)
                    assertTrue(vm.overlay.value is org.dringg.phone.ui.Overlay.AccountEdit)
                    fixture.controller.enableAccount(id).join()
                    assertTrue(fixture.controller.requiresHostedCleanup(id))
                    val before = fixture.engine.calls().toList()
                    vm.formChanged(vm.formUi.value!!.form.copy(domain = "must-not-save.example:5061"))
                    vm.saveForm()
                    vm.startEditAccount(id)
                    vm.deleteAccount(id)
                    vm.setAccountEnabled(id, false)
                    fixture.container.queue.submit { Unit }.await()
                    assertNull(vm.overlay.value)
                    assertEquals(before, fixture.engine.calls())
                    assertEquals(original.domain, fixture.container.store.state.profiles.single().settings.domain)
                    assertTrue(fixture.container.store.state.profiles.single().settings.enabled)
                    assertEquals(HostedGatewayProblem.SetupInProgress, fixture.controller.state.value.problem)
                    fixture.controller.cancelSetup(id).join()
                    vm.startEditAccount(id)
                    assertTrue(vm.overlay.value is org.dringg.phone.ui.Overlay.AccountEdit)
                } finally { models.clear() }
            }
        } finally { kotlinx.coroutines.Dispatchers.resetMain() }
    }

    @Test fun visibleStatusRefreshesLaterChangesAndStopsWithItsLastReader() = runBlocking {
        Fixture(refreshMillis = 20) { enrolled = session; values[id] = created }.use { fixture ->
            fixture.loaded(); fixture.refreshed()
            fixture.api.statusOverride = HostedAccountStatus(created.remoteId, 1, true, HostedProviderStatus.Pending, null, true)
            fixture.controller.refreshStatuses().join()
            val stopOne = fixture.controller.observeStatusWhileVisible()
            val stopTwo = fixture.controller.observeStatusWhileVisible()
            try {
                stopOne() // a disposed older screen must not stop the newer reader
                fixture.api.statusOverride = HostedAccountStatus(created.remoteId, 1, true, HostedProviderStatus.Failed, fixture.nowSeconds.get(), true)
                withTimeout(5_000) { fixture.controller.state.first { it.accountStatuses[id]?.providerStatus == HostedProviderStatus.Failed } }
            } finally { stopTwo() }
            fixture.controller.refreshStatuses().join() // barrier behind any already-running bounded request
            val calls = fixture.api.statusCalls.get()
            kotlinx.coroutines.delay(100)
            assertEquals("No permanent background status poll", calls, fixture.api.statusCalls.get())
        }
    }

    @Test fun failedStatusRefreshCannotKeepAnOldPendingOrRegisteredLabel() = runBlocking {
        Fixture().use { fixture ->
            fixture.loaded(); fixture.enroll(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
            fixture.api.statusOverride = HostedAccountStatus(created.remoteId, 1, true, HostedProviderStatus.Pending, null, true)
            fixture.controller.refreshStatuses().join()
            assertEquals(HostedProviderStatus.Pending, fixture.controller.state.value.accountStatuses[id]?.providerStatus)
            fixture.api.statusFails = true
            fixture.nowSeconds.addAndGet(61)
            fixture.controller.refreshStatuses().join()
            assertNull(fixture.controller.state.value.accountStatuses[id])
            assertEquals(HostedProviderDisplay.Unknown, HostedAccountPresentation.provider(true, false, fixture.controller.state.value.accountStatuses[id]))
        }
    }

    @Test fun offCommitsWhileVisibleGetIsBlockedAndItsLateResponseCannotOverwriteTheNewIntent() = runBlocking {
        Fixture(refreshMillis = 20) { enrolled = session; values[id] = created }.use { fixture ->
            fixture.loaded(); fixture.refreshed()
            val entered = CountDownLatch(1)
            val release = CountDownLatch(1)
            val nextRead = CountDownLatch(1)
            val releaseNext = CountDownLatch(1)
            val reads = AtomicInteger()
            fixture.api.onStatus = {
                if (reads.incrementAndGet() == 1) {
                    entered.countDown()
                    assertTrue(release.await(5, TimeUnit.SECONDS))
                    // Even a delayed higher-revision observation belongs to the earlier On intent.
                    HostedAccountStatus(created.remoteId, 99, true, HostedProviderStatus.Registered, fixture.nowSeconds.get(), true)
                } else {
                    nextRead.countDown()
                    assertTrue(releaseNext.await(5, TimeUnit.SECONDS))
                    null
                }
            }
            val stop = fixture.controller.observeStatusWhileVisible()
            try {
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                withTimeout(5_000) { fixture.controller.setAccountEnabled(id, false).join() }
                assertFalse(fixture.container.store.state.profiles.single().settings.enabled)
                assertFalse(fixture.api.available)
                assertEquals(HostedProviderStatus.Disabled, fixture.controller.state.value.accountStatuses[id]?.providerStatus)
                release.countDown()
                assertTrue(nextRead.await(5, TimeUnit.SECONDS)) // the previous visible read has been processed
                assertEquals(HostedProviderStatus.Disabled, fixture.controller.state.value.accountStatuses[id]?.providerStatus)
                assertEquals(2, fixture.controller.state.value.accountStatuses[id]?.revision)
            } finally {
                stop(); release.countDown(); releaseNext.countDown()
            }
        }
    }

    @Test fun oldServerObservationsExpireEvenWhenHttpSucceedsAndPendingOffIsPreserved() = runBlocking {
        Fixture().use { fixture ->
            fixture.loaded(); fixture.enroll(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
            fixture.nowSeconds.addAndGet(61)
            fixture.controller.refreshStatuses().join() // successful GET still returns an old observed_at
            assertNull(fixture.controller.state.value.accountStatuses[id])
            fixture.api.availabilityFails = true
            fixture.controller.setAccountEnabled(id, false).join()
            fixture.api.statusFails = true
            fixture.controller.refreshStatuses().join()
            assertTrue(id in fixture.controller.state.value.pendingAvailability)
            assertEquals(HostedProviderDisplay.PausePending, HostedAccountPresentation.provider(false, true,
                fixture.controller.state.value.accountStatuses[id]))
            assertFalse(fixture.container.store.state.profiles.single().settings.enabled)
        }
    }

    @Test fun realtimePublishesDesktopMasterAndClaimsOnlyNativeRegisteredEnabledRoutes() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            fixture.loaded(); fixture.refreshed()
            val job = fixture.controller.startRealtime("Phone")
            try {
                withTimeout(5_000) { fixture.controller.state.first { it.realtimeConnected } }
                assertEquals(HostedDeviceKind.Desktop, fixture.controller.state.value.masterDevices[id]?.kind)
                assertEquals("Office computer", fixture.controller.state.value.masterDevices[id]?.name)
                assertEquals(emptySet<String>(), fixture.api.realtimeReady.first())
                assertEquals(setOf(created.remoteId), fixture.api.realtimeEnabled.first())
                val native = fixture.container.store.state.profiles.single().engineId!!
                fixture.engine.emit(Event.Registration(native, org.dringg.app.core.domain.RegistrationState.Registered, 200, "OK"))
                withTimeout(5_000) { while (fixture.api.realtimeReady.none { created.remoteId in it }) kotlinx.coroutines.delay(10) }
                fixture.controller.setAccountEnabled(id, false).join()
                fixture.api.realtimeReady.clear()
                withTimeout(5_000) { while (fixture.api.realtimeReady.isEmpty()) kotlinx.coroutines.delay(10) }
                assertTrue(fixture.api.realtimeReady.all { it.isEmpty() })
            } finally { job.cancel() }
        }
    }

    @Test fun savedDirectAccountAutomaticallyCoordinatesWithoutPushConsentOrChangingSipRouting() = runBlocking {
        Fixture(initialToken = null, automatic = true).use { fixture ->
            fixture.loaded()
            val previous = fixture.container.store.state.profiles.single().settings
            val nativeAdds = fixture.engine.addedConfigs().size
            val job = fixture.controller.startRealtime("Phone")
            try {
                withTimeout(5_000) { fixture.controller.state.first { it.realtimeConnected && id in it.presenceAccounts && it.masterDevices[id] != null } }
                assertEquals(1, fixture.api.requests.count { it == "automaticEnrollment" })
                assertFalse(fixture.pushEnabled)
                assertFalse(fixture.controller.state.value.pushRegistered)
                assertFalse(fixture.controller.isRouted(id))
                assertFalse(fixture.api.requests.any { it == "token" || it.startsWith("account:") })
                assertEquals(previous, fixture.container.store.state.profiles.single().settings)
                assertEquals(nativeAdds, fixture.engine.addedConfigs().size)
                assertEquals("provider-fixture", fixture.container.secrets.password(id))
                assertFalse(fixture.controller.state.value.toString().contains(fixture.api.presenceClaims.single().single().proof))
                assertFalse(fixture.controller.acceptsIncoming(id))
                fixture.api.realtimeFails = true
                withTimeout(5_000) { fixture.controller.state.first { !it.realtimeConnected } }
                assertTrue(fixture.controller.acceptsIncoming(id)) // disconnected observations never silence fallback
            } finally { job.cancel() }
        }
    }

    @Test fun sameCredentialLocalAliasesShareOneGroupAndDeduplicateReadyDevices() = runBlocking {
        Fixture(initialToken = null, automatic = true).use { fixture ->
            fixture.loaded()
            val second = original.copy(id = Uuid.of(10), domain = "provider.example:5060", transport = StoredTransport.Udp)
            assertNull(fixture.container.queue.submit { fixture.container.store.saveAccount(second, "provider-fixture") }.await())
            for (profile in fixture.container.store.state.profiles) fixture.engine.emit(Event.Registration(profile.engineId!!,
                org.dringg.app.core.domain.RegistrationState.Registered, 200, "OK"))
            val job = fixture.controller.startRealtime("Phone")
            try {
                withTimeout(5_000) { fixture.controller.state.first { it.realtimeConnected && it.presenceAccounts.size == 2 && id in it.readyAccounts } }
                val claims = fixture.api.presenceClaims.single()
                assertEquals(2, claims.size)
                assertEquals(claims[0].proof, claims[1].proof)
                assertEquals(setOf(created.remoteId), fixture.api.realtimeReady.last())
                assertEquals(setOf(created.remoteId), fixture.api.realtimeEnabled.last())
                assertEquals(2, fixture.controller.state.value.masterDevices.size)
                assertFalse(fixture.controller.isRouted(id))
            } finally { job.cancel() }
        }
    }

    @Test fun credentialChangesAndRemovalReplaceOnlyThisInstallationsAutomaticClaims() = runBlocking {
        Fixture(initialToken = null, automatic = true).use { fixture ->
            fixture.loaded()
            val job = fixture.controller.startRealtime("Phone")
            try {
                withTimeout(5_000) { fixture.controller.state.first { it.realtimeConnected && id in it.presenceAccounts } }
                val firstProof = fixture.api.presenceClaims.last().single().proof
                assertNull(fixture.container.queue.submit { fixture.container.store.saveAccount(original, "changed-fixture") }.await())
                withTimeout(5_000) { while (fixture.api.presenceClaims.last().single().proof == firstProof) kotlinx.coroutines.delay(10) }
                assertNull(fixture.container.queue.submit { fixture.container.store.deleteAccount(id) }.await())
                withTimeout(5_000) { while (fixture.api.presenceClaims.last().isNotEmpty()) kotlinx.coroutines.delay(10) }
                withTimeout(5_000) { fixture.controller.state.first { it.presenceAccounts.isEmpty() } }
                assertFalse(fixture.api.requests.any { it == "delete" || it == "revoke" || it.startsWith("account:") })
            } finally { job.cancel() }
        }
    }

    @Test fun anOldAccountMasterCannotSilenceEditedCredentialsWhileTheirNewClaimIsPending() = runBlocking {
        Fixture(initialToken = null, automatic = true).use { fixture ->
            fixture.loaded()
            val entered = CountDownLatch(1)
            val release = CountDownLatch(1)
            val job = fixture.controller.startRealtime("Phone")
            try {
                withTimeout(5_000) { fixture.controller.state.first { it.realtimeConnected && it.masterDevices[id] != null && id in it.presenceAccounts } }
                assertFalse(fixture.controller.acceptsIncoming(id))
                fixture.api.onPresenceReplace = { entered.countDown(); release.await(5, TimeUnit.SECONDS) }
                assertNull(fixture.container.queue.submit { fixture.container.store.saveAccount(original, "edited-fixture") }.await())
                assertTrue(entered.await(5, TimeUnit.SECONDS))
                assertTrue(fixture.controller.acceptsIncoming(id))
            } finally { job.cancel(); release.countDown() }
        }
    }

    @Test fun realtimeNetworkFailureAndNetworkLossRemoveTheOldMaster() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            fixture.loaded(); fixture.refreshed()
            val job = fixture.controller.startRealtime("Phone")
            try {
                withTimeout(5_000) { fixture.controller.state.first { it.realtimeConnected } }
                fixture.api.realtimeFails = true
                withTimeout(5_000) { fixture.controller.state.first { !it.realtimeConnected } }
                assertTrue(fixture.controller.state.value.masterDevices.isEmpty())
                fixture.api.realtimeFails = false
                withTimeout(5_000) { fixture.controller.state.first { it.realtimeConnected } }
                fixture.container.store.setNetwork(org.dringg.app.core.platform.NetworkStatus.Offline)
                withTimeout(5_000) { fixture.controller.state.first { !it.realtimeConnected } }
                assertTrue(fixture.controller.state.value.masterDevices.isEmpty())
            } finally { job.cancel() }
        }
    }













    @Test fun manualExitReleasesOnlyThisDeviceAndPreservesSharedAccountAndLocalCredentials() = runBlocking {
        Fixture { enrolled = session; values[id] = created }.use { fixture ->
            fixture.loaded(); fixture.refreshed()
            fixture.controller.beginManualExit()
            fixture.controller.releaseForManualExit()
            assertEquals(emptySet<String>(), fixture.api.realtimeReady.last())
            assertEquals(emptySet<String>(), fixture.api.realtimeEnabled.last())
            assertTrue(fixture.api.requests.contains("deleteToken"))
            assertFalse(fixture.api.requests.any { it.startsWith("availability:") || it == "delete" || it == "revoke" })
            assertTrue(fixture.storage.enrolled === session)
            assertTrue(fixture.storage.values.containsKey(id))
            assertEquals(true, fixture.controller.state.value.desiredEnabled[id])
            assertFalse(fixture.controller.state.value.realtimeConnected)
            val before = fixture.api.realtimeReady.size
            fixture.controller.startRealtime("Phone").join()
            assertEquals(before, fixture.api.realtimeReady.size)
        }
    }



}
