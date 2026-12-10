package org.dringg.phone

import android.Manifest
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.rule.GrantPermissionRule
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Event
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.EngineStatus
import org.dringg.phone.telecom.AudioEndpoint
import org.dringg.phone.telecom.AudioEndpointType
import org.dringg.phone.telecom.CallAudioState
import org.dringg.phone.telecom.CallIntegration
import org.dringg.phone.ui.AppViewModel
import org.dringg.phone.ui.DringgApp
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Compose UI tests for in-call speakerphone toggle, Audio output bottom sheet, error notice, and unavailable fallback. */
@RunWith(AndroidJUnit4::class)
class AudioRoutingUiTest {
    @get:Rule val compose = createComposeRule()
    @get:Rule val mic: GrantPermissionRule = GrantPermissionRule.grant(Manifest.permission.RECORD_AUDIO)

    private val earpiece = AudioEndpoint("ep", "Earpiece", AudioEndpointType.Earpiece)
    private val speaker = AudioEndpoint("sp", "Speaker", AudioEndpointType.Speaker)
    private val bluetooth = AudioEndpoint("bt", "Pixel Buds Pro", AudioEndpointType.Bluetooth)

    private inner class TestAudioIntegration : CallIntegration {
        val state = MutableStateFlow(CallAudioState.Unavailable)
        override val audioState: StateFlow<CallAudioState> = state
        var lastSelected: String? = null
        var toggleCount = 0

        override fun stateChanged(old: AppState, new: AppState) = Unit

        override fun toggleSpeaker() {
            toggleCount++
            val current = state.value
            val next = if (current.isSpeakerOn) earpiece else speaker
            state.value = current.copy(activeEndpoint = next, switchFailed = false)
        }

        override fun selectAudioEndpoint(endpointId: String) {
            lastSelected = endpointId
            val next = state.value.availableEndpoints.firstOrNull { it.id == endpointId } ?: return
            state.value = state.value.copy(activeEndpoint = next, switchFailed = false)
        }

        override fun dismissAudioError() {
            state.value = state.value.copy(switchFailed = false)
        }
    }

    private fun launchActiveCall(integration: CallIntegration): AppViewModel {
        val engine = FakeEngine()
        val container = AppContainer.injected(engine, { sink -> engine.setEventSink(sink) }, callIntegration = integration)
        container.start()
        compose.waitUntil(5_000) { container.store.state.engine == EngineStatus.Running }
        engine.emit(
            Event.CallStateChanged(
                CallId(1), AccountId(1), CallState.Active, CallDirection.Outgoing, "\"Alex Martin\" <sip:alex@pbx>", 0, "",
            ),
        )
        val vm = AppViewModel(container)
        compose.setContent { DringgApp(vm) }
        compose.waitUntil(5_000) { compose.onAllNodes(hasTestTag("callCard")).fetchSemanticsNodes().isNotEmpty() }
        return vm
    }

    @Test
    fun unavailableAudioKeepsSpeakerDisabled() {
        launchActiveCall(org.dringg.phone.telecom.NoCallIntegration)
        compose.onNodeWithTag("audioRouteControl").assertIsDisplayed()
        compose.onNodeWithText("Speaker").assertIsDisplayed()
        compose.onNodeWithTag("audioRouteControl").assertIsNotEnabled()
    }

    @Test
    fun speakerToggleAndBluetoothPickerSheetWork() {
        val integration = TestAudioIntegration()
        integration.state.value = CallAudioState(
            available = true,
            activeEndpoint = earpiece,
            availableEndpoints = listOf(earpiece, speaker),
        )
        launchActiveCall(integration)

        // Direct speaker toggle when only earpiece + speaker exist.
        compose.onNodeWithText("Speaker").assertIsDisplayed()
        compose.onNodeWithTag("audioRouteControl").assertIsEnabled().performClick()
        assertEquals(1, integration.toggleCount)
        assertEquals(speaker, integration.state.value.activeEndpoint)

        // Connect Bluetooth headset -> adapts to Audio and opens Audio output sheet.
        integration.state.value = CallAudioState(
            available = true,
            activeEndpoint = bluetooth,
            availableEndpoints = listOf(bluetooth, speaker, earpiece),
        )
        compose.waitUntil(5_000) { compose.onAllNodes(hasTestTag("audioRouteControl")).fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("Audio").assertIsDisplayed()
        compose.onNodeWithTag("audioRouteControl").performClick()

        compose.onNodeWithTag("audioOutputSheet").assertIsDisplayed()
        compose.onNodeWithText("Audio output").assertIsDisplayed()
        compose.onNodeWithText("Pixel Buds Pro").assertIsDisplayed()
        compose.onNodeWithTag("audioRoute_sp").performClick()
        assertEquals("sp", integration.lastSelected)
        compose.waitUntil(5_000) { compose.onAllNodes(hasTestTag("audioOutputSheet")).fetchSemanticsNodes().isEmpty() }
    }

    @Test
    fun failedSwitchShowsInlineNoticeAndDismissClearsIt() {
        val integration = TestAudioIntegration()
        integration.state.value = CallAudioState(
            available = true,
            activeEndpoint = earpiece,
            availableEndpoints = listOf(earpiece, speaker),
            switchFailed = true,
        )
        launchActiveCall(integration)
        compose.onNodeWithTag("audioSwitchError").assertIsDisplayed()
        compose.onNodeWithText("Dismiss").performClick()
        compose.waitUntil(5_000) { compose.onAllNodes(hasTestTag("audioSwitchError")).fetchSemanticsNodes().isEmpty() }
    }
}
