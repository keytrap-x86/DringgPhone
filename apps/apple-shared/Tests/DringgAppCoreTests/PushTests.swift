@testable import DringgKit
import XCTest
@testable import DringgAppCore

// PUSH-002: every rule of the push <-> INVITE state machine, the payload parsing, the Background calls settings and the
// store's push parameters.

private let t0 = Date(timeIntervalSince1970: 1_800_000_000)
private let tokenA = UUID(uuidString: "7C9E6679-7425-40DE-944B-E07FC1F90AE7")!
private let tokenB = UUID(uuidString: "11111111-2222-4333-8444-555555555555")!

private func push(_ token: UUID?, name: String = "Alice", number: String = "603") -> PushPayload {
    PushPayload(callToken: token, callerName: name, callerNumber: number, sentAt: t0)
}

final class PushCallMachineTests: XCTestCase {
    private let generated = UUID(uuidString: "99999999-9999-4999-8999-999999999999")!
    private func machine() -> PushCallMachine { let g = generated; return PushCallMachine(makeUUID: { g }) }
    private let c1 = CallID(rawValue: 1), c2 = CallID(rawValue: 2)

    func testPushThenInviteBindsWithoutASecondReport() {
        var m = machine()
        let cmds = m.pushReceived(push(tokenA), now: t0)
        XCTAssertEqual(cmds.first, .reportPushCall(uuid: tokenA, callerName: "Alice", handle: "603", duplicate: false),
                       "the CallKit report is the very first command")
        XCTAssertTrue(cmds.contains(.startEngineAndRegister))
        XCTAssertTrue(cmds.contains(.scheduleTimeout(uuid: tokenA, after: PushCallMachine.inviteBudget)))
        XCTAssertTrue(m.isAwaitingInvite(tokenA))
        let inv = m.incomingCall(c1, token: tokenA, now: t0.addingTimeInterval(2.5))
        XCTAssertEqual(inv.first, .bind(call: c1, uuid: tokenA))
        XCTAssertFalse(inv.contains { if case .reportInvite = $0 { return true }; return false }, "no second report")
        XCTAssertFalse(inv.contains(.answer(call: c1)), "not answered yet: keeps ringing")
        XCTAssertEqual(m.diagnostics.lastPushToInviteDelay ?? 0, 2.5, accuracy: 0.001)
        XCTAssertFalse(m.isAwaitingInvite(tokenA))
        XCTAssertEqual(m.timeoutFired(tokenA, now: t0.addingTimeInterval(12)), [], "a bound call is never ended by the timeout")
    }

    func testInviteThenPushReportsWithTheTokenAndTheLaterPushIsADuplicate() {
        var m = machine()
        XCTAssertEqual(m.incomingCall(c1, token: tokenA, now: t0), [.reportInvite(call: c1, uuid: tokenA)])
        let cmds = m.pushReceived(push(tokenA), now: t0.addingTimeInterval(0.3))
        XCTAssertEqual(cmds.first, .reportPushCall(uuid: tokenA, callerName: "Alice", handle: "603", duplicate: true),
                       "still reported (Apple: one report per push), as a duplicate")
        XCTAssertFalse(cmds.contains(.startEngineAndRegister))
        XCTAssertFalse(cmds.contains { if case .scheduleTimeout = $0 { return true }; return false }, "no timeout for a live call")
        XCTAssertFalse(cmds.contains { if case .endCallKitCall = $0 { return true }; return false })
    }

    func testInviteWithoutTokenIsReportedWithAGeneratedUUID() {
        var m = machine()
        XCTAssertEqual(m.incomingCall(c1, token: nil, now: t0), [.reportInvite(call: c1, uuid: nil)])
    }

    func testPushOnlyTimesOutAsUnansweredAndRecordsTheReason() {
        var m = machine()
        _ = m.pushReceived(push(tokenA), now: t0)
        let cmds = m.timeoutFired(tokenA, now: t0.addingTimeInterval(PushCallMachine.inviteBudget))
        XCTAssertEqual(cmds.first, .endCallKitCall(uuid: tokenA, reason: .unanswered))
        XCTAssertTrue(m.diagnostics.lastFailure?.contains("no INVITE within 12 s") == true)
        XCTAssertFalse(m.isAwaitingInvite(tokenA))
        // The INVITE arriving after all (the gateway still rang): reported as a call of its own, never with the dead UUID.
        XCTAssertEqual(m.incomingCall(c1, token: tokenA, now: t0.addingTimeInterval(13)), [.reportInvite(call: c1, uuid: nil)])
    }

    func testAnswerBeforeInviteIsRememberedAndAppliedWhenItArrives() {
        var m = machine()
        _ = m.pushReceived(push(tokenA), now: t0)
        XCTAssertTrue(m.userAnswered(tokenA), "owned by the machine: the CallKit answer is fulfilled at once")
        let inv = m.incomingCall(c1, token: tokenA, now: t0.addingTimeInterval(3))
        XCTAssertEqual(Array(inv.prefix(2)), [.bind(call: c1, uuid: tokenA), .answer(call: c1)])
    }

    func testAnsweredButNoInviteEndsAsFailed() {
        var m = machine()
        _ = m.pushReceived(push(tokenA), now: t0)
        _ = m.userAnswered(tokenA)
        XCTAssertEqual(m.timeoutFired(tokenA, now: t0.addingTimeInterval(12)).first, .endCallKitCall(uuid: tokenA, reason: .failed))
    }

    func testDeclineBeforeInviteRejectsTheInviteWhenItArrives() {
        var m = machine()
        _ = m.pushReceived(push(tokenA), now: t0)
        XCTAssertTrue(m.userEnded(tokenA))
        let inv = m.incomingCall(c1, token: tokenA, now: t0.addingTimeInterval(4))
        XCTAssertEqual(inv.first, .reject(call: c1))
        XCTAssertFalse(inv.contains { if case .reportInvite = $0 { return true }; return false }, "never shown again")
        XCTAssertEqual(m.timeoutFired(tokenA, now: t0.addingTimeInterval(12)), [], "nothing left to end")
    }

    func testDeclineBeforeInviteAndNoInviteEndsSilently() {
        var m = machine()
        _ = m.pushReceived(push(tokenA), now: t0)
        _ = m.userEnded(tokenA)
        XCTAssertEqual(m.timeoutFired(tokenA, now: t0.addingTimeInterval(12)), [], "CallKit already ended it")
    }

    func testTwoOverlappingPushesAreIndependent() {
        var m = machine()
        XCTAssertEqual(m.pushReceived(push(tokenA), now: t0).first,
                       .reportPushCall(uuid: tokenA, callerName: "Alice", handle: "603", duplicate: false))
        XCTAssertEqual(m.pushReceived(push(tokenB, name: "", number: "604"), now: t0.addingTimeInterval(1)).first,
                       .reportPushCall(uuid: tokenB, callerName: "604", handle: "604", duplicate: false))
        _ = m.userAnswered(tokenB)
        XCTAssertEqual(m.incomingCall(c2, token: tokenB, now: t0.addingTimeInterval(2)).prefix(2),
                       [.bind(call: c2, uuid: tokenB), .answer(call: c2)])
        let a = m.incomingCall(c1, token: tokenA, now: t0.addingTimeInterval(3))
        XCTAssertEqual(a.first, .bind(call: c1, uuid: tokenA))
        XCTAssertFalse(a.contains(.answer(call: c1)), "B's answer does not leak to A")
    }

    func testDuplicatePushForTheSameTokenIsReportedAgainButChangesNothing() {
        var m = machine()
        _ = m.pushReceived(push(tokenA), now: t0)
        _ = m.userAnswered(tokenA)
        let dup = m.pushReceived(push(tokenA), now: t0.addingTimeInterval(0.5))
        XCTAssertEqual(dup.first, .reportPushCall(uuid: tokenA, callerName: "Alice", handle: "603", duplicate: true))
        XCTAssertFalse(dup.contains { if case .scheduleTimeout = $0 { return true }; return false })
        XCTAssertEqual(m.diagnostics.pushCount, 2)
        XCTAssertEqual(m.incomingCall(c1, token: tokenA, now: t0.addingTimeInterval(1)).prefix(2),
                       [.bind(call: c1, uuid: tokenA), .answer(call: c1)], "the remembered answer survives the duplicate")
    }

    func testMalformedPayloadStillReportsACallAndEndsItAsFailed() {
        var m = machine()
        let cmds = m.pushReceived(push(nil, name: "Mallory"), now: t0)
        XCTAssertEqual(cmds.first, .reportPushCall(uuid: generated, callerName: "Unknown caller", handle: "", duplicate: false))
        XCTAssertTrue(cmds.contains(.scheduleTimeout(uuid: generated, after: PushCallMachine.malformedEndDelay)))
        XCTAssertFalse(cmds.contains(.startEngineAndRegister), "no INVITE can be matched to it")
        XCTAssertEqual(m.timeoutFired(generated, now: t0.addingTimeInterval(1)), [.endCallKitCall(uuid: generated, reason: .failed)])
        XCTAssertEqual(m.diagnostics.lastFailure, "push without a valid call token")
        XCTAssertEqual(m.diagnostics.lastCallTokenSuffix, "")
    }

    func testPushForACallThatAlreadyEndedIsReportedAndEndedAtOnce() {
        var m = machine()
        _ = m.incomingCall(c1, token: tokenA, now: t0)
        m.callEnded(c1)
        let cmds = m.pushReceived(push(tokenA), now: t0.addingTimeInterval(5))
        XCTAssertEqual(Array(cmds.prefix(2)), [.reportPushCall(uuid: tokenA, callerName: "Alice", handle: "603", duplicate: true),
                                               .endCallKitCall(uuid: tokenA, reason: .remoteEnded)])
        // Also for a push-first call that ended.
        _ = m.pushReceived(push(tokenB), now: t0)
        _ = m.incomingCall(c2, token: tokenB, now: t0.addingTimeInterval(1))
        m.callEnded(c2)
        XCTAssertEqual(m.pushReceived(push(tokenB), now: t0.addingTimeInterval(9)).dropFirst().first,
                       .endCallKitCall(uuid: tokenB, reason: .remoteEnded))
    }

    func testCallKitRefusingThePushCallRejectsItsInvite() {
        var m = machine()
        _ = m.pushReceived(push(tokenA), now: t0)
        _ = m.pushReportFailed(tokenA, reason: "filteredByDoNotDisturb")
        XCTAssertEqual(m.incomingCall(c1, token: tokenA, now: t0.addingTimeInterval(2)).first, .reject(call: c1))
        XCTAssertTrue(m.diagnostics.lastFailure?.contains("refused") == true)
    }

    func testBoundCallIsNotOwnedForAnswerOrEnd() {
        var m = machine()
        _ = m.pushReceived(push(tokenA), now: t0)
        _ = m.incomingCall(c1, token: tokenA, now: t0)
        XCTAssertFalse(m.userAnswered(tokenA), "the core call exists: the ordinary CallKit path answers it")
        XCTAssertFalse(m.userEnded(tokenA))
        XCTAssertFalse(m.userAnswered(tokenB), "unknown UUIDs are not the machine's")
    }

    func testDiagnosticsRecordLastPush() {
        var m = machine()
        _ = m.pushReceived(push(tokenA), now: t0)
        XCTAssertEqual(m.diagnostics.lastPushAt, t0)
        XCTAssertEqual(m.diagnostics.lastCallTokenSuffix, "f90ae7")
        XCTAssertEqual(m.diagnostics.pushCount, 1)
    }

    func testResetForgetsPendingCallsAndTreatsLatePushesAsEnded() {
        var m = machine()
        _ = m.pushReceived(push(tokenA), now: t0)
        m.reset()
        XCTAssertFalse(m.isAwaitingInvite(tokenA))
        XCTAssertTrue(m.pushReceived(push(tokenA), now: t0).contains(.endCallKitCall(uuid: tokenA, reason: .remoteEnded)))
    }
}

final class PushPayloadTests: XCTestCase {
    func testParsesTheGatewayPayload() {
        let p = PushPayload.parse(["caller_name": "Test Callback", "caller_number": "603",
                                   "call_token": "7c9e6679-7425-40de-944b-e07fc1f90ae7", "ts": 1_800_000_000])
        XCTAssertEqual(p.callToken, tokenA)
        XCTAssertEqual(p.callerName, "Test Callback")
        XCTAssertEqual(p.callerNumber, "603")
        XCTAssertEqual(p.sentAt, t0)
        XCTAssertEqual(p.displayName, "Test Callback")
    }

    func testMalformedTokensAreNil() {
        for bad: Any in ["", "not-a-uuid", "7c9e6679742540de944be07fc1f90ae7", "{7c9e6679-7425-40de-944b-e07fc1f90ae7}", 42] {
            XCTAssertNil(PushPayload.parse(["call_token": bad]).callToken, "\(bad)")
        }
        XCTAssertNil(PushPayload.parse([:]).callToken)
        XCTAssertEqual(PushPayload.parse([:]).displayName, "Unknown caller")
    }

    func testCallerFieldsAreSanitised() {
        let p = PushPayload.parse(["caller_name": "Eve\u{0}\u{1b}[31m\nX", "caller_number": String(repeating: "9", count: 500)])
        XCTAssertFalse(p.callerName.unicodeScalars.contains { $0.value < 0x20 })
        XCTAssertLessThanOrEqual(p.callerNumber.count, 101)
        XCTAssertEqual(PushPayload.parse(["caller_number": "604"]).displayName, "604")
    }
}

final class BackgroundCallsSettingsTests: XCTestCase {
    func testGatewayAccountIsAnOrdinaryTLSAccountWithMandatorySRTP() {
        let id = UUID()
        let s = GatewaySettings(enabled: true, host: "gw.example", port: 15061, username: "iphone", accountID: id)
        XCTAssertNil(s.problem)
        let a = s.account()
        XCTAssertEqual(a.id, id, "the Keychain password and the saved row share the gateway account id")
        XCTAssertEqual(a.transport, .tls)
        XCTAssertEqual(a.srtp, .mandatory)
        XCTAssertFalse(a.srtpAllowInsecureSignaling)
        XCTAssertEqual(a.domain, "gw.example:15061")
        XCTAssertEqual(a.username, "iphone")
        XCTAssertTrue(a.enabled)
        XCTAssertFalse(GatewaySettings(enabled: false, host: "h", username: "u").account().enabled)
    }

    func testIPv6AddressIsBracketed() {
        XCTAssertEqual(GatewaySettings(host: "2001:db8::5", port: 5061, username: "u").domain, "[2001:db8::5]:5061")
        XCTAssertEqual(GatewaySettings(host: "192.0.2.5", port: 5061, username: "u").domain, "192.0.2.5:5061")
    }

    func testProblems() {
        XCTAssertNotNil(GatewaySettings(host: "", username: "u").problem)
        XCTAssertNotNil(GatewaySettings(host: "gw example", username: "u").problem)
        XCTAssertNotNil(GatewaySettings(host: "gw;x=1", username: "u").problem)
        XCTAssertNotNil(GatewaySettings(host: "gw", port: 0, username: "u").problem)
        XCTAssertNotNil(GatewaySettings(host: "gw", username: "").problem)
        XCTAssertNotNil(GatewaySettings(host: "gw", username: "a@b").problem)
    }

    func testAddressSplitting() {
        XCTAssertEqual(GatewaySettings.split(address: "gw.example")?.port, 5061)
        XCTAssertEqual(GatewaySettings.split(address: "gw.example:15061")?.port, 15061)
        XCTAssertEqual(GatewaySettings.split(address: "gw.example:15061")?.host, "gw.example")
        XCTAssertEqual(GatewaySettings.split(address: "[2001:db8::5]:7000")?.host, "2001:db8::5")
        XCTAssertEqual(GatewaySettings.split(address: "[2001:db8::5]:7000")?.port, 7000)
        XCTAssertEqual(GatewaySettings.split(address: "2001:db8::5")?.host, "2001:db8::5")
        XCTAssertNil(GatewaySettings.split(address: "gw:0"))
        XCTAssertNil(GatewaySettings.split(address: "gw:99999"))
        XCTAssertNil(GatewaySettings.split(address: ""))
    }

    func testSettingsPersistWithoutSecrets() throws {
        let defaults = try XCTUnwrap(UserDefaults(suiteName: "push-tests-\(UUID().uuidString)"))
        let store = UserDefaultsGatewaySettingsStore(defaults: defaults)
        XCTAssertNil(store.load())
        let s = GatewaySettings(enabled: true, host: "gw", port: 15061, username: "iphone")
        store.save(s)
        XCTAssertEqual(store.load(), s)
        let raw = defaults.dictionaryRepresentation().values.compactMap { $0 as? Data }.map { String(decoding: $0, as: UTF8.self) }
        XCTAssertFalse(raw.contains { $0.lowercased().contains("password") })
    }

    func testTeamIDFromAppIdentifierPrefix() {
        XCTAssertEqual(VoIPPushIdentity.teamID(appIdentifierPrefix: "ABCDE12345."), "ABCDE12345")
        XCTAssertEqual(VoIPPushIdentity.teamID(appIdentifierPrefix: "ABCDE12345"), "ABCDE12345")
        XCTAssertNil(VoIPPushIdentity.teamID(appIdentifierPrefix: nil))
        XCTAssertNil(VoIPPushIdentity.teamID(appIdentifierPrefix: ""))
        XCTAssertNil(VoIPPushIdentity.teamID(appIdentifierPrefix: "$(AppIdentifierPrefix)"))
        XCTAssertNil(VoIPPushIdentity.teamID(appIdentifierPrefix: "abcde12345."))
        XCTAssertNil(VoIPPushIdentity.teamID(appIdentifierPrefix: "ABC."))
    }

    func testPushParametersNeedTokenTeamAndBundle() {
        let tok = Data([0xde, 0xad, 0x00, 0x01])
        XCTAssertEqual(VoIPPushIdentity.hex(tok), "dead0001")
        let p = VoIPPushIdentity.parameters(token: tok, teamID: "ABCDE12345", bundleID: "org.dringg.phone.ios")
        XCTAssertEqual(p, PushParameters(provider: "apns", param: "ABCDE12345.org.dringg.phone.ios.voip", prid: "dead0001"))
        XCTAssertNil(VoIPPushIdentity.parameters(token: nil, teamID: "ABCDE12345", bundleID: "b"))
        XCTAssertNil(VoIPPushIdentity.parameters(token: Data(), teamID: "ABCDE12345", bundleID: "b"))
        XCTAssertNil(VoIPPushIdentity.parameters(token: tok, teamID: nil, bundleID: "b"))
        XCTAssertNil(VoIPPushIdentity.parameters(token: tok, teamID: "ABCDE12345", bundleID: nil))
    }

    // A tiny self-signed-shaped DER blob (an ASN.1 SEQUENCE); the content is not parsed beyond that.
    private let der = Data([0x30, 0x82, 0x01, 0x00] + Array(repeating: 0x41, count: 120))

    func testCertificateImportFromPEMKeepsOnlyCertificateBlocks() throws {
        let b64 = der.base64EncodedString()
        let input = "junk\n-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n-----BEGIN CERTIFICATE-----\n\(b64)\n-----END CERTIFICATE-----\n"
        let pem = try GatewayCertificate.normalizedPEM(Data(input.utf8)).get()
        XCTAssertTrue(pem.hasPrefix("-----BEGIN CERTIFICATE-----\n"))
        XCTAssertFalse(pem.contains("PRIVATE KEY"), "a key pasted along is never stored")
        XCTAssertEqual(pem.components(separatedBy: "BEGIN CERTIFICATE").count, 2)
    }

    func testCertificateImportFromDERConvertsToPEM() throws {
        let pem = try GatewayCertificate.normalizedPEM(der).get()
        XCTAssertTrue(pem.contains("BEGIN CERTIFICATE"))
        XCTAssertTrue(pem.split(separator: "\n").allSatisfy { $0.count <= 64 })
    }

    func testCertificateImportRejectsOtherData() {
        XCTAssertEqual(GatewayCertificate.normalizedPEM(Data()), .failure(.empty))
        XCTAssertEqual(GatewayCertificate.normalizedPEM(Data("hello".utf8)), .failure(.notACertificate))
        XCTAssertEqual(GatewayCertificate.normalizedPEM(Data("-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----".utf8)),
                       .failure(.notACertificate))
        XCTAssertEqual(GatewayCertificate.normalizedPEM(Data(repeating: 0x30, count: 300 * 1024)), .failure(.tooLarge))
    }

    func testStatusLines() {
        var d = PushDiagnostics()
        d.lastPushAt = t0.addingTimeInterval(-90)
        d.lastPushToInviteDelay = 2.345
        let s = BackgroundCallsStatus(pushTokenPresent: true, teamIDAvailable: true, registration: .registered,
                                      engineTLSAvailable: true, caInstalled: true, diagnostics: d)
        let rows = Dictionary(uniqueKeysWithValues: s.lines(now: t0))
        XCTAssertEqual(rows["Push token"], "Yes")
        XCTAssertEqual(rows["Gateway registration"], "Registered")
        XCTAssertEqual(rows["Last push received"], "1 min ago")
        XCTAssertEqual(rows["Last push to INVITE"], "2.35 s")
        let none = BackgroundCallsStatus(pushTokenPresent: false, teamIDAvailable: false, registration: .failed,
                                         registrationReason: "403 Forbidden", engineTLSAvailable: false, caInstalled: true,
                                         diagnostics: PushDiagnostics())
        let r2 = Dictionary(uniqueKeysWithValues: none.lines(now: t0))
        XCTAssertEqual(r2["Push token"], "No")
        XCTAssertEqual(r2["Gateway registration"], "Failed: 403 Forbidden")
        XCTAssertEqual(r2["Last push received"], "Never")
        XCTAssertNotNil(r2["Team ID"])
        XCTAssertNotNil(r2["TLS"], "a CA installed but not in the running engine asks for a restart")
    }
}

final class PushTokenReducerTests: XCTestCase {
    func testReducerKeepsThePushTokenOfAnIncomingCall() {
        let id = CallID(rawValue: 5), acc = AccountID(rawValue: 1)
        var s = reduce(AppState(), .callState(callID: id, accountID: acc, state: .incoming, direction: .incoming, remoteURI: "sip:a@b",
                                               sipStatus: 0, reason: "", pushToken: tokenA), now: t0)
        XCTAssertEqual(s.calls[id]?.pushToken, tokenA)
        s = reduce(s, .callState(callID: id, accountID: acc, state: .active, direction: .incoming, remoteURI: "", sipStatus: 200,
                                 reason: ""), now: t0)
        XCTAssertEqual(s.calls[id]?.pushToken, tokenA, "an event without the token does not erase it")
    }
}

@MainActor
final class StorePushParameterTests: XCTestCase {
    func testPushParametersAreAttachedAndChangingThemReAddsTheLiveAccount() async throws {
        let fake = FakeEngine(); fake.autoIncrement = true
        let secrets = InMemorySecretStore()
        let store = AppStore(factory: { fake }, secrets: secrets)
        await store.start()
        let gw = GatewaySettings(enabled: true, host: "gw", port: 15061, username: "iphone")
        let p1 = PushParameters(provider: "apns", param: "ABCDE12345.b.voip", prid: "aa")
        await store.setPushParameters(p1, for: gw.accountID)   // before the account exists: remembered only
        let e1 = await store.saveAccount(gw.account(), password: "pw")
        XCTAssertNil(e1)
        XCTAssertEqual(fake.addedConfigs.last?.push, p1)
        XCTAssertEqual(fake.addedConfigs.last?.transport, .tls)
        XCTAssertEqual(fake.addedConfigs.last?.srtp, .mandatory)
        let before = fake.addedConfigs.count
        let p2 = PushParameters(provider: "apns", param: "ABCDE12345.b.voip", prid: "bb")
        let e2 = await store.setPushParameters(p2, for: gw.accountID)
        XCTAssertNil(e2)
        XCTAssertEqual(fake.addedConfigs.count, before + 1, "re-added so the next REGISTER carries the new token")
        XCTAssertEqual(fake.addedConfigs.last?.push, p2)
        XCTAssertEqual(fake.addedConfigs.last?.password, "pw", "the saved password is re-read from the secret store")
        let e3 = await store.setPushParameters(p2, for: gw.accountID)
        XCTAssertNil(e3)
        XCTAssertEqual(fake.addedConfigs.count, before + 1, "unchanged parameters change nothing")
        let e4 = await store.setPushParameters(nil, for: gw.accountID)
        XCTAssertNil(e4)
        XCTAssertNil(fake.addedConfigs.last?.push, "cleared on invalidation")
        // Other accounts never get them.
        let other = StoredAccount(username: "1003", domain: "pbx")
        let e5 = await store.saveAccount(other, password: nil)
        XCTAssertNil(e5)
        XCTAssertNil(fake.addedConfigs.last?.push)
        await store.shutdown()
    }
}
