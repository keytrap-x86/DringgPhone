import CDringg

/// Declares an ABI enum mirror that tolerates values from a newer core.
/// Cases are written out per type; `rawValue` round-trips unknown values.

public enum Transport: Sendable, Hashable {
    case udp, tcp, tls, unknown(Int32)
    init(raw: Int32) {
        switch raw { case 0: self = .udp; case 1: self = .tcp; case 2: self = .tls; default: self = .unknown(raw) }
    }
    public var rawValue: Int32 {
        switch self { case .udp: 0; case .tcp: 1; case .tls: 2; case .unknown(let v): v }
    }
}

public enum SRTPMode: Sendable, Hashable {
    case disabled, optional, mandatory, unknown(Int32)
    init(raw: Int32) {
        switch raw { case 0: self = .disabled; case 1: self = .optional; case 2: self = .mandatory; default: self = .unknown(raw) }
    }
    public var rawValue: Int32 {
        switch self { case .disabled: 0; case .optional: 1; case .mandatory: 2; case .unknown(let v): v }
    }
}

public enum RegistrationState: Sendable, Hashable {
    case none, inProgress, registered, failed, unknown(Int32)
    init(raw: Int32) {
        switch raw {
        case 0: self = .none; case 1: self = .inProgress; case 2: self = .registered; case 3: self = .failed
        default: self = .unknown(raw)
        }
    }
}

public enum CallState: Sendable, Hashable {
    case idle, dialing, incoming, ringing, connecting, active, ended, unknown(Int32)
    init(raw: Int32) {
        switch raw {
        case 0: self = .idle; case 1: self = .dialing; case 2: self = .incoming; case 3: self = .ringing
        case 4: self = .connecting; case 5: self = .active; case 6: self = .ended
        default: self = .unknown(raw)
        }
    }
}

public enum CallDirection: Sendable, Hashable {
    case outgoing, incoming, unknown(Int32)
    init(raw: Int32) {
        switch raw { case 0: self = .outgoing; case 1: self = .incoming; default: self = .unknown(raw) }
    }
}

public enum MediaState: Sendable, Hashable {
    case none, active, localHold, remoteHold, error, unknown(Int32)
    init(raw: Int32) {
        switch raw {
        case 0: self = .none; case 1: self = .active; case 2: self = .localHold; case 3: self = .remoteHold
        case 4: self = .error
        default: self = .unknown(raw)
        }
    }
}

public enum LogLevel: Sendable, Hashable {
    case error, warn, info, debug, trace, unknown(Int32)
    init(raw: Int32) {
        switch raw {
        case 1: self = .error; case 2: self = .warn; case 3: self = .info; case 4: self = .debug; case 5: self = .trace
        default: self = .unknown(raw)
        }
    }
    public var rawValue: Int32 {
        switch self {
        case .error: 1; case .warn: 2; case .info: 3; case .debug: 4; case .trace: 5; case .unknown(let v): v
        }
    }
}

public struct AccountID: Sendable, Hashable { public let rawValue: Int32; public init(rawValue: Int32) { self.rawValue = rawValue } }
public struct CallID: Sendable, Hashable { public let rawValue: Int32; public init(rawValue: Int32) { self.rawValue = rawValue } }

/// Status codes of the C ABI (`dg_status`).
public enum StatusCode: Sendable, Hashable {
    case invalidArgument, invalidState, notFound, alreadyExists, abiMismatch, sip, media, storage, limit, `internal`
    case unknown(Int32)
    init(raw: Int32) {
        switch raw {
        case 1: self = .invalidArgument; case 2: self = .invalidState; case 3: self = .notFound
        case 4: self = .alreadyExists; case 5: self = .abiMismatch; case 6: self = .sip; case 7: self = .media
        case 8: self = .storage; case 9: self = .limit; case 100: self = .internal
        default: self = .unknown(raw)
        }
    }
}

/// A failed core call. `message` is `dg_last_error_message()` captured on the
/// calling thread immediately after the failing call.
public struct DringgError: Error, Sendable, CustomStringConvertible {
    public let rawStatus: Int32
    public let code: StatusCode
    public let message: String
    public var description: String { "DringgError(\(rawStatus), \(message))" }
}

public struct EngineConfiguration: Sendable {
    public var userAgent: String?
    public var logLevel: LogLevel = .info
    public var udpPort: UInt16 = 0
    public var tcpPort: UInt16 = 0
    public var tlsPort: UInt16 = 0
    public var enableTLS = false
    public var tlsCAFile: String?
    public var stunServer: String?
    public var nullAudio = false
    /// Disables TLS verification for ALL TLS connections of the engine.
    public var tlsInsecureSkipVerify = false
    public init() {}
}

public struct AccountConfiguration: Sendable {
    public var displayName: String?
    public var username: String
    public var domain: String
    public var authUsername: String?
    public var password: String?
    public var outboundProxy: String?
    public var transport: Transport = .udp
    public var srtp: SRTPMode = .disabled
    public var registrationExpirySeconds: UInt32 = 0
    public var registerOnAdd = true
    /// SDES keys travel in clear over non-TLS signalling when true. Leave false.
    public var srtpAllowInsecureSignaling = false
    public init(username: String, domain: String) {
        self.username = username
        self.domain = domain
    }
}

public struct CallStatistics: Sendable, Hashable {
    public let durationMs: UInt32
    public let rxPackets: UInt64
    public let txPackets: UInt64
    public let rxLost: UInt64
    public let rxJitterMicroseconds: UInt32
    public let rttMicroseconds: UInt32
}

public enum Event: Sendable {
    case registration(accountID: AccountID, state: RegistrationState, sipStatus: Int32, reason: String)
    case callState(callID: CallID, accountID: AccountID, state: CallState, direction: CallDirection,
                   remoteURI: String, sipStatus: Int32, reason: String)
    case callMedia(callID: CallID, state: MediaState, srtpActive: Bool, codec: String)
    case dtmf(callID: CallID, digit: Character)
    /// Event type from a newer core.
    case unknown(type: Int32)
}
