package org.dringg.app.core

import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.AudioState
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.TransferPhase
import org.dringg.app.core.domain.TransferState
import org.dringg.app.core.presentation.CallCardPresentation
import org.dringg.app.core.state.AccountSummary
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.AudioStatus
import org.dringg.app.core.state.reduce
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/** Port of reducer.rs tests (From ReducerTests, MenuBarTests.MissedCallReducerTests, TransferTests.TransferReducerTests). */
class ReducerTest {
    private val t0 = Timestamp.fromSecs(1_000)
    private val call = CallId(7)
    private fun at(secs: Long) = t0.plusSecs(secs.toDouble())
    private fun csFull(c: CallId, st: CallState, dir: CallDirection, uri: String, status: Int, reason: String) =
        Event.CallStateChanged(c, ACC, st, dir, uri, status, reason)
    private fun cs(st: CallState) = csFull(call, st, CallDirection.Outgoing, "sip:600@x", 0, "")
    private fun media(m: MediaState) = Event.CallMedia(call, m, false, "")
    private fun fold(events: List<Pair<Event, Long>>) = events.fold(AppState()) { s, (e, t) -> reduce(s, e, at(t)) }
    private fun reg(state: RegistrationState, status: Int, reason: String) = Event.Registration(ACC, state, status, reason)

    // ---- registration ----

    @Test
    fun registrationCreatesAccountFromEventBeforeAddReturns() {
        var s = reduce(AppState(), reg(RegistrationState.InProgress, 0, ""), t0)
        assertEquals(RegistrationState.InProgress, s.accounts[ACC]!!.registration)
        assertNull(s.accounts[ACC]!!.config)
        s = s.accountAdded(ACC, AccountSummary.from(AccountConfiguration("1003", "127.0.0.1")))
        assertEquals("1003", s.accounts[ACC]!!.config!!.username)
        assertEquals("config merge keeps event state", RegistrationState.InProgress, s.accounts[ACC]!!.registration)
    }

    @Test
    fun registrationTransitionsAndDuplicates() {
        val r = reg(RegistrationState.Registered, 200, "OK")
        val once = fold(listOf(r to 0L))
        val twice = fold(listOf(r to 0L, r to 1L))
        assertEquals(once, twice)
        val failed = reduce(twice, reg(RegistrationState.Failed, 403, "Forbidden"), t0)
        val a = failed.accounts[ACC]!!
        assertEquals(RegistrationState.Failed, a.registration)
        assertEquals(403, a.lastSipStatus)
        assertEquals("Forbidden", a.lastReason)
    }

    @Test
    fun unknownRegistrationStateIsStored() {
        val s = reduce(AppState(), reg(RegistrationState.Unknown(42), 0, ""), t0)
        assertEquals(RegistrationState.Unknown(42), s.accounts[ACC]!!.registration)
    }

    @Test
    fun lateRegistrationEventForRemovedAccountIgnored() {
        var s = fold(listOf(reg(RegistrationState.Registered, 200, "") to 0L))
        s = s.accountRemoved(ACC)
        assertFalse(ACC in s.accounts)
        s = reduce(s, reg(RegistrationState.Unregistered, 0, ""), t0)
        assertFalse("no ghost account", ACC in s.accounts)
        s = s.accountAdded(ACC, AccountSummary.from(AccountConfiguration("a", "d"))) // id reuse
        s = reduce(s, reg(RegistrationState.Registered, 200, ""), t0)
        assertEquals(RegistrationState.Registered, s.accounts[ACC]!!.registration)
    }

    // ---- calls ----

    @Test
    fun outgoingLifecycleAndStartTime() {
        val s = fold(
            listOf(
                cs(CallState.Dialing) to 0L, cs(CallState.Ringing) to 1L, cs(CallState.Connecting) to 2L, cs(CallState.Active) to 3L,
                Event.CallMedia(call, MediaState.Active, true, "opus") to 3L,
            ),
        )
        val c = s.calls[call]!!
        assertEquals(CallState.Active, c.state)
        assertEquals(CallDirection.Outgoing, c.direction)
        assertEquals(at(3), c.startTime)
        assertEquals(MediaState.Active, c.media)
        assertTrue(c.srtpActive)
        assertEquals("opus", c.codec)
        assertEquals(7.0, c.durationSecs(at(10))!!, 0.0)
        val d = reduce(s, cs(CallState.Active), at(50))
        assertEquals("duplicate ACTIVE does not move the start time", at(3), d.calls[call]!!.startTime)
    }

    @Test
    fun mediaEventBeforeCallStateCreatesEntry() {
        var s = reduce(AppState(), Event.CallMedia(call, MediaState.Active, true, "PCMU"), t0)
        assertEquals("PCMU", s.calls[call]!!.codec)
        assertEquals(CallState.Idle, s.calls[call]!!.state)
        assertEquals(CallDirection.Unknown(-1), s.calls[call]!!.direction)
        s = reduce(s, csFull(call, CallState.Active, CallDirection.Outgoing, "sip:a@b", 0, ""), t0)
        val c = s.calls[call]!!
        assertEquals("sip:a@b", c.remoteUri)
        assertEquals(CallDirection.Outgoing, c.direction)
        assertEquals("PCMU", c.codec)
        assertEquals(1, s.calls.size)
        assertEquals("media ACTIVE before call state ACTIVE keeps the media line and the focus", call, s.audioFocus)
    }

    @Test
    fun eventsAfterEndedAreIgnored() {
        val ended = fold(listOf(cs(CallState.Active) to 0L, csFull(call, CallState.Ended, CallDirection.Outgoing, "sip:600@x", 200, "") to 5L))
        assertEquals(at(5), ended.calls[call]!!.endTime)
        assertEquals("duration frozen", 5.0, ended.calls[call]!!.durationSecs(at(99))!!, 0.0)
        val later = listOf(
            cs(CallState.Active),
            cs(CallState.Ringing),
            csFull(call, CallState.Ended, CallDirection.Outgoing, "sip:600@x", 486, ""),
            Event.CallMedia(call, MediaState.Error, false, "x"),
            Event.Dtmf(call, '5'),
            Event.CallTransfer(ACC, call, TransferState.Requested, 0, ""),
        )
        for (e in later) assertSame("$e", ended, reduce(ended, e, at(60)))
    }

    @Test
    fun duplicateEventsAreIdempotent() {
        val evs = listOf(cs(CallState.Dialing), cs(CallState.Ringing), Event.CallMedia(call, MediaState.Active, false, "a"))
        val once = fold(evs.map { it to 0L })
        val twice = fold(evs.flatMap { listOf(it to 0L, it to 0L) })
        assertEquals(once, twice)
    }

    @Test
    fun unknownEnumsAndEventTypes() {
        var s = reduce(AppState(), csFull(call, CallState.Unknown(99), CallDirection.Unknown(5), "sip:600@x", 0, ""), t0)
        assertEquals(CallState.Unknown(99), s.calls[call]!!.state)
        s = reduce(s, csFull(call, CallState.Active, CallDirection.Incoming, "sip:600@x", 0, ""), t0)
        s = reduce(s, csFull(call, CallState.Active, CallDirection.Unknown(5), "", 0, ""), t0)
        assertEquals("unknown direction does not erase a known one", CallDirection.Incoming, s.calls[call]!!.direction)
        assertEquals("empty URI does not erase a known one", "sip:600@x", s.calls[call]!!.remoteUri)
        assertSame(s, reduce(s, Event.Unknown(77), t0))
        val m = reduce(s, Event.CallMedia(call, MediaState.Unknown(9), false, ""), t0)
        assertEquals(MediaState.Unknown(9), m.calls[call]!!.media)
    }

    @Test
    fun dtmfForUnknownCallDoesNotCreateEntry() {
        assertTrue(reduce(AppState(), Event.Dtmf(call, '1'), t0).calls.isEmpty())
    }

    @Test
    fun callThatEndsWithoutBeingSeenIsRecordedAsEnded() {
        val s = reduce(AppState(), csFull(call, CallState.Ended, CallDirection.Outgoing, "sip:600@x", 486, "Busy Here"), t0)
        val c = s.calls[call]!!
        assertEquals(CallState.Ended, c.state)
        assertEquals(486, c.sipStatus)
        assertNull(c.startTime)
    }

    @Test
    fun mediaLocalHoldMirrorsIntoHoldFlag() {
        var s = fold(listOf(cs(CallState.Active) to 0L, media(MediaState.LocalHold) to 1L))
        assertTrue(s.calls[call]!!.isLocallyHeld)
        s = reduce(s, media(MediaState.Active), t0)
        assertFalse(s.calls[call]!!.isLocallyHeld)
    }

    // ---- focused call ----

    @Test
    fun focusedCallPriority() {
        val a = CallId(1)
        val b = CallId(2)
        val c = CallId(3)
        fun ev(id: CallId, st: CallState, dir: CallDirection) = csFull(id, st, dir, "sip:x@y", 0, "")
        fun m(id: CallId, ms: MediaState) = Event.CallMedia(id, ms, false, "")
        var s = fold(listOf(ev(a, CallState.Active, CallDirection.Outgoing) to 0L, m(a, MediaState.Active) to 0L))
        assertEquals(a, s.focusedCall?.id)
        s = reduce(s, ev(b, CallState.Incoming, CallDirection.Incoming), t0)
        assertEquals("incoming call wins", b, s.focusedCall?.id)
        s = reduce(s, ev(b, CallState.Ended, CallDirection.Incoming), t0)
        assertEquals("ended calls lose to live ones", a, s.focusedCall?.id)
        s = reduce(s, m(a, MediaState.LocalHold), t0)
        s = reduce(s, ev(c, CallState.Active, CallDirection.Outgoing), t0)
        assertEquals("unheld active beats held", c, s.focusedCall?.id)
        s = reduce(reduce(s, ev(a, CallState.Ended, CallDirection.Outgoing), t0), ev(c, CallState.Ended, CallDirection.Outgoing), t0)
        assertEquals("all ended: most recently created", c, s.focusedCall?.id)
        s = s.callDismissed(c).callDismissed(a).callDismissed(b)
        assertNull(s.focusedCall)
    }

    @Test
    fun callListIsInCreationOrder() {
        val ids = listOf(5, 3, 9).map(::CallId)
        val s = ids.fold(AppState()) { st, id -> reduce(st, csFull(id, CallState.Dialing, CallDirection.Outgoing, "sip:x@y", 0, ""), t0) }
        assertEquals(ids, s.callList.map { it.id })
    }

    @Test
    fun audioDevicesChangedBumpsRevisionOnly() {
        val s = fold(listOf(cs(CallState.Active) to 0L, media(MediaState.Active) to 0L))
        assertEquals(s.copy(audioDevicesRevision = 1), reduce(s, Event.AudioDevicesChanged, t0))
    }

    @Test
    fun historyChangedBumpsRevisionOnly() {
        val s0 = AppState()
        val s1 = reduce(s0, Event.HistoryChanged, t0)
        assertEquals(1L, s1.historyRevision)
        assertEquals(2L, reduce(s1, Event.HistoryChanged, t0).historyRevision)
        assertEquals(s0.calls, s1.calls)
    }

    // ---- missed calls ----

    private fun mc(id: Int, st: CallState, dir: CallDirection) = csFull(CallId(id), st, dir, "sip:a$id@x", 0, "")
    private fun foldm(events: List<Event>, from: AppState) = events.fold(from) { s, e -> reduce(s, e, t0) }
    private val inc = CallDirection.Incoming

    @Test
    fun ringingThenEndedIsMissed() {
        val s = foldm(listOf(mc(1, CallState.Incoming, inc), mc(1, CallState.Ended, inc)), AppState())
        assertEquals(listOf(CallId(1)), s.missedCalls.map { it.id })
        assertEquals("sip:a1@x", s.missedCalls[0].remoteUri)
        assertEquals(t0, s.missedCalls[0].time)
    }

    @Test
    fun answeredOrOutgoingOrHandledOrUnseenIsNotMissed() {
        fun none(evs: List<Event>, from: AppState) = foldm(evs, from).missedCalls.isEmpty()
        assertTrue(none(listOf(mc(1, CallState.Incoming, inc), mc(1, CallState.Connecting, inc), mc(1, CallState.Active, inc), mc(1, CallState.Ended, inc)), AppState()))
        assertTrue("failed after answering", none(listOf(mc(1, CallState.Incoming, inc), mc(1, CallState.Connecting, inc), mc(1, CallState.Ended, inc)), AppState()))
        val out = CallDirection.Outgoing
        assertTrue(none(listOf(mc(1, CallState.Dialing, out), mc(1, CallState.Ringing, out), mc(1, CallState.Ended, out)), AppState()))
        val s = foldm(listOf(mc(1, CallState.Incoming, inc)), AppState()).userHandled(CallId(1))
        assertTrue(none(listOf(mc(1, CallState.Ended, inc)), s))
        assertTrue("ended without prior ringing", none(listOf(mc(1, CallState.Ended, inc)), AppState()))
    }

    @Test
    fun duplicateEndedEventsCountOnceAndCapKeepsNewest() {
        assertEquals(1, foldm(listOf(mc(1, CallState.Incoming, inc), mc(1, CallState.Ended, inc), mc(1, CallState.Ended, inc)), AppState()).missedCalls.size)
        val evs = (1..150).flatMap { listOf(mc(it, CallState.Incoming, inc), mc(it, CallState.Ended, inc)) }
        var s = foldm(evs, AppState())
        assertEquals(AppState.MISSED_CALL_LIMIT, s.missedCalls.size)
        assertEquals("newest kept", CallId(150), s.missedCalls.last().id)
        s = s.missedCallsCleared()
        assertTrue(s.missedCalls.isEmpty())
    }

    // ---- transfer ----

    private fun tr(s: TransferState, status: Int, reason: String) = Event.CallTransfer(ACC, call, s, status, reason)
    private fun tfold(events: List<Event>): CallInfo? = events.fold(AppState()) { s, e -> reduce(s, e, t0) }.calls[call]
    private fun phase(events: List<Event>): TransferPhase? = tfold(events)?.transfer?.phase

    @Test
    fun transferForwardProgressionAndStatusFollowsTheLatestEvent() {
        val base = listOf(cs(CallState.Active))
        fun with(extra: List<Event>) = base + extra
        assertNull(tfold(base)!!.transfer)
        assertEquals(TransferPhase.Requested, phase(with(listOf(tr(TransferState.Requested, 0, "")))))
        assertEquals(TransferPhase.Accepted, phase(with(listOf(tr(TransferState.Requested, 0, ""), tr(TransferState.Accepted, 202, "Accepted")))))
        val prog = tfold(with(listOf(tr(TransferState.Requested, 0, ""), tr(TransferState.Accepted, 202, ""), tr(TransferState.Progress, 100, "Trying"), tr(TransferState.Progress, 180, "Ringing"))))!!
        val t = prog.transfer!!
        assertEquals("progress repeats and the newest status wins", TransferPhase.Progress, t.phase)
        assertEquals(180, t.sipStatus)
        assertEquals("Ringing", t.reason)
        val done = tfold(with(listOf(tr(TransferState.Requested, 0, ""), tr(TransferState.Accepted, 0, ""), tr(TransferState.Progress, 180, ""), tr(TransferState.Succeeded, 200, "OK"))))!!
        assertEquals(TransferPhase.Succeeded, done.transfer!!.phase)
        assertEquals("the core ends our leg later with its own call state event", CallState.Active, done.state)
    }

    @Test
    fun transferAcceptedMayBeSkippedAndStatesNeverMoveBackwards() {
        val a = cs(CallState.Active)
        assertEquals(TransferPhase.Progress, phase(listOf(a, tr(TransferState.Requested, 0, ""), tr(TransferState.Progress, 100, ""))))
        assertEquals(TransferPhase.Succeeded, phase(listOf(a, tr(TransferState.Requested, 0, ""), tr(TransferState.Succeeded, 200, ""))))
        assertEquals("a missing REQUESTED does not lose the transfer", TransferPhase.Progress, phase(listOf(a, tr(TransferState.Progress, 180, ""))))
        assertEquals(TransferPhase.Progress, phase(listOf(a, tr(TransferState.Progress, 180, ""), tr(TransferState.Accepted, 202, ""))))
        assertEquals(TransferPhase.Progress, phase(listOf(a, tr(TransferState.Progress, 180, ""), tr(TransferState.Requested, 0, ""))))
        assertEquals(TransferPhase.Accepted, phase(listOf(a, tr(TransferState.Accepted, 0, ""), tr(TransferState.Requested, 0, ""))))
        assertEquals(180, tfold(listOf(a, tr(TransferState.Progress, 180, ""), tr(TransferState.Accepted, 202, "")))!!.transfer!!.sipStatus)
        assertEquals("duplicates are idempotent", TransferPhase.Requested, phase(listOf(a, tr(TransferState.Requested, 0, ""), tr(TransferState.Requested, 0, ""))))
    }

    @Test
    fun transferSucceededIsFinal() {
        val base = listOf(cs(CallState.Active), tr(TransferState.Requested, 0, ""), tr(TransferState.Succeeded, 200, ""))
        for (later in listOf(tr(TransferState.Failed, 603, ""), tr(TransferState.Progress, 180, ""), tr(TransferState.Requested, 0, ""), tr(TransferState.Accepted, 0, ""))) {
            assertEquals(TransferPhase.Succeeded, phase(base + later))
        }
    }

    @Test
    fun transferFailedIsFinalUntilANewTransferStarts() {
        val failed = listOf(cs(CallState.Active), tr(TransferState.Requested, 0, ""), tr(TransferState.Accepted, 202, ""), tr(TransferState.Failed, 486, "Busy Here"))
        val f = tfold(failed)!!
        val t = f.transfer!!
        assertEquals(TransferPhase.Failed, t.phase)
        assertEquals(486, t.sipStatus)
        assertEquals("Busy Here", t.reason)
        assertEquals("a failed transfer leaves the call as it was", CallState.Active, f.state)
        for (stray in listOf(tr(TransferState.Progress, 180, ""), tr(TransferState.Succeeded, 200, ""), tr(TransferState.Accepted, 202, ""))) {
            assertEquals("stray events after a failure are ignored", TransferPhase.Failed, phase(failed + stray))
        }
        var s = failed.fold(AppState()) { st, e -> reduce(st, e, t0) }
        s = s.transferMessageDismissed(call)
        assertTrue(s.calls[call]!!.transfer!!.messageDismissed)
        s = reduce(s, tr(TransferState.Requested, 0, ""), t0)
        val t2 = s.calls[call]!!.transfer!!
        assertEquals(TransferPhase.Requested, t2.phase)
        assertFalse("a retry starts over and resets the dismissed flag", t2.messageDismissed)
        s = reduce(s, tr(TransferState.Succeeded, 200, ""), t0)
        assertEquals(TransferPhase.Succeeded, s.calls[call]!!.transfer!!.phase)
    }

    // Core: "our call ends before a final status: FAILED with sip_status 0 right before ENDED".
    @Test
    fun transferFailedRightBeforeEndedAndNothingAfterEnded() {
        val ended = tfold(listOf(cs(CallState.Active), tr(TransferState.Requested, 0, ""), tr(TransferState.Failed, 0, "call ended"), cs(CallState.Ended)))!!
        val t = ended.transfer!!
        assertEquals(CallState.Ended, ended.state)
        assertEquals("a reported failure stays a failure", TransferPhase.Failed, t.phase)
        assertEquals(0, t.sipStatus)
        assertNull("nothing counts after ENDED", tfold(listOf(cs(CallState.Active), cs(CallState.Ended), tr(TransferState.Requested, 0, "")))!!.transfer)
    }

    // After ACCEPTED/PROGRESS the call simply ENDS: the outcome is unknown, never "failed".
    @Test
    fun transferOutcomeUnknownWhenTheCallEndsAfterAcceptedOrProgress() {
        val mids = listOf(
            listOf(tr(TransferState.Requested, 0, ""), tr(TransferState.Accepted, 202, "Accepted")),
            listOf(tr(TransferState.Requested, 0, ""), tr(TransferState.Accepted, 202, ""), tr(TransferState.Progress, 180, "Ringing")),
            listOf(tr(TransferState.Progress, 100, "")),
        )
        for (mid in mids) {
            val evs = listOf(cs(CallState.Active)) + mid + csFull(call, CallState.Ended, CallDirection.Outgoing, "sip:600@x", 200, "Normal call clearing")
            val c = tfold(evs)!!
            val t = c.transfer!!
            assertEquals("$evs", TransferPhase.OutcomeUnknown, t.phase)
            assertFalse(t.isInProgress)
            val card = CallCardPresentation.make(c, null)
            assertEquals("not 'Failed', not 'Transferred'", "Call ended", card.state.text)
            val tp = card.transfer!!
            assertTrue(tp.text, !tp.text.lowercase().contains("fail") && !tp.text.contains("Transferring"))
            for (later in listOf(tr(TransferState.Failed, 603, ""), tr(TransferState.Succeeded, 200, ""), tr(TransferState.Requested, 0, ""))) {
                assertEquals(TransferPhase.OutcomeUnknown, phase(evs + later))
            }
        }
        val ok = tfold(listOf(cs(CallState.Active), tr(TransferState.Requested, 0, ""), tr(TransferState.Succeeded, 200, ""), cs(CallState.Ended)))!!
        assertEquals(TransferPhase.Succeeded, ok.transfer!!.phase)
        val plain = tfold(listOf(cs(CallState.Active), cs(CallState.Ended)))!!
        assertNull("no transfer was started: nothing to report", plain.transfer)
    }

    @Test
    fun successThenEndedGivesTransferredPresentation() {
        val c = tfold(listOf(cs(CallState.Active), tr(TransferState.Requested, 0, ""), tr(TransferState.Succeeded, 200, ""), csFull(call, CallState.Ended, CallDirection.Outgoing, "sip:600@x", 200, "Normal call clearing")))!!
        assertEquals("Transferred", CallCardPresentation.make(c, null).state.text)
        val plain = tfold(listOf(cs(CallState.Active), csFull(call, CallState.Ended, CallDirection.Outgoing, "sip:600@x", 200, "")))!!
        assertEquals("Call ended", CallCardPresentation.make(plain, null).state.text)
    }

    @Test
    fun ignoredNonTransferValuesAndUnknownCallCreatesEntry() {
        assertNull(tfold(listOf(cs(CallState.Active), tr(TransferState.NotATransfer, 0, "")))!!.transfer)
        assertNull(tfold(listOf(cs(CallState.Active), tr(TransferState.Unknown(42), 0, "")))!!.transfer)
        assertEquals(TransferPhase.Requested, phase(listOf(tr(TransferState.Requested, 0, ""))))
    }

    // ---- audio state ----

    @Test
    fun audioStateIsFoldedAndIsIdempotent() {
        fun ev(s: AudioState, r: String) = Event.AudioStateChanged(s, r)
        val s = reduce(AppState(), ev(AudioState.Opening, ""), t0)
        assertEquals(AudioStatus.Opening, s.audio)
        assertSame(s, reduce(s, ev(AudioState.Opening, ""), t0))
        val f = reduce(s, ev(AudioState.Failed, "no microphone"), t0)
        assertEquals(AudioStatus.Failed("no microphone"), f.audio)
        assertEquals(AudioStatus.Open, reduce(f, ev(AudioState.Open, ""), t0).audio)
        assertEquals(AudioStatus.Idle, reduce(f, ev(AudioState.Closed, ""), t0).audio)
        val w = reduce(f, ev(AudioState.WaitingForSession, ""), t0)
        assertEquals(AudioStatus.WaitingForSession, w.audio)
        assertSame(w, reduce(w, ev(AudioState.WaitingForSession, ""), t0))
        assertEquals("the audio state never touches calls", s.calls, f.calls)
        assertSame(s, reduce(s, ev(AudioState.NotAnAudioState, ""), t0))
        assertSame(s, reduce(s, ev(AudioState.Unknown(42), ""), t0))
    }

    @Test
    fun accountIdsAreOrdered() {
        var s = AppState()
        for (id in listOf(3, 1, 2)) s = reduce(s, Event.Registration(AccountId(id), RegistrationState.InProgress, 0, ""), t0)
        assertEquals(listOf(1, 2, 3), s.accountList.map { it.id.raw })
    }
}
