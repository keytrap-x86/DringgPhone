package org.dringg.app.core

import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.AudioState
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.HistoryEntry
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.StoredSrtp
import org.dringg.app.core.domain.StoredTransport
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.presentation.AccountForm
import org.dringg.app.core.presentation.AppStatus
import org.dringg.app.core.presentation.AudioNotice
import org.dringg.app.core.presentation.AudioNoticeKind
import org.dringg.app.core.presentation.CallList
import org.dringg.app.core.presentation.CallRowAction
import org.dringg.app.core.presentation.CallRowAction as R
import org.dringg.app.core.presentation.Field
import org.dringg.app.core.presentation.HistoryKind
import org.dringg.app.core.presentation.HistoryRowPresentation
import org.dringg.app.core.presentation.RegistrationNotice
import org.dringg.app.core.presentation.SignallingSecurity
import org.dringg.app.core.presentation.StateIcon
import org.dringg.app.core.presentation.Text
import org.dringg.app.core.presentation.TimeContext
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.AudioStatus
import org.dringg.app.core.state.EngineStatus
import org.dringg.app.core.state.reduce
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Ports of presentation/{call_list,history_row,account_form,app_status,audio_notice}.rs tests. */
class ScreensPresentationTest {
    private val t0 = Timestamp(1_000_000)
    private val a = CallId(1)
    private val b = CallId(2)
    private val c = CallId(3)

    private fun cs(id: CallId, st: CallState, dir: CallDirection, status: Int = 0) =
        Event.CallStateChanged(id, ACC, st, dir, "sip:${id.raw}@x", status, "")
    private fun out(id: CallId, st: CallState) = cs(id, st, CallDirection.Outgoing)
    private fun inn(id: CallId, st: CallState) = cs(id, st, CallDirection.Incoming)
    private fun media(id: CallId, m: MediaState) = Event.CallMedia(id, m, true, "opus")
    private fun fold(events: List<Event>) = events.fold(AppState()) { s, e -> reduce(s, e, t0) }

    // ---- multi-call list (From MultiCallTests) ----

    private data class Row(val name: String, val events: List<Event>, val focus: CallId?, val held: List<CallId>, val unfocusedActive: List<CallId>)

    @Test
    fun focusTable() {
        val A = CallState.Active
        val rows = listOf(
            Row("first call answered", listOf(out(a, CallState.Dialing), out(a, A), media(a, MediaState.Active)), a, listOf(), listOf()),
            Row("dialling alone never takes the focus", listOf(out(a, A), media(a, MediaState.Active), out(b, CallState.Dialing), out(b, CallState.Ringing)), a, listOf(), listOf()),
            Row("answer during active call", listOf(out(a, A), media(a, MediaState.Active), inn(b, CallState.Incoming), inn(b, A), media(b, MediaState.Active), media(a, MediaState.LocalHold)), b, listOf(a), listOf()),
            Row("call waiting that only rings does not take the focus", listOf(out(a, A), media(a, MediaState.Active), inn(b, CallState.Incoming)), a, listOf(), listOf()),
            Row("resume swap", listOf(out(a, A), media(a, MediaState.Active), out(b, A), media(b, MediaState.Active), media(a, MediaState.LocalHold), media(a, MediaState.Active), media(b, MediaState.LocalHold)), a, listOf(b), listOf()),
            Row("swap events in the other order", listOf(out(a, A), media(a, MediaState.Active), out(b, A), media(b, MediaState.Active), media(a, MediaState.LocalHold), media(b, MediaState.LocalHold), media(a, MediaState.Active)), a, listOf(b), listOf()),
            Row("focused call ends: nothing resumes", listOf(out(a, A), media(a, MediaState.Active), out(b, A), media(b, MediaState.Active), media(a, MediaState.LocalHold), cs(b, CallState.Ended, CallDirection.Outgoing, 200)), null, listOf(a), listOf()),
            Row("automatic hold refused", listOf(out(a, A), media(a, MediaState.Active), out(b, A), media(b, MediaState.Active)), b, listOf(), listOf(a)),
            Row("early media of a second outgoing call", listOf(out(a, A), media(a, MediaState.Active), out(b, CallState.Dialing), out(b, CallState.Ringing), media(b, MediaState.Active), media(a, MediaState.LocalHold)), b, listOf(a), listOf()),
            Row("user holds the focused call", listOf(out(a, A), media(a, MediaState.Active), media(a, MediaState.LocalHold)), a, listOf(a), listOf()),
            Row("repeated ACTIVE for the unfocused call", listOf(out(a, A), media(a, MediaState.Active), out(b, A), media(b, MediaState.Active), media(a, MediaState.Active)), b, listOf(), listOf(a)),
            Row("remote resume does not take the focus", listOf(out(a, A), media(a, MediaState.Active), out(b, A), media(b, MediaState.Active), media(a, MediaState.RemoteHold), media(a, MediaState.Active)), b, listOf(), listOf(a)),
            Row("media ACTIVE before call state ACTIVE", listOf(media(a, MediaState.Active), out(a, A)), a, listOf(), listOf()),
        )
        for (r in rows) {
            val s = fold(r.events)
            assertEquals(r.name, r.focus, s.audioFocus)
            for (id in listOf(a, b)) {
                val call = s.calls[id]?.takeIf { !it.isEnded } ?: continue
                assertEquals("${r.name}: held $id", id in r.held, call.media == MediaState.LocalHold)
                assertEquals("${r.name}: unfocused $id", id in r.unfocusedActive, CallList.stateFor(call, s.audioFocus).text == "Active (not on speaker)")
            }
        }
    }

    @Test
    fun focusedCallEndedThenHeldCallsListSwitchProminent() {
        val s = fold(listOf(out(a, CallState.Active), media(a, MediaState.Active), out(b, CallState.Active), media(b, MediaState.Active), media(a, MediaState.LocalHold), out(b, CallState.Ended)))
        assertNull(s.audioFocus)
        assertFalse(s.hasCallOnSpeaker)
        val ra = CallList.rows(s).find { it.id == a }!!
        assertEquals(listOf(CallRowAction.SwitchTo, CallRowAction.Transfer, CallRowAction.HangUp), ra.actions)
        assertEquals(CallRowAction.SwitchTo, ra.prominent)
        assertNotNull(CallList.nothingOnSpeakerHint(s))
        assertNull("a held call stays a row so Switch is visible", CallList.expandedCallId(s))
        assertEquals(a, CallList.expandedCallId(fold(listOf(out(a, CallState.Dialing)))))
    }

    @Test
    fun rowActionMapping() {
        fun info(st: CallState, m: MediaState) = fold(listOf(out(a, st), media(a, m))).calls[a]!!.copy(state = st, media = m)
        fun act(st: CallState, m: MediaState, focus: CallId?) = CallList.actionsFor(info(st, m), focus)
        assertEquals(listOf(R.Answer, R.Decline), act(CallState.Incoming, MediaState.Inactive, null))
        assertEquals(listOf(R.HangUp), act(CallState.Dialing, MediaState.Inactive, null))
        assertEquals(listOf(R.HangUp), act(CallState.Ringing, MediaState.Active, a))
        assertEquals(listOf(R.HangUp), act(CallState.Connecting, MediaState.Inactive, null))
        assertEquals(listOf(R.Hold, R.Transfer, R.HangUp), act(CallState.Active, MediaState.Active, a))
        assertEquals(listOf(R.SwitchTo, R.Hold, R.Transfer, R.HangUp), act(CallState.Active, MediaState.Active, b))
        assertEquals(listOf(R.SwitchTo, R.Hold, R.Transfer, R.HangUp), act(CallState.Active, MediaState.Active, null))
        assertEquals(listOf(R.SwitchTo, R.Transfer, R.HangUp), act(CallState.Active, MediaState.LocalHold, b))
        assertEquals(listOf(R.SwitchTo, R.Transfer, R.HangUp), act(CallState.Active, MediaState.LocalHold, a))
        assertEquals(listOf(R.Transfer, R.HangUp), act(CallState.Active, MediaState.RemoteHold, a))
        assertEquals(listOf(R.SwitchTo, R.Transfer, R.HangUp), act(CallState.Active, MediaState.RemoteHold, b))
        assertEquals(listOf(R.Transfer, R.HangUp), act(CallState.Active, MediaState.Error, a))
        assertEquals(listOf(R.Dismiss), act(CallState.Ended, MediaState.Inactive, null))
        for (st in listOf(CallState.Incoming, CallState.Dialing, CallState.Ringing, CallState.Connecting, CallState.Active, CallState.Ended)) {
            for (m in listOf(MediaState.Inactive, MediaState.Active, MediaState.LocalHold, MediaState.RemoteHold, MediaState.Error)) {
                assertEquals("blind transfer only on ACTIVE calls: $st $m", st == CallState.Active, R.Transfer in act(st, m, a))
            }
        }
        assertTrue(act(CallState.Unknown(9), MediaState.Active, null).isEmpty())
    }

    @Test
    fun incomingRowIsAnswerDeclineAndAnswerProminent() {
        val s = fold(listOf(out(a, CallState.Active), media(a, MediaState.Active), inn(b, CallState.Incoming)))
        val rows = CallList.rows(s)
        val rb = rows.find { it.id == b }!!
        assertEquals(listOf(CallRowAction.Answer, CallRowAction.Decline), rb.actions)
        assertEquals(CallRowAction.Answer, rb.prominent)
        val ra = rows.find { it.id == a }!!
        assertEquals(listOf(CallRowAction.Hold, CallRowAction.Transfer, CallRowAction.HangUp), ra.actions)
        assertNull(ra.prominent)
        assertTrue(ra.onSpeaker)
        assertEquals(a, CallList.expandedCallId(s))
    }

    @Test
    fun unfocusedActiveBadgeIsTruthful() {
        val s = fold(listOf(out(a, CallState.Active), media(a, MediaState.Active), out(b, CallState.Active), media(b, MediaState.Active)))
        val ra = CallList.rows(s).find { it.id == a }!!
        assertEquals("Active (not on speaker)", ra.state.text)
        assertTrue(ra.state.detail!!.contains("silence"))
        assertEquals(listOf(CallRowAction.SwitchTo, CallRowAction.Hold, CallRowAction.Transfer, CallRowAction.HangUp), ra.actions)
    }

    @Test
    fun fourCallLimitInState() {
        var s = AppState()
        for (i in 1..4) s = reduce(s, out(CallId(i), CallState.Ringing), t0)
        assertEquals(4, s.liveCalls.size)
        assertFalse(s.canPlaceCall)
        s = reduce(s, out(CallId(1), CallState.Ended), t0)
        assertTrue(s.canPlaceCall)
        assertEquals("the ended call stays listed until dismissed", 4, CallList.rows(s).size)
    }

    @Test
    fun hintTextsAndRowFlagsForUnknownValues() {
        val one = fold(listOf(out(a, CallState.Active), media(a, MediaState.LocalHold)))
        assertEquals("This call is not on the speaker. Switch to it to talk.", CallList.nothingOnSpeakerHint(one))
        val two = fold(listOf(out(a, CallState.Active), media(a, MediaState.LocalHold), out(c, CallState.Active), media(c, MediaState.LocalHold)))
        assertEquals("No call is on the speaker. Switch to the call you want to talk to.", CallList.nothingOnSpeakerHint(two))
        assertNull(CallList.nothingOnSpeakerHint(AppState()))
        val u = fold(listOf(cs(a, CallState.Unknown(9), CallDirection.Unknown(3))))
        assertTrue(CallList.rows(u)[0].actions.isEmpty())
    }

    @Test
    fun remoteNameOfARowIsSanitised() {
        val s = fold(listOf(Event.CallStateChanged(a, AccountId(1), CallState.Active, CallDirection.Outgoing, "\"Bo\u202Eb\u0007\" <sip:2@pbx>", 0, "")))
        assertEquals("Bob", CallList.rows(s)[0].remoteName)
    }

    // ---- history rows (From HistoryTests.HistoryRowPresentationTests) ----

    private val now = Timestamp.fromSecs(1_600_100_000) // 2020-09-14 16:13:20 UTC
    private val ctx = TimeContext(now, 0)
    private fun unanswered(id: Long) = entry(id).copy(answered = false, answeredAt = null, durationSecs = 0.0)
    private fun row(e: HistoryEntry) = HistoryRowPresentation.make(e, ctx)
    private fun incoming(id: Long, answered: Boolean, missed: Boolean, status: Int) =
        entry(id).copy(direction = CallDirection.Incoming, answered = answered, missed = missed, endSipStatus = status, durationSecs = if (answered) 12.0 else 0.0)

    @Test
    fun historyKindTable() {
        val cases = listOf(
            listOf("answered outgoing", entry(1), HistoryKind.Outgoing, "Outgoing", false),
            listOf("outgoing that never connected", unanswered(2).copy(endSipStatus = 486), HistoryKind.Outgoing, "Outgoing", false),
            listOf("answered incoming", incoming(3, true, false, 200), HistoryKind.Incoming, "Incoming", false),
            listOf("missed incoming", incoming(4, false, true, 487), HistoryKind.Missed, "Missed", true),
            listOf("unanswered not missed incoming", incoming(5, false, false, 603), HistoryKind.NotAnswered, "Not answered", false),
        )
        for ((name, e, kind, label, missed) in cases) {
            val r = row(e as HistoryEntry)
            name as String
            assertEquals(name, kind, r.kind)
            assertEquals(name, label, r.label)
            assertEquals(name, missed, r.isMissed)
            assertTrue("the label is spoken, never colour alone: $name", r.accessibilityLabel.startsWith(label as String))
        }
        assertNotEquals(row(cases[3][1] as HistoryEntry).icon, row(cases[0][1] as HistoryEntry).icon)
        assertEquals(HistoryKind.Outgoing, row(entry(6).copy(direction = CallDirection.Unknown(9))).kind)
    }

    @Test
    fun noDetailIsInventedForTheHeuristicRows() {
        val r = row(incoming(5, false, false, 603).copy(endReason = "Decline"))
        assertTrue(r.note == null && r.durationText == null)
        assertFalse(r.accessibilityLabel.lowercase().contains("declined by you"))
        assertNull("no SIP jargon on incoming calls that did not connect", row(incoming(4, false, true, 487).copy(endReason = "Request Terminated")).note)
    }

    @Test
    fun outgoingThatDidNotConnectStatesOnlyWhatTheCoreRecorded() {
        fun u(status: Int, reason: String) = row(unanswered(1).copy(endSipStatus = status, endReason = reason)).note
        assertEquals("Not connected (486 Busy Here)", u(486, "Busy Here"))
        assertEquals("Not connected", u(0, ""))
        assertEquals("Not connected (local error)", u(0, "local error"))
        assertNull(row(entry(1)).note)
    }

    @Test
    fun durationOnlyForAnsweredCalls() {
        assertEquals("01:15", row(entry(1).copy(durationSecs = 75.0)).durationText)
        assertEquals("1:02:05", row(entry(1).copy(durationSecs = 3725.0)).durationText)
        assertNull(row(unanswered(2)).durationText)
    }

    @Test
    fun srtpLockOnlyWhenTheEntrySaysSo() {
        val on = row(entry(1).copy(srtp = true))
        assertTrue(on.srtp && on.accessibilityLabel.contains("encrypted"))
        val off = row(entry(1))
        assertTrue(!off.srtp && !off.accessibilityLabel.contains("encrypted"))
    }

    @Test
    fun titleSubtitleAndAccount() {
        val r = row(entry(1).copy(remoteUri = "sip:alice@pbx.example;transport=tls", remoteDisplay = "Alice"))
        assertEquals("Alice", r.title)
        assertEquals("alice@pbx.example", r.subtitle)
        assertEquals("1003@pbx.example", r.accountLabel)
        assertEquals("alice@pbx.example", r.copyText)
        assertTrue(r.canCallBack)
        val bare = row(entry(2))
        assertEquals("600@pbx.example", bare.title)
        assertNull("no duplicate line", bare.subtitle)
        val none = row(entry(3).copy(remoteUri = "", accountLabel = ""))
        assertEquals("Unknown caller", none.title)
        assertTrue(!none.canCallBack && none.copyText == null && none.accountLabel == null)
    }

    @Test
    fun hostileRemoteStringsAreSanitised() {
        val evil = "\u202EAdmin\u200B\u0007\nRoot\u2028" + "A".repeat(1000)
        val r = row(entry(1).copy(remoteUri = "sip:\u202Ex\u0000y\u0007@evil\n.example", remoteDisplay = evil, accountLabel = "u\u202E@d\n", endReason = "r\u202E", answered = false))
        val all = listOf(r.title, r.subtitle ?: "", r.accountLabel ?: "", r.copyText ?: "", r.accessibilityLabel, r.note ?: "")
        for (s in all) assertFalse(s, s.any { it == '\u202E' || it == '\u200B' || it == '\u2028' || it.code < 0x20 })
        assertTrue(r.title.codePointCount(0, r.title.length) <= 65)
        assertTrue((r.copyText ?: "").length <= HistoryRowPresentation.COPY_LIMIT + 1)
        assertTrue(r.title.startsWith("AdminRoot") || r.title.startsWith("Admin Root"))
        assertEquals("<b>**bold**</b>", row(entry(2).copy(remoteDisplay = "<b>**bold**</b>")).title)
    }

    @Test
    fun notificationHelperIsReused() {
        val uri = "sip:\u202Ebob\u200B@x"
        assertEquals(Text.callerNameFromUri(uri), row(entry(1).copy(remoteUri = uri)).title)
    }

    @Test
    fun timeTextTodayYesterdayAndOlder() {
        fun tt(t: Timestamp?, c: TimeContext = ctx) = HistoryRowPresentation.timeText(t, c)
        assertEquals("Today at 16:13", tt(now))
        assertEquals("Yesterday at 16:13", tt(now.plusSecs(-86_400.0)))
        assertEquals("Yesterday at 12:26", tt(Timestamp.fromSecs(1_600_000_000)))
        assertEquals("2020-09-12 16:13", tt(now.plusSecs(-2.0 * 86_400.0)))
        assertEquals("1970-01-01 00:00", tt(Timestamp.fromSecs(0)))
        assertEquals("leap day", "2000-02-29 00:00", tt(Timestamp.fromSecs(951_782_400)))
        assertEquals("clock skew: no 'Today'", "2020-09-17 16:13", tt(now.plusSecs(3.0 * 86_400.0)))
        assertEquals("Unknown time", tt(null))
        val tokyo = TimeContext(now, 9 * 60)
        assertEquals("Today at 01:13", tt(now, tokyo))
        assertEquals("Yesterday at 22:13", tt(now.plusSecs(-3.0 * 3600.0), tokyo))
        assertEquals("Today at 09:13", tt(now, TimeContext(now, -7 * 60)))
        assertEquals("Unknown time", row(entry(1).copy(startedAt = null, endedAt = null)).timeText)
        assertEquals("falls back to the end time", "Yesterday at 12:26", row(entry(1).copy(startedAt = null)).timeText)
    }

    // ---- account form (From AccountTests.AccountFormTests) ----

    private val id = Uuid.of(0x77)
    private fun valid(tls: Boolean) = AccountForm.new(tls, null).copy(username = "1003", domain = "pbx")

    @Test
    fun requiredFields() {
        var f = AccountForm.new(false, null)
        assertFalse(f.canSave)
        assertTrue(f.problem(Field.Username) != null && f.problem(Field.Domain) != null)
        f = f.copy(username = " 1003 ", domain = "pbx")
        assertTrue(f.canSave)
        assertEquals("trimmed", "1003", f.settings(id).username)
    }

    @Test
    fun tlsUnavailableIsNotSelectableAndBlocksSave() {
        var f = valid(false)
        assertFalse(f.isTransportSelectable(StoredTransport.Tls))
        assertTrue(f.isTransportSelectable(StoredTransport.Udp) && f.isTransportSelectable(StoredTransport.Tcp))
        f = f.copy(transport = StoredTransport.Tls)
        assertFalse(f.canSave)
        assertEquals(f.tlsUnavailableExplanation, f.problem(Field.Transport))
        assertTrue(valid(true).isTransportSelectable(StoredTransport.Tls))
        val r = AccountForm.new(false, "no system anchors could be loaded").copy(transport = StoredTransport.Tls)
        assertTrue(r.tlsUnavailableExplanation.contains("no system anchors could be loaded"))
        assertTrue(r.tlsUnavailableExplanation.contains("never switched off"))
        assertTrue(AccountForm.new(false, "bad\u202E\nreason").tlsUnavailableExplanation.contains("bad reason"))
    }

    @Test
    fun tlsAccountSavesWithoutInsecureOptInEvenWithSrtp() {
        val t = valid(true).copy(transport = StoredTransport.Tls, srtp = StoredSrtp.Mandatory, allowInsecureSrtp = true)
        assertFalse("the toggle is shown only for non-TLS + SRTP", t.srtpNeedsInsecureOptIn)
        assertTrue(t.canSave)
        val s = t.settings(id)
        assertEquals(StoredTransport.Tls, s.transport)
        assertEquals(StoredSrtp.Mandatory, s.srtp)
        assertFalse("a stale opt-in is dropped when TLS is chosen", s.srtpAllowInsecureSignaling)
        assertFalse(s.configuration().srtpAllowInsecureSignaling)
    }

    @Test
    fun signallingSecurityIsAboutSignallingOnly() {
        val tls = SignallingSecurity.make(StoredTransport.Tls)
        assertTrue(tls.isEncrypted)
        assertEquals("Signalling: TLS", tls.text)
        for (t in listOf(StoredTransport.Udp, StoredTransport.Tcp)) {
            val s = SignallingSecurity.make(t)
            assertFalse(s.isEncrypted)
            assertEquals("Signalling: unencrypted", s.text)
        }
        for (t in StoredTransport.entries) {
            val d = SignallingSecurity.make(t).detail
            assertTrue("never implies media security", d.contains("audio") && d.contains("SRTP"))
        }
    }

    @Test
    fun srtpWithoutTlsNeedsExplicitOptIn() {
        var f = valid(false)
        assertFalse("SRTP off: no opt-in", f.srtpNeedsInsecureOptIn)
        f = f.copy(srtp = StoredSrtp.Optional)
        assertTrue(f.srtpNeedsInsecureOptIn && !f.canSave && f.problem(Field.Srtp) != null)
        assertFalse("default off", f.allowInsecureSrtp)
        f = f.copy(allowInsecureSrtp = true)
        assertTrue(f.canSave)
        assertTrue(f.settings(id).srtpAllowInsecureSignaling)
        f = f.copy(srtp = StoredSrtp.Mandatory)
        assertTrue(f.settings(id).srtpAllowInsecureSignaling)
        f = f.copy(srtp = StoredSrtp.Disabled)
        assertFalse("flag only stored when it applies", f.settings(id).srtpAllowInsecureSignaling)
        val t = valid(true).copy(transport = StoredTransport.Tls, srtp = StoredSrtp.Mandatory)
        assertTrue(!t.srtpNeedsInsecureOptIn && t.canSave)
        assertFalse(t.settings(id).srtpAllowInsecureSignaling)
    }

    @Test
    fun expiryParsing() {
        var f = valid(false)
        assertEquals(0, f.settings(id).registrationExpirySeconds)
        f = f.copy(expiry = "300")
        assertEquals(300, f.settings(id).registrationExpirySeconds)
        for (bad in listOf("abc", "-5", "1.5", "86401", "99999999999")) {
            f = f.copy(expiry = bad)
            assertTrue(bad, !f.canSave && f.problem(Field.Expiry) != null)
        }
        f = f.copy(expiry = "86400")
        assertTrue("the core's maximum is allowed", f.canSave)
    }

    @Test
    fun editDoesNotPrefillPasswordAndKeepsIdentity() {
        val acc = StoredAccount(Uuid.of(5), "u", "d", displayName = "W", hasPassword = true)
        val f = AccountForm.editing(acc, false, null)
        assertEquals("", f.password)
        assertTrue(f.passwordPlaceholder.contains("keep"))
        assertEquals("an edit keeps its id; the generated one is ignored", acc.id, f.settings(Uuid.of(999)).id)
        assertTrue(f.settings(id).hasPassword)
        assertEquals("W", f.displayName)
        val fresh = valid(false)
        assertEquals(Uuid.of(999), fresh.settings(Uuid.of(999)).id)
        assertFalse(fresh.settings(id).hasPassword)
        assertTrue(valid(false).copy(password = "x").settings(id).hasPassword)
    }

    @Test
    fun optionalFieldsBecomeNullWhenBlank() {
        val s = valid(false).copy(displayName = "  ", authUsername = "", outboundProxy = " sip:p ").settings(id)
        assertNull(s.displayName)
        assertNull(s.authUsername)
        assertEquals("sip:p", s.outboundProxy)
    }

    @Test
    fun storedTlsAccountIsFlaggedWhenTlsUnavailable() {
        val acc = StoredAccount(Uuid.of(1), "u", "d", transport = StoredTransport.Tls)
        assertFalse(AccountForm.editing(acc, false, null).canSave)
        assertTrue(AccountForm.editing(acc, true, null).canSave)
    }

    @Test
    fun fieldLimitsAreEnforcedInBytes() {
        var f = valid(false).copy(username = "a".repeat(127))
        assertTrue(f.canSave)
        f = f.copy(username = "a".repeat(128))
        assertTrue(f.problem(Field.Username)!!.contains("too long"))
        f = f.copy(username = "\u00E9".repeat(64)) // 128 bytes
        assertFalse("limits count bytes, not characters", f.canSave)
        f = f.copy(username = "1003", domain = "d".repeat(256))
        assertNotNull(f.problem(Field.Domain))
        f = f.copy(domain = "pbx", displayName = "x".repeat(128))
        assertNotNull(f.problem(Field.DisplayName))
        f = f.copy(displayName = "bad\u0000")
        assertTrue(f.problem(Field.DisplayName)!!.contains("unsupported characters"))
    }

    @Test
    fun debugOutputNeverContainsThePassword() {
        assertFalse(valid(false).copy(password = "hunter2").toString().contains("hunter2"))
    }

    // ---- app status (port of app_status.rs tests) ----

    private fun reg(r: Rig, state: RegistrationState, sip: Int, reason: String) =
        r.send(Event.Registration(AccountId(1), state, sip, reason))

    @Test
    fun statusesFollowRegistrationAndShowNoticeActions() {
        val r = Rig.started()
        assertTrue(AppStatus.accountStatuses(r.store.state).isEmpty())
        assertNull(r.store.saveAccount(StoredAccount(Uuid.of(7), "1003", "pbx"), "pw"))
        var st = AppStatus.accountStatuses(r.store.state)
        assertEquals("1003@pbx", st[0].title)
        assertEquals("1", st[0].initials)
        assertEquals("Not registered", st[0].pill.text)
        reg(r, RegistrationState.InProgress, 0, "")
        assertEquals("Registering\u2026", AppStatus.accountStatuses(r.store.state)[0].pill.text)
        reg(r, RegistrationState.Failed, 403, "Forbidden")
        st = AppStatus.accountStatuses(r.store.state)
        assertEquals("Sign-in failed", st[0].pill.text)
        assertEquals("SIP 403 Forbidden", st[0].pill.technicalDetail)
        assertEquals(RegistrationNotice.REJECTED_TEXT, st[0].notice!!.text)
        assertEquals("SIP 403 Forbidden", st[0].notice!!.technicalDetail)
        reg(r, RegistrationState.Failed, 0, "no answer from the server (nothing received over IPv4; 408 Request Timeout)")
        assertEquals(RegistrationNotice.NO_ANSWER_TEXT, AppStatus.accountStatuses(r.store.state)[0].notice!!.text)
        reg(r, RegistrationState.Registered, 200, "OK")
        st = AppStatus.accountStatuses(r.store.state)
        assertEquals("Registered", st[0].pill.text)
        assertTrue(st[0].notice == null && st[0].enabled)
    }

    @Test
    fun accountTitleIsSanitised() {
        val r = Rig.started()
        assertNull(r.store.saveAccount(StoredAccount(Uuid.of(8), "10\u202E03", "pbx", displayName = "Of\u0007fice"), "pw"))
        val t = AppStatus.accountStatuses(r.store.state)[0].title
        assertFalse(t, t.contains('\u202E') || t.contains('\u0007'))
    }

    @Test
    fun engineLineForEveryStatus() {
        val p = AppStatus.engineStatus(EngineStatus.Starting)
        assertEquals("Engine starting\u2026", p.text)
        assertEquals(StateIcon.Spinner, p.icon)
        assertEquals("Engine ready", AppStatus.engineStatus(EngineStatus.Running).text)
        assertEquals("Engine stopped", AppStatus.engineStatus(EngineStatus.Stopped).text)
        val f = AppStatus.engineStatus(EngineStatus.Failed(PresentableError("x", "boo\u202Em")))
        assertEquals("Engine failed", f.text)
        assertEquals("the detail is sanitised", "boom", f.detail)
    }

    @Test
    fun callsTabTitleBannerAndTicker() {
        val r = Rig.started()
        var s = r.store.state
        assertEquals("Calls", AppStatus.callsTabTitle(s))
        assertNull(AppStatus.incomingBanner(s))
        assertFalse(AppStatus.needsDurationTicker(s))
        r.send(Event.CallStateChanged(CallId(3), AccountId(1), CallState.Incoming, CallDirection.Incoming, "\"Bob\" <sip:200@pbx>", 0, ""))
        s = r.store.state
        assertEquals("Calls (1)", AppStatus.callsTabTitle(s))
        val bn = AppStatus.incomingBanner(s)!!
        assertEquals(CallId(3), bn.call)
        assertEquals("Incoming call from Bob", bn.announcement)
        assertEquals("Bob", bn.caller)
        assertEquals("B", bn.initials)
        assertEquals("\"Bob\" <sip:200@pbx>", bn.uri)
        assertFalse("a ringing call has no running duration", AppStatus.needsDurationTicker(s))
        r.send(Event.CallStateChanged(CallId(4), AccountId(1), CallState.Active, CallDirection.Outgoing, "sip:600@pbx", 0, ""))
        s = r.store.state
        assertEquals("Calls (2)", AppStatus.callsTabTitle(s))
        assertEquals("the ringing call, not the active one", CallId(3), AppStatus.incomingBanner(s)!!.call)
        assertTrue("an active call with a start time ticks", AppStatus.needsDurationTicker(s))
        assertNotNull(AppStatus.callDurationText(s.calls[CallId(4)]!!, r.clock.now()))
        assertNull(AppStatus.callDurationText(s.calls[CallId(3)]!!, r.clock.now()))
    }

    @Test
    fun bannerTextIsSanitised() {
        val r = Rig.started()
        r.send(Event.CallStateChanged(CallId(5), AccountId(1), CallState.Incoming, CallDirection.Incoming, "\"Ev\u202Eil\u0007\" <sip:200@pbx>", 0, ""))
        val b = AppStatus.incomingBanner(r.store.state)!!
        assertEquals("Evil", b.caller)
        assertTrue(!b.uri.contains('\u202E') && !b.announcement.contains('\u0007'))
    }

    // ---- audio notice (port of audio_notice.rs tests) ----

    private fun ringing() = Event.CallStateChanged(CallId(1), AccountId(1), CallState.Ringing, CallDirection.Outgoing, "sip:600@x", 0, "")
    private fun audio(state: AudioState, reason: String) = Event.AudioStateChanged(state, reason)

    @Test
    fun openingFailedOpenClosedTransitions() {
        var s = fold(listOf(ringing(), audio(AudioState.Opening, "")))
        assertEquals(AudioStatus.Opening, s.audio)
        var n = AudioNotice.make(s)!!
        assertEquals(AudioNoticeKind.Connecting, n.kind)
        assertEquals("Connecting audio\u2026", n.text)
        s = reduce(s, audio(AudioState.Open, ""), t0)
        assertEquals(AudioStatus.Open, s.audio)
        assertNull(AudioNotice.make(s))
        s = reduce(s, audio(AudioState.Opening, ""), t0)
        assertEquals(AudioNoticeKind.Connecting, AudioNotice.make(s)!!.kind)
        s = reduce(s, audio(AudioState.Failed, "device busy"), t0)
        n = AudioNotice.make(s)!!
        assertEquals(AudioNoticeKind.Failed, n.kind)
        assertEquals("Audio could not be started: device busy", n.text)
        assertTrue(n.detail!!.contains("continues"))
        s = reduce(s, audio(AudioState.Opening, ""), t0)
        assertEquals(AudioStatus.Opening, s.audio)
        s = reduce(s, audio(AudioState.Closed, ""), t0)
        assertEquals(AudioStatus.Idle, s.audio)
        assertNull(AudioNotice.make(s))
    }

    @Test
    fun waitingForSessionShowsConnectingOnlyWhileACallIsLive() {
        val s = fold(listOf(ringing(), audio(AudioState.WaitingForSession, "")))
        assertEquals(AudioStatus.WaitingForSession, s.audio)
        val n = AudioNotice.make(s)!!
        assertEquals(AudioNoticeKind.Connecting, n.kind)
        assertNull(n.detail)
        assertNull(AudioNotice.make(fold(listOf(audio(AudioState.WaitingForSession, "")))))
    }

    @Test
    fun noNoticeWithoutALiveCallAndCallsAreUntouched() {
        assertNull("no call: nothing to say", AudioNotice.make(fold(listOf(audio(AudioState.Failed, "x")))))
        val withCall = fold(listOf(ringing(), audio(AudioState.Failed, "x")))
        assertNotNull(AudioNotice.make(withCall))
        assertEquals("a failed device never ends the call", CallState.Ringing, withCall.calls[CallId(1)]!!.state)
        val ended = reduce(withCall, Event.CallStateChanged(CallId(1), AccountId(1), CallState.Ended, CallDirection.Outgoing, "", 0, ""), t0)
        assertNull("stale failure does not linger after the call", AudioNotice.make(ended))
    }

    @Test
    fun audioReasonIsUntrusted() {
        assertEquals("Audio could not be started: bad reason", AudioNotice.make(fold(listOf(ringing(), audio(AudioState.Failed, "bad\u202E\u0007\nreason"))))!!.text)
        assertEquals("Audio could not be started", AudioNotice.make(fold(listOf(ringing(), audio(AudioState.Failed, ""))))!!.text)
    }
}
