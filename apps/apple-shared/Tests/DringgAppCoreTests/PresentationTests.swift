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
        XCTAssertEqual(p(.init(state: .ended, sipStatus: 603)).text, "Declined")
        XCTAssertEqual(p(.init(state: .ended, sipStatus: 404, reason: "Not Found")).text, "Failed: 404 Not Found")
        XCTAssertEqual(p(.init(state: .ended, direction: .incoming)).text, "Missed call")
        XCTAssertEqual(p(.init(state: .ended, direction: .incoming, wasConnected: true)).text, "Call ended")
        XCTAssertEqual(p(.init(state: .ended, sipStatus: 200, wasConnected: true)).color, DGColor.stateEnded)
    }

    func testRegistrationPill() {
        XCTAssertEqual(RegistrationPresentation.make(state: .failed, sipStatus: 403, reason: "Forbidden").text, "Failed: 403")
        XCTAssertEqual(RegistrationPresentation.make(state: .failed, sipStatus: 403, reason: "Forbidden").detail, "SIP 403 Forbidden")
        XCTAssertEqual(RegistrationPresentation.make(state: .inProgress, sipStatus: 0, reason: "").text, "Registering…")
        XCTAssertEqual(RegistrationPresentation.make(state: .registered, sipStatus: 200, reason: "OK").color, DGColor.stateOk)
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
