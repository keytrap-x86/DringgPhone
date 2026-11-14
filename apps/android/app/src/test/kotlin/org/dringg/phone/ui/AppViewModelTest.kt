package org.dringg.phone.ui

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.StoredTransport
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.platform.InMemorySecretStore
import org.dringg.app.core.platform.IdGenerator
import org.dringg.app.core.presentation.AccountForm
import org.dringg.app.core.presentation.AppearanceMode
import org.dringg.app.core.presentation.Dial
import org.dringg.app.core.state.EngineStatus
import org.dringg.phone.AppContainer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/** The ViewModel over the real store, intent queue and FakeEngine (JVM; the queue runs on a background thread). */
@OptIn(ExperimentalCoroutinesApi::class)
class AppViewModelTest {
    private val engine = FakeEngine()
    private val secrets = InMemorySecretStore()
    private var nextId = 0x500L
    private lateinit var container: AppContainer
    private lateinit var vm: AppViewModel

    @Before
    fun setUp() {
        Dispatchers.setMain(UnconfinedTestDispatcher())
        container = AppContainer.injected(engine, { sink -> engine.setEventSink(sink) }, secrets = secrets, ids = IdGenerator { Uuid.of(nextId++) })
        container.start()
        vm = AppViewModel(container)
        await { container.store.state.engine == EngineStatus.Running }
    }

    @After
    fun tearDown() {
        Dispatchers.resetMain()
    }

    private fun await(what: String = "condition", timeoutMs: Long = 5_000, check: () -> Boolean) {
        val end = System.currentTimeMillis() + timeoutMs
        while (!check()) {
            if (System.currentTimeMillis() > end) throw AssertionError("timed out waiting for $what")
            Thread.sleep(10)
        }
    }

    private fun addRegisteredAccount() {
        vm.startAddAccount()
        vm.formChanged(vm.formUi.value!!.form.copy(username = "1003", domain = "pbx.example", password = "pw"))
        vm.saveForm()
        await("account saved") { container.store.state.profiles.size == 1 && vm.formUi.value == null }
        engine.emit(Event.Registration(AccountId(1), RegistrationState.Registered, 200, "OK"))
    }

    @Test
    fun keypadTypingAndCallButtonReason() {
        val s0 = container.store.state
        fun reason() = Dial.callDisabledReason(
            container.store.state.engine, container.store.state.profiles.isNotEmpty(), container.store.state.dialableProfiles.isNotEmpty(),
            vm.dialUi.value.text, vm.dialUi.value.placing, container.store.state.liveCalls.size,
        )
        assertEquals("Add an account first.", reason())
        addRegisteredAccount()
        assertEquals("Enter a number or address.", reason())
        for (k in "600") vm.pressKey(k)
        assertEquals("600", vm.dialUi.value.text)
        assertNull(reason())
        vm.backspace()
        assertEquals("60", vm.dialUi.value.text)
        vm.longPressZero()
        assertEquals("60+", vm.dialUi.value.text)
        vm.dialTextChanged("(555) 123-4567")
        assertEquals("pasted numbers lose their separators", "5551234567", vm.dialUi.value.text)
        assertTrue(s0.profiles.isEmpty())
    }

    @Test
    fun callPlacesAndSwitchesToTheCallsTab() {
        addRegisteredAccount()
        for (k in "600") vm.pressKey(k)
        vm.call()
        await("call placed") { vm.tab.value == Tab.Calls }
        assertTrue("makeCall:1:600" in engine.calls())
        assertEquals("", vm.dialUi.value.text)
        assertEquals(listOf<String?>("pw"), engine.passwords())
        assertFalse("the password stays out of the state", container.store.state.toString().contains("pw\""))
        assertEquals("pw", secrets.password(container.store.state.profiles[0].id))
    }

    @Test
    fun incomingCallIsAnsweredFromTheBanner() {
        addRegisteredAccount()
        engine.emit(Event.CallStateChanged(CallId(3), AccountId(1), CallState.Incoming, CallDirection.Incoming, "\"Bob\" <sip:200@pbx>", 0, ""))
        vm.answer(CallId(3))
        await("answered") { "answer:3" in engine.calls() }
        await("calls tab") { vm.tab.value == Tab.Calls }
    }

    @Test
    fun historyCallBackUsesTheEntry() {
        addRegisteredAccount()
        engine.setHistory(listOf(org.dringg.app.core.domain.HistoryEntry(
            id = 9, direction = CallDirection.Incoming, answered = false, missed = true, srtp = false, endSipStatus = 487,
            startedAt = null, answeredAt = null, endedAt = null, durationSecs = 0.0, remoteUri = "sip:alice@pbx.example",
            remoteDisplay = "Alice", accountUuid = null, accountLabel = "1003@pbx.example", endReason = "", codec = "",
        )))
        engine.emit(Event.HistoryChanged)
        await("history loaded") { vm.historyUi.value.rows.size == 1 }
        assertEquals("Alice", vm.historyUi.value.rows[0].title)
        vm.callBack(9)
        await("called back") { "makeCall:1:sip:alice@pbx.example" in engine.calls() }
        vm.deleteHistory(9)
        await("deleted") { vm.historyUi.value.rows.isEmpty() }
    }

    @Test
    fun formValidationBlocksSaveAndTlsIsNotSelectable() {
        vm.startAddAccount()
        val f = vm.formUi.value!!.form
        assertFalse(f.canSave)
        assertEquals("Enter the user name.", f.saveBlockedReason)
        vm.formChanged(f.copy(username = "1003", domain = "pbx", transport = StoredTransport.Tls))
        // The fake engine reports TLS available; the native engine reports it unavailable with a reason.
        assertTrue(vm.formUi.value!!.form.canSave)
        val noTls = AccountForm.new(false, "this version cannot verify server certificates on Android yet.")
            .copy(username = "1003", domain = "pbx", transport = StoredTransport.Tls)
        assertFalse(noTls.canSave)
        assertTrue(noTls.saveBlockedReason!!.contains("never switched off"))
    }

    @Test
    fun appearanceIsRemembered() {
        vm.setAppearance(AppearanceMode.Dark)
        assertEquals(AppearanceMode.Dark, AppViewModel(container).appearance.value)
    }

    @Test
    fun diagnosticsReportHasNoPassword() {
        addRegisteredAccount()
        container.logs.append(org.dringg.app.core.presentation.LogSeverity.Info, "REGISTER sent", container.clock.now())
        val text = kotlinx.coroutines.runBlocking { vm.diagnosticsText() }
        assertTrue(text, text.contains("1003@pbx.example [UDP, SRTP off]: registered"))
        assertTrue(text.contains("REGISTER sent"))
        assertFalse(text.contains("pw\n") || text.contains(" pw "))
    }
}
