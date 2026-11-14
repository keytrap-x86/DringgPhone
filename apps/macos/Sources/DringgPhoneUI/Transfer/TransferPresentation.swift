import DringgKit
import Foundation

/// How the progress of a blind transfer is shown on a call card or row. Pure mapping (tested).
public struct TransferPresentation: Equatable, Sendable {
    public enum Kind: Sendable, Equatable { case inProgress, succeeded, failed }
    public let kind: Kind
    public let text: String
    /// Only a failure can be dismissed (the user may also just retry).
    public var isDismissible: Bool { kind == .failed }

    /// nil when no transfer was started, or when the failure message was dismissed.
    public static func make(_ t: TransferProgress?) -> TransferPresentation? {
        guard let t else { return nil }
        switch t.phase {
        case .requested: return .init(kind: .inProgress, text: "Transfer requested\u{2026}")
        case .accepted: return .init(kind: .inProgress, text: "Transfer accepted\u{2026}")
        case .progress:
            switch t.sipStatus {
            case 100: return .init(kind: .inProgress, text: "Transferring: trying\u{2026}")
            case 180, 183: return .init(kind: .inProgress, text: "Transferring: ringing\u{2026}")
            case 0: return .init(kind: .inProgress, text: "Transferring\u{2026}")
            default: return .init(kind: .inProgress, text: "Transferring (\(t.sipStatus))\u{2026}")
            }
        case .succeeded: return .init(kind: .succeeded, text: "Transferred")
        case .failed:
            guard !t.failureDismissed else { return nil }
            return .init(kind: .failed, text: failureText(status: t.sipStatus, reason: t.reason))
        }
    }

    /// "Transfer failed (486 Busy Here)". The reason comes from the network, so it is sanitised and shortened.
    static func failureText(status: Int32, reason: String) -> String {
        let r = NotificationText.sanitize(reason, maxCharacters: 80)
        var inner = ""
        if status > 0 { inner = "\(status)" + (r.isEmpty ? "" : " \(r)") } else { inner = r }
        return inner.isEmpty ? "Transfer failed" : "Transfer failed (\(inner))"
    }

    /// A new transfer can be started: nothing is in flight. (The core also refuses a second one.)
    public static func canStart(_ t: TransferProgress?) -> Bool { !(t?.isInProgress ?? false) }
}
