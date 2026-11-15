import DringgKit
import Foundation

// PUSH-002: the "Background calls" settings (ADR 0014). The gateway account is an ORDINARY saved account (core database,
// password in the Keychain under its id) flagged "via gateway" by these settings: TLS, SRTP mandatory, and the RFC 8599
// push parameters of this device. Enabling it does not touch any other account: it neither replaces nor disables a
// direct registration to a provider.

/// The non-secret settings of the Background calls section. The password lives in the secret store under `accountID`.
public struct GatewaySettings: Codable, Sendable, Equatable {
    public var enabled: Bool
    /// The gateway's host name or IP literal (IPv6 without brackets is accepted and bracketed in `domain`).
    public var host: String
    public var port: UInt16
    /// The gateway-only phone username (`PHONE_USERNAME` of the gateway), not the provider account.
    public var username: String
    /// The saved account that is "via gateway" (also the Keychain key of its password).
    public var accountID: UUID

    public static let defaultPort: UInt16 = 5061

    public init(enabled: Bool = false, host: String = "", port: UInt16 = GatewaySettings.defaultPort, username: String = "",
                accountID: UUID = UUID()) {
        self.enabled = enabled; self.host = host; self.port = port; self.username = username; self.accountID = accountID
    }

    /// "host:port" for the account's domain ("[v6]:port" for an IPv6 literal).
    public var domain: String {
        let h = host.trimmingCharacters(in: .whitespaces)
        return (h.contains(":") && !h.hasPrefix("[") ? "[\(h)]" : h) + ":\(port)"
    }

    /// Why the settings cannot be used yet, nil when they can. The core validates the final syntax again.
    public var problem: String? {
        let h = host.trimmingCharacters(in: .whitespaces)
        if h.isEmpty { return L("Enter the gateway address.") }
        let allowed = CharacterSet(charactersIn: "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.-:[]")
        if h.unicodeScalars.contains(where: { !allowed.contains($0) }) { return L("The gateway address may only contain letters, digits, '.', '-' and ':'.") }
        if port == 0 { return L("Enter the gateway port (1-65535).") }
        let u = username.trimmingCharacters(in: .whitespaces)
        if u.isEmpty { return L("Enter the gateway username.") }
        if u.contains(where: { " <>\"@;:?/\\#".contains($0) }) { return L("The username contains a character that is not allowed.") }
        return nil
    }

    /// The ordinary account entry that registers to the gateway: TLS, SRTP mandatory, registered while enabled.
    public func account() -> StoredAccount {
        StoredAccount(id: accountID, displayName: L("Background calls (gateway)"), username: username.trimmingCharacters(in: .whitespaces),
                      domain: domain, transport: .tls, srtp: .mandatory, registrationExpirySeconds: 0,
                      srtpAllowInsecureSignaling: false, enabled: enabled)
    }

    /// Parses "host", "host:port", "[v6]:port" or "v6" into host and port (default port when none is given).
    public static func split(address: String) -> (host: String, port: UInt16)? {
        let a = address.trimmingCharacters(in: .whitespaces)
        guard !a.isEmpty else { return nil }
        if a.hasPrefix("[") {
            guard let close = a.firstIndex(of: "]") else { return nil }
            let host = String(a[a.index(after: a.startIndex)..<close])
            let rest = a[a.index(after: close)...]
            if rest.isEmpty { return (host, defaultPort) }
            guard rest.hasPrefix(":"), let p = UInt16(rest.dropFirst()), p > 0 else { return nil }
            return (host, p)
        }
        let colons = a.filter { $0 == ":" }.count
        if colons == 1, let i = a.lastIndex(of: ":") {
            guard let p = UInt16(a[a.index(after: i)...]), p > 0 else { return nil }
            return (String(a[..<i]), p)
        }
        return (a, defaultPort)   // a host name, IPv4, or a bare IPv6 literal
    }
}

/// Where the Background calls settings are kept (UserDefaults JSON; no secret in it).
public protocol GatewaySettingsStoring: Sendable {
    func load() -> GatewaySettings?
    func save(_ settings: GatewaySettings)
}

public final class UserDefaultsGatewaySettingsStore: GatewaySettingsStoring, @unchecked Sendable {
    private let defaults: UserDefaults
    private let key: String
    public init(defaults: UserDefaults = .standard, identity: AppIdentity = .current) {
        self.defaults = defaults
        key = identity.defaultsKey("backgroundCallsGateway")
    }
    public func load() -> GatewaySettings? {
        guard let data = defaults.data(forKey: key) else { return nil }
        return try? JSONDecoder().decode(GatewaySettings.self, from: data)
    }
    public func save(_ settings: GatewaySettings) {
        if let data = try? JSONEncoder().encode(settings) { defaults.set(data, forKey: key) }
    }
}

/// The APNs VoIP push parameters of this app: pn-param needs the Team ID, which is read at run time (never hard-coded).
public enum VoIPPushIdentity {
    /// The Team ID from the `AppIdentifierPrefix` Info.plist value ("ABCDE12345." after build-setting substitution), nil
    /// when it is missing, unsubstituted or not 10 upper-case letters/digits (e.g. an unsigned simulator build).
    public static func teamID(appIdentifierPrefix: String?) -> String? {
        guard var p = appIdentifierPrefix?.trimmingCharacters(in: .whitespaces), !p.isEmpty else { return nil }
        if p.hasSuffix(".") { p.removeLast() }
        guard p.count == 10, p.allSatisfy({ ($0.isASCII && $0.isUppercase) || $0.isNumber && $0.isASCII }) else { return nil }
        return p
    }

    /// The device token as lower-case hex (pn-prid).
    public static func hex(_ token: Data) -> String { token.map { String(format: "%02x", $0) }.joined() }

    /// The push parameters, or nil while anything is missing (no token yet, no Team ID, no bundle id).
    public static func parameters(token: Data?, teamID: String?, bundleID: String?) -> PushParameters? {
        guard let token, !token.isEmpty, let teamID, let bundleID, !bundleID.isEmpty else { return nil }
        return .apnsVoIP(teamID: teamID, bundleID: bundleID, deviceToken: token)
    }
}

/// The gateway's CA certificate (the `ca.crt` made by `gen-cert.sh`), imported as a file or pasted as PEM.
public enum GatewayCertificate {
    public enum ImportError: Error, Equatable, CustomStringConvertible {
        case empty, notACertificate, tooLarge
        public var description: String {
            switch self {
            case .empty: L("The file is empty.")
            case .notACertificate: L("This is not a certificate (expected a PEM \"BEGIN CERTIFICATE\" block or a DER .cer/.crt file).")
            case .tooLarge: L("The file is too large for a CA certificate.")
            }
        }
    }

    /// PEM text containing only the certificate blocks of `data` (PEM, or a single DER certificate which is converted).
    /// Private keys or other PEM blocks in the input are dropped, never stored.
    public static func normalizedPEM(_ data: Data) -> Result<String, ImportError> {
        if data.isEmpty { return .failure(.empty) }
        if data.count > 256 * 1024 { return .failure(.tooLarge) }
        if let text = String(data: data, encoding: .utf8), text.contains("-----BEGIN") {
            let blocks = certificateBlocks(text)
            return blocks.isEmpty ? .failure(.notACertificate) : .success(blocks.joined(separator: "\n") + "\n")
        }
        // DER: an ASN.1 SEQUENCE (0x30) with a long-form length is the minimum a certificate looks like.
        guard data.count > 64, data.first == 0x30 else { return .failure(.notACertificate) }
        return .success(pem(der: data))
    }

    static func certificateBlocks(_ text: String) -> [String] {
        let begin = "-----BEGIN CERTIFICATE-----", end = "-----END CERTIFICATE-----"
        var out: [String] = []
        var rest = Substring(text)
        while let b = rest.range(of: begin), let e = rest.range(of: end, range: b.upperBound..<rest.endIndex) {
            let body = rest[b.upperBound..<e.lowerBound].filter { !$0.isWhitespace }
            if let der = Data(base64Encoded: String(body)), der.first == 0x30 { out.append(pem(der: der).trimmingCharacters(in: .newlines)) }
            rest = rest[e.upperBound...]
        }
        return out
    }

    static func pem(der: Data) -> String {
        let b64 = der.base64EncodedString()
        var lines: [String] = []
        var i = b64.startIndex
        while i < b64.endIndex {
            let j = b64.index(i, offsetBy: 64, limitedBy: b64.endIndex) ?? b64.endIndex
            lines.append(String(b64[i..<j]))
            i = j
        }
        return "-----BEGIN CERTIFICATE-----\n" + lines.joined(separator: "\n") + "\n-----END CERTIFICATE-----\n"
    }
}

/// The status lines of the Background calls section (and the push part of Diagnostics).
public struct BackgroundCallsStatus: Sendable, Equatable {
    public var pushTokenPresent: Bool
    public var teamIDAvailable: Bool
    public var registration: RegistrationState?
    public var registrationReason: String
    public var engineTLSAvailable: Bool
    public var caInstalled: Bool
    public var diagnostics: PushDiagnostics

    public init(pushTokenPresent: Bool, teamIDAvailable: Bool, registration: RegistrationState?, registrationReason: String = "",
                engineTLSAvailable: Bool, caInstalled: Bool, diagnostics: PushDiagnostics) {
        self.pushTokenPresent = pushTokenPresent; self.teamIDAvailable = teamIDAvailable; self.registration = registration
        self.registrationReason = registrationReason; self.engineTLSAvailable = engineTLSAvailable; self.caInstalled = caInstalled
        self.diagnostics = diagnostics
    }

    /// (label, value) rows, in display order. `now` formats relative times.
    public func lines(now: Date) -> [(String, String)] {
        var rows: [(String, String)] = []
        rows.append((L("Push token"), pushTokenPresent ? L("Yes") : L("No")))
        if !teamIDAvailable { rows.append((L("Team ID"), L("Not available (unsigned build): push parameters cannot be sent"))) }
        rows.append((L("CA certificate"), caInstalled ? L("Installed") : L("Not installed")))
        if caInstalled && !engineTLSAvailable { rows.append(("TLS", L("Not active: restart the app after installing the certificate"))) }
        let reg: String
        switch registration {
        case nil: reg = L("Not added")
        case .registered?: reg = L("Registered")
        case .inProgress?: reg = L("Registering\u{2026}")
        case .failed?: reg = registrationReason.isEmpty ? L("Failed") : L("Failed: \(registrationReason)")
        case .some(.none): reg = L("Not registered")
        case .unknown(let v)?: reg = L("Unknown (\(Int(v)))")
        }
        rows.append((L("Gateway registration"), reg))
        rows.append((L("Last push received"), diagnostics.lastPushAt.map { Self.ago($0, now: now) } ?? L("Never")))
        rows.append((L("Last push to INVITE"), diagnostics.lastPushToInviteDelay.map { String(format: "%.2f s", $0) } ?? "-"))
        return rows
    }

    public static func ago(_ d: Date, now: Date) -> String {
        let s = Int(max(0, now.timeIntervalSince(d)).rounded())
        if s < 60 { return L("\(s) s ago") }
        if s < 3600 { return L("\(s / 60) min ago") }
        if s < 86400 { return L("\(s / 3600) h ago") }
        return L("\(s / 86400) d ago")
    }
}
