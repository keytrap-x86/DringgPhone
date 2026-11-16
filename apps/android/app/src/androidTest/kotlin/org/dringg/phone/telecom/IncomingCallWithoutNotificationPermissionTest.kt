package org.dringg.phone.telecom

import android.Manifest
import android.content.pm.PackageManager
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.filters.SdkSuppress
import androidx.test.platform.app.InstrumentationRegistry
import androidx.test.rule.GrantPermissionRule
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Event
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.state.EngineStatus
import org.dringg.phone.AppContainer
import org.dringg.phone.DringgApplication
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Run separately after denying POST_NOTIFICATIONS on disposable test userdata only. */
@RunWith(AndroidJUnit4::class)
@SdkSuppress(minSdkVersion = 33)
class IncomingCallWithoutNotificationPermissionTest {
    @get:Rule val compose = createEmptyComposeRule()
    @get:Rule val microphone = GrantPermissionRule.grant(Manifest.permission.RECORD_AUDIO)

    @Test fun visibleAnswerKeepsMicrophoneServiceWhenDrawerNotificationsAreDenied() {
        assumeTrue("Requires disposable isolated test userdata", InstrumentationRegistry.getArguments()
            .getString("dringg.isolatedIncomingTests") == "true")
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        assertEquals("Run after denying notifications on the disposable installation", PackageManager.PERMISSION_DENIED,
            ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS))
        val application = context.applicationContext as DringgApplication
        val previous = application.containerOverride
        val engine = FakeEngine()
        val container = AppContainer.injected(engine, engine::setEventSink)
        var scenario: ActivityScenario<IncomingCallActivity>? = null
        fun await(description: String, predicate: () -> Boolean) {
            try { compose.waitUntil(8_000, predicate) }
            catch (error: Exception) { throw AssertionError("Timed out waiting for $description", error) }
        }
        fun emit(state: CallState) = engine.emit(Event.CallStateChanged(CallId(1), AccountId(1), state,
            CallDirection.Incoming, "\"Fixture caller\" <sip:fixture@example.test>", 0, ""))
        BackgroundCalling.setEnabled(context, false)
        await("previous service to stop") { !BackgroundCallingService.running }
        application.containerOverride = container
        try {
            container.start()
            await("fake engine") { container.store.state.engine == EngineStatus.Running }
            emit(CallState.Incoming)
            scenario = ActivityScenario.launch(IncomingCallIntents.intent(context, CallId(1), answer = true))
            await("visible answer without drawer permission") { engine.calls().contains("answer:1") }
            assertEquals(1, engine.calls().count { it == "answer:1" })
            assertFalse(BackgroundCalling.isEnabled(context))
            assertTrue("Explicit microphone service remains alive", BackgroundCallingService.running)
            emit(CallState.Active)
            scenario.moveToState(Lifecycle.State.CREATED)
            assertTrue("The call keeps its service when the UI stops", BackgroundCallingService.running)
            emit(CallState.Ended)
            await("call-owned service cleanup") { !BackgroundCallingService.running }
        } finally {
            if (container.store.state.calls[CallId(1)]?.state != CallState.Ended) emit(CallState.Ended)
            scenario?.close()
            BackgroundCalling.setEnabled(context, false)
            await("service cleanup") { !BackgroundCallingService.running }
            runBlocking { withTimeout(5_000) { container.queue.submit { container.store.shutdown() }.await() } }
            container.queue.close()
            container.scope.cancel()
            application.containerOverride = previous
        }
    }
}
