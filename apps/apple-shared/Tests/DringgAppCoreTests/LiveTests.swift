import DringgKit
import XCTest
@testable import DringgAppCore

/// Real engine through `AppStore` against the Asterisk test container (nullAudio).
/// Enabled by DRINGG_IT_SERVER (host, e.g. 127.0.0.1) and DRINGG_IT_PASSWORD_1003
/// (EXT1003_PASSWORD in infrastructure/sip-test-server/test-accounts.env; account 1003 is reserved for these tests).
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
        guard let acc = store.state.profiles.first?.engineID else { XCTFail("no engine id"); await store.shutdown(); return }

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
        // .../apps/apple-shared/Tests/DringgAppCoreTests/LiveTests.swift -> repo root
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
        XCTAssertEqual(rows.first { $0.id == first }?.actions, [.switchTo, .transfer, .hangUp])
        XCTAssertEqual(rows.first { $0.id == second }?.actions, [.hold, .transfer, .hangUp])
        XCTAssertEqual(store.dtmfTarget, second)

        await store.switchTo(first)
        let swapped = await waitUntil(15) {
            store.calls[first]?.mediaState == .active && store.state.audioFocus == first && store.calls[second]?.mediaState == .localHold
        }
        XCTAssertTrue(swapped, "first: \(String(describing: store.calls[first])) second: \(String(describing: store.calls[second]))")
        rows = CallListPresentation.rows(store.state)
        XCTAssertEqual(rows.first { $0.id == second }?.actions, [.switchTo, .transfer, .hangUp])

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

    /// MAC-010 end to end, account 1003 over TLS with the private test CA and a temporary database: the account
    /// is stored by the core under the same uuid, a call to 600 lands in the History view-model as an answered
    /// outgoing SRTP row, a call back works, a blind transfer on the echo call fails (Asterisk refuses it) and leaves
    /// the call active with a retryable message, and a new store on the same database restores the account.
    func testCoreDatabaseHistoryTransferAndRelaunch() async throws {
        let (_, password) = try liveEnv()
        let ca = try testCAPath()
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("dringg-live-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let dbPath = dir.appendingPathComponent("dringg.sqlite").path
        let secrets = InMemorySecretStore()
        func makeStore() -> AppStore {
            AppStore(factory: EngineSetup.factory(EngineSetup.configuration(nullAudio: true, testTrustFile: ca, databasePath: dbPath)), secrets: secrets)
        }

        // 1. add the account through the store: the core holds it under the same uuid, the Keychain (here in memory) the password
        let store = makeStore()
        await store.start()
        XCTAssertEqual(store.persistence, .enabled(path: dbPath))
        let settings = StoredAccount(username: "1003", domain: "localhost:5061", transport: .tls, srtp: .mandatory, hasPassword: true)
        let saveErr = await store.saveAccount(settings, password: password)
        XCTAssertNil(saveErr, "\(String(describing: saveErr))")
        let saved = try await store.performResult("saved", { try $0.savedAccounts() }).get()
        XCTAssertEqual(saved.map(\.uuid), [settings.id])
        XCTAssertEqual(saved.first?.username, "1003"); XCTAssertEqual(saved.first?.transport, .tls); XCTAssertEqual(saved.first?.srtp, .mandatory)
        guard let acc = store.state.profiles.first?.engineID else { XCTFail("no engine id"); await store.shutdown(); return }
        let registered = await waitUntil(15) { store.accounts[acc]?.registration == .registered }
        XCTAssertTrue(registered, "registration: \(String(describing: store.accounts[acc]))")

        // 2. call 600 for about 1.5 s: one answered outgoing SRTP row
        let history = HistoryModel(store: store)
        store.onStateChange = { old, new in history.stateDidChange(old: old, new: new) }
        await history.reload()
        XCTAssertTrue(history.entries.isEmpty)
        guard let first = await store.call(account: acc, to: "600") else { XCTFail("call: \(String(describing: store.lastError))"); await store.shutdown(); return }
        let up = await waitUntil(15) { store.calls[first]?.state == .active && store.calls[first]?.mediaState == .active }
        XCTAssertTrue(up, "\(String(describing: store.calls[first]))")
        try? await Task.sleep(nanoseconds: 1_500_000_000)
        await store.hangUp(first)
        let oneRow = await waitUntil(15) { history.entries.count == 1 }
        XCTAssertTrue(oneRow, "the history model reloads on historyChanged: \(history.entries.count) rows")
        let e = try XCTUnwrap(history.entries.first)
        XCTAssertEqual(e.direction, .outgoing); XCTAssertTrue(e.answered); XCTAssertFalse(e.missed); XCTAssertTrue(e.srtp)
        XCTAssertEqual(e.accountUUID, settings.id, "the row links to the saved account")
        XCTAssertGreaterThan(e.duration, 0.5)
        let row = try XCTUnwrap(history.rows.first)
        XCTAssertEqual(row.label, "Outgoing"); XCTAssertTrue(row.srtp); XCTAssertNotNil(row.durationText)
        XCTAssertFalse(row.isMissed)
        XCTAssertNil(history.error)

        // 3. call back from the history entry (the entry's account, its recorded URI)
        var placed = 0
        history.onCallPlaced = { placed += 1 }
        await history.callBack(e)
        XCTAssertNil(history.error, "call back: \(String(describing: history.error)) uri=\(e.remoteURI)")
        XCTAssertEqual(placed, 1)
        _ = await waitUntil(5) { !store.state.liveCalls.isEmpty }
        let second = store.state.liveCalls.last?.id
        let backUp = await waitUntil(15) { second.flatMap { store.calls[$0] }.map { $0.state == .active && $0.mediaState == .active } ?? false }
        XCTAssertTrue(backUp, "the call back connects: \(String(describing: second.flatMap { store.calls[$0] }))")

        // 4. blind transfer on the echo call: Asterisk refuses, the call stays active, the card says so, retry is possible
        guard let call = second else { XCTFail("no call"); await store.shutdown(); return }
        let sheet = TransferSheetModel(store: store, callID: call, remoteName: "600")
        sheet.destination = "602"
        let sent = await sheet.submit()
        XCTAssertTrue(sent, "REFER accepted for sending: \(String(describing: sheet.error))")
        let failed = await waitUntil(15) { store.calls[call]?.transfer?.phase == .failed }
        XCTAssertTrue(failed, "transfer: \(String(describing: store.calls[call]?.transfer))")
        let card = CallCardPresentation.make(store.calls[call]!, accountTitle: nil)
        XCTAssertEqual(card.transfer?.kind, .failed)
        XCTAssertTrue(card.transfer?.text.hasPrefix("Transfer failed") == true, "\(String(describing: card.transfer?.text))")
        print("LIVE TRANSFER FAILURE TEXT: \(card.transfer?.text ?? "<none>")")
        XCTAssertEqual(store.calls[call]?.state, .active, "the call is unchanged")
        XCTAssertTrue(card.transferEnabled, "retry is possible")
        store.dismissTransferFailure(call)
        XCTAssertNil(CallCardPresentation.make(store.calls[call]!, accountTitle: nil).transfer)
        await store.hangUp(call)
        let twoRows = await waitUntil(15) { history.entries.count == 2 }
        XCTAssertTrue(twoRows)
        XCTAssertNil(store.lastError, "\(String(describing: store.lastError))")
        await store.shutdown()

        // 5. relaunch-equivalent: a new store on the same database restores the account from the core
        let again = makeStore()
        await again.start()
        XCTAssertEqual(again.state.profiles.map(\.id), [settings.id])
        XCTAssertEqual(again.state.profiles.first?.settings.hasPassword, true)
        let again2 = try XCTUnwrap(again.state.profiles.first?.engineID)
        let reg = await waitUntil(15) { again.accounts[again2]?.registration == .registered }
        XCTAssertTrue(reg, "registration after relaunch: \(String(describing: again.accounts[again2]))")
        let h2 = HistoryModel(store: again)
        await h2.reload()
        XCTAssertEqual(h2.entries.count, 2, "history survives the relaunch")
        // Clean the temporary account and history (the temp directory is removed anyway).
        await h2.clear()
        XCTAssertTrue(h2.entries.isEmpty)
        await again.shutdown()
    }

    /// MAC-014: the same code path as the app's monitor (a changed path through `NetworkMonitor`, here with a fake path source)
    /// while an echo call to 600 is active: the account is registered again, the call stays active and RTP keeps flowing.
    func testNetworkChangeKeepsEchoCallAndReRegisters() async throws {
        let (_, password) = try liveEnv()
        let ca = try testCAPath()
        let store = AppStore(factory: EngineSetup.factory(EngineSetup.configuration(nullAudio: true, testTrustFile: ca)))
        await store.start()
        guard let acc = await store.addAccount(tlsAccount(password: password), password: password) else {
            return XCTFail("addAccount failed: \(String(describing: store.lastError))")
        }
        let registered = await waitUntil(15) { store.accounts[acc]?.registration == .registered }
        XCTAssertTrue(registered, "registration: \(String(describing: store.accounts[acc]))")
        guard let call = await store.call(account: acc, to: "600") else { return XCTFail("call failed: \(String(describing: store.lastError))") }
        let active = await waitUntil(15) { let c = store.calls[call]; return c?.state == .active && c?.mediaState == .active }
        XCTAssertTrue(active, "call: \(String(describing: store.calls[call]))")

        let paths = FakePathSource()
        let monitor = NetworkMonitor(store: store, paths: paths, wake: FakeWakeSource(), coalesce: .milliseconds(100))
        monitor.start()
        paths.emit(NetworkPathSnapshot(satisfied: true, primary: .wifi, interfaceNames: ["en0"]))   // launch report: no trigger
        try? await Task.sleep(nanoseconds: 500_000_000)
        XCTAssertEqual(monitor.triggerCount, 0)
        let before = await store.statistics(for: call)

        paths.emit(NetworkPathSnapshot(satisfied: true, primary: .wired, interfaceNames: ["en5"]))   // the path changed
        let fired = await waitUntil(5) { monitor.triggerCount == 1 }
        XCTAssertTrue(fired)
        // The core re-registers (REG_STATE in progress, then registered); do not require seeing the intermediate state.
        _ = await waitUntil(3) { store.accounts[acc]?.registration != .registered }
        let again = await waitUntil(20) { store.accounts[acc]?.registration == .registered }
        XCTAssertTrue(again, "re-registration: \(String(describing: store.accounts[acc]))")
        XCTAssertEqual(store.calls[call]?.state, .active, "call after the network change: \(String(describing: store.calls[call]))")

        try? await Task.sleep(nanoseconds: 5_000_000_000)
        XCTAssertEqual(store.calls[call]?.state, .active)
        let after = await store.statistics(for: call)
        XCTAssertNotNil(before); XCTAssertNotNil(after)
        XCTAssertGreaterThan(after?.rxPackets ?? 0, before?.rxPackets ?? .max, "RTP is still flowing: \(String(describing: before)) -> \(String(describing: after))")
        XCTAssertNil(store.lastError, "\(String(describing: store.lastError))")

        await store.hangUp(call)
        let ended = await waitUntil(10) { store.calls[call]?.isEnded == true }
        XCTAssertTrue(ended)
        monitor.stop()
        await store.shutdown()
    }

    private func waitUntil(_ timeout: TimeInterval, _ cond: @escaping @MainActor () -> Bool) async -> Bool {
        let end = Date().addingTimeInterval(timeout)
        while Date() < end { if cond() { return true }; try? await Task.sleep(nanoseconds: 20_000_000) }
        return cond()
    }
}
