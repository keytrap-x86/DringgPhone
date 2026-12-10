package org.dringg.phone

import android.Manifest
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertTextContains
import androidx.compose.ui.test.assertContentDescriptionEquals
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
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.state.EngineStatus
import org.dringg.phone.ui.AppViewModel
import org.dringg.phone.ui.DringgApp
import org.dringg.phone.ui.TransferUi
import org.dringg.phone.ui.screens.TransferSheet
import org.dringg.phone.ui.theme.DringgTheme
import org.junit.Assert.assertNotNull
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
        compose.onNodeWithTag("field_password").performScrollTo().assertContentDescriptionEquals("Password")
        compose.onNodeWithTag("field_expiry").assertDoesNotExist()
        compose.onNodeWithTag("field_parkTemplate").assertDoesNotExist()
        compose.onNodeWithTag("formAdvancedSip").performScrollTo().performClick()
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

    @Test
    fun contactsCreateEditSearchDeleteAndCallDirectly() {
        launch(registeredAccount = true)
        compose.onNodeWithTag("tab_Contacts").performClick()
        compose.waitUntil(5_000) { vm.contacts.state.value.loaded }
        compose.onNodeWithTag("contactsAdd").performClick()
        compose.onNodeWithTag("contactName").performTextInput("Alice")
        compose.onNodeWithTag("contactAddress").performTextInput("600")
        compose.onNodeWithTag("contactSave").performClick()
        compose.waitUntil(5_000) { vm.contacts.state.value.total == 1 && !vm.contacts.state.value.busy }
        val id = vm.contacts.state.value.rows.single().id
        compose.onNodeWithTag("contactPresence_$id").assertContentDescriptionEquals("Alice: Unknown")
        engine.emit(Event.PresenceChanged(org.dringg.app.core.domain.PresenceId(1), AccountId(1), org.dringg.app.core.domain.ContactAvailability.Available, "sip:600@pbx.example", 200, ""))
        compose.waitUntil(5_000) { vm.contacts.state.value.availability[id] == org.dringg.app.core.domain.ContactAvailability.Available }
        compose.onNodeWithTag("contactPresence_$id").assertContentDescriptionEquals("Alice: Available")
        compose.onNodeWithTag("contactEdit_$id").performScrollTo().performClick()
        compose.onNodeWithTag("contactName").performTextReplacement("Alice Cooper")
        compose.onNodeWithTag("contactSave").performClick()
        compose.waitUntil(5_000) { vm.contacts.state.value.draft == null }
        compose.onNodeWithTag("contactsSearch").performTextInput("missing")
        compose.waitUntil(5_000) { vm.contacts.state.value.rows.isEmpty() }
        compose.onNodeWithTag("contactsSearch").performTextReplacement("")
        compose.waitUntil(5_000) { vm.contacts.state.value.rows.size == 1 }
        engine.emit(Event.PresenceChanged(org.dringg.app.core.domain.PresenceId(2), AccountId(1), org.dringg.app.core.domain.ContactAvailability.Offline, "sip:600@pbx.example", 200, ""))
        compose.waitUntil(5_000) { vm.contacts.state.value.availability[id] == org.dringg.app.core.domain.ContactAvailability.Offline }
        compose.onNodeWithTag("contactPresence_$id").assertContentDescriptionEquals("Alice Cooper: Offline")
        compose.onNodeWithTag("contactCall_$id").performScrollTo().assertIsEnabled().performClick()
        compose.waitUntil(5_000) { engine.calls().contains("makeCall:1:600") && vm.tab.value == org.dringg.phone.ui.Tab.Calls }
        compose.onNodeWithTag("tab_Contacts").performClick()
        compose.onNodeWithTag("contactDelete_$id").performScrollTo().performClick()
        assertTrue(vm.contacts.state.value.total == 1)
        compose.onNodeWithTag("contactDeleteConfirm").performClick()
        compose.waitUntil(5_000) { vm.contacts.state.value.total == 0 }
    }

    @Test
    fun contactsFormExposesFieldErrorSemantics() {
        launch(registeredAccount = true)
        compose.onNodeWithTag("tab_Contacts").performClick()
        compose.waitUntil(5_000) { vm.contacts.state.value.loaded }
        compose.onNodeWithTag("contactsAdd").performClick()
        // Empty address fails validation with ContactError.Address mapped to contactAddress.
        compose.onNodeWithTag("contactName").performTextInput("Alice")
        compose.onNodeWithTag("contactSave").performClick()
        compose.waitUntil(5_000) { vm.contacts.state.value.error != null }
        val addressSemantics = compose.onNodeWithTag("contactAddress").fetchSemanticsNode().config
        assertNotNull(addressSemantics.getOrNull(SemanticsProperties.Error))
        // Empty name with valid address fails validation with ContactError.Name mapped to contactName.
        compose.onNodeWithTag("contactName").performTextReplacement("")
        compose.onNodeWithTag("contactAddress").performTextInput("600")
        compose.onNodeWithTag("contactSave").performClick()
        compose.waitUntil(5_000) { vm.contacts.state.value.error == org.dringg.app.core.contacts.ContactError.Name }
        val nameSemantics = compose.onNodeWithTag("contactName").fetchSemanticsNode().config
        assertNotNull(nameSemantics.getOrNull(SemanticsProperties.Error))
    }

    @Test
    fun transferSheetExposesDestinationErrorSemantics() {
        compose.setContent {
            DringgTheme {
                TransferSheet(
                    t = TransferUi(
                        call = CallId(1),
                        remoteName = "Alice",
                        destination = "bad dest",
                        error = PresentableError("Transfer failed", "Enter a valid number or SIP address."),
                        disabledReason = null,
                    ),
                    onChange = {},
                    onSubmit = {},
                    onClose = {},
                )
            }
        }
        val destSemantics = compose.onNodeWithTag("transferDestination").fetchSemanticsNode().config
        val err = destSemantics.getOrNull(SemanticsProperties.Error)
        assertNotNull(err)
        assertTrue(err!!.contains("Transfer failed"))
    }
}
