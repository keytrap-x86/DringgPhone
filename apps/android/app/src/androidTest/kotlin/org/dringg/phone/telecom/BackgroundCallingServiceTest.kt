package org.dringg.phone.telecom

import android.Manifest
import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Person
import android.os.Build
import android.os.SystemClock
import android.service.notification.StatusBarNotification
import androidx.core.os.BundleCompat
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
import org.dringg.phone.MainActivity
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Real Android service/notifications with an injected silent engine; no SIP account or credentials are persisted. */
@RunWith(AndroidJUnit4::class)
class BackgroundCallingServiceTest {
    @get:Rule val notificationPermission: GrantPermissionRule = GrantPermissionRule.grant(
        *if (Build.VERSION.SDK_INT >= 33) arrayOf(Manifest.permission.POST_NOTIFICATIONS) else emptyArray(),
    )

    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private val notifications = context.getSystemService(NotificationManager::class.java)

    private fun notification(id: Int): StatusBarNotification? = notifications.activeNotifications.firstOrNull { it.id == id }

    private fun await(description: String, timeoutMillis: Long = 10_000, predicate: () -> Boolean) {
        val deadline = SystemClock.elapsedRealtime() + timeoutMillis
        while (!predicate()) {
            assertTrue("Timed out waiting for $description", SystemClock.elapsedRealtime() < deadline)
            SystemClock.sleep(20)
        }
    }

    private fun caller(): String? {
        val extras = notification(BackgroundCallingService.CALL_ID)?.notification?.extras ?: return null
        return if (Build.VERSION.SDK_INT >= 31) {
            BundleCompat.getParcelable(extras, Notification.EXTRA_CALL_PERSON, Person::class.java)?.name?.toString()
                ?: extras.getCharSequence(Notification.EXTRA_TEXT)?.toString()
        } else extras.getCharSequence(Notification.EXTRA_TEXT)?.toString()
    }

    private fun callAction(key: String): PendingIntent = requireNotNull(
        notification(BackgroundCallingService.CALL_ID)?.notification?.extras?.let {
            BundleCompat.getParcelable(it, key, PendingIntent::class.java)
        },
    ) { "CallStyle action is missing" }

    @Test fun pushWakeDoesNotEnablePermanentServiceOrCreatePhantomIncomingCall() {
        val application = context.applicationContext as DringgApplication
        val previous = application.containerOverride
        val engine = FakeEngine()
        val container = AppContainer.injected(engine, engine::setEventSink)
        BackgroundCalling.setEnabled(context, false)
        application.containerOverride = container
        var scenario: ActivityScenario<MainActivity>? = null
        try {
            scenario = ActivityScenario.launch(MainActivity::class.java)
            scenario.onActivity { assertTrue(BackgroundCalling.wakeForPush(it)) }
            await("bounded push foreground service") { notification(BackgroundCallingService.STATUS_ID) != null }
            scenario.close()
            assertEquals(false, BackgroundCalling.isEnabled(context))
            assertEquals(null, notification(BackgroundCallingService.CALL_ID))
            await("unmatched push wake to expire", 40_000) { notification(BackgroundCallingService.STATUS_ID) == null }
            assertEquals(EngineStatus.Running, container.store.state.engine)
        } finally {
            BackgroundCalling.setEnabled(context, false)
            await("push service cleanup") { notification(BackgroundCallingService.STATUS_ID) == null }
            scenario?.close()
            runBlocking { withTimeout(5_000) { container.queue.submit { container.store.shutdown() }.await() } }
            container.queue.close()
            container.scope.cancel()
            application.containerOverride = previous
        }
    }

    @Test fun receivesNoticesWithoutActivityCancelsDeclinesAndDisablesWithoutStoppingEngine() {
        val application = context.applicationContext as DringgApplication
        val previousOverride = application.containerOverride
        val engine = FakeEngine()
        val container = AppContainer.injected(engine, engine::setEventSink)
        BackgroundCalling.setEnabled(context, false)
        await("previous service notifications to clear") {
            notification(BackgroundCallingService.STATUS_ID) == null && notification(BackgroundCallingService.CALL_ID) == null
        }
        application.containerOverride = container
        var scenario: ActivityScenario<MainActivity>? = null
        try {
            val activity = ActivityScenario.launch(MainActivity::class.java)
            scenario = activity
            await("injected engine startup") { container.store.state.engine == EngineStatus.Running }
            activity.onActivity { assertTrue("Background calling should start", BackgroundCalling.setEnabled(it, true)) }
            await("foreground service notification") {
                notification(BackgroundCallingService.STATUS_ID)?.notification?.flags?.and(Notification.FLAG_FOREGROUND_SERVICE) != 0 &&
                    notification(BackgroundCallingService.STATUS_ID) != null
            }

            activity.moveToState(Lifecycle.State.CREATED)
            assertEquals(Lifecycle.State.CREATED, activity.state)
            fun emit(id: Int, state: CallState, name: String) = engine.emit(Event.CallStateChanged(
                CallId(id), AccountId(1), state, CallDirection.Incoming, "\"$name\" <sip:caller@example.test>", 0, "",
            ))

            emit(1, CallState.Incoming, "Bob")
            await("incoming call while activity is stopped") { caller() == "Bob" }
            val incoming = notification(BackgroundCallingService.CALL_ID)!!.notification
            assertEquals(Notification.CATEGORY_CALL, incoming.category)
            assertEquals("Only OS-authorized full-screen intents are attached", IncomingCallAccess.canUseFullScreen(context),
                incoming.fullScreenIntent != null)
            assertEquals("Silent fake engine must not request a looping system ringtone", 0,
                incoming.flags and Notification.FLAG_INSISTENT)
            if (Build.VERSION.SDK_INT >= 31) {
                assertEquals("android.app.Notification\$CallStyle", incoming.extras.getString(Notification.EXTRA_TEMPLATE))
                assertTrue("Answer must launch the call activity directly", callAction(Notification.EXTRA_ANSWER_INTENT).isActivity)
                assertTrue("Decline remains a direct broadcast action", callAction(Notification.EXTRA_DECLINE_INTENT).isBroadcast)
            }
            emit(2, CallState.Incoming, "Alice")
            emit(1, CallState.Ended, "Bob")
            await("second incoming call after caller cancellation") { caller() == "Alice" }

            val decline = callAction(Notification.EXTRA_DECLINE_INTENT)
            decline.send()
            await("notification Decline action") { engine.calls().contains("hangUp:2") }
            await("declined-call notification removal") { notification(BackgroundCallingService.CALL_ID) == null }

            emit(3, CallState.Incoming, "Charlie")
            await("another incoming call") { caller() == "Charlie" }
            emit(3, CallState.Ended, "Charlie")
            await("last caller cancellation removes notification") { notification(BackgroundCallingService.CALL_ID) == null }

            activity.close()
            assertEquals(Lifecycle.State.DESTROYED, activity.state)
            emit(4, CallState.Incoming, "Dana")
            await("incoming call after activity is destroyed") { caller() == "Dana" }
            assertTrue("Foreground service remains after closing activity", notification(BackgroundCallingService.STATUS_ID) != null)

            assertTrue(BackgroundCalling.setEnabled(context, false))
            await("disabled service removes status and incoming notifications") {
                notification(BackgroundCallingService.STATUS_ID) == null && notification(BackgroundCallingService.CALL_ID) == null
            }
            assertEquals(EngineStatus.Running, container.store.state.engine)
            assertEquals("Disabling background calling must preserve the shared engine", 0, engine.shutdownCount)
        } finally {
            BackgroundCalling.setEnabled(context, false)
            await("service cleanup") {
                notification(BackgroundCallingService.STATUS_ID) == null && notification(BackgroundCallingService.CALL_ID) == null
            }
            scenario?.close()
            runBlocking { withTimeout(5_000) { container.queue.submit { container.store.shutdown() }.await() } }
            container.queue.close()
            container.scope.cancel()
            application.containerOverride = previousOverride
        }
    }
}
