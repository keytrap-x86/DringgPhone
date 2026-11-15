import DringgAppCore
import XCTest
@testable import DringgAppleServices

/// The catalog of DringgAppleServices: the titles of the notification actions.
final class ServicesLocalizationTests: XCTestCase {
    private let checks = CatalogChecks(target: "DringgAppleServices")

    func testEveryKeyIsTranslatedWithMatchingPlaceholders() throws {
        try checks.assertTranslationsComplete()
    }

    func testEveryKeyUsedInCodeIsInTheCatalogAndNothingIsDead() throws {
        try checks.assertKeysMatchCode()
    }

    func testNotificationActionTitlesFollowTheLanguage() {
        XCTAssertEqual(L("Answer"), "Answer")
        AppLanguage.with("fr") {
            XCTAssertEqual(L("Answer"), "Répondre")
            XCTAssertEqual(L("Decline"), "Refuser")
        }
    }
}
