import AVFAudio
import DringgAppCore
import Foundation

/// `AVAudioSession.sharedInstance()` behind `AudioSessionControlling`, plus the notification observers that feed the
/// coordinator. Only created with real audio (never in the simulator).
@MainActor
public final class SystemAudioSession: AudioSessionControlling {
    private let session = AVAudioSession.sharedInstance()
    private var observers: [NSObjectProtocol] = []

    public init() {}

    public func configureForVoiceCall() throws {
        try session.setCategory(.playAndRecord, mode: .voiceChat, options: [.allowBluetoothHFP])
    }

    public func setActive(_ active: Bool) throws {
        try session.setActive(active, options: active ? [] : [.notifyOthersOnDeactivation])
    }

    public func overrideOutputToSpeaker(_ speaker: Bool) throws {
        try session.overrideOutputAudioPort(speaker ? .speaker : .none)
    }

    public var currentRoute: AudioRouteSnapshot {
        let outputs = session.currentRoute.outputs.map(\.portType)
        let external: Set<AVAudioSession.Port> = [.bluetoothHFP, .bluetoothA2DP, .bluetoothLE, .headphones, .carAudio, .usbAudio, .airPlay]
        let inputs = (session.availableInputs ?? []).map(\.portType)
        return AudioRouteSnapshot(speakerActive: outputs.contains(.builtInSpeaker),
                                  hasExternalRoutes: outputs.contains(where: external.contains) || inputs.contains(where: { [.bluetoothHFP, .headsetMic, .usbAudio, .carAudio].contains($0) }))
    }

    /// Feeds interruption, route-change and media-services-reset notifications into `coordinator`.
    public func observe(_ coordinator: AudioSessionCoordinator) {
        let nc = NotificationCenter.default
        observers.append(nc.addObserver(forName: AVAudioSession.interruptionNotification, object: session, queue: .main) { [weak coordinator] n in
            let type = (n.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt).flatMap(AVAudioSession.InterruptionType.init(rawValue:))
            let opts = (n.userInfo?[AVAudioSessionInterruptionOptionKey] as? UInt).map(AVAudioSession.InterruptionOptions.init(rawValue:)) ?? []
            MainActor.assumeIsolated {
                switch type {
                case .began: coordinator?.interruptionBegan()
                case .ended: coordinator?.interruptionEnded(shouldResume: opts.contains(.shouldResume))
                default: break
                }
            }
        })
        observers.append(nc.addObserver(forName: AVAudioSession.routeChangeNotification, object: session, queue: .main) { [weak coordinator] n in
            let raw = n.userInfo?[AVAudioSessionRouteChangeReasonKey] as? UInt
            let reason: AudioRouteChange
            switch raw.flatMap(AVAudioSession.RouteChangeReason.init(rawValue:)) {
            case .newDeviceAvailable: reason = .newDevice
            case .oldDeviceUnavailable: reason = .oldDeviceUnavailable
            case .categoryChange: reason = .categoryChange
            case .override: reason = .override
            default: reason = .other
            }
            MainActor.assumeIsolated { coordinator?.routeChanged(reason) }
        })
        observers.append(nc.addObserver(forName: AVAudioSession.mediaServicesWereResetNotification, object: session, queue: .main) { [weak coordinator] _ in
            MainActor.assumeIsolated { coordinator?.mediaServicesWereReset() }
        })
    }
}

/// Microphone permission through `AVAudioApplication` (iOS 17). The shared store asks right before the first call is placed
/// or answered, never at launch.
public struct AudioApplicationMicrophonePermission: MicrophonePermissionChecking {
    public init() {}
    public func current() -> MicrophoneAccess {
        switch AVAudioApplication.shared.recordPermission {
        case .granted: .authorized
        case .denied: .denied
        case .undetermined: .notDetermined
        @unknown default: .notDetermined
        }
    }
    public func requestAccess() async -> Bool { await AVAudioApplication.requestRecordPermission() }
}
