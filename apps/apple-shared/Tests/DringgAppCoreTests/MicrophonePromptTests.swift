import DringgKit
import XCTest
@testable import DringgAppCore

/// Microphone permission gate: the macOS prompt is shown BEFORE the first call is placed or answered (the right UX; the
/// header tells apps to do this), so the call never waits on the prompt.
final class FakeMicrophone: MicrophonePermissionChecking, @unchecked Sendable {
    private let lock = NSLock()
    private var _status: MicrophoneAccess
    private var _requests = 0
    private var _waiter: CheckedContinuation<Void, Never>?
    private var _released = false
    /// What the user answers when the prompt is released.
    var answer = true
    /// When true the prompt stays up until `release()`.
    var holdsPrompt = false
    init(_ s: MicrophoneAccess) { _status = s }
    var requests: Int { lock.withLock { _requests } }
    func current() -> MicrophoneAccess { lock.withLock { _status } }
    func requestAccess() async -> Bool {
        let hold = begin()
        if hold {
            await withCheckedContinuation { (c: CheckedContinuation<Void, Never>) in
                if !park(c) { c.resume() }   // released in the meantime
            }
        }
        return finish()
    }
    private func begin() -> Bool { lock.withLock { _requests += 1; return holdsPrompt && !_released } }
    private func park(_ c: CheckedContinuation<Void, Never>) -> Bool { lock.withLock { if _released { return false }; _waiter = c; return true } }
    private func finish() -> Bool { lock.withLock { _status = answer ? .authorized : .denied; return answer } }
    func release() {
        let w: CheckedContinuation<Void, Never>? = lock.withLock { _released = true; let w = _waiter; _waiter = nil; return w }
        w?.resume()
    }
}

@MainActor
final class MicrophonePromptTests: XCTestCase {
    let acc = AccountID(rawValue: 1)

    func make(_ status: MicrophoneAccess, hold: Bool = false, answer: Bool = true) async -> (AppStore, FakeEngine, FakeMicrophone) {
        let fake = FakeEngine(); let mic = FakeMicrophone(status); mic.holdsPrompt = hold; mic.answer = answer
        let store = AppStore(factory: { fake }, microphone: mic)
        await store.start()
        return (store, fake, mic)
    }
    func waitUntil(_ cond: @escaping @MainActor () -> Bool) async -> Bool {
        let end = Date().addingTimeInterval(5)
        while Date() < end { if cond() { return true }; try? await Task.sleep(nanoseconds: 10_000_000) }
        return cond()
    }
    func incoming(_ fake: FakeEngine, _ store: AppStore, id: Int32 = 5) async -> CallID {
        let c = CallID(rawValue: id)
        fake.send(.callState(callID: c, accountID: acc, state: .incoming, direction: .incoming, remoteURI: "sip:a@x", sipStatus: 0, reason: ""))
        _ = await waitUntil { store.calls[c]?.state == .incoming }
        return c
    }

    func testNotDeterminedAsksFirstThenPlacesTheCall() async {
        let (store, fake, mic) = await make(.notDetermined, hold: true)
        let t = Task { @MainActor in await store.call(account: acc, to: "600") }
        _ = await waitUntil { mic.requests == 1 }
        try? await Task.sleep(nanoseconds: 50_000_000)
        XCTAssertFalse(fake.calls.contains { $0.hasPrefix("makeCall") }, "the call waits while the prompt is up; the engine is not blocked meanwhile")
        mic.release()
        let id = await t.value
        XCTAssertNotNil(id)
        XCTAssertEqual(fake.calls, ["makeCall:1:600"])
        XCTAssertEqual(mic.requests, 1)
        await store.shutdown()
    }

    func testAuthorizedDeniedAndRestrictedPlaceTheCallImmediatelyWithoutAsking() async {
        for status in [MicrophoneAccess.authorized, .denied, .restricted] {
            let (store, fake, mic) = await make(status)
            let result = await store.placeCall(account: acc, to: "600")
            if case .failure = result { XCTFail("\(status)") }
            XCTAssertEqual(fake.calls, ["makeCall:1:600"], "\(status)")
            XCTAssertEqual(mic.requests, 0, "no prompt for \(status)")
            await store.shutdown()
        }
    }

    func testCallProceedsWhateverTheAnswerWas() async {
        let (store, fake, mic) = await make(.notDetermined, answer: false)
        let result = await store.placeCall(account: acc, to: "600")
        if case .failure = result { XCTFail("a denied microphone still places the call") }
        XCTAssertEqual(fake.calls, ["makeCall:1:600"])
        XCTAssertEqual(mic.current(), .denied, "the existing notice applies from now on")
        XCTAssertTrue(mic.current().isBlocked)
        // Asked once: the next call does not ask again.
        _ = await store.placeCall(account: acc, to: "601")
        XCTAssertEqual(mic.requests, 1)
        await store.shutdown()
    }

    func testAnsweringAsksFirstThenAnswers() async {
        let (store, fake, mic) = await make(.notDetermined, hold: true)
        let c = await incoming(fake, store)
        let t = Task { @MainActor in await store.answer(c) }
        _ = await waitUntil { mic.requests == 1 }
        try? await Task.sleep(nanoseconds: 50_000_000)
        XCTAssertFalse(fake.calls.contains("answer:5"))
        mic.release()
        await t.value
        XCTAssertEqual(fake.calls, ["answer:5"])
        await store.shutdown()
    }

    func testAnswerWhilePromptIsUpIsNotAnsweredTwice() async {
        let (store, fake, mic) = await make(.notDetermined, hold: true)
        let c = await incoming(fake, store)
        let first = Task { @MainActor in await store.answer(c) }
        _ = await waitUntil { mic.requests == 1 }
        // The user clicks Answer again and the notification action fires too, while the prompt is still up.
        let second = Task { @MainActor in await store.answer(c) }
        let third = Task { @MainActor in await store.answer(c) }
        await second.value; await third.value
        mic.release()
        await first.value
        XCTAssertEqual(fake.calls.filter { $0 == "answer:5" }.count, 1, "answered exactly once")
        XCTAssertEqual(mic.requests, 1, "one prompt")
        await store.shutdown()
    }

    func testCallThatEndedWhilePromptWasUpIsNotAnswered() async {
        let (store, fake, mic) = await make(.notDetermined, hold: true)
        let c = await incoming(fake, store)
        let t = Task { @MainActor in await store.answer(c) }
        _ = await waitUntil { mic.requests == 1 }
        fake.send(.callState(callID: c, accountID: acc, state: .ended, direction: .incoming, remoteURI: "sip:a@x", sipStatus: 487, reason: "Request Terminated"))
        _ = await waitUntil { store.calls[c]?.isEnded == true }
        mic.release()
        await t.value
        XCTAssertFalse(fake.calls.contains("answer:5"), "no answer is sent for a call that is gone")
        XCTAssertNil(store.lastError)
        await store.shutdown()
    }

    func testTwoCallsDuringOnePromptShareIt() async {
        let (store, fake, mic) = await make(.notDetermined, hold: true)
        let a = Task { @MainActor in await store.call(account: acc, to: "600") }
        _ = await waitUntil { mic.requests == 1 }
        let b = Task { @MainActor in await store.call(account: acc, to: "601") }
        try? await Task.sleep(nanoseconds: 30_000_000)
        mic.release()
        _ = await a.value; _ = await b.value
        XCTAssertEqual(mic.requests, 1)
        XCTAssertEqual(Set(fake.calls), ["makeCall:1:600", "makeCall:1:601"])
        await store.shutdown()
    }

    func testDefaultStoreNeverPrompts() {
        XCTAssertEqual(NoMicrophonePrompt().current(), .authorized, "tests and previews must never reach AVCaptureDevice")
    }

    func testMicrophoneAccessRules() {
        XCTAssertTrue(MicrophoneAccess.denied.isBlocked); XCTAssertTrue(MicrophoneAccess.restricted.isBlocked)
        XCTAssertFalse(MicrophoneAccess.authorized.isBlocked); XCTAssertFalse(MicrophoneAccess.notDetermined.isBlocked)
        XCTAssertEqual(MicrophoneAccess.denied.headline, "Microphone access is off \u{2014} the other party cannot hear you")
        XCTAssertTrue(MicrophoneAccess.settingsURL.absoluteString.hasSuffix("Privacy_Microphone"))
        XCTAssertNotNil(MicrophoneAccess.restricted.detail)
    }
}
