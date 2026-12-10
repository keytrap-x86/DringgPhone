import DringgAppCore
import DringgTestSupport
import XCTest
@testable import DringgPhoneIOSKit

/// The catalog of DringgPhoneIOSKit (`Sources/DringgPhoneIOSKit/Resources/Localizable.xcstrings`) and how it reaches the app.
@MainActor
final class IOSLocalizationTests: XCTestCase {
    private let checks = CatalogChecks(target: "DringgPhoneIOSKit")

    func testEveryKeyIsTranslatedWithMatchingPlaceholders() throws {
        let problems = try checks.translationProblems()
        XCTAssertTrue(problems.isEmpty, "\n" + problems.joined(separator: "\n"))
    }

    func testEveryKeyUsedInCodeIsInTheCatalogAndNothingIsDead() throws {
        let problems = try checks.keyProblems()
        XCTAssertTrue(problems.isEmpty, "\n" + problems.joined(separator: "\n"))
    }

    func testInfoPlistCatalogIsTranslated() throws {
        // The permission prompts (microphone, local network): compiled by Xcode into <lang>.lproj/InfoPlist.strings.
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("DringgPhone/InfoPlist.xcstrings")
        let root = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        let strings = try XCTUnwrap(root["strings"] as? [String: [String: Any]])
        XCTAssertNotNil(strings["NSMicrophoneUsageDescription"])
        XCTAssertNotNil(strings["NSLocalNetworkUsageDescription"])
        for (key, entry) in strings {
            // The brand name (CFBundleDisplayName, CFBundleName) is extracted by Xcode and is not translated.
            if entry["shouldTranslate"] as? Bool == false { continue }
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
        XCTAssertEqual(L("Keypad"), "Keypad")
        XCTAssertEqual(AccountStatusPanel.timeoutText, "No response from the server \u{2014} will retry automatically")
    }

    func testFrenchReachesTheScreensAndTheSharedPresentation() {
        AppLanguage.with("fr") {
            XCTAssertEqual(L("Keypad"), "Clavier")
            XCTAssertEqual(L("Settings"), "Réglages")
            XCTAssertEqual(L("Delete \u{201C}\("Bureau")\u{201D}?"), "Supprimer «\u{00A0}Bureau\u{00A0}»\u{00A0}?")
            XCTAssertEqual(AccountStatusPanel.timeoutText, "Pas de réponse du serveur — nouvelle tentative automatique")
            XCTAssertEqual(L("Maximum of \(4) calls reached."), "Maximum de 4 appels atteint.")
            // Reordered positional arguments.
            XCTAssertEqual(L("Return to call · \("Alice") · \("00:12")"), "Retour à l’appel · Alice · 00:12")
            // The shared core resolves in its own bundle, in the same language.
            XCTAssertEqual(RegistrationPresentation.make(state: .registered, sipStatus: 200, reason: "").text, "Enregistré")
        }
        XCTAssertEqual(L("Keypad"), "Keypad")
    }
}
