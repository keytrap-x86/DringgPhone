package org.dringg.app.core.domain

// Enums whose values originate from the core. Each keeps values from a newer core as `Unknown(raw)`, so a newer core
// never crashes the app (port of dringg-app-core/src/domain/enums.rs and DringgKit's Types.swift).

sealed class Transport(val raw: Int) {
    data object Udp : Transport(0)
    data object Tcp : Transport(1)
    data object Tls : Transport(2)
    data class Unknown(val value: Int) : Transport(value)

    companion object {
        fun fromRaw(raw: Int): Transport = when (raw) { 0 -> Udp; 1 -> Tcp; 2 -> Tls; else -> Unknown(raw) }
    }
}

sealed class SrtpMode(val raw: Int) {
    data object Disabled : SrtpMode(0)
    data object Optional : SrtpMode(1)
    data object Mandatory : SrtpMode(2)
    data class Unknown(val value: Int) : SrtpMode(value)

    companion object {
        fun fromRaw(raw: Int): SrtpMode = when (raw) { 0 -> Disabled; 1 -> Optional; 2 -> Mandatory; else -> Unknown(raw) }
    }
}

sealed class RegistrationState(val raw: Int) {
    data object Unregistered : RegistrationState(0)
    data object InProgress : RegistrationState(1)
    data object Registered : RegistrationState(2)
    data object Failed : RegistrationState(3)
    data class Unknown(val value: Int) : RegistrationState(value)

    companion object {
        fun fromRaw(raw: Int): RegistrationState = when (raw) {
            0 -> Unregistered; 1 -> InProgress; 2 -> Registered; 3 -> Failed; else -> Unknown(raw)
        }
    }
}

sealed class CallState(val raw: Int) {
    data object Idle : CallState(0)
    data object Dialing : CallState(1)
    data object Incoming : CallState(2)
    data object Ringing : CallState(3)
    data object Connecting : CallState(4)
    data object Active : CallState(5)
    data object Ended : CallState(6)
    data class Unknown(val value: Int) : CallState(value)

    companion object {
        fun fromRaw(raw: Int): CallState = when (raw) {
            0 -> Idle; 1 -> Dialing; 2 -> Incoming; 3 -> Ringing; 4 -> Connecting; 5 -> Active; 6 -> Ended
            else -> Unknown(raw)
        }
    }
}

sealed class CallDirection(val raw: Int) {
    data object Outgoing : CallDirection(0)
    data object Incoming : CallDirection(1)
    data class Unknown(val value: Int) : CallDirection(value)

    companion object {
        fun fromRaw(raw: Int): CallDirection = when (raw) { 0 -> Outgoing; 1 -> Incoming; else -> Unknown(raw) }
    }
}

sealed class MediaState(val raw: Int) {
    data object Inactive : MediaState(0)
    data object Active : MediaState(1)
    data object LocalHold : MediaState(2)
    data object RemoteHold : MediaState(3)
    data object Error : MediaState(4)
    data class Unknown(val value: Int) : MediaState(value)

    companion object {
        fun fromRaw(raw: Int): MediaState = when (raw) {
            0 -> Inactive; 1 -> Active; 2 -> LocalHold; 3 -> RemoteHold; 4 -> Error; else -> Unknown(raw)
        }
    }
}

/** Progress of a blind transfer (`dg_transfer_state`). Per transfer the states only move forward. */
sealed class TransferState(val raw: Int) {
    /** Not a transfer event. */
    data object NotATransfer : TransferState(0)
    data object Requested : TransferState(1)
    data object Accepted : TransferState(2)
    data object Progress : TransferState(3)
    data object Succeeded : TransferState(4)
    data object Failed : TransferState(5)
    data class Unknown(val value: Int) : TransferState(value)

    companion object {
        fun fromRaw(raw: Int): TransferState = when (raw) {
            0 -> NotATransfer; 1 -> Requested; 2 -> Accepted; 3 -> Progress; 4 -> Succeeded; 5 -> Failed
            else -> Unknown(raw)
        }
    }
}

/** State of the sound device (`dg_audio_state`). */
sealed class AudioState(val raw: Int) {
    /** Not an audio-state event (also what an older core decodes to). */
    data object NotAnAudioState : AudioState(0)
    data object Opening : AudioState(1)
    data object Open : AudioState(2)
    data object Failed : AudioState(3)
    data object Closed : AudioState(4)
    data object WaitingForSession : AudioState(5)
    data class Unknown(val value: Int) : AudioState(value)

    companion object {
        fun fromRaw(raw: Int): AudioState = when (raw) {
            0 -> NotAnAudioState; 1 -> Opening; 2 -> Open; 3 -> Failed; 4 -> Closed; 5 -> WaitingForSession
            else -> Unknown(raw)
        }
    }
}
