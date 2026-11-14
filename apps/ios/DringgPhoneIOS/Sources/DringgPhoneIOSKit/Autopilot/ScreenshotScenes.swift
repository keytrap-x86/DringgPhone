#if targetEnvironment(simulator)
import DringgAppCore
import DringgKit
import Foundation
import os
import UIKit

/// Fixed screens for the screenshot script (`DRINGG_SCREENSHOT_SCENE=<name>`, simulator only, null audio). Scenes with calls
/// use the account saved by the autopilot and real calls to the test server, through the same CallKit paths as the UI. When
/// the screen is ready the scene writes `Documents/scene-ready` (the script then takes the screenshot).
@MainActor
enum ScreenshotScenes {
    private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "scenes")

    static func run(_ name: String, env: AppEnvironment, window: UIWindow) {
        let ready = FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0].appendingPathComponent("scene-ready")
        try? FileManager.default.removeItem(at: ready)
        Task { @MainActor in
            let ok = await setUp(name, env: env, window: window)
            try? await Task.sleep(for: .milliseconds(900))   // animations settle
            let detail = (ok ? "ok " : "failed ") + (lastError ?? "")
            try? Data(detail.utf8).write(to: ready)
            log.notice("scene \(name, privacy: .public) ready \(detail, privacy: .public)")
            // The script asks the scene to finish: calls are ended properly (BYE) before the app is terminated.
            let finish = ready.deletingLastPathComponent().appendingPathComponent("scene-finish")
            let ended = ready.deletingLastPathComponent().appendingPathComponent("scene-ended")
            try? FileManager.default.removeItem(at: finish)
            try? FileManager.default.removeItem(at: ended)
            while !FileManager.default.fileExists(atPath: finish.path) { try? await Task.sleep(for: .milliseconds(100)) }
            for c in env.store.state.liveCalls { _ = await env.callKit.end(c.id) }
            _ = await wait(5) { env.store.state.liveCalls.isEmpty }
            await Autopilot.unregisterAllBeforeExit(env)
            try? Data("ended".utf8).write(to: ended)
        }
    }

    private static var lastError: String?

    private static func wait(_ timeout: Double, _ cond: () -> Bool) async -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if cond() { return true }
            try? await Task.sleep(for: .milliseconds(50))
        }
        return cond()
    }

    private static func setUp(_ name: String, env: AppEnvironment, window: UIWindow) async -> Bool {
        let s = { env.store.state }
        _ = await wait(20) { s().dialableProfiles.count > 0 || (s().engine == .running && s().profiles.isEmpty && env.store.accountStorageMode == .core) }
        func call(_ dest: String) async -> CallID? {
            _ = await wait(20) { !s().dialableProfiles.isEmpty }
            guard let p = s().dialableProfiles.first else { lastError = "no registered account"; return nil }
            if let e = await env.placeCall(profile: p, to: dest) { lastError = e.detail; return nil }
            var id: CallID?
            _ = await wait(15) {
                id = s().callList.last { !$0.isEnded && RemoteParty.name(from: $0.remoteURI).hasPrefix(dest) && $0.state == .active && $0.mediaState == .active }?.id
                return id != nil
            }
            if id == nil { lastError = "call to \(dest) did not connect: \(s().callList.last.map { "\($0.state) \($0.sipStatus) \($0.reason)" } ?? "no call")" }
            return id
        }
        switch name {
        case "keypad":
            env.dial.text = "600"
            return true
        case "recents":
            env.navigation.tab = .recents
            await env.history.reload()
            return !env.history.rows.isEmpty
        case "settings":
            env.navigation.tab = .settings
            return true
        case "diagnostics":
            env.navigation.tab = .settings
            _ = await wait(20) { !s().dialableProfiles.isEmpty }
            try? await Task.sleep(for: .milliseconds(600))
            let nav = (window.rootViewController?.children.first as? UITabBarController)?.selectedViewController as? UINavigationController
            nav?.pushViewController(DiagnosticsViewController(env: env), animated: false)
            try? await Task.sleep(for: .milliseconds(1500))
            return nav != nil
        case "form":
            env.navigation.tab = .settings
            env.navigation.addAccountRequested = true
            try? await Task.sleep(for: .milliseconds(800))
            let nav = (window.rootViewController?.children.first as? UITabBarController)?.selectedViewController as? UINavigationController
            guard let form = nav?.topViewController as? AccountFormViewController else { return false }
            form.fillForScreenshot(username: "1003", domain: "", srtp: .mandatory)
            form.view.endEditing(true)
            return true
        case "register-udp", "register-tcp", "register-timeout":
            // Settings UI path: delete accounts, open the Add Account form, fill it like a user, tap Save, watch registration.
            guard let password = env.config.autopilotPassword else { lastError = "no password"; return false }
            var last = -1, since = Date()
            _ = await wait(10) {   // saved accounts are restored after start: delete only once the list is stable
                if s().profiles.count != last { last = s().profiles.count; since = Date() }
                return env.store.accountStorageMode == .core && Date().timeIntervalSince(since) > 1
            }
            for p in s().profiles { _ = await env.store.deleteAccount(p.id) }
            guard s().profiles.isEmpty else { lastError = "old accounts left"; return false }
            env.navigation.tab = .settings
            env.navigation.addAccountRequested = true
            try? await Task.sleep(for: .milliseconds(800))
            let nav = (window.rootViewController?.children.first as? UITabBarController)?.selectedViewController as? UINavigationController
            guard let form = nav?.topViewController as? AccountFormViewController else { lastError = "form not shown"; return false }
            let tcp = name == "register-tcp"
            if name == "register-timeout" {   // nothing listens on this port: REGISTER times out (408)
                if let blocked = form.fillAndSaveForTest(username: "1003", domain: "127.0.0.1:5999", password: password,
                                                         transport: .udp, srtp: .disabled, allowInsecure: false) {
                    lastError = "save blocked: \(blocked)"; return false
                }
                env.navigation.tab = .keypad
                let failed = await wait(60) { s().profiles.first.flatMap { s().registration(of: $0) }?.registration == .failed }
                let r = s().profiles.first.flatMap { s().registration(of: $0) }
                lastError = "state=\(r.map { "\($0.registration) \($0.lastSIPStatus) \($0.lastReason)" } ?? "none")"
                return failed
            }
            if let blocked = form.fillAndSaveForTest(username: " 1003 ", domain: "\(env.config.autopilotServer):5060 ", password: password,
                                                     transport: tcp ? .tcp : .udp, srtp: .mandatory, allowInsecure: true) {
                lastError = "save blocked: \(blocked)"; return false
            }
            let want: StoredTransport = tcp ? .tcp : .udp
            let ok = await wait(25) { s().profiles.first.map { $0.settings.transport == want && s().registration(of: $0)?.registration == .registered } ?? false }
            let p = s().profiles.first
            let r = p.flatMap { s().registration(of: $0) }
            lastError = "profiles=\(s().profiles.count) title=\(p?.settings.title ?? "-") transport=\(p?.settings.transport.rawValue ?? "-") srtp=\(p?.settings.srtp.rawValue ?? "-") state=\(r.map { "\($0.registration) \($0.lastSIPStatus) \($0.lastReason)" } ?? "none") formOnTop=\(nav?.topViewController is AccountFormViewController)"
            return ok
        case "incall-active":
            return await call("600") != nil
        case "incall-keypad":
            guard await call("600") != nil else { return false }
            try? await Task.sleep(for: .milliseconds(600))
            (window.rootViewController?.topPresented as? InCallViewController)?.showKeypadForScreenshot("123")
            return true
        case "incall-hold":
            guard let id = await call("600") else { return false }
            _ = await env.callKit.setHeld(id, true)
            return await wait(10) { s().calls[id]?.mediaState == .localHold }
        case "incall-transfer":
            guard await call("600") != nil else { return false }
            try? await Task.sleep(for: .milliseconds(600))
            (window.rootViewController?.topPresented as? InCallViewController)?.openTransferForScreenshot("602")
            return true
        case "incall-two":
            guard let first = await call("600") else { return false }
            env.navigation.callScreenMinimized = true
            guard await call("606") != nil else { return false }
            return await wait(10) { s().calls[first]?.mediaState == .localHold }
        default:
            return false
        }
    }
}
#endif
