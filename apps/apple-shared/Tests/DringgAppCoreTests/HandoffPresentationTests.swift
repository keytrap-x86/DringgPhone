import DringgKit
import XCTest
@testable import DringgAppCore

/// Port of the Android HandoffPresentationTest (the desktop ui/vm/handoff_test.go and ui/vm/pickup_test.go), plus the
/// settings validation and storage.
final class HandoffPresentationTests: XCTestCase {
    private func active(_ id: Int32) -> Event {
        .callState(callID: CallID(rawValue: id), accountID: AccountID(rawValue: 7), state: .active, direction: .outgoing,
                   remoteURI: "sip:\(id)@x", sipStatus: 200, reason: "")
    }
    private func state(_ events: [Event], base: AppState = AppState()) -> AppState {
        events.reduce(base) { reduce($0, $1, now: Date()) }
    }
    private func peer(_ id: String, _ name: String, _ kind: String, _ online: Bool) -> HandoffPeer {
        HandoffPeer(device: HandoffDevice(installationID: id, name: name, kind: kind), online: online)
    }

    func testMoveActionOfEveryReason() {
        let st = AppState()
        for r in [HandoffRefusal.notConfigured, .noAccount, .callNotActive, .unsupported] {
            XCTAssertFalse(HandoffPresentation.moveAction(HandoffAvailability(reason: r), st).shown, "\(r): shown")
        }
        for r in [HandoffRefusal.transferInProgress, .notEnrolled, .noDevice, .busy, .peersUnknown, .noLine] {
            let a = HandoffPresentation.moveAction(HandoffAvailability(reason: r), st)
            XCTAssertTrue(a.shown && a.disabled && !a.reason.isEmpty && a.reason != HandoffPresentation.failedText, "\(r): \(a)")
        }
        let ok = HandoffPresentation.moveAction(HandoffAvailability(available: true), st)
        XCTAssertTrue(ok.shown && !ok.disabled)
        let full = state((1...4).map(active))
        let noLine = HandoffPresentation.moveAction(HandoffAvailability(available: true), full)
        XCTAssertTrue(noLine.disabled && noLine.reason == HandoffPresentation.refusalText(.noLine), "no line for the retrieve call")
    }

    func testRefusalTextsAreDistinctInBothLanguages() {
        for lang in ["en", "fr"] {
            AppLanguage.with(lang) {
                var seen: [String: HandoffRefusal] = [:]
                for r in HandoffRefusal.allCases.dropFirst() {
                    let s = HandoffPresentation.refusalText(r)
                    XCTAssertFalse(seen[s] != nil || s == HandoffPresentation.failedText, "\(lang): \(r) and \(String(describing: seen[s])) share \(s)")
                    seen[s] = r
                }
                XCTAssertEqual(HandoffPresentation.refusalText(nil), HandoffPresentation.failedText)
            }
        }
        AppLanguage.with("fr") {
            XCTAssertEqual(HandoffPresentation.title, "Déplacer vers un appareil")
            XCTAssertEqual(HandoffPresentation.refusalText(.notCancellable), "Trop tard pour annuler\u{00A0}: un autre appareil répond.")
        }
        XCTAssertEqual(HandoffPresentation.title, "Move to device")
    }

    /// Nit 5: the unknown caller's CallKit handle ("Unknown", from `RemoteParty.unknown`) is localized like the name.
    func testTheUnknownCallersHandleIsLocalized() {
        AppLanguage.with("fr") {
            XCTAssertEqual(RemoteParty.name(from: "tel:"), "Inconnu")
            XCTAssertEqual(PartyMemo.unknownParty, "\"Appelant inconnu\" <tel:>")
        }
    }

    func testSheetStates() {
        XCTAssertEqual(HandoffPresentation.sheetState(HandoffAvailability(available: true)), .loading)
        XCTAssertEqual(HandoffPresentation.sheetState(HandoffAvailability(available: true, peersLoading: true, peersFailed: true)), .loading)
        XCTAssertEqual(HandoffPresentation.sheetState(HandoffAvailability(available: true, peersFailed: true)), .failed)
        let fetched = Date()
        XCTAssertEqual(HandoffPresentation.sheetState(HandoffAvailability(available: true, candidates: [peer("a", "PC", "desktop", false)], peersFetchedAt: fetched)), .noneOnline)
        XCTAssertEqual(HandoffPresentation.sheetState(HandoffAvailability(available: true, candidates: [peer("a", "PC", "desktop", true)], peersFetchedAt: fetched)), .devices)
        XCTAssertEqual(HandoffPresentation.sheetText(.noneOnline), "No other device of this account is online.")
        XCTAssertNil(HandoffPresentation.sheetText(.devices))
        AppLanguage.with("fr") { XCTAssertEqual(HandoffPresentation.sheetText(.failed), "Vos autres appareils n’ont pas pu être listés. Nouvelle tentative…") }
    }

    func testMoveChoicesAndSelection() {
        let a = HandoffAvailability(candidates: [peer("a", "Old PC", "desktop", false), peer("b", "Pixel", "mobile", true), peer("c", "Mac", "desktop", true)])
        let ch = HandoffPresentation.moveChoices(a)
        XCTAssertEqual(ch.map(\.id), ["b", "c", "a"], "online first, offline last")
        XCTAssertEqual(ch[2].label, "Old PC (offline)")
        XCTAssertFalse(ch[2].online, "offline is disabled")
        XCTAssertTrue(ch[0].isPhone)
        XCTAssertEqual(ch[1].kind, "Computer")
        XCTAssertEqual(HandoffPresentation.initialSelection(ch), [], "two online: nothing preselected")
        XCTAssertEqual(HandoffPresentation.initialSelection(Array(ch.dropFirst())), ["c"], "one online: preselected")
        XCTAssertEqual(HandoffPresentation.targets(ch, selected: ["a", "c"]), ["c"], "an offline device is never a target")
        AppLanguage.with("fr") { XCTAssertEqual(HandoffPresentation.moveChoices(a)[2].label, "Old PC (hors ligne)") }
    }

    func testSourceNoticePerPhaseAndOutcome() {
        let inputs = HandoffInputs(peers: ["acc": [peer("p", "Pixel", "mobile", true)]])
        let base = SourceHandoff(call: CallID(rawValue: 1), party: "sip:x@y", profile: UUID(), targets: ["p", "unknown"], phase: .offering)
        var texts: Set<String> = []
        func note(_ s: SourceHandoff) -> HandoffPresentation.Notice {
            let n = HandoffPresentation.sourceNotice(s, inputs: inputs)
            XCTAssertFalse(n.title.isEmpty, "text for \(s)")
            texts.insert(n.title)
            return n
        }
        var cancellable = base; cancellable.canCancel = true
        let offering = note(cancellable)
        XCTAssertEqual(offering.title, "Ringing Pixel, another device…")
        XCTAssertTrue(offering.canCancel && offering.busy)
        XCTAssertFalse(note(base).canCancel, "cancel only while allowed")
        for ph in [HandoffSourcePhase.parking, .claimed, .taken, .retrieving] {
            var s = base; s.phase = ph; s.claimedBy = HandoffDevice(installationID: "p", name: "Pixel", kind: "mobile")
            _ = note(s)
        }
        var taken = base; taken.phase = .taken; taken.claimedBy = HandoffDevice(installationID: "p", name: "Pixel", kind: "mobile")
        XCTAssertEqual(note(taken).title, "Call moved to Pixel")
        for r in HandoffRetrieveReason.allCases.dropFirst() {
            var s = base; s.phase = .retrieved; s.retrieve = r
            XCTAssertEqual(note(s).kind, .back)
        }
        for f in HandoffFailure.allCases.dropFirst() {
            var s = base; s.phase = .failed; s.failure = f
            let n = note(s)
            if f == .takenOrEnded { XCTAssertEqual(n.kind, .neutral, "neutral, not an error") }
            if f == .remoteHungUp { XCTAssertEqual(n.title, "The other party hung up.") }
        }
        // Parking, Ringing, Answering, Taken, Retrieving; 6 retrieved texts; 6 failures.
        XCTAssertGreaterThanOrEqual(texts.count, 5 + 6 + 6, "distinct texts")
        for t in texts { XCTAssertFalse(t.contains("ransfer"), "never called a transfer: \(t)") }
        // The iOS background interruption is said with the outcome.
        var interrupted = base; interrupted.phase = .retrieved; interrupted.interrupted = true
        XCTAssertNotNil(HandoffPresentation.sourceNotice(interrupted, inputs: inputs).detail)
        XCTAssertNil(HandoffPresentation.sourceNotice(base, inputs: inputs).detail)
    }

    func testTakeOverStates() {
        let h = IncomingHandoff(id: "hof_1", accountID: "acc", profile: nil, from: HandoffDevice(installationID: "i", name: "Pixel", kind: "mobile"),
                                callerName: "Zoé", callerNumber: "0612", phase: .incoming)
        AppLanguage.with("fr") {
            let v = HandoffPresentation.takeOver(h)
            XCTAssertTrue(v.ringing)
            XCTAssertEqual(v.label, "Reprendre l’appel de Pixel")
            XCTAssertEqual(v.name, "Zoé")
            XCTAssertEqual(v.address, "0612")
            XCTAssertEqual(v.answerLabel, "Reprendre l’appel")
            XCTAssertEqual(v.announcement, "Appel à reprendre depuis Pixel\u{00A0}: Zoé, 0612")
            XCTAssertEqual(v.answerAccess, "Reprendre l’appel avec Zoé depuis Pixel")
        }
        XCTAssertEqual(HandoffPresentation.takeOver(h).label, "Take over call from Pixel")
        for ph in [HandoffTargetPhase.claiming, .connecting] {
            var x = h; x.phase = ph
            let b = HandoffPresentation.takeOver(x)
            XCTAssertTrue(b.busy)
            XCTAssertEqual(b.text, "Taking over the call…")
        }
        for (lost, want) in [(HandoffLostReason.takenElsewhere, "Taken on another device"), (.cancelled, "Cancelled"), (.expired, "No longer available"),
                             (.declined, "No longer available"), (.failed, "The call could not be taken over"), (.callEnded, "The call ended")] {
            var x = h; x.phase = .lost; x.lost = lost
            XCTAssertEqual(HandoffPresentation.takeOver(x).outcome, want, "\(lost)")
        }
        var c = h; c.phase = .connected
        let cv = HandoffPresentation.takeOver(c)
        XCTAssertFalse(cv.ringing || cv.busy || !cv.outcome.isEmpty, "connected: the call's card takes over")
        var noName = h; noName.callerName = ""; noName.callerNumber = ""; noName.from = HandoffDevice(installationID: "i", name: "", kind: "mobile")
        XCTAssertEqual(HandoffPresentation.takeOver(noName).name, "Unknown caller")
        XCTAssertEqual(HandoffPresentation.takeOver(noName).label, "Take over call from another device")
        XCTAssertFalse(String(describing: HandoffPresentation.takeOver(h)).contains("Zoé"), "redacted")
    }

    func testPartyMemoKeepsTheOriginalParty() {
        var st = AppState()
        st = state([
            .callState(callID: CallID(rawValue: 21), accountID: AccountID(rawValue: 1), state: .dialing, direction: .outgoing, remoteURI: "sip:705@pbx", sipStatus: 0, reason: ""),
            .callState(callID: CallID(rawValue: 30), accountID: AccountID(rawValue: 1), state: .dialing, direction: .outgoing, remoteURI: "sip:706@pbx", sipStatus: 0, reason: ""),
            .callState(callID: CallID(rawValue: 40), accountID: AccountID(rawValue: 1), state: .dialing, direction: .outgoing, remoteURI: "sip:bob@pbx", sipStatus: 0, reason: ""),
        ], base: st)
        let h = HandoffSnapshot(
            source: SourceHandoff(call: CallID(rawValue: 1), party: "\"Alice\" <sip:602@pbx>", profile: UUID(), targets: [], phase: .retrieving, retrieveCall: CallID(rawValue: 21)),
            incoming: [IncomingHandoff(id: "x", accountID: "acc", profile: nil, from: HandoffDevice(installationID: "i", name: "P", kind: "mobile"),
                                       callerName: "Zo\"é", callerNumber: "0612", phase: .connecting, call: CallID(rawValue: 30))])
        let m = PartyMemo()
        let out = m.apply(st, h)
        XCTAssertEqual(out.calls[CallID(rawValue: 21)]?.remoteURI, "\"Alice\" <sip:602@pbx>")
        XCTAssertEqual(out.calls[CallID(rawValue: 30)]?.remoteURI, "\"Zoé\" <tel:0612>")
        XCTAssertEqual(out.calls[CallID(rawValue: 40)]?.remoteURI, "sip:bob@pbx")
        XCTAssertEqual(st.calls[CallID(rawValue: 21)]?.remoteURI, "sip:705@pbx", "the core's state is not modified")
        XCTAssertEqual(m.apply(st, HandoffSnapshot()).calls[CallID(rawValue: 21)]?.remoteURI, "\"Alice\" <sip:602@pbx>", "remembered after the handoff left the snapshot")
        var gone = st
        gone.calls[CallID(rawValue: 21)] = nil
        gone.calls[CallID(rawValue: 30)] = nil
        XCTAssertEqual(m.apply(gone, HandoffSnapshot()), gone, "nothing to substitute: the same state")
        let numberOnly = HandoffSnapshot(incoming: [IncomingHandoff(id: "y", accountID: "a", profile: nil, from: HandoffDevice(installationID: "i", name: "P", kind: "mobile"),
                                                                    callerName: "", callerNumber: "0612", phase: .connected, call: CallID(rawValue: 1))])
        XCTAssertEqual(PartyMemo.partyURI(numberOnly, CallID(rawValue: 1)), "<tel:0612>")
        XCTAssertFalse(String(reflecting: m).contains("Alice"), "redacted")
    }

    private let pickupProfile = UUID(uuidString: "00000000-0000-0000-0000-00000000B001")!

    /// An account known to the engine as 7, registered, with no call.
    private func pickupState(_ registration: RegistrationState = .registered) -> AppState {
        var st = AppState()
        st.profiles = [AccountProfile(settings: StoredAccount(id: pickupProfile, username: "alice", domain: "sip.example.org"), engineID: AccountID(rawValue: 7))]
        return reduce(st, .registration(accountID: AccountID(rawValue: 7), state: registration, sipStatus: 200, reason: ""), now: Date())
    }

    func testPickupActionOfEveryCondition() {
        let codes = [pickupProfile: "**"]
        let sub = AccountID(rawValue: 7)
        let ok = PickupPresentation.action(pickupState(), codes: codes, subscription: sub, presence: .ringing, address: "sip:1001@pbx.example.org")
        XCTAssertEqual(ok, PickupAction(shown: true, account: pickupProfile, extensionNumber: "1001", dial: "**1001"))
        var cases: [(String, PickupAction)] = []
        for p in [PresenceState.available, .busy, .inCall, .away, .offline, .unknown] {
            cases.append(("presence \(p)", PickupPresentation.action(pickupState(), codes: codes, subscription: sub, presence: p, address: "1001")))
        }
        cases.append(("no code", PickupPresentation.action(pickupState(), codes: [:], subscription: sub, presence: .ringing, address: "1001")))
        cases.append(("code of another account", PickupPresentation.action(pickupState(), codes: [UUID(): "**"], subscription: sub, presence: .ringing, address: "1001")))
        cases.append(("no subscription", PickupPresentation.action(pickupState(), codes: codes, subscription: nil, presence: .ringing, address: "1001")))
        cases.append(("subscription of an unknown account", PickupPresentation.action(pickupState(), codes: codes, subscription: AccountID(rawValue: 9), presence: .ringing, address: "1001")))
        cases.append(("not registered", PickupPresentation.action(pickupState(.failed), codes: codes, subscription: sub, presence: .ringing, address: "1001")))
        for addr in ["sip:alice@pbx.example.org", "alice", "", "sip:10 01@x", "sip:100%31@x"] {
            cases.append(("address \(addr)", PickupPresentation.action(pickupState(), codes: codes, subscription: sub, presence: .ringing, address: addr)))
        }
        let full = state((1...4).map(active), base: pickupState())
        cases.append(("no free line", PickupPresentation.action(full, codes: codes, subscription: sub, presence: .ringing, address: "1001")))
        cases.append(("no state", PickupPresentation.action(nil, codes: codes, subscription: sub, presence: .ringing, address: "1001")))
        for (name, a) in cases { XCTAssertTrue(!a.shown && a.dial.isEmpty, "\(name): the action is shown: \(a)") }
        // a free line again with three live calls; an ended call does not count
        let three = state((1...3).map(active) + [active(4), .callState(callID: CallID(rawValue: 4), accountID: AccountID(rawValue: 7), state: .ended,
                                                                         direction: .outgoing, remoteURI: "sip:4@x", sipStatus: 200, reason: "")], base: pickupState())
        XCTAssertTrue(PickupPresentation.action(three, codes: codes, subscription: sub, presence: .ringing, address: "1001").shown, "an ended call takes no line")
    }

    func testPickupDialStringAndParty() {
        for (code, addr, want) in [("**", "1001", "**1001"), ("*8#", "sip:*55@x", "*8#*55"), ("8", "tel:+33123", "8+33123")] {
            XCTAssertEqual(PickupPresentation.action(pickupState(), codes: [pickupProfile: code], subscription: AccountID(rawValue: 7), presence: .ringing, address: addr).dial, want)
        }
        XCTAssertEqual(PickupPresentation.party(name: "Alice Martin", extension: "1001"), "\"Picked up from Alice Martin\" <tel:1001>")
        AppLanguage.with("fr") {
            XCTAssertEqual(PickupPresentation.party(name: "Alice Martin", extension: "1001"), "\"Intercepté depuis Alice Martin\" <tel:1001>")
            XCTAssertEqual(PickupPresentation.actionLabel, "Intercepter")
        }
        XCTAssertEqual(PickupPresentation.party(name: "Al\"ice <x>", extension: "1001"), "\"Picked up from Alice x\" <tel:1001>", "syntax characters are removed")
        XCTAssertFalse(PickupPresentation.party(name: "Alice", extension: "1001").contains("**"))
        XCTAssertEqual(PickupPresentation.actionLabel, "Pick up")
        // The CallKit path (`startCall`) passes the dial string through `DialInput.destination`: it must stay unchanged, or
        // the party announced before placing would not match the placed call.
        for dial in ["705", "*8#+1001", "**1001", "+33123"] { XCTAssertEqual(DialInput.destination(from: dial), dial) }
    }

    func testPartyMemoPickupCall() {
        let party = "\"Picked up from Alice\" <tel:1001>"
        func calls(_ list: [(Int32, String, CallDirection)]) -> AppState {
            state(list.map { .callState(callID: CallID(rawValue: $0.0), accountID: AccountID(rawValue: 1), state: .dialing, direction: $0.2,
                                        remoteURI: $0.1, sipStatus: 0, reason: "") })
        }
        // the state is first
        let m = PartyMemo()
        m.expect(dial: "sip:**1001@pbx", party: party)
        let out = m.apply(calls([(5, "sip:**1001@pbx", .outgoing), (6, "sip:**1001@pbx", .incoming)]), HandoffSnapshot())
        XCTAssertEqual(out.calls[CallID(rawValue: 5)]?.remoteURI, party)
        XCTAssertEqual(out.calls[CallID(rawValue: 6)]?.remoteURI, "sip:**1001@pbx", "not ours: incoming")
        XCTAssertEqual(m.apply(calls([(5, "\"Bob\" <sip:1002@pbx>", .outgoing)]), HandoffSnapshot()).calls[CallID(rawValue: 5)]?.remoteURI, party,
                       "the core reports another identity: the override stays")
        XCTAssertEqual(m.apply(calls([(8, "sip:**1001@pbx", .outgoing)]), HandoffSnapshot()).calls[CallID(rawValue: 8)]?.remoteURI, "sip:**1001@pbx",
                       "one announcement, one call")
        // the id is first
        let m2 = PartyMemo()
        m2.expect(dial: "sip:**1001@pbx", party: party)
        m2.bind(CallID(rawValue: 5), dial: "sip:**1001@pbx", party: party)
        _ = m2.apply(AppState(), HandoffSnapshot())   // a state older than the call: the entry is not lost
        XCTAssertEqual(m2.apply(calls([(5, "sip:**1001@pbx", .outgoing)]), HandoffSnapshot()).calls[CallID(rawValue: 5)]?.remoteURI, party)
        XCTAssertEqual(m2.apply(AppState(), HandoffSnapshot()), AppState(), "forgotten with the call")
        XCTAssertNil(m2.partyOf(CallID(rawValue: 5)))
        // refused
        let m3 = PartyMemo()
        m3.expect(dial: "**1001", party: party)
        m3.unexpect(dial: "**1001")
        let st3 = calls([(5, "sip:**1001@pbx", .outgoing)])
        XCTAssertEqual(m3.apply(st3, HandoffSnapshot()), st3, "nothing announced")
        // the dialled user is read from every shape
        for uri in ["sip:**1001@pbx", "\"x\" <sip:**1001@pbx;transport=tcp>", "**1001", "sip:**1001"] {
            let mm = PartyMemo()
            mm.expect(dial: "**1001", party: party)
            XCTAssertEqual(mm.apply(calls([(1, uri, .outgoing)]), HandoffSnapshot()).calls[CallID(rawValue: 1)]?.remoteURI, party, uri)
        }
        let mm = PartyMemo()
        mm.expect(dial: "*8#1001", party: party)
        XCTAssertEqual(mm.apply(calls([(1, "sip:*8%231001@pbx", .outgoing)]), HandoffSnapshot()).calls[CallID(rawValue: 1)]?.remoteURI, party,
                       "a percent-escaped # is read")
        // display() is pure: it learns nothing
        let pure = PartyMemo()
        pure.expect(dial: "**1001", party: party)
        let st = calls([(5, "sip:**1001@pbx", .outgoing)])
        XCTAssertEqual(pure.display(st), st)
        pure.learn(st, HandoffSnapshot())
        XCTAssertEqual(pure.display(st).calls[CallID(rawValue: 5)]?.remoteURI, party)
    }

    func testAccountSettingsValidation() {
        XCTAssertTrue(HandoffSettingsForm().canSave)
        XCTAssertTrue(HandoffSettingsForm(parkTemplate: " ", parkSlots: "").canSave, "both empty: off")
        XCTAssertTrue(HandoffSettingsForm(parkTemplate: "8{slot}", parkSlots: "701-720", pickupCode: "**").canSave)
        let cases: [(HandoffSettingsForm, HandoffSettingsForm.Field, String)] = [
            (HandoffSettingsForm(parkSlots: "701-720"), .parkTemplate, "Enter the parking code too."),
            (HandoffSettingsForm(parkTemplate: "8{slot}"), .parkSlots, "Enter the parking slots too."),
            (HandoffSettingsForm(parkTemplate: "8 {slot}", parkSlots: "1-2"), .parkTemplate, "The code must contain {slot}, with no spaces and no other braces (64 characters at most)."),
            (HandoffSettingsForm(parkTemplate: "8{slot}", parkSlots: "9-1"), .parkSlots, "Enter a range of numbers such as 701-720."),
            (HandoffSettingsForm(pickupCode: "abc"), .pickupCode, "Use 1 to 8 characters among 0-9, * and #."),
            (HandoffSettingsForm(pickupCode: "123456789"), .pickupCode, "Use 1 to 8 characters among 0-9, * and #."),
        ]
        for (f, field, text) in cases {
            XCTAssertFalse(f.canSave, "\(f) saved")
            XCTAssertEqual(f.problem(field), text)
        }
        let edit = HandoffSettingsForm(park: ParkSettings(template: "8{slot}", slots: "1-9"), pickupCode: "*8")
        XCTAssertEqual(edit.parkTemplate, "8{slot}")
        XCTAssertEqual(edit.parkSlots, "1-9")
        XCTAssertEqual(edit.pickupCode, "*8")
        let fr = AppLanguage.with("fr") { HandoffSettingsForm(parkTemplate: "8 {slot}", parkSlots: "1-2").problem(.parkTemplate) }
        XCTAssertEqual(fr, "Le code doit contenir {slot}, sans espace ni autre accolade (64 caractères au plus).")
    }

    func testSettingsAreKeptPerAccountAndClearedWithIt() throws {
        let suite = "handoff-prefs-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let p = HandoffPrefs(defaults: defaults, identity: AppIdentity(bundleIdentifier: "org.dringg.phone.test"))
        let a = UUID(), b = UUID()
        XCTAssertEqual(p.setPark(a, ParkSettings(template: " 8{slot} ", slots: " 701-720 ")), .ok)
        XCTAssertEqual(p.park(a), ParkSettings(template: "8{slot}", slots: "701-720"))
        XCTAssertEqual(p.park(b), ParkSettings())
        XCTAssertEqual(p.setPark(a, ParkSettings(template: "8{slot}", slots: "x")), .slotsInvalid, "nothing saved when invalid")
        XCTAssertEqual(p.park(a), ParkSettings(template: "8{slot}", slots: "701-720"))
        XCTAssertEqual(p.setPickupCode(a, " ** "), .ok)
        XCTAssertEqual(p.pickupCode(a), "**")
        XCTAssertEqual(p.setPickupCode(a, "x"), .invalid)
        XCTAssertEqual(p.pickupCode(a), "**")
        XCTAssertEqual(defaults.string(forKey: "org.dringg.phone.test.pref.pickup.code.\(a.uuidString)"), "**")
        func keys() -> [String] { defaults.dictionaryRepresentation().keys.filter { $0.hasPrefix("org.dringg.phone.test.") } }
        XCTAssertEqual(p.setPark(a, ParkSettings()), .ok)
        XCTAssertEqual(p.setPickupCode(a, ""), .ok)
        XCTAssertTrue(keys().isEmpty, "empty settings leave no key")
        p.setPark(b, ParkSettings(template: "9{slot}", slots: "1-2"))
        p.setPickupCode(b, "*8")
        XCTAssertEqual(keys().count, 3)
        p.clear(b)
        XCTAssertTrue(keys().isEmpty, "cleared with the account")
    }
}
