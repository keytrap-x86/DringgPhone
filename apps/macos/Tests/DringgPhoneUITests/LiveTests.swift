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

    private func waitUntil(_ timeout: TimeInterval, _ cond: @escaping @MainActor () -> Bool) async -> Bool {
        let end = Date().addingTimeInterval(timeout)
        while Date() < end { if cond() { return true }; try? await Task.sleep(nanoseconds: 20_000_000) }
        return cond()
    }
}
