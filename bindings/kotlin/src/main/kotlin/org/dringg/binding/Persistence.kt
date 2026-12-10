package org.dringg.binding

/**
 * Stored NON-SECRET settings of an account (`dg_saved_account`). There is deliberately no password: saving never creates
 * a live account. At launch the app reads these, fetches each password from the Android Keystore-backed store and calls
 * [DringgEngine.addAccount] with [AccountConfiguration.uuid] set to [uuid].
 */
data class SavedAccount(
    /** null when saving a new account (the core generates one); always set on values read back. Lower case. */
    val uuid: String? = null,
    val displayName: String? = null,
    val username: String,
    /** "host[:port]". */
    val domain: String,
    /** null => [username]. */
    val authUsername: String? = null,
    val outboundProxy: String? = null,
    val transport: Transport = Transport.Udp,
    val srtp: SrtpMode = SrtpMode.Disabled,
    val srtpAllowInsecureSignaling: Boolean = false,
    /** Seconds; 0 => 300 when the account is added; at most 86400. */
    val registrationExpiry: Int = 0,
    /** The app's own "use this account" flag; the core does not act on it. */
    val enabled: Boolean = true,
    val sortOrder: Int = 0,
    /** Unix ms; output only. */
    val createdAt: Long? = null,
    /** Unix ms; output only. */
    val updatedAt: Long? = null,
)

/** One call-history row recorded by the core when a call ended (`dg_history_entry`). */
data class HistoryEntry(
    /** Increasing, never reused; use with [DringgEngine.deleteHistoryEntry]. */
    val id: Long,
    val direction: CallDirection,
    /** The call became ACTIVE. */
    val answered: Boolean,
    /** Incoming, never answered, not declined (the core infers "declined" from 480/486/600/603). */
    val missed: Boolean,
    val srtp: Boolean,
    val endSipStatus: Int,
    /** Unix ms, null when 0. */
    val startedAt: Long?,
    val answeredAt: Long?,
    val endedAt: Long?,
    /** Talk time; 0 if never answered. */
    val durationMs: Long,
    val remoteUri: String,
    val remoteDisplay: String,
    /** Saved-account uuid of the live account, null if none. */
    val accountUuid: String?,
    /** "user@domain" of the live account at call time. */
    val accountLabel: String,
    val endReason: String,
    /** Last negotiated codec, "" if none. */
    val codec: String,
    /** Local call recording status (`dg_recording_state`), [RecordingState.None] when unrecorded. */
    val recordingStatus: RecordingState = RecordingState.None,
    /** Recorded WAV duration in milliseconds; 0 when unrecorded. */
    val recordingDurationMs: Long = 0L,
    /** Absolute path to the local WAV recording on disk; "" when unrecorded. */
    val recordingPath: String = "",
)

/** Capacities of the fixed-size `char` arrays of the C structs (bytes including the NUL terminator). */
internal object FixedSize {
    const val UUID = 40
    const val DISPLAY_NAME = 128
    const val USERNAME = 128
    const val DOMAIN = 256
    const val AUTH_USERNAME = 128
    const val OUTBOUND_PROXY = 256
}

/**
 * UTF-8 bytes for a fixed-size C field. Never truncates: a value that does not fit with its NUL terminator, or contains
 * a NUL, throws `InvalidArgument` (the core would otherwise see a different string than the app).
 */
internal fun fixedUtf8(value: String, capacity: Int, name: String): ByteArray {
    val bytes = value.encodeToByteArray()
    if (bytes.size >= capacity) {
        throw DringgException.invalidArgument("$name is too long: ${bytes.size} bytes, at most ${capacity - 1} fit")
    }
    if (bytes.contains(0)) throw DringgException.invalidArgument("$name contains a NUL character")
    return bytes
}

/** UTF-8 for a C string argument (NUL-terminated by the shim). A NUL inside would silently cut the string: refused. */
internal fun cString(value: String?, name: String): ByteArray? {
    if (value == null) return null
    val bytes = value.encodeToByteArray()
    if (bytes.contains(0)) throw DringgException.invalidArgument("$name contains a NUL character")
    return bytes
}

internal fun nonEmpty(s: String): String? = s.ifEmpty { null }

private val UUID_RE = Regex("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")

/** Lower-cased uuid, or InvalidArgument for anything that is not 8-4-4-4-12 hex digits. */
internal fun normalizedUuid(s: String, name: String): String {
    if (!UUID_RE.matches(s)) throw DringgException.invalidArgument("$name is not a uuid")
    return s.lowercase()
}

internal fun savedAccountFromRaw(ints: IntArray, longs: LongArray, strings: Array<ByteArray?>): SavedAccount {
    fun s(i: Int) = utf8(strings[i])
    return SavedAccount(
        uuid = nonEmpty(s(0))?.lowercase(),
        displayName = nonEmpty(s(1)),
        username = s(2),
        domain = s(3),
        authUsername = nonEmpty(s(4)),
        outboundProxy = nonEmpty(s(5)),
        transport = Transport.fromRaw(ints[0]),
        srtp = SrtpMode.fromRaw(ints[1]),
        srtpAllowInsecureSignaling = ints[2] != 0,
        registrationExpiry = ints[3],
        enabled = ints[4] != 0,
        sortOrder = ints[5],
        createdAt = longs[0].takeIf { it > 0 },
        updatedAt = longs[1].takeIf { it > 0 },
    )
}

internal const val HISTORY_MAX_ROWS = 5000

internal fun historyEntryFromRaw(
    ints: IntArray, longs: LongArray, strings: Array<ByteArray?>, rowIndex: Int = 0,
): HistoryEntry {
    val i6 = rowIndex * 6
    val i7 = rowIndex * 7
    fun s(i: Int) = utf8(strings[i7 + i])
    return HistoryEntry(
        id = longs[i6 + 0],
        direction = CallDirection.fromRaw(ints[i6 + 0]),
        answered = ints[i6 + 1] != 0,
        missed = ints[i6 + 2] != 0,
        srtp = ints[i6 + 3] != 0,
        endSipStatus = ints[i6 + 4],
        startedAt = longs[i6 + 1].takeIf { it > 0 },
        answeredAt = longs[i6 + 2].takeIf { it > 0 },
        endedAt = longs[i6 + 3].takeIf { it > 0 },
        durationMs = longs[i6 + 4],
        remoteUri = s(0),
        remoteDisplay = s(1),
        accountUuid = nonEmpty(s(2))?.lowercase(),
        accountLabel = s(3),
        endReason = s(4),
        codec = s(5),
        recordingStatus = RecordingState.fromRaw(ints[i6 + 5]),
        recordingDurationMs = longs[i6 + 5].coerceAtLeast(0L),
        recordingPath = s(6),
    )
}

internal fun audioDeviceFromRaw(ints: IntArray, strings: Array<ByteArray?>): AudioDevice = AudioDevice(
    id = ints[0],
    inputChannels = ints[1],
    outputChannels = ints[2],
    isDefaultInput = ints[3] != 0,
    isDefaultOutput = ints[4] != 0,
    name = utf8(strings[0]),
    driver = utf8(strings[1]),
)
