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
            .init(isEncrypted: true, text: L("Signalling: TLS"),
                  detail: L("Call setup (SIP) is encrypted with TLS and the server certificate is verified. This says nothing about the audio: only SRTP protects that."),
                  symbol: "network.badge.shield.half.filled")
        case .udp, .tcp:
            .init(isEncrypted: false, text: L("Signalling: unencrypted"),
                  detail: L("Call setup (SIP) is sent without encryption. This says nothing about the audio: only SRTP protects that."),
                  symbol: "network")
        }
    }
}

public enum StoredSRTP: String, Codable, Sendable, CaseIterable { case disabled, optional, mandatory
    public var mode: SRTPMode { switch self { case .disabled: .disabled; case .optional: .optional; case .mandatory: .mandatory } }
    public var label: String { switch self { case .disabled: L("Off"); case .optional: L("Optional"); case .mandatory: L("Mandatory") } }
}

/// The non-secret settings of one account. There is deliberately NO password field. Persisted by the core as a
/// `SavedAccount` (see `init(saved:hasPassword:)` and `saved()`).
public struct StoredAccount: Sendable, Hashable, Identifiable {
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
    /// True when a password was saved to the secret store for this account. Not stored by the core (no such field):
    /// at launch it is derived from the Keychain (an item exists for `id`).
    public var hasPassword: Bool
    /// List order in the core database (ascending). Assigned by the store; the form never touches it.
    public var sortOrder: Int32

    public init(id: UUID = UUID(), displayName: String? = nil, username: String, domain: String, authUsername: String? = nil,
                outboundProxy: String? = nil, transport: StoredTransport = .udp, srtp: StoredSRTP = .disabled,
                registrationExpirySeconds: UInt32 = 0, srtpAllowInsecureSignaling: Bool = false,
                enabled: Bool = true, hasPassword: Bool = false, sortOrder: Int32 = 0) {
        self.id = id; self.displayName = displayName; self.username = username; self.domain = domain
        self.authUsername = authUsername; self.outboundProxy = outboundProxy; self.transport = transport; self.srtp = srtp
        self.registrationExpirySeconds = registrationExpirySeconds
        self.srtpAllowInsecureSignaling = srtpAllowInsecureSignaling; self.enabled = enabled; self.hasPassword = hasPassword
        self.sortOrder = sortOrder
    }

    public var title: String { AccountTitle.make(displayName: displayName, username: username, domain: domain) }

    /// Engine configuration; the password is attached here, transiently, and nowhere else.
    public func configuration(password: String?) -> AccountConfiguration {
        var c = AccountConfiguration(username: username, domain: domain)
        c.displayName = displayName; c.authUsername = authUsername; c.outboundProxy = outboundProxy
        c.password = password
        c.transport = transport.transport; c.srtp = srtp.mode
        c.registrationExpirySeconds = registrationExpirySeconds
        c.registerOnAdd = enabled
        c.uuid = id   // labels the core's call history rows with this account
        c.srtpAllowInsecureSignaling = srtpAllowInsecureSignaling
        return c
    }

    // MARK: core database mapping

    /// The settings as the core stores them. Never carries a secret: `SavedAccount` has no password field.
    public func saved() -> SavedAccount {
        SavedAccount(uuid: id, displayName: displayName, username: username, domain: domain, authUsername: authUsername,
                     outboundProxy: outboundProxy, transport: { switch transport { case .udp: .udp; case .tcp: .tcp; case .tls: .tls } }(),
                     srtp: { switch srtp { case .disabled: .disabled; case .optional: .optional; case .mandatory: .mandatory } }(),
                     srtpAllowInsecureSignaling: srtpAllowInsecureSignaling, registrationExpiry: registrationExpirySeconds,
                     enabled: enabled, sortOrder: sortOrder)
    }

    /// `nil` for a row without a valid uuid (cannot happen for rows the core returns). A transport value this app does
    /// not know falls back to UDP; an unknown SRTP mode falls back to the strictest one (mandatory), never to "off".
    public init?(saved s: SavedAccount, hasPassword: Bool) {
        guard let uuid = s.uuid else { return nil }
        let t: StoredTransport = { switch s.transport { case .tcp: .tcp; case .tls: .tls; default: .udp } }()
        let r: StoredSRTP = { switch s.srtp { case .disabled: .disabled; case .optional: .optional; default: .mandatory } }()
        self.init(id: uuid, displayName: s.displayName, username: s.username, domain: s.domain, authUsername: s.authUsername,
                  outboundProxy: s.outboundProxy, transport: t, srtp: r, registrationExpirySeconds: s.registrationExpiry,
                  srtpAllowInsecureSignaling: s.srtpAllowInsecureSignaling, enabled: s.enabled, hasPassword: hasPassword,
                  sortOrder: s.sortOrder)
    }
}
