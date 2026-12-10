import DringgKit
import Foundation

/// Why a call ended with the core's media-liveness guard: after a network change the call got no audio for 15 s.
public enum CallEndReason {
    /// The reason text the core uses (`kMediaLostReason` in core/src/engine.cpp), with SIP status 408.
    public static let mediaLostReason = "no media after network change"

    public static func isConnectionLost(sipStatus: Int32, reason: String) -> Bool {
        sipStatus == 408 && reason.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == mediaLostReason
    }
}

/// The secondary text under an account's registration status, matching the core's retry policy
/// (dringg.h, `dg_reg_state`): 401, 407 and 403 are never retried by the core, everything else is.
public struct RegistrationNotice: Sendable, Equatable {
    public enum Action: Hashable, Sendable {
        /// Open Settings > Accounts on this account.
        case edit
        /// `setRegistered(true)`.
        case tryAgain
    }
    public enum Kind: Sendable, Equatable { case offline, rejected, willRetry }

    public var kind: Kind
    public var text: String
    public var actions: [Action]
    public var technicalDetail: String?

    public init(kind: Kind, text: String, actions: [Action], technicalDetail: String? = nil) {
        self.kind = kind
        self.text = text
        self.actions = actions
        self.technicalDetail = technicalDetail
    }

    public static var offlineText: String { L("No network connection") }
    public static var rejectedText: String { L("Sign-in rejected \u{2014} check the username and password") }

    public static func isAuthRejection(_ sipStatus: Int32) -> Bool { [401, 403, 407].contains(sipStatus) }

    /// nil when there is nothing to add. The offline state takes precedence over any failure text; an account the user
    /// switched off (`.none`) never gets a notice.
    public static func make(state: RegistrationState, sipStatus: Int32, reason: String, network: NetworkStatus) -> RegistrationNotice? {
        if network == .offline {
            return state == .none ? nil : RegistrationNotice(kind: .offline, text: offlineText, actions: [])
        }
        guard state == .failed else { return nil }
        let technical = SIPErrorCopy.technicalDetail(sipStatus: sipStatus, reason: reason)
        if isAuthRejection(sipStatus) {
            return RegistrationNotice(kind: .rejected, text: rejectedText, actions: [.edit, .tryAgain], technicalDetail: technical)
        }
        let what = sipStatus > 0 ? SIPErrorCopy.registrationFailureText(sipStatus: sipStatus) : L("Could not reach the server")
        return RegistrationNotice(kind: .willRetry, text: L("\(what) \u{2014} will retry automatically"), actions: [], technicalDetail: technical)
    }
}
