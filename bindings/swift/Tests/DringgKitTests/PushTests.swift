import Foundation
import XCTest
import CDringg
@testable import DringgKit

/// PUSH-002: push parameters on accounts and the gateway call token on incoming calls.
final class PushTests: XCTestCase {
    private func callEvent(structSize: Int, token: UnsafePointer<CChar>?) -> dg_event {
        var e = dg_event()
        e.struct_size = UInt32(structSize)
        e.type = dg_event_type(2)
        e.call_id = 3
        e.account_id = 1
        e.call_state = dg_call_state(2)
        e.direction = dg_call_direction(1)
        e.push_token = token
        return e
    }

    func testPushTokenDecodedWhenStructCoversIt() {
        "7c9e6679-7425-40de-944b-e07fc1f90ae7".withCString { p in
            var e = callEvent(structSize: MemoryLayout<dg_event>.size, token: p)
            let ev = withUnsafePointer(to: &e) { decodeEvent($0) }
            guard case .callState(let c, _, .incoming, .incoming, _, _, _, let token) = ev else { return XCTFail("\(ev)") }
            XCTAssertEqual(c.rawValue, 3)
            XCTAssertEqual(token, UUID(uuidString: "7C9E6679-7425-40DE-944B-E07FC1F90AE7"))
        }
    }

    func testPushTokenIgnoredFromAnOlderCore() throws {
        let oldSize = try XCTUnwrap(MemoryLayout<dg_event>.offset(of: \.push_token))
        XCTAssertEqual(oldSize, 80)
        XCTAssertEqual(MemoryLayout<dg_event>.size, 112)
        "7c9e6679-7425-40de-944b-e07fc1f90ae7".withCString { p in
            var e = callEvent(structSize: oldSize, token: p)
            let ev = withUnsafePointer(to: &e) { decodeEvent($0) }
            guard case .callState(_, _, _, _, _, _, _, let token) = ev else { return XCTFail() }
            XCTAssertNil(token)
        }
    }

    func testNullOrMalformedPushTokenIsNil() {
        var e = callEvent(structSize: MemoryLayout<dg_event>.size, token: nil)
        guard case .callState(_, _, _, _, _, _, _, let t1) = withUnsafePointer(to: &e, { decodeEvent($0) }) else { return XCTFail() }
        XCTAssertNil(t1)
        "garbage".withCString { p in
            var e2 = callEvent(structSize: MemoryLayout<dg_event>.size, token: p)
            guard case .callState(_, _, _, _, _, _, _, let t2) = withUnsafePointer(to: &e2, { decodeEvent($0) }) else { return XCTFail() }
            XCTAssertNil(t2)
        }
    }

    func testCallStateWithoutPushTokenStillConstructs() {
        let ev = Event.callState(callID: CallID(rawValue: 1), accountID: AccountID(rawValue: 1), state: .incoming,
                                 direction: .incoming, remoteURI: "sip:a@b", sipStatus: 0, reason: "")
        guard case .callState(_, _, _, _, _, _, _, let t) = ev else { return XCTFail() }
        XCTAssertNil(t)
    }

    func testAPNsVoIPParameters() {
        let p = PushParameters.apnsVoIP(teamID: "TEAMID1234", bundleID: "org.example.app",
                                        deviceToken: Data([0x00, 0x0f, 0xa0, 0xff]))
        XCTAssertEqual(p.provider, "apns")
        XCTAssertEqual(p.param, "TEAMID1234.org.example.app.voip")
        XCTAssertEqual(p.prid, "000fa0ff")
    }

    func testAccountWithPushParametersIsAcceptedAndHostileOnesRefused() throws {
        let engine = try makeEngine()
        defer { engine.shutdown() }
        var a = AccountConfiguration(username: "u", domain: "127.0.0.1:1")
        a.registerOnAdd = false
        a.push = .apnsVoIP(teamID: "TEAMID1234", bundleID: "org.example.app", deviceToken: Data(repeating: 0xab, count: 32))
        XCTAssertGreaterThan(try engine.addAccount(a).rawValue, 0)
        a.push = PushParameters(provider: "apns", param: nil, prid: "ab;transport=tcp")
        XCTAssertThrowsError(try engine.addAccount(a)) { e in
            XCTAssertEqual((e as? DringgError)?.code, .invalidArgument)
            XCTAssertTrue((e as? DringgError)?.message.contains("push_prid") ?? false)
        }
    }
}
