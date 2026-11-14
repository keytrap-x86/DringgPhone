import Foundation
import XCTest
import CDringg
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

/// Single attempt (no retry on `.alreadyExists`), for configurations expected to fail.
func makeEngineOnce(_ config: EngineConfiguration) throws -> Engine {
    // A previous test's engine may still be tearing down; wait until creation is not "already exists".
    let end = Date().addingTimeInterval(10)
    while true {
        do { return try Engine(configuration: config) }
        catch let e as DringgError where e.code == .alreadyExists && Date() < end { Thread.sleep(forTimeInterval: 0.05) }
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


    // MARK: configuration marshalling

    func testInvalidDNSServerThrowsMentioningDNSServers() throws {
        var c = nullAudioConfig()
        c.dnsServers = ["192.0.2.53", "not-an-ip.example"]
        XCTAssertThrowsError(try makeEngineOnce(c)) {
            let err = $0 as! DringgError
            XCTAssertEqual(err.code, .invalidArgument)
            XCTAssertTrue(err.message.contains("dns_servers"), err.message)
        }
    }

    func testValidDNSServersAccepted() throws {
        var c = nullAudioConfig()
        c.dnsServers = ["192.0.2.53", "[2001:db8::53]:5353"]
        let e = try makeEngine(c)
        e.shutdown()
    }

    func testFileOnlyWithoutCAFileThrows() throws {
        var c = nullAudioConfig()
        c.enableTLS = true
        c.tlsTrustMode = .fileOnly
        XCTAssertThrowsError(try makeEngineOnce(c)) {
            XCTAssertEqual(($0 as? DringgError)?.code, .invalidArgument)
        }
    }

    func testSystemTrustModeStartsWithTLSOnThisMac() throws {
        #if os(iOS)
        // iOS cannot enumerate the system roots (SecTrustCopyAnchorCertificates is macOS-only), so the core
        // rejects DG_TLS_TRUST_SYSTEM there and only .fileOnly works (ADR 0012, CORE-040). macOS-only test.
        throw XCTSkip("system trust store export is not implemented on iOS (CORE-040); use .fileOnly")
        #else
        var c = nullAudioConfig()
        c.enableTLS = true
        c.tlsTrustMode = .system
        let e = try makeEngine(c)
        e.shutdown()
        #endif
    }

    func testAudioSessionModeMarshalling() {
        XCTAssertEqual(EngineConfiguration().audioSessionMode, .automatic)
        XCTAssertEqual(AudioSessionMode.automatic.raw, 0)
        XCTAssertEqual(AudioSessionMode.appControlled.raw, 1)
        XCTAssertEqual(MemoryLayout<dg_engine_config>.offset(of: \.audio_session_mode), 112)
    }

    func testSetAudioSessionActiveWithNullAudioInAppControlledMode() async throws {
        var c = nullAudioConfig()
        c.audioSessionMode = .appControlled
        let e = try makeEngine(c); defer { e.shutdown() }
        let col = Collector(e.events)
        try e.setAudioSessionActive(true)
        try e.setAudioSessionActive(true)   // idempotent
        try e.setAudioSessionActive(false)
        let ev = await col.wait(timeout: 0.5) { if case .audioState = $0 { return true }; return false }
        XCTAssertNil(ev, "null audio never reports audio state")
    }

    func testSetAudioSessionActiveInAutomaticModeIsInvalidState() throws {
        let e = try makeEngine(); defer { e.shutdown() }
        for active in [true, false] {
            XCTAssertThrowsError(try e.setAudioSessionActive(active)) {
                XCTAssertEqual(($0 as? DringgError)?.code, .invalidState)
            }
        }
    }

    func testTrustModeRawValues() {
        XCTAssertEqual(TLSTrustMode.system.rawValue, 0)
        XCTAssertEqual(TLSTrustMode.fileOnly.rawValue, 1)
        XCTAssertEqual(TLSTrustMode(raw: 7), .unknown(7))
        XCTAssertEqual(TLSTrustMode.unknown(7).rawValue, 7)
    }

    func testAudioDevicesChangedIsARealCase() {
        let e: Event = .audioDevicesChanged
        var matched = false
        switch e { case .audioDevicesChanged: matched = true; default: break }
        XCTAssertTrue(matched)
        if case .audioDevicesChanged = Event.unknown(type: 5) { XCTFail("unknown(5) is not the case") }
    }

    func testMaxCalls() { XCTAssertEqual(Engine.maxCalls, 4) }

    func testPublicErrorInit() {
        let e = DringgError(rawStatus: 3, code: .notFound, message: "x")
        XCTAssertEqual(e.code, .notFound)
    }

    // MARK: audio devices

    func testAudioDevicesWithNullAudio() async throws {
        let e = try makeEngine()
        defer { e.shutdown() }
        let col = Collector(e.events)
        let list = try e.audioDevices()
        for (i, d) in list.enumerated() { XCTAssertEqual(d.id, Int32(i)) }
        var sel = try e.selectedAudioDevices()
        XCTAssertEqual(sel.capture, .systemDefault)
        XCTAssertEqual(sel.playback, .systemDefault)
        try e.setAudioDevices(capture: .systemDefault, playback: .systemDefault)
        sel = try e.selectedAudioDevices()
        XCTAssertEqual(sel.capture, .systemDefault)
        XCTAssertEqual(sel.playback, .systemDefault)
        XCTAssertThrowsError(try e.setAudioDevices(capture: .device(Int32(list.count) + 100), playback: .systemDefault)) {
            XCTAssertEqual(($0 as? DringgError)?.code, .notFound)
        }
        try e.refreshAudioDevices()
        let ev = await col.wait(timeout: 1) { if case .audioDevicesChanged = $0 { return true }; return false }
        XCTAssertNil(ev, "no spurious audioDevicesChanged")
    }

    func testAudioDeviceDecodingFullArrayWithoutNUL() {
        var c = dg_audio_device()
        c.id = 3; c.input_channels = 1; c.output_channels = 2; c.is_default_input = 1
        _ = withUnsafeMutableBytes(of: &c.name) { $0.initializeMemory(as: UInt8.self, repeating: UInt8(ascii: "a")) }
        _ = withUnsafeMutableBytes(of: &c.driver) { $0.initializeMemory(as: UInt8.self, repeating: UInt8(ascii: "d")) }
        let d = AudioDevice(c)
        XCTAssertEqual(d.name.utf8.count, 128)
        XCTAssertEqual(d.driver.utf8.count, 32)
        XCTAssertEqual(d.id, 3)
        XCTAssertTrue(d.isDefaultInput)
        XCTAssertFalse(d.isDefaultOutput)
        XCTAssertEqual(d.outputChannels, 2)
    }

    func testAudioDeviceDecodingInvalidUTF8AndNULStop() {
        var c = dg_audio_device()
        let bytes: [UInt8] = [0x4D, 0xFF, 0xC3, 0x28, 0x69, 0x63, 0x00, 0x7A, 0x7A]
        withUnsafeMutableBytes(of: &c.name) { buf in
            for (i, b) in bytes.enumerated() { buf[i] = b }
        }
        let d = AudioDevice(c)
        XCTAssertTrue(d.name.hasPrefix("M\u{FFFD}"))
        XCTAssertTrue(d.name.hasSuffix("(ic"))
        XCTAssertFalse(d.name.contains("z"))
        XCTAssertEqual(d.driver, "")
    }

    func testAudioDeviceSelectionMapping() {
        XCTAssertEqual(AudioDeviceSelection(raw: -1), .systemDefault)
        XCTAssertEqual(AudioDeviceSelection(raw: 2), .device(2))
        XCTAssertEqual(AudioDeviceSelection.systemDefault.raw, -1)
    }

    // MARK: live (Asterisk)

    private func liveEnv() throws -> (server: String, password: String) {
        let env = ProcessInfo.processInfo.environment
        guard let server = env["DRINGG_IT_SERVER"], !server.isEmpty else {
            throw XCTSkip("DRINGG_IT_SERVER not set")
        }
        guard let pw = env["DRINGG_IT_PASSWORD_1002"], !pw.isEmpty else {
            throw XCTSkip("DRINGG_IT_PASSWORD_1002 not set")
        }
        return (server, pw)
    }

    func testLiveTwoCallFocusHoldsFirstCall() async throws {
        let (server, pw) = try liveEnv()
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
        let first = try e.makeCall(account: id, to: "600")
        let firstMedia = await col.wait(timeout: 10) {
            if case .callMedia(let c, .active, _, _) = $0 { return c == first }; return false
        }
        XCTAssertNotNil(firstMedia)
        let second = try e.makeCall(account: id, to: "600")
        XCTAssertNotEqual(first, second)
        let secondActive = await col.wait(timeout: 10) {
            if case .callState(let c, _, .active, _, _, _, _, _) = $0 { return c == second }; return false
        }
        XCTAssertNotNil(secondActive)
        let held = await col.wait(timeout: 10) {
            if case .callMedia(let c, .localHold, _, _) = $0 { return c == first }; return false
        }
        XCTAssertNotNil(held, "first call must be put on local hold when the second takes the focus")
        try e.hangUp(second)
        try e.hangUp(first)
        for c in [first, second] {
            let ended = await col.wait(timeout: 10) {
                if case .callState(let x, _, .ended, _, _, _, _, _) = $0 { return x == c }; return false
            }
            XCTAssertNotNil(ended)
        }
    }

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
            if case .callState(let c, _, .active, _, _, _, _, _) = $0 { return c == call }; return false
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
            if case .callState(let c, _, .ended, _, _, _, _, _) = $0 { return c == call }; return false
        }
        XCTAssertNotNil(ended)
    }
}
