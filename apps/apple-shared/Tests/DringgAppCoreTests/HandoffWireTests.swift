import DringgKit
import XCTest
@testable import DringgAppCore

/// Port of the Android HandoffWireTest (the desktop realtime/handoff_test.go decoding cases, domain/handoff_test.go and
/// domain/pickup_test.go).
final class HandoffWireTests: XCTestCase {
    private func hex32(_ c: Character) -> String { String(repeating: c, count: 32) }
    private func ins(_ c: Character) -> String { "ins_" + hex32(c) }
    private func acc(_ c: Character) -> String { "acc_" + hex32(c) }
    private func d(_ s: String) -> Data { Data(s.utf8) }
    private func hex(_ i: Int) -> String { String(format: "%032x", i) }

    /// A listing record; a field mapped to "" is left out, "extra" adds an unknown field.
    private func handoffJSON(_ fields: [String: String] = [:]) -> String {
        var base: [(String, String)] = [
            ("handoff_id", "\"hof_\(hex32("5"))\""), ("account_id", "\"\(acc("3"))\""), ("role", "\"target\""), ("state", "\"offered\""),
            ("from", "{\"installation_id\":\"\(ins("2"))\",\"name\":\"Phone\",\"kind\":\"mobile\"}"),
            ("caller_name", "\"Alice Martin\""), ("caller_number", "\"0612345678\""), ("claimed_by", "null"), ("expires_in", "30"),
        ]
        for (k, v) in fields.sorted(by: { $0.key < $1.key }) {
            if let i = base.firstIndex(where: { $0.0 == k }) {
                if v.isEmpty { base.remove(at: i) } else { base[i].1 = v }
            } else if !v.isEmpty { base.append((k, v)) }
        }
        return "{" + base.map { "\"\($0.0)\":\($0.1)" }.joined(separator: ",") + "}"
    }

    func testDecodeListIsStrict() throws {
        let good = "{\"handoffs\":[\(handoffJSON())]}"
        let h = try XCTUnwrap(HandoffWire.decodeList(d(good))?.first)
        XCTAssertEqual(h.role, .target)
        XCTAssertEqual(h.state, .offered)
        XCTAssertEqual(h.from.name, "Phone")
        XCTAssertEqual(h.callerName, "Alice Martin")
        XCTAssertEqual(h.callerNumber, "0612345678")
        XCTAssertNil(h.claimedBy)
        XCTAssertEqual(h.expiresIn, 30)
        let claimed = HandoffWire.decodeList(d("{\"handoffs\":[\(handoffJSON(["state": "\"claimed\"", "claimed_by": "{\"installation_id\":\"\(ins("4"))\",\"name\":\"Old PC\",\"kind\":\"desktop\"}"]))]}"))
        XCTAssertEqual(claimed?.first?.claimedBy?.installationID, ins("4"))
        XCTAssertEqual(HandoffWire.decodeList(d("{\"handoffs\":[]}"))?.count, 0)
        XCTAssertEqual(HandoffWire.decodeList(d(" {\n \"handoffs\" : [ ] } "))?.count, 0, "whitespace is fine")
        XCTAssertEqual(HandoffWire.decodeList(d("{\"handoffs\":[\(handoffJSON(["caller_name": "\"Zo\\u00e9 \\ud83d\\ude00\""]))]}"))?.first?.callerName,
                       "Zoé 😀", "escapes and surrogate pairs")
        // Corrected behaviour 2: a record failing the strict rules is dropped alone: the rest of the listing is kept.
        let badRecords: [String: String] = [
            "unknown handoff field": handoffJSON(["extra": "1"]),
            "unknown device field": handoffJSON(["from": "{\"installation_id\":\"\(ins("2"))\",\"name\":\"P\",\"kind\":\"mobile\",\"x\":1}"]),
            "missing claimed_by": handoffJSON(["claimed_by": ""]),
            "missing caller": handoffJSON(["caller_number": ""]),
            "null from": handoffJSON(["from": "null"]),
            "unknown state": handoffJSON(["state": "\"parked\""]),
            "unknown role": handoffJSON(["role": "\"both\""]),
            "bad handoff id": handoffJSON(["handoff_id": "\"hof_x\""]),
            "bad account id": handoffJSON(["account_id": "\"acc_1\""]),
            "bad device kind": handoffJSON(["from": "{\"installation_id\":\"\(ins("2"))\",\"name\":\"P\",\"kind\":\"tablet\"}"]),
            "control in name": handoffJSON(["caller_name": "\"a\\u0007b\""]),
            "name too long": handoffJSON(["caller_name": "\"" + String(repeating: "é", count: 129) + "\""]),
            "number too long": handoffJSON(["caller_number": "\"" + String(repeating: "1", count: 65) + "\""]),
            "string expires_in": handoffJSON(["expires_in": "\"30\""]),
            "negative expires_in": handoffJSON(["expires_in": "-1"]),
            "fractional expires_in": handoffJSON(["expires_in": "30.0"]),
            "exponent expires_in": handoffJSON(["expires_in": "3e1"]),
            "expires_in too large": handoffJSON(["expires_in": "3601"]),
            "duplicate key in a record": String(handoffJSON().dropLast()) + ",\"state\":\"offered\"}",
            "slot leaked into the record": handoffJSON(["extra": "\"705\""]),
            "boolean as string": handoffJSON(["role": "true"]),
            "not an object": "[]",
        ]
        let other = handoffJSON(["handoff_id": "\"hof_\(hex32("6"))\""])
        for (what, record) in badRecords {
            let kept = HandoffWire.decodeList(d("{\"handoffs\":[\(record),\(other)]}"))
            XCTAssertEqual(kept?.map(\.id), ["hof_" + hex32("6")], "\(what): the record is dropped, the rest kept")
        }
        XCTAssertEqual(HandoffWire.decodeList(d("{\"handoffs\":[\(handoffJSON()),\(handoffJSON())]}"))?.count, 1, "a repeated id is dropped")
        // The envelope itself stays strict.
        let many = (0..<65).map { handoffJSON(["handoff_id": "\"hof_\(hex($0))\""]) }.joined(separator: ",")
        let bad: [String: String] = [
            "unknown top-level field": "{\"handoffs\":[],\"x\":1}",
            "duplicate key": "{\"handoffs\":[],\"handoffs\":[]}",
            "not an array": "{\"handoffs\":{}}",
            "null list": "{\"handoffs\":null}",
            "trailing data": good + "x",
            "two documents": good + good,
            "not an object": "[]",
            "empty": "",
            "unescaped control": "{\"handoffs\":[\(handoffJSON(["caller_name": "\"a\u{0001}b\""]))]}",
            "lone surrogate": "{\"handoffs\":[\(handoffJSON(["caller_name": "\"a\\ud800b\""]))]}",
            "leading zero": "{\"handoffs\":[\(handoffJSON(["expires_in": "030"]))]}",
            "too many": "{\"handoffs\":[\(many)]}",
        ]
        for (what, body) in bad { XCTAssertNil(HandoffWire.decodeList(d(body)), "\(what): accepted") }
        XCTAssertNil(HandoffWire.decodeList(Data([0x7B, 0x22, 0xFF, 0x22, 0x3A, 0x31, 0x7D])), "invalid UTF-8")
        XCTAssertNil(try? StrictJSON.parse(d("030")), "a leading zero is not JSON")
    }

    func testDecodePeersIsStrict() {
        func dev(_ extra: String = "") -> String { "{\"installation_id\":\"\(ins("2"))\",\"name\":\"Phone\",\"kind\":\"mobile\",\"online\":true\(extra)}" }
        let p = HandoffWire.decodePeers(d("{\"devices\":[\(dev())]}"))
        XCTAssertEqual(p?.count, 1)
        XCTAssertEqual(p?.first?.online, true)
        XCTAssertEqual(HandoffWire.decodePeers(d("{\"devices\":[]}"))?.count, 0)
        let eight = (1...8).map { dev().replacingOccurrences(of: ins("2"), with: "ins_" + hex($0)) }.joined(separator: ",")
        // One invalid device is dropped alone (like a listing record); the valid one next to it is kept.
        let other = dev().replacingOccurrences(of: ins("2"), with: ins("6"))
        for (what, device) in [
            "unknown field": dev(",\"x\":1"),
            "missing online": "{\"installation_id\":\"\(ins("2"))\",\"name\":\"Phone\",\"kind\":\"mobile\"}",
            "string online": dev().replacingOccurrences(of: "true", with: "\"true\""),
            "bad id": dev().replacingOccurrences(of: ins("2"), with: "ins_1"),
            "bad kind": dev().replacingOccurrences(of: "mobile", with: "watch"),
            "empty name": dev().replacingOccurrences(of: "Phone", with: ""),
            "duplicate key": String(dev().dropLast()) + ",\"online\":false}",
            "not an object": "[]",
            "repeated device": other,
        ] {
            XCTAssertEqual(HandoffWire.decodePeers(d("{\"devices\":[\(device),\(other)]}"))?.map(\.device.installationID), [ins("6")], "\(what)")
        }
        // The envelope stays strict.
        for (what, body) in [
            "unknown top": "{\"devices\":[],\"x\":1}",
            "duplicate key": "{\"devices\":[],\"devices\":[]}",
            "null": "{\"devices\":null}",
            "not an array": "{\"devices\":{}}",
            "trailing data": "{\"devices\":[]}x",
            "more than 7": "{\"devices\":[\(eight)]}",
        ] { XCTAssertNil(HandoffWire.decodePeers(d(body)), "\(what): accepted") }
    }

    func testRequestBodiesAndReplies() {
        let offer = HandoffOffer(accountID: acc("3"), targets: [ins("2")], slot: "705", callerName: "Alice\nMartin\u{200F}", callerNumber: "0612345678")
        XCTAssertEqual(HandoffWire.offerBody(offer),
                       "{\"account_id\":\"\(acc("3"))\",\"targets\":[\"\(ins("2"))\"],\"slot\":\"705\",\"caller_name\":\"AliceMartin\",\"caller_number\":\"0612345678\"}")
        XCTAssertEqual(HandoffWire.boundedText(String(repeating: "é", count: 200), max: 128).unicodeScalars.count, 128, "caller text is bounded")
        XCTAssertEqual(HandoffWire.boundedText("a\u{2028}b\u{2029}c\u{FEFF}d\u{0085}e", max: 64), "abcde", "Zl, Zp, Cf and Cc removed")
        XCTAssertNil(HandoffWire.offerBody(HandoffOffer(accountID: acc("3"), targets: [ins("2")], slot: "70 5", callerName: "", callerNumber: "")))
        XCTAssertNil(HandoffWire.offerBody(HandoffOffer(accountID: acc("3"), targets: [], slot: "705", callerName: "", callerNumber: "")))
        XCTAssertNil(HandoffWire.offerBody(HandoffOffer(accountID: acc("3"), targets: (1...8).map { "ins_" + hex($0) }, slot: "705", callerName: "", callerNumber: "")))
        XCTAssertEqual(HandoffWire.peersBody(accountID: acc("3")), "{\"account_id\":\"\(acc("3"))\"}")
        XCTAssertEqual(HandoffWire.actBody(handoffID: "hof_" + hex32("5")), "{\"handoff_id\":\"hof_\(hex32("5"))\"}")
        XCTAssertEqual(HandoffWire.quote("a\"b\\c\u{0001}"), "\"a\\\"b\\\\c\\u0001\"")
        XCTAssertFalse(HandoffWire.validActRequest("hof_nope"), "malformed id refused locally")

        let hid = "hof_" + hex32("5")
        let ok = HandoffWire.offerReply(http: 201, body: d("{\"handoff_id\":\"\(hid)\",\"expires_in\":20}"))
        XCTAssertEqual(ok.status, .ok)
        XCTAssertEqual(ok.handoffID, hid)
        XCTAssertEqual(HandoffWire.offerReply(http: 409, body: d("{\"error\":\"handoff_active\"}")).status, .conflict)
        XCTAssertEqual(HandoffWire.offerReply(http: 201, body: d("{\"handoff_id\":\"\(hid)\"}")).status, .unreachable)
        XCTAssertEqual(HandoffWire.offerReply(http: nil, body: nil).status, .unreachable)

        let cases: [(HandoffAction, Int?, String, HandoffStatus, String)] = [
            (.claim, 200, "{\"slot\":\"705\"}", .ok, "705"),
            (.claim, 409, "{\"error\":\"handoff_unavailable\"}", .conflict, ""),
            (.claim, 403, "{\"error\":\"forbidden\"}", .rejected, ""),
            (.claim, 404, "{\"error\":\"not_found\"}", .rejected, ""),
            (.claim, 400, "{}", .rejected, ""),
            (.claim, 401, "{}", .unreachable, ""),
            (.claim, 500, "{}", .unreachable, ""),
            (.claim, 429, "{}", .unreachable, ""),
            (.claim, nil, "", .unreachable, ""),
            (.claim, 200, "{\"slot\":\"705\",\"x\":1}", .unreachable, ""),
            (.claim, 200, "{\"slot\":\"7a5\"}", .unreachable, ""),
            (.claim, 200, "{\"slot\":705}", .unreachable, ""),
            (.complete, 200, "{\"state\":\"completed\"}", .ok, ""),
            (.release, 200, "{\"state\":\"failed\"}", .ok, ""),
            (.decline, 200, "{\"state\":\"offered\"}", .ok, ""),
            (.cancel, 200, "{\"state\":\"cancelled\"}", .ok, ""),
            (.cancel, 409, "{\"error\":\"handoff_unavailable\"}", .conflict, ""),
            (.cancel, 200, "{\"state\":\"gone\"}", .unreachable, ""),
        ]
        for (action, status, body, want, slot) in cases {
            let r = HandoffWire.actReply(action, handoffID: hid, http: status, body: d(body))
            XCTAssertEqual(r.status, want, "\(action) \(String(describing: status)) \(body)")
            XCTAssertEqual(r.slot, slot, "\(action) \(String(describing: status)) \(body) slot")
        }
        XCTAssertEqual(HandoffWire.actReply(.cancel, handoffID: hid, http: 200, body: d("{\"state\":\"cancelled\"}")).state, .cancelled)
        XCTAssertEqual(HandoffWire.actionPath(.claim), "/v1/handoff/claim")
    }

    func testParkSettingsCheck() throws {
        let (plan, p) = ParkSettings(template: " 8{slot} ", slots: "701-720").check()
        XCTAssertEqual(p, .ok)
        let pl = try XCTUnwrap(plan)
        XCTAssertEqual(pl.size, 20)
        XCTAssertEqual(pl.slot(0), "701")
        XCTAssertEqual(pl.slot(19), "720")
        XCTAssertEqual(pl.parkDestination("705"), "8705")
        let (single, sp) = ParkSettings(template: "*{slot}#", slots: "0-0").check()
        XCTAssertEqual(sp, .ok)
        XCTAssertEqual(single?.parkDestination(single!.slot(0)), "*0#")
        let cases: [(ParkSettings, ParkProblem)] = [
            (ParkSettings(), .notConfigured),
            (ParkSettings(template: " ", slots: ""), .notConfigured),
            (ParkSettings(template: "8{slot}"), .slotsMissing),
            (ParkSettings(slots: "701-720"), .templateMissing),
            (ParkSettings(template: "8", slots: "701-720"), .templateInvalid),
            (ParkSettings(template: "8{slot}}", slots: "1-2"), .templateInvalid),
            (ParkSettings(template: "8 {slot}", slots: "1-2"), .templateInvalid),
            (ParkSettings(template: "8{slot}\u{0000}", slots: "1-2"), .templateInvalid),
            (ParkSettings(template: "8{slot}" + String(repeating: "1", count: 60), slots: "1-2"), .templateInvalid),
            (ParkSettings(template: "8{slot}", slots: "720-701"), .slotsInvalid),
            (ParkSettings(template: "8{slot}", slots: "701"), .slotsInvalid),
            (ParkSettings(template: "8{slot}", slots: "07-20"), .slotsInvalid),
            (ParkSettings(template: "8{slot}", slots: "a-b"), .slotsInvalid),
            (ParkSettings(template: "8{slot}", slots: "1-2-3"), .slotsInvalid),
            (ParkSettings(template: "8{slot}", slots: "-5"), .slotsInvalid),
            (ParkSettings(template: "8{slot}", slots: "1-1234567890"), .slotsInvalid),
        ]
        for (s, want) in cases { XCTAssertEqual(s.check().problem, want, "\(s)") }
        for s in ["1", "0*#+", String(repeating: "1", count: 32)] { XCTAssertTrue(validHandoffSlot(s), s) }
        for s in ["", "1 2", "12a", String(repeating: "1", count: 33)] { XCTAssertFalse(validHandoffSlot(s), s) }
        XCTAssertEqual(HandoffState(rawValue: "claimed"), .claimed)
        XCTAssertFalse(HandoffState.claimed.isFinished)
        XCTAssertTrue(HandoffState.expired.isFinished)
        XCTAssertNil(HandoffState(rawValue: ""))
    }

    func testPickupCodeExtensionAndDialString() {
        let codes: [(String, String, PickupProblem)] = [
            ("", "", .notConfigured), ("   ", "", .notConfigured), ("**", "**", .ok), (" *8# ", "*8#", .ok), ("12345678", "12345678", .ok),
            ("123456789", "", .invalid), ("+8", "", .invalid), ("8 8", "", .invalid), ("a", "", .invalid), ("8{slot}", "", .invalid),
        ]
        for (input, code, problem) in codes {
            let r = Pickup.checkCode(input)
            XCTAssertEqual(r.code, code, "'\(input)'")
            XCTAssertEqual(r.problem, problem, "'\(input)'")
        }
        let exts: [(String, String?)] = [
            ("1001", "1001"), ("1001@pbx.example.org", "1001"), ("sip:1001@pbx.example.org", "1001"), ("SIPS:1001@pbx.example.org", "1001"),
            ("Alice <sip:1001@x;user=phone>", "1001"), ("sip:1001;phone-context=x@h", "1001"), ("tel:+33123456", "+33123456"), ("*55#", "*55#"),
            ("alice@pbx.example.org", nil), ("sip:alice@pbx.example.org", nil), ("sip:10 01@x", nil), ("", nil), ("sip:@x", nil),
            ("Alice <sip:1001@x", nil), ("sip:10%2301@x", nil), (String(repeating: "1", count: 33), nil),
        ]
        for (input, want) in exts { XCTAssertEqual(Pickup.extensionOf(input), want, "'\(input)'") }
        XCTAssertEqual(Pickup.dialString(code: "**", extension: "1001"), "**1001")
        XCTAssertEqual(Pickup.dialString(code: "*8#", extension: "+33"), "*8#+33")
    }
}
