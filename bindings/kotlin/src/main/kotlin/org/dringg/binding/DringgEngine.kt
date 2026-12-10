package org.dringg.binding

import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.asSharedFlow
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.locks.ReentrantReadWriteLock

/**
 * The phone engine (`dg_engine`). At most one exists per process (a second [create] throws `AlreadyExists`).
 *
 * Lifetime (native-interop.md):
 * - the JNI shim holds global references to the event/log sinks for the engine's lifetime and releases them only after
 *   `dg_engine_destroy` returned (no callback fires after that);
 * - every call runs under a read lock; [close] takes the write lock, so no call can use a destroyed handle. Calls after
 *   [close] throw `InvalidState`. A call that is waiting while [close] runs gives up instead of blocking (so a listener
 *   that calls the engine from the event thread can never deadlock a concurrent close);
 * - [close] on the core's event thread (from [onEvent]) is not allowed by the core: it is handed to a new thread and
 *   returns at once.
 *
 * Calls block until the core's engine thread executed them (never on network round-trips): do not call from the UI
 * thread. Events are delivered on the core's event thread: first to [onEvent] (synchronously, in order, lossless), then
 * to [events].
 */
class DringgEngine private constructor(
    private val bridge: NativeBridge,
    configuration: EngineConfiguration,
    private val onEvent: ((Event) -> Unit)?,
    private val onLog: ((LogLevel, String) -> Unit)?,
) : AutoCloseable {

    companion object {
        /** `DG_MAX_CALLS`. */
        const val MAX_CALLS = 4
        /** `DG_ABI_VERSION` this binding was written against. */
        const val ABI_VERSION = 1
        /** `DG_MAX_SAVED_ACCOUNTS`. */
        const val MAX_SAVED_ACCOUNTS = 64
        /** Capacity of [events] beyond which events are counted in [droppedEvents] (only when a collector lags). */
        const val EVENT_BUFFER = 1024

        /** True when the native library is packaged and loads. */
        val isNativeAvailable: Boolean get() = JniBridge.isAvailable

        /** Why the native library is not available, null when it is. */
        val nativeLoadError: String? get() = JniBridge.loadError

        /** `dg_version_string()`, "" without the native library. */
        val versionString: String get() = JniBridge.versionString()

        /** `dg_abi_version()`, 0 without the native library. */
        val abiVersion: Int get() = JniBridge.abiVersion()

        /**
         * Creates the engine.
         * @param onEvent called on the core's event thread for every event, in order. Keep it short; it may call the
         *   engine (except [close], which is then deferred to another thread).
         * @param onLog called on the shim's log thread (never on a SIP/media thread), possibly concurrently with
         *   [onEvent]. It must NOT call the engine. Messages never contain passwords or Authorization values.
         */
        fun create(
            configuration: EngineConfiguration,
            onEvent: ((Event) -> Unit)? = null,
            onLog: ((LogLevel, String) -> Unit)? = null,
        ): DringgEngine = DringgEngine(JniBridge, configuration, onEvent, onLog)

        internal fun create(
            bridge: NativeBridge,
            configuration: EngineConfiguration,
            onEvent: ((Event) -> Unit)? = null,
            onLog: ((LogLevel, String) -> Unit)? = null,
        ): DringgEngine = DringgEngine(bridge, configuration, onEvent, onLog)
    }

    private val lock = ReentrantReadWriteLock()
    private val closing = AtomicBoolean(false)
    @Volatile private var handle: Long = 0
    @Volatile private var eventThread: Thread? = null
    @Volatile private var logThread: Thread? = null
    private val dropped = AtomicLong(0)
    private val listenerFailures = AtomicLong(0)

    private val _events = MutableSharedFlow<Event>(
        replay = 0,
        extraBufferCapacity = EVENT_BUFFER,
        onBufferOverflow = BufferOverflow.SUSPEND,
    )

    /**
     * Events for any number of collectors (collect on Dispatchers.Main in the app). A SharedFlow without collectors
     * drops events, and a lagging collector beyond [EVENT_BUFFER] loses them (counted in [droppedEvents]): consumers
     * that must see every event (the app's store) use the `onEvent` listener of [create] instead.
     */
    val events: SharedFlow<Event> = _events.asSharedFlow()

    /** Number of active collectors of [events]. */
    val eventCollectors: Int get() = _events.subscriptionCount.value

    /** Events [events] could not buffer for a lagging collector. */
    val droppedEvents: Long get() = dropped.get()

    /** Exceptions thrown by the `onEvent` listener (swallowed: they must not reach the core's thread). */
    val listenerFailureCount: Long get() = listenerFailures.get()

    private val eventSink = NativeEventSink { raw ->
        eventThread = Thread.currentThread()
        val event = decodeEvent(raw)
        if (onEvent != null) {
            try {
                onEvent.invoke(event)
            } catch (_: Throwable) {
                listenerFailures.incrementAndGet()
            }
        }
        if (_events.subscriptionCount.value > 0 && !_events.tryEmit(event)) dropped.incrementAndGet()
    }

    private val logSink: NativeLogSink? = onLog?.let { handler ->
        NativeLogSink { level, message ->
            logThread = Thread.currentThread()
            handler(LogLevel.fromRaw(level), message)
        }
    }

    init {
        if (!bridge.isAvailable) {
            throw DringgException.invalidState(
                "the phone engine library is not part of this build (${bridge.loadError ?: "not loaded"})",
            )
        }
        val c = configuration
        val dns = c.dnsServers.takeIf { it.isNotEmpty() }?.joinToString(",")
        val out = LongArray(1)
        val status = bridge.engineCreate(
            userAgent = cString(c.userAgent, "userAgent"),
            logLevel = c.logLevel.raw,
            udpPort = port(c.udpPort, "udpPort"),
            tcpPort = port(c.tcpPort, "tcpPort"),
            tlsPort = port(c.tlsPort, "tlsPort"),
            enableTls = c.enableTls,
            tlsCaFile = cString(c.tlsCaFile, "tlsCaFile"),
            stunServer = cString(c.stunServer, "stunServer"),
            nullAudio = c.nullAudio,
            tlsInsecureSkipVerify = c.tlsInsecureSkipVerify,
            // The core validates the trust mode even without TLS (api_engine.cpp: FILE_ONLY without tls_ca_file =>
            // DG_ERR_INVALID_ARG), although it only reads it with enable_tls = 1. Without TLS and without a CA file the
            // mode is irrelevant, so SYSTEM is sent (on Android SYSTEM is refused only together with enable_tls = 1).
            tlsTrustMode = if (!c.enableTls && c.tlsCaFile == null) TlsTrustMode.System.raw else c.tlsTrustMode.raw,
            dnsServers = cString(dns, "dnsServers"),
            dbPath = cString(c.databasePath?.ifEmpty { null }, "databasePath"),
            audioSessionMode = c.audioSessionMode.raw,
            eventSink = eventSink,
            logSink = logSink,
            outHandle = out,
        )
        check(status)
        if (out[0] == 0L) throw DringgException.internal("dg_engine_create returned no engine")
        handle = out[0]
    }

    private fun port(p: Int, name: String): Int {
        if (p !in 0..65535) throw DringgException.invalidArgument("$name must be 0..65535")
        return p
    }

    /** Converts a status into an exception, reading the thread-local message right away. */
    private fun check(status: Int) {
        if (status == 0) return
        val message = bridge.lastErrorMessage().ifEmpty { bridge.statusString(status) }
        throw DringgException(status, message)
    }

    /** Runs [body] with the live handle under the read lock. */
    private inline fun <T> withHandle(body: (Long) -> T): T {
        val rl = lock.readLock()
        while (!rl.tryLock(20, TimeUnit.MILLISECONDS)) {
            if (closing.get()) throw DringgException.invalidState("engine has been shut down")
        }
        try {
            val h = handle
            if (h == 0L) throw DringgException.invalidState("engine has been shut down")
            return body(h)
        } finally {
            rl.unlock()
        }
    }

    private inline fun checked(body: (Long) -> Int) {
        withHandle { check(body(it)) }
    }

    /** True once [close] started. */
    val isClosed: Boolean get() = closing.get()

    /**
     * Destroys the engine: hangs up, unregisters (bounded wait) and stops the core threads. Idempotent. Blocks about a
     * second; never call on the UI thread. On the event thread the destruction runs on a new thread instead.
     */
    override fun close() {
        if (!closing.compareAndSet(false, true)) return
        val current = Thread.currentThread()
        if (current === eventThread || current === logThread) {
            Thread({ destroyNow() }, "dringg-engine-close").start()
            return
        }
        destroyNow()
    }

    private fun destroyNow() {
        val wl = lock.writeLock()
        wl.lock()
        try {
            val h = handle
            handle = 0
            if (h != 0L) bridge.engineDestroy(h)
        } finally {
            wl.unlock()
        }
    }

    // ---- network ------------------------------------------------------------------------------------------------

    /** The network changed (or the device woke): the core re-registers and moves live calls (500 ms debounce). */
    fun handleNetworkChange() = checked { bridge.handleNetworkChange(it) }

    /** Replaces the engine's explicit DNS servers at runtime (1..4 IP literals). Never call on the UI thread. */
    fun setDnsServers(servers: List<String>) {
        if (servers.isEmpty()) throw DringgException.invalidArgument("dnsServers must contain 1..4 IP literals")
        val dns = cString(servers.joinToString(","), "dnsServers")
        checked { bridge.setDnsServers(it, dns) }
    }

    // ---- accounts -----------------------------------------------------------------------------------------------

    /**
     * Adds a live account. Events for the new id may arrive before this returns.
     * Push parameters apply to REGISTER contacts only. Changing a device token requires removing and re-adding the account.
     */
    fun addAccount(a: AccountConfiguration): AccountId {
        validatePushParameters(a)
        val out = IntArray(1)
        val password = cString(a.password, "password")
        var pushPrid: ByteArray? = null
        try {
            pushPrid = cString(a.pushPrid, "pushPrid")
            checked {
                bridge.accountAdd(
                    it,
                    displayName = cString(a.displayName, "displayName"),
                    username = cString(a.username, "username"),
                    domain = cString(a.domain, "domain"),
                    authUsername = cString(a.authUsername, "authUsername"),
                    password = password,
                    outboundProxy = cString(a.outboundProxy, "outboundProxy"),
                    transport = a.transport.raw,
                    srtp = a.srtp.raw,
                    regExpirySec = a.registrationExpirySeconds,
                    registerOnAdd = a.registerOnAdd,
                    srtpAllowInsecureSignaling = a.srtpAllowInsecureSignaling,
                    uuid = a.uuid?.let { u -> normalizedUuid(u, "uuid").encodeToByteArray() },
                    pushProvider = cString(a.pushProvider, "pushProvider"),
                    pushParam = cString(a.pushParam, "pushParam"),
                    pushPrid = pushPrid,
                    outId = out,
                )
            }
        } finally {
            password?.fill(0)
            pushPrid?.fill(0)
        }
        return AccountId(out[0])
    }

    /** Keep URI/header syntax out of Contact parameters; mirrors validate_push_fields in the C core. */
    private fun validatePushParameters(a: AccountConfiguration) {
        val provider = a.pushProvider.orEmpty()
        val param = a.pushParam.orEmpty()
        val prid = a.pushPrid.orEmpty()
        if (provider.isEmpty() && param.isEmpty() && prid.isEmpty()) return
        if (provider.isEmpty()) throw DringgException.invalidArgument("pushProvider is required when push parameters are given")
        if (prid.isEmpty()) throw DringgException.invalidArgument("pushPrid is required when push parameters are given")
        fun valid(value: String, max: Int, extra: String): Boolean = value.length <= max &&
            value.all { it in 'A'..'Z' || it in 'a'..'z' || it in '0'..'9' || it in extra }
        if (!valid(provider, 32, "-")) throw DringgException.invalidArgument("pushProvider must be 1..32 characters [A-Za-z0-9-]")
        if (!valid(param, 255, "._-")) throw DringgException.invalidArgument("pushParam must be at most 255 characters [A-Za-z0-9._-]")
        if (!valid(prid, 512, "._:~-")) throw DringgException.invalidArgument("pushPrid must be 1..512 characters [A-Za-z0-9._:~-]")
    }

    fun removeAccount(id: AccountId) = checked { bridge.accountRemove(it, id.raw) }
    /** Atomic native guard: live ringing, dialling, active or held calls leave the account untouched. */
    fun removeAccountIfIdle(id: AccountId) = checked { bridge.accountRemoveIfIdle(it, id.raw) }

    fun setRegistered(registered: Boolean, id: AccountId) = checked { bridge.accountSetRegistered(it, id.raw, registered) }

    // ---- calls --------------------------------------------------------------------------------------------------

    /** Watches remote SIP presence using this account's authenticated SIP server/routes. Initial state is unknown. */
    fun subscribePresence(account: AccountId, destination: String): PresenceId {
        val out = IntArray(1)
        val d = cString(destination, "destination")!!
        checked { bridge.presenceSubscribe(it, account.raw, d, out) }
        return PresenceId(out[0])
    }

    fun unsubscribePresence(id: PresenceId) = checked { bridge.presenceUnsubscribe(it, id.raw) }

    /**
     * Places a call; `destination` is a SIP URI or a bare number completed with the account's domain. `Limit` beyond
     * [MAX_CALLS]. Events for the new id may arrive before this returns.
     */
    fun makeCall(account: AccountId, destination: String): CallId {
        val out = IntArray(1)
        val d = cString(destination, "destination")!!
        checked { bridge.callMake(it, account.raw, d, out) }
        return CallId(out[0])
    }

    /** Answers a ringing incoming call; it takes the audio focus (the core holds the other active calls). */
    fun answer(call: CallId) = checked { bridge.callAnswer(it, call.raw) }

    /** Ends or rejects a call. `sipStatus` 0 = the core's default (486/603 for unanswered incoming). */
    fun hangUp(call: CallId, sipStatus: Int = 0) = checked { bridge.callHangup(it, call.raw, sipStatus) }

    /** ACTIVE calls only. false = resume AND take the audio focus. Outcome arrives as [Event.CallMedia]. */
    fun setHold(hold: Boolean, call: CallId) = checked { bridge.callSetHold(it, call.raw, hold) }

    fun setMute(mute: Boolean, call: CallId) = checked { bridge.callSetMute(it, call.raw, mute) }

    /** digits: [0-9*#A-D]+, sent as RFC 4733 telephone-events (media must be ACTIVE). */
    fun sendDtmf(digits: String, call: CallId) {
        val d = cString(digits, "digits")!!
        checked { bridge.callSendDtmf(it, call.raw, d) }
    }

    fun statistics(call: CallId): CallStatistics {
        val out = LongArray(6)
        checked { bridge.callGetStats(it, call.raw, out) }
        return CallStatistics(out[0], out[1], out[2], out[3], out[4], out[5])
    }

    /**
     * Blind transfer (REFER) of an ACTIVE call to `destination` (same rules as [makeCall]). The core does NOT hold the
     * call first. Progress arrives as [Event.CallTransfer].
     */
    fun transfer(call: CallId, destination: String) {
        val d = cString(destination, "destination")!!
        checked { bridge.callTransfer(it, call.raw, d) }
    }

    /** Starts recording an active call's mixed audio to a mono 16-bit PCM WAV file at [outputPath]. */
    fun startRecording(call: CallId, outputPath: String) {
        val p = cString(outputPath, "outputPath")!!
        checked { bridge.callStartRecording(it, call.raw, p) }
    }

    /** Stops an active recording on [call] and finalizes the WAV RIFF header. */
    fun stopRecording(call: CallId) = checked { bridge.callStopRecording(it, call.raw) }

    /** Queries the current recording state and elapsed/final duration in milliseconds for [call]. */
    fun recordingState(call: CallId): Pair<RecordingState, Long> {
        val state = IntArray(1)
        val duration = LongArray(1)
        checked { bridge.callGetRecordingState(it, call.raw, state, duration) }
        return RecordingState.fromRaw(state[0]) to duration[0]
    }

    /**
     * Attended transfer (RFC 3891 REFER with Replaces) of an ACTIVE call to an established `consultation` call on the
     * same account. Progress arrives as [Event.CallTransfer]. The caller owns `consultation` and should hang it up only
     * after a confirmed [TransferState.Succeeded] outcome.
     */
    fun transferAttended(call: CallId, consultation: CallId) =
        checked { bridge.callTransferAttended(it, call.raw, consultation.raw) }

    // ---- audio --------------------------------------------------------------------------------------------------

    /** The core's cached device list. Tolerates the list shrinking while it is read. */
    fun audioDevices(): List<AudioDevice> = withHandle { h ->
        val count = IntArray(1)
        check(bridge.audioDeviceCount(h, count))
        val result = ArrayList<AudioDevice>(count[0].coerceIn(0, 1024))
        for (index in 0 until count[0]) {
            val ints = IntArray(5)
            val strings = arrayOfNulls<ByteArray>(2)
            val st = bridge.audioDeviceGet(h, index, ints, strings)
            if (st == StatusCode.NotFound.raw) break
            check(st)
            result += audioDeviceFromRaw(ints, strings)
        }
        result
    }

    fun setAudioDevices(capture: AudioDeviceSelection, playback: AudioDeviceSelection) =
        checked { bridge.audioSetDevices(it, capture.raw, playback.raw) }

    fun selectedAudioDevices(): Pair<AudioDeviceSelection, AudioDeviceSelection> {
        val out = IntArray(2)
        checked { bridge.audioGetDevices(it, out) }
        return AudioDeviceSelection.fromRaw(out[0]) to AudioDeviceSelection.fromRaw(out[1])
    }

    fun refreshAudioDevices() = checked { bridge.audioRefreshDevices(it) }

    /** `AppControlled` mode only (InvalidState otherwise). Android uses `Automatic`. */
    fun setAudioSessionActive(active: Boolean) = checked { bridge.audioSessionSetActive(it, active) }

    // ---- saved accounts -----------------------------------------------------------------------------------------

    /**
     * Inserts or updates (same uuid) the account's NON-SECRET settings; returns the stored uuid. Strings that do not fit
     * the core's fixed-size fields throw `InvalidArgument` here; nothing is truncated.
     */
    fun saveAccount(a: SavedAccount): String {
        val uuid = a.uuid?.let { normalizedUuid(it, "uuid") } ?: ""
        val outUuid = ByteArray(FixedSize.UUID)
        val args = arrayOf(
            fixedUtf8(uuid, FixedSize.UUID, "uuid"),
            fixedUtf8(a.displayName ?: "", FixedSize.DISPLAY_NAME, "displayName"),
            fixedUtf8(a.username, FixedSize.USERNAME, "username"),
            fixedUtf8(a.domain, FixedSize.DOMAIN, "domain"),
            fixedUtf8(a.authUsername ?: "", FixedSize.AUTH_USERNAME, "authUsername"),
            fixedUtf8(a.outboundProxy ?: "", FixedSize.OUTBOUND_PROXY, "outboundProxy"),
        )
        checked {
            bridge.savedAccountPut(
                it, args[0], args[1], args[2], args[3], args[4], args[5], a.transport.raw, a.srtp.raw,
                a.srtpAllowInsecureSignaling, a.registrationExpiry, a.enabled, a.sortOrder, outUuid,
            )
        }
        val end = outUuid.indexOf(0).let { if (it < 0) outUuid.size else it }
        val text = String(outUuid, 0, end, Charsets.UTF_8)
        return try {
            normalizedUuid(text, "uuid")
        } catch (_: DringgException) {
            throw DringgException.internal("core returned a malformed uuid")
        }
    }

    /** All saved accounts by (sortOrder, creation time). Tolerates the list shrinking while it is read. */
    fun savedAccounts(): List<SavedAccount> = withHandle { h ->
        val count = IntArray(1)
        check(bridge.savedAccountCount(h, count))
        val result = ArrayList<SavedAccount>(count[0].coerceIn(0, MAX_SAVED_ACCOUNTS))
        for (index in 0 until count[0]) {
            val ints = IntArray(7)
            val longs = LongArray(2)
            val strings = arrayOfNulls<ByteArray>(6)
            val st = bridge.savedAccountGet(h, index, ints, longs, strings)
            if (st == StatusCode.NotFound.raw) break
            check(st)
            result += savedAccountFromRaw(ints, longs, strings)
        }
        result
    }

    /** NotFound for an unknown uuid. History rows of the account keep their uuid and label. */
    fun deleteSavedAccount(uuid: String) {
        val u = normalizedUuid(uuid, "uuid").encodeToByteArray()
        checked { bridge.savedAccountDelete(it, u) }
    }

    // ---- history ------------------------------------------------------------------------------------------------

    fun historyCount(): Int {
        val out = IntArray(1)
        checked { bridge.historyCount(it, out) }
        return out[0]
    }

    /** Up to `limit` rows from `offset` (0 = newest) in one batched call. Re-read after [Event.HistoryChanged]. */
    fun history(offset: Int = 0, limit: Int): List<HistoryEntry> {
        if (offset < 0 || limit < 0) throw DringgException.invalidArgument("offset and limit must not be negative")
        val capacity = limit.coerceAtMost(HISTORY_MAX_ROWS)
        return withHandle { h ->
            val ints = IntArray(capacity * 6)
            val longs = LongArray(capacity * 6)
            val strings = arrayOfNulls<ByteArray>(capacity * 7)
            val outCount = IntArray(1)
            check(bridge.historyList(h, offset, capacity, ints, longs, strings, outCount))
            val count = outCount[0].coerceIn(0, capacity)
            val result = ArrayList<HistoryEntry>(count)
            for (i in 0 until count) {
                result += historyEntryFromRaw(ints, longs, strings, i)
            }
            result
        }
    }

    fun deleteHistoryEntry(id: Long) = checked { bridge.historyDelete(it, id) }

    fun clearHistory() = checked { bridge.historyClear(it) }
}
