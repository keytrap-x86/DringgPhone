import Foundation

/// The wire side of the /v1/handoff/ endpoints (gateway README, "Call handoff between devices of one account"): request
/// bodies and the strict reading of every answer. Unknown fields, a duplicate key, a missing field, a wrong type or an
/// invalid value rejects the answer (a listing drops the one bad record only). Port of the Android `HandoffWire.kt`.
/// Pure: the HTTP exchange is `HostedGatewayTransport.handoff`.
///
/// Privacy: the slot and the caller fields travel in bodies only; nothing here logs.
public enum HandoffWire {
    public static let pathPeers = "/v1/handoff/peers"
    public static let pathOffer = "/v1/handoff/offer"
    public static let pathList = "/v1/handoff/list"
    public static let pathBase = "/v1/handoff/"

    /// The gateway's limit of targets per offer (and of other members listed by /peers).
    public static let maxTargets = 7
    /// Bounds a listing (one live offer per account and source, plus finished ones for 10 s).
    public static let maxListed = 64

    public static func actionPath(_ action: HandoffAction) -> String { pathBase + action.rawValue }

    // MARK: request bodies

    public static func peersBody(accountID: String) -> String { "{" + field("account_id", accountID) + "}" }
    public static let listBody = "{}"
    public static func actBody(handoffID: String) -> String { "{" + field("handoff_id", handoffID) + "}" }

    /// nil when the offer is refused locally (no target, more than 7, or an invalid slot).
    public static func offerBody(_ offer: HandoffOffer) -> String? {
        guard !offer.targets.isEmpty, offer.targets.count <= maxTargets, validHandoffSlot(offer.slot) else { return nil }
        return "{" + [
            field("account_id", offer.accountID),
            "\"targets\":[" + offer.targets.map(quote).joined(separator: ",") + "]",
            field("slot", offer.slot),
            field("caller_name", boundedText(offer.callerName, max: 128)),
            field("caller_number", boundedText(offer.callerNumber, max: 64)),
        ].joined(separator: ",") + "}"
    }

    /// A claim, complete, release, decline or cancel is refused locally for a malformed handoff id.
    public static func validActRequest(_ handoffID: String) -> Bool { opaque(handoffID, prefix: "hof_") }

    // MARK: answers

    /// The status class of an HTTP answer: nil (a transport failure) and everything but 2xx, 409, 400, 403 and 404 are
    /// unreachable.
    public static func status(of http: Int?) -> HandoffStatus {
        guard let http else { return .unreachable }
        switch http {
        case 409: return .conflict
        case 400, 403, 404: return .rejected
        case 200..<300: return .ok
        default: return .unreachable
        }
    }

    /// The reply to an offer: ok with the new handoff id, or the status class (an invalid body is unreachable).
    public static func offerReply(http: Int?, body: Data?) -> HandoffReply {
        let s = status(of: http)
        guard s == .ok else { return HandoffReply(s) }
        guard let body, let o = JSONFields.parse(body) else { return HandoffReply(.unreachable) }
        let id = o.str("handoff_id")
        _ = o.u64("expires_in")
        o.denyUnknown()
        guard !o.failed, opaque(id, prefix: "hof_") else { return HandoffReply(.unreachable) }
        return HandoffReply(.ok, handoffID: id)
    }

    /// The reply to claim (the slot of a won claim) or to the other actions (the state the gateway reports).
    public static func actReply(_ action: HandoffAction, handoffID: String, http: Int?, body: Data?) -> HandoffReply {
        let s = status(of: http)
        guard s == .ok else { return HandoffReply(s) }
        guard let body, let o = JSONFields.parse(body) else { return HandoffReply(.unreachable, handoffID: handoffID) }
        var reply = HandoffReply(.ok, handoffID: handoffID)
        if action == .claim {
            let slot = o.str("slot")
            if !validHandoffSlot(slot) { o.fail() }
            reply.slot = slot
        } else {
            let st = HandoffState(rawValue: o.str("state"))
            if st == nil { o.fail() }
            reply.state = st
        }
        o.denyUnknown()
        return o.failed ? HandoffReply(.unreachable, handoffID: handoffID) : reply
    }

    /// {"devices":[{installation_id,name,kind,online}]} (at most 7 other members); nil when the envelope is invalid. One
    /// device that fails the strict rules (or repeats an id) is dropped alone, like a listing record.
    public static func decodePeers(_ body: Data) -> [HandoffPeer]? {
        guard let o = JSONFields.parse(body) else { return nil }
        let items = o.array("devices")
        o.denyUnknown()
        guard !o.failed, items.count <= maxTargets else { return nil }
        var out: [HandoffPeer] = []
        for raw in items {
            guard let d = JSONFields.of(raw) else { continue }
            let device = HandoffDevice(installationID: d.str("installation_id"), name: d.str("name"), kind: d.str("kind"))
            let online = d.bool("online")
            d.denyUnknown()
            guard !d.failed, validDevice(device), !out.contains(where: { $0.device.installationID == device.installationID }) else { continue }
            out.append(HandoffPeer(device: device, online: online))
        }
        return out
    }

    /// {"handoffs":[...]}; nil when the envelope is invalid. One record that fails the strict rules (or repeats an id) is
    /// dropped alone: the rest of the listing is kept, so one bad record cannot hide every other handoff.
    public static func decodeList(_ body: Data) -> [HandoffRecord]? {
        guard let o = JSONFields.parse(body) else { return nil }
        let items = o.array("handoffs")
        o.denyUnknown()
        guard !o.failed, items.count <= maxListed else { return nil }
        var out: [HandoffRecord] = []
        for raw in items {
            guard let rec = decodeHandoff(raw), !out.contains(where: { $0.id == rec.id }) else { continue }
            out.append(rec)
        }
        return out
    }

    private static func decodeDevice(_ o: JSONFields) -> HandoffDevice {
        let d = HandoffDevice(installationID: o.str("installation_id"), name: o.str("name"), kind: o.str("kind"))
        o.denyUnknown()
        if !o.failed && !validDevice(d) { o.fail() }
        return d
    }

    private static func decodeHandoff(_ raw: JSONValue) -> HandoffRecord? {
        guard let o = JSONFields.of(raw) else { return nil }
        let id = o.str("handoff_id")
        let account = o.str("account_id")
        let callerName = o.str("caller_name")
        let callerNumber = o.str("caller_number")
        let expires = o.u64("expires_in")
        let role = HandoffRole(rawValue: o.str("role")) ?? { o.fail(); return .target }()
        let state = HandoffState(rawValue: o.str("state")) ?? { o.fail(); return .offered }()
        var from = HandoffDevice(installationID: "", name: "", kind: "")
        if let f = o.optObject("from") {
            from = decodeDevice(f)
            if f.failed { o.fail() }
        } else {
            o.fail()   // required, never null
        }
        var claimedBy: HandoffDevice?
        if o.has("claimed_by") {
            if let by = o.optObject("claimed_by") {
                claimedBy = decodeDevice(by)
                if by.failed { o.fail() }
            }
        } else {
            o.fail()   // required (null allowed)
        }
        o.denyUnknown()
        guard !o.failed, opaque(id, prefix: "hof_"), opaque(account, prefix: "acc_"), expires <= 3600,
              boundedPlain(callerName, max: 128), boundedPlain(callerNumber, max: 64) else { return nil }
        return HandoffRecord(id: id, accountID: account, role: role, state: state, from: from, callerName: callerName,
                             callerNumber: callerNumber, claimedBy: claimedBy, expiresIn: expires)
    }

    // MARK: value rules (the gateway's)

    /// `prefix` followed by exactly 32 lower-case hex digits.
    public static func opaque(_ value: String, prefix: String) -> Bool {
        guard value.hasPrefix(prefix) else { return false }
        let rest = value.utf8.dropFirst(prefix.utf8.count)
        return rest.count == 32 && rest.allSatisfy { ($0 >= 48 && $0 <= 57) || ($0 >= 97 && $0 <= 102) }
    }

    /// 1 to 80 UTF-8 bytes, no control character.
    public static func validName(_ value: String) -> Bool {
        !value.isEmpty && value.utf8.count <= 80 && !value.unicodeScalars.contains { $0.properties.generalCategory == .control }
    }

    public static func validDevice(_ d: HandoffDevice) -> Bool {
        opaque(d.installationID, prefix: "ins_") && validName(d.name) && (d.kind == "desktop" || d.kind == "mobile")
    }

    /// At most `max` characters (Unicode scalars, as the gateway counts them), no control character.
    public static func boundedPlain(_ s: String, max: Int) -> Bool {
        s.unicodeScalars.count <= max && !s.unicodeScalars.contains { $0.properties.generalCategory == .control }
    }

    /// The caller text an offer carries: every Unicode control (Cc), format (Cf), line separator (Zl) and paragraph
    /// separator (Zp) character removed (the gateway refuses them), then cut to `max` scalars, so an offer never fails on
    /// the caller's text.
    public static func boundedText(_ s: String, max: Int) -> String {
        var out = String.UnicodeScalarView()
        var n = 0
        for scalar in s.unicodeScalars {
            guard n < max else { break }
            switch scalar.properties.generalCategory {
            case .control, .format, .lineSeparator, .paragraphSeparator, .surrogate: continue
            default: out.append(scalar); n += 1
            }
        }
        return String(out)
    }

    private static func field(_ key: String, _ value: String) -> String { quote(key) + ":" + quote(value) }

    /// A JSON string: quotes, backslash and control characters below 0x20 escaped.
    public static func quote(_ s: String) -> String {
        var b = "\""
        let hex = Array("0123456789abcdef")
        for scalar in s.unicodeScalars {
            switch scalar {
            case "\"": b += "\\\""
            case "\\": b += "\\\\"
            case "\u{08}": b += "\\b"
            case "\u{0C}": b += "\\f"
            case "\n": b += "\\n"
            case "\r": b += "\\r"
            case "\t": b += "\\t"
            default:
                if scalar.value < 0x20 {
                    b += "\\u00" + String(hex[Int(scalar.value >> 4)]) + String(hex[Int(scalar.value & 0xF)])
                } else {
                    b.unicodeScalars.append(scalar)
                }
            }
        }
        return b + "\""
    }
}

// MARK: strict JSON

/// A small, strict JSON value. Numbers are kept as their text: the readers decide which forms they accept.
indirect enum JSONValue: Sendable {
    /// `duplicate`: a key appeared twice; the readers refuse this object (and only this one).
    case object([String: JSONValue], duplicate: Bool)
    case array([JSONValue])
    case string(String)
    case number(String)
    case bool(Bool)
    case null
}

/// A strict JSON reader over UTF-8 bytes (never `Character`, so CRLF and combining marks cannot merge). Refused: duplicate
/// keys (the object that has them), trailing data, unescaped control characters, invalid escapes or UTF-16 surrogates,
/// leading zeros, invalid UTF-8, more than `maxDepth` levels. `JSONSerialization`/`Decodable` accept several of these.
enum StrictJSON {
    static let maxDepth = 16
    struct Invalid: Error {}

    static func parse(_ data: Data) throws -> JSONValue {
        var p = Parser(bytes: [UInt8](data))
        p.ws()
        let v = try p.value(0)
        p.ws()
        guard p.i == p.bytes.count else { throw Invalid() }
        return v
    }

    private struct Parser {
        let bytes: [UInt8]
        var i = 0

        mutating func ws() {
            while i < bytes.count, [0x20, 0x09, 0x0A, 0x0D].contains(bytes[i]) { i += 1 }
        }

        mutating func value(_ depth: Int) throws -> JSONValue {
            guard depth <= StrictJSON.maxDepth, i < bytes.count else { throw Invalid() }
            switch bytes[i] {
            case UInt8(ascii: "{"): return try object(depth)
            case UInt8(ascii: "["): return try array(depth)
            case UInt8(ascii: "\""): return .string(try string())
            case UInt8(ascii: "t"): return try literal("true", .bool(true))
            case UInt8(ascii: "f"): return try literal("false", .bool(false))
            case UInt8(ascii: "n"): return try literal("null", .null)
            default: return try number()
            }
        }

        mutating func literal(_ word: String, _ v: JSONValue) throws -> JSONValue {
            let w = Array(word.utf8)
            guard i + w.count <= bytes.count, Array(bytes[i..<i + w.count]) == w else { throw Invalid() }
            i += w.count
            return v
        }

        mutating func object(_ depth: Int) throws -> JSONValue {
            i += 1
            var fields: [String: JSONValue] = [:]
            var duplicate = false
            ws()
            if i < bytes.count, bytes[i] == UInt8(ascii: "}") { i += 1; return .object(fields, duplicate: false) }
            while true {
                ws()
                guard i < bytes.count, bytes[i] == UInt8(ascii: "\"") else { throw Invalid() }
                let key = try string()
                ws()
                guard i < bytes.count, bytes[i] == UInt8(ascii: ":") else { throw Invalid() }
                i += 1
                ws()
                let v = try value(depth + 1)
                if fields.updateValue(v, forKey: key) != nil { duplicate = true }
                ws()
                guard i < bytes.count else { throw Invalid() }
                if bytes[i] == UInt8(ascii: ",") { i += 1; continue }
                if bytes[i] == UInt8(ascii: "}") { i += 1; return .object(fields, duplicate: duplicate) }
                throw Invalid()
            }
        }

        mutating func array(_ depth: Int) throws -> JSONValue {
            i += 1
            var items: [JSONValue] = []
            ws()
            if i < bytes.count, bytes[i] == UInt8(ascii: "]") { i += 1; return .array(items) }
            while true {
                ws()
                items.append(try value(depth + 1))
                ws()
                guard i < bytes.count else { throw Invalid() }
                if bytes[i] == UInt8(ascii: ",") { i += 1; continue }
                if bytes[i] == UInt8(ascii: "]") { i += 1; return .array(items) }
                throw Invalid()
            }
        }

        mutating func string() throws -> String {
            i += 1   // opening quote
            var units: [UInt16] = []   // UTF-16, so \u surrogate pairs are checked by the decoder below
            var raw: [UInt8] = []
            func flushRaw() throws {
                guard !raw.isEmpty else { return }
                guard let s = String(data: Data(raw), encoding: .utf8) else { throw Invalid() }
                units.append(contentsOf: s.utf16)
                raw.removeAll()
            }
            while true {
                guard i < bytes.count else { throw Invalid() }
                let c = bytes[i]; i += 1
                if c == UInt8(ascii: "\"") { break }
                if c == UInt8(ascii: "\\") {
                    try flushRaw()
                    guard i < bytes.count else { throw Invalid() }
                    let e = bytes[i]; i += 1
                    switch e {
                    case UInt8(ascii: "\""): units.append(0x22)
                    case UInt8(ascii: "\\"): units.append(0x5C)
                    case UInt8(ascii: "/"): units.append(0x2F)
                    case UInt8(ascii: "b"): units.append(0x08)
                    case UInt8(ascii: "f"): units.append(0x0C)
                    case UInt8(ascii: "n"): units.append(0x0A)
                    case UInt8(ascii: "r"): units.append(0x0D)
                    case UInt8(ascii: "t"): units.append(0x09)
                    case UInt8(ascii: "u"): units.append(try hex4())
                    default: throw Invalid()
                    }
                    continue
                }
                if c < 0x20 { throw Invalid() }
                raw.append(c)
            }
            try flushRaw()
            // Lone surrogates (from \u escapes) are not text.
            var k = 0
            while k < units.count {
                let u = units[k]
                if UTF16.isLeadSurrogate(u) {
                    guard k + 1 < units.count, UTF16.isTrailSurrogate(units[k + 1]) else { throw Invalid() }
                    k += 2
                } else if UTF16.isTrailSurrogate(u) {
                    throw Invalid()
                } else {
                    k += 1
                }
            }
            return String(decoding: units, as: UTF16.self)
        }

        mutating func hex4() throws -> UInt16 {
            guard i + 4 <= bytes.count else { throw Invalid() }
            var v: UInt16 = 0
            for _ in 0..<4 {
                let c = bytes[i]; i += 1
                let d: UInt8
                switch c {
                case 48...57: d = c - 48
                case 97...102: d = c - 87
                case 65...70: d = c - 55
                default: throw Invalid()
                }
                v = v * 16 + UInt16(d)
            }
            return v
        }

        mutating func number() throws -> JSONValue {
            let start = i
            func digit(_ k: Int) -> Bool { k < bytes.count && bytes[k] >= 48 && bytes[k] <= 57 }
            if i < bytes.count, bytes[i] == UInt8(ascii: "-") { i += 1 }
            guard i < bytes.count else { throw Invalid() }
            if bytes[i] == UInt8(ascii: "0") {
                i += 1
            } else if bytes[i] >= 49 && bytes[i] <= 57 {
                while digit(i) { i += 1 }
            } else {
                throw Invalid()
            }
            if i < bytes.count, bytes[i] == UInt8(ascii: ".") {
                i += 1
                let f = i
                while digit(i) { i += 1 }
                guard i > f else { throw Invalid() }
            }
            if i < bytes.count, bytes[i] == UInt8(ascii: "e") || bytes[i] == UInt8(ascii: "E") {
                i += 1
                if i < bytes.count, bytes[i] == UInt8(ascii: "+") || bytes[i] == UInt8(ascii: "-") { i += 1 }
                let e = i
                while digit(i) { i += 1 }
                guard i > e else { throw Invalid() }
            }
            return .number(String(decoding: bytes[start..<i], as: UTF8.self))
        }
    }
}

/// Typed field access to one JSON object: every accessor marks its key as read, a wrong type or a missing key fails the
/// object, and `denyUnknown` fails it when a key was never read.
final class JSONFields {
    private let fields: [String: JSONValue]
    private var read: Set<String> = []
    private(set) var failed = false

    private init(_ fields: [String: JSONValue]) { self.fields = fields }

    static func of(_ v: JSONValue) -> JSONFields? {
        guard case .object(let f, let duplicate) = v, !duplicate else { return nil }
        return JSONFields(f)
    }

    /// The top-level object of `body`, nil when it is not exactly one JSON object.
    static func parse(_ body: Data) -> JSONFields? {
        guard let v = try? StrictJSON.parse(body) else { return nil }
        return of(v)
    }

    func fail() { failed = true }

    private func take(_ key: String) -> JSONValue? {
        read.insert(key)
        let v = fields[key]
        if v == nil { failed = true }
        return v
    }

    func has(_ key: String) -> Bool { fields[key] != nil }

    func str(_ key: String) -> String {
        if case .string(let s)? = take(key) { return s }
        failed = true
        return ""
    }

    func bool(_ key: String) -> Bool {
        if case .bool(let b)? = take(key) { return b }
        failed = true
        return false
    }

    /// A non-negative integer without fraction or exponent.
    func u64(_ key: String) -> Int {
        if case .number(let t)? = take(key), !t.isEmpty, t.utf8.allSatisfy({ $0 >= 48 && $0 <= 57 }), t.utf8.count <= 18, let n = Int(t) {
            return n
        }
        failed = true
        return 0
    }

    func array(_ key: String) -> [JSONValue] {
        if case .array(let a)? = take(key) { return a }
        failed = true
        return []
    }

    /// The object at `key`; nil for JSON null (allowed) and for anything else (which fails). A missing key fails.
    func optObject(_ key: String) -> JSONFields? {
        switch take(key) {
        case .object(let f, let duplicate)?:
            let o = JSONFields(f)
            if duplicate { o.fail() }
            return o
        case .null?: return nil
        default: failed = true; return nil
        }
    }

    func denyUnknown() { if !Set(fields.keys).isSubset(of: read) { failed = true } }
}
