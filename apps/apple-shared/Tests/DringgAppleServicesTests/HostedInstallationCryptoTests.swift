import CryptoKit
import DringgAppleServices
@testable import DringgAppCore
import Foundation
import Testing

struct HostedInstallationCryptoTests {
    @Test func standardP256EnrollmentProofAndAccountVector() throws {
        let crypto = HostedInstallationCrypto()
        let privateKey = try crypto.makePrivateKey()
        let publicKey = try P256.Signing.PublicKey(derRepresentation: crypto.publicKey(for: privateKey))
        let payload = Data("DRINGGPHONE-DEVICE-ENROLLMENT-V1\nfixture\n".utf8)
        let signature = try P256.Signing.ECDSASignature(derRepresentation: crypto.sign(payload, privateKey: privateKey))
        #expect(publicKey.isValidSignature(signature, for: payload))
        #expect(!publicKey.isValidSignature(signature, for: Data("other installation".utf8)))
        let settings = StoredAccount(username: "Alice", domain: "SIP.EXAMPLE.COM.:5061")
        #expect(try HostedAccountIdentity.proof(settings: settings, password: "sëcret", cryptography: crypto) == "4b717a03faac0a89b3d5a4a828af8082818949ce08e0f0a9aa24ef36a798126d")
    }
}
