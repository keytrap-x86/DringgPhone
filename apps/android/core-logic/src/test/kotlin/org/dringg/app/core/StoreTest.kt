package org.dringg.app.core

import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.ErrorKind
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.HistoryEntry
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.domain.PersistenceStatus
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.SavedAccount
import org.dringg.app.core.domain.SrtpMode
import org.dringg.app.core.domain.StoredSrtp
import org.dringg.app.core.domain.TlsStatus
import org.dringg.app.core.domain.TransferState
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.intents.DialPadModel
import org.dringg.app.core.intents.HistoryModel
import org.dringg.app.core.intents.NotificationAction
import org.dringg.app.core.intents.NotificationRoute
import org.dringg.app.core.intents.PadMode
import org.dringg.app.core.intents.Subscriber
import org.dringg.app.core.intents.TransferSheetModel
import org.dringg.app.core.intents.handleNotificationAction
import org.dringg.app.core.platform.AppIdentity
import org.dringg.app.core.platform.InMemoryPreferences
import org.dringg.app.core.platform.InMemorySecretStore
import org.dringg.app.core.platform.NetworkStatus
import org.dringg.app.core.presentation.AccountForm
import org.dringg.app.core.presentation.CallCardPresentation
import org.dringg.app.core.state.AccountProfile
import org.dringg.app.core.state.EngineStatus
import org.dringg.app.core.storage.AccountStorageIssueKind
import org.dringg.app.core.storage.AccountStorageMode
import org.dringg.app.core.storage.PasswordHints
import org.dringg.app.core.storage.loadAccounts
import org.dringg.app.core.storage.LoadedAccount
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Port of intents/tests.rs and storage/mod.rs tests (store and intent models against the fake engine). */
class StoreTest {
    @Test fun idleOnlyRefreshPreservesAccountWhenNativeCallArrivesBeforeUiEvent() {
        val r = Rig.started()
        val settings = stored(1, "alice")
        assertNull(r.store.saveAccount(settings, "fixture-password"))
        val original = r.store.state.profiles.single()
        val added = r.engine.addedConfigs().size
        r.engine.failNext("removeAccountIfIdle", EngineException.fromStatus(2, "Native account has a live call"), 1)
        assertNotNull(r.store.saveAccount(original.settings, null, onlyIfIdle = true))
        assertEquals(original, r.store.state.profiles.single())
        assertEquals(added, r.engine.addedConfigs().size)
        assertFalse(r.engine.calls().any { it.startsWith("removeAccount:") || it.startsWith("hangUp:") })
        assertEquals("fixture-password", r.secrets.password(settings.id))
        assertNull(r.store.saveAccount(original.settings, null, onlyIfIdle = true))
        assertTrue(r.engine.calls().contains("removeAccountIfIdle:${original.engineId!!.raw}"))
        assertTrue(r.store.state.profiles.single().engineId != original.engineId)
    }
    private fun hintKey(r: Rig, id: Uuid) = r.store.identity.prefKey("hasPassword.$id")

    // ---- From StoreTests ----

    @Test
    fun engineCreationFailureIsVisibleStateAndIntentsDegrade() {
        val r = Rig.unstarted()
        assertEquals(EngineStatus.Starting, r.store.state.engine)
        r.store.failStart(PresentableError.fromEngine(EngineException.fromStatus(4, "engine already exists"), "Start phone engine"))
        val e = (r.store.state.engine as EngineStatus.Failed).error
        assertEquals(ErrorKind.AlreadyExists, e.code)
        assertTrue(e.detail.contains("engine already exists"))
        assertTrue(r.store.placeCallOn(ACC, "600").isErr)
        assertTrue("the engine is not touched", r.engine.calls().isEmpty())
        assertTrue(r.store.answer(CallId(1)).isErr)
        assertNotNull(r.store.state.lastError)
    }

    @Test
    fun intentsMapToEngineCalls() {
        val r = Rig.started()
        assertEquals(EngineStatus.Running, r.store.state.engine)
        val acc = r.store.addAccount(AccountConfiguration("1003", "127.0.0.1", srtp = SrtpMode.Mandatory), "pw").unwrap()
        assertEquals(AccountId(1), acc)
        assertEquals("the password reaches the engine", listOf<String?>("pw"), r.engine.passwords())
        assertEquals(SrtpMode.Mandatory, r.store.state.accounts[acc]!!.config!!.srtp)
        r.store.setRegistered(false, acc).unwrap()
        val call = r.store.placeCallOn(acc, "600").unwrap()
        assertEquals(CallId(10), call)
        r.send(callEv(10, CallState.Incoming, CallDirection.Incoming, "sip:x@y", 0))
        r.store.answer(call).unwrap()
        active(r, 10)
        r.store.sendDtmf("12#").unwrap()
        r.store.hangUp(call).unwrap()
        r.store.removeAccount(acc).unwrap()
        assertEquals(
            listOf("addAccount:1003@127.0.0.1", "setRegistered:1:false", "makeCall:1:600", "answer:10", "dtmf:10:12#", "hangUp:10", "removeAccount:1"),
            r.engine.calls(),
        )
        assertFalse(acc in r.store.state.accounts)
        assertNull(r.store.state.lastError)
    }

    @Test
    fun passwordNotRetainedInState() {
        val r = Rig.started()
        r.store.addAccount(AccountConfiguration("u", "d"), "hunter2-secret").unwrap()
        assertFalse(r.store.state.toString().contains("hunter2-secret"))
        assertFalse(r.store.meta.toString().contains("hunter2-secret"))
    }

    @Test
    fun holdAndMuteToggleTrackRequestedFlags() {
        val r = Rig.started()
        val call = CallId(10)
        r.send(callEv(10, CallState.Active, CallDirection.Outgoing, "sip:600@x", 200))
        r.store.toggleHold(call).unwrap()
        r.store.toggleMute(call).unwrap()
        var c = r.store.state.calls[call]!!
        assertTrue(c.holdRequested && c.muteRequested)
        r.store.toggleHold(call).unwrap()
        r.store.toggleMute(call).unwrap()
        c = r.store.state.calls[call]!!
        assertTrue(!c.holdRequested && !c.muteRequested)
        assertEquals(listOf("hold:10:true", "mute:10:true", "hold:10:false", "mute:10:false"), r.engine.calls())
        r.store.toggleHold(CallId(999)).unwrap() // unknown call: no engine call
        assertEquals(4, r.engine.calls().size)
    }

    @Test
    fun engineErrorsSurfaceAndFlagsStayUnchanged() {
        val r = Rig.started()
        val call = CallId(10)
        r.send(callEv(10, CallState.Active, CallDirection.Outgoing, "sip:x", 0))
        r.engine.failWith(EngineException.fromStatus(3, "no such call"))
        assertTrue(r.store.toggleMute(call).isErr)
        assertFalse(r.store.state.calls[call]!!.muteRequested)
        val e = r.store.state.lastError!!
        assertEquals("Mute failed", e.title)
        assertEquals(ErrorKind.NotFound, e.code)
        assertTrue(e.detail.contains("no such call"))
        r.store.dismissError()
        assertNull(r.store.state.lastError)
        assertTrue(r.store.addAccount(AccountConfiguration("", ""), null).isErr)
        assertTrue(r.store.state.accounts.isEmpty())
        r.engine.failWith(null)
    }

    @Test
    fun eventsBeforeCallReturnsCreateEntryOnce() {
        val r = Rig.started()
        r.engine.setEventsBeforeMakeCallReturns(listOf(callEv(10, CallState.Dialing, CallDirection.Outgoing, "sip:600@x", 0)))
        val id = r.store.placeCallOn(ACC, "600").unwrap()
        val s = r.store.state
        assertEquals(CallState.Dialing, s.calls[id]!!.state)
        assertEquals(1, s.calls.size)
        assertEquals(id, s.focusedCall?.id)
    }

    @Test
    fun shutdownStopsEngineOnceAndStartDoesNotRestart() {
        val r = Rig.started()
        r.store.shutdown()
        assertEquals(EngineStatus.Stopped, r.store.state.engine)
        assertEquals(1, r.engine.shutdownCount)
        r.store.shutdown()
        assertEquals("idempotent", 1, r.engine.shutdownCount)
        r.store.start()
        assertEquals("no restart after shutdown", EngineStatus.Stopped, r.store.state.engine)
    }

    @Test
    fun dismissEndedCall() {
        val r = Rig.started()
        r.send(callEv(10, CallState.Active, CallDirection.Outgoing, "sip:x", 0))
        r.store.dismissCall(CallId(10))
        assertEquals("a live call is never dismissed", 1, r.store.state.calls.size)
        r.send(callEv(10, CallState.Ended, CallDirection.Outgoing, "sip:x", 200))
        r.store.dismissCall(CallId(10))
        assertTrue(r.store.state.calls.isEmpty())
    }

    @Test
    fun tlsStatusComesFromTheEngineAndTheFormFollows() {
        val r = Rig.unstarted()
        r.engine.setTls(TlsStatus.Unavailable("no system anchors could be loaded"))
        r.store.start()
        val m = r.store.meta
        assertEquals("no system anchors could be loaded", m.tlsUnavailableReason)
        val form = AccountForm.new(m.tls.isAvailable, m.tlsUnavailableReason)
        assertFalse(form.isTransportSelectable(org.dringg.app.core.domain.StoredTransport.Tls))
        assertNull(Rig.started().store.meta.tlsUnavailableReason)
    }

    // ---- store plumbing ----

    @Test
    fun subscribersSeeOrderedChangesAndNotNoOps() {
        val r = Rig.started()
        val seen = mutableListOf<Pair<Long, Long>>()
        r.store.subscribe(Subscriber { old, new -> seen += old.historyRevision to new.historyRevision })
        r.send(Event.HistoryChanged)
        r.send(Event.Unknown(1)) // changes nothing
        r.send(Event.HistoryChanged)
        r.store.setNetwork(NetworkStatus.Online) // already online
        assertEquals(listOf(0L to 1L, 1L to 2L), seen)
        r.store.setNetwork(NetworkStatus.Offline)
        assertEquals(3, seen.size)
    }

    @Test
    fun missedCallsAreClearedOnceWithOneNotification() {
        val r = Rig.started()
        var n = 0
        r.send(callEv(1, CallState.Incoming, CallDirection.Incoming, "sip:a@b", 0))
        r.send(callEv(2, CallState.Incoming, CallDirection.Incoming, "sip:c@d", 0))
        r.store.hangUp(CallId(1)).unwrap()
        r.send(callEv(1, CallState.Ended, CallDirection.Incoming, "sip:a@b", 0))
        r.send(callEv(2, CallState.Ended, CallDirection.Incoming, "sip:c@d", 0))
        assertEquals("declining is not missed", listOf(CallId(2)), r.store.state.missedCalls.map { it.id })
        r.store.subscribe(Subscriber { _, _ -> n++ })
        r.store.clearMissedCalls()
        assertTrue(r.store.state.missedCalls.isEmpty())
        r.store.clearMissedCalls()
        assertEquals("no change, no callback", 1, n)
    }

    @Test
    fun answerMarksHandledSkipsCallsThatStoppedRingingAndIsNotReentrant() {
        val r = Rig.started()
        r.send(callEv(1, CallState.Incoming, CallDirection.Incoming, "sip:a@b", 0))
        r.store.answer(CallId(1)).unwrap()
        assertEquals(listOf("answer:1"), r.engine.calls())
        assertTrue(r.store.state.calls[CallId(1)]!!.userHandled)
        // The caller hung up meanwhile: no answer is sent.
        r.send(callEv(2, CallState.Incoming, CallDirection.Incoming, "sip:a@b", 0))
        r.send(callEv(2, CallState.Connecting, CallDirection.Incoming, "sip:a@b", 0))
        r.store.answer(CallId(2)).unwrap()
        assertEquals(listOf("answer:1"), r.engine.calls())
        // A second concurrent answer for the same call is ignored.
        r.store.answering.add(CallId(1))
        r.store.answer(CallId(1)).unwrap()
        assertEquals(listOf("answer:1"), r.engine.calls())
    }

    @Test
    fun failedAnswerLeavesCurrentIncomingCallRingingAndDeclinable() {
        val r = Rig.started()
        r.send(callEv(1, CallState.Incoming, CallDirection.Incoming, "sip:a@b", 0))
        r.engine.failOp("answer", EngineException(ErrorKind.InvalidState, 0, "unavailable"))
        assertTrue(r.store.answer(CallId(1)).isErr)
        assertFalse(r.store.state.calls[CallId(1)]!!.userHandled)
        r.engine.failOp("answer", null)
        r.store.answer(CallId(1)).unwrap()
        assertTrue(r.store.state.calls[CallId(1)]!!.userHandled)
        assertEquals(listOf("answer:1"), r.engine.calls())
    }

    @Test
    fun notificationActionsAreRouted() {
        val r = Rig.started()
        r.send(callEv(1, CallState.Incoming, CallDirection.Incoming, "sip:a@b", 0))
        r.send(callEv(2, CallState.Incoming, CallDirection.Incoming, "sip:a@b", 0))
        assertEquals(NotificationRoute.Done, r.store.handleNotificationAction(NotificationAction.Answer(CallId(1))))
        assertEquals(NotificationRoute.Done, r.store.handleNotificationAction(NotificationAction.Decline(CallId(2))))
        assertEquals(NotificationRoute.ShowCalls, r.store.handleNotificationAction(NotificationAction.Open))
        assertEquals(listOf("answer:1", "hangUp:2"), r.engine.calls())
    }

    // ---- From MultiCallTests.MultiCallStoreTests ----

    @Test
    fun switchSendsResumeAndMovesFocusAnswerDoesNotHoldFirst() {
        val r = Rig.started()
        val a = CallId(1)
        val b = CallId(2)
        r.send(callEv(1, CallState.Active, CallDirection.Outgoing, "sip:x", 0))
        r.send(callEv(2, CallState.Incoming, CallDirection.Incoming, "sip:x", 0))
        r.send(Event.CallMedia(a, MediaState.Active, true, "opus"))
        assertEquals(a, r.store.state.audioFocus)
        r.store.answer(b).unwrap()
        assertEquals("no app-side hold before answering: the core holds the other call", listOf("answer:2"), r.engine.calls())
        r.send(callEv(2, CallState.Active, CallDirection.Incoming, "sip:x", 200))
        r.send(Event.CallMedia(b, MediaState.Active, true, "opus"))
        r.send(Event.CallMedia(a, MediaState.LocalHold, true, "opus"))
        assertEquals(b, r.store.state.audioFocus)
        r.store.switchTo(a).unwrap()
        assertEquals("Switch = setHold(false)", "hold:1:false", r.engine.calls().last())
        assertEquals(a, r.store.state.audioFocus)
        r.store.hold(a).unwrap()
        assertEquals("hold:1:true", r.engine.calls().last())
        assertTrue(r.store.state.calls[a]!!.holdRequested)
    }

    @Test
    fun switchOnUnfocusedActiveCallMovesFocusWithoutEvent() {
        val r = Rig.started()
        active(r, 1)
        active(r, 2)
        assertEquals(CallId(2), r.store.state.audioFocus)
        r.store.switchTo(CallId(1)).unwrap()
        assertEquals(CallId(1), r.store.state.audioFocus)
    }

    @Test
    fun failedSwitchChangesNothing() {
        val r = Rig.started()
        active(r, 1)
        active(r, 2)
        r.engine.failOp("setHold", EngineException.fromStatus(2, "invalid state"))
        assertTrue(r.store.switchTo(CallId(1)).isErr)
        assertEquals(CallId(2), r.store.state.audioFocus)
    }

    // ---- DTMF routing and placeCall rules ----

    @Test
    fun dtmfGoesToTheFocusedConnectedCallOnly() {
        val r = Rig.started()
        active(r, 1)
        active(r, 2) // 2 takes the focus; 1 stays ACTIVE (automatic hold refused)
        r.store.sendDtmf("7").unwrap()
        assertEquals(listOf("dtmf:2:7"), r.engine.calls())
        r.send(Event.CallMedia(CallId(2), MediaState.LocalHold, true, ""))
        assertTrue("focused but held: no tones, and never to another call", r.store.sendDtmf("8").isErr)
        assertEquals(1, r.engine.calls().size)
        assertNull(r.store.dtmfTarget)
        assertTrue(r.store.sendDtmf("").isErr)
        assertTrue("'+' is not a DTMF character", r.store.sendDtmf("+").isErr)
        assertTrue(r.store.sendDtmf("1a").isErr)
    }

    @Test
    fun placeCallAppliesTheDialRules() {
        val r = Rig.started()
        assertEquals("Add an account first.", r.store.placeCall("600", null).unwrapErr().detail)
        r.store.saveAccount(stored(1, "1003"), null)
        assertEquals("No account is registered.", r.store.placeCall("600", null).unwrapErr().detail)
        registered(r, 1)
        assertEquals("Enter a number or address.", r.store.placeCall("  ", null).unwrapErr().detail)
        assertTrue(r.engine.calls().none { it.startsWith("makeCall") })
        assertEquals(CallId(10), r.store.placeCall("  600 ", null).unwrap())
        assertEquals("trimmed, nothing else changed", "makeCall:1:600", r.engine.calls().last())
        for (i in 0 until 3) r.send(callEv(20 + i, CallState.Ringing, CallDirection.Outgoing, "sip:x", 0))
        r.send(callEv(10, CallState.Ringing, CallDirection.Outgoing, "sip:x", 0))
        assertEquals("Maximum of 4 calls reached. End a call first.", r.store.placeCall("600", null).unwrapErr().detail)
        assertNull("inline, not the global banner", r.store.state.lastError)
    }

    @Test
    fun placeCallUsesTheSelectedAccountWhenDialableElseTheFirstRegistered() {
        val r = Rig.started()
        r.store.saveAccount(stored(1, "1003"), null)
        r.store.saveAccount(stored(2, "1004"), null)
        registered(r, 1)
        registered(r, 2)
        r.store.placeCall("600", Uuid.of(2)).unwrap()
        assertEquals("makeCall:2:600", r.engine.calls().last())
        r.store.placeCall("600", Uuid.of(99)).unwrap()
        assertEquals("makeCall:1:600", r.engine.calls().last())
        r.send(Event.Registration(AccountId(2), RegistrationState.Failed, 403, ""))
        r.store.placeCall("600", Uuid.of(2)).unwrap()
        assertEquals("an unregistered selection is not used: the first registered is", "makeCall:1:600", r.engine.calls().last())
    }

    // ---- From AccountTests (store level) ----

    @Test
    fun restoreOnLaunchReadsCoreHandsPasswordToEngineAndUsesSecretStoreAsTruth() {
        val r = Rig.unstarted()
        val ok = stored(1, "1001").copy(domain = "d1")
        val open = stored(2, "1003").copy(domain = "d3", enabled = false)
        r.engine.seedSaved(listOf(ok.saved(), open.saved()))
        r.secrets.setPassword("pw-ok", ok.id)
        r.store.start()
        assertEquals(AccountStorageMode.Core, r.store.meta.accountStorageMode)
        assertEquals(listOf("addAccount:1001@d1", "addAccount:1003@d3"), r.engine.calls())
        val cfgs = r.engine.addedConfigs()
        assertEquals(listOf("pw-ok", null), r.engine.passwords())
        assertEquals("history rows link to the saved account", ok.id, cfgs[0].uuid)
        assertFalse("disabled account is added unregistered", cfgs[1].registerOnAdd)
        val s = r.store.state
        assertEquals(listOf("1001", "1003"), s.profiles.map { it.settings.username })
        assertTrue("derived from the secret store", s.profiles[0].settings.hasPassword)
        assertFalse(s.profiles[1].settings.hasPassword)
        assertNull(s.lastError)
        assertFalse(s.toString().contains("pw-ok"))
    }

    @Test
    fun restorePasswordRequiredWhenHintSaysSoAndUnreadableStoreSurfacesError() {
        val r = Rig.unstarted()
        r.engine.seedSaved(listOf(stored(1, "a").saved()))
        r.prefs.setBool(hintKey(r, Uuid.of(1)), true)
        r.store.start()
        assertTrue(r.store.state.profiles[0].passwordRequired)
        assertTrue("not handed to the engine without its password", r.engine.calls().isEmpty())
        val r2 = Rig.unstarted()
        r2.engine.seedSaved(listOf(stored(1, "a").saved()))
        r2.secrets.setFailingOp("read", "authorization failed")
        r2.store.start()
        assertTrue(r2.store.state.profiles[0].passwordRequired)
        assertTrue(r2.store.state.lastError!!.detail.contains("authorization failed"))
    }

    @Test
    fun restoreEngineRejectionKeepsAccountVisibleWithReason() {
        val r = Rig.unstarted()
        r.engine.seedSaved(listOf(stored(1, "1001").saved()))
        r.engine.failOp("addAccount", EngineException.fromStatus(1, "bad domain"))
        r.store.start()
        val p = r.store.state.profiles[0]
        assertNull(p.engineId)
        assertTrue(p.engineError!!.contains("bad domain"))
    }

    @Test
    fun unreadableDatabaseListIsReportedNotSilentStore() {
        val r = Rig.unstarted()
        r.engine.failOp("savedAccounts", EngineException.fromStatus(8, "disk I/O error"))
        r.store.start()
        assertTrue(r.store.state.profiles.isEmpty())
        assertTrue(r.store.meta.storageIssues[0].detail.contains("disk I/O error"))
    }

    @Test
    fun saveNewAccountStoresPasswordInSecretStoreOnlyAndSettingsInCore() {
        val r = Rig.started()
        val s = stored(1, "1003").copy(hasPassword = true)
        assertNull(r.store.saveAccount(s, "hunter2"))
        assertEquals("hunter2", r.secrets.password(s.id))
        assertEquals("hunter2", r.engine.passwords().last())
        assertEquals(s.id, r.engine.addedConfigs().last().uuid)
        assertTrue(r.store.state.profiles[0].settings.hasPassword)
        assertFalse(r.store.state.toString().contains("hunter2"))
        val rows = r.engine.saved()
        assertEquals("settings are in the core database with the same uuid", listOf(s.id), rows.map { it.uuid })
        assertFalse("no password anywhere in what the database holds", rows.toString().contains("hunter2"))
        assertEquals("the has-password hint is remembered", true, r.prefs.getBool(hintKey(r, s.id)))
    }

    @Test
    fun coreValidationErrorIsReturnedInlineAndNothingPersisted() {
        val r = Rig.started()
        r.engine.failOp("addAccount", EngineException.fromStatus(1, "SDES keys over non-TLS signalling refused"))
        val e = r.store.saveAccount(stored(1, "u").copy(srtp = StoredSrtp.Mandatory), "pw")!!
        assertTrue(e.detail.contains("SDES keys"))
        assertNull("inline, not the global banner", r.store.state.lastError)
        assertTrue(r.store.state.profiles.isEmpty())
        assertEquals("no password stored for a rejected account", 0, r.secrets.count)
        assertTrue(r.engine.saved().isEmpty())
    }

    @Test
    fun databaseWriteFailureIsReported() {
        val r = Rig.started()
        r.engine.failOp("saveAccount", EngineException.fromStatus(8, "disk I/O error"))
        val e = r.store.saveAccount(stored(1, "u"), null)!!
        assertEquals("Save account failed", e.title)
        assertTrue(e.detail.contains("disk I/O error"))
    }

    @Test
    fun secretStoreWriteFailureRollsBackEngineAccount() {
        val r = Rig.started()
        r.secrets.setFailingOp("write", "interaction not allowed")
        val e = r.store.saveAccount(stored(1, "u"), "pw")!!
        assertTrue(e.detail.contains("interaction not allowed"))
        assertTrue(r.store.state.profiles.isEmpty())
        assertTrue("removeAccount:1" in r.engine.calls())
        assertTrue(r.engine.saved().isEmpty())
    }

    @Test
    fun editKeepsSavedPasswordWhenBlankReplacesEngineAccountAndKeepsOrder() {
        val r = Rig.started()
        val s = stored(2, "u")
        assertNull(r.store.saveAccount(stored(1, "first"), null))
        assertNull(r.store.saveAccount(s, "pw1"))
        assertEquals(listOf(0, 1), r.store.state.profiles.map { it.settings.sortOrder })
        val edited = r.store.state.profiles[1].settings.copy(displayName = "Work", sortOrder = 0)
        assertNull(r.store.saveAccount(edited, ""))
        assertEquals("saved password re-read from the secret store", "pw1", r.engine.passwords().last())
        assertEquals("Work", r.engine.addedConfigs().last().displayName)
        assertEquals(2, r.store.state.profiles.size)
        assertEquals("the account keeps its position", 1, r.store.state.profiles[1].settings.sortOrder)
        assertEquals("same uuid is updated, not duplicated", 2, r.engine.saved().size)
        assertEquals("Work", r.engine.saved().find { it.uuid == s.id }!!.displayName)
        assertNull(r.store.saveAccount(edited, "pw2"))
        assertEquals("pw2", r.secrets.password(s.id))
    }

    @Test
    fun failedEditRestoresPreviousEngineAccount() {
        val r = Rig.started()
        assertNull(r.store.saveAccount(stored(1, "u").copy(hasPassword = true), "pw1"))
        val edited = r.store.state.profiles[0].settings.copy(displayName = "Broken")
        r.engine.failNext("addAccount", EngineException.fromStatus(1, "rejected"), 1) // the edit's add fails, the rollback succeeds
        val e = r.store.saveAccount(edited, null)!!
        assertTrue(e.detail.contains("rejected"))
        val st = r.store.state
        assertEquals(1, st.profiles.size)
        assertNotNull("previous account is back in the engine", st.profiles[0].engineId)
        assertNull("old settings kept", st.profiles[0].settings.displayName)
        assertEquals("rollback re-supplies the old password", "pw1", r.engine.passwords().last())
        assertNull("the database still has the old settings", r.engine.saved()[0].displayName)
    }

    @Test
    fun editWithMissingSavedPasswordAsksAgain() {
        val r = Rig.unstarted()
        val s = stored(1, "u").copy(hasPassword = true)
        r.engine.seedSaved(listOf(s.saved()))
        r.prefs.setBool(hintKey(r, s.id), true)
        r.store.start()
        assertTrue(r.store.state.profiles[0].passwordRequired)
        assertTrue(r.store.saveAccount(s, null)!!.detail.contains("password is missing"))
        assertNull(r.store.saveAccount(s, "new"))
        val p = r.store.state.profiles[0]
        assertTrue(!p.passwordRequired && p.engineId != null)
    }

    @Test
    fun enableDisableRegistersAndPersists() {
        val r = Rig.started()
        val s = stored(1, "u")
        r.store.saveAccount(s, null)
        assertNull(r.store.setAccountEnabled(false, s.id))
        assertTrue("setRegistered:1:false" in r.engine.calls())
        assertFalse(r.engine.saved()[0].enabled)
        r.store.setAccountEnabled(true, s.id)
        assertTrue("setRegistered:1:true" in r.engine.calls())
        assertTrue(r.engine.saved()[0].enabled)
        assertNotNull("unknown account", r.store.setAccountEnabled(true, Uuid.of(99)))
    }

    @Test
    fun deleteRemovesEngineAccountSecretAndSettings() {
        val r = Rig.started()
        val s = stored(1, "u")
        r.store.saveAccount(s, "pw")
        assertEquals(1, r.secrets.count)
        assertNull(r.store.deleteAccount(s.id))
        assertEquals(0, r.secrets.count)
        assertTrue("removeAccount:1" in r.engine.calls())
        assertTrue(r.store.state.profiles.isEmpty())
        assertTrue(r.engine.saved().isEmpty())
        assertNull("deleting an unknown account is a no-op", r.store.deleteAccount(s.id))
    }

    @Test
    fun deleteAbortsWhenSecretDeleteFails() {
        val r = Rig.started()
        val s = stored(1, "u")
        r.store.saveAccount(s, "pw")
        r.secrets.setFailingOp("delete", "denied")
        assertNotNull(r.store.deleteAccount(s.id))
        assertEquals("nothing removed when the secret cannot be deleted", 1, r.store.state.profiles.size)
        assertFalse("removeAccount:1" in r.engine.calls())
        assertEquals(1, r.engine.saved().size)
    }

    @Test
    fun dialableProfilesNeedRegistration() {
        val r = Rig.started()
        val s = stored(1, "u")
        r.store.saveAccount(s, null)
        assertTrue(r.store.state.dialableProfiles.isEmpty())
        registered(r, 1)
        assertEquals(listOf(s.id), r.store.state.dialableProfiles.map { it.id })
    }

    @Test
    fun withoutDatabaseTheListIsSessionOnly() {
        val r = Rig.unstarted()
        r.engine.setPersistence(PersistenceStatus.Disabled)
        r.store.start()
        assertNull(r.store.saveAccount(stored(1, "u"), null))
        assertEquals(AccountStorageMode.SessionOnly, r.store.meta.accountStorageMode)
        assertEquals(1, r.store.state.profiles.size)
        assertTrue("nothing is written anywhere", r.engine.dbCalls().isEmpty())
    }

    // ---- storage (port of storage/mod.rs tests) ----

    private fun row(n: Long, name: String) = SavedAccount(name, "pbx", uuid = Uuid.of(n), sortOrder = n.toInt())
    private fun load(engine: FakeEngine, secrets: InMemorySecretStore, prefs: InMemoryPreferences) =
        loadAccounts(engine, secrets, PasswordHints(prefs, AppIdentity.production()))

    @Test
    fun secretStoreIsTheTruthForPasswords() {
        val engine = FakeEngine().apply { seedSaved(listOf(row(1, "a"), row(2, "b"), row(3, "c"))) }
        val secrets = InMemorySecretStore().apply { setPassword("pw-a", Uuid.of(1)) }
        val prefs = InMemoryPreferences()
        PasswordHints(prefs, AppIdentity.production()).set(Uuid.of(2), true) // password was saved but the item is gone
        val l = load(engine, secrets, prefs)
        assertEquals(AccountStorageMode.Core, l.mode)
        val (a, b, c) = l.accounts
        assertEquals("pw-a", a.password); assertTrue(a.settings.hasPassword); assertFalse(a.passwordRequired)
        assertNull(b.password); assertTrue(b.settings.hasPassword); assertTrue("password required", b.passwordRequired)
        assertNull(c.password); assertFalse(c.settings.hasPassword); assertFalse("no password account", c.passwordRequired)
        assertTrue(l.errors.isEmpty() && l.issues.isEmpty())
    }

    @Test
    fun unreadableSecretStoreSurfacesErrorAndRequiresPassword() {
        val engine = FakeEngine().apply { seedSaved(listOf(row(1, "a"))) }
        val secrets = InMemorySecretStore().apply { setFailingOp("read", "denied") }
        val l = load(engine, secrets, InMemoryPreferences())
        assertTrue(l.accounts[0].passwordRequired)
        assertEquals(1, l.errors.size)
        assertTrue(l.errors[0].detail.contains("denied"))
    }

    @Test
    fun unreadableDatabaseListIsReportedNotSilent() {
        val engine = FakeEngine().apply { failOp("savedAccounts", EngineException.fromStatus(8, "disk I/O error")) }
        val l = load(engine, InMemorySecretStore(), InMemoryPreferences())
        assertTrue(l.accounts.isEmpty())
        assertEquals(AccountStorageIssueKind.LoadFailed, l.issues[0].kind)
        assertTrue(l.issues[0].detail.contains("disk I/O error"))
    }

    @Test
    fun withoutDatabaseTheLoadIsSessionOnly() {
        val engine = FakeEngine().apply { setPersistence(PersistenceStatus.Disabled) }
        var l = load(engine, InMemorySecretStore(), InMemoryPreferences())
        assertEquals(AccountStorageMode.SessionOnly, l.mode)
        assertTrue(l.issues.isEmpty() && l.accounts.isEmpty())
        engine.setPersistence(PersistenceStatus.Unavailable("/x/dringg.sqlite", "file is not a database"))
        l = load(engine, InMemorySecretStore(), InMemoryPreferences())
        assertEquals(AccountStorageMode.SessionOnly, l.mode)
        assertEquals(AccountStorageIssueKind.DatabaseUnavailable, l.issues[0].kind)
        assertEquals("/x/dringg.sqlite", l.issues[0].path)
        assertTrue(l.issues[0].detail.contains("file is not a database"))
    }

    @Test
    fun rowsWithoutUuidAreSkippedAndToStringHidesThePassword() {
        val engine = FakeEngine().apply { seedSaved(listOf(SavedAccount("nouuid", "pbx"), row(1, "a"))) }
        val secrets = InMemorySecretStore().apply { setPassword("hunter2", Uuid.of(1)) }
        val l = load(engine, secrets, InMemoryPreferences())
        assertEquals(1, l.accounts.size)
        assertFalse(l.toString().contains("hunter2"))
        assertFalse(LoadedAccount(stored(1, "a"), "hunter2", false).toString().contains("hunter2"))
    }

    @Test
    fun passwordHintsRoundTripPerIdentity() {
        val prefs = InMemoryPreferences()
        val prod = PasswordHints(prefs, AppIdentity.production())
        val dev = PasswordHints(prefs, AppIdentity("org.dringg.phone.dev"))
        prod.set(Uuid.of(1), true)
        assertTrue(prod.get(Uuid.of(1)))
        assertFalse(dev.get(Uuid.of(1)))
        prod.set(Uuid.of(1), false)
        assertTrue(prefs.isEmpty)
    }

    // ---- From DialAndCallCardTests.DialPadModelTests ----

    private fun dialRig(): Pair<Rig, DialPadModel> {
        val r = Rig.started()
        r.store.saveAccount(stored(1, "1003"), null)
        registered(r, 1)
        return r to DialPadModel()
    }

    @Test
    fun digitsAreAppendedAndCallPassesTrimmedDestination() {
        val (r, m) = dialRig()
        for (k in " 600") m.press(r.store, k)
        assertEquals(" 600", m.text)
        assertNull(m.disabledReason(r.store.state))
        assertNotNull(m.call(r.store))
        assertTrue("makeCall:1:600" in r.engine.calls())
        assertEquals("cleared after the call was placed", "", m.text)
        assertNull(m.error)
    }

    @Test
    fun coreErrorShownInlineAndInputKept() {
        val (r, m) = dialRig()
        m.text = "bad dest"
        r.engine.failWith(EngineException.fromStatus(1, "invalid destination"))
        assertNull(m.call(r.store))
        assertTrue(m.error!!.detail.contains("invalid destination"))
        assertEquals("input kept so the user can fix it", "bad dest", m.text)
        assertNull("inline, not the global banner", r.store.state.lastError)
        m.textChanged("bad dest", "bad destx")
        assertNull(m.error)
    }

    @Test
    fun padSendsDtmfDuringActiveCallInsteadOfEditingField() {
        val (r, m) = dialRig()
        active(r, 10)
        m.press(r.store, '5')
        m.press(r.store, '#')
        assertEquals(listOf("dtmf:10:5", "dtmf:10:#"), r.engine.calls().filter { it.startsWith("dtmf") })
        assertEquals("", m.text)
        assertEquals("5#", m.sentTones)
        m.longPressZero(r.store)
        assertEquals("+ is not a DTMF character and is not typed during a call", "", m.text)
    }

    @Test
    fun padCanDialSecondCallWhenModeIsDialAndTonesGoToFocusedCallOnly() {
        val (r, m) = dialRig()
        active(r, 10)
        active(r, 11) // 11 takes the focus
        r.send(Event.CallMedia(CallId(10), MediaState.LocalHold, false, ""))
        assertEquals(CallId(11), r.store.dtmfTarget)
        m.press(r.store, '7')
        assertEquals("tones go to the focused call only", listOf("dtmf:11:7"), r.engine.calls().filter { it.startsWith("dtmf") })
        m.padMode = PadMode.Dial
        assertFalse(m.padSendsTones(r.store.state))
        for (k in "600") m.press(r.store, k)
        assertEquals("600", m.text)
        assertNull("dial pad stays usable during a call", m.disabledReason(r.store.state))
    }

    @Test
    fun callDisabledAtFourCallsWithReason() {
        val (r, m) = dialRig()
        for (i in 0 until 4) r.send(callEv(20 + i, CallState.Ringing, CallDirection.Outgoing, "sip:600@pbx", 0))
        m.text = "600"
        assertEquals("Maximum of 4 calls reached. End a call first.", m.disabledReason(r.store.state))
        r.send(callEv(20, CallState.Ended, CallDirection.Outgoing, "sip:600@pbx", 487))
        assertNull(m.disabledReason(r.store.state))
    }

    @Test
    fun padEditsFieldWhenNoCallAndBackspace() {
        val (r, m) = dialRig()
        m.press(r.store, '1')
        m.press(r.store, '*')
        assertEquals("1*", m.text)
        assertTrue(r.engine.calls().none { it.startsWith("dtmf") })
        m.backspace()
        assertEquals("1", m.text)
        m.backspace()
        m.backspace()
        assertEquals("", m.text)
    }

    @Test
    fun longPressZeroYieldsPlusAndSuppressesDigit() {
        val (r, m) = dialRig()
        m.longPressZero(r.store)
        m.press(r.store, '0')
        assertEquals("+", m.text)
        m.press(r.store, '0')
        assertEquals("+0", m.text)
        m.longPressZero(r.store)
        m.clearZeroSuppression() // the release never arrived
        m.press(r.store, '0')
        assertEquals("+0+0", m.text)
    }

    @Test
    fun accountSelectorOnlyWithSeveralRegisteredAccounts() {
        val (r, m) = dialRig()
        assertFalse(m.showsAccountSelector(r.store.state))
        val second = stored(2, "1004")
        r.store.saveAccount(second, null)
        assertFalse("second is not registered yet", m.showsAccountSelector(r.store.state))
        registered(r, 2)
        val s = r.store.state
        assertTrue(m.showsAccountSelector(s))
        assertEquals(Uuid.of(1), m.effectiveProfile(s)?.id)
        m.selectedProfile = second.id
        assertEquals(second.id, m.effectiveProfile(s)?.id)
        m.text = "600"
        m.call(r.store)
        assertTrue("makeCall:2:600" in r.engine.calls())
    }

    @Test
    fun callDisabledWithoutRegisteredAccountAndCallIsANoOp() {
        val r = Rig.started()
        val m = DialPadModel()
        m.text = "600"
        assertEquals("Add an account first.", m.disabledReason(r.store.state))
        assertNull(m.call(r.store))
        assertNull(m.error)
        m.textChanged("", "(555) 123-4567\n") // paste is sanitised, typing is not
        assertEquals("5551234567", m.text)
    }

    // ---- From TransferTests.TransferSheetModel / TransferStoreTests ----

    private fun transferRig() = Rig.started().also { it.send(callEv(10, CallState.Active, CallDirection.Outgoing, "sip:600@x", 200)) }
    private fun trEv(state: TransferState, status: Int, reason: String) = Event.CallTransfer(ACC, CallId(10), state, status, reason)

    @Test
    fun sheetValidationAndSubmitMapsToEngineCall() {
        val r = transferRig()
        val m = TransferSheetModel(CallId(10), "600")
        assertEquals("Enter a number or address.", m.disabledReason(r.store.state))
        m.destination = "  602 "
        assertNull(m.disabledReason(r.store.state))
        assertTrue(m.submit(r.store))
        assertEquals("trimmed, nothing else changed: the core validates", "transfer:10:602", r.engine.calls().last())
        assertNull(m.error)
    }

    @Test
    fun transferCoreErrorIsShownInlineAndSheetStaysOpen() {
        val r = transferRig()
        val m = TransferSheetModel(CallId(10), "600")
        m.destination = "bad dest"
        r.engine.failWith(EngineException.fromStatus(1, "invalid transfer destination"))
        assertFalse(m.submit(r.store))
        assertTrue(m.error!!.detail.contains("invalid transfer destination"))
        assertNull("inline, not the global banner", r.store.state.lastError)
        assertEquals("input kept so the user can fix it", "bad dest", m.destination)
        m.destinationChanged("bad dest", "bad destx")
        assertNull("editing clears the error", m.error)
    }

    @Test
    fun transferPasteIsSanitisedLikeTheDialField() {
        val m = TransferSheetModel(CallId(10), "6\u202E00")
        m.destinationChanged("", "(555) 123-4567\n")
        assertEquals("5551234567", m.destination)
        assertEquals("the name shown is sanitised", "600", m.remoteName)
    }

    @Test
    fun transferDisabledWhileOneRunsOrCallEndedAndRetryAfterFailure() {
        val r = transferRig()
        val m = TransferSheetModel(CallId(10), "600")
        m.destination = "602"
        r.send(trEv(TransferState.Requested, 0, ""))
        assertEquals("A transfer of this call is already in progress.", m.disabledReason(r.store.state))
        assertFalse(m.submit(r.store))
        assertTrue("no second transfer reaches the core", r.engine.calls().none { it.startsWith("transfer:") })
        assertTrue("the store refuses it too", r.store.transfer(CallId(10), "602").isErr)
        r.send(trEv(TransferState.Failed, 400, "Bad Request"))
        assertNull("retry is possible after a failure", m.disabledReason(r.store.state))
        r.send(callEv(10, CallState.Ended, CallDirection.Outgoing, "sip:600@x", 200))
        assertEquals("The call is no longer active.", m.disabledReason(r.store.state))
    }

    @Test
    fun transferFailureMessageCanBeDismissedAndCallStaysActive() {
        val r = transferRig()
        r.send(trEv(TransferState.Failed, 400, "Bad Request"))
        var c = r.store.state.calls[CallId(10)]!!
        assertEquals("Transfer failed (400 Bad Request)", CallCardPresentation.make(c, null).transfer!!.text)
        assertEquals(CallState.Active, c.state)
        r.store.dismissTransferMessage(CallId(10))
        c = r.store.state.calls[CallId(10)]!!
        assertNull(CallCardPresentation.make(c, null).transfer)
        assertEquals(CallState.Active, c.state)
    }

    // ---- From HistoryTests.HistoryModelTests ----

    private fun historyRig(n: Int): Pair<Rig, HistoryModel> {
        val r = Rig.started()
        r.engine.setHistory((0 until n).map { entry((n - it).toLong()) }) // ids n...1 newest first
        return r to HistoryModel()
    }

    private fun historyReads(r: Rig) = r.engine.dbCalls().filter { it.startsWith("history:") }

    @Test
    fun historyFirstPageThenPagingOnScroll() {
        val (r, m) = historyRig(120)
        m.reload(r.store)
        assertEquals("page size 50", 50, m.entries.size)
        assertEquals(120, m.total)
        assertTrue(m.canLoadMore)
        assertEquals("newest first", 120L, m.entries[0].id)
        m.loadMoreIfNeeded(r.store, m.entries[10].id)
        assertEquals("a row in the middle does not load more", 50, m.entries.size)
        m.loadMoreIfNeeded(r.store, m.entries.last().id)
        assertEquals(100, m.entries.size)
        m.loadMoreIfNeeded(r.store, m.entries.last().id)
        assertEquals(120, m.entries.size)
        assertFalse(m.canLoadMore)
        assertEquals("no duplicates", 120, m.entries.map { it.id }.toSet().size)
        assertEquals(listOf("history:0:50", "history:50:50", "history:100:50"), historyReads(r))
        m.loadMore(r.store)
        assertEquals("nothing to load: no extra read", 3, historyReads(r).size)
    }

    @Test
    fun historyEmptyAndReloadFollowsRevision() {
        val (r0, m0) = historyRig(0)
        m0.reload(r0.store)
        assertTrue(m0.loaded && m0.entries.isEmpty() && m0.total == 0)
        assertNull(HistoryModel.unavailableReason(r0.store))
        val (r, m) = historyRig(120)
        m.reload(r.store)
        m.loadMore(r.store)
        assertEquals(100, m.entries.size)
        val before = r.store.state
        r.engine.setHistory(listOf(entry(121)) + (0 until 120).map { entry((120 - it).toLong()) })
        r.send(Event.HistoryChanged)
        assertTrue(HistoryModel.needsReload(before, r.store.state))
        m.reload(r.store)
        assertEquals(121, m.total)
        assertEquals(121L, m.entries[0].id)
        assertEquals("the pages already shown are re-read, not reset to one page", 100, m.entries.size)
        val s = r.store.state
        r.send(callEv(1, CallState.Active, CallDirection.Outgoing, "sip:x", 0))
        assertFalse(HistoryModel.needsReload(s, r.store.state))
    }

    @Test
    fun historyReadErrorIsSurfaced() {
        val (r, m) = historyRig(0)
        r.engine.failOp("history", EngineException.fromStatus(8, "disk I/O error"))
        m.reload(r.store)
        assertTrue(m.error!!.detail.contains("disk I/O error"))
        assertTrue(m.loaded)
        m.dismissError()
        assertNull(m.error)
    }

    @Test
    fun noPersistenceMeansAnExplanationNotAnError() {
        val r = Rig.unstarted()
        r.engine.setPersistence(PersistenceStatus.Unavailable("/x/dringg.sqlite", "file is not a database"))
        r.store.start()
        val m = HistoryModel()
        m.reload(r.store)
        assertTrue(HistoryModel.unavailableReason(r.store)!!.contains("/x/dringg.sqlite"))
        assertTrue(m.error == null && m.entries.isEmpty())
        assertTrue("the engine is not asked", r.engine.dbCalls().none { it.startsWith("history") })
        val r2 = Rig.unstarted()
        r2.engine.setPersistence(PersistenceStatus.Disabled)
        r2.store.start()
        assertTrue(HistoryModel.unavailableReason(r2.store)!!.contains("not recorded"))
    }

    @Test
    fun historyDeleteAndClearMapToEngineCallsAndReload() {
        val (r, m) = historyRig(3)
        m.reload(r.store)
        m.delete(r.store, 2)
        assertEquals(listOf("deleteHistoryEntry:2"), r.engine.dbCalls().filter { it.startsWith("deleteHistoryEntry") })
        assertEquals(listOf(3L, 1L), m.entries.map { it.id })
        m.delete(r.store, 2) // already gone: not an error
        assertNull(m.error)
        m.clear(r.store)
        assertTrue("clearHistory" in r.engine.dbCalls())
        assertTrue(m.entries.isEmpty() && m.total == 0)
    }

    @Test
    fun callBackAccountResolutionTable() {
        val w = AccountProfile(stored(1, "w"), AccountId(1))
        val h = AccountProfile(stored(2, "h").copy(displayName = "Home"), AccountId(2))
        fun resolve(uuid: Uuid?, profiles: List<AccountProfile>, dialable: List<AccountProfile>) =
            HistoryModel.accountForCallBack(uuid, profiles, dialable).getOrNull()?.id
        val both = listOf(w, h)
        assertEquals("the entry's own account", Uuid.of(2), resolve(Uuid.of(2), both, listOf(w, h)))
        assertEquals("no account on the entry: default", Uuid.of(1), resolve(null, both, listOf(w, h)))
        assertEquals("deleted account: default", Uuid.of(1), resolve(Uuid.of(99), both, listOf(w, h)))
        assertEquals("default = first registered", Uuid.of(2), resolve(Uuid.of(99), both, listOf(h)))
        assertNull("the entry's account exists but is not registered: no silent switch", resolve(Uuid.of(2), both, listOf(w)))
        val e = HistoryModel.accountForCallBack(Uuid.of(2), both, listOf(w)).unwrapErr()
        assertTrue(e.detail.contains("not registered") && e.detail.contains("Home"))
        assertNull(resolve(null, listOf(w), emptyList()))
    }

    @Test
    fun callBackUsesTheEntrysAccountOrTheDefault() {
        val (r, m) = historyRig(0)
        r.store.saveAccount(stored(1, "work"), null)
        r.store.saveAccount(stored(2, "home"), null)
        registered(r, 1)
        registered(r, 2)
        fun e(uri: String, acc: Uuid?): HistoryEntry = entry(1).copy(remoteUri = uri, accountUuid = acc)
        assertNotNull(m.callBack(r.store, e("sip:alice@pbx.example", Uuid.of(2))))
        assertEquals("the entry's account (engine id 2), full URI", "makeCall:2:sip:alice@pbx.example", r.engine.calls().last())
        m.callBack(r.store, e("sip:alice@pbx.example", Uuid.of(77)))
        assertEquals("makeCall:1:sip:alice@pbx.example", r.engine.calls().last())
        m.callBack(r.store, e("sip:bob@pbx.example", null))
        assertEquals("makeCall:1:sip:bob@pbx.example", r.engine.calls().last())
        assertNull(m.error)
    }

    @Test
    fun callBackErrorsAreShownNotThrown() {
        val (r, m) = historyRig(0)
        r.store.saveAccount(stored(1, "work"), null)
        r.store.saveAccount(stored(2, "home"), null)
        registered(r, 1)
        fun e(uri: String, acc: Uuid?): HistoryEntry = entry(1).copy(remoteUri = uri, accountUuid = acc)
        assertNull(m.callBack(r.store, e("sip:alice@pbx.example", Uuid.of(2))))
        assertTrue(m.error!!.detail.contains("not registered"))
        assertTrue(r.engine.calls().none { it.startsWith("makeCall") })
        m.dismissError()
        r.engine.failWith(EngineException.fromStatus(1, "invalid destination"))
        m.callBack(r.store, e("sip:???", Uuid.of(1)))
        assertTrue(m.error!!.detail.contains("invalid destination"))
        r.engine.failWith(null)
        m.callBack(r.store, e("", null))
        assertEquals("Enter a number or address.", m.error!!.detail)
    }

    @Test
    fun callBackDisabledAtTheCallLimitLikeTheKeypad() {
        val (r, m) = historyRig(0)
        r.store.saveAccount(stored(1, "work"), null)
        registered(r, 1)
        for (i in 1..4) r.send(callEv(i, CallState.Active, CallDirection.Outgoing, "sip:x", 0))
        assertEquals("Maximum of 4 calls reached. End a call first.", m.callBackDisabledReason(r.store, entry(1)))
    }

    @Test
    fun historyIsAReadThroughNotMirroredIntoAppState() {
        val (r, m) = historyRig(5)
        m.reload(r.store)
        assertEquals(5, m.entries.size)
        assertEquals(0L, r.store.state.historyRevision)
        assertFalse(r.store.state.toString().contains("HistoryEntry"))
    }
}
