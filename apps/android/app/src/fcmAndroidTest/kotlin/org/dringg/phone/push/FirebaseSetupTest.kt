package org.dringg.phone.push

import android.Manifest
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.rule.GrantPermissionRule
import com.google.firebase.FirebaseApp
import java.io.File
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.state.EngineStatus
import org.dringg.phone.AppContainer
import org.dringg.phone.BuildConfig
import org.dringg.phone.DringgApplication
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Real GMS/Firebase registration with an isolated fake SIP engine; no gateway enrollment or provider account. */
@RunWith(AndroidJUnit4::class)
class FirebaseSetupTest {
    @get:Rule val notifications: GrantPermissionRule = GrantPermissionRule.grant(Manifest.permission.POST_NOTIFICATIONS)

    @Test fun dedicatedFirebaseProjectIssuesAndSecurelyPersistsARegistrationToken() = runBlocking {
        val application = ApplicationProvider.getApplicationContext<DringgApplication>()
        val previous = application.containerOverride
        val engine = FakeEngine()
        val container = AppContainer.injected(engine, { sink -> engine.setEventSink(sink) })
        application.containerOverride = container
        try {
            assertTrue("The instrumentation APK must enable Firebase", BuildConfig.FCM_ENABLED)
            val firebase = try { FirebaseApp.initializeApp(application) } catch (_: Exception) {
                throw AssertionError("Firebase could not initialize from the APK configuration")
            }
            assertTrue("Firebase app configuration is missing", firebase != null)
            assertEquals("Firebase project must be DringgPhone", "dringgphone", firebase!!.options.projectId)
            assertTrue("Firebase sender configuration is missing", firebase.options.gcmSenderId?.matches(Regex("[0-9]{1,32}")) == true)
            assertNull("The token test must not enroll a hosted gateway", HostedGatewaySupport.controllerFor(container))
            PushSupport.initialize(application, container)
            assertTrue("Explicit push opt-in could not start", PushSupport.setEnabled(application, true))
            val token = try {
                withTimeout(30_000) {
                    var value = PushSupport.tokenForEnrollment(application)
                    while (value == null) {
                        delay(100)
                        value = PushSupport.tokenForEnrollment(application)
                    }
                    value
                }
            } catch (_: Exception) {
                throw AssertionError("Firebase did not issue and persist a registration token within 30 seconds")
            }
            assertTrue("Firebase registration token format is unsupported", PushRegistration.validToken(token))
            val file = File(application.noBackupFilesDir, "push/fcm-token")
            assertTrue("Encrypted token storage is missing or unbounded", file.isFile && file.length() in 1L..4096L)
            assertTrue("Push token must be encrypted at rest", !String(file.readBytes(), Charsets.ISO_8859_1).contains(token))
            assertTrue("Encrypted token did not round-trip", PushTokenVault(application).read() == token)
            assertTrue("Push token leaked into application state", !container.store.state.toString().contains(token))
            assertEquals("Token registration must not start the SIP engine", EngineStatus.Starting, container.store.state.engine)
            assertTrue("Token registration must not provision SIP accounts", engine.calls().isEmpty())
        } finally {
            PushSupport.setEnabled(application, false)
            try {
                withTimeout(5_000) {
                    while (File(application.noBackupFilesDir, "push/fcm-token").exists()) delay(50)
                }
            } finally {
                application.containerOverride = previous
                container.queue.close()
                container.scope.cancel()
                // Restore process wiring for any subsequent instrumentation classes without starting its engine.
                PushSupport.initialize(application, application.container)
            }
        }
    }
}
