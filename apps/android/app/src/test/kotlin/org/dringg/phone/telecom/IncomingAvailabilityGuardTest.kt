package org.dringg.phone.telecom

import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.state.AccountProfile
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.reduce
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.engine.FakeEngine
import org.dringg.phone.AppContainer
import org.junit.Assert.*
import org.junit.Test
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

class IncomingAvailabilityGuardTest {
    @Test fun anotherMasterSilencesOnlyTheNewProviderForkWithBranchLocalRejection() {
        val branchRejected = mutableListOf<CallId>()
        val availabilityRejected = mutableListOf<CallId>()
        val guard = IncomingAvailabilityGuard({ state }, { true }, availabilityRejected::add,
            masterAllows = { false }, rejectBranch = branchRejected::add)
        assertFalse(guard.shouldProject(incoming()))
        assertEquals(listOf(call), branchRejected)
        assertTrue(availabilityRejected.isEmpty())
        assertFalse(guard.shouldProject(Event.CallMedia(call, MediaState.Active, false, "")))
        assertTrue(guard.shouldProject(incoming().copy(state = CallState.Ended)))
    }

    @Test fun newlySelectedMasterNeverPreemptsAnAlreadyPresentedOrConnectedCall() {
        val branchRejected = mutableListOf<CallId>()
        val guard = IncomingAvailabilityGuard({ state }, { true }, {}, masterAllows = { false }, rejectBranch = branchRejected::add)
        for (prior in listOf(CallState.Incoming, CallState.Connecting, CallState.Active)) {
            state = state.copy(calls = mapOf(call to CallInfo(call, account, state = prior)))
            assertTrue(guard.shouldProject(incoming()))
        }
        assertTrue(branchRejected.isEmpty())
    }

    private val account = AccountId(1)
    private val id = Uuid.of(9)
    private val call = CallId(7)
    private val profile = AccountProfile(StoredAccount(id, "fixture", "provider.example"), account)
    private var state = AppState(profiles = listOf(profile))
    private var desired: Boolean? = null
    private val rejected = mutableListOf<CallId>()
    private val guard = IncomingAvailabilityGuard({ state }, { desired }, rejected::add)
    private fun incoming() = Event.CallStateChanged(call, account, CallState.Incoming,
        CallDirection.Incoming, "sip:fixture@example.test", 0, "")

    @Test fun enabledAndUnknownAccountsAreDelivered() {
        assertTrue(guard.shouldProject(incoming()))
        state = AppState()
        assertTrue(guard.shouldProject(incoming()))
        assertTrue(rejected.isEmpty())
    }

    @Test fun persistedHostedOfflineRejectsBeforeLocalProfileHasChanged() {
        desired = false
        assertTrue(state.profiles.single().settings.enabled)
        assertFalse(guard.shouldProject(incoming()))
        assertEquals(listOf(call), rejected)
    }

    @Test fun directDisabledAccountAlsoRejectsLateIncoming() {
        state = state.copy(profiles = listOf(profile.copy(settings = profile.settings.copy(enabled = false))))
        assertFalse(guard.shouldProject(incoming()))
        assertEquals(listOf(call), rejected)
    }

    @Test fun removedNativeAccountRejectsEvenAfterProfileWasReadded() {
        state = state.accountRemoved(account).copy(profiles = listOf(profile.copy(engineId = AccountId(2))))
        assertFalse(guard.shouldProject(incoming()))
        assertEquals(listOf(call), rejected)
    }

    @Test fun existingPresentedOrConnectedCallSurvivesOffline() {
        desired = false
        for (prior in listOf(CallState.Incoming, CallState.Connecting, CallState.Active)) {
            state = state.copy(calls = mapOf(call to CallInfo(call, account, state = prior)))
            assertTrue(guard.shouldProject(incoming()))
        }
        assertTrue(rejected.isEmpty())
    }

    @Test fun mediaPlaceholderDoesNotBypassOffline() {
        desired = false
        state = state.copy(calls = mapOf(call to CallInfo(call, state = CallState.Idle)))
        assertFalse(guard.shouldProject(incoming()))
        val ended = incoming().copy(state = CallState.Ended)
        assertTrue(guard.shouldProject(ended))
        state = reduce(state, ended, Timestamp(1))
        assertTrue(state.liveCalls.isEmpty())
        assertTrue(state.missedCalls.isEmpty())
    }

    @Test fun rejectedCallNeverRingsThroughDuplicatesOrMediaEvents() {
        desired = false
        assertFalse(guard.shouldProject(incoming()))
        desired = true
        assertFalse(guard.shouldProject(incoming()))
        assertFalse(guard.shouldProject(Event.CallMedia(call, MediaState.Active, false, "")))
        assertTrue(guard.shouldProject(incoming().copy(state = CallState.Ended)))
        assertEquals(listOf(call), rejected)
        assertTrue(guard.shouldProject(Event.HistoryChanged))
    }

    @Test fun outgoingCallIsNotTreatedAsNewIncoming() {
        desired = false
        assertTrue(guard.shouldProject(incoming().copy(state = CallState.Dialing, direction = CallDirection.Outgoing)))
        assertTrue(rejected.isEmpty())
    }

    @Test fun containerQueuesNativeRejectionWithoutNotifyingUiOrBlockingEventThread() = runBlocking {
        val rejectionEntered = CountDownLatch(1)
        val releaseRejection = CountDownLatch(1)
        val engine = object : FakeEngine() {
            override fun hangUp(call: CallId) {
                rejectionEntered.countDown()
                check(releaseRejection.await(5, TimeUnit.SECONDS))
                super.hangUp(call)
            }
        }
        val container = AppContainer.injected(engine, engine::setEventSink)
        try {
            container.start()
            val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(5)
            while (container.holder.target !== engine) {
                check(System.nanoTime() < deadline)
                Thread.sleep(5)
            }
            container.queue.submit { container.store.saveAccount(profile.settings.copy(enabled = false), null) }.await()
            val actualAccount = container.store.state.profiles.single().engineId!!
            // hangUp blocks the IO queue below; emit must still return immediately and never enter Store.
            engine.emit(incoming().copy(account = actualAccount))
            assertTrue(rejectionEntered.await(5, TimeUnit.SECONDS))
            assertFalse(container.store.state.calls.containsKey(call))
            engine.emit(incoming().copy(account = actualAccount, state = CallState.Ended))
            assertTrue(container.store.state.missedCalls.isEmpty())
            releaseRejection.countDown()
            container.queue.submit {}.await()
            assertEquals(1, engine.calls().count { it == "hangUp:${call.raw}" })
        } finally {
            releaseRejection.countDown()
            container.scope.cancel()
        }
    }
}
