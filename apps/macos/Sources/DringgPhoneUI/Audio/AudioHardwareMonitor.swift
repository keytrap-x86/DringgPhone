import CoreAudio
import Foundation

/// Watches the Mac's audio hardware. The core cannot detect hot-plug, so the app does and then asks the core to refresh.
public protocol AudioHardwareMonitor: Sendable {
    /// `onChange` runs on a background queue, already debounced. Calling `start` again replaces the previous callback.
    func start(_ onChange: @escaping @Sendable () -> Void)
    func stop()
}

/// CoreAudio property listeners on the device list and on the default input and output device. Bursts of
/// notifications (a plugged headset triggers several) are collapsed into one callback after `debounce` seconds.
public final class CoreAudioHardwareMonitor: AudioHardwareMonitor, @unchecked Sendable {
    static let selectors: [AudioObjectPropertySelector] = [
        kAudioHardwarePropertyDevices, kAudioHardwarePropertyDefaultInputDevice, kAudioHardwarePropertyDefaultOutputDevice,
    ]
    private let queue = DispatchQueue(label: "org.dringg.phone.audio-hardware-monitor")
    private let debounce: TimeInterval
    // All state below is touched only on `queue`.
    private var listener: AudioObjectPropertyListenerBlock?
    private var callback: (@Sendable () -> Void)?
    private var pending: DispatchWorkItem?

    public init(debounce: TimeInterval = 0.3) { self.debounce = debounce }

    deinit { removeListeners() }

    private func address(_ selector: AudioObjectPropertySelector) -> AudioObjectPropertyAddress {
        AudioObjectPropertyAddress(mSelector: selector, mScope: kAudioObjectPropertyScopeGlobal, mElement: kAudioObjectPropertyElementMain)
    }

    public func start(_ onChange: @escaping @Sendable () -> Void) {
        queue.sync {
            callback = onChange
            guard listener == nil else { return }
            let block: AudioObjectPropertyListenerBlock = { [weak self] _, _ in self?.hardwareChanged() }
            listener = block
            for s in Self.selectors {
                var a = address(s)
                AudioObjectAddPropertyListenerBlock(AudioObjectID(kAudioObjectSystemObject), &a, queue, block)
            }
        }
    }

    public func stop() { queue.sync { removeListeners() } }

    private func removeListeners() {
        pending?.cancel(); pending = nil
        callback = nil
        guard let block = listener else { return }
        listener = nil
        for s in Self.selectors {
            var a = address(s)
            AudioObjectRemovePropertyListenerBlock(AudioObjectID(kAudioObjectSystemObject), &a, queue, block)
        }
    }

    /// Runs on `queue` (CoreAudio delivers the listener there).
    func hardwareChanged() {
        pending?.cancel()
        let item = DispatchWorkItem { [weak self] in
            guard let self, let cb = self.callback else { return }
            self.pending = nil
            cb()
        }
        pending = item
        queue.asyncAfter(deadline: .now() + debounce, execute: item)
    }

    /// Test hook: behaves like one CoreAudio notification.
    func simulateNotificationForTesting() { queue.async { self.hardwareChanged() } }
    var isListeningForTesting: Bool { queue.sync { listener != nil } }
}
