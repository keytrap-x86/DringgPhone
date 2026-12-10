import DringgAppCore
import DringgKit
import Foundation
import os

/// The engine as the iOS app needs it: everything of `EngineClient` (the shared store's view of the core) plus the two calls
/// the store does not expose yet: the CallKit audio-session switch (`Engine.setAudioSessionActive`) and rejecting a call with
/// a chosen SIP status (CallKit refused to show it). Forwarding only; see the README ("shared package changes needed").
public protocol IOSEngineExtras: Sendable {
    func setAudioSessionActive(_ active: Bool) throws
    func reject(_ call: CallID, sipStatus: Int32) throws
}

public final class IOSEngineClient: EngineClient, IOSEngineExtras {
    private let engine: Engine
    public let tlsStatus: TLSStatus
    public let persistenceStatus: PersistenceStatus
    public var events: AsyncStream<Event> { engine.events }

    init(engine: Engine, tlsStatus: TLSStatus, persistenceStatus: PersistenceStatus) {
        self.engine = engine; self.tlsStatus = tlsStatus; self.persistenceStatus = persistenceStatus
    }

    public func setAudioSessionActive(_ active: Bool) throws { try engine.setAudioSessionActive(active) }
    public func reject(_ call: CallID, sipStatus: Int32) throws { try engine.hangUp(call, status: sipStatus) }

    public func addAccount(_ config: AccountConfiguration) throws -> AccountID { try engine.addAccount(config) }
    public func removeAccount(_ id: AccountID) throws { try engine.removeAccount(id) }
    public func removeAccountIfIdle(_ id: AccountID) throws { try engine.removeAccountIfIdle(id) }
    public func setRegistered(_ registered: Bool, for id: AccountID) throws { try engine.setRegistered(registered, for: id) }
    public func makeCall(account: AccountID, to destination: String) throws -> CallID { try engine.makeCall(account: account, to: destination) }
    public func subscribePresence(account: AccountID, to destination: String) throws -> PresenceID { try engine.subscribePresence(account: account, to: destination) }
    public func unsubscribePresence(_ id: PresenceID) throws { try engine.unsubscribePresence(id) }
    public func answer(_ call: CallID) throws { try engine.answer(call) }
    public func hangUp(_ call: CallID) throws { try engine.hangUp(call) }
    public func declineIncomingFork(_ call: CallID) throws { try engine.hangUp(call, status: 486) }
    public func setHold(_ hold: Bool, for call: CallID) throws { try engine.setHold(hold, for: call) }
    public func setMute(_ mute: Bool, for call: CallID) throws { try engine.setMute(mute, for: call) }
    public func sendDTMF(_ digits: String, for call: CallID) throws { try engine.sendDTMF(digits, for: call) }
    public func transfer(_ call: CallID, to destination: String) throws { try engine.transfer(call, to: destination) }
    public func transferAttended(_ call: CallID, consultation: CallID) throws { try engine.transferAttended(call, consultation: consultation) }
    public func handleNetworkChange() throws { try engine.handleNetworkChange() }
    public func statistics(for call: CallID) throws -> CallStatistics { try engine.statistics(for: call) }
    public func saveAccount(_ account: SavedAccount) throws -> UUID { try engine.saveAccount(account) }
    public func savedAccounts() throws -> [SavedAccount] { try engine.savedAccounts() }
    public func deleteSavedAccount(_ uuid: UUID) throws { try engine.deleteSavedAccount(uuid) }
    public func history(offset: Int, limit: Int) throws -> [HistoryEntry] { try engine.history(offset: offset, limit: limit) }
    public func historyCount() throws -> Int { try engine.historyCount() }
    public func deleteHistoryEntry(id: Int64) throws { try engine.deleteHistoryEntry(id: id) }
    public func clearHistory() throws { try engine.clearHistory() }
    public func audioDevices() throws -> [AudioDevice] { try engine.audioDevices() }
    public func selectedAudioDevices() throws -> (capture: AudioDeviceSelection, playback: AudioDeviceSelection) { try engine.selectedAudioDevices() }
    public func setAudioDevices(capture: AudioDeviceSelection, playback: AudioDeviceSelection) throws {
        try engine.setAudioDevices(capture: capture, playback: playback)
    }
    public func refreshAudioDevices() throws { try engine.refreshAudioDevices() }
    public func shutdown() { engine.shutdown() }
}

/// Holds the engine client once the store's factory created it (creation runs off the main actor).
public final class EngineClientBox: @unchecked Sendable {
    private let lock = NSLock()
    private var _client: (any IOSEngineExtras)?
    public init() {}
    public var client: (any IOSEngineExtras)? {
        get { lock.lock(); defer { lock.unlock() }; return _client }
        set { lock.lock(); _client = newValue; lock.unlock() }
    }
}

/// Engine configuration and creation for iOS (mobile-lifecycle.md 1.1).
public enum IOSEngineSetup {
    static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "core")

    /// Shown when TLS is explicitly disabled in the engine configuration. Verification is never switched off instead.
    public static var tlsUnavailableReason: String {
        L("TLS is disabled in this configuration.")
    }

    /// - audio session APP_CONTROLLED: the core opens the device only after CallKit's `didActivate`;
    /// - TLS: enabled by default with `DG_TLS_TRUST_SYSTEM` (native iOS SecTrust via PJSIP's Apple SSL backend, CORE-040).
    ///   If `trustFile` is provided (PUSH-002: the push gateway's CA certificate installed in Settings > Background calls),
    ///   it is added as an additional trust anchor alongside the iOS system roots. Verification is never switched off;
    /// - DNS servers left empty (the core reads them through libresolv and re-reads them on `handleNetworkChange`).
    public static func configuration(nullAudio: Bool, databasePath: String?, logLevel: LogLevel = .info,
                                     trustFile: String? = nil) -> EngineConfiguration {
        var c = EngineConfiguration()
        c.logLevel = logLevel
        c.userAgent = "DringgPhone-iOS"
        c.nullAudio = nullAudio
        c.audioSessionMode = .appControlled
        c.enableTLS = true
        c.tlsTrustMode = .system
        if let trustFile, !trustFile.isEmpty {
            c.tlsCAFile = trustFile
        }
        c.tlsInsecureSkipVerify = false
        c.databasePath = databasePath
        return c
    }

    /// `<Application Support>/DringgPhone.ios/` (bundle-derived, `AppIdentity`). Created with file protection
    /// "complete until first user authentication" so the core can still open the database while the phone is locked during a
    /// call; new files in it (the database and its -wal/-shm files) inherit that class.
    public static func prepareDatabaseDirectory(identity: AppIdentity = .current) -> String {
        let path = EngineSetup.databasePath(identity: identity)
        let dir = URL(fileURLWithPath: path).deletingLastPathComponent()
        let fm = FileManager.default
        let attrs: [FileAttributeKey: Any] = [.posixPermissions: 0o700, .protectionKey: FileProtectionType.completeUntilFirstUserAuthentication]
        do {
            try fm.createDirectory(at: dir, withIntermediateDirectories: true, attributes: attrs)
            try fm.setAttributes([.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication], ofItemAtPath: dir.path)
        } catch {
            log.error("could not prepare the database folder: \(error.localizedDescription, privacy: .public)")
        }
        return path
    }

    /// Applies the protection class to the database files that exist (they also inherit it from the folder).
    public static func protectDatabaseFiles(at path: String) {
        for suffix in ["", "-wal", "-shm"] {
            let p = path + suffix
            guard FileManager.default.fileExists(atPath: p) else { continue }
            try? FileManager.default.setAttributes([.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication], ofItemAtPath: p)
        }
    }

    /// Factory for the store. A database the core refuses (`.storage`: corrupt, newer schema) is left untouched and the engine
    /// starts without persistence; `.alreadyExists` (a previous engine still shutting down) is retried for up to 5 s.
    public static func factory(_ configuration: EngineConfiguration, box: EngineClientBox, logBuffer: LogRingBuffer? = nil,
                               make: (@Sendable (EngineConfiguration) throws -> Engine)? = nil) -> EngineFactory {
        let handler = logHandler(buffer: logBuffer)
        let make = make ?? { try Engine(configuration: $0, logHandler: handler) }
        // TLS (system trust + optional gateway CA) is the inner layer: an unusable certificate file or TLS failure starts
        // the engine without TLS and says why (`.unavailable`), never with verification off. `.alreadyExists` and `.storage`
        // are not TLS problems.
        let withTLS: @Sendable (EngineConfiguration) throws -> (Engine, TLSStatus) = { cfg in
            guard cfg.enableTLS else { return (try make(cfg), .unavailable(reason: tlsUnavailableReason)) }
            do {
                return (try make(cfg), .available)
            } catch let e as DringgError where e.code == .alreadyExists || e.code == .storage {
                throw e
            } catch {
                let reason = (error as? DringgError).map { $0.message.isEmpty ? String(describing: $0) : $0.message } ?? String(describing: error)
                log.error("engine creation with TLS failed, starting without TLS: \(reason, privacy: .public)")
                var c = cfg
                c.enableTLS = false
                c.tlsCAFile = nil
                c.tlsTrustMode = .system
                let message = cfg.tlsCAFile != nil ? L("the gateway CA certificate could not be used: \(reason)") : reason
                return (try make(c), .unavailable(reason: message))
            }
        }
        return {
            let deadline = Date().addingTimeInterval(5)
            while true {
                do {
                    let client: IOSEngineClient
                    if let path = configuration.databasePath, !path.isEmpty {
                        do {
                            let (engine, tls) = try withTLS(configuration)
                            client = IOSEngineClient(engine: engine, tlsStatus: tls, persistenceStatus: .enabled(path: path))
                            protectDatabaseFiles(at: path)
                        } catch let e as DringgError where e.code == .storage {
                            let reason = e.message.isEmpty ? String(describing: e) : e.message
                            log.error("database could not be opened, starting without persistence: \(reason, privacy: .public)")
                            var c = configuration
                            c.databasePath = nil
                            let (engine, tls) = try withTLS(c)
                            client = IOSEngineClient(engine: engine, tlsStatus: tls, persistenceStatus: .unavailable(path: path, reason: reason))
                        }
                    } else {
                        let (engine, tls) = try withTLS(configuration)
                        client = IOSEngineClient(engine: engine, tlsStatus: tls, persistenceStatus: .disabled)
                    }
                    box.client = client
                    return client
                } catch let e as DringgError where e.code == .alreadyExists && Date() < deadline {
                    Thread.sleep(forTimeInterval: 0.05)
                }
            }
        }
    }

    /// Core messages go to the unified log as private (as in the macOS app) and into the in-memory ring shown by Settings >
    /// Diagnostics. Runs on core threads: it only logs and appends under a lock; it NEVER calls the engine (dringg.h forbids
    /// it, and any dg_* call from there fails with INVALID_STATE).
    public static func logHandler(buffer: LogRingBuffer?) -> @Sendable (LogLevel, String) -> Void {
        { level, message in
            switch level {
            case .error: log.error("\(message, privacy: .private)")
            case .warn: log.warning("\(message, privacy: .private)")
            default: log.debug("\(message, privacy: .private)")
            }
            buffer?.append(level, message)
        }
    }
}
