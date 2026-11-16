package org.dringg.phone.push

import android.Manifest
import android.os.Build
import android.os.Process
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.rule.GrantPermissionRule
import com.google.firebase.FirebaseApp
import java.io.File
import java.util.UUID
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.Uuid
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
 * Explicit operator-only synthetic SIP fixture, separate from the zero-provider FCM wake fixture.
 * All provider values refer to the deployment's own public IP, whose upstream traffic is blocked by its host policy.
 * Gateway routing is stored before constructing the app container, so Android never registers directly to that IP.
 */
@RunWith(AndroidJUnit4::class)
class HostedSipWakeSetupTest {
    @get:Rule val notifications: GrantPermissionRule = GrantPermissionRule.grant(
        *if (Build.VERSION.SDK_INT >= 33) arrayOf(Manifest.permission.POST_NOTIFICATIONS) else emptyArray(),
    )

    @Test fun prepareSyntheticAccountForRealSipIncomingAfterProcessDeath() = runBlocking {
        val app = ApplicationProvider.getApplicationContext<DringgApplication>()
        val directory = File(app.noBackupFilesDir, "hosted-sip-wake")
        val input = File(directory, "invite")
        assumeTrue("Private live SIP fixture is absent; no live test was requested", input.isFile)
        assertTrue("SIP fixture requires the dedicated disposable debug package", app.packageName == "org.dringg.phone.dev")
        assertTrue("SIP fixture requires real Firebase/native wiring", BuildConfig.FCM_ENABLED && !BuildConfig.DEMO_MODE && !BuildConfig.NULL_AUDIO)
        assertTrue("SIP fixture targets only the owned gateway", BuildConfig.PUSH_GATEWAY_API_URL == "https://phone.dringg.com" &&
            BuildConfig.PUSH_GATEWAY_SIP_DOMAIN == "phone.dringg.com:5061")
        assertTrue("SIP fixture must use production process wiring", app.containerOverride == null)
        assertFalse("SIP fixture requires fresh test-owned data", File(app.filesDir, "dringg.sqlite").exists())
        withContext(Dispatchers.IO) {
            assertTrue("Fixture evidence directory unavailable", directory.isDirectory || directory.mkdirs())
            File(directory, "numeric-evidence-enabled").writeText("1")
        }
        val firebase = FirebaseApp.initializeApp(app)
        assertTrue("SIP fixture requires the dedicated Firebase project", firebase?.options?.projectId == "dringgphone")
        val vault = HostedGatewayVault.open(app)
        assertTrue("SIP fixture requires a fresh enrollment", withContext(Dispatchers.IO) { vault.session() == null && vault.routes().isEmpty() })
        val invite = try {
            assertTrue("Private invitation has an invalid size", input.length() in 47L..96L)
            input.readText(Charsets.UTF_8).trim().also {
                assertTrue("Private invitation has an invalid format", it.matches(Regex("dgi_[A-Za-z0-9_-]{43}")))
            }
        } finally { assertTrue("Private invitation must be removed after reading", input.delete()) }

        val id = Uuid.parse(UUID.randomUUID().toString()) ?: throw AssertionError("Fixture identity unavailable")
        val username = "dg_sip_fixture_" + id.toString().replace("-", "").take(16)
        val password = "fixture-only-" + UUID.randomUUID().toString()
        var installation: String? = null
        var remoteAccount: String? = null
        var ready = false
        try {
            withTimeout(120_000) {
                // Deliberately before app.container: no native adapter can resolve this saved UUID as direct SIP.
                withContext(Dispatchers.IO) {
                    val api = HostedGatewayHttpClient(BuildConfig.PUSH_GATEWAY_API_URL, BuildConfig.PUSH_GATEWAY_SIP_DOMAIN)
                    val session = api.enroll(invite)
                    vault.saveSession(session)
                    installation = session.installationId
                    writeResult(directory, session.installationId, id, null, ready = false)
                    val provider = HostedProviderUpload(HostedServer(OWNED_HOST, 5060, "udp"), username, password,
                        null, OWNED_HOST, null, "no", 300)
                    val created = api.createAccount(session, id, "Dringg live SIP fixture", provider)
                    vault.saveRoute(id, created)
                    remoteAccount = created.remoteId
                    writeResult(directory, session.installationId, id, created.remoteId, ready = false)
                }
                val container = app.container
                val controller = HostedGatewaySupport.controllerFor(container)
                    ?: throw AssertionError("Hosted SIP fixture production wiring unavailable")
                assertFalse("SIP fixture must not enable permanent background calling", BackgroundCalling.isEnabled(app))
                while (!controller.state.value.loaded) delay(50)
                assertTrue("Encrypted fixture route must load before any native account", controller.isRouted(id))
                controller.startPush().join()
                while (!controller.state.value.pushRegistered) {
                    assertTrue("Fixture token registration failed", controller.state.value.problem == null)
                    delay(100)
                }
                container.start()
                while (container.store.state.engine != EngineStatus.Running) {
                    assertTrue("Native SIP fixture engine unavailable", container.store.state.engine !is EngineStatus.Failed)
                    delay(50)
                }
                val original = StoredAccount(id, username, "$OWNED_HOST:5060", displayName = "Dringg live SIP fixture",
                    registrationExpirySeconds = 60)
                val result = container.queue.submit { container.store.saveAccount(original, password) }.await()
                assertTrue("Native fixture account could not be saved", result == null)
                while (true) {
                    val state = container.store.state
                    val profile = state.profiles.firstOrNull { it.id == id }
                    if (profile != null && state.registrationOf(profile)?.registration == RegistrationState.Registered) break
                    delay(100)
                }
                assertTrue("Fixture must contain one account and no calls", container.store.state.profiles.size == 1 && container.store.state.calls.isEmpty())
                assertTrue("Original synthetic provider settings must stay local", container.store.state.profiles.single().settings.domain == "$OWNED_HOST:5060")
                withContext(Dispatchers.IO) { writeResult(directory, installation!!, id, remoteAccount, ready = true) }
                ready = true
            }
        } catch (_: Exception) {
            // Stack traces or API exceptions must never include invitation/password/credential response values.
            throw AssertionError("Synthetic SIP fixture setup did not complete within its bounded checks")
        } finally {
            if (!ready) {
                withContext(Dispatchers.IO) {
                    val known = installation ?: vault.session()?.installationId
                    if (known != null) writeResult(directory, known, id, remoteAccount, ready = false)
                }
                PushSupport.setEnabled(app, false)
            }
        }
    }

    private fun writeResult(directory: File, installation: String, id: Uuid, account: String?, ready: Boolean) {
        assertTrue("Fixture installation identity is invalid", installation.matches(Regex("ins_[0-9a-f]{32}")))
        assertTrue("Fixture account identity is invalid", account == null || account.matches(Regex("acc_[0-9a-f]{32}")))
        assertTrue("Fixture result directory unavailable", directory.isDirectory || directory.mkdirs())
        val result = JSONObject().put("version", 1).put("installation_id", installation).put("client_account_id", id.toString())
            .put("account_id", account ?: JSONObject.NULL).put("setup_pid", Process.myPid()).put("ready", ready)
            .put("native_gateway_registered", ready).put("provider_accounts", if (account == null) 0 else 1)
            .put("provider_host", OWNED_HOST).put("provider_port", 5060).put("provider_transport", "udp")
            .put("project", "dringgphone").toString()
        val temporary = File(directory, "result.tmp")
        temporary.writeText(result, Charsets.UTF_8)
        assertTrue("Fixture result could not be stored", temporary.renameTo(File(directory, "result.json")))
    }

    companion object { private const val OWNED_HOST = "193.180.212.233" }
}
