import UIKit
import XCTest
@testable import DringgPhoneIOSKit

/// Field defect 2026-11-14: the launch-time `willEnterForeground` of a scene-based app was treated as a wake and restarted
/// the transports under the first REGISTER.
@MainActor
final class ForegroundWakeSourceTests: XCTestCase {
    private final class Counter: @unchecked Sendable {
        private let lock = NSLock(); private var n = 0
        func hit() { lock.lock(); n += 1; lock.unlock() }
        var value: Int { lock.lock(); defer { lock.unlock() }; return n }
    }

    func testLaunchForegroundIsNotAWake() {
        let center = NotificationCenter(), source = ForegroundWakeSource(center: center), count = Counter()
        source.start { count.hit() }
        center.post(name: UIApplication.willEnterForegroundNotification, object: nil)
        XCTAssertEqual(count.value, 0, "the first foreground after launch is not a return")
        center.post(name: UIApplication.willEnterForegroundNotification, object: nil)
        XCTAssertEqual(count.value, 0)
    }

    func testReturnFromBackgroundWakesOncePerBackgroundPeriod() {
        let center = NotificationCenter(), source = ForegroundWakeSource(center: center), count = Counter()
        source.start { count.hit() }
        center.post(name: UIApplication.willEnterForegroundNotification, object: nil)   // launch
        center.post(name: UIApplication.didEnterBackgroundNotification, object: nil)
        center.post(name: UIApplication.willEnterForegroundNotification, object: nil)
        XCTAssertEqual(count.value, 1)
        center.post(name: UIApplication.willEnterForegroundNotification, object: nil)
        XCTAssertEqual(count.value, 1, "no second wake without a new background period")
        center.post(name: UIApplication.didEnterBackgroundNotification, object: nil)
        center.post(name: UIApplication.willEnterForegroundNotification, object: nil)
        XCTAssertEqual(count.value, 2)
    }

    func testStopForgetsBackgroundAndObservers() {
        let center = NotificationCenter(), source = ForegroundWakeSource(center: center), count = Counter()
        source.start { count.hit() }
        center.post(name: UIApplication.didEnterBackgroundNotification, object: nil)
        source.stop()
        center.post(name: UIApplication.willEnterForegroundNotification, object: nil)
        XCTAssertEqual(count.value, 0)
        source.start { count.hit() }
        center.post(name: UIApplication.willEnterForegroundNotification, object: nil)
        XCTAssertEqual(count.value, 0, "a restart begins without a background period")
    }
}
