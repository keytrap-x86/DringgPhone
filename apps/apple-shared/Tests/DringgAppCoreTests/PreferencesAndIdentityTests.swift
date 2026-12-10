import XCTest
@testable import DringgAppCore

@MainActor
final class PreferencesAndIdentityTests: XCTestCase {
    func suite() -> (UserDefaults, String) {
        let name = "org.dringg.phone.tests.PreferencesAndIdentityTests-1"
        UserDefaults.standard.removePersistentDomain(forName: name)   // fixed name: no new plist per run
        return (UserDefaults(suiteName: name)!, name)
    }

    func testDefaultsAreOnAndPersistUnderBundleDerivedKeys() {
        let (d, name) = suite(); defer { d.removePersistentDomain(forName: name) }
        let id = AppIdentity(bundleIdentifier: "org.dringg.phone.dev")
        let p = AppPreferences(defaults: d, identity: id)
        XCTAssertTrue(p.showMenuBarItem); XCTAssertTrue(p.keepRunningInMenuBar)
        p.showMenuBarItem = false
        XCTAssertEqual(d.object(forKey: "org.dringg.phone.dev.pref.showMenuBarItem") as? Bool, false)
        XCTAssertNil(d.object(forKey: "org.dringg.phone.dev.pref.keepRunningInMenuBar"), "untouched stays unset")
        let again = AppPreferences(defaults: d, identity: id)
        XCTAssertFalse(again.showMenuBarItem); XCTAssertTrue(again.keepRunningInMenuBar)
        again.keepRunningInMenuBar = false
        XCTAssertFalse(AppPreferences(defaults: d, identity: id).keepRunningInMenuBar)
    }

    func testDifferentBundleIdentifiersDoNotShareValues() {
        let (d, name) = suite(); defer { d.removePersistentDomain(forName: name) }
        AppPreferences(defaults: d, identity: AppIdentity(bundleIdentifier: "org.dringg.phone")).showMenuBarItem = false
        XCTAssertTrue(AppPreferences(defaults: d, identity: AppIdentity(bundleIdentifier: "org.dringg.phone.dev")).showMenuBarItem)
    }

    func testProductionIdentityKeepsExistingLocations() {
        let id = AppIdentity(bundleIdentifier: "org.dringg.phone")
        XCTAssertTrue(id.isProduction)
        XCTAssertEqual(id.keychainService, "org.dringg.phone.sip", "the owner's existing Keychain items")
        XCTAssertEqual(id.applicationSupportFolderName, "DringgPhone", "the owner's existing accounts.json folder")
        XCTAssertEqual(id.logSubsystem, "org.dringg.phone")
        let base = URL(fileURLWithPath: "/tmp/base")
        XCTAssertEqual(id.applicationSupportDirectory(base: base).path, "/tmp/base/DringgPhone")
    }

    func testDevIdentityIsDisjointFromProduction() {
        let prod = AppIdentity(bundleIdentifier: "org.dringg.phone"), dev = AppIdentity(bundleIdentifier: "org.dringg.phone.dev")
        XCTAssertEqual(dev.applicationSupportFolderName, "DringgPhone.dev")
        XCTAssertEqual(dev.keychainService, "org.dringg.phone.dev.sip")
        XCTAssertEqual(dev.logSubsystem, "org.dringg.phone.dev")
        XCTAssertNotEqual(dev.keychainService, prod.keychainService)
        XCTAssertNotEqual(dev.applicationSupportFolderName, prod.applicationSupportFolderName)
        XCTAssertNotEqual(dev.defaultsKey("x"), prod.defaultsKey("x"))
        let base = URL(fileURLWithPath: "/tmp/base")
        XCTAssertFalse(dev.applicationSupportDirectory(base: base).path.hasPrefix(prod.applicationSupportDirectory(base: base).path + "/"))
        XCTAssertNotEqual(LegacyAccountsFile(directory: dev.applicationSupportDirectory(base: base)).fileURL,
                          LegacyAccountsFile(directory: prod.applicationSupportDirectory(base: base)).fileURL)
        // The core database sits in the same bundle-derived folder, so the dev copy never opens the production file.
        XCTAssertEqual(EngineSetup.databasePath(identity: prod, base: base), "/tmp/base/DringgPhone/dringg.sqlite")
        XCTAssertEqual(EngineSetup.databasePath(identity: dev, base: base), "/tmp/base/DringgPhone.dev/dringg.sqlite")
    }

    func testMissingOrHostileIdentifiersNeverFallBackToProduction() {
        XCTAssertEqual(AppIdentity(bundleIdentifier: nil).bundleIdentifier, AppIdentity.unbundled)
        XCTAssertEqual(AppIdentity(bundleIdentifier: "  ").bundleIdentifier, AppIdentity.unbundled)
        XCTAssertFalse(AppIdentity(bundleIdentifier: nil).isProduction)
        let evil = AppIdentity(bundleIdentifier: "../../x/y z")
        XCTAssertFalse(evil.applicationSupportFolderName.contains("/"))
        XCTAssertFalse(evil.isProduction)
        XCTAssertEqual(AppIdentity(bundleIdentifier: "org.dringg.phone/../x").applicationSupportFolderName.contains("/"), false)
    }
}
