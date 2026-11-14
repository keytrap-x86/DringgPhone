import DringgKit
import XCTest
@testable import DringgAppCore

/// `Event.audioState` folded into `AppState.audio` and the notice derived from it (same table as the desktop app).
final class AudioNoticeTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_000_000)
    private func fold(_ events: [Event]) -> AppState { events.reduce(AppState()) { reduce($0, $1, now: t0) } }
    private let ringing = Event.callState(callID: CallID(rawValue: 1), accountID: AccountID(rawValue: 1), state: .ringing,
                                          direction: .outgoing, remoteURI: "sip:600@x", sipStatus: 0, reason: "")
    private func audio(_ s: AudioState, _ r: String? = nil) -> Event { .audioState(state: s, reason: r) }

    func testTransitionsAndNoticeTable() {
        var s = fold([ringing, audio(.opening)])
        XCTAssertEqual(s.audio, .opening)
        XCTAssertEqual(AudioNotice.make(s), AudioNotice(kind: .connecting, text: "Connecting audio\u{2026}", detail: nil))
        s = reduce(s, audio(.open), now: t0)
        XCTAssertEqual(s.audio, .open); XCTAssertNil(AudioNotice.make(s))
        s = reduce(s, audio(.waitingForSession), now: t0)
        XCTAssertEqual(s.audio, .waitingForSession)
        XCTAssertEqual(AudioNotice.make(s)?.text, "Connecting audio\u{2026}")
        XCTAssertEqual(AudioNotice.make(s)?.kind, .connecting)
        s = reduce(s, audio(.failed, "device busy"), now: t0)
        let n = AudioNotice.make(s)
        XCTAssertEqual(n?.kind, .failed)
        XCTAssertEqual(n?.text, "Audio could not be started: device busy")
        XCTAssertTrue(n?.detail?.contains("continues") == true)
        s = reduce(s, audio(.opening), now: t0)
        XCTAssertEqual(AudioNotice.make(s)?.kind, .connecting)   // FAILED -> OPENING (retry)
        s = reduce(s, audio(.closed), now: t0)
        XCTAssertEqual(s.audio, .idle); XCTAssertNil(AudioNotice.make(s))
    }

    func testNoNoticeWithoutALiveCallAndCallsAreUntouched() {
        XCTAssertNil(AudioNotice.make(fold([audio(.failed, "x")])), "no call: nothing to say")
        XCTAssertNil(AudioNotice.make(fold([audio(.waitingForSession)])))
        let withCall = fold([ringing, audio(.failed, "x")])
        XCTAssertNotNil(AudioNotice.make(withCall))
        XCTAssertEqual(withCall.calls.count, 1)
        XCTAssertEqual(withCall.calls[CallID(rawValue: 1)]?.state, .ringing, "a failed device never ends the call")
        let ended = reduce(withCall, .callState(callID: CallID(rawValue: 1), accountID: AccountID(rawValue: 1), state: .ended,
                                                direction: .outgoing, remoteURI: "", sipStatus: 0, reason: ""), now: t0)
        XCTAssertNil(AudioNotice.make(ended), "a stale failure does not linger after the call")
    }

    func testNoneAndUnknownAreIgnoredAndReasonIsUntrusted() {
        let s = fold([ringing, audio(.opening)])
        XCTAssertEqual(reduce(s, audio(.none), now: t0), s)
        XCTAssertEqual(reduce(s, audio(.unknown(42)), now: t0), s)
        let hostile = fold([ringing, audio(.failed, "bad\u{202E}\u{7}\nreason")])
        XCTAssertEqual(AudioNotice.make(hostile)?.text, "Audio could not be started: bad reason")
        XCTAssertEqual(AudioNotice.make(fold([ringing, audio(.failed, "")]))?.text, "Audio could not be started")
        XCTAssertEqual(AudioNotice.make(fold([ringing, audio(.failed, nil)]))?.text, "Audio could not be started")
        let long = fold([ringing, audio(.failed, String(repeating: "a", count: 500))])
        XCTAssertLessThanOrEqual(AudioNotice.make(long)!.text.count, "Audio could not be started: ".count + 121)
    }
}
