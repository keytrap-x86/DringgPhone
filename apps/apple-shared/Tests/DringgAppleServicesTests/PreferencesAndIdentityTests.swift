import XCTest
@testable import DringgAppCore
@testable import DringgAppleServices

@MainActor
final class PreferencesAndIdentityTests: XCTestCase {
    func testTestProcessIsUnbundledAndUsesIsolatedLocations() {
        XCTAssertFalse(AppIdentity.isRunningAsBundledApp)
        XCTAssertEqual(AppIdentity.current.bundleIdentifier, AppIdentity.unbundled)
        XCTAssertNotEqual(KeychainSecretStore.defaultService, "org.dringg.phone.sip")
        XCTAssertFalse(AppIdentity.current.applicationSupportDirectory().lastPathComponent == "DringgPhone")
        XCTAssertFalse(EngineSetup.databasePath().contains("/DringgPhone/dringg.sqlite"), "tests never open the production database")
    }
}
