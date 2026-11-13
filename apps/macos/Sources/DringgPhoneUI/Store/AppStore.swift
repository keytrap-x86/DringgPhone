import DringgKit
import Foundation
import Observation
import os

/// Single source of truth for the UI. Owns the engine client, folds `engine.events` into `state`
/// and exposes user intents. No SIP logic, no persistence, no Keychain; passwords are passed through
/// to the engine and never retained.
@MainActor
@Observable
public final class AppStore {
    public private(set) var state = AppState()

    private let factory: EngineFactory
    private let clock: @Sendable () -> Date
    @ObservationIgnored private var client: (any EngineClient)?
    @ObservationIgnored private var eventTask: Task<Void, Never>?
    @ObservationIgnored private var started = false
    @ObservationIgnored private var shutDown = false
    @ObservationIgnored private static let log = Logger(subsystem: "org.dringg.phone", category: "store")

    public init(factory: @escaping EngineFactory, clock: @escaping @Sendable () -> Date = { Date() }) {
        self.factory = factory
        self.clock = clock
    }

    // MARK: derived state for views

    public var accounts: [AccountID: AccountState] { state.accounts }
    public var calls: [CallID: CallInfo] { state.calls }
    public var engineStatus: EngineStatus { state.engine }
    public var focusedCall: CallInfo? { state.focusedCall }
    public var lastError: PresentableError? { state.lastError }

    // MARK: lifecycle

    /// Creates the engine (off the main actor) and starts the single event-consumer task. Idempotent.
    public func start() async {
        guard !started, !shutDown else { return }
        started = true
        state.engine = .starting
        let factory = self.factory
        do {
            let c = try await Task.detached(priority: .userInitiated) { try factory() }.value
            if shutDown {   // shutdown() raced with creation
                await Task.detached { c.shutdown() }.value
                return
            }
            client = c
            state.engine = .running
            Self.log.info("engine started")
            eventTask = Task { @MainActor [weak self] in
                for await event in c.events {
                    guard let self else { return }
                    self.apply(event)
                }
            }
        } catch {
            let p = PresentableError(error, action: "Start phone engine")
            state.engine = .failed(p)
            Self.log.error("engine failed to start: \(p.detail, privacy: .public)")
        }
    }

    /// Stops the engine without blocking the main thread (the core takes about a second to stop).
    public func shutdown() async {
        guard !shutDown else { return }
        shutDown = true
        let c = client
        client = nil
        if let c { await Task.detached { c.shutdown() }.value }   // finishes `events`
        await eventTask?.value
        eventTask = nil
        state.engine = .stopped
    }

    func apply(_ event: Event) {
        state = reduce(state, event, now: clock())
    }

    public func dismissError() { state.lastError = nil }
    public func dismissCall(_ id: CallID) { state.dismissCall(id) }

    // MARK: intents

    /// Runs a blocking engine call off the main actor; surfaces `DringgError` as `lastError`.
    private func perform<T: Sendable>(_ action: String, _ work: @escaping @Sendable (any EngineClient) throws -> T) async -> T? {
        guard let c = client else {
            state.lastError = PresentableError(title: "\(action) failed", detail: "The phone engine is not running.")
            return nil
        }
        do {
            return try await Task.detached(priority: .userInitiated) { try work(c) }.value
        } catch {
            state.lastError = PresentableError(error, action: action)
            return nil
        }
    }

    /// `password` is forwarded to the engine only; it is not stored anywhere in the store.
    @discardableResult
    public func addAccount(_ config: AccountConfiguration, password: String?) async -> AccountID? {
        let cfg: AccountConfiguration = { var c = config; c.password = password; return c }()
        let summary = AccountSummary(config)
        guard let id = await perform("Add account", { try $0.addAccount(cfg) }) else { return nil }
        state.accountAdded(id, config: summary)
        return id
    }

    public func removeAccount(_ id: AccountID) async {
        if await perform("Remove account", { try $0.removeAccount(id) }) != nil { state.accountRemoved(id) }
    }

    public func setRegistered(_ registered: Bool, for id: AccountID) async {
        _ = await perform(registered ? "Register" : "Unregister", { try $0.setRegistered(registered, for: id) })
    }

    @discardableResult
    public func call(account: AccountID, to destination: String) async -> CallID? {
        // The creating call may be preceded by events; `reduce` creates the entry from them.
        await perform("Place call", { try $0.makeCall(account: account, to: destination) })
    }

    public func answer(_ id: CallID) async { _ = await perform("Answer", { try $0.answer(id) }) }
    public func hangUp(_ id: CallID) async { _ = await perform("Hang up", { try $0.hangUp(id) }) }

    public func toggleHold(_ id: CallID) async {
        guard let hold = state.calls[id].map({ !$0.isLocallyHeld }) else { return }
        if await perform(hold ? "Hold" : "Resume", { try $0.setHold(hold, for: id) }) != nil {
            state.setHoldRequested(id, hold)
        }
    }

    public func toggleMute(_ id: CallID) async {
        guard let mute = state.calls[id].map({ !$0.muteRequested }) else { return }
        if await perform(mute ? "Mute" : "Unmute", { try $0.setMute(mute, for: id) }) != nil {
            state.setMuteRequested(id, mute)
        }
    }

    public func sendDTMF(_ digits: String, for id: CallID) async {
        _ = await perform("Send tone", { try $0.sendDTMF(digits, for: id) })
    }
}
