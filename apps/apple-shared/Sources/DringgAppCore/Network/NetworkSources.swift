import Foundation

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
