package org.dringg.phone

import android.content.res.Configuration
import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertHeightIsAtLeast
import androidx.compose.ui.test.assertWidthIsAtLeast
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.presentation.AppearanceMode
import org.dringg.app.core.presentation.HandoffPresentation
import org.dringg.app.core.presentation.HistoryKind
import org.dringg.app.core.presentation.HistoryRowPresentation
import org.dringg.app.core.presentation.Icon as PresentationIcon
import org.dringg.app.core.state.AccountProfile
import org.dringg.app.core.state.AccountState
import org.dringg.app.core.state.AccountSummary
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.EngineStatus
import org.dringg.phone.push.HostedDeviceKind
import org.dringg.phone.push.HostedGatewayUiState
import org.dringg.phone.push.HostedMasterDevice
import org.dringg.phone.ui.DialUi
import org.dringg.phone.ui.HistoryUi
import org.dringg.phone.ui.MoveUi
import org.dringg.phone.ui.TransferUi
import org.dringg.phone.ui.screens.CallActions
import org.dringg.phone.ui.screens.CallsScreen
import org.dringg.phone.ui.screens.HistoryActions
import org.dringg.phone.ui.screens.HistoryScreen
import org.dringg.phone.ui.screens.KeypadActions
import org.dringg.phone.ui.screens.KeypadScreen
import org.dringg.phone.ui.screens.MoveSheet
import org.dringg.phone.ui.screens.TransferSheet
import org.dringg.phone.ui.theme.DringgTheme
import org.dringg.phone.ui.theme.color
import org.dringg.app.core.design.Colors
import org.junit.Assert.assertTrue
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.util.Locale
import java.io.File

@RunWith(AndroidJUnit4::class)
class CallRingingNoticeTest {
    @get:Rule val compose = createComposeRule()
    @Test fun englishMainScreenSwitchWaitsForServer() = exercise("en", 320)
    @Test fun french320Light() = exercise("fr", 320)
    @Test fun french360Light() = exercise("fr", 360)
    @Test fun french320Dark() = exercise("fr", 320, dark = true)
    @Test fun french360Dark() = exercise("fr", 360, dark = true)
    @Test fun frenchLargeTextKeepsActionsAccessible() = exercise("fr", 320, dark = true, fontScale = 2f)

    private fun exercise(language: String, width: Int, dark: Boolean = false, fontScale: Float = 1f) {
        val base = InstrumentationRegistry.getInstrumentation().targetContext
        val config = Configuration(base.resources.configuration).apply { setLocale(Locale.forLanguageTag(language)); this.fontScale = fontScale }
        val context = base.createConfigurationContext(config)
        val id = Uuid.of(71)
        val native = AccountId(1)
        val account = StoredAccount(id, "alice", "fixture.example", hasPassword = true)
        val app = AppState(engine = EngineStatus.Running, profiles = listOf(AccountProfile(account, native)),
            accounts = mapOf(native to AccountState(native, AccountSummary.from(account.configuration()), RegistrationState.Registered)))
        val own = "ins_" + "1".repeat(32)
        val pc = HostedMasterDevice("ins_" + "2".repeat(32), "Office computer with a long shared workspace name", HostedDeviceKind.Desktop)
        var hosted by mutableStateOf(HostedGatewayUiState(realtimeConnected = true, installationId = own,
            presenceAccounts = setOf(id), readyAccounts = setOf(id), masterDevices = mapOf(id to pc)))
        var requests = 0
        var automatic = 0
        var shownApp by mutableStateOf(app)
        val actions = KeypadActions({}, {}, {}, {}, {}, {}, {}, {}, {}, {}, {}, {},
            receiveCallsHere = { requests++; hosted = hosted.copy(pendingMasterChanges = setOf(id)) },
            automaticRinging = { automatic++ })
        compose.setContent {
            CompositionLocalProvider(LocalContext provides context, LocalConfiguration provides config,
                LocalDensity provides Density(1f, fontScale)) {
                DringgTheme(if (dark) AppearanceMode.Dark else AppearanceMode.Light) {
                    Box(Modifier.requiredSize(width.dp, 600.dp).background(Colors.BG.color()).testTag("masterFixture")) { KeypadScreen(shownApp, DialUi(), false, actions, hostedState = hosted) }
                }
            }
        }
        val fixture = "$language-$width-${if (dark) "dark" else "light"}-${fontScale}x"
        fun capture(phase: String) = captureNotice(id, fixture, phase)
        fun options() = compose.onNodeWithTag("ringingOptions_$id").performScrollTo()
        compose.onNodeWithText(pc.name, useUnmergedTree = true).performScrollTo().assertIsDisplayed()
        assertNotTruncated("ringingDestination_$id")
        compose.onNodeWithTag("receiveCallsHere_$id").performScrollTo().assertHeightIsAtLeast(48.dp)
        compose.onNodeWithContentDescription(context.getString(R.string.ringing_receive_here)).assertIsDisplayed()
        options().assertHeightIsAtLeast(48.dp).assertWidthIsAtLeast(48.dp)
        capture("remote")
        options().performClick()
        compose.onNodeWithTag("automaticRinging_$id").assertIsDisplayed().performClick()
        assertEquals(1, automatic)
        compose.onNodeWithTag("receiveCallsHere_$id").performScrollTo().performClick()
        assertEquals(1, requests)
        compose.onNodeWithText(pc.name, useUnmergedTree = true).performScrollTo().assertIsDisplayed()
        compose.onNodeWithTag("receiveCallsHere_$id").assertDoesNotExist()
        compose.onNodeWithTag("ringingOptions_$id").assertDoesNotExist()
        compose.onNodeWithText(context.getString(R.string.ringing_updating), useUnmergedTree = true).assertIsDisplayed()
        capture("pending")
        compose.runOnIdle { hosted = hosted.copy(pendingMasterChanges = emptySet(), masterDevices = mapOf(id to pc.copy(installationId = own))) }
        compose.onNodeWithText(context.getString(R.string.ringing_this_device), useUnmergedTree = true).performScrollTo().assertIsDisplayed()
        assertNotTruncated("ringingDestination_$id")
        if (fontScale == 1f) assertTrue("Healthy notice should remain compact",
            compose.onNodeWithTag("ringingNotice_$id").fetchSemanticsNode().boundsInRoot.height <= 64f)
        compose.onNodeWithTag("receiveCallsHere_$id").assertDoesNotExist()
        options().performClick()
        compose.onNodeWithTag("automaticRinging_$id").performClick()
        assertEquals(2, automatic)
        capture("here")
        // Automatic remains available when local calling is disabled, so users can release a preference.
        compose.runOnIdle {
            shownApp = app.copy(profiles = listOf(app.profiles.single().copy(settings = account.copy(enabled = false))))
            hosted = hosted.copy(masterDevices = mapOf(id to pc), readyAccounts = emptySet())
        }
        compose.onNodeWithTag("receiveCallsHere_$id").assertDoesNotExist()
        options().performClick()
        compose.onNodeWithTag("automaticRinging_$id").performClick()
        assertEquals(3, automatic)
        compose.runOnIdle { hosted = hosted.copy(realtimeConnected = false) }
        compose.onNodeWithText(context.getString(R.string.ringing_reconnecting), useUnmergedTree = true).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(pc.name, useUnmergedTree = true).assertDoesNotExist()
        compose.onNodeWithTag("receiveCallsHere_$id").assertDoesNotExist()
        compose.onNodeWithTag("ringingOptions_$id").assertDoesNotExist()
        compose.onNodeWithText(context.getString(R.string.ringing_receiving_calls)).assertDoesNotExist()
        capture("unknown")
        compose.runOnIdle { hosted = hosted.copy(realtimeConnected = true, masterDevices = emptyMap()) }
        compose.onNodeWithText(context.getString(R.string.ringing_reconnecting), useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithTag("ringingOptions_$id").assertDoesNotExist()
        compose.runOnIdle { hosted = hosted.copy(masterDevices = mapOf(id to null)) }
        compose.onNodeWithText(context.getString(R.string.ringing_no_device), useUnmergedTree = true).assertIsDisplayed()
        options().assertIsDisplayed()
    }

    @Test fun historySubtitleWrapsWithoutTruncationAt200Percent() {
        val base = InstrumentationRegistry.getInstrumentation().targetContext
        val config = Configuration(base.resources.configuration).apply { setLocale(Locale.forLanguageTag("en")); fontScale = 2f }
        val context = base.createConfigurationContext(config)
        val longUri = "sip:alexandra.montgomery.reception@north-america.enterprise-pbx.example.com"
        val row = HistoryRowPresentation(
            id = 1L, kind = HistoryKind.Incoming, label = "Incoming", icon = PresentationIcon.PhoneIncoming,
            isMissed = false, title = "Alexandra Montgomery", subtitle = longUri,
            accountLabel = "work@pbx.example", timeText = "10:15", durationText = "02:34",
            note = null, srtp = true, copyText = longUri, canCallBack = true,
            accessibilityLabel = "Alexandra Montgomery, $longUri",
        )
        compose.setContent {
            CompositionLocalProvider(LocalContext provides context, LocalConfiguration provides config,
                LocalDensity provides Density(1f, 2f)) {
                DringgTheme(AppearanceMode.Light) {
                    Box(Modifier.requiredSize(320.dp, 600.dp).background(Colors.BG.color())) {
                        HistoryScreen(
                            HistoryUi(loaded = true, rows = listOf(row)),
                            HistoryActions({}, {}, {}, {}, {}),
                        )
                    }
                }
            }
        }
        val subtitleNode = compose.onNodeWithText(longUri, useUnmergedTree = true).assertIsDisplayed().fetchSemanticsNode()
        val layouts = mutableListOf<TextLayoutResult>()
        subtitleNode.config.getOrNull(SemanticsActions.GetTextLayoutResult)?.action?.invoke(layouts)
        assertTrue("Long caller URI must wrap without ellipsis clipping", layouts.isNotEmpty() && layouts.none { layout ->
            layout.didOverflowHeight || (0 until layout.lineCount).any { line -> layout.isLineEllipsized(line) }
        })
    }

    @Test fun inCallKeypadAndSheetsStayUsableAt200Percent() {
        val base = InstrumentationRegistry.getInstrumentation().targetContext
        val config = Configuration(base.resources.configuration).apply { setLocale(Locale.forLanguageTag("fr")); fontScale = 2f }
        val context = base.createConfigurationContext(config)
        val callId = CallId(1)
        val accountId = AccountId(1)
        val call = CallInfo(
            id = callId, account = accountId, state = CallState.Active, direction = CallDirection.Outgoing,
            remoteUri = "sip:100@pbx.example", media = MediaState.Active, srtpActive = true, codec = "opus",
            startTime = Timestamp(0),
        )
        val app = AppState(
            engine = EngineStatus.Running,
            calls = mapOf(callId to call),
            audioFocus = callId,
        )
        val tones = mutableListOf<Char>()
        val actions = CallActions(
            answer = {}, decline = {}, hangUp = {}, toggleMute = {}, toggleHold = {}, switchTo = {},
            hold = {}, dismiss = {}, dismissTransferMessage = {}, openTransfer = {},
            sendTone = { tones += it }, addCall = {}, openMicrophoneSettings = {},
        )
        var showTransfer by mutableStateOf(false)
        var showMove by mutableStateOf(false)
        var moveSelected by mutableStateOf(emptySet<String>())
        val moveChoices = (1..5).map { i ->
            HandoffPresentation.MoveChoice("dev-$i", "Appareil partagé $i du bureau", "Ordinateur", isPhone = false, online = true)
        }
        compose.setContent {
            CompositionLocalProvider(LocalContext provides context, LocalConfiguration provides config,
                LocalDensity provides Density(1f, 2f)) {
                DringgTheme(AppearanceMode.Light) {
                    Box(Modifier.requiredSize(320.dp, 560.dp).background(Colors.BG.color())) {
                        CallsScreen(app, Timestamp(5_000), microphoneGranted = true, actions = actions)
                        if (showTransfer) {
                            TransferSheet(
                                TransferUi(callId, "Alice", destination = "200", error = null, disabledReason = null),
                                onChange = {}, onSubmit = {}, onClose = { showTransfer = false },
                            )
                        }
                        if (showMove) {
                            MoveSheet(
                                MoveUi(callId, "Alice", loading = false, choices = moveChoices, selected = moveSelected,
                                    disabledReason = if (moveSelected.isEmpty()) "Select a device" else null),
                                onToggle = { id -> moveSelected = if (id in moveSelected) moveSelected - id else moveSelected + id },
                                onRing = {}, onClose = { showMove = false },
                            )
                        }
                    }
                }
            }
        }
        compose.onNodeWithContentDescription(context.getString(R.string.control_keypad)).performScrollTo().performClick()
        for (digit in "123456789*0#") {
            compose.onNodeWithTag("inCallKey_$digit").performScrollTo().assertIsDisplayed()
                .assertHeightIsAtLeast(48.dp).assertWidthIsAtLeast(48.dp).performClick()
        }
        assertEquals("123456789*0#", tones.joinToString(""))

        compose.runOnIdle { showTransfer = true }
        compose.onNodeWithTag("transferDestination").performScrollTo().assertIsDisplayed()
        compose.onNodeWithTag("transferSubmit").performScrollTo().assertIsDisplayed().assertHeightIsAtLeast(48.dp)

        compose.runOnIdle { showTransfer = false; showMove = true }
        compose.onNodeWithTag("moveDevice_dev-5").performScrollTo().assertIsDisplayed().performClick()
        compose.onNodeWithTag("moveRing").performScrollTo().assertIsDisplayed().assertHeightIsAtLeast(48.dp)
    }

    private fun assertNotTruncated(tag: String) {
        val node = compose.onNodeWithTag(tag, useUnmergedTree = true).fetchSemanticsNode()
        val layouts = mutableListOf<TextLayoutResult>()
        node.config.getOrNull(SemanticsActions.GetTextLayoutResult)?.action?.invoke(layouts)
        assertTrue("$tag must not clip or ellipsize text", layouts.isNotEmpty() && layouts.none { layout ->
            layout.didOverflowHeight || (0 until layout.lineCount).any { line -> layout.isLineEllipsized(line) }
        })
    }

    private fun captureNotice(id: Uuid, language: String, phase: String) {
        val image = compose.onNodeWithTag("ringingNotice_$id").captureToImage().asAndroidBitmap()
        val file = File(InstrumentationRegistry.getInstrumentation().targetContext.cacheDir, "call-master-$language-$phase.png")
        file.outputStream().use { image.compress(Bitmap.CompressFormat.PNG, 100, it) }
        val screen = compose.onNodeWithTag("masterFixture").captureToImage().asAndroidBitmap()
        File(file.parentFile, "call-master-$language-$phase-screen.png").outputStream().use {
            screen.compress(Bitmap.CompressFormat.PNG, 100, it)
        }
    }
}
