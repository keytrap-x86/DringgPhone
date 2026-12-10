package org.dringg.app.core.intents

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.CallStatistics
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.ErrorKind
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.PersistenceStatus
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.TlsStatus
import org.dringg.app.core.domain.TransferPhase
import org.dringg.app.core.domain.TransferProgress
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.engine.EngineClient
import org.dringg.app.core.i18n.Action
import org.dringg.app.core.i18n.L10n
import org.dringg.app.core.platform.AppIdentity
import org.dringg.app.core.platform.Clock
import org.dringg.app.core.platform.NetworkStatus
import org.dringg.app.core.platform.Preferences
import org.dringg.app.core.platform.SecretStore
import org.dringg.app.core.platform.SecretStoreException
import org.dringg.app.core.presentation.Dial
import org.dringg.app.core.presentation.TransferPresentation
import org.dringg.app.core.presentation.accountTitleIn
import org.dringg.app.core.state.AccountProfile
import org.dringg.app.core.state.AccountSummary
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.EngineStatus
import org.dringg.app.core.state.SupervisedTransfer
import org.dringg.app.core.state.SupervisedTransferPhase
import org.dringg.app.core.state.reduce
import org.dringg.app.core.storage.AccountStorageIssue
import org.dringg.app.core.storage.AccountStorageMode
import org.dringg.app.core.storage.PasswordHints
import org.dringg.app.core.storage.loadAccounts
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicLong

/** What an intent returns: a value, or the error to show (port of the Rust `IntentResult`). */
sealed class IntentResult<out T> {
    data class Ok<out T>(val value: T) : IntentResult<T>()
    data class Err(val error: PresentableError) : IntentResult<Nothing>()

    val isOk: Boolean get() = this is Ok
    val isErr: Boolean get() = this is Err
    fun getOrNull(): T? = (this as? Ok)?.value
    fun errorOrNull(): PresentableError? = (this as? Err)?.error
}

/** Everything the store needs from outside. */
data class StoreConfig(
    val engine: EngineClient,
    val clock: Clock,
    val secrets: SecretStore,
    val prefs: Preferences,
    val identity: AppIdentity,
    /** Schedules follow-up engine work triggered by core events (e.g. consultation hangup) off the event thread. */
    val schedule: (() -> Unit) -> Unit = { it() },
)

/** Session facts that are not part of [AppState]. */
data class Meta(
    val persistence: PersistenceStatus = PersistenceStatus.Unknown,
    val accountStorageMode: AccountStorageMode = AccountStorageMode.SessionOnly,
    val storageIssues: List<AccountStorageIssue> = emptyList(),
    val tls: TlsStatus = TlsStatus.Unknown,
) {
    /** Why TLS cannot be selected, null when it can. */
    val tlsUnavailableReason: String?
        get() = when (val t = tls) {
            is TlsStatus.Unavailable -> t.reason
            TlsStatus.Unknown -> L10n.s.tlsEngineNotStarted
            TlsStatus.Available -> null
        }
}

/** Called after every change with the previous and the new state, serialised. Must not call a mutating store method. */
fun interface Subscriber {
    fun changed(old: AppState, new: AppState)
}

/**
 * Single source of truth for the UI (port of intents/store.rs and AppStore.swift). Owns the engine client, folds core
 * events into [AppState] and exposes the user intents. No SIP logic. Passwords live only in the [SecretStore] and are
 * passed through to the engine; they are never retained in the state.
 *
 * Threading: the state is a [StateFlow] (read from any thread). Intents are plain blocking functions that call the
 * engine; the app runs them one at a time, in order, on [IntentQueue] (never on the main thread). Events may be applied
 * from the core's event thread at any time; every state change goes through one lock, so subscribers see changes in
 * order.
 */
class Store(internal val cfg: StoreConfig) {
    private val stateLock = Any()
    private val _state = MutableStateFlow(AppState())
    private val _meta = MutableStateFlow(Meta())
    private val subs = CopyOnWriteArrayList<Subscriber>()
    private val eventSubs = CopyOnWriteArrayList<(Event) -> Unit>()
    internal val answering: MutableSet<CallId> = ConcurrentHashMap.newKeySet()
    private val supervisedSessionSeq = AtomicLong(1L)

    /** The current state (observe [stateFlow] in the UI). */
    val state: AppState get() = _state.value
    val stateFlow: StateFlow<AppState> = _state.asStateFlow()
    val meta: Meta get() = _meta.value
    val metaFlow: StateFlow<Meta> = _meta.asStateFlow()
    val clock: Clock get() = cfg.clock
    val identity: AppIdentity get() = cfg.identity

    fun subscribe(s: Subscriber) { subs += s }
    fun observe(s: Subscriber): () -> Unit { subs += s; return { subs -= s } }
    /** For transient subscriptions. Callbacks only enqueue work; they must never block the engine event thread. */
    fun observeEvents(s: (Event) -> Unit): () -> Unit { eventSubs += s; return { eventSubs -= s } }

    /** Applies `f` to the state and notifies subscribers when it changed something. */
    internal fun update(f: (AppState) -> AppState): AppState = synchronized(stateLock) {
        val old = _state.value
        val new = f(old)
        if (new != old) {
            _state.value = new
            for (s in subs) s.changed(old, new)
        }
        new
    }

    private fun updateMeta(f: (Meta) -> Meta) = synchronized(stateLock) { _meta.value = f(_meta.value) }

    /** Folds one core event into the state. Call from the engine's event thread, in order. */
    fun applyEvent(event: Event) {
        val now = cfg.clock.now()
        update { reduce(it, event, now) }
        reconcileSupervisedTransfer()
        eventSubs.forEach { it(event) }
    }

    // ---- lifecycle ----

    /** The engine exists: mark it running, read its capabilities and restore the saved accounts. Idempotent. */
    fun start() {
        var first = false
        update { s ->
            if (s.engine == EngineStatus.Starting) {
                first = true
                s.copy(engine = EngineStatus.Running)
            } else {
                s
            }
        }
        if (!first) return
        updateMeta { it.copy(tls = cfg.engine.tlsStatus, persistence = cfg.engine.persistenceStatus) }
        restoreAccounts()
    }

    /** The engine could not be created (`error` is shown by the views). */
    fun failStart(error: PresentableError) {
        update { it.copy(engine = EngineStatus.Failed(error)) }
    }

    /** Stops the engine (blocks about a second: never on the UI thread). */
    fun shutdown() {
        var wasRunning = false
        update { s ->
            wasRunning = s.engine == EngineStatus.Running
            s.copy(engine = EngineStatus.Stopped)
        }
        if (wasRunning) cfg.engine.shutdown()
    }

    // ---- plumbing for intents ----

    /** Runs an engine call and returns its error in presentable form (no global error). */
    internal fun <T> performResult(action: Action, f: (EngineClient) -> T): IntentResult<T> {
        val name = L10n.s.action(action)
        if (state.engine != EngineStatus.Running) return IntentResult.Err(PresentableError.engineNotRunning(name))
        return try {
            IntentResult.Ok(f(cfg.engine))
        } catch (e: EngineException) {
            IntentResult.Err(PresentableError.fromEngine(e, name))
        }
    }

    /** Like [performResult], but also surfaces failures as `AppState.lastError` (the global banner). */
    internal fun <T> perform(action: Action, f: (EngineClient) -> T): IntentResult<T> {
        val r = performResult(action, f)
        if (r is IntentResult.Err) update { it.copy(lastError = r.error) }
        return r
    }

    fun dismissError() { update { it.copy(lastError = null) } }

    /** Records the network status (from the path source); views react to it. */
    fun setNetwork(status: NetworkStatus) { update { if (it.network != status) it.withNetwork(status) else it } }

    /** The Calls view was shown: missed calls are acknowledged (badge clears). */
    fun clearMissedCalls() { update { it.missedCallsCleared() } }

    fun dismissCall(id: CallId) {
        update { it.callDismissed(id) }
        reconcileSupervisedTransfer()
    }

    fun dismissTransferMessage(id: CallId) { update { it.transferMessageDismissed(id) } }

    /** Name of the account a call belongs to, for the call card. */
    fun accountTitle(call: CallInfo): String? = accountTitleIn(state, call)

    /**
     * Tells the core the network changed (or the device woke up). Best effort: a failure is returned, not shown; the core
     * keeps its own retry policy.
     */
    fun handleNetworkChange(): IntentResult<Unit> = performResult(Action.HandleNetworkChange) { it.handleNetworkChange() }

    /**
     * Replaces the core's explicit DNS servers at runtime (1..4 IP literals). Best effort: a failure is returned,
     * not shown as a global error banner.
     */
    fun setDnsServers(servers: List<String>): IntentResult<Unit> =
        performResult(Action.SetDnsServers) { it.setDnsServers(servers) }

    /** RTP counters of a live call, null when unavailable. */
    fun statistics(call: CallId): CallStatistics? = performResult(Action.ReadStatistics) { it.statistics(call) }.getOrNull()

    // ---- accounts (port of intents/accounts.rs) ----

    private fun failure(a: Action, detail: String) = PresentableError(L10n.s.actionFailed(L10n.s.action(a)), detail)

    private val hints get() = PasswordHints(cfg.prefs, cfg.identity)

    private fun secretError(action: Action, e: SecretStoreException) = PresentableError(L10n.s.actionFailed(L10n.s.action(action)), e.toString())

    /** Hands an account to the engine. `password` is forwarded to the engine only; it is not stored anywhere here. */
    fun addAccount(config: AccountConfiguration, password: String?): IntentResult<AccountId> {
        val r = perform(Action.AddAccount) { it.addAccount(config, password) }
        if (r is IntentResult.Ok) update { it.accountAdded(r.value, AccountSummary.from(config)) }
        return r
    }

    fun removeAccount(id: AccountId): IntentResult<Unit> {
        val r = perform(Action.RemoveAccount) { it.removeAccount(id) }
        if (r is IntentResult.Ok) update { it.accountRemoved(id) }
        return r
    }

    fun setRegistered(registered: Boolean, id: AccountId): IntentResult<Unit> =
        perform(if (registered) Action.Register else Action.Unregister) { it.setRegistered(id, registered) }

    /** Writes one account's settings to the core database (no-op without a database). Never writes a password. */
    private fun persistSave(s: StoredAccount): PresentableError? {
        if (meta.accountStorageMode != AccountStorageMode.Core) return null
        val saved = s.saved()
        return when (val r = performResult(Action.SaveAccount) { it.saveAccount(saved) }) {
            is IntentResult.Ok -> null
            is IntentResult.Err -> failure(Action.SaveAccount, L10n.s.accountWriteFailed(r.error.detail))
        }
    }

    private fun persistDelete(id: Uuid): PresentableError? {
        if (meta.accountStorageMode != AccountStorageMode.Core) return null
        return when (val r = performResult(Action.DeleteAccount) { it.deleteSavedAccount(id) }) {
            is IntentResult.Ok -> null
            is IntentResult.Err ->
                if (r.error.code == ErrorKind.NotFound) null
                else failure(Action.DeleteAccount, L10n.s.accountRemoveFailed(r.error.detail))
        }
    }

    /**
     * Reads the saved accounts from the core database, fetches each password from the secret store and hands the account
     * to the engine. A missing/unreadable password leaves the account visible as "password required"; nothing fails
     * silently.
     */
    internal fun restoreAccounts() {
        val load = loadAccounts(cfg.engine, cfg.secrets, hints)
        updateMeta { it.copy(accountStorageMode = load.mode ?: AccountStorageMode.SessionOnly, storageIssues = load.issues) }
        load.errors.lastOrNull()?.let { e -> update { it.copy(lastError = e) } }
        for (a in load.accounts) {
            if (a.passwordRequired) {
                update { it.profileUpserted(AccountProfile(a.settings, passwordRequired = true)) }
                continue
            }
            val config = a.settings.configuration()
            when (val r = performResult(Action.AddAccount) { it.addAccount(config, a.password) }) {
                is IntentResult.Ok -> update {
                    it.accountAdded(r.value, AccountSummary.from(config)).profileUpserted(AccountProfile(a.settings, r.value))
                }
                is IntentResult.Err -> update { it.profileUpserted(AccountProfile(a.settings, engineError = r.error.detail)) }
            }
        }
    }

    /** Re-adds the previous version of an edited account after a failure. */
    private fun restoreOld(existing: AccountProfile?, oldPassword: String?) {
        val ex = existing ?: return
        val config = ex.settings.configuration()
        when (val r = performResult(Action.AddAccount) { it.addAccount(config, oldPassword) }) {
            is IntentResult.Ok -> update {
                it.accountAdded(r.value, AccountSummary.from(config)).profileUpserted(AccountProfile(ex.settings, r.value))
            }
            is IntentResult.Err -> update {
                it.profileUpserted(AccountProfile(ex.settings, engineError = L10n.s.couldNotRestoreAfterEdit))
            }
        }
    }

    /**
     * Adds a new account or replaces an existing one (same `settings.id`). A non-empty `password` sets a new one; null or
     * empty keeps the saved password (edit). Returns the error to show inline, null on success. The engine has no
     * "update account", so an edit removes and re-adds the engine account.
     */
    fun saveAccount(settings: StoredAccount, password: String?, onlyIfIdle: Boolean = false): PresentableError? {
        if (state.engine != EngineStatus.Running) return failure(Action.SaveAccount, L10n.s.engineNotRunning)
        val st = state
        val existing = st.profiles.find { it.id == settings.id }
        val id = settings.id
        var s = settings.copy(
            sortOrder = existing?.settings?.sortOrder ?: (st.profiles.maxOfOrNull { it.settings.sortOrder }?.plus(1) ?: 0),
        )
        var pw: String? = password?.takeIf { it.isNotEmpty() }
        val newPassword = pw != null
        if (pw == null && existing?.settings?.hasPassword == true) {
            try {
                pw = cfg.secrets.password(id)
                    ?: return failure(Action.SaveAccount, L10n.s.passwordMissing)
            } catch (e: SecretStoreException) {
                return secretError(Action.ReadSavedPassword, e)
            }
        }
        s = s.copy(hasPassword = pw != null)

        // Remove the old engine account first (keeps user@domain unique in the engine).
        var oldPassword: String? = null
        val old = existing?.engineId
        if (existing != null && old != null) {
            if (existing.settings.hasPassword) {
                oldPassword = if (newPassword) runCatching { cfg.secrets.password(id) }.getOrNull() else pw
            }
            val r = performResult(Action.UpdateAccount) { if (onlyIfIdle) it.removeAccountIfIdle(old) else it.removeAccount(old) }
            if (r is IntentResult.Err) return r.error
            update { it.accountRemoved(old) }
        }

        val config = s.configuration()
        val newId = when (val r = performResult(Action.AddAccount) { it.addAccount(config, pw) }) {
            is IntentResult.Ok -> r.value
            is IntentResult.Err -> {
                restoreOld(existing, oldPassword)
                return r.error
            }
        }
        if (newPassword && pw != null) {
            try {
                cfg.secrets.setPassword(pw, id)
            } catch (e: SecretStoreException) {
                performResult(Action.UpdateAccount) { it.removeAccount(newId) }
                update { it.accountRemoved(newId) }
                restoreOld(existing, oldPassword)
                return secretError(Action.SavePassword, e)
            }
        }
        hints.set(id, s.hasPassword)
        val final = s
        update { it.accountAdded(newId, AccountSummary.from(config)).profileUpserted(AccountProfile(final, newId)) }
        return persistSave(final)
    }

    /** Enable = register, disable = unregister. Persists the flag. */
    fun setAccountEnabled(enabled: Boolean, profile: Uuid): PresentableError? {
        val p = state.profiles.find { it.id == profile }
        val eid = p?.engineId ?: return PresentableError(L10n.s.accountUnavailableTitle, L10n.s.accountUnknownToEngine)
        val r = performResult(if (enabled) Action.Register else Action.Unregister) { it.setRegistered(eid, enabled) }
        if (r is IntentResult.Err) {
            update { it.copy(lastError = r.error) }
            return r.error
        }
        val np = p.copy(settings = p.settings.copy(enabled = enabled))
        update { it.profileUpserted(np) }
        return persistSave(np.settings) // session-only (no write) when there is no database
    }

    /**
     * Deletes the account, its engine account and its secret-store item. Aborts without changes if the secret cannot be
     * deleted, so no orphaned password is left behind unnoticed.
     */
    fun deleteAccount(profile: Uuid): PresentableError? {
        val p = state.profiles.find { it.id == profile } ?: return null
        try {
            cfg.secrets.deletePassword(profile)
        } catch (e: SecretStoreException) {
            return secretError(Action.DeleteSavedPassword, e)
        }
        hints.set(profile, false)
        org.dringg.app.core.handoff.HandoffPrefs(cfg.prefs, cfg.identity).clear(profile) // park and pickup settings
        p.engineId?.let { eid ->
            val r = performResult(Action.RemoveAccount) { it.removeAccount(eid) }
            // The engine does not know it anymore: continue, the saved settings must still go.
            if (r is IntentResult.Err && r.error.code != ErrorKind.NotFound) update { it.copy(lastError = r.error) }
            update { it.accountRemoved(eid) }
        }
        update { it.profileRemoved(profile) }
        return persistDelete(profile)
    }

    // ---- calls (port of intents/calls.rs) ----

    fun subscribePresence(account: AccountId, destination: String): IntentResult<org.dringg.app.core.domain.PresenceId> =
        performResult(Action.SubscribePresence) { it.subscribePresence(account, destination) }
    fun unsubscribePresence(id: org.dringg.app.core.domain.PresenceId): IntentResult<Unit> =
        performResult(Action.UnsubscribePresence) { it.unsubscribePresence(id) }

    /** Places a call on `account` and returns the core's error for inline display. */
    fun placeCallOn(account: AccountId, destination: String): IntentResult<CallId> =
        performResult(Action.PlaceCall) { it.makeCall(account, destination) }

    /**
     * Places a call with the dial rules: engine running, an account, a registered account, fewer than 4 live calls and a
     * non-empty destination (the reason is the error). The account is `selected` when it is dialable, else the first
     * registered one. The destination is trimmed; the core validates the rest.
     */
    fun placeCall(destination: String, selected: Uuid?): IntentResult<CallId> {
        val s = state
        val dialable = s.dialableProfiles
        Dial.callDisabledReason(s.engine, s.profiles.isNotEmpty(), dialable.isNotEmpty(), destination, false, s.liveCalls.size)
            ?.let { return IntentResult.Err(failure(Action.PlaceCall, it)) }
        val profile = dialable.find { it.id == selected } ?: dialable.firstOrNull()
        val account = profile?.engineId ?: return IntentResult.Err(failure(Action.PlaceCall, L10n.s.noAccountRegistered))
        return placeCallOn(account, Dial.destination(destination))
    }

    /**
     * Answers a ringing call. A second answer (button and notification, double tap) while one is running is ignored; a
     * call that is no longer ringing is not answered.
     */
    fun answer(id: CallId): IntentResult<Unit> {
        if (!answering.add(id)) return IntentResult.Ok(Unit)
        try {
            val previouslyHandled = state.calls[id]?.userHandled ?: false
            update { it.userHandled(id) }
            val stillRinging = state.calls[id]?.let { it.state == CallState.Incoming } ?: true
            val result = if (stillRinging) perform(Action.Answer) { it.answer(id) } else IntentResult.Ok(Unit)
            if (result is IntentResult.Err) update { current ->
                val call = current.calls[id]
                if (call?.state == CallState.Incoming) current.copy(calls = current.calls + (id to call.copy(userHandled = previouslyHandled))) else current
            }
            return result
        } finally {
            answering.remove(id)
        }
    }

    /** Hangs up, or declines a ringing call (declining is not "missed"). */
    fun hangUp(id: CallId): IntentResult<Unit> {
        update { it.userHandled(id) }
        return perform(Action.HangUp) { it.hangUp(id) }
    }

    fun toggleHold(id: CallId): IntentResult<Unit> {
        val hold = state.calls[id]?.let { !it.isLocallyHeld } ?: return IntentResult.Ok(Unit)
        return if (hold) hold(id) else switchTo(id)
    }

    /** Puts an ACTIVE call on local hold. Nothing else is resumed (the core never does). */
    fun hold(id: CallId): IntentResult<Unit> {
        if (!permitsSourceControl(id)) return IntentResult.Err(supervisedError(L10n.s.supervisedTransferInProgress))
        val r = perform(Action.Hold) { it.setHold(id, true) }
        if (r is IntentResult.Ok) update { it.holdRequested(id, true) }
        return r
    }

    /**
     * "Switch to this call": `setHold(false)` resumes it and makes it the focused call; the core then puts the other
     * ACTIVE calls on hold. The focus is also moved here because resuming a call whose media is already ACTIVE (automatic
     * hold refused) may not produce an event.
     */
    fun switchTo(id: CallId): IntentResult<Unit> {
        if (!permitsSourceControl(id)) return IntentResult.Err(supervisedError(L10n.s.supervisedTransferInProgress))
        val r = perform(Action.SwitchCall) { it.setHold(id, false) }
        if (r is IntentResult.Ok) update { it.holdRequested(id, false).withAudioFocus(id) }
        return r
    }

    fun toggleMute(id: CallId): IntentResult<Unit> {
        val mute = state.calls[id]?.let { !it.muteRequested } ?: return IntentResult.Ok(Unit)
        val r = perform(if (mute) Action.Mute else Action.Unmute) { it.setMute(id, mute) }
        if (r is IntentResult.Ok) update { it.muteRequested(id, mute) }
        return r
    }

    /** Sends keypad tones to the call that may receive them: the audio-focus call with ACTIVE media, never another call. */
    fun sendDtmf(digits: String): IntentResult<Unit> {
        if (digits.isEmpty() || !digits.all(Dial::isDtmfCharacter)) {
            return IntentResult.Err(failure(Action.SendTone, L10n.s.onlyDigitsAsTones))
        }
        val target = Dial.dtmfTarget(state.audioFocusCall)
            ?: return IntentResult.Err(failure(Action.SendTone, L10n.s.noCallOnSpeaker))
        return perform(Action.SendTone) { it.sendDtmf(target, digits) }
    }

    /** The only call keypad tones may go to. */
    val dtmfTarget: CallId? get() = Dial.dtmfTarget(state.audioFocusCall)

    /**
     * Starts a blind transfer of `call` to `destination` (trimmed). The core validates the destination; its error is
     * returned for inline display. Nothing is sent when the call is not active or a transfer is already in flight.
     */
    fun transfer(call: CallId, destination: String): IntentResult<Unit> {
        if (state.supervisedTransfer != null) return IntentResult.Err(supervisedError(L10n.s.supervisedTransferInProgress))
        val c = state.calls[call]
        if (c == null || c.state != CallState.Active) return IntentResult.Err(failure(Action.Transfer, L10n.s.callNoLongerActive))
        if (!TransferPresentation.canStart(c.transfer)) {
            return IntentResult.Err(failure(Action.Transfer, L10n.s.transferInProgress))
        }
        return performResult(Action.Transfer) { it.transfer(call, Dial.destination(destination)) }
    }

    private fun supervisedError(detail: String): PresentableError =
        PresentableError(L10n.s.actionFailed(L10n.s.action(Action.Transfer)), detail)

    private fun permitsSourceControl(id: CallId): Boolean {
        if (state.supervisedTransfer?.sourceId != id) return true
        update { it.copy(lastError = supervisedError(L10n.s.supervisedTransferInProgress)) }
        return false
    }

    /**
     * Starts a supervised (attended) transfer: holds the source call if needed, dials the consultation target on the
     * same account, and tracks the consultation session in `AppState.supervisedTransfer`.
     */
    fun beginSupervisedTransfer(call: CallId, destination: String): IntentResult<Unit> {
        if (state.supervisedTransfer != null) return IntentResult.Err(supervisedError(L10n.s.supervisedTransferInProgress))
        val dest = Dial.destination(destination)
        if (dest.isEmpty() || dest.toByteArray(Charsets.UTF_8).size > 4096 || dest.any(Char::isISOControl)) {
            return IntentResult.Err(supervisedError(L10n.s.supervisedEnterValidDestination))
        }
        val source = state.calls[call]
        val account = source?.account
        if (source == null || source.state != CallState.Active || account == null) {
            return IntentResult.Err(supervisedError(L10n.s.callNoLongerActive))
        }
        if (!TransferPresentation.canStart(source.transfer)) {
            return IntentResult.Err(supervisedError(L10n.s.transferInProgress))
        }
        if (!state.canPlaceCall) {
            return IntentResult.Err(supervisedError(L10n.s.supervisedEndAnotherCall))
        }
        val session = SupervisedTransfer(
            id = supervisedSessionSeq.getAndIncrement(),
            sourceId = call,
            destination = dest,
            phase = SupervisedTransferPhase.Dialing,
            isBusy = true,
        )
        update { it.copy(supervisedTransfer = session) }
        val wasLocallyHeld = source.isLocallyHeld
        if (!wasLocallyHeld) {
            when (val holdResult = performResult(Action.Hold) { it.setHold(call, true) }) {
                is IntentResult.Err -> {
                    update { if (it.supervisedTransfer?.id == session.id) it.copy(supervisedTransfer = null) else it }
                    return holdResult
                }
                is IntentResult.Ok -> update { it.holdRequested(call, true) }
            }
        }
        if (state.supervisedTransfer?.id != session.id || state.calls[call]?.state != CallState.Active) {
            update { if (it.supervisedTransfer?.id == session.id) it.copy(supervisedTransfer = null) else it }
            if (!wasLocallyHeld && state.calls[call]?.state == CallState.Active) switchTo(call)
            return IntentResult.Err(supervisedError(L10n.s.callNoLongerActive))
        }
        val dialResult = performResult(Action.PlaceCall) { it.makeCall(account, dest) }
        if (state.supervisedTransfer?.id != session.id) {
            if (dialResult is IntentResult.Ok) perform(Action.HangUp) { it.hangUp(dialResult.value) }
            return IntentResult.Err(supervisedError(L10n.s.callNoLongerActive))
        }
        return when (dialResult) {
            is IntentResult.Err -> {
                update { if (it.supervisedTransfer?.id == session.id) it.copy(supervisedTransfer = null) else it }
                if (!wasLocallyHeld && state.calls[call]?.state == CallState.Active) switchTo(call)
                dialResult
            }
            is IntentResult.Ok -> {
                val consultation = dialResult.value
                update { s ->
                    val cur = s.supervisedTransfer
                    if (cur?.id == session.id) s.copy(supervisedTransfer = cur.copy(consultationId = consultation, isBusy = false)) else s
                }
                if (state.calls[call]?.state != CallState.Active) {
                    update { s ->
                        val cur = s.supervisedTransfer
                        if (cur?.id == session.id) s.copy(supervisedTransfer = cur.copy(isBusy = true)) else s
                    }
                    perform(Action.HangUp) { it.hangUp(consultation) }
                    update { if (it.supervisedTransfer?.id == session.id) it.copy(supervisedTransfer = null) else it }
                    if (!wasLocallyHeld && state.calls[call]?.state == CallState.Active) switchTo(call)
                    return IntentResult.Err(supervisedError(L10n.s.callNoLongerActive))
                }
                reconcileSupervisedTransfer()
                IntentResult.Ok(Unit)
            }
        }
    }

    /** Completes an active supervised transfer via `dg_call_transfer_attended` once the consultation call is active. */
    fun completeSupervisedTransfer(call: CallId): IntentResult<Unit> {
        val session = state.supervisedTransfer
        val consultation = session?.consultationId
        val source = state.calls[call]
        val target = consultation?.let { state.calls[it] }
        if (session == null || session.sourceId != call || !session.canComplete ||
            consultation == null || source == null || source.state != CallState.Active ||
            target == null || target.state != CallState.Active ||
            source.account == null || source.account != target.account
        ) {
            return IntentResult.Err(supervisedError(L10n.s.supervisedWaitConsultation))
        }
        if (!TransferPresentation.canStart(source.transfer) || !TransferPresentation.canStart(target.transfer)) {
            return IntentResult.Err(supervisedError(L10n.s.transferInProgress))
        }
        val previousTransfer = source.transfer
        val requested = TransferProgress(TransferPhase.Requested)
        update { s ->
            val cur = s.supervisedTransfer
            if (cur?.id != session.id) s
            else {
                val src = s.calls[call]
                val calls = if (src != null) s.calls + (call to src.copy(transfer = requested)) else s.calls
                s.copy(
                    calls = calls,
                    supervisedTransfer = cur.copy(phase = SupervisedTransferPhase.Transferring, isBusy = true),
                )
            }
        }
        val result = performResult(Action.Transfer) { it.transferAttended(call, consultation) }
        if (state.supervisedTransfer?.id != session.id) return result
        update { s ->
            val cur = s.supervisedTransfer
            if (cur?.id != session.id) s
            else if (result is IntentResult.Err) {
                val src = s.calls[call]
                val calls = if (src != null && src.transfer == requested) {
                    s.calls + (call to src.copy(transfer = previousTransfer))
                } else {
                    s.calls
                }
                s.copy(calls = calls, supervisedTransfer = cur.copy(phase = SupervisedTransferPhase.Failed, isBusy = false))
            } else {
                s.copy(supervisedTransfer = cur.copy(isBusy = false))
            }
        }
        reconcileSupervisedTransfer()
        return result
    }

    /** Cancels a supervised transfer: hangs up the consultation call (if live) and resumes the source call. */
    fun cancelSupervisedTransfer(call: CallId): IntentResult<Unit> {
        val session = state.supervisedTransfer
        if (session == null || session.sourceId != call || !session.canCancel) {
            return IntentResult.Err(supervisedError(L10n.s.supervisedWaitOutcome))
        }
        update { s ->
            val cur = s.supervisedTransfer
            if (cur?.id == session.id) s.copy(supervisedTransfer = cur.copy(isBusy = true)) else s
        }
        val consultation = session.consultationId
        if (consultation != null && !state.isRetired(consultation) && state.calls[consultation]?.isEnded != true) {
            val hangupResult = performResult(Action.HangUp) { it.hangUp(consultation) }
            if (hangupResult is IntentResult.Err) {
                update { s ->
                    val cur = s.supervisedTransfer
                    if (cur?.id == session.id) s.copy(supervisedTransfer = cur.copy(isBusy = false)) else s
                }
                return hangupResult
            }
        }
        if (state.supervisedTransfer?.id != session.id) return IntentResult.Ok(Unit)
        if (state.calls[call]?.state == CallState.Active) {
            val resumeResult = performResult(Action.SwitchCall) { it.setHold(call, false) }
            if (resumeResult is IntentResult.Err) {
                update { s ->
                    val cur = s.supervisedTransfer
                    if (cur?.id == session.id) s.copy(supervisedTransfer = cur.copy(isBusy = false, phase = SupervisedTransferPhase.Failed)) else s
                }
                return resumeResult
            }
            update { it.holdRequested(call, false).withAudioFocus(call) }
        }
        update { if (it.supervisedTransfer?.id == session.id) it.copy(supervisedTransfer = null) else it }
        return IntentResult.Ok(Unit)
    }

    private fun reconcileSupervisedTransfer() {
        var hangupToSchedule: Pair<Long, CallId>? = null
        update { s ->
            val session = s.supervisedTransfer ?: return@update s
            if (session.isBusy) return@update s
            val source = s.calls[session.sourceId]
            val succeeded = source?.transfer?.phase == TransferPhase.Succeeded
            if (succeeded || source == null || source.isEnded) {
                val shouldEndConsultation = succeeded || session.phase != SupervisedTransferPhase.Transferring
                val consultation = session.consultationId
                if (shouldEndConsultation && consultation != null &&
                    !s.isRetired(consultation) && s.calls[consultation]?.isEnded != true
                ) {
                    hangupToSchedule = session.id to consultation
                    s.copy(supervisedTransfer = session.copy(isBusy = true, pendingHangup = true))
                } else {
                    s.copy(supervisedTransfer = null)
                }
            } else if (session.phase == SupervisedTransferPhase.Transferring) {
                if (source.transfer?.phase == TransferPhase.Failed) {
                    s.copy(supervisedTransfer = session.copy(phase = SupervisedTransferPhase.Failed))
                } else {
                    s
                }
            } else {
                val consultation = session.consultationId ?: return@update s
                if (s.isRetired(consultation) || s.calls[consultation]?.isEnded == true) {
                    s.copy(supervisedTransfer = session.copy(phase = SupervisedTransferPhase.Failed))
                } else if (session.phase != SupervisedTransferPhase.Failed) {
                    val nextPhase = if (s.calls[consultation]?.state == CallState.Active) {
                        SupervisedTransferPhase.Ready
                    } else {
                        SupervisedTransferPhase.Dialing
                    }
                    s.copy(supervisedTransfer = session.copy(phase = nextPhase))
                } else {
                    s
                }
            }
        }
        hangupToSchedule?.let { (sessionId, consultation) ->
            cfg.schedule {
                perform(Action.HangUp) { it.hangUp(consultation) }
                update { if (it.supervisedTransfer?.id == sessionId) it.copy(supervisedTransfer = null) else it }
            }
        }
    }
}
