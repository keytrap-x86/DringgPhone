import CryptoKit
import DringgAppCore
import Foundation

/// Standard P-256 installation proofs and SHA-256 account identities, shared by the native Apple clients.
public struct HostedInstallationCrypto: HostedInstallationCryptography {
    public init() {}
    public func makePrivateKey() throws -> Data { P256.Signing.PrivateKey().rawRepresentation }
    public func publicKey(for privateKey: Data) throws -> Data {
        try P256.Signing.PrivateKey(rawRepresentation: privateKey).publicKey.derRepresentation
    }
    public func sign(_ payload: Data, privateKey: Data) throws -> Data {
        try P256.Signing.PrivateKey(rawRepresentation: privateKey).signature(for: payload).derRepresentation
    }
    public func sha256(_ data: Data) -> String { SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined() }
}
