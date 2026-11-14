import Foundation

/// Watches the Mac's audio hardware. The core cannot detect hot-plug, so the app does and then asks the core to refresh.
public protocol AudioHardwareMonitor: Sendable {
    /// `onChange` runs on a background queue, already debounced. Calling `start` again replaces the previous callback.
    func start(_ onChange: @escaping @Sendable () -> Void)
    func stop()
}
