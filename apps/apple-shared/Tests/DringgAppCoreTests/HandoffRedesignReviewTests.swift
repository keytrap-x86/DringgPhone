import XCTest
@testable import DringgAppCore

/// Independent review of the handoff_revision redesign (2026-12-01): request counts on a SUPPORTING gateway, the budget,
/// rollback and the lost-offer bound. Updated for the adopted rules: finishing actions are never refused by the budget, and
/// the blind bound is 37 s from the start of the offer's request exchange.
actor OKHandoffTransport: HostedGatewayTransport {
    var paths: [String] = []
    func request(method: String, path: String, bearer: String?, body: Data?) async throws -> Data { throw HostedGatewayError.unavailable }
    func handoff(path: String, bearer: String, body: Data) async throws -> (status: Int, body: Data) {
        paths.append(path)
        if path == HandoffWire.pathList { return (200, Data("{\"handoffs\":[]}".utf8)) }
        if path == HandoffWire.pathPeers { return (200, Data("{\"devices\":[]}".utf8)) }
        return (200, Data("{\"state\":\"cancelled\"}".utf8))
    }
}

@MainActor
final class HandoffRedesignReviewTests: XCTestCase {
    var now = Date(timeIntervalSince1970: 6_000_000)

    func make(_ t: OKHandoffTransport) -> HandoffGatewayClient {
        HandoffGatewayClient(transport: t, session: { (hoSelf, "dpi_" + String(repeating: "a", count: 43)) },
                             now: { [unowned self] in self.now }, onListing: { _ in })
    }

    func run(_ c: HandoffGatewayClient, seconds: Int, rev: (Int) -> Int?, sheetOpen: Bool = false) async {
        for s in 0..<seconds {
            c.observe(handoffRevision: rev(s), hostedAccounts: [hoHosted])
            if sheetOpen { c.refreshPeers(account: hoHosted) }
            await c.settle()
            now = now.addingTimeInterval(1)
        }
    }

    func testSupportingGatewayIdleListsOnce() async {
        let t = OKHandoffTransport(); let c = make(t)
        await run(c, seconds: 60, rev: { _ in 7 })
        let n = await t.paths.count
        XCTAssertEqual(n, 1)
    }

    func testHandoffRevisionMovingEverySecondIsPacedToTwentyPerMinute() async {
        let t = OKHandoffTransport(); let c = make(t)
        await run(c, seconds: 60, rev: { $0 })
        let n = await t.paths.count
        XCTAssertEqual(n, 20, "list every 3 s")
    }

    func testListPlusOpenSheetStaysWithinTheRefreshBudget() async {
        let t = OKHandoffTransport(); let c = make(t)
        await run(c, seconds: 60, rev: { $0 }, sheetOpen: true)
        let n = await t.paths.count
        XCTAssertEqual(n, 20, "refreshes capped at 20 per 60 s")
        // Finishing actions are never refused by the budget; starting ones (claim) are, past 30 in the window.
        var replies: [HandoffReply] = []
        now = now.addingTimeInterval(-1)   // still inside the window of the last refreshes
        for _ in 0..<11 { c.act(.cancel, handoffID: hoID) { replies.append($0) } }
        await c.settle()
        var sent = await t.paths.count
        XCTAssertEqual(sent, 31, "every cancel is sent")
        XCTAssertFalse(replies.contains { $0.status == .unreachable })
        var claim: HandoffReply?
        c.act(.claim, handoffID: hoID) { claim = $0 }
        await c.settle()
        sent = await t.paths.count
        XCTAssertEqual(sent, 31, "a claim past the total is refused locally")
        XCTAssertEqual(claim?.status, .unreachable)
    }

    func testRollbackStopsRefreshesButActionsStillGo() async {
        let t = OKHandoffTransport(); let c = make(t)
        c.observe(handoffRevision: 1, hostedAccounts: [hoHosted]); await c.settle()
        now = now.addingTimeInterval(5)
        c.observe(handoffRevision: nil, hostedAccounts: [hoHosted]); await c.settle()
        c.refreshPeers(account: hoHosted); await c.settle()
        var r: HandoffReply?
        c.act(.cancel, handoffID: hoID) { r = $0 }; await c.settle()
        let paths = await t.paths
        XCTAssertEqual(paths, [HandoffWire.pathList, HandoffWire.actionPath(.cancel)], "no refresh after rollback; the cancel is still sent")
        XCTAssertEqual(r?.status, .ok)
    }

    func testABackwardsHandoffRevisionIsListed() async {
        let t = OKHandoffTransport(); let c = make(t)
        c.observe(handoffRevision: 50, hostedAccounts: [hoHosted]); await c.settle()
        now = now.addingTimeInterval(5)
        c.observe(handoffRevision: 3, hostedAccounts: [hoHosted]); await c.settle()
        let n = await t.paths.count
        XCTAssertEqual(n, 2)
    }

    /// The lost-offer hold is counted from when the offer's request exchange STARTED (the reply's `sentAt`), 37 s.
    func testLostOfferRetrievesAt37sFromTheExchangeStart() {
        let r = HoRig()
        let offer = r.beginParked()
        let started = r.now
        r.advance(3)   // the request timed out
        let list = r.only(r.reply(offer, HandoffReply(.unreachable, sentAt: started)), "recovery listing")
        XCTAssertTrue(list.listing)
        r.listed(list.seq, nil)
        var t: TimeInterval = 3
        while t < 36.5 {
            r.advance(0.5); t += 0.5
            for q in r.reconcile() where q.listing { r.listed(q.seq, nil) }
            XCTAssertNotEqual(r.source.phase, .retrieving, "held at \(t) s")
        }
        r.advance(0.6)
        r.reconcile()
        XCTAssertEqual(r.source.phase, .retrieving, "dials 37 s after the exchange started")
    }
}
