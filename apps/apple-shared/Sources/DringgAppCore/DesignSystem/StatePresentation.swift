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
    public let technicalDetail: String?
    public init(color: ColorToken, icon: DGIcon, text: String, detail: String?, technicalDetail: String? = nil) {
        self.color = color; self.icon = icon; self.text = text; self.detail = detail; self.technicalDetail = technicalDetail
    }
}

/// Maps SIP status codes to plain-language copy while preserving sanitized technical detail for disclosure/diagnostics.
public enum SIPErrorCopy {
    public static func technicalDetail(sipStatus: Int32, reason: String) -> String? {
        let clean = NotificationText.sanitize(reason, maxCharacters: RemoteTextLimit.reason)
        if sipStatus > 0 { return "SIP \(sipStatus)" + (clean.isEmpty ? "" : " \(clean)") }
        return clean.isEmpty ? nil : clean
    }

    public static func registrationFailureText(sipStatus: Int32) -> String {
        switch sipStatus {
        case 401, 403, 407: return L("Sign-in failed")
        case 404, 410: return L("Number or address not reachable")
        case 408, 504: return L("Request timed out")
        case 480: return L("Temporarily unavailable")
        case 500, 502, 503: return L("Provider temporarily unavailable")
        default: return L("Connection failed")
        }
    }

    public static func callFailureText(sipStatus: Int32) -> String {
        switch sipStatus {
        case 401, 403, 407: return L("Sign-in failed")
        case 404, 410: return L("Number or address not reachable")
        case 408, 504: return L("Request timed out")
        case 480: return L("Temporarily unavailable")
        case 500, 502, 503: return L("Provider temporarily unavailable")
        default: return L("Call could not be completed")
        }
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
        let cleanReason = NotificationText.sanitize(reason, maxCharacters: RemoteTextLimit.reason)   // from the server: untrusted
        let technical = SIPErrorCopy.technicalDetail(sipStatus: sipStatus, reason: reason)
        switch state {
        case .registered:
            return .init(color: DGColor.stateOk, icon: .symbol("checkmark.circle.fill"), text: L("Registered"), detail: nil, technicalDetail: technical)
        case .inProgress:
            return .init(color: DGColor.stateWarn, icon: .spinner, text: L("Registering\u{2026}"), detail: nil, technicalDetail: technical)
        case .failed:
            return .init(color: DGColor.stateError, icon: .symbol("exclamationmark.triangle.fill"),
                         text: SIPErrorCopy.registrationFailureText(sipStatus: sipStatus), detail: nil, technicalDetail: technical)
        case .none:
            return .init(color: DGColor.stateEnded, icon: .symbol("phone.down.fill"), text: L("Not registered"), detail: nil, technicalDetail: technical)
        case .unknown:
            return .init(color: DGColor.stateEnded, icon: .symbol("questionmark.circle"), text: L("Unknown"),
                         detail: cleanReason.isEmpty ? nil : cleanReason, technicalDetail: technical)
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
            let technical = SIPErrorCopy.technicalDetail(sipStatus: i.sipStatus, reason: i.reason)
            if i.transferred {
                return .init(color: DGColor.stateEnded, icon: .symbol("phone.arrow.right"), text: L("Transferred"), detail: nil, technicalDetail: technical)
            }
            if !i.wasConnected, i.direction == .incoming {
                return .init(color: DGColor.stateError, icon: .symbol("phone.arrow.down.left"), text: L("Missed call"), detail: nil, technicalDetail: technical)
            }
            if CallEndReason.isConnectionLost(sipStatus: i.sipStatus, reason: i.reason) {
                return .init(color: DGColor.stateError, icon: .symbol("wifi.exclamationmark"), text: L("Call ended \u{2014} connection lost"), detail: nil, technicalDetail: technical)
            }
            switch i.sipStatus {
            case 486: return .init(color: DGColor.stateEnded, icon: .symbol("phone.down.fill"), text: L("Busy"), detail: nil, technicalDetail: technical)
            case 600, 603: return .init(color: DGColor.stateEnded, icon: .symbol("phone.down.fill"), text: L("Declined"), detail: nil, technicalDetail: technical)
            case 487: // request terminated: the caller cancelled, a normal end
                return .init(color: DGColor.stateEnded, icon: .symbol("phone.down.fill"), text: L("Call ended"), detail: nil, technicalDetail: technical)
            case 400...:
                return .init(color: DGColor.stateError, icon: .symbol("exclamationmark.triangle.fill"),
                             text: SIPErrorCopy.callFailureText(sipStatus: i.sipStatus), detail: nil, technicalDetail: technical)
            default:
                return .init(color: DGColor.stateEnded, icon: .symbol("phone.down.fill"), text: L("Call ended"), detail: nil, technicalDetail: technical)
            }
        case .unknown:
            return .init(color: DGColor.stateEnded, icon: .symbol("questionmark.circle"), text: L("Unknown"), detail: nil)
        }
    }
}
