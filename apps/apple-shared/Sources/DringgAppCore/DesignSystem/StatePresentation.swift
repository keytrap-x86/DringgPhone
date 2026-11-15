import DringgKit
import Foundation

/// How a state is shown: colour + icon + text, never colour alone (spec 1.3, 5.2).
public enum DGIcon: Sendable, Hashable {
    case symbol(String)
    case spinner
    /// SF Symbol with the ring pulse (static under Reduce Motion).
    case ringing(String)
}

public struct StatePresentation: Sendable, Hashable {
    public let color: ColorToken
    public let icon: DGIcon
    public let text: String
    public let detail: String?   // tooltip text
    public init(color: ColorToken, icon: DGIcon, text: String, detail: String?) {
        self.color = color; self.icon = icon; self.text = text; self.detail = detail
    }
}

/// Length caps for text that comes from the network, applied with `NotificationText.sanitize` at the presentation layer.
enum RemoteTextLimit {
    static let reason = 120
    static let failureReason = 80
    static let remoteName = 120
    static let remoteURI = 200
}

public enum RegistrationPresentation {
    public static func make(state: RegistrationState, sipStatus: Int32, reason: String, network: NetworkStatus = .online) -> StatePresentation {
        // No usable network: a bare "Failed" or a stale "Registered" would mislead. `.none` (user turned it off) stays.
        if network == .offline, state != .none {
            return .init(color: DGColor.stateWarn, icon: .symbol("wifi.slash"), text: L("No network"), detail: L("No network connection"))
        }
        let reason = NotificationText.sanitize(reason, maxCharacters: RemoteTextLimit.reason)   // from the server: untrusted
        let detail = sipStatus > 0 ? "SIP \(sipStatus)" + (reason.isEmpty ? "" : " \(reason)") : (reason.isEmpty ? nil : reason)
        switch state {
        case .registered:
            return .init(color: DGColor.stateOk, icon: .symbol("checkmark.circle.fill"), text: L("Registered"), detail: detail)
        case .inProgress:
            return .init(color: DGColor.stateWarn, icon: .spinner, text: L("Registering\u{2026}"), detail: detail)
        case .failed:
            let t = sipStatus > 0 ? L("Failed: \(Int(sipStatus))") : L("Failed")
            return .init(color: DGColor.stateError, icon: .symbol("exclamationmark.triangle.fill"), text: t, detail: detail)
        case .none:
            return .init(color: DGColor.stateEnded, icon: .symbol("phone.down.fill"), text: L("Not registered"), detail: detail)
        case .unknown:
            return .init(color: DGColor.stateEnded, icon: .symbol("questionmark.circle"), text: L("Unknown"), detail: detail)
        }
    }
}

/// Inputs for the call-state table of spec section 8.
public struct CallPresentationInput: Sendable, Hashable {
    public var state: CallState
    public var media: MediaState
    public var direction: CallDirection
    public var muted: Bool
    public var sipStatus: Int32
    public var reason: String
    /// True once the call reached ACTIVE (distinguishes "Missed call" from a normal end).
    public var wasConnected: Bool
    /// Our blind transfer succeeded: the call ended because it was handed over.
    public var transferred: Bool
    public init(state: CallState, media: MediaState = .none, direction: CallDirection = .outgoing, muted: Bool = false,
                sipStatus: Int32 = 0, reason: String = "", wasConnected: Bool = false, transferred: Bool = false) {
        self.state = state; self.media = media; self.direction = direction; self.muted = muted
        self.sipStatus = sipStatus; self.reason = reason; self.wasConnected = wasConnected; self.transferred = transferred
    }
}

public enum CallPresentation {
    public static func make(_ i: CallPresentationInput) -> StatePresentation {
        switch i.state {
        case .idle:
            return .init(color: DGColor.stateEnded, icon: .symbol("phone"), text: L("Idle"), detail: nil)
        case .dialing:
            return .init(color: DGColor.stateWarn, icon: .spinner, text: L("Calling\u{2026}"), detail: nil)
        case .ringing:
            return .init(color: DGColor.stateWarn, icon: .ringing("phone.fill"), text: L("Ringing\u{2026}"), detail: nil)
        case .incoming:
            return .init(color: DGColor.stateIncoming, icon: .ringing("phone.arrow.down.left"), text: L("Incoming call"), detail: nil)
        case .connecting:
            return .init(color: DGColor.stateWarn, icon: .spinner, text: L("Connecting\u{2026}"), detail: nil)
        case .active:
            switch i.media {
            case .localHold:
                return .init(color: DGColor.stateWarn, icon: .symbol("pause.fill"), text: L("On hold"), detail: nil)
            case .remoteHold:
                return .init(color: DGColor.stateWarn, icon: .symbol("pause.fill"), text: L("Held by remote"), detail: nil)
            case .error:
                return .init(color: DGColor.stateError, icon: .symbol("exclamationmark.triangle.fill"), text: L("No audio"),
                             detail: { let r = NotificationText.sanitize(i.reason, maxCharacters: RemoteTextLimit.reason); return r.isEmpty ? nil : r }())
            default:
                if i.muted {
                    return .init(color: DGColor.stateWarn, icon: .symbol("mic.slash.fill"), text: L("Muted"), detail: nil)
                }
                return .init(color: DGColor.stateOk, icon: .symbol("phone.fill"), text: L("Connected"), detail: nil)
            }
        case .ended:
            if i.transferred {
                return .init(color: DGColor.stateEnded, icon: .symbol("phone.arrow.right"), text: L("Transferred"), detail: nil)
            }
            if !i.wasConnected, i.direction == .incoming {
                return .init(color: DGColor.stateError, icon: .symbol("phone.arrow.down.left"), text: L("Missed call"), detail: nil)
            }
            if CallEndReason.isConnectionLost(sipStatus: i.sipStatus, reason: i.reason) {
                return .init(color: DGColor.stateError, icon: .symbol("wifi.exclamationmark"), text: L("Call ended \u{2014} connection lost"), detail: nil)
            }
            switch i.sipStatus {
            case 486: return .init(color: DGColor.stateEnded, icon: .symbol("phone.down.fill"), text: L("Busy"), detail: nil)
            case 600, 603: return .init(color: DGColor.stateEnded, icon: .symbol("phone.down.fill"), text: L("Declined"), detail: nil)
            case 487: // request terminated: the caller cancelled, a normal end
                return .init(color: DGColor.stateEnded, icon: .symbol("phone.down.fill"), text: L("Call ended"), detail: nil)
            case 400...:
                let r = NotificationText.sanitize(i.reason, maxCharacters: RemoteTextLimit.failureReason)   // SIP reason phrase: untrusted
                let t = L("Failed: \(Int(i.sipStatus))") + (r.isEmpty ? "" : " \(r)")
                return .init(color: DGColor.stateError, icon: .symbol("exclamationmark.triangle.fill"), text: t, detail: nil)
            default:
                return .init(color: DGColor.stateEnded, icon: .symbol("phone.down.fill"), text: L("Call ended"), detail: nil)
            }
        case .unknown:
            return .init(color: DGColor.stateEnded, icon: .symbol("questionmark.circle"), text: L("Unknown"), detail: nil)
        }
    }
}
