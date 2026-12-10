package org.dringg.phone.telecom

/** Platform-agnostic classification of an Android Telecom audio endpoint. */
enum class AudioEndpointType {
    Earpiece,
    Speaker,
    WiredHeadset,
    Bluetooth,
    Streaming,
    Unknown,
}

/** A single selectable call audio endpoint reported by Android Telecom. */
data class AudioEndpoint(
    val id: String,
    val name: String,
    val type: AudioEndpointType,
)

/**
 * Live audio-routing state for the focused SIP call.
 *
 * When [available] is false (demo mode, null-audio builds, injected test engines, or devices without Telecom support),
 * in-call audio controls stay disabled with an accessible explanation.
 */
data class CallAudioState(
    val available: Boolean = false,
    val activeEndpoint: AudioEndpoint? = null,
    val availableEndpoints: List<AudioEndpoint> = emptyList(),
    val switchFailed: Boolean = false,
) {
    val isSpeakerOn: Boolean get() = activeEndpoint?.type == AudioEndpointType.Speaker

    val hasExternalEndpoints: Boolean
        get() = availableEndpoints.any {
            it.type == AudioEndpointType.Bluetooth ||
                it.type == AudioEndpointType.WiredHeadset ||
                it.type == AudioEndpointType.Streaming
        }

    /** True when the control should adapt to "Audio" and open the bottom sheet route picker. */
    val canPickRoute: Boolean get() = available && (hasExternalEndpoints || availableEndpoints.size > 2)

    /** True when at least two audio routes are available to switch between (e.g. earpiece and speaker). */
    val canControlAudio: Boolean get() = available && availableEndpoints.size >= 2

    /** True when the control should highlight in the active accent color (speaker, Bluetooth, wired headset, etc.). */
    val isHighlighted: Boolean
        get() = activeEndpoint != null && activeEndpoint.type != AudioEndpointType.Earpiece

    companion object {
        val Unavailable = CallAudioState(available = false)
    }
}
