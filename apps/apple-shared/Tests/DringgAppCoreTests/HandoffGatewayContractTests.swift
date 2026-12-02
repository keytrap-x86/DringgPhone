import Foundation
import XCTest
@testable import DringgAppCore

/// Contract check: the strict decoders and the request encoders agree with what the REAL gateway code sends and accepts.
/// The fixture is captured from infrastructure/hosted-push-gateway by tests/handoff_contract_capture.py (the gateway suite
/// fails when it is stale); the Android suite reads the same file (HandoffGatewayContractTest.kt). Strings are compared as
/// UTF-8 bytes: Swift's String equality would hide a normalisation difference.
final class HandoffGatewayContractTests: XCTestCase {
    private struct Exchange { let label, action, request: String; let status: Int; let response: String }
    private static let fixturePath = "infrastructure/hosted-push-gateway/tests/handoff_contract.json"

    private func fixture() throws -> [Exchange] {
        var dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        while !FileManager.default.fileExists(atPath: dir.appendingPathComponent(Self.fixturePath).path) {
            let parent = dir.deletingLastPathComponent()
            guard parent.path != dir.path else { XCTFail("\(Self.fixturePath) not found"); throw CocoaError(.fileNoSuchFile) }
            dir = parent
        }
        let data = try Data(contentsOf: dir.appendingPathComponent(Self.fixturePath))
        let root = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        return try XCTUnwrap(root["exchanges"] as? [[String: Any]]).map {
            Exchange(label: $0["label"] as! String, action: $0["action"] as! String, request: $0["request"] as! String,
                     status: $0["status"] as! Int, response: $0["response"] as! String)
        }
    }

    private func obj(_ text: String) -> [String: Any] {
        (try? JSONSerialization.jsonObject(with: Data(text.utf8))) as? [String: Any] ?? [:]
    }

    private func bytes(_ s: String?) -> [UInt8] { Array((s ?? "<nil>").utf8) }

    private func expected(_ http: Int) -> HandoffStatus {
        switch http {
        case 200...299: return .ok
        case 409: return .conflict
        case 400, 403, 404: return .rejected
        default: return .unreachable
        }
    }

    func testEveryGatewayAnswerIsDecodedAndEveryRequestEncodedAlike() throws {
        let exchanges = try fixture()
        XCTAssertGreaterThan(exchanges.count, 20)
        var states = Set<String>()
        var nullClaimer = 0, claimer = 0, syncs = 0
        for e in exchanges {
            let what = "\(e.label) (\(e.status))"
            XCTAssertEqual(HandoffWire.status(of: e.status), expected(e.status), what)
            let body = Data(e.response.utf8)
            switch e.action {
            case "sync":
                // The realtime sync: decoded by the hosted model's sync decoder (checked in `testSyncWithAndWithout...`).
                syncs += 1
                continue
            case "peers":
                XCTAssertEqual(bytes(HandoffWire.peersBody(accountID: obj(e.request)["account_id"] as! String)), bytes(e.request), what)
                let raw = obj(e.response)["devices"] as! [[String: Any]]
                let peers = try XCTUnwrap(HandoffWire.decodePeers(body), "\(what): peers refused")
                XCTAssertEqual(peers.map { bytes($0.device.name) }, raw.map { bytes($0["name"] as? String) }, what)
            case "list":
                XCTAssertEqual(bytes(HandoffWire.listBody), bytes(e.request), what)
                let raw = obj(e.response)["handoffs"] as! [[String: Any]]
                let list = try XCTUnwrap(HandoffWire.decodeList(body), "\(what): listing refused")
                XCTAssertEqual(list.count, raw.count, "\(what): a record was dropped")
                for (r, rec) in zip(raw, list) {
                    XCTAssertEqual(rec.state.rawValue, r["state"] as? String, what)
                    XCTAssertEqual(rec.role.rawValue, r["role"] as? String, what)
                    XCTAssertEqual(bytes(rec.callerName), bytes(r["caller_name"] as? String), what)
                    XCTAssertEqual(bytes(rec.callerNumber), bytes(r["caller_number"] as? String), what)
                    XCTAssertEqual(rec.claimedBy == nil, r["claimed_by"] is NSNull, what)
                    states.insert(rec.state.rawValue)
                    if rec.claimedBy == nil { nullClaimer += 1 } else { claimer += 1 }
                }
            case "offer":
                let f = obj(e.request)
                if f.count == 5 {
                    let offer = HandoffOffer(accountID: f["account_id"] as! String, targets: f["targets"] as! [String],
                                             slot: f["slot"] as! String, callerName: f["caller_name"] as! String,
                                             callerNumber: f["caller_number"] as! String)
                    XCTAssertEqual(bytes(HandoffWire.offerBody(offer)), bytes(e.request), what)
                }
                let reply = HandoffWire.offerReply(http: e.status, body: body)
                XCTAssertEqual(reply.status, expected(e.status), what)
                if e.status == 201 { XCTAssertEqual(reply.handoffID, obj(e.response)["handoff_id"] as? String, what) }
            default:
                let action = try XCTUnwrap(HandoffAction(rawValue: e.action), what)
                let id = obj(e.request)["handoff_id"] as! String
                XCTAssertEqual(bytes(HandoffWire.actBody(handoffID: id)), bytes(e.request), what)
                let reply = HandoffWire.actReply(action, handoffID: id, http: e.status, body: body)
                XCTAssertEqual(reply.status, expected(e.status), what)
                if e.status == 200 && action == .claim { XCTAssertEqual(reply.slot, obj(e.response)["slot"] as? String, what) }
                if e.status == 200 && action != .claim { XCTAssertEqual(reply.state?.rawValue, obj(e.response)["state"] as? String, what) }
            }
        }
        XCTAssertEqual(states, Set(HandoffState.allCases.map(\.rawValue)))
        XCTAssertTrue(nullClaimer > 0 && claimer > 0, "claimed_by null and non-null both covered")
        XCTAssertEqual(syncs, 2)
    }

    /// The sync answer with the handoff header carries `handoff_revision` (capability), the one without does not; the
    /// hosted model's sync decoder accepts both.
    func testSyncWithAndWithoutTheHandoffHeaderIsDecoded() throws {
        let syncs = try fixture().filter { $0.action == "sync" }
        XCTAssertEqual(syncs.count, 2)
        for e in syncs {
            let snapshot = try JSONDecoder().decode(HostedRealtimeSnapshot.self, from: Data(e.response.utf8)).validated()
            let withHeader = e.label.contains("with_handoff")
            XCTAssertEqual(snapshot.handoffRevision != nil, withHeader, e.label)
            XCTAssertEqual(snapshot.handoffRevision, obj(e.response)["handoff_revision"] as? Int, e.label)
        }
        XCTAssertEqual(Set(syncs.map(\.label)), ["sync_with_handoff_header", "sync_without_handoff_header"])
    }
}
