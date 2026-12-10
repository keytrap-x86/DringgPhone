package org.dringg.phone

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.material3.Text
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.cancel
import org.dringg.app.core.contacts.Contact
import org.dringg.app.core.contacts.ContactsRepository
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.platform.IdGenerator
import org.dringg.app.core.presentation.HandoffPresentation
import org.dringg.app.core.state.AppState
import org.dringg.phone.push.GatewayRoute
import org.dringg.phone.push.HostedAccountStatus
import org.dringg.phone.push.HostedCreatedAccount
import org.dringg.phone.push.HostedGatewayApi
import org.dringg.phone.push.HostedGatewayController
import org.dringg.phone.push.HostedGatewaySession
import org.dringg.phone.push.HostedGatewayStorage
import org.dringg.phone.push.HostedProviderUpload
import org.dringg.phone.push.HostedRouteMetadata
import org.dringg.phone.telecom.HandoffStatusText
import org.dringg.phone.telecom.IncomingCallStatusText
import org.dringg.phone.ui.ContactsController
import org.dringg.phone.ui.MoveUi
import org.dringg.phone.ui.components.NoticeRow
import org.dringg.phone.ui.components.StatusText
import org.dringg.phone.ui.components.statusLiveRegion
import org.dringg.phone.ui.screens.ContactsScreen
import org.dringg.phone.ui.screens.HostedPushSettings
import org.dringg.phone.ui.screens.MoveSheet
import org.dringg.phone.ui.theme.DringgTheme
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Compose semantics tests verifying WCAG 4.1.3 live-region announcements across shared components and screens. */
@RunWith(AndroidJUnit4::class)
class StatusLiveRegionSemanticsTest {
    @get:Rule val compose = createComposeRule()
    private val context get() = InstrumentationRegistry.getInstrumentation().targetContext

    private fun hasLiveRegion(mode: LiveRegionMode): SemanticsMatcher =
        SemanticsMatcher.expectValue(SemanticsProperties.LiveRegion, mode)

    @Test
    fun statusTextAndModifierExposeConfiguredLiveRegionMode() {
        compose.setContent {
            DringgTheme {
                Column {
                    StatusText("Polite update", modifier = Modifier.testTag("politeStatus"))
                    StatusText("Assertive alert", modifier = Modifier.testTag("assertiveStatus"), liveRegionMode = LiveRegionMode.Assertive)
                    Row(Modifier.testTag("mergedContainer").statusLiveRegion(mergeDescendants = true)) {
                        Text("Loading devices")
                    }
                }
            }
        }
        compose.onNodeWithTag("politeStatus").assert(hasLiveRegion(LiveRegionMode.Polite))
        compose.onNodeWithTag("assertiveStatus").assert(hasLiveRegion(LiveRegionMode.Assertive))
        compose.onNodeWithTag("mergedContainer").assert(hasLiveRegion(LiveRegionMode.Polite))
    }

    @Test
    fun noticeRowUsesAssertiveForErrorsAndPoliteForNonErrors() {
        compose.setContent {
            DringgTheme {
                Column {
                    NoticeRow("Blocking audio failure", isError = true, detail = "Check microphone permission")
                    NoticeRow("Audio on speaker", isError = false)
                }
            }
        }
        compose.onNodeWithText("Blocking audio failure", substring = true)
            .assert(hasLiveRegion(LiveRegionMode.Assertive))
        compose.onNodeWithText("Audio on speaker", substring = true)
            .assert(hasLiveRegion(LiveRegionMode.Polite))
    }

    @Test
    fun contactsScreenEmptyAndNoMatchesExposePoliteLiveRegion() {
        val engine = FakeEngine()
        val container = AppContainer.injected(engine, engine::setEventSink)
        val repo = object : ContactsRepository {
            private var items: List<Contact> = emptyList()
            override fun load(): List<Contact> = items
            override fun save(contacts: List<Contact>) { items = contacts }
        }
        val ids = object : IdGenerator {
            private var next = 1L
            override fun newUuid(): Uuid = Uuid.of(next++)
        }
        val controller = ContactsController(container.queue, repo, ids)
        try {
            compose.setContent {
                DringgTheme {
                    ContactsScreen(controller = controller, call = {})
                }
            }
            val emptyText = context.getString(R.string.contacts_empty)
            compose.waitUntil(5_000) { controller.state.value.loaded }
            compose.onNodeWithText(emptyText).assert(hasLiveRegion(LiveRegionMode.Polite))

            compose.onNodeWithTag("contactsSearch").performTextInput("nobody")
            val noMatchesText = context.getString(R.string.contacts_no_matches)
            compose.onNodeWithText(noMatchesText).assert(hasLiveRegion(LiveRegionMode.Polite))
        } finally {
            controller.close()
            container.queue.close()
            container.scope.cancel()
        }
    }

    @Test
    fun moveSheetLoadingStateExposesPoliteLiveRegion() {
        compose.setContent {
            DringgTheme {
                MoveSheet(
                    m = MoveUi(call = CallId(1), remoteName = "Alice", choices = emptyList(), selected = emptySet(), loading = true),
                    onToggle = {},
                    onRing = {},
                    onClose = {},
                )
            }
        }
        compose.onNodeWithTag("moveLoading").assert(hasLiveRegion(LiveRegionMode.Polite))
    }

    @Test
    fun moveSheetEmptyDevicesStateExposesPoliteLiveRegion() {
        compose.setContent {
            DringgTheme {
                MoveSheet(
                    m = MoveUi(call = CallId(1), remoteName = "Alice", choices = emptyList(), selected = emptySet(), loading = false),
                    onToggle = {},
                    onRing = {},
                    onClose = {},
                )
            }
        }
        val noDevicesText = context.getString(R.string.move_no_devices)
        compose.onNodeWithText(noDevicesText).assert(hasLiveRegion(LiveRegionMode.Polite))
    }

    @Test
    fun moveSheetNoOnlineDevicesStateExposesPoliteLiveRegion() {
        val offlineDevice = HandoffPresentation.MoveChoice(
            id = "inst-1",
            label = "Desk Mac (offline)",
            kind = "Computer",
            isPhone = false,
            online = false,
        )
        compose.setContent {
            DringgTheme {
                MoveSheet(
                    m = MoveUi(call = CallId(1), remoteName = "Alice", choices = listOf(offlineDevice), selected = emptySet(), loading = false),
                    onToggle = {},
                    onRing = {},
                    onClose = {},
                )
            }
        }
        compose.onNodeWithTag("moveNoOnline").assert(hasLiveRegion(LiveRegionMode.Polite))
    }

    @Test
    fun incomingCallAndHandoffStatusNodesExposePoliteLiveRegion() {
        compose.setContent {
            DringgTheme {
                Column {
                    IncomingCallStatusText(CallState.Incoming, userHandled = false, modifier = Modifier.testTag("incomingStatus"))
                    IncomingCallStatusText(CallState.Active, userHandled = true, modifier = Modifier.testTag("activeStatus"))
                    HandoffStatusText(context.getString(R.string.handoff_taking_over), modifier = Modifier.testTag("handoffStatus"))
                }
            }
        }
        compose.onNodeWithTag("incomingStatus").assert(hasLiveRegion(LiveRegionMode.Polite))
        compose.onNodeWithTag("activeStatus").assert(hasLiveRegion(LiveRegionMode.Polite))
        compose.onNodeWithTag("handoffStatus").assert(hasLiveRegion(LiveRegionMode.Polite))
    }

    @Test
    fun hostedPushSettingsRegisteringStatusExposesPoliteLiveRegion() {
        val engine = FakeEngine()
        val container = AppContainer.injected(engine, engine::setEventSink)
        val storage = object : HostedGatewayStorage {
            override fun session(): HostedGatewaySession? = HostedGatewaySession("ins_1", "ten_1", "dpi_1")
            override fun saveSession(session: HostedGatewaySession) = Unit
            override fun routes(): Map<Uuid, HostedRouteMetadata> = emptyMap()
            override fun route(account: Uuid): GatewayRoute? = null
            override fun saveRoute(account: Uuid, created: HostedCreatedAccount) = Unit
            override fun saveAvailability(account: Uuid, enabled: Boolean, pending: Boolean, revision: Int?) = Unit
            override fun pendingTokenRemoval(): Boolean = false
            override fun setPendingTokenRemoval(pending: Boolean) = Unit
            override fun removeRoute(account: Uuid) = Unit
            override fun clearRoutes() = Unit
            override fun removeSession() = Unit
        }
        val api = object : HostedGatewayApi {
            override fun createAccount(session: HostedGatewaySession, id: Uuid, label: String, provider: HostedProviderUpload): HostedCreatedAccount = error("unused")
            override fun accountStatus(session: HostedGatewaySession, remoteId: String): HostedAccountStatus = error("unused")
            override fun setAccountEnabled(session: HostedGatewaySession, remoteId: String, enabled: Boolean): HostedAccountStatus = error("unused")
            override fun deleteAccount(session: HostedGatewaySession, remoteId: String) = Unit
            override fun registerToken(session: HostedGatewaySession, token: String) = Unit
            override fun deleteToken(session: HostedGatewaySession) = Unit
            override fun revokeInstallation(session: HostedGatewaySession) = Unit
        }
        val controller = HostedGatewayController(
            container = container,
            api = api,
            storage = storage,
            gatewayDomain = "gateway.example.test:5061",
            pushEnabled = { true },
            enablePush = { true },
            disablePush = { true },
            currentToken = { null },
            pushHostingAvailable = true,
        )
        try {
            compose.setContent {
                DringgTheme {
                    HostedPushSettings(controller = controller, app = AppState(), openAppSettings = {})
                }
            }
            compose.waitUntil(5_000) { controller.state.value.loaded }
            compose.onNodeWithTag("settingsHosted").performClick()
            val registeringText = context.getString(R.string.hosted_registering_push)
            compose.onNodeWithText(registeringText).assert(hasLiveRegion(LiveRegionMode.Polite))
        } finally {
            container.queue.close()
            container.scope.cancel()
        }
    }
}
