import DringgKit
import Foundation

/// How the progress of a blind transfer is shown on a call card or row. Pure mapping (tested).
public struct TransferPresentation: Equatable, Sendable {
    public enum Kind: Sendable, Equatable { case inProgress, succeeded, failed, outcomeUnknown }
    public let kind: Kind
    public let text: String
    /// Longer explanation shown under the text (the unknown outcome needs one).
    public var detail: String?
    /// A failure (the user may also just retry) and an unknown outcome can be dismissed.
    public var isDismissible: Bool { kind == .failed || kind == .outcomeUnknown }

    /// nil when no transfer was started, or when the failure / unknown-outcome message was dismissed.
    public static func make(_ t: TransferProgress?) -> TransferPresentation? {
        guard let t else { return nil }
        switch t.phase {
        case .requested: return .init(kind: .inProgress, text: L("Transfer requested\u{2026}"))
        case .accepted: return .init(kind: .inProgress, text: L("Transfer accepted\u{2026}"))
        case .progress:
            switch t.sipStatus {
            case 100: return .init(kind: .inProgress, text: L("Transferring: trying\u{2026}"))
            case 180, 183: return .init(kind: .inProgress, text: L("Transferring: ringing\u{2026}"))
            case 0: return .init(kind: .inProgress, text: L("Transferring\u{2026}"))
            default: return .init(kind: .inProgress, text: L("Transferring (\(Int(t.sipStatus)))\u{2026}"))
            }
        case .succeeded: return .init(kind: .succeeded, text: L("Transferred"))
        case .outcomeUnknown:
            guard !t.failureDismissed else { return nil }
            return .init(kind: .outcomeUnknown, text: outcomeUnknownText, detail: outcomeUnknownDetail)
        case .failed:
            guard !t.failureDismissed else { return nil }
            return .init(kind: .failed, text: failureText(status: t.sipStatus, reason: t.reason))
        }
    }

    /// The call ended before the transfer reached a final state: the peer may have completed it. Neutral, never "failed".
    public static var outcomeUnknownText: String { L("Transfer outcome unknown") }
    public static var outcomeUnknownDetail: String { L("The call ended before the transfer was confirmed. The other party may have completed it.") }

    /// "Transfer failed (486 Busy Here)". The reason comes from the network, so it is sanitised and shortened.
    static func failureText(status: Int32, reason: String) -> String {
        let r = NotificationText.sanitize(reason, maxCharacters: 80)
        var inner = ""
        if status > 0 { inner = "\(status)" + (r.isEmpty ? "" : " \(r)") } else { inner = r }
        return inner.isEmpty ? L("Transfer failed") : L("Transfer failed (\(inner))")
    }

    /// A new transfer can be started: nothing is in flight. (The core also refuses a second one.)
    public static func canStart(_ t: TransferProgress?) -> Bool { !(t?.isInProgress ?? false) }
}
