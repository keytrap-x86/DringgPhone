@testable import DringgKit
import XCTest
@testable import DringgAppCore

final class MissedCallReducerTests: XCTestCase {
    let t0 = Date(timeIntervalSince1970: 1_000)
    let acc = AccountID(rawValue: 1)
    func cs(_ id: Int32, _ s: CallState, dir: CallDirection = .incoming) -> Event {
        .callState(callID: CallID(rawValue: id), accountID: acc, state: s, direction: dir, remoteURI: "sip:a\(id)@x", sipStatus: 0, reason: "")
    }
    func fold(_ events: [Event], from s: AppState = AppState()) -> AppState { events.reduce(s) { reduce($0, $1, now: t0) } }

    func testRingingThenEndedIsMissed() {
        let s = fold([cs(1, .incoming), cs(1, .ended)])
        XCTAssertEqual(s.missedCalls.map(\.id), [CallID(rawValue: 1)])
        XCTAssertEqual(s.missedCalls[0].remoteURI, "sip:a1@x")
        XCTAssertEqual(s.missedCalls[0].time, t0)
    }
    func testAnsweredIsNotMissed() {
        XCTAssertTrue(fold([cs(1, .incoming), cs(1, .connecting), cs(1, .active), cs(1, .ended)]).missedCalls.isEmpty)
        XCTAssertTrue(fold([cs(1, .incoming), cs(1, .connecting), cs(1, .ended)]).missedCalls.isEmpty, "failed after answering")
    }
    func testOutgoingNeverMissed() {
        XCTAssertTrue(fold([cs(1, .dialing, dir: .outgoing), cs(1, .ringing, dir: .outgoing), cs(1, .ended, dir: .outgoing)]).missedCalls.isEmpty)
    }
    func testDeclinedOrAnsweredByUserIsNotMissed() {
        var s = fold([cs(1, .incoming)])
        s.markUserHandled(CallID(rawValue: 1))
        XCTAssertTrue(fold([cs(1, .ended)], from: s).missedCalls.isEmpty)
    }
    func testDuplicateEndedEventsCountOnce() {
        XCTAssertEqual(fold([cs(1, .incoming), cs(1, .ended), cs(1, .ended)]).missedCalls.count, 1)
    }
    func testEndedWithoutPriorRingingIsNotMissed() {
        XCTAssertTrue(fold([cs(1, .ended)]).missedCalls.isEmpty)
    }
    func testClearAndCap() {
        var s = fold((1...150).flatMap { [cs(Int32($0), .incoming), cs(Int32($0), .ended)] })
        XCTAssertEqual(s.missedCalls.count, AppState.missedCallLimit)
        XCTAssertEqual(s.missedCalls.last?.id, CallID(rawValue: 150), "newest kept")
        s.clearMissedCalls()
        XCTAssertTrue(s.missedCalls.isEmpty)
    }

    @MainActor func testStoreIntentsMarkHandledAndClear() async {
        let fake = FakeEngine(); let store = AppStore(factory: { fake })
        await store.start()
        fake.send(cs(1, .incoming)); fake.send(cs(2, .incoming))
        let end = Date().addingTimeInterval(5)
        while store.state.calls.count < 2, Date() < end { try? await Task.sleep(nanoseconds: 10_000_000) }
        await store.hangUp(CallID(rawValue: 1))
        fake.send(cs(1, .ended)); fake.send(cs(2, .ended))
        while store.state.calls.values.contains(where: { !$0.isEnded }), Date() < end { try? await Task.sleep(nanoseconds: 10_000_000) }
        XCTAssertEqual(store.state.missedCalls.map(\.id), [CallID(rawValue: 2)])
        var changes = 0
        store.onStateChange = { _, _ in changes += 1 }
        store.clearMissedCalls()
        XCTAssertTrue(store.state.missedCalls.isEmpty)
        XCTAssertEqual(changes, 1)
        store.clearMissedCalls()
        XCTAssertEqual(changes, 1, "no change, no callback")
        await store.shutdown()
    }
}
