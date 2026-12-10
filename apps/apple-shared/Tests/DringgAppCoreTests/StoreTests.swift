@testable import DringgKit
import XCTest
@testable import DringgAppCore

private final class LogSinkRecorder: @unchecked Sendable {
    private let lock = NSLock()
    private var _entries: [(LogLevel, String)] = []
    func append(_ level: LogLevel, _ message: String) { lock.lock(); _entries.append((level, message)); lock.unlock() }
    var entries: [(LogLevel, String)] { lock.lock(); defer { lock.unlock() }; return _entries }
}

/// Records engine calls and lets tests inject events and failures.
final class FakeEngine: EngineClient, @unchecked Sendable {
    let events: AsyncStream<Event>
    private let continuation: AsyncStream<Event>.Continuation
    private let lock = NSLock()
    private var _calls: [String] = []
    private var _lastConfig: AccountConfiguration?
    var failWith: DringgError?
    var failMakeCall: DringgError?
    var failAttendedTransfer: DringgError?
    var makeCallGate: DispatchSemaphore?
    private var _mainThreadCalls = 0
    var mainThreadCalls: Int { lock.lock(); defer { lock.unlock() }; return _mainThreadCalls }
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
    private func rec(_ s: String) throws { lock.lock(); _calls.append(s); if Thread.isMainThread { _mainThreadCalls += 1 }; lock.unlock(); if let f = failWith { throw f } }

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
    func removeAccountIfIdle(_ id: AccountID) throws { try rec("removeAccountIfIdle:\(id.rawValue)") }
    func setRegistered(_ r: Bool, for id: AccountID) throws { try rec("setRegistered:\(id.rawValue):\(r)") }
    func makeCall(account: AccountID, to d: String) throws -> CallID {
        try rec("makeCall:\(account.rawValue):\(d)")
        makeCallGate?.wait()
        if let error = failMakeCall { throw error }
        eventsBeforeReturn.forEach(send)
        return nextCall
    }
    func answer(_ c: CallID) throws { try rec("answer:\(c.rawValue)") }
    func hangUp(_ c: CallID) throws { try rec("hangUp:\(c.rawValue)") }
    func declineIncomingFork(_ c: CallID) throws { try rec("declineFork:\(c.rawValue)") }
    func setHold(_ h: Bool, for c: CallID) throws { try rec("hold:\(c.rawValue):\(h)") }
    func setMute(_ m: Bool, for c: CallID) throws { try rec("mute:\(c.rawValue):\(m)") }
    func sendDTMF(_ d: String, for c: CallID) throws { try rec("dtmf:\(c.rawValue):\(d)") }
    func transfer(_ c: CallID, to d: String) throws { try rec("transfer:\(c.rawValue):\(d)") }
    func transferAttended(_ c: CallID, consultation: CallID) throws {
        try rec("attended:\(c.rawValue):\(consultation.rawValue)")
        if let error = failAttendedTransfer { throw error }
    }
    func handleNetworkChange() throws { try rec("networkChange") }
    func statistics(for c: CallID) throws -> CallStatistics {
        CallStatistics(durationMs: 0, rxPackets: 0, txPackets: 0, rxLost: 0, rxJitterMicroseconds: 0, rttMicroseconds: 0)
    }

    // MARK: persistence fake (own call log so `calls` keeps describing live-engine operations only)
    var persistenceStatus: PersistenceStatus = .enabled(path: "/fake/dringg.sqlite")
    private var _saved: [SavedAccount] = []
    private var _dbCalls: [String] = []
    private var _history: [HistoryEntry] = []
    /// Usernames whose `saveAccount` fails (simulates a core validation or storage error).
    var failSaveFor: Set<String> = []
    var failSavedAccountsRead: DringgError?
    var failHistory: DringgError?
    var emitsHistoryChanged = true
    var dbCalls: [String] { lock.lock(); defer { lock.unlock() }; return _dbCalls }
    var savedRows: [SavedAccount] { lock.lock(); defer { lock.unlock() }; return _saved }
    func seedSaved(_ rows: [SavedAccount]) { lock.lock(); _saved = rows; lock.unlock() }
    var historyRows: [HistoryEntry] {
        get { lock.lock(); defer { lock.unlock() }; return _history }
        set { lock.lock(); _history = newValue; lock.unlock() }
    }
    private func requireDB() throws {
        guard persistenceStatus.isEnabled else {
            throw DringgError(rawStatus: 2, code: .invalidState, message: "persistence is disabled")
        }
    }
    func saveAccount(_ a: SavedAccount) throws -> UUID {
        try requireDB()
        lock.lock(); defer { lock.unlock() }
        _dbCalls.append("saveAccount:\(a.username)@\(a.domain)")
        if failSaveFor.contains(a.username) { throw DringgError(rawStatus: 5, code: .storage, message: "disk I/O error") }
        var row = a
        let id = a.uuid ?? UUID()
        row.uuid = id
        if let i = _saved.firstIndex(where: { $0.uuid == id }) { _saved[i] = row } else { _saved.append(row) }
        return id
    }
    func savedAccounts() throws -> [SavedAccount] {
        try requireDB()
        lock.lock(); defer { lock.unlock() }
        if let e = failSavedAccountsRead { throw e }
        return _saved.enumerated().sorted { ($0.element.sortOrder, $0.offset) < ($1.element.sortOrder, $1.offset) }.map(\.element)
    }
    func deleteSavedAccount(_ uuid: UUID) throws {
        try requireDB()
        lock.lock(); defer { lock.unlock() }
        _dbCalls.append("deleteSavedAccount")
        guard _saved.contains(where: { $0.uuid == uuid }) else { throw DringgError(rawStatus: 3, code: .notFound, message: "no such account") }
        _saved.removeAll { $0.uuid == uuid }
    }
    func history(offset: Int, limit: Int) throws -> [HistoryEntry] {
        try requireDB()
        lock.lock(); defer { lock.unlock() }
        _dbCalls.append("history:\(offset):\(limit)")
        if let e = failHistory { throw e }
        guard offset < _history.count else { return [] }
        return Array(_history[offset..<min(_history.count, offset + limit)])
    }
    func historyCount() throws -> Int {
        try requireDB()
        lock.lock(); defer { lock.unlock() }
        if let e = failHistory { throw e }
        return _history.count
    }
    func deleteHistoryEntry(id: Int64) throws {
        try requireDB()
        lock.lock()
        _dbCalls.append("deleteHistoryEntry:\(id)")
        guard _history.contains(where: { $0.id == id }) else { lock.unlock(); throw DringgError(rawStatus: 3, code: .notFound, message: "no such row") }
        _history.removeAll { $0.id == id }
        let emit = emitsHistoryChanged
        lock.unlock()
        if emit { send(.historyChanged) }
    }
    func clearHistory() throws {
        try requireDB()
        lock.lock()
        _dbCalls.append("clearHistory")
        let had = !_history.isEmpty
        _history.removeAll()
        let emit = emitsHistoryChanged && had
        lock.unlock()
        if emit { send(.historyChanged) }
    }
    // Audio devices
    var tlsStatus: TLSStatus = .available
    var devices: [AudioDevice] = []
    var selected: (capture: AudioDeviceSelection, playback: AudioDeviceSelection) = (.systemDefault, .systemDefault)
    /// Applied by `refreshAudioDevices`: simulates the core re-enumerating (and clearing a vanished selection).
    var devicesAfterRefresh: [AudioDevice]?
    func audioDevices() throws -> [AudioDevice] { lock.lock(); defer { lock.unlock() }; return devices }
    func selectedAudioDevices() throws -> (capture: AudioDeviceSelection, playback: AudioDeviceSelection) {
        lock.lock(); defer { lock.unlock() }; return selected
    }
    func setAudioDevices(capture: AudioDeviceSelection, playback: AudioDeviceSelection) throws {
        try rec("setDevices:\(capture):\(playback)")
        lock.lock(); selected = (capture, playback); lock.unlock()
    }
    func refreshAudioDevices() throws {
        try rec("refreshDevices")
        lock.lock(); defer { lock.unlock() }
        if let n = devicesAfterRefresh {
            devices = n
            func valid(_ s: AudioDeviceSelection) -> Bool { if case .device(let i) = s { return n.contains { $0.id == i } }; return true }
            if !valid(selected.capture) { selected.capture = .systemDefault }
            if !valid(selected.playback) { selected.playback = .systemDefault }
        }
    }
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
        await store.answer(call!)
        store.apply(.callState(callID: call!, accountID: acc!, state: .active, direction: .outgoing,
                               remoteURI: "sip:600@example.invalid", sipStatus: 200, reason: ""))
        store.apply(.callMedia(callID: call!, state: .active, srtpActive: true, codec: "opus"))
        await store.sendDTMF("12#", for: call!)
        await store.hangUp(call!)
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

    // MARK: engine setup: TLS with system trust, fallback without TLS

    func testEngineSetupUsesTLSWhenEngineAcceptsIt() throws {
        var seen: [(EngineConfiguration, TLSStatus)] = []
        let fake = FakeEngine()
        let client = try EngineSetup.create(EngineSetup.configuration(nullAudio: true)) { cfg, st, _ in seen.append((cfg, st)); fake.tlsStatus = st; return fake }
        XCTAssertEqual(seen.count, 1)
        XCTAssertTrue(seen[0].0.enableTLS); XCTAssertEqual(seen[0].0.tlsTrustMode, .system); XCTAssertFalse(seen[0].0.tlsInsecureSkipVerify)
        XCTAssertEqual(client.tlsStatus, .available)
    }

    func testEngineSetupFallsBackWithoutTLSAndKeepsTheReason() throws {
        var seen: [EngineConfiguration] = []
        let fake = FakeEngine()
        let reason = "no usable system trust anchors"
        let client = try EngineSetup.create(EngineSetup.configuration(nullAudio: true, testTrustFile: "/tmp/ca.pem")) { cfg, st, _ in
            seen.append(cfg)
            if cfg.enableTLS { throw DringgError(rawStatus: 2, code: .invalidState, message: reason) }
            fake.tlsStatus = st
            return fake
        }
        XCTAssertEqual(seen.count, 2)
        XCTAssertTrue(seen[0].enableTLS); XCTAssertFalse(seen[1].enableTLS)
        XCTAssertNil(seen[1].tlsCAFile)
        XCTAssertFalse(seen.contains { $0.tlsInsecureSkipVerify }, "never falls back to skip-verify")
        XCTAssertEqual(client.tlsStatus, .unavailable(reason: reason))
    }

    func testEngineSetupDoesNotMaskOtherFailuresAndRethrowsAlreadyExists() {
        XCTAssertThrowsError(try EngineSetup.create(EngineSetup.configuration()) { cfg, _, _ in
            throw DringgError(rawStatus: 4, code: .alreadyExists, message: "engine already exists")
        }) { XCTAssertEqual(($0 as? DringgError)?.code, .alreadyExists) }
        var calls = 0
        XCTAssertThrowsError(try EngineSetup.create(EngineSetup.configuration()) { _, _, _ in
            calls += 1; throw DringgError(rawStatus: 7, code: .media, message: "audio broken")
        }) { XCTAssertEqual(($0 as? DringgError)?.message, "audio broken") }
        XCTAssertEqual(calls, 2, "TLS attempt, then the fallback attempt whose error is reported")
        XCTAssertEqual(TLSStatus.available.logDescription, "tls=enabled trust=system")
    }

    func testEngineSetupCreateSupportsCustomTLSReasonHooks() throws {
        var disabledConfig = EngineSetup.configuration(nullAudio: true)
        disabledConfig.enableTLS = false
        let fakeDisabled = FakeEngine()
        let disabledClient = try EngineSetup.create(disabledConfig, tlsDisabledReason: "custom disabled reason") { _, st, _ in
            fakeDisabled.tlsStatus = st
            return fakeDisabled
        }
        XCTAssertEqual(disabledClient.tlsStatus, .unavailable(reason: "custom disabled reason"))

        var fileOnlyConfig = EngineSetup.configuration(nullAudio: true, testTrustFile: "/tmp/gw-ca.pem")
        fileOnlyConfig.tlsTrustMode = .fileOnly
        var seen: [EngineConfiguration] = []
        let fakeFallback = FakeEngine()
        let fallbackClient = try EngineSetup.create(
            fileOnlyConfig,
            tlsFallbackReason: { "custom fallback: \($0)" }
        ) { cfg, st, _ in
            seen.append(cfg)
            if cfg.enableTLS { throw DringgError(rawStatus: 2, code: .invalidState, message: "missing anchor") }
            fakeFallback.tlsStatus = st
            return fakeFallback
        }
        XCTAssertEqual(seen.count, 2)
        XCTAssertFalse(seen[1].enableTLS)
        XCTAssertNil(seen[1].tlsCAFile)
        XCTAssertEqual(seen[1].tlsTrustMode, .system, "FILE_ONLY must reset to .system when TLS is stripped")
        XCTAssertFalse(seen[1].tlsInsecureSkipVerify)
        XCTAssertEqual(fallbackClient.tlsStatus, .unavailable(reason: "custom fallback: missing anchor"))
    }

    func testEngineSetupRetryWhileAlreadyExistsAndLogHandlerSink() throws {
        var attempts = 0
        let value = try EngineSetup.retryWhileAlreadyExists(timeout: 1, sleepInterval: 0.001) { () -> String in
            attempts += 1
            if attempts < 3 { throw DringgError(rawStatus: 4, code: .alreadyExists, message: "engine already exists") }
            return "ready"
        }
        XCTAssertEqual(value, "ready")
        XCTAssertEqual(attempts, 3)

        var nonRetryAttempts = 0
        XCTAssertThrowsError(try EngineSetup.retryWhileAlreadyExists(timeout: 1, sleepInterval: 0.001) { () -> String in
            nonRetryAttempts += 1
            throw DringgError(rawStatus: 7, code: .media, message: "audio broken")
        }) { XCTAssertEqual(($0 as? DringgError)?.code, .media) }
        XCTAssertEqual(nonRetryAttempts, 1)

        let recorder = LogSinkRecorder()
        let handler = EngineSetup.logHandler { level, message in recorder.append(level, message) }
        handler(.error, "err")
        handler(.warn, "wrn")
        handler(.info, "inf")
        XCTAssertEqual(recorder.entries.map(\.1), ["err", "wrn", "inf"])
    }

    func testStoreExposesTLSStatusFromEngineAndFormFollows() async {
        let ok = FakeEngine(); ok.tlsStatus = .available
        let s1 = AppStore(factory: { ok })
        XCTAssertFalse(s1.tlsAvailable, "unknown until the engine exists")
        await s1.start()
        XCTAssertTrue(s1.tlsAvailable); XCTAssertNil(s1.tlsUnavailableReason)
        XCTAssertTrue(AccountForm(tlsAvailable: s1.tlsAvailable, tlsUnavailableReason: s1.tlsUnavailableReason).isTransportSelectable(.tls))
        await s1.shutdown()

        let no = FakeEngine(); no.tlsStatus = .unavailable(reason: "trust store unreadable")
        let s2 = AppStore(factory: { no })
        await s2.start()
        XCTAssertFalse(s2.tlsAvailable); XCTAssertEqual(s2.tlsUnavailableReason, "trust store unreadable")
        var f = AccountForm(tlsAvailable: s2.tlsAvailable, tlsUnavailableReason: s2.tlsUnavailableReason)
        f.username = "u"; f.domain = "d"; f.transport = .tls
        XCTAssertFalse(f.canSave); XCTAssertTrue(f.tlsUnavailableExplanation.contains("trust store unreadable"))
        await s2.shutdown()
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
