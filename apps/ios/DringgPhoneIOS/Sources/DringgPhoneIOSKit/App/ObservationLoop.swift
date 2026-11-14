import Foundation
import Observation

/// THE observation pattern of the iOS app (UIKit + `@Observable`; iOS 17 has no automatic UIKit observation tracking):
///
///     private var observation: ObservationLoop?
///     override func viewDidLoad() { ...; observation = ObservationLoop { [weak self] in self?.render() } }
///
/// `render()` reads the shared models (`AppStore`, `DialPadModel`, `HistoryModel`, ...) and updates the views. The loop runs it
/// inside `withObservationTracking`; any change to a property it read schedules ONE re-render on the main actor (changes
/// made in the same main-actor turn are coalesced, because tracking fires once and is re-armed by the re-render). Rendering
/// is idempotent: views are set from the display model, never incrementally patched. The loop stops when cancelled or when
/// its owner is gone (the closure's weak capture makes `render` a no-op and nothing re-arms).
@MainActor
public final class ObservationLoop {
    private let render: @MainActor () -> Void
    private var active = true
    private var scheduled = false

    public init(_ render: @escaping @MainActor () -> Void) {
        self.render = render
        run()
    }

    public func cancel() { active = false }

    private func run() {
        guard active else { return }
        scheduled = false
        withObservationTracking { render() } onChange: { [weak self] in
            Task { @MainActor in self?.schedule() }
        }
    }

    private func schedule() {
        guard active, !scheduled else { return }
        scheduled = true
        run()
    }
}
