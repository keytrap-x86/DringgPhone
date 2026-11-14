#if targetEnvironment(simulator)
import DringgAppCore
import DringgKit
import Foundation
import os
import UIKit

/// End-to-end script for the simulator (launch with `DRINGG_AUTOPILOT=1`, null audio). It drives the SAME code paths as the
/// UI: the shared `AccountForm` + `AppStore.saveAccount` (Settings), `CallKitCoordinator` transactions through the real
/// `CXCallController`/`CXProvider` (keypad, call screen) and `HistoryModel` (Recents). Each step is written to the unified log
/// (category `autopilot`) and to `Documents/autopilot/trace.jsonl`; the final result to `Documents/autopilot/result.json`,
/// plus one line `AUTOPILOT RESULT: PASS|FAIL ...`.
@MainActor
final class Autopilot {
    private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "autopilot")
    private let env: AppEnvironment
    private var steps: [[String: String]] = []
    private var failed: String?
    private let started = Date()
    private let dir: URL
    private static var current: Autopilot?

    static func start(_ env: AppEnvironment) {
        let a = Autopilot(env: env)
        current = a
        Task { await a.run() }
    }

    private init(env: AppEnvironment) {
        self.env = env
        dir = FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0].appendingPathComponent("autopilot", isDirectory: true)
        try? FileManager.default.removeItem(at: dir)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        env.callKit.onTrace = { [weak self] s in self?.note("callkit", s) }
        env.audio.onTrace = { [weak self] s in self?.note("audio", s) }
    }

    // MARK: trace

    private func note(_ kind: String, _ text: String, ok: Bool? = nil) {
        var e = ["t": String(format: "%.3f", Date().timeIntervalSince(started)), "kind": kind, "text": text]
        if let ok { e["ok"] = ok ? "true" : "false" }
        steps.append(e)
        Self.log.info("\(kind, privacy: .public): \(text, privacy: .public)")
        if let data = try? JSONSerialization.data(withJSONObject: e, options: [.sortedKeys]),
           let line = String(data: data, encoding: .utf8) {
            let url = dir.appendingPathComponent("trace.jsonl")
            if let h = try? FileHandle(forWritingTo: url) {
                h.seekToEndOfFile(); h.write(Data((line + "\n").utf8)); try? h.close()
            } else {
                try? Data((line + "\n").utf8).write(to: url)
            }
        }
    }

    private func step(_ name: String, _ ok: Bool, _ detail: String = "") {
        note("step", detail.isEmpty ? name : "\(name): \(detail)", ok: ok)
        if !ok && failed == nil { failed = name }
    }

    private func wait(_ what: String, timeout: Double, _ condition: () -> Bool) async -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if condition() { return true }
            try? await Task.sleep(for: .milliseconds(50))
        }
        let ok = condition()
        if !ok { note("timeout", what) }
        return ok
    }

    private var state: AppState { env.store.state }

    // MARK: script

    private func run() async {
        let mode = env.config.loopbackCallKit ? "loopback" : "system"
        note("info", "autopilot started nullAudio=\(env.config.nullAudio) callkit=\(mode) server=\(env.config.autopilotServer)")
        if let account = await setUpAccount() {
            if env.config.loopbackCallKit { await script(account) } else { await systemCallKitProbe(account) }
        }
        // leave nothing behind
        for c in state.liveCalls { _ = await env.callKit.end(c.id) }
        await unregisterAll(env)
        let pass = failed == nil
        let summary: [String: Any] = ["result": pass ? "PASS" : "FAIL", "failedStep": failed ?? "",
                                      "seconds": Int(Date().timeIntervalSince(started)), "steps": steps]
        if let data = try? JSONSerialization.data(withJSONObject: summary, options: [.prettyPrinted, .sortedKeys]) {
            try? data.write(to: dir.appendingPathComponent("result.json"))
        }
        let line = "AUTOPILOT RESULT: \(pass ? "PASS" : "FAIL")" + (failed.map { " (failed step: \($0))" } ?? "")
        Self.log.notice("\(line, privacy: .public)")
        note("result", line, ok: pass)
    }

    private func setUpAccount() async -> AccountID? {
        guard env.config.nullAudio else { step("null audio", false, "refusing to run with real audio"); return nil }
        guard let password = env.config.autopilotPassword else { step("password", false, "DRINGG_AUTOPILOT_PASSWORD not set"); return nil }
        step("engine running", await wait("engine", timeout: 20) { if case .running = state.engine { return true }; return false })
        guard failed == nil else { return nil }
        _ = await wait("accounts restored", timeout: 5) { env.store.accountStorageMode == .core }
        step("tls", !env.store.tlsAvailable, "TLS unavailable: \(env.store.tlsUnavailableReason ?? "-")")
        step("persistence", env.store.persistence.isEnabled, env.store.persistence.logDescription)

        // 1. Add the account exactly as the Settings form does (shared AccountForm rules).
        // Start from no accounts (simulator container only). Restoring the saved accounts runs after the storage mode is
        // known, so wait until the list has been stable for a moment, then delete until nothing is left.
        var lastCount = -1, stableSince = Date()
        _ = await wait("accounts restored", timeout: 10) {
            let n = state.profiles.count
            if n != lastCount { lastCount = n; stableSince = Date() }
            return Date().timeIntervalSince(stableSince) > 1.0
        }
        for _ in 0..<5 where !state.profiles.isEmpty {
            for p in state.profiles { _ = await env.store.deleteAccount(p.id) }
            try? await Task.sleep(for: .milliseconds(300))
        }
        step("no leftover accounts", state.profiles.isEmpty, "\(state.profiles.count)")
        var form = AccountForm(tlsAvailable: env.store.tlsAvailable, tlsUnavailableReason: env.store.tlsUnavailableReason)
        form.username = "1003"
        form.domain = "\(env.config.autopilotServer):5060"
        form.password = password
        form.srtp = .mandatory
        step("form blocks SRTP without opt-in", !form.canSave && form.problem(.srtp) != nil, form.problem(.srtp) ?? "")
        form.expiry = "60"   // a test process that is killed leaves no long-lived contact at the server
        form.allowInsecureSRTP = true   // 1003 needs SRTP; UDP signalling needs the explicit opt-in (test server only)
        step("form valid", form.canSave, form.saveBlockedReason ?? "")
        let saveError = await env.store.saveAccount(form.settings(), password: form.password)
        step("account saved", saveError == nil, saveError?.detail ?? "")
        guard failed == nil, let profile = state.profiles.first else { return nil }
        let registered = await wait("registered", timeout: 20) { state.registration(of: profile)?.registration == .registered }
        step("registered", registered, "\(state.registration(of: profile).map { "\($0.registration) \($0.lastSIPStatus)" } ?? "none")")
        guard registered, let account = state.profiles.first?.engineID else { return nil }
        return account
    }

    /// With the simulator's real CallKit: what CallKit does with our transactions and reports (see LoopbackCallKit).
    private func systemCallKitProbe(_ account: AccountID) async {
        let r = await env.callKit.startCall(account: account, to: "600")
        guard case .success(let call) = r else { step("system: start call", false); return }
        step("system: CXStartCallAction performed and fulfilled", traced("perform start fulfilled"), "call \(call.rawValue)")
        let ended = await wait("system ended", timeout: 15) { state.calls[call]?.isEnded ?? true }
        await env.callKit.settle()
        step("system: CallKit ended the call by itself (CXEndCallAction), core call hung up", ended && traced("perform end fulfilled"), describe(call))
        step("system: no endedAt reported for a call CallKit ended", !traced("report ended"))
        note("finding", traced("audio activated") ? "system: didActivate received" : "system: didActivate never received in the simulator (CallKit cannot activate an audio session there)")
        let before = Set(state.calls.keys)
        guard case .success(let c603) = await env.callKit.startCall(account: account, to: "603") else { step("system: start 603", false); return }
        _ = await wait("603 ended", timeout: 15) { state.calls[c603]?.isEnded ?? true }
        var incoming: CallID?
        let rang = await wait("callback incoming", timeout: 20) {
            incoming = state.callList.first { !before.contains($0.id) && $0.id != c603 && $0.direction == .incoming }?.id
            return incoming != nil
        }
        guard rang, let inc = incoming else {
            // 603 calls back only after IT hung up; when CallKit ended our leg first, the server does not call back.
            note("finding", "system: no callback from 603 (CallKit ended our call before the server hung up); incoming not probed this run")
            return
        }
        let reported = await wait("incoming reported", timeout: 10) { traced("incoming shown") || traced("incoming refused") }
        step("system: reportNewIncomingCall", reported && traced("incoming shown"), traced("incoming shown") ? "shown" : "refused")
        _ = await wait("incoming over", timeout: 15) { state.calls[inc]?.isEnded ?? true }
        await env.callKit.settle()
        step("system: incoming call ended by CallKit or the caller, core consistent", state.calls[inc]?.isEnded ?? true, describe(inc))
    }

    private func script(_ account: AccountID) async {
        // 2. Outgoing call to 600 (echo) through CXCallController.
        env.dial.text = "600"
        guard let dialProfile = env.dial.effectiveProfile, env.dial.disabledReason == nil else {
            step("keypad ready", false, env.dial.disabledReason ?? "no account"); return
        }
        step("keypad ready", dialProfile.engineID == account)
        let r = await env.callKit.startCall(account: account, to: env.dial.text)
        guard case .success(let call) = r else {
            if case .failure(let e) = r { step("start call (CXStartCallAction)", false, e.detail) }
            return
        }
        env.dial.clear()
        step("start call (CXStartCallAction)", env.callKit.uuid(for: call) != nil, "call \(call.rawValue)")
        let connected = await wait("600 connected", timeout: 15) {
            guard let c = state.calls[call] else { return false }
            return c.state == .active && c.mediaState == .active
        }
        step("connected", connected, describe(call))
        step("SRTP active", state.calls[call]?.srtpActive == true, describe(call))
        step("CallKit reported connected", traced("report connected"))
        step("audio state", true, "\(state.audio) (null audio: the core sends no audio events)")
        await env.callKit.settle()

        // 3. DTMF through CXPlayDTMFCallAction.
        let dtmfErr = await env.callKit.playDTMF("1", for: call)
        let dtmfOK = await wait("dtmf performed", timeout: 5) { traced("perform dtmf fulfilled") }
        step("DTMF (CXPlayDTMFCallAction)", dtmfErr == nil && dtmfOK, dtmfErr?.detail ?? "")

        // 4. Hold and resume through CXSetHeldCallAction.
        let holdErr = await env.callKit.setHeld(call, true)
        let held = await wait("held", timeout: 10) { state.calls[call]?.mediaState == .localHold }
        await env.callKit.settle()
        step("hold (CXSetHeldCallAction)", holdErr == nil && held && env.callKit.callKitHeld(call) == true, describe(call))
        let resumeErr = await env.callKit.setHeld(call, false)
        let resumed = await wait("resumed", timeout: 10) { state.calls[call]?.mediaState == .active }
        await env.callKit.settle()
        step("resume (CXSetHeldCallAction)", resumeErr == nil && resumed && env.callKit.callKitHeld(call) == false, describe(call))

        // 5. Mute and unmute through CXSetMutedCallAction.
        _ = await env.callKit.setMuted(call, true)
        let muted = await wait("muted", timeout: 5) { state.calls[call]?.muteRequested == true }
        _ = await env.callKit.setMuted(call, false)
        let unmuted = await wait("unmuted", timeout: 5) { state.calls[call]?.muteRequested == false }
        step("mute/unmute (CXSetMutedCallAction)", muted && unmuted)

        // 6. End through CXEndCallAction.
        let endErr = await env.callKit.end(call)
        let ended = await wait("ended", timeout: 10) { state.calls[call]?.isEnded ?? true }
        await env.callKit.settle()
        step("end (CXEndCallAction)", endErr == nil && ended && env.callKit.uuid(for: call) == nil, describe(call))

        // 7. History row (Recents) for the call.
        let historyOK = await wait("history row", timeout: 10) {
            env.history.rows.contains { $0.title.contains("600") || ($0.subtitle ?? "").contains("600") }
        }
        if !historyOK { await env.history.reload() }
        let row = env.history.rows.first
        step("history row", historyOK || env.history.rows.contains { $0.title.contains("600") },
             row.map { "\($0.label) \($0.title) \($0.durationText ?? "-") srtp=\($0.srtp)" } ?? "no rows")

        // 8. Dial 603: the server hangs up and calls back; answer the callback through CallKit.
        let before = Set(state.calls.keys)
        let r2 = await env.callKit.startCall(account: account, to: "603")
        guard case .success(let call603) = r2 else { step("start 603", false); return }
        step("start 603", true, "call \(call603.rawValue)")
        let ended603 = await wait("603 ended by server", timeout: 15) { state.calls[call603]?.isEnded ?? true }
        await env.callKit.settle()
        step("603 ended by server (reportCall endedAt)", ended603 && traced("report ended"), describe(call603))
        var incoming: CallID?
        let rang = await wait("callback incoming", timeout: 20) {
            incoming = state.callList.first { !before.contains($0.id) && $0.id != call603 && $0.direction == .incoming && $0.state == .incoming }?.id
            return incoming != nil
        }
        guard rang, let inc = incoming else { step("incoming callback", false); return }
        step("incoming callback", true, describe(inc))
        let reported = await wait("incoming reported to CallKit", timeout: 10) { traced("incoming shown") || traced("incoming refused") }
        await env.callKit.settle()
        let shown = traced("incoming shown")
        step("reportNewIncomingCall", reported && shown && env.callKit.uuid(for: inc) != nil,
             shown ? "shown" : (steps.last { ($0["text"] ?? "").contains("incoming refused") }?["text"] ?? "no answer from CallKit"))
        guard shown else { return }
        let answerErr = await env.callKit.answer(inc)
        let answered = await wait("answered", timeout: 10) {
            guard let c = state.calls[inc] else { return false }
            return c.state == .active && c.mediaState == .active
        }
        await env.callKit.settle()
        step("answer (CXAnswerCallAction)", answerErr == nil && answered && traced("perform answer fulfilled"), describe(inc))
        step("callback SRTP active", state.calls[inc]?.srtpActive == true)
        try? await Task.sleep(for: .seconds(1))
        let endErr2 = await env.callKit.end(inc)
        let ended2 = await wait("callback ended", timeout: 10) { state.calls[inc]?.isEnded ?? true }
        await env.callKit.settle()
        step("end callback (CXEndCallAction)", endErr2 == nil && ended2, describe(inc))
        let missed = state.missedCalls.contains { $0.id == inc }
        step("answered callback not counted as missed", !missed)
    }

    /// The script's process is terminated afterwards: remove our contact from the server first, or the next run's calls (and
    /// the 603 callback) may go to this dead contact.
    static func unregisterAllBeforeExit(_ env: AppEnvironment) async {
        for p in env.store.state.profiles { if let id = p.engineID { await env.store.setRegistered(false, for: id) } }
        let deadline = Date().addingTimeInterval(3)
        while Date() < deadline, env.store.state.accounts.values.contains(where: { $0.registration == .registered }) {
            try? await Task.sleep(for: .milliseconds(50))
        }
    }
    private func unregisterAll(_ env: AppEnvironment) async { await Self.unregisterAllBeforeExit(env) }

    private func traced(_ s: String) -> Bool { steps.contains { $0["kind"] == "callkit" && ($0["text"] ?? "").contains(s) } }

    private func describe(_ id: CallID) -> String {
        guard let c = state.calls[id] else { return "call \(id.rawValue) gone (ended and dismissed)" }
        return "call \(id.rawValue) state=\(c.state) media=\(c.mediaState) srtp=\(c.srtpActive) codec=\(c.codec) sip=\(c.sipStatus) muted=\(c.muteRequested)"
    }
}
#endif
