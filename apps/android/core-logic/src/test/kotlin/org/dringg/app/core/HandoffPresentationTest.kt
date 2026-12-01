package org.dringg.app.core

import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.ContactAvailability
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.handoff.HandoffAvailability
import org.dringg.app.core.handoff.HandoffDevice
import org.dringg.app.core.handoff.HandoffFailure
import org.dringg.app.core.handoff.HandoffInputs
import org.dringg.app.core.handoff.HandoffLostReason
import org.dringg.app.core.handoff.HandoffPeer
import org.dringg.app.core.handoff.HandoffPrefs
import org.dringg.app.core.handoff.HandoffRefusal
import org.dringg.app.core.handoff.HandoffRetrieveReason
import org.dringg.app.core.handoff.HandoffSnapshot
import org.dringg.app.core.handoff.HandoffSourcePhase
import org.dringg.app.core.handoff.HandoffTargetPhase
import org.dringg.app.core.handoff.IncomingHandoff
import org.dringg.app.core.handoff.ParkProblem
import org.dringg.app.core.handoff.ParkSettings
import org.dringg.app.core.handoff.PickupProblem
import org.dringg.app.core.handoff.SourceHandoff
import org.dringg.app.core.i18n.L10n
import org.dringg.app.core.platform.AppIdentity
import org.dringg.app.core.platform.InMemoryPreferences
import org.dringg.app.core.presentation.AccountForm
import org.dringg.app.core.presentation.Field
import org.dringg.app.core.presentation.HandoffPresentation
import org.dringg.app.core.presentation.HandoffPresentation.NoticeKind
import org.dringg.app.core.presentation.PartyMemo
import org.dringg.app.core.presentation.PickupPresentation
import org.dringg.app.core.state.AccountProfile
import org.dringg.app.core.state.AccountState
import org.dringg.app.core.state.AppState
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/** Port of the desktop ui/vm/handoff_test.go and ui/vm/pickup_test.go, plus the settings validation and storage. */
class HandoffPresentationTest {
    @After fun resetLanguage() = L10n.select(null)

    private fun active(id: Int) = CallInfo(CallId(id), state = CallState.Active)

    @Test fun moveActionOfEveryReason() {
        val st = AppState()
        for (r in listOf(HandoffRefusal.NotConfigured, HandoffRefusal.NoAccount, HandoffRefusal.CallNotActive)) {
            assertFalse("$r: shown", HandoffPresentation.moveAction(HandoffAvailability(reason = r), st).shown)
        }
        for (r in listOf(HandoffRefusal.TransferInProgress, HandoffRefusal.NotEnrolled, HandoffRefusal.NoDevice, HandoffRefusal.Busy,
            HandoffRefusal.PeersUnknown, HandoffRefusal.NoLine)) {
            val a = HandoffPresentation.moveAction(HandoffAvailability(reason = r), st)
            assertTrue("$r: $a", a.shown && a.disabled && a.reason.isNotEmpty() && a.reason != L10n.s.moveFailed)
        }
        val ok = HandoffPresentation.moveAction(HandoffAvailability(available = true), st)
        assertTrue("available", ok.shown && !ok.disabled)
        val full = st.copy(calls = (1..4).associate { CallId(it) to active(it) })
        val noLine = HandoffPresentation.moveAction(HandoffAvailability(available = true), full)
        assertTrue("no line for the retrieve call", noLine.disabled && noLine.reason == L10n.s.moveReasonNoLine)
    }

    @Test fun refusalTextsAreDistinctInBothLanguages() {
        for (lang in listOf("en", "fr")) {
            L10n.select(lang)
            val seen = HashMap<String, HandoffRefusal>()
            for (r in HandoffRefusal.entries.drop(1)) {
                val s = HandoffPresentation.refusalText(r)
                assertFalse("$lang: $r and ${seen[s]} share $s", s in seen || s == L10n.s.moveFailed)
                seen[s] = r
            }
            assertEquals(L10n.s.moveFailed, HandoffPresentation.refusalText(null))
        }
    }

    private fun peer(id: String, name: String, kind: String, online: Boolean) = HandoffPeer(HandoffDevice(id, name, kind), online)

    @Test fun moveChoicesAndSelection() {
        val a = HandoffAvailability(candidates = listOf(peer("a", "Old PC", "desktop", false), peer("b", "Pixel", "mobile", true),
            peer("c", "Mac", "desktop", true)))
        val ch = HandoffPresentation.moveChoices(a)
        assertEquals(listOf("b", "c", "a"), ch.map { it.id })
        assertEquals("Old PC (offline)", ch[2].label)
        assertTrue(ch[0].isPhone)
        assertEquals("Computer", ch[1].kind)
        assertEquals("two online: nothing preselected", emptySet<String>(), HandoffPresentation.initialSelection(ch))
        assertEquals("one online: preselected", setOf("c"), HandoffPresentation.initialSelection(ch.drop(1)))
        assertEquals("an offline device is never a target", listOf("c"), HandoffPresentation.targets(ch, setOf("a", "c")))
        L10n.select("fr")
        assertEquals("Old PC (hors ligne)", HandoffPresentation.moveChoices(a)[2].label)
    }

    @Test fun sourceNoticePerPhaseAndOutcome() {
        val inputs = HandoffInputs(peers = mapOf("acc" to listOf(peer("p", "Pixel", "mobile", true))))
        val base = SourceHandoff(CallId(1), "sip:x@y", Uuid.of(1), listOf("p", "unknown"), HandoffSourcePhase.Offering)
        val texts = HashSet<String>()
        fun note(s: SourceHandoff) = HandoffPresentation.sourceNotice(s, inputs).also { assertTrue("text for $s", it.title.isNotEmpty()); texts += it.title }
        val offering = note(base.copy(canCancel = true))
        assertEquals("Ringing Pixel, another device…", offering.title)
        assertTrue(offering.canCancel && offering.busy)
        assertFalse("cancel only while allowed", note(base).canCancel)
        for (ph in listOf(HandoffSourcePhase.Parking, HandoffSourcePhase.Claimed, HandoffSourcePhase.Taken, HandoffSourcePhase.Retrieving)) {
            note(base.copy(phase = ph, claimedBy = HandoffDevice("p", "Pixel", "mobile")))
        }
        assertEquals("Call moved to Pixel", note(base.copy(phase = HandoffSourcePhase.Taken, claimedBy = HandoffDevice("p", "Pixel", "mobile"))).title)
        for (r in HandoffRetrieveReason.entries.drop(1)) {
            assertEquals(NoticeKind.Back, note(base.copy(phase = HandoffSourcePhase.Retrieved, retrieve = r)).kind)
        }
        for (f in HandoffFailure.entries.drop(1)) {
            val n = note(base.copy(phase = HandoffSourcePhase.Failed, failure = f))
            if (f == HandoffFailure.TakenOrEnded) assertEquals("neutral, not an error", NoticeKind.Neutral, n.kind)
            if (f == HandoffFailure.RemoteHungUp) assertEquals("The other party hung up.", n.title)
        }
        // Parking, Ringing, Answering, Taken, Retrieving; 6 retrieved texts; 6 failures.
        assertTrue("distinct texts: ${texts.size}", texts.size >= 5 + 6 + 6)
        for (t in texts) assertFalse("never called a transfer: $t", t.contains("ransfer"))
    }

    @Test fun takeOverStates() {
        L10n.select("fr")
        val h = IncomingHandoff("hof_1", "acc", null, HandoffDevice("i", "Pixel", "mobile"), "Zoé", "0612", HandoffTargetPhase.Incoming)
        val v = HandoffPresentation.takeOver(h)
        assertTrue(v.ringing)
        assertEquals("Reprendre l’appel de Pixel", v.label)
        assertEquals("Zoé", v.name)
        assertEquals("0612", v.address)
        assertEquals("Reprendre l’appel", v.answerLabel)
        assertEquals("Appel à reprendre depuis Pixel : Zoé, 0612", v.announcement)
        L10n.select("en")
        assertEquals("Take over call from Pixel", HandoffPresentation.takeOver(h).label)
        for (ph in listOf(HandoffTargetPhase.Claiming, HandoffTargetPhase.Connecting)) {
            val b = HandoffPresentation.takeOver(h.copy(phase = ph))
            assertTrue(b.busy)
            assertEquals("Taking over the call…", b.text)
        }
        for ((lost, want) in mapOf(HandoffLostReason.TakenElsewhere to "Taken on another device", HandoffLostReason.Cancelled to "Cancelled",
            HandoffLostReason.Expired to "No longer available", HandoffLostReason.Declined to "No longer available",
            HandoffLostReason.Failed to "The call could not be taken over")) {
            assertEquals("$lost", want, HandoffPresentation.takeOver(h.copy(phase = HandoffTargetPhase.Lost, lost = lost)).outcome)
        }
        val c = HandoffPresentation.takeOver(h.copy(phase = HandoffTargetPhase.Connected))
        assertFalse("connected: the call's card takes over", c.ringing || c.busy || c.outcome.isNotEmpty())
        val noName = HandoffPresentation.takeOver(h.copy(callerName = "", callerNumber = "", from = HandoffDevice("i", "", "mobile")))
        assertEquals("Unknown caller", noName.name)
        assertEquals("Take over call from another device", noName.label)
        assertFalse("redacted", HandoffPresentation.takeOver(h).toString().contains("Zoé"))
    }

    @Test fun partyMemoKeepsTheOriginalParty() {
        val st = AppState(calls = mapOf(
            CallId(21) to CallInfo(CallId(21), remoteUri = "sip:705@pbx"),
            CallId(30) to CallInfo(CallId(30), remoteUri = "sip:706@pbx"),
            CallId(40) to CallInfo(CallId(40), remoteUri = "sip:bob@pbx"),
        ))
        val h = HandoffSnapshot(
            source = SourceHandoff(CallId(1), "\"Alice\" <sip:602@pbx>", Uuid.of(1), emptyList(), HandoffSourcePhase.Retrieving, retrieveCall = CallId(21)),
            incoming = listOf(IncomingHandoff("x", "acc", null, HandoffDevice("i", "P", "mobile"), "Zo\"é", "0612", HandoffTargetPhase.Connecting, call = CallId(30))),
        )
        val m = PartyMemo()
        val out = m.apply(st, h)
        assertEquals("\"Alice\" <sip:602@pbx>", out.calls[CallId(21)]?.remoteUri)
        assertEquals("\"Zoé\" <tel:0612>", out.calls[CallId(30)]?.remoteUri)
        assertEquals("sip:bob@pbx", out.calls[CallId(40)]?.remoteUri)
        assertEquals("the core's state is not modified", "sip:705@pbx", st.calls[CallId(21)]?.remoteUri)
        assertEquals("remembered after the handoff left the snapshot", "\"Alice\" <sip:602@pbx>", m.apply(st, HandoffSnapshot()).calls[CallId(21)]?.remoteUri)
        val gone = st.copy(calls = st.calls - CallId(21) - CallId(30))
        assertSame("nothing to substitute: the same state", gone, m.apply(gone, HandoffSnapshot()))
        val numberOnly = HandoffSnapshot(incoming = listOf(IncomingHandoff("y", "a", null, HandoffDevice("i", "P", "mobile"), "", "0612",
            HandoffTargetPhase.Connected, call = CallId(1))))
        assertEquals("<tel:0612>", PartyMemo.partyUri(numberOnly, CallId(1)))
        assertFalse("redacted", m.toString().contains("Alice"))
    }

    private val pickupProfile = Uuid.of(0xB001)

    /** An account known to the engine as 7, registered, with no call. */
    private fun pickupState(registration: RegistrationState = RegistrationState.Registered) = AppState(
        profiles = listOf(AccountProfile(StoredAccount(pickupProfile, "alice", "sip.example.org"), AccountId(7))),
        accounts = mapOf(AccountId(7) to AccountState(AccountId(7), registration = registration)),
    )

    @Test fun pickupActionOfEveryCondition() {
        val codes = mapOf(pickupProfile to "**")
        val sub = AccountId(7)
        val ok = PickupPresentation.action(pickupState(), codes, sub, ContactAvailability.Ringing, "sip:1001@pbx.example.org")
        assertEquals(org.dringg.app.core.presentation.PickupAction(true, pickupProfile, "1001", "**1001"), ok)
        val cases = LinkedHashMap<String, org.dringg.app.core.presentation.PickupAction>()
        for (p in ContactAvailability.entries.filter { it != ContactAvailability.Ringing }) {
            cases["presence $p"] = PickupPresentation.action(pickupState(), codes, sub, p, "1001")
        }
        cases["no code"] = PickupPresentation.action(pickupState(), emptyMap(), sub, ContactAvailability.Ringing, "1001")
        cases["code of another account"] = PickupPresentation.action(pickupState(), mapOf(Uuid.of(0xB002) to "**"), sub, ContactAvailability.Ringing, "1001")
        cases["no subscription"] = PickupPresentation.action(pickupState(), codes, null, ContactAvailability.Ringing, "1001")
        cases["subscription of an unknown account"] = PickupPresentation.action(pickupState(), codes, AccountId(9), ContactAvailability.Ringing, "1001")
        cases["not registered"] = PickupPresentation.action(pickupState(RegistrationState.Failed), codes, sub, ContactAvailability.Ringing, "1001")
        for (addr in listOf("sip:alice@pbx.example.org", "alice", "", "sip:10 01@x", "sip:100%31@x")) {
            cases["address $addr"] = PickupPresentation.action(pickupState(), codes, sub, ContactAvailability.Ringing, addr)
        }
        val full = pickupState().let { s -> s.copy(calls = (1..4).associate { CallId(it) to active(it) }) }
        cases["no free line"] = PickupPresentation.action(full, codes, sub, ContactAvailability.Ringing, "1001")
        cases["no state"] = PickupPresentation.action(null, codes, sub, ContactAvailability.Ringing, "1001")
        for ((name, a) in cases) assertTrue("$name: the action is shown: $a", !a.shown && a.dial.isEmpty())
        // a free line again with three live calls; an ended call does not count
        val three = pickupState().copy(calls = (1..3).associate { CallId(it) to active(it) } + (CallId(4) to CallInfo(CallId(4), state = CallState.Ended)))
        assertTrue("an ended call takes no line", PickupPresentation.action(three, codes, sub, ContactAvailability.Ringing, "1001").shown)
    }

    @Test fun pickupDialStringAndParty() {
        for ((code, addr, want) in listOf(Triple("**", "1001", "**1001"), Triple("*8#", "sip:*55@x", "*8#*55"), Triple("8", "tel:+33123", "8+33123"))) {
            assertEquals(want, PickupPresentation.action(pickupState(), mapOf(pickupProfile to code), AccountId(7), ContactAvailability.Ringing, addr).dial)
        }
        assertEquals("\"Picked up from Alice Martin\" <tel:1001>", PickupPresentation.party("Alice Martin", "1001"))
        L10n.select("fr")
        assertEquals("\"Intercepté depuis Alice Martin\" <tel:1001>", PickupPresentation.party("Alice Martin", "1001"))
        L10n.select("en")
        assertEquals("syntax characters are removed", "\"Picked up from Alice x\" <tel:1001>", PickupPresentation.party("Al\"ice <x>", "1001"))
        assertFalse(PickupPresentation.party("Alice", "1001").contains("**"))
    }

    @Test fun partyMemoPickupCall() {
        val party = "\"Picked up from Alice\" <tel:1001>"
        fun call(id: Int, uri: String, dir: CallDirection) = CallId(id) to CallInfo(CallId(id), remoteUri = uri, direction = dir)
        // the state is first
        val m = PartyMemo()
        m.expect("sip:**1001@pbx", party)
        val st = AppState(calls = mapOf(call(5, "sip:**1001@pbx", CallDirection.Outgoing), call(6, "sip:**1001@pbx", CallDirection.Incoming)))
        val out = m.apply(st, HandoffSnapshot())
        assertEquals(party, out.calls[CallId(5)]?.remoteUri)
        assertEquals("not ours: incoming", "sip:**1001@pbx", out.calls[CallId(6)]?.remoteUri)
        assertEquals("the core reports another identity: the override stays", party,
            m.apply(AppState(calls = mapOf(call(5, "\"Bob\" <sip:1002@pbx>", CallDirection.Outgoing))), HandoffSnapshot()).calls[CallId(5)]?.remoteUri)
        assertEquals("one announcement, one call", "sip:**1001@pbx",
            m.apply(AppState(calls = mapOf(call(8, "sip:**1001@pbx", CallDirection.Outgoing))), HandoffSnapshot()).calls[CallId(8)]?.remoteUri)
        // the id is first
        val m2 = PartyMemo()
        m2.expect("sip:**1001@pbx", party)
        m2.bind(CallId(5), "sip:**1001@pbx", party)
        m2.apply(AppState(), HandoffSnapshot()) // a state older than the call: the entry is not lost
        val st2 = AppState(calls = mapOf(call(5, "sip:**1001@pbx", CallDirection.Outgoing)))
        assertEquals(party, m2.apply(st2, HandoffSnapshot()).calls[CallId(5)]?.remoteUri)
        val empty = AppState()
        assertSame("forgotten with the call", empty, m2.apply(empty, HandoffSnapshot()))
        // refused
        val m3 = PartyMemo()
        m3.expect("**1001", party)
        m3.unexpect("**1001")
        val st3 = AppState(calls = mapOf(call(5, "sip:**1001@pbx", CallDirection.Outgoing)))
        assertSame("nothing announced", st3, m3.apply(st3, HandoffSnapshot()))
        // the dialled user is read from every shape
        for (uri in listOf("sip:**1001@pbx", "\"x\" <sip:**1001@pbx;transport=tcp>", "**1001", "sip:**1001")) {
            val mm = PartyMemo()
            mm.expect("**1001", party)
            assertEquals(uri, party, mm.apply(AppState(calls = mapOf(call(1, uri, CallDirection.Outgoing))), HandoffSnapshot()).calls[CallId(1)]?.remoteUri)
        }
        val mm = PartyMemo()
        mm.expect("*8#1001", party)
        assertEquals("a percent-escaped # is read", party,
            mm.apply(AppState(calls = mapOf(call(1, "sip:*8%231001@pbx", CallDirection.Outgoing))), HandoffSnapshot()).calls[CallId(1)]?.remoteUri)
    }

    @Test fun accountFormValidatesTheParkAndPickupSettings() {
        val base = AccountForm(username = "1003", domain = "pbx")
        assertTrue(base.canSave)
        assertTrue("both empty: off", base.copy(parkTemplate = " ", parkSlots = "").canSave)
        assertTrue(base.copy(parkTemplate = "8{slot}", parkSlots = "701-720", pickupCode = "**").canSave)
        for ((f, field, text) in listOf(
            Triple(base.copy(parkSlots = "701-720"), Field.ParkTemplate, L10n.s.moveSettingsCodeMissing),
            Triple(base.copy(parkTemplate = "8{slot}"), Field.ParkSlots, L10n.s.moveSettingsSlotsMissing),
            Triple(base.copy(parkTemplate = "8 {slot}", parkSlots = "1-2"), Field.ParkTemplate, L10n.s.moveSettingsCodeInvalid),
            Triple(base.copy(parkTemplate = "8{slot}", parkSlots = "9-1"), Field.ParkSlots, L10n.s.moveSettingsSlotsInvalid),
            Triple(base.copy(pickupCode = "abc"), Field.PickupCode, L10n.s.pickupSettingsInvalid),
            Triple(base.copy(pickupCode = "123456789"), Field.PickupCode, L10n.s.pickupSettingsInvalid),
        )) {
            assertFalse("$f saved", f.canSave)
            assertEquals(text, f.problem(field))
        }
        val edit = AccountForm.editing(StoredAccount(Uuid.of(1), "a", "b"), true, null, ParkSettings("8{slot}", "1-9"), "*8")
        assertEquals("8{slot}", edit.parkTemplate)
        assertEquals("1-9", edit.parkSlots)
        assertEquals("*8", edit.pickupCode)
        assertNotEquals("the French text is translated", L10n.forTag("fr").moveSettingsCodeInvalid, L10n.forTag("en").moveSettingsCodeInvalid)
    }

    @Test fun settingsAreKeptPerAccountAndClearedWithIt() {
        val prefs = InMemoryPreferences()
        val p = HandoffPrefs(prefs, AppIdentity("org.dringg.phone.test"))
        val a = Uuid.of(1)
        val b = Uuid.of(2)
        assertEquals(ParkProblem.Ok, p.setPark(a, ParkSettings(" 8{slot} ", " 701-720 ")))
        assertEquals(ParkSettings("8{slot}", "701-720"), p.park(a))
        assertEquals(ParkSettings(), p.park(b))
        assertEquals("nothing saved when invalid", ParkProblem.SlotsInvalid, p.setPark(a, ParkSettings("8{slot}", "x")))
        assertEquals(ParkSettings("8{slot}", "701-720"), p.park(a))
        assertEquals(PickupProblem.Ok, p.setPickupCode(a, " ** "))
        assertEquals("**", p.pickupCode(a))
        assertEquals(PickupProblem.Invalid, p.setPickupCode(a, "x"))
        assertEquals("**", p.pickupCode(a))
        assertTrue(prefs.getString("org.dringg.phone.test.pref.pickup.code.$a") == "**")
        assertEquals(ParkProblem.Ok, p.setPark(a, ParkSettings()))
        assertEquals(PickupProblem.Ok, p.setPickupCode(a, ""))
        assertTrue("empty settings leave no key", prefs.isEmpty)
        p.setPark(b, ParkSettings("9{slot}", "1-2"))
        p.setPickupCode(b, "*8")
        p.clear(b)
        assertTrue("cleared with the account", prefs.isEmpty)
        assertNull(prefs.getString("org.dringg.phone.test.pref.park.template.$b"))
    }
}
