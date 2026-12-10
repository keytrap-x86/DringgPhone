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
import org.dringg.app.core.domain.PresenceId
import org.dringg.app.core.domain.ContactAvailability
import org.dringg.app.core.contacts.ContactDraft
import org.dringg.app.core.platform.NetworkStatus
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
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.runBlocking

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

    private fun addContact(): Uuid {
        await { vm.contacts.state.value.loaded && !vm.contacts.state.value.busy }
        vm.contacts.edit(null)
        vm.contacts.change(ContactDraft("Alice", "600"))
        vm.contacts.save()
        await { vm.contacts.state.value.total == 1 && !vm.contacts.state.value.busy }
        return vm.contacts.state.value.rows.single().id
    }

    @Test fun presenceCallbackBeforeSubscribeReturnsIsDeliveredAndNetworkLossClearsIt() {
        addRegisteredAccount()
        val id = addContact()
        engine.presenceBeforeReturn = ContactAvailability.Available
        vm.contacts.setPresenceActive(true)
        await { vm.contacts.state.value.availability[id] == ContactAvailability.Available }
        engine.presenceBeforeReturn = null
        container.store.setNetwork(NetworkStatus.Offline)
        assertTrue(vm.contacts.state.value.availability.isEmpty())
        await { "unsubscribePresence:1" in engine.calls() }
        engine.emit(Event.PresenceChanged(PresenceId(1), AccountId(1), ContactAvailability.Available, "sip:600@pbx.example", 200, ""))
        container.store.setNetwork(NetworkStatus.Online)
        await { vm.contacts.state.value.availability[id] == ContactAvailability.Unknown }
        vm.contacts.setPresenceActive(false)
        assertTrue(vm.contacts.state.value.availability.isEmpty())
        await { "unsubscribePresence:2" in engine.calls() }
    }

    @Test fun searchAndAccountChangesReconcileSubscriptionsAndIgnoreOldEvents() {
        addRegisteredAccount()
        val id = addContact()
        vm.contacts.setPresenceActive(true)
        await { vm.contacts.state.value.availability[id] == ContactAvailability.Unknown }
        engine.emit(Event.PresenceChanged(PresenceId(1), AccountId(1), ContactAvailability.Busy, "sip:600@pbx.example", 200, ""))
        await { vm.contacts.state.value.availability[id] == ContactAvailability.Busy }
        vm.contacts.search("missing")
        await { vm.contacts.state.value.rows.isEmpty() && "unsubscribePresence:1" in engine.calls() }
        assertTrue(vm.contacts.state.value.availability.isEmpty())
        vm.contacts.search("")
        await { vm.contacts.state.value.availability[id] == ContactAvailability.Unknown }
        vm.startAddAccount()
        vm.formChanged(vm.formUi.value!!.form.copy(username = "1004", domain = "pbx.example", password = "pw2"))
        vm.saveForm()
        await { container.store.state.profiles.size == 2 && vm.formUi.value == null }
        engine.emit(Event.Registration(AccountId(2), RegistrationState.Registered, 200, "OK"))
        vm.selectProfile(container.store.state.profiles.first { it.engineId == AccountId(2) }.id)
        await { "subscribePresence:2:600" in engine.calls() && "unsubscribePresence:2" in engine.calls() }
        engine.emit(Event.PresenceChanged(PresenceId(2), AccountId(1), ContactAvailability.Available, "sip:600@pbx.example", 200, ""))
        engine.emit(Event.PresenceChanged(PresenceId(3), AccountId(2), ContactAvailability.Away, "sip:600@pbx.example", 200, ""))
        await { vm.contacts.state.value.availability[id] == ContactAvailability.Away }
        vm.contacts.close()
        await { "unsubscribePresence:3" in engine.calls() }
        assertTrue(vm.contacts.state.value.availability.isEmpty())
    }

    @Test fun offlinePresenceDoesNotBlockDirectCalling() {
        addRegisteredAccount()
        val id = addContact()
        vm.contacts.setPresenceActive(true)
        await { vm.contacts.state.value.availability[id] == ContactAvailability.Unknown }
        engine.emit(Event.PresenceChanged(PresenceId(1), AccountId(1), ContactAvailability.Offline, "sip:600@pbx.example", 200, ""))
        await { vm.contacts.state.value.availability[id] == ContactAvailability.Offline }
        vm.callContact("600")
        await { !vm.contactCalling.value && "makeCall:1:600" in engine.calls() }
        assertFalse(vm.callScreenMinimized.value)
        vm.contacts.close()
    }

    @Test fun registrationAndNetworkRecoveryBurstsRetireWatchersBeforeReconciliation() {
        addRegisteredAccount()
        val id = addContact()
        vm.contacts.setPresenceActive(true)
        await { vm.contacts.state.value.availability[id] == ContactAvailability.Unknown }
        val recoveries = listOf<() -> Unit>(
            {
                engine.emit(Event.Registration(AccountId(1), RegistrationState.Failed, 503, "Unavailable"))
                engine.emit(Event.Registration(AccountId(1), RegistrationState.Registered, 200, "OK"))
            },
            {
                container.store.setNetwork(NetworkStatus.Offline)
                container.store.setNetwork(NetworkStatus.Online)
            },
            {
                vm.contacts.setPresenceActive(false)
                vm.contacts.setPresenceActive(true)
            },
        )
        recoveries.forEachIndexed { index, recover ->
            val previous = index + 1
            engine.emit(Event.PresenceChanged(PresenceId(previous), AccountId(1), ContactAvailability.Available, "sip:600@pbx.example", 200, ""))
            await { vm.contacts.state.value.availability[id] == ContactAvailability.Available }
            val entered = CountDownLatch(1)
            val release = CountDownLatch(1)
            container.queue.submit { entered.countDown(); check(release.await(5, TimeUnit.SECONDS)) }
            assertTrue(entered.await(5, TimeUnit.SECONDS))
            try {
                // Both transitions complete while reconciliation is blocked; its latest state is already recovered.
                recover()
                assertTrue(vm.contacts.state.value.availability.isEmpty())
            } finally { release.countDown() }
            await { "unsubscribePresence:$previous" in engine.calls() && vm.contacts.state.value.availability[id] == ContactAvailability.Unknown }
            engine.emit(Event.PresenceChanged(PresenceId(previous), AccountId(1), ContactAvailability.Available, "sip:600@pbx.example", 200, "delayed"))
            runBlocking { container.queue.submit { }.await() }
            assertEquals(ContactAvailability.Unknown, vm.contacts.state.value.availability[id])
        }
        vm.contacts.close()
    }

    @Test fun contactCallsDirectlyUsingSelectedAccountAndPreservesKeypadDraft() {
        addRegisteredAccount()
        vm.startAddAccount()
        vm.formChanged(vm.formUi.value!!.form.copy(username = "1004", domain = "pbx.example", password = "pw2"))
        vm.saveForm()
        await { container.store.state.profiles.size == 2 && vm.formUi.value == null }
        engine.emit(Event.Registration(AccountId(2), RegistrationState.Registered, 200, "OK"))
        vm.selectProfile(container.store.state.profiles.first { it.engineId == AccountId(2) }.id)
        vm.dialTextChanged("123")
        vm.selectTab(Tab.Contacts)
        vm.callContact("600")
        await { !vm.contactCalling.value && "makeCall:2:600" in engine.calls() }
        assertFalse(vm.callScreenMinimized.value)
        assertEquals(Tab.Contacts, vm.tab.value)
        assertEquals("123", vm.dialUi.value.text)
    }

    @Test fun contactCallWaitsForTheExistingMicrophoneGate() {
        addRegisteredAccount()
        vm.selectTab(Tab.Contacts)
        var pending: (() -> Unit)? = null
        val gate = MicrophoneGate({ false }, { pending = it })
        gate.run { vm.callContact("600") }
        assertTrue(pending != null)
        assertFalse(engine.calls().any { it.startsWith("makeCall") })
        assertEquals(Tab.Contacts, vm.tab.value)
        // Existing app policy allows the user to continue without microphone access after the prompt.
        vm.setMicrophoneGranted(false)
        pending!!.invoke()
        await { !vm.contactCalling.value && "makeCall:1:600" in engine.calls() }
        assertFalse(vm.callScreenMinimized.value)
        assertFalse(vm.microphoneGranted.value)
    }

    @Test fun contactCallCannotBypassUnavailableAccountsOrStoppedEngine() {
        vm.selectTab(Tab.Contacts)
        vm.callContact("600")
        await { !vm.contactCalling.value && vm.inlineError.value != null }
        assertEquals("Add an account first.", vm.inlineError.value!!.detail)
        assertEquals(Tab.Contacts, vm.tab.value)
        addRegisteredAccount()
        engine.emit(Event.Registration(AccountId(1), RegistrationState.Unregistered, 0, ""))
        vm.callContact("600")
        await { !vm.contactCalling.value }
        assertEquals("No account is registered.", vm.inlineError.value!!.detail)
        container.store.shutdown()
        vm.callContact("600")
        await { !vm.contactCalling.value }
        assertEquals(Tab.Contacts, vm.tab.value)
        assertFalse(engine.calls().any { it.startsWith("makeCall") })
        assertTrue(vm.inlineError.value != null)
    }

    @Test fun contactCallRespectsCallLimitAndReportsEngineFailure() {
        addRegisteredAccount()
        vm.selectTab(Tab.Contacts)
        for (id in 20..23) engine.emit(Event.CallStateChanged(CallId(id), AccountId(1), CallState.Active, CallDirection.Outgoing, "sip:$id@pbx.example", 0, ""))
        vm.callContact("600")
        await { !vm.contactCalling.value && vm.inlineError.value != null }
        assertEquals(Tab.Contacts, vm.tab.value)
        assertFalse(engine.calls().any { it.startsWith("makeCall") })
        assertTrue(vm.inlineError.value!!.detail.contains("4"))
        for (id in 20..23) engine.emit(Event.CallStateChanged(CallId(id), AccountId(1), CallState.Ended, CallDirection.Outgoing, "sip:$id@pbx.example", 0, ""))
        engine.failOp("makeCall", org.dringg.app.core.domain.EngineException.of(org.dringg.app.core.domain.ErrorKind.Sip, "dial failed"))
        vm.callContact("600")
        await { !vm.contactCalling.value }
        assertEquals(Tab.Contacts, vm.tab.value)
        assertTrue(vm.inlineError.value!!.detail.contains("dial failed"))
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
    fun callPlacesAndOpensTheCallOverlay() {
        addRegisteredAccount()
        for (k in "600") vm.pressKey(k)
        vm.call()
        await("call placed") { "makeCall:1:600" in engine.calls() && !vm.callScreenMinimized.value }
        assertEquals("", vm.dialUi.value.text)
        assertEquals(listOf<String?>("pw"), engine.passwords())
        assertFalse("the password stays out of the state", container.store.state.toString().contains("pw\""))
        assertEquals("pw", secrets.password(container.store.state.profiles[0].id))
    }

    @Test
    fun incomingCallIsAnsweredFromTheOverlay() {
        addRegisteredAccount()
        engine.emit(Event.CallStateChanged(CallId(3), AccountId(1), CallState.Incoming, CallDirection.Incoming, "\"Bob\" <sip:200@pbx>", 0, ""))
        vm.answer(CallId(3))
        await("answered") { "answer:3" in engine.calls() }
        assertFalse(vm.callScreenMinimized.value)
    }

    @Test
    fun callOverlayMinimizesRestoresAndReopensForNewCalls() {
        addRegisteredAccount()
        engine.emit(Event.CallStateChanged(CallId(10), AccountId(1), CallState.Active, CallDirection.Outgoing, "sip:600@pbx.example", 200, ""))
        await("call 10 active") { container.store.state.calls.containsKey(CallId(10)) }
        assertFalse(vm.callScreenMinimized.value)

        vm.minimizeCallScreen()
        assertTrue(vm.callScreenMinimized.value)

        vm.restoreCallScreen()
        assertFalse(vm.callScreenMinimized.value)

        assertTrue(vm.back())
        assertTrue(vm.callScreenMinimized.value)

        vm.restoreCallScreen()
        vm.selectTab(Tab.Contacts)
        vm.addCall()
        assertTrue(vm.callScreenMinimized.value)
        assertEquals(Tab.Keypad, vm.tab.value)

        engine.emit(Event.CallStateChanged(CallId(11), AccountId(1), CallState.Incoming, CallDirection.Incoming, "sip:601@pbx.example", 0, ""))
        await("overlay reopened for new incoming call") { !vm.callScreenMinimized.value }
    }

    @Test
    fun missedCallsClearOnlyWhenHistoryTabIsSelected() {
        addRegisteredAccount()
        engine.emit(Event.CallStateChanged(CallId(20), AccountId(1), CallState.Incoming, CallDirection.Incoming, "sip:200@pbx.example", 0, ""))
        engine.emit(Event.CallStateChanged(CallId(20), AccountId(1), CallState.Ended, CallDirection.Incoming, "sip:200@pbx.example", 487, ""))
        await("missed call recorded") { container.store.state.missedCalls.size == 1 }

        vm.selectTab(Tab.Contacts)
        vm.selectTab(Tab.Settings)
        vm.selectTab(Tab.Keypad)
        assertEquals(1, container.store.state.missedCalls.size)

        vm.selectTab(Tab.History)
        await("missed call cleared on History") { container.store.state.missedCalls.isEmpty() }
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

    @Test fun parkAndPickupSettingsSaveWithoutReRegisteringTheAccount() {
        addRegisteredAccount()
        val id = container.store.state.profiles.single().id
        vm.startEditAccount(id)
        vm.formChanged(vm.formUi.value!!.form.copy(parkTemplate = "8{slot}", parkSlots = "701-72"))
        assertFalse("an invalid range keeps Save disabled", vm.formUi.value!!.form.canSave)
        vm.formChanged(vm.formUi.value!!.form.copy(parkSlots = "701-720", pickupCode = "**"))
        val before = engine.calls().size
        vm.saveForm()
        await("saved") { vm.formUi.value == null }
        assertEquals("only preferences changed: no engine work", before, engine.calls().size)
        assertEquals(org.dringg.app.core.handoff.ParkSettings("8{slot}", "701-720"), container.handoff.prefs.park(id))
        assertEquals("**", container.handoff.prefs.pickupCode(id))
        vm.startEditAccount(id)
        assertEquals("the form opens with them", "8{slot}", vm.formUi.value!!.form.parkTemplate)
        vm.back()
        // No hosted link on this device: the Move control stays hidden for a call of the account.
        engine.emit(Event.CallStateChanged(CallId(10), AccountId(1), CallState.Active, CallDirection.Outgoing, "sip:600@pbx.example", 200, ""))
        await { container.store.state.calls.containsKey(CallId(10)) }
        assertFalse(vm.moveAction(CallId(10)).shown)
        // Deleting the account clears its settings.
        vm.deleteAccount(id)
        await("deleted") { container.store.state.profiles.isEmpty() }
        assertEquals("", container.handoff.prefs.pickupCode(id))
    }

    @Test fun theSheetFetchesTheDevicesAndFollowsThem() {
        addRegisteredAccount()
        val id = container.store.state.profiles.single().id
        container.handoff.prefs.setPark(id, org.dringg.app.core.handoff.ParkSettings("8{slot}", "701-720"))
        val hosted = "acc_" + "3".repeat(32)
        val a = "ins_" + "2".repeat(32)
        val b = "ins_" + "4".repeat(32)
        fun peer(i: String, online: Boolean) = org.dringg.app.core.handoff.HandoffPeer(org.dringg.app.core.handoff.HandoffDevice(i, i.takeLast(4), "mobile"), online)
        val peersRef = java.util.concurrent.atomic.AtomicReference(listOf(peer(a, true), peer(b, true)))
        val fetches = java.util.concurrent.atomic.AtomicInteger()
        val supported = java.util.concurrent.atomic.AtomicBoolean(true)
        container.handoff.gateway = object : org.dringg.app.core.handoff.HandoffGateway {
            override fun offer(offer: org.dringg.app.core.handoff.HandoffOffer, started: () -> Unit, done: (org.dringg.app.core.handoff.HandoffReply) -> Unit) = Unit
            override fun act(action: org.dringg.app.core.handoff.HandoffAction, handoffId: String, done: (org.dringg.app.core.handoff.HandoffReply) -> Unit) = Unit
            override fun list(done: (List<org.dringg.app.core.handoff.HandoffRecord>?) -> Unit) = done(null)
            override fun peers(accountId: String, done: (List<org.dringg.app.core.handoff.HandoffPeer>?) -> Unit) { fetches.incrementAndGet(); done(peersRef.get()) }
            override fun view() = org.dringg.app.core.handoff.HandoffGatewayView(true, "ins_" + "1".repeat(32), mapOf(id to hosted), supported.get())
        }
        engine.emit(Event.CallStateChanged(CallId(10), AccountId(1), CallState.Active, CallDirection.Outgoing, "sip:600@pbx.example", 200, ""))
        await { container.store.state.calls[CallId(10)]?.state == CallState.Active }
        // The control does not depend on the devices: enabled before any fetch, and nothing is fetched for it.
        assertTrue(vm.moveAction(CallId(10), vm.handoffInputs.value).let { it.shown && !it.disabled })
        assertEquals(0, fetches.get())
        vm.openMove(CallId(10))
        await("the sheet fetched the devices") { vm.moveUi.value?.loading == false }
        assertTrue(fetches.get() >= 1)
        assertEquals("two online: nothing preselected", emptySet<String>(), vm.moveUi.value!!.selected)
        vm.toggleMoveTarget(b)
        assertEquals(setOf(b), vm.moveUi.value!!.selected)
        // b goes offline (the sheet's next fetch): its row is disabled and it is deselected.
        peersRef.set(listOf(peer(a, true), peer(b, false)))
        container.handoff.fetchPeers(CallId(10))
        await("sheet follows") { vm.moveUi.value!!.choices.first { it.id == b }.online.not() }
        assertEquals(emptySet<String>(), vm.moveUi.value!!.selected)
        assertTrue("Ring needs a device again", vm.moveUi.value!!.disabledReason != null)
        // Nobody online: the sheet says so; the control itself stays enabled.
        peersRef.set(listOf(peer(a, false), peer(b, false)))
        container.handoff.fetchPeers(CallId(10))
        await { vm.moveUi.value!!.choices.none { it.online } }
        assertEquals(org.dringg.app.core.presentation.HandoffPresentation.refusalText(org.dringg.app.core.handoff.HandoffRefusal.NoDevice), vm.moveUi.value!!.disabledReason)
        assertFalse(vm.moveAction(CallId(10), vm.handoffInputs.value).disabled)
        // a comes online: selectable again
        peersRef.set(listOf(peer(a, true), peer(b, false)))
        container.handoff.fetchPeers(CallId(10))
        await { vm.moveUi.value!!.choices.any { it.online } }
        vm.toggleMoveTarget(a)
        assertNull(vm.moveUi.value!!.disabledReason)
        vm.closeMove()
        // A gateway without handoff support hides the control (no spinner).
        supported.set(false)
        container.handoff.refreshInputs()
        assertFalse(vm.moveAction(CallId(10), vm.handoffInputs.value).shown)
    }

    @Test fun savingLocalAccountOnApi37RequestsPermissionWithoutBlockingSaveAndRetriesOnGrant() {
        val classifier = org.dringg.phone.platform.LocalNetworkClassifier(
            dnsLookup = { host ->
                when (host) {
                    "sip.example.com" -> listOf(java.net.InetAddress.getByAddress(byteArrayOf(93, 184.toByte(), 216.toByte(), 34)))
                    else -> emptyList()
                }
            },
        )
        val api37Vm = AppViewModel(container, sdkInt = 37, localNetworkClassifier = classifier)
        api37Vm.setLocalNetworkGranted(granted = false, canRequest = true)

        // Saving a public SIP account must never trigger the local-network prompt.
        api37Vm.startAddAccount()
        api37Vm.formChanged(api37Vm.formUi.value!!.form.copy(username = "pub", domain = "sip.example.com", password = "pw"))
        api37Vm.saveForm()
        await("public account saved") { container.store.state.profiles.size == 1 && api37Vm.formUi.value == null }
        assertFalse(api37Vm.localNetworkPromptRequested.value)
        assertTrue(api37Vm.localNetworkBlockedAccounts.value.isEmpty())

        // Saving an enabled local account saves immediately AND requests the rationale dialog.
        api37Vm.startAddAccount()
        api37Vm.formChanged(api37Vm.formUi.value!!.form.copy(username = "1042", domain = "192.168.1.10", password = "pw"))
        api37Vm.saveForm()
        await("local account saved and prompt requested") {
            container.store.state.profiles.size == 2 && api37Vm.formUi.value == null && api37Vm.localNetworkPromptRequested.value
        }
        val localProfile = container.store.state.profiles.first { it.settings.domain == "192.168.1.10" }
        val publicProfile = container.store.state.profiles.first { it.settings.domain == "sip.example.com" }
        assertTrue(localProfile.id in api37Vm.localNetworkBlockedAccounts.value)
        assertFalse(publicProfile.id in api37Vm.localNetworkBlockedAccounts.value)
        api37Vm.consumeLocalNetworkPromptRequest()
        assertFalse(api37Vm.localNetworkPromptRequested.value)

        // Both fail: local account gets LocalNetworkDenied, public account keeps no-answer notice.
        engine.emit(Event.Registration(publicProfile.engineId!!, RegistrationState.Failed, 408, "no answer from the server (nothing received over IPv4)"))
        engine.emit(Event.Registration(localProfile.engineId!!, RegistrationState.Failed, 0, "Operation not permitted"))
        await("failures reflected") {
            container.store.state.registrationOf(localProfile)?.registration == RegistrationState.Failed &&
                container.store.state.registrationOf(publicProfile)?.registration == RegistrationState.Failed
        }
        val statuses = org.dringg.app.core.presentation.AppStatus.accountStatuses(
            container.store.state,
            api37Vm.localNetworkBlockedAccounts.value,
            api37Vm.canRequestLocalNetwork.value,
        )
        assertEquals(
            org.dringg.app.core.presentation.NoticeKind.LocalNetworkDenied,
            statuses.first { it.profile == localProfile.id }.notice!!.kind,
        )
        assertEquals(
            listOf(org.dringg.app.core.presentation.NoticeAction.AllowLocalNetwork),
            statuses.first { it.profile == localProfile.id }.notice!!.actions,
        )
        assertEquals(
            org.dringg.app.core.presentation.NoticeKind.WillRetry,
            statuses.first { it.profile == publicProfile.id }.notice!!.kind,
        )

        // Granting permission (false -> true) retries only the failed enabled local account.
        val callsBeforeGrant = engine.calls().size
        api37Vm.setLocalNetworkGranted(granted = true, canRequest = true)
        await("local account retried") {
            "setRegistered:${localProfile.engineId!!.raw}:true" in engine.calls().drop(callsBeforeGrant)
        }
        assertFalse(
            "setRegistered:${publicProfile.engineId!!.raw}:true" in engine.calls().drop(callsBeforeGrant),
        )
        assertTrue(api37Vm.localNetworkBlockedAccounts.value.isEmpty())
    }

    @Test fun resumePromptsOncePerSessionForFailedLocalAccountAndApi36NeverPrompts() {
        val api37Vm = AppViewModel(container, sdkInt = 37)
        api37Vm.setLocalNetworkGranted(granted = false, canRequest = true)

        api37Vm.startAddAccount()
        api37Vm.formChanged(api37Vm.formUi.value!!.form.copy(username = "1001", domain = "10.0.2.2", password = "pw", enabled = false))
        api37Vm.saveForm()
        await("disabled local account saved") { container.store.state.profiles.size == 1 && api37Vm.formUi.value == null }
        assertFalse("Disabled local account does not prompt on save", api37Vm.localNetworkPromptRequested.value)

        // Enabling the local account triggers the prompt.
        val id = container.store.state.profiles.single().id
        api37Vm.setAccountEnabled(id, true)
        await("prompt requested on enable") { api37Vm.localNetworkPromptRequested.value }
        api37Vm.consumeLocalNetworkPromptRequest()

        // Mark failed and simulate foreground resume -> prompts once per session.
        val eid = container.store.state.profiles.single().engineId!!
        engine.emit(Event.Registration(eid, RegistrationState.Failed, 0, "Operation not permitted"))
        await { container.store.state.registrationOf(container.store.state.profiles.single())?.registration == RegistrationState.Failed }
        api37Vm.onForeground()
        assertTrue(api37Vm.localNetworkPromptRequested.value)
        api37Vm.consumeLocalNetworkPromptRequest()
        api37Vm.onForeground()
        assertFalse("Resume must prompt at most once per session", api37Vm.localNetworkPromptRequested.value)

        // On API 36 and below, permission stays granted and never prompts or blocks.
        val api36Vm = AppViewModel(container, sdkInt = 36)
        api36Vm.setLocalNetworkGranted(granted = false, canRequest = true)
        assertTrue(api36Vm.localNetworkGranted.value)
        assertTrue(api36Vm.localNetworkBlockedAccounts.value.isEmpty())
        api36Vm.onForeground()
        assertFalse(api36Vm.localNetworkPromptRequested.value)
    }

    @Test fun prefillSwitchesToKeypadSetsDialTextAndNeverAutoDials() {
        addRegisteredAccount()
        vm.selectTab(Tab.Settings)
        val beforeCalls = engine.calls().count { it.startsWith("makeCall:") }

        vm.prefill("+33123456789")

        assertEquals(Tab.Keypad, vm.tab.value)
        assertEquals("+33123456789", vm.dialUi.value.text)
        assertEquals(org.dringg.app.core.intents.PadMode.Dial, vm.dialUi.value.padMode)
        assertEquals(beforeCalls, engine.calls().count { it.startsWith("makeCall:") })
    }

    @Test fun transferSheetSupportsContactsModeSwitchAndSupervisedCompletion() {
        addRegisteredAccount()
        await { vm.contacts.state.value.loaded && !vm.contacts.state.value.busy }
        vm.contacts.edit(null)
        vm.contacts.change(ContactDraft("Bob Martin", "602", notes = "Mobile"))
        vm.contacts.save()
        await { vm.contacts.state.value.total == 1 && !vm.contacts.state.value.busy }
        vm.contacts.edit(null)
        vm.contacts.change(ContactDraft("Bob Martin", "604", notes = "Desk"))
        vm.contacts.save()
        await { vm.contacts.state.value.total == 2 && !vm.contacts.state.value.busy }

        engine.emit(Event.CallStateChanged(CallId(20), AccountId(1), CallState.Active, CallDirection.Incoming, "sip:caller@pbx.example", 200, ""))
        await { container.store.state.calls[CallId(20)]?.state == CallState.Active }

        vm.openTransfer(CallId(20))
        val opened = vm.transferUi.value!!
        assertTrue(opened.hasContacts)
        assertEquals(1, opened.contactChoices.size)
        val bob = opened.contactChoices.single()
        assertTrue(bob.needsNumberChoice)

        vm.selectTransferContact(bob.id)
        assertEquals("", vm.transferUi.value!!.destination)
        assertTrue(vm.transferUi.value!!.disabledReason != null)

        val deskEntry = bob.numbers.first { it.address == "604" }
        vm.selectTransferNumber(deskEntry.id)
        assertEquals("604", vm.transferUi.value!!.destination)
        assertNull(vm.transferUi.value!!.disabledReason)

        vm.setTransferMode(org.dringg.app.core.state.TransferMode.Supervised)
        assertEquals(org.dringg.app.core.state.TransferMode.Supervised, vm.transferUi.value!!.mode)
        vm.submitTransfer()
        await("supervised transfer started") { container.store.state.supervisedTransfer != null && vm.transferUi.value == null }

        val consultId = container.store.state.supervisedTransfer!!.consultationId!!
        engine.emit(Event.CallStateChanged(consultId, AccountId(1), CallState.Active, CallDirection.Outgoing, "sip:604@pbx.example", 200, ""))
        await("consultation ready") { container.store.state.supervisedTransfer?.canComplete == true }

        vm.completeSupervisedTransfer(CallId(20))
        await("attended transfer sent") { "transferAttended:20:${consultId.raw}" in engine.calls() }
        engine.emit(Event.CallTransfer(AccountId(1), CallId(20), org.dringg.app.core.domain.TransferState.Succeeded, 200, "OK"))
        await("consultation hung up after success") { "hangUp:${consultId.raw}" in engine.calls() && container.store.state.supervisedTransfer == null }
    }
}
