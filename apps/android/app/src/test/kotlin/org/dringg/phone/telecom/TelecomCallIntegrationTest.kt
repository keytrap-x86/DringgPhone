package org.dringg.phone.telecom

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.EngineStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class TelecomCallIntegrationTest {

    private val earpiece = AudioEndpoint("ep-1", "Earpiece", AudioEndpointType.Earpiece)
    private val speaker = AudioEndpoint("sp-1", "Speaker", AudioEndpointType.Speaker)
    private val bluetooth = AudioEndpoint("bt-1", "Pixel Buds Pro", AudioEndpointType.Bluetooth)
    private val wired = AudioEndpoint("wh-1", "Wired headset", AudioEndpointType.WiredHeadset)

    private class FakeHandle(
        val callId: CallId,
        val callbacks: TelecomCallCallbacks,
        var failEndpointSwitch: Boolean = false,
        var throwOnSwitch: Boolean = false,
    ) : TelecomCallHandle {
        val events = mutableListOf<String>()
        var endpoints: List<AudioEndpoint> = emptyList()
        var active: AudioEndpoint? = null

        fun pushEndpoints(active: AudioEndpoint?, available: List<AudioEndpoint>) {
            this.active = active
            this.endpoints = available
            callbacks.onEndpointsChanged(callId, active, available)
        }

        override fun answer() { events += "answer" }
        override fun setActive() { events += "setActive" }
        override fun setInactive() { events += "setInactive" }
        override fun disconnect(local: Boolean) { events += if (local) "disconnect:local" else "disconnect:remote" }
        override fun close() { events += "close" }

        override suspend fun requestEndpointChange(endpointId: String): Boolean {
            events += "switch:$endpointId"
            if (throwOnSwitch) throw IllegalStateException("boom")
            if (failEndpointSwitch) return false
            val target = endpoints.firstOrNull { it.id == endpointId } ?: return false
            pushEndpoints(target, endpoints)
            return true
        }
    }

    private class FakeDriver(var registerResult: Boolean = true) : TelecomDriver {
        var registerCalls = 0
        val requests = mutableListOf<TelecomCallRequest>()
        val handles = LinkedHashMap<CallId, FakeHandle>()

        override fun registerApp(): Boolean {
            registerCalls++
            return registerResult
        }

        override fun startCall(request: TelecomCallRequest, callbacks: TelecomCallCallbacks): TelecomCallHandle {
            requests += request
            val handle = FakeHandle(request.callId, callbacks)
            handles[request.callId] = handle
            return handle
        }
    }

    private fun appState(vararg calls: CallInfo): AppState =
        AppState(
            engine = EngineStatus.Running,
            calls = calls.associateBy { it.id },
        )

    private fun activeCall(id: Int, incoming: Boolean = false, held: Boolean = false) = CallInfo(
        id = CallId(id),
        direction = if (incoming) CallDirection.Incoming else CallDirection.Outgoing,
        remoteUri = "\"Alex Martin\" <sip:alex@example.com>",
        state = CallState.Active,
        media = if (held) MediaState.LocalHold else MediaState.Active,
        holdRequested = held,
    )

    @Test fun registersOutgoingAndIncomingCallsTracksLifecycleAndReleasesOnEnd() = runTest {
        val driver = FakeDriver()
        val integration = TelecomCallIntegration(driver, TestScope(UnconfinedTestDispatcher(testScheduler)))

        val incomingRinging = CallInfo(
            id = CallId(1),
            direction = CallDirection.Incoming,
            remoteUri = "\"Alex Martin\" <sip:alex@example.com>",
            state = CallState.Incoming,
        )
        integration.stateChanged(appState(), appState(incomingRinging))
        assertEquals(1, driver.registerCalls)
        assertEquals(1, driver.requests.size)
        assertTrue(driver.requests.single().isIncoming)
        assertEquals("Alex Martin", driver.requests.single().displayName)

        val handle = driver.handles.getValue(CallId(1))
        val answered = incomingRinging.copy(state = CallState.Active, userHandled = true, media = MediaState.Active)
        integration.stateChanged(appState(incomingRinging), appState(answered))
        assertEquals(listOf("answer", "setActive"), handle.events)

        val held = answered.copy(media = MediaState.LocalHold, holdRequested = true)
        integration.stateChanged(appState(answered), appState(held))
        assertEquals(listOf("answer", "setActive", "setInactive"), handle.events)

        val resumed = answered.copy(media = MediaState.Active, holdRequested = false)
        integration.stateChanged(appState(held), appState(resumed))
        assertEquals(listOf("answer", "setActive", "setInactive", "setActive"), handle.events)

        val ended = resumed.copy(state = CallState.Ended, userHandled = true)
        integration.stateChanged(appState(resumed), appState(ended))
        assertEquals(listOf("answer", "setActive", "setInactive", "setActive", "disconnect:local", "close"), handle.events)
        assertNull(integration.audioState.value.activeEndpoint)
        assertTrue(integration.audioState.value.availableEndpoints.isEmpty())
    }

    @Test fun speakerToggleSwitchesBetweenEarpieceAndSpeakerDirectly() = runTest {
        val driver = FakeDriver()
        val integration = TelecomCallIntegration(driver, TestScope(UnconfinedTestDispatcher(testScheduler)))
        val call = activeCall(1)
        integration.stateChanged(appState(), appState(call))

        val handle = driver.handles.getValue(CallId(1))
        handle.pushEndpoints(earpiece, listOf(earpiece, speaker))

        val initial = integration.audioState.value
        assertTrue(initial.available)
        assertTrue(initial.canControlAudio)
        assertFalse(initial.canPickRoute)
        assertFalse(initial.isSpeakerOn)
        assertEquals(earpiece, initial.activeEndpoint)

        integration.toggleSpeaker()
        advanceUntilIdle()
        assertTrue(integration.audioState.value.isSpeakerOn)
        assertEquals(speaker, integration.audioState.value.activeEndpoint)

        integration.toggleSpeaker()
        advanceUntilIdle()
        assertFalse(integration.audioState.value.isSpeakerOn)
        assertEquals(earpiece, integration.audioState.value.activeEndpoint)
    }

    @Test fun bluetoothConnectUpdatesRouteListAndDisconnectFallsBackCleanly() = runTest {
        val driver = FakeDriver()
        val integration = TelecomCallIntegration(driver, TestScope(UnconfinedTestDispatcher(testScheduler)))
        integration.stateChanged(appState(), appState(activeCall(1)))
        val handle = driver.handles.getValue(CallId(1))

        handle.pushEndpoints(earpiece, listOf(earpiece, speaker))
        assertFalse(integration.audioState.value.canPickRoute)

        // Bluetooth connects mid-call.
        handle.pushEndpoints(bluetooth, listOf(bluetooth, speaker, earpiece))
        assertTrue(integration.audioState.value.canPickRoute)
        assertTrue(integration.audioState.value.hasExternalEndpoints)
        assertTrue(integration.audioState.value.isHighlighted)
        assertEquals(bluetooth, integration.audioState.value.activeEndpoint)

        // User picks Speaker from sheet.
        integration.selectAudioEndpoint(speaker.id)
        advanceUntilIdle()
        assertEquals(speaker, integration.audioState.value.activeEndpoint)

        // Bluetooth disconnects mid-call; Telecom falls back to earpiece.
        handle.pushEndpoints(earpiece, listOf(earpiece, speaker))
        assertFalse(integration.audioState.value.canPickRoute)
        assertEquals(earpiece, integration.audioState.value.activeEndpoint)
    }

    @Test fun wiredHeadsetEnablesRoutePicker() = runTest {
        val driver = FakeDriver()
        val integration = TelecomCallIntegration(driver, TestScope(UnconfinedTestDispatcher(testScheduler)))
        integration.stateChanged(appState(), appState(activeCall(1)))
        val handle = driver.handles.getValue(CallId(1))

        handle.pushEndpoints(wired, listOf(wired, speaker))
        assertTrue(integration.audioState.value.canPickRoute)
        assertTrue(integration.audioState.value.isHighlighted)
    }

    @Test fun failedEndpointSwitchSetsErrorWhileKeepingCurrentRoute() = runTest {
        val driver = FakeDriver()
        val integration = TelecomCallIntegration(driver, TestScope(UnconfinedTestDispatcher(testScheduler)))
        integration.stateChanged(appState(), appState(activeCall(1)))
        val handle = driver.handles.getValue(CallId(1))
        handle.pushEndpoints(earpiece, listOf(earpiece, speaker, bluetooth))
        handle.failEndpointSwitch = true

        integration.selectAudioEndpoint(bluetooth.id)
        advanceUntilIdle()

        assertTrue(integration.audioState.value.switchFailed)
        assertEquals(earpiece, integration.audioState.value.activeEndpoint)

        integration.dismissAudioError()
        assertFalse(integration.audioState.value.switchFailed)

        handle.throwOnSwitch = true
        integration.selectAudioEndpoint(speaker.id)
        advanceUntilIdle()
        assertTrue(integration.audioState.value.switchFailed)
        assertEquals(earpiece, integration.audioState.value.activeEndpoint)
    }

    @Test fun systemCallbacksForwardToStoreActionsAndShutdownSilencesEverything() = runTest {
        val driver = FakeDriver()
        val actions = mutableListOf<String>()
        val integration = TelecomCallIntegration(
            driver = driver,
            scope = TestScope(UnconfinedTestDispatcher(testScheduler)),
            systemActions = object : TelecomSystemActions {
                override fun answer(callId: CallId) { actions += "answer:${callId.raw}" }
                override fun hangUp(callId: CallId) { actions += "hangUp:${callId.raw}" }
                override fun hold(callId: CallId) { actions += "hold:${callId.raw}" }
                override fun resume(callId: CallId) { actions += "resume:${callId.raw}" }
            },
        )
        integration.stateChanged(appState(), appState(activeCall(7)))
        val handle = driver.handles.getValue(CallId(7))
        handle.callbacks.onSystemAnswer(CallId(7))
        handle.callbacks.onSystemHold(CallId(7))
        handle.callbacks.onSystemResume(CallId(7))
        handle.callbacks.onSystemDisconnect(CallId(7))
        assertEquals(listOf("answer:7", "hold:7", "resume:7", "hangUp:7"), actions)

        integration.shutdown()
        assertFalse(integration.audioState.value.available)
        // Late callbacks after shutdown are ignored.
        handle.callbacks.onSystemDisconnect(CallId(7))
        integration.stateChanged(appState(), appState(activeCall(8)))
        assertEquals(4, actions.size)
        assertEquals(1, driver.requests.size)
    }

    @Test fun unavailableTelecomAndNoCallIntegrationDegradeCleanly() = runTest {
        val driver = FakeDriver(registerResult = false)
        val integration = TelecomCallIntegration(driver, TestScope(UnconfinedTestDispatcher(testScheduler)))
        integration.stateChanged(appState(), appState(activeCall(1)))
        assertFalse(integration.audioState.value.available)
        assertFalse(integration.audioState.value.canControlAudio)
        assertTrue(driver.requests.isEmpty())

        assertFalse(NoCallIntegration.audioState.value.available)
        NoCallIntegration.toggleSpeaker()
        NoCallIntegration.selectAudioEndpoint("ep-1")
        NoCallIntegration.dismissAudioError()
    }

    @Test fun compositeCallIntegrationForwardsToRingtoneAndTelecom() = runTest {
        val ringtoneEvents = mutableListOf<String>()
        val ringtone = RingtoneCallIntegration(object : RingtonePlayback {
            override fun start() { ringtoneEvents += "start" }
            override fun stop() { ringtoneEvents += "stop" }
        }) { it() }
        val driver = FakeDriver()
        val telecom = TelecomCallIntegration(driver, TestScope(UnconfinedTestDispatcher(testScheduler)))
        val composite = CompositeCallIntegration(ringtone, telecom)

        val incoming = CallInfo(CallId(1), direction = CallDirection.Incoming, state = CallState.Incoming)
        composite.stateChanged(appState(), appState(incoming))
        assertEquals(listOf("start"), ringtoneEvents)
        assertEquals(1, driver.requests.size)

        val handle = driver.handles.getValue(CallId(1))
        handle.pushEndpoints(earpiece, listOf(earpiece, speaker))
        assertTrue(composite.audioState.value.canControlAudio)

        composite.toggleSpeaker()
        advanceUntilIdle()
        assertTrue(composite.audioState.value.isSpeakerOn)

        composite.shutdown()
        assertEquals(listOf("start", "stop"), ringtoneEvents)
        assertFalse(composite.audioState.value.available)
    }
}
