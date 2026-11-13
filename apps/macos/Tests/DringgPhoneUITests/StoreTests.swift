@testable import DringgKit
import XCTest
@testable import DringgPhoneUI

/// Records engine calls and lets tests inject events and failures.
final class FakeEngine: EngineClient, @unchecked Sendable {
    let events: AsyncStream<Event>
    private let continuation: AsyncStream<Event>.Continuation
    private let lock = NSLock()
    private var _calls: [String] = []
    private var _lastConfig: AccountConfiguration?
    var failWith: DringgError?
    var nextAccount = AccountID(rawValue: 1)
    var nextCall = CallID(rawValue: 10)
    var eventsBeforeReturn: [Event] = []
    /// When true every addAccount returns a fresh id (1, 2, 3...).
    var autoIncrement = false
    /// Fails only addAccount (the core's validation errors).
    var failAdd: DringgError?
    /// How many addAccount calls fail (default: all while `failAdd` is set).
    var failAddRemaining = Int.max
    private var _configs: [AccountConfiguration] = []
    var addedConfigs: [AccountConfiguration] { lock.lock(); defer { lock.unlock() }; return _configs }

    init() { (events, continuation) = AsyncStream<Event>.makeStream(of: Event.self, bufferingPolicy: .unbounded) }

    var calls: [String] { lock.lock(); defer { lock.unlock() }; return _calls }
    var lastConfig: AccountConfiguration? { lock.lock(); defer { lock.unlock() }; return _lastConfig }
    func send(_ e: Event) { continuation.yield(e) }
    private func rec(_ s: String) throws { lock.lock(); _calls.append(s); lock.unlock(); if let f = failWith { throw f } }

    func addAccount(_ c: AccountConfiguration) throws -> AccountID {
        lock.lock(); _lastConfig = c; _configs.append(c); lock.unlock()
        try rec("addAccount:\(c.username)@\(c.domain)")
        lock.lock()
        let shouldFail = failAdd != nil && failAddRemaining > 0
        if shouldFail { failAddRemaining -= 1 }
        lock.unlock()
        if shouldFail, let f = failAdd { throw f }
        eventsBeforeReturn.forEach(send)
        lock.lock(); defer { lock.unlock() }
        let id = nextAccount
        if autoIncrement { nextAccount = AccountID(rawValue: id.rawValue + 1) }
        return id
    }
    func removeAccount(_ id: AccountID) throws { try rec("removeAccount:\(id.rawValue)") }
    func setRegistered(_ r: Bool, for id: AccountID) throws { try rec("setRegistered:\(id.rawValue):\(r)") }
    func makeCall(account: AccountID, to d: String) throws -> CallID { try rec("makeCall:\(account.rawValue):\(d)"); eventsBeforeReturn.forEach(send); return nextCall }
    func answer(_ c: CallID) throws { try rec("answer:\(c.rawValue)") }
    func hangUp(_ c: CallID) throws { try rec("hangUp:\(c.rawValue)") }
    func setHold(_ h: Bool, for c: CallID) throws { try rec("hold:\(c.rawValue):\(h)") }
    func setMute(_ m: Bool, for c: CallID) throws { try rec("mute:\(c.rawValue):\(m)") }
    func sendDTMF(_ d: String, for c: CallID) throws { try rec("dtmf:\(c.rawValue):\(d)") }
    func shutdown() { try? rec("shutdown"); continuation.finish() }
}

@MainActor
final class StoreTests: XCTestCase {
    func makeStore(_ fake: FakeEngine) -> AppStore { AppStore(factory: { fake }) }

    func waitUntil(_ timeout: TimeInterval = 5, _ cond: @escaping @MainActor () -> Bool) async -> Bool {
        let end = Date().addingTimeInterval(timeout)
        while Date() < end { if cond() { return true }; try? await Task.sleep(nanoseconds: 10_000_000) }
        return cond()
    }

    func testEngineCreationFailureIsVisibleState() async {
        let store = AppStore(factory: {
            throw DringgError(rawStatus: 4, code: .alreadyExists, message: "engine already exists")
        })
        XCTAssertEqual(store.engineStatus, .starting)
        await store.start()
        guard case .failed(let e) = store.engineStatus else { return XCTFail("expected failed, got \(store.engineStatus)") }
        XCTAssertEqual(e.code, .alreadyExists)
        XCTAssertTrue(e.detail.contains("engine already exists"))
        await store.call(account: AccountID(rawValue: 1), to: "600")   // intents degrade, never crash
        XCTAssertNotNil(store.lastError)
    }

    func testIntentsMapToEngineCalls() async {
        let fake = FakeEngine(); let store = makeStore(fake)
        await store.start()
        XCTAssertEqual(store.engineStatus, .running)
        var cfg = AccountConfiguration(username: "1003", domain: "127.0.0.1")
        cfg.srtp = .mandatory
        let acc = await store.addAccount(cfg, password: "pw")
        XCTAssertEqual(acc, AccountID(rawValue: 1))
        XCTAssertEqual(fake.lastConfig?.password, "pw", "password reaches the engine")
        XCTAssertEqual(store.accounts[acc!]?.config?.srtp, .mandatory)
        await store.setRegistered(false, for: acc!)
        let call = await store.call(account: acc!, to: "600")
        XCTAssertEqual(call, CallID(rawValue: 10))
        await store.answer(call!); await store.sendDTMF("12#", for: call!); await store.hangUp(call!)
        await store.removeAccount(acc!)
        XCTAssertEqual(fake.calls, ["addAccount:1003@127.0.0.1", "setRegistered:1:false", "makeCall:1:600", "answer:10",
                                    "dtmf:10:12#", "hangUp:10", "removeAccount:1"])
        XCTAssertNil(store.accounts[acc!])
        XCTAssertNil(store.lastError)
        await store.shutdown()
    }

    func testPasswordNotRetainedInState() async {
        let fake = FakeEngine(); let store = makeStore(fake)
        await store.start()
        await store.addAccount(AccountConfiguration(username: "u", domain: "d"), password: "hunter2-secret")
        XCTAssertFalse(String(reflecting: store.state).contains("hunter2-secret"))
        await store.shutdown()
    }

    func testHoldAndMuteToggleTrackRequestedFlags() async {
        let fake = FakeEngine(); let store = makeStore(fake)
        await store.start()
        let call = CallID(rawValue: 10)
        fake.send(.callState(callID: call, accountID: AccountID(rawValue: 1), state: .active, direction: .outgoing,
                             remoteURI: "sip:600@x", sipStatus: 200, reason: "OK"))
        let seen = await waitUntil { store.calls[call] != nil }
        XCTAssertTrue(seen)
        await store.toggleHold(call); await store.toggleMute(call)
        XCTAssertTrue(store.calls[call]!.holdRequested); XCTAssertTrue(store.calls[call]!.muteRequested)
        await store.toggleHold(call); await store.toggleMute(call)
        XCTAssertFalse(store.calls[call]!.holdRequested); XCTAssertFalse(store.calls[call]!.muteRequested)
        XCTAssertEqual(fake.calls, ["hold:10:true", "mute:10:true", "hold:10:false", "mute:10:false"])
        await store.toggleHold(CallID(rawValue: 999))   // unknown call: no engine call
        XCTAssertEqual(fake.calls.count, 4)
        await store.shutdown()
    }

    func testEngineErrorsSurfaceAndFlagsStayUnchanged() async {
        let fake = FakeEngine(); let store = makeStore(fake)
        await store.start()
        let call = CallID(rawValue: 10)
        fake.send(.callState(callID: call, accountID: AccountID(rawValue: 1), state: .active, direction: .outgoing,
                             remoteURI: "sip:x", sipStatus: 0, reason: ""))
        _ = await waitUntil { store.calls[call] != nil }
        fake.failWith = DringgError(rawStatus: 3, code: .notFound, message: "no such call")
        await store.toggleMute(call)
        XCTAssertFalse(store.calls[call]!.muteRequested)
        XCTAssertEqual(store.lastError?.title, "Mute failed")
        XCTAssertEqual(store.lastError?.code, .notFound)
        XCTAssertTrue(store.lastError!.detail.contains("no such call"))
        store.dismissError(); XCTAssertNil(store.lastError)
        let id = await store.call(account: AccountID(rawValue: 1), to: "bad dest")
        XCTAssertNil(id); XCTAssertEqual(store.lastError?.title, "Place call failed")
        let acc = await store.addAccount(AccountConfiguration(username: "", domain: ""), password: nil)
        XCTAssertNil(acc); XCTAssertTrue(store.accounts.isEmpty)
        fake.failWith = nil
        await store.shutdown()
    }

    func testEventsBeforeCallReturnsCreateEntryOnce() async {
        let fake = FakeEngine(); let store = makeStore(fake)
        fake.eventsBeforeReturn = [.callState(callID: CallID(rawValue: 10), accountID: AccountID(rawValue: 1), state: .dialing,
                                              direction: .outgoing, remoteURI: "sip:600@x", sipStatus: 0, reason: "")]
        await store.start()
        let id = await store.call(account: AccountID(rawValue: 1), to: "600")
        let ok = await waitUntil { store.calls[id!]?.state == .dialing }
        XCTAssertTrue(ok)
        XCTAssertEqual(store.calls.count, 1)
        XCTAssertEqual(store.focusedCall?.id, id)
        await store.shutdown()
    }

    func testShutdownStopsEngineAndEventConsumption() async {
        let fake = FakeEngine(); let store = makeStore(fake)
        await store.start()
        await store.shutdown()
        XCTAssertEqual(store.engineStatus, .stopped)
        XCTAssertEqual(fake.calls, ["shutdown"])
        await store.shutdown()          // idempotent
        XCTAssertEqual(fake.calls, ["shutdown"])
        await store.start()             // no restart after shutdown
        XCTAssertEqual(store.engineStatus, .stopped)
    }

    func testDismissEndedCall() async {
        let fake = FakeEngine(); let store = makeStore(fake)
        await store.start()
        let c = CallID(rawValue: 3)
        for st in [CallState.active, .ended] {
            fake.send(.callState(callID: c, accountID: AccountID(rawValue: 1), state: st, direction: .incoming, remoteURI: "sip:a", sipStatus: 200, reason: ""))
        }
        _ = await waitUntil { store.calls[c]?.isEnded == true }
        store.dismissCall(c)
        XCTAssertNil(store.calls[c])
        await store.shutdown()
    }
}
