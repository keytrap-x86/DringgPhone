import XCTest
@testable import DringgAppCore

@MainActor
final class AppearanceTests: XCTestCase {
    private func suite() -> (UserDefaults, String) {
        let name = "org.dringg.phone.tests.SettingsTests-8"
        UserDefaults.standard.removePersistentDomain(forName: name)   // fixed name: no new plist per run
        return (UserDefaults(suiteName: name)!, name)
    }
    private let id = AppIdentity(bundleIdentifier: "org.dringg.phone.dev")

    func testDefaultIsSystem() {
        let (d, name) = suite(); defer { d.removePersistentDomain(forName: name) }
        XCTAssertEqual(AppPreferences(defaults: d, identity: id).appearance, .system)
        XCTAssertNil(d.object(forKey: "org.dringg.phone.dev.pref.appearance"), "nothing written until the user chooses")
    }

    func testRoundTripUnderBundleDerivedKey() {
        let (d, name) = suite(); defer { d.removePersistentDomain(forName: name) }
        for mode in AppearanceMode.allCases {
            AppPreferences(defaults: d, identity: id).appearance = mode
            XCTAssertEqual(d.string(forKey: "org.dringg.phone.dev.pref.appearance"), mode.rawValue)
            XCTAssertEqual(AppPreferences(defaults: d, identity: id).appearance, mode)
        }
        let other = AppIdentity(bundleIdentifier: "org.dringg.phone")
        XCTAssertEqual(AppPreferences(defaults: d, identity: other).appearance, .system, "other bundle ids do not share it")
    }

    func testUnknownStoredValueIsSystem() {
        let (d, name) = suite(); defer { d.removePersistentDomain(forName: name) }
        d.set("sepia", forKey: "org.dringg.phone.dev.pref.appearance")
        XCTAssertEqual(AppPreferences(defaults: d, identity: id).appearance, .system)
        d.set(3, forKey: "org.dringg.phone.dev.pref.appearance")
        XCTAssertEqual(AppPreferences(defaults: d, identity: id).appearance, .system)
    }
}
