import DringgKit
import Foundation

// PUSH-002 (ADR 0014, mobile-lifecycle.md "Gateway contract for the app"): matching VoIP pushes from the push gateway to
// the INVITEs that follow them. Pure: no PushKit, no CallKit, no clock (times are injected), no engine. The iOS CallKit
// coordinator feeds it inputs and executes the commands it returns, in order.

/// The fields of a gateway VoIP push (`caller_name`, `caller_number`, `call_token`, `ts`).
public struct PushPayload: Sendable, Equatable {
    /// nil when the payload had no call token or one that is not exactly a UUID.
    public var callToken: UUID?
    public var callerName: String
    public var callerNumber: String
    /// `ts`: when the gateway sent the push (unix seconds), nil if absent.
    public var sentAt: Date?

    public init(callToken: UUID?, callerName: String = "", callerNumber: String = "", sentAt: Date? = nil) {
        self.callToken = callToken; self.callerName = callerName; self.callerNumber = callerNumber; self.sentAt = sentAt
    }

    /// Parses PushKit's `dictionaryPayload`. Never fails: missing or malformed fields become empty / nil. Caller fields come
    /// from the network and are sanitised (control characters removed, bounded) before they reach the call screen.
    public static func parse(_ dictionary: [AnyHashable: Any]) -> PushPayload {
        func text(_ key: String) -> String {
            guard let s = dictionary[key] as? String else { return "" }
            return NotificationText.sanitize(s, maxCharacters: 100)
        }
        var token: UUID?
        if let t = dictionary["call_token"] as? String, t.count == 36 { token = UUID(uuidString: t) }
        var sent: Date?
        if let n = dictionary["ts"] as? NSNumber { sent = Date(timeIntervalSince1970: n.doubleValue) }
        return PushPayload(callToken: token, callerName: text("caller_name"), callerNumber: text("caller_number"), sentAt: sent)
    }

    /// What CallKit shows: the name, else the number, else "Unknown caller".
    public var displayName: String {
        if !callerName.isEmpty { return callerName }
        if !callerNumber.isEmpty { return callerNumber }
        return PushCallMachine.unknownCaller
    }
}

/// How a CallKit call that never got its INVITE is ended (`CXCallEndedReason`).
public enum PushCallEndReason: Sendable, Equatable { case failed, unanswered, remoteEnded }

/// What the coordinator must do, in order.
public enum PushCallCommand: Sendable, Equatable {
    /// `reportNewIncomingCall` with this UUID, synchronously inside the PushKit callback. Exactly one per push.
    /// `duplicate`: the UUID is (or was just) known to CallKit: "already exists" is the expected answer, not an error.
    case reportPushCall(uuid: UUID, callerName: String, handle: String, duplicate: Bool)
    /// Make sure the engine runs and the gateway account (re-)registers now.
    case startEngineAndRegister
    /// Call `timeoutFired(uuid:now:)` after this many seconds.
    case scheduleTimeout(uuid: UUID, after: TimeInterval)
    /// `reportCall(endedAt:reason:)` for a CallKit call that has no core call.
    case endCallKitCall(uuid: UUID, reason: PushCallEndReason)
    /// The core call `call` is the CallKit call `uuid` (reported by its push): never report it again.
    case bind(call: CallID, uuid: UUID)
    /// The user answered in CallKit before the INVITE arrived: answer the core call now.
    case answer(call: CallID)
    /// The user declined (or CallKit refused the push call) before the INVITE arrived: reject the core call.
    case reject(call: CallID)
    /// An incoming core call to report to CallKit the ordinary way, with this UUID (nil: generate one).
    case reportInvite(call: CallID, uuid: UUID?)
    case log(String)
}

/// Push-related facts for Settings > Diagnostics and the Background calls status lines.
public struct PushDiagnostics: Sendable, Equatable {
    public var pushCount = 0
    public var lastPushAt: Date?
    /// Last 6 characters of the last push's call token ("" if it had none).
    public var lastCallTokenSuffix = ""
    /// Push received -> matching INVITE reported by the core, for the last matched call.
    public var lastPushToInviteDelay: TimeInterval?
    public var lastFailure: String?
    public init() {}
}

/// The rules (tested in PushCallMachineTests):
/// - every push is reported to CallKit at once, with the push's `call_token` as UUID (a push without a valid token: a
///   generated UUID and "Unknown caller", ended as failed `malformedEndDelay` later);
/// - push first: the INVITE whose push token equals that UUID is bound to the reported call (no second report); an answer
///   given in CallKit meanwhile is applied when it arrives, a decline rejects it when it arrives;
/// - INVITE first: reported with the token as UUID; a later push with that token is reported again (Apple requires a report
///   for every push) and the "already exists" answer is expected;
/// - no matching INVITE within `inviteBudget` seconds of the push: the CallKit call is ended (unanswered, or failed when the
///   user had answered) and the reason recorded;
/// - a push for a call that already ended is reported and ended at once.
public struct PushCallMachine: Sendable {
    /// Seconds after a push within which its INVITE must arrive (gateway contract: about 10 s; the gateway waits 15 s).
    public static let inviteBudget: TimeInterval = 12
    /// A push without a usable call token is shown this long, then ended as failed.
    public static let malformedEndDelay: TimeInterval = 1
    public static var unknownCaller: String { L("Unknown caller") }
    /// How many ended call tokens are remembered to recognise a late push.
    static let finishedLimit = 32

    enum Phase: Sendable, Equatable {
        case waiting(answered: Bool)
        case declined
        case bound(CallID)
        case malformed
    }
    struct Pending: Sendable, Equatable {
        var phase: Phase
        let pushedAt: Date
    }

    private(set) var pending: [UUID: Pending] = [:]
    /// Calls reported from their INVITE (INVITE first), by token.
    private(set) var inviteFirst: [UUID: CallID] = [:]
    private(set) var finished: [UUID] = []
    public private(set) var diagnostics = PushDiagnostics()
    private let makeUUID: @Sendable () -> UUID

    public init(makeUUID: @escaping @Sendable () -> UUID = { UUID() }) { self.makeUUID = makeUUID }

    /// True while `uuid` is a CallKit call reported by a push whose INVITE has not arrived (answer/end are remembered).
    public func isAwaitingInvite(_ uuid: UUID) -> Bool {
        switch pending[uuid]?.phase { case .waiting, .declined, .malformed: true; default: false }
    }

    // MARK: inputs

    public mutating func pushReceived(_ p: PushPayload, now: Date) -> [PushCallCommand] {
        diagnostics.pushCount += 1
        diagnostics.lastPushAt = now
        diagnostics.lastCallTokenSuffix = p.callToken.map { String($0.uuidString.lowercased().suffix(6)) } ?? ""
        guard let token = p.callToken else {
            let uuid = makeUUID()
            pending[uuid] = Pending(phase: .malformed, pushedAt: now)
            diagnostics.lastFailure = "push without a valid call token"
            return [.reportPushCall(uuid: uuid, callerName: Self.unknownCaller, handle: "", duplicate: false),
                    .scheduleTimeout(uuid: uuid, after: Self.malformedEndDelay),
                    .log("push without a valid call_token: reported as Unknown caller, ending it")]
        }
        let report = { (dup: Bool) in PushCallCommand.reportPushCall(uuid: token, callerName: p.displayName,
                                                                     handle: p.callerNumber, duplicate: dup) }
        if pending[token] != nil {
            return [report(true), .log("duplicate push for call ...\(Self.suffix(token))")]
        }
        if inviteFirst[token] != nil {
            return [report(true), .log("push after its INVITE for call ...\(Self.suffix(token))")]
        }
        if finished.contains(token) {
            return [report(true), .endCallKitCall(uuid: token, reason: .remoteEnded),
                    .log("push for call ...\(Self.suffix(token)) that already ended: reported and ended")]
        }
        pending[token] = Pending(phase: .waiting(answered: false), pushedAt: now)
        return [report(false), .startEngineAndRegister, .scheduleTimeout(uuid: token, after: Self.inviteBudget),
                .log("push for call ...\(Self.suffix(token)): reported, waiting for the INVITE")]
    }

    /// CallKit did not accept the report of a push call (not "already exists"): it will not ring. Its INVITE is rejected.
    public mutating func pushReportFailed(_ uuid: UUID, reason: String) -> [PushCallCommand] {
        guard var p = pending[uuid] else { return [] }
        diagnostics.lastFailure = "CallKit refused the push call: \(reason)"
        switch p.phase {
        case .waiting:
            p.phase = .declined
            pending[uuid] = p
        case .malformed:
            pending[uuid] = nil
        default:
            break
        }
        return [.log("CallKit refused push call ...\(Self.suffix(uuid)): \(reason)")]
    }

    /// The core reported a new incoming call (INCOMING) with the INVITE's push token, if any.
    public mutating func incomingCall(_ call: CallID, token: UUID?, now: Date) -> [PushCallCommand] {
        guard let token else { return [.reportInvite(call: call, uuid: nil)] }
        if var p = pending[token] {
            switch p.phase {
            case .waiting(let answered):
                p.phase = .bound(call)
                pending[token] = p
                diagnostics.lastPushToInviteDelay = now.timeIntervalSince(p.pushedAt)
                var cmds: [PushCallCommand] = [.bind(call: call, uuid: token)]
                if answered { cmds.append(.answer(call: call)) }
                cmds.append(.log("INVITE for push call ...\(Self.suffix(token)) after \(String(format: "%.2f", now.timeIntervalSince(p.pushedAt))) s\(answered ? ", answering (answered in CallKit)" : "")"))
                return cmds
            case .declined:
                pending[token] = nil
                remember(token)
                diagnostics.lastPushToInviteDelay = now.timeIntervalSince(p.pushedAt)
                return [.reject(call: call), .log("INVITE for push call ...\(Self.suffix(token)) declined before it arrived: rejected")]
            case .bound, .malformed:
                return [.reportInvite(call: call, uuid: nil)]   // a second INVITE with the same token: a call of its own
            }
        }
        if inviteFirst[token] != nil || finished.contains(token) {
            return [.reportInvite(call: call, uuid: nil)]   // the token's CallKit call exists or existed: never reuse it
        }
        inviteFirst[token] = call
        return [.reportInvite(call: call, uuid: token)]
    }

    /// The user answered `uuid` in CallKit. Returns true when the machine owns it (no core call yet): the action is fulfilled
    /// and the answer applied when the INVITE arrives.
    public mutating func userAnswered(_ uuid: UUID) -> Bool {
        guard var p = pending[uuid] else { return false }
        switch p.phase {
        case .waiting:
            p.phase = .waiting(answered: true)
            pending[uuid] = p
            return true
        case .declined, .malformed:
            return true
        case .bound:
            return false
        }
    }

    /// The user declined/ended `uuid` in CallKit. True when the machine owns it (no core call yet).
    public mutating func userEnded(_ uuid: UUID) -> Bool {
        guard var p = pending[uuid] else { return false }
        switch p.phase {
        case .waiting:
            p.phase = .declined
            pending[uuid] = p
            return true
        case .declined:
            return true
        case .malformed:
            pending[uuid] = nil
            return true
        case .bound:
            return false
        }
    }

    public mutating func timeoutFired(_ uuid: UUID, now: Date) -> [PushCallCommand] {
        guard let p = pending[uuid] else { return [] }
        switch p.phase {
        case .waiting(let answered):
            pending[uuid] = nil
            remember(uuid)
            let secs = Int(now.timeIntervalSince(p.pushedAt).rounded())
            diagnostics.lastFailure = "no INVITE within \(secs) s of the push (caller hung up, or the gateway could not reach the phone)"
            return [.endCallKitCall(uuid: uuid, reason: answered ? .failed : .unanswered),
                    .log("no INVITE for push call ...\(Self.suffix(uuid)) within \(secs) s: ended")]
        case .declined:
            pending[uuid] = nil
            remember(uuid)
            return []
        case .malformed:
            pending[uuid] = nil
            return [.endCallKitCall(uuid: uuid, reason: .failed)]
        case .bound:
            return []
        }
    }

    /// A core call ended (ENDED). Its token is remembered so a late push is ended at once.
    public mutating func callEnded(_ call: CallID) {
        for (uuid, p) in pending where p.phase == .bound(call) {
            pending[uuid] = nil
            remember(uuid)
        }
        for (uuid, c) in inviteFirst where c == call {
            inviteFirst[uuid] = nil
            remember(uuid)
        }
    }

    /// CallKit dropped every call.
    public mutating func reset() {
        for uuid in pending.keys { remember(uuid) }
        for uuid in inviteFirst.keys { remember(uuid) }
        pending.removeAll()
        inviteFirst.removeAll()
    }

    private mutating func remember(_ uuid: UUID) {
        guard !finished.contains(uuid) else { return }
        finished.append(uuid)
        if finished.count > Self.finishedLimit { finished.removeFirst(finished.count - Self.finishedLimit) }
    }

    static func suffix(_ u: UUID) -> String { String(u.uuidString.lowercased().suffix(6)) }
}
