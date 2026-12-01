import Foundation

/// The handoff listing of this device, delivered after every successful /v1/handoff/list.
public struct HandoffObservation: Sendable, CustomStringConvertible {
    /// The handoff revision the listing was fetched for (-1: an explicit refresh).
    public var revision: Int
    /// The handoffs this device is the source or a target of. Their caller fields are personal data.
    public var handoffs: [HandoffRecord]
    public init(revision: Int, handoffs: [HandoffRecord]) { self.revision = revision; self.handoffs = handoffs }
    public var description: String { "HandoffObservation{\(revision) \(handoffs.count) handoffs}" }
}

/// What the realtime client knows now, for one decision. Cheap.
public struct HandoffGatewayView: Sendable, Equatable, CustomStringConvertible {
    public var enrolled: Bool
    /// The latest sync carried `handoff_revision` (and the gateway did not answer 404 on the handoff list lately).
    public var supported: Bool
    public var installationID: String
    /// A local profile to its hosted account id (the realtime links of this device).
    public var links: [UUID: String]
    /// The other devices of each hosted account as the last on-demand /v1/handoff/peers answered.
    public var peers: [String: [HandoffPeer]]
    /// When each account's peers were last fetched successfully.
    public var peersFetchedAt: [String: Date]
    /// Accounts whose peers fetch is in flight / whose last fetch failed.
    public var peersLoading: Set<String>
    public var peersFailed: Set<String>

    public init(enrolled: Bool, supported: Bool = true, installationID: String, links: [UUID: String], peers: [String: [HandoffPeer]],
                peersFetchedAt: [String: Date] = [:], peersLoading: Set<String> = [], peersFailed: Set<String> = []) {
        self.enrolled = enrolled; self.supported = supported; self.installationID = installationID; self.links = links; self.peers = peers
        self.peersFetchedAt = peersFetchedAt; self.peersLoading = peersLoading; self.peersFailed = peersFailed
    }
    public var description: String { "HandoffGatewayView{enrolled:\(enrolled) supported:\(supported) \(links.count) links}" }
}

/// The gateway part the coordinator needs. Every `done` runs on the main actor, once.
@MainActor
public protocol HandoffGateway: AnyObject {
    func offer(_ offer: HandoffOffer, done: @escaping @MainActor (HandoffReply) -> Void)
    func act(_ action: HandoffAction, handoffID: String, done: @escaping @MainActor (HandoffReply) -> Void)
    /// One listing fetch; nil on any failure.
    func list(done: @escaping @MainActor ([HandoffRecord]?) -> Void)
    /// The Move sheet of a call of `account` is open: fetch its peers now if allowed (rate limited, at most every 5 s).
    func refreshPeers(account: String)
    func view() -> HandoffGatewayView
}

/// The client side of the call handoff, built so it can never starve the realtime sync (which shares the installation's
/// request bucket):
/// - capability with zero extra requests: nothing is ever sent unless the latest sync carried `handoff_revision` and at
///   least one account is linked;
/// - the listing is fetched once when support is first seen, then only when `handoff_revision` changes (never on the
///   global revision), at most every `listMinInterval`;
/// - peers are fetched only on demand (the Move sheet), per account, at most every `peersMinInterval`;
/// - refresh failures back off 2, 4, 8 ... 60 s, a 429 waits its `Retry-After`, and a 404 on the list (an old gateway)
///   stops every handoff request for 15 minutes;
/// - a hard budget: at most `totalBudget` handoff requests in any 60 s, of which refreshes (list, peers) may use at most
///   `refreshBudget`; the rest is reserved for actions.
///
/// Actions (offer, claim, complete, release, decline, cancel and the model's recovery listing) run on their own serial
/// queue, in order, and never wait behind a refresh or a backoff. Starting actions (offer, claim, the model's listing) are
/// refused at once when the total budget is spent (the model's rules follow); finishing actions (cancel, complete, release,
/// decline) are never refused or delayed by the budget, so the total can exceed 30 only by them. Every request is bounded
/// to 3 s.
///
/// Privacy: nothing here logs; the values that carry the slot or the caller print redacted.
@MainActor
final class HandoffGatewayClient {
    static let requestTimeout: TimeInterval = HandoffTiming.requestTimeout
    static let budgetWindow: TimeInterval = 60
    static let totalBudget = 30
    static let refreshBudget = 20
    static let listMinInterval: TimeInterval = 3
    static let peersMinInterval: TimeInterval = 5
    static let unsupportedLock: TimeInterval = 15 * 60
    static let backoffCap: TimeInterval = 60

    typealias Session = (installationID: String, bearer: String)

    private struct Job {
        let run: @MainActor () async -> Void
        let unreachable: @MainActor () -> Void
    }

    private let transport: any HostedGatewayTransport
    private let session: @MainActor () -> Session?
    private let now: @MainActor () -> Date
    private let onListing: @MainActor (HandoffObservation) -> Void
    private let onPeers: @MainActor () -> Void

    private var accounts: [String] = []
    private var handoffRevision: Int?
    private var listedRevision: Int?
    private var listing = false
    private var lastListAt = Date.distantPast
    private var lockedUntil = Date.distantPast
    private var refreshNotBefore = Date.distantPast
    private var refreshFailures = 0
    private var sent: [Date] = []
    private var sentRefresh: [Date] = []
    private var peerLists: [String: [HandoffPeer]] = [:]
    private var peersFetchedAt: [String: Date] = [:]
    private var peersLastAttempt: [String: Date] = [:]
    private var peersLoading: Set<String> = []
    private var peersFailed: Set<String> = []
    private var jobs: [Job] = []
    private var worker: Task<Void, Never>?
    private var refreshes: [UUID: Task<Void, Never>] = [:]
    private var stopping = false

    init(transport: any HostedGatewayTransport, session: @escaping @MainActor () -> Session?, now: @escaping @MainActor () -> Date = { Date() },
         onListing: @escaping @MainActor (HandoffObservation) -> Void, onPeers: @escaping @MainActor () -> Void = {}) {
        self.transport = transport; self.session = session; self.now = now; self.onListing = onListing; self.onPeers = onPeers
    }

    /// The latest sync carried `handoff_revision` and the gateway is not locked out after a 404.
    var supported: Bool { handoffRevision != nil && now() >= lockedUntil }

    /// Every accepted realtime sync: its `handoff_revision` (nil: the gateway does not support handoff) and the hosted
    /// accounts linked on this device. Fetches the listing when allowed and needed. Never blocks.
    func observe(handoffRevision: Int?, hostedAccounts: [String]) {
        var unique: [String] = []
        for a in hostedAccounts where !unique.contains(a) { unique.append(a) }
        accounts = unique
        self.handoffRevision = handoffRevision
        considerListing()
    }

    /// The per-account peers as last fetched, and their fetch state.
    func view(enrolled: Bool, installationID: String, links: [UUID: String]) -> HandoffGatewayView {
        HandoffGatewayView(enrolled: enrolled, supported: supported, installationID: installationID, links: links, peers: peerLists,
                           peersFetchedAt: peersFetchedAt, peersLoading: peersLoading, peersFailed: peersFailed)
    }

    /// The handoff requests sent in the last 60 s (tests, diagnostics).
    var requestsInWindow: Int { trimWindow(); return sent.count }

    // MARK: refreshes (list, peers)

    private func trimWindow() {
        let t = now()
        sent.removeAll { t.timeIntervalSince($0) >= Self.budgetWindow }
        sentRefresh.removeAll { t.timeIntervalSince($0) >= Self.budgetWindow }
    }

    private func refreshAllowed() -> Bool {
        trimWindow()
        let t = now()
        return !stopping && supported && !accounts.isEmpty && t >= refreshNotBefore && sentRefresh.count < Self.refreshBudget
            && sent.count < Self.totalBudget && session() != nil
    }

    private func considerListing() {
        guard refreshAllowed(), !listing, let rev = handoffRevision, rev != listedRevision,
              now().timeIntervalSince(lastListAt) >= Self.listMinInterval else { return }
        listing = true
        spawnRefresh { [weak self] in
            guard let self else { return }
            let r = await self.exchange(HandoffWire.pathList, HandoffWire.listBody, refresh: true)
            self.listing = false
            if let records = self.decodeListing(r) {
                // Successful listings are paced (every 3 s at most); failures follow the backoff instead.
                self.lastListAt = self.now()
                self.refreshSucceeded()
                self.listedRevision = rev
                if !self.stopping { self.onListing(HandoffObservation(revision: rev, handoffs: records)) }
            } else {
                self.refreshFailed(r, isList: true)
            }
        }
    }

    func refreshPeers(account: String) {
        guard refreshAllowed(), accounts.contains(account), !peersLoading.contains(account),
              now().timeIntervalSince(peersLastAttempt[account] ?? .distantPast) >= Self.peersMinInterval else { return }
        peersLastAttempt[account] = now()
        peersLoading.insert(account)
        onPeers()
        spawnRefresh { [weak self] in
            guard let self else { return }
            let r = await self.exchange(HandoffWire.pathPeers, HandoffWire.peersBody(accountID: account), refresh: true)
            self.peersLoading.remove(account)
            if let r, (200..<300).contains(r.status), let list = HandoffWire.decodePeers(r.body) {
                self.refreshSucceeded()
                self.peerLists[account] = list
                self.peersFetchedAt[account] = self.now()
                self.peersFailed.remove(account)
            } else {
                self.peersFailed.insert(account)
                self.refreshFailed(r, isList: false)
            }
            self.onPeers()
        }
    }

    private func decodeListing(_ r: HandoffHTTPResponse?) -> [HandoffRecord]? {
        guard let r, (200..<300).contains(r.status) else { return nil }
        return HandoffWire.decodeList(r.body)
    }

    private func refreshSucceeded() {
        refreshFailures = 0
        refreshNotBefore = .distantPast
    }

    /// Backoff 2, 4, 8 ... 60 s, independent of revisions; a 429 waits its Retry-After; a 404 on the list (only an old
    /// gateway answers it: the list has no membership check) stops every handoff request for 15 minutes.
    private func refreshFailed(_ r: HandoffHTTPResponse?, isList: Bool) {
        let t = now()
        if isList, r?.status == 404 {
            lockedUntil = t.addingTimeInterval(Self.unsupportedLock)
            return
        }
        refreshFailures += 1
        let backoff = min(Self.backoffCap, 2 * pow(2, Double(min(refreshFailures, 10) - 1)))
        if r?.status == 429, let after = r?.retryAfter {
            refreshNotBefore = t.addingTimeInterval(max(TimeInterval(after), backoff))
        } else {
            refreshNotBefore = t.addingTimeInterval(backoff)
        }
    }

    private func spawnRefresh(_ work: @escaping @MainActor () async -> Void) {
        let key = UUID()
        refreshes[key] = Task { @MainActor [weak self] in
            await work()
            self?.refreshes[key] = nil
        }
    }

    // MARK: actions

    func offer(_ offer: HandoffOffer, done: @escaping @MainActor (HandoffReply) -> Void) {
        guard let body = HandoffWire.offerBody(offer) else { done(HandoffReply(.rejected)); return }
        enqueue(Job(run: { [weak self] in
            guard let self else { done(HandoffReply(.unreachable)); return }
            // An offer that is not sent at all (no session, the 404 lock, the budget) is a definite refusal: the source
            // retrieves at once instead of waiting out a lost offer.
            guard self.actionAllowed(finishing: false) else { done(HandoffReply(.rejected)); return }
            let startedAt = self.now()
            let r = await self.actionExchange(HandoffWire.pathOffer, body, finishing: false)
            var reply = HandoffWire.offerReply(http: r?.status, body: r?.body)
            reply.sentAt = startedAt   // the model's blind bound starts when the exchange started
            done(reply)
        }, unreachable: { done(HandoffReply(.rejected)) }))
    }

    func act(_ action: HandoffAction, handoffID: String, done: @escaping @MainActor (HandoffReply) -> Void) {
        guard HandoffWire.validActRequest(handoffID) else { done(HandoffReply(.rejected)); return }
        enqueue(Job(run: { [weak self] in
            guard let self else { done(HandoffReply(.unreachable)); return }
            // Finishing actions (cancel, complete, release, decline) are never refused by the budget; a claim is.
            let r = await self.actionExchange(HandoffWire.actionPath(action), HandoffWire.actBody(handoffID: handoffID),
                                              finishing: action != .claim)
            done(HandoffWire.actReply(action, handoffID: handoffID, http: r?.status, body: r?.body))
        }, unreachable: { done(HandoffReply(.unreachable, handoffID: handoffID)) }))
    }

    /// Fetches the listing for the model (a lost offer reply, a cancel answered 409): an action, not a refresh.
    func fetchList(done: @escaping @MainActor ([HandoffRecord]?) -> Void) {
        enqueue(Job(run: { [weak self] in
            guard let self else { done(nil); return }
            done(self.decodeListing(await self.actionExchange(HandoffWire.pathList, HandoffWire.listBody, finishing: false)))
        }, unreachable: { done(nil) }))
    }

    /// Stops for good: queued requests are answered unreachable and nothing more is sent.
    func stop() {
        stopping = true
        worker?.cancel()
        let pending = jobs
        jobs = []
        for j in pending { j.unreachable() }
    }

    /// Waits until the action queue and the refreshes in flight are done (tests).
    func settle() async {
        while true {
            if let w = worker { await w.value; continue }
            if let r = refreshes.values.first { await r.value; continue }
            return
        }
    }

    private func enqueue(_ j: Job) {
        guard !stopping, jobs.count < 16 else { j.unreachable(); return }
        jobs.append(j)
        guard worker == nil else { return }
        worker = Task { @MainActor [weak self] in
            while let self, !self.stopping, !self.jobs.isEmpty {
                let j = self.jobs.removeFirst()
                await j.run()
            }
            self?.worker = nil
        }
    }

    /// An action's request, never delayed. A starting one (offer, claim, the model's listing) is refused (nil) during the
    /// 404 lock or when the total budget is spent; a finishing one (cancel, complete, release, decline) only during the 404
    /// lock: the budget never holds back the end of a handoff. A 429 sets the refresh backoff (the bucket is shared) but the
    /// action is answered as it came.
    private func actionAllowed(finishing: Bool) -> Bool {
        trimWindow()
        return !stopping && session() != nil && now() >= lockedUntil && (finishing || sent.count < Self.totalBudget)
    }

    private func actionExchange(_ path: String, _ body: String, finishing: Bool) async -> HandoffHTTPResponse? {
        guard actionAllowed(finishing: finishing) else { return nil }
        let r = await exchange(path, body)
        if r?.status == 429 { refreshFailed(r, isList: false) }
        return r
    }

    /// One POST, bounded to `requestTimeout`; counted in the budget. nil on a transport failure or the timeout.
    private func exchange(_ path: String, _ body: String, refresh: Bool = false) async -> HandoffHTTPResponse? {
        guard !stopping, let s = session() else { return nil }
        sent.append(now())
        if refresh { sentRefresh.append(now()) }
        let transport = transport
        let bearer = s.bearer
        let data = Data(body.utf8)
        let timeout = Self.requestTimeout
        return await withTaskGroup(of: HandoffHTTPResponse?.self) { group in
            group.addTask { try? await transport.handoffResponse(path: path, bearer: bearer, body: data) }
            group.addTask {
                try? await Task.sleep(for: .seconds(timeout))
                return nil
            }
            let first = await group.next() ?? nil
            group.cancelAll()
            return first
        }
    }
}

/// The coordinator's gateway: the hosted realtime model's handoff client and view.
@MainActor
final class HostedHandoffGateway: HandoffGateway {
    private weak var hosted: HostedGatewayModel?
    init(_ hosted: HostedGatewayModel) { self.hosted = hosted }

    func offer(_ offer: HandoffOffer, done: @escaping @MainActor (HandoffReply) -> Void) {
        guard let client = hosted?.handoffClient else { done(HandoffReply(.unreachable)); return }
        client.offer(offer, done: done)
    }
    func act(_ action: HandoffAction, handoffID: String, done: @escaping @MainActor (HandoffReply) -> Void) {
        guard let client = hosted?.handoffClient else { done(HandoffReply(.unreachable)); return }
        client.act(action, handoffID: handoffID, done: done)
    }
    func list(done: @escaping @MainActor ([HandoffRecord]?) -> Void) {
        guard let client = hosted?.handoffClient else { done(nil); return }
        client.fetchList(done: done)
    }
    func refreshPeers(account: String) { hosted?.handoffClient.refreshPeers(account: account) }
    func view() -> HandoffGatewayView {
        hosted?.handoffView() ?? HandoffGatewayView(enrolled: false, supported: false, installationID: "", links: [:], peers: [:])
    }
}
