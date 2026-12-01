import DringgKit
import XCTest
@testable import DringgAppCore

/// Records the gateway requests of a coordinator and answers them by hand.
@MainActor
final class FakeHandoffGateway: HandoffGateway {
    var offers: [(HandoffOffer, @MainActor (HandoffReply) -> Void)] = []
    var acts: [(HandoffAction, String, @MainActor (HandoffReply) -> Void)] = []
    var lists: [@MainActor ([HandoffRecord]?) -> Void] = []
    var peerRefreshes: [String] = []
    var currentView: HandoffGatewayView
    init(links: [UUID: String] = [hoProfile: hoHosted]) {
        currentView = HandoffGatewayView(enrolled: true, installationID: hoSelf, links: links, peers: hoInputs().peers,
                                         peersFetchedAt: hoInputs().peersFetchedAt)
    }
    func refreshPeers(account: String) { peerRefreshes.append(account) }
    func offer(_ offer: HandoffOffer, done: @escaping @MainActor (HandoffReply) -> Void) { offers.append((offer, done)) }
    func act(_ action: HandoffAction, handoffID: String, done: @escaping @MainActor (HandoffReply) -> Void) { acts.append((action, handoffID, done)) }
    func list(done: @escaping @MainActor ([HandoffRecord]?) -> Void) { lists.append(done) }
    func view() -> HandoffGatewayView { currentView }
}

final class TestClock: @unchecked Sendable {
    private let lock = NSLock()
    private var value = Date(timeIntervalSince1970: 2_000_000)
    var now: Date { lock.lock(); defer { lock.unlock() }; return value }
    func advance(_ s: TimeInterval) { lock.lock(); value = value.addingTimeInterval(s); lock.unlock() }
}

/// The glue over the real store and FakeEngine: the store's own coordinator (or one with a manual timer), a recording gateway.
@MainActor
final class HoEnv {
    let engine = FakeEngine()
    let clock = TestClock()
    let defaults: UserDefaults
    let suite = "handoff-coordinator-\(UUID().uuidString)"
    let store: AppStore
    let gw = FakeHandoffGateway()
    var timers: [(id: Int, delay: TimeInterval, work: @MainActor () -> Void)] = []
    var timerSeq = 0
    var logs: [String] = []
    /// The coordinator under test: the store's own, or (manualTimer) a separate one on the same store.
    private(set) var c: HandoffCoordinator!
    private var separate = false
    let account = AccountID(rawValue: 1)

    init() {
        defaults = UserDefaults(suiteName: suite)!
        let clock = self.clock, engine = self.engine
        store = AppStore(factory: { engine }, clock: { clock.now }, hostedDefaults: defaults)
    }

    func start(manualTimer: Bool = false) async {
        await store.start()
        let saved = await store.saveAccount(StoredAccount(id: hoProfile, username: "alice", domain: "pbx"), password: "pw")
        XCTAssertNil(saved)
        if manualTimer {
            separate = true
            c = HandoffCoordinator(prefs: HandoffPrefs(defaults: defaults), random: { min(4, $0 - 1) }, now: { [clock] in clock.now },
                                   schedule: { [weak self] delay, work in
                                       guard let self else { return {} }
                                       self.timerSeq += 1
                                       let id = self.timerSeq
                                       self.timers.append((id, delay, work))
                                       return { [weak self] in self?.timers.removeAll { $0.id == id } }
                                   }, log: { [weak self] in self?.logs.append($0) })
            c.store = store
        } else {
            c = store.handoff
        }
        c.gateway = gw
        XCTAssertNil(c.saveSettings(HandoffSettingsForm(parkTemplate: "8{slot}", parkSlots: "701-720"), for: hoProfile))
        engine.nextCall = CallID(rawValue: 10)
    }

    func shutdown() async {
        await store.shutdown()
        defaults.removePersistentDomain(forName: suite)
    }

    func send(_ e: Event) async {
        store.apply(e)
        if separate { c.stateDidChange() }
        await c.settle()
    }
    func call(_ id: Int32, _ s: CallState, direction: CallDirection = .outgoing, uri: String = hoParty) async {
        await send(.callState(callID: CallID(rawValue: id), accountID: account, state: s, direction: direction, remoteURI: uri, sipStatus: 200, reason: ""))
    }
    func transfer(_ id: Int32, _ s: TransferState) async {
        await send(.callTransfer(accountID: account, callID: CallID(rawValue: id), state: s, sipStatus: 200, reason: ""))
    }
    func fireTimer() async {
        guard !timers.isEmpty else { return XCTFail("no timer") }
        let t = timers.removeFirst()
        t.work()
        await c.settle()
    }
    func observe(_ recs: HandoffRecord...) async {
        c.observe(HandoffObservation(revision: 1, handoffs: recs))
        await c.settle()
    }
    func sourceRec(_ s: HandoffState) -> HandoffRecord { hoRecord(.source, s, claimer: s == .claimed || s == .completed ? hoPeer : "") }

    /// Call 1 active, moved to the peer and parked: the offer is waiting for its reply.
    func parked() async {
        await call(1, .active)
        let r = await c.begin(CallID(rawValue: 1), targets: [hoPeer])
        if case .failure(let e) = r { XCTFail(e.detail) }
        await transfer(1, .succeeded)
        await call(1, .ended)
    }
}

@MainActor
final class HandoffCoordinatorTests: XCTestCase {
    func testSourceFlowThroughTheQueueAndTheGateway() async {
        let e = HoEnv()
        await e.start(manualTimer: true)
        await e.call(1, .active)
        XCTAssertTrue(e.c.availability(e.store.state, call: CallID(rawValue: 1)).available, "available from the saved settings and the gateway view")
        let r = await e.c.begin(CallID(rawValue: 1), targets: [hoPeer])
        if case .failure(let err) = r { XCTFail(err.detail) }
        XCTAssertEqual(e.engine.calls.last, "transfer:1:8705")
        XCTAssertEqual(e.c.snapshot.source?.phase, .parking)
        XCTAssertEqual(e.c.availability(e.store.state, call: CallID(rawValue: 1)).reason, .transferInProgress, "the parked call: its transfer is in flight")
        await e.call(2, .active)
        XCTAssertEqual(e.c.availability(e.store.state, call: CallID(rawValue: 2)).reason, .busy, "another call: busy while moving")
        XCTAssertNil(e.c.display(e.store.state).calls[CallID(rawValue: 1)]?.transfer, "the parked call shows no transfer progress")
        XCTAssertNotNil(e.store.state.calls[CallID(rawValue: 1)]?.transfer, "the core's state still has it")
        await e.transfer(1, .succeeded)
        await e.call(1, .ended)
        XCTAssertEqual(e.gw.offers.count, 1)
        XCTAssertEqual(e.gw.offers.first?.0.slot, "705")
        XCTAssertNil(e.store.state.calls[CallID(rawValue: 1)], "the parked call's card goes")
        e.gw.offers[0].1(HandoffReply(.ok, handoffID: hoID))
        await e.c.settle()
        XCTAssertTrue(e.c.snapshot.source?.canCancel == true)
        XCTAssertFalse(e.timers.isEmpty, "the give-up deadline is armed")
        await e.observe(e.sourceRec(.claimed))
        await e.observe(e.sourceRec(.completed))
        XCTAssertEqual(e.c.snapshot.source?.phase, .taken)
        e.clock.advance(5)
        await e.fireTimer()
        XCTAssertNil(e.c.snapshot.source, "gone after the linger")
        for line in e.logs {
            for secret in ["705", "Alice", "0612345678"] { XCTAssertFalse(line.contains(secret), "log shows \(secret): \(line)") }
        }
        XCTAssertTrue(e.logs.contains { $0.contains("phase taken") })
        XCTAssertEqual(e.engine.mainThreadCalls, 0, "engine calls off the main thread")
        await e.shutdown()
    }

    func testTimerRetrievesAndTheRetrieveCallShowsTheOriginalParty() async {
        let e = HoEnv()
        await e.start(manualTimer: true)
        await e.parked()
        e.gw.offers[0].1(HandoffReply(.ok, handoffID: hoID))
        await e.c.settle()
        e.clock.advance(35)
        await e.fireTimer()
        XCTAssertEqual(e.gw.acts.count, 1)
        XCTAssertEqual(e.gw.acts[0].0, .cancel, "withdrawn first")
        e.gw.acts[0].2(HandoffReply(.ok, state: .cancelled))
        await e.c.settle()
        let src = e.c.snapshot.source!
        XCTAssertEqual(src.retrieve, .noAnswer)
        XCTAssertTrue(e.engine.calls.contains("makeCall:1:705"))
        let id = src.retrieveCall!
        await e.call(id.rawValue, .active, uri: "sip:705@pbx")
        XCTAssertEqual(e.c.display(e.store.state).calls[id]?.remoteURI, hoParty, "the screens show the original party, not the slot")
        XCTAssertEqual(e.c.partyOf(id), hoParty, "CallKit reads the same override")
        e.clock.advance(10)
        await e.fireTimer()
        e.clock.advance(10)
        while !e.timers.isEmpty { await e.fireTimer() }
        XCTAssertNil(e.c.snapshot.source, "the handoff is gone")
        XCTAssertEqual(e.c.display(e.store.state).calls[id]?.remoteURI, hoParty, "the party outlives it")
        await e.shutdown()
    }

    func testNoGatewayRetrievesAtOnce() async {
        let e = HoEnv()
        await e.start()
        await e.call(1, .active)
        _ = await e.c.begin(CallID(rawValue: 1), targets: [hoPeer])
        e.c.gateway = nil
        await e.transfer(1, .succeeded)
        await e.call(1, .ended)
        XCTAssertEqual(e.c.snapshot.source?.retrieve, .offerFailed)
        XCTAssertEqual(e.c.availability(e.store.state, call: CallID(rawValue: 99)).reason, .callNotActive, "an unknown call is not active")
        await e.shutdown()
    }

    func testTargetRingsClaimsAndConnects() async {
        let e = HoEnv()
        await e.start()
        await e.observe(hoRecord(.target, .offered))
        XCTAssertEqual(e.c.snapshot.ringing.count, 1, "rings")
        let refusal = await e.c.accept(hoID)
        XCTAssertNil(refusal)
        XCTAssertEqual(e.gw.acts.count, 1)
        XCTAssertEqual(e.gw.acts[0].0, .claim)
        XCTAssertEqual(e.gw.acts[0].1, hoID)
        XCTAssertTrue(e.c.snapshot.ringing.isEmpty, "no longer ringing")
        e.gw.acts[0].2(HandoffReply(.ok, slot: "705"))
        await e.c.settle()
        XCTAssertTrue(e.engine.calls.contains("makeCall:1:705"))
        let inc = e.c.snapshot.incoming[0]
        XCTAssertEqual(inc.phase, .connecting)
        let call = inc.call!
        await e.call(call.rawValue, .active, uri: "sip:705@pbx")
        XCTAssertEqual(e.gw.acts.last?.0, .claim, "not before the empty-slot window")
        e.clock.advance(2)
        await e.send(.callMedia(callID: call, state: .active, srtpActive: true, codec: "opus"))
        XCTAssertEqual(e.gw.acts.last?.0, .complete)
        XCTAssertEqual(e.c.display(e.store.state).calls[call]?.remoteURI, "\"Alice Martin\" <tel:0612345678>")
        // A declined prompt is gone at once.
        let e2 = HoEnv()
        await e2.start()
        await e2.observe(hoRecord(.target, .offered))
        _ = await e2.c.decline(hoID)
        XCTAssertEqual(e2.gw.acts.first?.0, .decline)
        XCTAssertTrue(e2.c.snapshot.incoming.isEmpty)
        await e.shutdown(); await e2.shutdown()
    }

    func testPickupDialsTheCodeAndShowsTheContact() async {
        let e = HoEnv()
        await e.start()
        XCTAssertNil(e.c.saveSettings(HandoffSettingsForm(parkTemplate: "8{slot}", parkSlots: "701-720", pickupCode: "**"), for: hoProfile))
        XCTAssertEqual(e.c.saveSettings(HandoffSettingsForm(pickupCode: "x"), for: hoProfile), "Use 1 to 8 characters among 0-9, * and #.")
        XCTAssertEqual(e.c.pickupCodes(), [hoProfile: "**"], "nothing saved when invalid")
        await e.send(.registration(accountID: e.account, state: .registered, sipStatus: 200, reason: "OK"))
        let r = await e.c.pickUp(name: "Alice Martin", address: "sip:1001@pbx", subscription: e.account, presence: .ringing)
        guard case .success(let id)? = r else { return XCTFail("placed") }
        XCTAssertTrue(e.engine.calls.contains("makeCall:1:**1001"), "the code then the extension")
        await e.send(.callState(callID: id, accountID: e.account, state: .ringing, direction: .outgoing, remoteURI: "sip:**1001@pbx", sipStatus: 180, reason: ""))
        XCTAssertEqual(e.c.display(e.store.state).calls[id]?.remoteURI, "\"Picked up from Alice Martin\" <tel:1001>")
        // Checked again at press time: a contact no longer ringing places nothing.
        let refused = await e.c.pickUp(name: "Bob", address: "1002", subscription: e.account, presence: .available)
        XCTAssertNil(refused)
        XCTAssertFalse(e.engine.calls.contains { $0.hasSuffix(":**1002") })
        // Not registered: nothing either.
        await e.send(.registration(accountID: e.account, state: .failed, sipStatus: 403, reason: ""))
        let again = await e.c.pickUp(name: "Bob", address: "1002", subscription: e.account, presence: .ringing)
        XCTAssertNil(again)
        // The injected placer (CallKit on iOS) gets the party, never only the dial string.
        var placed: [(String, String?)] = []
        e.c.placeCall = { _, dial, party in placed.append((dial, party)); return .success(CallID(rawValue: 33)) }
        await e.send(.registration(accountID: e.account, state: .registered, sipStatus: 200, reason: "OK"))
        _ = await e.c.pickUp(name: "Carol", address: "1003", subscription: e.account, presence: .ringing)
        XCTAssertEqual(placed.first?.0, "**1003")
        XCTAssertEqual(placed.first?.1, "\"Picked up from Carol\" <tel:1003>")
        XCTAssertEqual(e.c.partyOf(CallID(rawValue: 33)), "\"Picked up from Carol\" <tel:1003>")
        await e.shutdown()
    }

    func testCloseStopsEverything() async {
        let e = HoEnv()
        await e.start()
        await e.observe(hoRecord(.target, .offered))
        e.c.close()
        let refusal = await e.c.accept(hoID)
        XCTAssertEqual(refusal, .unknownHandoff)
        await e.c.settle()
        XCTAssertTrue(e.gw.acts.isEmpty, "nothing runs after close")
        await e.shutdown()
    }

    /// Corrected behaviour 1 through the glue: a lost offer reply fetches the listing before retrieving.
    func testALostOfferReplyFetchesTheListingBeforeRetrieving() async {
        let e = HoEnv()
        await e.start()
        await e.parked()
        e.gw.offers[0].1(HandoffReply(.unreachable))
        await e.c.settle()
        XCTAssertEqual(e.gw.lists.count, 1, "the listing is asked for")
        XCTAssertFalse(e.engine.calls.contains { $0.hasPrefix("makeCall") })
        e.gw.lists[0]([e.sourceRec(.offered)])
        await e.c.settle()
        XCTAssertEqual(e.gw.acts.count, 1)
        XCTAssertEqual(e.gw.acts[0].0, .cancel)
        XCTAssertEqual(e.gw.acts[0].1, hoID)
        e.gw.acts[0].2(HandoffReply(.ok, state: .cancelled))
        await e.c.settle()
        XCTAssertEqual(e.c.snapshot.source?.retrieve, .offerFailed)
        await e.shutdown()
    }

    /// Corrected behaviour 3: no timer is re-armed on a deadline already past without progress.
    func testNoTimerIsRearmedOnAPastDeadlineWithoutProgress() async {
        let e = HoEnv()
        await e.start(manualTimer: true)
        await e.parked()
        e.gw.offers[0].1(HandoffReply(.ok, handoffID: hoID))
        await e.c.settle()
        _ = await e.c.cancel()
        e.clock.advance(30)
        await e.fireTimer()
        XCTAssertTrue(e.timers.isEmpty, "not re-armed: \(e.timers.count)")
        e.gw.acts[0].2(HandoffReply(.ok, state: .cancelled))
        await e.c.settle()
        XCTAssertEqual(e.c.snapshot.source?.phase, .retrieving, "the reply makes progress")
        XCTAssertFalse(e.timers.isEmpty, "armed again with progress")
        await e.shutdown()
    }

    /// Corrected behaviour 7: the party is announced before the call is placed; the slot is never displayed, even when the
    /// core reports the call before the placing intent returns.
    func testTheRetrieveCallShowsThePartyFromItsFirstAppearance() async {
        let e = HoEnv()
        await e.start()
        // One slot, so the store's own (randomised) coordinator dials a known string.
        XCTAssertNil(e.c.saveSettings(HandoffSettingsForm(parkTemplate: "8{slot}", parkSlots: "705-705"), for: hoProfile))
        var seen: [String?] = []
        e.store.onStateChange = { [weak e] _, new in
            guard let e, new.calls[CallID(rawValue: 10)] != nil else { return }
            seen.append(e.c.display(new).calls[CallID(rawValue: 10)]?.remoteURI)
        }
        e.engine.eventsBeforeReturn = [.callState(callID: CallID(rawValue: 10), accountID: e.account, state: .dialing, direction: .outgoing,
                                                  remoteURI: "sip:705@pbx", sipStatus: 0, reason: "")]
        await e.call(1, .active)
        _ = await e.c.begin(CallID(rawValue: 1), targets: [hoPeer])
        await e.transfer(1, .succeeded)
        await e.call(1, .ended)
        e.gw.offers[0].1(HandoffReply(.rejected))
        await e.c.settle()
        let deadline = Date().addingTimeInterval(3)
        while seen.isEmpty, Date() < deadline { try? await Task.sleep(for: .milliseconds(10)) }
        XCTAssertFalse(seen.isEmpty)
        XCTAssertTrue(seen.allSatisfy { $0 == hoParty }, "never the slot: \(seen)")
        await e.shutdown()
    }

    /// Corrected behaviour 7 (second half): a call that was itself retrieved, taken over or picked up is offered with its
    /// real party when moved again.
    func testAMovedAgainCallIsOfferedWithItsRealParty() async {
        let e = HoEnv()
        await e.start()
        await e.send(.registration(accountID: e.account, state: .registered, sipStatus: 200, reason: "OK"))
        XCTAssertNil(e.c.saveSettings(HandoffSettingsForm(parkTemplate: "8{slot}", parkSlots: "701-720", pickupCode: "**"), for: hoProfile))
        e.engine.nextCall = CallID(rawValue: 5)
        guard case .success(let id)? = await e.c.pickUp(name: "Alice Martin", address: "1001", subscription: e.account, presence: .ringing) else { return XCTFail() }
        await e.call(id.rawValue, .active, uri: "sip:**1001@pbx")
        _ = await e.c.begin(id, targets: [hoPeer])
        await e.transfer(id.rawValue, .succeeded)
        XCTAssertEqual(e.gw.offers.first?.0.callerName, "Picked up from Alice Martin")
        XCTAssertEqual(e.gw.offers.first?.0.callerNumber, "1001", "never the dial string with its code")
        await e.shutdown()
    }

    func testALiveHandoffKeepsTheAppBusyAndItsAccountAnswerable() async {
        let e = HoEnv()
        await e.start()
        XCTAssertFalse(e.c.holdsCall)
        var live: [Bool] = []
        e.c.onSourceLiveChanged = { live.append($0) }
        await e.parked()
        XCTAssertTrue(e.store.state.liveCalls.isEmpty && e.c.holdsCall, "no live call, but a parked one")
        XCTAssertEqual(e.c.liveSourceProfile, hoProfile)
        XCTAssertEqual(live, [true], "the platform is told the source is live (iOS: background task)")
        // The ring-back of the parked call is an ordinary incoming call (never auto-declined).
        await e.call(50, .incoming, direction: .incoming)
        XCTAssertEqual(e.store.state.calls[CallID(rawValue: 50)]?.state, .incoming)
        XCTAssertFalse(e.engine.calls.contains("declineFork:50"))
        let t = HoEnv()
        await t.start()
        await t.observe(hoRecord(.target, .offered))
        XCTAssertFalse(t.c.holdsCall, "ringing is not holding a call")
        _ = await t.c.accept(hoID)
        XCTAssertTrue(t.c.holdsCall, "claiming holds the call")
        await e.shutdown(); await t.shutdown()
    }

    /// Fix 1 through the glue: a cancel answered 409 asks for a listing, whose claimed record is then followed.
    func testACancel409RefreshesTheListing() async {
        let e = HoEnv()
        await e.start()
        await e.parked()
        e.gw.offers[0].1(HandoffReply(.ok, handoffID: hoID))
        await e.c.settle()
        _ = await e.c.cancel()
        e.gw.acts[0].2(HandoffReply(.conflict))
        await e.c.settle()
        XCTAssertEqual(e.gw.lists.count, 1, "a listing is asked for")
        e.gw.lists[0]([e.sourceRec(.claimed)])
        await e.c.settle()
        XCTAssertEqual(e.c.snapshot.source?.phase, .claimed)
        XCTAssertEqual(e.gw.acts.count, 1, "no second cancel")
        await e.shutdown()
    }

    /// Fix 3: the background withdrawal returns once the cancel was answered.
    func testWithdrawForBackgroundWaitsForTheCancel() async {
        let e = HoEnv()
        await e.start()
        await e.parked()
        e.gw.offers[0].1(HandoffReply(.ok, handoffID: hoID))
        await e.c.settle()
        var done = false
        let t = Task { @MainActor in await e.c.withdrawForBackground(); done = true }
        let deadline = Date().addingTimeInterval(3)
        while e.gw.acts.isEmpty, Date() < deadline { try? await Task.sleep(for: .milliseconds(5)) }
        XCTAssertFalse(done)
        XCTAssertEqual(e.gw.acts.first?.0, .cancel)
        e.gw.acts[0].2(HandoffReply(.ok, state: .cancelled))
        await t.value
        XCTAssertTrue(done)
        // Fix 4: released only once the retrieve call was actually placed (CallKit then keeps the app running).
        XCTAssertEqual(e.c.snapshot.source?.phase, .retrieving)
        XCTAssertNotNil(e.c.snapshot.source?.retrieveCall)
        XCTAssertTrue(e.engine.calls.contains { $0.hasPrefix("makeCall") })
        XCTAssertTrue(e.c.snapshot.source?.interrupted == true)
        await e.shutdown()
    }

    /// Rule 8: a background withdrawal while the park is in flight waits until there is nothing left to withdraw (the
    /// offer is not sent; the call is brought back); during the offer in flight it waits for the cancel's answer.
    func testWithdrawalDuringParkingAndDuringTheOfferInFlight() async {
        let e = HoEnv()
        await e.start()
        await e.call(1, .active)
        _ = await e.c.begin(CallID(rawValue: 1), targets: [hoPeer])
        var done = false
        let t = Task { @MainActor in await e.c.withdrawForBackground(); done = true }
        try? await Task.sleep(for: .milliseconds(20))
        XCTAssertFalse(done, "the park outcome is not known yet")
        await e.transfer(1, .succeeded)
        await t.value
        XCTAssertTrue(e.gw.offers.isEmpty, "the offer was never sent")
        XCTAssertEqual(e.c.snapshot.source?.phase, .retrieving)
        XCTAssertNotNil(e.c.snapshot.source?.retrieveCall, "released after the retrieve call was placed")

        let e2 = HoEnv()
        await e2.start()
        await e2.parked()
        var done2 = false
        let t2 = Task { @MainActor in await e2.c.withdrawForBackground(); done2 = true }
        try? await Task.sleep(for: .milliseconds(20))
        XCTAssertFalse(done2, "the offer is in flight")
        e2.gw.offers[0].1(HandoffReply(.ok, handoffID: hoID))
        await e2.c.settle()
        XCTAssertEqual(e2.gw.acts.first?.0, .cancel, "cancelled as soon as the offer is known")
        XCTAssertFalse(done2)
        e2.gw.acts[0].2(HandoffReply(.conflict))
        await e2.c.settle()
        XCTAssertEqual(e2.c.snapshot.source?.phase, .claimed)
        XCTAssertFalse(done2, "claimed: the task is kept (the retrieve may still be needed)")
        await e2.observe(e2.sourceRec(.completed))
        await t2.value
        XCTAssertEqual(e2.c.snapshot.source?.phase, .taken, "released when the handoff ended")
        await e.shutdown(); await e2.shutdown()
    }

    /// Fix 4: a retrieve being placed keeps the task until the placement answers.
    func testTheTaskIsKeptWhileTheRetrieveCallIsBeingPlaced() async {
        let e = HoEnv()
        await e.start()
        await e.parked()
        e.gw.offers[0].1(HandoffReply(.ok, handoffID: hoID))
        await e.c.settle()
        var placing: CheckedContinuation<Void, Never>?
        e.c.placeCall = { _, _, _ in
            await withCheckedContinuation { placing = $0 }
            return .success(CallID(rawValue: 44))
        }
        var done = false
        let t = Task { @MainActor in await e.c.withdrawForBackground(); done = true }
        let deadline = Date().addingTimeInterval(3)
        while e.gw.acts.isEmpty, Date() < deadline { try? await Task.sleep(for: .milliseconds(5)) }
        e.gw.acts[0].2(HandoffReply(.ok, state: .cancelled))
        while placing == nil, Date() < deadline { try? await Task.sleep(for: .milliseconds(5)) }
        XCTAssertEqual(e.c.snapshot.source?.phase, .retrieving)
        XCTAssertFalse(done, "the retrieve call is not placed yet")
        placing?.resume()
        await t.value
        XCTAssertEqual(e.c.snapshot.source?.retrieveCall, CallID(rawValue: 44))
        await e.shutdown()
    }

    /// Rule 3: the Move sheet asks for its account's devices; availability does not depend on them.
    func testTheSheetRefreshesItsAccountsPeers() async {
        let e = HoEnv()
        await e.start()
        await e.call(1, .active)
        e.gw.currentView.peers = [:]
        e.gw.currentView.peersFetchedAt = [:]
        XCTAssertTrue(e.c.availability(e.store.state, call: CallID(rawValue: 1)).available)
        let a = e.c.availability(e.store.state, call: CallID(rawValue: 1))
        XCTAssertEqual(HandoffPresentation.sheetState(a), .loading)
        e.c.refreshPeers(for: CallID(rawValue: 1))
        XCTAssertEqual(e.gw.peerRefreshes, [hoHosted])
        let r = await e.c.begin(CallID(rawValue: 1), targets: [hoPeer])
        if case .failure(let err) = r { XCTAssertEqual(err.detail, HandoffPresentation.refusalText(.peersUnknown)) } else { XCTFail() }
        e.gw.currentView.supported = false
        XCTAssertFalse(HandoffPresentation.moveAction(e.c.availability(e.store.state, call: CallID(rawValue: 1)), e.store.state).shown,
                       "an unsupported gateway hides the button")
        await e.shutdown()
    }

    /// The lost-offer bound (34 s) is longer than the background time iOS usually grants (about 30 s): when the time runs
    /// out first, the keeper's withdrawal applies (bounded, the task ended once), and the slot is still not dialled.
    func testBackgroundTimeRunningOutDuringALostOfferRecovery() async {
        let e = HoEnv()
        await e.start()
        await e.parked()
        e.gw.offers[0].1(HandoffReply(.unreachable))
        await e.c.settle()
        e.gw.lists[0](nil)
        await e.c.settle()
        var log: [String] = []
        var timers: [@MainActor () -> Void] = []
        var remaining: TimeInterval = 30
        let keeper = HandoffBackgroundKeeper(platform: .init(
            begin: { _ in log.append("begin"); return true }, end: { log.append("end") }, remaining: { remaining },
            schedule: { _, w in timers.append(w); return {} }),
            withdraw: { [c = e.c!] in log.append("withdraw"); await c.withdrawForBackground() })
        keeper.sourceLiveChanged(true)
        keeper.appDidEnterBackground()
        remaining = HandoffBackgroundKeeper.margin
        timers.removeFirst()()   // the poll: time is nearly over
        try? await Task.sleep(for: .milliseconds(50))
        XCTAssertEqual(log, ["begin", "withdraw"], "nothing to cancel yet: the withdrawal waits, bounded")
        timers.removeLast()()    // the withdrawal bound
        XCTAssertEqual(log, ["begin", "withdraw", "end"])
        XCTAssertFalse(keeper.isHeld)
        XCTAssertTrue(e.c.snapshot.source?.interrupted == true)
        XCTAssertEqual(e.c.snapshot.source?.phase, .offering, "still recovering")
        XCTAssertFalse(e.engine.calls.contains { $0.hasPrefix("makeCall") }, "the slot is not dialled before 34 s")
        await e.shutdown()
    }

    func testInterruptionCancelsTheOfferAndIsShown() async {
        let e = HoEnv()
        await e.start()
        await e.parked()
        e.gw.offers[0].1(HandoffReply(.ok, handoffID: hoID))
        await e.c.settle()
        e.c.interrupted()
        await e.c.settle()
        XCTAssertEqual(e.gw.acts.first?.0, .cancel)
        let src = e.c.snapshot.source!
        XCTAssertNotNil(HandoffPresentation.sourceNotice(src, inputs: e.c.inputs()).detail)
        await e.shutdown()
    }

    func testDeletingTheAccountClearsItsSettings() async {
        let e = HoEnv()
        await e.start()
        XCTAssertEqual(e.store.handoff.prefs.park(hoProfile).template, "8{slot}")
        let deleted = await e.store.deleteAccount(hoProfile)
        XCTAssertNil(deleted)
        XCTAssertEqual(e.store.handoff.prefs.park(hoProfile), ParkSettings())
        await e.shutdown()
    }
}
