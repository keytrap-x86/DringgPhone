import CDringg
import Foundation

private func invalidArgument(_ message: String) -> DringgError {
    DringgError(rawStatus: Int32(DG_ERR_INVALID_ARG.rawValue), code: .invalidArgument, message: message)
}

/// Writes `value` into a fixed-size C char array (a Swift tuple). Never truncates and never
/// overflows: a value that does not fit with its NUL terminator, or contains a NUL, throws
/// `.invalidArgument`. The rest of the array is zeroed.
func setFixedUTF8<T>(_ field: inout T, _ value: String, name: String) throws {
    let capacity = MemoryLayout<T>.size
    let utf8 = Array(value.utf8)
    guard utf8.count < capacity else {
        throw invalidArgument("\(name) is too long: \(utf8.count) bytes, at most \(capacity - 1) fit")
    }
    guard !utf8.contains(0) else { throw invalidArgument("\(name) contains a NUL character") }
    withUnsafeMutableBytes(of: &field) { buf in
        buf.initializeMemory(as: UInt8.self, repeating: 0)
        for (i, b) in utf8.enumerated() { buf[i] = b }
    }
}

/// Bounded, UTF-8-repairing read of a fixed-size C char array.
func getFixedUTF8<T>(_ field: T) -> String {
    var f = field
    return withUnsafeBytes(of: &f) { decodeFixedUTF8($0) }
}

func nonEmpty(_ s: String) -> String? { s.isEmpty ? nil : s }

/// Stored, non-secret settings of an account (`dg_saved_account`). There is deliberately no
/// password. Saving never creates a live account: at launch the app reads these, fetches the
/// password from its secure store and calls `Engine.addAccount` with `AccountConfiguration.uuid`
/// set to `uuid`.
public struct SavedAccount: Sendable, Hashable, Identifiable {
    /// `nil` when saving a new account (the core generates one); always set on values read back.
    public var uuid: UUID?
    public var displayName: String?
    public var username: String
    /// "host[:port]".
    public var domain: String
    /// `nil` => `username`.
    public var authUsername: String?
    public var outboundProxy: String?
    public var transport: Transport = .udp
    public var srtp: SRTPMode = .disabled
    public var srtpAllowInsecureSignaling = false
    /// Seconds; 0 => 300 when the account is added; at most 86400.
    public var registrationExpiry: UInt32 = 0
    /// The app's own "use this account" flag; the core does not act on it.
    public var enabled = true
    /// List order: ascending, ties by creation time.
    public var sortOrder: Int32 = 0
    /// Output only (ignored when saving).
    public internal(set) var createdAt: Date?
    /// Output only (ignored when saving).
    public internal(set) var updatedAt: Date?

    public var id: UUID? { uuid }

    public init(uuid: UUID? = nil, displayName: String? = nil, username: String, domain: String,
                authUsername: String? = nil, outboundProxy: String? = nil, transport: Transport = .udp,
                srtp: SRTPMode = .disabled, srtpAllowInsecureSignaling: Bool = false,
                registrationExpiry: UInt32 = 0, enabled: Bool = true, sortOrder: Int32 = 0) {
        self.uuid = uuid; self.displayName = displayName; self.username = username; self.domain = domain
        self.authUsername = authUsername; self.outboundProxy = outboundProxy; self.transport = transport
        self.srtp = srtp; self.srtpAllowInsecureSignaling = srtpAllowInsecureSignaling
        self.registrationExpiry = registrationExpiry; self.enabled = enabled; self.sortOrder = sortOrder
    }

    /// Fills the C struct; throws `.invalidArgument` if a string does not fit its field.
    func toC() throws -> dg_saved_account {
        var c = dg_saved_account()
        c.struct_size = UInt32(MemoryLayout<dg_saved_account>.size)
        c.transport = transport.rawValue
        c.srtp = srtp.rawValue
        c.srtp_allow_insecure_signaling = srtpAllowInsecureSignaling ? 1 : 0
        c.reg_expiry_sec = registrationExpiry
        c.enabled = enabled ? 1 : 0
        c.sort_order = sortOrder
        try setFixedUTF8(&c.uuid, uuid?.uuidString.lowercased() ?? "", name: "uuid")
        try setFixedUTF8(&c.display_name, displayName ?? "", name: "displayName")
        try setFixedUTF8(&c.username, username, name: "username")
        try setFixedUTF8(&c.domain, domain, name: "domain")
        try setFixedUTF8(&c.auth_username, authUsername ?? "", name: "authUsername")
        try setFixedUTF8(&c.outbound_proxy, outboundProxy ?? "", name: "outboundProxy")
        return c
    }

    init(_ c: dg_saved_account) {
        self.init(uuid: UUID(uuidString: getFixedUTF8(c.uuid)),
                  displayName: nonEmpty(getFixedUTF8(c.display_name)),
                  username: getFixedUTF8(c.username), domain: getFixedUTF8(c.domain),
                  authUsername: nonEmpty(getFixedUTF8(c.auth_username)),
                  outboundProxy: nonEmpty(getFixedUTF8(c.outbound_proxy)),
                  transport: Transport(raw: c.transport), srtp: SRTPMode(raw: c.srtp),
                  srtpAllowInsecureSignaling: c.srtp_allow_insecure_signaling != 0,
                  registrationExpiry: c.reg_expiry_sec, enabled: c.enabled != 0, sortOrder: c.sort_order)
        createdAt = Date(timeIntervalSince1970: TimeInterval(c.created_at) / 1000)
        updatedAt = Date(timeIntervalSince1970: TimeInterval(c.updated_at) / 1000)
    }
}

/// One row of the call history (`dg_history_entry`), recorded by the core when a call ends.
public struct HistoryEntry: Sendable, Hashable, Identifiable {
    /// Row id: increasing, never reused; use with `Engine.deleteHistoryEntry(id:)`.
    public let id: Int64
    public let direction: CallDirection
    /// The call became ACTIVE (a conversation took place).
    public let answered: Bool
    /// An incoming call that was never answered and that the user did not decline. The core infers
    /// "declined" from an end status of 480, 486, 600 or 603; any other end status counts as missed.
    public let missed: Bool
    public let srtp: Bool
    /// Last SIP status of the call, 0 if none.
    public let endSIPStatus: Int32
    public let startedAt: Date?
    public let answeredAt: Date?
    public let endedAt: Date?
    /// Talk time (ACTIVE to ended); 0 if never answered.
    public let duration: TimeInterval
    public let remoteURI: String
    public let remoteDisplay: String
    public let accountUUID: UUID?
    /// "user@domain" of the live account at call time.
    public let accountLabel: String
    public let endReason: String
    /// Last negotiated codec, "" if none, e.g. "opus/48000".
    public let codec: String
    /// Local call recording status (`dg_recording_state`), `.none` when unrecorded.
    public let recordingStatus: RecordingState
    /// Recorded WAV duration in seconds; 0 when unrecorded.
    public let recordingDuration: TimeInterval
    /// Absolute path to the local WAV recording on disk; "" when unrecorded.
    public let recordingPath: String

    public init(id: Int64, direction: CallDirection, answered: Bool, missed: Bool, srtp: Bool,
                endSIPStatus: Int32, startedAt: Date?, answeredAt: Date?, endedAt: Date?,
                duration: TimeInterval, remoteURI: String, remoteDisplay: String, accountUUID: UUID?,
                accountLabel: String, endReason: String, codec: String,
                recordingStatus: RecordingState = .none, recordingDuration: TimeInterval = 0,
                recordingPath: String = "") {
        self.id = id; self.direction = direction; self.answered = answered; self.missed = missed
        self.srtp = srtp; self.endSIPStatus = endSIPStatus; self.startedAt = startedAt
        self.answeredAt = answeredAt; self.endedAt = endedAt; self.duration = duration
        self.remoteURI = remoteURI; self.remoteDisplay = remoteDisplay; self.accountUUID = accountUUID
        self.accountLabel = accountLabel; self.endReason = endReason; self.codec = codec
        self.recordingStatus = recordingStatus; self.recordingDuration = recordingDuration
        self.recordingPath = recordingPath
    }

    init(_ c: dg_history_entry) {
        func date(_ ms: Int64) -> Date? { ms > 0 ? Date(timeIntervalSince1970: TimeInterval(ms) / 1000) : nil }
        self.init(id: c.id, direction: CallDirection(raw: c.direction), answered: c.answered != 0,
                  missed: c.missed != 0, srtp: c.srtp != 0, endSIPStatus: c.end_sip_status,
                  startedAt: date(c.started_at), answeredAt: date(c.answered_at), endedAt: date(c.ended_at),
                  duration: TimeInterval(c.duration_ms) / 1000,
                  remoteURI: getFixedUTF8(c.remote_uri), remoteDisplay: getFixedUTF8(c.remote_display),
                  accountUUID: UUID(uuidString: getFixedUTF8(c.account_uuid)),
                  accountLabel: getFixedUTF8(c.account_label), endReason: getFixedUTF8(c.end_reason),
                  codec: getFixedUTF8(c.codec),
                  recordingStatus: RecordingState(raw: c.recording_status),
                  recordingDuration: TimeInterval(max(0, c.recording_duration_ms)) / 1000,
                  recordingPath: getFixedUTF8(c.recording_path))
    }
}
