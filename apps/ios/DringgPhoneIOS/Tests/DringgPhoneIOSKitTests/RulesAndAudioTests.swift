import CallKit
import DringgAppCore
import DringgKit
import XCTest
@testable import DringgPhoneIOSKit

@MainActor
final class CallKitRulesTests: XCTestCase {
    func testProviderUsesTheBundledCustomRingtone() throws {
        // CallKit rejects an app-only filename in the package's xctest host, which has no app resource phase.
        // This assertion applies when the test is hosted by the app that actually bundles the WAV.
        guard Bundle.main.url(forResource: "ringtone", withExtension: "wav") != nil else {
            throw XCTSkip("The package test host does not bundle the app-only ringtone.wav resource.")
        }
        XCTAssertEqual(SystemCallProvider.configuration().ringtoneSound, "ringtone.wav")
    }

    private func call(_ dir: CallDirection, connected: Bool, status: Int32, reason: String = "", transferred: Bool = false) -> CallInfo {
        var s = AppState()
        let id = CallID(rawValue: 1)
        let ev = { (st: CallState, code: Int32, r: String) in
            Event.callState(callID: id, accountID: account, state: st, direction: dir, remoteURI: "sip:a@b", sipStatus: code, reason: r)
        }
        s = reduce(s, ev(dir == .incoming ? .incoming : .dialing, 0, ""), now: Date())
        if connected { s = reduce(s, ev(.active, 200, ""), now: Date()) }
        if transferred {
            s = reduce(s, .callTransfer(accountID: account, callID: id, state: .requested, sipStatus: 0, reason: ""), now: Date())
            s = reduce(s, .callTransfer(accountID: account, callID: id, state: .succeeded, sipStatus: 200, reason: ""), now: Date())
        }
        s = reduce(s, ev(.ended, status, reason), now: Date())
        return s.calls[id]!
    }

    func testEndedReasonTable() {
        let table: [(CallInfo, CallEndedReason, String)] = [
            (call(.incoming, connected: false, status: 487), .unanswered, "caller cancelled: missed"),
            (call(.incoming, connected: false, status: 0), .unanswered, "no status"),
            (call(.incoming, connected: false, status: 200), .answeredElsewhere, "completed elsewhere"),
            (call(.incoming, connected: false, status: 603), .declinedElsewhere, "declined elsewhere"),
            (call(.incoming, connected: true, status: 200), .remoteEnded, "BYE after answer"),
            (call(.outgoing, connected: true, status: 0), .remoteEnded, "BYE"),
            (call(.outgoing, connected: true, status: 408, reason: CallEndReason.mediaLostReason), .failed, "connection lost"),
            (call(.outgoing, connected: true, status: 500), .failed, "error after connect"),
            (call(.outgoing, connected: true, status: 200, transferred: true), .remoteEnded, "handed over by our transfer"),
            (call(.outgoing, connected: false, status: 486), .remoteEnded, "busy"),
            (call(.outgoing, connected: false, status: 603), .remoteEnded, "declined"),
            (call(.outgoing, connected: false, status: 480), .unanswered, "unavailable"),
            (call(.outgoing, connected: false, status: 408), .unanswered, "no answer"),
            (call(.outgoing, connected: false, status: 404), .failed, "not found"),
            (call(.outgoing, connected: false, status: 0), .failed, "transport failure"),
        ]
        for (c, expected, why) in table { XCTAssertEqual(CallKitRules.endedReason(for: c), expected, why) }
    }

    func testRejectStatusAndLimits() {
        XCTAssertEqual(CallKitRules.rejectStatus(for: .filteredByDoNotDisturb), 480)
        XCTAssertEqual(CallKitRules.rejectStatus(for: .filteredByBlockList), 603)
        XCTAssertEqual(CallKitRules.rejectStatus(for: .maximumCallGroupsReached), 486)
        XCTAssertEqual(CallKitRules.rejectStatus(for: .unentitled), 480)
        XCTAssertEqual(CallKitRules.maximumCallGroups, Engine.maxCalls)
        XCTAssertEqual(CallKitRules.maximumCallsPerCallGroup, 1)
    }

    func testHandleKinds() {
        XCTAssertEqual(CallHandle.make("+33 1 23").kind, .generic, "spaces are not part of a dialable number")
        XCTAssertEqual(CallHandle.make("+33123").kind, .phoneNumber)
        XCTAssertEqual(CallHandle.make("*86#").kind, .phoneNumber)
        XCTAssertEqual(CallHandle.make("#").kind, .generic)
        XCTAssertEqual(CallHandle.make("alice").kind, .generic)
        XCTAssertEqual(CallHandle.make("sip:600@pbx.example").kind, .generic)
    }

    func testDisplayUpdateUsesSanitisedRemoteNames() {
        var s = AppState()
        let id = CallID(rawValue: 3)
        s = reduce(s, .callState(callID: id, accountID: account, state: .incoming, direction: .incoming,
                                 remoteURI: "\"Bob\u{202E}\" <sip:600@pbx.example;transport=udp>", sipStatus: 0, reason: ""), now: Date())
        let u = CallDisplayUpdate.make(s.calls[id]!)
        XCTAssertEqual(u.handle.kind, .generic)
        XCTAssertEqual(u.handle.value, "600@pbx.example")
        XCTAssertEqual(u.callerName, "Bob")
        XCTAssertFalse(u.supportsGrouping || u.supportsUngrouping || u.hasVideo)
        XCTAssertTrue(u.supportsHolding && u.supportsDTMF)
    }
}

@MainActor
final class AudioSessionCoordinatorTests: XCTestCase {
    private func make(_ session: FakeSession?, live: Bool = true) -> (AudioSessionCoordinator, RecordingSwitch) {
        let sw = RecordingSwitch()
        return (AudioSessionCoordinator(session: session, engine: sw, hasLiveCalls: { live }), sw)
    }

    func testPrepareConfiguresWithoutActivating() async {
        let s = FakeSession()
        let (c, sw) = make(s)
        c.prepareForCall()
        await c.settle()
        XCTAssertEqual(s.log, ["configure"])
        let calls = await sw.calls
        XCTAssertEqual(calls, [])
    }

    func testCallKitActivationDrivesTheEngineInOrder() async {
        let (c, sw) = make(FakeSession())
        c.callKitDidActivate(); c.callKitDidDeactivate(); c.callKitDidActivate()
        await c.settle()
        let calls = await sw.calls
        XCTAssertEqual(calls, [true, false, true])
        XCTAssertTrue(c.callKitActive && c.engineActive)
    }

    func testInterruptionWithoutCallKitDeactivationReactivatesItself() async {
        let s = FakeSession()
        let (c, sw) = make(s)
        c.callKitDidActivate()
        c.interruptionBegan()
        c.interruptionEnded(shouldResume: true)
        await c.settle()
        let calls = await sw.calls
        XCTAssertEqual(calls, [true, false, true])
        XCTAssertEqual(s.log, ["setActive true"])
    }

    func testInterruptionWhereCallKitDeactivatedWaitsForDidActivate() async {
        let s = FakeSession()
        let (c, sw) = make(s)
        c.callKitDidActivate()
        c.interruptionBegan()
        c.callKitDidDeactivate()
        c.interruptionEnded(shouldResume: true)
        await c.settle()
        var calls = await sw.calls
        XCTAssertEqual(calls, [true, false, false])
        XCTAssertEqual(s.log, [], "the app does not grab the session back itself")
        c.callKitDidActivate()
        await c.settle()
        calls = await sw.calls
        XCTAssertEqual(calls.last, true)
    }

    func testInterruptionEndedWithoutResumeOrCallsDoesNothing() async {
        for (resume, live) in [(false, true), (true, false)] {
            let s = FakeSession()
            let (c, sw) = make(s, live: live)
            c.callKitDidActivate(); c.interruptionBegan(); c.interruptionEnded(shouldResume: resume)
            await c.settle()
            let calls = await sw.calls
            XCTAssertEqual(calls, [true, false])
        }
    }

    func testFailedReactivationKeepsTheEngineInactive() async {
        let s = FakeSession()
        s.failActivate = true
        let (c, sw) = make(s)
        c.callKitDidActivate(); c.interruptionBegan(); c.interruptionEnded(shouldResume: true)
        await c.settle()
        let calls = await sw.calls
        XCTAssertEqual(calls, [true, false])
        XCTAssertFalse(c.engineActive)
    }

    func testRouteChangesRestartOnlyForACategoryChangeWhileActive() async {
        let (c, sw) = make(FakeSession())
        c.routeChanged(.categoryChange)               // inactive: nothing
        c.callKitDidActivate()
        c.routeChanged(.newDevice)
        c.routeChanged(.oldDeviceUnavailable)
        c.routeChanged(.categoryChange)
        await c.settle()
        let calls = await sw.calls
        XCTAssertEqual(calls, [true, false, true])
    }

    func testMediaServicesResetReconfiguresAndRestarts() async {
        let s = FakeSession()
        let (c, sw) = make(s)
        c.mediaServicesWereReset()                    // idle: reconfigure only
        c.callKitDidActivate()
        c.mediaServicesWereReset()
        await c.settle()
        let calls = await sw.calls
        XCTAssertEqual(calls, [true, false, true])
        XCTAssertEqual(s.log, ["configure", "configure"])
    }

    func testProviderResetDeactivates() async {
        let (c, sw) = make(FakeSession())
        c.callKitDidActivate(); c.providerDidReset()
        await c.settle()
        let calls = await sw.calls
        XCTAssertEqual(calls, [true, false])
        XCTAssertFalse(c.callKitActive)
    }

    func testSpeakerAndNullAudio() async throws {
        let s = FakeSession()
        let (c, _) = make(s)
        XCTAssertTrue(c.routeControlAvailable)
        try c.setSpeaker(true)
        XCTAssertTrue(c.route.speakerActive)
        XCTAssertEqual(s.log, ["speaker true"])
        // null audio: no AVAudioSession at all, but the engine switch still follows CallKit
        let (n, sw) = make(nil)
        XCTAssertFalse(n.routeControlAvailable)
        n.prepareForCall()
        try n.setSpeaker(true)
        n.callKitDidActivate()
        await n.settle()
        let calls = await sw.calls
        XCTAssertEqual(calls, [true])
    }
}

final class LinkAndLaunchTests: XCTestCase {
    func testDialLinks() {
        let table: [(String, String?)] = [
            ("tel:+1-555-123-4567", "+15551234567"),
            ("tel:+33%20612%2034%2056", "+336123456"),
            ("tel:600;phone-context=example.com", "600"),
            ("tel://600", "600"),
            ("tel:*21#", "*21#"),
            ("tel:600%3Bphone-context=evil.com", nil),
            ("tel:%0A600", nil),
            ("tel:600%ZZ", nil),
            ("tel:12+34", nil),
            ("tel:1-800-FLOWERS", nil),
            ("sip:600@127.0.0.1:5060", "sip:600@127.0.0.1:5060"),
            ("sip:example.com", "sip:example.com"),
            ("SIP:alice@example.com;transport=tcp", "sip:alice@example.com"),
            ("sip:alice@example.com;maddr=192.0.2.1", "sip:alice@example.com"),
            ("sip:alice@example.com%3Bmaddr=192.0.2.1", nil),
            ("sip:alice@example.com%3FSubject=hi", nil),
            ("sip:alice:secret@example.com", "sip:alice@example.com"),
            ("sip:+1-555;phone-context=x@example.com", "sip:+1-555;phone-context=x@example.com"),
            ("sip:alice@[2001:db8::1]:5060", "sip:alice@[2001:db8::1]:5060"),
            ("sip:alice@[2001:db8::1];maddr=192.0.2.1", "sip:alice@[2001:db8::1]"),
            ("sips:bob@example.com?subject=hi&priority=urgent", "sips:bob@example.com"),
            ("sip:%0Aalice%0D@example.com", nil),
            ("sip:alice@example.com\r\nVia: evil", nil),
            ("sip:alice@exämple.com", nil),
            ("sip:alice@\u{202E}moc.elpmaxe", nil),
            ("sip:alice@%C3%A4.com", nil),
            ("sip:al%ZZice@example.com", nil),
            ("sip:alice@example.com%", nil),
            ("sip:alice@example.com:0", nil),
            ("sip:alice@example.com:65536", nil),
            ("sip:alice@[fe80::1%25eth0]", nil),
            ("sip:alice@[1.2.3.4]", nil),
            ("sip:@example.com", nil),
            ("sip:a<b>@example.com", nil),
            ("sip:", nil), ("tel:", nil), ("tel:;x=1", nil),
            ("http://example.com", nil), ("mailto:a@b", nil), ("600", nil),
        ]
        for (raw, expected) in table { XCTAssertEqual(DialLink.destination(fromString: raw), expected, raw) }
        let long = "sip:" + String(repeating: "a", count: 400) + "@x"
        XCTAssertEqual(DialLink.destination(fromString: long)?.count, DialLink.maxLength)
    }

    func testLaunchConfiguration() {
        let sim = LaunchConfiguration.parse(environment: [:], arguments: [], simulator: true)
        XCTAssertTrue(sim.nullAudio, "the simulator always runs with null audio")
        XCTAssertFalse(sim.autopilot)
        let device = LaunchConfiguration.parse(environment: ["DRINGG_AUTOPILOT": "1", "DRINGG_CALLKIT": "loopback",
                                                             "DRINGG_SCREENSHOT_SCENE": "keypad"], arguments: [], simulator: false)
        XCTAssertFalse(device.nullAudio)
        XCTAssertFalse(device.autopilot, "never on a device")
        XCTAssertFalse(device.loopbackCallKit)
        XCTAssertNil(device.screenshotScene)
        XCTAssertTrue(LaunchConfiguration.parse(environment: [:], arguments: ["app", "-DringgNullAudio", "YES"], simulator: false).nullAudio)
        XCTAssertTrue(LaunchConfiguration.parse(environment: ["DRINGG_NULL_AUDIO": "1"], arguments: [], simulator: false).nullAudio)
        let ap = LaunchConfiguration.parse(environment: ["DRINGG_AUTOPILOT": "yes", "DRINGG_AUTOPILOT_PASSWORD": "pw", "DRINGG_CALLKIT": "loopback"],
                                           arguments: [], simulator: true)
        XCTAssertTrue(ap.autopilot && ap.loopbackCallKit)
        XCTAssertEqual(ap.autopilotPassword, "pw")
        XCTAssertEqual(ap.autopilotServer, "127.0.0.1")
    }

    func testEngineConfigurationForIOS() {
        let c = IOSEngineSetup.configuration(nullAudio: true, databasePath: "/tmp/x.sqlite")
        XCTAssertEqual(c.audioSessionMode, .appControlled)
        XCTAssertTrue(c.enableTLS)
        XCTAssertEqual(c.tlsTrustMode, .system)
        XCTAssertNil(c.tlsCAFile)
        XCTAssertFalse(c.tlsInsecureSkipVerify)
        XCTAssertTrue(c.dnsServers.isEmpty, "the core reads the resolvers through libresolv")
        XCTAssertEqual(c.userAgent, "DringgPhone-iOS")
        XCTAssertTrue(c.nullAudio)
        XCTAssertEqual(c.databasePath, "/tmp/x.sqlite")
    }
}
