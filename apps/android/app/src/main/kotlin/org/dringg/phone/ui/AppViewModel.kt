package org.dringg.phone.ui

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.intents.DialPadModel
import org.dringg.app.core.intents.HistoryModel
import org.dringg.app.core.intents.IntentResult
import org.dringg.app.core.intents.Meta
import org.dringg.app.core.intents.PadMode
import org.dringg.app.core.intents.Subscriber
import org.dringg.app.core.intents.TransferSheetModel
import org.dringg.app.core.presentation.AccountForm
import org.dringg.app.core.presentation.AppStatus
import org.dringg.app.core.presentation.AppearanceMode
import org.dringg.app.core.presentation.DiagnosticsLogLevel
import org.dringg.app.core.presentation.DiagnosticsReport
import org.dringg.app.core.presentation.HistoryRowPresentation
import org.dringg.app.core.presentation.TimeContext
import org.dringg.app.core.state.AppState
import org.dringg.phone.AppContainer
import org.dringg.phone.EngineMode
import org.dringg.phone.demo.DemoSupport
import org.dringg.phone.engine.NativeEngine
import org.dringg.phone.push.HostedGatewaySupport

enum class Tab(val title: String) { Keypad("Keypad"), Calls("Calls"), History("History"), Contacts("Contacts"), Settings("Settings") }

/** Screens shown over the tabs (back returns to the tab). */
sealed class Overlay {
    data class AccountEdit(val id: Uuid?) : Overlay()
    data object Diagnostics : Overlay()
}

data class DialUi(
    val text: String = "",
    val error: PresentableError? = null,
    val placing: Boolean = false,
    val sentTones: String = "",
    val padMode: PadMode = PadMode.Tones,
    val selectedProfile: Uuid? = null,
)

data class HistoryUi(
    val rows: List<HistoryRowPresentation> = emptyList(),
    val total: Int = 0,
    val loaded: Boolean = false,
    val canLoadMore: Boolean = false,
    val error: PresentableError? = null,
    val unavailableReason: String? = null,
)

data class TransferUi(val call: CallId, val remoteName: String, val destination: String, val error: PresentableError?, val disabledReason: String?)

data class FormUi(val form: AccountForm, val isNew: Boolean, val saving: Boolean = false, val error: PresentableError? = null)

/**
 * The single ViewModel of the single activity. Renders core-logic's display models and forwards intents: every intent
 * that may call the engine runs on the container's serial [org.dringg.app.core.intents.IntentQueue] (never the main
 * thread); text edits of the dial field run on the caller's thread (they never touch the engine).
 */
class AppViewModel(val container: AppContainer, private val hostedController: org.dringg.phone.push.HostedGatewayController? = null) : ViewModel() {
    private val store = container.store
    private val queue = container.queue
    private val dial = DialPadModel()
    private val history = HistoryModel()
    val contacts = ContactsController(container.queue, container.contactsRepository, container.ids, store)
    val hostedGateway get() = hostedController ?: HostedGatewaySupport.controllerFor(container)
    private var transferModel: TransferSheetModel? = null

    val state: StateFlow<AppState> = store.stateFlow
    val meta: StateFlow<Meta> = store.metaFlow

    private val _tab = MutableStateFlow(Tab.Keypad)
    val tab: StateFlow<Tab> = _tab.asStateFlow()
    private val _overlay = MutableStateFlow<Overlay?>(null)
    val overlay: StateFlow<Overlay?> = _overlay.asStateFlow()
    private val _dial = MutableStateFlow(DialUi())
    val dialUi: StateFlow<DialUi> = _dial.asStateFlow()
    private val _contactCalling = MutableStateFlow(false)
    val contactCalling: StateFlow<Boolean> = _contactCalling.asStateFlow()
    private val _history = MutableStateFlow(HistoryUi())
    val historyUi: StateFlow<HistoryUi> = _history.asStateFlow()
    private val _transfer = MutableStateFlow<TransferUi?>(null)
    val transferUi: StateFlow<TransferUi?> = _transfer.asStateFlow()
    private val _form = MutableStateFlow<FormUi?>(null)
    val formUi: StateFlow<FormUi?> = _form.asStateFlow()
    private val _now = MutableStateFlow(container.clock.now())
    /** Advances once a second while a call shows a running duration. */
    val now: StateFlow<Timestamp> = _now.asStateFlow()
    private val _appearance = MutableStateFlow(AppearanceMode.fromStored(container.prefs.getString(appearanceKey)))
    val appearance: StateFlow<AppearanceMode> = _appearance.asStateFlow()
    private val _nextLogLevel = MutableStateFlow(DiagnosticsLogLevel.fromStored(container.prefs.getString(logLevelKey)))
    val nextLogLevel: StateFlow<DiagnosticsLogLevel> = _nextLogLevel.asStateFlow()
    /** Whether RECORD_AUDIO is granted (refreshed by the activity on resume and after the permission prompt). */
    private val _microphoneGranted = MutableStateFlow(true)
    val microphoneGranted: StateFlow<Boolean> = _microphoneGranted.asStateFlow()

    val isDemo: Boolean get() = container.engineMode == EngineMode.Demo

    private val appearanceKey get() = container.identity.prefKey("appearance")
    private val logLevelKey get() = container.identity.prefKey(DiagnosticsLogLevel.KEY)

    private var unsubscribe: (() -> Unit)? = null

    init {
        unsubscribe = store.observe(Subscriber { old, new ->
            if (HistoryModel.needsReload(old, new) || old.engine != new.engine) queue.submit { reloadHistory() }
            if (old.liveCalls.isEmpty() && new.liveCalls.isNotEmpty() && _tab.value == Tab.Keypad && new.liveCalls.any { it.state != org.dringg.app.core.domain.CallState.Incoming }) {
                _tab.value = Tab.Calls
            }
            transferModel?.let { publishTransfer(it) }
        })
        viewModelScope.launch {
            while (true) {
                delay(1000)
                if (AppStatus.needsDurationTicker(store.state)) _now.value = container.clock.now()
            }
        }
        queue.submit { reloadHistory() }
    }

    private fun run(block: () -> Unit) {
        queue.submit {
            block()
            publishDial()
        }
    }

    // ---- navigation ----

    fun selectTab(t: Tab) {
        _tab.value = t
        _overlay.value = null
        if (t == Tab.Calls) store.clearMissedCalls()
        if (t == Tab.History) queue.submit { reloadHistory() }
    }

    fun openDiagnostics() { _overlay.value = Overlay.Diagnostics }

    /** Back: closes the transfer sheet, then an overlay. Returns false when there was nothing to close. */
    fun back(): Boolean {
        if (_transfer.value != null) { closeTransfer(); return true }
        if (_tab.value == Tab.Contacts && contacts.cancelEdit()) return true
        if (_overlay.value != null) { _overlay.value = null; _form.value = null; return true }
        if (_tab.value != Tab.Keypad) { _tab.value = Tab.Keypad; return true }
        return false
    }

    fun dismissError() = store.dismissError()

    fun setMicrophoneGranted(granted: Boolean) { _microphoneGranted.value = granted }

    // ---- keypad ----

    private fun publishDial() {
        _dial.value = DialUi(dial.text, dial.error, dial.placing, dial.sentTones, dial.padMode, dial.selectedProfile)
    }

    fun padSendsTones(): Boolean = dial.padSendsTones(store.state)

    fun pressKey(key: Char) {
        if (dial.padSendsTones(store.state)) run { dial.press(store, key) } else { dial.press(store, key); publishDial() }
    }

    fun longPressZero() {
        dial.longPressZero(store)
        // Compose's long press is never followed by a tap of the same key: nothing to suppress afterwards.
        dial.clearZeroSuppression()
        publishDial()
    }

    fun backspace() { dial.backspace(); publishDial() }
    fun clearDial() { dial.clear(); publishDial() }
    fun dialTextChanged(new: String) { dial.textChanged(dial.text, new); publishDial() }
    fun setPadMode(mode: PadMode) { dial.padMode = mode; publishDial() }
    fun selectProfile(id: Uuid) { dial.selectedProfile = id; contacts.selectAccount(id); publishDial() }
    fun dismissDialError() { dial.dismissError(); publishDial() }

    /** Call button. Switches to the Calls tab when the core accepted the call. */
    fun call() {
        _dial.value = _dial.value.copy(placing = true)
        run {
            if (dial.call(store) != null) {
                dial.padMode = PadMode.Tones
                _tab.value = Tab.Calls
            }
        }
    }

    // ---- calls ----

    fun answer(id: CallId) = run { if (store.answer(id).isOk) _tab.value = Tab.Calls }
    fun hangUp(id: CallId) = run { store.hangUp(id) }
    fun toggleMute(id: CallId) = run { store.toggleMute(id) }
    fun toggleHold(id: CallId) = run { store.toggleHold(id) }
    fun switchTo(id: CallId) = run { store.switchTo(id) }
    fun hold(id: CallId) = run { store.hold(id) }
    fun dismissCall(id: CallId) = store.dismissCall(id)
    fun dismissTransferMessage(id: CallId) = store.dismissTransferMessage(id)
    fun sendTone(key: Char) = run { store.sendDtmf(key.toString()) }

    /** "Add call": the keypad dials a new number while the current call stays on. */
    fun addCall() {
        dial.padMode = PadMode.Dial
        publishDial()
        selectTab(Tab.Keypad)
    }

    /** Invoked after the same microphone gate as the keypad. Keep its draft and use its selected/default account. */
    fun callContact(address: String) {
        if (_contactCalling.value) return
        val selected = dial.selectedProfile
        _contactCalling.value = true
        _inlineError.value = null
        queue.submit {
            try {
                when (val result = store.placeCall(address, selected)) {
                    is IntentResult.Ok -> {
                        dial.padMode = PadMode.Tones
                        publishDial()
                        _tab.value = Tab.Calls
                    }
                    is IntentResult.Err -> _inlineError.value = result.error
                }
            } finally { _contactCalling.value = false }
        }
    }

    fun openTransfer(id: CallId) {
        val c = store.state.calls[id] ?: return
        val m = TransferSheetModel(id, org.dringg.app.core.presentation.Text.remotePartyName(c.remoteUri))
        transferModel = m
        publishTransfer(m)
    }

    private fun publishTransfer(m: TransferSheetModel) {
        if (transferModel !== m) return
        _transfer.value = TransferUi(m.call, m.remoteName, m.destination, m.error, m.disabledReason(store.state))
    }

    fun transferDestinationChanged(new: String) {
        val m = transferModel ?: return
        m.destinationChanged(m.destination, new)
        publishTransfer(m)
    }

    fun submitTransfer() {
        val m = transferModel ?: return
        queue.submit {
            if (m.submit(store)) closeTransfer() else publishTransfer(m)
        }
    }

    fun closeTransfer() {
        transferModel = null
        _transfer.value = null
    }

    // ---- history ----

    private fun timeContext(): TimeContext {
        val now = container.clock.now()
        return TimeContext(now, container.clock.utcOffsetMinutes(now))
    }

    private fun publishHistory() {
        _history.value = HistoryUi(
            rows = history.rows(timeContext()),
            total = history.total,
            loaded = history.loaded,
            canLoadMore = history.canLoadMore,
            error = history.error,
            unavailableReason = HistoryModel.unavailableReason(store),
        )
    }

    private fun reloadHistory() {
        history.reload(store)
        publishHistory()
    }

    fun loadMoreHistoryIfNeeded(id: Long) {
        if (!history.canLoadMore) return
        queue.submit { history.loadMoreIfNeeded(store, id); publishHistory() }
    }

    fun deleteHistory(id: Long) = queue.submit { history.delete(store, id); publishHistory() }
    fun clearHistory() = queue.submit { history.clear(store); publishHistory() }
    fun dismissHistoryError() { history.dismissError(); publishHistory() }

    fun callBack(id: Long) {
        queue.submit {
            val e = history.entry(id)
            if (e != null && history.callBack(store, e) != null) _tab.value = Tab.Calls
            publishHistory()
        }
    }

    fun callBackDisabledReason(id: Long): String? = history.entry(id)?.let { history.callBackDisabledReason(store, it) }

    // ---- accounts ----

    fun startAddAccount() {
        val m = store.meta
        _form.value = FormUi(AccountForm.new(m.tls.isAvailable, m.tlsUnavailableReason), isNew = true)
        _overlay.value = Overlay.AccountEdit(null)
    }

    fun startEditAccount(id: Uuid) {
        if (hostedAccountMustBeDisconnected(id)) return
        val p = store.state.profiles.find { it.id == id } ?: return
        val m = store.meta
        _form.value = FormUi(AccountForm.editing(p.settings, m.tls.isAvailable, m.tlsUnavailableReason), isNew = false)
        _overlay.value = Overlay.AccountEdit(id)
    }

    fun formChanged(f: AccountForm) {
        _form.value = _form.value?.copy(form = f, error = null)
    }

    fun saveForm() {
        val ui = _form.value ?: return
        if (!ui.form.canSave || ui.saving) return
        ui.form.editingId?.let { if (hostedAccountMustBeDisconnected(it)) return }
        _form.value = ui.copy(saving = true, error = null)
        val settings = ui.form.settings(container.ids.newUuid())
        val password = ui.form.password
        queue.submit {
            val err = store.saveAccount(settings, password)
            if (err == null) {
                _form.value = null
                _overlay.value = null
            } else {
                _form.value = _form.value?.copy(saving = false, error = err)
            }
        }
    }

    fun deleteAccount(id: Uuid) {
        if (hostedAccountMustBeDisconnected(id)) return
        queue.submit {
            val err = store.deleteAccount(id)
            if (err == null) {
                _form.value = null
                _overlay.value = null
            } else if (_form.value != null) {
                _form.value = _form.value?.copy(error = err)
            } else {
                _inlineError.value = err
            }
        }
    }

    fun setAccountEnabled(id: Uuid, enabled: Boolean) {
        hostedGateway?.takeIf { it.isRouted(id) }?.let { it.setAccountEnabled(id, enabled); return }
        if (hostedAccountMustBeDisconnected(id)) return
        queue.submit { store.setAccountEnabled(enabled, id)?.let { _inlineError.value = it } }
    }

    private fun hostedAccountMustBeDisconnected(id: Uuid): Boolean {
        val hosted = hostedGateway ?: return false
        if (!hosted.requiresHostedCleanup(id)) return false
        hosted.editingRequiresDisable(id)
        _overlay.value = null
        _tab.value = Tab.Settings
        return true
    }

    /** Errors of intents started outside a form (account switch, delete from a list), shown like the global banner. */
    private val _inlineError = MutableStateFlow<PresentableError?>(null)
    val inlineError: StateFlow<PresentableError?> = _inlineError.asStateFlow()
    fun dismissInlineError() { _inlineError.value = null }

    /** Notice action "Try Again": a new registration attempt (401/403/407 are not retried by the core itself). */
    fun retryRegistration(id: Uuid) {
        val eid = store.state.profiles.find { it.id == id }?.engineId ?: return
        queue.submit { store.setRegistered(true, eid) }
    }

    // ---- settings and diagnostics ----

    fun setAppearance(mode: AppearanceMode) {
        container.prefs.setString(appearanceKey, mode.name)
        _appearance.value = mode
    }

    fun setNextLogLevel(level: DiagnosticsLogLevel) {
        container.prefs.setString(logLevelKey, level.name)
        _nextLogLevel.value = level
    }

    val logLevelThisLaunch: DiagnosticsLogLevel get() = container.logLevelThisLaunch

    val engineDescription: String
        get() = when (container.engineMode) {
            EngineMode.Demo -> "demo engine (debug build, no network)"
            EngineMode.Injected -> "test engine"
            EngineMode.Native -> NativeEngine.coreVersion.ifEmpty { "native core" }
        }

    /** The whole Diagnostics report (screen, Copy, Share). Never contains a password. */
    suspend fun diagnosticsText(): String = withContext(Dispatchers.Default) {
        val now = container.clock.now()
        DiagnosticsReport.make(
            app = "Dringg Phone ${container.appVersion}".trim(),
            system = AppContainer.systemDescription,
            engine = "${AppStatus.engineStatus(store.state.engine).text}; $engineDescription" +
                (container.startupFailure?.let { "; startup failure: ${it.text}" } ?: ""),
            logLevel = container.logLevelThisLaunch.title,
            network = container.currentNetworkSummary(),
            accounts = DiagnosticsReport.accounts(store.state),
            log = container.logs.lines(),
            utcOffsetMinutes = container.clock.utcOffsetMinutes(now),
            tls = container.tlsTrustSummary?.let { t ->
                val m = store.meta
                // What the RUNNING engine accepted, plus what was exported (count, file presence; never the contents).
                t.copy(
                    enabled = m.tls.isAvailable,
                    bundlePresent = container.tlsBundleExists(),
                    reason = if (m.tls.isAvailable) null else (m.tlsUnavailableReason ?: t.reason),
                )
            },
        )
    }

    fun simulateIncomingCall() {
        if (isDemo) DemoSupport.simulateIncomingCall(container.holder.target)
    }

    fun onForeground() = container.onForeground()

    override fun onCleared() { unsubscribe?.invoke(); contacts.close() }
}
