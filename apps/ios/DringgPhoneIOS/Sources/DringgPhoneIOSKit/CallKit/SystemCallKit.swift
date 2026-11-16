import AVFAudio
import CallKit
import DringgAppCore
import Foundation
import os

/// `CXProvider` behind `CallProviding`, and its delegate forwarding into the coordinator. The provider's delegate queue is the
/// main queue, so every callback runs on the main actor.
@MainActor
public final class SystemCallProvider: NSObject, CallProviding {
    private let provider: CXProvider
    private let delegateProxy = ProviderDelegateProxy()
    private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "callkit")

    public static func configuration() -> CXProviderConfiguration {
        let c = CXProviderConfiguration()
        c.supportsVideo = false
        c.maximumCallGroups = CallKitRules.maximumCallGroups
        c.maximumCallsPerCallGroup = CallKitRules.maximumCallsPerCallGroup
        c.supportedHandleTypes = [.generic, .phoneNumber]
        c.includesCallsInRecents = true
        // The Xcode app target copies the shared WAV into the main bundle, where CallKit resolves it.
        // CallKit owns looping, silent-mode/Focus behavior and stopping on answer, decline or cancellation.
        c.ringtoneSound = "ringtone.wav"
        return c
    }

    public override init() {
        provider = CXProvider(configuration: Self.configuration())
        super.init()
        provider.setDelegate(delegateProxy, queue: nil)
    }

    /// Connects the delegate callbacks to the coordinator (set once by the composition root).
    public func connect(_ coordinator: CallKitCoordinator) { delegateProxy.coordinator = coordinator }

    public func reportNewIncomingCall(uuid: UUID, update: CallDisplayUpdate) async -> IncomingCallReportError? {
        do {
            try await provider.reportNewIncomingCall(with: uuid, update: Self.cxUpdate(update))
            return nil
        } catch let e as CXErrorCodeIncomingCallError {
            Self.log.error("incoming call not shown: \(e.code.rawValue, privacy: .public)")
            switch e.code {
            case .filteredByDoNotDisturb: return .filteredByDoNotDisturb
            case .filteredByBlockList: return .filteredByBlockList
            case .callUUIDAlreadyExists: return .callUUIDAlreadyExists
            case .unentitled: return .unentitled
            case .unknown: return .unknown
            default: return .unknown
            }
        } catch {
            Self.log.error("incoming call not shown: \(error.localizedDescription, privacy: .public)")
            if (error as NSError).domain == CXErrorDomainIncomingCall,
               (error as NSError).code == 6 /* maximumCallGroupsReached (iOS 17.4+ constant name) */ {
                return .maximumCallGroupsReached
            }
            return .unknown
        }
    }

    /// Synchronous hand-over to CallKit (PushKit rule: report inside `didReceiveIncomingPushWith`).
    public func reportNewIncomingCallNow(uuid: UUID, update: CallDisplayUpdate,
                                         completion: @escaping @MainActor (IncomingCallReportError?) -> Void) {
        provider.reportNewIncomingCall(with: uuid, update: Self.cxUpdate(update)) { error in
            let mapped = error.map(Self.map)
            DispatchQueue.main.async { MainActor.assumeIsolated { completion(mapped) } }
        }
    }

    nonisolated static func map(_ error: Error) -> IncomingCallReportError {
        if let e = error as? CXErrorCodeIncomingCallError {
            switch e.code {
            case .filteredByDoNotDisturb: return .filteredByDoNotDisturb
            case .filteredByBlockList: return .filteredByBlockList
            case .callUUIDAlreadyExists: return .callUUIDAlreadyExists
            case .unentitled: return .unentitled
            default: break
            }
        }
        let ns = error as NSError
        if ns.domain == CXErrorDomainIncomingCall, ns.code == 6 { return .maximumCallGroupsReached }
        return .unknown
    }

    public func reportCallUpdated(uuid: UUID, update: CallDisplayUpdate) {
        provider.reportCall(with: uuid, updated: Self.cxUpdate(update))
    }

    public func reportOutgoingCallStartedConnecting(uuid: UUID) {
        provider.reportOutgoingCall(with: uuid, startedConnectingAt: nil)
    }

    public func reportOutgoingCallConnected(uuid: UUID) {
        provider.reportOutgoingCall(with: uuid, connectedAt: nil)
    }

    public func reportCallEnded(uuid: UUID, reason: CallEndedReason) {
        let r: CXCallEndedReason
        switch reason {
        case .failed: r = .failed
        case .remoteEnded: r = .remoteEnded
        case .unanswered: r = .unanswered
        case .answeredElsewhere: r = .answeredElsewhere
        case .declinedElsewhere: r = .declinedElsewhere
        }
        provider.reportCall(with: uuid, endedAt: nil, reason: r)
    }

    static func cxUpdate(_ u: CallDisplayUpdate) -> CXCallUpdate {
        let x = CXCallUpdate()
        x.remoteHandle = CXHandle(type: u.handle.kind == .phoneNumber ? .phoneNumber : .generic, value: u.handle.value)
        x.localizedCallerName = u.callerName
        x.supportsHolding = u.supportsHolding
        x.supportsDTMF = u.supportsDTMF
        x.supportsGrouping = u.supportsGrouping
        x.supportsUngrouping = u.supportsUngrouping
        x.hasVideo = u.hasVideo
        return x
    }
}

/// Lets `perform` keep a `CXAction` (not Sendable) until the async work answers it. It is only touched on the main queue.
struct MainQueueBox<T>: @unchecked Sendable { let value: T }

final class ProviderDelegateProxy: NSObject, CXProviderDelegate, @unchecked Sendable {
    // Written once at start-up on the main thread, read only on the main queue (the provider's delegate queue).
    nonisolated(unsafe) weak var coordinator: CallKitCoordinator?

    static func action(_ a: CXAction) -> CallAction? {
        switch a {
        case let s as CXStartCallAction: .start(uuid: s.callUUID, handle: CallHandle(kind: s.handle.type == .phoneNumber ? .phoneNumber : .generic, value: s.handle.value))
        case let s as CXAnswerCallAction: .answer(uuid: s.callUUID)
        case let s as CXEndCallAction: .end(uuid: s.callUUID)
        case let s as CXSetHeldCallAction: .setHeld(uuid: s.callUUID, onHold: s.isOnHold)
        case let s as CXSetMutedCallAction: .setMuted(uuid: s.callUUID, muted: s.isMuted)
        case let s as CXPlayDTMFCallAction: .playDTMF(uuid: s.callUUID, digits: s.digits)
        default: nil
        }
    }

    private func forward(_ action: CXCallAction) {
        let box = MainQueueBox(value: action)
        MainActor.assumeIsolated {
            guard let mapped = Self.action(box.value), let coordinator else { box.value.fail(); return }
            coordinator.perform(mapped) { ok in
                if ok {
                    if let start = box.value as? CXStartCallAction { start.fulfill(withDateStarted: Date()) }
                    else if let answer = box.value as? CXAnswerCallAction { answer.fulfill(withDateConnected: Date()) }
                    else if let end = box.value as? CXEndCallAction { end.fulfill(withDateEnded: Date()) }
                    else { box.value.fulfill() }
                } else {
                    box.value.fail()
                }
            }
        }
    }

    func providerDidReset(_ provider: CXProvider) { MainActor.assumeIsolated { coordinator?.providerDidReset() } }
    func provider(_ provider: CXProvider, perform action: CXStartCallAction) { forward(action) }
    func provider(_ provider: CXProvider, perform action: CXAnswerCallAction) { forward(action) }
    func provider(_ provider: CXProvider, perform action: CXEndCallAction) { forward(action) }
    func provider(_ provider: CXProvider, perform action: CXSetHeldCallAction) { forward(action) }
    func provider(_ provider: CXProvider, perform action: CXSetMutedCallAction) { forward(action) }
    func provider(_ provider: CXProvider, perform action: CXPlayDTMFCallAction) { forward(action) }
    func provider(_ provider: CXProvider, timedOutPerforming action: CXAction) {
        let box = MainQueueBox(value: action)
        MainActor.assumeIsolated {
            if let mapped = Self.action(box.value) { coordinator?.timedOut(mapped) }
        }
    }
    func provider(_ provider: CXProvider, didActivate audioSession: AVAudioSession) {
        MainActor.assumeIsolated { coordinator?.didActivateAudioSession() }
    }
    func provider(_ provider: CXProvider, didDeactivate audioSession: AVAudioSession) {
        MainActor.assumeIsolated { coordinator?.didDeactivateAudioSession() }
    }
}

/// `CXCallController` behind `CallControlling`.
@MainActor
public final class SystemCallController: CallControlling {
    private let controller = CXCallController(queue: .main)
    public init() {}

    public func request(_ action: CallAction) async -> String? {
        let cx: CXCallAction
        switch action {
        case .start(let uuid, let handle):
            let s = CXStartCallAction(call: uuid, handle: CXHandle(type: handle.kind == .phoneNumber ? .phoneNumber : .generic, value: handle.value))
            s.isVideo = false
            cx = s
        case .answer(let uuid): cx = CXAnswerCallAction(call: uuid)
        case .end(let uuid): cx = CXEndCallAction(call: uuid)
        case .setHeld(let uuid, let h): cx = CXSetHeldCallAction(call: uuid, onHold: h)
        case .setMuted(let uuid, let m): cx = CXSetMutedCallAction(call: uuid, muted: m)
        case .playDTMF(let uuid, let d): cx = CXPlayDTMFCallAction(call: uuid, digits: d, type: .singleTone)
        }
        do {
            try await controller.request(CXTransaction(action: cx))
            return nil
        } catch {
            return error.localizedDescription
        }
    }
}
