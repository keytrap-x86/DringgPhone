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

    private func waitUntil(_ timeout: TimeInterval, _ cond: @escaping @MainActor () -> Bool) async -> Bool {
        let end = Date().addingTimeInterval(timeout)
        while Date() < end { if cond() { return true }; try? await Task.sleep(nanoseconds: 20_000_000) }
        return cond()
    }
}
