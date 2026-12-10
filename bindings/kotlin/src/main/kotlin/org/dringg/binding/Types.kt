package org.dringg.binding

// Mirrors of the C ABI enums (core/include/dringg/dringg.h). Every enum that the core reports keeps values it does not
// know as `Unknown(raw)` (native-interop.md: "unknown values from a newer core must be tolerated"); `raw` round-trips.

/** `dg_transport`. */
sealed class Transport(val raw: Int) {
    data object Udp : Transport(0)
    data object Tcp : Transport(1)
    data object Tls : Transport(2)
    /** A value from a newer core, passed through unchanged. */
    data class Unknown(val value: Int) : Transport(value)

    companion object {
        fun fromRaw(raw: Int): Transport = when (raw) {
            0 -> Udp; 1 -> Tcp; 2 -> Tls
            else -> Unknown(raw)
        }
    }
}

/** `dg_srtp_mode`. */
sealed class SrtpMode(val raw: Int) {
    data object Disabled : SrtpMode(0)
    data object Optional : SrtpMode(1)
    data object Mandatory : SrtpMode(2)
    data class Unknown(val value: Int) : SrtpMode(value)

    companion object {
        fun fromRaw(raw: Int): SrtpMode = when (raw) {
            0 -> Disabled; 1 -> Optional; 2 -> Mandatory
            else -> Unknown(raw)
        }
    }
}

/** `dg_tls_trust`. Android has no system trust store in the core: use [FileOnly] with a CA bundle. */
sealed class TlsTrustMode(val raw: Int) {
    data object System : TlsTrustMode(0)
    data object FileOnly : TlsTrustMode(1)
    data class Unknown(val value: Int) : TlsTrustMode(value)

    companion object {
        fun fromRaw(raw: Int): TlsTrustMode = when (raw) {
            0 -> System; 1 -> FileOnly
            else -> Unknown(raw)
        }
    }
}

/** `dg_reg_state`. */
sealed class RegistrationState(val raw: Int) {
    data object None : RegistrationState(0)
    data object InProgress : RegistrationState(1)
    data object Registered : RegistrationState(2)
    data object Failed : RegistrationState(3)
    data class Unknown(val value: Int) : RegistrationState(value)

    companion object {
        fun fromRaw(raw: Int): RegistrationState = when (raw) {
            0 -> None; 1 -> InProgress; 2 -> Registered; 3 -> Failed
            else -> Unknown(raw)
        }
    }
}

/** `dg_call_state`. */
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

/** `dg_call_direction`. */
sealed class CallDirection(val raw: Int) {
    data object Outgoing : CallDirection(0)
    data object Incoming : CallDirection(1)
    data class Unknown(val value: Int) : CallDirection(value)

    companion object {
        fun fromRaw(raw: Int): CallDirection = when (raw) {
            0 -> Outgoing; 1 -> Incoming
            else -> Unknown(raw)
        }
    }
}

/** `dg_media_state`. */
sealed class MediaState(val raw: Int) {
    data object None : MediaState(0)
    data object Active : MediaState(1)
    data object LocalHold : MediaState(2)
    data object RemoteHold : MediaState(3)
    data object Error : MediaState(4)
    data class Unknown(val value: Int) : MediaState(value)

    companion object {
        fun fromRaw(raw: Int): MediaState = when (raw) {
            0 -> None; 1 -> Active; 2 -> LocalHold; 3 -> RemoteHold; 4 -> Error
            else -> Unknown(raw)
        }
    }
}

/** `dg_log_level`. */
sealed class LogLevel(val raw: Int) {
    data object Error : LogLevel(1)
    data object Warn : LogLevel(2)
    data object Info : LogLevel(3)
    data object Debug : LogLevel(4)
    data object Trace : LogLevel(5)
    data class Unknown(val value: Int) : LogLevel(value)

    companion object {
        fun fromRaw(raw: Int): LogLevel = when (raw) {
            1 -> Error; 2 -> Warn; 3 -> Info; 4 -> Debug; 5 -> Trace
            else -> Unknown(raw)
        }
    }
}

/** `dg_transfer_state`: progress of a blind transfer we started. Per transfer the states only move forward. */
sealed class TransferState(val raw: Int) {
    /** Not a transfer event; also what an older core without the field decodes to. */
    data object None : TransferState(0)
    data object Requested : TransferState(1)
    data object Accepted : TransferState(2)
    data object Progress : TransferState(3)
    data object Succeeded : TransferState(4)
    data object Failed : TransferState(5)
    data class Unknown(val value: Int) : TransferState(value)

    companion object {
        fun fromRaw(raw: Int): TransferState = when (raw) {
            0 -> None; 1 -> Requested; 2 -> Accepted; 3 -> Progress; 4 -> Succeeded; 5 -> Failed
            else -> Unknown(raw)
        }
    }
}

/** `dg_audio_state`: state of the sound device. */
sealed class AudioState(val raw: Int) {
    data object None : AudioState(0)
    data object Opening : AudioState(1)
    data object Open : AudioState(2)
    data object Failed : AudioState(3)
    data object Closed : AudioState(4)
    data object WaitingForSession : AudioState(5)
    data class Unknown(val value: Int) : AudioState(value)

    companion object {
        fun fromRaw(raw: Int): AudioState = when (raw) {
            0 -> None; 1 -> Opening; 2 -> Open; 3 -> Failed; 4 -> Closed; 5 -> WaitingForSession
            else -> Unknown(raw)
        }
    }
}

/** `dg_recording_state`: local WAV call recording state. */
sealed class RecordingState(val raw: Int) {
    data object None : RecordingState(0)
    data object Active : RecordingState(1)
    data object Stopped : RecordingState(2)
    data object Failed : RecordingState(3)
    data class Unknown(val value: Int) : RecordingState(value)

    companion object {
        fun fromRaw(raw: Int): RecordingState = when (raw) {
            0 -> None; 1 -> Active; 2 -> Stopped; 3 -> Failed
            else -> Unknown(raw)
        }
    }
}

/** `dg_audio_session_mode`. Android keeps [Automatic]; [AppControlled] exists for parity with iOS CallKit. */
enum class AudioSessionMode(val raw: Int) { Automatic(0), AppControlled(1) }

/** `dg_status` as a typed code. */
sealed class StatusCode(val raw: Int) {
    data object Ok : StatusCode(0)
    data object InvalidArgument : StatusCode(1)
    data object InvalidState : StatusCode(2)
    data object NotFound : StatusCode(3)
    data object AlreadyExists : StatusCode(4)
    data object AbiMismatch : StatusCode(5)
    data object Sip : StatusCode(6)
    data object Media : StatusCode(7)
    data object Storage : StatusCode(8)
    data object Limit : StatusCode(9)
    data object Internal : StatusCode(100)
    data class Unknown(val value: Int) : StatusCode(value)

    companion object {
        fun fromRaw(raw: Int): StatusCode = when (raw) {
            0 -> Ok; 1 -> InvalidArgument; 2 -> InvalidState; 3 -> NotFound; 4 -> AlreadyExists; 5 -> AbiMismatch
            6 -> Sip; 7 -> Media; 8 -> Storage; 9 -> Limit; 100 -> Internal
            else -> Unknown(raw)
        }
    }
}

/** Id of a live account in the engine (> 0). */
@JvmInline
value class AccountId(val raw: Int) {
    override fun toString(): String = "AccountId($raw)"
}

/** Id of a call (> 0, never reused within one engine lifetime). */
@JvmInline
value class CallId(val raw: Int) {
    override fun toString(): String = "CallId($raw)"
}

/**
 * A failed core call. [message] is `dg_last_error_message()` captured on the calling thread right after the failure
 * (never contains passwords: the core redacts them). [status] is the raw `dg_status`.
 */
class DringgException(val status: Int, message: String) : Exception(message) {
    val code: StatusCode get() = StatusCode.fromRaw(status)

    override fun toString(): String = "DringgException($status, $message)"

    internal companion object {
        fun invalidArgument(message: String) = DringgException(StatusCode.InvalidArgument.raw, message)
        fun invalidState(message: String) = DringgException(StatusCode.InvalidState.raw, message)
        fun internal(message: String) = DringgException(StatusCode.Internal.raw, message)
    }
}

/** Engine creation parameters (`dg_engine_config`). */
data class EngineConfiguration(
    /** null => "DringgPhone/<version>". */
    val userAgent: String? = null,
    val logLevel: LogLevel = LogLevel.Info,
    val udpPort: Int = 0,
    val tcpPort: Int = 0,
    val tlsPort: Int = 0,
    val enableTls: Boolean = false,
    /** PEM bundle of trust anchors. On Android TLS needs [TlsTrustMode.FileOnly] plus this file. */
    val tlsCaFile: String? = null,
    val stunServer: String? = null,
    /** 1 => no sound device (tests, headless). */
    val nullAudio: Boolean = false,
    /**
     * WARNING: disables certificate verification for ALL TLS connections of the engine. Debugging only; the app never
     * sets it.
     */
    val tlsInsecureSkipVerify: Boolean = false,
    val tlsTrustMode: TlsTrustMode = TlsTrustMode.FileOnly,
    /**
     * 1..4 IP literals with optional port. Android MUST pass the active network's DNS servers (the core has no
     * discovery on Android and would otherwise fall back to a blocking getaddrinfo on its engine thread).
     */
    val dnsServers: List<String> = emptyList(),
    /** SQLite database for saved accounts and history (non-secret data only); null disables persistence. */
    val databasePath: String? = null,
    val audioSessionMode: AudioSessionMode = AudioSessionMode.Automatic,
)

/** A live account (`dg_account_config`). The password is used for this call only; nothing keeps it in Kotlin. */
data class AccountConfiguration(
    val username: String,
    /** "host[:port]". */
    val domain: String,
    val displayName: String? = null,
    val authUsername: String? = null,
    val password: String? = null,
    val outboundProxy: String? = null,
    val transport: Transport = Transport.Udp,
    val srtp: SrtpMode = SrtpMode.Disabled,
    /** 0 => 300. */
    val registrationExpirySeconds: Int = 0,
    val registerOnAdd: Boolean = true,
    /** SDES keys travel in clear over non-TLS signalling when true. Leave false. */
    val srtpAllowInsecureSignaling: Boolean = false,
    /** Lower-case 8-4-4-4-12 uuid of the saved account (labels history rows), or null. */
    val uuid: String? = null,
    /** RFC 8599 provider, such as "apns" or "fcm"; null/empty push fields disable push parameters. */
    val pushProvider: String? = null,
    /** Provider-specific application/project identifier; optional (at most 255 ASCII characters). */
    val pushParam: String? = null,
    /** Opaque device registration token (at most 512 ASCII characters). Never log this value. */
    val pushPrid: String? = null,
) {
    /** Passwords and device tokens never appear in logs or crash reports through toString. */
    override fun toString(): String =
        "AccountConfiguration(username=$username, domain=$domain, transport=$transport, srtp=$srtp, " +
            "password=${if (password.isNullOrEmpty()) "<none>" else "<redacted>"}, uuid=$uuid, " +
            "pushProvider=$pushProvider, pushParam=$pushParam, pushPrid=${if (pushPrid.isNullOrEmpty()) "<none>" else "<redacted>"})"
}

/** RTP counters of a call (`dg_call_stats`). */
data class CallStatistics(
    val durationMs: Long,
    val rxPackets: Long,
    val txPackets: Long,
    val rxLost: Long,
    val rxJitterMicroseconds: Long,
    val rttMicroseconds: Long,
)

/** Capture/playback selection: [SystemDefault] or a device id valid until the next [Event.AudioDevicesChanged]. */
sealed class AudioDeviceSelection {
    data object SystemDefault : AudioDeviceSelection()
    data class Device(val id: Int) : AudioDeviceSelection()

    internal val raw: Int get() = when (this) { SystemDefault -> DEVICE_DEFAULT; is Device -> id }

    internal companion object {
        const val DEVICE_DEFAULT = -1
        fun fromRaw(raw: Int): AudioDeviceSelection = if (raw == DEVICE_DEFAULT) SystemDefault else Device(raw)
    }
}

/** One entry of the core's cached device list (`dg_audio_device`). */
data class AudioDevice(
    val id: Int,
    val name: String,
    val driver: String,
    val inputChannels: Int,
    val outputChannels: Int,
    val isDefaultInput: Boolean,
    val isDefaultOutput: Boolean,
)
