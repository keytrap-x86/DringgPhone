import CDringg
import Foundation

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

/// Trust anchors for TLS server verification (`dg_tls_trust`).
public enum TLSTrustMode: Sendable, Hashable {
    /// The operating system's trust store (macOS, Linux), plus `tlsCAFile` if given.
    /// Not implemented on iOS, Windows, Android: engine creation fails there.
    case system
    /// Only the certificates of `tlsCAFile` (required).
    case fileOnly
    /// Value from a newer core; passed through unchanged.
    case unknown(Int32)
    init(raw: Int32) {
        switch raw { case 0: self = .system; case 1: self = .fileOnly; default: self = .unknown(raw) }
    }
    public var rawValue: Int32 {
        switch self { case .system: 0; case .fileOnly: 1; case .unknown(let v): v }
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

/// Progress of a blind transfer started with `Engine.transfer(_:to:)` (`dg_transfer_state`).
/// Per transfer the states only move forward; `.progress` may repeat.
public enum TransferState: Sendable, Hashable {
    /// Not a transfer event; also what an event from an older core without the field decodes to.
    case none
    /// REFER sent (sipStatus 0).
    case requested
    /// REFER answered 2xx (usually 202). Skipped if a NOTIFY overtakes the REFER response.
    case accepted
    /// NOTIFY with a 1xx sipfrag (sipStatus 100, 180, ...).
    case progress
    /// NOTIFY with a 2xx sipfrag: the transferee reached the target. Our leg is ended by the core.
    case succeeded
    /// sipStatus is the final status (>= 300), or 0 when no final status arrived or our call ended
    /// first (`reason` says which). The call is unchanged; a new transfer may be tried.
    case failed
    case unknown(Int32)
    init(raw: Int32) {
        switch raw {
        case 0: self = .none; case 1: self = .requested; case 2: self = .accepted; case 3: self = .progress
        case 4: self = .succeeded; case 5: self = .failed
        default: self = .unknown(raw)
        }
    }
}

/// State of the sound device (`dg_audio_state`), reported by `Event.audioState`.
public enum AudioState: Sendable, Hashable {
    /// Not an audio state event; also what an event from an older core without the field decodes to.
    case none
    /// The core started opening the sound device (off the engine thread).
    case opening
    /// The device is open and carries the focused call's audio.
    case open
    /// The open failed (the event's reason says why); calls go on without audio.
    case failed
    /// The device was closed: no call needs it any more.
    case closed
    /// `AudioSessionMode.appControlled` only: a call needs the device but the app has not activated
    /// its audio session (or has deactivated it); nothing is opened and calls run without local
    /// audio. Not a failure: call `Engine.setAudioSessionActive(_:)` from CallKit's didActivate.
    case waitingForSession
    /// A state from a newer core.
    case unknown(Int32)
    init(raw: Int32) {
        switch raw {
        case 0: self = .none; case 1: self = .opening; case 2: self = .open; case 3: self = .failed
        case 4: self = .closed; case 5: self = .waitingForSession
        default: self = .unknown(raw)
        }
    }
}

/// Local call recording state (`dg_recording_state`), reported by `Event.callRecording` and `HistoryEntry.recordingStatus`.
public enum RecordingState: Sendable, Hashable {
    case none
    case active
    case stopped
    case failed
    case unknown(Int32)
    init(raw: Int32) {
        switch raw {
        case 0: self = .none; case 1: self = .active; case 2: self = .stopped; case 3: self = .failed
        default: self = .unknown(raw)
        }
    }
    public var rawValue: Int32 {
        switch self {
        case .none: 0; case .active: 1; case .stopped: 2; case .failed: 3; case .unknown(let v): v
        }
    }
}

/// Who decides when the sound device may be opened (`dg_audio_session_mode`).
public enum AudioSessionMode: Sendable, Hashable {
    /// The core opens the device as soon as a call needs it (desktop behaviour; default).
    case automatic
    /// iOS + CallKit: the core opens the device only while the app has declared its audio session
    /// active with `Engine.setAudioSessionActive(_:)`. Ignored with `nullAudio`.
    case appControlled
    var raw: Int32 {
        switch self {
        case .automatic: Int32(DG_AUDIO_SESSION_AUTOMATIC.rawValue)
        case .appControlled: Int32(DG_AUDIO_SESSION_APP_CONTROLLED.rawValue)
        }
    }
}

public struct AccountID: Sendable, Hashable { public let rawValue: Int32; public init(rawValue: Int32) { self.rawValue = rawValue } }
public struct CallID: Sendable, Hashable { public let rawValue: Int32; public init(rawValue: Int32) { self.rawValue = rawValue } }

/// A SIP presence subscription. IDs are not reused during an engine's lifetime.
public struct PresenceID: Sendable, Hashable { public let rawValue: Int32; public init(rawValue: Int32) { self.rawValue = rawValue } }

/// Status reported by a remote SIP presence NOTIFY, never inferred from local registration.
public enum PresenceState: Sendable, Hashable {
    case unknown, available, busy, away, offline, ringing, inCall, unrecognized(Int32)
    init(raw: Int32) {
        switch raw {
        case 0: self = .unknown
        case 1: self = .available
        case 2: self = .busy
        case 3: self = .away
        case 4: self = .offline
        case 5: self = .ringing
        case 6: self = .inCall
        default: self = .unrecognized(raw)
        }
    }
    public var rawValue: Int32 {
        switch self {
        case .unknown: 0
        case .available: 1
        case .busy: 2
        case .away: 3
        case .offline: 4
        case .ringing: 5
        case .inCall: 6
        case .unrecognized(let value): value
        }
    }
}

public struct PresenceUpdate: Sendable, Hashable {
    public let id: PresenceID
    public let accountID: AccountID
    public let remoteURI: String
    public let state: PresenceState
    public let sipStatus: Int32
    public let reason: String
    public init(id: PresenceID, accountID: AccountID, remoteURI: String, state: PresenceState, sipStatus: Int32 = 0, reason: String = "") {
        self.id = id; self.accountID = accountID; self.remoteURI = remoteURI; self.state = state
        self.sipStatus = sipStatus; self.reason = reason
    }
}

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
    public init(rawStatus: Int32, code: StatusCode, message: String) {
        self.rawStatus = rawStatus
        self.code = code
        self.message = message
    }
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
    /// Who decides when the sound device is opened. On iOS create the engine with
    /// `.appControlled` and drive the session from CallKit (see `Engine.setAudioSessionActive(_:)`);
    /// every other platform keeps `.automatic`. Ignored with `nullAudio`.
    public var audioSessionMode: AudioSessionMode = .automatic
    /// Disables TLS verification for ALL TLS connections of the engine.
    /// WARNING: disables TLS certificate verification (chain and host name) for ALL TLS
    /// connections of the engine, making them open to man-in-the-middle attacks.
    /// Debugging only; apps must surface this state prominently. Default false.
    public var tlsInsecureSkipVerify = false
    /// Trust anchors for TLS server verification (only used when `enableTLS` and verification is on).
    public var tlsTrustMode: TLSTrustMode = .system
    /// DNS servers for the SIP resolver: 1...4 IP literals with optional port
    /// ("192.0.2.53", "[2001:db8::53]:5353"). Empty => the core reads the system resolvers
    /// itself where it can (macOS, Linux). iOS, Android and Windows must pass them explicitly.
    /// Invalid entries make `Engine.init` throw `.invalidArgument` (message mentions `dns_servers`).
    public var dnsServers: [String] = []
    /// Path of the SQLite database for saved accounts and call history (non-secret data only).
    /// `nil` or empty disables persistence: nothing is recorded and every saved-account and history
    /// method throws `.invalidState`. The directory must exist and be writable; the file is created
    /// with mode 0600. A corrupt file, or one with a newer schema, makes `Engine.init` throw
    /// `.storage` and is never modified. iOS apps must pass a path inside their app container
    /// (e.g. Application Support); use a path only one engine/process opens at a time.
    public var databasePath: String?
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
    /// Links the live account to its saved settings (`SavedAccount.uuid`). Only used to label call
    /// history rows; the core does not look it up. Any other syntax is impossible with `UUID`.
    public var uuid: UUID?
    /// RFC 8599 push parameters for the push gateway (ADR 0014): added to the Contact URI of every
    /// REGISTER of this account (`dg_account_config.push_*`). `nil` => none. The core validates them
    /// strictly (`.invalidArgument` otherwise); to change the token, remove and re-add the account.
    public var push: PushParameters?
    public init(username: String, domain: String) {
        self.username = username
        self.domain = domain
    }
}

/// RFC 8599 push parameters of an account (`pn-provider`, `pn-param`, `pn-prid`).
public struct PushParameters: Sendable, Hashable {
    /// `pn-provider`: 1...32 characters [A-Za-z0-9-], e.g. "apns".
    public var provider: String
    /// `pn-param` (optional): <= 255 characters [A-Za-z0-9._-]; APNs VoIP: "<TeamID>.<bundle id>.voip".
    public var param: String?
    /// `pn-prid`: 1...512 characters [A-Za-z0-9._:~-]; APNs: the device token in hex.
    public var prid: String
    public init(provider: String, param: String?, prid: String) {
        self.provider = provider
        self.param = param
        self.prid = prid
    }
    /// APNs VoIP parameters: `pn-provider=apns`, `pn-param=<teamID>.<bundleID>.voip`, `pn-prid=<hex token>`.
    public static func apnsVoIP(teamID: String, bundleID: String, deviceToken: Data) -> PushParameters {
        PushParameters(provider: "apns", param: "\(teamID).\(bundleID).voip",
                       prid: deviceToken.map { String(format: "%02x", $0) }.joined())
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
    /// `pushToken`: the push gateway's call token of an incoming call (the INVITE's
    /// `X-Dringg-Call-Token`, ADR 0014), nil if none or from an older core. iOS uses it as the CallKit UUID.
    case callState(callID: CallID, accountID: AccountID, state: CallState, direction: CallDirection,
                   remoteURI: String, sipStatus: Int32, reason: String, pushToken: UUID? = nil)
    case callMedia(callID: CallID, state: MediaState, srtpActive: Bool, codec: String)
    case dtmf(callID: CallID, digit: Character)
    /// The audio device list or the effective devices changed; re-read `Engine.audioDevices()`
    /// (device ids from before this event must not be reused).
    case audioDevicesChanged
    /// Progress of a transfer we initiated with `Engine.transfer(_:to:)`; see `TransferState`.
    case callTransfer(accountID: AccountID, callID: CallID, state: TransferState, sipStatus: Int32, reason: String)
    /// The sound device changed state (`AudioState`); `reason` says why for `.failed`, else nil.
    /// Never sent with `nullAudio`. A call carries on without audio while the device is not open.
    case audioState(state: AudioState, reason: String?)
    /// Call history rows were added or deleted (a call ended, delete/clear, retention pruning);
    /// re-read the pages you display.
    case historyChanged
    /// Initial, remote NOTIFY, or terminal status for a presence subscription. Termination is `.unknown`.
    case presence(PresenceUpdate)
    /// Local WAV call recording state transition (`dg_recording_state`).
    case callRecording(accountID: AccountID, callID: CallID, state: RecordingState, durationMs: UInt32, path: String, reason: String)
    /// Event type from a newer core.
    case unknown(type: Int32)
}


/// Choice of audio device for capture or playback.
public enum AudioDeviceSelection: Sendable, Hashable {
    /// Follow the system default (re-evaluated on refresh).
    case systemDefault
    /// A device id from `Engine.audioDevices()`; valid only until the next
    /// `Event.audioDevicesChanged`.
    case device(Int32)
    init(raw: Int32) { self = raw == Int32(DG_AUDIO_DEVICE_DEFAULT) ? .systemDefault : .device(raw) }
    var raw: Int32 {
        switch self { case .systemDefault: Int32(DG_AUDIO_DEVICE_DEFAULT); case .device(let v): v }
    }
}

/// An audio device of the core's cached list.
public struct AudioDevice: Sendable, Hashable, Identifiable {
    /// Index into the list; stable only until the next `Event.audioDevicesChanged`.
    public let id: Int32
    public let name: String
    public let driver: String
    public let inputChannels: Int32
    public let outputChannels: Int32
    public let isDefaultInput: Bool
    public let isDefaultOutput: Bool

    public init(id: Int32, name: String, driver: String, inputChannels: Int32, outputChannels: Int32,
                isDefaultInput: Bool, isDefaultOutput: Bool) {
        self.id = id; self.name = name; self.driver = driver
        self.inputChannels = inputChannels; self.outputChannels = outputChannels
        self.isDefaultInput = isDefaultInput; self.isDefaultOutput = isDefaultOutput
    }

    init(_ c: dg_audio_device) {
        var c = c
        self.init(id: c.id,
                  name: withUnsafeBytes(of: &c.name) { decodeFixedUTF8($0) },
                  driver: withUnsafeBytes(of: &c.driver) { decodeFixedUTF8($0) },
                  inputChannels: c.input_channels, outputChannels: c.output_channels,
                  isDefaultInput: c.is_default_input != 0, isDefaultOutput: c.is_default_output != 0)
    }
}

/// Decodes a fixed-size C char array: stops at the first NUL or at the end of the
/// buffer (never reads past it); invalid UTF-8 is repaired with U+FFFD.
func decodeFixedUTF8(_ bytes: UnsafeRawBufferPointer) -> String {
    let n = bytes.firstIndex(of: 0) ?? bytes.count
    return String(decoding: UnsafeRawBufferPointer(rebasing: bytes[..<n]), as: UTF8.self)
}
