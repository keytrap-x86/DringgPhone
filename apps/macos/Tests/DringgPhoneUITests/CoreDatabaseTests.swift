@testable import DringgKit
import XCTest
@testable import DringgPhoneUI

/// Engine set-up with the core database (ADR 0004): configuration, the no-persistence fallback, and the REAL core
/// against a temporary database (no network, no production data).
@MainActor
final class EngineSetupDatabaseTests: XCTestCase {
    func testConfigurationCarriesTheDatabasePath() {
        XCTAssertNil(EngineSetup.configuration(nullAudio: true).databasePath, "no path unless asked (tests never touch real data)")
        XCTAssertEqual(EngineSetup.configuration(databasePath: "/x/dringg.sqlite").databasePath, "/x/dringg.sqlite")
        XCTAssertEqual(EngineSetup.databaseFileName, "dringg.sqlite")
        let dev = AppIdentity(bundleIdentifier: "org.dringg.phone.dev")
        let base = URL(fileURLWithPath: "/tmp/base")
        XCTAssertEqual(EngineSetup.databasePath(identity: dev, base: base), "/tmp/base/DringgPhone.dev/dringg.sqlite")
    }

    func testDatabaseOpenedKeepsPersistenceEnabled() throws {
        var seen: [(EngineConfiguration, PersistenceStatus)] = []
        let fake = FakeEngine()
        let cfg = EngineSetup.configuration(nullAudio: true, databasePath: "/x/dringg.sqlite")
        _ = try EngineSetup.create(cfg) { c, _, p in seen.append((c, p)); return fake }
        XCTAssertEqual(seen.count, 1)
        XCTAssertEqual(seen[0].0.databasePath, "/x/dringg.sqlite")
        XCTAssertEqual(seen[0].1, .enabled(path: "/x/dringg.sqlite"))
    }

    func testStorageErrorStartsWithoutPersistenceAndNeverRelaxesTLS() throws {
        var seen: [EngineConfiguration] = []
        var statuses: [PersistenceStatus] = []
        let fake = FakeEngine()
        let cfg = EngineSetup.configuration(nullAudio: true, databasePath: "/x/dringg.sqlite")
        let client = try EngineSetup.create(cfg) { c, _, p in
            seen.append(c); statuses.append(p)
            if c.databasePath != nil { throw DringgError(rawStatus: 9, code: .storage, message: "file is not a database") }
            fake.persistenceStatus = p
            return fake
        }
        XCTAssertEqual(seen.count, 2, "one attempt with the database, one without; the storage error is not treated as a TLS problem")
        XCTAssertNil(seen[1].databasePath)
        XCTAssertTrue(seen[1].enableTLS, "TLS stays on")
        XCTAssertEqual(client.persistenceStatus, .unavailable(path: "/x/dringg.sqlite", reason: "file is not a database"))
        XCTAssertEqual(client.tlsStatus, .available)
    }

    func testTLSFailureKeepsTheDatabase() throws {
        var seen: [EngineConfiguration] = []
        let fake = FakeEngine()
        let client = try EngineSetup.create(EngineSetup.configuration(nullAudio: true, databasePath: "/x/dringg.sqlite")) { c, st, p in
            seen.append(c)
            if c.enableTLS { throw DringgError(rawStatus: 2, code: .invalidState, message: "no anchors") }
            fake.tlsStatus = st; fake.persistenceStatus = p
            return fake
        }
        XCTAssertEqual(seen.count, 2)
        XCTAssertEqual(seen[1].databasePath, "/x/dringg.sqlite")
        XCTAssertEqual(client.persistenceStatus, .enabled(path: "/x/dringg.sqlite"))
        XCTAssertEqual(client.tlsStatus, .unavailable(reason: "no anchors"))
    }

    func testStorageErrorOnTheFallbackIsReported() {
        XCTAssertThrowsError(try EngineSetup.create(EngineSetup.configuration(databasePath: "/x/d.sqlite")) { _, _, _ in
            throw DringgError(rawStatus: 9, code: .storage, message: "still broken")
        }) { XCTAssertEqual(($0 as? DringgError)?.code, .storage) }
    }

    func testLogDescriptionHasThePathOnly() {
        XCTAssertEqual(PersistenceStatus.enabled(path: "/a/b.sqlite").logDescription, "persistence=enabled database=/a/b.sqlite")
        XCTAssertEqual(PersistenceStatus.disabled.logDescription, "persistence=disabled")
        XCTAssertTrue(PersistenceStatus.unavailable(path: "/a/b.sqlite", reason: "corrupt").logDescription.contains("/a/b.sqlite"))
    }

    func testGeneralPaneStatusText() {
        XCTAssertEqual(GeneralPane.databaseStatus(.enabled(path: "/p")), "On")
        XCTAssertEqual(GeneralPane.databaseStatus(.unavailable(path: "/p", reason: "x")), "Could not be opened")
        XCTAssertEqual(GeneralPane.databaseStatus(.disabled), "Off (not configured)")
    }
}

/// The real core against a temporary database file.
@MainActor
final class RealCoreDatabaseTests: XCTestCase {
    var dir: URL!
    var path: String { dir.appendingPathComponent("dringg.sqlite").path }

    override func setUp() async throws {
        dir = FileManager.default.temporaryDirectory.appendingPathComponent("dringg-core-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    }
    override func tearDown() async throws { try? FileManager.default.removeItem(at: dir) }

    func allBytes() throws -> Data {
        var d = Data()
        for f in try FileManager.default.contentsOfDirectory(atPath: dir.path) { d.append(try Data(contentsOf: dir.appendingPathComponent(f))) }
        return d
    }

    func testSettingsPersistWithTheSameUUIDAndNoPasswordReachesTheDatabaseFile() async throws {
        let secrets = InMemorySecretStore()
        let password = "s3cr3t-Passw0rd-\(UUID().uuidString)"
        let cfg = EngineSetup.configuration(nullAudio: true, databasePath: path)
        let store = AppStore(factory: EngineSetup.factory(cfg), secrets: secrets)
        await store.start()
        XCTAssertEqual(store.engineStatus, .running)
        XCTAssertEqual(store.persistence, .enabled(path: path))
        XCTAssertEqual(store.accountStorageMode, .core)
        let a = StoredAccount(displayName: "Test", username: "1003", domain: "127.0.0.1:59999", enabled: false, hasPassword: true)
        let err = await store.saveAccount(a, password: password)
        XCTAssertNil(err)
        XCTAssertEqual(try secrets.password(for: a.id), password, "the password is in the secret store")
        await store.shutdown()

        // "Relaunch": a new store on the same database restores the account from the core, same uuid.
        let again = AppStore(factory: EngineSetup.factory(cfg), secrets: secrets)
        await again.start()
        XCTAssertEqual(again.state.profiles.map(\.id), [a.id])
        XCTAssertEqual(again.state.profiles.first?.settings.displayName, "Test")
        XCTAssertEqual(again.state.profiles.first?.settings.hasPassword, true, "derived from the Keychain item")
        XCTAssertNotNil(again.state.profiles.first?.engineID)
        await again.shutdown()

        // The non-secret database holds no password, in the main file or the write-ahead log.
        let bytes = try allBytes()
        XCTAssertFalse(bytes.isEmpty)
        XCTAssertNil(bytes.range(of: Data(password.utf8)), "no password in the database bytes")
        XCTAssertNil(bytes.range(of: Data("s3cr3t".utf8)))
        XCTAssertNotNil(bytes.range(of: Data("127.0.0.1:59999".utf8)), "sanity: the settings themselves are in the file")
        let attrs = try FileManager.default.attributesOfItem(atPath: path)
        XCTAssertEqual((attrs[.posixPermissions] as? NSNumber)?.intValue, 0o600)
    }

    func testCorruptDatabaseIsNeverModifiedAndTheEngineStartsWithoutPersistence() async throws {
        let garbage = Data("this is not a sqlite database, do not touch me\n".utf8)
        try garbage.write(to: URL(fileURLWithPath: path))
        let legacyDir = dir.appendingPathComponent("legacy")
        let old = StoredAccount(username: "1001", domain: "127.0.0.1:59999", enabled: false)
        try writeLegacy([old], to: legacyDir)
        let oldBytes = try Data(contentsOf: LegacyAccountsFile(directory: legacyDir).fileURL)

        let suite = "org.dringg.phone.tests.CoreDatabaseTests-140"
        UserDefaults.standard.removePersistentDomain(forName: suite)   // fixed name: no new plist per run
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let legacy = LegacyMigration(file: LegacyAccountsFile(directory: legacyDir), defaults: defaults, identity: AppIdentity(bundleIdentifier: suite))
        let store = AppStore(factory: EngineSetup.factory(EngineSetup.configuration(nullAudio: true, databasePath: path)),
                             secrets: InMemorySecretStore(), legacy: legacy)
        await store.start()

        XCTAssertEqual(store.engineStatus, .running, "the engine runs without persistence")
        guard case .unavailable(let p, let reason) = store.persistence else { return XCTFail("\(store.persistence)") }
        XCTAssertEqual(p, path); XCTAssertFalse(reason.isEmpty)
        XCTAssertEqual(store.accountStorageMode, .legacyReadOnly)
        XCTAssertEqual(store.state.profiles.map(\.id), [old.id], "the old accounts still appear and work")
        XCTAssertNotNil(store.state.profiles.first?.engineID)
        XCTAssertEqual(store.storageIssues.first?.kind, .databaseUnavailable)
        XCTAssertEqual(store.storageIssues.first?.path, path)
        XCTAssertEqual(try Data(contentsOf: URL(fileURLWithPath: path)), garbage, "the database file is byte-for-byte unchanged")
        XCTAssertEqual(try Data(contentsOf: LegacyAccountsFile(directory: legacyDir).fileURL), oldBytes, "accounts.json untouched")
        XCTAssertFalse(defaults.bool(forKey: legacy.markerKey))
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: dir.path).sorted(), ["dringg.sqlite", "legacy"], "no -wal/-shm or other files")

        let history = HistoryModel(store: store)
        await history.reload()
        XCTAssertNotNil(history.unavailableReason)
        XCTAssertTrue(history.entries.isEmpty)
        await store.shutdown()
    }
}
