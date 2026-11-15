import DringgKit
import Foundation

/// How the account list of this session is stored.
public enum AccountStorageMode: Sendable, Equatable {
    /// The core database owns the settings; every change is written to it.
    case core
    /// No database is configured (tests, previews): the list lives in memory only.
    case sessionOnly
    /// The database could not be opened: the list was read from the old `accounts.json` (or `accounts.migrated.json`).
    /// Accounts register and call normally, but adding, editing and removing is refused so nothing is lost.
    case legacyReadOnly
}

/// A non-blocking problem with the stored accounts, shown in Settings > General. Never blocks the app.
public struct AccountStorageIssue: Sendable, Equatable, Identifiable {
    public enum Kind: Sendable, Equatable {
        /// The database could not be opened (corrupt file, newer schema, no write access). It was not touched.
        case databaseUnavailable
        /// The one-time migration of `accounts.json` did not complete; it is retried at the next launch.
        case migrationFailed
        /// `accounts.json` could not be read; it was left untouched.
        case legacyFileUnreadable
        /// The accounts were copied but the old file could not be renamed. Nothing is lost; the copy is marked done.
        case renameFailed
        /// The saved accounts could not be read from the database.
        case loadFailed
    }
    public let kind: Kind
    public let title: String
    public let detail: String
    /// The file the issue is about, for "Reveal in Finder".
    public let path: String?
    public var id: String { "\(kind)-\(path ?? "")-\(detail)" }
}

/// What `AccountStorageLoader.load` found.
struct AccountLoad: Sendable {
    var accounts: [StoredAccount] = []
    var mode: AccountStorageMode = .sessionOnly
    /// Authoritative "this account has a saved password" values read from the old JSON file. Accounts without an entry
    /// have it derived from the Keychain (the core database has no such field).
    var passwordHints: [UUID: Bool] = [:]
    var issues: [AccountStorageIssue] = []
}

/// Loads the account list at launch and performs the ONE-TIME migration of the interim `accounts.json` into the core
/// database (MAC-010). Blocking (file and database access): call off the main actor.
///
/// Migration contract (the owner's real data goes through this code):
/// - runs only when persistence is enabled, `accounts.json` exists and the UserDefaults marker is not set;
/// - every account is saved with its OWN uuid (so the Keychain item, keyed by the same uuid, keeps matching) and its
///   file position as sort order; an account whose uuid is already in the database is skipped, so a retry after a
///   partial failure never duplicates or overwrites anything;
/// - only after ALL accounts are in the database is `accounts.json` renamed to `accounts.migrated.json` (never
///   deleted, never overwritten) and the marker set;
/// - if any save fails the file and the marker stay untouched, an issue is reported, and this session works from the
///   JSON data (merged with whatever the database already holds); the next launch retries.
/// - The Keychain is never touched here.
enum AccountStorageLoader {
    static func load(client: any EngineClient, legacy: LegacyMigration?) -> AccountLoad {
        switch client.persistenceStatus {
        case .enabled: return loadFromCore(client: client, legacy: legacy)
        case .unavailable(let path, let reason): return loadReadOnly(path: path, reason: reason, legacy: legacy)
        case .disabled, .unknown: return AccountLoad(mode: .sessionOnly)
        }
    }

    // MARK: database available

    private static func loadFromCore(client: any EngineClient, legacy: LegacyMigration?) -> AccountLoad {
        var result = AccountLoad(mode: .core)
        var fromFile: [StoredAccount] = []
        var migrationIncomplete = false

        if let legacy, !legacy.isMarkedMigrated, legacy.file.exists {
            do {
                fromFile = try legacy.file.load()
                for a in fromFile { result.passwordHints[a.id] = a.hasPassword }
                if let issue = migrate(fromFile, client: client, legacy: legacy, issues: &result.issues) {
                    result.issues.append(issue)
                    migrationIncomplete = true
                }
            } catch let e as LegacyAccountsError {
                result.issues.append(AccountStorageIssue(
                    kind: .legacyFileUnreadable, title: L("Old account list could not be read"),
                    detail: e.description + " " + L("Your accounts in the database are not affected."), path: legacy.file.fileURL.path))
            } catch {
                result.issues.append(AccountStorageIssue(kind: .legacyFileUnreadable, title: L("Old account list could not be read"),
                                                         detail: String(describing: error), path: legacy.file.fileURL.path))
            }
        }

        let saved: [SavedAccount]
        do { saved = try client.savedAccounts() } catch {
            result.issues.append(AccountStorageIssue(
                kind: .loadFailed, title: L("Saved accounts could not be read"),
                detail: PresentableError(error, action: "Read saved accounts").detail, path: nil))
            // The migration may still have produced a usable list from the file.
            result.accounts = migrationIncomplete ? fromFile : []
            return result
        }
        let rows = saved.compactMap { StoredAccount(saved: $0, hasPassword: false) }
        if migrationIncomplete {
            // The database is behind the file: show the file's accounts, but a row the database already has wins
            // (it is either identical or was edited since), and rows only the database has are kept.
            let byID = Dictionary(rows.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
            var merged = fromFile.map { byID[$0.id] ?? $0 }
            let known = Set(fromFile.map(\.id))
            merged.append(contentsOf: rows.filter { !known.contains($0.id) })
            result.accounts = merged
        } else {
            result.accounts = rows
        }
        return result
    }

    /// Returns the issue when the migration could not complete (nothing renamed, no marker). Non-fatal problems
    /// (the rename) are appended to `issues` and the migration still counts as done.
    private static func migrate(_ accounts: [StoredAccount], client: any EngineClient, legacy: LegacyMigration,
                                issues: inout [AccountStorageIssue]) -> AccountStorageIssue? {
        let retry = L("Your account file was not changed and the move to the database is tried again at the next launch.")
        let existing: Set<UUID>
        do { existing = Set(try client.savedAccounts().compactMap(\.uuid)) } catch {
            return AccountStorageIssue(kind: .migrationFailed, title: L("Accounts could not be moved to the database"),
                                       detail: "\(PresentableError(error, action: "Read saved accounts").detail) \(retry)",
                                       path: legacy.file.fileURL.path)
        }
        for a in accounts where !existing.contains(a.id) {
            do { _ = try client.saveAccount(a.saved()) } catch {
                return AccountStorageIssue(
                    kind: .migrationFailed, title: L("Accounts could not be moved to the database"),
                    detail: L("\u{201C}\(a.title)\u{201D} could not be saved: \(PresentableError(error, action: "Save account").detail) \(retry)"),
                    path: legacy.file.fileURL.path)
            }
        }
        // Every account is in the database. Rename (keep) the old file, then record the migration.
        do { try legacy.file.renameToMigrated() } catch {
            issues.append(AccountStorageIssue(
                kind: .renameFailed, title: L("Old account file could not be renamed"),
                detail: L("Your accounts were moved to the database. \(LegacyAccountsFile.fileName) could not be renamed (\(error.localizedDescription)) and is left in place; it is not used again."),
                path: legacy.file.fileURL.path))
        }
        legacy.setMarker()
        return nil
    }

    // MARK: database unavailable

    private static func loadReadOnly(path: String, reason: String, legacy: LegacyMigration?) -> AccountLoad {
        var r = AccountLoad(mode: .legacyReadOnly)
        r.issues.append(AccountStorageIssue(
            kind: .databaseUnavailable, title: L("Database could not be opened"),
            detail: L("The phone engine runs without its database, so call history is off and accounts cannot be changed in this session. The file was not modified. \(reason)"),
            path: path))
        guard let legacy else { return r }
        do {
            let list: [StoredAccount]
            if legacy.file.exists { list = try legacy.file.load() }
            else if legacy.file.migratedExists { list = try legacy.file.load(fromMigrated: true) }
            else { list = [] }
            r.accounts = list
            for a in list { r.passwordHints[a.id] = a.hasPassword }
        } catch {
            r.issues.append(AccountStorageIssue(kind: .legacyFileUnreadable, title: L("Old account list could not be read"),
                                                detail: String(describing: error), path: legacy.file.directory.path))
        }
        return r
    }
}
