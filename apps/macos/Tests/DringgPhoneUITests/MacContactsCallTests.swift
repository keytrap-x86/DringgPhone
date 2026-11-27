import DringgAppCore
import DringgKit
import Foundation
import XCTest
@testable import DringgPhoneUI

/// Real AppStore/DialPadModel routing without starting the native engine, network or macOS permission prompt.
@MainActor
final class MacContactsCallTests: XCTestCase {
    private let contact = Contact(name: "Alice", address: "600")

    private func wait(_ condition: @escaping @MainActor () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(5)
        while !condition(), Date() < deadline { try await Task.sleep(nanoseconds: 10_000_000) }
        XCTAssertTrue(condition(), "timed out waiting for the store")
    }

    private func register(_ username: String, store: AppStore, engine: ContactsTestEngine) async throws -> UUID {
        let account = StoredAccount(username: username, domain: "pbx.example")
        let error = await store.saveAccount(account, password: nil)
        XCTAssertNil(error)
        let profile = try XCTUnwrap(store.state.profiles.first { $0.id == account.id })
        let id = try XCTUnwrap(profile.engineID)
        engine.send(.registration(accountID: id, state: .registered, sipStatus: 200, reason: "OK"))
        try await wait { store.state.dialableProfiles.contains { $0.id == account.id } }
        return account.id
    }

    func testDirectCallUsesSelectedAccountAndPreservesDialDraft() async throws {
        let engine = ContactsTestEngine()
        let store = AppStore(factory: { engine })
        await store.start()
        _ = try await register("1003", store: store, engine: engine)
        let second = try await register("1004", store: store, engine: engine)
        let dial = DialPadModel(store: store)
        dial.selectedProfile = second
        dial.text = "123 draft"
        dial.padMode = .dial
        let nav = AppNavigation(); nav.tab = .contacts
        let calls = MacContactsCallModel()
        await calls.call(contact: contact, store: store, dial: dial, navigation: nav)
        XCTAssertEqual(engine.calls, ["makeCall:2:600"])
        XCTAssertEqual(nav.tab, .calls)
        XCTAssertEqual(dial.text, "123 draft")
        XCTAssertEqual(dial.selectedProfile, second)
        XCTAssertEqual(dial.padMode, .dial)
        XCTAssertFalse(calls.calling)
        XCTAssertNil(calls.error)
        await store.shutdown()
    }

    func testNoAccountUnregisteredStoppedAndCallLimitKeepContactsOpen() async throws {
        let engine = ContactsTestEngine()
        let store = AppStore(factory: { engine })
        await store.start()
        let dial = DialPadModel(store: store)
        let nav = AppNavigation(); nav.tab = .contacts
        let calls = MacContactsCallModel()
        await calls.call(contact: contact, store: store, dial: dial, navigation: nav)
        XCTAssertNotNil(calls.error)
        let saved = StoredAccount(username: "1003", domain: "pbx.example")
        let error = await store.saveAccount(saved, password: nil)
        XCTAssertNil(error)
        await calls.call(contact: contact, store: store, dial: dial, navigation: nav)
        XCTAssertNotNil(calls.error)
        engine.send(.registration(accountID: AccountID(rawValue: 1), state: .registered, sipStatus: 200, reason: "OK"))
        for id in Int32(10)...13 {
            engine.send(.callState(callID: CallID(rawValue: id), accountID: AccountID(rawValue: 1), state: .active,
                                   direction: .outgoing, remoteURI: "sip:\(id)@pbx.example", sipStatus: 200, reason: "OK"))
        }
        try await wait { store.state.liveCalls.count == 4 }
        await calls.call(contact: contact, store: store, dial: dial, navigation: nav)
        XCTAssertTrue(calls.error?.detail.contains("4") == true)
        await store.shutdown()
        await calls.call(contact: contact, store: store, dial: dial, navigation: nav)
        XCTAssertNotNil(calls.error)
        XCTAssertEqual(nav.tab, .contacts)
        XCTAssertTrue(engine.calls.isEmpty)
        XCTAssertFalse(calls.calling)
    }

    func testNativeFailureStaysInlineAndCanBeDismissed() async throws {
        let engine = ContactsTestEngine()
        let store = AppStore(factory: { engine })
        await store.start()
        _ = try await register("1003", store: store, engine: engine)
        engine.setCallFailure(DringgError(rawStatus: 6, code: .sip, message: "server refused the call"))
        let dial = DialPadModel(store: store); dial.text = "123"
        let nav = AppNavigation(); nav.tab = .contacts
        let calls = MacContactsCallModel()
        await calls.call(contact: contact, store: store, dial: dial, navigation: nav)
        XCTAssertTrue(calls.error?.detail.contains("server refused") == true)
        XCTAssertNil(store.lastError)
        XCTAssertEqual(nav.tab, .contacts)
        XCTAssertEqual(dial.text, "123")
        XCTAssertFalse(calls.calling)
        calls.dismissError()
        XCTAssertNil(calls.error)
        await store.shutdown()
    }

    func testOfflinePresenceIsAdvisoryAndUnknownSelectionFallsBackToRegisteredAccount() async throws {
        let engine = ContactsTestEngine()
        let store = AppStore(factory: { engine })
        await store.start()
        _ = try await register("1003", store: store, engine: engine)
        let presence = ContactPresenceModel(client: store)
        presence.updateContext(store.state, selectedProfile: nil)
        presence.show([contact])
        try await wait { presence.states[self.contact.id] != nil }
        presence.receive(PresenceUpdate(id: PresenceID(rawValue: 1), accountID: AccountID(rawValue: 1),
                                        remoteURI: "sip:600@pbx.example", state: .offline))
        XCTAssertEqual(presence.state(for: contact.id), .offline)
        let dial = DialPadModel(store: store); dial.selectedProfile = UUID()
        let nav = AppNavigation(); nav.tab = .contacts
        await MacContactsCallModel().call(contact: contact, store: store, dial: dial, navigation: nav)
        XCTAssertEqual(engine.calls, ["makeCall:1:600"])
        XCTAssertEqual(nav.tab, .calls)
        presence.show([])
        await store.shutdown()
    }

    func testMicrophonePromptDefersCallingAndSecondClickDoesNotDuplicateIt() async throws {
        let engine = ContactsTestEngine()
        let microphone = ContactsTestMicrophone()
        let store = AppStore(factory: { engine }, microphone: microphone)
        await store.start()
        _ = try await register("1003", store: store, engine: engine)
        let dial = DialPadModel(store: store)
        let nav = AppNavigation(); nav.tab = .contacts
        let calls = MacContactsCallModel()
        let first = Task { @MainActor in await calls.call(contact: contact, store: store, dial: dial, navigation: nav) }
        try await wait { microphone.requests == 1 }
        XCTAssertTrue(calls.calling)
        XCTAssertTrue(engine.calls.isEmpty)
        await calls.call(contact: contact, store: store, dial: dial, navigation: nav)
        XCTAssertTrue(engine.calls.isEmpty)
        // Existing AppStore policy allows the call after denial and shows its microphone-off notice.
        microphone.release()
        await first.value
        XCTAssertEqual(engine.calls, ["makeCall:1:600"])
        XCTAssertEqual(microphone.requests, 1)
        XCTAssertEqual(microphone.current(), .denied)
        XCTAssertEqual(nav.tab, .calls)
        await store.shutdown()
    }
}

final class ContactsTestEngine: EngineClient, @unchecked Sendable {
    let events: AsyncStream<Event>
    private let continuation: AsyncStream<Event>.Continuation
    private let lock = NSLock()
    private var nextAccount: Int32 = 1
    private var callLog: [String] = []
    private var failure: DringgError?
    var calls: [String] { lock.withLock { callLog } }
    let persistenceStatus: PersistenceStatus = .disabled
    let tlsStatus: TLSStatus = .available
    init() { (events, continuation) = AsyncStream<Event>.makeStream(bufferingPolicy: .unbounded) }
    func send(_ event: Event) { continuation.yield(event) }
    func setCallFailure(_ error: DringgError) { lock.withLock { failure = error } }
    func addAccount(_ config: AccountConfiguration) throws -> AccountID {
        lock.withLock { defer { nextAccount += 1 }; return AccountID(rawValue: nextAccount) }
    }
    func makeCall(account: AccountID, to destination: String) throws -> CallID {
        try lock.withLock {
            callLog.append("makeCall:\(account.rawValue):\(destination)")
            if let failure { throw failure }
            return CallID(rawValue: 20)
        }
    }
    func subscribePresence(account: AccountID, to destination: String) throws -> PresenceID { PresenceID(rawValue: 1) }
    func unsubscribePresence(_ id: PresenceID) throws {}
    func removeAccount(_ id: AccountID) throws {}
    func setRegistered(_ registered: Bool, for id: AccountID) throws {}
    func answer(_ call: CallID) throws {}
    func hangUp(_ call: CallID) throws { lock.withLock { callLog.append("hangUp:\(call.rawValue)") } }
    func setHold(_ hold: Bool, for call: CallID) throws {}
    func setMute(_ mute: Bool, for call: CallID) throws {}
    func sendDTMF(_ digits: String, for call: CallID) throws {}
    func transfer(_ call: CallID, to destination: String) throws {}
    func handleNetworkChange() throws {}
    func statistics(for call: CallID) throws -> CallStatistics { throw DringgError(rawStatus: 3, code: .notFound, message: "unused") }
    func saveAccount(_ account: SavedAccount) throws -> UUID { account.uuid ?? UUID() }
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

private final class ContactsTestMicrophone: MicrophonePermissionChecking, @unchecked Sendable {
    private let lock = NSLock()
    private var waiter: CheckedContinuation<Bool, Never>?
    private var released = false
    private var count = 0
    var requests: Int { lock.withLock { count } }
    func current() -> MicrophoneAccess { lock.withLock { released ? .denied : .notDetermined } }
    func requestAccess() async -> Bool {
        await withCheckedContinuation { continuation in
            let resume = lock.withLock { count += 1; if released { return true }; waiter = continuation; return false }
            if resume { continuation.resume(returning: false) }
        }
    }
    func release() {
        let pending = lock.withLock { released = true; let pending = waiter; waiter = nil; return pending }
        pending?.resume(returning: false)
    }
}
