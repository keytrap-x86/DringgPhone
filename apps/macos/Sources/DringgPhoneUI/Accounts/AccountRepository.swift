import DringgKit
import Foundation

public enum StoredTransport: String, Codable, Sendable, CaseIterable { case udp, tcp, tls
    public var transport: Transport { switch self { case .udp: .udp; case .tcp: .tcp; case .tls: .tls } }
    public var label: String { rawValue.uppercased() }
}
/// How the SIP signalling of an account is protected. Says nothing about the media (see the SRTP lock on a call).
public struct SignallingSecurity: Equatable, Sendable {
    public let isEncrypted: Bool
    public let text: String
    public let detail: String
    public let symbol: String
    public static func make(_ t: StoredTransport) -> SignallingSecurity {
        switch t {
        case .tls:
            .init(isEncrypted: true, text: "Signalling: TLS",
                  detail: "Call setup (SIP) is encrypted with TLS and the server certificate is verified. This says nothing about the audio: only SRTP protects that.",
                  symbol: "network.badge.shield.half.filled")
        case .udp, .tcp:
            .init(isEncrypted: false, text: "Signalling: unencrypted",
                  detail: "Call setup (SIP) is sent without encryption. This says nothing about the audio: only SRTP protects that.",
                  symbol: "network")
        }
    }
}

public enum StoredSRTP: String, Codable, Sendable, CaseIterable { case disabled, optional, mandatory
    public var mode: SRTPMode { switch self { case .disabled: .disabled; case .optional: .optional; case .mandatory: .mandatory } }
    public var label: String { switch self { case .disabled: "Off"; case .optional: "Optional"; case .mandatory: "Mandatory" } }
}

/// The non-secret settings of one account. There is deliberately NO password field.
public struct StoredAccount: Codable, Sendable, Hashable, Identifiable {
    /// Stable identity; also the Keychain account key.
    public var id: UUID
    public var displayName: String?
    public var username: String
    public var domain: String
    public var authUsername: String?
    public var outboundProxy: String?
    public var transport: StoredTransport
    public var srtp: StoredSRTP
    /// 0 = core default.
    public var registrationExpirySeconds: UInt32
    public var srtpAllowInsecureSignaling: Bool
    /// Enabled = registered with the server; disabled = kept but unregistered.
    public var enabled: Bool
    /// True when a password was saved to the secret store for this account.
    public var hasPassword: Bool

    public init(id: UUID = UUID(), displayName: String? = nil, username: String, domain: String, authUsername: String? = nil,
                outboundProxy: String? = nil, transport: StoredTransport = .udp, srtp: StoredSRTP = .disabled,
                registrationExpirySeconds: UInt32 = 0, srtpAllowInsecureSignaling: Bool = false,
                enabled: Bool = true, hasPassword: Bool = false) {
        self.id = id; self.displayName = displayName; self.username = username; self.domain = domain
        self.authUsername = authUsername; self.outboundProxy = outboundProxy; self.transport = transport; self.srtp = srtp
        self.registrationExpirySeconds = registrationExpirySeconds
        self.srtpAllowInsecureSignaling = srtpAllowInsecureSignaling; self.enabled = enabled; self.hasPassword = hasPassword
    }

    public var title: String { displayName.flatMap { $0.isEmpty ? nil : $0 } ?? "\(username)@\(domain)" }

    /// Engine configuration; the password is attached here, transiently, and nowhere else.
    public func configuration(password: String?) -> AccountConfiguration {
        var c = AccountConfiguration(username: username, domain: domain)
        c.displayName = displayName; c.authUsername = authUsername; c.outboundProxy = outboundProxy
        c.password = password
        c.transport = transport.transport; c.srtp = srtp.mode
        c.registrationExpirySeconds = registrationExpirySeconds
        c.registerOnAdd = enabled
        c.srtpAllowInsecureSignaling = srtpAllowInsecureSignaling
        return c
    }
}

/// Persists the non-secret account settings as JSON in Application Support/DringgPhone/accounts.json.
///
/// INTERIM: this is an app-side store until the core's SQLite persistence (CORE-021, ADR 0004) exists;
/// then the core owns account settings and this type goes away. Passwords never touch it.
public struct AccountRepository: Sendable {
    public let fileURL: URL
    private struct Document: Codable { var version = 1; var accounts: [StoredAccount] }

    public init(directory: URL) { fileURL = directory.appendingPathComponent("accounts.json") }

    /// `~/Library/Application Support/DringgPhone` for the production bundle; other bundle identifiers get their own folder.
    public static var defaultDirectory: URL { AppIdentity.current.applicationSupportDirectory() }

    /// Empty when the file does not exist. A corrupt file is moved aside (`accounts.corrupt.json`) and reported,
    /// so the next save cannot silently destroy it.
    public func load() throws -> [StoredAccount] {
        guard FileManager.default.fileExists(atPath: fileURL.path) else { return [] }
        let data = try Data(contentsOf: fileURL)
        do {
            return try JSONDecoder().decode(Document.self, from: data).accounts
        } catch {
            let aside = fileURL.deletingLastPathComponent().appendingPathComponent("accounts.corrupt.json")
            try? FileManager.default.removeItem(at: aside)
            try? FileManager.default.moveItem(at: fileURL, to: aside)
            throw RepositoryError.corrupt(movedTo: aside.lastPathComponent)
        }
    }

    public func save(_ accounts: [StoredAccount]) throws {
        let dir = fileURL.deletingLastPathComponent()
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        let enc = JSONEncoder()
        enc.outputFormatting = [.prettyPrinted, .sortedKeys]
        let data = try enc.encode(Document(accounts: accounts))
        try data.write(to: fileURL, options: .atomic)
        try? FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: fileURL.path)
    }
}

public enum RepositoryError: Error, Sendable, Equatable, CustomStringConvertible {
    case corrupt(movedTo: String)
    public var description: String {
        switch self { case .corrupt(let n): "The saved account list could not be read. It was kept as \(n)." }
    }
}
