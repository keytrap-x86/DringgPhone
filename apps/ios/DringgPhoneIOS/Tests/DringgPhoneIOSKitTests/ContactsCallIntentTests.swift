import DringgAppCore
import DringgKit
import XCTest
@testable import DringgPhoneIOSKit

private actor ContactMicrophoneRecorder {
    private(set) var requests = 0
    func requested() { requests += 1 }
}

private struct ContactMicrophonePermission: MicrophonePermissionChecking {
    let recorder: ContactMicrophoneRecorder
    func current() -> MicrophoneAccess { .notDetermined }
    func requestAccess() async -> Bool { await recorder.requested(); return true }
}

@MainActor
final class ContactsCallIntentTests: XCTestCase {
    private func ready() -> (AppState, AccountProfile) {
        let profile = AccountProfile(settings: StoredAccount(username: "1003", domain: "pbx"), engineID: account)
        var state = AppState()
        state.engine = .running; state.profiles = [profile]
        var registration = AccountState(id: account)
        registration.registration = .registered
        state.accounts[account] = registration
        return (state, profile)
    }

    func testContactCallsSelectedProfileDirectlyWithTrimmedDestination() async {
        var (state, profile) = ready()
        let otherID = AccountID(rawValue: 8)
        profile = AccountProfile(settings: StoredAccount(username: "1004", domain: "pbx"), engineID: otherID)
        state.profiles.append(profile)
        var registration = AccountState(id: otherID); registration.registration = .registered
        state.accounts[otherID] = registration
        var placed: [(AccountProfile, String)] = []
        let error = await ContactsCallIntent.call(Contact(name: "Alice", address: " sip:Alice@example.org "), state: state, profile: profile) { selected, destination in
            placed.append((selected, destination)); return nil
        }
        XCTAssertNil(error)
        XCTAssertEqual(placed.count, 1)
        XCTAssertEqual(placed.first?.0.id, profile.id)
        XCTAssertEqual(placed.first?.1, "sip:Alice@example.org")
    }

    func testUnavailableEngineAccountAndLimitNeverRequestCall() async {
        let (readyState, profile) = ready()
        var stopped = readyState; stopped.engine = .stopped
        var noAccounts = readyState; noAccounts.profiles = []; noAccounts.accounts = [:]
        var unregistered = readyState; unregistered.accounts[account]?.registration = .failed
        var full = readyState
        for id in 1...Engine.maxCalls {
            full = reduce(full, .callState(callID: CallID(rawValue: Int32(id)), accountID: account, state: .active,
                                         direction: .outgoing, remoteURI: "sip:600@pbx", sipStatus: 200, reason: ""), now: Date())
        }
        for state in [stopped, noAccounts, unregistered, full] {
            var calls = 0
            let error = await ContactsCallIntent.call(Contact(name: "Alice", address: "600"), state: state, profile: profile) { _, _ in
                calls += 1; return nil
            }
            XCTAssertNotNil(error)
            XCTAssertEqual(calls, 0)
        }
    }

    func testPlatformFailureReturnsUnchangedForVisibleContactsError() async {
        let (state, profile) = ready()
        let expected = PresentableError(title: "CallKit refused", detail: "No call can be started right now.")
        let error = await ContactsCallIntent.call(Contact(name: "Alice", address: "600"), state: state, profile: profile) { _, _ in expected }
        XCTAssertEqual(error, expected)
        XCTAssertEqual(error?.id, expected.id)
    }

    func testContactIntentGoesThroughCallKitStartTransaction() async {
        let (state, profile) = ready()
        let harness = Harness()
        let error = await ContactsCallIntent.call(Contact(name: "Alice", address: "600"), state: state, profile: profile) { selected, destination in
            guard let engineID = selected.engineID else { return PresentableError(title: "Missing account", detail: "test") }
            switch await harness.coordinator.startCall(account: engineID, to: destination) {
            case .success: return nil
            case .failure(let error): return error
            }
        }
        await harness.coordinator.settle()
        XCTAssertNil(error)
        XCTAssertEqual(harness.intents.log, ["place 600"])
        XCTAssertEqual(harness.controller.requests.count, 1)
        guard case .start(_, let handle) = harness.controller.requests.first else { return XCTFail("No CallKit start transaction") }
        XCTAssertEqual(handle.value, "600")
    }

    func testContactCallUsesStoreMicrophonePermissionPath() async {
        let engine = StubEngine(), recorder = ContactMicrophoneRecorder()
        let store = AppStore(factory: { engine }, microphone: ContactMicrophonePermission(recorder: recorder))
        await store.start()
        let box = EngineClientBox(); box.client = engine
        let provider = FakeProvider(), controller = FakeController(), audio = FakeCallAudio()
        let coordinator = CallKitCoordinator(provider: provider, controller: controller,
                                             intents: StoreCallIntents(store: store, extras: box), audio: audio)
        controller.coordinator = coordinator
        let (state, profile) = ready()
        let error = await ContactsCallIntent.call(Contact(name: "Alice", address: "600"), state: state, profile: profile) { selected, destination in
            guard let engineID = selected.engineID else { return PresentableError(title: "Missing account", detail: "test") }
            switch await coordinator.startCall(account: engineID, to: destination) {
            case .success: return nil
            case .failure(let error): return error
            }
        }
        await coordinator.settle()
        XCTAssertNil(error)
        let requests = await recorder.requests
        XCTAssertEqual(requests, 1)
        XCTAssertTrue(engine.log.contains("make 600"))
        await store.shutdown()
    }
}
