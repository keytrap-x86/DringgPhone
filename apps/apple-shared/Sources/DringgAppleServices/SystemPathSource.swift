import DringgAppCore
import Foundation
import Network

/// `NWPathMonitor` on a private serial queue.
public final class SystemPathSource: NetworkPathSource, @unchecked Sendable {
    private let lock = NSLock()
    private var monitor: NWPathMonitor?
    private let queue = DispatchQueue(label: "org.dringg.phone.network-path", qos: .utility)

    public init() {}

    deinit {
        monitor?.cancel()
    }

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
