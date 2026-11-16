import DringgKit
import Foundation
import Observation
import os

/// Single source of truth for the UI. Owns the engine client, folds `engine.events` into `state`
/// and exposes user intents. No SIP logic. Passwords live only in the `SecretStore` and are passed through
/// to the engine; they are never retained in `state`. Non-secret account settings live in the core database
/// (ADR 0004, `SavedAccount`); the interim `accounts.json` is only migrated (see `AccountStorageLoader`).
@MainActor
@Observable
public final class AppStore: ContactPresenceClient {
    public private(set) var state = AppState()

    private let factory: EngineFactory
    private let clock: @Sendable () -> Date
    private let secrets: any SecretStore
    private let legacy: LegacyMigration?
    private let microphone: any MicrophonePermissionChecking
    /// Whether the engine runs with the core database, and why not when it does not.
    public private(set) var persistence: PersistenceStatus = .unknown
    /// How this session stores the account list, and what went wrong with it (shown in Settings > General).
    public private(set) var accountStorageMode: AccountStorageMode = .sessionOnly
    public private(set) var storageIssues: [AccountStorageIssue] = []
    /// What the created engine reported about TLS (system trust) or why it runs without it. Never inferred from the UI.
    public private(set) var tlsStatus: TLSStatus = .unknown
    public var tlsAvailable: Bool { tlsStatus.isAvailable }
    /// Why TLS cannot be selected, nil when it can (or the engine has not started yet).
    public var tlsUnavailableReason: String? {
        switch tlsStatus {
        case .unavailable(let r): r
        case .unknown: L("the phone engine has not started yet.")
        case .available: nil
        }
    }
    @ObservationIgnored private var client: (any EngineClient)?
    @ObservationIgnored private var eventTask: Task<Void, Never>?
    @ObservationIgnored private var micPrompt: Task<Void, Never>?
    @ObservationIgnored private var answering: Set<CallID> = []
    /// RFC 8599 push parameters per saved account (PUSH-002), attached whenever that account is handed to the engine.
    /// Set by the platform's push wiring (iOS: the PushKit token for the gateway account); never persisted here.
    @ObservationIgnored public private(set) var pushParameters: [UUID: PushParameters] = [:]
    @ObservationIgnored private var started = false
    @ObservationIgnored private var shutDown = false
    @ObservationIgnored private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "store")

    /// `legacy` is the old `accounts.json` to migrate into the core database (nil = none). `microphone` is asked for
    /// access before the first call; the default never asks (tests); the app passes `SystemMicrophonePermission`.
    public init(factory: @escaping EngineFactory, clock: @escaping @Sendable () -> Date = { Date() },
                secrets: any SecretStore = InMemorySecretStore(), legacy: LegacyMigration? = nil,
                microphone: any MicrophonePermissionChecking = NoMicrophonePrompt()) {
        self.factory = factory
        self.clock = clock
        self.secrets = secrets
        self.legacy = legacy
        self.microphone = microphone
    }

    // MARK: derived state for views

    public var accounts: [AccountID: AccountState] { state.accounts }
    public var calls: [CallID: CallInfo] { state.calls }
    public var engineStatus: EngineStatus { state.engine }
    public var focusedCall: CallInfo? { state.focusedCall }
    /// The only call keypad tones may go to: the audio-focus call whose media is ACTIVE.
    public var dtmfTarget: CallID? { DialInput.dtmfTarget(state.audioFocusCall) }
    public var lastError: PresentableError? { state.lastError }

    // MARK: lifecycle

    /// Creates the engine (off the main actor) and starts the single event-consumer task. Idempotent.
    public func start() async {
        guard !started, !shutDown else { return }
        started = true
        state.engine = .starting
        state.engineRestarted()   // call ids are only unique within one engine lifetime
        let factory = self.factory
        do {
            let c = try await Task.detached(priority: .userInitiated) { try factory() }.value
            if shutDown {   // shutdown() raced with creation
                await Task.detached { c.shutdown() }.value
                return
            }
            client = c
            tlsStatus = c.tlsStatus
            persistence = c.persistenceStatus
            state.engine = .running
            Self.log.info("engine started, \(c.tlsStatus.logDescription, privacy: .public), \(c.persistenceStatus.logDescription, privacy: .public)")
            onEngineStarted?()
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
        onWillShutdown?()
        let c = client
        client = nil
        if let c { await Task.detached { c.shutdown() }.value }   // finishes `events`
        await eventTask?.value
        eventTask = nil
        state.engine = .stopped
    }

    func apply(_ event: Event) {
        if case .presence(let update) = event { onPresence?(update) }
        let old = state
        state = reduce(state, event, now: clock())
        onStateChange?(old, state)
    }

    /// Called after every event is folded in, with the previous and the new state (notifications, menu bar, dock).
    /// Set once at start-up by the app wiring; not part of the observable state.
    @ObservationIgnored public var onStateChange: (@MainActor (AppState, AppState) -> Void)?
    /// Presence belongs to the session's contact-status model, never persisted or folded into call state.
    @ObservationIgnored public var onPresence: (@MainActor (PresenceUpdate) -> Void)?
    /// Called on the main actor right after the engine was created (audio device setup) and right before it is shut down
    /// (stop the CoreAudio listener). Set once by the app wiring.
    @ObservationIgnored public var onEngineStarted: (@MainActor () -> Void)?
    @ObservationIgnored public var onWillShutdown: (@MainActor () -> Void)?

    /// The Calls tab was viewed: missed calls are acknowledged (dock badge clears).
    public func clearMissedCalls() {
        guard !state.missedCalls.isEmpty else { return }
        let old = state
        state.clearMissedCalls()
        onStateChange?(old, state)
    }

    /// Called on the main actor after the user answered the macOS microphone prompt (the notice re-reads the status).
    @ObservationIgnored public var onMicrophonePrompted: (@MainActor () -> Void)?

    public func dismissError() { state.lastError = nil }

    /// Records the network status (from `NetworkMonitor`); views and the menu bar react to it.
    public func setNetwork(_ status: NetworkStatus) {
        guard state.network != status else { return }
        let old = state
        state.setNetwork(status)
        onStateChange?(old, state)
    }

    /// Tells the core the network changed (or the Mac woke up). Off the main actor; a failure is logged, not shown:
    /// it is a best-effort nudge and the core keeps its own retry policy.
    public func handleNetworkChange() async {
        guard let c = client else { return }
        do {
            try await Task.detached(priority: .utility) { try c.handleNetworkChange() }.value
            Self.log.info("network change handled by the engine")
        } catch {
            Self.log.error("handleNetworkChange failed: \(String(describing: error), privacy: .public)")
        }
    }

    /// RTP counters of a live call, nil when unavailable.
    public func statistics(for call: CallID) async -> CallStatistics? {
        guard let c = client else { return nil }
        return try? await Task.detached { try c.statistics(for: call) }.value
    }
    public func dismissCall(_ id: CallID) { state.dismissCall(id) }

    public func subscribePresence(account: AccountID, to destination: String) async -> PresenceID? {
        guard state.engine == .running, let c = client else { return nil }
        return try? await Task.detached(priority: .utility) { try c.subscribePresence(account: account, to: destination) }.value
    }
    public func unsubscribePresence(_ id: PresenceID) async {
        guard let c = client else { return }
        _ = try? await Task.detached(priority: .utility) { try c.unsubscribePresence(id) }.value
    }

    // MARK: intents

    /// Runs a blocking engine call off the main actor and returns its result (no global error).
    func performResult<T: Sendable>(_ action: String.LocalizationValue, _ work: @escaping @Sendable (any EngineClient) throws -> T) async -> Result<T, PresentableError> {
        guard let c = client else {
            return .failure(PresentableError(title: PresentableError.failedTitle(action), detail: L("The phone engine is not running.")))
        }
        do {
            return .success(try await Task.detached(priority: .userInitiated) { try work(c) }.value)
        } catch {
            return .failure(PresentableError(error, action: action))
        }
    }

    /// Like `performResult`, but surfaces failures as `lastError`.
    func perform<T: Sendable>(_ action: String.LocalizationValue, _ work: @escaping @Sendable (any EngineClient) throws -> T) async -> T? {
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
        await promptForMicrophoneIfNeeded()
        return await performResult("Place call", { try $0.makeCall(account: account, to: destination) })
    }

    @discardableResult
    public func call(account: AccountID, to destination: String) async -> CallID? {
        await promptForMicrophoneIfNeeded()
        // The creating call may be preceded by events; `reduce` creates the entry from them.
        return await perform("Place call", { try $0.makeCall(account: account, to: destination) })
    }

    public func answer(_ id: CallID) async {
        // A second answer (button and notification, double click) while the microphone prompt is up is ignored.
        guard answering.insert(id).inserted else { return }
        defer { answering.remove(id) }
        await promptForMicrophoneIfNeeded()
        // The caller may have hung up, or the user declined, while the prompt was showing.
        if let c = state.calls[id], c.state != .incoming { return }
        // Handled only once the engine accepted the answer: if it refuses and the call then ends, it was missed.
        if await perform("Answer", { try $0.answer(id) }) != nil { markUserHandled(id) }
    }

    /// Asks for microphone access before the first call is placed or answered, as dringg.h tells apps to do. The user
    /// answers the macOS prompt while no call is waiting on it; the call then proceeds whatever the answer was (a denial
    /// shows the "Microphone access is off" notice). Concurrent callers wait for the same prompt. (The core no longer
    /// stalls while the prompt is up, so this is a UX choice, not a workaround.)
    func promptForMicrophoneIfNeeded() async {
        if let pending = micPrompt { await pending.value; return }
        guard microphone.current() == .notDetermined else { return }
        let mic = microphone
        let task = Task { @MainActor [weak self] in
            _ = await mic.requestAccess()
            self?.onMicrophonePrompted?()
        }
        micPrompt = task
        await task.value
        micPrompt = nil
    }

    /// Starts a blind transfer of `call` to `destination`. The core validates the destination; its error is returned
    /// for inline display. Progress arrives as `Event.callTransfer` and is folded into `CallInfo.transfer`.
    public func transfer(_ call: CallID, to destination: String) async -> Result<Void, PresentableError> {
        await performResult("Transfer", { try $0.transfer(call, to: destination) })
    }

    public func dismissTransferFailure(_ id: CallID) { state.dismissTransferFailure(id) }
    public func hangUp(_ id: CallID) async {
        // Declining a ringing call is not "missed", but only once the engine accepted the hang-up.
        if await perform("Hang up", { try $0.hangUp(id) }) != nil { markUserHandled(id) }
    }

    private func markUserHandled(_ id: CallID) {
        let old = state
        state.markUserHandled(id)
        // Stop the ringtone as soon as the intent succeeds, even before a new SIP event arrives.
        if old != state { onStateChange?(old, state) }
    }

    public func toggleHold(_ id: CallID) async {
        guard let hold = state.calls[id].map({ !$0.isLocallyHeld }) else { return }
        if hold { await self.hold(id) } else { await switchTo(id) }
    }

    /// Puts an ACTIVE call on local hold. Nothing else is resumed (the core never does).
    public func hold(_ id: CallID) async {
        if await perform("Hold", { try $0.setHold(true, for: id) }) != nil { state.setHoldRequested(id, true) }
    }

    /// "Switch to this call": `setHold(false)` resumes it and makes it the focused call; the core then puts the other
    /// ACTIVE calls on hold. The reducer follows the resulting media events; the focus is also moved here because
    /// resuming a call whose media is already ACTIVE (automatic hold refused) may not produce an event.
    public func switchTo(_ id: CallID) async {
        if await perform("Switch call", { try $0.setHold(false, for: id) }) != nil {
            state.setHoldRequested(id, false)
            state.setAudioFocus(id)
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

// MARK: saved accounts (MAC-004, core database since MAC-010)

extension AppStore {
    private func offMain<T: Sendable>(_ work: @escaping @Sendable () throws -> T) async -> Result<T, Error> {
        await Task.detached(priority: .userInitiated) { Result { try work() } }.value
    }

    /// The engine configuration of a saved account: its settings, the transient password and its push parameters.
    func engineConfiguration(_ s: StoredAccount, password: String?) -> AccountConfiguration {
        var c = s.configuration(password: password)
        c.push = pushParameters[s.id]
        return c
    }

    /// Sets (or clears, nil) the push parameters of a saved account. When the account is live in the engine it is handed to
    /// the engine again (remove + add, the saved password read from the secret store), so the next REGISTER carries them.
    /// Returns the error to show, nil on success or when nothing had to change.
    @discardableResult
    public func setPushParameters(_ params: PushParameters?, for accountID: UUID) async -> PresentableError? {
        guard pushParameters[accountID] != params else { return nil }
        pushParameters[accountID] = params
        guard client != nil, let p = state.profiles.first(where: { $0.id == accountID }), p.engineID != nil else { return nil }
        return await saveAccount(p.settings, password: nil)
    }

    private func engineAdd(_ cfg: AccountConfiguration) async -> Result<AccountID, PresentableError> {
        await performResult("Add account", { try $0.addAccount(cfg) })
    }

    private func keychainError(_ action: String.LocalizationValue, _ error: Error) -> PresentableError {
        PresentableError(title: PresentableError.failedTitle(action), detail: String(describing: error))
    }

    private static var readOnlyError: PresentableError {
        PresentableError(
            title: L("Accounts are read-only"),
            detail: L("The database could not be opened, so accounts cannot be added, changed or removed in this session. See Settings > General."))
    }

    /// Writes one account's settings to the core database (no-op without a database). Never writes a password.
    private func persistSave(_ s: StoredAccount) async -> PresentableError? {
        guard accountStorageMode == .core else { return nil }
        let saved = s.saved()
        if case .failure(let e) = await performResult("Save account", { try $0.saveAccount(saved) }) {
            return PresentableError(title: L("Save account failed"), detail: L("The account could not be written to the database: \(e.detail)"))
        }
        return nil
    }

    private func persistDelete(_ id: UUID) async -> PresentableError? {
        guard accountStorageMode == .core else { return nil }
        switch await performResult("Delete account", { try $0.deleteSavedAccount(id) }) {
        case .success: return nil
        case .failure(let e) where e.code == .notFound: return nil   // never reached the database (failed migration)
        case .failure(let e):
            return PresentableError(title: L("Delete account failed"), detail: L("The account could not be removed from the database: \(e.detail)"))
        }
    }

    /// Reads the saved accounts from the core database (migrating `accounts.json` once), fetches each password from
    /// the secret store and hands the account to the engine. A missing/unreadable password leaves the account visible
    /// as "password required"; nothing fails silently.
    func restoreAccounts() async {
        guard let c = client else { return }
        let legacy = self.legacy
        let load: AccountLoad
        switch await offMain({ AccountStorageLoader.load(client: c, legacy: legacy) }) {
        case .success(let l): load = l
        case .failure(let e):
            state.lastError = PresentableError(title: L("Load accounts failed"), detail: String(describing: e))
            return
        }
        accountStorageMode = load.mode
        storageIssues = load.issues
        for issue in load.issues { Self.log.error("account storage: \(issue.title, privacy: .public)") }
        let secrets = self.secrets
        for var s in load.accounts {
            let hint = load.passwordHints[s.id]   // nil: not known, ask the Keychain
            let accountID = s.id
            var password: String?
            if hint != false {
                switch await offMain({ try secrets.password(for: accountID) }) {
                case .success(let p?): password = p; s.hasPassword = true
                case .success(nil):
                    if hint == true {
                        s.hasPassword = true
                        state.profileUpserted(AccountProfile(settings: s, passwordRequired: true))
                        continue
                    }
                    s.hasPassword = false
                case .failure(let e):
                    state.lastError = keychainError("Read saved password", e)
                    s.hasPassword = true
                    state.profileUpserted(AccountProfile(settings: s, passwordRequired: true))
                    continue
                }
            } else {
                s.hasPassword = false
            }
            switch await engineAdd(engineConfiguration(s, password: password)) {
            case .success(let id): state.profileUpserted(AccountProfile(settings: s, engineID: id))
            case .failure(let e): state.profileUpserted(AccountProfile(settings: s, engineError: e.detail))
            }
        }
    }

    /// Adds a new account or replaces an existing one (same `settings.id`). `password` non-empty = set a new one;
    /// nil or empty keeps the saved password (edit). Returns the error to show inline, nil on success.
    /// The engine has no "update account", so an edit removes and re-adds the engine account.
    public func saveAccount(_ settings: StoredAccount, password: String?) async -> PresentableError? {
        guard client != nil else { return PresentableError(title: L("Save account failed"), detail: L("The phone engine is not running.")) }
        guard accountStorageMode != .legacyReadOnly else { return Self.readOnlyError }
        let existing = state.profiles.first { $0.id == settings.id }
        let secrets = self.secrets
        let id = settings.id
        var s = settings
        s.sortOrder = existing?.settings.sortOrder ?? ((state.profiles.map(\.settings.sortOrder).max()).map { $0 + 1 } ?? 0)
        var pw: String? = (password?.isEmpty == false) ? password : nil
        let newPassword = pw != nil
        if pw == nil, existing?.settings.hasPassword == true {
            switch await offMain({ try secrets.password(for: id) }) {
            case .success(let p?): pw = p
            case .success(nil):
                return PresentableError(title: L("Save account failed"), detail: L("The saved password is missing. Enter the password again."))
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
            if case .success(let nid) = await engineAdd(engineConfiguration(ex.settings, password: oldPassword)) {
                state.profileUpserted(AccountProfile(settings: ex.settings, engineID: nid))
            } else {
                state.profileUpserted(AccountProfile(settings: ex.settings, engineError: L("Could not be restored after a failed edit.")))
            }
        }

        let newID: AccountID
        switch await engineAdd(engineConfiguration(s, password: pw)) {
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
        return await persistSave(s)
    }

    /// Enable = register, disable = unregister. Persists the flag.
    public func setAccountEnabled(_ enabled: Bool, for profileID: UUID) async -> PresentableError? {
        guard let p = state.profiles.first(where: { $0.id == profileID }), let eid = p.engineID else {
            return PresentableError(title: L("Account unavailable"), detail: L("The account is not known to the phone engine."))
        }
        if case .failure(let e) = await performResult(enabled ? "Register" : "Unregister", { try $0.setRegistered(enabled, for: eid) }) {
            state.lastError = e
            return e
        }
        var np = p; np.settings.enabled = enabled
        state.profileUpserted(np)
        return await persistSave(np.settings)   // session-only (no write) when the database is unavailable
    }

    /// Deletes the account, its engine account and its secret-store item. Aborts without changes if the secret
    /// cannot be deleted, so no orphaned password is left behind unnoticed.
    public func deleteAccount(_ profileID: UUID) async -> PresentableError? {
        guard let p = state.profiles.first(where: { $0.id == profileID }) else { return nil }
        guard accountStorageMode != .legacyReadOnly else { return Self.readOnlyError }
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
        return await persistDelete(profileID)
    }
}

extension AppStore {
    /// Name of the account a call belongs to, for the call card.
    public func accountTitle(for call: CallInfo) -> String? {
        guard let aid = call.accountID else { return nil }
        return state.profiles.first { $0.engineID == aid }?.settings.title ?? state.accounts[aid]?.config?.title
    }
}
