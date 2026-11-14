import Foundation

/// Where SIP passwords live. Passwords exist only here and transiently in memory on their way to the engine:
/// never in UserDefaults, logs, the repository JSON or `AppState`.
public protocol SecretStore: Sendable {
    /// nil when no item exists. Other failures throw (never silently ignored).
    func password(for account: UUID) throws -> String?
    func setPassword(_ password: String, for account: UUID) throws
    /// A missing item is not an error.
    func deletePassword(for account: UUID) throws
}

public struct SecretStoreError: Error, Sendable, Equatable, CustomStringConvertible {
    public let operation: String
    public let status: Int32?
    public let message: String
    public init(operation: String, status: Int32? = nil, message: String) {
        self.operation = operation; self.status = status; self.message = message
    }
    /// Never contains the secret, only the operation and the OS status text.
    public var description: String { "Keychain \(operation) failed: \(message)" + (status.map { " (OSStatus \($0))" } ?? "") }
}

/// In-memory store for tests and previews, with failure injection.
public final class InMemorySecretStore: SecretStore, @unchecked Sendable {
    private let lock = NSLock()
    private var items: [UUID: String] = [:]
    private var _failure: SecretStoreError?

    public init() {}

    /// When set, every operation throws it.
    public var failure: SecretStoreError? {
        get { lock.lock(); defer { lock.unlock() }; return _failure }
        set { lock.lock(); _failure = newValue; lock.unlock() }
    }
    public var count: Int { lock.lock(); defer { lock.unlock() }; return items.count }

    public func password(for account: UUID) throws -> String? {
        lock.lock(); defer { lock.unlock() }
        if let f = _failure { throw f }
        return items[account]
    }
    public func setPassword(_ password: String, for account: UUID) throws {
        lock.lock(); defer { lock.unlock() }
        if let f = _failure { throw f }
        items[account] = password
    }
    public func deletePassword(for account: UUID) throws {
        lock.lock(); defer { lock.unlock() }
        if let f = _failure { throw f }
        items[account] = nil
    }
}
