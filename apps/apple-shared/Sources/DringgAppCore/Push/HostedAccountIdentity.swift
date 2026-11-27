import Foundation

/// Only an account proof leaves the native secret store's caller; provider passwords are never uploaded for presence.
enum HostedAccountIdentity {
    static func proof(settings: StoredAccount, password: String, cryptography: any HostedInstallationCryptography) throws -> String {
        guard !password.isEmpty, password.utf8.count <= 512 else { throw HostedGatewayError.storage }
        let host = try canonicalHost(settings.domain)
        let auth = settings.authUsername.flatMap { $0.isEmpty ? nil : $0 } ?? settings.username
        var payload = Data("DRINGGPHONE-ACCOUNT-V1\n".utf8)
        for field in [host, settings.username, auth, password] {
            let bytes = Data(field.utf8)
            payload.append(Data("\(bytes.count):".utf8)); payload.append(bytes)
        }
        return cryptography.sha256(payload)
    }

    static func canonicalHost(_ raw: String) throws -> String {
        guard !raw.isEmpty, raw == raw.trimmingCharacters(in: .whitespacesAndNewlines),
              !raw.contains(where: { $0.isWhitespace || $0 == "/" || $0 == "@" || $0 == ";" || $0 == "?" || $0 == "#" })
        else { throw HostedGatewayError.rejected }
        var host = raw
        if host.hasPrefix("[") {
            guard let closing = host.firstIndex(of: "]") else { throw HostedGatewayError.rejected }
            let rest = host[host.index(after: closing)...]
            guard rest.isEmpty || (rest.hasPrefix(":") && rest.dropFirst().allSatisfy(\.isNumber)) else { throw HostedGatewayError.rejected }
            host = String(host[host.index(after: host.startIndex)..<closing])
        } else if host.filter({ $0 == ":" }).count == 1, let colon = host.lastIndex(of: ":") {
            guard !host[host.index(after: colon)...].isEmpty, host[host.index(after: colon)...].allSatisfy(\.isNumber) else { throw HostedGatewayError.rejected }
            host = String(host[..<colon])
        }
        while host.hasSuffix(".") { host.removeLast() }
        guard !host.isEmpty else { throw HostedGatewayError.rejected }
        if host.contains(":") { return try canonicalIPv6(host) }
        else {
            // The gateway and Android use IDNA2003. Match its transitional deviations before Foundation's
            // non-transitional URL conversion; existing ASCII A-labels retain their exact identity.
            var mapped = ""
            for scalar in host.unicodeScalars {
                switch scalar.value {
                case 0x00DF, 0x1E9E: mapped += "ss"
                case 0x03C2: mapped += "σ"
                case 0x200C, 0x200D: break
                default: mapped.unicodeScalars.append(scalar)
                }
            }
            host = mapped
            guard let converted = URL(string: "https://" + host)?.host, !converted.isEmpty else { throw HostedGatewayError.rejected }
            host = converted
        }
        return host.lowercased()
    }

    /// RFC 5952 hex form, including IPv4-mapped tails. No DNS lookup or platform-specific display format.
    private static func canonicalIPv6(_ raw: String) throws -> String {
        let halves = raw.components(separatedBy: "::")
        guard halves.count <= 2 else { throw HostedGatewayError.rejected }
        func words(_ half: String) throws -> [UInt16] {
            if half.isEmpty { return [] }
            let parts = half.split(separator: ":", omittingEmptySubsequences: false)
            var result: [UInt16] = []
            for (index, part) in parts.enumerated() {
                if part.contains(".") {
                    let bytes = part.split(separator: ".", omittingEmptySubsequences: false)
                    guard index == parts.count - 1, bytes.count == 4,
                          bytes.allSatisfy({ !$0.isEmpty && ($0.count == 1 || !$0.hasPrefix("0")) && $0.utf8.allSatisfy { (48...57).contains($0) } })
                    else { throw HostedGatewayError.rejected }
                    let parsed = bytes.compactMap { UInt8($0) }
                    guard parsed.count == 4 else { throw HostedGatewayError.rejected }
                    result.append(UInt16(parsed[0]) << 8 | UInt16(parsed[1]))
                    result.append(UInt16(parsed[2]) << 8 | UInt16(parsed[3]))
                } else {
                    guard (1...4).contains(part.count), part.utf8.allSatisfy({ (48...57).contains($0) || (65...70).contains($0) || (97...102).contains($0) }),
                          let value = UInt16(part, radix: 16) else { throw HostedGatewayError.rejected }
                    result.append(value)
                }
            }
            return result
        }
        let left = try words(halves[0])
        let right = halves.count == 2 ? try words(halves[1]) : []
        let missing = 8 - left.count - right.count
        guard halves.count == 2 ? missing > 0 : missing == 0,
              !halves[0].contains(".") || halves.count == 1 else { throw HostedGatewayError.rejected }
        let all = left + Array(repeating: UInt16(0), count: missing) + right
        guard all.count == 8 else { throw HostedGatewayError.rejected }
        var bestStart = 0, bestLength = 0, index = 0
        while index < all.count {
            if all[index] != 0 { index += 1; continue }
            let start = index
            while index < all.count && all[index] == 0 { index += 1 }
            if index - start > bestLength { bestStart = start; bestLength = index - start }
        }
        let formatted = all.map { String($0, radix: 16) }
        guard bestLength >= 2 else { return formatted.joined(separator: ":") }
        return formatted[..<bestStart].joined(separator: ":") + "::" + formatted[(bestStart + bestLength)...].joined(separator: ":")
    }
}
