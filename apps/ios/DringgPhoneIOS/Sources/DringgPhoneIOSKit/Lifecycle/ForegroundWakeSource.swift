import DringgAppCore
import Foundation
import UIKit

/// The iOS counterpart of the Mac's "woke from sleep" source for the shared `NetworkMonitor`: returning to the foreground.
/// iOS suspends the app shortly after it leaves the screen (no push, ADR 0007), so its sockets and registration may be stale
/// when it comes back; the monitor then asks the core to re-register (`handleNetworkChange`, coalesced with path changes).
public final class ForegroundWakeSource: WakeSource, @unchecked Sendable {
    private let lock = NSLock()
    private var observer: NSObjectProtocol?

    public init() {}

    public func start(_ handler: @escaping @Sendable () -> Void) {
        lock.lock(); defer { lock.unlock() }
        guard observer == nil else { return }
        observer = NotificationCenter.default.addObserver(forName: UIApplication.willEnterForegroundNotification, object: nil,
                                                          queue: .main) { _ in handler() }
    }

    public func stop() {
        lock.lock(); defer { lock.unlock() }
        if let observer { NotificationCenter.default.removeObserver(observer) }
        observer = nil
    }
}
