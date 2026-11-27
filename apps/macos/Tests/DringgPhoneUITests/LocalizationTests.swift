import DringgAppCore
import XCTest
@testable import DringgPhoneUI

/// The catalog of DringgPhoneUI (`Sources/DringgPhoneUI/Resources/Localizable.xcstrings`) and the macOS-specific wiring.
@MainActor
final class UILocalizationTests: XCTestCase {
    private let checks = CatalogChecks(target: "DringgPhoneUI")

    func testEveryKeyIsTranslatedWithMatchingPlaceholders() throws {
        try checks.assertTranslationsComplete()
    }

    func testEveryKeyUsedInCodeIsInTheCatalogAndNothingIsDead() throws {
        try checks.assertKeysMatchCode()
    }

    func testInfoPlistCatalogIsTranslated() throws {
        // The microphone prompt text: compiled into <lang>.lproj/InfoPlist.strings by Scripts/bundle.sh.
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Resources/InfoPlist.xcstrings")
        let root = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        let strings = try XCTUnwrap(root["strings"] as? [String: [String: Any]])
        XCTAssertNotNil(strings["NSMicrophoneUsageDescription"])
        for (key, entry) in strings {
            if entry["shouldTranslate"] as? Bool == false { continue }   // a brand name Xcode extracted
            let locs = try XCTUnwrap(entry["localizations"] as? [String: Any])
            XCTAssertNotNil(locs["en"], "\(key) lacks en")
            XCTAssertNotNil(locs["fr"], "\(key) lacks fr")
        }
    }

    func testResourceBundleCarriesFrench() {
        XCTAssertTrue(Strings.bundle.localizations.contains("fr"), "\(Strings.bundle.localizations)")
        XCTAssertEqual(Strings.bundle.developmentLocalization, "en")
    }

    func testEnglishIsTheDefaultUnderTest() {
        XCTAssertEqual(AppTab.calls.title, "Calls")
        XCTAssertEqual(AppTab.contacts.title, "Contacts")
        XCTAssertEqual(GeneralPane.databaseStatus(.disabled), "Off (not configured)")
    }

    func testFrenchReachesThePresentationAndTheMenus() {
        AppLanguage.with("fr") {
            XCTAssertEqual(AppTab.dial.title, "Clavier")
            XCTAssertEqual(AppTab.history.title, "Historique")
            XCTAssertEqual(AppTab.contacts.title, "Contacts")
            XCTAssertEqual(GeneralPane.databaseStatus(.disabled), "Désactivée (non configurée)")
            XCTAssertEqual(L("Settings"), "Réglages")
            XCTAssertEqual(L("Open System Settings"), "Ouvrir Réglages Système")
            let name = "Alice"
            XCTAssertEqual(L("Answer call from \(name)"), "Répondre à l’appel de Alice")
            let numbers = 2
            XCTAssertEqual(L("\(name) · \(numbers) numbers"), "Alice · 2 numéros", "two-argument key of the transfer sheet")
        }
    }

    func testPluralsFollowTheLanguage() {
        for (n, en, fr) in [(1, "A call is in progress. Quitting will end it.", "Un appel est en cours. Quitter y mettra fin."),
                            (3, "3 calls are in progress. Quitting will end them.", "3 appels sont en cours. Quitter y mettra fin.")] {
            XCTAssertEqual(L("\(n) calls are in progress. Quitting will end them."), en)
            AppLanguage.with("fr") { XCTAssertEqual(L("\(n) calls are in progress. Quitting will end them."), fr) }
        }
        let a = 1, c = 2
        XCTAssertEqual(L("\(a) accounts, \(c) calls"), "1 account, 2 calls")
        AppLanguage.with("fr") { XCTAssertEqual(L("\(a) accounts, \(c) calls"), "1 compte, 2 appels") }
        XCTAssertEqual(L("\(0) accounts, \(0) calls"), "0 accounts, 0 calls")
        AppLanguage.with("fr") { XCTAssertEqual(L("\(0) accounts, \(0) calls"), "0 compte, 0 appel", "French: zero is singular") }
    }

    func testContactAvailabilityUsesTranslatedTextAlongsideItsColor() {
        XCTAssertEqual(ContactPresencePresentation.make(.available).text, "Available")
        XCTAssertEqual(ContactPresencePresentation.make(.offline).text, "Offline")
        AppLanguage.with("fr") {
            XCTAssertEqual(ContactPresencePresentation.make(.available).text, "Disponible")
            XCTAssertEqual(ContactPresencePresentation.make(.busy).text, "Occupé")
            XCTAssertEqual(ContactPresencePresentation.make(.away).text, "Absent")
            XCTAssertEqual(ContactPresencePresentation.make(.offline).text, "Hors ligne")
            XCTAssertEqual(ContactPresencePresentation.make(.unknown).text, "Inconnu")
        }
    }
}
