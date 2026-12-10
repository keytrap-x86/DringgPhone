import DringgKit
import DringgTestSupport
import XCTest
@testable import DringgAppCore

/// The catalog of DringgAppCore (`Sources/DringgAppCore/Resources/Localizable.xcstrings`) and how it reaches the app.
final class LocalizationTests: XCTestCase {
    private let checks = CatalogChecks(target: "DringgAppCore")

    func testEveryKeyIsTranslatedWithMatchingPlaceholders() throws {
        let problems = try checks.translationProblems()
        XCTAssertTrue(problems.isEmpty, "\n" + problems.joined(separator: "\n"))
    }

    func testEveryKeyUsedInCodeIsInTheCatalogAndNothingIsDead() throws {
        // `action:` of `PresentableError` and the store's `perform` calls take a literal that is looked up like `L`.
        let problems = try checks.keyProblems(prefixes: ["L(", "perform(", "performResult(", "action: ", "keychainError(", "supervisedError("])
        XCTAssertTrue(problems.isEmpty, "\n" + problems.joined(separator: "\n"))
    }

    func testResourceBundleCarriesEnglishAndFrench() {
        XCTAssertTrue(Strings.bundle.localizations.contains("fr"), "\(Strings.bundle.localizations)")
        XCTAssertEqual(Strings.bundle.developmentLocalization, "en")
    }

    func testTestsRunInEnglishWhateverTheSystemLanguage() {
        XCTAssertEqual(AppLanguage.override, "en")
        XCTAssertEqual(RegistrationPresentation.make(state: .registered, sipStatus: 200, reason: "").text, "Registered")
    }

    func testFrenchReachesTheSharedPresentation() {
        AppLanguage.with("fr") {
            XCTAssertEqual(RegistrationPresentation.make(state: .registered, sipStatus: 200, reason: "").text, "Enregistré")
            XCTAssertEqual(RegistrationPresentation.make(state: .inProgress, sipStatus: 0, reason: "").text, "Enregistrement\u{2026}")
            XCTAssertEqual(RegistrationPresentation.make(state: .registered, sipStatus: 0, reason: "", network: .offline).text, "Pas de réseau")
            XCTAssertEqual(CallPresentation.make(CallPresentationInput(state: .active, media: .remoteHold)).text, "Mis en attente par l’interlocuteur")
            XCTAssertEqual(CallPresentation.make(CallPresentationInput(state: .ended, sipStatus: 408, reason: "no media after network change", wasConnected: true)).text,
                           "Appel terminé — connexion perdue")
            XCTAssertEqual(CallPresentation.make(CallPresentationInput(state: .ended, direction: .incoming)).text, "Appel manqué")
            let unavailable = CallPresentation.make(CallPresentationInput(state: .ended, sipStatus: 503, reason: "Service Unavailable", wasConnected: true))
            XCTAssertEqual(unavailable.text, "Service de l’opérateur temporairement indisponible")
            XCTAssertEqual(unavailable.technicalDetail, "SIP 503 Service Unavailable")
            XCTAssertEqual(AppearanceMode.dark.title, "Sombre")
        }
        XCTAssertEqual(AppearanceMode.dark.title, "Dark", "the language is restored")
    }

    func testFrenchArgumentsAreFilledAndReordered() {
        AppLanguage.with("fr") {
            XCTAssertEqual(RegistrationNotice.make(state: .failed, sipStatus: 0, reason: "", network: .online)?.text,
                           "Serveur injoignable — nouvelle tentative automatique")
            XCTAssertEqual(BackgroundCallsStatus.ago(Date(timeIntervalSince1970: 0), now: Date(timeIntervalSince1970: 120)), "il y a 2 min")
            let call = Event.callState(callID: CallID(rawValue: 1), accountID: AccountID(rawValue: 1), state: .ringing,
                                       direction: .outgoing, remoteURI: "sip:600@x", sipStatus: 0, reason: "")
            let s = [call, .audioState(state: .failed, reason: "boom")].reduce(AppState()) { reduce($0, $1, now: Date()) }
            XCTAssertEqual(AudioNotice.make(s)?.text, "Impossible de démarrer l’audio\u{00A0}: boom")
        }
    }

    func testAnUnknownLanguageFallsBackToEnglish() {
        AppLanguage.with("xx") {
            XCTAssertEqual(AppearanceMode.dark.title, "Dark")
        }
    }

    func testErrorTitleComposesTheLocalisedAction() {
        struct Boom: Error {}
        XCTAssertEqual(PresentableError(Boom(), action: "Place call").title, "Place call failed")
        AppLanguage.with("fr") {
            XCTAssertEqual(PresentableError(Boom(), action: "Place call").title, "Échec de l’action «\u{00A0}Passer l’appel\u{00A0}»")
        }
    }
}
