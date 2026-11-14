package org.dringg.phone

import android.Manifest
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertTextContains
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTextReplacement
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.rule.GrantPermissionRule
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.HistoryEntry
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.state.EngineStatus
import org.dringg.phone.ui.AppViewModel
import org.dringg.phone.ui.DringgApp
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Compose UI tests of the main flows against the FakeEngine (no native library, no network): account form validation,
 * keypad typing and the call button's disabled reason, answering from the incoming banner, calling back from history.
 */
@RunWith(AndroidJUnit4::class)
class ComposeFlowsTest {
    @get:Rule val compose = createComposeRule()
    @get:Rule val mic: GrantPermissionRule = GrantPermissionRule.grant(Manifest.permission.RECORD_AUDIO)

    private val engine = FakeEngine()
    private lateinit var vm: AppViewModel

    private fun launch(registeredAccount: Boolean = false) {
        val container = AppContainer.injected(engine, { sink -> engine.setEventSink(sink) })
        container.start()
        compose.waitUntil(5_000) { container.store.state.engine == EngineStatus.Running }
        if (registeredAccount) {
            container.queue.submit { container.store.saveAccount(StoredAccount(Uuid.of(1), "1003", "pbx.example"), "pw") }
            compose.waitUntil(5_000) { container.store.state.profiles.size == 1 }
            engine.emit(Event.Registration(AccountId(1), RegistrationState.Registered, 200, "OK"))
        }
        vm = AppViewModel(container)
        compose.setContent { DringgApp(vm) }
    }

    @Test
    fun addAccountFormValidation() {
        launch()
        compose.onNodeWithTag("tab_Settings").performClick()
        compose.onNodeWithTag("addAccount").performScrollTo().performClick()
        compose.onNodeWithTag("saveAccount").performScrollTo().assertIsNotEnabled()
        compose.onNodeWithTag("saveBlockedReason").assertTextContains("Enter the user name.")
        compose.onNodeWithTag("field_username").performTextInput("1003")
        compose.onNodeWithTag("field_domain").performTextInput("pbx.example")
        compose.onNodeWithTag("field_expiry").performScrollTo().performTextInput("abc")
        compose.onNodeWithTag("saveAccount").performScrollTo().assertIsNotEnabled()
        compose.onNodeWithTag("saveBlockedReason").assertTextContains("whole number of seconds", substring = true)
        compose.onNodeWithTag("field_expiry").performTextReplacement("300")
        compose.onNodeWithTag("saveAccount").performScrollTo().assertIsEnabled().performClick()
        compose.waitUntil(5_000) { engine.saved().isNotEmpty() }
        compose.waitUntil(5_000) { compose.onAllNodes(hasTestTag("saveAccount")).fetchSemanticsNodes().isEmpty() }
        compose.onNodeWithText("1003@pbx.example").assertIsDisplayed()
        assertTrue(engine.calls().any { it == "addAccount:1003@pbx.example" })
    }

    @Test
    fun keypadTypingAndCallButtonReason() {
        launch(registeredAccount = true)
        compose.onNodeWithTag("callButton").performScrollTo().assertIsNotEnabled()
        compose.onNodeWithTag("callDisabledReason").assertTextContains("Enter a number or address.")
        for (k in "600") compose.onNodeWithTag("key_$k").performScrollTo().performClick()
        compose.onNodeWithTag("dialField").assertTextContains("600")
        compose.onNodeWithTag("callButton").performScrollTo().assertIsEnabled()
        compose.waitUntil(2_000) { compose.onAllNodes(hasTestTag("callDisabledReason")).fetchSemanticsNodes().isEmpty() }
        compose.onNodeWithTag("callButton").performClick()
        compose.waitUntil(5_000) { engine.calls().contains("makeCall:1:600") }
    }

    @Test
    fun incomingBannerAnswer() {
        launch(registeredAccount = true)
        engine.emit(Event.CallStateChanged(CallId(3), AccountId(1), CallState.Incoming, CallDirection.Incoming, "\"Bob\" <sip:200@pbx>", 0, ""))
        compose.waitUntil(5_000) { compose.onAllNodes(hasTestTag("incomingBanner")).fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("Bob").assertIsDisplayed()
        compose.onNodeWithTag("answerButton").performClick()
        compose.waitUntil(5_000) { engine.calls().contains("answer:3") }
    }

    @Test
    fun historyCallBack() {
        engine.setHistory(
            listOf(
                HistoryEntry(
                    id = 9, direction = CallDirection.Incoming, answered = false, missed = true, srtp = false, endSipStatus = 487,
                    startedAt = null, answeredAt = null, endedAt = null, durationSecs = 0.0, remoteUri = "sip:alice@pbx.example",
                    remoteDisplay = "Alice", accountUuid = null, accountLabel = "1003@pbx.example", endReason = "", codec = "",
                ),
            ),
        )
        launch(registeredAccount = true)
        compose.onNodeWithTag("tab_History").performClick()
        compose.waitUntil(5_000) { compose.onAllNodes(hasTestTag("history_9")).fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithTag("history_9").performClick()
        compose.waitUntil(5_000) { engine.calls().contains("makeCall:1:sip:alice@pbx.example") }
    }
}
