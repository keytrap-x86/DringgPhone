package org.dringg.phone.telecom

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import org.dringg.app.core.state.AppState

/** Process-owned call alert and Android Telecom audio-routing integration. */
interface CallIntegration {
    /** Live audio endpoints and active route for the current call. */
    val audioState: StateFlow<CallAudioState> get() = UNAVAILABLE_AUDIO

    /** Called after every state change with the previous and the new state (on the thread that changed it). */
    fun stateChanged(old: AppState, new: AppState)

    /** A foreground service delegates its incoming ringtone to Android NotificationManager. */
    fun setNotificationRingtoneOwned(owned: Boolean, current: AppState) = Unit

    /** An offered "Move to device" handoff rings (or stopped ringing): it uses the same alert as a ringing call. */
    fun setHandoffRinging(ringing: Boolean, current: AppState) = Unit

    /** Toggle directly between earpiece and loudspeaker when no external audio route picker is needed. */
    fun toggleSpeaker() = Unit

    /** Request switching call audio to the given [endpointId]. */
    fun selectAudioEndpoint(endpointId: String) = Unit

    /** Dismiss any inline audio-route switch failure notice. */
    fun dismissAudioError() = Unit

    /** Permanently silence and release Telecom sessions while the native engine is shutting down. */
    fun shutdown() = Unit

    companion object {
        private val UNAVAILABLE_AUDIO: StateFlow<CallAudioState> = MutableStateFlow(CallAudioState.Unavailable)
    }
}

/** Silent test/demo/null-audio implementation. */
object NoCallIntegration : CallIntegration {
    override fun stateChanged(old: AppState, new: AppState) = Unit
}

/** Composes independent alert (ringtone) and Telecom audio-routing integrations behind one [CallIntegration] seam. */
class CompositeCallIntegration(
    private val ringtone: CallIntegration,
    private val telecom: CallIntegration,
) : CallIntegration {
    override val audioState: StateFlow<CallAudioState> get() = telecom.audioState

    override fun stateChanged(old: AppState, new: AppState) {
        ringtone.stateChanged(old, new)
        telecom.stateChanged(old, new)
    }

    override fun setNotificationRingtoneOwned(owned: Boolean, current: AppState) {
        ringtone.setNotificationRingtoneOwned(owned, current)
        telecom.setNotificationRingtoneOwned(owned, current)
    }

    override fun setHandoffRinging(ringing: Boolean, current: AppState) {
        ringtone.setHandoffRinging(ringing, current)
        telecom.setHandoffRinging(ringing, current)
    }

    override fun toggleSpeaker() = telecom.toggleSpeaker()

    override fun selectAudioEndpoint(endpointId: String) = telecom.selectAudioEndpoint(endpointId)

    override fun dismissAudioError() = telecom.dismissAudioError()

    override fun shutdown() {
        ringtone.shutdown()
        telecom.shutdown()
    }
}
