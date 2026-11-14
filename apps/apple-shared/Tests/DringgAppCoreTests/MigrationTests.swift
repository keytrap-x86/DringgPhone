@testable import DringgKit
import XCTest
@testable import DringgAppCore

/// Writes a version-1 `accounts.json` exactly as the interim repository did (test fixture only; the app never writes it).
func writeLegacy(_ accounts: [StoredAccount], to dir: URL) throws {
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    let doc = LegacyAccountsFile.Document(accounts: accounts.map {
        LegacyAccountsFile.Entry(id: $0.id, displayName: $0.displayName, username: $0.username, domain: $0.domain,
                                 authUsername: $0.authUsername, outboundProxy: $0.outboundProxy, transport: $0.transport,
                                 srtp: $0.srtp, registrationExpirySeconds: $0.registrationExpirySeconds,
                                 srtpAllowInsecureSignaling: $0.srtpAllowInsecureSignaling, enabled: $0.enabled,
                                 hasPassword: $0.hasPassword)
    })
    let enc = JSONEncoder(); enc.outputFormatting = [.prettyPrinted, .sortedKeys]
    try enc.encode(doc).write(to: LegacyAccountsFile(directory: dir).fileURL)
}

/// Secret store that records every write and delete (migration must never touch the Keychain).
final class RecordingSecrets: SecretStore, @unchecked Sendable {
    let inner = InMemorySecretStore()
    private let lock = NSLock()
    private var _writes = 0
    var writes: Int { lock.lock(); defer { lock.unlock() }; return _writes }
    func password(for a: UUID) throws -> String? { try inner.password(for: a) }
    func setPassword(_ p: String, for a: UUID) throws { lock.lock(); _writes += 1; lock.unlock(); try inner.setPassword(p, for: a) }
    func deletePassword(for a: UUID) throws { lock.lock(); _writes += 1; lock.unlock(); try inner.deletePassword(for: a) }
}

@MainActor
final class MigrationTests: XCTestCase {
    var dir: URL!
    var suite: String!
    var defaults: UserDefaults!
    var identity: AppIdentity!
    var secrets: RecordingSecrets!
    var fake: FakeEngine!
    var file: LegacyAccountsFile { LegacyAccountsFile(directory: dir) }

    let a = StoredAccount(displayName: "Home", username: "1001", domain: "pbx.example:5060", transport: .tls, srtp: .mandatory, enabled: true, hasPassword: true)
    let b = StoredAccount(username: "1002", domain: "pbx.example:5060", authUsername: "auth", outboundProxy: "sip:proxy", transport: .tcp,
                          registrationExpirySeconds: 120, srtpAllowInsecureSignaling: true, enabled: false)
    let c = StoredAccount(username: "1003", domain: "other.example", srtp: .optional, hasPassword: true)

    override func setUp() async throws {
        dir = FileManager.default.temporaryDirectory.appendingPathComponent("dringg-migration-\(UUID().uuidString)")
        suite = "org.dringg.phone.tests.MigrationTests-47"
        UserDefaults.standard.removePersistentDomain(forName: suite)   // fixed name: no new plist per run
        defaults = UserDefaults(suiteName: suite)!
        identity = AppIdentity(bundleIdentifier: suite)
        secrets = RecordingSecrets()
        fake = FakeEngine(); fake.autoIncrement = true
    }
    override func tearDown() async throws {
        try? FileManager.default.removeItem(at: dir)
        defaults.removePersistentDomain(forName: suite)
    }

    func legacy() -> LegacyMigration { LegacyMigration(file: file, defaults: defaults, identity: identity) }
    func launch() async -> AppStore {
        let store = AppStore(factory: { [fake] in fake! }, secrets: secrets, legacy: legacy())
        await store.start()
        return store
    }
    var fileBytes: Data? { try? Data(contentsOf: file.fileURL) }

    // MARK: fresh install

    func testFreshInstallHasNothingToMigrate() async throws {
        let store = await launch()
        XCTAssertEqual(store.accountStorageMode, .core)
        XCTAssertTrue(store.state.profiles.isEmpty)
        XCTAssertTrue(store.storageIssues.isEmpty)
        XCTAssertFalse(legacy().isMarkedMigrated, "no file, nothing to record")
        XCTAssertFalse(FileManager.default.fileExists(atPath: file.migratedURL.path))
        XCTAssertEqual(fake.dbCalls.filter { $0.hasPrefix("saveAccount") }, [])
        await store.shutdown()
    }

    // MARK: migration succeeds

    func testMigrationSavesSameUUIDsInFileOrderThenRenamesAndMarks() async throws {
        try writeLegacy([a, b, c], to: dir)
        let original = try XCTUnwrap(fileBytes)
        try secrets.inner.setPassword("pw-a", for: a.id)   // c's Keychain item is missing on purpose
        let store = await launch()

        XCTAssertEqual(fake.savedRows.map(\.uuid), [a.id, b.id, c.id], "same uuids, file order")
        XCTAssertEqual(fake.savedRows.map(\.sortOrder), [0, 1, 2])
        let rowB = try XCTUnwrap(fake.savedRows.first { $0.uuid == b.id })
        XCTAssertEqual(rowB.authUsername, "auth"); XCTAssertEqual(rowB.outboundProxy, "sip:proxy")
        XCTAssertEqual(rowB.transport, .tcp); XCTAssertEqual(rowB.registrationExpiry, 120)
        XCTAssertTrue(rowB.srtpAllowInsecureSignaling); XCTAssertFalse(rowB.enabled)
        XCTAssertEqual(fake.savedRows.first { $0.uuid == a.id }?.srtp, .mandatory)

        XCTAssertFalse(file.exists, "accounts.json was renamed")
        XCTAssertEqual(try Data(contentsOf: file.migratedURL), original, "the old file is kept byte for byte")
        XCTAssertTrue(legacy().isMarkedMigrated)
        XCTAssertTrue(store.storageIssues.isEmpty)
        XCTAssertEqual(store.accountStorageMode, .core)
        XCTAssertEqual(secrets.writes, 0, "the migration never wrote or deleted a Keychain item")

        // The session behaves exactly as before: password handed over, missing Keychain item = password required.
        XCTAssertEqual(store.state.profiles.map(\.id), [a.id, b.id, c.id])
        XCTAssertEqual(fake.addedConfigs.first?.password, "pw-a")
        XCTAssertEqual(fake.addedConfigs.first?.uuid, a.id)
        XCTAssertTrue(store.state.profiles[2].passwordRequired)
        await store.shutdown()
    }

    func testSecondLaunchReadsTheDatabaseOnlyAndDerivesPasswordFlagFromKeychain() async throws {
        try writeLegacy([a, b], to: dir)
        try secrets.inner.setPassword("pw-a", for: a.id)
        var s = await launch(); await s.shutdown()
        fake = { let f = FakeEngine(); f.autoIncrement = true; f.seedSaved(self.fake.savedRows); return f }()
        s = await launch()
        XCTAssertEqual(s.state.profiles.map(\.id), [a.id, b.id])
        XCTAssertEqual(s.state.profiles.map(\.settings.hasPassword), [true, false])
        XCTAssertEqual(fake.addedConfigs.first?.password, "pw-a")
        XCTAssertEqual(fake.dbCalls.filter { $0.hasPrefix("saveAccount") }, [], "nothing is migrated twice")
        await s.shutdown()
    }

    // MARK: partial failure and retry

    func testPartialFailureLeavesFileUntouchedKeepsWorkingFromJSONAndRetriesWithoutDuplicates() async throws {
        try writeLegacy([a, b, c], to: dir)
        let original = try XCTUnwrap(fileBytes)
        try secrets.inner.setPassword("pw-a", for: a.id); try secrets.inner.setPassword("pw-c", for: c.id)
        fake.failSaveFor = ["1002"]
        var store = await launch()

        XCTAssertEqual(fake.savedRows.map(\.uuid), [a.id], "only the first account made it before the failure")
        XCTAssertEqual(try Data(contentsOf: file.fileURL), original, "accounts.json untouched")
        XCTAssertFalse(FileManager.default.fileExists(atPath: file.migratedURL.path))
        XCTAssertFalse(legacy().isMarkedMigrated, "no marker after a failure")
        XCTAssertEqual(store.storageIssues.map(\.kind), [.migrationFailed], "a non-blocking error state")
        XCTAssertTrue(store.storageIssues[0].detail.contains("1002") || store.storageIssues[0].detail.contains("disk I/O error"))
        XCTAssertTrue(store.storageIssues[0].detail.contains("tried again"))
        XCTAssertNil(store.lastError, "not a blocking banner")
        XCTAssertEqual(store.state.profiles.map(\.id), [a.id, b.id, c.id], "this session still works from the JSON data")
        XCTAssertEqual(fake.addedConfigs.count, 3, "all accounts are handed to the engine")
        await store.shutdown()

        // Next launch: the failure is gone. An edit made to the already-saved row meanwhile must survive.
        var edited = fake.savedRows[0]; edited.displayName = "Edited in the database"
        let rows = [edited]
        fake = FakeEngine(); fake.autoIncrement = true; fake.seedSaved(rows)
        store = await launch()
        XCTAssertEqual(fake.savedRows.map(\.uuid), [a.id, b.id, c.id], "no duplicates: same uuids")
        XCTAssertEqual(Set(fake.savedRows.compactMap(\.uuid)).count, 3)
        XCTAssertEqual(fake.savedRows.first { $0.uuid == a.id }?.displayName, "Edited in the database", "an existing row is never overwritten")
        XCTAssertEqual(fake.dbCalls.filter { $0.hasPrefix("saveAccount") }.count, 2, "only the missing accounts are saved")
        XCTAssertFalse(file.exists)
        XCTAssertEqual(try Data(contentsOf: file.migratedURL), original)
        XCTAssertTrue(legacy().isMarkedMigrated)
        XCTAssertTrue(store.storageIssues.isEmpty)
        await store.shutdown()
    }

    func testFailureReadingTheDatabaseDuringMigrationAlsoLeavesEverythingUntouched() async throws {
        try writeLegacy([a], to: dir)
        let original = try XCTUnwrap(fileBytes)
        fake.failSavedAccountsRead = DringgError(rawStatus: 5, code: .storage, message: "locked")
        let store = await launch()
        XCTAssertEqual(try Data(contentsOf: file.fileURL), original)
        XCTAssertFalse(legacy().isMarkedMigrated)
        XCTAssertEqual(Set(store.storageIssues.map(\.kind)), [.migrationFailed, .loadFailed])
        XCTAssertEqual(store.state.profiles.map(\.id), [a.id], "still usable from the JSON data")
        await store.shutdown()
    }

    // MARK: already migrated

    func testAlreadyMigratedMarkerPreventsAnotherMigration() async throws {
        defaults.set(true, forKey: legacy().markerKey)
        try writeLegacy([a, b], to: dir)       // a stray old file must not be imported again
        let original = try XCTUnwrap(fileBytes)
        fake.seedSaved([c.saved()])
        let store = await launch()
        XCTAssertEqual(store.state.profiles.map(\.id), [c.id])
        XCTAssertEqual(fake.dbCalls.filter { $0.hasPrefix("saveAccount") }, [])
        XCTAssertEqual(try Data(contentsOf: file.fileURL), original, "the file is not touched")
        XCTAssertTrue(store.storageIssues.isEmpty)
        await store.shutdown()
    }

    func testMigratedFileNameIsNeverOverwritten() throws {
        try writeLegacy([a], to: dir)
        try Data("older copy".utf8).write(to: file.migratedURL)
        let name = try file.renameToMigrated()
        XCTAssertEqual(name, "accounts.migrated-2.json")
        XCTAssertEqual(try String(contentsOf: file.migratedURL, encoding: .utf8), "older copy")
        XCTAssertFalse(file.exists)
    }

    func testRenameFailureStillCountsAsMigratedAndIsReported() async throws {
        try writeLegacy([a], to: dir)
        // Make the rename impossible: the directory is read-only.
        try FileManager.default.setAttributes([.posixPermissions: 0o500], ofItemAtPath: dir.path)
        defer { try? FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: dir.path) }
        let store = await launch()
        XCTAssertEqual(fake.savedRows.map(\.uuid), [a.id])
        XCTAssertTrue(legacy().isMarkedMigrated, "the copy is complete: never migrate (and overwrite later edits) again")
        XCTAssertEqual(store.storageIssues.map(\.kind), [.renameFailed])
        XCTAssertTrue(file.exists, "nothing was deleted")
        await store.shutdown()
    }

    func testUnreadableOldFileIsReportedAndLeftAlone() async throws {
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        try Data("{ not json".utf8).write(to: file.fileURL)
        fake.seedSaved([c.saved()])
        let store = await launch()
        XCTAssertEqual(store.storageIssues.map(\.kind), [.legacyFileUnreadable])
        XCTAssertEqual(try String(contentsOf: file.fileURL, encoding: .utf8), "{ not json", "not moved aside, not rewritten")
        XCTAssertFalse(FileManager.default.fileExists(atPath: dir.appendingPathComponent("accounts.corrupt.json").path))
        XCTAssertFalse(legacy().isMarkedMigrated)
        XCTAssertEqual(store.state.profiles.map(\.id), [c.id], "accounts in the database still load")
        await store.shutdown()
    }

    // MARK: database cannot be opened

    func unavailable() { fake.persistenceStatus = .unavailable(path: dir.appendingPathComponent("dringg.sqlite").path, reason: "file is not a database") }

    func testCorruptDatabaseFallsBackToReadOnlyJSONAndKeepsWorking() async throws {
        try writeLegacy([a, b], to: dir)
        let original = try XCTUnwrap(fileBytes)
        try secrets.inner.setPassword("pw-a", for: a.id)
        unavailable()
        let store = await launch()

        XCTAssertEqual(store.accountStorageMode, .legacyReadOnly)
        XCTAssertEqual(store.persistence, .unavailable(path: dir.appendingPathComponent("dringg.sqlite").path, reason: "file is not a database"))
        XCTAssertEqual(store.state.profiles.map(\.id), [a.id, b.id], "the accounts still appear")
        XCTAssertEqual(fake.addedConfigs.count, 2, "and work this session")
        XCTAssertEqual(fake.addedConfigs.first?.password, "pw-a")
        let issue = try XCTUnwrap(store.storageIssues.first)
        XCTAssertEqual(issue.kind, .databaseUnavailable)
        XCTAssertEqual(issue.path, dir.appendingPathComponent("dringg.sqlite").path, "Settings shows the path and a Reveal in Finder button")
        XCTAssertTrue(issue.detail.contains("file is not a database"))
        XCTAssertEqual(try Data(contentsOf: file.fileURL), original, "accounts.json untouched, not renamed")
        XCTAssertFalse(legacy().isMarkedMigrated)
        XCTAssertEqual(fake.dbCalls, [], "the unavailable database is never touched")

        // Read-only: no add / edit / delete, nothing is lost.
        let refused = await store.saveAccount(StoredAccount(username: "new", domain: "d"), password: nil)
        XCTAssertEqual(refused?.title, "Accounts are read-only")
        let editRefused = await store.saveAccount(a, password: nil)
        XCTAssertEqual(editRefused?.title, "Accounts are read-only")
        let deleteRefused = await store.deleteAccount(a.id)
        XCTAssertEqual(deleteRefused?.title, "Accounts are read-only")
        XCTAssertEqual(store.state.profiles.count, 2)
        XCTAssertEqual(secrets.writes, 0)
        // Enabling/disabling is a runtime action and still works (this session only).
        let toggled = await store.setAccountEnabled(false, for: b.id)
        XCTAssertNil(toggled)
        XCTAssertEqual(fake.dbCalls, [])
        XCTAssertEqual(try Data(contentsOf: file.fileURL), original)
        await store.shutdown()
    }

    func testCorruptDatabaseFallsBackToMigratedFileWhenThatIsAllThereIs() async throws {
        try writeLegacy([a], to: dir)
        try file.renameToMigrated()
        unavailable()
        let store = await launch()
        XCTAssertEqual(store.state.profiles.map(\.id), [a.id])
        XCTAssertEqual(store.accountStorageMode, .legacyReadOnly)
        XCTAssertTrue(FileManager.default.fileExists(atPath: file.migratedURL.path))
        await store.shutdown()
    }

    func testCorruptDatabaseWithNoOldFilesStillStartsAndExplains() async throws {
        unavailable()
        let store = await launch()
        XCTAssertEqual(store.engineStatus, .running)
        XCTAssertTrue(store.state.profiles.isEmpty)
        XCTAssertEqual(store.storageIssues.map(\.kind), [.databaseUnavailable])
        await store.shutdown()
    }
}
