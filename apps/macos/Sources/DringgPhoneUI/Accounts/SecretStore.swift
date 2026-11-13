import Foundation
import Security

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

/// Generic-password items: service from `AppIdentity` (`org.dringg.phone.sip` for the production bundle), account key = the stable account UUID.
public struct KeychainSecretStore: SecretStore {
    /// Derived from the bundle identifier (`org.dringg.phone` -> `org.dringg.phone.sip`, a dev copy gets its own service).
    public static var defaultService: String { AppIdentity.current.keychainService }
    public let service: String

    public init(service: String = KeychainSecretStore.defaultService) { self.service = service }

    private func baseQuery(_ account: UUID) -> [String: Any] {
        [kSecClass as String: kSecClassGenericPassword,
         kSecAttrService as String: service,
         kSecAttrAccount as String: account.uuidString]
    }

    private func fail(_ operation: String, _ status: OSStatus) -> SecretStoreError {
        let text = SecCopyErrorMessageString(status, nil) as String? ?? "unknown error"
        return SecretStoreError(operation: operation, status: status, message: text)
    }

    public func password(for account: UUID) throws -> String? {
        var q = baseQuery(account)
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        var out: CFTypeRef?
        let status = SecItemCopyMatching(q as CFDictionary, &out)
        if status == errSecItemNotFound { return nil }
        guard status == errSecSuccess else { throw fail("read", status) }
        guard let data = out as? Data, let s = String(data: data, encoding: .utf8) else {
            throw SecretStoreError(operation: "read", message: "stored item is not valid UTF-8 text")
        }
        return s
    }

    public func setPassword(_ password: String, for account: UUID) throws {
        let data = Data(password.utf8)
        let update = SecItemUpdate(baseQuery(account) as CFDictionary,
                                   [kSecValueData as String: data] as CFDictionary)
        if update == errSecSuccess { return }
        guard update == errSecItemNotFound else { throw fail("update", update) }
        var add = baseQuery(account)
        add[kSecValueData as String] = data
        add[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        let status = SecItemAdd(add as CFDictionary, nil)
        guard status == errSecSuccess else { throw fail("add", status) }
    }

    public func deletePassword(for account: UUID) throws {
        let status = SecItemDelete(baseQuery(account) as CFDictionary)
        guard status == errSecSuccess || status == errSecItemNotFound else { throw fail("delete", status) }
    }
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
