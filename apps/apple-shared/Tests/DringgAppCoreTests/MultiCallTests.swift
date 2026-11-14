import DringgKit
import XCTest
@testable import DringgAppCore

/// Audio-focus derivation (core policy in dringg.h "Multiple calls and audio focus") and the row actions of the Calls tab.
final class MultiCallReducerTests: XCTestCase {
    let t0 = Date(timeIntervalSince1970: 1_000)
    let acc = AccountID(rawValue: 1)
    let a = CallID(rawValue: 1), b = CallID(rawValue: 2), c = CallID(rawValue: 3)

    func cs(_ id: CallID, _ s: CallState, dir: CallDirection = .outgoing, status: Int32 = 0) -> Event {
        .callState(callID: id, accountID: acc, state: s, direction: dir, remoteURI: "sip:\(id.rawValue)@x", sipStatus: status, reason: "")
    }
    func media(_ id: CallID, _ m: MediaState) -> Event { .callMedia(callID: id, state: m, srtpActive: true, codec: "opus") }
    func fold(_ events: [Event]) -> AppState { events.reduce(AppState()) { reduce($0, $1, now: t0) } }

    /// Table: event sequence -> (focus, expected rows' actions by call id).
    func testFocusTable() {
        struct Row { let name: String; let events: [Event]; let focus: CallID?; let held: Set<CallID>; let unfocusedActive: Set<CallID> }
        let rows: [Row] = [
            Row(name: "first call answered", events: [cs(a, .dialing), cs(a, .active), media(a, .active)], focus: a, held: [], unfocusedActive: []),
            Row(name: "dialling alone never takes the focus",
                events: [cs(a, .active), media(a, .active), cs(b, .dialing), cs(b, .ringing)], focus: a, held: [], unfocusedActive: []),
            Row(name: "answer during active call: other becomes localHold, answered call focused",
                events: [cs(a, .active), media(a, .active), cs(b, .incoming, dir: .incoming), cs(b, .active, dir: .incoming),
                         media(b, .active), media(a, .localHold)], focus: b, held: [a], unfocusedActive: []),
            Row(name: "call waiting that only rings does not take the focus",
                events: [cs(a, .active), media(a, .active), cs(b, .incoming, dir: .incoming)], focus: a, held: [], unfocusedActive: []),
            Row(name: "resume swap: resumed call focused, the other held",
                events: [cs(a, .active), media(a, .active), cs(b, .active), media(b, .active), media(a, .localHold),
                         media(a, .active), media(b, .localHold)], focus: a, held: [b], unfocusedActive: []),
            Row(name: "swap events in the other order",
                events: [cs(a, .active), media(a, .active), cs(b, .active), media(b, .active), media(a, .localHold),
                         media(b, .localHold), media(a, .active)], focus: a, held: [b], unfocusedActive: []),
            Row(name: "focused call ends: nothing resumes, no focus",
                events: [cs(a, .active), media(a, .active), cs(b, .active), media(b, .active), media(a, .localHold), cs(b, .ended, status: 200)],
                focus: nil, held: [a], unfocusedActive: []),
            Row(name: "automatic hold refused: first call stays ACTIVE but is no longer focused",
                events: [cs(a, .active), media(a, .active), cs(b, .active), media(b, .active)],
                focus: b, held: [], unfocusedActive: [a]),
            Row(name: "early media of a second outgoing call takes the focus while it is still ringing",
                events: [cs(a, .active), media(a, .active), cs(b, .dialing), cs(b, .ringing), media(b, .active), media(a, .localHold)],
                focus: b, held: [a], unfocusedActive: []),
            Row(name: "user holds the focused call: it stays 'focused' but is held",
                events: [cs(a, .active), media(a, .active), media(a, .localHold)], focus: a, held: [a], unfocusedActive: []),
            Row(name: "repeated ACTIVE for the unfocused call does not steal the focus",
                events: [cs(a, .active), media(a, .active), cs(b, .active), media(b, .active), media(a, .active)],
                focus: b, held: [], unfocusedActive: [a]),
            Row(name: "remote resume does not take the focus",
                events: [cs(a, .active), media(a, .active), cs(b, .active), media(b, .active), media(a, .remoteHold), media(a, .active)],
                focus: b, held: [], unfocusedActive: [a]),
        ]
        for r in rows {
            let s = fold(r.events)
            XCTAssertEqual(s.audioFocus, r.focus, r.name)
            for id in [a, b] where s.calls[id] != nil && !(s.calls[id]!.isEnded) {
                let call = s.calls[id]!
                XCTAssertEqual(call.mediaState == .localHold, r.held.contains(id), "\(r.name): held \(id)")
                let badge = CallListPresentation.state(for: call, audioFocus: s.audioFocus)
                XCTAssertEqual(badge.text == "Active (not on speaker)", r.unfocusedActive.contains(id), "\(r.name): unfocused \(id)")
            }
        }
    }

    func testFocusedCallEndedThenHeldCallsListSwitchProminent() {
        let s = fold([cs(a, .active), media(a, .active), cs(b, .active), media(b, .active), media(a, .localHold), cs(b, .ended)])
        XCTAssertNil(s.audioFocus)
        XCTAssertFalse(s.hasCallOnSpeaker)
        let rows = CallListPresentation.rows(s)
        let ra = rows.first { $0.id == a }!
        XCTAssertEqual(ra.actions, [.switchTo, .transfer, .hangUp])
        XCTAssertEqual(ra.prominent, .switchTo)
        XCTAssertNotNil(CallListPresentation.nothingOnSpeakerHint(s))
        XCTAssertNil(CallListPresentation.expandedCallID(s), "a held call stays a row so Switch is visible")
        let dialing = fold([cs(a, .dialing)])
        XCTAssertEqual(CallListPresentation.expandedCallID(dialing), a)
    }

    func testRowActionMapping() {
        func info(_ st: CallState, _ m: MediaState) -> CallInfo {
            var c = fold([cs(a, st), media(a, m)]).calls[a]!
            c.state = st; c.mediaState = m; return c
        }
        XCTAssertEqual(CallListPresentation.actions(for: info(.incoming, .none), audioFocus: nil), [.answer, .decline])
        XCTAssertEqual(CallListPresentation.actions(for: info(.dialing, .none), audioFocus: nil), [.hangUp])
        XCTAssertEqual(CallListPresentation.actions(for: info(.ringing, .active), audioFocus: a), [.hangUp])
        XCTAssertEqual(CallListPresentation.actions(for: info(.connecting, .none), audioFocus: nil), [.hangUp])
        XCTAssertEqual(CallListPresentation.actions(for: info(.active, .active), audioFocus: a), [.hold, .transfer, .hangUp])
        XCTAssertEqual(CallListPresentation.actions(for: info(.active, .active), audioFocus: b), [.switchTo, .hold, .transfer, .hangUp])
        XCTAssertEqual(CallListPresentation.actions(for: info(.active, .active), audioFocus: nil), [.switchTo, .hold, .transfer, .hangUp])
        XCTAssertEqual(CallListPresentation.actions(for: info(.active, .localHold), audioFocus: b), [.switchTo, .transfer, .hangUp])
        XCTAssertEqual(CallListPresentation.actions(for: info(.active, .localHold), audioFocus: a), [.switchTo, .transfer, .hangUp])
        XCTAssertEqual(CallListPresentation.actions(for: info(.active, .remoteHold), audioFocus: a), [.transfer, .hangUp])
        XCTAssertEqual(CallListPresentation.actions(for: info(.active, .remoteHold), audioFocus: b), [.switchTo, .transfer, .hangUp])
        XCTAssertEqual(CallListPresentation.actions(for: info(.active, .error), audioFocus: a), [.transfer, .hangUp])
        XCTAssertEqual(CallListPresentation.actions(for: info(.ended, .none), audioFocus: nil), [.dismiss])
        for st in [CallState.incoming, .dialing, .ringing, .connecting, .active, .ended] {
            for m in [MediaState.none, .active, .localHold, .remoteHold, .error] {
                let acts = CallListPresentation.actions(for: info(st, m), audioFocus: a)
                XCTAssertFalse(acts.contains { "\($0)" == "merge" }, "no conference/merge exists")
                XCTAssertEqual(acts.contains(.transfer), st == .active, "blind transfer only on ACTIVE calls: \(st) \(m)")
            }
        }
    }

    func testIncomingRowIsAnswerDeclineAndAnswerProminent() {
        let s = fold([cs(a, .active), media(a, .active), cs(b, .incoming, dir: .incoming)])
        let rows = CallListPresentation.rows(s)
        XCTAssertEqual(rows.first { $0.id == b }?.actions, [.answer, .decline])
        XCTAssertEqual(rows.first { $0.id == b }?.prominent, .answer)
        XCTAssertEqual(rows.first { $0.id == a }?.actions, [.hold, .transfer, .hangUp])
        XCTAssertNil(rows.first { $0.id == a }?.prominent)
        XCTAssertEqual(rows.first { $0.id == a }?.onSpeaker, true)
        XCTAssertEqual(CallListPresentation.expandedCallID(s), a)
    }

    func testUnfocusedActiveBadgeIsTruthful() {
        let s = fold([cs(a, .active), media(a, .active), cs(b, .active), media(b, .active)])
        let r = CallListPresentation.rows(s).first { $0.id == a }!
        XCTAssertEqual(r.state.text, "Active (not on speaker)")
        XCTAssertTrue(r.state.detail?.contains("silence") == true)
        XCTAssertEqual(r.actions, [.switchTo, .hold, .transfer, .hangUp])
    }

    func testDTMFTargetIsFocusedCallOnly() {
        var s = fold([cs(a, .active), media(a, .active), cs(b, .active), media(b, .active)])
        XCTAssertEqual(DialInput.dtmfTarget(s.audioFocusCall), b)
        s = reduce(s, media(b, .localHold), now: t0)
        XCTAssertNil(DialInput.dtmfTarget(s.audioFocusCall), "focused but held: no tones")
        s = reduce(s, cs(b, .ended), now: t0)
        XCTAssertNil(DialInput.dtmfTarget(s.audioFocusCall), "focused call ended: tones go nowhere, not to another call")
    }

    func testAudioDevicesChangedBumpsRevisionOnly() {
        let s = fold([cs(a, .active), media(a, .active)])
        let n = reduce(s, .audioDevicesChanged, now: t0)
        XCTAssertEqual(n.audioDevicesRevision, 1)
        var expected = s; expected.audioDevicesRevision = 1
        XCTAssertEqual(n, expected)
    }

    func testFourCallLimitInState() {
        var s = AppState()
        for i in 1...4 { s = reduce(s, cs(CallID(rawValue: Int32(i)), .ringing), now: t0) }
        XCTAssertEqual(s.liveCalls.count, 4); XCTAssertFalse(s.canPlaceCall)
        s = reduce(s, cs(CallID(rawValue: 1), .ended), now: t0)
        XCTAssertTrue(s.canPlaceCall)
        XCTAssertEqual(CallListPresentation.rows(s).count, 4, "the ended call stays listed until dismissed")
    }
}

@MainActor
final class MultiCallStoreTests: XCTestCase {
    let acc = AccountID(rawValue: 1)
    func waitUntil(_ cond: @escaping @MainActor () -> Bool) async -> Bool {
        let end = Date().addingTimeInterval(5)
        while Date() < end { if cond() { return true }; try? await Task.sleep(nanoseconds: 10_000_000) }
        return cond()
    }

    func testSwitchSendsResumeAndMovesFocus_AnswerDoesNotHoldFirst() async {
        let fake = FakeEngine(); let store = AppStore(factory: { fake })
        await store.start()
        let a = CallID(rawValue: 1), b = CallID(rawValue: 2)
        for (id, st) in [(a, CallState.active), (b, .incoming)] {
            fake.send(.callState(callID: id, accountID: acc, state: st, direction: id == a ? .outgoing : .incoming, remoteURI: "sip:x", sipStatus: 0, reason: ""))
        }
        fake.send(.callMedia(callID: a, state: .active, srtpActive: true, codec: "opus"))
        _ = await waitUntil { store.state.audioFocus == a && store.calls[b] != nil }
        await store.answer(b)
        XCTAssertEqual(fake.calls, ["answer:2"], "no app-side hold before answering: the core holds the other call")
        // the core: b answered -> b ACTIVE, a held
        fake.send(.callState(callID: b, accountID: acc, state: .active, direction: .incoming, remoteURI: "sip:x", sipStatus: 200, reason: ""))
        fake.send(.callMedia(callID: b, state: .active, srtpActive: true, codec: "opus"))
        fake.send(.callMedia(callID: a, state: .localHold, srtpActive: true, codec: "opus"))
        _ = await waitUntil { store.state.audioFocus == b && store.calls[a]?.mediaState == .localHold }
        XCTAssertEqual(store.state.audioFocus, b)
        await store.switchTo(a)
        XCTAssertEqual(fake.calls.last, "hold:1:false", "Switch = setHold(false)")
        XCTAssertEqual(store.state.audioFocus, a)
        await store.hold(a)
        XCTAssertEqual(fake.calls.last, "hold:1:true")
        XCTAssertTrue(store.calls[a]!.holdRequested)
        await store.shutdown()
    }

    func testSwitchOnUnfocusedActiveCallMovesFocusWithoutEvent() async {
        let fake = FakeEngine(); let store = AppStore(factory: { fake })
        await store.start()
        let a = CallID(rawValue: 1), b = CallID(rawValue: 2)
        for id in [a, b] {
            fake.send(.callState(callID: id, accountID: acc, state: .active, direction: .outgoing, remoteURI: "sip:x", sipStatus: 200, reason: ""))
            fake.send(.callMedia(callID: id, state: .active, srtpActive: true, codec: "opus"))
        }
        _ = await waitUntil { store.state.audioFocus == b }
        await store.switchTo(a)
        XCTAssertEqual(store.state.audioFocus, a)
        await store.shutdown()
    }
}
