import AppKit
import DringgAppCore
import DringgKit
import XCTest
@testable import DringgPhoneUI

@MainActor
final class RingtoneControllerTests: XCTestCase {
    private func state(_ calls: [(Int32, CallState, CallDirection)]) -> AppState {
        var state = AppState()
        state.engine = .running
        for (id, phase, direction) in calls {
            state = reduce(state, .callState(callID: CallID(rawValue: id), accountID: AccountID(rawValue: 1),
                                             state: phase, direction: direction, remoteURI: "sip:caller@example.com",
                                             sipStatus: 0, reason: ""), now: Date())
        }
        return state
    }

    func testOnlyIncomingCallsRingAndRepeatedUpdatesDoNotRestart() {
        let player = RecordingRingtone()
        let ringtone = RingtoneController(playback: player)
        ringtone.update(state([(1, .ringing, .outgoing)]))
        XCTAssertEqual(player.operations, [])
        let incoming = state([(2, .incoming, .incoming)])
        ringtone.update(incoming)
        ringtone.update(incoming)
        ringtone.update(state([(2, .incoming, .incoming), (3, .incoming, .incoming)]))
        XCTAssertEqual(player.operations, ["start"])
        ringtone.update(state([(2, .active, .incoming), (3, .incoming, .incoming)]))
        XCTAssertEqual(player.operations, ["start"], "the second caller is still waiting")
        ringtone.update(state([(2, .active, .incoming), (3, .ended, .incoming)]))
        XCTAssertEqual(player.operations, ["start", "stop"])
    }

    func testAcceptedIntentStopsBeforeTheCallStateChanges() {
        let player = RecordingRingtone()
        let ringtone = RingtoneController(playback: player)
        var incoming = state([(1, .incoming, .incoming)])
        ringtone.update(incoming)
        incoming.calls[CallID(rawValue: 1)]?.userHandled = true
        ringtone.update(incoming)
        XCTAssertEqual(player.operations, ["start", "stop"])
    }

    func testCancellationEngineStopAndShutdownStopPlayback() {
        let player = RecordingRingtone()
        let ringtone = RingtoneController(playback: player)
        var incoming = state([(1, .incoming, .incoming)])
        ringtone.update(incoming)
        ringtone.update(state([]))
        ringtone.update(incoming)
        incoming.engine = .stopped
        ringtone.update(incoming)
        incoming.engine = .running
        ringtone.update(incoming)
        ringtone.shutdown()
        ringtone.update(incoming)
        ringtone.shutdown()
        XCTAssertEqual(player.operations, ["start", "stop", "start", "stop", "start", "stop"])
    }

    func testBundledRingtoneCanBeDecodedWithoutPlayingIt() throws {
        let url = try XCTUnwrap(SystemRingtonePlayback.resourceURL)
        let sound = try XCTUnwrap(NSSound(contentsOf: url, byReference: true))
        XCTAssertGreaterThan(sound.duration, 8)
        XCTAssertLessThan(sound.duration, 10)
    }
}

@MainActor
private final class RecordingRingtone: RingtonePlayback {
    var operations: [String] = []
    func start() -> Bool { operations.append("start"); return true }
    func stop() { operations.append("stop") }
}
