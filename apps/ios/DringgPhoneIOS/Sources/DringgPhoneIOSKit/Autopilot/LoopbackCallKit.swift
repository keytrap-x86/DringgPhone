#if targetEnvironment(simulator)
import Foundation

/// SIMULATOR ONLY (`DRINGG_CALLKIT=loopback`). The simulator's CallKit daemon accepts transactions and performs the actions,
/// but then disconnects every call at once ("Disconnecting call because there wont be a UI to host the call", disconnect
/// reason 55; it cannot activate an audio session either). To run the end-to-end script through the coordinator anyway, this
/// stands in for `CXProvider`/`CXCallController` with CallKit's documented behaviour: every requested action is performed
/// through `CallKitCoordinator.perform` (exactly as `CXProviderDelegate` does), the audio session is activated after a
/// fulfilled start/answer and deactivated when the last call is gone. It never runs on a device.
@MainActor
final class LoopbackCallKit: CallProviding, CallControlling {
    weak var coordinator: CallKitCoordinator?
    private var calls: Set<UUID> = []
    private var audioActive = false

    func request(_ action: CallAction) async -> String? {
        if case .start = action {} else if !calls.contains(action.uuid) { return "unknown call" }
        guard let coordinator else { return "no provider" }
        coordinator.perform(action) { [weak self] ok in
            guard let self, ok else { return }
            switch action {
            case .start(let uuid, _): calls.insert(uuid); activateAudio()
            case .answer: activateAudio()
            case .end(let uuid): calls.remove(uuid); deactivateIfIdle()
            default: break
            }
        }
        return nil
    }

    func reportNewIncomingCall(uuid: UUID, update: CallDisplayUpdate) async -> IncomingCallReportError? {
        calls.insert(uuid)
        return nil
    }
    func reportCallUpdated(uuid: UUID, update: CallDisplayUpdate) {}
    func reportOutgoingCallStartedConnecting(uuid: UUID) {}
    func reportOutgoingCallConnected(uuid: UUID) {}
    func reportCallEnded(uuid: UUID, reason: CallEndedReason) {
        calls.remove(uuid)
        deactivateIfIdle()
    }

    private func activateAudio() {
        guard !audioActive else { return }
        audioActive = true
        coordinator?.didActivateAudioSession()
    }

    private func deactivateIfIdle() {
        guard calls.isEmpty, audioActive else { return }
        audioActive = false
        coordinator?.didDeactivateAudioSession()
    }
}
#endif
