import AVFoundation
import DringgAppCore
import Foundation

public struct SystemMicrophonePermission: MicrophonePermissionChecking {
    public init() {}
    public func current() -> MicrophoneAccess {
        switch AVCaptureDevice.authorizationStatus(for: .audio) {
        case .authorized: .authorized
        case .denied: .denied
        case .restricted: .restricted
        case .notDetermined: .notDetermined
        @unknown default: .notDetermined
        }
    }
    public func requestAccess() async -> Bool { await AVCaptureDevice.requestAccess(for: .audio) }
}
