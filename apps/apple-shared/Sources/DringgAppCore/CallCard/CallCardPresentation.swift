import DringgKit
import Foundation

/// mm:ss, or h:mm:ss from one hour. Whole seconds, rounded down; negative clamps to zero.
public enum DurationFormat {
    public static func string(_ t: TimeInterval) -> String {
        let total = Int(max(0, t).rounded(.down))
        let h = total / 3600, m = (total % 3600) / 60, s = total % 60
        return h > 0 ? String(format: "%d:%02d:%02d", h, m, s) : String(format: "%02d:%02d", m, s)
    }
}

/// How a remote URI is shown: the display name if there is one, else user@host without the scheme/parameters.
public enum RemoteParty {
    /// Shown when a remote URI has no usable name.
    public static var unknown: String { L("Unknown") }

    public static func name(from uri: String) -> String {
        let t = uri.trimmed
        if t.isEmpty { return unknown }
        if let lt = t.firstIndex(of: "<"), lt > t.startIndex {
            let n = t[..<lt].trimmingCharacters(in: CharacterSet(charactersIn: " \"\t"))
            if !n.isEmpty { return n }
        }
        var core = t
        if let lt = t.firstIndex(of: "<"), let gt = t.firstIndex(of: ">"), lt < gt { core = String(t[t.index(after: lt)..<gt]) }
        for scheme in ["sips:", "sip:", "tel:"] where core.lowercased().hasPrefix(scheme) { core = String(core.dropFirst(scheme.count)) }
        if let semi = core.firstIndex(of: ";") { core = String(core[..<semi]) }
        return core.isEmpty ? unknown : core
    }
}

/// The call-state table of spec section 8 as a pure mapping (tested).
public struct CallCardPresentation: Equatable, Sendable {
    public enum Action: Hashable, Sendable { case answer, decline, mute, hold, transfer, keypad, hangUp, dismiss }
    public enum Security: Equatable, Sendable { case hidden, encrypted, notEncrypted }

    public var remoteName: String
    public var remoteURI: String
    public var accountTitle: String?
    public var state: StatePresentation
    public var showsDuration: Bool
    public var codec: String?
    public var security: Security
    public var actions: Set<Action>
    /// Hold button reads "Resume".
    public var holdIsResume: Bool
    public var muted: Bool
    /// Progress of a blind transfer (nil when none was started or its failure was dismissed).
    public var transfer: TransferPresentation?
    /// Transfer is offered and no transfer of this call is in flight.
    public var transferEnabled: Bool
    /// nil = stays until dismissed (failures and missed calls are never hidden by a timer).
    public var autoDismissAfter: TimeInterval?

    public static let endedCollapseSeconds: TimeInterval = 3

    public static func make(_ c: CallInfo, accountTitle: String?) -> CallCardPresentation {
        let st = CallPresentation.make(c.presentationInput)
        var actions: Set<Action> = []
        var duration = false
        var showCodec = false
        var security: Security = .hidden
        var autoDismiss: TimeInterval?

        switch c.state {
        case .dialing: actions = [.hangUp]
        case .ringing: actions = [.hangUp]; showCodec = true   // early media only; codec is empty otherwise
        case .incoming: actions = [.answer, .decline]
        case .connecting: actions = [.hangUp]; duration = true
        case .active:
            duration = true; showCodec = true
            // Before the first media event the core has not said anything about encryption: show nothing.
            if c.mediaState != .none { security = c.srtpActive ? .encrypted : .notEncrypted }
            switch c.mediaState {
            case .localHold: actions = [.hold, .transfer, .hangUp]
            case .remoteHold: actions = [.hold, .transfer, .hangUp]
            case .error: actions = [.hold, .transfer, .hangUp]
            default: actions = [.mute, .hold, .transfer, .keypad, .hangUp]
            }
        case .ended:
            actions = [.dismiss]
            duration = c.wasConnected
            let failed = c.sipStatus >= 400 && ![486, 600, 603, 487].contains(c.sipStatus) && !(c.direction == .incoming && !c.wasConnected)
            let missed = !c.wasConnected && c.direction == .incoming
            // An unknown / failed transfer message stays until the user dismisses it (then the normal collapse applies).
            let transferNote = TransferPresentation.make(c.transfer).map { $0.kind == .outcomeUnknown || $0.kind == .failed } ?? false
            autoDismiss = (failed || missed || transferNote) ? nil : endedCollapseSeconds
        case .idle, .unknown: break
        }
        let codec = showCodec && !c.codec.isEmpty ? c.codec : nil
        return CallCardPresentation(
            remoteName: NotificationText.sanitize(RemoteParty.name(from: c.remoteURI), maxCharacters: RemoteTextLimit.remoteName),
            remoteURI: NotificationText.sanitize(c.remoteURI, maxCharacters: RemoteTextLimit.remoteURI), accountTitle: accountTitle, state: st,
            showsDuration: duration, codec: codec, security: security, actions: actions,
            holdIsResume: c.isLocallyHeld, muted: c.muteRequested,
            transfer: TransferPresentation.make(c.transfer),
            transferEnabled: actions.contains(.transfer) && TransferPresentation.canStart(c.transfer),
            autoDismissAfter: autoDismiss)
    }

    public var securityText: String? {
        switch security { case .hidden: nil; case .encrypted: L("Encrypted (SRTP)"); case .notEncrypted: L("Not encrypted") }
    }
}
