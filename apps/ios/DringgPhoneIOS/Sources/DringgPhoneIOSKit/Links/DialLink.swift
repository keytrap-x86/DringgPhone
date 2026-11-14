import DringgAppCore
import Foundation

/// `sip:`, `sips:` and `tel:` links (and the handle of a call started from the system Recents list) become TEXT in the keypad's
/// number field. Nothing is ever dialled automatically: the user sees the destination and taps Call.
///
/// - `tel:` keeps the number only: parameters (`;phone-context=...`) are dropped and the shared paste rules
///   (`DialInput.sanitisePaste`) strip visual separators.
/// - `sip:`/`sips:` keep the URI (scheme, user, host, port, URI parameters) but drop SIP headers (`?subject=...`), which a
///   link must not be able to inject; percent-escapes are decoded and control characters removed by the same paste rules.
/// - Anything else, or an empty result, yields nil. At most `maxLength` characters are kept.
public enum DialLink {
    public static let schemes: Set<String> = ["sip", "sips", "tel"]
    public static let maxLength = 256

    public static func destination(from url: URL) -> String? { destination(fromString: url.absoluteString) }

    public static func destination(fromString raw: String) -> String? {
        guard let colon = raw.firstIndex(of: ":") else { return nil }
        let scheme = raw[..<colon].lowercased()
        guard schemes.contains(scheme) else { return nil }
        var rest = String(raw[raw.index(after: colon)...])
        if rest.hasPrefix("//") { rest.removeFirst(2) }   // tolerate "tel://123"
        if let q = rest.firstIndex(of: "?") { rest = String(rest[..<q]) }   // SIP headers / query: never taken over
        let decoded = rest.removingPercentEncoding ?? rest
        let value: String
        if scheme == "tel" {
            let number = decoded.components(separatedBy: ";").first ?? ""
            value = DialInput.sanitisePaste(number)
        } else {
            let uri = DialInput.sanitisePaste(decoded)
            value = uri.isEmpty ? "" : "\(scheme):\(uri)"
        }
        let trimmed = String(value.prefix(maxLength))
        let body = scheme == "tel" ? trimmed : String(trimmed.dropFirst(scheme.count + 1))
        return body.trimmingCharacters(in: .whitespaces).isEmpty ? nil : trimmed
    }
}
