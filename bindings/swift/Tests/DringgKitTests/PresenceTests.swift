import CDringg
import XCTest
@testable import DringgKit

final class PresenceTests: XCTestCase {
    func testPresenceEventCarriesOwnedStatusAndIdentity() {
        "sip:alice@example.org".withCString { uri in
            "OK".withCString { reason in
                var e = dg_event()
                e.struct_size = UInt32(MemoryLayout<dg_event>.size)
                e.type = dg_event_type(9)
                e.account_id = 7; e.presence_id = 12; e.presence_state = 2
                e.remote_uri = uri; e.sip_status = 200; e.reason = reason
                let event = withUnsafePointer(to: &e) { decodeEvent($0) }
                guard case .presence(let update) = event else { return XCTFail("\(event)") }
                XCTAssertEqual(update, PresenceUpdate(id: PresenceID(rawValue: 12), accountID: AccountID(rawValue: 7),
                                                      remoteURI: "sip:alice@example.org", state: .busy, sipStatus: 200, reason: "OK"))
            }
        }
    }

    func testAppendedFieldsAreAbsentInOlderEventWithoutReadingPastAllocation() throws {
        let oldSize = try XCTUnwrap(MemoryLayout<dg_event>.offset(of: \.presence_id))
        XCTAssertEqual(oldSize, 88)
        XCTAssertEqual(MemoryLayout<dg_event>.offset(of: \.presence_state), 92)
        XCTAssertEqual(MemoryLayout<dg_event>.size, 112)
        let raw = UnsafeMutableRawPointer.allocate(byteCount: oldSize, alignment: MemoryLayout<dg_event>.alignment)
        defer { raw.deallocate() }
        raw.initializeMemory(as: UInt8.self, repeating: 0, count: oldSize)
        raw.storeBytes(of: UInt32(oldSize), as: UInt32.self)
        raw.storeBytes(of: UInt32(9), toByteOffset: try XCTUnwrap(MemoryLayout<dg_event>.offset(of: \.type)), as: UInt32.self)
        let event = decodeEvent(UnsafePointer(raw.assumingMemoryBound(to: dg_event.self)))
        guard case .presence(let update) = event else { return XCTFail("\(event)") }
        XCTAssertEqual(update.id.rawValue, 0)
        XCTAssertEqual(update.state, .unknown)
    }

    func testPresenceStatesAndCapMatchNativeContract() {
        let states: [PresenceState] = [.unknown, .available, .busy, .away, .offline, .ringing, .inCall]
        for (raw, state) in states.enumerated() {
            XCTAssertEqual(PresenceState(raw: Int32(raw)), state)
            XCTAssertEqual(state.rawValue, Int32(raw))
        }
        XCTAssertEqual(PresenceState(raw: 99), .unrecognized(99))
        XCTAssertEqual(PresenceState.unrecognized(99).rawValue, 99)
        XCTAssertEqual(Engine.maxPresenceSubscriptions, 64)
    }
}
