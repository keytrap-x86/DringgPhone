import Darwin
import DringgAppCore
import Foundation

/// `sip:`, `sips:` and `tel:` links (and the handle of a call started from the system Recents list) become TEXT in the keypad's
/// number field. Nothing is ever dialled automatically: the user sees the destination and taps Call.
///
/// - `tel:` keeps the number only: parameters (`;phone-context=...`) are dropped before percent-decoding, invalid characters
///   and non-ASCII/control bytes are rejected, and `DialInput.sanitisePaste` strips visual separators.
/// - `sip:`/`sips:` keep `scheme:[user@]host[:port]` only: SIP headers (`?subject=...`), URI parameters after the host
///   (`;transport=...`, `;maddr=...`), and `:password` in userinfo are dropped; percent-escapes are strictly decoded per
///   component and validated against RFC 3261 user and host/port rules.
/// - Anything else, malformed input, or an empty result yields nil. At most `maxLength` characters are kept.
public enum DialLink {
    public static let schemes: Set<String> = ["sip", "sips", "tel"]
    public static let maxLength = 256

    private static let userAllowedPunctuation: Set<UInt8> = Set("-_.!~*'()&=+$,;?/#".utf8)
    private static let telAllowedBytes: Set<UInt8> = Set("0123456789+*#-.() ".utf8)

    public static func destination(from url: URL) -> String? { destination(fromString: url.absoluteString) }

    public static func destination(fromString raw: String) -> String? {
        guard raw.utf8.allSatisfy({ $0 >= 0x20 && $0 < 0x7F }) else { return nil }
        let trimmedRaw = raw.trimmingCharacters(in: CharacterSet(charactersIn: " "))
        guard let colon = trimmedRaw.firstIndex(of: ":") else { return nil }
        let scheme = String(trimmedRaw[..<colon]).lowercased()
        guard schemes.contains(scheme) else { return nil }
        var rest = String(trimmedRaw[trimmedRaw.index(after: colon)...])
        if rest.hasPrefix("//") { rest.removeFirst(2) }   // tolerate "tel://123" and "sip://alice@example.com"
        let value: String?
        if scheme == "tel" {
            value = parseTel(rest)
        } else {
            value = parseSip(scheme: scheme, rest: rest)
        }
        guard let value else { return nil }
        let trimmed = String(value.prefix(maxLength))
        let body = scheme == "tel" ? trimmed : String(trimmed.dropFirst(scheme.count + 1))
        return body.trimmingCharacters(in: .whitespaces).isEmpty ? nil : trimmed
    }

    private static func parseSip(scheme: String, rest: String) -> String? {
        // Headers (?Subject=...) are never applied: dropped before splitting on '@' or decoding.
        let withoutHeaders = firstPart(rest, before: "?")
        let userinfo: String?
        let hostpart: String
        if let at = withoutHeaders.lastIndex(of: "@") {
            userinfo = String(withoutHeaders[..<at])
            hostpart = String(withoutHeaders[withoutHeaders.index(after: at)...])
        } else {
            userinfo = nil
            hostpart = withoutHeaders
        }
        // URI parameters after the host (;transport=..., ;maddr=...) are dropped before percent-decoding.
        guard let hostport = percentDecode(firstPart(hostpart, before: ";")),
              isValidHostPort(hostport) else { return nil }
        guard let userinfo else {
            return "\(scheme):\(hostport)"
        }
        guard let decodedUser = percentDecode(userinfo) else { return nil }
        let user = firstPart(decodedUser, before: ":") // user:password@ -> password is dropped
        guard isValidUser(user) else { return nil }
        return "\(scheme):\(user)@\(hostport)"
    }

    private static func parseTel(_ rest: String) -> String? {
        // Parameters (;phone-context=...) are dropped before percent-decoding so %3B cannot bypass stripping.
        guard let number = percentDecode(firstPart(rest, before: ";")),
              number.utf8.allSatisfy({ telAllowedBytes.contains($0) }),
              !number.dropFirst().contains("+") else { return nil }
        let digits = DialInput.sanitisePaste(number)
        guard digits.utf8.contains(where: { $0 >= 0x30 && $0 <= 0x39 }) else { return nil }
        return digits
    }

    private static func firstPart(_ s: String, before separator: Character) -> String {
        if let idx = s.firstIndex(of: separator) {
            return String(s[..<idx])
        }
        return s
    }

    private static func hexValue(_ byte: UInt8) -> UInt8? {
        switch byte {
        case 0x30...0x39: return byte - 0x30 // '0'...'9'
        case 0x61...0x66: return byte - 0x61 + 10 // 'a'...'f'
        case 0x41...0x46: return byte - 0x41 + 10 // 'A'...'F'
        default: return nil
        }
    }

    private static func percentDecode(_ s: String) -> String? {
        let bytes = Array(s.utf8)
        var out: [UInt8] = []
        out.reserveCapacity(bytes.count)
        var i = 0
        while i < bytes.count {
            let b = bytes[i]
            if b != 0x25 { // '%'
                guard b >= 0x20 && b < 0x7F else { return nil }
                out.append(b)
                i += 1
            } else {
                guard i + 2 < bytes.count,
                      let hi = hexValue(bytes[i + 1]),
                      let lo = hexValue(bytes[i + 2]) else { return nil }
                let decoded = (hi << 4) | lo
                guard decoded >= 0x20 && decoded < 0x7F else { return nil }
                out.append(decoded)
                i += 3
            }
        }
        return String(decoding: out, as: UTF8.self)
    }

    private static func isASCIIAlnum(_ byte: UInt8) -> Bool {
        (byte >= 0x61 && byte <= 0x7A) // 'a'...'z'
            || (byte >= 0x41 && byte <= 0x5A) // 'A'...'Z'
            || (byte >= 0x30 && byte <= 0x39) // '0'...'9'
    }

    private static func isValidHost(_ host: String) -> Bool {
        guard !host.isEmpty && host.utf8.count <= 253 else { return false }
        if host.hasPrefix("[") && host.hasSuffix("]") {
            let inner = String(host.dropFirst().dropLast())
            guard !inner.contains("%") else { return false }
            var addr = in6_addr()
            return inet_pton(AF_INET6, inner, &addr) == 1
        }
        guard host.utf8.allSatisfy({ isASCIIAlnum($0) || $0 == 0x2E || $0 == 0x2D }) else { // '.' or '-'
            return false
        }
        return !host.hasPrefix(".") && !host.hasPrefix("-")
    }

    private static func isValidPort(_ port: String) -> Bool {
        guard !port.isEmpty && port.utf8.count <= 5,
              port.utf8.allSatisfy({ $0 >= 0x30 && $0 <= 0x39 }),
              let value = Int(port) else { return false }
        return value >= 1 && value <= 65535
    }

    private static func isValidHostPort(_ hp: String) -> Bool {
        if hp.hasPrefix("[") {
            guard let end = hp.firstIndex(of: "]") else { return false }
            let host = String(hp[...end])
            let rest = hp[hp.index(after: end)...]
            guard isValidHost(host) else { return false }
            if rest.isEmpty { return true }
            guard rest.hasPrefix(":") else { return false }
            return isValidPort(String(rest.dropFirst()))
        }
        if let colon = hp.lastIndex(of: ":") {
            return isValidHost(String(hp[..<colon])) && isValidPort(String(hp[hp.index(after: colon)...]))
        }
        return isValidHost(hp)
    }

    private static func isValidUser(_ user: String) -> Bool {
        guard !user.isEmpty else { return false }
        return user.utf8.allSatisfy { isASCIIAlnum($0) || userAllowedPunctuation.contains($0) }
    }
}
