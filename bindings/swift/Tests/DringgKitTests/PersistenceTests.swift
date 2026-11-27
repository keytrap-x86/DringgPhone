import Foundation
import XCTest
import CDringg
@testable import DringgKit

private func tempDB() -> String {
    NSTemporaryDirectory() + "dringgkit-\(UUID().uuidString).sqlite"
}

private func removeDB(_ path: String) {
    for suffix in ["", "-wal", "-shm"] { try? FileManager.default.removeItem(atPath: path + suffix) }
}

private func persistentConfig(_ path: String) -> EngineConfiguration {
    var c = nullAudioConfig()
    c.databasePath = path
    return c
}

private func code(_ error: Error) -> StatusCode? { (error as? DringgError)?.code }

final class EventDecodingTests: XCTestCase {
    private func makeEvent(structSize: Int, transferState: Int32) -> dg_event {
        var e = dg_event()
        e.struct_size = UInt32(structSize)
        e.type = dg_event_type(6)
        e.account_id = 7
        e.call_id = 9
        e.sip_status = 202
        e.transfer_state = transferState
        return e
    }

    func testOldStructSizeDoesNotReadAppendedField() throws {
        let oldSize = try XCTUnwrap(MemoryLayout<dg_event>.offset(of: \.transfer_state))
        // transfer_state holds a live-looking value (4 = succeeded) that an old core never wrote.
        var e = makeEvent(structSize: oldSize, transferState: 4)
        let event = withUnsafePointer(to: &e) { decodeEvent($0) }
        guard case .callTransfer(let a, let c, let state, let status, _) = event else { return XCTFail("\(event)") }
        XCTAssertEqual(state, .none)
        XCTAssertEqual(a.rawValue, 7)
        XCTAssertEqual(c.rawValue, 9)
        XCTAssertEqual(status, 202)
    }

    func testStructSizeCutMidFieldIsNotRead() throws {
        let off = try XCTUnwrap(MemoryLayout<dg_event>.offset(of: \.transfer_state))
        var e = makeEvent(structSize: off + 2, transferState: 4)
        let event = withUnsafePointer(to: &e) { decodeEvent($0) }
        guard case .callTransfer(_, _, let state, _, _) = event else { return XCTFail() }
        XCTAssertEqual(state, .none)
    }

    func testNewStructSizeDecodesTransferState() {
        for (raw, expected) in [(1, TransferState.requested), (2, .accepted), (3, .progress), (4, .succeeded),
                                (5, .failed), (0, .none), (42, .unknown(42))] as [(Int32, TransferState)] {
            var e = makeEvent(structSize: MemoryLayout<dg_event>.size, transferState: raw)
            let event = withUnsafePointer(to: &e) { decodeEvent($0) }
            guard case .callTransfer(_, _, let state, _, _) = event else { return XCTFail() }
            XCTAssertEqual(state, expected)
        }
    }

    func testOldSizeEventOnlyReadsBytesInsideTheBuffer() throws {
        // Allocate exactly the old size: with the whole-struct copy this would read past the end
        // (caught by ASan/guard malloc); the field-wise decode must stay inside.
        let oldSize = try XCTUnwrap(MemoryLayout<dg_event>.offset(of: \.transfer_state))
        let raw = UnsafeMutableRawPointer.allocate(byteCount: oldSize, alignment: MemoryLayout<dg_event>.alignment)
        defer { raw.deallocate() }
        memset(raw, 0, oldSize)
        let p = raw.assumingMemoryBound(to: dg_event.self)
        UnsafeMutableRawPointer(p).storeBytes(of: UInt32(oldSize), as: UInt32.self)
        UnsafeMutableRawPointer(p).storeBytes(of: UInt32(7), toByteOffset: MemoryLayout<dg_event>.offset(of: \.type)!, as: UInt32.self)
        XCTAssertEqual(String(describing: decodeEvent(UnsafePointer(p))), String(describing: Event.historyChanged))
    }

    func testOtherEventTypes() {
        var e = dg_event()
        e.struct_size = UInt32(MemoryLayout<dg_event>.size)
        e.type = dg_event_type(5)
        guard case .audioDevicesChanged = withUnsafePointer(to: &e, { decodeEvent($0) }) else { return XCTFail() }
        e.type = dg_event_type(99)
        guard case .unknown(let t) = withUnsafePointer(to: &e, { decodeEvent($0) }) else { return XCTFail() }
        XCTAssertEqual(t, 99)
    }

    private func audioEvent(structSize: Int, state: Int32, reason: UnsafePointer<CChar>? = nil) -> dg_event {
        var e = dg_event()
        e.struct_size = UInt32(structSize)
        e.type = dg_event_type(8)
        e.audio_state = state
        e.reason = reason
        return e
    }

    func testAudioStateDecodesAtNewStructSize() {
        for (raw, expected) in [(0, AudioState.none), (1, .opening), (2, .open), (3, .failed), (4, .closed),
                                (5, .waitingForSession), (42, .unknown(42))] as [(Int32, AudioState)] {
            var e = audioEvent(structSize: MemoryLayout<dg_event>.size, state: raw)
            let event = withUnsafePointer(to: &e) { decodeEvent($0) }
            guard case .audioState(let state, let reason) = event else { return XCTFail("\(event)") }
            XCTAssertEqual(state, expected)
            XCTAssertNil(reason, "an empty reason is nil")
        }
    }

    func testAudioStateCarriesReason() {
        "no device".withCString { r in
            var e = audioEvent(structSize: MemoryLayout<dg_event>.size, state: 3, reason: r)
            let event = withUnsafePointer(to: &e) { decodeEvent($0) }
            guard case .audioState(let state, let reason) = event else { return XCTFail("\(event)") }
            XCTAssertEqual(state, .failed)
            XCTAssertEqual(reason, "no device")
        }
    }

    func testAudioStateOldStructSizeDoesNotReadAppendedField() throws {
        // A core from before audio_state (struct ends at it) must decode to .none, not the stale value.
        let oldSize = try XCTUnwrap(MemoryLayout<dg_event>.offset(of: \.audio_state))
        var e = audioEvent(structSize: oldSize, state: 2)
        let event = withUnsafePointer(to: &e) { decodeEvent($0) }
        guard case .audioState(let state, _) = event else { return XCTFail("\(event)") }
        XCTAssertEqual(state, .none)
        // And cut mid-field.
        var e2 = audioEvent(structSize: oldSize + 2, state: 2)
        guard case .audioState(let s2, _) = withUnsafePointer(to: &e2, { decodeEvent($0) }) else { return XCTFail() }
        XCTAssertEqual(s2, .none)
    }

    func testTransferStateRawMapping() {
        XCTAssertEqual(TransferState(raw: 0), .none)
        XCTAssertEqual(TransferState(raw: 5), .failed)
        XCTAssertEqual(TransferState(raw: -3), .unknown(-3))
    }
}

final class PersistenceTests: XCTestCase {
    func testSavedAccountRoundTripUpdateOrderDelete() throws {
        let path = tempDB(); defer { removeDB(path) }
        let e = try makeEngine(persistentConfig(path)); defer { e.shutdown() }
        XCTAssertEqual(try e.savedAccounts().count, 0)

        var a = SavedAccount(displayName: "Alice", username: "1001", domain: "pbx.example:5060",
                             authUsername: "auth1001", outboundProxy: "proxy.example:5060",
                             transport: .tcp, srtp: .disabled, registrationExpiry: 120, enabled: true, sortOrder: 20)
        let ua = try e.saveAccount(a)
        var b = SavedAccount(username: "1002", domain: "pbx.example", sortOrder: 10)
        b.srtp = .optional; b.transport = .tls
        let ub = try e.saveAccount(b)
        XCTAssertNotEqual(ua, ub)

        var list = try e.savedAccounts()
        XCTAssertEqual(list.map(\.uuid), [ub, ua], "ordered by sortOrder")
        let ra = list[1]
        XCTAssertEqual(ra.displayName, "Alice"); XCTAssertEqual(ra.username, "1001")
        XCTAssertEqual(ra.domain, "pbx.example:5060"); XCTAssertEqual(ra.authUsername, "auth1001")
        XCTAssertEqual(ra.outboundProxy, "proxy.example:5060"); XCTAssertEqual(ra.transport, .tcp)
        XCTAssertEqual(ra.registrationExpiry, 120); XCTAssertTrue(ra.enabled)
        XCTAssertEqual(ra.sortOrder, 20)
        XCTAssertNil(list[0].displayName); XCTAssertNil(list[0].authUsername); XCTAssertNil(list[0].outboundProxy)
        XCTAssertEqual(list[0].srtp, .optional); XCTAssertEqual(list[0].transport, .tls)
        let created = try XCTUnwrap(ra.createdAt)
        XCTAssertLessThan(abs(created.timeIntervalSinceNow), 60)

        // Update: same uuid, creation time kept, order changes.
        a = ra
        a.displayName = "Alice B."; a.enabled = false; a.sortOrder = 5
        XCTAssertEqual(try e.saveAccount(a), ua)
        list = try e.savedAccounts()
        XCTAssertEqual(list.count, 2)
        XCTAssertEqual(list.map(\.uuid), [ua, ub])
        XCTAssertEqual(list[0].displayName, "Alice B."); XCTAssertFalse(list[0].enabled)
        XCTAssertEqual(list[0].createdAt, ra.createdAt)

        try e.deleteSavedAccount(ua)
        XCTAssertEqual(try e.savedAccounts().map(\.uuid), [ub])
        XCTAssertThrowsError(try e.deleteSavedAccount(ua)) { XCTAssertEqual(code($0), .notFound) }
    }

    func testSavedAccountsSurviveEngineRestart() throws {
        let path = tempDB(); defer { removeDB(path) }
        var e = try makeEngine(persistentConfig(path))
        let u = try e.saveAccount(SavedAccount(username: "x", domain: "h"))
        e.shutdown()
        e = try makeEngine(persistentConfig(path)); defer { e.shutdown() }
        XCTAssertEqual(try e.savedAccounts().map(\.uuid), [u])
    }

    func testOverLongFieldsThrowInvalidArgumentWithoutTruncation() throws {
        let path = tempDB(); defer { removeDB(path) }
        let e = try makeEngine(persistentConfig(path)); defer { e.shutdown() }
        let long = String(repeating: "a", count: 300)
        let cases: [(String, SavedAccount)] = [
            ("displayName", SavedAccount(displayName: String(repeating: "d", count: 128), username: "u", domain: "h")),
            ("username", SavedAccount(username: String(repeating: "u", count: 128), domain: "h")),
            ("authUsername", SavedAccount(username: "u", domain: "h", authUsername: String(repeating: "a", count: 128))),
            ("domain", SavedAccount(username: "u", domain: String(repeating: "h", count: 256))),
            ("outboundProxy", SavedAccount(username: "u", domain: "h", outboundProxy: long)),
            ("username NUL", SavedAccount(username: "u\0v", domain: "h")),
        ]
        for (name, acc) in cases {
            XCTAssertThrowsError(try e.saveAccount(acc), name) {
                XCTAssertEqual(code($0), .invalidArgument, name)
            }
        }
        // Multi-byte characters count in bytes: 64 two-byte characters = 128 bytes > 127.
        XCTAssertThrowsError(try e.saveAccount(SavedAccount(displayName: String(repeating: "é", count: 64),
                                                            username: "u", domain: "h"))) {
            XCTAssertEqual(code($0), .invalidArgument)
        }
        XCTAssertEqual(try e.savedAccounts().count, 0, "nothing stored by the failed calls")
        // Exactly at capacity still works (127 bytes of display name).
        let u = try e.saveAccount(SavedAccount(displayName: String(repeating: "d", count: 127), username: "u", domain: "h"))
        XCTAssertEqual(try e.savedAccounts().first?.displayName?.utf8.count, 127)
        XCTAssertEqual(try e.savedAccounts().first?.uuid, u)
    }

    func testHostileDisplayNameRoundTripsVerbatim() throws {
        let path = tempDB(); defer { removeDB(path) }
        let e = try makeEngine(persistentConfig(path)); defer { e.shutdown() }
        let hostile = ["O'Brien \"Bobby\"; DROP TABLE saved_accounts; --", "' OR '1'='1", "%s%n\\ \\'", "🙂 Zoë 日本語 🧑‍💻"]
        for name in hostile {
            let u = try e.saveAccount(SavedAccount(displayName: name, username: "u", domain: "h"))
            let got = try XCTUnwrap(try e.savedAccounts().first { $0.uuid == u })
            XCTAssertEqual(got.displayName, name)
        }
        XCTAssertEqual(try e.savedAccounts().count, hostile.count, "table intact")
        // Control characters are rejected by the core's validation, never stored.
        XCTAssertThrowsError(try e.saveAccount(SavedAccount(displayName: "a\tb", username: "u", domain: "h"))) {
            XCTAssertEqual(code($0), .invalidArgument)
        }
    }

    func testStorageCallsWithoutDatabasePathThrowInvalidState() throws {
        let e = try makeEngine(nullAudioConfig()); defer { e.shutdown() }
        XCTAssertThrowsError(try e.savedAccounts()) { XCTAssertEqual(code($0), .invalidState) }
        XCTAssertThrowsError(try e.saveAccount(SavedAccount(username: "u", domain: "h"))) {
            XCTAssertEqual(code($0), .invalidState)
        }
        XCTAssertThrowsError(try e.deleteSavedAccount(UUID())) { XCTAssertEqual(code($0), .invalidState) }
        XCTAssertThrowsError(try e.historyCount()) { XCTAssertEqual(code($0), .invalidState) }
        XCTAssertThrowsError(try e.history(offset: 0, limit: 10)) { XCTAssertEqual(code($0), .invalidState) }
        XCTAssertThrowsError(try e.deleteHistoryEntry(id: 1)) { XCTAssertEqual(code($0), .invalidState) }
        XCTAssertThrowsError(try e.clearHistory()) { XCTAssertEqual(code($0), .invalidState) }
    }

    func testCorruptDatabaseFileFailsEngineCreation() throws {
        let path = tempDB(); defer { removeDB(path) }
        let junk = Data("this is not sqlite, just text padding padding padding padding padding".utf8)
        try junk.write(to: URL(fileURLWithPath: path))
        XCTAssertThrowsError(try makeEngineOnce(persistentConfig(path))) { XCTAssertEqual(code($0), .storage) }
        XCTAssertEqual(try Data(contentsOf: URL(fileURLWithPath: path)), junk, "file left untouched")
    }

    func testHistoryRecordsFailedCallAndDeleteClear() async throws {
        let path = tempDB(); defer { removeDB(path) }
        let e = try makeEngine(persistentConfig(path)); defer { e.shutdown() }
        let col = Collector(e.events)
        let accUUID = UUID()
        var acc = AccountConfiguration(username: "u", domain: "127.0.0.1:1")
        acc.transport = .tcp
        acc.registerOnAdd = false
        acc.uuid = accUUID
        let id = try e.addAccount(acc)
        XCTAssertEqual(try e.historyCount(), 0)

        let call = try e.makeCall(account: id, to: "bob")
        let ended = await col.wait(timeout: 20) {
            if case .callState(let c, _, .ended, _, _, _, _, _) = $0 { return c == call }; return false
        }
        XCTAssertNotNil(ended)
        let changed = await col.wait(timeout: 5) { if case .historyChanged = $0 { return true }; return false }
        XCTAssertNotNil(changed)

        let rows = try e.history(offset: 0, limit: 50)
        XCTAssertEqual(rows.count, 1)
        XCTAssertEqual(try e.historyCount(), 1)
        let row = try XCTUnwrap(rows.first)
        XCTAssertEqual(row.direction, .outgoing)
        XCTAssertFalse(row.answered); XCTAssertFalse(row.missed)
        XCTAssertGreaterThanOrEqual(row.endSIPStatus, 300, "failure status, got \(row.endSIPStatus)")
        XCTAssertEqual(row.accountUUID, accUUID)
        XCTAssertEqual(row.accountLabel, "u@127.0.0.1:1")
        XCTAssertTrue(row.remoteURI.contains("bob"), row.remoteURI)
        XCTAssertNotNil(row.startedAt); XCTAssertNotNil(row.endedAt); XCTAssertNil(row.answeredAt)
        XCTAssertEqual(row.duration, 0)

        // offset/limit
        XCTAssertEqual(try e.history(offset: 1, limit: 10).count, 0)
        XCTAssertEqual(try e.history(offset: 0, limit: 0).count, 0)
        XCTAssertThrowsError(try e.history(offset: -1, limit: 1)) { XCTAssertEqual(code($0), .invalidArgument) }

        // Second call: newest first, then delete one, then clear.
        let call2 = try e.makeCall(account: id, to: "carol")
        _ = await col.wait(timeout: 20) {
            if case .callState(let c, _, .ended, _, _, _, _, _) = $0 { return c == call2 }; return false
        }
        // The row is recorded on the call's end; wait for the page to show it.
        var two: [HistoryEntry] = []
        for _ in 0..<100 {
            two = try e.history(offset: 0, limit: 10)
            if two.count == 2 { break }
            try await Task.sleep(nanoseconds: 50_000_000)
        }
        XCTAssertEqual(two.count, 2)
        XCTAssertTrue(two[0].remoteURI.contains("carol"))
        XCTAssertGreaterThan(two[0].id, two[1].id)

        let before = col.all.count
        try e.deleteHistoryEntry(id: two[0].id)
        XCTAssertEqual(try e.historyCount(), 1)
        XCTAssertThrowsError(try e.deleteHistoryEntry(id: two[0].id)) { XCTAssertEqual(code($0), .notFound) }
        let ev = await col.wait(timeout: 5) { _ in false } // let events arrive
        _ = ev
        XCTAssertTrue(col.all.dropFirst(before).contains { if case .historyChanged = $0 { return true }; return false })
        try e.clearHistory()
        XCTAssertEqual(try e.historyCount(), 0)
        try e.clearHistory() // empty: fine
    }

    func testTransferErrors() throws {
        let path = tempDB(); defer { removeDB(path) }
        let e = try makeEngine(persistentConfig(path)); defer { e.shutdown() }
        XCTAssertThrowsError(try e.transfer(CallID(rawValue: 4242), to: "602")) { XCTAssertEqual(code($0), .notFound) }
        // Hostile destinations are rejected by the core's destination rules, not sent.
        for bad in ["sip:a@b?Replaces=x", "602\r\nVia: x", "", "sip:", "a b"] {
            XCTAssertThrowsError(try e.transfer(CallID(rawValue: 4242), to: bad), bad) {
                XCTAssertTrue([.invalidArgument, .notFound].contains(code($0)), "\(bad): \($0)")
            }
        }
    }

    func testAttendedTransferRejectsUnknownAndIdenticalCalls() throws {
        let engine = try makeEngine()
        defer { engine.shutdown() }
        XCTAssertThrowsError(try engine.transferAttended(CallID(rawValue: 4242), consultation: CallID(rawValue: 4243))) {
            XCTAssertEqual(code($0), .notFound)
        }
        XCTAssertThrowsError(try engine.transferAttended(CallID(rawValue: 4242), consultation: CallID(rawValue: 4242))) {
            XCTAssertEqual(code($0), .invalidArgument)
        }
    }

    func testTransferHostileDestinationOnLiveCallIsInvalidArgument() async throws {
        let (server, pw) = try liveEnvironment()
        let e = try makeEngine(); defer { e.shutdown() }
        let col = Collector(e.events)
        var acc = AccountConfiguration(username: "1002", domain: "\(server):5060")
        acc.password = pw
        let id = try e.addAccount(acc)
        let reg = await col.wait(timeout: 10) { if case .registration(let a, .registered, _, _) = $0 { return a == id }; return false }
        XCTAssertNotNil(reg)
        let call = try e.makeCall(account: id, to: "600")
        let active = await col.wait(timeout: 10) { if case .callState(let c, _, .active, _, _, _, _, _) = $0 { return c == call }; return false }
        XCTAssertNotNil(active)
        for bad in ["sip:a@b?Replaces=x", "602\r\nRefer-To: evil", "sip:", "a b"] {
            XCTAssertThrowsError(try e.transfer(call, to: bad), bad) { XCTAssertEqual(code($0), .invalidArgument, bad) }
        }
        try e.hangUp(call)
        _ = await col.wait(timeout: 10) { if case .callState(let c, _, .ended, _, _, _, _, _) = $0 { return c == call }; return false }
    }

    // MARK: live

    private func liveEnvironment() throws -> (server: String, password: String) {
        let env = ProcessInfo.processInfo.environment
        guard let server = env["DRINGG_IT_SERVER"], !server.isEmpty else { throw XCTSkip("DRINGG_IT_SERVER not set") }
        guard let pw = env["DRINGG_IT_PASSWORD_1002"], !pw.isEmpty else { throw XCTSkip("DRINGG_IT_PASSWORD_1002 not set") }
        return (server, pw)
    }

    /// Transfers a call to the Echo application's peer: against this Asterisk the transferee is the
    /// Echo() app, which cannot place a call, so the final NOTIFY is a failure. The test asserts
    /// what was observed (requested, accepted, then a final state), and that the call survives a failure.
    func testLiveTransferFromEcho600AndHistory() async throws {
        let (server, pw) = try liveEnvironment()
        let path = tempDB(); defer { removeDB(path) }
        let cfg = persistentConfig(path)
        let e = try makeEngine(cfg); defer { e.shutdown() }
        let col = Collector(e.events)
        var acc = AccountConfiguration(username: "1002", domain: "\(server):5060")
        acc.password = pw
        let id = try e.addAccount(acc)
        let reg = await col.wait(timeout: 10) { if case .registration(let a, .registered, _, _) = $0 { return a == id }; return false }
        XCTAssertNotNil(reg)
        let call = try e.makeCall(account: id, to: "600")
        let active = await col.wait(timeout: 10) { if case .callState(let c, _, .active, _, _, _, _, _) = $0 { return c == call }; return false }
        XCTAssertNotNil(active)
        let media = await col.wait(timeout: 10) { if case .callMedia(let c, .active, _, _) = $0 { return c == call }; return false }
        XCTAssertNotNil(media)

        try e.transfer(call, to: "602")
        let requested = await col.wait(timeout: 10) {
            if case .callTransfer(_, let c, .requested, _, _) = $0 { return c == call }; return false
        }
        XCTAssertNotNil(requested)
        let accepted = await col.wait(timeout: 10) {
            if case .callTransfer(_, let c, .accepted, _, _) = $0 { return c == call }; return false
        }
        XCTAssertNotNil(accepted)
        if case .callTransfer(_, _, _, let st, _)? = accepted { XCTAssertTrue((200..<300).contains(st), "REFER status \(st)") }
        let final = await col.wait(timeout: 30) {
            if case .callTransfer(_, let c, let s, _, _) = $0 { return c == call && (s == .succeeded || s == .failed) }; return false
        }
        guard case .callTransfer(_, _, let finalState, let finalStatus, let finalReason)? = final else {
            return XCTFail("no final transfer state")
        }
        print("LIVE-TRANSFER final=\(finalState) sipStatus=\(finalStatus) reason=\(finalReason)")
        if finalState == .failed {
            // Failure leaves the call untouched and usable: it has not ended.
            let endedEarly = col.all.contains { if case .callState(let c, _, .ended, _, _, _, _, _) = $0 { return c == call }; return false }
            XCTAssertFalse(endedEarly)
            try e.hangUp(call)
        } else {
            XCTAssertEqual(finalState, .succeeded)
        }
        let ended = await col.wait(timeout: 15) { if case .callState(let c, _, .ended, _, _, _, _, _) = $0 { return c == call }; return false }
        XCTAssertNotNil(ended)

        var rows: [HistoryEntry] = []
        for _ in 0..<100 {
            rows = try e.history(offset: 0, limit: 5)
            if !rows.isEmpty { break }
            try await Task.sleep(nanoseconds: 50_000_000)
        }
        let row = try XCTUnwrap(rows.first)
        XCTAssertEqual(rows.count, 1)
        XCTAssertTrue(row.answered)
        XCTAssertFalse(row.codec.isEmpty, "codec")
        XCTAssertEqual(row.direction, .outgoing)
        XCTAssertTrue(row.remoteURI.contains("600"), row.remoteURI)
        XCTAssertEqual(row.accountLabel.hasPrefix("1002@"), true)
        XCTAssertNotNil(row.answeredAt)
    }
}
