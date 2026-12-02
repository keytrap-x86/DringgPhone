import DringgAppCore
import DringgKit
import Foundation
@testable import DringgPhoneIOSKit

let account = AccountID(rawValue: 7)

/// The engine side as the coordinator sees it: a store state that tests change with real core events (`reduce`).
@MainActor
final class FakeIntents: CallIntentHandling {
    var callState = AppState()
    var log: [String] = []
    var nextID: Int32 = 1
    var placeFailure: PresentableError?
    var answerOK = true
    var holdOK = true
    /// Events the fake "core" emits before `placeCall` returns (they may arrive first, dringg.h).
    var emitDialingOnPlace = true

    func apply(_ e: Event) { callState = reduce(callState, e, now: Date()) }
    func state(_ id: CallID, _ s: CallState, _ dir: CallDirection = .outgoing, status: Int32 = 0, reason: String = "") {
        apply(.callState(callID: id, accountID: account, state: s, direction: dir, remoteURI: "sip:\(id.rawValue)00@example.com", sipStatus: status, reason: reason))
    }
    func media(_ id: CallID, _ m: MediaState) { apply(.callMedia(callID: id, state: m, srtpActive: true, codec: "opus")) }
    /// A connected call (state ACTIVE, media ACTIVE).
    func connect(_ id: CallID, _ dir: CallDirection = .outgoing) { state(id, .active, dir); media(id, .active) }

    func placeCall(account: AccountID, to destination: String) async -> Result<CallID, PresentableError> {
        log.append("place \(destination)")
        if let placeFailure { return .failure(placeFailure) }
        let id = CallID(rawValue: nextID); nextID += 1
        if emitDialingOnPlace { state(id, .dialing) }
        return .success(id)
    }
    func answer(_ id: CallID) async -> Bool {
        log.append("answer \(id.rawValue)")
        if answerOK { state(id, .connecting, .incoming) }
        return answerOK
    }
    func hangUp(_ id: CallID) async -> Bool {
        log.append("hangUp \(id.rawValue)")
        if let c = callState.calls[id], !c.isEnded { state(id, .ended, c.direction) }
        return true
    }
    func reject(_ id: CallID, sipStatus: Int32) async -> Bool {
        log.append("reject \(id.rawValue) \(sipStatus)")
        state(id, .ended, .incoming, status: sipStatus)
        return true
    }
    func setHeld(_ id: CallID, _ onHold: Bool) async -> Bool { log.append("held \(id.rawValue) \(onHold)"); return holdOK }
    func setMuted(_ id: CallID, _ muted: Bool) async -> Bool { log.append("muted \(id.rawValue) \(muted)"); return true }
    func sendDTMF(_ digits: String, to id: CallID) async -> Bool { log.append("dtmf \(id.rawValue) \(digits)"); return true }
}

@MainActor
final class FakeProvider: CallProviding {
    var reports: [String] = []
    var incomingError: IncomingCallReportError?
    var holdIncoming = false
    private var waiting: CheckedContinuation<Void, Never>?

    func reportNewIncomingCall(uuid: UUID, update: CallDisplayUpdate) async -> IncomingCallReportError? {
        reports.append("incoming \(update.handle.value)")
        if holdIncoming && !released { await withCheckedContinuation { waiting = $0 } }
        return incomingError
    }
    private var released = false
    func releaseIncoming() { released = true; waiting?.resume(); waiting = nil }
    func reportCallUpdated(uuid: UUID, update: CallDisplayUpdate) { reports.append("updated"); updates.append(update) }
    /// What was sent with each `reportCallUpdated` (the handle and caller name CallKit shows and keeps in Recents).
    var updates: [CallDisplayUpdate] = []
    func reportOutgoingCallStartedConnecting(uuid: UUID) { reports.append("startedConnecting") }
    func reportOutgoingCallConnected(uuid: UUID) { reports.append("connected") }
    func reportCallEnded(uuid: UUID, reason: CallEndedReason) { reports.append("ended \(reason)"); ended.append((uuid, reason)) }
    var ended: [(UUID, CallEndedReason)] = []

    // PUSH-002: the synchronous report (recorded before it returns). `pushError` is CallKit's answer.
    var pushReports: [(uuid: UUID, update: CallDisplayUpdate)] = []
    var pushError: IncomingCallReportError?
    func reportNewIncomingCallNow(uuid: UUID, update: CallDisplayUpdate,
                                  completion: @escaping @MainActor (IncomingCallReportError?) -> Void) {
        pushReports.append((uuid, update))
        reports.append("push incoming \(update.callerName ?? update.handle.value)")
        let err = pushError
        Task { @MainActor in completion(err) }
    }
}

/// `CXCallController`: records requests; performs them through the coordinator (as CallKit does) unless held back.
@MainActor
final class FakeController: CallControlling {
    weak var coordinator: CallKitCoordinator?
    var requests: [CallAction] = []
    var refuse: String?
    var autoPerform = true
    var pending: [CallAction] = []
    var responses: [(CallAction, Bool)] = []

    func request(_ action: CallAction) async -> String? {
        requests.append(action)
        if let refuse { return refuse }
        if autoPerform { perform(action) } else { pending.append(action) }
        return nil
    }
    func perform(_ action: CallAction) {
        coordinator?.perform(action) { [weak self] ok in self?.responses.append((action, ok)) }
    }
    func performPending() { let p = pending; pending = []; p.forEach(perform) }
    var heldRequests: [Bool] { requests.compactMap { if case .setHeld(_, let h) = $0 { h } else { nil } } }
}

@MainActor
final class FakeCallAudio: CallAudioHandling {
    var log: [String] = []
    func prepareForCall() { log.append("prepare") }
    func callKitDidActivate() { log.append("activate") }
    func callKitDidDeactivate() { log.append("deactivate") }
    func providerDidReset() { log.append("reset") }
}

@MainActor
struct Harness {
    let intents = FakeIntents()
    let provider = FakeProvider()
    let controller = FakeController()
    let audio = FakeCallAudio()
    let coordinator: CallKitCoordinator

    init(mediaTimeout: TimeInterval = 10) {
        var n: UInt8 = 0
        coordinator = CallKitCoordinator(provider: provider, controller: controller, intents: intents, audio: audio,
                                         makeUUID: { n += 1; return UUID(uuid: (n, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)) },
                                         mediaConfirmationTimeout: mediaTimeout)
        controller.coordinator = coordinator
    }

    /// Folds the current fake state into the coordinator (the store's onStateChange) and waits for its work.
    func sync() async {
        coordinator.stateDidChange(intents.callState)
        await coordinator.settle()
    }

    /// An outgoing call placed through CallKit and connected.
    func connectedOutgoing() async -> CallID {
        guard case .success(let id) = await coordinator.startCall(account: account, to: "600") else { fatalError("start failed") }
        await coordinator.settle()
        intents.connect(id)
        await sync()
        return id
    }
}

/// Engine switch that records the order of the calls.
actor RecordingSwitch: AudioSessionSwitch {
    private(set) var calls: [Bool] = []
    func setAudioSessionActive(_ active: Bool) async { calls.append(active) }
}

@MainActor
final class FakeSession: AudioSessionControlling {
    var log: [String] = []
    var route = AudioRouteSnapshot()
    var failActivate = false
    func configureForVoiceCall() throws { log.append("configure") }
    func setActive(_ active: Bool) throws {
        if failActivate { throw NSError(domain: "test", code: 1) }
        log.append("setActive \(active)")
    }
    func overrideOutputToSpeaker(_ speaker: Bool) throws { log.append("speaker \(speaker)"); route.speakerActive = speaker }
    var currentRoute: AudioRouteSnapshot { route }
}
