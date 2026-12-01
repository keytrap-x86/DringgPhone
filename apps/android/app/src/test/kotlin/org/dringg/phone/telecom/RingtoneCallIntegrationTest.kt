package org.dringg.phone.telecom

import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.Event
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.platform.AppIdentity
import org.dringg.app.core.platform.InMemoryPreferences
import org.dringg.app.core.platform.InMemorySecretStore
import org.dringg.phone.AppContainer
import org.dringg.phone.EngineMode
import org.dringg.phone.platform.AndroidClock
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.EngineStatus
import org.junit.Assert.assertEquals
import org.junit.Test

class RingtoneCallIntegrationTest {
    @Test fun manualShutdownCannotRestartRingtoneFromLateStateOrServiceOwnershipChanges() {
        val operations = mutableListOf<String>()
        val integration = RingtoneCallIntegration(object : RingtonePlayback {
            override fun start() { operations += "start" }
            override fun stop() { operations += "stop" }
        }) { it() }
        val ringing = state(incoming(1))
        integration.stateChanged(state(), ringing)
        integration.shutdown()
        integration.setNotificationRingtoneOwned(false, ringing)
        integration.stateChanged(ringing, state(incoming(2)))
        assertEquals(listOf("start", "stop"), operations)
    }

    private class Playback : RingtonePlayback {
        val operations = mutableListOf<String>()
        override fun start() { operations += "start" }
        override fun stop() { operations += "stop" }
    }

    private fun incoming(id: Int) = CallInfo(CallId(id), direction = CallDirection.Incoming, state = CallState.Incoming)
    private fun state(vararg calls: CallInfo) = AppState(engine = EngineStatus.Running, calls = calls.associateBy { it.id })

    @Test fun loopsOnceForAllIncomingCallsAndStopsWhenLastIsHandled() {
        val playback = Playback()
        val integration = RingtoneCallIntegration(playback) { it() }
        val first = incoming(1)
        val second = incoming(2)
        integration.stateChanged(state(), state(first))
        integration.stateChanged(state(first), state(first)) // unrelated refresh
        integration.stateChanged(state(first), state(first, second))
        integration.stateChanged(state(first, second), state(first.copy(userHandled = true), second))
        assertEquals(listOf("start"), playback.operations)
        integration.stateChanged(state(first, second), state(first.copy(userHandled = true), second.copy(userHandled = true)))
        assertEquals(listOf("start", "stop"), playback.operations)
        integration.stateChanged(state(), state(incoming(3)))
        assertEquals(listOf("start", "stop", "start"), playback.operations)
    }

    @Test fun connectingActiveCancelledAndShutdownStopPlayback() {
        for (ending in listOf(
            state(incoming(1).copy(state = CallState.Connecting)),
            state(incoming(1).copy(state = CallState.Active)),
            state(incoming(1).copy(state = CallState.Ended)),
            state(),
            state(incoming(1)).copy(engine = EngineStatus.Stopped),
        )) {
            val playback = Playback()
            val integration = RingtoneCallIntegration(playback) { it() }
            integration.stateChanged(state(), state(incoming(1)))
            integration.stateChanged(state(incoming(1)), ending)
            assertEquals(listOf("start", "stop"), playback.operations)
        }
    }

    @Test fun outgoingRingbackAndHandledIncomingCallsStaySilent() {
        val playback = Playback()
        val integration = RingtoneCallIntegration(playback) { it() }
        integration.stateChanged(state(), state(incoming(1).copy(direction = CallDirection.Outgoing, state = CallState.Ringing)))
        integration.stateChanged(state(), state(incoming(1).copy(userHandled = true)))
        integration.stateChanged(state(), state(incoming(1)).copy(engine = EngineStatus.Starting))
        assertEquals(emptyList<String>(), playback.operations)
    }

    @Test fun cancellationBeforeMainThreadDispatchNeverStartsStalePlayback() {
        val playback = Playback()
        val pending = mutableListOf<() -> Unit>()
        val integration = RingtoneCallIntegration(playback) { pending += it }
        integration.stateChanged(state(), state(incoming(1)))
        integration.stateChanged(state(incoming(1)), state())
        pending.forEach { it() }
        assertEquals(emptyList<String>(), playback.operations)
    }

    @Test fun notificationOwnershipStopsProcessPlaybackBeforeSystemAlertAndRestoresOnlyLiveCall() {
        val playback = Playback()
        val integration = RingtoneCallIntegration(playback) { it() }
        val ringing = state(incoming(1))
        integration.stateChanged(state(), ringing)
        integration.setNotificationRingtoneOwned(true, ringing)
        integration.stateChanged(ringing, state(incoming(1), incoming(2)))
        assertEquals(listOf("start", "stop"), playback.operations)
        integration.setNotificationRingtoneOwned(false, state(incoming(2)))
        assertEquals(listOf("start", "stop", "start"), playback.operations)
    }

    @Test fun releasingNotificationOwnerAfterCancellationCannotReviveQueuedIncomingPlayback() {
        val playback = Playback()
        val pending = mutableListOf<() -> Unit>()
        val integration = RingtoneCallIntegration(playback) { pending += it }
        integration.stateChanged(state(), state(incoming(1)))
        integration.setNotificationRingtoneOwned(true, state(incoming(1)))
        integration.stateChanged(state(incoming(1)), state())
        integration.setNotificationRingtoneOwned(false, state(incoming(1))) // stale caller snapshot
        pending.forEach { it() }
        assertEquals(emptyList<String>(), playback.operations)
    }

    @Test fun containerSubscriptionWorksWithoutActivityAndSilencesOnAnswerOrShutdown() {
        val playback = Playback()
        val engine = FakeEngine()
        val container = AppContainer(
            identity = AppIdentity("org.dringg.phone.test"),
            prefs = InMemoryPreferences(),
            secrets = InMemorySecretStore(),
            clock = AndroidClock,
            engineMode = EngineMode.Injected,
            engineFactory = { _, _ -> engine },
            callIntegration = RingtoneCallIntegration(playback) { it() },
        )
        container.holder.target = engine
        container.store.start()
        fun ring(id: Int) = container.store.applyEvent(
            Event.CallStateChanged(CallId(id), AccountId(1), CallState.Incoming, CallDirection.Incoming, "sip:caller@example.com", 0, ""),
        )
        ring(1)
        container.store.answer(CallId(1))
        assertEquals(listOf("start", "stop"), playback.operations)
        ring(2)
        container.store.shutdown()
        assertEquals(listOf("start", "stop", "start", "stop"), playback.operations)
    }

    @Test fun anOfferedHandoffRingsThroughTheSameLoop() {
        val playback = Playback()
        val integration = RingtoneCallIntegration(playback) { it() }
        integration.stateChanged(state(), state())
        integration.setHandoffRinging(true, state())
        assertEquals(listOf("start"), playback.operations)
        integration.stateChanged(state(), state(incoming(1)))
        integration.setHandoffRinging(false, state(incoming(1)))
        assertEquals("a ringing call keeps the loop", listOf("start"), playback.operations)
        integration.stateChanged(state(incoming(1)), state())
        assertEquals(listOf("start", "stop"), playback.operations)
        // The background service owns the alert (Android plays the notification): the process player stays silent.
        integration.setNotificationRingtoneOwned(true, state())
        integration.setHandoffRinging(true, state())
        assertEquals(listOf("start", "stop"), playback.operations)
    }
}
