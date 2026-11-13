import DringgKit
import Foundation
import Observation
import os

/// Single source of truth for the UI. Owns the engine client, folds `engine.events` into `state`
/// and exposes user intents. No SIP logic. Passwords live only in the `SecretStore` and are passed through
/// to the engine; they are never retained in `state`. Non-secret account settings are persisted through the
/// optional `AccountRepository` (interim until CORE-021).
@MainActor
@Observable
public final class AppStore {
    public private(set) var state = AppState()

    private let factory: EngineFactory
    private let clock: @Sendable () -> Date
    private let secrets: any SecretStore
    private let repository: AccountRepository?
    /// True only when the engine was created with TLS (a trust store was supplied). Never inferred from the UI.
    public let tlsAvailable: Bool
    @ObservationIgnored private var client: (any EngineClient)?
    @ObservationIgnored private var eventTask: Task<Void, Never>?
    @ObservationIgnored private var started = false
    @ObservationIgnored private var shutDown = false
    @ObservationIgnored private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "store")

    /// `repository` nil = accounts are not persisted (tests, previews).
    public init(factory: @escaping EngineFactory, clock: @escaping @Sendable () -> Date = { Date() },
                secrets: any SecretStore = InMemorySecretStore(), repository: AccountRepository? = nil,
                tlsAvailable: Bool = false) {
        self.factory = factory
        self.clock = clock
        self.secrets = secrets
        self.repository = repository
        self.tlsAvailable = tlsAvailable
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
            await restoreAccounts()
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
        let old = state
        state = reduce(state, event, now: clock())
        onStateChange?(old, state)
    }

    /// Called after every event is folded in, with the previous and the new state (notifications, menu bar, dock).
    /// Set once at start-up by the app wiring; not part of the observable state.
    @ObservationIgnored public var onStateChange: (@MainActor (AppState, AppState) -> Void)?

    /// The Calls tab was viewed: missed calls are acknowledged (dock badge clears).
    public func clearMissedCalls() {
        guard !state.missedCalls.isEmpty else { return }
        let old = state
        state.clearMissedCalls()
        onStateChange?(old, state)
    }

    public func dismissError() { state.lastError = nil }
    public func dismissCall(_ id: CallID) { state.dismissCall(id) }

    // MARK: intents

    /// Runs a blocking engine call off the main actor and returns its result (no global error).
    private func performResult<T: Sendable>(_ action: String, _ work: @escaping @Sendable (any EngineClient) throws -> T) async -> Result<T, PresentableError> {
        guard let c = client else {
            return .failure(PresentableError(title: "\(action) failed", detail: "The phone engine is not running."))
        }
        do {
            return .success(try await Task.detached(priority: .userInitiated) { try work(c) }.value)
        } catch {
            return .failure(PresentableError(error, action: action))
        }
    }

    /// Like `performResult`, but surfaces failures as `lastError`.
    private func perform<T: Sendable>(_ action: String, _ work: @escaping @Sendable (any EngineClient) throws -> T) async -> T? {
        switch await performResult(action, work) {
        case .success(let v): return v
        case .failure(let e): state.lastError = e; return nil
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

    /// Places a call and returns the core's error for inline display instead of the global banner.
    public func placeCall(account: AccountID, to destination: String) async -> Result<CallID, PresentableError> {
        await performResult("Place call", { try $0.makeCall(account: account, to: destination) })
    }

    @discardableResult
    public func call(account: AccountID, to destination: String) async -> CallID? {
        // The creating call may be preceded by events; `reduce` creates the entry from them.
        await perform("Place call", { try $0.makeCall(account: account, to: destination) })
    }

    public func answer(_ id: CallID) async {
        state.markUserHandled(id)
        _ = await perform("Answer", { try $0.answer(id) })
    }
    public func hangUp(_ id: CallID) async {
        state.markUserHandled(id)   // declining a ringing call is not "missed"
        _ = await perform("Hang up", { try $0.hangUp(id) })
    }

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

// MARK: saved accounts (MAC-004)

extension AppStore {
    private func offMain<T: Sendable>(_ work: @escaping @Sendable () throws -> T) async -> Result<T, Error> {
        await Task.detached(priority: .userInitiated) { Result { try work() } }.value
    }

    private func engineAdd(_ cfg: AccountConfiguration) async -> Result<AccountID, PresentableError> {
        await performResult("Add account", { try $0.addAccount(cfg) })
    }

    private func persist() -> PresentableError? {
        guard let repository else { return nil }
        let all = state.profiles.map(\.settings)
        do { try repository.save(all); return nil } catch {
            return PresentableError(title: "Save accounts failed", detail: "The account list could not be written: \(error.localizedDescription)")
        }
    }

    private func keychainError(_ action: String, _ error: Error) -> PresentableError {
        PresentableError(title: "\(action) failed", detail: String(describing: error))
    }

    /// Reads saved settings, fetches each password from the secret store and hands the account to the engine.
    /// A missing/unreadable password leaves the account visible as "password required"; nothing fails silently.
    func restoreAccounts() async {
        guard let repository else { return }
        let stored: [StoredAccount]
        switch await offMain({ try repository.load() }) {
        case .success(let a): stored = a
        case .failure(let e):
            state.lastError = PresentableError(title: "Load accounts failed", detail: String(describing: e))
            return
        }
        let secrets = self.secrets
        for s in stored {
            var password: String?
            if s.hasPassword {
                switch await offMain({ try secrets.password(for: s.id) }) {
                case .success(let p?): password = p
                case .success(nil):
                    state.profileUpserted(AccountProfile(settings: s, passwordRequired: true))
                    continue
                case .failure(let e):
                    state.lastError = keychainError("Read saved password", e)
                    state.profileUpserted(AccountProfile(settings: s, passwordRequired: true))
                    continue
                }
            }
            switch await engineAdd(s.configuration(password: password)) {
            case .success(let id): state.profileUpserted(AccountProfile(settings: s, engineID: id))
            case .failure(let e): state.profileUpserted(AccountProfile(settings: s, engineError: e.detail))
            }
        }
    }

    /// Adds a new account or replaces an existing one (same `settings.id`). `password` non-empty = set a new one;
    /// nil or empty keeps the saved password (edit). Returns the error to show inline, nil on success.
    /// The engine has no "update account", so an edit removes and re-adds the engine account.
    public func saveAccount(_ settings: StoredAccount, password: String?) async -> PresentableError? {
        guard client != nil else { return PresentableError(title: "Save account failed", detail: "The phone engine is not running.") }
        let existing = state.profiles.first { $0.id == settings.id }
        let secrets = self.secrets
        let id = settings.id
        var s = settings
        var pw: String? = (password?.isEmpty == false) ? password : nil
        let newPassword = pw != nil
        if pw == nil, existing?.settings.hasPassword == true {
            switch await offMain({ try secrets.password(for: id) }) {
            case .success(let p?): pw = p
            case .success(nil):
                return PresentableError(title: "Save account failed", detail: "The saved password is missing. Enter the password again.")
            case .failure(let e): return keychainError("Read saved password", e)
            }
        }
        s.hasPassword = pw != nil

        // Remove the old engine account first (keeps user@domain unique in the engine).
        var oldPassword: String?
        if let old = existing?.engineID {
            if existing?.settings.hasPassword == true {
                if newPassword { oldPassword = (try? await offMain({ try secrets.password(for: id) }).get()) ?? nil } else { oldPassword = pw }
            }
            if case .failure(let e) = await performResult("Update account", { try $0.removeAccount(old) }) { return e }
            state.accountRemoved(old)
        }
        func restoreOld() async {
            guard let ex = existing else { return }
            if case .success(let nid) = await engineAdd(ex.settings.configuration(password: oldPassword)) {
                state.profileUpserted(AccountProfile(settings: ex.settings, engineID: nid))
            } else {
                state.profileUpserted(AccountProfile(settings: ex.settings, engineError: "Could not be restored after a failed edit."))
            }
        }

        let newID: AccountID
        switch await engineAdd(s.configuration(password: pw)) {
        case .success(let nid): newID = nid
        case .failure(let e):
            await restoreOld()
            return e
        }
        if newPassword, let pw {
            if case .failure(let e) = await offMain({ try secrets.setPassword(pw, for: id) }) {
                _ = await performResult("Update account", { try $0.removeAccount(newID) })
                state.accountRemoved(newID)
                await restoreOld()
                return keychainError("Save password", e)
            }
        }
        state.accountAdded(newID, config: AccountSummary(s.configuration(password: nil)))
        state.profileUpserted(AccountProfile(settings: s, engineID: newID))
        return persist()
    }

    /// Enable = register, disable = unregister. Persists the flag.
    public func setAccountEnabled(_ enabled: Bool, for profileID: UUID) async -> PresentableError? {
        guard let p = state.profiles.first(where: { $0.id == profileID }), let eid = p.engineID else {
            return PresentableError(title: "Account unavailable", detail: "The account is not known to the phone engine.")
        }
        if case .failure(let e) = await performResult(enabled ? "Register" : "Unregister", { try $0.setRegistered(enabled, for: eid) }) {
            state.lastError = e
            return e
        }
        var np = p; np.settings.enabled = enabled
        state.profileUpserted(np)
        return persist()
    }

    /// Deletes the account, its engine account and its secret-store item. Aborts without changes if the secret
    /// cannot be deleted, so no orphaned password is left behind unnoticed.
    public func deleteAccount(_ profileID: UUID) async -> PresentableError? {
        guard let p = state.profiles.first(where: { $0.id == profileID }) else { return nil }
        let secrets = self.secrets
        if case .failure(let e) = await offMain({ try secrets.deletePassword(for: profileID) }) {
            return keychainError("Delete saved password", e)
        }
        if let eid = p.engineID, client != nil {
            if case .failure(let e) = await performResult("Remove account", { try $0.removeAccount(eid) }) {
                // The engine does not know it anymore: continue, the saved settings must still go.
                if e.code != .notFound { state.lastError = e }
            }
            state.accountRemoved(eid)
        }
        state.profileRemoved(profileID)
        return persist()
    }
}

extension AppStore {
    /// Name of the account a call belongs to, for the call card.
    public func accountTitle(for call: CallInfo) -> String? {
        guard let aid = call.accountID else { return nil }
        return state.profiles.first { $0.engineID == aid }?.settings.title ?? state.accounts[aid]?.config?.title
    }
}
