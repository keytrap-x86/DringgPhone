@testable import DringgKit
import Security
import XCTest
@testable import DringgAppCore
@testable import DringgAppleServices

// MARK: Keychain (real)

final class KeychainSecretStoreTests: XCTestCase {
    /// Uses the REAL login Keychain with a unique throwaway service and removes the item afterwards.
    func testRoundTripAgainstRealKeychain() throws {
        let service = "org.dringg.phone.test.\(UUID().uuidString)"
        let store = KeychainSecretStore(service: service)
        let account = UUID()
        defer { try? store.deletePassword(for: account) }

        XCTAssertNil(try readOrSkip(store, account), "fresh item must not exist")
        do { try store.setPassword("first-secret", for: account) } catch let e as SecretStoreError {
            if let s = e.status, [errSecNotAvailable, errSecInteractionNotAllowed, errSecMissingEntitlement, -25308].contains(OSStatus(s)) {
                throw XCTSkip("Keychain unavailable in this environment: \(e)")
            }
            throw e
        }
        XCTAssertEqual(try store.password(for: account), "first-secret")
        try store.setPassword("second-secret", for: account)           // update path
        XCTAssertEqual(try store.password(for: account), "second-secret")
        try store.deletePassword(for: account)
        XCTAssertNil(try store.password(for: account))
        try store.deletePassword(for: account)                          // deleting a missing item is not an error
        print("KEYCHAIN TEST RAN against the real Keychain (service \(service))")
    }

    private func readOrSkip(_ s: KeychainSecretStore, _ a: UUID) throws -> String? {
        do { return try s.password(for: a) } catch let e as SecretStoreError {
            if let st = e.status, [errSecNotAvailable, errSecInteractionNotAllowed, errSecMissingEntitlement].contains(OSStatus(st)) {
                throw XCTSkip("Keychain unavailable in this environment: \(e)")
            }
            throw e
        }
    }

    func testErrorsAreSurfacedNotIgnored() {
        let store = InMemorySecretStore()
        store.failure = SecretStoreError(operation: "read", status: -25293, message: "denied")
        XCTAssertThrowsError(try store.password(for: UUID()))
        XCTAssertFalse(String(describing: store.failure!).contains("secret"))
    }
}
