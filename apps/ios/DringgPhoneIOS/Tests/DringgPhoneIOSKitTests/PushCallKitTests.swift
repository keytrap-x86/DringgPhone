import DringgAppCore
import DringgKit
import XCTest
@testable import DringgPhoneIOSKit

/// PUSH-002: the CallKit coordinator executing `PushCallMachine`'s commands (the rules themselves are tested in
/// apple-shared). Timeouts are driven by hand through the injected scheduler.
@MainActor
final class PushCallKitTests: XCTestCase {
    private let tokenA = UUID(uuidString: "7C9E6679-7425-40DE-944B-E07FC1F90AE7")!
    private let tokenB = UUID(uuidString: "11111111-2222-4333-8444-555555555555")!

    @MainActor final class Flag { var n = 0 }

    @MainActor final class Timers {
        var pending: [(TimeInterval, @MainActor () -> Void)] = []
        @MainActor func fireAll() { let p = pending; pending = []; p.forEach { $0.1() } }
    }

    @MainActor struct PushHarness {
        let intents = FakeIntents()
        let provider = FakeProvider()
        let controller = FakeController()
        let audio = FakeCallAudio()
        let timers = Timers()
        let coordinator: CallKitCoordinator

        init() {
            var n: UInt8 = 0
            let timers = self.timers
            coordinator = CallKitCoordinator(provider: provider, controller: controller, intents: intents, audio: audio,
                                             makeUUID: { n += 1; return UUID(uuid: (n, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)) },
                                             schedule: { delay, work in timers.pending.append((delay, work)) })
            controller.coordinator = coordinator
        }
        func sync() async {
            coordinator.stateDidChange(intents.callState)
            await coordinator.settle()
            await Task.yield()
        }
        /// The core reports an incoming call carrying `token`.
        func invite(_ id: CallID, token: UUID?) {
            intents.apply(.callState(callID: id, accountID: account, state: .incoming, direction: .incoming,
                                     remoteURI: "\"Alice\" <sip:603@gw>", sipStatus: 0, reason: "", pushToken: token))
        }
    }

    private func payload(_ token: UUID?) -> PushPayload {
        PushPayload(callToken: token, callerName: "Alice", callerNumber: "603", sentAt: Date())
    }

    private func settle(_ h: PushHarness) async {
        for _ in 0..<5 { await h.sync() }
    }

    func testPushIsReportedSynchronouslyWithTheTokenAsUUID() async {
        let h = PushHarness()
        let woke = Flag(), completed = Flag()
        h.coordinator.onPushNeedsEngine = { woke.n += 1 }
        h.coordinator.handlePush(payload(tokenA)) { completed.n += 1 }
        XCTAssertEqual(h.provider.pushReports.map(\.uuid), [tokenA], "reported before handlePush returned")
        XCTAssertEqual(h.provider.pushReports.first?.update.callerName, "Alice")
        XCTAssertEqual(h.provider.pushReports.first?.update.handle.value, "603")
        XCTAssertEqual(woke.n, 1, "engine start / re-registration requested")
        XCTAssertEqual(h.timers.pending.first?.0, PushCallMachine.inviteBudget)
        await settle(h)
        XCTAssertEqual(completed.n, 1, "PushKit's completion runs once CallKit answered")
    }

    func testPushThenInviteBindsWithoutASecondReport() async {
        let h = PushHarness()
        h.coordinator.handlePush(payload(tokenA)) {}
        await settle(h)
        let id = CallID(rawValue: 1)
        h.invite(id, token: tokenA)
        await settle(h)
        XCTAssertEqual(h.coordinator.uuid(for: id), tokenA, "the core call is the push's CallKit call")
        XCTAssertFalse(h.provider.reports.contains { $0.hasPrefix("incoming") }, "no second report")
        XCTAssertFalse(h.intents.log.contains("answer 1"), "rings until the user answers")
        // Answering now goes the ordinary way.
        _ = await h.coordinator.answer(id)
        await settle(h)
        XCTAssertTrue(h.intents.log.contains("answer 1"))
        h.timers.fireAll()
        await settle(h)
        XCTAssertTrue(h.provider.ended.isEmpty, "a bound call is never ended by the push timeout")
    }

    func testInviteThenPushUsesTheTokenAndTreatsAlreadyExistsAsSuccess() async {
        let h = PushHarness()
        let id = CallID(rawValue: 1)
        h.invite(id, token: tokenA)
        await settle(h)
        XCTAssertEqual(h.coordinator.uuid(for: id), tokenA, "INVITE first: reported with the token as CallKit UUID")
        XCTAssertEqual(h.provider.reports.filter { $0.hasPrefix("incoming") }.count, 1)
        h.provider.pushError = .callUUIDAlreadyExists
        let completed = Flag()
        h.coordinator.handlePush(payload(tokenA)) { completed.n += 1 }
        XCTAssertEqual(h.provider.pushReports.map(\.uuid), [tokenA], "the duplicate push is still reported (Apple's rule)")
        await settle(h)
        XCTAssertEqual(completed.n, 1)
        XCTAssertEqual(h.coordinator.uuid(for: id), tokenA, "nothing changed")
        XCTAssertTrue(h.provider.ended.isEmpty)
        XCTAssertFalse(h.intents.log.contains { $0.hasPrefix("hangUp") || $0.hasPrefix("reject") })
    }

    func testPushWithoutInviteEndsAfterTheBudget() async {
        let h = PushHarness()
        h.coordinator.handlePush(payload(tokenA)) {}
        await settle(h)
        h.timers.fireAll()
        await settle(h)
        XCTAssertEqual(h.provider.ended.map(\.0), [tokenA])
        XCTAssertEqual(h.provider.ended.first?.1, .unanswered)
        XCTAssertTrue(h.coordinator.push.diagnostics.lastFailure?.contains("no INVITE") == true)
        XCTAssertEqual(h.coordinator.knownCallCount, 0)
    }

    func testAnswerBeforeInviteIsFulfilledAndAppliedWhenTheInviteArrives() async {
        let h = PushHarness()
        h.coordinator.handlePush(payload(tokenA)) {}
        await settle(h)
        h.controller.perform(.answer(uuid: tokenA))   // the user answers on the lock screen
        await settle(h)
        XCTAssertEqual(h.controller.responses.last?.1, true, "fulfilled at once: the gateway keeps the caller ringing")
        XCTAssertTrue(h.audio.log.contains("prepare"))
        XCTAssertFalse(h.intents.log.contains { $0.hasPrefix("answer") })
        let id = CallID(rawValue: 1)
        h.invite(id, token: tokenA)
        await settle(h)
        XCTAssertTrue(h.intents.log.contains("answer 1"), "the remembered answer is applied")
        XCTAssertEqual(h.coordinator.uuid(for: id), tokenA)
    }

    func testDeclineBeforeInviteRejectsTheInvite() async {
        let h = PushHarness()
        h.coordinator.handlePush(payload(tokenA)) {}
        await settle(h)
        h.controller.perform(.end(uuid: tokenA))
        await settle(h)
        XCTAssertEqual(h.controller.responses.last?.1, true)
        let id = CallID(rawValue: 1)
        h.invite(id, token: tokenA)
        await settle(h)
        XCTAssertTrue(h.intents.log.contains("hangUp 1"), "the INVITE is rejected when it arrives")
        XCTAssertFalse(h.provider.reports.contains { $0.hasPrefix("incoming") }, "never shown again")
        XCTAssertNil(h.coordinator.uuid(for: id))
    }

    func testTwoOverlappingPushes() async {
        let h = PushHarness()
        h.coordinator.handlePush(payload(tokenA)) {}
        h.coordinator.handlePush(payload(tokenB)) {}
        await settle(h)
        XCTAssertEqual(h.provider.pushReports.map(\.uuid), [tokenA, tokenB])
        h.invite(CallID(rawValue: 2), token: tokenB)
        h.invite(CallID(rawValue: 1), token: tokenA)
        await settle(h)
        XCTAssertEqual(h.coordinator.uuid(for: CallID(rawValue: 1)), tokenA)
        XCTAssertEqual(h.coordinator.uuid(for: CallID(rawValue: 2)), tokenB)
    }

    func testMalformedPushReportsAnUnknownCallerAndEndsItAsFailed() async {
        let h = PushHarness()
        let woke = Flag()
        h.coordinator.onPushNeedsEngine = { woke.n += 1 }
        h.coordinator.handlePush(PushPayload(callToken: nil, callerName: "x")) {}
        XCTAssertEqual(h.provider.pushReports.count, 1, "one report per push, no exception")
        XCTAssertEqual(h.provider.pushReports.first?.update.callerName ?? h.provider.pushReports.first?.update.handle.value,
                       "Unknown caller")
        XCTAssertEqual(woke.n, 0)
        XCTAssertEqual(h.timers.pending.first?.0, PushCallMachine.malformedEndDelay)
        await settle(h)
        h.timers.fireAll()
        await settle(h)
        XCTAssertEqual(h.provider.ended.first?.1, .failed)
    }

    func testPushForACallThatAlreadyEndedIsReportedThenEnded() async {
        let h = PushHarness()
        let id = CallID(rawValue: 1)
        h.invite(id, token: tokenA)
        await settle(h)
        h.intents.state(id, .ended, .incoming, status: 487)
        await settle(h)
        h.provider.ended.removeAll()
        h.coordinator.handlePush(payload(tokenA)) {}
        XCTAssertEqual(h.provider.pushReports.map(\.uuid), [tokenA])
        await settle(h)
        XCTAssertEqual(h.provider.ended.map(\.0), [tokenA], "ended right after CallKit took the report")
        XCTAssertEqual(h.provider.ended.first?.1, .remoteEnded)
    }

    func testCallKitRefusingThePushCallRejectsTheInvite() async {
        let h = PushHarness()
        h.provider.pushError = .filteredByDoNotDisturb
        h.coordinator.handlePush(payload(tokenA)) {}
        await settle(h)
        XCTAssertEqual(h.coordinator.knownCallCount, 0)
        h.invite(CallID(rawValue: 1), token: tokenA)
        await settle(h)
        XCTAssertTrue(h.intents.log.contains("hangUp 1"))
    }

    func testInviteWithoutTokenStillReportsAsBefore() async {
        let h = PushHarness()
        h.invite(CallID(rawValue: 1), token: nil)
        await settle(h)
        XCTAssertEqual(h.provider.reports.filter { $0.hasPrefix("incoming") }.count, 1)
        XCTAssertNotNil(h.coordinator.uuid(for: CallID(rawValue: 1)))
        XCTAssertNotEqual(h.coordinator.uuid(for: CallID(rawValue: 1)), tokenA)
    }
}

/// The engine configuration with iOS system trust plus optional gateway CA certificate and the CA file handling.
final class BackgroundCallsEngineTests: XCTestCase {
    func testTLSUsesSystemTrustWithOptionalGatewayCA() {
        let systemOnly = IOSEngineSetup.configuration(nullAudio: true, databasePath: nil)
        XCTAssertTrue(systemOnly.enableTLS)
        XCTAssertEqual(systemOnly.tlsTrustMode, .system)
        XCTAssertNil(systemOnly.tlsCAFile)
        XCTAssertFalse(systemOnly.tlsInsecureSkipVerify)

        let withGatewayCA = IOSEngineSetup.configuration(nullAudio: true, databasePath: nil, trustFile: "/tmp/gw-ca.pem")
        XCTAssertTrue(withGatewayCA.enableTLS)
        XCTAssertEqual(withGatewayCA.tlsTrustMode, .system, "the gateway CA is added alongside iOS system roots")
        XCTAssertEqual(withGatewayCA.tlsCAFile, "/tmp/gw-ca.pem")
        XCTAssertFalse(withGatewayCA.tlsInsecureSkipVerify)
    }

    func testCAFileInstallKeepsOnlyCertificatesAndRejectsGarbage() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("pushca-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: dir) }
        let file = GatewayCAFile(path: dir.appendingPathComponent("gateway-ca.pem").path)
        XCTAssertFalse(file.exists)
        XCTAssertThrowsError(try file.install(Data("not a cert".utf8)))
        XCTAssertFalse(file.exists)
        let der = Data([0x30, 0x82, 0x01, 0x00] + Array(repeating: 0x41, count: 120))
        let pem = "-----BEGIN RSA PRIVATE KEY-----\nAAAA\n-----END RSA PRIVATE KEY-----\n-----BEGIN CERTIFICATE-----\n\(der.base64EncodedString())\n-----END CERTIFICATE-----\n"
        try file.install(Data(pem.utf8))
        XCTAssertTrue(file.exists)
        let stored = try String(contentsOfFile: file.path, encoding: .utf8)
        XCTAssertTrue(stored.contains("BEGIN CERTIFICATE"))
        XCTAssertFalse(stored.contains("PRIVATE KEY"))
        let perms = try FileManager.default.attributesOfItem(atPath: file.path)[.posixPermissions] as? Int
        XCTAssertEqual(perms, 0o600)
        file.remove()
        XCTAssertFalse(file.exists)
    }

    func testRealCoreStartsWithSystemTrustWithoutCAFile() throws {
        // Fresh iOS launch without a gateway CA file must start with TLS available via native SecTrust.
        let box = EngineClientBox()
        let factory = IOSEngineSetup.factory(IOSEngineSetup.configuration(nullAudio: true, databasePath: nil), box: box)
        let client = try factory()
        defer { client.shutdown() }
        XCTAssertEqual(client.tlsStatus, .available)
    }

    func testRealCoreAcceptsTheConfigurationWithAPEMFile() throws {
        // The engine must start with TLS using iOS system trust plus an optional gateway CA file: the throwaway test anchor of the core tests.
        let anchor = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("core/tests/tls/test-anchor.pem")
        guard FileManager.default.fileExists(atPath: anchor.path) else { throw XCTSkip("test anchor not reachable from the simulator") }
        let box = EngineClientBox()
        let factory = IOSEngineSetup.factory(IOSEngineSetup.configuration(nullAudio: true, databasePath: nil, trustFile: anchor.path), box: box)
        let client = try factory()
        defer { client.shutdown() }
        XCTAssertEqual(client.tlsStatus, .available)
    }

    func testUnusableCAFileStartsWithoutTLSAndSaysWhy() throws {
        let box = EngineClientBox()
        let factory = IOSEngineSetup.factory(IOSEngineSetup.configuration(nullAudio: true, databasePath: nil,
                                                                         trustFile: "/nonexistent/gateway-ca.pem"), box: box)
        let client = try factory()
        defer { client.shutdown() }
        guard case .unavailable(let reason) = client.tlsStatus else { return XCTFail("\(client.tlsStatus)") }
        XCTAssertTrue(reason.contains("gateway CA certificate"))
    }
}

/// The push section of Settings > Diagnostics.
final class PushDiagnosticsTests: XCTestCase {
    func testPushLinesShowOnlyTheTokenSuffixAndTheDelay() {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        var d = PushDiagnostics()
        d.pushCount = 2
        d.lastPushAt = now.addingTimeInterval(-5)
        d.lastCallTokenSuffix = "f90ae7"
        d.lastPushToInviteDelay = 3.21
        d.lastFailure = "no INVITE within 12 s of the push\u{1b}[31m"
        let lines = DiagnosticsReport.pushLines(enabled: true, tokenPresent: true, diagnostics: d, now: now)
        XCTAssertEqual(lines[0], "Background calls: on")
        XCTAssertEqual(lines[1], "Push token: present")
        XCTAssertEqual(lines[2], "Last push: 5 s ago (2 this launch)")
        XCTAssertEqual(lines[3], "Last call token: ...f90ae7")
        XCTAssertEqual(lines[4], "Push to INVITE: 3.21 s")
        XCTAssertTrue(lines[5].hasPrefix("Last push failure: no INVITE within 12 s"))
        XCTAssertFalse(lines[5].unicodeScalars.contains { $0.value == 0x1b })
        let none = DiagnosticsReport.pushLines(enabled: false, tokenPresent: false, diagnostics: PushDiagnostics(), now: now)
        XCTAssertEqual(none, ["Background calls: off", "Push token: none", "Last push: none this launch", "Push to INVITE: -",
                              "Last push failure: none"])
        let report = DiagnosticsReport.make(app: "1", system: "iOS", engine: "running", logLevel: "Info", network: nil,
                                            accounts: [], push: lines, log: [])
        XCTAssertTrue(report.contains("Push:\n  Background calls: on"))
    }
}
