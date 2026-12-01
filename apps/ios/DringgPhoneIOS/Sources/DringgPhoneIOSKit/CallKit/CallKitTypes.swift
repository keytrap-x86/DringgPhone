import DringgAppCore
import DringgKit
import Foundation

// Value types and protocols between the CallKit coordinator and CallKit / the store. The system implementations are in
// SystemCallKit.swift; the unit tests use fakes, so every rule of `CallKitCoordinator` is tested without CallKit.

/// How a destination is shown to CallKit (and in the system Recents list).
public struct CallHandle: Sendable, Equatable {
    public enum Kind: Sendable, Equatable { case generic, phoneNumber }
    public var kind: Kind
    public var value: String

    public init(kind: Kind, value: String) { self.kind = kind; self.value = value }

    /// Telephone-style numbers (digits with an optional leading +, * and #) are phone numbers; everything else (SIP URIs, user
    /// names) is generic.
    public static func make(_ destination: String) -> CallHandle {
        let t = destination.trimmingCharacters(in: .whitespacesAndNewlines)
        let body = t.hasPrefix("+") ? String(t.dropFirst()) : t
        let isNumber = !body.isEmpty && body.allSatisfy { "0123456789*#".contains($0) } && body.contains(where: \.isNumber)
        return CallHandle(kind: isNumber ? .phoneNumber : .generic, value: t)
    }
}

/// What CallKit shows for a call (`CXCallUpdate`). Holding and DTMF are supported, grouping/merging is not (no conference in
/// the core), video never.
public struct CallDisplayUpdate: Sendable, Equatable {
    public var handle: CallHandle
    public var callerName: String?
    public var supportsHolding = true
    public var supportsDTMF = true
    public var supportsGrouping = false
    public var supportsUngrouping = false
    public var hasVideo = false

    public init(handle: CallHandle, callerName: String?) { self.handle = handle; self.callerName = callerName }

    /// From a core call: the sanitised remote address and, when it differs, the display name.
    public static func make(_ call: CallInfo) -> CallDisplayUpdate { make(remoteURI: call.remoteURI) }

    /// From a remote URI (a call's, or the party override of a retrieve, takeover or pickup call): the sanitised address
    /// as the handle and, when it differs, the display name as the caller name.
    public static func make(remoteURI: String) -> CallDisplayUpdate {
        let name = NotificationText.callerName(fromRemoteURI: remoteURI)
        // The address only: the part in <...> when the URI carries a display name.
        var uri = remoteURI
        if let lt = uri.firstIndex(of: "<"), let gt = uri.lastIndex(of: ">"), lt < gt { uri = String(uri[uri.index(after: lt)..<gt]) }
        let address = NotificationText.sanitize(RemoteParty.name(from: uri), maxCharacters: 200)
        let handle = CallHandle.make(address)
        return CallDisplayUpdate(handle: handle, callerName: name == address ? nil : name)
    }
}

/// `CXCallEndedReason`, as far as the app uses it.
public enum CallEndedReason: Sendable, Equatable {
    case failed, remoteEnded, unanswered, answeredElsewhere, declinedElsewhere
}

/// `CXErrorCodeIncomingCallError`: why CallKit did not show an incoming call.
public enum IncomingCallReportError: Sendable, Equatable {
    case unknown, unentitled, callUUIDAlreadyExists, filteredByDoNotDisturb, filteredByBlockList, maximumCallGroupsReached
}

/// One CallKit action, either requested by the app (through `CallControlling`) or performed by CallKit (`CXProviderDelegate`).
public enum CallAction: Sendable, Equatable {
    case start(uuid: UUID, handle: CallHandle)
    case answer(uuid: UUID)
    case end(uuid: UUID)
    case setHeld(uuid: UUID, onHold: Bool)
    case setMuted(uuid: UUID, muted: Bool)
    case playDTMF(uuid: UUID, digits: String)

    public var uuid: UUID {
        switch self {
        case .start(let u, _), .answer(let u), .end(let u), .setHeld(let u, _), .setMuted(let u, _), .playDTMF(let u, _): u
        }
    }
}

/// The parts of `CXProvider` the coordinator uses.
@MainActor
public protocol CallProviding: AnyObject {
    /// nil when CallKit shows the call.
    func reportNewIncomingCall(uuid: UUID, update: CallDisplayUpdate) async -> IncomingCallReportError?
    /// The same, but the report is handed to CallKit BEFORE this returns (PushKit requires the report inside its callback);
    /// `completion` runs on the main actor with CallKit's answer.
    func reportNewIncomingCallNow(uuid: UUID, update: CallDisplayUpdate,
                                  completion: @escaping @MainActor (IncomingCallReportError?) -> Void)
    func reportCallUpdated(uuid: UUID, update: CallDisplayUpdate)
    func reportOutgoingCallStartedConnecting(uuid: UUID)
    func reportOutgoingCallConnected(uuid: UUID)
    func reportCallEnded(uuid: UUID, reason: CallEndedReason)
}

extension CallProviding {
    /// Default for fakes and the simulator loopback: through the async report (not synchronous).
    public func reportNewIncomingCallNow(uuid: UUID, update: CallDisplayUpdate,
                                         completion: @escaping @MainActor (IncomingCallReportError?) -> Void) {
        Task { @MainActor in completion(await reportNewIncomingCall(uuid: uuid, update: update)) }
    }
}

/// The parts of `CXCallController` the coordinator uses: one action per transaction. Returns nil when CallKit accepted the
/// transaction, else a short reason.
@MainActor
public protocol CallControlling: AnyObject {
    func request(_ action: CallAction) async -> String?
}

/// What the coordinator asks of the phone engine, through the shared store's intents (so the store's state, missed-call
/// rules and errors stay the single truth). `Bool` = the engine accepted the request.
@MainActor
public protocol CallIntentHandling: AnyObject {
    var callState: AppState { get }
    func placeCall(account: AccountID, to destination: String) async -> Result<CallID, PresentableError>
    func answer(_ id: CallID) async -> Bool
    func hangUp(_ id: CallID) async -> Bool
    /// Rejects a ringing call with `sipStatus` without counting it as handled by the user (CallKit refused to show it).
    func reject(_ id: CallID, sipStatus: Int32) async -> Bool
    func setHeld(_ id: CallID, _ onHold: Bool) async -> Bool
    func setMuted(_ id: CallID, _ muted: Bool) async -> Bool
    func sendDTMF(_ digits: String, to id: CallID) async -> Bool
}

/// The audio-session side of a call, driven by the coordinator (implemented by `AudioSessionCoordinator`).
@MainActor
public protocol CallAudioHandling: AnyObject {
    /// Category and mode for a call, WITHOUT activating the session (CallKit activates it).
    func prepareForCall()
    func callKitDidActivate()
    func callKitDidDeactivate()
    func providerDidReset()
}

/// Pure rules of the CallKit mapping (table-tested).
public enum CallKitRules {
    /// The reason reported to CallKit when the CORE ended a call (never used when the user ended it through CallKit).
    ///
    /// - incoming, never answered: 200 = answered elsewhere (CANCEL with cause 200), 600/603 = declined elsewhere, anything
    ///   else = unanswered (the caller gave up: a missed call);
    /// - a connected call: lost connection (408 "no media after network change") or any other error status = failed, else
    ///   the remote party ended it (BYE, or our transfer handed it over);
    /// - outgoing, never connected: busy/declined (486/600/603) = the remote party refused, no answer/unavailable
    ///   (408/480/487) = unanswered, other errors (and a failure without a SIP status) = failed.
    public static func endedReason(for c: CallInfo) -> CallEndedReason {
        if c.direction == .incoming, !c.wasConnected {
            switch c.sipStatus {
            case 200: return .answeredElsewhere
            case 600, 603: return .declinedElsewhere
            default: return .unanswered
            }
        }
        if c.wasConnected {
            if c.transfer?.phase == .succeeded { return .remoteEnded }
            if CallEndReason.isConnectionLost(sipStatus: c.sipStatus, reason: c.reason) { return .failed }
            return c.sipStatus >= 400 ? .failed : .remoteEnded
        }
        switch c.sipStatus {
        case 486, 600, 603: return .remoteEnded
        case 408, 480, 487: return .unanswered
        case 200: return .remoteEnded
        default: return .failed
        }
    }

    /// The SIP status used to reject a call CallKit refused to show. Do Not Disturb and other refusals that are not the
    /// user's choice = 480 Temporarily Unavailable; a blocked caller = 603 Decline; too many calls = 486 Busy Here.
    public static func rejectStatus(for error: IncomingCallReportError) -> Int32 {
        switch error {
        case .filteredByBlockList: 603
        case .maximumCallGroupsReached: 486
        case .filteredByDoNotDisturb, .unknown, .unentitled, .callUUIDAlreadyExists: 480
        }
    }

    /// The core keeps at most `Engine.maxCalls` calls and has no conference: each call is its own group.
    public static let maximumCallGroups = Engine.maxCalls
    public static let maximumCallsPerCallGroup = 1
}
