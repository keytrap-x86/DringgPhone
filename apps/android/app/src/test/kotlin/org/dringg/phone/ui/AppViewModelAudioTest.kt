package org.dringg.phone.ui

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Event
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.EngineStatus
import org.dringg.phone.AppContainer
import org.dringg.phone.telecom.AudioEndpoint
import org.dringg.phone.telecom.AudioEndpointType
import org.dringg.phone.telecom.CallAudioState
import org.dringg.phone.telecom.CallIntegration
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class AppViewModelAudioTest {
    private val earpiece = AudioEndpoint("ep", "Earpiece", AudioEndpointType.Earpiece)
    private val speaker = AudioEndpoint("sp", "Speaker", AudioEndpointType.Speaker)
    private val bluetooth = AudioEndpoint("bt", "Pixel Buds Pro", AudioEndpointType.Bluetooth)

    private class FakeAudioIntegration : CallIntegration {
        val state = MutableStateFlow(CallAudioState.Unavailable)
        override val audioState: StateFlow<CallAudioState> = state
        val calls = mutableListOf<String>()

        override fun stateChanged(old: AppState, new: AppState) = Unit
        override fun toggleSpeaker() { calls += "toggleSpeaker" }
        override fun selectAudioEndpoint(endpointId: String) { calls += "select:$endpointId" }
        override fun dismissAudioError() {
            calls += "dismissError"
            state.value = state.value.copy(switchFailed = false)
        }
    }

    private val engine = FakeEngine()
    private val audioIntegration = FakeAudioIntegration()
    private lateinit var container: AppContainer
    private lateinit var vm: AppViewModel

    @Before
    fun setUp() {
        Dispatchers.setMain(UnconfinedTestDispatcher())
        container = AppContainer.injected(
            engine = engine,
            connect = { sink -> engine.setEventSink(sink) },
            callIntegration = audioIntegration,
        )
        container.start()
        vm = AppViewModel(container)
        val deadline = System.currentTimeMillis() + 5_000
        while (container.store.state.engine != EngineStatus.Running) {
            if (System.currentTimeMillis() > deadline) throw AssertionError("Engine did not start")
            Thread.sleep(10)
        }
    }

    @After
    fun tearDown() {
        container.queue.close()
        container.scope.cancel()
        Dispatchers.resetMain()
    }

    @Test fun unavailableAudioIgnoresTap() {
        vm.onAudioControlTap()
        assertFalse(vm.audioSheetOpen.value)
        assertTrue(audioIntegration.calls.isEmpty())
    }

    @Test fun speakerOnlyModeTogglesSpeakerDirectlyWithoutOpeningSheet() {
        audioIntegration.state.value = CallAudioState(
            available = true,
            activeEndpoint = earpiece,
            availableEndpoints = listOf(earpiece, speaker),
        )
        vm.onAudioControlTap()
        assertFalse(vm.audioSheetOpen.value)
        assertEquals(listOf("toggleSpeaker"), audioIntegration.calls)
    }

    @Test fun externalRoutesOpenSheetSelectRouteCloseOnBackAndAutoCloseOnDisconnectOrCallEnd() {
        engine.emit(Event.CallStateChanged(CallId(1), AccountId(1), CallState.Active, CallDirection.Outgoing, "sip:alex@pbx", 0, ""))
        audioIntegration.state.value = CallAudioState(
            available = true,
            activeEndpoint = bluetooth,
            availableEndpoints = listOf(bluetooth, speaker, earpiece),
        )

        vm.onAudioControlTap()
        assertTrue(vm.audioSheetOpen.value)

        // Back closes sheet before navigating away.
        assertTrue(vm.back())
        assertFalse(vm.audioSheetOpen.value)

        // Selecting a route dispatches and closes sheet.
        vm.onAudioControlTap()
        assertTrue(vm.audioSheetOpen.value)
        vm.selectAudioEndpoint(speaker.id)
        assertFalse(vm.audioSheetOpen.value)
        assertEquals(listOf("select:sp"), audioIntegration.calls)

        // Disconnecting Bluetooth auto-closes an open sheet.
        vm.onAudioControlTap()
        assertTrue(vm.audioSheetOpen.value)
        audioIntegration.state.value = CallAudioState(
            available = true,
            activeEndpoint = earpiece,
            availableEndpoints = listOf(earpiece, speaker),
        )
        assertFalse(vm.audioSheetOpen.value)

        // Ending all calls auto-closes an open sheet.
        audioIntegration.state.value = CallAudioState(
            available = true,
            activeEndpoint = bluetooth,
            availableEndpoints = listOf(bluetooth, speaker, earpiece),
        )
        vm.onAudioControlTap()
        assertTrue(vm.audioSheetOpen.value)
        engine.emit(Event.CallStateChanged(CallId(1), AccountId(1), CallState.Ended, CallDirection.Outgoing, "sip:alex@pbx", 0, ""))
        assertFalse(vm.audioSheetOpen.value)
    }

    @Test fun dismissAudioErrorDelegatesToIntegration() {
        audioIntegration.state.value = CallAudioState(
            available = true,
            activeEndpoint = earpiece,
            availableEndpoints = listOf(earpiece, speaker),
            switchFailed = true,
        )
        vm.dismissAudioError()
        assertFalse(vm.callAudio.value.switchFailed)
        assertEquals(listOf("dismissError"), audioIntegration.calls)
    }
}
