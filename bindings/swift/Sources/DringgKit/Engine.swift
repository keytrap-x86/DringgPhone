// Lifetime model
// ==============
// * All C-facing state lives in `Core`, a separate heap object. The C callbacks
//   receive `Unmanaged<Core>` as user_data (retained once at create, released
//   exactly once AFTER dg_engine_destroy returns, per native-interop.md). They
//   never reference `Engine`, so dropping the last `Engine` reference can never
//   be triggered from (or race with) a callback.
// * `Engine.shutdown()` is the supported way to stop: it destroys the engine
//   once (idempotent), releases user_data, then finishes `events`.
// * `Engine.deinit` without shutdown() destroys on a freshly spawned thread,
//   because dg_engine_destroy joins the core's event thread and must never run
//   on it. Consequence: right after the last reference is dropped the process
//   still owns the engine for a short while, so a new Engine may briefly throw
//   `.alreadyExists`. Call shutdown() when you need deterministic teardown.
// * Every dg_* call runs under a read lock; shutdown takes the write lock, so
//   a call can never use a destroyed handle. Calls after shutdown throw
//   `.invalidState`. Do not capture the Engine strongly in `logHandler`
//   (reference cycle: Engine -> Core -> handler -> Engine).

import CDringg
import Foundation

private final class Core: @unchecked Sendable {
    let continuation: AsyncStream<Event>.Continuation
    let logHandler: (@Sendable (LogLevel, String) -> Void)?
    private let lock: UnsafeMutablePointer<pthread_rwlock_t>
    private var handle: OpaquePointer?           // guarded by `lock`
    private var userDataRetained = false         // guarded by `lock` (write)

    init(continuation: AsyncStream<Event>.Continuation, logHandler: (@Sendable (LogLevel, String) -> Void)?) {
        self.continuation = continuation
        self.logHandler = logHandler
        lock = .allocate(capacity: 1)
        pthread_rwlock_init(lock, nil)
    }

    deinit {
        pthread_rwlock_destroy(lock)
        lock.deallocate()
    }

    func install(handle: OpaquePointer) {
        pthread_rwlock_wrlock(lock); defer { pthread_rwlock_unlock(lock) }
        self.handle = handle
        userDataRetained = true
    }

    /// Runs `body` with the live handle under the read lock.
    func withHandle(_ body: (OpaquePointer) -> dg_status) throws {
        pthread_rwlock_rdlock(lock); defer { pthread_rwlock_unlock(lock) }
        guard let h = handle else {
            throw DringgError(rawStatus: Int32(DG_ERR_INVALID_STATE.rawValue), code: .invalidState,
                              message: "engine has been shut down")
        }
        let st = body(h)
        try check(st)
    }

    /// Idempotent. Never call from the event or log callback.
    func shutdown() {
        pthread_rwlock_wrlock(lock)
        let h = handle
        handle = nil
        let release = userDataRetained
        userDataRetained = false
        if let h { _ = dg_engine_destroy(h) }
        pthread_rwlock_unlock(lock)
        if release { Unmanaged.passUnretained(self).release() }
        continuation.finish()
    }
}

/// Converts a non-OK status into an error, reading the thread-local message now.
private func check(_ status: dg_status) throws {
    if status == DG_OK { return }
    let msg = String(cString: dg_last_error_message())
    let raw = Int32(truncatingIfNeeded: status.rawValue)
    throw DringgError(rawStatus: raw, code: StatusCode(raw: raw), message: msg)
}

func str(_ p: UnsafePointer<CChar>?) -> String { p.map { String(cString: $0) } ?? "" }

/// Reads one field of a `dg_event` that the core may not have written: only if the event's own
/// `struct_size` covers the whole field, else `fallback`. Never reads past `struct_size`, and never
/// copies the struct as a whole (an older core passes a smaller one). EVERY field read of an event
/// goes through here, so a field appended to `dg_event` later is safe as long as it is read the same way.
func eventField<T>(_ event: UnsafePointer<dg_event>, _ keyPath: KeyPath<dg_event, T>, fallback: T) -> T {
    guard let offset = MemoryLayout<dg_event>.offset(of: keyPath) else { return fallback }
    let raw = UnsafeRawPointer(event)
    let size = Int(raw.load(fromByteOffset: MemoryLayout<dg_event>.offset(of: \.struct_size) ?? 0,
                            as: UInt32.self))
    guard size >= offset + MemoryLayout<T>.size else { return fallback }
    return raw.load(fromByteOffset: offset, as: T.self)
}

/// Decodes a core event. Used by the C trampoline; internal so tests can feed raw structs.
func decodeEvent(_ p: UnsafePointer<dg_event>) -> Event {
    func i32<E: RawRepresentable>(_ kp: KeyPath<dg_event, E>, _ zero: E) -> Int32 where E.RawValue: BinaryInteger {
        Int32(truncatingIfNeeded: eventField(p, kp, fallback: zero).rawValue)
    }
    let type = i32(\.type, dg_event_type(0))
    let accountID = AccountID(rawValue: eventField(p, \.account_id, fallback: 0))
    let callID = CallID(rawValue: eventField(p, \.call_id, fallback: 0))
    let sipStatus = eventField(p, \.sip_status, fallback: 0)
    let reason = str(eventField(p, \.reason, fallback: nil))
    switch type {
    case 1:
        return .registration(accountID: accountID, state: RegistrationState(raw: i32(\.reg_state, dg_reg_state(0))),
                             sipStatus: sipStatus, reason: reason)
    case 2:
        return .callState(callID: callID, accountID: accountID,
                          state: CallState(raw: i32(\.call_state, dg_call_state(0))),
                          direction: CallDirection(raw: i32(\.direction, dg_call_direction(0))),
                          remoteURI: str(eventField(p, \.remote_uri, fallback: nil)),
                          sipStatus: sipStatus, reason: reason,
                          // Appended field (PUSH-002): nil when an older core passes a smaller struct.
                          pushToken: eventField(p, \.push_token, fallback: nil).flatMap { UUID(uuidString: String(cString: $0)) })
    case 3:
        return .callMedia(callID: callID, state: MediaState(raw: i32(\.media_state, dg_media_state(0))),
                          srtpActive: eventField(p, \.srtp_active, fallback: 0) != 0,
                          codec: str(eventField(p, \.codec, fallback: nil)))
    case 4:
        return .dtmf(callID: callID, digit: Character(UnicodeScalar(UInt8(bitPattern: eventField(p, \.dtmf_digit, fallback: 0)))))
    case 5:
        return .audioDevicesChanged
    case 6:
        // Appended field: absent (-> .none) when an older core passes a smaller struct.
        return .callTransfer(accountID: accountID, callID: callID,
                             state: TransferState(raw: eventField(p, \.transfer_state, fallback: 0)),
                             sipStatus: sipStatus, reason: reason)
    case 7:
        return .historyChanged
    case 8:
        // Appended field: absent (-> .none) when an older core passes a smaller struct.
        return .audioState(state: AudioState(raw: eventField(p, \.audio_state, fallback: 0)),
                           reason: reason.isEmpty ? nil : reason)
    case 9:
        return .presence(PresenceUpdate(id: PresenceID(rawValue: eventField(p, \.presence_id, fallback: 0)),
                                        accountID: accountID, remoteURI: str(eventField(p, \.remote_uri, fallback: nil)),
                                        state: PresenceState(raw: eventField(p, \.presence_state, fallback: 0)),
                                        sipStatus: sipStatus, reason: reason))
    case 10:
        return .callRecording(accountID: accountID, callID: callID,
                              state: RecordingState(raw: eventField(p, \.recording_state, fallback: 0)),
                              durationMs: eventField(p, \.recording_duration_ms, fallback: 0),
                              path: str(eventField(p, \.recording_path, fallback: nil)),
                              reason: reason)
    default:
        return .unknown(type: type)
    }
}

private let eventTrampoline: dg_event_cb = { eventPtr, userData in
    guard let eventPtr, let userData else { return }
    let core = Unmanaged<Core>.fromOpaque(userData).takeUnretainedValue()
    core.continuation.yield(decodeEvent(eventPtr))
}

private let logTrampoline: dg_log_cb = { level, message, userData in
    // Must not call any dg_* function from here.
    guard let userData, let message else { return }
    let core = Unmanaged<Core>.fromOpaque(userData).takeUnretainedValue()
    core.logHandler?(LogLevel(raw: Int32(truncatingIfNeeded: level.rawValue)), String(cString: message))
}

/// Duplicates strings to C for the duration of `body`; the copies are freed
/// (and zeroed) afterwards.
private func withCStrings<R>(_ strings: [String?], _ body: ([UnsafePointer<CChar>?]) throws -> R) rethrows -> R {
    let ptrs: [UnsafeMutablePointer<CChar>?] = strings.map { $0.flatMap { strdup($0) } }
    defer {
        for p in ptrs {
            if let p {
                let n = strlen(p)
                _ = memset_s(p, n, 0, n)
                free(p)
            }
        }
    }
    return try body(ptrs.map { $0.map { UnsafePointer($0) } })
}

public final class Engine: Sendable {
    /// Maximum number of simultaneous calls per engine (`DG_MAX_CALLS`).
    public static let maxCalls = Int(DG_MAX_CALLS)

    private let core: Core

    /// Events in occurrence order. SINGLE consumer only. Buffering is
    /// unbounded: a consumer that never iterates accumulates events.
    /// Finishes after `shutdown()`.
    public let events: AsyncStream<Event>

    /// Creates the engine. `logHandler` runs on arbitrary core threads (never
    /// the main thread), possibly concurrently; keep it fast, and never call
    /// the Engine from it.
    public init(configuration: EngineConfiguration,
                logHandler: (@Sendable (LogLevel, String) -> Void)? = nil) throws {
        let (stream, continuation) = AsyncStream<Event>.makeStream(of: Event.self, bufferingPolicy: .unbounded)
        let core = Core(continuation: continuation, logHandler: logHandler)
        let userData = Unmanaged.passRetained(core).toOpaque()

        var out: OpaquePointer?
        do {
            let dns: String? = configuration.dnsServers.isEmpty ? nil : configuration.dnsServers.joined(separator: ",")
            try withCStrings([configuration.userAgent, configuration.tlsCAFile, configuration.stunServer, dns,
                                   configuration.databasePath]) { s in
                var c = dg_engine_config()
                c.struct_size = UInt32(MemoryLayout<dg_engine_config>.size)
                c.abi_version = UInt32(DG_ABI_VERSION)
                c.user_agent = s[0]
                c.on_event = eventTrampoline
                c.event_user_data = userData
                c.on_log = logHandler == nil ? nil : logTrampoline
                c.log_user_data = userData
                c.log_level = dg_log_level(UInt32(bitPattern: configuration.logLevel.rawValue))
                c.udp_port = configuration.udpPort
                c.tcp_port = configuration.tcpPort
                c.tls_port = configuration.tlsPort
                c.enable_tls = configuration.enableTLS ? 1 : 0
                c.tls_ca_file = s[1]
                c.stun_server = s[2]
                c.null_audio = configuration.nullAudio ? 1 : 0
                c.tls_insecure_skip_verify = configuration.tlsInsecureSkipVerify ? 1 : 0
                c.tls_trust_mode = configuration.tlsTrustMode.rawValue
                c.dns_servers = s[3]
                c.db_path = s[4]
                c.audio_session_mode = configuration.audioSessionMode.raw
                try check(dg_engine_create(&c, &out))
            }
        } catch {
            Unmanaged<Core>.fromOpaque(userData).release()
            continuation.finish()
            throw error
        }
        guard let handle = out else {
            Unmanaged<Core>.fromOpaque(userData).release()
            throw DringgError(rawStatus: 100, code: .internal, message: "dg_engine_create returned no engine")
        }
        core.install(handle: handle)
        self.core = core
        self.events = stream
    }

    deinit {
        let core = self.core
        // Never destroy on the core's event thread: hop to a fresh thread.
        Thread.detachNewThread { core.shutdown() }
    }

    /// Destroys the engine and finishes `events`. Safe to call repeatedly and
    /// from any thread except a core callback. Blocks until core threads stop.
    public func shutdown() { core.shutdown() }

    public func handleNetworkChange() throws {
        try core.withHandle { dg_engine_handle_network_change($0) }
    }

    // MARK: accounts

    public func addAccount(_ a: AccountConfiguration) throws -> AccountID {
        var id: dg_account_id = 0
        try withCStrings([a.displayName, a.username, a.domain, a.authUsername, a.password, a.outboundProxy,
                             a.uuid?.uuidString.lowercased(), a.push?.provider, a.push?.param, a.push?.prid]) { s in
            var c = dg_account_config()
            c.struct_size = UInt32(MemoryLayout<dg_account_config>.size)
            c.display_name = s[0]; c.username = s[1]; c.domain = s[2]
            c.auth_username = s[3]; c.password = s[4]; c.outbound_proxy = s[5]
            c.transport = dg_transport(UInt32(bitPattern: a.transport.rawValue))
            c.srtp = dg_srtp_mode(UInt32(bitPattern: a.srtp.rawValue))
            c.reg_expiry_sec = a.registrationExpirySeconds
            c.register_on_add = a.registerOnAdd ? 1 : 0
            c.srtp_allow_insecure_signaling = a.srtpAllowInsecureSignaling ? 1 : 0
            c.uuid = s[6]
            c.push_provider = s[7]; c.push_param = s[8]; c.push_prid = s[9]
            try core.withHandle { dg_account_add($0, &c, &id) }
        }
        return AccountID(rawValue: id)
    }

    public func removeAccount(_ id: AccountID) throws {
        try core.withHandle { dg_account_remove($0, id.rawValue) }
    }

    /// Atomically refuses automatic route replacement while any call on this account is live.
    public func removeAccountIfIdle(_ id: AccountID) throws {
        try core.withHandle { dg_account_remove_if_idle($0, id.rawValue) }
    }

    public func setRegistered(_ registered: Bool, for id: AccountID) throws {
        try core.withHandle { dg_account_set_registered($0, id.rawValue, registered ? 1 : 0) }
    }

    // MARK: calls

    /// Places a call; `destination` is a SIP URI or a bare number completed with the account's domain.
    /// Fails with `.limit` beyond `maxCalls` live calls. Audio focus: a new call takes the sound
    /// device only when its media starts (early media included) or it is answered; the other
    /// ACTIVE calls are then put on hold automatically (`Event.callMedia` with `.localHold`).
    /// Dialling alone never steals the focus. Events for the new id may arrive before this returns.
    public func makeCall(account: AccountID, to destination: String) throws -> CallID {
        var id: dg_call_id = 0
        try withCStrings([destination]) { s in
            try core.withHandle { dg_call_make($0, account.rawValue, s[0], &id) }
        }
        return CallID(rawValue: id)
    }

    /// Answers an incoming call. The call takes the audio focus: every other ACTIVE call is put on
    /// local hold automatically. A merely ringing call (call waiting) never takes the focus.
    /// Throws `.invalidState` if the call is not an unanswered incoming call.
    public func answer(_ call: CallID) throws {
        try core.withHandle { dg_call_answer($0, call.rawValue) }
    }

    /// Maximum simultaneously tracked SIP presence subscriptions per engine.
    public static let maxPresenceSubscriptions = Int(DG_MAX_PRESENCE_SUBSCRIPTIONS)

    /// Uses this account's credentials and routes. Unsupported providers report Unknown through `events`.
    public func subscribePresence(account: AccountID, to destination: String) throws -> PresenceID {
        var id: dg_presence_id = 0
        try withCStrings([destination]) { strings in
            try core.withHandle { dg_presence_subscribe($0, account.rawValue, strings[0], &id) }
        }
        return PresenceID(rawValue: id)
    }

    public func unsubscribePresence(_ id: PresenceID) throws {
        try core.withHandle { dg_presence_unsubscribe($0, id.rawValue) }
    }

    /// `status` 0 selects the core's default.
    public func hangUp(_ call: CallID, status: Int32 = 0) throws {
        try core.withHandle { dg_call_hangup($0, call.rawValue, status) }
    }

    /// ACTIVE calls only. `true` puts the call on local hold. `false` resumes it AND makes it the
    /// focused call (the one connected to the sound device), which puts the other ACTIVE calls on
    /// hold. At most one call is focused; ending the focused call resumes nothing, so the app must
    /// let the user pick the next call. The outcome arrives as `Event.callMedia`.
    public func setHold(_ hold: Bool, for call: CallID) throws {
        try core.withHandle { dg_call_set_hold($0, call.rawValue, hold ? 1 : 0) }
    }

    public func setMute(_ mute: Bool, for call: CallID) throws {
        try core.withHandle { dg_call_set_mute($0, call.rawValue, mute ? 1 : 0) }
    }

    public func sendDTMF(_ digits: String, for call: CallID) throws {
        try withCStrings([digits]) { s in
            try core.withHandle { dg_call_send_dtmf($0, call.rawValue, s[0]) }
        }
    }

    public func statistics(for call: CallID) throws -> CallStatistics {
        var st = dg_call_stats()
        st.struct_size = UInt32(MemoryLayout<dg_call_stats>.size)
        try core.withHandle { dg_call_get_stats($0, call.rawValue, &st) }
        return CallStatistics(durationMs: st.duration_ms, rxPackets: st.rx_packets, txPackets: st.tx_packets,
                              rxLost: st.rx_lost, rxJitterMicroseconds: st.rx_jitter_usec,
                              rttMicroseconds: st.rtt_usec)
    }

    // MARK: recording

    /// Starts recording an active call's mixed audio to a mono 16-bit PCM WAV file at `outputPath`.
    public func startRecording(_ call: CallID, outputPath: String) throws {
        try withCStrings([outputPath]) { s in
            try core.withHandle { dg_call_start_recording($0, call.rawValue, s[0]) }
        }
    }

    /// Stops an active recording on `call` and finalizes the WAV RIFF header.
    public func stopRecording(_ call: CallID) throws {
        try core.withHandle { dg_call_stop_recording($0, call.rawValue) }
    }

    /// Queries the current recording state and elapsed/final duration in milliseconds for `call`.
    public func recordingState(for call: CallID) throws -> (state: RecordingState, durationMs: UInt32) {
        var rawState = dg_recording_state(0)
        var durationMs: UInt32 = 0
        try core.withHandle { dg_call_get_recording_state($0, call.rawValue, &rawState, &durationMs) }
        return (RecordingState(raw: Int32(truncatingIfNeeded: rawState.rawValue)), durationMs)
    }

    // MARK: transfer

    /// Blind (unattended) transfer: asks the peer of `call` to call `destination` (a SIP URI or a bare
    /// user completed with the call's account domain; same rules as `makeCall`). The call must be
    /// active (focused or held) with no transfer in progress, else `.invalidState`; a bad destination
    /// throws `.invalidArgument` and nothing is sent.
    ///
    /// The core does NOT put the call on hold first: call `setHold(true, ...)` beforehand if the peer
    /// should not hear the hand-over. Progress arrives as `Event.callTransfer`. On `.succeeded` the
    /// core ends our leg (`Event.callState` `.ended` follows exactly once; if the peer does not send
    /// BYE within about 2 s the core hangs up itself). On `.failed` the call is unchanged (still
    /// active, focus unchanged) and a new transfer may be tried; `.failed` is also reported if no
    /// final status arrives within 90 s, or with sipStatus 0 just before `.ended` if the call ends
    /// first. Incoming transfer requests (REFER, INVITE with Replaces) are always declined.
    public func transfer(_ call: CallID, to destination: String) throws {
        try withCStrings([destination]) { s in
            try core.withHandle { dg_call_transfer($0, call.rawValue, s[0]) }
        }
    }

    public func transferAttended(_ call: CallID, consultation: CallID) throws {
        try core.withHandle { dg_call_transfer_attended($0, call.rawValue, consultation.rawValue) }
    }

    // MARK: saved accounts

    /// Inserts the account, or updates the one with the same `uuid` (creation time is kept), and
    /// returns its uuid (generated when `account.uuid` is nil). Stores settings only: never creates
    /// or changes a live account, and there is no password. Strings that do not fit the core's
    /// fixed-size fields (display name, username, auth username <= 127 bytes; domain, outbound proxy
    /// <= 255 bytes) throw `.invalidArgument` from the binding; nothing is truncated. The core
    /// validates the rest like `addAccount`. Strings are stored verbatim as data. `.limit` beyond
    /// 64 accounts; `.invalidState` without `EngineConfiguration.databasePath`.
    @discardableResult
    public func saveAccount(_ account: SavedAccount) throws -> UUID {
        var c = try account.toC()
        var out = [CChar](repeating: 0, count: Int(DG_UUID_SIZE))
        try core.withHandle { dg_saved_account_put($0, &c, &out) }
        let text = out.withUnsafeBytes { decodeFixedUTF8($0) }
        guard let uuid = UUID(uuidString: text) else {
            throw DringgError(rawStatus: 100, code: .internal, message: "core returned a malformed uuid")
        }
        return uuid
    }

    /// All saved accounts ordered by (sortOrder, creation time). Tolerates the list shrinking while
    /// it is read.
    public func savedAccounts() throws -> [SavedAccount] {
        var count: UInt32 = 0
        try core.withHandle { dg_saved_account_count($0, &count) }
        var result: [SavedAccount] = []
        result.reserveCapacity(Int(min(count, UInt32(DG_MAX_SAVED_ACCOUNTS))))
        for index in 0..<count {
            var c = dg_saved_account()
            c.struct_size = UInt32(MemoryLayout<dg_saved_account>.size)
            do {
                try core.withHandle { dg_saved_account_get($0, index, &c) }
            } catch let e as DringgError where e.code == .notFound {
                break
            }
            result.append(SavedAccount(c))
        }
        return result
    }

    /// `.notFound` for an unknown uuid. History rows of the account keep their uuid and label.
    public func deleteSavedAccount(_ uuid: UUID) throws {
        try withCStrings([uuid.uuidString.lowercased()]) { s in
            try core.withHandle { dg_saved_account_delete($0, s[0]) }
        }
    }

    // MARK: history

    /// Number of call history rows. `.invalidState` without `EngineConfiguration.databasePath`.
    public func historyCount() throws -> Int {
        var count: UInt32 = 0
        try core.withHandle { dg_history_count($0, &count) }
        return Int(count)
    }

    /// Up to `limit` rows starting `offset` rows from the NEWEST (offset 0 = most recent call)
    /// fetched in one batched engine call. New calls shift offsets: re-read after `Event.historyChanged`.
    public func history(offset: Int = 0, limit: Int) throws -> [HistoryEntry] {
        guard offset >= 0, limit >= 0, offset <= Int(UInt32.max) else {
            throw DringgError(rawStatus: Int32(DG_ERR_INVALID_ARG.rawValue), code: .invalidArgument,
                              message: "offset and limit must not be negative")
        }
        let capacity = min(limit, Int(DG_HISTORY_MAX_ROWS))
        let stride = UInt32(MemoryLayout<dg_history_entry>.stride)
        let structSize = UInt32(MemoryLayout<dg_history_entry>.size)
        var template = dg_history_entry()
        template.struct_size = structSize
        var buffer = [dg_history_entry](repeating: template, count: capacity)
        var count: UInt32 = 0
        try buffer.withUnsafeMutableBufferPointer { ptr in
            try core.withHandle {
                dg_history_list($0, UInt32(offset), UInt32(capacity), ptr.baseAddress, stride, &count)
            }
        }
        let n = min(Int(count), buffer.count)
        return (0..<n).map { HistoryEntry(buffer[$0]) }
    }

    /// Deletes one row (`.notFound` if there is none). Emits `Event.historyChanged`.
    public func deleteHistoryEntry(id: Int64) throws {
        try core.withHandle { dg_history_delete($0, id) }
    }

    /// Deletes every row; emits `Event.historyChanged` once if any row existed.
    public func clearHistory() throws {
        try core.withHandle { dg_history_clear($0) }
    }

    // MARK: audio devices

    /// The core's cached device list (taken at engine start and after each `refreshAudioDevices()`).
    /// Ids are indices, valid until the next `Event.audioDevicesChanged`. Tolerates the list
    /// shrinking while it is read (a not-found mid-way ends the list).
    public func audioDevices() throws -> [AudioDevice] {
        var count: UInt32 = 0
        try core.withHandle { dg_audio_device_count($0, &count) }
        var result: [AudioDevice] = []
        result.reserveCapacity(Int(min(count, 1024)))
        for index in 0..<count {
            var d = dg_audio_device()
            d.struct_size = UInt32(MemoryLayout<dg_audio_device>.size)
            do {
                try core.withHandle { dg_audio_device_get($0, index, &d) }
            } catch let e as DringgError where e.code == .notFound {
                break
            }
            result.append(AudioDevice(d))
        }
        return result
    }

    /// Selects capture and playback devices together; on failure nothing changes.
    /// Applies immediately (a brief audio gap during a call). With `nullAudio` the selection is
    /// validated and remembered but no sound device is opened.
    public func setAudioDevices(capture: AudioDeviceSelection, playback: AudioDeviceSelection) throws {
        try core.withHandle { dg_audio_set_devices($0, capture.raw, playback.raw) }
    }

    /// The current selection (`.systemDefault` when following the default).
    public func selectedAudioDevices() throws -> (capture: AudioDeviceSelection, playback: AudioDeviceSelection) {
        var cap: Int32 = 0, play: Int32 = 0
        try core.withHandle { dg_audio_get_devices($0, &cap, &play) }
        return (AudioDeviceSelection(raw: cap), AudioDeviceSelection(raw: play))
    }

    /// Re-enumerates devices. The core cannot detect hot-plug: call this from the OS's own
    /// device-change notification. Emits `Event.audioDevicesChanged` only if something changed.
    public func refreshAudioDevices() throws {
        try core.withHandle { dg_audio_refresh_devices($0) }
    }

    /// Reports whether the app's audio session is active (`AudioSessionMode.appControlled` only;
    /// throws `.invalidState` in `.automatic` mode). The session starts inactive.
    ///
    /// iOS rule: create the engine with `audioSessionMode = .appControlled`; call
    /// `setAudioSessionActive(true)` ONLY from CallKit's `provider(_:didActivate:)` and
    /// `setAudioSessionActive(false)` from `provider(_:didDeactivate:)`; never in `.automatic` mode.
    /// A restart (interruption ended, media services reset) is `false` followed by `true`.
    /// `true` lets the core open the sound device now if a call needs it (`Event.audioState`:
    /// `.opening`, then `.open` or `.failed`); `false` detaches it at once and the calls continue
    /// without local audio (`.waitingForSession`). Idempotent, never blocks on the device. With
    /// `nullAudio` it succeeds and does nothing. See docs/architecture/mobile-lifecycle.md.
    public func setAudioSessionActive(_ active: Bool) throws {
        try core.withHandle { dg_audio_session_set_active($0, active ? 1 : 0) }
    }
}
