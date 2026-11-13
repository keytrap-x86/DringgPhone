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

private func str(_ p: UnsafePointer<CChar>?) -> String { p.map { String(cString: $0) } ?? "" }

private let eventTrampoline: dg_event_cb = { eventPtr, userData in
    guard let eventPtr, let userData else { return }
    let core = Unmanaged<Core>.fromOpaque(userData).takeUnretainedValue()
    let e = eventPtr.pointee
    let type = Int32(truncatingIfNeeded: e.type.rawValue)
    let event: Event
    switch type {
    case 1:
        event = .registration(accountID: AccountID(rawValue: e.account_id),
                              state: RegistrationState(raw: Int32(truncatingIfNeeded: e.reg_state.rawValue)),
                              sipStatus: e.sip_status, reason: str(e.reason))
    case 2:
        event = .callState(callID: CallID(rawValue: e.call_id), accountID: AccountID(rawValue: e.account_id),
                           state: CallState(raw: Int32(truncatingIfNeeded: e.call_state.rawValue)),
                           direction: CallDirection(raw: Int32(truncatingIfNeeded: e.direction.rawValue)),
                           remoteURI: str(e.remote_uri), sipStatus: e.sip_status, reason: str(e.reason))
    case 3:
        event = .callMedia(callID: CallID(rawValue: e.call_id),
                           state: MediaState(raw: Int32(truncatingIfNeeded: e.media_state.rawValue)),
                           srtpActive: e.srtp_active != 0, codec: str(e.codec))
    case 4:
        event = .dtmf(callID: CallID(rawValue: e.call_id),
                      digit: Character(UnicodeScalar(UInt8(bitPattern: e.dtmf_digit))))
    case 5:
        event = .audioDevicesChanged
    default:
        event = .unknown(type: type)
    }
    core.continuation.yield(event)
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
    defer { for p in ptrs { if let p { memset(p, 0, strlen(p)); free(p) } } }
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
            try withCStrings([configuration.userAgent, configuration.tlsCAFile, configuration.stunServer, dns]) { s in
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
        try withCStrings([a.displayName, a.username, a.domain, a.authUsername, a.password, a.outboundProxy]) { s in
            var c = dg_account_config()
            c.struct_size = UInt32(MemoryLayout<dg_account_config>.size)
            c.display_name = s[0]; c.username = s[1]; c.domain = s[2]
            c.auth_username = s[3]; c.password = s[4]; c.outbound_proxy = s[5]
            c.transport = dg_transport(UInt32(bitPattern: a.transport.rawValue))
            c.srtp = dg_srtp_mode(UInt32(bitPattern: a.srtp.rawValue))
            c.reg_expiry_sec = a.registrationExpirySeconds
            c.register_on_add = a.registerOnAdd ? 1 : 0
            c.srtp_allow_insecure_signaling = a.srtpAllowInsecureSignaling ? 1 : 0
            try core.withHandle { dg_account_add($0, &c, &id) }
        }
        return AccountID(rawValue: id)
    }

    public func removeAccount(_ id: AccountID) throws {
        try core.withHandle { dg_account_remove($0, id.rawValue) }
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
}
