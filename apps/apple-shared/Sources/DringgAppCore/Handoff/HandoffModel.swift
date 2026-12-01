import DringgKit
import Foundation

// "Move to device": move an active call to another device of the same account through provider call parking. Port of the
// Android core-logic handoff/HandoffModel.kt (same phases, enums, constants and rules), itself a port of the desktop
// intents/handoff.go.
//
// SOURCE (the device with the call): `begin` parks the call with the existing blind transfer to the account's park
// template filled with a slot of its range. Only a SUCCEEDED transfer posts the offer (the core ends the source call
// itself). The gateway then tells (listings, see `observe`) whether another device took it (claimed, then completed:
// taken) or not (declined, expired, failed, or the user's Cancel while offered): then the source retrieves the call
// itself by calling the slot on the same account. A failed transfer leaves the call as it is; a failed offer after a
// successful park retrieves (after reading the listing when the offer's outcome is unknown).
//
// TARGET (another device): an offered handoff of the listing is an `IncomingHandoff` (it rings). `accept` claims it; the
// winner gets the slot, calls it on that account and posts complete once the call stayed ACTIVE 2 s (release when the
// call fails first). `decline` posts decline. A handoff that leaves "offered" while it is shown is lost with a reason.
//
// Difference from the Kotlin model (deliberate): this model never calls the engine. Kotlin runs on a serial queue and
// blocks on the engine; on Apple platforms every engine call is an `await` on the main actor, which would let listings,
// timers and events interleave in the middle of a step. So every engine action comes out as a `HandoffEffect` (place a
// call, hang one up) that the coordinator runs and feeds back (`parkSent`, `placed`); in between, the session is in an
// explicit "placing" state that every other input respects. Time is passed in (`now`, the store's clock).
//
// Privacy: the slot, the caller name and the caller number never leave the model except in `HandoffRequest` (to the
// gateway) and `HandoffPlacement`/`HandoffPark` (to the engine); every type here that holds them prints a redacted form.

/// Named timeouts of the handoff (seconds).
public enum HandoffTiming {
    /// After the offer was accepted, the source gives up and retrieves when no further state arrived within this time
    /// (the offer itself lives 20 s at the gateway).
    public static let giveUp: TimeInterval = 25
    /// Once another device claimed the call, the source waits this long for "completed" (> the gateway's 12 s).
    public static let claimedWait: TimeInterval = 15
    /// The gateway's claim deadline: the takeover must be complete (or released) before it.
    public static let claimDeadline: TimeInterval = 12
    /// Bounds the retrieve call (source) until ACTIVE.
    public static let callSetup: TimeInterval = 15
    /// The takeover call's setup is budgeted from the first claim so it ends before the claim deadline; at most this.
    public static let takeoverSetupMax: TimeInterval = 8
    /// Safety margin kept before the gateway's claim deadline.
    public static let takeoverMargin: TimeInterval = 0.5
    /// After a lost claim (409), how long the next listing is awaited for the reason before "taken elsewhere".
    public static let conflictWait: TimeInterval = 5
    /// A retrieve call answered and ended within this time found an empty slot: the other party hung up while parked.
    public static let emptySlot: TimeInterval = 2
    /// A slot this device used is avoided for this long.
    public static let slotReuse: TimeInterval = 60
    /// A finished source handoff or a lost/connected incoming one stays in the snapshot this long, then goes.
    public static let linger: TimeInterval = 5
    /// The gateway's limit of targets per offer.
    public static let maxTargets = 7
    /// The gateway's offer lifetime.
    public static let offerLifetime: TimeInterval = 20
    /// Bounds one gateway request (the client's timeout).
    public static let requestTimeout: TimeInterval = 3
    /// Margin of the lost-offer bound.
    public static let lostOfferMargin: TimeInterval = 2
    /// The blind bound: when an offer whose fate is unknown (lost reply, unconfirmed cancel) is surely over, counted from
    /// when its request exchange STARTED: a claim made just before the offer expired must have reached its own deadline,
    /// and the request may have reached the gateway at the end of its timeout (20 + 12 + 3 + 2 = 37 s). Ended earlier by a
    /// listing showing no live offer, a confirmed cancel (or a 404 on it), or a 409 (the claimed path).
    public static let lostOfferHold: TimeInterval = offerLifetime + claimDeadline + requestTimeout + lostOfferMargin
    /// Retries of the listing or the cancel while a lost offer is being recovered.
    public static let recoverRetry: TimeInterval = 2
    /// A move is refused when the sheet's devices were fetched longer ago than this.
    public static let peersFresh: TimeInterval = 15
    /// Added to a listed offer's `expires_in` for the local deadline of a ringing prompt.
    public static let localExpiryMargin: TimeInterval = 2
}

/// Why a handoff cannot start or an action is refused (the unavailability reason of `HandoffAvailability` too).
public enum HandoffRefusal: Sendable, Equatable, CaseIterable {
    case allowed
    /// The call is unknown, ended, or not active (ringing, connecting).
    case callNotActive
    /// A transfer of the call is in flight.
    case transferInProgress
    /// The call's account is not a saved account linked to the hosted service (or, target, not usable here).
    case noAccount
    /// The account's park template or slot range is missing or invalid.
    case notConfigured
    /// The realtime client is not enrolled.
    case notEnrolled
    /// No other device is online.
    case noDevice
    /// The chosen targets are empty, more than 7, repeated, or not online candidates of the call's account.
    case invalidTargets
    /// The four calls of the core are in use (the retrieve or takeover call would have no line).
    case noLine
    /// A handoff of this device is already in progress.
    case busy
    /// Nothing to cancel, or the handoff left "offered".
    case notCancellable
    /// No such incoming handoff, or it is no longer ringing.
    case unknownHandoff
    /// The devices of the call's account are not known yet (not fetched, or the fetch failed).
    case peersUnknown
    /// The devices were last fetched more than 15 s ago: the choice is not trusted for a move.
    case peersStale
    /// The gateway does not offer "Move to device" (its sync carries no `handoff_revision`, or it answered 404). Hidden.
    case unsupported
}

/// What the gateway client and the preferences know, read by the caller for one decision.
public struct HandoffInputs: Sendable, Equatable {
    public var enrolled: Bool
    public var installationID: String
    /// The other installations of each hosted account, by hosted account id; an absent account is not known yet.
    public var peers: [String: [HandoffPeer]]
    /// A local profile to its hosted account id.
    public var links: [UUID: String]
    /// The per-account park settings.
    public var park: [UUID: ParkSettings]
    /// The gateway offers the feature (the latest sync carried `handoff_revision`).
    public var supported: Bool
    /// When each hosted account's devices were last fetched (on demand, by the Move sheet), and the fetch state.
    public var peersFetchedAt: [String: Date]
    public var peersLoading: Set<String>
    public var peersFailed: Set<String>

    public init(enrolled: Bool = false, installationID: String = "", peers: [String: [HandoffPeer]] = [:],
                links: [UUID: String] = [:], park: [UUID: ParkSettings] = [:], supported: Bool = true,
                peersFetchedAt: [String: Date] = [:], peersLoading: Set<String> = [], peersFailed: Set<String> = []) {
        self.enrolled = enrolled; self.installationID = installationID; self.peers = peers; self.links = links; self.park = park
        self.supported = supported; self.peersFetchedAt = peersFetchedAt; self.peersLoading = peersLoading; self.peersFailed = peersFailed
    }
}

/// Whether a call can be handed off now, and to which devices.
public struct HandoffAvailability: Sendable, Equatable {
    public var available: Bool
    /// The first unmet condition (`.allowed` when available).
    public var reason: HandoffRefusal
    /// The other devices of the call's account (online or not); only online ones can be chosen.
    public var candidates: [HandoffPeer]
    /// The saved account of the call (when known).
    public var profile: UUID?
    /// The hosted account of the call, and the state of its on-demand devices fetch (the Move sheet).
    public var hostedAccount: String?
    public var peersFetchedAt: Date?
    public var peersLoading = false
    public var peersFailed = false
    public init(available: Bool = false, reason: HandoffRefusal = .allowed, candidates: [HandoffPeer] = [], profile: UUID? = nil,
                hostedAccount: String? = nil, peersFetchedAt: Date? = nil, peersLoading: Bool = false, peersFailed: Bool = false) {
        self.available = available; self.reason = reason; self.candidates = candidates; self.profile = profile
        self.hostedAccount = hostedAccount; self.peersFetchedAt = peersFetchedAt; self.peersLoading = peersLoading; self.peersFailed = peersFailed
    }
}

// MARK: source

public enum HandoffSourcePhase: Sendable, Equatable, CaseIterable {
    /// The park transfer was sent; waiting for the core's outcome.
    case parking
    /// The call is parked and offered to the targets (ringing there).
    case offering
    /// A target accepted and is connecting (`SourceHandoff.claimedBy`).
    case claimed
    /// The other device has the call. Final.
    case taken
    /// Nobody took it (`SourceHandoff.retrieve` says why); this device is calling the slot.
    case retrieving
    /// The call is back on this device. Final.
    case retrieved
    /// See `SourceHandoff.failure`. Final.
    case failed

    public var isFinal: Bool { self == .taken || self == .retrieved || self == .failed }
}

public enum HandoffFailure: Sendable, Equatable, CaseIterable {
    case none
    /// The park transfer failed: the original call is unchanged.
    case transfer
    /// The call ended before it was parked.
    case callEnded
    /// The retrieve call could not be placed, failed or was not answered in time; the call may still be parked.
    case retrieve
    /// The retrieve call was answered and ended at once: the other party hung up while parked.
    case remoteHungUp
    /// No free line for the retrieve call.
    case noLine
    /// The retrieve call found the slot empty after another device had claimed the call (or after the provider rang the
    /// parked party back here). Neutral.
    case takenOrEnded
}

public enum HandoffRetrieveReason: Sendable, Equatable, CaseIterable {
    case none
    /// Every target declined.
    case declined
    /// Nobody answered within the offer's lifetime.
    case expired
    /// The device that accepted could not connect.
    case targetFailed
    /// The user cancelled the offer.
    case cancelled
    /// The offer could not be posted.
    case offerFailed
    /// The gateway gave no further state in time.
    case noAnswer
    /// The call ended before the core reported the park transfer's outcome; it is probably parked, so it is retrieved.
    case parkUnknown
}

/// The handoff of this device's call. `party` (the original remote URI) is personal data: the descriptions redact it.
public struct SourceHandoff: Sendable, Equatable, CustomStringConvertible, CustomDebugStringConvertible {
    /// The original call (ended by the core once parked).
    public var call: CallID
    /// The original call's remote URI, to show the retrieve call as the original party (not the slot).
    public var party: String
    public var profile: UUID
    public var targets: [String]
    public var phase: HandoffSourcePhase
    /// The gateway's id once the offer was accepted.
    public var handoffID = ""
    public var claimedBy: HandoffDevice?
    public var retrieve: HandoffRetrieveReason = .none
    /// The call to the slot (retrieving, retrieved, and some failures).
    public var retrieveCall: CallID?
    public var failure: HandoffFailure = .none
    /// Cancel is accepted now (offered, no cancel in flight).
    public var canCancel = false
    /// The app could not keep running in the background for the whole handoff (iOS ended its background time): the offer
    /// was withdrawn if it still could be. Set by the platform, shown with the outcome.
    public var interrupted = false

    public init(call: CallID, party: String, profile: UUID, targets: [String], phase: HandoffSourcePhase, handoffID: String = "",
                claimedBy: HandoffDevice? = nil, retrieve: HandoffRetrieveReason = .none, retrieveCall: CallID? = nil,
                failure: HandoffFailure = .none, canCancel: Bool = false) {
        self.call = call; self.party = party; self.profile = profile; self.targets = targets; self.phase = phase
        self.handoffID = handoffID; self.claimedBy = claimedBy; self.retrieve = retrieve; self.retrieveCall = retrieveCall
        self.failure = failure; self.canCancel = canCancel
    }

    public var description: String {
        "SourceHandoff{call:\(call.rawValue) phase:\(phase) id:\(handoffID) retrieve:\(retrieve) failure:\(failure) party:\(handoffRedacted)}"
    }
    public var debugDescription: String { description }
}

// MARK: target

public enum HandoffTargetPhase: Sendable, Equatable, CaseIterable {
    /// Offered to this device (ringing).
    case incoming
    /// Accept posted the claim.
    case claiming
    /// The claim was won; this device is calling the slot.
    case connecting
    /// The call is here; complete was posted. Final.
    case connected
    /// See `IncomingHandoff.lost`. Final.
    case lost
}

public enum HandoffLostReason: Sendable, Equatable, CaseIterable {
    case none
    /// Another device took the call (or won the claim).
    case takenElsewhere
    /// The source cancelled.
    case cancelled
    /// Nobody answered in time, or the handoff left the listing.
    case expired
    /// Every target declined.
    case declined
    /// This device won the claim but could not connect (or the claim failed).
    case failed
    /// The takeover call was answered and ended within the empty-slot window: the call had ended.
    case callEnded
}

/// A handoff offered to this device. The caller fields are personal data: the descriptions redact them.
public struct IncomingHandoff: Sendable, Equatable, CustomStringConvertible, CustomDebugStringConvertible {
    public var id: String
    /// The hosted account; `profile` the local account it maps to (none: accept is refused).
    public var accountID: String
    public var profile: UUID?
    public var from: HandoffDevice
    public var callerName: String
    public var callerNumber: String
    public var phase: HandoffTargetPhase
    public var lost: HandoffLostReason = .none
    /// The takeover call (connecting, connected).
    public var call: CallID?

    public init(id: String, accountID: String, profile: UUID?, from: HandoffDevice, callerName: String, callerNumber: String,
                phase: HandoffTargetPhase, lost: HandoffLostReason = .none, call: CallID? = nil) {
        self.id = id; self.accountID = accountID; self.profile = profile; self.from = from; self.callerName = callerName
        self.callerNumber = callerNumber; self.phase = phase; self.lost = lost; self.call = call
    }

    public var description: String { "IncomingHandoff{\(id) phase:\(phase) lost:\(lost) caller:\(handoffRedacted)}" }
    public var debugDescription: String { description }
}

/// Who a retrieve or takeover call really is with (its dialled URI is the park slot). Personal data: redacted.
public struct HandoffParty: Sendable, Equatable, CustomStringConvertible, CustomDebugStringConvertible {
    public var uri = ""
    public var name = ""
    public var number = ""
    public init(uri: String = "", name: String = "", number: String = "") { self.uri = uri; self.name = name; self.number = number }
    public var description: String { "HandoffParty{\(handoffRedacted)}" }
    public var debugDescription: String { description }
}

/// The model as the UI sees it (a copy).
public struct HandoffSnapshot: Sendable, Equatable, CustomStringConvertible, CustomDebugStringConvertible {
    public var source: SourceHandoff?
    public var incoming: [IncomingHandoff]
    public init(source: SourceHandoff? = nil, incoming: [IncomingHandoff] = []) { self.source = source; self.incoming = incoming }

    /// Whether `call` is a retrieve or takeover call placed by the handoff and who it is with. Only while the handoff is in
    /// the snapshot (it lingers 5 s after the outcome): `PartyMemo` keeps it for the life of the call.
    public func partyFor(_ call: CallID) -> HandoffParty? {
        if let s = source, s.retrieveCall == call { return HandoffParty(uri: s.party) }
        if let t = incoming.first(where: { $0.call == call }) { return HandoffParty(name: t.callerName, number: t.callerNumber) }
        return nil
    }

    /// The incoming handoffs that ring now (phase incoming), by id.
    public var ringing: [IncomingHandoff] { incoming.filter { $0.phase == .incoming }.sorted { $0.id < $1.id } }

    /// This device holds a call through a handoff: a source handoff that is not final (the call is parked at the provider,
    /// or being retrieved) or a target that is claiming or connecting. The app is then not idle.
    public var holdsCall: Bool {
        (source.map { !$0.phase.isFinal } ?? false) || incoming.contains { $0.phase == .claiming || $0.phase == .connecting }
    }

    /// The saved account of a live source handoff: its incoming calls (the provider's park ring-back) stay answerable.
    public var liveSourceProfile: UUID? { source.flatMap { $0.phase.isFinal ? nil : $0.profile } }

    public var description: String { "HandoffSnapshot{source:\(source.map(\.description) ?? "nil") incoming:\(incoming.map(\.description))}" }
    public var debugDescription: String { description }
}

// MARK: gateway requests and engine effects

/// Gateway work the model asks for. `action` nil is an offer (the offer fields) unless `listing`. `seq` identifies the
/// reply. The slot and the offer's caller fields are personal data: the descriptions redact them.
public struct HandoffRequest: Sendable, Equatable, CustomStringConvertible, CustomDebugStringConvertible {
    public var seq: Int
    public var action: HandoffAction?
    public var handoffID = ""
    public var accountID = ""
    public var targets: [String] = []
    public var slot = ""
    public var offerName = ""
    public var offerNumber = ""
    /// A /v1/handoff/list fetch (answered with `HandoffModel.listed`), not an offer.
    public var listing = false
    /// A listing refresh now, whatever the revision (answered like any listing, through `observe`).
    public var refresh = false

    public var isOffer: Bool { action == nil && !listing && !refresh }
    public func offer() -> HandoffOffer {
        HandoffOffer(accountID: accountID, targets: targets, slot: slot, callerName: offerName, callerNumber: offerNumber)
    }

    public var description: String {
        "HandoffRequest{\(seq) \(action?.rawValue ?? (listing ? "list" : refresh ? "refresh" : "offer")) \(handoffID) \(handoffRedacted)}"
    }
    public var debugDescription: String { description }
}

/// A call the model asks the app to place: `dial` (the slot, personal data) on `account`, shown everywhere as `party`.
public struct HandoffPlacement: Sendable, Equatable, CustomStringConvertible, CustomDebugStringConvertible {
    public var token: Int
    public var account: AccountID
    public var dial: String
    /// The remote URI the screens and CallKit show instead of `dial` (nil: none known).
    public var party: String?
    public var description: String { "HandoffPlacement{\(token) account:\(account.rawValue) \(handoffRedacted)}" }
    public var debugDescription: String { description }
}

/// The park transfer `begin` asks for (the destination contains the slot: redacted).
public struct HandoffPark: Sendable, Equatable, CustomStringConvertible, CustomDebugStringConvertible {
    public var call: CallID
    public var destination: String
    public var description: String { "HandoffPark{call:\(call.rawValue) \(handoffRedacted)}" }
    public var debugDescription: String { description }
}

/// What the coordinator must do for the model.
public enum HandoffEffect: Sendable, Equatable, CustomStringConvertible {
    case request(HandoffRequest)
    case place(HandoffPlacement)
    case hangUp(CallID)

    public var description: String {
        switch self {
        case .request(let r): r.description
        case .place(let p): p.description
        case .hangUp(let c): "hangUp(\(c.rawValue))"
        }
    }

    public var request: HandoffRequest? { if case .request(let r) = self { r } else { nil } }
}

/// What an intent of the model returns: effects to run, or why nothing was done.
public struct HandoffOutcome: Sendable, Equatable {
    public var effects: [HandoffEffect] = []
    public var refusal: HandoffRefusal?
    public var isOK: Bool { refusal == nil }
    public static func refused(_ r: HandoffRefusal) -> HandoffOutcome { HandoffOutcome(refusal: r) }
    public var requests: [HandoffRequest] { effects.compactMap(\.request) }
}

// MARK: availability

private struct HandoffPlan {
    let profile: UUID
    let account: AccountID
    let hosted: String
    let park: ParkPlan
}

/// Whether `call` can be handed off now: the account has valid park settings and a hosted link, the realtime client is
/// enrolled, another device is online, and the call is active (or locally held) with no transfer in progress. Pure.
public func handoffAvailability(_ st: AppState, call: CallID, inputs: HandoffInputs) -> HandoffAvailability {
    availability(st, call: call, inputs: inputs).0
}

private func availability(_ st: AppState, call: CallID, inputs: HandoffInputs) -> (HandoffAvailability, HandoffPlan?) {
    var out = HandoffAvailability()
    func refuse(_ r: HandoffRefusal) -> (HandoffAvailability, HandoffPlan?) { out.reason = r; return (out, nil) }
    guard let c = st.calls[call], c.state == .active else { return refuse(.callNotActive) }
    guard TransferPresentation.canStart(c.transfer) else { return refuse(.transferInProgress) }
    guard let account = c.accountID, let p = st.profiles.first(where: { $0.engineID == account }) else { return refuse(.noAccount) }
    out.profile = p.id
    guard let hosted = inputs.links[p.id], !hosted.isEmpty else { return refuse(.noAccount) }
    let (park, problem) = (inputs.park[p.id] ?? ParkSettings()).check()
    guard problem == .ok, let park else { return refuse(.notConfigured) }
    guard inputs.supported else { return refuse(.unsupported) }
    guard inputs.enrolled, !inputs.installationID.isEmpty else { return refuse(.notEnrolled) }
    // The devices are fetched on demand (the Move sheet), so the button never depends on them; `begin` does.
    out.hostedAccount = hosted
    out.peersFetchedAt = inputs.peersFetchedAt[hosted]
    out.peersLoading = inputs.peersLoading.contains(hosted)
    out.peersFailed = inputs.peersFailed.contains(hosted)
    out.candidates = (inputs.peers[hosted] ?? []).filter { $0.device.installationID != inputs.installationID }
    out.available = true
    return (out, HandoffPlan(profile: p.id, account: account, hosted: hosted, park: park))
}

// MARK: the model

private final class SourceSession {
    var pub: SourceHandoff
    let account: AccountID
    let slot: String
    let callerName: String
    let callerNumber: String
    let hosted: String
    /// The park transfer request is with the engine (its outcome not known yet).
    var parkPending = true
    var offerSeq = 0
    var cancelSeq = 0
    var cancelByUser = false
    var deadline: Date?
    var retrieveAt = Date.distantPast
    /// The retrieve call is being placed (its id not known yet).
    var placeToken = 0
    var wasClaimed = false
    var answeredAt: Date?
    var doneAt = Date.distantPast
    /// The offer's reply was lost (transport error): the listing is being read before deciding.
    var recovering = false
    var recoverSeq = 0
    var recoverCancel = false
    /// When the offer request was sent: the give-up deadline counts from there, not from its reply.
    var giveUpAt: Date?
    var offerSentAt: Date?
    /// The next listing or cancel attempt while a lost offer is being recovered.
    var recoverRetryAt: Date?
    /// A give-up cancel was not confirmed (unreachable): it is sent again until the blind bound; no dial before.
    var retryCancel = false
    var recoverHard: Date { (offerSentAt ?? .distantPast).addingTimeInterval(HandoffTiming.lostOfferHold) }
    /// The calls that existed at begin: a new incoming call on the account is the provider's park ring-back.
    var knownCalls: Set<CallID> = []
    var ringBack = false

    init(pub: SourceHandoff, account: AccountID, slot: String, callerName: String, callerNumber: String, hosted: String) {
        self.pub = pub; self.account = account; self.slot = slot; self.callerName = callerName; self.callerNumber = callerNumber
        self.hosted = hosted
    }
}

private final class TargetSession {
    var pub: IncomingHandoff
    var claimSeq = 0
    var claimTries = 0
    var claimStartedAt = Date.distantPast
    /// The claim was answered 409: the next listing gives the reason.
    var conflicted = false
    /// When the takeover call became ACTIVE (complete waits out the empty-slot window).
    var activeAt: Date?
    var completeSeq = 0
    var completeTries = 0
    var placeToken = 0
    var deadline: Date?
    var doneAt = Date.distantPast
    init(_ pub: IncomingHandoff) { self.pub = pub }
    /// While ringing: the gateway's `expires_in` of the last listing (+2 s) as a local deadline, so a prompt goes even when
    /// no newer listing arrives.
    func armLocalExpiry(_ expiresIn: Int, now: Date) {
        deadline = now.addingTimeInterval(TimeInterval(expiresIn) + HandoffTiming.localExpiryMargin)
    }
}

/// The call handoff state machine of this device (both roles). See the file comment. Not thread-safe: its owner (the
/// coordinator, on the main actor) serialises every call.
public final class HandoffModel: CustomStringConvertible, CustomDebugStringConvertible {
    /// A uniform number in 0..<n; tests set it.
    private let random: (Int) -> Int
    /// Cancels this model sent for live source handoffs it did not know (their replies are ignored).
    private var orphanCancels: Set<String> = []
    private var source: SourceSession?
    private var incoming: [TargetSession] = []
    private var seen: Set<String> = []
    private var used: [String: Date] = [:]   // "<profile>|<slot>" -> when
    private var seq = 0

    public init(random: @escaping (Int) -> Int = { Int.random(in: 0..<max(1, $0)) }) { self.random = random }

    private func nextSeq() -> Int { seq += 1; return seq }

    public var description: String { "HandoffModel{\(handoffRedacted)}" }
    public var debugDescription: String { description }

    /// A copy of the current handoffs.
    public func snapshot() -> HandoffSnapshot { HandoffSnapshot(source: source?.pub, incoming: incoming.map(\.pub)) }

    /// A source handoff that is not final.
    public var busy: Bool { source.map { !$0.pub.phase.isFinal } ?? false }

    /// When `reconcile` must run again at the latest (nil: nothing timed is pending).
    public func nextDeadline() -> Date? {
        var best: Date?
        func take(_ t: Date) { if best == nil || t < best! { best = t } }
        if let s = source {
            if s.pub.phase.isFinal {
                take(s.doneAt.addingTimeInterval(HandoffTiming.linger))
            } else if s.pub.phase == .retrieving {
                if let a = s.answeredAt { take(a.addingTimeInterval(HandoffTiming.emptySlot)) }
                else { take(s.retrieveAt.addingTimeInterval(HandoffTiming.callSetup)) }
            } else if let d = s.deadline {
                take(d)
            }
        }
        for t in incoming {
            if t.pub.phase == .connected || t.pub.phase == .lost { take(t.doneAt.addingTimeInterval(HandoffTiming.linger)) }
            else if t.pub.phase == .connecting, let a = t.activeAt { take(a.addingTimeInterval(HandoffTiming.emptySlot)) }
            else if let d = t.deadline { take(d) }
        }
        return best
    }

    /// A slot at random among those this device did not use on that account in the last minute (all when every slot was).
    private func pickSlot(_ profile: UUID, _ plan: ParkPlan, now: Date) -> String {
        used = used.filter { now.timeIntervalSince($0.value) < HandoffTiming.slotReuse }
        func fresh(_ i: Int) -> Bool { used["\(profile.uuidString)|\(plan.slot(i))"] == nil }
        let size = plan.size
        if size <= 4096 {
            let free = (0..<size).filter(fresh)
            if !free.isEmpty { return plan.slot(free[random(free.count)]) }
        } else {
            for _ in 0..<64 {
                let i = random(size)
                if fresh(i) { return plan.slot(i) }
            }
        }
        return plan.slot(random(size))
    }

    /// Hands `call` off to `targets` (installation ids of online candidates of the call's account): checks the
    /// availability and that a line is free for a later retrieve, picks a slot and returns the park transfer to send.
    /// The coordinator sends it and reports with `parkSent`. `party` overrides the original call's remote URI (a call that
    /// was itself retrieved, taken over or picked up is offered with its real party).
    public func begin(_ st: AppState, call: CallID, targets: [String], inputs: HandoffInputs, party: String? = nil, now: Date)
        -> Result<HandoffPark, HandoffRefusalError> {
        if busy { return .failure(HandoffRefusalError(.busy)) }
        let (av, plan) = availability(st, call: call, inputs: inputs)
        guard av.available, let plan else { return .failure(HandoffRefusalError(av.reason)) }
        // The targets are checked against the sheet's last fetch, which must be recent.
        guard let fetched = av.peersFetchedAt else { return .failure(HandoffRefusalError(.peersUnknown)) }
        guard now.timeIntervalSince(fetched) <= HandoffTiming.peersFresh else { return .failure(HandoffRefusalError(.peersStale)) }
        guard av.candidates.contains(where: \.online) else { return .failure(HandoffRefusalError(.noDevice)) }
        guard !targets.isEmpty, targets.count <= HandoffTiming.maxTargets else { return .failure(HandoffRefusalError(.invalidTargets)) }
        for (i, t) in targets.enumerated() {
            if targets[..<i].contains(t) || !av.candidates.contains(where: { $0.online && $0.device.installationID == t }) {
                return .failure(HandoffRefusalError(.invalidTargets))
            }
        }
        if st.liveCalls.count >= Engine.maxCalls { return .failure(HandoffRefusalError(.noLine)) }
        let slot = pickSlot(plan.profile, plan.park, now: now)
        let remote = party ?? st.calls[call]?.remoteURI ?? ""
        let (name, number) = Self.partyOf(remote)
        let s = SourceSession(pub: SourceHandoff(call: call, party: remote, profile: plan.profile, targets: targets, phase: .parking),
                              account: plan.account, slot: slot, callerName: name, callerNumber: number, hosted: plan.hosted)
        s.knownCalls = Set(st.calls.keys)
        source = s
        return .success(HandoffPark(call: call, destination: plan.park.parkDestination(slot)))
    }

    /// The engine's answer to the park transfer of `begin`: refused (the session is dropped, the call is left as it is) or
    /// sent (its outcome comes as the call's transfer progress).
    public func parkSent(accepted: Bool, now: Date) {
        guard let s = source, s.pub.phase == .parking, s.parkPending else { return }
        if accepted {
            s.parkPending = false
            used["\(s.pub.profile.uuidString)|\(s.slot)"] = now
        } else {
            source = nil
        }
    }

    /// Withdraws the offer (only while offered and no other cancel is in flight). The retrieve follows the reply.
    public func cancel() -> HandoffOutcome {
        guard let s = source, s.pub.canCancel else { return .refused(.notCancellable) }
        return HandoffOutcome(effects: cancelOffer(s, byUser: true))
    }

    private func cancelOffer(_ s: SourceSession, byUser: Bool) -> [HandoffEffect] {
        s.pub.canCancel = false
        s.cancelByUser = byUser
        s.cancelSeq = nextSeq()
        return [.request(HandoffRequest(seq: s.cancelSeq, action: .cancel, handoffID: s.pub.handoffID))]
    }

    /// The platform could not keep the app running for the whole source handoff (iOS ended its background time): the
    /// offer is withdrawn while it still can be (best effort), and the outcome says so when the app returns.
    public func interrupted() -> HandoffOutcome {
        guard let s = source, !s.pub.phase.isFinal else { return .refused(.notCancellable) }
        s.pub.interrupted = true
        guard s.pub.canCancel else { return HandoffOutcome() }
        return HandoffOutcome(effects: cancelOffer(s, byUser: false))
    }

    /// Calls the slot on the source's account.
    private func retrieve(_ s: SourceSession, _ st: AppState, _ why: HandoffRetrieveReason, now: Date) -> [HandoffEffect] {
        s.pub.retrieve = why
        s.pub.canCancel = false
        s.deadline = nil
        s.recovering = false
        s.retryCancel = false
        s.recoverRetryAt = nil
        if st.liveCalls.count >= Engine.maxCalls {
            s.pub.phase = .failed; s.pub.failure = .noLine; s.doneAt = now
            return []
        }
        // The account of the call at begin, resolved again: the engine account may have been re-added.
        let account = st.profiles.first(where: { $0.id == s.pub.profile })?.engineID ?? s.account
        s.placeToken = nextSeq()
        s.pub.phase = .retrieving
        s.pub.retrieveCall = nil
        s.retrieveAt = now
        s.answeredAt = nil
        return [.place(HandoffPlacement(token: s.placeToken, account: account, dial: s.slot,
                                        party: s.pub.party.isEmpty ? PartyMemo.unknownParty : s.pub.party))]
    }

    /// The app's answer to a `.place` effect: the new call, or nil when it could not be placed. A call placed for a step
    /// that is over meanwhile is hung up.
    public func placed(token: Int, call: CallID?, now: Date) -> [HandoffEffect] {
        if let s = source, s.placeToken == token {
            s.placeToken = 0
            if s.pub.phase == .retrieving, s.pub.retrieveCall == nil {
                if let call { s.pub.retrieveCall = call } else { s.pub.phase = .failed; s.pub.failure = .retrieve; s.doneAt = now }
                return []
            }
            return call.map { [.hangUp($0)] } ?? []
        }
        if let t = incoming.first(where: { $0.placeToken == token }) {
            t.placeToken = 0
            if t.pub.phase == .connecting, t.pub.call == nil {
                if let call { t.pub.call = call; return [] }
                lose(t, .failed, now: now)
                return [.request(HandoffRequest(seq: nextSeq(), action: .release, handoffID: t.pub.id))]
            }
            return call.map { [.hangUp($0)] } ?? []
        }
        return call.map { [.hangUp($0)] } ?? []
    }

    /// Claims an incoming handoff (refused without a usable account or a free line).
    public func accept(_ st: AppState, handoffID: String, inputs: HandoffInputs, now: Date) -> HandoffOutcome {
        guard let t = target(handoffID), t.pub.phase == .incoming else { return .refused(.unknownHandoff) }
        for (profile, hosted) in inputs.links where hosted == t.pub.accountID { t.pub.profile = profile }
        guard engineAccount(st, t.pub.profile) != nil else { return .refused(.noAccount) }
        if st.liveCalls.count >= Engine.maxCalls { return .refused(.noLine) }
        t.pub.phase = .claiming
        t.deadline = nil
        t.claimStartedAt = now
        t.claimTries = 1
        t.claimSeq = nextSeq()
        return HandoffOutcome(effects: [.request(HandoffRequest(seq: t.claimSeq, action: .claim, handoffID: handoffID))])
    }

    /// Declines an incoming handoff: it leaves the snapshot at once and is never shown again.
    public func decline(handoffID: String) -> HandoffOutcome {
        guard let t = target(handoffID), t.pub.phase == .incoming else { return .refused(.unknownHandoff) }
        incoming.removeAll { $0 === t }
        return HandoffOutcome(effects: [.request(HandoffRequest(seq: nextSeq(), action: .decline, handoffID: handoffID))])
    }

    private func target(_ id: String) -> TargetSession? { incoming.first { $0.pub.id == id } }

    private func engineAccount(_ st: AppState, _ profile: UUID?) -> AccountID? {
        guard let profile else { return nil }
        return st.profiles.first { $0.id == profile }?.engineID
    }

    private func lose(_ t: TargetSession, _ why: HandoffLostReason, now: Date) {
        t.pub.phase = .lost
        t.pub.lost = why
        t.doneAt = now
        t.deadline = nil
    }

    private func lostReason(_ s: HandoffState) -> HandoffLostReason {
        switch s {
        case .cancelled: .cancelled
        case .expired: .expired
        case .declined: .declined
        default: .takenElsewhere   // claimed, completed or failed by another device
        }
    }

    /// Applies a gateway listing. `installationID` is this device; `resolve` maps a hosted account id to the local profile
    /// linked to it.
    public func observe(_ st: AppState, list: [HandoffRecord], installationID: String, resolve: ((String) -> UUID?)?, now: Date) -> [HandoffEffect] {
        var out: [HandoffEffect] = []
        if let s = source, !s.pub.handoffID.isEmpty, s.pub.phase == .offering || s.pub.phase == .claimed,
           let r = list.first(where: { $0.id == s.pub.handoffID && $0.role == .source }) {
            out += observeSource(s, st, r, now: now)
        }
        // A live source handoff this device does not know (a lost offer reply, a restart) is withdrawn, not ignored; the
        // offer in flight (or being recovered) of the current session is not touched.
        let cur = source
        for r in list where r.role == .source && r.state == .offered && !orphanCancels.contains(r.id) {
            if let cur, r.id == cur.pub.handoffID { continue }
            if let cur, r.accountID == cur.hosted, cur.pub.phase == .offering || cur.pub.phase == .parking,
               cur.offerSeq != 0 || cur.recovering { continue }
            orphanCancels.insert(r.id)
            out.append(.request(HandoffRequest(seq: nextSeq(), action: .cancel, handoffID: r.id)))
        }
        let ids = Set(list.map(\.id))
        orphanCancels = orphanCancels.filter { ids.contains($0) }
        var listed: Set<String> = []
        for r in list where r.role == .target {
            listed.insert(r.id)
            guard let t = target(r.id) else {
                if r.state == .offered, seen.insert(r.id).inserted {
                    let t = TargetSession(IncomingHandoff(id: r.id, accountID: r.accountID, profile: resolve?(r.accountID),
                                                          from: r.from, callerName: r.callerName, callerNumber: r.callerNumber,
                                                          phase: .incoming))
                    t.armLocalExpiry(r.expiresIn, now: now)
                    incoming.append(t)
                }
                continue
            }
            if t.pub.phase == .incoming, r.state == .offered { t.armLocalExpiry(r.expiresIn, now: now) }
            if (t.pub.phase == .incoming || (t.pub.phase == .claiming && t.conflicted)) && r.state != .offered {
                lose(t, lostReason(r.state), now: now)
            } else if t.pub.phase == .connecting {
                let by = r.claimedBy
                let mine = r.state == .claimed && (by == nil || by?.installationID == installationID || installationID.isEmpty)
                let c = t.pub.call.flatMap { st.calls[$0] }
                // An ACTIVE takeover call is real: a listing applied late never hangs it up.
                if !mine && r.state != .completed && c?.state != .active {
                    // The gateway gave up on this claim (deadline): the source retrieves; the takeover must not compete.
                    if let c, !c.isEnded { out.append(.hangUp(c.id)) }
                    lose(t, .failed, now: now)
                }
            }
        }
        for t in incoming where (t.pub.phase == .incoming || (t.pub.phase == .claiming && t.conflicted)) && !listed.contains(t.pub.id) {
            lose(t, .expired, now: now)
        }
        seen = seen.filter { listed.contains($0) || target($0) != nil }
        return out
    }

    private func observeSource(_ s: SourceSession, _ st: AppState, _ r: HandoffRecord, now: Date) -> [HandoffEffect] {
        switch r.state {
        case .offered:
            return []
        case .claimed:
            if s.pub.phase == .offering || s.pub.phase == .claimed { followClaimed(s, by: r.claimedBy, now: now) }
            return []
        case .completed:
            s.pub.phase = .taken; s.pub.canCancel = false; s.pub.claimedBy = r.claimedBy ?? s.pub.claimedBy
            s.doneAt = now
            s.deadline = nil
            return []
        case .failed: return retrieve(s, st, .targetFailed, now: now)
        case .declined: return retrieve(s, st, .declined, now: now)
        case .expired: return retrieve(s, st, .expired, now: now)
        case .cancelled: return retrieve(s, st, .cancelled, now: now)
        }
    }

    /// Applies the gateway's reply to request `seq`.
    public func result(_ st: AppState, seq rseq: Int, reply: HandoffReply, now: Date) -> [HandoffEffect] {
        if let s = source, rseq != 0 {
            if rseq == s.offerSeq {
                s.offerSeq = 0
                // The bounds count from when the request exchange actually started (it may have waited in a queue).
                if let sentAt = reply.sentAt {
                    s.offerSentAt = sentAt
                    s.giveUpAt = sentAt.addingTimeInterval(HandoffTiming.giveUp)
                }
                guard s.pub.phase == .offering else { return [] }
                if reply.status == .ok {
                    s.pub.handoffID = reply.handoffID
                    s.pub.canCancel = !s.pub.interrupted
                    s.deadline = s.giveUpAt ?? now.addingTimeInterval(HandoffTiming.giveUp)
                    // Interrupted while the offer was in flight: withdraw it now.
                    return s.pub.interrupted ? cancelOffer(s, byUser: false) : []
                }
                if reply.status == .unreachable {
                    // The offer may have been applied: read the listing first, withdraw a live offer of ours, then retrieve.
                    // The slot is not dialled before a listing or a confirmed cancel says the offer is not live, or before
                    // `lostOfferHold` (34 s) after the offer was sent.
                    s.recovering = true
                    s.recoverCancel = false
                    s.recoverSeq = nextSeq()
                    s.deadline = s.recoverHard
                    return [.request(HandoffRequest(seq: s.recoverSeq, listing: true))]
                }
                return retrieve(s, st, .offerFailed, now: now)
            }
            if rseq == s.cancelSeq {
                s.cancelSeq = 0
                guard s.pub.phase == .offering else { return [] }
                let why: HandoffRetrieveReason = s.recoverCancel ? .offerFailed : (s.cancelByUser ? .cancelled : .noAnswer)
                switch reply.status {
                case .ok: return retrieve(s, st, why, now: now)
                // Claimed (or finished) meanwhile: the listing says what happened; keep following, bounded.
                case .conflict:
                    // Claimed (or finished) meanwhile: the handoff is live. The claimed phase starts NOW, with its one
                    // bounded wait; a later "claimed" listing does not restart it. Never cancel again; ask for the listing.
                    s.recovering = false
                    s.retryCancel = false
                    s.recoverRetryAt = nil
                    followClaimed(s, by: nil, now: now)
                    return [.request(HandoffRequest(seq: nextSeq(), refresh: true))]
                // Not cancelled (unknown or refused): the offer still runs; the user may try again.
                default:
                    // A user cancel not confirmed: the offer still runs; the user may try again, and the give-up follows.
                    if s.cancelByUser && !s.recovering {
                        s.pub.canCancel = true
                        s.deadline = max(s.giveUpAt ?? now, now.addingTimeInterval(1))
                        return []
                    }
                    // Not confirmed (unreachable): the offer may still live, or a claim made just before it expired. The
                    // cancel is sent again and the slot is not dialled before the blind bound (a 404 means it is gone).
                    if reply.status == .unreachable, now < s.recoverHard {
                        if !s.recovering { s.retryCancel = true }
                        s.recoverRetryAt = now.addingTimeInterval(HandoffTiming.recoverRetry)
                        s.deadline = min(s.recoverRetryAt!, s.recoverHard)
                        return []
                    }
                    return retrieve(s, st, why, now: now)
                }
            }
        }
        for t in incoming {
            if rseq != 0, rseq == t.completeSeq {
                t.completeSeq = 0
                if reply.status == .unreachable, t.completeTries < 2 {
                    t.completeTries += 1
                    t.completeSeq = nextSeq()
                    return [.request(HandoffRequest(seq: t.completeSeq, action: .complete, handoffID: t.pub.id))]
                }
                return []
            }
            guard rseq != 0, rseq == t.claimSeq else { continue }
            t.claimSeq = 0
            guard t.pub.phase == .claiming else { return [] }
            switch reply.status {
            case .ok:
                return takeOver(st, t, slot: reply.slot, now: now)
            case .conflict:
                // Lost the race: the next listing says why (taken elsewhere, cancelled, expired); bounded.
                t.conflicted = true
                t.deadline = now.addingTimeInterval(HandoffTiming.conflictWait)
            case .unreachable where t.claimTries < 2:
                // A won claim may repeat before its deadline (the gateway answers the same slot): retry once.
                t.claimTries += 1
                t.claimSeq = nextSeq()
                return [.request(HandoffRequest(seq: t.claimSeq, action: .claim, handoffID: t.pub.id))]
            default:
                lose(t, .failed, now: now)
            }
            return []
        }
        return []
    }

    /// The listing asked for after a lost offer reply (nil: it failed too). A live source handoff of this device on the
    /// call's account is withdrawn first (cancel; a 409 means another device claimed it and the claimed path follows) or
    /// followed when already claimed; otherwise the call is retrieved.
    public func listed(_ st: AppState, seq lseq: Int, list: [HandoffRecord]?, now: Date) -> [HandoffEffect] {
        guard let s = source, s.recovering, lseq == s.recoverSeq else { return [] }
        s.recoverSeq = 0
        guard let list else {
            // No listing: retry it until the offer's lifetime has surely passed.
            if now >= s.recoverHard { return retrieve(s, st, .offerFailed, now: now) }
            s.recoverRetryAt = now.addingTimeInterval(HandoffTiming.recoverRetry)
            s.deadline = min(s.recoverRetryAt!, s.recoverHard)
            return []
        }
        let live = list.first { $0.role == .source && $0.accountID == s.hosted && ($0.state == .offered || $0.state == .claimed) }
        switch live?.state {
        case .offered?:
            // Withdraw it and wait for a confirmed answer before dialling the slot.
            s.pub.handoffID = live!.id
            s.recoverCancel = true
            return cancelOffer(s, byUser: false)
        case .claimed?:
            s.pub.handoffID = live!.id
            s.recovering = false
            followClaimed(s, by: live!.claimedBy, now: now)
            return []
        default:
            return retrieve(s, st, .offerFailed, now: now)
        }
    }

    /// Another device claimed the call: the claimed phase, with exactly ONE bounded wait counted from the first evidence
    /// (a cancel answered 409, or the listing); later evidence only fills in who claimed it.
    private func followClaimed(_ s: SourceSession, by: HandoffDevice?, now: Date) {
        if let by { s.pub.claimedBy = by }
        s.pub.canCancel = false
        s.wasClaimed = true
        guard s.pub.phase != .claimed else { return }
        s.pub.phase = .claimed
        s.deadline = now.addingTimeInterval(HandoffTiming.claimedWait)
    }

    /// Places the takeover call to the won slot.
    private func takeOver(_ st: AppState, _ t: TargetSession, slot: String, now: Date) -> [HandoffEffect] {
        let release: [HandoffEffect] = [.request(HandoffRequest(seq: nextSeq(), action: .release, handoffID: t.pub.id))]
        let account = engineAccount(st, t.pub.profile)
        // Claim, one retry, the call setup and the empty-slot window end before the gateway's claim deadline; no budget: no call.
        let budget = min(HandoffTiming.takeoverSetupMax,
                         t.claimStartedAt.addingTimeInterval(HandoffTiming.claimDeadline - HandoffTiming.takeoverMargin - HandoffTiming.emptySlot)
                            .timeIntervalSince(now))
        guard let account, st.liveCalls.count < Engine.maxCalls, validHandoffSlot(slot), budget > 0 else {
            lose(t, .failed, now: now)
            return release
        }
        t.placeToken = nextSeq()
        t.pub.phase = .connecting
        t.pub.call = nil
        t.deadline = now.addingTimeInterval(budget)
        return [.place(HandoffPlacement(token: t.placeToken, account: account, dial: slot,
                                        party: PartyMemo.nameAddr(name: t.pub.callerName, number: t.pub.callerNumber) ?? PartyMemo.unknownParty))]
    }

    /// Follows the calls and the clock: the park transfer's outcome, the retrieve and takeover calls, the deadlines and the
    /// end of the lingering outcomes. Call it after every state change and at `nextDeadline()`.
    public func reconcile(_ st: AppState, now: Date) -> [HandoffEffect] {
        var out: [HandoffEffect] = []
        if let s = source { out += reconcileSource(s, st, now: now) }
        for t in incoming {
            switch t.pub.phase {
            case .connecting:
                guard let id = t.pub.call else {
                    // Still being placed: bounded by the takeover budget.
                    if let d = t.deadline, now >= d {
                        lose(t, .failed, now: now)
                        out.append(.request(HandoffRequest(seq: nextSeq(), action: .release, handoffID: t.pub.id)))
                    }
                    continue
                }
                let c = st.calls[id]
                if let c, c.state == .active {
                    // An empty slot is answered then ended at once: complete only once it stayed up 2 s.
                    let since = t.activeAt ?? (c.startTime ?? now)
                    t.activeAt = since
                    if now.timeIntervalSince(since) >= HandoffTiming.emptySlot {
                        t.pub.phase = .connected
                        t.doneAt = now
                        t.deadline = nil
                        t.completeTries = 1
                        t.completeSeq = nextSeq()
                        out.append(.request(HandoffRequest(seq: t.completeSeq, action: .complete, handoffID: t.pub.id)))
                    }
                } else if let c, c.isEnded {
                    lose(t, (t.activeAt != nil || c.startTime != nil) ? .callEnded : .failed, now: now)
                    out.append(.request(HandoffRequest(seq: nextSeq(), action: .release, handoffID: t.pub.id)))
                } else if now >= (t.deadline ?? now.addingTimeInterval(1)) {
                    // Not active in time (or the call never appeared in the state).
                    if c != nil { out.append(.hangUp(id)) }
                    lose(t, .failed, now: now)
                    out.append(.request(HandoffRequest(seq: nextSeq(), action: .release, handoffID: t.pub.id)))
                }
            case .claiming:
                if t.conflicted, now >= (t.deadline ?? now) { lose(t, .takenElsewhere, now: now) }
            case .connected, .lost:
                if now >= t.doneAt.addingTimeInterval(HandoffTiming.linger) { incoming.removeAll { $0 === t } }
            case .incoming:
                // The offer's lifetime ran out locally (no newer listing came): "no longer available".
                if let d = t.deadline, now >= d { lose(t, .expired, now: now) }
            }
        }
        return out
    }

    private func reconcileSource(_ s: SourceSession, _ st: AppState, now: Date) -> [HandoffEffect] {
        if !s.pub.phase.isFinal, !s.ringBack {
            // The provider's own parking timeout rings the parked party back here as an ordinary incoming call.
            s.ringBack = st.calls.values.contains { !s.knownCalls.contains($0.id) && $0.direction == .incoming && $0.accountID == s.account }
        }
        switch s.pub.phase {
        case .parking:
            guard !s.parkPending else { return [] }
            let c = st.calls[s.pub.call]
            switch c?.transfer?.phase {
            case .succeeded?:
                // Withdrawn (the app is being stopped in the background) before the offer went out: it is not sent at
                // all; the call is brought back at once (its CallKit call then keeps the app running).
                if s.pub.interrupted { return retrieve(s, st, .cancelled, now: now) }
                s.pub.phase = .offering
                s.offerSeq = nextSeq()
                s.offerSentAt = now
                s.giveUpAt = now.addingTimeInterval(HandoffTiming.giveUp)
                s.deadline = s.giveUpAt
                return [.request(HandoffRequest(seq: s.offerSeq, accountID: s.hosted, targets: s.pub.targets, slot: s.slot,
                                                offerName: s.callerName, offerNumber: s.callerNumber))]
            case .failed?:
                s.pub.phase = .failed; s.pub.failure = .transfer; s.doneAt = now
            case .outcomeUnknown?:
                return retrieve(s, st, .parkUnknown, now: now)
            default:
                if c == nil || c?.isEnded == true { s.pub.phase = .failed; s.pub.failure = .callEnded; s.doneAt = now }
            }
            return []
        case .offering, .claimed:
            if s.retryCancel {
                if now >= s.recoverHard { return retrieve(s, st, .noAnswer, now: now) }
                if let at = s.recoverRetryAt, now >= at, s.cancelSeq == 0 {
                    s.recoverRetryAt = nil
                    s.deadline = s.recoverHard
                    return cancelOffer(s, byUser: false)
                }
                return []
            }
            if s.recovering {
                if now >= s.recoverHard { return retrieve(s, st, .offerFailed, now: now) }
                if let at = s.recoverRetryAt, now >= at, s.recoverSeq == 0, s.cancelSeq == 0 {
                    s.recoverRetryAt = nil
                    s.deadline = s.recoverHard
                    if s.recoverCancel { return cancelOffer(s, byUser: false) }
                    s.recoverSeq = nextSeq()
                    return [.request(HandoffRequest(seq: s.recoverSeq, listing: true))]
                }
                return []
            }
            guard let d = s.deadline, now >= d else { return [] }
            if s.pub.phase == .offering, !s.pub.handoffID.isEmpty, s.cancelSeq == 0, s.offerSeq == 0, !s.wasClaimed {
                // Give up: withdraw the offer first (best effort) so no target claims a slot this device is about to call.
                s.deadline = nil
                return cancelOffer(s, byUser: false)
            }
            if s.cancelSeq == 0, s.offerSeq == 0, !s.recovering { return retrieve(s, st, .noAnswer, now: now) }
            return []
        case .retrieving:
            guard let id = s.pub.retrieveCall else {
                // Still being placed: bounded by the setup time (a call placed later is hung up by `placed`).
                if now >= s.retrieveAt.addingTimeInterval(HandoffTiming.callSetup) {
                    s.pub.phase = .failed; s.pub.failure = .retrieve; s.doneAt = now
                }
                return []
            }
            let c = st.calls[id]
            if let c, c.isEnded {
                let end = c.endTime ?? now
                if let start = c.startTime {
                    let short = end.timeIntervalSince(start) < HandoffTiming.emptySlot
                    // Neutral when the call may well be elsewhere: claimed by a device, rung back by the provider, or this
                    // app was stopped in the background meanwhile (it no longer knows what the gateway said).
                    if short && (s.wasClaimed || s.ringBack || s.pub.interrupted) { s.pub.phase = .failed; s.pub.failure = .takenOrEnded }
                    else if short { s.pub.phase = .failed; s.pub.failure = .remoteHungUp }
                    else { s.pub.phase = .retrieved }
                } else {
                    s.pub.phase = .failed; s.pub.failure = .retrieve
                }
                s.doneAt = now
            } else if let c, c.state == .active, let start = c.startTime {
                s.answeredAt = start
                if now.timeIntervalSince(start) >= HandoffTiming.emptySlot { s.pub.phase = .retrieved; s.doneAt = now }
            } else if now >= s.retrieveAt.addingTimeInterval(HandoffTiming.callSetup) {
                // Not answered in time (or the call never appeared in the state).
                s.pub.phase = .failed; s.pub.failure = .retrieve; s.doneAt = now
                if c != nil { return [.hangUp(id)] }
            }
            return []
        case .taken, .retrieved, .failed:
            if now >= s.doneAt.addingTimeInterval(HandoffTiming.linger) { source = nil }
            return []
        }
    }

    /// The caller name and number the offer shows on the targets, from a remote URI: the display name (none when there is
    /// only an address) and the user part of the address, both with Unicode Cc, Cf, Zl and Zp removed and cut to the
    /// gateway's 128 and 64 scalars.
    public static func partyOf(_ uri: String) -> (name: String, number: String) {
        let address = remotePartyAddress(uri)
        let number = address.split(separator: "@", maxSplits: 1, omittingEmptySubsequences: false).first.map(String.init) ?? ""
        let t = uri.trimmingCharacters(in: .whitespaces)
        var name = ""
        if let lt = t.firstIndex(of: "<"), lt > t.startIndex {
            name = t[..<lt].trimmingCharacters(in: CharacterSet(charactersIn: " \"\t"))
        }
        if name == address { name = "" }
        // Exactly the desktop and Android rule (and the gateway's): Cc, Cf, Zl and Zp removed, then cut at 128 / 64 Unicode
        // scalars (code points) with no ellipsis, so the three clients send the same bytes.
        return (HandoffWire.boundedText(name, max: 128), HandoffWire.boundedText(number, max: 64))
    }

    /// user@host of a remote URI, without the display name, scheme or parameters ("" when there is none).
    public static func remotePartyAddress(_ uri: String) -> String {
        let t = uri.trimmingCharacters(in: .whitespaces)
        var core = t
        if let lt = t.firstIndex(of: "<"), let gt = t.firstIndex(of: ">"), lt < gt { core = String(t[t.index(after: lt)..<gt]) }
        for scheme in ["sips:", "sip:", "tel:"] where core.lowercased().hasPrefix(scheme) {
            core = String(core.dropFirst(scheme.count))
            break
        }
        return core.split(separator: ";", maxSplits: 1, omittingEmptySubsequences: false).first.map(String.init) ?? ""
    }
}

/// A refusal as an `Error` (the `begin` result).
public struct HandoffRefusalError: Error, Sendable, Equatable {
    public let refusal: HandoffRefusal
    public init(_ r: HandoffRefusal) { refusal = r }
}
