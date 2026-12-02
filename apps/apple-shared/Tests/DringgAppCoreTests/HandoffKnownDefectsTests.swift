import XCTest
@testable import DringgAppCore

/// Defects found by the independent verification of 2026-12-01, written as the behaviour the contract requires and wrapped in
/// XCTExpectFailure so the suite stays green; the wrapper was dropped with the fix. The desktop model (internal/core/intents/handoff.go, the cancel-409 branch of Result) already behaves this way.
final class HandoffKnownDefectsTests: XCTestCase {
    /// R3/R4/R7: a cancel answered 409 means the handoff was claimed. The source must follow the claimed path: one bounded
    /// claimed wait, then retrieve, and an empty slot is then the neutral takenOrEnded. Today the 409 only re-arms 15 s while
    /// the phase stays .offering and wasClaimed stays false, so the next deadline sends ANOTHER cancel (and again every 15 s
    /// until the gateway forgets the record), and the eventual empty slot reads "the other party hung up".
    func testACancelAnswered409FollowsTheClaimedPath() {
        let r = HoRig()
        r.offered()
        r.advance(HandoffTiming.giveUp)
        let cancel = r.only(r.reconcile(), "give-up cancel")
        XCTAssertEqual(cancel.action, .cancel)
        r.reply(cancel, HandoffReply(.conflict)) // claimed meanwhile; no listing arrives (sync stalled)
        r.advance(HandoffTiming.claimedWait)
        let next = r.reconcile()
        XCTAssertFalse(next.contains { $0.action == .cancel }, "no second cancel after a 409")
        XCTAssertEqual(r.source.phase, .retrieving, "bounded: retrieves")
    }
}
