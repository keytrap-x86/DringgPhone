import DringgKit
import Foundation

/// The retired interim account store: `accounts.json` in the Application Support folder (MAC-004). Since MAC-010 the
/// core database owns the account settings (ADR 0004); this type only READS the old file once, to migrate it, and
/// as a read-only fallback when the database cannot be opened. It never writes or deletes `accounts.json`, and it
/// never moves a corrupt file aside: the owner's data is only ever copied or renamed after a complete, successful copy.
public struct LegacyAccountsFile: Sendable {
    public static let fileName = "accounts.json"
    public static let migratedFileName = "accounts.migrated.json"

    public let directory: URL
    public var fileURL: URL { directory.appendingPathComponent(Self.fileName) }
    public var migratedURL: URL { directory.appendingPathComponent(Self.migratedFileName) }

    public init(directory: URL) { self.directory = directory }

    public var exists: Bool { FileManager.default.fileExists(atPath: fileURL.path) }
    public var migratedExists: Bool { FileManager.default.fileExists(atPath: migratedURL.path) }

    /// On-disk format of version 1 (kept exactly; `sortOrder` did not exist: order = file order).
    struct Document: Codable {
        var version = 1
        var accounts: [Entry]
    }
    struct Entry: Codable, Equatable {
        var id: UUID
        var displayName: String?
        var username: String
        var domain: String
        var authUsername: String?
        var outboundProxy: String?
        var transport: StoredTransport
        var srtp: StoredSRTP
        var registrationExpirySeconds: UInt32
        var srtpAllowInsecureSignaling: Bool
        var enabled: Bool
        var hasPassword: Bool

        func stored(sortOrder: Int32) -> StoredAccount {
            StoredAccount(id: id, displayName: displayName, username: username, domain: domain, authUsername: authUsername,
                          outboundProxy: outboundProxy, transport: transport, srtp: srtp,
                          registrationExpirySeconds: registrationExpirySeconds,
                          srtpAllowInsecureSignaling: srtpAllowInsecureSignaling, enabled: enabled,
                          hasPassword: hasPassword, sortOrder: sortOrder)
        }
    }

    /// Reads `accounts.json`, or `accounts.migrated.json` when `fromMigrated`. Sort order = file order. Throws
    /// `LegacyAccountsError.unreadable` for a file that cannot be read or decoded; the file is left exactly as it is.
    public func load(fromMigrated: Bool = false) throws -> [StoredAccount] {
        let url = fromMigrated ? migratedURL : fileURL
        guard FileManager.default.fileExists(atPath: url.path) else { return [] }
        do {
            let data = try Data(contentsOf: url)
            let doc = try JSONDecoder().decode(Document.self, from: data)
            return doc.accounts.enumerated().map { $0.element.stored(sortOrder: Int32(clamping: $0.offset)) }
        } catch {
            throw LegacyAccountsError.unreadable(fileName: url.lastPathComponent, detail: error.localizedDescription)
        }
    }

    /// Renames `accounts.json` to `accounts.migrated.json` (the old file is kept, never deleted). If that name is
    /// taken, `accounts.migrated-2.json`, `-3`, ... is used so nothing is ever overwritten. Returns the new name.
    @discardableResult
    public func renameToMigrated() throws -> String {
        var target = migratedURL
        var n = 2
        while FileManager.default.fileExists(atPath: target.path) {
            target = directory.appendingPathComponent("accounts.migrated-\(n).json")
            n += 1
        }
        try FileManager.default.moveItem(at: fileURL, to: target)
        return target.lastPathComponent
    }
}

public enum LegacyAccountsError: Error, Sendable, Equatable, CustomStringConvertible {
    case unreadable(fileName: String, detail: String)
    public var description: String {
        switch self {
        case .unreadable(let n, let d): L("The old account list \(n) could not be read (\(d)). It was left untouched.")
        }
    }
}

/// Everything the store needs to migrate the old file once: where it is, and the UserDefaults marker that records
/// a completed migration.
public struct LegacyMigration: Sendable {
    public let file: LegacyAccountsFile
    nonisolated(unsafe) let defaults: UserDefaults
    public let markerKey: String

    public init(file: LegacyAccountsFile, defaults: UserDefaults = .standard, identity: AppIdentity = .current) {
        self.file = file; self.defaults = defaults
        markerKey = identity.defaultsKey("accountsMigratedToCore")
    }

    public var isMarkedMigrated: Bool { defaults.bool(forKey: markerKey) }
    func setMarker() { defaults.set(true, forKey: markerKey) }
}
