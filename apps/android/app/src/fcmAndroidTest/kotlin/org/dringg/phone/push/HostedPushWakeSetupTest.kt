package org.dringg.phone.push

import android.Manifest
import android.os.Build
import android.os.Process
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.rule.GrantPermissionRule
import com.google.firebase.FirebaseApp
import java.io.File
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.dringg.app.core.state.EngineStatus
import org.dringg.phone.BuildConfig
import org.dringg.phone.DringgApplication
import org.dringg.phone.telecom.BackgroundCalling
import org.json.JSONObject
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Explicit live fixture only. A private host-supplied invite enables this test; ordinary test runs skip it.
 * Success deliberately preserves encrypted enrollment and opt-in so the host can kill the ordinary process,
 * send real FCM from the private server, and observe automatic wake without launching an Activity.
 * No provider account, SIP engine, microphone, or incoming call is created during setup.
 */
@RunWith(AndroidJUnit4::class)
class HostedPushWakeSetupTest {
    @get:Rule val notifications: GrantPermissionRule = GrantPermissionRule.grant(
        *if (Build.VERSION.SDK_INT >= 33) arrayOf(Manifest.permission.POST_NOTIFICATIONS) else emptyArray(),
    )

    @Test fun prepareDedicatedInstallationForRealFcmProcessDeathWake() = runBlocking {
        val application = ApplicationProvider.getApplicationContext<DringgApplication>()
        val directory = File(application.noBackupFilesDir, "hosted-push-wake")
        val input = File(directory, "invite")
        assumeTrue("Private live hosted-push fixture is absent; no public-service test was requested", input.isFile)
        assertTrue("Live fixture requires the dedicated debug package", application.packageName == "org.dringg.phone.dev")
        assertTrue("Live fixture requires Firebase support", BuildConfig.FCM_ENABLED)
        assertFalse("Live fixture requires production wiring rather than demo/null-audio wiring", BuildConfig.DEMO_MODE || BuildConfig.NULL_AUDIO)
        assertTrue("Live fixture uses the configured DringgPhone HTTPS gateway", BuildConfig.PUSH_GATEWAY_API_URL == "https://phone.dringg.com")
        assertTrue("Live fixture must not replace the process container", application.containerOverride == null)
        assertFalse("Live fixture requires fresh test-owned application data", File(application.filesDir, "dringg.sqlite").exists())

        val vault = HostedGatewayVault.open(application)
        assertTrue("Live fixture requires a fresh enrollment", vault.session() == null && vault.routes().isEmpty())
        val invite = try {
            assertTrue("Private live invitation has an invalid size", input.length() in 47L..96L)
            input.readText(Charsets.UTF_8).trim().also {
                assertTrue("Private live invitation has an invalid format", it.matches(Regex("dgi_[A-Za-z0-9_-]{43}")))
            }
        } finally {
            assertTrue("Private invitation must be removed immediately after reading", input.delete())
        }

        val container = application.container
        val controller = HostedGatewaySupport.controllerFor(container)
            ?: throw AssertionError("Production hosted calling wiring is unavailable")
        val project = try { FirebaseApp.initializeApp(application)?.options?.projectId } catch (_: Exception) { null }
        assertTrue("Live fixture requires the dedicated DringgPhone Firebase project", project == "dringgphone")
        assertFalse("Persistent foreground calling must remain disabled for this push-only fixture", BackgroundCalling.isEnabled(application))
        var success = false
        try {
            try {
                withTimeout(60_000) {
                    while (!controller.state.value.loaded) delay(50)
                    controller.enroll(invite).join()
                    vault.session()?.let { writeResult(directory, it.installationId, ready = false) }
                    while (!controller.state.value.pushRegistered) {
                        assertTrue("Live hosted enrollment failed", controller.state.value.problem == null)
                        delay(100)
                    }
                }
            } catch (_: kotlinx.coroutines.TimeoutCancellationException) {
                throw AssertionError("Live hosted enrollment/token registration did not finish within 60 seconds")
            }
            val session = vault.session() ?: throw AssertionError("Encrypted live enrollment is missing")
            assertTrue("Live enrollment returned an invalid installation identifier", session.installationId.matches(Regex("ins_[0-9a-f]{32}")))
            assertTrue("Explicit push opt-in must remain enabled", PushSupport.isEnabled(application))
            assertTrue("The live gateway must have accepted the Firebase token", controller.state.value.pushRegistered)
            assertTrue("Setup must leave the SIP engine unstarted", container.store.state.engine == EngineStatus.Starting)
            assertTrue("Setup must not create SIP accounts or calls", container.store.state.profiles.isEmpty() && container.store.state.calls.isEmpty())
            assertFalse("Setup must not create a native SIP database", File(application.filesDir, "dringg.sqlite").exists())
            writeResult(directory, session.installationId, ready = true)
            success = true
        } finally {
            // A failed setup does not keep collecting push tokens. Preserve any encrypted session and the safe ID
            // marker so the host can revoke precisely this temporary installation through the private server helper.
            if (!success) {
                vault.session()?.let { writeResult(directory, it.installationId, ready = false) }
                PushSupport.setEnabled(application, false)
            }
        }
    }

    private fun writeResult(directory: File, installation: String, ready: Boolean) {
        assertTrue("Invalid fixture installation identifier", installation.matches(Regex("ins_[0-9a-f]{32}")))
        assertTrue("Private fixture directory is unavailable", directory.isDirectory || directory.mkdirs())
        val value = JSONObject().put("version", 1).put("installation_id", installation)
            .put("setup_pid", Process.myPid()).put("ready", ready).put("engine_started", false)
            .put("provider_accounts", 0).put("project", "dringgphone").toString()
        val temporary = File(directory, "result.tmp")
        temporary.writeText(value, Charsets.UTF_8)
        assertTrue("Private fixture result could not be stored", temporary.renameTo(File(directory, "result.json")))
    }
}
