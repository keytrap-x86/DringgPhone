import Foundation
import os

/// Turns path updates and wake notifications into `store.handleNetworkChange()` calls and keeps `store.state.network` current.
///
/// - The first path report only sets the baseline (and the online/offline state); it never triggers.
/// - Later reports trigger when `PathChangePolicy` says so. Triggers (path changes and wakes) are coalesced: the first one
///   starts a `coalesce` window (about 1 s) and one call is made when it ends. The core debounces again (500 ms).
/// - A call is skipped when the path is unsatisfied at the end of the window; the return of connectivity triggers.
/// - The engine call runs off the main actor (`AppStore.handleNetworkChange`).
@MainActor
public final class NetworkMonitor {
    private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "network")

    private let store: AppStore
    private let paths: any NetworkPathSource
    private let wake: any WakeSource
    private let coalesce: Duration
    private var last: NetworkPathSnapshot?
    private var pending: Task<Void, Never>?
    private var started = false
    /// Number of `handleNetworkChange` requests made so far (tests, diagnostics).
    public private(set) var triggerCount = 0

    public init(store: AppStore, paths: any NetworkPathSource = SystemPathSource(), wake: any WakeSource = SystemWakeSource(),
                coalesce: Duration = .seconds(1)) {
        self.store = store; self.paths = paths; self.wake = wake; self.coalesce = coalesce
    }

    public func start() {
        guard !started else { return }
        started = true
        // One ordered stream: the sources call back on arbitrary threads and separate tasks could overtake each other.
        let (stream, continuation) = AsyncStream<Input>.makeStream(of: Input.self, bufferingPolicy: .unbounded)
        inputs = continuation
        paths.start { continuation.yield(.path($0)) }
        wake.start { continuation.yield(.wake) }
        consumer = Task { @MainActor [weak self] in
            for await input in stream {
                guard let self else { return }
                switch input {
                case .path(let s): self.receive(s)
                case .wake: self.receiveWake()
                }
            }
        }
    }

    private enum Input: Sendable { case path(NetworkPathSnapshot), wake }
    private var inputs: AsyncStream<Input>.Continuation?
    private var consumer: Task<Void, Never>?

    public func stop() {
        guard started else { return }
        started = false
        paths.stop(); wake.stop()
        inputs?.finish(); inputs = nil
        consumer?.cancel(); consumer = nil
        pending?.cancel(); pending = nil
    }

    /// Public for tests; the sources call it through the main actor.
    func receive(_ snapshot: NetworkPathSnapshot) {
        guard started else { return }
        let previous = last
        last = snapshot
        store.setNetwork(snapshot.status)
        guard let previous else {
            Self.log.info("network monitor started, path \(snapshot.satisfied ? "satisfied" : "unsatisfied", privacy: .public)")
            return
        }
        if PathChangePolicy.shouldTrigger(from: previous, to: snapshot) {
            Self.log.info("network path changed, re-registering")
            request()
        } else if previous.satisfied != snapshot.satisfied {
            Self.log.info("network path \(snapshot.satisfied ? "satisfied" : "unsatisfied", privacy: .public)")
        }
    }

    func receiveWake() {
        guard started else { return }
        Self.log.info("woke from sleep, re-registering")
        request()
    }

    private func request() {
        guard pending == nil else { return }
        let window = coalesce
        pending = Task { [weak self] in
            try? await Task.sleep(for: window)
            guard !Task.isCancelled, let self else { return }
            self.pending = nil
            guard self.last?.satisfied ?? true else { return }
            self.triggerCount += 1
            await self.store.handleNetworkChange()
        }
    }
}
