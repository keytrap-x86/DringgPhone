import AppKit
import Foundation
import Network

/// Source of path updates. The system implementation wraps `NWPathMonitor`; tests use a fake that emits on demand.
/// The first report after `start` is the current path (not a change).
public protocol NetworkPathSource: Sendable {
    func start(_ handler: @escaping @Sendable (NetworkPathSnapshot) -> Void)
    func stop()
}

/// "The Mac woke from sleep". Paths often look unchanged after wake while the sockets are dead.
public protocol WakeSource: Sendable {
    func start(_ handler: @escaping @Sendable () -> Void)
    func stop()
}

/// `NWPathMonitor` on a private serial queue.
public final class SystemPathSource: NetworkPathSource, @unchecked Sendable {
    private let lock = NSLock()
    private var monitor: NWPathMonitor?
    private let queue = DispatchQueue(label: "org.dringg.phone.network-path", qos: .utility)

    public init() {}

    public func start(_ handler: @escaping @Sendable (NetworkPathSnapshot) -> Void) {
        lock.lock(); defer { lock.unlock() }
        guard monitor == nil else { return }
        let m = NWPathMonitor()
        m.pathUpdateHandler = { handler(NetworkPathSnapshot($0)) }
        m.start(queue: queue)
        monitor = m
    }

    public func stop() {
        lock.lock(); defer { lock.unlock() }
        monitor?.cancel()
        monitor = nil
    }
}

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
