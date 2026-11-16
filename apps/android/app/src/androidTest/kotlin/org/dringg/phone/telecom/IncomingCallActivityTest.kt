package org.dringg.phone.telecom

import android.Manifest
import android.app.NotificationManager
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.os.Build
import android.os.SystemClock
import android.view.WindowManager
import android.view.accessibility.AccessibilityNodeInfo
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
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
import org.dringg.phone.R
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Before
import org.junit.FixMethodOrder
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.MethodSorters
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.io.File

/** Fake calls only. Run explicitly on a fresh disposable emulator, never an enrolled user installation. */
@RunWith(AndroidJUnit4::class)
@FixMethodOrder(MethodSorters.NAME_ASCENDING)
class IncomingCallActivityTest {
    @get:Rule val compose = createEmptyComposeRule()
    @get:Rule val notificationPermission: GrantPermissionRule = GrantPermissionRule.grant(
        *if (Build.VERSION.SDK_INT >= 33) arrayOf(Manifest.permission.POST_NOTIFICATIONS) else emptyArray(),
    )

    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private val application get() = context.applicationContext as DringgApplication
    private val notifications get() = context.getSystemService(NotificationManager::class.java)
    private var previous: AppContainer? = null
    private lateinit var engine: FakeEngine
    private lateinit var container: AppContainer
    private var scenario: ActivityScenario<IncomingCallActivity>? = null

    private fun await(description: String, predicate: () -> Boolean) {
        try { compose.waitUntil(8_000, predicate) }
        catch (error: Exception) { throw AssertionError("Timed out waiting for $description", error) }
    }

    @Before fun prepareSilentFixture() {
        assumeTrue("Requires disposable isolated test userdata", InstrumentationRegistry.getArguments()
            .getString("dringg.isolatedIncomingTests") == "true")
        previous = application.containerOverride
        BackgroundCalling.setEnabled(context, false)
        await("previous service cleanup") { notifications.activeNotifications.none { it.id == BackgroundCallingService.STATUS_ID } }
        engine = FakeEngine()
        container = AppContainer.injected(engine, engine::setEventSink)
        application.containerOverride = container
        container.start()
        await("silent fake engine") { container.store.state.engine == EngineStatus.Running }
    }

    @After fun removeSilentFixture() {
        if (!::container.isInitialized) return
        container.store.state.liveCalls.forEach { emit(CallState.Ended, it.id.raw) }
        scenario?.close()
        BackgroundCalling.setEnabled(context, false)
        await("call service cleanup") { notifications.activeNotifications.none { it.id == BackgroundCallingService.STATUS_ID } }
        runBlocking { withTimeout(5_000) { container.queue.submit { container.store.shutdown() }.await() } }
        container.queue.close()
        container.scope.cancel()
        application.containerOverride = previous
    }

    private fun emit(state: CallState, id: Int = 1) = engine.emit(Event.CallStateChanged(
        CallId(id), AccountId(1), state, CallDirection.Incoming, "\"Fixture caller\" <sip:fixture@example.test>", 0, "",
    ))

    private fun launch(answer: Boolean = false) {
        scenario = ActivityScenario.launch(IncomingCallIntents.intent(context, CallId(1), answer))
    }

    private fun grantMicrophone() {
        instrumentation.uiAutomation.grantRuntimePermission(context.packageName, Manifest.permission.RECORD_AUDIO)
        assertEquals(PackageManager.PERMISSION_GRANTED, ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO))
    }

    private fun flushQueue() = runBlocking { withTimeout(5_000) { container.queue.submit { Unit }.await() } }

    @Test fun a_showDoesNotAnswerAndDeniedMicrophoneLeavesTheCallDeclinable() {
        assertEquals("Run this class with fresh disposable app data", PackageManager.PERMISSION_DENIED,
            ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO))
        emit(CallState.Incoming)
        launch()
        compose.onNodeWithTag("incomingCallScreen").assertIsDisplayed()
        compose.onNodeWithTag("incomingAnswer").assertIsDisplayed()
        compose.onNodeWithTag("incomingDecline").assertIsDisplayed()
        assertFalse(engine.calls().any { it.startsWith("answer:") })

        compose.onNodeWithTag("incomingAnswer").performClick()
        compose.onNodeWithText(context.getString(R.string.action_not_now)).performClick()
        compose.waitForIdle()
        flushQueue()
        assertFalse(engine.calls().any { it.startsWith("answer:") })
        assertFalse(container.store.state.calls[CallId(1)]!!.userHandled)
        compose.onNodeWithTag("incomingDecline").performClick()
        await("explicit decline") { engine.calls().contains("hangUp:1") }
        emit(CallState.Ended)
        await("cancelled call screen to finish") { scenario!!.state == Lifecycle.State.DESTROYED }
    }

    @Test fun b_previousProcessSessionCannotShowOrAnswerAReusedCallId() {
        emit(CallState.Incoming)
        val old = IncomingCallIntents.intent(context, CallId(1), answer = true)
            .putExtra(IncomingCallActionReceiver.SESSION, "previous-process-session")
        scenario = ActivityScenario.launch(old)
        await("stale session rejection") { scenario!!.state == Lifecycle.State.DESTROYED }
        assertFalse(engine.calls().any { it.startsWith("answer:") || it.startsWith("hangUp:") })
        assertFalse(container.store.state.calls[CallId(1)]!!.userHandled)
    }

    @Test fun b_firstMicrophonePermissionGrantContinuesTheExplicitAnswer() {
        assertEquals(PackageManager.PERMISSION_DENIED, ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO))
        emit(CallState.Incoming)
        launch()
        compose.onNodeWithTag("incomingAnswer").performClick()
        compose.onNodeWithText(context.getString(R.string.action_continue)).performClick()
        await("microphone permission choice") {
            val root = instrumentation.uiAutomation.rootInActiveWindow
            listOf("com.android.permissioncontroller", "com.google.android.permissioncontroller").any { owner ->
                root?.findAccessibilityNodeInfosByViewId("$owner:id/permission_allow_foreground_only_button")
                    ?.firstOrNull()?.performAction(AccessibilityNodeInfo.ACTION_CLICK) == true
            }
        }
        await("answer to continue after granting microphone permission") { engine.calls().contains("answer:1") }
        assertEquals(PackageManager.PERMISSION_GRANTED, ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO))
        assertEquals(1, engine.calls().count { it == "answer:1" })
        emit(CallState.Ended)
        await("answered call screen cleanup") { scenario!!.state == Lifecycle.State.DESTROYED }
    }

    @Test fun c_visibleGrantedAnswerStartsCallOwnedServiceAndRetainsHangupControls() {
        grantMicrophone()
        emit(CallState.Incoming)
        launch(answer = true)
        await("answer after microphone foreground promotion") { engine.calls().contains("answer:1") }
        assertEquals(1, engine.calls().count { it == "answer:1" })
        assertFalse("Answer must not opt into permanent background calling", BackgroundCalling.isEnabled(context))
        assertTrue(notifications.activeNotifications.any { it.id == BackgroundCallingService.STATUS_ID })
        compose.onNodeWithTag("incomingHangUp").assertIsDisplayed()
        emit(CallState.Active)
        compose.onNodeWithTag("incomingHangUp").performClick()
        await("call-screen hangup") { engine.calls().contains("hangUp:1") }
        emit(CallState.Ended)
        await("ended call screen") { scenario!!.state == Lifecycle.State.DESTROYED }
        await("call-owned service to stop") { notifications.activeNotifications.none { it.id == BackgroundCallingService.STATUS_ID } }
    }

    @Test fun d_callerCancellationBeforeQueuedAnswerNeverCallsNativeAnswer() {
        grantMicrophone()
        emit(CallState.Incoming)
        val entered = CountDownLatch(1)
        val release = CountDownLatch(1)
        container.queue.submit {
            entered.countDown()
            assertTrue("Bounded IO queue blocker", release.await(5, TimeUnit.SECONDS))
        }
        assertTrue(entered.await(2, TimeUnit.SECONDS))
        try {
            launch(answer = true)
            await("call-owned foreground service") { notifications.activeNotifications.any { it.id == BackgroundCallingService.STATUS_ID } }
            emit(CallState.Ended)
        } finally { release.countDown() }
        flushQueue()
        await("cancelled call screen") { scenario!!.state == Lifecycle.State.DESTROYED }
        assertFalse(engine.calls().any { it.startsWith("answer:") })
    }

    @Test fun e_longCallerNameKeepsBothIncomingActionsVisible() {
        engine.emit(Event.CallStateChanged(CallId(1), AccountId(1), CallState.Incoming, CallDirection.Incoming,
            "\"${"Fixture ".repeat(80)}\" <sip:fixture@example.test>", 0, ""))
        launch()
        compose.onNodeWithTag("incomingAnswer").assertIsDisplayed()
        compose.onNodeWithTag("incomingDecline").assertIsDisplayed()
        assertFalse(engine.calls().any { it.startsWith("answer:") })
        // This fixture is explicit opt-in with only fake data. Production lockscreen privacy stays enabled.
        scenario!!.onActivity {
            it.window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
            it.window.decorView.invalidate()
        }
        try {
            compose.mainClock.advanceTimeBy(100)
            compose.waitForIdle()
            // The synthetic display must commit the changed secure-surface flag before system screenshot capture.
            SystemClock.sleep(300)
            instrumentation.waitForIdleSync()
            val bitmap = requireNotNull(instrumentation.uiAutomation.takeScreenshot())
            try {
                File(context.noBackupFilesDir, "incoming-call-layout.png").outputStream().use {
                    assertTrue(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                }
            } finally { bitmap.recycle() }
        } finally { scenario!!.onActivity { it.window.addFlags(WindowManager.LayoutParams.FLAG_SECURE) } }
        emit(CallState.Ended)
        await("long-name call screen cleanup") { scenario!!.state == Lifecycle.State.DESTROYED }
    }
}
