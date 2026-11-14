import Foundation

/// Everything that must differ between two copies of the app (for example the owner's `org.dringg.phone` and a
/// development copy `org.dringg.phone.dev`) is derived from the bundle identifier here: the Application Support
/// folder, the Keychain service, the unified-log subsystem and the UserDefaults keys.
///
/// The production identifier maps to exactly the names used before this type existed
/// (`DringgPhone`, `org.dringg.phone.sip`, `org.dringg.phone`), so existing data is found unchanged.
public struct AppIdentity: Sendable, Equatable {
    public static let production = "org.dringg.phone"
    /// Used when there is no bundle identifier (bare executable, `swift run`, tests): never the production data.
    public static let unbundled = "org.dringg.phone.unbundled"

    public let bundleIdentifier: String

    public init(bundleIdentifier: String?) {
        let raw = bundleIdentifier?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        self.bundleIdentifier = raw.isEmpty ? Self.unbundled : Self.sanitized(raw)
    }

    /// The identity of the running process. A process that is not an `.app` bundle (tests, `swift run`) is `unbundled`.
    public static let current = AppIdentity(bundleIdentifier: isRunningAsBundledApp ? Bundle.main.bundleIdentifier : nil)

    /// True for a real `.app` bundle with an identifier. UserNotifications and the dock need this.
    public static var isRunningAsBundledApp: Bool {
        Bundle.main.bundleIdentifier != nil && Bundle.main.bundleURL.pathExtension == "app"
    }

    /// Keeps identifiers usable as a path component, a Keychain service and a defaults key.
    private static func sanitized(_ id: String) -> String {
        String(id.unicodeScalars.map { s in
            (s.isASCII && (CharacterSet.alphanumerics.contains(s) || s == "." || s == "-" || s == "_")) ? Character(s) : "_"
        }.prefix(120))
    }

    public var isProduction: Bool { bundleIdentifier == Self.production }

    /// `DringgPhone` for production, otherwise `DringgPhone.<suffix>` (`DringgPhone.dev`).
    public var applicationSupportFolderName: String {
        if isProduction { return "DringgPhone" }
        if bundleIdentifier.hasPrefix(Self.production + ".") {
            return "DringgPhone." + bundleIdentifier.dropFirst(Self.production.count + 1)
        }
        return "DringgPhone." + bundleIdentifier
    }

    public var keychainService: String { bundleIdentifier + ".sip" }
    public var logSubsystem: String { bundleIdentifier }
    public func defaultsKey(_ name: String) -> String { bundleIdentifier + ".pref." + name }

    public func applicationSupportDirectory(base: URL? = nil) -> URL {
        let root = base ?? FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
            ?? URL(fileURLWithPath: NSHomeDirectory()).appendingPathComponent("Library/Application Support")
        return root.appendingPathComponent(applicationSupportFolderName, isDirectory: true)
    }
}
