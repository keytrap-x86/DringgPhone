import Foundation

/// Editable state and validation rules of the add/edit account sheet. Pure value type (tested).
/// The core remains the authority on field syntax; only rules the UI must enforce truthfully live here.
public struct AccountForm: Equatable, Sendable {
    public enum Field: Hashable, Sendable { case displayName, username, authUsername, domain, outboundProxy, transport, srtp, expiry }
    /// What the core's saved-account storage accepts (`dg_saved_account` buffers: capacity minus the terminator, UTF-8 BYTES)
    /// and the longest registration expiry the core takes.
    public enum Limits {
        public static let displayNameBytes = 127
        public static let usernameBytes = 127
        public static let authUsernameBytes = 127
        public static let domainBytes = 255
        public static let outboundProxyBytes = 255
        public static let maxExpirySeconds: UInt32 = 86_400
    }
    public struct Problem: Equatable, Sendable { public let field: Field; public let message: String }

    public var displayName = ""
    public var username = ""
    public var domain = ""
    public var authUsername = ""
    public var outboundProxy = ""
    public var transport: StoredTransport = .udp
    public var srtp: StoredSRTP = .disabled
    public var expiry = ""
    public var allowInsecureSRTP = false
    public var enabled = true
    /// Typed password. Empty on edit means "keep the saved one". Never pre-filled.
    public var password = ""

    public let editingID: UUID?
    public let hadPassword: Bool
    public let tlsAvailable: Bool
    /// Why TLS cannot be selected (the engine's reason), when `tlsAvailable` is false.
    public let tlsUnavailableReason: String?

    public init(tlsAvailable: Bool, tlsUnavailableReason: String? = nil) {
        editingID = nil; hadPassword = false; self.tlsAvailable = tlsAvailable; self.tlsUnavailableReason = tlsUnavailableReason
    }

    public init(editing a: StoredAccount, tlsAvailable: Bool, tlsUnavailableReason: String? = nil) {
        editingID = a.id; hadPassword = a.hasPassword; self.tlsAvailable = tlsAvailable; self.tlsUnavailableReason = tlsUnavailableReason
        displayName = a.displayName ?? ""; username = a.username; domain = a.domain
        authUsername = a.authUsername ?? ""; outboundProxy = a.outboundProxy ?? ""
        transport = a.transport; srtp = a.srtp
        expiry = a.registrationExpirySeconds == 0 ? "" : String(a.registrationExpirySeconds)
        allowInsecureSRTP = a.srtpAllowInsecureSignaling; enabled = a.enabled
    }

    /// Shown when TLS cannot be selected. Verification is never switched off as a workaround.
    public var tlsUnavailableExplanation: String {
        let why = tlsUnavailableReason.map { $0.trimmed }.flatMap { $0.isEmpty ? nil : $0 } ?? L("the phone engine could not enable it.")
        return L("TLS is unavailable: \(why) Certificate verification is never switched off.")
    }
    public static var insecureSRTPWarning: String {
        L("SRTP keys are sent in clear over unencrypted signalling, so anyone on the network path can read them.")
    }

    public var isTransportSelectable: (StoredTransport) -> Bool { { $0 != .tls || tlsAvailable } }
    /// SRTP optional/mandatory without TLS needs the explicit opt-in (the core refuses it otherwise). On a TLS account the
    /// SDES keys travel inside the encrypted signalling, so no opt-in exists or is shown.
    public var srtpNeedsInsecureOptIn: Bool { srtp != .disabled && transport != .tls }

    public var passwordPlaceholder: String { hadPassword ? L("Leave blank to keep the saved password") : L("Password (optional)") }

    public var problems: [Problem] {
        var p: [Problem] = []
        if username.trimmed.isEmpty { p.append(.init(field: .username, message: L("Enter the user name."))) }
        if domain.trimmed.isEmpty { p.append(.init(field: .domain, message: L("Enter the server (domain)."))) }
        // (field, value, byte limit, message when too long)
        let limited: [(Field, String, Int, (Int) -> String)] = [
            (.displayName, displayName, Limits.displayNameBytes, { L("The name is too long (at most \($0) bytes).") }),
            (.username, username, Limits.usernameBytes, { L("The user name is too long (at most \($0) bytes).") }),
            (.authUsername, authUsername, Limits.authUsernameBytes, { L("The authentication name is too long (at most \($0) bytes).") }),
            (.domain, domain, Limits.domainBytes, { L("The server is too long (at most \($0) bytes).") }),
            (.outboundProxy, outboundProxy, Limits.outboundProxyBytes, { L("The proxy is too long (at most \($0) bytes).") }),
        ]
        for (field, value, max, message) in limited where value.trimmed.utf8.count > max {
            p.append(.init(field: field, message: message(max)))
        }
        if transport == .tls && !tlsAvailable { p.append(.init(field: .transport, message: tlsUnavailableExplanation)) }
        if srtpNeedsInsecureOptIn && !allowInsecureSRTP {
            p.append(.init(field: .srtp, message: L("SRTP without TLS needs \u{201C}Allow SRTP keys over unencrypted signalling\u{201D}, or set SRTP to Off.")))
        }
        if parsedExpiry == nil { p.append(.init(field: .expiry, message: L("Enter a whole number of seconds (at most \(String(Limits.maxExpirySeconds))), or leave blank for the default."))) }
        return p
    }
    public func problem(_ f: Field) -> String? { problems.first { $0.field == f }?.message }
    public var canSave: Bool { problems.isEmpty }
    /// The first reason Save is disabled, for a hint next to the button.
    public var saveBlockedReason: String? { problems.first?.message }

    /// nil = invalid (not a number, or above the core's maximum). Blank = 0 (core default).
    var parsedExpiry: UInt32? {
        if expiry.trimmed.isEmpty { return 0 }
        return UInt32(expiry.trimmed).flatMap { $0 <= Limits.maxExpirySeconds ? $0 : nil }
    }

    /// Settings to persist/hand to the core. Strings are trimmed; the core validates the rest.
    public func settings(id: UUID? = nil) -> StoredAccount {
        StoredAccount(
            id: id ?? editingID ?? UUID(),
            displayName: displayName.trimmed.nilIfEmpty, username: username.trimmed, domain: domain.trimmed,
            authUsername: authUsername.trimmed.nilIfEmpty, outboundProxy: outboundProxy.trimmed.nilIfEmpty,
            transport: transport, srtp: srtp, registrationExpirySeconds: parsedExpiry ?? 0,
            // Only meaningful (and only stored) when SRTP is on without TLS.
            srtpAllowInsecureSignaling: srtpNeedsInsecureOptIn && allowInsecureSRTP,
            enabled: enabled, hasPassword: hadPassword || !password.isEmpty)
    }
}

extension String {
    var trimmed: String { trimmingCharacters(in: .whitespacesAndNewlines) }
    var nilIfEmpty: String? { isEmpty ? nil : self }
}
