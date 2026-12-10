import DringgKit
import XCTest
@testable import DringgAppCore

/// Spec section 8 / 5.2 text, colour and error mapping.
final class PresentationTests: XCTestCase {
    func p(_ i: CallPresentationInput) -> StatePresentation { CallPresentation.make(i) }

    func testCallStateTable() {
        XCTAssertEqual(p(.init(state: .dialing)).text, "Calling…")
        XCTAssertEqual(p(.init(state: .ringing)).text, "Ringing…")
        XCTAssertEqual(p(.init(state: .incoming)).color, DGColor.stateIncoming)
        XCTAssertEqual(p(.init(state: .active, media: .active)).text, "Connected")
        XCTAssertEqual(p(.init(state: .active, media: .active)).color, DGColor.stateOk)
        XCTAssertEqual(p(.init(state: .active, media: .active, muted: true)).text, "Muted")
        XCTAssertEqual(p(.init(state: .active, media: .localHold)).text, "On hold")
        XCTAssertEqual(p(.init(state: .active, media: .remoteHold)).text, "Held by remote")
        XCTAssertEqual(p(.init(state: .active, media: .error)).color, DGColor.stateError)
        XCTAssertEqual(p(.init(state: .ended, sipStatus: 486)).text, "Busy")
        XCTAssertEqual(p(.init(state: .ended, sipStatus: 486)).technicalDetail, "SIP 486")
        XCTAssertEqual(p(.init(state: .ended, sipStatus: 603)).text, "Declined")
        XCTAssertEqual(p(.init(state: .ended, sipStatus: 603)).technicalDetail, "SIP 603")
        let notFound = p(.init(state: .ended, sipStatus: 404, reason: "Not Found"))
        XCTAssertEqual(notFound.text, "Number or address not reachable")
        XCTAssertEqual(notFound.technicalDetail, "SIP 404 Not Found")
        XCTAssertEqual(p(.init(state: .ended, direction: .incoming)).text, "Missed call")
        XCTAssertEqual(p(.init(state: .ended, direction: .incoming, wasConnected: true)).text, "Call ended")
        XCTAssertEqual(p(.init(state: .ended, sipStatus: 200, wasConnected: true)).color, DGColor.stateEnded)
    }

    func testRegistrationPill() {
        let failed = RegistrationPresentation.make(state: .failed, sipStatus: 403, reason: "Forbidden")
        XCTAssertEqual(failed.text, "Sign-in failed")
        XCTAssertNil(failed.detail)
        XCTAssertEqual(failed.technicalDetail, "SIP 403 Forbidden")
        XCTAssertEqual(RegistrationPresentation.make(state: .inProgress, sipStatus: 0, reason: "").text, "Registering…")
        XCTAssertEqual(RegistrationPresentation.make(state: .registered, sipStatus: 200, reason: "OK").color, DGColor.stateOk)
    }

    func testSipCodesUsePlainLanguageWithTechnicalDetail() {
        let cases: [(Int32, String, String)] = [
            (401, "Unauthorized", "Sign-in failed"),
            (403, "Forbidden", "Sign-in failed"),
            (404, "Not Found", "Number or address not reachable"),
            (408, "Request Timeout", "Request timed out"),
            (480, "Temporarily Unavailable", "Temporarily unavailable"),
            (486, "Busy Here", "Busy"),
            (503, "Service Unavailable", "Provider temporarily unavailable"),
            (603, "Decline", "Declined"),
        ]
        for (code, reason, expectedCallText) in cases {
            let expectedTech = "SIP \(code) \(reason)"
            let cp = p(.init(state: .ended, sipStatus: code, reason: reason))
            XCTAssertEqual(cp.text, expectedCallText, "call \(code)")
            XCTAssertFalse(cp.text.contains("\(code)"), "call \(code) hides raw code")
            XCTAssertEqual(cp.technicalDetail, expectedTech, "call \(code) technicalDetail")

            let rp = RegistrationPresentation.make(state: .failed, sipStatus: code, reason: reason)
            XCTAssertFalse(rp.text.contains("\(code)"), "reg \(code) hides raw code")
            XCTAssertNil(rp.detail, "reg \(code) detail stays nil")
            XCTAssertEqual(rp.technicalDetail, expectedTech, "reg \(code) technicalDetail")

            let notice = RegistrationNotice.make(state: .failed, sipStatus: code, reason: reason, network: .online)
            XCTAssertNotNil(notice)
            XCTAssertFalse(notice?.text.contains("\(code)") ?? true, "notice \(code) hides raw code")
            XCTAssertEqual(notice?.technicalDetail, expectedTech, "notice \(code) technicalDetail")
        }
    }

    func testPresentableErrorFromForeignError() {
        struct Boom: Error {}
        let e = PresentableError(Boom(), action: "Answer")
        XCTAssertEqual(e.title, "Answer failed")
        XCTAssertNil(e.code)
    }

    func testEngineConfigurationEnablesTLSWithSystemTrustAndNeverSkipsVerification() {
        let c = EngineSetup.configuration()
        XCTAssertTrue(c.enableTLS)
        XCTAssertEqual(c.tlsTrustMode, .system)
        XCTAssertNil(c.tlsCAFile, "no user-facing custom CA")
        XCTAssertFalse(c.tlsInsecureSkipVerify)
        let t = EngineSetup.configuration(nullAudio: true, testTrustFile: "/tmp/ca.pem")
        XCTAssertEqual(t.tlsCAFile, "/tmp/ca.pem"); XCTAssertTrue(t.nullAudio); XCTAssertFalse(t.tlsInsecureSkipVerify)
        XCTAssertNil(EngineSetup.configuration(nullAudio: false, testTrustFile: "").tlsCAFile)
        let f = EngineSetup.withoutTLS(t)
        XCTAssertFalse(f.enableTLS); XCTAssertNil(f.tlsCAFile); XCTAssertFalse(f.tlsInsecureSkipVerify)
    }
}
