import XCTest
@testable import DringgAppCore

/// Independent rollout review (2026-12-01), rewritten for the rules adopted after it: the handoff client follows the sync's
/// per-installation `handoff_revision` (none: zero requests), backs off, honours Retry-After, locks out after a 404 on the
/// list, and the source's claimed wait is a single bounded wait.

/// Answers every /v1/handoff/* request with one fixed status (an old gateway: 404; a busy one: 429; an outage: 503).
actor FixedStatusHandoffTransport: HostedGatewayTransport {
    var paths: [String] = []
    let status: Int
    init(status: Int) { self.status = status }
    func request(method: String, path: String, bearer: String?, body: Data?) async throws -> Data { throw HostedGatewayError.unavailable }
    func handoff(path: String, bearer: String, body: Data) async throws -> (status: Int, body: Data) {
        paths.append(path)
        return (status, status == 404 ? Data("{\"error\":\"not_found\"}".utf8) : Data())
    }
}

@MainActor
final class HandoffRolloutReviewTests: XCTestCase {
    var now = Date(timeIntervalSince1970: 5_000_000)
    var listings = 0

    func make(_ t: FixedStatusHandoffTransport) -> HandoffGatewayClient {
        HandoffGatewayClient(transport: t, session: { (hoSelf, "dpi_" + String(repeating: "a", count: 43)) },
                             now: { [unowned self] in self.now }, onListing: { [unowned self] _ in self.listings += 1 })
    }

    /// One minute of foreground syncs (one accepted sync per second). `handoffRevision`: nil = an old gateway (no field),
    /// else the field moves on every sync when `moves`. Returns the number of /v1/handoff/* requests sent.
    func minute(_ status: Int, accounts: [String], handoff: Bool, moves: Bool) async -> Int {
        let t = FixedStatusHandoffTransport(status: status)
        let c = make(t)
        for s in 0..<60 {
            c.observe(handoffRevision: handoff ? (moves ? 1000 + s : 1000) : nil, hostedAccounts: accounts)
            await c.settle()
            now = now.addingTimeInterval(1)
        }
        return await t.paths.count
    }

    /// The gateway deployed before the change sends no `handoff_revision`: zero handoff requests, whatever the global revision.
    func testAGatewayWithoutHandoffRevisionGetsNoHandoffRequest() async {
        let n = await minute(404, accounts: [hoHosted], handoff: false, moves: true)
        XCTAssertEqual(n, 0)
    }

    /// A gateway that advertises the field but answers 404 on the list: one request, then a 15 minute lock.
    func testA404OnTheListLocksOutHandoffRequests() async {
        let n = await minute(404, accounts: [hoHosted], handoff: true, moves: true)
        XCTAssertEqual(n, 1)
        XCTAssertEqual(listings, 0)
    }

    /// A 429 without Retry-After (or any failure): backoff 2, 4, 8, 16 s even though the handoff revision moves every second.
    func testFailuresBackOffWhileTheRevisionMoves() async {
        let n = await minute(429, accounts: [hoHosted, "acc_66666666666666666666666666666666"], handoff: true, moves: true)
        XCTAssertEqual(n, 5, "at 0, 2, 6, 14 and 30 s; no peers in the background")
    }

    /// No hosted account linked: nothing at all.
    func testNothingIsFetchedWithoutAnyAccount() async {
        let n = await minute(200, accounts: [], handoff: true, moves: true)
        XCTAssertEqual(n, 0)
    }

    /// A withdrawal while the park transfer runs means the offer is never sent; during an offer in flight it is cancelled as
    /// soon as the offer is accepted.
    func testWithdrawalDuringParkingNeverSendsTheOffer() {
        let r = HoRig()
        r.call(1, .active)
        XCTAssertNil(r.begin())
        _ = r.m.interrupted()
        r.transfer(1, .succeeded)
        XCTAssertFalse(r.reconcile().contains { $0.isOffer })
        XCTAssertEqual(r.source.phase, .retrieving)
        let r2 = HoRig()
        let offer = r2.beginParked()
        _ = r2.m.interrupted()
        XCTAssertEqual(r2.reply(offer, HandoffReply(.ok, handoffID: hoID)).first?.action, .cancel)
    }

    /// A target with NO parking settings on the account still claims (and takes over) an incoming handoff.
    func testATargetWithoutParkingSettingsCanClaim() {
        let r = HoRig()
        r.inputs.park = [:]
        r.observe(r.targetRec(.offered))
        let out = r.m.accept(r.st, handoffID: hoID, inputs: r.inputs, now: r.now)
        XCTAssertEqual(r.run(out.effects).first?.action, .claim)
    }

    /// After a cancel answered 409 a late "claimed" listing does not restart the wait: retrieving 15 s after the 409.
    func testCancel409ThenLateClaimedListingIsOneWait() {
        let r = HoRig()
        r.offered()
        let cancel = r.only(r.run(r.m.cancel().effects), "cancel")
        r.reply(cancel, HandoffReply(.conflict))
        r.advance(14)
        r.observe(r.sourceRec(.claimed))
        r.reconcile()
        XCTAssertEqual(r.source.phase, .claimed)
        r.advance(1)
        r.reconcile()
        XCTAssertEqual(r.source.phase, .retrieving)
    }

    /// The party "Unknown caller" <tel:> gives the CallKit handle the localized "Unknown" (generic, non-empty).
    func testUnknownPartyAddressIsTheLiteralUnknown() {
        XCTAssertEqual(RemoteParty.name(from: "tel:"), RemoteParty.unknown)
    }
}
