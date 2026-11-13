import DringgKit
import XCTest
@testable import DringgPhoneUI

final class ReducerTests: XCTestCase {
    let t0 = Date(timeIntervalSince1970: 1_000)
    let acc = AccountID(rawValue: 1)
    let call = CallID(rawValue: 7)

    func cs(_ s: CallState, dir: CallDirection = .outgoing, uri: String = "sip:600@x", status: Int32 = 0, reason: String = "",
            call: CallID? = nil) -> Event {
        .callState(callID: call ?? self.call, accountID: acc, state: s, direction: dir, remoteURI: uri, sipStatus: status, reason: reason)
    }
    func fold(_ events: [(Event, TimeInterval)]) -> AppState {
        events.reduce(AppState()) { reduce($0, $1.0, now: t0.addingTimeInterval($1.1)) }
    }

    // MARK: registration

    func testRegistrationCreatesAccountFromEventBeforeAddReturns() {
        var s = reduce(AppState(), .registration(accountID: acc, state: .inProgress, sipStatus: 0, reason: ""), now: t0)
        XCTAssertEqual(s.accounts[acc]?.registration, .inProgress)
        XCTAssertNil(s.accounts[acc]?.config)
        var cfg = AccountConfiguration(username: "1003", domain: "127.0.0.1"); cfg.password = "secret"
        s.accountAdded(acc, config: AccountSummary(cfg))
        XCTAssertEqual(s.accounts[acc]?.config?.username, "1003")
        XCTAssertEqual(s.accounts[acc]?.registration, .inProgress, "config merge keeps event state")
    }

    func testRegistrationTransitionsAndDuplicates() {
        let reg = Event.registration(accountID: acc, state: .registered, sipStatus: 200, reason: "OK")
        let once = fold([(reg, 0)])
        let twice = fold([(reg, 0), (reg, 1)])
        XCTAssertEqual(once, twice)
        let failed = reduce(twice, .registration(accountID: acc, state: .failed, sipStatus: 403, reason: "Forbidden"), now: t0)
        XCTAssertEqual(failed.accounts[acc]?.registration, .failed)
        XCTAssertEqual(failed.accounts[acc]?.lastSIPStatus, 403)
        XCTAssertEqual(failed.accounts[acc]?.lastReason, "Forbidden")
    }

    func testUnknownRegistrationStateIsStored() {
        let s = reduce(AppState(), .registration(accountID: acc, state: .unknown(42), sipStatus: 0, reason: ""), now: t0)
        XCTAssertEqual(s.accounts[acc]?.registration, .unknown(42))
    }

    func testLateRegistrationEventForRemovedAccountIgnored() {
        var s = fold([(.registration(accountID: acc, state: .registered, sipStatus: 200, reason: ""), 0)])
        s.accountRemoved(acc)
        XCTAssertNil(s.accounts[acc])
        s = reduce(s, .registration(accountID: acc, state: .none, sipStatus: 0, reason: ""), now: t0)
        XCTAssertNil(s.accounts[acc], "no ghost account")
        s.accountAdded(acc, config: AccountSummary(AccountConfiguration(username: "a", domain: "d")))   // id reuse
        s = reduce(s, .registration(accountID: acc, state: .registered, sipStatus: 200, reason: ""), now: t0)
        XCTAssertEqual(s.accounts[acc]?.registration, .registered)
    }

    // MARK: calls

    func testOutgoingLifecycleAndStartTime() {
        let s = fold([
            (cs(.dialing), 0), (cs(.ringing), 1), (cs(.connecting), 2), (cs(.active), 3),
            (.callMedia(callID: call, state: .active, srtpActive: true, codec: "opus"), 3),
        ])
        let c = s.calls[call]!
        XCTAssertEqual(c.state, .active)
        XCTAssertEqual(c.direction, .outgoing)
        XCTAssertEqual(c.startTime, t0.addingTimeInterval(3))
        XCTAssertEqual(c.mediaState, .active); XCTAssertTrue(c.srtpActive); XCTAssertEqual(c.codec, "opus")
        XCTAssertEqual(c.duration(at: t0.addingTimeInterval(10)), 7)
        // duplicate ACTIVE does not move the start time
        let d = reduce(s, cs(.active), now: t0.addingTimeInterval(50))
        XCTAssertEqual(d.calls[call]?.startTime, t0.addingTimeInterval(3))
    }

    func testMediaEventBeforeCallStateCreatesEntry() {
        var s = reduce(AppState(), .callMedia(callID: call, state: .active, srtpActive: true, codec: "PCMU"), now: t0)
        XCTAssertEqual(s.calls[call]?.codec, "PCMU")
        XCTAssertEqual(s.calls[call]?.state, .idle)
        XCTAssertEqual(s.calls[call]?.direction, .unknown(-1))
        s = reduce(s, cs(.active, uri: "sip:a@b"), now: t0)
        XCTAssertEqual(s.calls[call]?.remoteURI, "sip:a@b")
        XCTAssertEqual(s.calls[call]?.direction, .outgoing)
        XCTAssertEqual(s.calls[call]?.codec, "PCMU")
        XCTAssertEqual(s.calls.count, 1)
    }

    func testEventsAfterEndedAreIgnored() {
        let ended = fold([(cs(.active), 0), (cs(.ended, status: 200), 5)])
        XCTAssertEqual(ended.calls[call]?.endTime, t0.addingTimeInterval(5))
        XCTAssertEqual(ended.calls[call]?.duration(at: t0.addingTimeInterval(99)), 5, "duration frozen")
        for e in [cs(.active), cs(.ringing), cs(.ended, status: 486), .callMedia(callID: call, state: .error, srtpActive: false, codec: "x"),
                  .dtmf(callID: call, digit: "5")] {
            XCTAssertEqual(reduce(ended, e, now: t0.addingTimeInterval(60)), ended)
        }
    }

    func testDuplicateEventsAreIdempotent() {
        let evs: [Event] = [cs(.dialing), cs(.ringing), .callMedia(callID: call, state: .active, srtpActive: false, codec: "a")]
        let once = fold(evs.map { ($0, 0) })
        let twice = fold(evs.flatMap { [($0, 0), ($0, 0)] })
        XCTAssertEqual(once, twice)
    }

    func testUnknownEnumsAndEventTypes() {
        var s = reduce(AppState(), cs(.unknown(99), dir: .unknown(5)), now: t0)
        XCTAssertEqual(s.calls[call]?.state, .unknown(99))
        s = reduce(s, cs(.active, dir: .incoming), now: t0)
        s = reduce(s, cs(.active, dir: .unknown(5), uri: ""), now: t0)
        XCTAssertEqual(s.calls[call]?.direction, .incoming, "unknown direction does not erase a known one")
        XCTAssertEqual(s.calls[call]?.remoteURI, "sip:600@x", "empty URI does not erase a known one")
        let u = reduce(s, .unknown(type: 77), now: t0)
        XCTAssertEqual(u, s)
        let m = reduce(s, .callMedia(callID: call, state: .unknown(9), srtpActive: false, codec: ""), now: t0)
        XCTAssertEqual(m.calls[call]?.mediaState, .unknown(9))
    }

    func testDTMFForUnknownCallDoesNotCreateEntry() {
        XCTAssertTrue(reduce(AppState(), .dtmf(callID: call, digit: "1"), now: t0).calls.isEmpty)
    }

    func testCallThatEndsWithoutBeingSeenIsRecordedAsEnded() {
        let s = reduce(AppState(), cs(.ended, status: 486, reason: "Busy Here"), now: t0)
        XCTAssertEqual(s.calls[call]?.state, .ended)
        XCTAssertEqual(s.calls[call]?.sipStatus, 486)
        XCTAssertNil(s.calls[call]?.startTime)
    }

    func testMediaLocalHoldMirrorsIntoHoldFlag() {
        var s = fold([(cs(.active), 0), (.callMedia(callID: call, state: .localHold, srtpActive: true, codec: "o"), 1)])
        XCTAssertTrue(s.calls[call]!.isLocallyHeld)
        s = reduce(s, .callMedia(callID: call, state: .active, srtpActive: true, codec: "o"), now: t0)
        XCTAssertFalse(s.calls[call]!.isLocallyHeld)
    }

    // MARK: focused call

    func testFocusedCallPriority() {
        let a = CallID(rawValue: 1), b = CallID(rawValue: 2), c = CallID(rawValue: 3)
        var s = fold([(cs(.active, call: a), 0), (.callMedia(callID: a, state: .active, srtpActive: false, codec: ""), 0)])
        XCTAssertEqual(s.focusedCall?.id, a)
        s = reduce(s, cs(.incoming, dir: .incoming, call: b), now: t0)
        XCTAssertEqual(s.focusedCall?.id, b, "incoming call wins")
        s = reduce(s, cs(.ended, call: b), now: t0)
        XCTAssertEqual(s.focusedCall?.id, a, "ended calls lose to live ones")
        s = reduce(s, .callMedia(callID: a, state: .localHold, srtpActive: false, codec: ""), now: t0)
        s = reduce(s, cs(.active, call: c), now: t0)
        XCTAssertEqual(s.focusedCall?.id, c, "unheld active beats held")
        s = reduce(reduce(s, cs(.ended, call: a), now: t0), cs(.ended, call: c), now: t0)
        XCTAssertEqual(s.focusedCall?.id, c, "all ended: most recently created")
        s.dismissCall(c); s.dismissCall(a); s.dismissCall(b)
        XCTAssertNil(s.focusedCall)
    }

    func testCallListIsInCreationOrder() {
        let ids = [5, 3, 9].map { CallID(rawValue: Int32($0)) }
        let s = fold(ids.map { (cs(.dialing, call: $0), 0) })
        XCTAssertEqual(s.callList.map(\.id), ids)
    }
}
