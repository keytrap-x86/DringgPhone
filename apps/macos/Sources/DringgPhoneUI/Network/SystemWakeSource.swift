import AppKit
import DringgAppCore
import Foundation

/// Posts on `NSWorkspace.didWakeNotification`. The centre and name are injectable for tests.
public final class SystemWakeSource: WakeSource, @unchecked Sendable {
    private let lock = NSLock()
    private let center: NotificationCenter
    private let name: Notification.Name
    private var token: NSObjectProtocol?

    public init(center: NotificationCenter = NSWorkspace.shared.notificationCenter,
                name: Notification.Name = NSWorkspace.didWakeNotification) {
        self.center = center; self.name = name
    }

    public func start(_ handler: @escaping @Sendable () -> Void) {
        lock.lock(); defer { lock.unlock() }
        guard token == nil else { return }
        token = center.addObserver(forName: name, object: nil, queue: nil) { _ in handler() }
    }

    public func stop() {
        lock.lock(); defer { lock.unlock() }
        if let token { center.removeObserver(token) }
        token = nil
    }
}
