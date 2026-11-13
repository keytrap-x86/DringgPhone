import Foundation
import XCTest
@testable import DringgKit

/// Collects events from the (single-consumer) stream.
final class Collector: @unchecked Sendable {
    private let lock = NSLock()
    private var items: [Event] = []
    private var task: Task<Void, Never>?
    init(_ stream: AsyncStream<Event>) {
        task = Task { [self] in
            for await e in stream { append(e) }
        }
    }
    private func append(_ e: Event) { lock.lock(); items.append(e); lock.unlock() }
    var all: [Event] { lock.lock(); defer { lock.unlock() }; return items }
    func wait(timeout: TimeInterval, _ pred: (Event) -> Bool) async -> Event? {
        let end = Date().addingTimeInterval(timeout)
        var seen = 0
        while Date() < end {
            let snap = all
            while seen < snap.count { if pred(snap[seen]) { return snap[seen] }; seen += 1 }
            try? await Task.sleep(nanoseconds: 20_000_000)
        }
        return nil
    }
}

func nullAudioConfig() -> EngineConfiguration {
    var c = EngineConfiguration()
    c.nullAudio = true
    return c
}

/// Engines are process-singletons and a dropped Engine is destroyed on a
/// background thread, so tolerate a short `.alreadyExists` window.
func makeEngine(_ config: EngineConfiguration = nullAudioConfig(),
                log: (@Sendable (LogLevel, String) -> Void)? = nil) throws -> Engine {
    let end = Date().addingTimeInterval(10)
    while true {
        do { return try Engine(configuration: config, logHandler: log) }
        catch let e as DringgError where e.code == .alreadyExists && Date() < end {
            Thread.sleep(forTimeInterval: 0.05)
        }
    }
}

final class DringgKitTests: XCTestCase {
    func testInitShutdownAndDoubleShutdown() throws {
        let e = try makeEngine()
        e.shutdown()
        e.shutdown()
        XCTAssertThrowsError(try e.handleNetworkChange()) {
            XCTAssertEqual(($0 as? DringgError)?.code, .invalidState)
        }
    }

    func testStreamFinishesAfterShutdown() async throws {
        let e = try makeEngine()
        e.shutdown()
        var n = 0
        for await _ in e.events { n += 1 }
        XCTAssertEqual(n, 0)
    }

    func testSecondEngineThrowsAlreadyExists() throws {
        let e = try makeEngine()
        defer { e.shutdown() }
        XCTAssertThrowsError(try Engine(configuration: nullAudioConfig())) {
            XCTAssertEqual(($0 as? DringgError)?.code, .alreadyExists)
        }
    }

    func testInvalidAccountThrowsWithMessage() throws {
        let e = try makeEngine()
        defer { e.shutdown() }
        let bad = AccountConfiguration(username: "", domain: "")
        XCTAssertThrowsError(try e.addAccount(bad)) {
            let err = $0 as! DringgError
            XCTAssertEqual(err.code, .invalidArgument)
            XCTAssertFalse(err.message.isEmpty)
        }
    }

    func testUnknownCallIDThrowsNotFound() throws {
        let e = try makeEngine()
        defer { e.shutdown() }
        XCTAssertThrowsError(try e.hangUp(CallID(rawValue: 12345))) {
            XCTAssertEqual(($0 as? DringgError)?.code, .notFound)
        }
    }

    func testRegistrationToUnreachableRegistrar() async throws {
        let e = try makeEngine()
        let col = Collector(e.events)
        var acc = AccountConfiguration(username: "u", domain: "127.0.0.1:1")
        acc.transport = .tcp
        acc.password = "x"
        let id = try e.addAccount(acc)
        let inProg = await col.wait(timeout: 10) {
            if case .registration(let a, .inProgress, _, _) = $0 { return a == id }; return false
        }
        XCTAssertNotNil(inProg)
        let failed = await col.wait(timeout: 15) {
            if case .registration(let a, .failed, _, _) = $0 { return a == id }; return false
        }
        XCTAssertNotNil(failed)
        e.shutdown()
    }

    func testRepeatedInitShutdown() throws {
        for _ in 0..<20 {
            let e = try makeEngine()
            e.shutdown()
        }
    }

    /// Drops the last reference without shutdown() while events still flow.
    func testDroppingEngineWithoutShutdownWhileEventsFlow() async throws {
        var e: Engine? = try makeEngine(log: { _, _ in })
        var acc = AccountConfiguration(username: "u", domain: "127.0.0.1:1")
        acc.transport = .tcp
        acc.registrationExpirySeconds = 60
        for _ in 0..<3 { _ = try e!.addAccount(acc) }
        let col = Collector(e!.events)
        _ = await col.wait(timeout: 2) { _ in false }  // let events flow for 2 s
        e = nil
        // A new engine can be created once the background destroy has finished.
        let e2 = try makeEngine()
        e2.shutdown()
    }

    // MARK: live (Asterisk)

    func testLiveCallEcho600() async throws {
        let env = ProcessInfo.processInfo.environment
        guard let server = env["DRINGG_IT_SERVER"], !server.isEmpty else {
            throw XCTSkip("DRINGG_IT_SERVER not set")
        }
        guard let pw = env["DRINGG_IT_PASSWORD_1002"], !pw.isEmpty else {
            throw XCTSkip("DRINGG_IT_PASSWORD_1002 not set")
        }
        let e = try makeEngine()
        defer { e.shutdown() }
        let col = Collector(e.events)
        var acc = AccountConfiguration(username: "1002", domain: "\(server):5060")
        acc.password = pw
        let id = try e.addAccount(acc)
        let reg = await col.wait(timeout: 10) {
            if case .registration(let a, .registered, _, _) = $0 { return a == id }; return false
        }
        XCTAssertNotNil(reg)
        let call = try e.makeCall(account: id, to: "600")
        let active = await col.wait(timeout: 10) {
            if case .callState(let c, _, .active, _, _, _, _) = $0 { return c == call }; return false
        }
        XCTAssertNotNil(active)
        let media = await col.wait(timeout: 10) {
            if case .callMedia(let c, .active, _, _) = $0 { return c == call }; return false
        }
        XCTAssertNotNil(media)
        try await Task.sleep(nanoseconds: 1_500_000_000)
        let st = try e.statistics(for: call)
        XCTAssertGreaterThan(st.rxPackets, 0)
        XCTAssertGreaterThan(st.txPackets, 0)
        try e.hangUp(call)
        let ended = await col.wait(timeout: 10) {
            if case .callState(let c, _, .ended, _, _, _, _) = $0 { return c == call }; return false
        }
        XCTAssertNotNil(ended)
    }
}
