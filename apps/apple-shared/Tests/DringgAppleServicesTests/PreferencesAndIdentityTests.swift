@testable import DringgKit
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

    func testNoOpCenterWhenNotBundled() async {
        let c = makeDefaultNotificationCenter()
        XCTAssertTrue(c is NoOpNotificationCenter)
        let status = await c.authorizationStatus()
        XCTAssertEqual(status, .unavailable)
        await c.post(NotificationContent(identifier: "x", title: "t", body: "b", categoryID: "c", callID: 1, level: .active, playsDefaultSound: true))
        c.remove(identifiers: ["x"])
    }
}
