import DringgKit
import XCTest
@testable import DringgAppCore

/// Answers /v1/handoff/* with scripted (status, body) pairs, optionally a fixed default, and records the paths.
actor ScriptedHandoffTransport: HostedGatewayTransport {
    var paths: [String] = []
    var bodies: [String] = []
    var answers: [String: [(Int, String)]] = [:]
    var fallback: (Int, String, Int?) = (500, "", nil)
    var hang = false
    var delays: [String: Duration] = [:]

    func script(_ path: String, _ status: Int, _ body: String) { answers[path, default: []].append((status, body)) }
    func setFallback(_ status: Int, _ body: String = "", retryAfter: Int? = nil) { fallback = (status, body, retryAfter) }
    func setHang(_ v: Bool) { hang = v }
    func setDelay(_ path: String, _ d: Duration) { delays[path] = d }

    func request(method: String, path: String, bearer: String?, body: Data?) async throws -> Data { throw HostedGatewayError.unavailable }
    func handoff(path: String, bearer: String, body: Data) async throws -> (status: Int, body: Data) {
        let r = try await handoffResponse(path: path, bearer: bearer, body: body)
        return (r.status, r.body)
    }
    func handoffResponse(path: String, bearer: String, body: Data) async throws -> HandoffHTTPResponse {
        paths.append(path)
        bodies.append(String(decoding: body, as: UTF8.self))
        if hang { try await Task.sleep(for: .seconds(30)) }
        if let d = delays[path] { try await Task.sleep(for: d) }
        guard var list = answers[path], !list.isEmpty else {
            return HandoffHTTPResponse(status: fallback.0, body: Data(fallback.1.utf8), retryAfter: fallback.2)
        }
        let (status, text) = list.removeFirst()
        answers[path] = list
        return HandoffHTTPResponse(status: status, body: Data(text.utf8))
    }
}

let hoPeersBody = "{\"devices\":[{\"installation_id\":\"\(hoPeer)\",\"name\":\"Phone\",\"kind\":\"mobile\",\"online\":true}]}"
let hoEmptyList = "{\"handoffs\":[]}"
func hoListBody(_ state: String = "offered") -> String {
    "{\"handoffs\":[{\"handoff_id\":\"\(hoID)\",\"account_id\":\"\(hoHosted)\",\"role\":\"target\",\"state\":\"\(state)\",\"from\":{\"installation_id\":\"\(hoPeer)\",\"name\":\"Phone\",\"kind\":\"mobile\"},\"caller_name\":\"Alice\",\"caller_number\":\"0612\",\"claimed_by\":null,\"expires_in\":20}]}"
}

@MainActor
final class HandoffGatewayClientTests: XCTestCase {
    var now = Date(timeIntervalSince1970: 3_000_000)
    var listings: [HandoffObservation] = []

    func make(_ t: ScriptedHandoffTransport, session: Bool = true) -> HandoffGatewayClient {
        HandoffGatewayClient(transport: t, session: { session ? (hoSelf, "dpi_" + String(repeating: "a", count: 43)) : nil },
                             now: { [unowned self] in self.now }, onListing: { [unowned self] in self.listings.append($0) })
    }

    /// Rule 1 and 2: nothing without `handoff_revision` or without a linked account; the list once when support is first
    /// seen, then only when the handoff revision changes; peers never in the background.
    func testTheListingFollowsTheHandoffRevisionOnly() async {
        let t = ScriptedHandoffTransport()
        await t.setFallback(200, hoListBody())
        let c = make(t)
        for _ in 0..<5 { c.observe(handoffRevision: nil, hostedAccounts: [hoHosted]); await c.settle(); now += 1 }
        XCTAssertFalse(c.supported)
        XCTAssertEqual(c.view(enrolled: true, installationID: hoSelf, links: [:]).supported, false)
        c.observe(handoffRevision: 7, hostedAccounts: []); await c.settle()
        var paths = await t.paths
        XCTAssertTrue(paths.isEmpty, "an old gateway or no account: zero handoff requests")
        c.observe(handoffRevision: 7, hostedAccounts: [hoHosted]); await c.settle()
        XCTAssertTrue(c.supported)
        XCTAssertEqual(listings.map(\.revision), [7], "once when support is first seen")
        for _ in 0..<10 { now += 1; c.observe(handoffRevision: 7, hostedAccounts: [hoHosted]); await c.settle() }
        paths = await t.paths
        XCTAssertEqual(paths, [HandoffWire.pathList], "the same handoff revision is not fetched again, and no peers")
        now += 3
        c.observe(handoffRevision: 8, hostedAccounts: [hoHosted]); await c.settle()
        XCTAssertEqual(listings.map(\.revision), [7, 8])
        // Support disappears (an older gateway): nothing more, the feature is unavailable.
        c.observe(handoffRevision: nil, hostedAccounts: [hoHosted]); await c.settle()
        XCTAssertFalse(c.supported)
    }

    /// Rule 3: peers only on demand, per account, at most every 5 s.
    func testPeersAreFetchedOnDemandAtMostEveryFiveSeconds() async {
        let t = ScriptedHandoffTransport()
        await t.setFallback(200, hoPeersBody)
        let c = make(t)
        c.refreshPeers(account: hoHosted); await c.settle()
        var paths = await t.paths
        XCTAssertTrue(paths.isEmpty, "not before support is known")
        await t.script(HandoffWire.pathList, 200, hoEmptyList)
        c.observe(handoffRevision: 1, hostedAccounts: [hoHosted]); await c.settle()
        c.refreshPeers(account: "acc_77777777777777777777777777777777"); await c.settle()
        c.refreshPeers(account: hoHosted); await c.settle()
        var v = c.view(enrolled: true, installationID: hoSelf, links: [:])
        XCTAssertEqual(v.peers[hoHosted]?.first?.online, true)
        XCTAssertEqual(v.peersFetchedAt[hoHosted], now)
        now += 4
        c.refreshPeers(account: hoHosted); await c.settle()
        paths = await t.paths
        XCTAssertEqual(paths.filter { $0 == HandoffWire.pathPeers }.count, 1, "an unlinked account is never fetched; 4 s is too soon")
        now += 1
        c.refreshPeers(account: hoHosted); await c.settle()
        paths = await t.paths
        XCTAssertEqual(paths.filter { $0 == HandoffWire.pathPeers }.count, 2)
        await t.script(HandoffWire.pathPeers, 503, "")
        now += 5
        c.refreshPeers(account: hoHosted); await c.settle()
        v = c.view(enrolled: true, installationID: hoSelf, links: [:])
        XCTAssertTrue(v.peersFailed.contains(hoHosted))
        XCTAssertEqual(v.peers[hoHosted]?.count, 1, "the last good list is kept")
    }

    /// Rule 4: backoff 2, 4, 8 ... 60 s on list/peers failures, independent of the revision.
    func testFailuresBackOffExponentiallyWhateverTheRevision() async {
        let t = ScriptedHandoffTransport()
        await t.setFallback(503)
        let c = make(t)
        var attempts: [TimeInterval] = []
        let start = now
        var rev = 0
        while now.timeIntervalSince(start) < 200 {
            let before = await t.paths.count
            rev += 1
            c.observe(handoffRevision: rev, hostedAccounts: [hoHosted]); await c.settle()
            if await t.paths.count > before { attempts.append(now.timeIntervalSince(start)) }
            now += 1
        }
        let gaps = zip(attempts.dropFirst(), attempts).map { $0 - $1 }
        XCTAssertEqual(Array(gaps.prefix(6)), [2, 4, 8, 16, 32, 60])
        XCTAssertTrue(listings.isEmpty)
    }

    /// Rule 4: a 429 waits its Retry-After; a 404 on the list stops every handoff request for 15 minutes.
    func testRetryAfterAnd404Lock() async {
        let t = ScriptedHandoffTransport()
        await t.setFallback(429, retryAfter: 30)
        let c = make(t)
        c.observe(handoffRevision: 1, hostedAccounts: [hoHosted]); await c.settle()
        for _ in 0..<29 { now += 1; c.observe(handoffRevision: 1, hostedAccounts: [hoHosted]); await c.settle() }
        var n = await t.paths.count
        XCTAssertEqual(n, 1, "nothing before Retry-After")
        now += 1
        c.observe(handoffRevision: 1, hostedAccounts: [hoHosted]); await c.settle()
        n = await t.paths.count
        XCTAssertEqual(n, 2)

        let t2 = ScriptedHandoffTransport()
        await t2.setFallback(404, "{\"error\":\"not_found\"}")
        let c2 = make(t2)
        c2.observe(handoffRevision: 1, hostedAccounts: [hoHosted]); await c2.settle()
        XCTAssertFalse(c2.supported, "a 404 on the list: unsupported")
        var reply: HandoffReply?
        c2.act(.claim, handoffID: hoID) { reply = $0 }
        c2.refreshPeers(account: hoHosted)
        for _ in 0..<899 { now += 1; c2.observe(handoffRevision: 1, hostedAccounts: [hoHosted]) }
        await c2.settle()
        n = await t2.paths.count
        XCTAssertEqual(n, 1, "no handoff request at all for 15 minutes")
        XCTAssertEqual(reply?.status, .unreachable)
        now += 1
        c2.observe(handoffRevision: 1, hostedAccounts: [hoHosted]); await c2.settle()
        n = await t2.paths.count
        XCTAssertEqual(n, 2, "tried again after 15 minutes")
    }

    /// Rule 5: one hour of syncs with the handoff revision changing every second: at most 30 handoff requests in any
    /// minute (refreshes at most 20), and `observe` (the sync path) never waits for a handoff request.
    func testOneHourOfChurnStaysWithinTheBudget() async {
        let t = ScriptedHandoffTransport()
        await t.setFallback(200, hoEmptyList)
        let c = make(t)
        var stamps: [Date] = []
        var worstObserve: Duration = .zero
        for s in 0..<3600 {
            let before = await t.paths.count
            let started = ContinuousClock.now
            c.observe(handoffRevision: s, hostedAccounts: [hoHosted])
            worstObserve = max(worstObserve, started.duration(to: .now))
            await c.settle()
            let after = await t.paths.count
            for _ in before..<after { stamps.append(now) }
            if s % 20 == 0 { c.act(.decline, handoffID: hoID) { _ in } ; await c.settle(); stamps.append(now) }
            now += 1
        }
        var worst = 0
        for (i, a) in stamps.enumerated() { worst = max(worst, stamps[i...].prefix { $0.timeIntervalSince(a) < 60 }.count) }
        XCTAssertLessThanOrEqual(worst, HandoffGatewayClient.totalBudget, "requests in any 60 s")
        let lists = (await t.paths).filter { $0 == HandoffWire.pathList }.count
        XCTAssertLessThanOrEqual(lists, 20 * 60, "refreshes at most 20 a minute")
        XCTAssertGreaterThanOrEqual(lists, 19 * 60, "about one listing every 3 s")
        XCTAssertLessThan(worstObserve, .milliseconds(50), "the sync path never waits for a handoff request")
    }

    /// Rule 5: actions never wait behind a refresh (separate queue) and keep their order.
    func testActionsNeverWaitBehindARefresh() async {
        let t = ScriptedHandoffTransport()
        await t.setDelay(HandoffWire.pathList, .milliseconds(500))
        await t.script(HandoffWire.pathList, 200, hoEmptyList)
        let c = make(t)
        c.observe(handoffRevision: 1, hostedAccounts: [hoHosted])
        try? await Task.sleep(for: .milliseconds(50))
        var order: [String] = []
        let started = ContinuousClock.now
        c.act(.claim, handoffID: hoID) { _ in order.append("claim") }
        c.act(.complete, handoffID: hoID) { _ in order.append("complete") }
        while order.count < 2 { try? await Task.sleep(for: .milliseconds(5)) }
        XCTAssertLessThan(started.duration(to: .now), .milliseconds(400), "answered while the listing is still in flight")
        XCTAssertEqual(order, ["claim", "complete"])
        await c.settle()
    }

    func testRequestsMapTheStatusAndAreBodiesOnly() async {
        let t = ScriptedHandoffTransport()
        let c = make(t)
        await t.script(HandoffWire.actionPath(.claim), 409, "{\"error\":\"handoff_unavailable\"}")
        await t.script(HandoffWire.actionPath(.claim), 200, "{\"slot\":\"705\"}")
        await t.script(HandoffWire.pathOffer, 201, "{\"handoff_id\":\"\(hoID)\",\"expires_in\":20}")
        var replies: [HandoffReply] = []
        c.act(.claim, handoffID: hoID) { replies.append($0) }
        c.act(.claim, handoffID: hoID) { replies.append($0) }
        c.offer(HandoffOffer(accountID: hoHosted, targets: [hoPeer], slot: "705", callerName: "A", callerNumber: "1")) { replies.append($0) }
        c.act(.cancel, handoffID: "hof_bad") { replies.append($0) }
        await c.settle()
        XCTAssertEqual(replies.map(\.status), [.rejected, .conflict, .ok, .ok], "a malformed id is refused locally (first), then FIFO")
        XCTAssertEqual(replies[2].slot, "705")
        XCTAssertEqual(replies[3].handoffID, hoID)
        let bodies = await t.bodies
        XCTAssertEqual(bodies.first, "{\"handoff_id\":\"\(hoID)\"}")
        // Without an enrolled session every request is unreachable (and nothing is sent).
        let t2 = ScriptedHandoffTransport()
        let c2 = make(t2, session: false)
        var r2: HandoffReply?
        c2.act(.complete, handoffID: hoID) { r2 = $0 }
        await c2.settle()
        XCTAssertEqual(r2?.status, .unreachable)
        let p4 = await t2.paths
        XCTAssertTrue(p4.isEmpty)
        // Stop answers queued requests unreachable.
        let c3 = make(t2)
        c3.stop()
        var r3: HandoffStatus?
        c3.act(.release, handoffID: hoID) { r3 = $0.status }
        XCTAssertEqual(r3, .unreachable)
    }

    /// Every request is bounded to 3 s (a claim and its one retry fit the 12 s claim window).
    func testARequestTimesOutAfterThreeSeconds() async {
        let t = ScriptedHandoffTransport()
        await t.setHang(true)
        let c = make(t)
        let started = ContinuousClock.now
        var reply: HandoffReply?
        c.act(.claim, handoffID: hoID) { reply = $0 }
        await c.settle()
        let elapsed = started.duration(to: .now)
        XCTAssertEqual(reply?.status, .unreachable)
        XCTAssertGreaterThanOrEqual(elapsed, .milliseconds(2_900))
        XCTAssertLessThan(elapsed, .seconds(6))
    }
}

extension Date {
    static func += (l: inout Date, r: TimeInterval) { l = l.addingTimeInterval(r) }
}
