package org.dringg.app.core

import org.dringg.app.core.design.Colors
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.TransferPhase
import org.dringg.app.core.domain.TransferProgress
import org.dringg.app.core.platform.NetworkStatus
import org.dringg.app.core.presentation.CallCardPresentation
import org.dringg.app.core.presentation.CallPresentationInput
import org.dringg.app.core.presentation.CardAction
import org.dringg.app.core.presentation.Dial
import org.dringg.app.core.presentation.NoticeAction
import org.dringg.app.core.presentation.NoticeKind
import org.dringg.app.core.presentation.REMOTE_NAME_LIMIT
import org.dringg.app.core.presentation.RegistrationNotice
import org.dringg.app.core.presentation.Security
import org.dringg.app.core.presentation.Text
import org.dringg.app.core.presentation.TransferKind
import org.dringg.app.core.presentation.TransferPresentation
import org.dringg.app.core.presentation.callPresentation
import org.dringg.app.core.presentation.registrationPresentation
import org.dringg.app.core.state.EngineStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Ports of presentation/{text,dial,state_view,registration,call_card,transfer}.rs tests. */
class PresentationTest {
    private fun cps(s: String) = s.codePointCount(0, s.length)

    // ---- text (From NotificationTests.NotificationTextTests) ----

    @Test
    fun sanitisationTable() {
        val rows = listOf(
            Triple("plain", "Alice", "Alice"),
            Triple("control characters dropped", "Al\u0000i\u0007ce\u001B[31m", "Alice[31m"),
            Triple("newline and tab become one space", "Alice\r\n\tSmith", "Alice Smith"),
            Triple("RTL override", "\u202Egpj.exe", "gpj.exe"),
            Triple("bidi isolates and marks", "A\u2066B\u2069\u200FC\u200E", "ABC"),
            Triple("zero width", "A\u200B\u200D\uFEFFB", "AB"),
            Triple("line and paragraph separators", "A\u2028B\u2029C", "ABC"),
            Triple("private use", "A\uE000B", "AB"),
            Triple("whitespace collapsed", "   A     B   ", "A B"),
            Triple("markup stays literal text", "<b>bold</b> **x** [l](http://e)", "<b>bold</b> **x** [l](http://e)"),
            Triple("only invisible characters", "\u202E\u200B\u0007", ""),
            Triple("empty", "", ""),
        )
        for ((name, input, expected) in rows) assertEquals(name, expected, Text.sanitize(input))
        val capped = Text.sanitize("a".repeat(5_000))
        assertEquals("64 characters and an ellipsis", Text.MAX_CHARACTERS + 1, cps(capped))
        assertTrue(capped.endsWith("\u2026"))
    }

    @Test
    fun noncharactersAndNbspAndNel() {
        assertEquals("ABC", Text.sanitize("A\uFFFFB\uFDD0C"))
        assertEquals("space separators collapse to one space", "A B", Text.sanitize("A\u00A0\u3000B"))
        assertEquals("NEL is a control character", "AB", Text.sanitize("A\u0085B"))
        assertEquals("supplementary characters survive", "A\uD83D\uDE00B", Text.sanitize("A\uD83D\uDE00B"))
    }

    @Test
    fun combiningMarkFloodIsLimited() {
        val out = Text.sanitize("a" + "\u0301".repeat(100) + "b")
        assertTrue(cps(out) <= 4)
        assertTrue(out.endsWith("b"))
    }

    @Test
    fun pathologicallyLongInputIsBounded() {
        val huge = "x".repeat(5_000_000)
        assertTrue(cps(Text.sanitize(huge)) <= Text.MAX_CHARACTERS + 1)
        assertTrue(cps(Text.callerNameFromUri(huge)) <= Text.MAX_CHARACTERS + 1)
    }

    @Test
    fun callerNameFromUris() {
        assertEquals("Alice", Text.callerNameFromUri("\"Alice\" <sip:alice@example.com>"))
        assertEquals("600@pbx", Text.callerNameFromUri("sip:600@pbx;tag=1"))
        assertEquals(Text.UNKNOWN_CALLER, Text.callerNameFromUri(""))
        assertEquals(Text.UNKNOWN_CALLER, Text.callerNameFromUri("\u202E\u200B"))
        assertEquals("12345@evil", Text.callerNameFromUri("<sip:\u202E12345@evil>"))
        assertEquals("evil name", Text.callerNameFromUri("\"\u202Eevil\u0007\nname\" <sip:x@y>"))
    }

    @Test
    fun durationFormat() {
        val cases = listOf(0.0 to "00:00", 59.9 to "00:59", 61.0 to "01:01", 3599.0 to "59:59", 3600.0 to "1:00:00",
            3725.0 to "1:02:05", -4.0 to "00:00", Double.NaN to "00:00", Double.POSITIVE_INFINITY to "00:00")
        for ((t, s) in cases) assertEquals("$t", s, Text.formatDuration(t))
    }

    @Test
    fun remotePartyNames() {
        assertEquals("600@pbx", Text.remotePartyName("sip:600@pbx"))
        assertEquals("Alice", Text.remotePartyName("\"Alice\" <sip:1001@pbx>"))
        assertEquals("1001@pbx", Text.remotePartyName("<sip:1001@pbx;transport=tcp>"))
        assertEquals("Unknown", Text.remotePartyName(""))
        assertEquals("Bob@X", Text.remotePartyName("SIP:Bob@X"))
        assertEquals("x@y", Text.remotePartyName("sips:sip:x@y"))
        assertEquals("Unknown", Text.remotePartyName("<>"))
    }

    // I18N-001: accents reach the screen intact (the core now delivers UTF-8 even for a Latin-1 PBX).
    @Test
    fun accentedNamesPassThroughIntact() {
        val uri = "\"BALL Eug\u00E8ne\" <sip:612@pbx>;tag=1"
        assertEquals("BALL Eug\u00E8ne", Text.remotePartyName(uri))
        assertEquals("BALL Eug\u00E8ne", Text.callerNameFromUri(uri))
        assertEquals("BE", Text.initials("BALL Eug\u00E8ne"))
        assertEquals("\u00C9\u00C7", Text.initials("\u00C9lodie \u00C7a"))
        assertEquals("\u00C9\u00C7", Text.initials("\u00E9lodie \u00E7a")) // lower case accents are upper-cased
        assertEquals("Zo\u00EB Fran\u00E7ois \uD83D\uDCDE", Text.sanitize("Zo\u00EB Fran\u00E7ois \uD83D\uDCDE"))
        assertEquals("\uD835\uDC00\uD835\uDC01", Text.initials("\uD835\uDC00lice \uD835\uDC01ob")) // letters outside the BMP
        // Truncation never splits a code point.
        val long = "\u00E8".repeat(200)
        assertEquals("\u00E8".repeat(Text.MAX_CHARACTERS) + "\u2026", Text.sanitize(long))
    }

    // NEW: the initials badge of the refreshed design.
    @Test
    fun initialsForTheBadge() {
        assertEquals("AS", Text.initials("Alice Smith"))
        assertEquals("6", Text.initials("600@pbx"))
        assertEquals("JD", Text.initials("john.doe@example.com"))
        assertEquals("B", Text.initials("Bob"))
        assertEquals("?", Text.initials(""))
        assertEquals("?", Text.initials("\u202E\u200B"))
        assertEquals("\u00C9", Text.initials("\u00E9lodie"))
    }

    // ---- dial (From DialAndCallCardTests.DialInputTests) ----

    @Test
    fun destinationOnlyTrims() {
        assertEquals("600", Dial.destination("  600 \n"))
        assertEquals("inner content untouched: the core validates", "sip:a b@x", Dial.destination("sip:a b@x"))
        assertEquals("(555) 12", Dial.destination("(555) 12"))
    }

    @Test
    fun pasteSanitising() {
        assertEquals("5551234567", Dial.sanitisePaste(" (555) 123-4567\n"))
        assertEquals("+493012345678", Dial.sanitisePaste("+49 30 1234.5678"))
        assertEquals("sip:alice@example.com", Dial.sanitisePaste("sip:alice@example.com\r\n"))
        assertEquals("CR/LF removed", "sip:a@xInjected: header", Dial.sanitisePaste("sip:a@x\r\nInjected: header"))
        assertEquals("alice@example.com", Dial.sanitisePaste("alice@example.com"))
        assertEquals("", Dial.sanitisePaste("   "))
        assertEquals("no digit: not a number, kept as typed", "---", Dial.sanitisePaste("---"))
    }

    @Test
    fun onlyMultiCharacterChangesAreSanitised() {
        assertEquals("555", Dial.sanitiseChange("55", "555"))
        assertEquals("5551", Dial.sanitiseChange("", "(555) 1"))
        assertEquals("typing is never rewritten", "5 ", Dial.sanitiseChange("5", "5 "))
    }

    @Test
    fun keysAndLabels() {
        assertEquals("123456789*0#", Dial.KEYS.map { it.first }.joinToString(""))
        assertEquals("ABC", Dial.KEYS[1].second)
        assertEquals("2, A B C", Dial.accessibilityLabel('2', "ABC"))
        assertEquals("star", Dial.accessibilityLabel('*', ""))
        assertEquals("pound", Dial.accessibilityLabel('#', ""))
        assertEquals("0", Dial.accessibilityLabel('0', "+"))
        assertTrue(Dial.isDtmfCharacter('#') && Dial.isDtmfCharacter('0') && !Dial.isDtmfCharacter('+') && !Dial.isDtmfCharacter('a'))
    }

    @Test
    fun dtmfTargetOnlyForConnectedUnheldCall() {
        fun a(st: CallState, m: MediaState) = call(st).copy(media = m)
        assertNotNull(Dial.dtmfTarget(a(CallState.Active, MediaState.Active)))
        assertNull("the core refuses tones until media is ACTIVE", Dial.dtmfTarget(a(CallState.Active, MediaState.Inactive)))
        assertNull(Dial.dtmfTarget(null))
        for (st in listOf(CallState.Dialing, CallState.Ringing, CallState.Ended)) assertNull(Dial.dtmfTarget(a(st, MediaState.Inactive)))
        assertNull(Dial.dtmfTarget(a(CallState.Active, MediaState.LocalHold)))
        assertNull(Dial.dtmfTarget(a(CallState.Active, MediaState.RemoteHold)))
        assertNull("hold requested but not yet reported: no tones", Dial.dtmfTarget(a(CallState.Active, MediaState.Active).copy(holdRequested = true)))
    }

    @Test
    fun disabledReasons() {
        fun r(e: EngineStatus, accounts: Boolean, reg: Boolean, text: String, placing: Boolean) = Dial.callDisabledReason(e, accounts, reg, text, placing, 0)
        val run = EngineStatus.Running
        assertNull(r(run, true, true, "600", false))
        assertEquals("Add an account first.", r(run, false, false, "600", false))
        assertEquals("No account is registered.", r(run, true, false, "600", false))
        assertEquals("Enter a number or address.", r(run, true, true, "  ", false))
        assertNotNull(r(EngineStatus.Starting, true, true, "6", false))
        assertNotNull(r(EngineStatus.Stopped, true, true, "6", false))
        assertNotNull(r(EngineStatus.Failed(PresentableError("t", "d")), true, true, "6", false))
        assertNotNull(r(run, true, true, "6", true))
        assertNull(Dial.callDisabledReason(run, true, true, "6", false, 3))
        assertEquals("Maximum of 4 calls reached. End a call first.", Dial.callDisabledReason(run, true, true, "6", false, 4))
    }

    // ---- call state table (From PresentationTests.testCallStateTable) ----

    private fun p(i: CallPresentationInput) = callPresentation(i)
    private fun inp(s: CallState) = CallPresentationInput(s)

    @Test
    fun callStateTable() {
        fun activeIn(m: MediaState) = inp(CallState.Active).copy(media = m)
        assertEquals("Calling\u2026", p(inp(CallState.Dialing)).text)
        assertEquals("Ringing\u2026", p(inp(CallState.Ringing)).text)
        assertEquals(Colors.STATE_INCOMING, p(inp(CallState.Incoming)).color)
        assertEquals("Connected", p(activeIn(MediaState.Active)).text)
        assertEquals(Colors.STATE_OK, p(activeIn(MediaState.Active)).color)
        assertEquals("Muted", p(activeIn(MediaState.Active).copy(muted = true)).text)
        assertEquals("On hold", p(activeIn(MediaState.LocalHold)).text)
        assertEquals("Held by remote", p(activeIn(MediaState.RemoteHold)).text)
        assertEquals(Colors.STATE_ERROR, p(activeIn(MediaState.Error)).color)
        assertEquals("Busy", p(inp(CallState.Ended).copy(sipStatus = 486)).text)
        assertEquals("SIP 486", p(inp(CallState.Ended).copy(sipStatus = 486)).technicalDetail)
        assertEquals("Declined", p(inp(CallState.Ended).copy(sipStatus = 603)).text)
        assertEquals("SIP 603", p(inp(CallState.Ended).copy(sipStatus = 603)).technicalDetail)
        val notFound = p(inp(CallState.Ended).copy(sipStatus = 404, reason = "Not Found"))
        assertEquals("Number or address not reachable", notFound.text)
        assertEquals("SIP 404 Not Found", notFound.technicalDetail)
        assertEquals("Missed call", p(inp(CallState.Ended).copy(direction = CallDirection.Incoming)).text)
        assertEquals("Call ended", p(inp(CallState.Ended).copy(direction = CallDirection.Incoming, wasConnected = true)).text)
        assertEquals(Colors.STATE_ENDED, p(inp(CallState.Ended).copy(sipStatus = 200, wasConnected = true)).color)
    }

    @Test
    fun remoteReasonsAreSanitised() {
        val failed = p(inp(CallState.Ended).copy(sipStatus = 500, reason = "Bad\u202E\u0007\nthing"))
        assertEquals("Provider temporarily unavailable", failed.text)
        assertEquals("SIP 500 Bad thing", failed.technicalDetail)
        assertEquals("xy", p(inp(CallState.Active).copy(media = MediaState.Error, reason = "x\u202Ey")).detail)
    }

    @Test
    fun remainingStatesAndUnknownValues() {
        assertEquals("Idle", p(inp(CallState.Idle)).text)
        assertEquals("Connecting\u2026", p(inp(CallState.Connecting)).text)
        assertEquals("Unknown", p(inp(CallState.Unknown(99))).text)
        assertEquals("Connected", p(inp(CallState.Active).copy(media = MediaState.Unknown(9))).text)
        assertEquals("boom", p(inp(CallState.Active).copy(media = MediaState.Error, reason = "boom")).detail)
        assertEquals("Transferred", p(inp(CallState.Ended).copy(transferred = true)).text)
        assertEquals("Call ended", p(inp(CallState.Ended).copy(sipStatus = 487)).text)
        assertEquals("Declined", p(inp(CallState.Ended).copy(sipStatus = 600)).text)
    }

    @Test
    fun mediaGuardEndIsConnectionLost() {
        val lost = inp(CallState.Ended).copy(sipStatus = 408, reason = "no media after network change", wasConnected = true)
        assertEquals("Call ended \u2014 connection lost", p(lost).text)
        assertEquals(Colors.STATE_ERROR, p(lost).color)
        val timeout = p(inp(CallState.Ended).copy(sipStatus = 408, reason = "Request Timeout", wasConnected = true))
        assertEquals("Request timed out", timeout.text)
        assertEquals("SIP 408 Request Timeout", timeout.technicalDetail)
        assertEquals("Call ended", p(inp(CallState.Ended).copy(sipStatus = 200, wasConnected = true)).text)
    }

    // ---- registration (From PresentationTests.testRegistrationPill, NetworkTests) ----

    private val on = NetworkStatus.Online
    private val off = NetworkStatus.Offline

    @Test
    fun registrationPill() {
        val f = registrationPresentation(RegistrationState.Failed, 403, "Forbidden", on)
        assertEquals("Sign-in failed", f.text)
        assertNull(f.detail)
        assertEquals("SIP 403 Forbidden", f.technicalDetail)
        assertEquals("Registering\u2026", registrationPresentation(RegistrationState.InProgress, 0, "", on).text)
        assertEquals(Colors.STATE_OK, registrationPresentation(RegistrationState.Registered, 200, "OK", on).color)
        assertEquals("Failed", registrationPresentation(RegistrationState.Failed, 0, "", on).text)
        assertEquals("Not registered", registrationPresentation(RegistrationState.Unregistered, 0, "", on).text)
        val unk = registrationPresentation(RegistrationState.Unknown(42), 0, "x", on)
        assertNull(unk.detail)
        assertEquals("x", unk.technicalDetail)
    }

    @Test
    fun pillWhileOffline() {
        for (s in listOf(RegistrationState.Registered, RegistrationState.InProgress, RegistrationState.Failed, RegistrationState.Unknown(9))) {
            val pr = registrationPresentation(s, 403, "x", off)
            assertEquals("No network", pr.text)
            assertEquals(Colors.STATE_WARN, pr.color)
        }
        assertEquals("user turned it off: stays", "Not registered", registrationPresentation(RegistrationState.Unregistered, 0, "", off).text)
    }

    @Test
    fun authRejectionsAreNotPromisedARetry() {
        for (st in listOf(401, 403, 407)) {
            val n = RegistrationNotice.make(RegistrationState.Failed, st, "Forbidden", on)!!
            assertEquals(NoticeKind.Rejected, n.kind)
            assertEquals(RegistrationNotice.REJECTED_TEXT, n.text)
            assertFalse(n.text.contains("retry"))
            assertEquals(listOf(NoticeAction.Edit, NoticeAction.TryAgain), n.actions)
        }
    }

    @Test
    fun otherFailuresRetryAutomatically() {
        val n = RegistrationNotice.make(RegistrationState.Failed, 503, "Service Unavailable", on)!!
        assertEquals(NoticeKind.WillRetry, n.kind)
        assertEquals("Provider temporarily unavailable \u2014 will retry automatically", n.text)
        assertEquals("SIP 503 Service Unavailable", n.technicalDetail)
        assertTrue(n.actions.isEmpty())
        val n408 = RegistrationNotice.make(RegistrationState.Failed, 408, "", on)!!
        assertEquals("Request timed out \u2014 will retry automatically", n408.text)
        assertEquals("SIP 408", n408.technicalDetail)
        assertEquals("Could not reach the server \u2014 will retry automatically", RegistrationNotice.make(RegistrationState.Failed, 0, "", on)!!.text)
        val dns = RegistrationNotice.make(RegistrationState.Failed, 0, "dns lookup failed", on)!!
        assertEquals("Could not reach the server \u2014 will retry automatically", dns.text)
        assertEquals("dns lookup failed", dns.technicalDetail)
    }

    // NEW (CORE-041): nothing came back from the server at all -> name the likely cause.
    @Test
    fun noAnswerFromTheServerPointsAtVpnOrFirewall() {
        val reasons = listOf(
            "no answer from the server (nothing received over IPv4; 408 Request Timeout)",
            "No answer from the server (nothing received over IPv6)",
            "  no answer from the server (nothing received over IPv4); before that: no route to the server over IPv6",
        )
        for (r in reasons) {
            for (status in listOf(0, 408)) {
                val n = RegistrationNotice.make(RegistrationState.Failed, status, r, on)!!
                assertEquals(r, NoticeKind.WillRetry, n.kind)
                assertEquals(r, "No answer from the server \u2014 check VPN or firewall", n.text)
                assertTrue(n.actions.isEmpty())
            }
        }
        // Other transport failures show plain copy and preserve the core's own reason in technicalDetail; offline and auth rejections still win.
        val routeErr = RegistrationNotice.make(RegistrationState.Failed, 0, "no route to the server over IPv4, network unreachable (x)", on)!!
        assertEquals("Could not reach the server \u2014 will retry automatically", routeErr.text)
        assertEquals("no route to the server over IPv4, network unreachable (x)", routeErr.technicalDetail)
        assertEquals(NoticeKind.Offline, RegistrationNotice.make(RegistrationState.Failed, 0, reasons[0], off)!!.kind)
        assertEquals(NoticeKind.Rejected, RegistrationNotice.make(RegistrationState.Failed, 401, reasons[0], on)!!.kind)
        assertNull(RegistrationNotice.make(RegistrationState.Registered, 0, reasons[0], on))
    }

    @Test
    fun offlineTakesPrecedenceAndHealthyHasNoNotice() {
        for (st in listOf(RegistrationState.Failed, RegistrationState.Registered, RegistrationState.InProgress)) {
            val n = RegistrationNotice.make(st, 403, "", off)!!
            assertEquals(NoticeKind.Offline, n.kind)
            assertEquals("No network connection", n.text)
            assertTrue(n.actions.isEmpty())
        }
        assertNull(RegistrationNotice.make(RegistrationState.Unregistered, 0, "", off))
        for (st in listOf(RegistrationState.Registered, RegistrationState.InProgress, RegistrationState.Unregistered, RegistrationState.Unknown(3))) {
            assertNull("$st", RegistrationNotice.make(st, 0, "", on))
        }
    }

    @Test
    fun hostileReasonIsSanitised() {
        val n = RegistrationNotice.make(RegistrationState.Failed, 500, "bad\u202E\nthing", on)!!
        assertEquals("Provider temporarily unavailable \u2014 will retry automatically", n.text)
        assertEquals("SIP 500 bad thing", n.technicalDetail)
    }

    @Test
    fun sipCodesUsePlainLanguageWithTechnicalDetail() {
        val cases = listOf(
            Triple(401, "Unauthorized", "Sign-in failed"),
            Triple(403, "Forbidden", "Sign-in failed"),
            Triple(404, "Not Found", "Number or address not reachable"),
            Triple(408, "Request Timeout", "Request timed out"),
            Triple(480, "Temporarily Unavailable", "Temporarily unavailable"),
            Triple(486, "Busy Here", "Busy"),
            Triple(503, "Service Unavailable", "Provider temporarily unavailable"),
            Triple(603, "Decline", "Declined"),
        )
        for ((code, reason, expectedCallText) in cases) {
            val expectedTech = "SIP $code $reason"
            val cp = p(inp(CallState.Ended).copy(sipStatus = code, reason = reason))
            assertEquals("call $code text", expectedCallText, cp.text)
            assertFalse("call $code hides raw code", cp.text.contains(code.toString()))
            assertEquals("call $code technicalDetail", expectedTech, cp.technicalDetail)

            val rp = registrationPresentation(RegistrationState.Failed, code, reason, on)
            assertFalse("reg $code hides raw code", rp.text.contains(code.toString()))
            assertNull("reg $code detail stays empty", rp.detail)
            assertEquals("reg $code technicalDetail", expectedTech, rp.technicalDetail)

            val notice = RegistrationNotice.make(RegistrationState.Failed, code, reason, on)!!
            assertFalse("notice $code hides raw code", notice.text.contains(code.toString()))
            assertEquals("notice $code technicalDetail", expectedTech, notice.technicalDetail)
        }
    }

    @Test
    fun localNetworkBlockedReplacesNoAnswerAndRespectsPrecedence() {
        val promptable = RegistrationNotice.make(
            RegistrationState.Failed, 408, "no answer from the server (nothing received over IPv4)", on,
            localNetworkBlocked = true, canRequestLocalNetwork = true,
        )!!
        assertEquals(NoticeKind.LocalNetworkDenied, promptable.kind)
        assertEquals(RegistrationNotice.LOCAL_NETWORK_DENIED_TEXT, promptable.text)
        assertEquals(listOf(NoticeAction.AllowLocalNetwork), promptable.actions)

        val permanentlyDenied = RegistrationNotice.make(
            RegistrationState.Failed, 0, "Operation not permitted", on,
            localNetworkBlocked = true, canRequestLocalNetwork = false,
        )!!
        assertEquals(NoticeKind.LocalNetworkDenied, permanentlyDenied.kind)
        assertEquals(listOf(NoticeAction.OpenSettings), permanentlyDenied.actions)

        // Offline and auth rejection still take precedence over localNetworkBlocked.
        assertEquals(
            NoticeKind.Offline,
            RegistrationNotice.make(RegistrationState.Failed, 0, "EPERM", off, localNetworkBlocked = true)!!.kind,
        )
        assertEquals(
            NoticeKind.Rejected,
            RegistrationNotice.make(RegistrationState.Failed, 401, "Unauthorized", on, localNetworkBlocked = true)!!.kind,
        )
        // Healthy or unregistered states still get no notice.
        assertNull(RegistrationNotice.make(RegistrationState.Registered, 200, "OK", on, localNetworkBlocked = true))
        assertNull(RegistrationNotice.make(RegistrationState.Unregistered, 0, "", on, localNetworkBlocked = true))
        // Public servers (localNetworkBlocked = false) keep noticeNoAnswer unchanged.
        val publicNotice = RegistrationNotice.make(
            RegistrationState.Failed, 408, "no answer from the server (nothing received over IPv4)", on,
            localNetworkBlocked = false,
        )!!
        assertEquals(NoticeKind.WillRetry, publicNotice.kind)
        assertEquals(RegistrationNotice.NO_ANSWER_TEXT, publicNotice.text)
    }

    // ---- call card (From DialAndCallCardTests.CallCardPresentationTests) ----

    private val t0 = Timestamp(1_000_000)
    private fun card(c: CallInfo) = CallCardPresentation.make(c, "Acc")

    @Test
    fun cardStateTable() {
        val dialing = card(call(CallState.Dialing))
        assertEquals(listOf(CardAction.HangUp), dialing.actions)
        assertFalse(dialing.showsDuration)
        assertEquals(Security.Hidden, dialing.security)
        assertEquals("Calling\u2026", dialing.state.text)
        val ringing = card(call(CallState.Ringing).copy(codec = "opus/48000"))
        assertEquals(listOf(CardAction.HangUp), ringing.actions)
        assertEquals("opus/48000", ringing.codec)
        assertNull(card(call(CallState.Ringing)).codec)
        val inc = card(call(CallState.Incoming).copy(direction = CallDirection.Incoming))
        assertEquals(listOf(CardAction.Answer, CardAction.Decline), inc.actions)
        assertFalse(inc.showsDuration)
        val conn = card(call(CallState.Connecting))
        assertEquals(listOf(CardAction.HangUp), conn.actions)
        assertTrue(conn.showsDuration)
        assertEquals(Security.Hidden, conn.security)
        val act = card(call(CallState.Active).copy(media = MediaState.Active, srtpActive = true, codec = "PCMU", startTime = t0))
        assertEquals(listOf(CardAction.Mute, CardAction.Hold, CardAction.Transfer, CardAction.Keypad, CardAction.HangUp), act.actions)
        assertTrue(act.showsDuration)
        assertEquals("PCMU", act.codec)
        assertEquals("Connected", act.state.text)
        assertEquals("Acc", act.accountTitle)
        val muted = card(call(CallState.Active).copy(media = MediaState.Active, muteRequested = true))
        assertEquals("Muted", muted.state.text)
        assertTrue(muted.muted)
        val lh = card(call(CallState.Active).copy(media = MediaState.LocalHold, holdRequested = true))
        assertEquals(listOf(CardAction.Hold, CardAction.Transfer, CardAction.HangUp), lh.actions)
        assertTrue(lh.holdIsResume)
        assertEquals("On hold", lh.state.text)
        val rh = card(call(CallState.Active).copy(media = MediaState.RemoteHold))
        assertEquals(listOf(CardAction.Hold, CardAction.Transfer, CardAction.HangUp), rh.actions)
        assertFalse(rh.holdIsResume)
        assertEquals("Held by remote", rh.state.text)
        val err = card(call(CallState.Active).copy(media = MediaState.Error))
        assertEquals(listOf(CardAction.Hold, CardAction.Transfer, CardAction.HangUp), err.actions)
        assertEquals("No audio", err.state.text)
        assertTrue("active before the first media event", CardAction.Mute in card(call(CallState.Active)).actions)
        for (st in listOf(CallState.Dialing, CallState.Ringing, CallState.Incoming, CallState.Connecting, CallState.Ended)) {
            assertFalse("blind transfer needs an ACTIVE call: $st", CardAction.Transfer in card(call(st)).actions)
        }
        assertTrue(card(call(CallState.Idle)).actions.isEmpty())
        assertTrue(card(call(CallState.Unknown(7))).actions.isEmpty())
    }

    @Test
    fun remoteNameIsSanitisedAndLimited() {
        val hostile = call(CallState.Active).copy(remoteUri = "\"Al\u202Eice\u0007\n${"x".repeat(300)}\" <sip:1@pbx>")
        val n = card(hostile).remoteName
        assertTrue(n, n.startsWith("Alice "))
        assertFalse(n.contains('\u202E') || n.contains('\u0007') || n.contains('\n'))
        assertTrue(cps(n) <= REMOTE_NAME_LIMIT + 1)
        assertEquals("ordinary URIs are unchanged", "600@pbx", card(call(CallState.Active)).remoteName)
    }

    @Test
    fun securityIndicatorNeverImpliesSecurityWithoutSrtp() {
        fun a(m: MediaState, srtp: Boolean) = call(CallState.Active).copy(media = m, srtpActive = srtp)
        assertEquals(Security.Encrypted, card(a(MediaState.Active, true)).security)
        assertEquals(Security.NotEncrypted, card(a(MediaState.Active, false)).security)
        assertEquals(Security.NotEncrypted, card(a(MediaState.LocalHold, false)).security)
        assertEquals("no media info yet: say nothing", Security.Hidden, card(a(MediaState.Inactive, false)).security)
        assertEquals(Security.Hidden, card(a(MediaState.Inactive, true)).security)
        assertEquals(Security.Hidden, card(call(CallState.Dialing).copy(srtpActive = true)).security)
        assertEquals(Security.Hidden, card(call(CallState.Ended).copy(srtpActive = true)).security)
        assertEquals("Not encrypted", card(a(MediaState.Active, false)).securityText)
        assertEquals("Encrypted (SRTP)", card(a(MediaState.Active, true)).securityText)
        assertNull(card(call(CallState.Dialing)).securityText)
    }

    @Test
    fun endedCardsAndCollapseTiming() {
        fun ended(status: Int, reason: String) = call(CallState.Ended).copy(sipStatus = status, reason = reason)
        val normal = card(call(CallState.Ended).copy(sipStatus = 200, startTime = t0, endTime = t0.plusSecs(5.0)))
        assertEquals(listOf(CardAction.Dismiss), normal.actions)
        assertTrue(normal.showsDuration)
        assertEquals(3.0, normal.autoDismissAfterSecs!!, 0.0)
        assertEquals("Call ended", normal.state.text)
        assertEquals("Busy", card(ended(486, "")).state.text)
        assertEquals(3.0, card(ended(486, "")).autoDismissAfterSecs!!, 0.0)
        assertEquals("Declined", card(ended(603, "")).state.text)
        assertFalse("never connected: no duration", card(ended(486, "")).showsDuration)
        val failed = card(ended(404, "Not Found"))
        assertEquals("Number or address not reachable", failed.state.text)
        assertEquals("SIP 404 Not Found", failed.state.technicalDetail)
        assertNull("failure reasons are never hidden by a timer", failed.autoDismissAfterSecs)
        val missed = card(call(CallState.Ended).copy(direction = CallDirection.Incoming, sipStatus = 487))
        assertEquals("Missed call", missed.state.text)
        assertNull(missed.autoDismissAfterSecs)
        val c = call(CallState.Ended).copy(startTime = t0, endTime = t0.plusSecs(75.0))
        assertEquals("frozen at the end time", 75.0, c.durationSecs(t0.plusSecs(9999.0))!!, 0.0)
    }

    @Test
    fun holdLabelFollowsRequestedFlagImmediately() {
        assertTrue(card(call(CallState.Active).copy(media = MediaState.Active, holdRequested = true)).holdIsResume)
    }

    @Test
    fun cardCarriesTheTransferState() {
        fun a(t: TransferProgress?) = call(CallState.Active).copy(media = MediaState.Active, srtpActive = true, transfer = t)
        assertTrue(card(a(null)).transferEnabled)
        val busy = card(a(TransferProgress(TransferPhase.Progress, 180, "")))
        assertTrue(CardAction.Transfer in busy.actions && !busy.transferEnabled)
        assertEquals("Transferring: ringing\u2026", busy.transfer!!.text)
        val failed = card(a(TransferProgress(TransferPhase.Failed, 603, "Decline")))
        assertTrue("the user can retry", failed.transferEnabled)
        assertEquals("Transfer failed (603 Decline)", failed.transfer!!.text)
    }

    @Test
    fun endedCardWithUnknownTransferOutcomeSaysSoAndStays() {
        val c = call(CallState.Ended).copy(
            sipStatus = 200, startTime = t0, endTime = t0.plusSecs(5.0), transfer = TransferProgress(TransferPhase.OutcomeUnknown, 202, ""),
        )
        val cd = card(c)
        assertEquals("not 'Failed', not 'Transferred'", "Call ended", cd.state.text)
        assertEquals(TransferKind.OutcomeUnknown, cd.transfer?.kind)
        assertNull("the message stays until dismissed", cd.autoDismissAfterSecs)
        val dismissed = c.copy(transfer = c.transfer!!.copy(messageDismissed = true))
        assertEquals(3.0, card(dismissed).autoDismissAfterSecs!!, 0.0)
        val done = c.copy(transfer = TransferProgress(TransferPhase.Succeeded, 200, ""))
        assertEquals("Transferred", card(done).state.text)
    }

    // ---- transfer presentation (From TransferTests.TransferPresentationTests) ----

    private fun tp(phase: TransferPhase, status: Int, reason: String, dismissed: Boolean) =
        TransferPresentation.make(TransferProgress(phase, status, reason, dismissed))
    private fun text(phase: TransferPhase, status: Int) = tp(phase, status, "", false)!!.text

    @Test
    fun transferStateMapping() {
        assertNull(TransferPresentation.make(null))
        assertEquals("Transfer requested\u2026", text(TransferPhase.Requested, 0))
        assertEquals("Transfer accepted\u2026", text(TransferPhase.Accepted, 202))
        assertEquals("Transferring: trying\u2026", text(TransferPhase.Progress, 100))
        assertEquals("Transferring: ringing\u2026", text(TransferPhase.Progress, 180))
        assertEquals("Transferring: ringing\u2026", text(TransferPhase.Progress, 183))
        assertEquals("Transferring\u2026", text(TransferPhase.Progress, 0))
        assertEquals("Transferring (182)\u2026", text(TransferPhase.Progress, 182))
        assertEquals("Transferred", text(TransferPhase.Succeeded, 200))
        for (ph in listOf(TransferPhase.Requested, TransferPhase.Accepted, TransferPhase.Progress)) {
            assertEquals(TransferKind.InProgress, tp(ph, 0, "", false)!!.kind)
        }
        assertEquals(TransferKind.Succeeded, tp(TransferPhase.Succeeded, 0, "", false)!!.kind)
        assertFalse(tp(TransferPhase.Succeeded, 0, "", false)!!.isDismissible)
    }

    @Test
    fun failureMessageHasStatusAndReasonAndIsDismissible() {
        val f = tp(TransferPhase.Failed, 400, "Bad Request", false)!!
        assertEquals("Transfer failed (400 Bad Request)", f.text)
        assertEquals(TransferKind.Failed, f.kind)
        assertTrue(f.isDismissible)
        assertEquals("Transfer failed (486)", tp(TransferPhase.Failed, 486, "", false)!!.text)
        assertEquals("Transfer failed (no final status in time)", tp(TransferPhase.Failed, 0, "no final status in time", false)!!.text)
        assertEquals("Transfer failed", tp(TransferPhase.Failed, 0, "", false)!!.text)
        assertNull("a dismissed failure is gone", tp(TransferPhase.Failed, 486, "Busy", true))
    }

    @Test
    fun failureReasonFromTheNetworkIsSanitised() {
        val t = tp(TransferPhase.Failed, 486, "Busy\u202E\u0007\nHere" + "x".repeat(500), false)!!.text
        assertFalse(t.contains('\u202E') || t.contains('\u0007') || t.contains('\n'))
        assertTrue(cps(t) < 120)
        assertTrue(t.startsWith("Transfer failed (486 Busy"))
    }

    @Test
    fun secondTransferDisabledWhileOneIsInFlight() {
        assertTrue(TransferPresentation.canStart(null))
        for (ph in listOf(TransferPhase.Requested, TransferPhase.Accepted, TransferPhase.Progress)) {
            assertFalse("$ph", TransferPresentation.canStart(TransferProgress(ph)))
        }
        for (ph in listOf(TransferPhase.Failed, TransferPhase.Succeeded, TransferPhase.OutcomeUnknown)) {
            assertTrue("$ph", TransferPresentation.canStart(TransferProgress(ph)))
        }
    }

    @Test
    fun outcomeUnknownIsNeverAFailure() {
        val u = tp(TransferPhase.OutcomeUnknown, 202, "Accepted", false)!!
        assertEquals(TransferKind.OutcomeUnknown, u.kind)
        assertEquals("Transfer outcome unknown", u.text)
        assertFalse(u.text.lowercase().contains("fail"))
        assertFalse((u.detail ?: "").lowercase().contains("fail"))
        assertTrue(u.isDismissible)
        assertNull(tp(TransferPhase.OutcomeUnknown, 0, "", true))
    }
}
