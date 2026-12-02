import XCTest
@testable import DringgAppCore

/// Fix 3: the offer is withdrawn BEFORE the background time runs out, and the assertion ends only after the cancel was
/// answered (or a short bound). Platform pieces are fakes: a remaining-time provider, a manual scheduler.
@MainActor
final class HandoffBackgroundKeeperTests: XCTestCase {
    var log: [String] = []
    var remaining: TimeInterval = .infinity
    var timers: [(id: Int, delay: TimeInterval, work: @MainActor () -> Void)] = []
    var seq = 0
    var expiration: (@MainActor () -> Void)?
    var withdrawGate: CheckedContinuation<Void, Never>?

    func keeper(answer: Bool = true) -> HandoffBackgroundKeeper {
        HandoffBackgroundKeeper(platform: .init(
            begin: { [unowned self] e in log.append("begin"); expiration = e; return true },
            end: { [unowned self] in log.append("end") },
            remaining: { [unowned self] in remaining },
            schedule: { [unowned self] d, w in
                seq += 1; let id = seq
                timers.append((id, d, w))
                return { [unowned self] in timers.removeAll { $0.id == id } }
            }),
            withdraw: { [unowned self] in
                log.append("withdraw")
                if !answer { await withCheckedContinuation { withdrawGate = $0 } }
            })
    }

    func fire() { let t = timers.removeFirst(); t.work() }

    func testWithdrawsBeforeTheTimeRunsOutThenEnds() async {
        let k = keeper()
        k.sourceLiveChanged(true)
        XCTAssertEqual(log, ["begin"])
        XCTAssertEqual(timers.first?.delay, HandoffBackgroundKeeper.pollInterval)
        remaining = 20; fire()
        XCTAssertEqual(log, ["begin"], "plenty of time: keep polling")
        remaining = HandoffBackgroundKeeper.margin; fire()
        for _ in 0..<5 { await Task.yield() }
        XCTAssertEqual(log, ["begin", "withdraw", "end"], "ended once the cancel was answered")
        XCTAssertTrue(timers.isEmpty)
        XCTAssertGreaterThan(HandoffBackgroundKeeper.margin, HandoffBackgroundKeeper.withdrawBound)
    }

    func testTheWithdrawalIsBoundedAndTheExpirationIsALastResort() async {
        let k = keeper(answer: false)
        k.sourceLiveChanged(true)
        remaining = 2; fire()
        for _ in 0..<5 { await Task.yield() }
        XCTAssertEqual(log, ["begin", "withdraw"], "waiting for the cancel's answer")
        XCTAssertEqual(timers.first?.delay, HandoffBackgroundKeeper.withdrawBound)
        fire()   // no answer within the bound
        XCTAssertEqual(log, ["begin", "withdraw", "end"])
        expiration?()
        XCTAssertEqual(log, ["begin", "withdraw", "end"], "never ended twice")
        withdrawGate?.resume()
        // The expiration handler alone ends the assertion when it comes first.
        log = []; timers = []
        let k2 = keeper()
        k2.sourceLiveChanged(true)
        expiration?()
        XCTAssertEqual(log, ["begin", "end"])
        XCTAssertTrue(timers.isEmpty)
        _ = k
    }

    func testTheHandoffEndingReleasesAndStopsPolling() {
        let k = keeper()
        k.sourceLiveChanged(true)
        k.sourceLiveChanged(true)
        k.sourceLiveChanged(false)
        XCTAssertEqual(log, ["begin", "end"])
        XCTAssertTrue(timers.isEmpty)
        XCTAssertFalse(k.isHeld)
    }

    /// Rule 8: background -> foreground -> background while the handoff stays live (an earlier withdrawal ended the task,
    /// for example after a cancel answered 409): a new task is taken each time it is needed; ended once each, always.
    func testLifecycleTakesANewTaskWhenNeeded() async {
        let k = keeper()
        k.sourceLiveChanged(true)
        k.appDidEnterBackground()
        XCTAssertEqual(log, ["begin"], "already held: not taken twice")
        remaining = 3; fire()
        for _ in 0..<5 { await Task.yield() }
        XCTAssertEqual(log, ["begin", "withdraw", "end"])
        k.appWillEnterForeground()
        remaining = .infinity
        k.appDidEnterBackground()
        XCTAssertEqual(log, ["begin", "withdraw", "end", "begin"], "still live in the background again: a new task")
        XCTAssertTrue(k.isHeld)
        k.appDidEnterBackground()
        XCTAssertEqual(log.filter { $0 == "begin" }.count, 2)
        k.sourceLiveChanged(false)
        XCTAssertEqual(log, ["begin", "withdraw", "end", "begin", "end"])
        k.appDidEnterBackground()
        XCTAssertEqual(log.last, "end", "nothing live: no task")
        XCTAssertEqual(log.filter { $0 == "begin" }.count, log.filter { $0 == "end" }.count, "every task ended exactly once")
    }
}
