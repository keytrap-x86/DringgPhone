import DringgAppCore
import Foundation
import Security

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
        let attrs: [String: Any] = [
            kSecValueData as String: data,
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
        ]
        let update = SecItemUpdate(baseQuery(account) as CFDictionary, attrs as CFDictionary)
        if update == errSecSuccess { return }
        guard update == errSecItemNotFound else { throw fail("update", update) }
        var add = baseQuery(account)
        add[kSecValueData as String] = data
        add[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        let status = SecItemAdd(add as CFDictionary, nil)
        if status == errSecDuplicateItem {
            let retry = SecItemUpdate(baseQuery(account) as CFDictionary, attrs as CFDictionary)
            guard retry == errSecSuccess else { throw fail("update", retry) }
            return
        }
        guard status == errSecSuccess else { throw fail("add", status) }
    }

    public func deletePassword(for account: UUID) throws {
        let status = SecItemDelete(baseQuery(account) as CFDictionary)
        guard status == errSecSuccess || status == errSecItemNotFound else { throw fail("delete", status) }
    }
}
