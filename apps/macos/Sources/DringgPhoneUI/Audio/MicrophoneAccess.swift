import AVFoundation
import Foundation

/// Microphone permission as macOS reports it. Only the status is read: the app never asks proactively. macOS
/// shows its own prompt on first audio capture; a call proceeds either way.
public enum MicrophoneAccess: Sendable, Equatable {
    case authorized, denied, restricted, notDetermined

    /// The microphone cannot work: the other party hears nothing.
    public var isBlocked: Bool { self == .denied || self == .restricted }

    public var headline: String { "Microphone access is off \u{2014} the other party cannot hear you" }
    public var detail: String? {
        switch self {
        case .restricted: "Access is restricted on this Mac (for example by a profile), so it may not be possible to turn it on."
        case .denied: "Allow Dringg Phone under Privacy & Security > Microphone."
        default: nil
        }
    }
    /// Opens System Settings at the microphone privacy pane.
    public static let settingsURL = URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone")!
}

public protocol MicrophonePermissionChecking: Sendable {
    func current() -> MicrophoneAccess
}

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
}
