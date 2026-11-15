import DringgKit
import Foundation

/// Account configuration minus the password. The store never retains secrets.
public struct AccountSummary: Sendable, Hashable {
    public var displayName: String?
    public var username: String
    public var domain: String
    public var authUsername: String?
    public var outboundProxy: String?
    public var transport: Transport
    public var srtp: SRTPMode
    public var registrationExpirySeconds: UInt32
    public var srtpAllowInsecureSignaling: Bool

    public init(_ c: AccountConfiguration) {
        displayName = c.displayName; username = c.username; domain = c.domain
        authUsername = c.authUsername; outboundProxy = c.outboundProxy
        transport = c.transport; srtp = c.srtp
        registrationExpirySeconds = c.registrationExpirySeconds
        srtpAllowInsecureSignaling = c.srtpAllowInsecureSignaling
    }
    /// "user@domain", or the display name when set. Sanitised (`AccountTitle`): it is shown in several places.
    public var title: String { AccountTitle.make(displayName: displayName, username: username, domain: domain) }
}

public struct AccountState: Sendable, Hashable, Identifiable {
    public let id: AccountID
    /// nil until `addAccount` returned (events may arrive earlier) or when the id is unknown to the app.
    public var config: AccountSummary?
    public var registration: RegistrationState = .none
    public var lastSIPStatus: Int32 = 0
    public var lastReason: String = ""
    public init(id: AccountID, config: AccountSummary? = nil) { self.id = id; self.config = config }
}

/// Progress of a blind transfer we started on a call, folded from `Event.callTransfer` by the reducer.
public struct TransferProgress: Sendable, Hashable {
    /// Forward-only (`progress` may repeat); `succeeded`, `failed` and `outcomeUnknown` are final. `outcomeUnknown` is set
    /// only by the reducer when the call ENDED while the transfer was in flight (the peer may still have completed it).
    public enum Phase: Int, Sendable, Hashable, Comparable {
        case requested = 1, accepted, progress, succeeded, failed, outcomeUnknown
        public static func < (l: Phase, r: Phase) -> Bool { l.rawValue < r.rawValue }
        init?(_ s: TransferState) {
            switch s {
            case .requested: self = .requested; case .accepted: self = .accepted; case .progress: self = .progress
            case .succeeded: self = .succeeded; case .failed: self = .failed
            case .none, .unknown: return nil
            }
        }
    }
    public var phase: Phase
    /// SIP status of the last event (0 = none yet, or no final status for a failure).
    public var sipStatus: Int32
    public var reason: String
    /// The user dismissed the failure / outcome-unknown message.
    public var failureDismissed = false
    public var isInProgress: Bool { phase < .succeeded }
    public init(phase: Phase, sipStatus: Int32 = 0, reason: String = "", failureDismissed: Bool = false) {
        self.phase = phase; self.sipStatus = sipStatus; self.reason = reason; self.failureDismissed = failureDismissed
    }
}

public struct CallInfo: Sendable, Hashable, Identifiable {
    public let id: CallID
    public var accountID: AccountID?
    public var direction: CallDirection
    public var remoteURI: String
    public var state: CallState
    public var mediaState: MediaState
    public var codec: String
    public var srtpActive: Bool
    /// Hold/mute as requested by the user through the store's intents (the core reports hold via `mediaState`).
    public var holdRequested: Bool
    public var muteRequested: Bool
    /// Set when the call first becomes ACTIVE.
    public var startTime: Date?
    public var endTime: Date?
    public var sipStatus: Int32
    public var reason: String
    /// Monotonic creation order, for stable listing.
    public var sequence: Int
    /// The user answered or declined this call (so its end is not a missed call). Set by the store's intents.
    public var userHandled: Bool = false
    /// The blind transfer started on this call, if any (nil = none was started).
    public var transfer: TransferProgress?
    /// The push gateway's call token of an incoming call (`Event.callState.pushToken`, ADR 0014), nil if none.
    public var pushToken: UUID? = nil

    public var presentationInput: CallPresentationInput {
        CallPresentationInput(state: state, media: mediaState, direction: direction, muted: muteRequested,
                              sipStatus: sipStatus, reason: reason, wasConnected: wasConnected,
                              transferred: transfer?.phase == .succeeded)
    }
    public var isEnded: Bool { state == .ended }
    public var wasConnected: Bool { startTime != nil }
    public var isLocallyHeld: Bool { mediaState == .localHold || holdRequested }
    /// Connected duration; frozen at `endTime` once ended.
    public func duration(at now: Date) -> TimeInterval? {
        guard let s = startTime else { return nil }
        return max(0, (endTime ?? now).timeIntervalSince(s))
    }
}

/// An incoming call that ended while it was ringing without the user answering or declining it.
public struct MissedCall: Sendable, Hashable, Identifiable {
    public let id: CallID
    public let accountID: AccountID?
    public let remoteURI: String
    public let time: Date
}

/// A saved account (non-secret settings) and its link to the running engine.
public struct AccountProfile: Sendable, Hashable, Identifiable {
    public var settings: StoredAccount
    /// nil while the account is not known to the engine (password required, engine error, engine not running).
    public var engineID: AccountID?
    /// The password was saved but the secret store has no usable item: the user must enter it again.
    public var passwordRequired: Bool
    /// Why the account could not be handed to the engine, if that failed.
    public var engineError: String?
    public var id: UUID { settings.id }
    public init(settings: StoredAccount, engineID: AccountID? = nil, passwordRequired: Bool = false, engineError: String? = nil) {
        self.settings = settings; self.engineID = engineID; self.passwordRequired = passwordRequired; self.engineError = engineError
    }
}

public enum EngineStatus: Sendable, Equatable {
    case starting
    case running
    case failed(PresentableError)
    case stopped
}

/// An error in a form the UI can show directly.
public struct PresentableError: Error, Sendable, Equatable, Identifiable {
    public let id: UUID
    public let title: String
    public let detail: String
    public let code: StatusCode?

    public init(id: UUID = UUID(), title: String, detail: String, code: StatusCode? = nil) {
        self.id = id; self.title = title; self.detail = detail; self.code = code
    }

    public static func == (l: PresentableError, r: PresentableError) -> Bool {
        l.title == r.title && l.detail == r.detail && l.code == r.code
    }

    /// "<action> failed", the action being a short verb phrase ("Place call") that is itself looked up in the catalog.
    static func failedTitle(_ action: String.LocalizationValue) -> String { L("\(L(action)) failed") }

    /// `action` is a short verb phrase ("Place call"). Never includes secrets: `DringgError.message` comes from the core.
    public init(_ error: Error, action: String.LocalizationValue) {
        if let e = error as? DringgError {
            let hint: String
            switch e.code {
            case .invalidArgument: hint = L("The value was rejected.")
            case .invalidState: hint = L("The phone engine is not in a state that allows this.")
            case .notFound: hint = L("The account or call no longer exists.")
            case .alreadyExists: hint = L("Another phone engine is already running.")
            case .sip: hint = L("The SIP request failed.")
            case .media: hint = L("Audio setup failed.")
            default: hint = L("The phone engine reported an error.")
            }
            self.init(title: Self.failedTitle(action), detail: e.message.isEmpty ? hint : "\(hint) \(e.message)", code: e.code)
        } else {
            self.init(title: Self.failedTitle(action), detail: String(describing: error))
        }
    }
}

/// State of the sound device as the core last reported it (`Event.audioState`). `closed` and "never reported" are both
/// `idle`; what the user sees is derived with the live calls (`AudioNotice`), so a stale `failed` never shows without a call.
public enum AudioStatus: Sendable, Equatable {
    case idle
    case opening
    case open
    case failed(reason: String)
    /// `AudioSessionMode.appControlled` only: a call needs the device but the app's audio session is not active yet.
    case waitingForSession
}

/// Everything the views read. Pure value type: `reduce` and the user-flag helpers are the only writers.
public struct AppState: Sendable, Equatable {
    public var accounts: [AccountID: AccountState] = [:]
    public var calls: [CallID: CallInfo] = [:]
    public var engine: EngineStatus = .starting
    public var lastError: PresentableError?
    /// Whether the Mac has a usable network path (set by `NetworkMonitor`; `.online` until a path report says otherwise).
    public internal(set) var network: NetworkStatus = .online
    /// Saved accounts in creation order (MAC-004). Never holds passwords.
    public var profiles: [AccountProfile] = []
    /// Missed incoming calls not yet seen by the user (dock badge). Capped; cleared when the Calls tab is viewed.
    public var missedCalls: [MissedCall] = []
    /// Accounts removed by the user; late registration events for them are ignored.
    var removedAccounts: Set<AccountID> = []
    var nextSequence = 0
    /// The call connected to the sound device (the core's "focused" call, see "Multiple calls and audio focus" in
    /// dringg.h), derived by `reduce` from the media events: a call takes the focus when its media becomes ACTIVE
    /// from nothing or from local hold (answer, resume, a dialled call's early media or answer). It is cleared when that
    /// call ends and never moves to another call by itself (the core resumes nothing).
    public internal(set) var audioFocus: CallID?
    /// The sound device as the core last reported it; see `AudioNotice` for what is shown.
    public internal(set) var audio: AudioStatus = .idle
    /// Bumped by `Event.audioDevicesChanged`; the audio device model reloads its list when it changes.
    public internal(set) var audioDevicesRevision = 0
    /// Bumped by `Event.historyChanged`; the history model re-reads the pages it shows when it changes.
    public internal(set) var historyRevision = 0
    public static let missedCallLimit = 99
    /// Ids of ended or dismissed calls, oldest first, capped at `retiredCallLimit`: late events for them are ignored.
    public internal(set) var retiredCalls: [CallID] = []
    public static let retiredCallLimit = 256
    public init() {}

    /// Accounts in id order (ids are assigned increasingly by the core).
    public var accountList: [AccountState] { accounts.values.sorted { $0.id.rawValue < $1.id.rawValue } }
    /// Profiles that can place calls right now: known to the engine and registered.
    public var dialableProfiles: [AccountProfile] {
        profiles.filter { p in p.engineID.flatMap { accounts[$0]?.registration } == .registered }
    }
    public func registration(of profile: AccountProfile) -> AccountState? { profile.engineID.flatMap { accounts[$0] } }
    /// Calls in creation order.
    public var callList: [CallInfo] { calls.values.sorted { $0.sequence < $1.sequence } }

    /// Calls that are not ended (they count against the core's limit of `Engine.maxCalls`).
    public var liveCalls: [CallInfo] { callList.filter { !$0.isEnded } }
    public var canPlaceCall: Bool { liveCalls.count < Engine.maxCalls }

    /// The call currently chosen as audio focus, if it is still live. It may be on hold (the user held it).
    public var audioFocusCall: CallInfo? {
        guard let id = audioFocus, let c = calls[id], !c.isEnded else { return nil }
        return c
    }
    /// True when this call is the focused call AND its media flows: it is what the speaker and microphone are connected to.
    public func isOnSpeaker(_ c: CallInfo) -> Bool {
        audioFocus == c.id && c.state == .active && c.mediaState == .active
    }
    /// True when some live call is connected to the sound device.
    public var hasCallOnSpeaker: Bool { audioFocusCall.map(isOnSpeaker) ?? false }

    /// The call the UI should concentrate on: an incoming call first, then the call on the speaker, then a live call that
    /// is not held, then any other live call (oldest first); if all calls ended, the most recently ended one.
    public var focusedCall: CallInfo? {
        let live = liveCalls
        if let c = live.first(where: { $0.state == .incoming }) { return c }
        if let c = audioFocusCall, isOnSpeaker(c) { return c }
        if let c = live.first(where: { $0.state == .active && !$0.isLocallyHeld && $0.mediaState != .remoteHold }) { return c }
        if let c = live.first { return c }
        return callList.last
    }
}
