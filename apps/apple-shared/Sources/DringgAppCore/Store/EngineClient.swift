import DringgKit
import Foundation
import os

/// What the store needs from the phone engine. Methods block briefly on the core thread, so the store
/// calls them off the main actor. The real implementation wraps `DringgKit.Engine`; tests use a fake.
public protocol EngineClient: Sendable {
    /// Single consumer; finishes after `shutdown()`.
    var events: AsyncStream<Event> { get }
    func addAccount(_ config: AccountConfiguration) throws -> AccountID
    func removeAccount(_ id: AccountID) throws
    func removeAccountIfIdle(_ id: AccountID) throws
    func setRegistered(_ registered: Bool, for id: AccountID) throws
    func makeCall(account: AccountID, to destination: String) throws -> CallID
    func subscribePresence(account: AccountID, to destination: String) throws -> PresenceID
    func unsubscribePresence(_ id: PresenceID) throws
    func answer(_ call: CallID) throws
    func hangUp(_ call: CallID) throws
    /// Rejects only this incoming fork with 486; never sends a global 603 decline to the provider.
    func declineIncomingFork(_ call: CallID) throws
    /// Rejects a call with an explicit SIP status code (e.g. when CallKit refuses to report it).
    func reject(_ call: CallID, sipStatus: Int32) throws
    func setHold(_ hold: Bool, for call: CallID) throws
    func setMute(_ mute: Bool, for call: CallID) throws
    func sendDTMF(_ digits: String, for call: CallID) throws
    /// Blind transfer (REFER). Progress arrives as `Event.callTransfer`.
    func transfer(_ call: CallID, to destination: String) throws
    func transferAttended(_ call: CallID, consultation: CallID) throws
    /// The network changed (or the Mac woke up): the core re-registers and re-INVITEs live calls. Never call on the main thread.
    func handleNetworkChange() throws
    /// RTP counters of a live call.
    func statistics(for call: CallID) throws -> CallStatistics
    // Persistence (ADR 0004). All of these throw `.invalidState` when `persistenceStatus` is not `.enabled`.
    func saveAccount(_ account: SavedAccount) throws -> UUID
    func savedAccounts() throws -> [SavedAccount]
    func deleteSavedAccount(_ uuid: UUID) throws
    func history(offset: Int, limit: Int) throws -> [HistoryEntry]
    func historyCount() throws -> Int
    func deleteHistoryEntry(id: Int64) throws
    func clearHistory() throws
    /// Whether the engine runs with the core database, and why not when it does not.
    var persistenceStatus: PersistenceStatus { get }
    func audioDevices() throws -> [AudioDevice]
    func selectedAudioDevices() throws -> (capture: AudioDeviceSelection, playback: AudioDeviceSelection)
    func setAudioDevices(capture: AudioDeviceSelection, playback: AudioDeviceSelection) throws
    func refreshAudioDevices() throws
    /// Reports whether the app's audio session is active (`.appControlled` mode on iOS).
    func setAudioSessionActive(_ active: Bool) throws
    /// Whether this engine was created with TLS (system trust) or without it, and why.
    var tlsStatus: TLSStatus { get }
    /// Blocks about 1 s. Never call on the main thread.
    func shutdown()
}

/// Keeps non-presence test clients source-compatible; production clients forward both methods to the native core.
public extension EngineClient {
    func removeAccountIfIdle(_ id: AccountID) throws {
        throw DringgError(rawStatus: 2, code: .invalidState, message: "Idle account removal is unavailable in this engine client.")
    }
    func declineIncomingFork(_ call: CallID) throws {
        throw DringgError(rawStatus: 2, code: .invalidState, message: "Incoming fork rejection is unavailable in this engine client.")
    }
    func reject(_ call: CallID, sipStatus: Int32) throws {
        throw DringgError(rawStatus: 2, code: .invalidState, message: "Call rejection with explicit SIP status is unavailable in this engine client.")
    }
    func transferAttended(_ call: CallID, consultation: CallID) throws {
        throw DringgError(rawStatus: 2, code: .invalidState, message: "Supervised transfer is unavailable in this engine client.")
    }
    func subscribePresence(account: AccountID, to destination: String) throws -> PresenceID {
        throw DringgError(rawStatus: 2, code: .invalidState, message: "Presence is unavailable in this engine client.")
    }
    func unsubscribePresence(_ id: PresenceID) throws {}
    func setAudioSessionActive(_ active: Bool) throws {
        throw DringgError(rawStatus: 2, code: .invalidState, message: "Audio session control is unavailable in this engine client.")
    }
}

/// Creates the engine client. Runs off the main actor (engine creation can block).
public typealias EngineFactory = @Sendable () throws -> any EngineClient

/// Signalling-security capability of the running engine. TLS is only ever available with certificate verification on.
public enum TLSStatus: Sendable, Equatable {
    /// The engine has not been created yet.
    case unknown
    /// TLS is enabled and verifies servers against the macOS system trust store (plus an extra file in tests).
    case available
    /// The engine runs without TLS. `reason` is why (the core's message), never a verification bypass.
    case unavailable(reason: String)

    public var isAvailable: Bool { self == .available }
    /// For the unified log (no secrets).
    public var logDescription: String {
        switch self {
        case .unknown: "tls=unknown"
        case .available: "tls=enabled trust=system"
        case .unavailable(let r): "tls=unavailable reason=\(r)"
        }
    }
}

/// Whether the core database (saved accounts, call history) is in use.
public enum PersistenceStatus: Sendable, Equatable {
    /// The engine has not been created yet.
    case unknown
    /// No database path was configured (tests, previews): nothing is stored or recorded.
    case disabled
    /// The database at `path` is open.
    case enabled(path: String)
    /// The database at `path` could not be opened (corrupt, newer schema, unwritable). The engine runs WITHOUT
    /// persistence and the file is left exactly as it is.
    case unavailable(path: String, reason: String)

    public var isEnabled: Bool { if case .enabled = self { return true }; return false }
    /// For the unified log: the path only, never account data.
    public var logDescription: String {
        switch self {
        case .unknown: "persistence=unknown"
        case .disabled: "persistence=disabled"
        case .enabled(let p): "persistence=enabled database=\(p)"
        case .unavailable(let p, let r): "persistence=unavailable database=\(p) reason=\(r)"
        }
    }
}

public struct RealEngineClient: EngineClient {
    private let engine: Engine
    public let tlsStatus: TLSStatus
    public let persistenceStatus: PersistenceStatus
    public var events: AsyncStream<Event> { engine.events }

    public init(engine: Engine, tlsStatus: TLSStatus, persistenceStatus: PersistenceStatus) {
        self.engine = engine
        self.tlsStatus = tlsStatus
        self.persistenceStatus = persistenceStatus
    }

    public init(configuration: EngineConfiguration, tlsStatus: TLSStatus, persistenceStatus: PersistenceStatus? = nil,
                logHandler: (@Sendable (LogLevel, String) -> Void)? = nil) throws {
        engine = try Engine(configuration: configuration, logHandler: logHandler)
        self.tlsStatus = tlsStatus
        self.persistenceStatus = persistenceStatus ?? (configuration.databasePath.flatMap { $0.isEmpty ? nil : $0 }
            .map { .enabled(path: $0) } ?? .disabled)
    }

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
    public func reject(_ call: CallID, sipStatus: Int32) throws { try engine.hangUp(call, status: sipStatus) }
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
    public func setAudioSessionActive(_ active: Bool) throws { try engine.setAudioSessionActive(active) }
    public func shutdown() { engine.shutdown() }
}

public enum EngineSetup {
    static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "core")

    /// Engine configuration for the app: TLS enabled, verified against the macOS system trust store
    /// (`tlsTrustMode = .system`, no revocation checking). `tlsInsecureSkipVerify` is never set.
    /// `testTrustFile` adds a PEM file of extra trust anchors; it exists only for the live tests (private test CA)
    /// and has no user-facing setting.
    public static func configuration(nullAudio: Bool = false, databasePath: String? = nil) -> EngineConfiguration {
        configuration(nullAudio: nullAudio, testTrustFile: nil, databasePath: databasePath)
    }

    /// File name of the core database inside the bundle-derived Application Support folder.
    public static let databaseFileName = "dringg.sqlite"

    /// `<Application Support>/DringgPhone[.suffix]/dringg.sqlite` for `identity`.
    public static func databasePath(identity: AppIdentity = .current, base: URL? = nil) -> String {
        identity.applicationSupportDirectory(base: base).appendingPathComponent(databaseFileName).path
    }

    static func configuration(nullAudio: Bool, testTrustFile: String?, databasePath: String? = nil) -> EngineConfiguration {
        var c = EngineConfiguration()
        c.databasePath = databasePath
        c.userAgent = "DringgPhone-macOS"
        c.nullAudio = nullAudio
        c.enableTLS = true
        c.tlsTrustMode = .system
        if let testTrustFile, !testTrustFile.isEmpty { c.tlsCAFile = testTrustFile }
        return c
    }

    /// The same configuration without TLS. Used only when creating the engine with TLS failed; it never relaxes verification.
    public static func withoutTLS(_ c: EngineConfiguration) -> EngineConfiguration {
        var f = c
        f.enableTLS = false
        f.tlsCAFile = nil
        f.tlsTrustMode = .system   // FILE_ONLY without a file is refused even with TLS off
        f.tlsInsecureSkipVerify = false
        return f
    }

    /// Creates the engine for `configuration`. If that fails and TLS was requested, falls back to an engine without
    /// TLS and reports the reason as `.unavailable`; any other failure (and a failure of the fallback) is thrown.
    /// `.alreadyExists` is not a TLS problem and is rethrown at once (the caller retries).
    public static func create(
        _ configuration: EngineConfiguration,
        tlsDisabledReason: String? = nil,
        tlsFallbackReason: (String) -> String = { $0 },
        make: (EngineConfiguration, TLSStatus, PersistenceStatus) throws -> any EngineClient
    ) throws -> any EngineClient {
        func reason(_ error: Error) -> String {
            (error as? DringgError).map { $0.message.isEmpty ? String(describing: $0) : $0.message } ?? String(describing: error)
        }
        // Persistence is the outer layer: a database the core cannot open (`.storage`: corrupt, newer schema, unwritable)
        // never touches the file; the engine is started without persistence instead.
        func withTLS(_ c: EngineConfiguration, _ p: PersistenceStatus) throws -> any EngineClient {
            guard c.enableTLS else {
                return try make(c, .unavailable(reason: tlsDisabledReason ?? L("TLS is disabled in this configuration.")), p)
            }
            do {
                return try make(c, .available, p)
            } catch let e as DringgError where e.code == .alreadyExists || e.code == .storage {
                throw e
            } catch {
                let r = reason(error)
                log.error("engine creation with TLS failed, starting without TLS: \(r, privacy: .public)")
                return try make(withoutTLS(c), .unavailable(reason: tlsFallbackReason(r)), p)
            }
        }
        let path = configuration.databasePath.flatMap { $0.isEmpty ? nil : $0 }
        guard let path else { return try withTLS(configuration, .disabled) }
        do {
            return try withTLS(configuration, .enabled(path: path))
        } catch let e as DringgError where e.code == .storage {
            let r = reason(e)
            log.error("database could not be opened, starting without persistence: \(r, privacy: .public)")
            var c = configuration
            c.databasePath = nil
            return try withTLS(c, .unavailable(path: path, reason: r))
        }
    }

    /// Runs `attempt`, retrying on `.alreadyExists` (a previous engine still shutting down) every `sleepInterval`
    /// seconds for up to `timeout` seconds.
    public static func retryWhileAlreadyExists<T>(
        timeout: TimeInterval = 5,
        sleepInterval: TimeInterval = 0.05,
        _ attempt: () throws -> T
    ) throws -> T {
        let deadline = Date().addingTimeInterval(timeout)
        while true {
            do {
                return try attempt()
            } catch let e as DringgError where e.code == .alreadyExists && Date() < deadline {
                Thread.sleep(forTimeInterval: sleepInterval)
            }
        }
    }

    /// Routes core log messages to the unified log as private, and optionally forwards each message to `sink`.
    /// Runs on core threads: `sink` must be thread-safe and must never call into the engine.
    public static func logHandler(
        sink: (@Sendable (LogLevel, String) -> Void)? = nil
    ) -> @Sendable (LogLevel, String) -> Void {
        { level, message in
            // Core messages are treated as private in the unified log.
            switch level {
            case .error: log.error("\(message, privacy: .private)")
            case .warn: log.warning("\(message, privacy: .private)")
            default: log.debug("\(message, privacy: .private)")
            }
            sink?(level, message)
        }
    }

    /// Factory for the real engine. Retries briefly on `.alreadyExists`, which the binding documents can
    /// happen right after a previous engine was dropped.
    public static func factory(_ configuration: EngineConfiguration) -> EngineFactory {
        let handler = logHandler()
        return {
            // The core needs the database's directory to exist; the file itself is created by the core (mode 0600).
            if let path = configuration.databasePath, !path.isEmpty {
                try? FileManager.default.createDirectory(at: URL(fileURLWithPath: path).deletingLastPathComponent(),
                                                         withIntermediateDirectories: true,
                                                         attributes: [.posixPermissions: 0o700])
            }
            return try retryWhileAlreadyExists {
                try create(configuration) { cfg, status, persistence in
                    try RealEngineClient(configuration: cfg, tlsStatus: status, persistenceStatus: persistence, logHandler: handler)
                }
            }
        }
    }
}
