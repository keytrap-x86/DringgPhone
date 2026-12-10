package org.dringg.phone.telecom

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.presentation.Text as CallText
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.EngineStatus

/** Attributes required to register a SIP call with Android Telecom. */
data class TelecomCallRequest(
    val callId: CallId,
    val displayName: String,
    val address: String,
    val isIncoming: Boolean,
)

/** Callbacks invoked by a [TelecomDriver] when Telecom updates endpoints or initiates call actions. */
interface TelecomCallCallbacks {
    fun onEndpointsChanged(callId: CallId, active: AudioEndpoint?, available: List<AudioEndpoint>)
    fun onSystemAnswer(callId: CallId)
    fun onSystemDisconnect(callId: CallId)
    fun onSystemHold(callId: CallId)
    fun onSystemResume(callId: CallId)
    fun onSessionEnded(callId: CallId)
}

/** Control handle for a single Telecom-registered call session. */
interface TelecomCallHandle {
    fun answer()
    fun setActive()
    fun setInactive()
    fun disconnect(local: Boolean)
    suspend fun requestEndpointChange(endpointId: String): Boolean
    fun close()
}

/** Platform abstraction over Jetpack `core-telecom` `CallsManager`, injectable for JVM unit tests. */
interface TelecomDriver {
    /** Registers this app with Telecom. Returns false if Telecom is unavailable on this device. */
    fun registerApp(): Boolean

    /** Starts a Telecom call session for [request], returning a handle to drive it. */
    fun startCall(request: TelecomCallRequest, callbacks: TelecomCallCallbacks): TelecomCallHandle
}

/** Store/engine actions invoked when Android Telecom (e.g. a Bluetooth headset button) acts on a call. */
interface TelecomSystemActions {
    fun answer(callId: CallId) = Unit
    fun hangUp(callId: CallId) = Unit
    fun hold(callId: CallId) = Unit
    fun resume(callId: CallId) = Unit
}

/**
 * Registers live outgoing and incoming SIP calls with Android Telecom and publishes live audio endpoints for the
 * focused call. When all calls end or the engine stops, every Telecom session is disconnected cleanly so Android
 * restores normal media audio routing.
 */
class TelecomCallIntegration(
    private val driver: TelecomDriver,
    private val scope: CoroutineScope,
    private val systemActions: TelecomSystemActions = object : TelecomSystemActions {},
) : CallIntegration {

    private class TrackedCall(
        val handle: TelecomCallHandle,
        var state: CallState,
        var held: Boolean,
        var answered: Boolean,
        var activeEndpoint: AudioEndpoint? = null,
        var availableEndpoints: List<AudioEndpoint> = emptyList(),
    )

    private val lock = Any()
    private val sessions = LinkedHashMap<CallId, TrackedCall>()
    private var registered = false
    private var telecomAvailable = true
    private var shuttingDown = false
    private var focusedCallId: CallId? = null

    private val _audioState = MutableStateFlow(CallAudioState.Unavailable)
    override val audioState: StateFlow<CallAudioState> = _audioState.asStateFlow()

    private val callbacks = object : TelecomCallCallbacks {
        override fun onEndpointsChanged(callId: CallId, active: AudioEndpoint?, available: List<AudioEndpoint>) {
            synchronized(lock) {
                val tracked = sessions[callId] ?: return
                tracked.activeEndpoint = active
                tracked.availableEndpoints = available
                if (focusedCallId == null || focusedCallId == callId) {
                    if (focusedCallId == null) focusedCallId = callId
                    publishFocusedLocked(clearError = true)
                }
            }
        }

        override fun onSystemAnswer(callId: CallId) {
            if (!isShuttingDown()) systemActions.answer(callId)
        }

        override fun onSystemDisconnect(callId: CallId) {
            if (!isShuttingDown()) systemActions.hangUp(callId)
        }

        override fun onSystemHold(callId: CallId) {
            if (!isShuttingDown()) systemActions.hold(callId)
        }

        override fun onSystemResume(callId: CallId) {
            if (!isShuttingDown()) systemActions.resume(callId)
        }

        override fun onSessionEnded(callId: CallId) {
            synchronized(lock) {
                sessions.remove(callId)
                if (focusedCallId == callId) {
                    focusedCallId = sessions.keys.firstOrNull()
                }
                publishFocusedLocked(clearError = true)
            }
        }
    }

    override fun stateChanged(old: AppState, new: AppState) {
        synchronized(lock) {
            if (shuttingDown || new.engine != EngineStatus.Running) {
                disconnectAllLocked(local = true)
                return
            }
            val liveCalls = new.calls.values.filter { !it.isEnded && it.state != CallState.Idle }
            if (liveCalls.isEmpty()) {
                for ((id, tracked) in sessions) {
                    val endedInfo = new.calls[id]
                    tracked.handle.disconnect(local = endedInfo?.userHandled == true)
                    tracked.handle.close()
                }
                sessions.clear()
                focusedCallId = null
                _audioState.value = if (telecomAvailable && !shuttingDown) {
                    CallAudioState(available = true)
                } else {
                    CallAudioState.Unavailable
                }
                return
            }
            if (!registered) {
                registered = true
                telecomAvailable = runCatching { driver.registerApp() }.getOrDefault(false)
            }
            if (!telecomAvailable) {
                _audioState.value = CallAudioState.Unavailable
                return
            }

            val liveById = liveCalls.associateBy { it.id }

            // 1. Disconnect calls that ended or disappeared from AppState.
            val endedIds = sessions.keys.filter { it !in liveById }
            for (id in endedIds) {
                val tracked = sessions.remove(id) ?: continue
                val endedInfo = new.calls[id]
                tracked.handle.disconnect(local = endedInfo?.userHandled == true)
                tracked.handle.close()
            }

            // 2. Register new live calls and synchronize transitions for existing ones.
            for (call in liveCalls) {
                val existing = sessions[call.id]
                if (existing == null) {
                    val request = TelecomCallRequest(
                        callId = call.id,
                        displayName = displayNameFor(call),
                        address = call.remoteUri,
                        isIncoming = call.direction == CallDirection.Incoming,
                    )
                    val handle = driver.startCall(request, callbacks)
                    val initiallyAnswered = call.direction == CallDirection.Incoming &&
                        (call.state == CallState.Active || call.state == CallState.Connecting || call.userHandled)
                    val tracked = TrackedCall(
                        handle = handle,
                        state = call.state,
                        held = call.isLocallyHeld,
                        answered = initiallyAnswered,
                    )
                    sessions[call.id] = tracked
                    if (initiallyAnswered) {
                        handle.answer()
                    }
                    if (call.state == CallState.Active) {
                        if (call.isLocallyHeld) handle.setInactive() else handle.setActive()
                    }
                } else {
                    syncTransition(existing, call)
                }
            }

            // 3. Track the focused call whose audio endpoints drive the UI.
            val preferredFocus = new.audioFocusCall?.id?.takeIf { it in sessions }
                ?: liveCalls.firstOrNull { it.state == CallState.Active && !it.isLocallyHeld }?.id
                ?: liveCalls.firstOrNull()?.id
            focusedCallId = preferredFocus
            publishFocusedLocked(clearError = false)
        }
    }

    override fun toggleSpeaker() {
        val targetId: String
        synchronized(lock) {
            if (shuttingDown || !telecomAvailable) return
            val tracked = focusedCallId?.let { sessions[it] } ?: return
            val endpoints = tracked.availableEndpoints
            val target = if (tracked.activeEndpoint?.type == AudioEndpointType.Speaker) {
                endpoints.firstOrNull { it.type == AudioEndpointType.Earpiece }
                    ?: endpoints.firstOrNull { it.type != AudioEndpointType.Speaker }
            } else {
                endpoints.firstOrNull { it.type == AudioEndpointType.Speaker }
            } ?: return
            targetId = target.id
        }
        selectAudioEndpoint(targetId)
    }

    override fun selectAudioEndpoint(endpointId: String) {
        val callId: CallId
        val handle: TelecomCallHandle
        synchronized(lock) {
            if (shuttingDown || !telecomAvailable) return
            val id = focusedCallId ?: return
            val tracked = sessions[id] ?: return
            if (tracked.availableEndpoints.none { it.id == endpointId }) return
            callId = id
            handle = tracked.handle
            _audioState.update { it.copy(switchFailed = false) }
        }
        scope.launch {
            val succeeded = runCatching { handle.requestEndpointChange(endpointId) }.getOrDefault(false)
            if (!succeeded) {
                synchronized(lock) {
                    if (!shuttingDown && focusedCallId == callId && callId in sessions) {
                        _audioState.update { it.copy(switchFailed = true) }
                    }
                }
            }
        }
    }

    override fun dismissAudioError() {
        _audioState.update { it.copy(switchFailed = false) }
    }

    override fun shutdown() {
        synchronized(lock) {
            shuttingDown = true
            disconnectAllLocked(local = true)
            _audioState.value = CallAudioState.Unavailable
        }
    }

    private fun isShuttingDown(): Boolean = synchronized(lock) { shuttingDown }

    private fun syncTransition(tracked: TrackedCall, call: CallInfo) {
        if (call.direction == CallDirection.Incoming && !tracked.answered &&
            (call.state == CallState.Active || call.state == CallState.Connecting || call.userHandled)
        ) {
            tracked.answered = true
            tracked.handle.answer()
        }
        if (call.state == CallState.Active) {
            val heldNow = call.isLocallyHeld
            if (tracked.state != CallState.Active || tracked.held != heldNow) {
                if (heldNow) tracked.handle.setInactive() else tracked.handle.setActive()
            }
            tracked.held = heldNow
        }
        tracked.state = call.state
    }

    private fun disconnectAllLocked(local: Boolean) {
        if (sessions.isNotEmpty()) {
            for (tracked in sessions.values) {
                tracked.handle.disconnect(local = local)
                tracked.handle.close()
            }
            sessions.clear()
        }
        focusedCallId = null
        _audioState.value = if (telecomAvailable && !shuttingDown) {
            CallAudioState(available = true)
        } else {
            CallAudioState.Unavailable
        }
    }

    private fun publishFocusedLocked(clearError: Boolean) {
        val tracked = focusedCallId?.let { sessions[it] }
        if (tracked == null || !telecomAvailable || shuttingDown) {
            _audioState.value = if (telecomAvailable && !shuttingDown) {
                CallAudioState(available = true)
            } else {
                CallAudioState.Unavailable
            }
            return
        }
        val preserveError = if (clearError) false else _audioState.value.switchFailed
        _audioState.value = CallAudioState(
            available = true,
            activeEndpoint = tracked.activeEndpoint,
            availableEndpoints = tracked.availableEndpoints,
            switchFailed = preserveError,
        )
    }

    private fun displayNameFor(call: CallInfo): String {
        val cleaned = CallText.sanitize(CallText.remotePartyName(CallText.sanitize(call.remoteUri, maxCharacters = 120)), maxCharacters = 120)
        return cleaned.ifBlank { "SIP Call" }
    }
}
