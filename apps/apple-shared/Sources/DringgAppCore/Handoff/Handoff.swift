import Foundation

// Vocabulary of "Move to device" (the call handoff between devices of one account, the hosted gateway's /v1/handoff/*
// endpoints) and of the directed call pickup. Port of the Android core-logic handoff/Handoff.kt (itself a port of the
// desktop domain/handoff.go and domain/pickup.go).
//
// Personal data. The park slot, the caller name and the caller number never reach a log, a snapshot file or persistent
// storage. Every type below that carries them prints a redacted form (`description` and `debugDescription`); never log
// one of their fields directly.

/// What every redacted description prints in place of personal data.
public let handoffRedacted = "<redacted>"

/// The gateway state of a handoff.
public enum HandoffState: String, Sendable, CaseIterable, Comparable {
    case offered, claimed, completed, failed, declined, cancelled, expired

    /// A final state (everything but offered and claimed).
    public var isFinished: Bool { self != .offered && self != .claimed }

    public static func < (l: HandoffState, r: HandoffState) -> Bool {
        allCases.firstIndex(of: l)! < allCases.firstIndex(of: r)!
    }
}

/// What this device is for a handoff.
public enum HandoffRole: String, Sendable { case source, target }

/// A device of the gateway: installation id, user-visible name, "desktop" or "mobile". Not personal data.
public struct HandoffDevice: Sendable, Equatable, Hashable {
    public var installationID: String
    public var name: String
    public var kind: String
    public init(installationID: String, name: String, kind: String) {
        self.installationID = installationID; self.name = name; self.kind = kind
    }
}

/// A candidate target device of a handoff.
public struct HandoffPeer: Sendable, Equatable, Hashable {
    public var device: HandoffDevice
    public var online: Bool
    public init(device: HandoffDevice, online: Bool) { self.device = device; self.online = online }
}

/// One handoff of /v1/handoff/list. The listing never carries the slot. The caller fields are personal data.
public struct HandoffRecord: Sendable, Equatable, CustomStringConvertible, CustomDebugStringConvertible {
    public var id: String
    public var accountID: String
    public var role: HandoffRole
    public var state: HandoffState
    public var from: HandoffDevice
    public var callerName: String
    public var callerNumber: String
    public var claimedBy: HandoffDevice?
    /// The gateway's remaining time of the current state, in seconds.
    public var expiresIn: Int

    public init(id: String, accountID: String, role: HandoffRole, state: HandoffState, from: HandoffDevice,
                callerName: String, callerNumber: String, claimedBy: HandoffDevice? = nil, expiresIn: Int = 0) {
        self.id = id; self.accountID = accountID; self.role = role; self.state = state; self.from = from
        self.callerName = callerName; self.callerNumber = callerNumber; self.claimedBy = claimedBy; self.expiresIn = expiresIn
    }

    public var description: String { "HandoffRecord{\(id) \(role.rawValue) \(state.rawValue) caller:\(handoffRedacted)}" }
    public var debugDescription: String { description }
}

/// A gateway request on an existing handoff; `rawValue` is the endpoint's last element.
public enum HandoffAction: String, Sendable { case claim, complete, release, decline, cancel }

/// The outcome class of a gateway request.
public enum HandoffStatus: Sendable, Equatable {
    /// 2xx with a valid body.
    case ok
    /// 409 (handoff_unavailable, or handoff_active for an offer).
    case conflict
    /// 400, 403 or 404 (invalid request, wrong role, unknown handoff).
    case rejected
    /// The outcome is unknown: transport error, timeout, 401, 429, 5xx, an invalid body, no enrolment yet, or the client
    /// stopped. The request may or may not have been applied.
    case unreachable
}

/// The result of a gateway request. `slot` (claim only) is personal data: the descriptions redact it.
public struct HandoffReply: Sendable, Equatable, CustomStringConvertible, CustomDebugStringConvertible {
    public var status: HandoffStatus
    /// The new handoff of an accepted offer.
    public var handoffID: String
    /// The retrieve dial string of a won claim.
    public var slot: String
    /// The state the gateway reported (complete, release, decline, cancel), when it did.
    public var state: HandoffState?
    /// When the request exchange actually started (an offer's blind bound counts from there); nil when not sent.
    public var sentAt: Date?

    public init(_ status: HandoffStatus, handoffID: String = "", slot: String = "", state: HandoffState? = nil, sentAt: Date? = nil) {
        self.status = status; self.handoffID = handoffID; self.slot = slot; self.state = state; self.sentAt = sentAt
    }

    public var description: String { "HandoffReply{\(status) \(handoffID)}" }
    public var debugDescription: String { description }
}

/// The body of /v1/handoff/offer. The slot and the caller fields are personal data: the descriptions redact them.
public struct HandoffOffer: Sendable, Equatable, CustomStringConvertible, CustomDebugStringConvertible {
    public var accountID: String
    public var targets: [String]
    public var slot: String
    public var callerName: String
    public var callerNumber: String
    public init(accountID: String, targets: [String], slot: String, callerName: String, callerNumber: String) {
        self.accountID = accountID; self.targets = targets; self.slot = slot; self.callerName = callerName; self.callerNumber = callerNumber
    }
    public var description: String { "HandoffOffer{\(accountID) targets:\(targets.joined(separator: ",")) \(handoffRedacted)}" }
    public var debugDescription: String { description }
}

/// The gateway's slot rule: 1 to 32 characters of 0-9 * # +.
public func validHandoffSlot(_ s: String) -> Bool {
    !s.isEmpty && s.unicodeScalars.count <= 32 && s.unicodeScalars.allSatisfy { ("0"..."9").contains($0) || $0 == "*" || $0 == "#" || $0 == "+" }
}

// MARK: per-account park settings

/// Why `ParkSettings` are not usable.
public enum ParkProblem: Sendable, Equatable {
    case ok
    /// Both settings are empty (the feature is off).
    case notConfigured
    /// One setting is set, the other is empty.
    case templateMissing, slotsMissing
    /// No "{slot}", another brace, a space or control character, or longer than 64 bytes.
    case templateInvalid
    /// Not "first-last" with 1 to 9 digits each (no leading zero), first <= last.
    case slotsInvalid
}

/// The two per-account settings of the handoff, as the user typed them: the park transfer template (contains "{slot}",
/// e.g. "8{slot}") and the slot range ("first-last", e.g. "701-720"). Both empty (the default) means the feature is off for
/// the account. Not personal data (a provider configuration).
public struct ParkSettings: Sendable, Equatable {
    public static let slotToken = "{slot}"
    public var template: String
    public var slots: String
    public init(template: String = "", slots: String = "") { self.template = template; self.slots = slots }

    /// Validates the settings (spaces around each value are ignored).
    public func check() -> (plan: ParkPlan?, problem: ParkProblem) {
        let t = template.trimmingCharacters(in: .whitespaces)
        let r = slots.trimmingCharacters(in: .whitespaces)
        if t.isEmpty && r.isEmpty { return (nil, .notConfigured) }
        if t.isEmpty { return (nil, .templateMissing) }
        if r.isEmpty { return (nil, .slotsMissing) }
        let rest = t.replacingOccurrences(of: Self.slotToken, with: "")
        let badScalar = t.unicodeScalars.contains { s in
            switch s.properties.generalCategory {
            case .control, .spaceSeparator, .lineSeparator, .paragraphSeparator: return true
            default: return s.properties.isWhitespace
            }
        }
        if !t.contains(Self.slotToken) || t.utf8.count > 64 || rest.contains("{") || rest.contains("}") || badScalar {
            return (nil, .templateInvalid)
        }
        let parts = r.split(separator: "-", maxSplits: 1, omittingEmptySubsequences: false)
        guard parts.count == 2, let first = Self.number(String(parts[0])), let last = Self.number(String(parts[1])), first <= last else {
            return (nil, .slotsInvalid)
        }
        return (ParkPlan(template: t, first: first, last: last), .ok)
    }

    private static func number(_ s: String) -> Int? {
        guard !s.isEmpty, s.utf8.count <= 9, s.utf8.allSatisfy({ $0 >= 48 && $0 <= 57 }), !(s.utf8.count > 1 && s.hasPrefix("0")) else { return nil }
        return Int(s)
    }
}

/// Valid `ParkSettings`, ready to use.
public struct ParkPlan: Sendable, Equatable, CustomStringConvertible {
    let template: String
    let first: Int
    let last: Int
    /// The number of slots of the range.
    public var size: Int { last - first + 1 }
    /// The retrieve dial string of the i-th slot of the range (0 <= i < size).
    public func slot(_ i: Int) -> String { String(first + i) }
    /// The blind-transfer destination that parks the call in `slot`.
    public func parkDestination(_ slot: String) -> String { template.replacingOccurrences(of: ParkSettings.slotToken, with: slot) }
    public var description: String { "ParkPlan{\(size) slots}" }
}

// MARK: directed call pickup

/// Why a pickup code is not usable.
public enum PickupProblem: Sendable, Equatable {
    case ok
    /// Empty (the feature is off for the account).
    case notConfigured
    /// Longer than `Pickup.codeMaxLength` or a character other than 0-9 * #.
    case invalid
}

/// Directed call pickup: the user sees that a colleague's phone rings and dials the provider's pickup code followed by the
/// colleague's extension. The code is a per-account preference; empty (the default) means the feature is off.
public enum Pickup {
    public static let codeMaxLength = 8

    /// Validates what the user typed (spaces around it are ignored) and returns the code to keep.
    public static func checkCode(_ s: String) -> (code: String, problem: PickupProblem) {
        let t = s.trimmingCharacters(in: .whitespaces)
        if t.isEmpty { return ("", .notConfigured) }
        if t.unicodeScalars.count > codeMaxLength || !t.unicodeScalars.allSatisfy({ ("0"..."9").contains($0) || $0 == "*" || $0 == "#" }) {
            return ("", .invalid)
        }
        return (t, .ok)
    }

    /// The extension of a contact address: the user part of "1001", "1001@host", "sip:1001@host",
    /// "Name <sips:1001@host;transport=tls>" or "tel:+331234". nil when there is none or when it holds anything but 0-9 * # +.
    public static func extensionOf(_ address: String) -> String? {
        var a = address.trimmingCharacters(in: .whitespaces)
        if let lt = a.firstIndex(of: "<") {
            guard let gt = a[lt...].firstIndex(of: ">") else { return nil }
            a = String(a[a.index(after: lt)..<gt])
        }
        for scheme in ["sips:", "sip:", "tel:"] where a.lowercased().hasPrefix(scheme) {
            a = String(a.dropFirst(scheme.count))
            break
        }
        var user = a.split(separator: "@", maxSplits: 1, omittingEmptySubsequences: false).first.map(String.init) ?? ""
        user = user.split(separator: ";", maxSplits: 1, omittingEmptySubsequences: false).first.map(String.init) ?? ""
        guard !user.isEmpty, user.unicodeScalars.count <= 32,
              user.unicodeScalars.allSatisfy({ ("0"..."9").contains($0) || $0 == "*" || $0 == "#" || $0 == "+" }) else { return nil }
        return user
    }

    /// What is dialled to pick up the call that rings at `extension`: the code, then the extension.
    public static func dialString(code: String, extension ext: String) -> String { code + ext }
}
