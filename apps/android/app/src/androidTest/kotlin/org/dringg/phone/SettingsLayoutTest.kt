package org.dringg.phone

import android.content.res.Configuration
import android.graphics.Bitmap
import androidx.activity.compose.LocalActivityResultRegistryOwner
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.material3.Surface
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertTextContains
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.Density
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import java.util.Locale
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.i18n.L10n
import org.dringg.app.core.presentation.AppearanceMode
import org.dringg.app.core.presentation.DiagnosticsLogLevel
import org.dringg.phone.push.GatewayRoute
import org.dringg.phone.push.HostedAccountStatus
import org.dringg.phone.push.HostedCreatedAccount
import org.dringg.phone.push.HostedGatewayApi
import org.dringg.phone.push.HostedGatewayController
import org.dringg.phone.push.HostedGatewaySession
import org.dringg.phone.push.HostedGatewayStorage
import org.dringg.phone.push.HostedProviderStatus
import org.dringg.phone.push.HostedProviderUpload
import org.dringg.phone.push.HostedRouteMetadata
import org.dringg.phone.ui.screens.DiagnosticsActions
import org.dringg.phone.ui.screens.DiagnosticsScreen
import org.dringg.phone.ui.screens.SettingsActions
import org.dringg.phone.ui.screens.SettingsScreen
import org.dringg.phone.ui.theme.DringgTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Actual Settings UI with synthetic in-memory data only: no native SIP, Firebase, server or real account storage. */
@RunWith(AndroidJUnit4::class)
class SettingsLayoutTest {
    @get:Rule val compose = createComposeRule()
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val hostedId = Uuid.of(7)
    private val directId = Uuid.of(8)
    private val domain = "gateway.example.test:5061"
    private val remoteId = "acc_" + "3".repeat(32)
    private val syntheticSession = HostedGatewaySession("ins_" + "1".repeat(32), "ten_" + "2".repeat(32), "dpi_" + "a".repeat(43))
    private val syntheticRoute = GatewayRoute("dgp_" + "4".repeat(32), domain, "UI-route-secret-never-visible")

    private inner class Storage : HostedGatewayStorage {
        var enrolled: HostedGatewaySession? = syntheticSession
        var routed = true
        var enabled = true
        override fun session() = enrolled
        override fun saveSession(session: HostedGatewaySession) { enrolled = session }
        override fun routes() = if (routed) mapOf(hostedId to HostedRouteMetadata(hostedId, remoteId, 1,
            syntheticRoute.username, domain, enabled)) else emptyMap()
        override fun route(account: Uuid) = syntheticRoute.takeIf { routed && account == hostedId }
        override fun saveRoute(account: Uuid, created: HostedCreatedAccount) { routed = true }
        override fun saveAvailability(account: Uuid, enabled: Boolean, pending: Boolean, revision: Int?) { this.enabled = enabled }
        override fun pendingTokenRemoval() = false
        override fun setPendingTokenRemoval(pending: Boolean) = Unit
        override fun removeRoute(account: Uuid) { routed = false }
        override fun clearRoutes() { routed = false }
        override fun removeSession() { enrolled = null }
    }

    private inner class Api : HostedGatewayApi {
        val mutations = AtomicInteger()
        val observations = AtomicInteger()
        override fun createAccount(session: HostedGatewaySession, id: Uuid, label: String, provider: HostedProviderUpload): HostedCreatedAccount =
            error("No provider upload in a layout fixture")
        override fun accountStatus(session: HostedGatewaySession, remoteId: String): HostedAccountStatus {
            observations.incrementAndGet()
            return HostedAccountStatus(remoteId, 1, true, HostedProviderStatus.Registered, System.currentTimeMillis() / 1000, true)
        }
        override fun setAccountEnabled(session: HostedGatewaySession, remoteId: String, enabled: Boolean): HostedAccountStatus {
            mutations.incrementAndGet()
            return HostedAccountStatus(remoteId, 2, enabled, if (enabled) HostedProviderStatus.Registered else HostedProviderStatus.Disabled,
                System.currentTimeMillis() / 1000, true)
        }
        override fun deleteAccount(session: HostedGatewaySession, remoteId: String) { mutations.incrementAndGet() }
        override fun registerToken(session: HostedGatewaySession, token: String) = Unit
        override fun deleteToken(session: HostedGatewaySession) { mutations.incrementAndGet() }
        override fun revokeInstallation(session: HostedGatewaySession) { mutations.incrementAndGet() }
    }

    private inner class Fixture : AutoCloseable {
        val engine = FakeEngine()
        val container = AppContainer.injected(engine, engine::setEventSink)
        val api = Api()
        val storage = Storage()
        val diagnostics = AtomicInteger()
        val edits = AtomicInteger()
        val toggles = AtomicInteger()
        val controller: HostedGatewayController
        var appearance by mutableStateOf(AppearanceMode.Light)
        init {
            container.holder.target = engine
            engine.setEventSink(container.store::applyEvent)
            container.store.start()
            controller = HostedGatewayController(container, api, storage, domain, { true }, { true }, { true }, { "Synthetic-UI-Token" })
            // Attach before account creation: no stale pre-existing account refresh can race the fixture's status.
            assertEquals(null, container.store.saveAccount(StoredAccount(directId, "desk", "office.example.test", displayName = "Office"), "UI-provider-secret-never-visible"))
            assertEquals(null, container.store.saveAccount(StoredAccount(hostedId, "studio", "studio.example.test", displayName = "Studio"), "UI-provider-secret-never-visible"))
        }
        fun ready() {
            compose.waitUntil(5_000) { controller.state.value.loaded && controller.state.value.awaitingReconfiguration.isEmpty() }
            container.store.state.profiles.forEach { profile -> profile.engineId?.let {
                engine.emit(Event.Registration(it, RegistrationState.Registered, 200, "OK"))
            } }
            controller.refreshStatuses()
            compose.waitUntil(5_000) { hostedId in controller.state.value.accountStatuses }
        }
        override fun close() {
            runBlocking { withTimeout(5_000) { container.queue.submit { container.store.shutdown() }.await() } }
            container.queue.close()
            container.scope.cancel()
        }
    }

    @Test fun englishDefaultText() = exercise("en", 1f)
    @Test fun frenchDefaultText() = exercise("fr", 1f)
    @Test fun englishLargeText() = exercise("en", 1.5f)
    @Test fun frenchLargeText() = exercise("fr", 1.5f)

    @Test fun diagnosticsPauseAndResume() {
        val base = instrumentation.targetContext
        val configuration = Configuration(base.resources.configuration).apply {
            setLocale(Locale.ENGLISH)
            fontScale = 1.5f
        }
        val context = base.createConfigurationContext(configuration)
        val calls = AtomicInteger()
        compose.setContent {
            CompositionLocalProvider(
                LocalContext provides context,
                LocalConfiguration provides configuration,
                LocalDensity provides Density(base.resources.displayMetrics.density, 1.5f),
            ) {
                DringgTheme(AppearanceMode.Light) {
                    Surface(Modifier.fillMaxSize().safeDrawingPadding()) {
                        DiagnosticsScreen(
                            levelThisLaunch = DiagnosticsLogLevel.Info,
                            nextLevel = DiagnosticsLogLevel.Info,
                            actions = DiagnosticsActions(
                                close = {},
                                text = { "Snapshot ${calls.incrementAndGet()}" },
                                setLevel = {},
                                simulateIncoming = null,
                            ),
                        )
                    }
                }
            }
        }
        compose.waitUntil(5_000) { calls.get() >= 1 }
        compose.onNodeWithTag("diagnosticsPauseToggle")
            .assertIsDisplayed()
            .assertTextContains(context.getString(R.string.diag_pause))
            .assert(SemanticsMatcher.expectValue(SemanticsProperties.StateDescription, context.getString(R.string.diag_updates_live)))
        assertVisibleTextFits()

        compose.onNodeWithTag("diagnosticsPauseToggle").performClick()
        compose.onNodeWithTag("diagnosticsPauseToggle")
            .assertTextContains(context.getString(R.string.diag_resume))
            .assert(SemanticsMatcher.expectValue(SemanticsProperties.StateDescription, context.getString(R.string.diag_updates_paused)))
        val pausedCalls = calls.get()
        Thread.sleep(1_500)
        compose.waitForIdle()
        assertEquals(pausedCalls, calls.get())

        compose.onNodeWithTag("diagnosticsPauseToggle").performClick()
        compose.onNodeWithTag("diagnosticsPauseToggle")
            .assertTextContains(context.getString(R.string.diag_pause))
            .assert(SemanticsMatcher.expectValue(SemanticsProperties.StateDescription, context.getString(R.string.diag_updates_live)))
        compose.waitUntil(5_000) {
            val text = compose.onNodeWithTag("diagnosticsReport").fetchSemanticsNode()
                .config.getOrNull(SemanticsProperties.Text).orEmpty().joinToString("")
            calls.get() > pausedCalls && text.startsWith("Snapshot ") && text != "Snapshot $pausedCalls"
        }
    }

    private fun exercise(language: String, fontScale: Float) {
        val previousLocale = Locale.getDefault()
        val previousLanguage = L10n.current.language
        val locale = Locale.forLanguageTag(language)
        Locale.setDefault(locale)
        L10n.select(language)
        try {
            Fixture().use { fixture ->
                fixture.ready()
                val base = instrumentation.targetContext
                val configuration = Configuration(base.resources.configuration).apply { setLocale(locale); this.fontScale = fontScale }
                val context = base.createConfigurationContext(configuration)
                val stem = "$language-${if (fontScale > 1f) "large" else "default"}"
                compose.setContent {
                    val state by fixture.container.store.stateFlow.collectAsStateWithLifecycle()
                    val resultOwner = requireNotNull(LocalActivityResultRegistryOwner.current)
                    CompositionLocalProvider(LocalContext provides context, LocalConfiguration provides configuration,
                        LocalDensity provides Density(base.resources.displayMetrics.density, fontScale),
                        LocalActivityResultRegistryOwner provides resultOwner) {
                        DringgTheme(fixture.appearance) {
                            Surface(Modifier.fillMaxSize().safeDrawingPadding()) {
                                SettingsScreen(state, fixture.container.store.meta, fixture.appearance, true, "layout-fixture",
                                    SettingsActions({}, { fixture.edits.incrementAndGet() }, { _, _ -> fixture.toggles.incrementAndGet() }, {},
                                        { fixture.appearance = it }, { fixture.diagnostics.incrementAndGet() }, {}), hostedGateway = fixture.controller)
                            }
                        }
                    }
                }
                try {
                compose.onNodeWithText(if (language == "fr") "Paramètres" else "Settings").assertIsDisplayed()
                compose.onNodeWithText("Office").assertIsDisplayed()
                compose.onNodeWithText("Studio").assertIsDisplayed()
                compose.onNodeWithTag("hostedDetails_$hostedId").assertDoesNotExist()
                compose.onNodeWithTag("settingsCallingHelp").assertDoesNotExist()
                compose.onNodeWithText(context.getString(R.string.hosted_description)).assertDoesNotExist()
                compose.onNodeWithText(context.getString(R.string.settings_background_calls_note)).assertDoesNotExist()
                compose.onAllNodesWithText(context.getString(R.string.hosted_provider_registered)).assertCountEquals(1)
                screenshot("$stem-main")
                assertVisibleTextFits()

                compose.onNodeWithText("Office").performClick()
                assertEquals(1, fixture.edits.get())
                compose.onNodeWithTag("accountAvailability_$hostedId").performScrollTo().performClick()
                compose.onNodeWithText(context.getString(R.string.hosted_offline_consent)).assertIsDisplayed()
                compose.onNodeWithText(context.getString(R.string.action_cancel)).performClick()
                assertEquals(0, fixture.toggles.get())

                compose.onNodeWithTag("settingsHosted").performScrollTo().performClick()
                compose.onNodeWithTag("hostedAccount_$directId").performScrollTo().assertIsDisplayed().assertIsEnabled()
                compose.onNodeWithTag("hostedAvailability_$hostedId").performScrollTo().assertIsDisplayed()
                compose.onNodeWithTag("hostedDetails_$hostedId").performScrollTo().performClick()
                compose.onNodeWithText(context.getString(R.string.hosted_phone_connected)).performScrollTo().assertIsDisplayed()
                val beforeRefresh = fixture.api.observations.get()
                compose.onNodeWithText(context.getString(R.string.hosted_refresh_status)).performScrollTo().performClick()
                compose.waitUntil(5_000) { fixture.api.observations.get() > beforeRefresh }
                assertVisibleTextFits()
                screenshot("$stem-hosted-details")

                compose.onNodeWithTag("hostedAccount_$hostedId").performScrollTo().performClick()
                compose.onNodeWithText(context.getString(R.string.hosted_remove_consent)).assertIsDisplayed()
                assertVisibleTextFits()
                screenshot("$stem-consent")
                compose.onNodeWithText(context.getString(R.string.action_cancel)).performClick()
                compose.onNodeWithTag("settingsHostedHelp").performScrollTo().performClick()
                compose.onNodeWithText(context.getString(R.string.hosted_description)).performScrollTo().assertIsDisplayed()
                assertVisibleTextFits()
                compose.onNodeWithTag("settingsHosted").performScrollTo().performClick()
                compose.onNodeWithTag("hostedDetails_$hostedId").assertDoesNotExist()

                compose.onNodeWithTag("settingsCallPermissions").performScrollTo().performClick()
                compose.onNodeWithTag("backgroundCalling").performScrollTo().assertIsDisplayed()
                assertVisibleTextFits()
                screenshot("$stem-permissions")
                compose.onNodeWithTag("settingsCallingHelp").performScrollTo().performClick()
                compose.onNodeWithText(context.getString(R.string.settings_background_calls_note)).performScrollTo().assertIsDisplayed()
                assertVisibleTextFits()
                compose.onNodeWithText(context.getString(R.string.incoming_full_screen_note)).performScrollTo().assertIsDisplayed()
                assertVisibleTextFits()
                compose.onNodeWithTag("settingsCallPermissions").performScrollTo().performClick()
                compose.onNodeWithTag("backgroundCalling").assertDoesNotExist()

                compose.onNodeWithTag("settingsAbout").performScrollTo().performClick()
                compose.onNodeWithTag("diagnostics").performScrollTo().assertIsDisplayed().performClick()
                assertEquals(1, fixture.diagnostics.get())
                assertVisibleTextFits()
                screenshot("$stem-about")
                assertEquals(0, fixture.api.mutations.get())
                assertNoSecretText()
                } catch (error: Throwable) {
                    runCatching { screenshot("$stem-failure") }
                    throw error
                }
            }
        } finally {
            Locale.setDefault(previousLocale)
            L10n.select(previousLanguage)
        }
    }

    private fun assertVisibleTextFits() {
        val nodes = compose.onAllNodes(SemanticsMatcher.keyIsDefined(SemanticsProperties.Text), useUnmergedTree = true).fetchSemanticsNodes()
        for (node in nodes.filter { it.boundsInRoot.width > 0 && it.boundsInRoot.height > 0 }) {
            val layouts = mutableListOf<TextLayoutResult>()
            node.config.getOrNull(SemanticsActions.GetTextLayoutResult)?.action?.invoke(layouts)
            val label = node.config.getOrNull(SemanticsProperties.Text).orEmpty().joinToString(" ")
                .takeUnless { it.contains("secret") || it.contains("dpi_") || it.contains("dgp_") }?.take(160) ?: "<fixture field>"
            assertTrue("Visible synthetic Settings text overflows: $label; " + layouts.joinToString {
                "size=${it.size},lines=${it.lineCount},width=${it.didOverflowWidth},height=${it.didOverflowHeight}"
            }, layouts.none { layout ->
                // Intrinsic-width rounding can set didOverflowWidth for an otherwise fully drawn word.
                // Check actual laid-out line extents with one physical pixel of rounding tolerance instead.
                layout.didOverflowHeight || (0 until layout.lineCount).any { line ->
                    layout.isLineEllipsized(line) || layout.getLineLeft(line) < -1f ||
                        layout.getLineRight(line) > layout.size.width + 1f
                }
            })
        }
    }

    private fun assertNoSecretText() {
        val text = compose.onAllNodes(SemanticsMatcher.keyIsDefined(SemanticsProperties.Text), useUnmergedTree = true)
            .fetchSemanticsNodes().flatMap { it.config.getOrNull(SemanticsProperties.Text).orEmpty() }.joinToString(" ")
        assertTrue("Settings must never render fixture secrets", listOf("UI-provider-secret-never-visible", "UI-route-secret-never-visible", "dpi_", "dgp_")
            .none(text::contains))
    }

    private fun screenshot(name: String) {
        compose.waitForIdle()
        val directory = File(instrumentation.targetContext.noBackupFilesDir, "settings-layout-fixture").apply { mkdirs() }
        val image = requireNotNull(instrumentation.uiAutomation.takeScreenshot()) { "Synthetic screenshot unavailable" }
        File(directory, "$name.png").outputStream().use { assertTrue(image.compress(Bitmap.CompressFormat.PNG, 100, it)) }
        image.recycle()
    }
}
