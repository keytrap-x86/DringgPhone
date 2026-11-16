package org.dringg.app.core.domain

/**
 * Account configuration handed to the engine. The password is NOT part of it: it is passed separately and transiently to
 * `EngineClient.addAccount` and exists nowhere in state.
 */
data class AccountConfiguration(
    val username: String,
    /** "host[:port]". */
    val domain: String,
    val displayName: String? = null,
    val authUsername: String? = null,
    val outboundProxy: String? = null,
    val transport: Transport = Transport.Udp,
    val srtp: SrtpMode = SrtpMode.Disabled,
    /** 0 = the core default. */
    val registrationExpirySeconds: Int = 0,
    val registerOnAdd: Boolean = true,
    /** SDES keys travel in clear over non-TLS signalling when true. Leave false. */
    val srtpAllowInsecureSignaling: Boolean = false,
    /** Links the live account to its saved settings (labels call history rows). */
    val uuid: Uuid? = null,
)

/** Stored, non-secret settings of an account as the core's database keeps them (`dg_saved_account`). */
data class SavedAccount(
    val username: String,
    val domain: String,
    /** null when saving a new account (the core generates one); always set on values read back. */
    val uuid: Uuid? = null,
    val displayName: String? = null,
    val authUsername: String? = null,
    val outboundProxy: String? = null,
    val transport: Transport = Transport.Udp,
    val srtp: SrtpMode = SrtpMode.Disabled,
    val srtpAllowInsecureSignaling: Boolean = false,
    val registrationExpiry: Int = 0,
    val enabled: Boolean = true,
    val sortOrder: Int = 0,
    val createdAt: Timestamp? = null,
    val updatedAt: Timestamp? = null,
)

/** Whether the core database (saved accounts, call history) is in use. */
sealed class PersistenceStatus {
    /** The engine has not been created yet. */
    data object Unknown : PersistenceStatus()
    /** No database path was configured: nothing is stored or recorded. */
    data object Disabled : PersistenceStatus()
    data class Enabled(val path: String) : PersistenceStatus()
    /** The database could not be opened; the engine runs WITHOUT persistence and the file is untouched. */
    data class Unavailable(val path: String, val reason: String) : PersistenceStatus()

    val isEnabled: Boolean get() = this is Enabled
}

/** Signalling-security capability of the running engine. TLS is only ever available with verification on. */
sealed class TlsStatus {
    data object Unknown : TlsStatus()
    data object Available : TlsStatus()
    /** The engine runs without TLS; `reason` is the core's (or the app's) message, never a verification bypass. */
    data class Unavailable(val reason: String) : TlsStatus()

    val isAvailable: Boolean get() = this is Available
}

/** Choice of audio device for capture or playback. */
sealed class AudioDeviceSelection {
    data object SystemDefault : AudioDeviceSelection()
    data class Device(val id: Int) : AudioDeviceSelection()
}

/** An audio device of the core's cached list. */
data class AudioDevice(
    val id: Int,
    val name: String,
    val driver: String,
    val inputChannels: Int,
    val outputChannels: Int,
    val isDefaultInput: Boolean,
    val isDefaultOutput: Boolean,
)

/** RTP counters of a live call. */
data class CallStatistics(
    val durationMs: Long = 0,
    val rxPackets: Long = 0,
    val txPackets: Long = 0,
    val rxLost: Long = 0,
    val rxJitterMicroseconds: Long = 0,
    val rttMicroseconds: Long = 0,
)

/**
 * An event of the core. Events may arrive BEFORE the call that creates their subject returns, and `CallMedia` ACTIVE may
 * arrive BEFORE `CallStateChanged` ACTIVE: the reducer tolerates both.
 */
sealed interface Event {
    data class Registration(val account: AccountId, val state: RegistrationState, val sipStatus: Int, val reason: String) : Event
    data class CallStateChanged(
        val call: CallId,
        val account: AccountId,
        val state: CallState,
        val direction: CallDirection,
        val remoteUri: String,
        val sipStatus: Int,
        val reason: String,
    ) : Event
    data class CallMedia(val call: CallId, val state: MediaState, val srtpActive: Boolean, val codec: String) : Event
    data class Dtmf(val call: CallId, val digit: Char) : Event
    /** The audio device list or the effective devices changed; re-read the list. */
    data object AudioDevicesChanged : Event
    /** Progress of a transfer we started. */
    data class CallTransfer(val account: AccountId, val call: CallId, val state: TransferState, val sipStatus: Int, val reason: String) : Event
    /** Call history rows were added or deleted; re-read the pages you display. */
    data object HistoryChanged : Event
    /** State of the sound device (`DG_EVENT_AUDIO_STATE`). `reason` says why when `Failed`. */
    data class AudioStateChanged(val state: AudioState, val reason: String) : Event
    data class PresenceChanged(val subscription: PresenceId, val account: AccountId, val state: ContactAvailability,
        val remoteUri: String, val sipStatus: Int, val reason: String) : Event
    /** Event type from a newer core. */
    data class Unknown(val typeId: Int) : Event
}

/** One row of the call history, recorded by the core when a call ends. */
data class HistoryEntry(
    /** Increasing, never reused. */
    val id: Long,
    val direction: CallDirection,
    /** The call became ACTIVE. */
    val answered: Boolean,
    /**
     * An incoming call never answered that the user did not decline. The core INFERS "declined" from an end status of
     * 480, 486, 600 or 603; any other end status counts as missed.
     */
    val missed: Boolean,
    val srtp: Boolean,
    val endSipStatus: Int,
    val startedAt: Timestamp?,
    val answeredAt: Timestamp?,
    val endedAt: Timestamp?,
    /** Talk time in seconds; 0 if never answered. */
    val durationSecs: Double,
    val remoteUri: String,
    val remoteDisplay: String,
    val accountUuid: Uuid?,
    /** "user@domain" of the live account at call time. */
    val accountLabel: String,
    val endReason: String,
    val codec: String,
)

/** Forward-only (`Progress` may repeat); `Succeeded`, `Failed` and `OutcomeUnknown` are final. Ordered by declaration. */
enum class TransferPhase {
    Requested,
    Accepted,
    Progress,
    Succeeded,
    Failed,
    /**
     * The call ended after the transfer was requested/accepted but before the core reported a final state. The core
     * documents this as UNKNOWN (the transferee proceeds on its own, RFC 3515): never shown as a failure.
     */
    OutcomeUnknown;

    companion object {
        fun fromState(s: TransferState): TransferPhase? = when (s) {
            TransferState.Requested -> Requested
            TransferState.Accepted -> Accepted
            TransferState.Progress -> Progress
            TransferState.Succeeded -> Succeeded
            TransferState.Failed -> Failed
            TransferState.NotATransfer, is TransferState.Unknown -> null
        }
    }
}

/** Progress of a blind transfer we started on a call, folded from `Event.CallTransfer` by the reducer. */
data class TransferProgress(
    val phase: TransferPhase,
    /** SIP status of the last event (0 = none yet, or no final status for a failure). */
    val sipStatus: Int = 0,
    val reason: String = "",
    /** The user dismissed the failure / outcome-unknown message. */
    val messageDismissed: Boolean = false,
) {
    /** Still waiting for the outcome (no final state yet). */
    val isInProgress: Boolean get() = phase < TransferPhase.Succeeded
}

/** One call as the state holds it. */
data class CallInfo(
    val id: CallId,
    val account: AccountId? = null,
    val direction: CallDirection = CallDirection.Unknown(-1),
    val remoteUri: String = "",
    val state: CallState = CallState.Idle,
    val media: MediaState = MediaState.Inactive,
    val codec: String = "",
    val srtpActive: Boolean = false,
    /** Hold/mute as requested by the user through the intents (the core reports hold via `media`). */
    val holdRequested: Boolean = false,
    val muteRequested: Boolean = false,
    /** Set when the call first becomes ACTIVE. */
    val startTime: Timestamp? = null,
    val endTime: Timestamp? = null,
    val sipStatus: Int = 0,
    val reason: String = "",
    /** Monotonic creation order, for stable listing. */
    val sequence: Long = 0,
    /** The user answered or declined this call (so its end is not a missed call). */
    val userHandled: Boolean = false,
    val transfer: TransferProgress? = null,
) {
    val isEnded: Boolean get() = state == CallState.Ended
    val wasConnected: Boolean get() = startTime != null
    val isLocallyHeld: Boolean get() = media == MediaState.LocalHold || holdRequested

    /** Connected duration in seconds; frozen at `endTime` once ended. */
    fun durationSecs(now: Timestamp): Double? {
        val s = startTime ?: return null
        return (endTime ?: now).secsSince(s).coerceAtLeast(0.0)
    }
}

/** Transport choices the app offers (the core may report others; see [StoredAccount.fromSaved]). */
enum class StoredTransport(val label: String) {
    Udp("UDP"), Tcp("TCP"), Tls("TLS");

    val transport: Transport
        get() = when (this) { Udp -> Transport.Udp; Tcp -> Transport.Tcp; Tls -> Transport.Tls }
}

/** How the media of an account is protected. */
enum class StoredSrtp(val label: String) {
    Disabled("Off"), Optional("Optional"), Mandatory("Mandatory");

    val mode: SrtpMode
        get() = when (this) { Disabled -> SrtpMode.Disabled; Optional -> SrtpMode.Optional; Mandatory -> SrtpMode.Mandatory }
}

/** The non-secret settings of one account. There is deliberately NO password field anywhere. */
data class StoredAccount(
    /** Stable identity; also the secret-store key. */
    val id: Uuid,
    val username: String,
    val domain: String,
    val displayName: String? = null,
    val authUsername: String? = null,
    val outboundProxy: String? = null,
    val transport: StoredTransport = StoredTransport.Udp,
    val srtp: StoredSrtp = StoredSrtp.Disabled,
    /** 0 = core default. */
    val registrationExpirySeconds: Int = 0,
    val srtpAllowInsecureSignaling: Boolean = false,
    /** Enabled = registered with the server; disabled = kept but unregistered. */
    val enabled: Boolean = true,
    /** A password was saved to the secret store (derived from the secret store at launch; the core has no such field). */
    val hasPassword: Boolean = false,
    /** List order in the core database (ascending). Assigned by the store; the form never touches it. */
    val sortOrder: Int = 0,
) {
    /** The display name when set, else "user@domain". */
    val title: String get() = displayName?.takeIf { it.isNotEmpty() } ?: "$username@$domain"

    /** Engine configuration (without password: that is passed to `addAccount` separately). */
    fun configuration(): AccountConfiguration = AccountConfiguration(
        username = username,
        domain = domain,
        displayName = displayName,
        authUsername = authUsername,
        outboundProxy = outboundProxy,
        transport = transport.transport,
        srtp = srtp.mode,
        registrationExpirySeconds = registrationExpirySeconds,
        registerOnAdd = enabled,
        srtpAllowInsecureSignaling = srtpAllowInsecureSignaling,
        uuid = id,
    )

    /** The settings as the core stores them (no secret). */
    fun saved(): SavedAccount = SavedAccount(
        username = username,
        domain = domain,
        uuid = id,
        displayName = displayName,
        authUsername = authUsername,
        outboundProxy = outboundProxy,
        transport = transport.transport,
        srtp = srtp.mode,
        srtpAllowInsecureSignaling = srtpAllowInsecureSignaling,
        registrationExpiry = registrationExpirySeconds,
        enabled = enabled,
        sortOrder = sortOrder,
    )

    companion object {
        /**
         * null for a row without a valid uuid. A transport this app does not know falls back to UDP; an unknown SRTP
         * mode falls back to the STRICTEST one (mandatory), never to "off".
         */
        fun fromSaved(s: SavedAccount, hasPassword: Boolean): StoredAccount? {
            val id = s.uuid ?: return null
            val transport = when (s.transport) {
                Transport.Tcp -> StoredTransport.Tcp
                Transport.Tls -> StoredTransport.Tls
                else -> StoredTransport.Udp
            }
            val srtp = when (s.srtp) {
                SrtpMode.Disabled -> StoredSrtp.Disabled
                SrtpMode.Optional -> StoredSrtp.Optional
                else -> StoredSrtp.Mandatory
            }
            return StoredAccount(
                id = id, username = s.username, domain = s.domain, displayName = s.displayName,
                authUsername = s.authUsername, outboundProxy = s.outboundProxy, transport = transport, srtp = srtp,
                registrationExpirySeconds = s.registrationExpiry, srtpAllowInsecureSignaling = s.srtpAllowInsecureSignaling,
                enabled = s.enabled, hasPassword = hasPassword, sortOrder = s.sortOrder,
            )
        }
    }
}
