@testable import DringgKit
import Security
import XCTest
@testable import DringgPhoneUI

// MARK: Keychain (real)

final class KeychainSecretStoreTests: XCTestCase {
    /// Uses the REAL login Keychain with a unique throwaway service and removes the item afterwards.
    func testRoundTripAgainstRealKeychain() throws {
        let service = "org.dringg.phone.test.\(UUID().uuidString)"
        let store = KeychainSecretStore(service: service)
        let account = UUID()
        defer { try? store.deletePassword(for: account) }

        XCTAssertNil(try readOrSkip(store, account), "fresh item must not exist")
        do { try store.setPassword("first-secret", for: account) } catch let e as SecretStoreError {
            if let s = e.status, [errSecNotAvailable, errSecInteractionNotAllowed, errSecMissingEntitlement, -25308].contains(OSStatus(s)) {
                throw XCTSkip("Keychain unavailable in this environment: \(e)")
            }
            throw e
        }
        XCTAssertEqual(try store.password(for: account), "first-secret")
        try store.setPassword("second-secret", for: account)           // update path
        XCTAssertEqual(try store.password(for: account), "second-secret")
        try store.deletePassword(for: account)
        XCTAssertNil(try store.password(for: account))
        try store.deletePassword(for: account)                          // deleting a missing item is not an error
        print("KEYCHAIN TEST RAN against the real Keychain (service \(service))")
    }

    private func readOrSkip(_ s: KeychainSecretStore, _ a: UUID) throws -> String? {
        do { return try s.password(for: a) } catch let e as SecretStoreError {
            if let st = e.status, [errSecNotAvailable, errSecInteractionNotAllowed, errSecMissingEntitlement].contains(OSStatus(st)) {
                throw XCTSkip("Keychain unavailable in this environment: \(e)")
            }
            throw e
        }
    }

    func testErrorsAreSurfacedNotIgnored() {
        let store = InMemorySecretStore()
        store.failure = SecretStoreError(operation: "read", status: -25293, message: "denied")
        XCTAssertThrowsError(try store.password(for: UUID()))
        XCTAssertFalse(String(describing: store.failure!).contains("secret"))
    }
}

// MARK: Settings mapping (StoredAccount <-> SavedAccount)

final class SavedAccountMappingTests: XCTestCase {
    func testRoundTripKeepsEverythingAndHasNoPasswordField() {
        let a = StoredAccount(displayName: "Home", username: "1003", domain: "pbx.example:5060", authUsername: "auth",
                              outboundProxy: "sip:proxy", transport: .tcp, srtp: .mandatory, registrationExpirySeconds: 300,
                              srtpAllowInsecureSignaling: true, enabled: false, hasPassword: true, sortOrder: 7)
        let saved = a.saved()
        XCTAssertEqual(saved.uuid, a.id)
        XCTAssertEqual(saved.transport, .tcp); XCTAssertEqual(saved.srtp, .mandatory)
        XCTAssertEqual(saved.sortOrder, 7); XCTAssertFalse(saved.enabled)
        XCTAssertTrue(saved.srtpAllowInsecureSignaling)
        let back = StoredAccount(saved: saved, hasPassword: true)
        XCTAssertEqual(back, a)
        // The mapping type has no secret: nothing in its description can be a password.
        XCTAssertFalse(String(reflecting: saved).lowercased().contains("password"))
    }

    func testUnknownValuesFailClosed() {
        var s = SavedAccount(uuid: UUID(), username: "u", domain: "d")
        s.srtp = .unknown(9); s.transport = .unknown(9)
        let a = StoredAccount(saved: s, hasPassword: false)
        XCTAssertEqual(a?.srtp, .mandatory, "an unknown SRTP mode is never shown as off")
        XCTAssertEqual(a?.transport, .udp)
        XCTAssertNil(StoredAccount(saved: SavedAccount(username: "u", domain: "d"), hasPassword: false), "a row without uuid is unusable")
    }

    func testConfigurationCarriesPasswordOnlyWhenGivenAndLinksHistoryByUUID() {
        let a = StoredAccount(username: "u", domain: "d", transport: .tcp, srtp: .optional, srtpAllowInsecureSignaling: true, enabled: false)
        let c = a.configuration(password: "pw")
        XCTAssertEqual(c.password, "pw"); XCTAssertEqual(c.transport, .tcp); XCTAssertEqual(c.srtp, .optional)
        XCTAssertTrue(c.srtpAllowInsecureSignaling); XCTAssertFalse(c.registerOnAdd)
        XCTAssertEqual(c.uuid, a.id, "live accounts carry the saved uuid so history rows link to them")
        XCTAssertNil(a.configuration(password: nil).password)
    }
}

// MARK: Store with accounts (core database)

@MainActor
final class AccountStoreTests: XCTestCase {
    var secrets: InMemorySecretStore!
    var fake: FakeEngine!

    override func setUp() async throws {
        secrets = InMemorySecretStore()
        fake = FakeEngine(); fake.autoIncrement = true
    }

    func makeStore() -> AppStore { AppStore(factory: { [fake] in fake! }, secrets: secrets) }

    func seed(_ accounts: [StoredAccount]) {
        fake.seedSaved(accounts.enumerated().map { var s = $0.element.saved(); s.sortOrder = Int32($0.offset); return s })
    }

    func testRestoreOnLaunchReadsCoreHandsPasswordToEngineAndUsesKeychainAsTruth() async throws {
        let ok = StoredAccount(username: "1001", domain: "d1", hasPassword: true)
        let open = StoredAccount(username: "1003", domain: "d3", enabled: false)
        seed([ok, open])
        try secrets.setPassword("pw-ok", for: ok.id)

        let store = makeStore()
        await store.start()
        XCTAssertEqual(store.accountStorageMode, .core)
        XCTAssertEqual(fake.calls, ["addAccount:1001@d1", "addAccount:1003@d3"])
        XCTAssertEqual(fake.addedConfigs[0].password, "pw-ok")
        XCTAssertEqual(fake.addedConfigs[0].uuid, ok.id, "history rows link to the saved account")
        XCTAssertNil(fake.addedConfigs[1].password)
        XCTAssertFalse(fake.addedConfigs[1].registerOnAdd, "disabled account is added unregistered")
        let p = store.state.profiles
        XCTAssertEqual(p.map(\.settings.username), ["1001", "1003"])
        XCTAssertTrue(p[0].settings.hasPassword, "derived from the Keychain item")
        XCTAssertFalse(p[1].settings.hasPassword)
        XCTAssertNil(store.lastError)
        XCTAssertFalse(String(reflecting: store.state).contains("pw-ok"))
        await store.shutdown()
    }

    func testRestoreWithUnreadableKeychainSurfacesError() async throws {
        let a = StoredAccount(username: "1001", domain: "d1", hasPassword: true)
        seed([a])
        secrets.failure = SecretStoreError(operation: "read", status: -25293, message: "authorization failed")
        let store = makeStore()
        await store.start()
        XCTAssertTrue(store.state.profiles[0].passwordRequired)
        XCTAssertTrue(store.lastError?.detail.contains("authorization failed") == true)
        XCTAssertEqual(fake.calls, [])
        await store.shutdown()
    }

    func testRestoreEngineRejectionKeepsAccountVisibleWithReason() async throws {
        seed([StoredAccount(username: "1001", domain: "d1")])
        fake.failAdd = DringgError(rawStatus: 1, code: .invalidArgument, message: "bad domain")
        let store = makeStore()
        await store.start()
        XCTAssertNil(store.state.profiles[0].engineID)
        XCTAssertTrue(store.state.profiles[0].engineError?.contains("bad domain") == true)
        await store.shutdown()
    }

    func testUnreadableDatabaseListIsReportedNotSilent() async throws {
        fake.failSavedAccountsRead = DringgError(rawStatus: 5, code: .storage, message: "disk I/O error")
        let store = makeStore()
        await store.start()
        XCTAssertTrue(store.state.profiles.isEmpty)
        XCTAssertEqual(store.storageIssues.map(\.kind), [.loadFailed])
        XCTAssertTrue(store.storageIssues[0].detail.contains("disk I/O error"))
        await store.shutdown()
    }

    func testSaveNewAccountStoresPasswordInSecretStoreOnlyAndSettingsInCore() async throws {
        let store = makeStore(); await store.start()
        let s = StoredAccount(username: "1003", domain: "d", hasPassword: true)
        let err = await store.saveAccount(s, password: "hunter2")
        XCTAssertNil(err)
        XCTAssertEqual(try secrets.password(for: s.id), "hunter2")
        XCTAssertEqual(fake.addedConfigs.last?.password, "hunter2")
        XCTAssertEqual(fake.addedConfigs.last?.uuid, s.id)
        XCTAssertTrue(store.state.profiles[0].settings.hasPassword)
        XCTAssertFalse(String(reflecting: store.state).contains("hunter2"))
        XCTAssertEqual(fake.savedRows.map(\.uuid), [s.id], "settings are in the core database with the same uuid")
        // No password anywhere in what the database holds.
        XCTAssertFalse(String(reflecting: fake.savedRows).contains("hunter2"))
        await store.shutdown()
    }

    func testCoreValidationErrorIsReturnedInlineAndNothingPersisted() async throws {
        let store = makeStore(); await store.start()
        fake.failAdd = DringgError(rawStatus: 1, code: .invalidArgument, message: "SDES keys over non-TLS signalling refused")
        let s = StoredAccount(username: "u", domain: "d", srtp: .mandatory)
        let err = await store.saveAccount(s, password: "pw")
        XCTAssertTrue(err?.detail.contains("SDES keys") == true)
        XCTAssertNil(store.lastError, "inline, not the global banner")
        XCTAssertTrue(store.state.profiles.isEmpty)
        XCTAssertEqual(secrets.count, 0, "no password stored for a rejected account")
        XCTAssertEqual(fake.savedRows, [])
        await store.shutdown()
    }

    func testDatabaseWriteFailureIsReported() async throws {
        let store = makeStore(); await store.start()
        fake.failSaveFor = ["u"]
        let err = await store.saveAccount(StoredAccount(username: "u", domain: "d"), password: nil)
        XCTAssertEqual(err?.title, "Save account failed")
        XCTAssertTrue(err?.detail.contains("disk I/O error") == true)
        await store.shutdown()
    }

    func testKeychainWriteFailureRollsBackEngineAccount() async throws {
        let store = makeStore(); await store.start()
        secrets.failure = SecretStoreError(operation: "add", status: -25308, message: "interaction not allowed")
        let err = await store.saveAccount(StoredAccount(username: "u", domain: "d"), password: "pw")
        XCTAssertTrue(err?.detail.contains("interaction not allowed") == true)
        XCTAssertTrue(store.state.profiles.isEmpty)
        XCTAssertTrue(fake.calls.contains("removeAccount:1"))
        XCTAssertEqual(fake.savedRows, [])
        await store.shutdown()
    }

    func testEditKeepsSavedPasswordWhenBlankAndReplacesEngineAccountAndKeepsOrder() async throws {
        let store = makeStore(); await store.start()
        let first = StoredAccount(username: "first", domain: "d")
        let s = StoredAccount(username: "u", domain: "d")
        _ = await store.saveAccount(first, password: nil)
        _ = await store.saveAccount(s, password: "pw1")
        XCTAssertEqual(store.state.profiles.map(\.settings.sortOrder), [0, 1])
        fake.autoIncrement = true
        var edited = store.state.profiles[1].settings; edited.displayName = "Work"; edited.sortOrder = 0
        let err = await store.saveAccount(edited, password: "")
        XCTAssertNil(err)
        XCTAssertEqual(fake.addedConfigs.last?.password, "pw1", "saved password re-read from the secret store")
        XCTAssertEqual(fake.addedConfigs.last?.displayName, "Work")
        XCTAssertEqual(store.state.profiles.count, 2)
        XCTAssertEqual(store.state.profiles[1].settings.sortOrder, 1, "the account keeps its position")
        XCTAssertEqual(fake.savedRows.count, 2, "same uuid is updated, not duplicated")
        XCTAssertEqual(fake.savedRows.first { $0.uuid == s.id }?.displayName, "Work")
        _ = await store.saveAccount(edited, password: "pw2")
        XCTAssertEqual(try secrets.password(for: s.id), "pw2")
        await store.shutdown()
    }

    func testFailedEditRestoresPreviousEngineAccount() async throws {
        let store = makeStore(); await store.start()
        let s = StoredAccount(username: "u", domain: "d")
        _ = await store.saveAccount(s, password: "pw1")
        var edited = s; edited.displayName = "Broken"
        fake.failAdd = DringgError(rawStatus: 1, code: .invalidArgument, message: "rejected")
        fake.failAddRemaining = 1   // the edit's add fails, the rollback add succeeds
        let err = await store.saveAccount(edited, password: nil)
        XCTAssertTrue(err?.detail.contains("rejected") == true)
        XCTAssertEqual(store.state.profiles.count, 1)
        XCTAssertNotNil(store.state.profiles[0].engineID, "previous account is back in the engine")
        XCTAssertNil(store.state.profiles[0].settings.displayName, "old settings kept")
        XCTAssertEqual(fake.addedConfigs.last?.password, "pw1", "rollback re-supplies the old password")
        XCTAssertNil(fake.savedRows.first?.displayName, "the database still has the old settings")
        await store.shutdown()
    }

    func testEditMissingSavedPasswordAsksAgain() async throws {
        // The old JSON said "has a password" but the Keychain item is gone (hint = true) -> password required.
        let s = StoredAccount(username: "u", domain: "d", hasPassword: true)
        seed([s])
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("dringg-store-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: dir) }
        try writeLegacy([s], to: dir)
        let suite = "org.dringg.phone.tests.AccountTests-254"
        UserDefaults.standard.removePersistentDomain(forName: suite)   // fixed name: no new plist per run
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let legacy = LegacyMigration(file: LegacyAccountsFile(directory: dir), defaults: defaults, identity: AppIdentity(bundleIdentifier: suite))
        let store = AppStore(factory: { [fake] in fake! }, secrets: secrets, legacy: legacy)
        await store.start()
        XCTAssertTrue(store.state.profiles[0].passwordRequired)
        let err = await store.saveAccount(s, password: nil)
        XCTAssertTrue(err?.detail.contains("password is missing") == true)
        let ok = await store.saveAccount(s, password: "new")
        XCTAssertNil(ok)
        XCTAssertFalse(store.state.profiles[0].passwordRequired)
        XCTAssertNotNil(store.state.profiles[0].engineID)
        await store.shutdown()
    }

    func testEnableDisableRegistersAndPersists() async throws {
        let store = makeStore(); await store.start()
        let s = StoredAccount(username: "u", domain: "d")
        _ = await store.saveAccount(s, password: nil)
        let e1 = await store.setAccountEnabled(false, for: s.id)
        XCTAssertNil(e1)
        XCTAssertTrue(fake.calls.contains("setRegistered:1:false"))
        XCTAssertEqual(fake.savedRows.first?.enabled, false)
        _ = await store.setAccountEnabled(true, for: s.id)
        XCTAssertTrue(fake.calls.contains("setRegistered:1:true"))
        XCTAssertEqual(fake.savedRows.first?.enabled, true)
        await store.shutdown()
    }

    func testDeleteRemovesEngineAccountKeychainItemAndSettings() async throws {
        let store = makeStore(); await store.start()
        let s = StoredAccount(username: "u", domain: "d")
        _ = await store.saveAccount(s, password: "pw")
        XCTAssertEqual(secrets.count, 1)
        let err = await store.deleteAccount(s.id)
        XCTAssertNil(err)
        XCTAssertEqual(secrets.count, 0)
        XCTAssertTrue(fake.calls.contains("removeAccount:1"))
        XCTAssertTrue(store.state.profiles.isEmpty)
        XCTAssertEqual(fake.savedRows, [])
        await store.shutdown()
    }

    func testDeleteAbortsWhenKeychainDeleteFails() async throws {
        let store = makeStore(); await store.start()
        let s = StoredAccount(username: "u", domain: "d")
        _ = await store.saveAccount(s, password: "pw")
        secrets.failure = SecretStoreError(operation: "delete", status: -25244, message: "denied")
        let err = await store.deleteAccount(s.id)
        XCTAssertNotNil(err)
        XCTAssertEqual(store.state.profiles.count, 1, "nothing removed when the secret cannot be deleted")
        XCTAssertFalse(fake.calls.contains("removeAccount:1"))
        XCTAssertEqual(fake.savedRows.count, 1)
        await store.shutdown()
    }

    func testDialableProfilesNeedRegistration() async throws {
        let store = makeStore(); await store.start()
        let s = StoredAccount(username: "u", domain: "d")
        _ = await store.saveAccount(s, password: nil)
        XCTAssertTrue(store.state.dialableProfiles.isEmpty)
        fake.send(.registration(accountID: AccountID(rawValue: 1), state: .registered, sipStatus: 200, reason: "OK"))
        let end = Date().addingTimeInterval(5)
        while store.state.dialableProfiles.isEmpty && Date() < end { try await Task.sleep(nanoseconds: 10_000_000) }
        XCTAssertEqual(store.state.dialableProfiles.map(\.id), [s.id])
        await store.shutdown()
    }

    func testWithoutDatabaseTheListIsSessionOnly() async throws {
        fake.persistenceStatus = .disabled
        let store = makeStore(); await store.start()
        let s = StoredAccount(username: "u", domain: "d")
        let e = await store.saveAccount(s, password: nil)
        XCTAssertNil(e)
        XCTAssertEqual(store.accountStorageMode, .sessionOnly)
        XCTAssertEqual(store.state.profiles.count, 1)
        XCTAssertEqual(fake.dbCalls, [], "nothing is written anywhere")
        await store.shutdown()
    }
}

// MARK: Form rules

final class AccountFormTests: XCTestCase {
    func valid(tls: Bool = false) -> AccountForm {
        var f = AccountForm(tlsAvailable: tls); f.username = "1003"; f.domain = "pbx"; return f
    }

    func testRequiredFields() {
        var f = AccountForm(tlsAvailable: false)
        XCTAssertFalse(f.canSave)
        XCTAssertNotNil(f.problem(.username)); XCTAssertNotNil(f.problem(.domain))
        f.username = " 1003 "; f.domain = "pbx"
        XCTAssertTrue(f.canSave)
        XCTAssertEqual(f.settings().username, "1003", "trimmed")
    }

    func testTLSUnavailableIsNotSelectableAndBlocksSave() {
        var f = valid(tls: false)
        XCTAssertFalse(f.isTransportSelectable(.tls)); XCTAssertTrue(f.isTransportSelectable(.udp)); XCTAssertTrue(f.isTransportSelectable(.tcp))
        f.transport = .tls
        XCTAssertFalse(f.canSave)
        XCTAssertEqual(f.problem(.transport), f.tlsUnavailableExplanation)
        XCTAssertFalse(f.tlsUnavailableExplanation.contains("CORE-013"))
        XCTAssertTrue(valid(tls: true).isTransportSelectable(.tls))
        var r = AccountForm(tlsAvailable: false, tlsUnavailableReason: "no system anchors could be loaded")
        r.transport = .tls
        XCTAssertTrue(r.tlsUnavailableExplanation.contains("no system anchors could be loaded"))
        XCTAssertTrue(r.tlsUnavailableExplanation.contains("never switched off"))
    }

    func testTLSAccountSavesWithoutInsecureOptInEvenWithSRTP() {
        var t = valid(tls: true); t.transport = .tls; t.srtp = .mandatory; t.allowInsecureSRTP = true
        XCTAssertFalse(t.srtpNeedsInsecureOptIn, "the toggle is shown only for non-TLS + SRTP")
        XCTAssertTrue(t.canSave)
        let s = t.settings()
        XCTAssertEqual(s.transport, .tls); XCTAssertEqual(s.srtp, .mandatory)
        XCTAssertFalse(s.srtpAllowInsecureSignaling, "a stale opt-in is dropped when TLS is chosen")
        XCTAssertFalse(s.configuration(password: nil).srtpAllowInsecureSignaling)
    }

    func testSignallingSecurityIsAboutSignallingOnly() {
        let tls = SignallingSecurity.make(.tls)
        XCTAssertTrue(tls.isEncrypted); XCTAssertEqual(tls.text, "Signalling: TLS")
        for t in [StoredTransport.udp, .tcp] {
            let s = SignallingSecurity.make(t)
            XCTAssertFalse(s.isEncrypted); XCTAssertEqual(s.text, "Signalling: unencrypted")
        }
        for t in StoredTransport.allCases {
            let d = SignallingSecurity.make(t).detail
            XCTAssertTrue(d.contains("audio") && d.contains("SRTP"), "never implies media security")
            XCTAssertFalse(SignallingSecurity.make(t).symbol.hasPrefix("lock"))
        }
    }

    func testSRTPWithoutTLSNeedsExplicitOptIn() {
        var f = valid()
        XCTAssertFalse(f.srtpNeedsInsecureOptIn, "SRTP off: no opt-in")
        f.srtp = .optional
        XCTAssertTrue(f.srtpNeedsInsecureOptIn); XCTAssertFalse(f.canSave); XCTAssertNotNil(f.problem(.srtp))
        XCTAssertFalse(f.allowInsecureSRTP, "default off")
        f.allowInsecureSRTP = true
        XCTAssertTrue(f.canSave)
        XCTAssertTrue(f.settings().srtpAllowInsecureSignaling)
        f.srtp = .mandatory; XCTAssertTrue(f.settings().srtpAllowInsecureSignaling)
        f.srtp = .disabled
        XCTAssertFalse(f.settings().srtpAllowInsecureSignaling, "flag only stored when it applies")
        var t = valid(tls: true); t.transport = .tls; t.srtp = .mandatory
        XCTAssertFalse(t.srtpNeedsInsecureOptIn); XCTAssertTrue(t.canSave)
        XCTAssertFalse(t.settings().srtpAllowInsecureSignaling)
    }

    func testExpiryParsing() {
        var f = valid()
        XCTAssertEqual(f.settings().registrationExpirySeconds, 0)
        f.expiry = "300"; XCTAssertEqual(f.settings().registrationExpirySeconds, 300)
        f.expiry = "abc"; XCTAssertFalse(f.canSave); XCTAssertNotNil(f.problem(.expiry))
        f.expiry = "-5"; XCTAssertFalse(f.canSave)
    }

    func testEditDoesNotPrefillPasswordAndKeepsIdentity() {
        let a = StoredAccount(displayName: "W", username: "u", domain: "d", hasPassword: true)
        let f = AccountForm(editing: a, tlsAvailable: false)
        XCTAssertEqual(f.password, ""); XCTAssertTrue(f.passwordPlaceholder.contains("keep"))
        XCTAssertEqual(f.settings().id, a.id); XCTAssertTrue(f.settings().hasPassword)
        XCTAssertEqual(f.displayName, "W")
    }

    func testOptionalFieldsBecomeNilWhenBlank() {
        var f = valid(); f.displayName = "  "; f.authUsername = ""; f.outboundProxy = " sip:p "
        let s = f.settings()
        XCTAssertNil(s.displayName); XCTAssertNil(s.authUsername); XCTAssertEqual(s.outboundProxy, "sip:p")
    }

    func testStoredTLSAccountIsFlaggedWhenTLSUnavailable() {
        let f = AccountForm(editing: StoredAccount(username: "u", domain: "d", transport: .tls), tlsAvailable: false)
        XCTAssertFalse(f.canSave)
    }
}
