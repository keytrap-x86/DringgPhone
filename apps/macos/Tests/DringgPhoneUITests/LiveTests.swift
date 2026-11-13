import DringgKit
import XCTest
@testable import DringgPhoneUI

/// Real engine through `AppStore` against the Asterisk test container (nullAudio).
/// Enabled by DRINGG_IT_SERVER (host, e.g. 127.0.0.1) and DRINGG_IT_PASSWORD_1003
/// (EXT1003_PASSWORD in infrastructure/sip-test-server/test-accounts.env; account 1003 is reserved for the macOS app).
@MainActor
final class LiveTests: XCTestCase {
    func testRegisterCallEcho600ThroughStore() async throws {
        let env = ProcessInfo.processInfo.environment
        guard let server = env["DRINGG_IT_SERVER"], !server.isEmpty else { throw XCTSkip("DRINGG_IT_SERVER not set") }
        guard let password = env["DRINGG_IT_PASSWORD_1003"], !password.isEmpty else { throw XCTSkip("DRINGG_IT_PASSWORD_1003 not set") }

        let store = AppStore(factory: EngineSetup.factory(EngineSetup.configuration(nullAudio: true)))
        await store.start()
        XCTAssertEqual(store.engineStatus, .running)

        var cfg = AccountConfiguration(username: "1003", domain: "\(server):5060")
        cfg.transport = .udp
        // Endpoint 1003 requires SRTP. The core refuses SDES keys over non-TLS signalling unless the
        // account opts in; this opt-in is for this loopback test against a local container ONLY.
        cfg.srtp = .mandatory
        cfg.srtpAllowInsecureSignaling = true
        guard let acc = await store.addAccount(cfg, password: password) else {
            return XCTFail("addAccount failed: \(String(describing: store.lastError))")
        }

        let registered = await waitUntil(10) { store.accounts[acc]?.registration == .registered }
        XCTAssertTrue(registered, "registration: \(String(describing: store.accounts[acc]))")

        guard let call = await store.call(account: acc, to: "600") else {
            return XCTFail("call failed: \(String(describing: store.lastError))")
        }
        let active = await waitUntil(10) {
            let c = store.calls[call]; return c?.state == .active && c?.mediaState == .active
        }
        XCTAssertTrue(active, "call: \(String(describing: store.calls[call]))")
        XCTAssertEqual(store.calls[call]?.srtpActive, true)
        XCTAssertEqual(store.focusedCall?.id, call)
        XCTAssertNotNil(store.calls[call]?.startTime)
        XCTAssertFalse(store.calls[call]?.codec.isEmpty ?? true)

        await store.hangUp(call)
        let ended = await waitUntil(10) { store.calls[call]?.isEnded == true }
        XCTAssertTrue(ended)
        store.dismissCall(call)
        XCTAssertNil(store.calls[call], "dismissed ended call is removed")
        XCTAssertNil(store.lastError)

        await store.shutdown()
    }

    /// Same code paths as the UI: form -> settings -> `saveAccount` (secret store + engine), dial-pad logic
    /// -> `placeCall`, pad keys -> DTMF, card actions -> hold/resume/hang up. Account 1003 only.
    func testUIPathsAddAccountDialDTMFHoldHangUp() async throws {
        let env = ProcessInfo.processInfo.environment
        guard let server = env["DRINGG_IT_SERVER"], !server.isEmpty else { throw XCTSkip("DRINGG_IT_SERVER not set") }
        guard let password = env["DRINGG_IT_PASSWORD_1003"], !password.isEmpty else { throw XCTSkip("DRINGG_IT_PASSWORD_1003 not set") }

        let secrets = InMemorySecretStore()
        let store = AppStore(factory: EngineSetup.factory(EngineSetup.configuration(nullAudio: true)), secrets: secrets)
        await store.start()
        XCTAssertEqual(store.engineStatus, .running)

        var form = AccountForm(tlsAvailable: store.tlsAvailable)
        form.username = "1003"; form.domain = "\(server):5060"; form.password = password
        form.srtp = .mandatory
        XCTAssertFalse(form.canSave, "SRTP without TLS is blocked until the explicit opt-in")
        form.allowInsecureSRTP = true   // loopback test container only
        XCTAssertTrue(form.canSave)
        let settings = form.settings()
        let err = await store.saveAccount(settings, password: form.password)
        XCTAssertNil(err, "saveAccount: \(String(describing: err))")
        XCTAssertEqual(try secrets.password(for: settings.id), password, "password went to the secret store")
        XCTAssertFalse(String(reflecting: store.state).contains(password))
        guard let acc = store.state.profiles.first?.engineID else { return XCTFail("no engine id") }

        let registered = await waitUntil(10) { store.accounts[acc]?.registration == .registered }
        XCTAssertTrue(registered, "registration: \(String(describing: store.accounts[acc]))")

        let pad = DialPadModel(store: store)
        XCTAssertEqual(pad.disabledReason, "Enter a number or address.")
        for k in "600" { await pad.press(k) }
        XCTAssertNil(pad.disabledReason)
        await pad.call()
        XCTAssertNil(pad.error, "dial error: \(String(describing: pad.error))")

        let active = await waitUntil(10) {
            let c = store.focusedCall; return c?.state == .active && c?.mediaState == .active
        }
        XCTAssertTrue(active, "call: \(String(describing: store.focusedCall))")
        guard let call = store.focusedCall else { return XCTFail("no call") }
        XCTAssertTrue(call.srtpActive, "1003 requires SRTP")
        let card = CallCardPresentation.make(call, accountTitle: store.accountTitle(for: call))
        XCTAssertEqual(card.security, .encrypted)
        XCTAssertEqual(card.accountTitle, "1003@\(server):5060")
        XCTAssertNotNil(DialInput.dtmfTarget(call))

        await pad.press("1"); await pad.press("#")   // routed to DTMF, not the field
        XCTAssertEqual(pad.sentTones, "1#"); XCTAssertEqual(pad.text, "")
        XCTAssertNil(store.lastError, "dtmf: \(String(describing: store.lastError))")

        await store.toggleHold(call.id)
        let held = await waitUntil(10) { store.calls[call.id]?.mediaState == .localHold }
        XCTAssertTrue(held, "hold: \(String(describing: store.calls[call.id]))")
        XCTAssertNil(DialInput.dtmfTarget(store.calls[call.id]), "no tones to a held call")
        await store.toggleHold(call.id)
        let resumed = await waitUntil(10) { store.calls[call.id]?.mediaState == .active }
        XCTAssertTrue(resumed, "resume: \(String(describing: store.calls[call.id]))")

        await store.hangUp(call.id)
        let ended = await waitUntil(10) { store.calls[call.id]?.isEnded == true }
        XCTAssertTrue(ended)
        store.dismissCall(call.id)
        XCTAssertNil(store.calls[call.id])
        XCTAssertNil(store.lastError)

        let delErr = await store.deleteAccount(settings.id)
        XCTAssertNil(delErr)
        XCTAssertEqual(secrets.count, 0)
        await store.shutdown()
    }

    // MARK: TLS (system trust) and multi-call, account 1003 at localhost:5061 (the test server's certificate is signed by
    // a private test CA, git-ignored under infrastructure/sip-test-server/certs)

    private func liveEnv() throws -> (server: String, password: String) {
        let env = ProcessInfo.processInfo.environment
        guard let server = env["DRINGG_IT_SERVER"], !server.isEmpty else { throw XCTSkip("DRINGG_IT_SERVER not set") }
        guard let password = env["DRINGG_IT_PASSWORD_1003"], !password.isEmpty else { throw XCTSkip("DRINGG_IT_PASSWORD_1003 not set") }
        return (server, password)
    }

    private func testCAPath() throws -> String {
        if let p = ProcessInfo.processInfo.environment["DRINGG_IT_CA_FILE"], !p.isEmpty { return p }
        // .../apps/macos/Tests/DringgPhoneUITests/LiveTests.swift -> repo root
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<5 { url.deleteLastPathComponent() }
        let ca = url.appendingPathComponent("infrastructure/sip-test-server/certs/ca.crt").path
        guard FileManager.default.fileExists(atPath: ca) else { throw XCTSkip("test CA not found at \(ca) (run infrastructure/sip-test-server/gen-certs.sh)") }
        return ca
    }

    private func tlsAccount(password: String) -> AccountConfiguration {
        var cfg = AccountConfiguration(username: "1003", domain: "localhost:5061")
        cfg.transport = .tls
        cfg.srtp = .mandatory              // 1003 requires SRTP; no insecure opt-in on a TLS account
        cfg.password = password
        return cfg
    }

    /// System trust alone must reject the server: its certificate is signed by a private CA that macOS does not trust.
    func testTLSRegistrationRejectedUnderSystemTrust() async throws {
        let (_, password) = try liveEnv()
        let store = AppStore(factory: EngineSetup.factory(EngineSetup.configuration(nullAudio: true)))
        await store.start()
        XCTAssertEqual(store.engineStatus, .running)
        XCTAssertTrue(store.tlsAvailable, "engine created with TLS and system trust: \(store.tlsStatus)")
        var cfg = tlsAccount(password: password); cfg.password = nil
        guard let acc = await store.addAccount(cfg, password: password) else {
            return XCTFail("addAccount failed: \(String(describing: store.lastError))")
        }
        XCTAssertFalse(cfg.srtpAllowInsecureSignaling)
        let failed = await waitUntil(15) { store.accounts[acc]?.registration == .failed }
        let a = store.accounts[acc]
        XCTAssertTrue(failed, "expected a failed registration, got \(String(describing: a))")
        let reason = (a?.lastReason ?? "").lowercased()
        XCTAssertTrue(["certificate", "verif", "trust", "issuer", "self-signed", "self signed", "untrusted"].contains { reason.contains($0) },
                      "reason should name certificate verification: \(a?.lastReason ?? "<none>") (SIP \(a?.lastSIPStatus ?? 0))")
        XCTAssertNotEqual(a?.registration, .registered)
        await store.shutdown()
    }

    /// With the private test CA as an extra trust anchor the same account registers, and a call to 600 with mandatory SRTP
    /// is active and encrypted, without any insecure opt-in.
    func testTLSWithTestCARegistersAndSRTPCall() async throws {
        let (_, password) = try liveEnv()
        let ca = try testCAPath()
        let store = AppStore(factory: EngineSetup.factory(EngineSetup.configuration(nullAudio: true, testTrustFile: ca)))
        await store.start()
        XCTAssertTrue(store.tlsAvailable, "\(store.tlsStatus)")
        guard let acc = await store.addAccount(tlsAccount(password: password), password: password) else {
            return XCTFail("addAccount failed: \(String(describing: store.lastError))")
        }
        let registered = await waitUntil(15) { store.accounts[acc]?.registration == .registered }
        XCTAssertTrue(registered, "registration: \(String(describing: store.accounts[acc]))")
        guard let call = await store.call(account: acc, to: "600") else { return XCTFail("call failed: \(String(describing: store.lastError))") }
        let active = await waitUntil(15) { let c = store.calls[call]; return c?.state == .active && c?.mediaState == .active }
        XCTAssertTrue(active, "call: \(String(describing: store.calls[call]))")
        XCTAssertEqual(store.calls[call]?.srtpActive, true)
        XCTAssertEqual(store.state.audioFocus, call)
        let card = CallCardPresentation.make(store.calls[call]!, accountTitle: nil)
        XCTAssertEqual(card.security, .encrypted)
        await store.hangUp(call)
        let ended = await waitUntil(10) { store.calls[call]?.isEnded == true }
        XCTAssertTrue(ended)
        XCTAssertNil(store.lastError)
        await store.shutdown()
    }

    /// Two calls to 600 through the store with the TLS + test-CA engine: the core holds the first call when the second's media
    /// starts, Switch swaps, hanging up the focused call leaves the other held (nothing resumes), then everything ends.
    func testTwoCallsFocusSwitchAndHangUp() async throws {
        let (_, password) = try liveEnv()
        let ca = try testCAPath()
        let store = AppStore(factory: EngineSetup.factory(EngineSetup.configuration(nullAudio: true, testTrustFile: ca)))
        await store.start()
        guard let acc = await store.addAccount(tlsAccount(password: password), password: password) else {
            return XCTFail("addAccount failed: \(String(describing: store.lastError))")
        }
        let registered = await waitUntil(15) { store.accounts[acc]?.registration == .registered }
        XCTAssertTrue(registered, "registration: \(String(describing: store.accounts[acc]))")

        guard let first = await store.call(account: acc, to: "600") else { return XCTFail("call 1: \(String(describing: store.lastError))") }
        let firstUp = await waitUntil(15) { store.calls[first]?.mediaState == .active && store.state.audioFocus == first }
        XCTAssertTrue(firstUp, "first: \(String(describing: store.calls[first]))")

        guard let second = await store.call(account: acc, to: "600") else { return XCTFail("call 2: \(String(describing: store.lastError))") }
        let secondFocused = await waitUntil(15) {
            store.calls[second]?.mediaState == .active && store.state.audioFocus == second && store.calls[first]?.mediaState == .localHold
        }
        XCTAssertTrue(secondFocused, "first: \(String(describing: store.calls[first])) second: \(String(describing: store.calls[second])) focus: \(String(describing: store.state.audioFocus))")
        var rows = CallListPresentation.rows(store.state)
        XCTAssertEqual(rows.first { $0.id == first }?.actions, [.switchTo, .hangUp])
        XCTAssertEqual(rows.first { $0.id == second }?.actions, [.hold, .hangUp])
        XCTAssertEqual(store.dtmfTarget, second)

        await store.switchTo(first)
        let swapped = await waitUntil(15) {
            store.calls[first]?.mediaState == .active && store.state.audioFocus == first && store.calls[second]?.mediaState == .localHold
        }
        XCTAssertTrue(swapped, "first: \(String(describing: store.calls[first])) second: \(String(describing: store.calls[second]))")
        rows = CallListPresentation.rows(store.state)
        XCTAssertEqual(rows.first { $0.id == second }?.actions, [.switchTo, .hangUp])

        await store.hangUp(first)   // the focused call ends
        let firstEnded = await waitUntil(15) { store.calls[first]?.isEnded == true }
        XCTAssertTrue(firstEnded)
        XCTAssertNil(store.state.audioFocus)
        try? await Task.sleep(nanoseconds: 1_000_000_000)
        XCTAssertEqual(store.calls[second]?.mediaState, .localHold, "ending the focused call resumes nothing")
        XCTAssertEqual(CallListPresentation.rows(store.state).first { $0.id == second }?.prominent, .switchTo)

        await store.hangUp(second)
        let allEnded = await waitUntil(15) { store.calls[second]?.isEnded == true }
        XCTAssertTrue(allEnded)
        XCTAssertTrue(store.state.liveCalls.isEmpty)
        XCTAssertNil(store.lastError, "\(String(describing: store.lastError))")
        await store.shutdown()
    }

    private func waitUntil(_ timeout: TimeInterval, _ cond: @escaping @MainActor () -> Bool) async -> Bool {
        let end = Date().addingTimeInterval(timeout)
        while Date() < end { if cond() { return true }; try? await Task.sleep(nanoseconds: 20_000_000) }
        return cond()
    }
}
