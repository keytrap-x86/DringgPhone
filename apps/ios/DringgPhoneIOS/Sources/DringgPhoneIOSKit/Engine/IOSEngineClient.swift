import DringgAppCore
import DringgKit
import Foundation
import os

/// The iOS-specific engine controls used by CallKit and audio-session wiring: the CallKit audio-session switch
/// (`Engine.setAudioSessionActive`) and rejecting a call with a chosen SIP status (CallKit refused to show it).
public protocol IOSEngineExtras: Sendable {
    func setAudioSessionActive(_ active: Bool) throws
    func reject(_ call: CallID, sipStatus: Int32) throws
}

extension RealEngineClient: IOSEngineExtras {}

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
        let hasCA = configuration.tlsCAFile != nil
        let tlsDisabled = tlsUnavailableReason
        @Sendable func fallbackReason(_ raw: String) -> String {
            hasCA ? L("the gateway CA certificate could not be used: \(raw)") : raw
        }
        return {
            try EngineSetup.retryWhileAlreadyExists {
                let client = try EngineSetup.create(
                    configuration,
                    tlsDisabledReason: tlsDisabled,
                    tlsFallbackReason: fallbackReason
                ) { cfg, tls, persistence in
                    let engine = try make(cfg)
                    let client = RealEngineClient(engine: engine, tlsStatus: tls, persistenceStatus: persistence)
                    if case .enabled(let path) = persistence {
                        protectDatabaseFiles(at: path)
                    }
                    return client
                }
                if let extras = client as? any IOSEngineExtras {
                    box.client = extras
                }
                return client
            }
        }
    }

    /// Core messages go to the unified log as private (as in the macOS app) and into the in-memory ring shown by Settings >
    /// Diagnostics. Runs on core threads: it only logs and appends under a lock; it NEVER calls the engine (dringg.h forbids
    /// it, and any dg_* call from there fails with INVALID_STATE).
    public static func logHandler(buffer: LogRingBuffer?) -> @Sendable (LogLevel, String) -> Void {
        guard let buffer else { return EngineSetup.logHandler() }
        return EngineSetup.logHandler { level, message in
            buffer.append(level, message)
        }
    }
}
