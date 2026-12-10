import DringgAppCore
import DringgKit
import Observation
import XCTest
@testable import DringgPhoneIOSKit

/// Engine double for the shared store: records calls, can fail any of them, emits events on demand.
final class StubEngine: EngineClient, IOSEngineExtras, @unchecked Sendable {
    private let lock = NSLock()
    private var _log: [String] = []
    var failing: Set<String> = []
    let events: AsyncStream<Event>
    let continuation: AsyncStream<Event>.Continuation
    let tlsStatus = TLSStatus.unavailable(reason: "test")
    let persistenceStatus = PersistenceStatus.disabled

    init() { (events, continuation) = AsyncStream<Event>.makeStream() }
    var log: [String] { lock.lock(); defer { lock.unlock() }; return _log }
    private func rec(_ s: String) throws {
        lock.lock(); _log.append(s); let fail = failing.contains(String(s.split(separator: " ")[0])); lock.unlock()
        if fail { throw DringgError(rawStatus: 2, code: .invalidState, message: "refused") }
    }
    func setAudioSessionActive(_ active: Bool) throws { try rec("session \(active)") }
    func reject(_ call: CallID, sipStatus: Int32) throws { try rec("reject \(call.rawValue) \(sipStatus)") }
    func addAccount(_ config: AccountConfiguration) throws -> AccountID { try rec("add"); return AccountID(rawValue: 1) }
    func removeAccount(_ id: AccountID) throws { try rec("remove") }
    func setRegistered(_ registered: Bool, for id: AccountID) throws { try rec("register") }
    func makeCall(account: AccountID, to destination: String) throws -> CallID { try rec("make \(destination)"); return CallID(rawValue: 5) }
    func answer(_ call: CallID) throws { try rec("answer") }
    func hangUp(_ call: CallID) throws { try rec("hangUp") }
    func setHold(_ hold: Bool, for call: CallID) throws { try rec("hold \(hold)") }
    func setMute(_ mute: Bool, for call: CallID) throws { try rec("mute \(mute)") }
    func sendDTMF(_ digits: String, for call: CallID) throws { try rec("dtmf \(digits)") }
    func transfer(_ call: CallID, to destination: String) throws { try rec("transfer") }
    func handleNetworkChange() throws { try rec("network") }
    func statistics(for call: CallID) throws -> CallStatistics { throw DringgError(rawStatus: 3, code: .notFound, message: "") }
    func saveAccount(_ account: SavedAccount) throws -> UUID { UUID() }
    func savedAccounts() throws -> [SavedAccount] { [] }
    func deleteSavedAccount(_ uuid: UUID) throws {}
    func history(offset: Int, limit: Int) throws -> [HistoryEntry] { [] }
    func historyCount() throws -> Int { 0 }
    func deleteHistoryEntry(id: Int64) throws {}
    func clearHistory() throws {}
    func audioDevices() throws -> [AudioDevice] { [] }
    func selectedAudioDevices() throws -> (capture: AudioDeviceSelection, playback: AudioDeviceSelection) { (.systemDefault, .systemDefault) }
    func setAudioDevices(capture: AudioDeviceSelection, playback: AudioDeviceSelection) throws {}
    func refreshAudioDevices() throws {}
    func shutdown() { continuation.finish() }
}

@MainActor
final class StoreCallIntentsTests: XCTestCase {
    private func make() async -> (AppStore, StubEngine, StoreCallIntents, EngineClientBox) {
        let engine = StubEngine()
        let store = AppStore(factory: { engine })
        await store.start()
        let box = EngineClientBox()
        box.client = engine
        return (store, engine, StoreCallIntents(store: store, extras: box), box)
    }

    private func waitFor(_ cond: () -> Bool) async {
        for _ in 0..<200 where !cond() { try? await Task.sleep(for: .milliseconds(5)) }
    }

    func testSuccessAndFailureAreDetectedFromTheStore() async {
        let (store, engine, intents, _) = await make()
        let id = CallID(rawValue: 5)
        engine.continuation.yield(.callState(callID: id, accountID: account, state: .active, direction: .outgoing, remoteURI: "sip:a@b", sipStatus: 200, reason: ""))
        engine.continuation.yield(.callMedia(callID: id, state: .active, srtpActive: true, codec: "opus"))
        await waitFor { store.state.calls[id]?.mediaState == .active }
        let held = await intents.setHeld(id, true)
        XCTAssertTrue(held)
        engine.failing = ["hold"]
        let resumed = await intents.setHeld(id, false)
        XCTAssertFalse(resumed, "a new lastError means the engine refused")
        XCTAssertNotNil(store.lastError)
        engine.failing = []
        let resumedSuccessfully = await intents.setHeld(id, false)
        XCTAssertTrue(resumedSuccessfully)
        let muted = await intents.setMuted(id, true)
        XCTAssertTrue(muted)
        let again = await intents.setMuted(id, true)
        XCTAssertTrue(again, "already muted: nothing sent")
        XCTAssertEqual(engine.log.filter { $0.hasPrefix("mute") }, ["mute true"])
        let tone = await intents.sendDTMF("9", to: id)
        XCTAssertTrue(tone)
        XCTAssertTrue(engine.log.contains("dtmf 9"))
        await store.shutdown()
    }

    func testRejectGoesToTheEngineWithTheStatusAndAnswerNeedsTheEngine() async {
        let (store, engine, intents, _) = await make()
        let id = CallID(rawValue: 6)
        engine.continuation.yield(.callState(callID: id, accountID: account, state: .incoming, direction: .incoming, remoteURI: "sip:a@b", sipStatus: 0, reason: ""))
        await waitFor { store.state.calls[id] != nil }
        let rejected = await intents.reject(id, sipStatus: 480)
        XCTAssertTrue(rejected)
        XCTAssertTrue(engine.log.contains("reject 6 480"))
        XCTAssertFalse(store.state.calls[id]?.userHandled ?? true, "a CallKit refusal is not the user's decline")
        engine.failing = ["answer"]
        let answered = await intents.answer(id)
        XCTAssertFalse(answered)
        engine.failing = []
        let answered2 = await intents.answer(id)
        XCTAssertTrue(answered2)
        await store.shutdown()
    }

    func testEngineAudioSwitchUsesTheExtras() async {
        let engine = StubEngine()
        let box = EngineClientBox()
        await EngineAudioSessionSwitch(box: box).setAudioSessionActive(true)   // no engine yet: nothing, no crash
        box.client = engine
        await EngineAudioSessionSwitch(box: box).setAudioSessionActive(true)
        await EngineAudioSessionSwitch(box: box).setAudioSessionActive(false)
        XCTAssertEqual(engine.log, ["session true", "session false"])
    }

    func testRealEngineClientConformsToIOSEngineExtras() {
        func requireExtras<T: IOSEngineExtras>(_: T.Type) {}
        requireExtras(RealEngineClient.self)
        XCTAssertTrue(RealEngineClient.self is any IOSEngineExtras.Type)
    }
}

@MainActor
final class PresentationGlueTests: XCTestCase {
    func testAccountNotices() {
        let s = StoredAccount(username: "1003", domain: "pbx")
        var p = AccountProfile(settings: s, engineID: AccountID(rawValue: 1))
        var reg = AccountState(id: AccountID(rawValue: 1))
        reg.registration = .failed; reg.lastSIPStatus = 403
        let rejected = AccountStatusPanel.notice(for: p, reg: reg, network: .online)
        XCTAssertEqual(rejected?.text, RegistrationNotice.rejectedText)
        XCTAssertEqual(rejected?.actions, [.edit, .tryAgain])
        XCTAssertEqual(rejected?.isError, true)
        let offline = AccountStatusPanel.notice(for: p, reg: reg, network: .offline)
        XCTAssertEqual(offline?.text, RegistrationNotice.offlineText, "offline takes precedence")
        XCTAssertEqual(offline?.offline, true)
        reg.registration = .registered
        XCTAssertNil(AccountStatusPanel.notice(for: p, reg: reg, network: .online))
        p.passwordRequired = true
        XCTAssertEqual(AccountStatusPanel.notice(for: p, reg: reg, network: .online)?.actions, [.edit])
    }

    func testRegistrationTimeoutIsActionable() {
        let p = AccountProfile(settings: StoredAccount(username: "1003", domain: "192.168.1.10"), engineID: AccountID(rawValue: 1))
        var reg = AccountState(id: AccountID(rawValue: 1))
        reg.registration = .failed; reg.lastSIPStatus = 408; reg.lastReason = "Request Timeout"
        let n = AccountStatusPanel.notice(for: p, reg: reg, network: .online)
        XCTAssertEqual(n?.text, "No response from the server \u{2014} will retry automatically")
        XCTAssertEqual(n?.hint?.contains("Local Network"), true)
        XCTAssertEqual(n?.hint?.contains("server address"), true)
        XCTAssertEqual(n?.actions, [.edit, .tryAgain])
        XCTAssertEqual(n?.isError, false, "the core retries a timeout")
        reg.lastSIPStatus = 0; reg.lastReason = "Transaction timeout"
        XCTAssertEqual(AccountStatusPanel.notice(for: p, reg: reg, network: .online)?.hint, AccountStatusPanel.timeoutHint)
        XCTAssertEqual(AccountStatusPanel.notice(for: p, reg: reg, network: .offline)?.text, RegistrationNotice.offlineText, "offline still wins")
        reg.lastSIPStatus = 503; reg.lastReason = "Service Unavailable"
        XCTAssertNil(AccountStatusPanel.notice(for: p, reg: reg, network: .online)?.hint, "other failures keep the shared notice")
    }

    func testMicrophoneNoticeOnlyWhenBlocked() {
        struct Fixed: MicrophonePermissionChecking {
            let value: MicrophoneAccess
            func current() -> MicrophoneAccess { value }
            func requestAccess() async -> Bool { false }
        }
        XCTAssertNil(MicrophoneStatus(permission: Fixed(value: .authorized)).notice)
        XCTAssertNil(MicrophoneStatus(permission: Fixed(value: .notDetermined)).notice)
        let denied = MicrophoneStatus(permission: Fixed(value: .denied)).notice
        XCTAssertEqual(denied?.text, MicrophoneAccess.denied.headline)
        XCTAssertEqual(denied?.detail.contains("Settings"), true)
        XCTAssertNotNil(MicrophoneStatus(permission: Fixed(value: .restricted)).notice)
    }

    func testObservationLoopRerendersOncePerChangeBurst() async {
        let nav = AppNavigation()
        var renders = 0
        let loop = ObservationLoop { _ = nav.tab; renders += 1 }
        XCTAssertEqual(renders, 1)
        nav.tab = .recents
        nav.tab = .settings
        for _ in 0..<20 { await Task.yield() }
        XCTAssertEqual(renders, 2, "coalesced")
        loop.cancel()
        nav.tab = .keypad
        for _ in 0..<20 { await Task.yield() }
        XCTAssertEqual(renders, 2, "stopped")
    }
}
