import Foundation

/// The notice about the sound device, derived from `AppState.audio` and the live calls (mirrors the desktop app's
/// `presentation::audio_notice`, same texts). The device only matters while a call is live, so there is no notice
/// without one (a stale failure would otherwise linger; the core retries on the next call). A failure never ends a
/// call: the detail says it goes on without sound.
public struct AudioNotice: Sendable, Equatable {
    public enum Kind: Sendable, Equatable {
        /// Neutral progress.
        case connecting
        /// Error colour, with the reason.
        case failed
    }

    public var kind: Kind
    public var text: String
    public var detail: String?

    public static var connectingText: String { L("Connecting audio\u{2026}") }
    public static var failedDetail: String {
        L("The call continues, but you cannot hear or be heard until the audio device works. Check Settings \u{25B8} Audio, or place the next call again.")
    }
    static let reasonLimit = 120

    /// nil when there is nothing to say.
    public static func make(_ s: AppState) -> AudioNotice? {
        if s.liveCalls.isEmpty { return nil }
        switch s.audio {
        case .idle, .open:
            return nil
        case .opening, .waitingForSession:
            return AudioNotice(kind: .connecting, text: connectingText, detail: nil)
        case .failed(let reason):
            let r = NotificationText.sanitize(reason, maxCharacters: reasonLimit)   // from the core: untrusted
            let text = r.isEmpty ? L("Audio could not be started") : L("Audio could not be started: \(r)")
            return AudioNotice(kind: .failed, text: text, detail: failedDetail)
        }
    }
}
