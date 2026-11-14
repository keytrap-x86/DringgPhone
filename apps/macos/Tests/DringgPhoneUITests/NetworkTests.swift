import DringgKit
import XCTest
@testable import DringgPhoneUI

private let wifi = NetworkPathSnapshot(satisfied: true, primary: .wifi, interfaceNames: ["en0"])
private let wifiOtherNames = NetworkPathSnapshot(satisfied: true, primary: .wifi, interfaceNames: ["en0", "utun4"])
private let ethernet = NetworkPathSnapshot(satisfied: true, primary: .wired, interfaceNames: ["en5"])
private let down = NetworkPathSnapshot(satisfied: false, primary: nil, interfaceNames: [])
private let wifiV4Only = NetworkPathSnapshot(satisfied: true, primary: .wifi, interfaceNames: ["en0"], supportsIPv4: true, supportsIPv6: false)
private let wifiV6Only = NetworkPathSnapshot(satisfied: true, primary: .wifi, interfaceNames: ["en0"], supportsIPv4: false, supportsIPv6: true)

final class PathChangePolicyTests: XCTestCase {
    func testClassifierTable() {
        let rows: [(String, NetworkPathSnapshot, NetworkPathSnapshot, Bool)] = [
            ("identical update", wifi, wifi, false),
            ("unsatisfied -> satisfied", down, wifi, true),
            ("satisfied -> unsatisfied", wifi, down, false),
            ("unsatisfied -> unsatisfied", down, down, false),
            ("unsatisfied (other interfaces) -> unsatisfied", down, NetworkPathSnapshot(satisfied: false, primary: .wifi, interfaceNames: ["en0"]), false),
            ("wifi -> ethernet (type and names)", wifi, ethernet, true),
            ("same type, other interface set", wifi, wifiOtherNames, true),
            ("same names, other primary type", wifi, NetworkPathSnapshot(satisfied: true, primary: .other, interfaceNames: ["en0"]), true),
            ("IPv6 lost", wifi, wifiV4Only, true),
            ("IPv4 lost", wifi, wifiV6Only, true),
            ("IPv6 regained", wifiV4Only, wifi, true),
        ]
        for (name, old, new, expected) in rows {
            XCTAssertEqual(PathChangePolicy.shouldTrigger(from: old, to: new), expected, name)
        }
    }

    func testStatus() {
        XCTAssertEqual(wifi.status, .online)
        XCTAssertEqual(down.status, .offline)
    }
}

final class FakePathSource: NetworkPathSource, @unchecked Sendable {
    private let lock = NSLock()
    private var handler: (@Sendable (NetworkPathSnapshot) -> Void)?
    private var _started = 0, _stopped = 0
    var startCount: Int { lock.lock(); defer { lock.unlock() }; return _started }
    var stopCount: Int { lock.lock(); defer { lock.unlock() }; return _stopped }
    func start(_ handler: @escaping @Sendable (NetworkPathSnapshot) -> Void) { lock.lock(); self.handler = handler; _started += 1; lock.unlock() }
    func stop() { lock.lock(); handler = nil; _stopped += 1; lock.unlock() }
    func emit(_ s: NetworkPathSnapshot) { lock.lock(); let h = handler; lock.unlock(); h?(s) }
}

final class FakeWakeSource: WakeSource, @unchecked Sendable {
    private let lock = NSLock()
    private var handler: (@Sendable () -> Void)?
    func start(_ handler: @escaping @Sendable () -> Void) { lock.lock(); self.handler = handler; lock.unlock() }
    func stop() { lock.lock(); handler = nil; lock.unlock() }
    func wake() { lock.lock(); let h = handler; lock.unlock(); h?() }
}

@MainActor
final class NetworkMonitorTests: XCTestCase {
    func waitUntil(_ timeout: TimeInterval = 3, _ cond: @escaping @MainActor () -> Bool) async -> Bool {
        let end = Date().addingTimeInterval(timeout)
        while Date() < end { if cond() { return true }; try? await Task.sleep(nanoseconds: 5_000_000) }
        return cond()
    }

    private func make(coalesce: Duration = .milliseconds(60)) async -> (AppStore, FakeEngine, FakePathSource, FakeWakeSource, NetworkMonitor) {
        let fake = FakeEngine()
        let store = AppStore(factory: { fake })
        await store.start()
        let paths = FakePathSource(), wake = FakeWakeSource()
        let monitor = NetworkMonitor(store: store, paths: paths, wake: wake, coalesce: coalesce)
        monitor.start()
        keepAlive.append(monitor)   // the monitor is only weakly referenced by its sources
        return (store, fake, paths, wake, monitor)
    }
    private var keepAlive: [NetworkMonitor] = []
    private func changes(_ f: FakeEngine) -> Int { f.calls.filter { $0 == "networkChange" }.count }
    private func settle() async { try? await Task.sleep(nanoseconds: 250_000_000) }

    func testFirstReportNeverTriggers() async {
        let (store, fake, paths, _, _) = await make()
        paths.emit(wifi)
        _ = await waitUntil { store.state.network == .online }
        await settle()
        XCTAssertEqual(changes(fake), 0)
        // An unsatisfied first report sets the state but does not trigger either.
        let (store2, fake2, paths2, _, _) = await make()
        paths2.emit(down)
        let off = await waitUntil { store2.state.network == .offline }
        XCTAssertTrue(off)
        await settle()
        XCTAssertEqual(changes(fake2), 0)
    }

    func testIdenticalUpdatesDoNotTrigger() async {
        let (_, fake, paths, _, _) = await make()
        paths.emit(wifi); paths.emit(wifi); paths.emit(wifi)
        await settle()
        XCTAssertEqual(changes(fake), 0)
    }

    func testOfflineThenOnlineSetsStateAndTriggersOnce() async {
        let (store, fake, paths, _, monitor) = await make()
        paths.emit(wifi)
        paths.emit(down)
        let off = await waitUntil { store.state.network == .offline }
        XCTAssertTrue(off)
        await settle()
        XCTAssertEqual(changes(fake), 0, "going offline does not call the core")
        paths.emit(wifi)
        let on = await waitUntil { store.state.network == .online }
        XCTAssertTrue(on)
        let called = await waitUntil { self.changes(fake) == 1 }
        XCTAssertTrue(called)
        await settle()
        XCTAssertEqual(changes(fake), 1)
        XCTAssertEqual(monitor.triggerCount, 1)
    }

    func testBurstIsCoalescedIntoOneCall() async {
        let (_, fake, paths, wake, _) = await make(coalesce: .milliseconds(150))
        paths.emit(wifi)
        paths.emit(ethernet); paths.emit(wifi); paths.emit(wifiV4Only); paths.emit(wifi)
        wake.wake()
        let called = await waitUntil { self.changes(fake) >= 1 }
        XCTAssertTrue(called)
        await settle(); await settle()
        XCTAssertEqual(changes(fake), 1)
        // A later change starts a new window.
        paths.emit(ethernet)
        let again = await waitUntil { self.changes(fake) == 2 }
        XCTAssertTrue(again)
    }

    func testWakeCallsOnce() async {
        let (_, fake, paths, wake, _) = await make()
        paths.emit(wifi)
        wake.wake()
        let called = await waitUntil { self.changes(fake) == 1 }
        XCTAssertTrue(called)
        await settle()
        XCTAssertEqual(changes(fake), 1)
    }

    func testWakeWhileOfflineIsSkipped() async {
        let (_, fake, paths, wake, _) = await make()
        paths.emit(wifi); paths.emit(down)
        wake.wake()
        await settle()
        XCTAssertEqual(changes(fake), 0)
    }

    func testStopStopsSources() async {
        let (_, fake, paths, wake, monitor) = await make()
        paths.emit(wifi)
        monitor.stop()
        XCTAssertEqual(paths.stopCount, 1)
        wake.wake(); paths.emit(ethernet)
        await settle()
        XCTAssertEqual(changes(fake), 0)
    }

    func testWakeNotificationSource() async {
        let center = NotificationCenter()
        let name = Notification.Name("test.didWake")
        let source = SystemWakeSource(center: center, name: name)
        final class Counter: @unchecked Sendable { let l = NSLock(); var n = 0; func inc() { l.lock(); n += 1; l.unlock() } }
        let counter = Counter()
        source.start { counter.inc() }
        center.post(name: name, object: nil)
        XCTAssertEqual(counter.n, 1)
        source.stop()
        center.post(name: name, object: nil)
        XCTAssertEqual(counter.n, 1)
    }

    func testNetworkStateInStoreAndOnStateChange() async {
        let (store, _, _, _, _) = await make()
        var seen: [NetworkStatus] = []
        store.onStateChange = { _, new in seen.append(new.network) }
        XCTAssertEqual(store.state.network, .online)
        store.setNetwork(.offline); store.setNetwork(.offline); store.setNetwork(.online)
        XCTAssertEqual(seen, [.offline, .online], "no change, no notification")
        var s = AppState()
        XCTAssertEqual(s.network, .online)
        s.setNetwork(.offline)
        XCTAssertEqual(s.network, .offline)
        // Engine events leave the network state alone.
        s = reduce(s, .registration(accountID: AccountID(rawValue: 1), state: .failed, sipStatus: 503, reason: "x"), now: Date())
        XCTAssertEqual(s.network, .offline)
    }

    func testNetworkChangeWithoutEngineIsHarmless() async {
        let store = AppStore(factory: { FakeEngine() })
        await store.handleNetworkChange()   // not started: no client, no crash
        XCTAssertNil(store.lastError)
    }
}

final class RegistrationNoticeTests: XCTestCase {
    typealias K = RegistrationNotice.Kind
    func notice(_ s: RegistrationState, _ status: Int32, _ reason: String = "", _ n: NetworkStatus = .online) -> RegistrationNotice? {
        RegistrationNotice.make(state: s, sipStatus: status, reason: reason, network: n)
    }

    func testAuthRejectionsAreNotPromisedARetry() {
        for code: Int32 in [401, 403, 407] {
            let n = notice(.failed, code, "Forbidden")
            XCTAssertEqual(n?.kind, .rejected, "\(code)")
            XCTAssertEqual(n?.text, "Sign-in rejected \u{2014} check the username and password")
            XCTAssertEqual(n?.actions, [.edit, .tryAgain])
            XCTAssertFalse(n?.text.lowercased().contains("retry") ?? true)
            XCTAssertFalse(n?.text.lowercased().contains("retrying") ?? true)
        }
    }

    func testOtherFailuresRetryAutomatically() {
        let a = notice(.failed, 503, "Service Unavailable")
        XCTAssertEqual(a?.kind, .willRetry)
        XCTAssertEqual(a?.text, "SIP 503 Service Unavailable \u{2014} will retry automatically")
        XCTAssertEqual(a?.actions, [])
        XCTAssertEqual(notice(.failed, 408, "Request Timeout")?.text, "SIP 408 Request Timeout \u{2014} will retry automatically")
        XCTAssertEqual(notice(.failed, 404)?.text, "SIP 404 \u{2014} will retry automatically")
        XCTAssertEqual(notice(.failed, 0, "connection to the registrar lost")?.text,
                       "Connection to the registrar lost \u{2014} will retry automatically")
        XCTAssertEqual(notice(.failed, 0)?.text, "Could not reach the server \u{2014} will retry automatically")
    }

    func testOfflineTakesPrecedence() {
        for (state, status): (RegistrationState, Int32) in [(.failed, 503), (.failed, 401), (.failed, 0), (.inProgress, 0), (.registered, 200)] {
            let n = notice(state, status, "x", .offline)
            XCTAssertEqual(n?.kind, .offline)
            XCTAssertEqual(n?.text, "No network connection")
            XCTAssertEqual(n?.actions, [])
        }
        XCTAssertNil(notice(.none, 0, "", .offline), "an account the user switched off needs no notice")
    }

    func testNoNoticeWhenHealthy() {
        XCTAssertNil(notice(.registered, 200, "OK"))
        XCTAssertNil(notice(.inProgress, 0))
        XCTAssertNil(notice(.none, 0))
        XCTAssertNil(notice(.unknown(99), 0))
    }

    func testPillWhileOffline() {
        let p = RegistrationPresentation.make(state: .failed, sipStatus: 503, reason: "x", network: .offline)
        XCTAssertEqual(p.text, "No network")
        XCTAssertEqual(RegistrationPresentation.make(state: .none, sipStatus: 0, reason: "", network: .offline).text, "Not registered")
        XCTAssertEqual(RegistrationPresentation.make(state: .failed, sipStatus: 503, reason: "x").text, "Failed: 503")
    }

    func testMenuBarStatusWhileOffline() {
        var s = AppState()
        s.accountAdded(AccountID(rawValue: 1), config: AccountSummary(AccountConfiguration(username: "u", domain: "d")))
        s = reduce(s, .registration(accountID: AccountID(rawValue: 1), state: .registered, sipStatus: 200, reason: "OK"), now: Date())
        func status(_ s: AppState) -> String? {
            for i in MenuBarModel.items(for: s) { if case .account(_, let st) = i { return st } }
            return nil
        }
        XCTAssertEqual(status(s), "Registered")
        s.setNetwork(.offline)
        XCTAssertEqual(status(s), "No network")
    }
}

final class ConnectionLostPresentationTests: XCTestCase {
    func ended(_ status: Int32, _ reason: String, connected: Bool = true) -> StatePresentation {
        CallPresentation.make(CallPresentationInput(state: .ended, sipStatus: status, reason: reason, wasConnected: connected))
    }

    func testMediaGuardEndIsConnectionLost() {
        let p = ended(408, "no media after network change")
        XCTAssertEqual(p.text, "Call ended \u{2014} connection lost")
        XCTAssertEqual(p.color, DGColor.stateError)
        XCTAssertEqual(ended(408, " No Media After Network Change ").text, "Call ended \u{2014} connection lost")
    }

    func testOtherEndsAreUnchanged() {
        XCTAssertEqual(ended(408, "Request Timeout").text, "Failed: 408 Request Timeout", "a plain 408 is still a failure")
        XCTAssertEqual(ended(503, "no media after network change").text, "Failed: 503 no media after network change")
        XCTAssertEqual(ended(0, "").text, "Call ended")
        XCTAssertEqual(ended(486, "Busy Here").text, "Busy")
        XCTAssertTrue(CallEndReason.isConnectionLost(sipStatus: 408, reason: CallEndReason.mediaLostReason))
        XCTAssertFalse(CallEndReason.isConnectionLost(sipStatus: 0, reason: CallEndReason.mediaLostReason))
    }

    @MainActor func testCardStaysUntilDismissed() {
        var s = AppState()
        let id = CallID(rawValue: 5)
        s = reduce(s, .callState(callID: id, accountID: AccountID(rawValue: 1), state: .active, direction: .outgoing, remoteURI: "sip:600@x", sipStatus: 200, reason: ""), now: Date())
        s = reduce(s, .callState(callID: id, accountID: AccountID(rawValue: 1), state: .ended, direction: .outgoing, remoteURI: "sip:600@x", sipStatus: 408, reason: "no media after network change"), now: Date())
        let card = CallCardPresentation.make(s.calls[id]!, accountTitle: nil)
        XCTAssertEqual(card.state.text, "Call ended \u{2014} connection lost")
        XCTAssertNil(card.autoDismissAfter)
        XCTAssertEqual(card.actions, [.dismiss])
    }
}
