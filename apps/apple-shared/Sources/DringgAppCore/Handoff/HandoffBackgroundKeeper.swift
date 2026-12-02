import Foundation

/// Keeps a mobile app running while a "Move to device" source handoff is live (the call is parked at the provider: no call
/// keeps the app alive) and withdraws the offer BEFORE the platform's background time runs out.
///
/// The platform pieces are injected (iOS: `beginBackgroundTask`, `backgroundTimeRemaining`, `endBackgroundTask`), so the
/// decisions are tested without a device:
/// - live: the assertion is taken and the remaining time is checked every `pollInterval`;
/// - when the remaining time drops to `margin` or less, the withdrawal starts (the coordinator's cancel), and the assertion
///   is ended once the cancel was answered or after `withdrawBound`, whichever comes first;
/// - the platform's expiration handler only ends the assertion (last resort; the withdrawal then may not leave the device);
/// - not live: the checks stop and the assertion is ended;
/// - lifecycle: whenever the app enters the background while a source handoff is live and no assertion is held (for
///   example after an earlier withdrawal ended it, because a cancel was answered 409 and the handoff is still live), a new
///   one is taken and the checks start again.
/// The assertion is always ended, and never twice.
@MainActor
public final class HandoffBackgroundKeeper {
    /// The withdrawal starts when this little background time is left (it needs `withdrawBound` plus slack).
    public static let margin: TimeInterval = 6
    /// The longest the assertion is kept for the withdrawing cancel's answer (one gateway request is bounded to 3 s).
    public static let withdrawBound: TimeInterval = 3.5
    public static let pollInterval: TimeInterval = 1

    public struct Platform {
        /// Takes the assertion; the closure is the platform's expiration handler. Returns false when it was refused.
        public var begin: @MainActor (_ expired: @escaping @MainActor () -> Void) -> Bool
        public var end: @MainActor () -> Void
        /// The background time left; `.infinity` (or any large value) while in the foreground.
        public var remaining: @MainActor () -> TimeInterval
        /// Runs `work` after `delay`; the result cancels it.
        public var schedule: @MainActor (TimeInterval, @escaping @MainActor () -> Void) -> (@MainActor () -> Void)
        public init(begin: @escaping @MainActor (@escaping @MainActor () -> Void) -> Bool, end: @escaping @MainActor () -> Void,
                    remaining: @escaping @MainActor () -> TimeInterval,
                    schedule: @escaping @MainActor (TimeInterval, @escaping @MainActor () -> Void) -> (@MainActor () -> Void)) {
            self.begin = begin; self.end = end; self.remaining = remaining; self.schedule = schedule
        }
    }

    private let platform: Platform
    private let withdraw: @MainActor () async -> Void
    private var held = false
    private var live = false
    private var withdrawing = false
    private var cancelPoll: (@MainActor () -> Void)?
    private var generation = 0
    public var onLog: (@MainActor (String) -> Void)?

    /// `withdraw`: withdraws the offer and returns once the cancel was answered (`HandoffCoordinator.withdrawForBackground`).
    public init(platform: Platform, withdraw: @escaping @MainActor () async -> Void) {
        self.platform = platform
        self.withdraw = withdraw
    }

    public var isHeld: Bool { held }

    public func sourceLiveChanged(_ live: Bool) {
        self.live = live
        if live { start() } else { stop() }
    }

    /// The app entered the background: a live source handoff needs an assertion (again).
    public func appDidEnterBackground() {
        if live, !held { start() }
    }

    /// The app is back in the foreground: nothing to do (an assertion held is kept; a later background takes a new one).
    public func appWillEnterForeground() {}

    private func start() {
        guard !held else { return }
        generation += 1
        let gen = generation
        held = platform.begin { [weak self] in
            guard let self, self.generation == gen else { return }
            self.onLog?("move to device: background time expired before the withdrawal finished")
            self.release()
        }
        withdrawing = false
        if held { poll(gen) }
    }

    private func stop() {
        generation += 1
        release()
    }

    private func poll(_ gen: Int) {
        guard held, gen == generation, !withdrawing else { return }
        if platform.remaining() <= Self.margin {
            startWithdrawal(gen)
            return
        }
        cancelPoll = platform.schedule(Self.pollInterval) { [weak self] in self?.poll(gen) }
    }

    private func startWithdrawal(_ gen: Int) {
        withdrawing = true
        onLog?("move to device: background time nearly over, withdrawing the offer")
        final class Once { var done = false }
        let once = Once()
        let finish: @MainActor () -> Void = { [weak self] in
            guard !once.done else { return }
            once.done = true
            guard let self, self.generation == gen else { return }
            self.release()
        }
        cancelPoll = platform.schedule(Self.withdrawBound, finish)
        let withdraw = self.withdraw
        Task { @MainActor in
            await withdraw()
            finish()
        }
    }

    private func release() {
        cancelPoll?()
        cancelPoll = nil
        if held { platform.end() }
        held = false
    }
}
