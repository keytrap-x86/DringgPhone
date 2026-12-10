import DringgKit
import Foundation

// "Move to device" (the call handoff) and the directed call pickup as the screens present them. Port of the Android
// presentation/Handoff.kt (itself a port of the desktop ui/vm/handoff.go and ui/vm/pickup.go). The decisions are here so they
// are tested without a device. The feature is never called "Transfer": that word is the SIP transfer.

// MARK: who a retrieve, takeover or pickup call is with

/// Remembers who the calls the app placed itself really are with, for as long as the call is in the state: the retrieve and
/// takeover calls of the handoff (their dialled URI is the park slot) and the call a directed pickup placed (its dialled URI
/// is the pickup code and the extension). It is the ONE place that substitutes the party: the app applies it to every state
/// the screens draw, and CallKit reads it for what the system shows. An entry replaces the core's remote URI, so a
/// different identity the core reports later changes nothing. Memory only (never persisted). Not thread-safe (the owner
/// serialises it). Personal data: the descriptions redact.
public final class PartyMemo: CustomStringConvertible, CustomDebugStringConvertible {
    private struct Entry { var uri: String; var seen: Bool }
    private struct Pending { let dial: String; let uri: String }

    private var entries: [CallID: Entry] = [:]
    private var pending: [Pending] = []

    public init() {}

    public var description: String { "PartyMemo{\(entries.count) calls \(handoffRedacted)}" }
    public var debugDescription: String { description }

    /// Announces that the next outgoing call dialled to `dial` (the string handed to the core) is with the party `uri`.
    /// Call it before the call is placed: the call can be in a state before the placing intent reports its id.
    public func expect(dial: String, party uri: String) {
        let user = Self.dialledUser(dial)
        unexpect(dial: user)
        pending.append(Pending(dial: user, uri: uri))
    }

    /// Drops the announcement for `dial` (the call was refused or failed to be placed).
    public func unexpect(dial: String) {
        let user = Self.dialledUser(dial)
        pending.removeAll { $0.dial == user }
    }

    /// Sets the party of a call whose id is known, taking the announcement for `dial` with it. A known call keeps its party.
    public func bind(_ call: CallID, dial: String, party uri: String) {
        unexpect(dial: dial)
        if entries[call] == nil { entries[call] = Entry(uri: uri, seen: false) }
    }

    /// The party remembered for `call`, nil when none.
    public func partyOf(_ call: CallID) -> String? { entries[call]?.uri }

    /// Learns the parties of the app's own calls from `st` and the handoff snapshot; calls that left the state are
    /// forgotten. Call it on every state change (not while drawing).
    public func learn(_ st: AppState, _ h: HandoffSnapshot) {
        for (id, e) in entries {
            if st.calls[id] != nil { entries[id]?.seen = true } else if e.seen { entries[id] = nil }
        }
        for (id, c) in st.calls {
            if let uri = Self.partyURI(h, id) {
                entries[id] = Entry(uri: uri, seen: true)
                continue
            }
            guard entries[id] == nil, !pending.isEmpty, c.direction == .outgoing else { continue }
            if let i = pending.firstIndex(where: { $0.dial == Self.dialledUser(c.remoteURI) }) {
                entries[id] = Entry(uri: pending[i].uri, seen: true)
                pending.remove(at: i)
            }
        }
    }

    /// `st` with the remembered parties instead of the core's remote URI (`st` itself when no call needs it). Pure: it
    /// learns nothing (see `learn`), so it can run inside a view's render.
    public func display(_ st: AppState) -> AppState {
        guard !entries.isEmpty else { return st }
        var out = st
        for (id, e) in entries {
            if let c = out.calls[id], c.remoteURI != e.uri { out.calls[id]?.remoteURI = e.uri }
        }
        return out
    }

    /// `learn` then `display` (tests and one-shot callers).
    public func apply(_ st: AppState, _ h: HandoffSnapshot) -> AppState {
        learn(st, h)
        return display(st)
    }

    /// `"name" <tel:number>` (or `<tel:number>` without a name), with what would break the syntax removed; nil when both are
    /// empty.
    public static func nameAddr(name: String, number: String) -> String? {
        let n = String(String.UnicodeScalarView(name.trimmingCharacters(in: .whitespaces).unicodeScalars.filter {
            $0 != "\"" && $0 != "\\" && $0 != "<" && $0 != ">" && $0.value >= 0x20
        }))
        let num = String(String.UnicodeScalarView(number.unicodeScalars.filter {
            $0 != "<" && $0 != ">" && $0 != "@" && $0 != ";" && $0 != "?" && $0.value > 0x20
        }))
        if n.isEmpty && num.isEmpty { return nil }
        if n.isEmpty { return "<tel:\(num)>" }
        return "\"\(n)\" <tel:\(num)>"
    }

    /// The remote URI to show for a call the handoff placed: the original call's URI (source), or a name-address of the
    /// gateway's caller name and number (target); `unknownParty` when neither is known. nil for any other call.
    public static func partyURI(_ h: HandoffSnapshot, _ call: CallID) -> String? {
        guard let p = h.partyFor(call) else { return nil }
        if !p.uri.isEmpty { return p.uri }
        return nameAddr(name: p.name, number: p.number) ?? unknownParty
    }

    /// The party of a retrieve or takeover call whose caller is unknown (empty name and number): "Unknown caller" with no
    /// address, so the dialled slot is never shown (CallKit gets a generic, non-dialable handle).
    public static var unknownParty: String { "\"\(NotificationText.unknownCaller)\" <tel:>" }

    /// The user part of a remote URI as the call was dialled (percent escapes undone), "" when there is none.
    public static func dialledUser(_ uri: String) -> String {
        var a = uri.trimmingCharacters(in: .whitespaces)
        if let lt = a.firstIndex(of: "<"), let gt = a[lt...].firstIndex(of: ">"), lt < gt { a = String(a[a.index(after: lt)..<gt]) }
        if let colon = a.firstIndex(of: ":") { a = String(a[a.index(after: colon)...]) }
        a = a.split(separator: "@", maxSplits: 1, omittingEmptySubsequences: false).first.map(String.init) ?? ""
        a = a.split(separator: ";", maxSplits: 1, omittingEmptySubsequences: false).first.map(String.init) ?? ""
        return a.removingPercentEncoding ?? a
    }
}

// MARK: the call card's "Move" control

/// The "Move to device" action of a call card.
public struct MoveAction: Sendable, Equatable {
    /// The account has valid parking settings and the call can be acted on. Disabled with `reason` otherwise.
    public var shown = false
    public var disabled = false
    public var reason = ""
    public init(shown: Bool = false, disabled: Bool = false, reason: String = "") { self.shown = shown; self.disabled = disabled; self.reason = reason }
}

public enum HandoffPresentation {
    /// The feature's name.
    public static var title: String { L("Move to device") }
    /// The call screen button.
    public static var shortTitle: String { L("Move") }

    /// The action from the availability. Hidden when the account has no (valid) parking settings or is not shared with
    /// other devices, and for a call that is not active; disabled with the reason for everything else.
    public static func moveAction(_ a: HandoffAvailability, _ st: AppState) -> MoveAction {
        switch a.reason {
        // Hidden: nothing to configure here, or the gateway does not offer the feature (never a permanent "looking" state).
        case .notConfigured, .noAccount, .callNotActive, .unsupported: return MoveAction()
        case .allowed:
            if a.available && st.liveCalls.count >= Engine.maxCalls { return MoveAction(shown: true, disabled: true, reason: refusalText(.noLine)) }
            return MoveAction(shown: true, disabled: !a.available)
        default: return MoveAction(shown: true, disabled: true, reason: refusalText(a.reason))
        }
    }

    /// The user's text of a refusal or an unavailability reason.
    public static func refusalText(_ r: HandoffRefusal?) -> String {
        switch r {
        case .callNotActive?: L("The call is not active.")
        case .transferInProgress?: L("Wait for the transfer in progress to finish.")
        case .noAccount?: L("This account is not shared with your other devices.")
        case .notConfigured?: L("Set the parking codes of this account in Settings.")
        case .notEnrolled?: L("Device sync is not connected.")
        case .noDevice?: L("No other device of this account is online.")
        case .invalidTargets?: L("Choose at least one online device.")
        case .noLine?: L("All lines are in use.")
        case .busy?: L("A call is already being moved.")
        case .notCancellable?: L("Too late to cancel: another device is answering.")
        case .unknownHandoff?: L("This call is no longer offered.")
        case .peersUnknown?: L("Looking for your other devices…")
        case .peersStale?: L("The list of devices is out of date. It is being refreshed; try again.")
        case .unsupported?: L("Moving calls is not available with this server.")
        case .allowed?, nil: failedText
        }
    }

    public static var failedText: String { L("The call could not be moved.") }

    // MARK: the device sheet

    /// A device of the sheet: online ones first, then offline ones (disabled), each group in the gateway's order.
    public struct MoveChoice: Sendable, Equatable, Identifiable {
        public var id: String
        public var label: String
        public var kind: String
        public var isPhone: Bool
        public var online: Bool
    }

    public static func moveChoices(_ a: HandoffAvailability) -> [MoveChoice] {
        func choice(_ p: HandoffPeer) -> MoveChoice {
            let phone = p.device.kind == "mobile"
            let name = NotificationText.sanitize(p.device.name, maxCharacters: 80)
            return MoveChoice(id: p.device.installationID, label: p.online ? name : L("\(name) (offline)"),
                              kind: phone ? L("Phone") : L("Computer"), isPhone: phone, online: p.online)
        }
        return a.candidates.filter(\.online).map(choice) + a.candidates.filter { !$0.online }.map(choice)
    }

    /// What the device sheet shows: the devices are fetched when it opens (and every 5 s while it is open).
    public enum SheetState: Sendable, Equatable {
        /// Never fetched yet, or the first fetch is in flight.
        case loading
        /// The fetch failed and nothing is known (it is retried with a backoff).
        case failed
        /// Fetched: no other device of the account is online.
        case noneOnline
        /// Fetched: at least one online device.
        case devices
    }

    public static func sheetState(_ a: HandoffAvailability) -> SheetState {
        if a.peersFetchedAt == nil { return a.peersFailed && !a.peersLoading ? .failed : .loading }
        return a.candidates.contains(where: \.online) ? .devices : .noneOnline
    }

    /// The sheet's line for a state without devices to choose (nil: show the devices).
    public static func sheetText(_ state: SheetState) -> String? {
        switch state {
        case .loading: refusalText(.peersUnknown)
        case .failed: L("Your other devices could not be listed. Retrying…")
        case .noneOnline: refusalText(.noDevice)
        case .devices: nil
        }
    }

    /// What the sheet selects when it opens: the only online device when there is exactly one, else nothing.
    public static func initialSelection(_ choices: [MoveChoice]) -> Set<String> {
        let online = choices.filter(\.online)
        return online.count == 1 ? [online[0].id] : []
    }

    /// The selected online devices, in the sheet's order (an offline device is never sent).
    public static func targets(_ choices: [MoveChoice], selected: Set<String>) -> [String] {
        choices.filter { $0.online && selected.contains($0.id) }.map(\.id)
    }

    /// The sheet's texts.
    public static func panelTitle(name: String) -> String { L("Move the call with \(name)") }
    public static var panelHint: String { L("Choose the devices to ring. The call waits at your provider until one of them answers.") }
    public static var devicesHeading: String { L("Devices to ring") }
    public static var ringLabel: String { L("Ring") }
    public static var cancelLabel: String { L("Cancel") }
    public static var cancelAccessibility: String { L("Cancel moving the call") }
    public static var noDevicesText: String { L("No other device uses this account.") }
    public static func moveAccessibility(name: String) -> String { L("Move the call with \(name) to another device") }

    // MARK: the source's status banner

    public enum NoticeKind: Sendable, Equatable { case progress, done, back, failed, neutral }

    /// The status of this device's handoff; it outlives the original call's card (which disappears once parked).
    public struct Notice: Sendable, Equatable {
        public var kind: NoticeKind
        public var title: String
        public var busy = false
        public var canCancel = false
        /// Shown under the title (iOS: the app was stopped in the background during the move).
        public var detail: String?
    }

    /// The name of a device of the inputs (any account), "another device" when unknown.
    public static func deviceName(_ inputs: HandoffInputs, _ id: String) -> String {
        for list in inputs.peers.values {
            for p in list where p.device.installationID == id && !p.device.name.isEmpty {
                return NotificationText.sanitize(p.device.name, maxCharacters: 80)
            }
        }
        return anotherDevice
    }

    public static var anotherDevice: String { L("another device") }

    /// Progress, then the outcome (the model removes it after its linger time).
    public static func sourceNotice(_ src: SourceHandoff, inputs: HandoffInputs) -> Notice {
        let claimedName = src.claimedBy.map { NotificationText.sanitize($0.name, maxCharacters: 80) } ?? ""
        let claimed = claimedName.isEmpty ? anotherDevice : claimedName
        var n: Notice
        switch src.phase {
        case .parking: n = Notice(kind: .progress, title: L("Moving call…"), busy: true)
        case .offering:
            let devices = src.targets.map { deviceName(inputs, $0) }.joined(separator: ", ")
            n = Notice(kind: .progress, title: L("Ringing \(devices)…"), busy: true, canCancel: src.canCancel)
        case .claimed: n = Notice(kind: .progress, title: L("Answering on \(claimed)…"), busy: true)
        case .taken: n = Notice(kind: .done, title: L("Call moved to \(claimed)"))
        case .retrieving: n = Notice(kind: .progress, title: L("Bringing the call back to this device…"), busy: true)
        case .retrieved:
            let t: String = switch src.retrieve {
            case .expired, .noAnswer: L("Nobody answered, the call is back on this device")
            case .declined: L("Declined on your other devices, the call is back on this device")
            case .cancelled: L("Cancelled, the call is back on this device")
            case .targetFailed: L("The other device could not take the call, it is back on this device")
            case .offerFailed: L("Your other devices could not be reached, the call is back on this device")
            default: L("The call is back on this device")
            }
            n = Notice(kind: .back, title: t)
        case .failed:
            switch src.failure {
            // Neutral: the call may well be on the other device.
            case .takenOrEnded: n = Notice(kind: .neutral, title: L("The call was taken on another device or has ended."))
            case .transfer: n = Notice(kind: .failed, title: L("The call could not be parked. It continues here."))
            case .callEnded: n = Notice(kind: .failed, title: L("The call ended before it could be moved."))
            case .remoteHungUp: n = Notice(kind: .failed, title: L("The other party hung up."))
            case .noLine: n = Notice(kind: .failed, title: L("No free line to bring the call back. It is still waiting at your provider."))
            default: n = Notice(kind: .failed, title: L("The call could not be brought back. It may still be waiting at your provider."))
            }
        }
        if src.interrupted {
            n.detail = L("The system stopped this app in the background while the call was being moved; the offer to your other devices was withdrawn if it still could be.")
        }
        return n
    }

    // MARK: the target's takeover prompt

    /// How an incoming handoff is presented: `ringing` (the incoming-call presentation), `busy` (claiming, connecting) or an
    /// `outcome` (lost: shown briefly). Connected shows nothing: the call's own card has taken over.
    public struct TakeOver: Sendable, Equatable, CustomStringConvertible, CustomDebugStringConvertible {
        public var id: String
        public var ringing = false
        public var label = ""
        public var name = ""
        public var address = ""
        public var announcement = ""
        public var answerLabel = ""
        public var answerAccess = ""
        public var busy = false
        public var outcome = ""
        public var text = ""
        public var description: String { "TakeOver{\(id) ringing:\(ringing) busy:\(busy) \(handoffRedacted)}" }
        public var debugDescription: String { description }
    }

    /// The caller as a takeover prompt names it: the name, else the number, else "Unknown caller" (sanitised).
    public static func callerName(_ h: IncomingHandoff) -> String {
        let n = NotificationText.sanitize(h.callerName, maxCharacters: 128)
        if !n.isEmpty { return n }
        let num = NotificationText.sanitize(h.callerNumber, maxCharacters: 64)
        return num.isEmpty ? NotificationText.unknownCaller : num
    }

    /// The sending device's name (sanitised), "another device" when unknown.
    public static func fromDevice(_ h: IncomingHandoff) -> String {
        let d = NotificationText.sanitize(h.from.name, maxCharacters: 80)
        return d.isEmpty ? anotherDevice : d
    }

    public static func takeOver(_ h: IncomingHandoff) -> TakeOver {
        let name = callerName(h)
        let device = fromDevice(h)
        switch h.phase {
        case .incoming:
            let number = NotificationText.sanitize(h.callerNumber, maxCharacters: 64)
            let address = number == name ? "" : number
            let announcement = L("Call to take over from \(device): \(name)") + (address.isEmpty ? "" : ", \(address)")
            return TakeOver(id: h.id, ringing: true, label: L("Take over call from \(device)"), name: name, address: address,
                            announcement: announcement, answerLabel: L("Take over"), answerAccess: L("Take over the call with \(name) from \(device)"))
        case .claiming, .connecting:
            return TakeOver(id: h.id, busy: true, text: L("Taking over the call…"))
        case .lost:
            let outcome: String = switch h.lost {
            case .takenElsewhere: L("Taken on another device")
            case .cancelled: L("Cancelled")
            case .failed: L("The call could not be taken over")
            case .callEnded: L("The call ended")
            default: L("No longer available")
            }
            return TakeOver(id: h.id, outcome: outcome, text: name)
        case .connected:
            return TakeOver(id: h.id)
        }
    }

    /// The decline button of the takeover prompt.
    public static var declineLabel: String { L("Decline") }
}

// MARK: directed call pickup

/// The "Pick up" action of one contact row.
public struct PickupAction: Sendable, Equatable {
    /// Every condition holds; false means the row has no such action at all (never a disabled one).
    public var shown = false
    /// The account the presence subscription belongs to, the one the call leaves from.
    public var account: UUID?
    public var extensionNumber = ""
    /// What is dialled: the account's code, then the extension.
    public var dial = ""
    public init(shown: Bool = false, account: UUID? = nil, extensionNumber: String = "", dial: String = "") {
        self.shown = shown; self.account = account; self.extensionNumber = extensionNumber; self.dial = dial
    }
}

public enum PickupPresentation {
    public static var actionLabel: String { L("Pick up") }
    public static func actionAccessibility(name: String) -> String { L("Pick up the call ringing for \(name)") }

    /// The row shows the action only while ALL of these hold: the contact's presence is ringing; the presence subscription
    /// (engine account `subscription`) belongs to a saved account that has a pickup code and is registered now; the
    /// contact's address has an extension (0-9 * # + only); a line is free.
    public static func action(_ st: AppState?, codes: [UUID: String], subscription: AccountID?, presence: PresenceState, address: String) -> PickupAction {
        guard let st, presence == .ringing, let subscription,
              let p = st.profiles.first(where: { $0.engineID == subscription }),
              let code = codes[p.id], !code.isEmpty,
              st.registration(of: p)?.registration == .registered,
              st.liveCalls.count < Engine.maxCalls,
              let ext = Pickup.extensionOf(address) else { return PickupAction() }
        return PickupAction(shown: true, account: p.id, extensionNumber: ext, dial: Pickup.dialString(code: code, extension: ext))
    }

    /// The remote URI every screen (and CallKit) shows for the call a pickup placed: "Picked up from {name}" as the name and
    /// the extension as the number (never the dialled string with its code).
    public static func party(name: String, extension ext: String) -> String {
        PartyMemo.nameAddr(name: L("Picked up from \(NotificationText.sanitize(name, maxCharacters: 80))"), number: ext) ?? "<tel:\(ext)>"
    }
}

// MARK: account settings

/// The per-account settings of both features in the account form, as typed, with the reference validation.
public struct HandoffSettingsForm: Sendable, Equatable {
    public enum Field: Sendable, Hashable { case parkTemplate, parkSlots, pickupCode }
    public var parkTemplate: String
    public var parkSlots: String
    public var pickupCode: String

    public init(parkTemplate: String = "", parkSlots: String = "", pickupCode: String = "") {
        self.parkTemplate = parkTemplate; self.parkSlots = parkSlots; self.pickupCode = pickupCode
    }
    public init(park: ParkSettings, pickupCode: String) { self.init(parkTemplate: park.template, parkSlots: park.slots, pickupCode: pickupCode) }

    public var park: ParkSettings { ParkSettings(template: parkTemplate, slots: parkSlots) }

    public var problems: [(field: Field, message: String)] {
        var p: [(Field, String)] = []
        switch park.check().problem {
        case .templateMissing: p.append((.parkTemplate, L("Enter the parking code too.")))
        case .slotsMissing: p.append((.parkSlots, L("Enter the parking slots too.")))
        case .templateInvalid: p.append((.parkTemplate, L("The code must contain {slot}, with no spaces and no other braces (64 characters at most).")))
        case .slotsInvalid: p.append((.parkSlots, L("Enter a range of numbers such as 701-720.")))
        case .ok, .notConfigured: break
        }
        if Pickup.checkCode(pickupCode).problem == .invalid { p.append((.pickupCode, L("Use 1 to 8 characters among 0-9, * and #."))) }
        return p
    }
    public func problem(_ f: Field) -> String? { problems.first { $0.field == f }?.message }
    public var canSave: Bool { problems.isEmpty }

    public static var sectionTitle: String { L("Move calls between devices") }
    public static var templateLabel: String { L("Parking code") }
    public static var templateHelp: String { L("Write {slot} where the slot number goes, for example 8{slot}.") }
    public static var slotsLabel: String { L("Parking slots") }
    public static var slotsHelp: String { L("The range of slots to use, for example 701-720.") }
    public static var sectionHelp: String { L("These values come from your telephony provider. Move to device stays hidden until both are set.") }
    public static var pickupLabel: String { L("Call pickup code") }
    public static var pickupHelp: String { L("Provided by your telephony provider. The pick-up action is hidden until it is set.") }
}
