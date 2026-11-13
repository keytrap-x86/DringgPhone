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
    func setRegistered(_ registered: Bool, for id: AccountID) throws
    func makeCall(account: AccountID, to destination: String) throws -> CallID
    func answer(_ call: CallID) throws
    func hangUp(_ call: CallID) throws
    func setHold(_ hold: Bool, for call: CallID) throws
    func setMute(_ mute: Bool, for call: CallID) throws
    func sendDTMF(_ digits: String, for call: CallID) throws
    /// Blocks about 1 s. Never call on the main thread.
    func shutdown()
}

/// Creates the engine client. Runs off the main actor (engine creation can block).
public typealias EngineFactory = @Sendable () throws -> any EngineClient

public struct RealEngineClient: EngineClient {
    private let engine: Engine
    public var events: AsyncStream<Event> { engine.events }

    public init(configuration: EngineConfiguration, logHandler: (@Sendable (LogLevel, String) -> Void)? = nil) throws {
        engine = try Engine(configuration: configuration, logHandler: logHandler)
    }

    public func addAccount(_ config: AccountConfiguration) throws -> AccountID { try engine.addAccount(config) }
    public func removeAccount(_ id: AccountID) throws { try engine.removeAccount(id) }
    public func setRegistered(_ registered: Bool, for id: AccountID) throws { try engine.setRegistered(registered, for: id) }
    public func makeCall(account: AccountID, to destination: String) throws -> CallID { try engine.makeCall(account: account, to: destination) }
    public func answer(_ call: CallID) throws { try engine.answer(call) }
    public func hangUp(_ call: CallID) throws { try engine.hangUp(call) }
    public func setHold(_ hold: Bool, for call: CallID) throws { try engine.setHold(hold, for: call) }
    public func setMute(_ mute: Bool, for call: CallID) throws { try engine.setMute(mute, for: call) }
    public func sendDTMF(_ digits: String, for call: CallID) throws { try engine.sendDTMF(digits, for: call) }
    public func shutdown() { engine.shutdown() }
}

public enum EngineSetup {
    static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "core")

    /// Engine configuration for the app. TLS is enabled only when a CA bundle path is supplied; there is
    /// deliberately no way to disable verification here (`tlsInsecureSkipVerify` is never set).
    /// TLS accounts need the core to load a trust store (CORE-013), so the app passes no bundle today.
    public static func configuration(caBundlePath: String? = nil, nullAudio: Bool = false) -> EngineConfiguration {
        var c = EngineConfiguration()
        c.userAgent = "DringgPhone-macOS"
        c.nullAudio = nullAudio
        if let caBundlePath, !caBundlePath.isEmpty {
            c.enableTLS = true
            c.tlsCAFile = caBundlePath
        }
        return c
    }

    /// Factory for the real engine. Retries briefly on `.alreadyExists`, which the binding documents can
    /// happen right after a previous engine was dropped.
    public static func factory(_ configuration: EngineConfiguration) -> EngineFactory {
        return {
            let deadline = Date().addingTimeInterval(5)
            while true {
                do {
                    return try RealEngineClient(configuration: configuration, logHandler: { level, message in
                        // Core messages are treated as private in the unified log.
                        switch level {
                        case .error: log.error("\(message, privacy: .private)")
                        case .warn: log.warning("\(message, privacy: .private)")
                        default: log.debug("\(message, privacy: .private)")
                        }
                    })
                } catch let e as DringgError where e.code == .alreadyExists && Date() < deadline {
                    Thread.sleep(forTimeInterval: 0.05)
                }
            }
        }
    }
}
