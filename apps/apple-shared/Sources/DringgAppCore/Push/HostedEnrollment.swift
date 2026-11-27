import Foundation

/// Cryptography is provided by native Apple services; shared state stays independent of system services.
public protocol HostedInstallationCryptography: Sendable {
    func makePrivateKey() throws -> Data
    func publicKey(for privateKey: Data) throws -> Data
    func sign(_ payload: Data, privateKey: Data) throws -> Data
    func sha256(_ data: Data) -> String
}

/// A private installation identity. Its key and bearer are committed to Keychain before enrollment starts.
/// Retrying a lost response proves possession of the same key instead of creating another installation.
struct HostedInstallationIdentity: Codable, Sendable, CustomStringConvertible, CustomDebugStringConvertible {
    let version: Int
    let privateKey: String
    let bearer: String
    var clientNonce: String? = nil
    var pending: HostedEnrollmentProof? = nil
    var retryNotBefore: TimeInterval? = nil
    var description: String { "HostedInstallationIdentity(<redacted>)" }
    var debugDescription: String { description }

    static func make(cryptography: any HostedInstallationCryptography) throws -> Self {
        Self(version: 1, privateKey: try cryptography.makePrivateKey().base64EncodedString(), bearer: "dpi_" + randomNonce(), clientNonce: randomNonce())
    }

    func validated(cryptography: any HostedInstallationCryptography) throws -> Data {
        guard version == 1, let raw = Data(base64Encoded: privateKey), raw.count == 32,
              bearer.range(of: "^dpi_[A-Za-z0-9_-]{43}$", options: .regularExpression) != nil,
              let publicKey = try? cryptography.publicKey(for: raw), publicKey.count <= 128,
              clientNonce.map(Self.validNonce) ?? true,
              retryNotBefore.map({ $0.isFinite && $0 >= 0 }) ?? true,
              pending.map({ $0.isValid }) ?? true else { throw HostedGatewayError.storage }
        return raw
    }

    mutating func prepareClientNonce() { if clientNonce == nil { clientNonce = Self.randomNonce() } }
    mutating func abandonExpiredProof() {
        clientNonce = Self.randomNonce(); pending = nil; retryNotBefore = nil
    }

    /// The caller commits this proof before completion. Exact DER signature reuse also recovers a lost success response.
    func prepareProof(transport: any HostedGatewayTransport, cryptography: any HostedInstallationCryptography, deviceName: String) async throws -> HostedEnrollmentProof {
        let key = try validated(cryptography: cryptography)
        let publicKey = try cryptography.publicKey(for: key)
        let fingerprint = cryptography.sha256(publicKey)
        let bearerHash = cryptography.sha256(Data(bearer.utf8))
        guard let clientNonce else { throw HostedGatewayError.storage }
        let beginBody = try JSONSerialization.data(withJSONObject: ["public_key": publicKey.hostedBase64URL,
            "client_nonce": clientNonce, "bearer_hash": bearerHash, "installation_name": deviceName])
        struct Challenge: Decodable { let challenge_id: String; let nonce: String; let expires_at: TimeInterval }
        let bytes = try await transport.request(method: "POST", path: "/v1/enrollment/begin", bearer: nil, body: beginBody)
        let challenge = try JSONDecoder().decode(Challenge.self, from: bytes)
        guard challenge.challenge_id.range(of: "^dge_[0-9a-f]{32}$", options: .regularExpression) != nil,
              Self.validNonce(challenge.nonce),
              challenge.expires_at > Date().timeIntervalSince1970,
              challenge.expires_at <= Date().addingTimeInterval(180).timeIntervalSince1970 else { throw HostedGatewayError.invalidResponse }
        let payload = "DRINGGPHONE-DEVICE-ENROLLMENT-V1\nhttps://phone.dringg.com\n\(challenge.challenge_id)\n\(challenge.nonce)\n\(fingerprint)\n\(clientNonce)\n\(bearerHash)\n"
        let signature = try cryptography.sign(Data(payload.utf8), privateKey: key)
        return HostedEnrollmentProof(challengeID: challenge.challenge_id, signature: signature.hostedBase64URL, expiresAt: challenge.expires_at)
    }

    func complete(transport: any HostedGatewayTransport) async throws -> HostedSession {
        guard let pending, pending.isValid else { throw HostedGatewayError.storage }
        let completeBody = try JSONSerialization.data(withJSONObject: ["challenge_id": pending.challengeID, "signature": pending.signature], options: [.sortedKeys])
        let completed = try await transport.request(method: "POST", path: "/v1/enrollment/complete", bearer: nil, body: completeBody)
        struct Completion: Decodable { let installation_id: String; let tenant_id: String }
        let response = try JSONDecoder().decode(Completion.self, from: completed)
        return try HostedSession(installationID: response.installation_id, tenantID: response.tenant_id, bearer: bearer).validated()
    }

    private static func randomNonce() -> String {
        var random = SystemRandomNumberGenerator()
        return Data((0..<32).map { _ in UInt8.random(in: .min ... .max, using: &random) }).hostedBase64URL
    }

    private static func validNonce(_ value: String) -> Bool {
        guard value.range(of: "^[A-Za-z0-9_-]{43}$", options: .regularExpression) != nil,
              let data = Data(base64Encoded: value.replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/") + "=")
        else { return false }
        return data.count == 32 && data.hostedBase64URL == value
    }
}

/// Sensitive proof material is stored only beside the private identity in Keychain, never in diagnostics.
struct HostedEnrollmentProof: Codable, Sendable, CustomStringConvertible, CustomDebugStringConvertible {
    let challengeID: String
    let signature: String
    let expiresAt: TimeInterval
    var isValid: Bool {
        challengeID.range(of: "^dge_[0-9a-f]{32}$", options: .regularExpression) != nil
            && signature.range(of: "^[A-Za-z0-9_-]{11,96}$", options: .regularExpression) != nil
            && expiresAt.isFinite && expiresAt > 0
    }
    var description: String { "HostedEnrollmentProof(<redacted>)" }
    var debugDescription: String { description }
}

private extension Data {
    var hostedBase64URL: String {
        base64EncodedString().replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
    }
}
