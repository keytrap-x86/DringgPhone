package org.dringg.phone.ui

import android.os.Build
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.intents.DialPadModel
import org.dringg.app.core.intents.HistoryModel
import org.dringg.app.core.intents.IntentResult
import org.dringg.app.core.intents.Meta
import org.dringg.app.core.intents.PadMode
import org.dringg.app.core.intents.Subscriber
import org.dringg.app.core.intents.TransferContact
import org.dringg.app.core.intents.TransferSheetModel
import org.dringg.app.core.platform.NetworkStatus
import org.dringg.app.core.presentation.AccountForm
import org.dringg.app.core.presentation.AppStatus
import org.dringg.app.core.presentation.AppearanceMode
import org.dringg.app.core.presentation.DiagnosticsLogLevel
import org.dringg.app.core.presentation.DiagnosticsReport
import org.dringg.app.core.presentation.HistoryRowPresentation
import org.dringg.app.core.presentation.RegistrationNotice
import org.dringg.app.core.presentation.TimeContext
import org.dringg.app.core.state.AccountProfile
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.TransferMode
import org.dringg.phone.AppContainer
import org.dringg.phone.EngineMode
import org.dringg.phone.demo.DemoSupport
import org.dringg.phone.engine.NativeEngine
import org.dringg.phone.platform.LocalNetworkClassifier
import org.dringg.phone.push.HostedGatewaySupport
import org.dringg.phone.telecom.CallAudioState

enum class Tab(val title: String) { Keypad("Phone"), History("History"), Contacts("Contacts"), Settings("Settings") }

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

data class TransferUi(
    val call: CallId,
    val remoteName: String,
    val mode: TransferMode = TransferMode.Blind,
    val destination: String = "",
    val contactQuery: String = "",
    val hasContacts: Boolean = false,
    val contactChoices: List<TransferContact> = emptyList(),
    val contactChoicesTruncated: Boolean = false,
    val selectedContactId: Uuid? = null,
    val selectedNumberId: Uuid? = null,
    val contactsUnavailable: Boolean = false,
    val submitting: Boolean = false,
    val error: PresentableError? = null,
    val disabledReason: String? = null,
)

/** The "Move to device" sheet: the call's account's other devices, the selection and why "Ring" is disabled. */
data class MoveUi(
    val call: CallId,
    val remoteName: String,
    val choices: List<org.dringg.app.core.presentation.HandoffPresentation.MoveChoice>,
    val selected: Set<String>,
    val error: String? = null,
    val submitting: Boolean = false,
    val disabledReason: String? = null,
    /** The devices are being fetched (the sheet fetches them when it opens, then every 5 s while open). */
    val loading: Boolean = true,
) {
    override fun toString(): String = "MoveUi{${call.raw} ${choices.size} devices}"
}

data class FormUi(val form: AccountForm, val isNew: Boolean, val saving: Boolean = false, val error: PresentableError? = null)

/**
 * The single ViewModel of the single activity. Renders core-logic's display models and forwards intents: every intent
 * that may call the engine runs on the container's serial [org.dringg.app.core.intents.IntentQueue] (never the main
 * thread); text edits of the dial field run on the caller's thread (they never touch the engine).
 */
class AppViewModel(
    val container: AppContainer,
    private val hostedController: org.dringg.phone.push.HostedGatewayController? = null,
    private val sdkInt: Int = Build.VERSION.SDK_INT,
    private val localNetworkClassifier: LocalNetworkClassifier = LocalNetworkClassifier(),
) : ViewModel() {
    private val store = container.store
    private val queue = container.queue
    private val dial = DialPadModel()
    private val history = HistoryModel()
    val contacts = ContactsController(container.queue, container.contactsRepository, container.ids, store)
    val hostedGateway get() = hostedController ?: HostedGatewaySupport.controllerFor(container)
    private val transferModel = AtomicReference<TransferSheetModel?>(null)
    private val handoff = container.handoff

    /**
     * The state every screen draws: the core's state with the ONE party override applied (retrieve, takeover and pickup
     * calls show who they are with, never the dialled slot or code). Engine decisions keep reading `store.state`.
     */
    val state: StateFlow<AppState> = combine(store.stateFlow, handoff.snapshot) { st, _ -> handoff.display(st) }
        .stateIn(viewModelScope, SharingStarted.Eagerly, handoff.display(store.state))
    /** "Move to device" as the screens see it (source banner, takeover prompts). */
    val handoffSnapshot: StateFlow<org.dringg.app.core.handoff.HandoffSnapshot> = handoff.snapshot
    val meta: StateFlow<Meta> = store.metaFlow

    private val _tab = MutableStateFlow(Tab.Keypad)
    val tab: StateFlow<Tab> = _tab.asStateFlow()
    private val _overlay = MutableStateFlow<Overlay?>(null)
    val overlay: StateFlow<Overlay?> = _overlay.asStateFlow()
    /** The full-screen call overlay was minimized by the user (chevron, Back, or Add call): the green return bar shows instead. */
    private val _callScreenMinimized = MutableStateFlow(false)
    val callScreenMinimized: StateFlow<Boolean> = _callScreenMinimized.asStateFlow()
    private var knownCallIds: Set<CallId> = emptySet()
    private val _dial = MutableStateFlow(DialUi())
    val dialUi: StateFlow<DialUi> = _dial.asStateFlow()
    private val _contactCalling = MutableStateFlow(false)
    val contactCalling: StateFlow<Boolean> = _contactCalling.asStateFlow()
    private val _history = MutableStateFlow(HistoryUi())
    val historyUi: StateFlow<HistoryUi> = _history.asStateFlow()
    private val _transfer = MutableStateFlow<TransferUi?>(null)
    val transferUi: StateFlow<TransferUi?> = _transfer.asStateFlow()
    private val _move = MutableStateFlow<MoveUi?>(null)
    val moveUi: StateFlow<MoveUi?> = _move.asStateFlow()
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
    /** Whether ACCESS_LOCAL_NETWORK is granted (API 37+; always true on API 36 and below). */
    private val _localNetworkGranted = MutableStateFlow(true)
    val localNetworkGranted: StateFlow<Boolean> = _localNetworkGranted.asStateFlow()
    /** Whether ACCESS_LOCAL_NETWORK can still be requested in-app (false when permanently denied). */
    private val _canRequestLocalNetwork = MutableStateFlow(true)
    val canRequestLocalNetwork: StateFlow<Boolean> = _canRequestLocalNetwork.asStateFlow()
    /** Saved profiles classified as targeting a local/private address. */
    private val _localAccountIds = MutableStateFlow<Set<Uuid>>(emptySet())
    val localAccountIds: StateFlow<Set<Uuid>> = _localAccountIds.asStateFlow()
    /** Local accounts currently blocked from registering due to missing ACCESS_LOCAL_NETWORK on API 37+. */
    val localNetworkBlockedAccounts: StateFlow<Set<Uuid>> = combine(_localNetworkGranted, _localAccountIds) { granted, locals ->
        if (sdkInt >= LOCAL_NETWORK_MIN_SDK && !granted) locals else emptySet()
    }.stateIn(viewModelScope, SharingStarted.Eagerly, emptySet())
    /** One-shot request for DringgApp to show LocalNetworkGate's rationale dialog. */
    private val _localNetworkPromptRequested = MutableStateFlow(false)
    val localNetworkPromptRequested: StateFlow<Boolean> = _localNetworkPromptRequested.asStateFlow()
    /** Live Telecom audio endpoints and active output route for the current call. */
    val callAudio: StateFlow<CallAudioState> = container.callIntegration.audioState
    private val _audioSheetOpen = MutableStateFlow(false)
    val audioSheetOpen: StateFlow<Boolean> = _audioSheetOpen.asStateFlow()

    val isDemo: Boolean get() = container.engineMode == EngineMode.Demo

    private val appearanceKey get() = container.identity.prefKey("appearance")
    private val logLevelKey get() = container.identity.prefKey(DiagnosticsLogLevel.KEY)
    private val localNetworkRequestedKey get() = container.identity.prefKey("local_network_requested")

    private val classifiedHostKeys = ConcurrentHashMap<Uuid, Pair<String, String?>>()
    private var promptedOnResumeThisSession = false

    private var unsubscribe: (() -> Unit)? = null

    init {
        syncLocalAccounts(store.state.profiles)
        unsubscribe = store.observe(Subscriber { old, new ->
            if (old.profiles != new.profiles) syncLocalAccounts(new.profiles)
            if (HistoryModel.needsReload(old, new) || old.engine != new.engine) queue.submit { reloadHistory() }
            val ids = new.calls.keys
            if (ids.isEmpty()) {
                _callScreenMinimized.value = false
            } else if ((ids - knownCallIds).isNotEmpty()) {
                // Any new call (incoming or outgoing) brings the full-screen call overlay back.
                _callScreenMinimized.value = false
            }
            knownCallIds = ids
            if (_tab.value == Tab.History && new.missedCalls.isNotEmpty()) store.clearMissedCalls()
            transferModel.get()?.let { publishTransfer(it) }
            _move.update { m -> m?.copy(disabledReason = moveDisabledReason(m)) }
            if (new.liveCalls.isEmpty()) _audioSheetOpen.value = false
        })
        viewModelScope.launch {
            callAudio.collect { audio ->
                if (!audio.canPickRoute) _audioSheetOpen.value = false
            }
        }
        viewModelScope.launch {
            while (true) {
                delay(1000)
                if (AppStatus.needsDurationTicker(store.state)) _now.value = container.clock.now()
            }
        }
        queue.submit { reloadHistory() }
        viewModelScope.launch { handoff.inputsFlow.collect { followInputs(it) } }
        viewModelScope.launch {
            contacts.state.collect { c ->
                val m = transferModel.get() ?: return@collect
                m.updateContacts(c.allContacts)
                publishTransfer(m)
            }
        }
        handoff.refreshInputs()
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
        if (t == Tab.History) {
            store.clearMissedCalls()
            queue.submit { reloadHistory() }
        }
    }

    fun minimizeCallScreen() { _callScreenMinimized.value = true }

    fun restoreCallScreen() {
        _overlay.value = null
        _callScreenMinimized.value = false
    }

    fun openDiagnostics() { _overlay.value = Overlay.Diagnostics }

    /** Back: closes the audio, transfer or move sheet, then an overlay, then minimizes the call screen. Returns false when nothing to close. */
    fun back(): Boolean {
        if (_audioSheetOpen.value) { closeAudioSheet(); return true }
        if (_transfer.value != null) { closeTransfer(); return true }
        if (_move.value != null) { closeMove(); return true }
        if (_overlay.value != null) { _overlay.value = null; _form.value = null; return true }
        if (state.value.calls.isNotEmpty() && !_callScreenMinimized.value) { _callScreenMinimized.value = true; return true }
        if (_tab.value == Tab.Contacts && contacts.cancelEdit()) return true
        if (_tab.value != Tab.Keypad) { _tab.value = Tab.Keypad; return true }
        return false
    }

    fun dismissError() = store.dismissError()

    fun setMicrophoneGranted(granted: Boolean) { _microphoneGranted.value = granted }

    fun hasRequestedLocalNetworkBefore(): Boolean = container.prefs.getString(localNetworkRequestedKey) == "true"

    fun markLocalNetworkRequested() {
        container.prefs.setString(localNetworkRequestedKey, "true")
    }

    fun consumeLocalNetworkPromptRequest() {
        _localNetworkPromptRequested.value = false
    }

    fun setLocalNetworkGranted(granted: Boolean, canRequest: Boolean = granted || _canRequestLocalNetwork.value) {
        if (sdkInt < LOCAL_NETWORK_MIN_SDK) {
            _localNetworkGranted.value = true
            _canRequestLocalNetwork.value = true
            return
        }
        val wasGranted = _localNetworkGranted.value
        _localNetworkGranted.value = granted
        _canRequestLocalNetwork.value = if (granted) true else canRequest
        if (!wasGranted && granted) {
            val locals = _localAccountIds.value
            val st = store.state
            for (p in st.profiles) {
                if (p.settings.enabled && p.id in locals && st.registrationOf(p)?.registration == RegistrationState.Failed) {
                    retryRegistration(p.id)
                }
            }
        }
    }

    private fun syncLocalAccounts(profiles: List<AccountProfile>) {
        val currentIds = profiles.map { it.id }.toSet()
        classifiedHostKeys.keys.retainAll(currentIds)
        _localAccountIds.update { it.intersect(currentIds) }
        for (p in profiles) {
            val key = p.settings.domain to p.settings.outboundProxy
            if (classifiedHostKeys[p.id] == key) continue
            classifiedHostKeys[p.id] = key
            when {
                localNetworkClassifier.isKnownLocalAccount(key.first, key.second) ->
                    _localAccountIds.update { it + p.id }
                !localNetworkClassifier.needsDnsResolution(key.first, key.second) ->
                    _localAccountIds.update { it - p.id }
                else -> viewModelScope.launch {
                    val local = localNetworkClassifier.isLocalAccount(key.first, key.second)
                    if (classifiedHostKeys[p.id] == key) {
                        _localAccountIds.update { if (local) it + p.id else it - p.id }
                    }
                }
            }
        }
    }

    private fun evaluateAccountLocalityAndPromptIfNeeded(id: Uuid, domain: String, outboundProxy: String?) {
        val key = domain to outboundProxy
        classifiedHostKeys[id] = key
        when {
            localNetworkClassifier.isKnownLocalAccount(domain, outboundProxy) -> {
                _localAccountIds.update { it + id }
                requestLocalNetworkPromptIfEligible()
            }
            !localNetworkClassifier.needsDnsResolution(domain, outboundProxy) -> {
                _localAccountIds.update { it - id }
            }
            else -> viewModelScope.launch {
                val local = localNetworkClassifier.isLocalAccount(domain, outboundProxy)
                if (classifiedHostKeys[id] == key) {
                    _localAccountIds.update { if (local) it + id else it - id }
                    if (local) requestLocalNetworkPromptIfEligible()
                }
            }
        }
    }

    private fun requestLocalNetworkPromptIfEligible() {
        if (sdkInt >= LOCAL_NETWORK_MIN_SDK && !_localNetworkGranted.value && _canRequestLocalNetwork.value) {
            _localNetworkPromptRequested.value = true
        }
    }

    private fun maybePromptLocalNetworkOnResume() {
        if (sdkInt < LOCAL_NETWORK_MIN_SDK || _localNetworkGranted.value || !_canRequestLocalNetwork.value || promptedOnResumeThisSession) {
            return
        }
        val st = store.state
        if (st.network == NetworkStatus.Offline) return
        val failedEnabled = st.profiles.filter { p ->
            val reg = st.registrationOf(p)
            p.settings.enabled && reg != null && reg.registration == RegistrationState.Failed &&
                !RegistrationNotice.isAuthRejection(reg.lastSipStatus)
        }
        if (failedEnabled.isEmpty()) return
        val locals = _localAccountIds.value
        if (failedEnabled.any { it.id in locals }) {
            promptedOnResumeThisSession = true
            _localNetworkPromptRequested.value = true
            return
        }
        val needsDns = failedEnabled.filter {
            localNetworkClassifier.needsDnsResolution(it.settings.domain, it.settings.outboundProxy)
        }
        if (needsDns.isEmpty()) return
        viewModelScope.launch {
            for (p in needsDns) {
                if (localNetworkClassifier.isLocalAccount(p.settings.domain, p.settings.outboundProxy)) {
                    _localAccountIds.update { it + p.id }
                    if (!promptedOnResumeThisSession && !_localNetworkGranted.value && _canRequestLocalNetwork.value) {
                        promptedOnResumeThisSession = true
                        _localNetworkPromptRequested.value = true
                    }
                    break
                }
            }
        }
    }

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

    /** Prefills the keypad from an external call link (tel:, sip:, sips:). Never auto-dials. */
    fun prefill(destination: String) {
        dial.text = destination
        dial.dismissError()
        dial.padMode = PadMode.Dial
        publishDial()
        selectTab(Tab.Keypad)
    }

    /** Call button. Shows the full-screen call overlay when the core accepted the call. */
    fun call() {
        _dial.value = _dial.value.copy(placing = true)
        run {
            if (dial.call(store) != null) {
                dial.padMode = PadMode.Tones
                restoreCallScreen()
            }
        }
    }

    // ---- calls ----

    fun answer(id: CallId) = run { if (store.answer(id).isOk) restoreCallScreen() }
    fun hangUp(id: CallId) = run { store.hangUp(id) }
    fun toggleMute(id: CallId) = run { store.toggleMute(id) }
    fun toggleHold(id: CallId) = run { store.toggleHold(id) }
    fun switchTo(id: CallId) = run { store.switchTo(id) }
    fun hold(id: CallId) = run { store.hold(id) }
    fun dismissCall(id: CallId) = store.dismissCall(id)
    fun dismissTransferMessage(id: CallId) = store.dismissTransferMessage(id)
    fun sendTone(key: Char) = run { store.sendDtmf(key.toString()) }

    fun completeSupervisedTransfer(id: CallId) = queue.submit {
        when (val r = store.completeSupervisedTransfer(id)) {
            is IntentResult.Ok -> Unit
            is IntentResult.Err -> _inlineError.value = r.error
        }
    }

    fun cancelSupervisedTransfer(id: CallId) = queue.submit {
        when (val r = store.cancelSupervisedTransfer(id)) {
            is IntentResult.Ok -> Unit
            is IntentResult.Err -> _inlineError.value = r.error
        }
    }

    /** Tap on the Speaker / Audio control: opens the route sheet when external routes exist, else toggles speaker. */
    fun onAudioControlTap() {
        val audio = callAudio.value
        if (!audio.canControlAudio) return
        if (audio.canPickRoute) {
            _audioSheetOpen.value = true
        } else {
            container.callIntegration.toggleSpeaker()
        }
    }

    fun selectAudioEndpoint(endpointId: String) {
        container.callIntegration.selectAudioEndpoint(endpointId)
        _audioSheetOpen.value = false
    }

    fun closeAudioSheet() { _audioSheetOpen.value = false }
    fun dismissAudioError() = container.callIntegration.dismissAudioError()

    /** "Add call": minimizes the call screen and returns to the Phone tab to dial a new number while the current call stays on. */
    fun addCall() {
        dial.padMode = PadMode.Dial
        publishDial()
        minimizeCallScreen()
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
                        restoreCallScreen()
                    }
                    is IntentResult.Err -> _inlineError.value = result.error
                }
            } finally { _contactCalling.value = false }
        }
    }

    fun openTransfer(id: CallId) {
        val c = state.value.calls[id] ?: return
        val contactsUi = contacts.state.value
        val m = TransferSheetModel(id, org.dringg.app.core.presentation.Text.remotePartyName(c.remoteUri), contactsUi.allContacts)
        transferModel.set(m)
        publishTransfer(m)
        if (!contactsUi.loaded && !contactsUi.busy) contacts.reload()
    }

    private fun publishTransfer(m: TransferSheetModel) {
        if (transferModel.get() !== m) return
        val contactsUi = contacts.state.value
        _transfer.value = TransferUi(
            call = m.call,
            remoteName = m.remoteName,
            mode = m.mode,
            destination = m.destination,
            contactQuery = m.contactQuery,
            hasContacts = m.hasContacts,
            contactChoices = m.contactChoices,
            contactChoicesTruncated = m.contactChoicesTruncated,
            selectedContactId = m.selectedContact?.id,
            selectedNumberId = m.selectedNumberId,
            contactsUnavailable = !contactsUi.loaded && contactsUi.error != null,
            submitting = m.submitting,
            error = m.error,
            disabledReason = m.disabledReason(store.state),
        )
    }

    fun setTransferMode(mode: TransferMode) {
        val m = transferModel.get() ?: return
        m.setMode(mode)
        publishTransfer(m)
    }

    fun transferContactQueryChanged(query: String) {
        val m = transferModel.get() ?: return
        m.contactQuery = query
        publishTransfer(m)
    }

    fun selectTransferContact(id: Uuid?) {
        val m = transferModel.get() ?: return
        m.selectContact(id)
        publishTransfer(m)
    }

    fun selectTransferNumber(id: Uuid?) {
        val m = transferModel.get() ?: return
        m.selectNumber(id)
        publishTransfer(m)
    }

    fun transferDestinationChanged(new: String) {
        val m = transferModel.get() ?: return
        m.destinationChanged(m.destination, new)
        publishTransfer(m)
    }

    fun submitTransfer() {
        val m = transferModel.get() ?: return
        queue.submit {
            if (m.submit(store)) {
                if (transferModel.compareAndSet(m, null)) _transfer.value = null
            } else {
                publishTransfer(m)
            }
        }
    }

    fun closeTransfer() {
        transferModel.set(null)
        _transfer.value = null
    }

    // ---- "Move to device" (the call handoff; the model is the container's, this keeps only the sheet) ----

    /** The handoff inputs (devices, links, parking settings) as a flow: the Move control and the sheet follow it. */
    val handoffInputs: StateFlow<org.dringg.app.core.handoff.HandoffInputs> = handoff.inputsFlow

    /** The card's "Move" control for `call`: hidden, enabled, or disabled with the reason. Cheap; any thread. */
    fun moveAction(call: CallId, inputs: org.dringg.app.core.handoff.HandoffInputs = handoff.inputs()): org.dringg.app.core.presentation.MoveAction =
        org.dringg.app.core.presentation.HandoffPresentation.moveAction(handoff.availability(store.state, call, inputs), store.state)

    /** The open sheet follows the devices: rows change state, a selected device that went offline is deselected. */
    private fun followInputs(inputs: org.dringg.app.core.handoff.HandoffInputs) {
        _move.update { m ->
            if (m == null || m.submitting) return@update m
            if (handoff.peersFetchedAt(m.call, inputs) == null) return@update m // not fetched yet: still loading
            val choices = org.dringg.app.core.presentation.HandoffPresentation.moveChoices(handoff.availability(store.state, m.call, inputs))
            val online = choices.filter { it.online }.map { it.id }.toSet()
            // The first fetch preselects the only online device; later ones keep the choice, minus devices gone offline.
            val selected = if (m.loading) org.dringg.app.core.presentation.HandoffPresentation.initialSelection(choices) else m.selected.intersect(online)
            val next = m.copy(choices = choices, selected = selected, loading = false)
            next.copy(disabledReason = moveDisabledReason(next))
        }
    }


    private var peersJob: kotlinx.coroutines.Job? = null

    /** Opens the sheet: the devices are fetched now and every 5 s while it is open (never in the background). */
    fun openMove(id: CallId) {
        val c = state.value.calls[id] ?: return
        val m = MoveUi(id, org.dringg.app.core.presentation.Text.sanitize(org.dringg.app.core.presentation.Text.remotePartyName(c.remoteUri)),
            emptyList(), emptySet())
        _move.value = m.copy(disabledReason = moveDisabledReason(m))
        peersJob?.cancel()
        peersJob = viewModelScope.launch {
            while (_move.value?.call == id) {
                handoff.fetchPeers(id)
                delay(org.dringg.app.core.handoff.HandoffGatewayClient.PEERS_MIN_INTERVAL_MS)
            }
        }
    }

    private fun moveDisabledReason(m: MoveUi): String? {
        if (m.submitting) return org.dringg.app.core.i18n.L10n.s.moveStatusParking
        if (m.loading) return org.dringg.app.core.presentation.HandoffPresentation.refusalText(org.dringg.app.core.handoff.HandoffRefusal.PeersUnknown)
        if (m.choices.none { it.online }) return org.dringg.app.core.presentation.HandoffPresentation.refusalText(org.dringg.app.core.handoff.HandoffRefusal.NoDevice)
        val av = handoff.availability(store.state, m.call)
        if (!av.available) return org.dringg.app.core.presentation.HandoffPresentation.refusalText(av.reason)
        if (org.dringg.app.core.presentation.HandoffPresentation.targets(m.choices, m.selected).isEmpty()) {
            return org.dringg.app.core.presentation.HandoffPresentation.refusalText(org.dringg.app.core.handoff.HandoffRefusal.InvalidTargets)
        }
        return null
    }

    fun toggleMoveTarget(id: String) {
        _move.update { m ->
            if (m == null || m.submitting || m.choices.none { it.id == id && it.online }) return@update m
            val next = m.copy(selected = if (id in m.selected) m.selected - id else m.selected + id, error = null)
            next.copy(disabledReason = moveDisabledReason(next))
        }
    }

    /** "Ring": parks the call and offers it to the selected devices; a refusal stays in the sheet. */
    fun submitMove() {
        val m = _move.value ?: return
        if (moveDisabledReason(m) != null) return
        val targets = org.dringg.app.core.presentation.HandoffPresentation.targets(m.choices, m.selected)
        _move.update { current ->
            if (current == null || current.call != m.call) current
            else current.copy(submitting = true, error = null, disabledReason = org.dringg.app.core.i18n.L10n.s.moveStatusParking)
        }
        handoff.begin(m.call, targets) { out ->
            _move.update { current ->
                if (current == null || current.call != m.call) return@update current
                if (out.isOk) {
                    null
                } else {
                    val text = out.error?.detail?.takeIf { it.isNotEmpty() } ?: org.dringg.app.core.presentation.HandoffPresentation.refusalText(out.refusal)
                    val next = current.copy(submitting = false, error = text)
                    next.copy(disabledReason = moveDisabledReason(next))
                }
            }
        }
    }

    fun closeMove() { _move.value = null; peersJob?.cancel(); peersJob = null }

    /** Withdraws this device's offer (while it is offered); the call then comes back here. */
    fun cancelHandoff() = handoff.cancel()

    /** Claims an incoming handoff (after the same microphone gate as Answer); the takeover call follows when it wins. */
    fun acceptHandoff(id: String) = handoff.accept(id) { out -> if (out.isOk) restoreCallScreen() else if (out.refusal != null)
        _inlineError.value = PresentableError(org.dringg.app.core.i18n.L10n.s.takeOverLostFailed,
            org.dringg.app.core.presentation.HandoffPresentation.refusalText(out.refusal)) }

    fun declineHandoff(id: String) = handoff.decline(id)

    /**
     * Exit while a handoff of this device is live: the offer is withdrawn first (best effort; a parked call cannot be
     * brought back once the app has exited, which the confirmation says), then `exit` runs on the main thread, at the
     * latest after 3.5 s.
     */
    fun exitAfterHandoff(exit: () -> Boolean) {
        val once = java.util.concurrent.atomic.AtomicBoolean(false)
        // A refused exit resumes the handoff (held results apply; the fallback retrieve still happens).
        val run = { if (once.compareAndSet(false, true)) viewModelScope.launch { if (!exit()) handoff.exitRefused() } }
        handoff.prepareExit { run() }
        viewModelScope.launch { delay(3_500); run() }
    }

    // ---- call pickup ----

    /** The contact row's "Pick up" action (absent unless every condition holds). */
    fun pickupAction(address: String, presence: org.dringg.app.core.domain.ContactAvailability,
        subscription: org.dringg.app.core.domain.AccountId?): org.dringg.app.core.presentation.PickupAction =
        org.dringg.app.core.presentation.PickupPresentation.action(store.state, handoff.pickupCodes(), subscription, presence, address)

    /** Dials `<code><extension>` on the subscription's account; the call shows "Picked up from <name>". */
    fun pickUp(name: String, address: String, presence: org.dringg.app.core.domain.ContactAvailability,
        subscription: org.dringg.app.core.domain.AccountId?) {
        if (_contactCalling.value) return
        _contactCalling.value = true
        _inlineError.value = null
        handoff.pickUp(name, address, subscription, presence) { r ->
            _contactCalling.value = false
            when (r) {
                is IntentResult.Ok -> { dial.padMode = PadMode.Tones; publishDial(); restoreCallScreen() }
                is IntentResult.Err -> _inlineError.value = r.error
                null -> Unit
            }
        }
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
        queue.submit { if (history.loadMoreIfNeeded(store, id)) publishHistory() }
    }

    fun deleteHistory(id: Long) = queue.submit { history.delete(store, id); publishHistory() }
    fun clearHistory() = queue.submit { history.clear(store); publishHistory() }
    fun dismissHistoryError() { history.dismissError(); publishHistory() }

    private val historyCalling = java.util.concurrent.atomic.AtomicBoolean(false)

    fun callBack(id: Long) {
        if (!historyCalling.compareAndSet(false, true)) return
        queue.submit {
            try {
                val e = history.entry(id)
                if (e != null && history.callBack(store, e) != null) restoreCallScreen()
                publishHistory()
            } finally {
                historyCalling.set(false)
            }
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
        _form.value = FormUi(AccountForm.editing(p.settings, m.tls.isAvailable, m.tlsUnavailableReason,
            handoff.prefs.park(id), handoff.prefs.pickupCode(id)), isNew = false)
        _overlay.value = Overlay.AccountEdit(id)
    }

    fun formChanged(f: AccountForm) {
        _form.update { it?.copy(form = f, error = null) }
    }

    fun saveForm() {
        val ui = _form.value ?: return
        if (!ui.form.canSave || ui.saving) return
        ui.form.editingId?.let { if (hostedAccountMustBeDisconnected(it)) return }
        _form.update { it?.copy(saving = true, error = null) }
        val settings = ui.form.settings(container.ids.newUuid())
        val password = ui.form.password
        val park = ui.form.park
        val pickup = ui.form.pickupCode
        queue.submit {
            // Only the "Move to device" or pickup settings changed: they are preferences, the account is not re-registered.
            val existing = store.state.profiles.find { it.id == settings.id }?.settings
            val onlyPreferences = existing != null && password.isEmpty() && existing == settings.copy(sortOrder = existing.sortOrder)
            val err = if (onlyPreferences) null else store.saveAccount(settings, password)
            if (err == null) {
                handoff.prefs.setPark(settings.id, park)
                handoff.prefs.setPickupCode(settings.id, pickup)
                handoff.refreshInputs()
                _form.value = null
                _overlay.value = null
                if (settings.enabled) {
                    evaluateAccountLocalityAndPromptIfNeeded(settings.id, settings.domain, settings.outboundProxy)
                }
            } else {
                _form.update { it?.copy(saving = false, error = err) }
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
            } else {
                var hadForm = false
                _form.update { current ->
                    if (current != null) {
                        hadForm = true
                        current.copy(error = err)
                    } else null
                }
                if (!hadForm) _inlineError.value = err
            }
        }
    }

    fun setAccountEnabled(id: Uuid, enabled: Boolean) {
        hostedGateway?.takeIf { it.isRouted(id) }?.let { it.setAccountEnabled(id, enabled); return }
        if (hostedAccountMustBeDisconnected(id)) return
        queue.submit {
            val err = store.setAccountEnabled(enabled, id)
            if (err != null) {
                _inlineError.value = err
            } else if (enabled) {
                store.state.profiles.find { it.id == id }?.settings?.let { s ->
                    evaluateAccountLocalityAndPromptIfNeeded(id, s.domain, s.outboundProxy)
                }
            }
        }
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

    fun onForeground() {
        container.onForeground()
        maybePromptLocalNetworkOnResume()
    }

    override fun onCleared() { unsubscribe?.invoke(); contacts.close() }

    companion object {
        const val LOCAL_NETWORK_MIN_SDK = 37
    }
}
