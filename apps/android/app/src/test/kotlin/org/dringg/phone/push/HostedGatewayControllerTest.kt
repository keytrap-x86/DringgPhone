package org.dringg.phone.push

import kotlinx.coroutines.cancel
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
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
        override fun enroll(invite: String): HostedGatewaySession { requests += "enroll"; return session }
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
                    availability[id]?.first ?: true, availability[id]?.second ?: false)
            }
        }
        override fun saveRoute(account: Uuid, created: HostedCreatedAccount) { values[account] = created }
        override fun route(account: Uuid): GatewayRoute? = values[account]?.route?.let { GatewayRoute(it.username, it.domain, it.password,
            availability[account]?.first ?: true) }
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

    private inner class Fixture(initialToken: String? = "fixture-token", initiallyRunning: Boolean = true,
        automatic: Boolean = false, refreshMillis: Long = 15_000, configure: Storage.() -> Unit = {}) : AutoCloseable {
        val engine = FakeEngine()
        val secrets = CountingSecrets()
        val container = AppContainer.injected(engine, { sink -> engine.setEventSink(sink) }, secrets = secrets)
        val api = Api()
        val storage = Storage().apply(configure)
        var pushEnabled = false
        var registrationToken = initialToken
        val nowSeconds = java.util.concurrent.atomic.AtomicLong(1_794_851_468)
        var identityClears = 0
        var identityClearFails = false
        val controller: HostedGatewayController
        init {
            container.holder.target = engine
            engine.setEventSink(container.store::applyEvent)
            if (initiallyRunning) {
                container.store.start()
                assertNull(container.store.saveAccount(original, "provider-fixture"))
            }
            controller = HostedGatewayController(container, api, storage, domain, { pushEnabled },
                { pushEnabled = true; true }, { pushEnabled = false; true }, { registrationToken },
                automaticEnrollment = if (automatic) ({ api.requests += "automaticEnrollment"; session }) else null,
                clearEnrollmentIdentity = { if (identityClearFails) throw HostedGatewayFailure(HostedGatewayProblem.Storage); identityClears++ },
                statusClockSeconds = nowSeconds::get, visibleRefreshMillis = refreshMillis)
        }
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

    @Test fun explicitEnrollmentAndAccountUploadPreserveOriginalProviderAndPassword() = runBlocking {
        Fixture().use { fixture ->
            fixture.loaded()
            assertTrue(fixture.api.requests.isEmpty())
            fixture.controller.enroll("one-time-fixture").join()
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
            fixture.controller.enroll("fixture").join()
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
            fixture.controller.enroll("fixture").join()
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
            fixture.controller.enroll("fixture").join()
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
            fixture.controller.enroll("fixture").join()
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
            fixture.controller.enroll("fixture").join()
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
            fixture.controller.enroll("fixture").join()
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
            fixture.controller.enroll("fixture").join()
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
            fixture.loaded(); fixture.controller.enroll("fixture").join(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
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
            fixture.loaded(); fixture.controller.enroll("fixture").join(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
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
            fixture.loaded(); fixture.controller.enroll("fixture").join(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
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
            fixture.loaded(); fixture.controller.enroll("fixture").join(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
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
            fixture.loaded(); fixture.controller.enroll("fixture").join(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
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
            fixture.loaded(); fixture.controller.enroll("fixture").join(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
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
            fixture.loaded(); fixture.controller.enroll("fixture").join(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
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
            fixture.loaded(); fixture.controller.enroll("fixture").join(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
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
            fixture.loaded(); fixture.controller.enroll("fixture").join(); fixture.controller.enableAccount(id).join(); fixture.refreshed()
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

}
