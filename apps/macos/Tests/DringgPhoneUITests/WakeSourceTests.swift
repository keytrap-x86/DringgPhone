import DringgAppCore
import XCTest
@testable import DringgPhoneUI

@MainActor
final class NetworkMonitorTests: XCTestCase {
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
}
