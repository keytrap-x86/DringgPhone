import DringgAppCore
import DringgTestSupport
import XCTest
@testable import DringgAppleServices

/// The catalog of DringgAppleServices: the titles of the notification actions.
final class ServicesLocalizationTests: XCTestCase {
    private let checks = CatalogChecks(target: "DringgAppleServices")

    func testEveryKeyIsTranslatedWithMatchingPlaceholders() throws {
        let problems = try checks.translationProblems()
        XCTAssertTrue(problems.isEmpty, "\n" + problems.joined(separator: "\n"))
    }

    func testEveryKeyUsedInCodeIsInTheCatalogAndNothingIsDead() throws {
        let problems = try checks.keyProblems()
        XCTAssertTrue(problems.isEmpty, "\n" + problems.joined(separator: "\n"))
    }

    func testNotificationActionTitlesFollowTheLanguage() {
        XCTAssertEqual(L("Answer"), "Answer")
        AppLanguage.with("fr") {
            XCTAssertEqual(L("Answer"), "Répondre")
            XCTAssertEqual(L("Decline"), "Refuser")
        }
    }
}
