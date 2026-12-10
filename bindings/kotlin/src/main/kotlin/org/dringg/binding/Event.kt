package org.dringg.binding

/**
 * A core event (`dg_event`), copied into Kotlin values inside the callback; nothing points into core memory.
 *
 * Events for a new account or call id may arrive BEFORE the call that created it returns, and `CallMedia` ACTIVE may
 * arrive before `CallStateChanged` ACTIVE. Types and enum values from a newer core decode to `Unknown`.
 */
sealed interface Event {
    data class Registration(
        val account: AccountId,
        val state: RegistrationState,
        val sipStatus: Int,
        /** Human-readable SIP reason or local error text (e.g. "no answer from the server (...)"). Untrusted. */
        val reason: String,
    ) : Event

    data class CallStateChanged(
        val call: CallId,
        val account: AccountId,
        val state: CallState,
        val direction: CallDirection,
        val remoteUri: String,
        val sipStatus: Int,
        val reason: String,
        /** Gateway call UUID from X-Dringg-Call-Token, or null for an ordinary INVITE/an older core. */
        val pushToken: String? = null,
    ) : Event {
        override fun toString(): String =
            "CallStateChanged(call=$call, account=$account, state=$state, direction=$direction, " +
                "remoteUri=$remoteUri, sipStatus=$sipStatus, reason=$reason, " +
                "pushToken=${if (pushToken == null) "<none>" else "<redacted>"})"
    }

    data class CallMedia(
        val call: CallId,
        val state: MediaState,
        val srtpActive: Boolean,
        /** "<name>/<clock rate>[/<channels>]", e.g. "opus/48000". */
        val codec: String,
    ) : Event

    data class Dtmf(val call: CallId, val digit: Char) : Event

    /** The device list or the effective devices changed: re-read [DringgEngine.audioDevices]. */
    data object AudioDevicesChanged : Event

    data class CallTransfer(
        val account: AccountId,
        val call: CallId,
        val state: TransferState,
        val sipStatus: Int,
        val reason: String,
    ) : Event

    /** Call history rows were added or deleted: re-read the pages shown. */
    data object HistoryChanged : Event

    /** The sound device changed state; [reason] says why for [AudioState.Failed], else null. */
    data class AudioStateChanged(val state: AudioState, val reason: String?) : Event

    data class PresenceChanged(val subscription: PresenceId, val account: AccountId, val state: PresenceState,
        val remoteUri: String, val sipStatus: Int, val reason: String) : Event

    data class CallRecording(
        val account: AccountId,
        val call: CallId,
        val state: RecordingState,
        val durationMs: Long,
        val path: String,
        val reason: String,
    ) : Event

    /** An event type from a newer core. */
    data class Unknown(val type: Int) : Event
}

/**
 * The raw fields of one `dg_event` as the JNI shim copies them. The shim has already applied the `struct_size` rule:
 * a field the core's struct does not cover arrives as 0 / null. Strings arrive as raw UTF-8 bytes (not Java's modified
 * UTF-8) and are decoded here, invalid sequences becoming U+FFFD.
 */
internal class RawEvent(
    val type: Int,
    val accountId: Int,
    val callId: Int,
    val regState: Int,
    val callState: Int,
    val direction: Int,
    val mediaState: Int,
    val sipStatus: Int,
    val srtpActive: Int,
    val dtmfDigit: Int,
    val remoteUri: ByteArray?,
    val reason: ByteArray?,
    val codec: ByteArray?,
    val transferState: Int,
    val audioState: Int,
    val presenceId: Int = 0,
    val presenceState: Int = 0,
    val pushToken: ByteArray? = null,
    val recordingState: Int = 0,
    val recordingDurationMs: Long = 0L,
    val recordingPath: ByteArray? = null,
)

internal fun utf8(bytes: ByteArray?): String = bytes?.let { String(it, Charsets.UTF_8) } ?: ""

internal fun decodeEvent(r: RawEvent): Event {
    val account = AccountId(r.accountId)
    val call = CallId(r.callId)
    val reason = utf8(r.reason)
    return when (r.type) {
        1 -> Event.Registration(account, RegistrationState.fromRaw(r.regState), r.sipStatus, reason)
        2 -> Event.CallStateChanged(
            call, account, CallState.fromRaw(r.callState), CallDirection.fromRaw(r.direction),
            utf8(r.remoteUri), r.sipStatus, reason, r.pushToken?.let { utf8(it).ifEmpty { null } },
        )
        3 -> Event.CallMedia(call, MediaState.fromRaw(r.mediaState), r.srtpActive != 0, utf8(r.codec))
        4 -> Event.Dtmf(call, (r.dtmfDigit and 0xFF).toChar())
        5 -> Event.AudioDevicesChanged
        6 -> Event.CallTransfer(account, call, TransferState.fromRaw(r.transferState), r.sipStatus, reason)
        7 -> Event.HistoryChanged
        8 -> Event.AudioStateChanged(AudioState.fromRaw(r.audioState), reason.ifEmpty { null })
        9 -> Event.PresenceChanged(PresenceId(r.presenceId), account, PresenceState.fromRaw(r.presenceState), utf8(r.remoteUri), r.sipStatus, reason)
        10 -> Event.CallRecording(account, call, RecordingState.fromRaw(r.recordingState), r.recordingDurationMs, utf8(r.recordingPath), reason)
        else -> Event.Unknown(r.type)
    }
}
