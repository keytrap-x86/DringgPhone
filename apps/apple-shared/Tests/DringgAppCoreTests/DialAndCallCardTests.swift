@testable import DringgKit
import XCTest
@testable import DringgAppCore

private func call(_ state: CallState, media: MediaState = .none, dir: CallDirection = .outgoing, srtp: Bool = false,
                  codec: String = "", status: Int32 = 0, reason: String = "", start: Date? = nil, end: Date? = nil,
                  held: Bool = false, muted: Bool = false, uri: String = "sip:600@pbx") -> CallInfo {
    CallInfo(id: CallID(rawValue: 1), accountID: AccountID(rawValue: 1), direction: dir, remoteURI: uri, state: state,
             mediaState: media, codec: codec, srtpActive: srtp, holdRequested: held, muteRequested: muted, startTime: start,
             endTime: end, sipStatus: status, reason: reason, sequence: 0)
}

final class DialInputTests: XCTestCase {
    func testDestinationOnlyTrims() {
        XCTAssertEqual(DialInput.destination(from: "  600 \n"), "600")
        XCTAssertEqual(DialInput.destination(from: "sip:a b@x"), "sip:a b@x", "inner content untouched: the core validates")
        XCTAssertEqual(DialInput.destination(from: "(555) 12"), "(555) 12")
    }

    func testPasteSanitising() {
        XCTAssertEqual(DialInput.sanitisePaste(" (555) 123-4567\n"), "5551234567")
        XCTAssertEqual(DialInput.sanitisePaste("+49 30 1234.5678"), "+493012345678")
        XCTAssertEqual(DialInput.sanitisePaste("sip:alice@example.com\r\n"), "sip:alice@example.com")
        XCTAssertEqual(DialInput.sanitisePaste("sip:a@x\r\nInjected: header"), "sip:a@xInjected: header", "CR/LF removed")
        XCTAssertEqual(DialInput.sanitisePaste("alice@example.com"), "alice@example.com")
        XCTAssertEqual(DialInput.sanitisePaste("   "), "")
    }

    func testOnlyMultiCharacterChangesAreSanitised() {
        XCTAssertEqual(DialInput.sanitiseChange(old: "55", new: "555"), "555")
        XCTAssertEqual(DialInput.sanitiseChange(old: "", new: "(555) 1"), "5551")
        XCTAssertEqual(DialInput.sanitiseChange(old: "5", new: "5 "), "5 ", "typing is never rewritten")
    }

    func testKeysAndLabels() {
        XCTAssertEqual(DialInput.keys.map { String($0.digit) }.joined(), "123456789*0#")
        XCTAssertEqual(DialInput.keys[1].letters, "ABC")
        XCTAssertEqual(DialInput.accessibilityLabel(digit: "2", letters: "ABC"), "2, A B C")
        XCTAssertEqual(DialInput.accessibilityLabel(digit: "*", letters: ""), "star")
        XCTAssertEqual(DialInput.accessibilityLabel(digit: "#", letters: ""), "pound")
        XCTAssertEqual(DialInput.accessibilityLabel(digit: "0", letters: "+"), "0")
    }

    func testDTMFTargetOnlyForConnectedUnheldCall() {
        XCTAssertNotNil(DialInput.dtmfTarget(call(.active, media: .active)))
        XCTAssertNil(DialInput.dtmfTarget(call(.active)), "the core refuses tones until media is ACTIVE")
        XCTAssertNil(DialInput.dtmfTarget(nil))
        XCTAssertNil(DialInput.dtmfTarget(call(.dialing)))
        XCTAssertNil(DialInput.dtmfTarget(call(.ringing)))
        XCTAssertNil(DialInput.dtmfTarget(call(.ended)))
        XCTAssertNil(DialInput.dtmfTarget(call(.active, media: .localHold)))
        XCTAssertNil(DialInput.dtmfTarget(call(.active, media: .remoteHold)))
    }

    func testDisabledReasons() {
        func r(_ e: EngineStatus = .running, accounts: Bool = true, reg: Bool = true, text: String = "600", placing: Bool = false) -> String? {
            DialInput.callDisabledReason(engine: e, hasAccounts: accounts, hasRegistered: reg, text: text, placing: placing)
        }
        XCTAssertNil(r())
        XCTAssertEqual(r(accounts: false, reg: false), "Add an account first.")
        XCTAssertEqual(r(reg: false), "No account is registered.")
        XCTAssertEqual(r(text: "  "), "Enter a number or address.")
        XCTAssertNotNil(r(.starting)); XCTAssertNotNil(r(.stopped)); XCTAssertNotNil(r(placing: true))
        XCTAssertNil(DialInput.callDisabledReason(engine: .running, hasAccounts: true, hasRegistered: true, text: "6", placing: false, liveCalls: 3))
        XCTAssertEqual(DialInput.callDisabledReason(engine: .running, hasAccounts: true, hasRegistered: true, text: "6", placing: false, liveCalls: 4),
                       "Maximum of 4 calls reached. End a call first.")
    }
}

@MainActor
final class DialPadModelTests: XCTestCase {
    func setup() async throws -> (AppStore, FakeEngine, DialPadModel, StoredAccount) {
        let fake = FakeEngine(); fake.autoIncrement = true
        let store = AppStore(factory: { fake })
        await store.start()
        let s = StoredAccount(username: "1003", domain: "pbx")
        _ = await store.saveAccount(s, password: nil)
        fake.send(.registration(accountID: AccountID(rawValue: 1), state: .registered, sipStatus: 200, reason: "OK"))
        try await wait { !store.state.dialableProfiles.isEmpty }
        return (store, fake, DialPadModel(store: store), s)
    }
    func wait(_ c: @escaping @MainActor () -> Bool) async throws {
        let end = Date().addingTimeInterval(5)
        while !c() && Date() < end { try await Task.sleep(nanoseconds: 10_000_000) }
        XCTAssertTrue(c())
    }

    func testDigitsAreAppendedAndCallPassesTrimmedDestination() async throws {
        let (store, fake, m, _) = try await setup()
        for k in " 600" { await m.press(k) }
        XCTAssertEqual(m.text, " 600")
        XCTAssertNil(m.disabledReason)
        await m.call()
        XCTAssertTrue(fake.calls.contains("makeCall:1:600"))
        XCTAssertEqual(m.text, "", "cleared after the call was placed")
        XCTAssertNil(m.error)
        await store.shutdown()
    }

    func testCoreErrorShownInline() async throws {
        let (store, fake, m, _) = try await setup()
        m.text = "bad dest"
        fake.failWith = DringgError(rawStatus: 1, code: .invalidArgument, message: "invalid destination")
        await m.call()
        XCTAssertTrue(m.error?.detail.contains("invalid destination") == true)
        XCTAssertEqual(m.text, "bad dest", "input kept so the user can fix it")
        XCTAssertNil(store.lastError, "inline, not the global banner")
        m.textChanged(old: "bad dest", new: "bad destx")
        XCTAssertNil(m.error)
        fake.failWith = nil
        await store.shutdown()
    }

    func testPadSendsDTMFDuringActiveCallInsteadOfEditingField() async throws {
        let (store, fake, m, _) = try await setup()
        fake.send(.callState(callID: CallID(rawValue: 10), accountID: AccountID(rawValue: 1), state: .active, direction: .outgoing,
                             remoteURI: "sip:600@pbx", sipStatus: 200, reason: "OK"))
        fake.send(.callMedia(callID: CallID(rawValue: 10), state: .active, srtpActive: false, codec: "PCMU"))
        try await wait { store.dtmfTarget != nil }
        await m.press("5"); await m.press("#")
        XCTAssertEqual(fake.calls.filter { $0.hasPrefix("dtmf") }, ["dtmf:10:5", "dtmf:10:#"])
        XCTAssertEqual(m.text, ""); XCTAssertEqual(m.sentTones, "5#")
        m.longPressZero()
        XCTAssertEqual(m.text, "", "+ is not a DTMF character and is not typed during a call")
        await store.shutdown()
    }

    func testPadCanDialSecondCallWhenModeIsDialAndTonesGoToFocusedCallOnly() async throws {
        let (store, fake, m, _) = try await setup()
        let a = CallID(rawValue: 10), b = CallID(rawValue: 11)
        func cs(_ id: CallID) -> Event { .callState(callID: id, accountID: AccountID(rawValue: 1), state: .active, direction: .outgoing, remoteURI: "sip:600@pbx", sipStatus: 200, reason: "") }
        fake.send(cs(a)); fake.send(.callMedia(callID: a, state: .active, srtpActive: false, codec: "PCMU"))
        fake.send(cs(b)); fake.send(.callMedia(callID: b, state: .active, srtpActive: false, codec: "PCMU"))   // b takes the focus
        fake.send(.callMedia(callID: a, state: .localHold, srtpActive: false, codec: ""))
        try await wait { store.calls[a]?.mediaState == .localHold && store.state.audioFocus == b }
        XCTAssertEqual(store.dtmfTarget, b)
        await m.press("7")
        XCTAssertEqual(fake.calls.filter { $0.hasPrefix("dtmf") }, ["dtmf:11:7"], "tones go to the focused call only")
        m.padMode = .dial
        XCTAssertFalse(m.padSendsTones)
        await m.press("6"); await m.press("0"); await m.press("0")
        XCTAssertEqual(m.text, "600")
        XCTAssertNil(m.disabledReason, "dial pad stays usable during a call")
        await store.shutdown()
    }

    func testCallDisabledAtFourCallsWithReason() async throws {
        let (store, fake, m, _) = try await setup()
        for i in 0..<4 {
            fake.send(.callState(callID: CallID(rawValue: Int32(20 + i)), accountID: AccountID(rawValue: 1), state: .ringing, direction: .outgoing, remoteURI: "sip:600@pbx", sipStatus: 0, reason: ""))
        }
        try await wait { store.state.liveCalls.count == 4 }
        m.text = "600"
        XCTAssertEqual(m.disabledReason, "Maximum of 4 calls reached. End a call first.")
        XCTAssertFalse(store.state.canPlaceCall)
        fake.send(.callState(callID: CallID(rawValue: 20), accountID: AccountID(rawValue: 1), state: .ended, direction: .outgoing, remoteURI: "sip:600@pbx", sipStatus: 487, reason: ""))
        try await wait { store.state.liveCalls.count == 3 }
        XCTAssertNil(m.disabledReason)
        await store.shutdown()
    }

    func testPadEditsFieldWhenNoCall() async throws {
        let (store, fake, m, _) = try await setup()
        await m.press("1"); await m.press("*")
        XCTAssertEqual(m.text, "1*"); XCTAssertTrue(fake.calls.filter { $0.hasPrefix("dtmf") }.isEmpty)
        m.backspace(); XCTAssertEqual(m.text, "1")
        await store.shutdown()
    }

    func testLongPressZeroYieldsPlusAndSuppressesDigit() async throws {
        let (store, _, m, _) = try await setup()
        m.longPressZero(); await m.press("0")
        XCTAssertEqual(m.text, "+")
        await m.press("0"); XCTAssertEqual(m.text, "+0")
        await store.shutdown()
    }

    func testAccountSelectorOnlyWithSeveralRegisteredAccounts() async throws {
        let (store, fake, m, first) = try await setup()
        XCTAssertFalse(m.showsAccountSelector)
        let second = StoredAccount(username: "1004", domain: "pbx")
        _ = await store.saveAccount(second, password: nil)
        XCTAssertFalse(m.showsAccountSelector, "second is not registered yet")
        fake.send(.registration(accountID: AccountID(rawValue: 2), state: .registered, sipStatus: 200, reason: "OK"))
        try await wait { store.state.dialableProfiles.count == 2 }
        XCTAssertTrue(m.showsAccountSelector)
        XCTAssertEqual(m.effectiveProfile?.id, first.id)
        m.selectedProfile = second.id
        XCTAssertEqual(m.effectiveProfile?.id, second.id)
        m.text = "600"; await m.call()
        XCTAssertTrue(fake.calls.contains("makeCall:2:600"))
        await store.shutdown()
    }

    func testCallDisabledWithoutRegisteredAccount() async throws {
        let store = AppStore(factory: { FakeEngine() }); await store.start()
        let m = DialPadModel(store: store); m.text = "600"
        XCTAssertEqual(m.disabledReason, "Add an account first.")
        await m.call()
        XCTAssertNil(m.error)
        await store.shutdown()
    }
}

final class CallCardPresentationTests: XCTestCase {
    let t0 = Date(timeIntervalSince1970: 1_000)

    func testDurationFormat() {
        XCTAssertEqual(DurationFormat.string(0), "00:00")
        XCTAssertEqual(DurationFormat.string(59.9), "00:59")
        XCTAssertEqual(DurationFormat.string(61), "01:01")
        XCTAssertEqual(DurationFormat.string(3599), "59:59")
        XCTAssertEqual(DurationFormat.string(3600), "1:00:00")
        XCTAssertEqual(DurationFormat.string(3725), "1:02:05")
        XCTAssertEqual(DurationFormat.string(-4), "00:00")
    }

    func testRemotePartyNames() {
        XCTAssertEqual(RemoteParty.name(from: "sip:600@pbx"), "600@pbx")
        XCTAssertEqual(RemoteParty.name(from: "\"Alice\" <sip:1001@pbx>"), "Alice")
        XCTAssertEqual(RemoteParty.name(from: "<sip:1001@pbx;transport=tcp>"), "1001@pbx")
        XCTAssertEqual(RemoteParty.name(from: ""), "Unknown")
    }

    func testStateTable() {
        func p(_ c: CallInfo) -> CallCardPresentation { .make(c, accountTitle: "Acc") }
        let dialing = p(call(.dialing))
        XCTAssertEqual(dialing.actions, [.hangUp]); XCTAssertFalse(dialing.showsDuration); XCTAssertEqual(dialing.security, .hidden)
        XCTAssertEqual(dialing.state.text, "Calling…")
        let ringing = p(call(.ringing, codec: "opus/48000"))
        XCTAssertEqual(ringing.actions, [.hangUp]); XCTAssertEqual(ringing.codec, "opus/48000")
        XCTAssertNil(p(call(.ringing)).codec)
        let inc = p(call(.incoming, dir: .incoming))
        XCTAssertEqual(inc.actions, [.answer, .decline]); XCTAssertFalse(inc.showsDuration)
        let conn = p(call(.connecting))
        XCTAssertEqual(conn.actions, [.hangUp]); XCTAssertTrue(conn.showsDuration); XCTAssertEqual(conn.security, .hidden)
        let act = p(call(.active, media: .active, srtp: true, codec: "PCMU", start: t0))
        XCTAssertEqual(act.actions, [.mute, .hold, .transfer, .keypad, .hangUp]); XCTAssertTrue(act.showsDuration)
        XCTAssertEqual(act.codec, "PCMU"); XCTAssertEqual(act.state.text, "Connected"); XCTAssertEqual(act.accountTitle, "Acc")
        XCTAssertEqual(p(call(.active, media: .active, muted: true)).state.text, "Muted")
        XCTAssertTrue(p(call(.active, media: .active, muted: true)).muted)
        let lh = p(call(.active, media: .localHold, held: true))
        XCTAssertEqual(lh.actions, [.hold, .transfer, .hangUp]); XCTAssertTrue(lh.holdIsResume); XCTAssertEqual(lh.state.text, "On hold")
        let rh = p(call(.active, media: .remoteHold))
        XCTAssertEqual(rh.actions, [.hold, .transfer, .hangUp]); XCTAssertFalse(rh.holdIsResume); XCTAssertEqual(rh.state.text, "Held by remote")
        let err = p(call(.active, media: .error))
        XCTAssertEqual(err.actions, [.hold, .transfer, .hangUp]); XCTAssertEqual(err.state.text, "No audio")
        XCTAssertTrue(p(call(.active, media: .none)).actions.contains(.mute), "active before the first media event")
        for st in [CallState.dialing, .ringing, .incoming, .connecting, .ended] {
            XCTAssertFalse(p(call(st)).actions.contains(.transfer), "blind transfer needs an ACTIVE call: \(st)")
        }
    }

    func testSecurityIndicatorNeverImpliesSecurityWithoutSRTP() {
        func sec(_ c: CallInfo) -> CallCardPresentation.Security { CallCardPresentation.make(c, accountTitle: nil).security }
        XCTAssertEqual(sec(call(.active, media: .active, srtp: true)), .encrypted)
        XCTAssertEqual(sec(call(.active, media: .active, srtp: false)), .notEncrypted)
        XCTAssertEqual(sec(call(.active, media: .localHold, srtp: false)), .notEncrypted)
        XCTAssertEqual(sec(call(.active, media: .none, srtp: false)), .hidden, "no media info yet: say nothing")
        XCTAssertEqual(sec(call(.active, media: .none, srtp: true)), .hidden)
        XCTAssertEqual(sec(call(.dialing, srtp: true)), .hidden)
        XCTAssertEqual(sec(call(.ended, srtp: true)), .hidden)
        XCTAssertEqual(CallCardPresentation.make(call(.active, media: .active, srtp: false), accountTitle: nil).securityText, "Not encrypted")
        XCTAssertEqual(CallCardPresentation.make(call(.active, media: .active, srtp: true), accountTitle: nil).securityText, "Encrypted (SRTP)")
    }

    func testEndedCardsAndCollapseTiming() {
        func p(_ c: CallInfo) -> CallCardPresentation { .make(c, accountTitle: nil) }
        let normal = p(call(.ended, status: 200, start: t0, end: t0 + 5))
        XCTAssertEqual(normal.actions, [.dismiss]); XCTAssertTrue(normal.showsDuration)
        XCTAssertEqual(normal.autoDismissAfter, 3); XCTAssertEqual(normal.state.text, "Call ended")
        XCTAssertEqual(p(call(.ended, status: 486)).state.text, "Busy"); XCTAssertEqual(p(call(.ended, status: 486)).autoDismissAfter, 3)
        XCTAssertEqual(p(call(.ended, status: 603)).state.text, "Declined")
        XCTAssertFalse(p(call(.ended, status: 486)).showsDuration, "never connected: no duration")
        let failed = p(call(.ended, status: 404, reason: "Not Found"))
        XCTAssertEqual(failed.state.text, "Number or address not reachable"); XCTAssertEqual(failed.state.technicalDetail, "SIP 404 Not Found"); XCTAssertNil(failed.autoDismissAfter, "failure reasons are never hidden by a timer")
        let missed = p(call(.ended, dir: .incoming, status: 487))
        XCTAssertEqual(missed.state.text, "Missed call"); XCTAssertNil(missed.autoDismissAfter)
        let c = call(.ended, start: t0, end: t0 + 75)
        XCTAssertEqual(c.duration(at: t0 + 9999), 75, "frozen at the end time")
    }

    func testHoldLabelFollowsRequestedFlagImmediately() {
        let p = CallCardPresentation.make(call(.active, media: .active, held: true), accountTitle: nil)
        XCTAssertTrue(p.holdIsResume)
    }
}
