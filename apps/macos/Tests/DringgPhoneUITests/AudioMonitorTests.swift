import DringgAppCore
import XCTest
@testable import DringgPhoneUI

final class CoreAudioMonitorTests: XCTestCase {
    func testDebouncesBurstIntoOneCallbackOffMainThread() async throws {
        let m = CoreAudioHardwareMonitor(debounce: 0.1)
        let count = Counter()
        m.start { count.hit(main: Thread.isMainThread) }
        XCTAssertTrue(m.isListeningForTesting, "real CoreAudio listeners are installed")
        for _ in 0..<5 { m.simulateNotificationForTesting() }
        try await Task.sleep(nanoseconds: 500_000_000)
        XCTAssertEqual(count.total, 1)
        XCTAssertFalse(count.onMain)
        m.stop()
        XCTAssertFalse(m.isListeningForTesting)
        m.simulateNotificationForTesting()
        try await Task.sleep(nanoseconds: 300_000_000)
        XCTAssertEqual(count.total, 1, "nothing after stop")
    }
}

final class Counter: @unchecked Sendable {
    private let lock = NSLock(); private var n = 0; private var main = false
    func hit(main m: Bool) { lock.lock(); n += 1; main = main || m; lock.unlock() }
    var total: Int { lock.lock(); defer { lock.unlock() }; return n }
    var onMain: Bool { lock.lock(); defer { lock.unlock() }; return main }
}
