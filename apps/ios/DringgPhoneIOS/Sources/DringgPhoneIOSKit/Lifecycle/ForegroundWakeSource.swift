import DringgAppCore
import Foundation
import UIKit

/// The iOS counterpart of the Mac's "woke from sleep" source for the shared `NetworkMonitor`: returning to the foreground.
/// iOS suspends the app shortly after it leaves the screen (no push, ADR 0007), so its sockets and registration may be stale
/// when it comes back; the monitor then asks the core to re-register (`handleNetworkChange`, coalesced with path changes).
///
/// Only a *return* counts: a scene-based app also receives `willEnterForeground` once at launch, and treating that as a wake
/// restarted the transports under the very first REGISTER (field defect 2026-11-14: registration stranded, then 408). The
/// handler therefore runs only when the app was in the background since the last foreground.
public final class ForegroundWakeSource: WakeSource, @unchecked Sendable {
    private let lock = NSLock()
    private let center: NotificationCenter
    private var observers: [NSObjectProtocol] = []
    private var wasInBackground = false

    public init(center: NotificationCenter = .default) { self.center = center }

    public func start(_ handler: @escaping @Sendable () -> Void) {
        lock.lock(); defer { lock.unlock() }
        guard observers.isEmpty else { return }
        wasInBackground = false
        observers.append(center.addObserver(forName: UIApplication.didEnterBackgroundNotification, object: nil,
                                            queue: .main) { [weak self] _ in self?.setBackground(true) })
        observers.append(center.addObserver(forName: UIApplication.willEnterForegroundNotification, object: nil,
                                            queue: .main) { [weak self] _ in
            guard let self, self.takeBackground() else { return }
            handler()
        })
    }

    public func stop() {
        lock.lock(); defer { lock.unlock() }
        observers.forEach(center.removeObserver)
        observers = []
        wasInBackground = false
    }

    private func setBackground(_ value: Bool) { lock.lock(); wasInBackground = value; lock.unlock() }

    /// True once per background period.
    private func takeBackground() -> Bool {
        lock.lock(); defer { lock.unlock() }
        let was = wasInBackground
        wasInBackground = false
        return was
    }
}
