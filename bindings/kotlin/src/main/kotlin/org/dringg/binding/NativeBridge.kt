package org.dringg.binding

/**
 * Everything [DringgEngine] needs from the C ABI, one function per `dg_*` call, primitive types only. The production
 * implementation is [JniBridge] (the C++ shim in bindings/kotlin/jni); JVM unit tests use a fake.
 *
 * Conventions (mirroring dringg.h):
 * - every fallible function returns the raw `dg_status` (0 = OK) and writes results into the `out` arrays;
 * - after a failure, [lastErrorMessage] on the SAME thread returns the detail (`dg_last_error_message()`, or the shim's
 *   own message when the shim itself failed);
 * - strings are passed as UTF-8 byte arrays WITHOUT terminator (the shim copies them into NUL-terminated buffers for
 *   the duration of the call and wipes secrets afterwards);
 * - fixed-size output fields come back as raw bytes up to the first NUL.
 */
internal interface NativeBridge {
    /** False when the native library could not be loaded (the reason is in [loadError]). */
    val isAvailable: Boolean
    val loadError: String?

    fun abiVersion(): Int
    fun versionString(): String
    fun statusString(status: Int): String
    fun lastErrorMessage(): String

    /** `outHandle[0]` receives an opaque handle (never 0 on success). */
    fun engineCreate(
        userAgent: ByteArray?, logLevel: Int, udpPort: Int, tcpPort: Int, tlsPort: Int, enableTls: Boolean,
        tlsCaFile: ByteArray?, stunServer: ByteArray?, nullAudio: Boolean, tlsInsecureSkipVerify: Boolean,
        tlsTrustMode: Int, dnsServers: ByteArray?, dbPath: ByteArray?, audioSessionMode: Int,
        eventSink: NativeEventSink, logSink: NativeLogSink?, outHandle: LongArray,
    ): Int

    /** Joins the core threads; no callback fires after it returned. Never call from a callback. */
    fun engineDestroy(handle: Long): Int
    fun handleNetworkChange(handle: Long): Int
    fun setDnsServers(handle: Long, dnsServers: ByteArray?): Int

    /** Password and push-token arrays are wiped by the caller after the call; the shim wipes its own copies. */
    fun accountAdd(
        handle: Long, displayName: ByteArray?, username: ByteArray?, domain: ByteArray?, authUsername: ByteArray?,
        password: ByteArray?, outboundProxy: ByteArray?, transport: Int, srtp: Int, regExpirySec: Int,
        registerOnAdd: Boolean, srtpAllowInsecureSignaling: Boolean, uuid: ByteArray?,
        pushProvider: ByteArray?, pushParam: ByteArray?, pushPrid: ByteArray?, outId: IntArray,
    ): Int
    fun accountRemove(handle: Long, id: Int): Int
    fun accountRemoveIfIdle(handle: Long, id: Int): Int
    fun accountSetRegistered(handle: Long, id: Int, registered: Boolean): Int
    fun presenceSubscribe(handle: Long, account: Int, destination: ByteArray, outId: IntArray): Int
    fun presenceUnsubscribe(handle: Long, id: Int): Int

    fun callMake(handle: Long, account: Int, destination: ByteArray, outId: IntArray): Int
    fun callAnswer(handle: Long, call: Int): Int
    fun callHangup(handle: Long, call: Int, sipStatus: Int): Int
    fun callSetHold(handle: Long, call: Int, hold: Boolean): Int
    fun callSetMute(handle: Long, call: Int, mute: Boolean): Int
    fun callSendDtmf(handle: Long, call: Int, digits: ByteArray): Int
    /** out: duration_ms, rx_packets, tx_packets, rx_lost, rx_jitter_usec, rtt_usec. */
    fun callGetStats(handle: Long, call: Int, out: LongArray): Int
    fun callTransfer(handle: Long, call: Int, destination: ByteArray): Int
    fun callStartRecording(handle: Long, call: Int, outputPath: ByteArray): Int
    fun callStopRecording(handle: Long, call: Int): Int
    fun callGetRecordingState(handle: Long, call: Int, outState: IntArray, outDurationMs: LongArray): Int
    fun callTransferAttended(handle: Long, call: Int, consultation: Int): Int

    fun audioDeviceCount(handle: Long, outCount: IntArray): Int
    /** ints: id, input_channels, output_channels, is_default_input, is_default_output; strings: name, driver. */
    fun audioDeviceGet(handle: Long, index: Int, ints: IntArray, strings: Array<ByteArray?>): Int
    fun audioSetDevices(handle: Long, captureId: Int, playbackId: Int): Int
    /** out: capture id, playback id. */
    fun audioGetDevices(handle: Long, out: IntArray): Int
    fun audioRefreshDevices(handle: Long): Int
    fun audioSessionSetActive(handle: Long, active: Boolean): Int

    /** `outUuid` (40 bytes) receives the stored uuid, NUL-terminated. */
    fun savedAccountPut(
        handle: Long, uuid: ByteArray, displayName: ByteArray, username: ByteArray, domain: ByteArray,
        authUsername: ByteArray, outboundProxy: ByteArray, transport: Int, srtp: Int, srtpAllowInsecureSignaling: Boolean,
        regExpirySec: Int, enabled: Boolean, sortOrder: Int, outUuid: ByteArray,
    ): Int
    fun savedAccountCount(handle: Long, outCount: IntArray): Int
    /**
     * ints: transport, srtp, srtp_allow_insecure_signaling, reg_expiry_sec, enabled, sort_order;
     * longs: created_at, updated_at; strings: uuid, display_name, username, domain, auth_username, outbound_proxy.
     */
    fun savedAccountGet(handle: Long, index: Int, ints: IntArray, longs: LongArray, strings: Array<ByteArray?>): Int
    fun savedAccountDelete(handle: Long, uuid: ByteArray): Int

    fun historyCount(handle: Long, outCount: IntArray): Int
    /**
     * ints: direction, answered, missed, srtp, end_sip_status, recording_status;
     * longs: id, started_at, answered_at, ended_at, duration_ms, recording_duration_ms;
     * strings: remote_uri, remote_display, account_uuid, account_label, end_reason, codec, recording_path.
     */
    fun historyGet(handle: Long, offset: Int, ints: IntArray, longs: LongArray, strings: Array<ByteArray?>): Int
    /**
     * Batched version of [historyGet]: fills up to [capacity] rows packed consecutively in [ints] (6 per row),
     * [longs] (6 per row), and [strings] (7 per row), writing the row count to `outCount[0]`.
     */
    fun historyList(
        handle: Long, offset: Int, capacity: Int, ints: IntArray, longs: LongArray, strings: Array<ByteArray?>,
        outCount: IntArray,
    ): Int
    fun historyDelete(handle: Long, id: Long): Int
    fun historyClear(handle: Long): Int
}

/**
 * Receives events from the shim on the core's event thread (attached to the JVM once, as a daemon). Called by name from
 * C++: keep the signature in sync with jni/dringg_jni_engine.cpp. Never throws back into native code.
 */
internal class NativeEventSink(private val deliver: (RawEvent) -> Unit) {
    @Suppress("unused") // called from JNI
    fun onEvent(
        type: Int, accountId: Int, callId: Int, regState: Int, callState: Int, direction: Int, mediaState: Int,
        sipStatus: Int, srtpActive: Int, dtmfDigit: Int, remoteUri: ByteArray?, reason: ByteArray?, codec: ByteArray?,
        transferState: Int, audioState: Int, presenceId: Int = 0, presenceState: Int = 0, pushToken: ByteArray? = null,
        recordingState: Int = 0, recordingDurationMs: Long = 0L, recordingPath: ByteArray? = null,
    ) {
        try {
            deliver(
                RawEvent(
                    type, accountId, callId, regState, callState, direction, mediaState, sipStatus, srtpActive,
                    dtmfDigit, remoteUri, reason, codec, transferState, audioState, presenceId, presenceState, pushToken,
                    recordingState, recordingDurationMs, recordingPath,
                ),
            )
        } catch (_: Throwable) {
            // An exception must never cross back into the core's thread. The engine has already recorded it.
        }
    }
}

/**
 * Receives log lines from the shim's log thread (the core's log callback only queues them in C++, so no PJSIP thread
 * ever calls into the JVM). Called by name from C++. Never throws back into native code.
 */
internal class NativeLogSink(private val deliver: (Int, String) -> Unit) {
    @Suppress("unused") // called from JNI
    fun onLog(level: Int, message: ByteArray?) {
        try {
            deliver(level, utf8(message))
        } catch (_: Throwable) {
        }
    }
}
