import Foundation

/// Microphone permission as macOS reports it. The status is read for the notice; the app asks exactly once, right
/// before the first call is placed or answered (`AppStore.promptForMicrophoneIfNeeded`), and the call proceeds either
/// way. Asking up front is the right UX (dringg.h: apps should obtain the permission before the first call); the core no
/// longer stalls during the prompt.
public enum MicrophoneAccess: Sendable, Equatable {
    case authorized, denied, restricted, notDetermined

    /// The microphone cannot work: the other party hears nothing.
    public var isBlocked: Bool { self == .denied || self == .restricted }

    public var headline: String { L("Microphone access is off \u{2014} the other party cannot hear you") }
    public var detail: String? {
        switch self {
        case .restricted: L("Access is restricted on this Mac (for example by a profile), so it may not be possible to turn it on.")
        case .denied: L("Allow Dringg Phone under Privacy & Security > Microphone.")
        default: nil
        }
    }
    /// Opens System Settings at the microphone privacy pane.
    public static let settingsURL = URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone")!
}

public protocol MicrophonePermissionChecking: Sendable {
    func current() -> MicrophoneAccess
    /// Shows the macOS microphone prompt and returns the answer. Only called while `current()` is `.notDetermined`.
    func requestAccess() async -> Bool
}

/// Never asks and always reports "authorized": the store's default (tests, previews). The app wires
/// a platform `MicrophonePermissionChecking`; asking for the microphone in a test process would abort it.
public struct NoMicrophonePrompt: MicrophonePermissionChecking {
    public init() {}
    public func current() -> MicrophoneAccess { .authorized }
    public func requestAccess() async -> Bool { true }
}
