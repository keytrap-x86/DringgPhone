import DringgAppCore
import DringgKit
import Foundation
import Network

/// One engine log line as the binding's log handler delivered it (the core redacts credentials before it logs).
public struct LogLine: Sendable, Equatable {
    public let time: Date
    public let level: LogLevel
    public let message: String
}

/// Bounded in-memory ring of the latest engine log lines. Filled from the log handler on arbitrary core threads; costs one
/// lock and one array write per line, never touches the disk, never calls back into the engine.
public final class LogRingBuffer: @unchecked Sendable {
    public let capacity: Int
    private let lock = NSLock()
    private var storage: [LogLine] = []
    private var head = 0          // index of the oldest line once full
    private var _total = 0        // lines ever appended (to detect changes cheaply)

    public init(capacity: Int = 1000) {
        self.capacity = max(1, capacity)
        storage.reserveCapacity(self.capacity)
    }

    public func append(_ level: LogLevel, _ message: String, at time: Date = Date()) {
        // One line per entry: control characters (newlines, tabs, ESC) become spaces.
        let clean = String(String.UnicodeScalarView(message.unicodeScalars.map {
            CharacterSet.controlCharacters.contains($0) ? " " : $0 }))
        let line = LogLine(time: time, level: level, message: clean)
        lock.lock(); defer { lock.unlock() }
        if storage.count < capacity {
            storage.append(line)
        } else {
            storage[head] = line
            head = (head + 1) % capacity
        }
        _total += 1
    }

    /// Oldest first.
    public func lines() -> [LogLine] {
        lock.lock(); defer { lock.unlock() }
        guard storage.count == capacity, head > 0 else { return storage }
        return Array(storage[head...] + storage[..<head])
    }

    public var total: Int { lock.lock(); defer { lock.unlock() }; return _total }

    public func clear() {
        lock.lock(); defer { lock.unlock() }
        storage.removeAll(keepingCapacity: true); head = 0
    }
}

/// The engine log level chosen in Settings > Diagnostics. The core takes the level when the engine is created (there is no
/// runtime setter), so a choice applies from the next launch. Info and Debug stay chosen; Trace is verbose and temporary:
/// it is used for exactly ONE launch and the stored choice is then back to Info.
public enum DiagnosticsLogLevel: String, CaseIterable, Sendable {
    case info, debug, trace

    public var title: String { switch self { case .info: L("Info"); case .debug: L("Debug"); case .trace: L("Trace") } }
    public var engineLevel: LogLevel { switch self { case .info: .info; case .debug: .debug; case .trace: .trace } }

    static let key = "diagnosticsLogLevel"

    /// The level chosen for the next launch (what the picker shows).
    public static func stored(_ defaults: UserDefaults, identity: AppIdentity = .current) -> DiagnosticsLogLevel {
        defaults.string(forKey: identity.defaultsKey(key)).flatMap(DiagnosticsLogLevel.init(rawValue:)) ?? .info
    }

    public static func store(_ level: DiagnosticsLogLevel, _ defaults: UserDefaults, identity: AppIdentity = .current) {
        defaults.set(level.rawValue, forKey: identity.defaultsKey(key))
    }

    /// Called once at launch, before the engine is created: returns the level for THIS launch and consumes a Trace choice.
    public static func levelForLaunch(_ defaults: UserDefaults, identity: AppIdentity = .current) -> DiagnosticsLogLevel {
        let level = stored(defaults, identity: identity)
        if level == .trace { store(.info, defaults, identity: identity) }
        return level
    }
}

/// What the diagnostics report says about the network: no addresses, SSIDs, interface names or carrier names.
public struct NetworkSummary: Sendable, Equatable {
    public enum Status: String, Sendable { case satisfied, unsatisfied, requiresConnection = "requires connection", unknown }
    public var status: Status
    public var interfaces: [InterfaceKind]
    public var ipv4: Bool
    public var ipv6: Bool
    public var constrained: Bool
    public var expensive: Bool

    public init(status: Status, interfaces: [InterfaceKind], ipv4: Bool, ipv6: Bool, constrained: Bool, expensive: Bool) {
        self.status = status; self.interfaces = interfaces; self.ipv4 = ipv4; self.ipv6 = ipv6
        self.constrained = constrained; self.expensive = expensive
    }

    public init(_ path: NWPath) {
        switch path.status {
        case .satisfied: status = .satisfied
        case .unsatisfied: status = .unsatisfied
        case .requiresConnection: status = .requiresConnection
        @unknown default: status = .unknown
        }
        var kinds: [InterfaceKind] = []
        for i in path.availableInterfaces {
            let k = InterfaceKind(i.type)
            if !kinds.contains(k) { kinds.append(k) }
        }
        interfaces = kinds
        ipv4 = path.supportsIPv4; ipv6 = path.supportsIPv6
        constrained = path.isConstrained; expensive = path.isExpensive
    }

    public var text: String {
        let kinds = interfaces.isEmpty ? "none" : interfaces.map(\.rawValue).joined(separator: ", ")
        func yn(_ b: Bool) -> String { b ? "yes" : "no" }
        return "Network: \(status.rawValue); interfaces: \(kinds); IPv4: \(yn(ipv4)); IPv6: \(yn(ipv6)); constrained: \(yn(constrained)); expensive: \(yn(expensive))"
    }
}

/// Builds the diagnostics text (screen and Share/Copy). Pure; every remote string is sanitised.
public enum DiagnosticsReport {
    public struct AccountLine: Sendable, Equatable {
        public var title: String
        public var transport: String
        public var srtp: String
        public var enabled: Bool
        public var registration: String
        public var sipStatus: Int32
        public var reason: String
        public var note: String?
    }

    public static func accounts(_ s: AppState) -> [AccountLine] {
        s.profiles.map { p in
            let r = s.registration(of: p)
            let reg: String
            switch r?.registration {
            case .registered?: reg = "registered"
            case .inProgress?: reg = "registering"
            case .failed?: reg = "failed"
            case .some(.none), nil: reg = "not registered"
            case .unknown(let v)?: reg = "unknown(\(v))"
            }
            let note = p.passwordRequired ? "password required" : p.engineError.map { "engine: " + NotificationText.sanitize($0, maxCharacters: 120) }
            return AccountLine(title: p.settings.title, transport: p.settings.transport.label, srtp: p.settings.srtp.label.lowercased(),
                               enabled: p.settings.enabled, registration: reg, sipStatus: r?.lastSIPStatus ?? 0,
                               reason: NotificationText.sanitize(r?.lastReason ?? "", maxCharacters: 120), note: note)
        }
    }

    public static func accountText(_ a: AccountLine) -> String {
        var t = "\(a.title) [\(a.transport), SRTP \(a.srtp)\(a.enabled ? "" : ", turned off")]: \(a.registration)"
        if a.sipStatus > 0 { t += " \(a.sipStatus)" }
        if !a.reason.isEmpty { t += " \(a.reason)" }
        if let n = a.note { t += " (\(n))" }
        return t
    }

    public static func levelName(_ l: LogLevel) -> String {
        switch l {
        case .error: "ERROR"; case .warn: "WARN"; case .info: "INFO"; case .debug: "DEBUG"; case .trace: "TRACE"
        case .unknown(let v): "L\(v)"
        }
    }

    static let timeFormat: DateFormatter = {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.dateFormat = "HH:mm:ss.SSS"
        return f
    }()

    public static func logText(_ lines: [LogLine]) -> String {
        lines.map { "\(timeFormat.string(from: $0.time)) \(levelName($0.level)) \($0.message)" }.joined(separator: "\n")
    }

    /// PUSH-002: the push part (Background calls): token present, last push, last call token (6 characters only), the delay
    /// from the push to its INVITE and the last failure. The device token itself is never shown.
    public static func pushLines(enabled: Bool, tokenPresent: Bool, diagnostics d: PushDiagnostics, now: Date) -> [String] {
        var t = ["Background calls: \(enabled ? "on" : "off")", "Push token: \(tokenPresent ? "present" : "none")"]
        t.append("Last push: " + (d.lastPushAt.map { "\(BackgroundCallsStatus.ago($0, now: now)) (\(d.pushCount) this launch)" } ?? "none this launch"))
        if d.lastPushAt != nil { t.append("Last call token: " + (d.lastCallTokenSuffix.isEmpty ? "missing or invalid" : "...\(d.lastCallTokenSuffix)")) }
        t.append("Push to INVITE: " + (d.lastPushToInviteDelay.map { String(format: "%.2f s", $0) } ?? "-"))
        t.append("Last push failure: " + (d.lastFailure.map { NotificationText.sanitize($0, maxCharacters: 160) } ?? "none"))
        return t
    }

    /// The whole report: header, network, accounts, push, then the log.
    public static func make(app: String, system: String, engine: String, logLevel: String, network: NetworkSummary?,
                            accounts: [AccountLine], push: [String] = [], log: [LogLine]) -> String {
        var t = ["Dringg Phone diagnostics", "App: \(app)", "System: \(system)", "Engine: \(engine)", "Log level this launch: \(logLevel)",
                 network?.text ?? "Network: unknown", "Accounts:"]
        t += accounts.isEmpty ? ["  none"] : accounts.map { "  " + accountText($0) }
        if !push.isEmpty { t.append("Push:"); t += push.map { "  " + $0 } }
        t.append("Engine log (last \(log.count) lines):")
        t.append(logText(log))
        return t.joined(separator: "\n")
    }
}
