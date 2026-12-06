import DringgKit
import Foundation
import Observation
import os

/// The glue of "Move to device" and of the call pickup (port of the Android `HandoffCoordinator`), owned by the store, so
/// the call screen, the takeover prompt and the background logic all see one model.
///
/// Threading: everything runs on the main actor. Every input of the model (intents, gateway replies, listings, state
/// changes, the timer) goes through ONE serial job queue, so an engine `await` inside one step (the park transfer) never
/// interleaves with another input; a state change re-runs reconcile (coalesced) and one replaceable timer runs it at the
/// model's next deadline. Gateway requests run on the gateway client's own queue; engine calls run off the main actor in
/// the store (or through CallKit on iOS: `placeCall`/`hangUp` are injected).
///
/// Logs carry ids, actions, statuses and phases only: never the slot, the caller name or number.
@MainActor
@Observable
public final class HandoffCoordinator {
    /// The model as the screens see it.
    public private(set) var snapshot = HandoffSnapshot()
    /// Bumped when the per-account park or pickup settings change (the Move control and the contact rows re-read them).
    public private(set) var settingsRevision = 0

    @ObservationIgnored public let prefs: HandoffPrefs
    @ObservationIgnored private let model: HandoffModel
    @ObservationIgnored private let memo = PartyMemo()
    @ObservationIgnored weak var store: AppStore?
    @ObservationIgnored public var gateway: (any HandoffGateway)?
    @ObservationIgnored private let now: @MainActor () -> Date
    @ObservationIgnored private let schedule: @MainActor (TimeInterval, @escaping @MainActor () -> Void) -> (@MainActor () -> Void)
    @ObservationIgnored private let log: @MainActor (String) -> Void

    /// Places a retrieve, takeover or pickup call: `dial` on `account`, shown everywhere as `party`. Default: the store.
    /// iOS: through CallKit (the system call UI and the audio session), with `party` as the handle and the caller name.
    @ObservationIgnored public var placeCall: (@MainActor (_ account: AccountID, _ dial: String, _ party: String?) async -> Result<CallID, PresentableError>)?
    /// Hangs up a call the handoff placed. Default: the store. iOS: through CallKit.
    @ObservationIgnored public var hangUpCall: (@MainActor (CallID) async -> Void)?
    /// Called when a source handoff becomes live (parked or being retrieved) or stops being live (iOS keeps the app
    /// running in the background meanwhile).
    @ObservationIgnored public var onSourceLiveChanged: (@MainActor (Bool) -> Void)?

    private struct Job {
        let run: @MainActor () async -> Void
        let cancel: @MainActor () -> Void
    }
    @ObservationIgnored private var jobs: [Job] = []
    @ObservationIgnored private var worker: Task<Void, Never>?
    @ObservationIgnored private var reconcilePending = false
    @ObservationIgnored private var closed = false
    @ObservationIgnored private var cancelTimer: (@MainActor () -> Void)?
    @ObservationIgnored private var firedFor: Date?
    @ObservationIgnored private var sourceLive = false
    @ObservationIgnored private var running: [UUID: Task<Void, Never>] = [:]
    /// Background withdrawals waiting for their cancel's answer (or for nothing to be left to cancel).
    @ObservationIgnored private var withdrawWaiters: [CheckedContinuation<Void, Never>] = []
    @ObservationIgnored private static let logger = Logger(subsystem: AppIdentity.current.logSubsystem, category: "handoff")

    public init(prefs: HandoffPrefs = HandoffPrefs(), random: @escaping (Int) -> Int = { Int.random(in: 0..<max(1, $0)) },
                now: @escaping @MainActor () -> Date = { Date() },
                schedule: (@MainActor (TimeInterval, @escaping @MainActor () -> Void) -> (@MainActor () -> Void))? = nil,
                log: (@MainActor (String) -> Void)? = nil) {
        self.prefs = prefs
        model = HandoffModel(random: random)
        self.now = now
        self.schedule = schedule ?? { delay, work in
            let t = Task { @MainActor in
                try? await Task.sleep(for: .seconds(delay))
                if !Task.isCancelled { work() }
            }
            return { t.cancel() }
        }
        self.log = log ?? { line in Self.logger.info("\(line, privacy: .public)") }
    }

    // MARK: derived

    /// This device holds a call through a handoff (parked, being retrieved, claiming or connecting): not idle.
    public var holdsCall: Bool { snapshot.holdsCall }
    /// The saved account of a live source handoff: its incoming calls (the provider's park ring-back) stay answerable.
    public var liveSourceProfile: UUID? { snapshot.liveSourceProfile }

    // MARK: inputs and availability (pure reads)

    public func inputs(_ st: AppState? = nil) -> HandoffInputs {
        _ = settingsRevision
        let state = st ?? store?.state ?? AppState()
        var park: [UUID: ParkSettings] = [:]
        for p in state.profiles { park[p.id] = prefs.park(p.id) }
        guard let v = gateway?.view() else { return HandoffInputs(park: park, supported: false) }
        return HandoffInputs(enrolled: v.enrolled, installationID: v.installationID, peers: v.peers, links: v.links, park: park,
                             supported: v.supported, peersFetchedAt: v.peersFetchedAt, peersLoading: v.peersLoading, peersFailed: v.peersFailed)
    }

    /// The Move sheet of `call` is open: fetch the devices of its account (the gateway client rate-limits to every 5 s).
    public func refreshPeers(for call: CallID) {
        guard let st = store?.state, let account = st.calls[call]?.accountID,
              let profile = st.profiles.first(where: { $0.engineID == account }),
              let hosted = gateway?.view().links[profile.id] else { return }
        gateway?.refreshPeers(account: hosted)
    }

    /// Whether `call` can be moved now and to which devices (also refused while this device moves another call).
    public func availability(_ st: AppState, call: CallID, inputs: HandoffInputs? = nil) -> HandoffAvailability {
        var a = handoffAvailability(st, call: call, inputs: inputs ?? self.inputs(st))
        if a.available, let src = snapshot.source, !src.phase.isFinal { a.available = false; a.reason = .busy }
        return a
    }

    /// The pickup codes of the saved accounts.
    public func pickupCodes(_ st: AppState? = nil) -> [UUID: String] {
        _ = settingsRevision
        var out: [UUID: String] = [:]
        for p in (st ?? store?.state ?? AppState()).profiles {
            let c = prefs.pickupCode(p.id)
            if !c.isEmpty { out[p.id] = c }
        }
        return out
    }

    /// Saves the settings of one account (validated); nil on success, else the first problem's text.
    public func saveSettings(_ form: HandoffSettingsForm, for profile: UUID) -> String? {
        guard form.canSave else { return form.problems.first?.message }
        prefs.setPark(profile, form.park)
        prefs.setPickupCode(profile, form.pickupCode)
        settingsRevision += 1
        return nil
    }

    // MARK: intents (each answers on the main actor once the queue ran it)

    /// Parks `call` and offers it to `targets`. Resolves with the refusal or the park transfer's engine error.
    @discardableResult
    public func begin(_ call: CallID, targets: [String]) async -> Result<Void, PresentableError> {
        guard !closed else { return .failure(Self.refusalError(.busy)) }
        return await withCheckedContinuation { (cont: CheckedContinuation<Result<Void, PresentableError>, Never>) in
            queue({ [self] in
                guard let store else { cont.resume(returning: .failure(Self.refusalError(.noAccount))); return }
                let party = memo.partyOf(call)
                switch model.begin(store.state, call: call, targets: targets, inputs: inputs(store.state), party: party, now: now()) {
                case .failure(let r):
                    cont.resume(returning: .failure(Self.refusalError(r.refusal)))
                case .success(let park):
                    after([])
                    let r = await store.transfer(park.call, to: park.destination)
                    model.parkSent(accepted: (try? r.get()) != nil, now: now())
                    if case .success = r { log("handoff: call \(call.rawValue) parking") }
                    after(model.reconcile(store.state, now: now()))
                    cont.resume(returning: r)
                }
            }, onCancel: {
                cont.resume(returning: .failure(Self.refusalError(.busy)))
            })
        }
    }

    @discardableResult
    public func cancel() async -> HandoffRefusal? { await op { $0.cancel() } }

    /// Claims an incoming handoff. The microphone prompt (first call only) is answered BEFORE the claim, never inside the
    /// takeover's time budget.
    @discardableResult
    public func accept(_ handoffID: String) async -> HandoffRefusal? {
        await store?.promptForMicrophoneIfNeeded()
        return await op { [self] m in
            guard let store else { return .refused(.noAccount) }
            return m.accept(store.state, handoffID: handoffID, inputs: inputs(store.state), now: now())
        }
    }

    @discardableResult
    public func decline(_ handoffID: String) async -> HandoffRefusal? { await op { $0.decline(handoffID: handoffID) } }

    /// The platform could not keep the app running for the whole source handoff (iOS background time ran out): withdraws
    /// the offer while it can and marks the outcome.
    public func interrupted() {
        queue { [self] in after(model.interrupted().effects) }
    }

    /// `interrupted`, returning once there is nothing left that needs the app: the handoff ended, or its retrieve call was
    /// placed (see `resolveWithdrawals`). While the park or the offer request is still in flight, the cancel is sent as
    /// soon as the offer is known (or the offer is not sent at all); this waits for that. The caller bounds the wait.
    public func withdrawForBackground() async {
        guard !closed else { return }
        await withCheckedContinuation { (cont: CheckedContinuation<Void, Never>) in
            queue({ [self] in
                withdrawWaiters.append(cont)
                after(model.interrupted().effects)
            }, onCancel: {
                cont.resume()
            })
        }
    }

    /// Resolved when nothing is left that needs the app running: the handoff ended (taken, retrieved, failed, gone) or its
    /// retrieve call has actually been placed (CallKit then keeps the app running). A claimed handoff, a cancel without its
    /// answer, or a retrieve still being placed keep the background task (the keeper's bound and iOS's expiry still apply).
    private func resolveWithdrawals() {
        guard !withdrawWaiters.isEmpty else { return }
        let src = snapshot.source
        let nothingLeft = src == nil || src!.phase.isFinal || (src!.phase == .retrieving && src!.retrieveCall != nil)
        guard nothingLeft else { return }
        let w = withdrawWaiters
        withdrawWaiters = []
        for c in w { c.resume() }
    }

    private func op(_ block: @escaping @MainActor (HandoffModel) -> HandoffOutcome) async -> HandoffRefusal? {
        guard !closed else { return .unknownHandoff }
        return await withCheckedContinuation { (cont: CheckedContinuation<HandoffRefusal?, Never>) in
            queue({ [self] in
                let out = block(model)
                after(out.effects)
                cont.resume(returning: out.refusal)
            }, onCancel: {
                cont.resume(returning: .unknownHandoff)
            })
        }
    }

    /// A gateway listing: applied on the queue.
    public func observe(_ o: HandoffObservation) {
        queue { [self] in
            guard let store else { return }
            let v = gateway?.view()
            let links = v?.links ?? [:]
            let resolve: (String) -> UUID? = { hosted in links.first { $0.value == hosted }?.key }
            after(model.observe(store.state, list: o.handoffs, installationID: v?.installationID ?? "", resolve: resolve, now: now()))
        }
    }

    /// The store folded an event: learn the parties at once (CallKit and the screens read them next), then reconcile.
    public func stateDidChange() {
        guard let store else { return }
        memo.learn(store.state, snapshot)
        guard snapshot.source != nil || !snapshot.incoming.isEmpty, !reconcilePending else { return }
        reconcilePending = true
        queue { [self] in
            reconcilePending = false
            guard let store = self.store else { return }
            after(model.reconcile(store.state, now: now()))
        }
    }

    /// Stops for good (app shutdown): nothing more runs.
    public func close() {
        closed = true
        cancelTimer?(); cancelTimer = nil
        let waiters = withdrawWaiters
        withdrawWaiters = []
        for w in waiters { w.resume() }
        let pending = jobs
        jobs = []
        for j in pending { j.cancel() }
    }

    /// Waits until the queue and the calls it started are done (tests).
    public func settle() async {
        while true {
            if let w = worker { await w.value; continue }
            if let t = running.values.first { await t.value; continue }
            return
        }
    }

    // MARK: queue

    private func queue(_ job: @escaping @MainActor () async -> Void, onCancel: @escaping @MainActor () -> Void = {}) {
        guard !closed else { onCancel(); return }
        jobs.append(Job(run: job, cancel: onCancel))
        guard worker == nil else { return }
        worker = Task { @MainActor [weak self] in
            while let self, !self.closed, !self.jobs.isEmpty {
                let j = self.jobs.removeFirst()
                await j.run()
            }
            if let self {
                if self.closed && !self.jobs.isEmpty {
                    let pending = self.jobs
                    self.jobs = []
                    for j in pending { j.cancel() }
                }
                self.worker = nil
            }
        }
    }

    private func spawn(_ work: @escaping @MainActor () async -> Void) {
        let key = UUID()
        running[key] = Task { @MainActor [weak self] in
            await work()
            self?.running[key] = nil
        }
    }

    // MARK: effects

    private func send(_ r: HandoffRequest) {
        let seq = r.seq
        let what = r.action?.rawValue ?? (r.listing ? "list" : "offer")
        if r.refresh {
            // The listing comes back like any other (through `observe`); a failure is bounded by the model's deadline.
            if let gw = gateway {
                gw.list { [weak self] list in
                    guard let list else { return }
                    self?.observe(HandoffObservation(revision: -1, handoffs: list))
                }
            }
            return
        }
        if r.listing {
            let done: @MainActor ([HandoffRecord]?) -> Void = { [weak self] list in
                self?.queue { [weak self] in
                    guard let self, let store = self.store else { return }
                    self.after(self.model.listed(store.state, seq: seq, list: list, now: self.now()))
                }
            }
            if let gw = gateway { gw.list(done: done) } else { done(nil) }
            return
        }
        let reply: @MainActor (HandoffReply) -> Void = { [weak self] rep in
            guard let self else { return }
            self.log("handoff: \(what) \(r.isOffer ? rep.handoffID : r.handoffID): \(rep.status)")
            self.queue { [weak self] in
                guard let self, let store = self.store else { return }
                self.after(self.model.result(store.state, seq: seq, reply: rep, now: self.now()))

            }
        }
        // No gateway: an offer is certainly not sent (a definite refusal); other requests are unknown.
        guard let gw = gateway else { reply(HandoffReply(r.isOffer ? .rejected : .unreachable)); return }
        if r.isOffer { gw.offer(r.offer(), done: reply) } else if let a = r.action { gw.act(a, handoffID: r.handoffID, done: reply) }
    }

    private func place(_ p: HandoffPlacement) {
        // The party is announced before the call is placed: the call can be in the state before its id is known, and the
        // slot must never reach a screen or CallKit.
        if let party = p.party { memo.expect(dial: p.dial, party: party) }
        spawn { [weak self] in
            guard let self else { return }
            let r = await self.performPlace(p.account, p.dial, p.party)
            switch r {
            case .success(let id): if let party = p.party { self.memo.bind(id, dial: p.dial, party: party) }
            case .failure: self.memo.unexpect(dial: p.dial)
            }
            if let store = self.store { self.memo.learn(store.state, self.snapshot) }
            let token = p.token
            self.queue { [weak self] in
                guard let self else { return }
                self.after(self.model.placed(token: token, call: try? r.get(), now: self.now()))
            }
        }
    }

    private func performPlace(_ account: AccountID, _ dial: String, _ party: String?) async -> Result<CallID, PresentableError> {
        if let placeCall { return await placeCall(account, dial, party) }
        guard let store else { return .failure(Self.refusalError(.noAccount)) }
        return await store.placeCall(account: account, to: dial)
    }

    private func hangUp(_ id: CallID) {
        spawn { [weak self] in
            guard let self else { return }
            if let hangUpCall = self.hangUpCall { await hangUpCall(id) } else { await self.store?.hangUp(id) }
        }
    }

    /// Runs the model's effects, publishes its snapshot, tidies the parked call and re-arms the timer.
    private func after(_ effects: [HandoffEffect]) {
        for e in effects {
            switch e {
            case .request(let r): send(r)
            case .place(let p): place(p)
            case .hangUp(let id): hangUp(id)
            }
        }
        let cur = model.snapshot()
        let old = snapshot
        if cur != old {
            logChange(old, cur)
            snapshot = cur
        }
        if let store {
            memo.learn(store.state, cur)
            tidyParkedCall(cur.source, store)
        }
        resolveWithdrawals()
        let live = cur.source.map { !$0.phase.isFinal } ?? false
        if live != sourceLive {
            sourceLive = live
            onSourceLiveChanged?(live)
        }
        cancelTimer?()
        cancelTimer = nil
        let t = now()
        // Never re-arm on a deadline already past that has already fired without progress (no busy loop).
        if let d = model.nextDeadline(), !closed, !(d <= t && d == firedFor && cur == old) {
            let wait = max(0, d.timeIntervalSince(t)) + 0.01
            cancelTimer = schedule(wait) { [weak self] in
                self?.queue { [weak self] in
                    guard let self, let store = self.store else { return }
                    self.firedFor = d
                    self.after(self.model.reconcile(store.state, now: self.now()))
                }
            }
        }
    }

    /// The parked call is not a transfer to the user: once the core ended it (parked), its card goes (the status banner
    /// replaces it); a park that failed leaves the call with no "transfer failed" line (the banner says so).
    private func tidyParkedCall(_ src: SourceHandoff?, _ store: AppStore) {
        guard let src, let c = store.state.calls[src.call] else { return }
        if c.isEnded && src.phase != .parking && src.failure != .callEnded {
            store.dismissCall(src.call)
        } else if src.failure == .transfer, c.transfer?.phase == .failed, c.transfer?.failureDismissed == false {
            store.dismissTransferFailure(src.call)
        }
    }

    private func logChange(_ old: HandoffSnapshot, _ cur: HandoffSnapshot) {
        if let s = cur.source, old.source == nil || old.source?.phase != s.phase || old.source?.handoffID != s.handoffID {
            log("handoff: source call \(s.call.rawValue) phase \(s.phase) id \(s.handoffID) retrieve \(s.retrieve) failure \(s.failure)")
        }
        for t in cur.incoming where old.incoming.first(where: { $0.id == t.id })?.phase != t.phase {
            log("handoff: incoming \(t.id) phase \(t.phase) lost \(t.lost)")
        }
    }

    static func refusalError(_ r: HandoffRefusal) -> PresentableError {
        PresentableError(title: HandoffPresentation.failedText, detail: HandoffPresentation.refusalText(r))
    }

    // MARK: the one party override (retrieve, takeover and pickup calls)

    /// `st` as the screens show it: the retrieve, takeover and pickup calls with their real party instead of the dialled
    /// slot or code, and the call being parked without its transfer progress. Engine decisions keep reading the raw state.
    /// Pure (reads the observable snapshot, so a view re-renders when it changes).
    public func display(_ st: AppState) -> AppState {
        var out = memo.display(st)
        if let src = snapshot.source, src.phase == .parking, out.calls[src.call]?.transfer != nil {
            out.calls[src.call]?.transfer = nil
        }
        return out
    }

    /// The party the screens and CallKit show for `call` (its remembered override), nil when none.
    public func partyOf(_ call: CallID) -> String? { memo.partyOf(call) }

    // MARK: directed call pickup

    /// Picks up the call ringing for a contact: the conditions are checked again on the queue at press time, the party is
    /// announced before the call is placed (it can appear in the state first) and bound to its id. nil when a condition no
    /// longer holds.
    public func pickUp(name: String, address: String, subscription: AccountID?, presence: PresenceState) async -> Result<CallID, PresentableError>? {
        guard !closed else { return nil }
        // The first call's microphone prompt is answered before the queue is entered (it must not stall the handoff).
        await store?.promptForMicrophoneIfNeeded()
        guard !closed else { return nil }
        return await withCheckedContinuation { (cont: CheckedContinuation<Result<CallID, PresentableError>?, Never>) in
            queue({ [self] in
                guard let store else { cont.resume(returning: nil); return }
                let st = store.state
                let action = PickupPresentation.action(st, codes: pickupCodes(st), subscription: subscription, presence: presence, address: address)
                guard action.shown, let account = st.profiles.first(where: { $0.id == action.account })?.engineID else {
                    cont.resume(returning: nil); return
                }
                let party = PickupPresentation.party(name: name, extension: action.extensionNumber)
                memo.expect(dial: action.dial, party: party)
                let r = await performPlace(account, action.dial, party)
                switch r {
                case .success(let id): memo.bind(id, dial: action.dial, party: party)
                case .failure: memo.unexpect(dial: action.dial)
                }
                memo.learn(store.state, snapshot)
                cont.resume(returning: r)
            }, onCancel: {
                cont.resume(returning: nil)
            })
        }
    }
}
