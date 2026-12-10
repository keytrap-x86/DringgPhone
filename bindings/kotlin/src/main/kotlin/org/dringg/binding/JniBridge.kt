package org.dringg.binding

/**
 * [NativeBridge] over the C++ shim `libdringg_jni.so` (bindings/kotlin/jni), which links the core `libdringg.so`.
 * The library is loaded on first use. When it is missing (the module was built without `-Pdringg.native=true`, or the
 * ABI is not packaged) [isAvailable] is false and every call returns `DG_ERR_INVALID_STATE`; nothing throws
 * `UnsatisfiedLinkError` at the caller.
 *
 * The `n*` declarations below are the JNI surface; their C++ definitions are in jni/dringg_jni_*.cpp and must keep the
 * same names and signatures (see the checklist at the top of jni/dringg_jni_common.h).
 */
internal object JniBridge : NativeBridge {
    const val LIBRARY = "dringg_jni"
    private const val NOT_LOADED = 2 // DG_ERR_INVALID_STATE

    private val load: Result<Unit> by lazy {
        runCatching { System.loadLibrary(LIBRARY) }
    }

    override val isAvailable: Boolean get() = load.isSuccess
    override val loadError: String? get() = load.exceptionOrNull()?.let { "${it::class.java.simpleName}: ${it.message}" }

    private inline fun guarded(block: () -> Int): Int = if (isAvailable) block() else NOT_LOADED

    override fun abiVersion(): Int = if (isAvailable) nAbiVersion() else 0
    override fun versionString(): String = if (isAvailable) utf8(nVersionString()) else ""
    override fun statusString(status: Int): String = if (isAvailable) utf8(nStatusString(status)) else "status $status"
    override fun lastErrorMessage(): String =
        if (isAvailable) utf8(nLastErrorMessage()) else "the native library $LIBRARY is not loaded (${loadError ?: "unknown"})"

    override fun engineCreate(
        userAgent: ByteArray?, logLevel: Int, udpPort: Int, tcpPort: Int, tlsPort: Int, enableTls: Boolean,
        tlsCaFile: ByteArray?, stunServer: ByteArray?, nullAudio: Boolean, tlsInsecureSkipVerify: Boolean,
        tlsTrustMode: Int, dnsServers: ByteArray?, dbPath: ByteArray?, audioSessionMode: Int,
        eventSink: NativeEventSink, logSink: NativeLogSink?, outHandle: LongArray,
    ): Int = guarded {
        nEngineCreate(
            userAgent, logLevel, udpPort, tcpPort, tlsPort, enableTls, tlsCaFile, stunServer, nullAudio,
            tlsInsecureSkipVerify, tlsTrustMode, dnsServers, dbPath, audioSessionMode, eventSink, logSink, outHandle,
        )
    }

    override fun engineDestroy(handle: Long): Int = guarded { nEngineDestroy(handle) }
    override fun handleNetworkChange(handle: Long): Int = guarded { nHandleNetworkChange(handle) }
    override fun setDnsServers(handle: Long, dnsServers: ByteArray?): Int = guarded { nSetDnsServers(handle, dnsServers) }

    override fun accountAdd(
        handle: Long, displayName: ByteArray?, username: ByteArray?, domain: ByteArray?, authUsername: ByteArray?,
        password: ByteArray?, outboundProxy: ByteArray?, transport: Int, srtp: Int, regExpirySec: Int,
        registerOnAdd: Boolean, srtpAllowInsecureSignaling: Boolean, uuid: ByteArray?,
        pushProvider: ByteArray?, pushParam: ByteArray?, pushPrid: ByteArray?, outId: IntArray,
    ): Int = guarded {
        nAccountAdd(
            handle, displayName, username, domain, authUsername, password, outboundProxy, transport, srtp, regExpirySec,
            registerOnAdd, srtpAllowInsecureSignaling, uuid, pushProvider, pushParam, pushPrid, outId,
        )
    }

    override fun accountRemove(handle: Long, id: Int): Int = guarded { nAccountRemove(handle, id) }
    override fun accountRemoveIfIdle(handle: Long, id: Int): Int = guarded { nAccountRemoveIfIdle(handle, id) }
    override fun accountSetRegistered(handle: Long, id: Int, registered: Boolean): Int =
        guarded { nAccountSetRegistered(handle, id, registered) }

    override fun callMake(handle: Long, account: Int, destination: ByteArray, outId: IntArray): Int =
        guarded { nCallMake(handle, account, destination, outId) }
    override fun presenceSubscribe(handle: Long, account: Int, destination: ByteArray, outId: IntArray): Int =
        guarded { nPresenceSubscribe(handle, account, destination, outId) }
    override fun presenceUnsubscribe(handle: Long, id: Int): Int = guarded { nPresenceUnsubscribe(handle, id) }
    override fun callAnswer(handle: Long, call: Int): Int = guarded { nCallAnswer(handle, call) }
    override fun callHangup(handle: Long, call: Int, sipStatus: Int): Int = guarded { nCallHangup(handle, call, sipStatus) }
    override fun callSetHold(handle: Long, call: Int, hold: Boolean): Int = guarded { nCallSetHold(handle, call, hold) }
    override fun callSetMute(handle: Long, call: Int, mute: Boolean): Int = guarded { nCallSetMute(handle, call, mute) }
    override fun callSendDtmf(handle: Long, call: Int, digits: ByteArray): Int = guarded { nCallSendDtmf(handle, call, digits) }
    override fun callGetStats(handle: Long, call: Int, out: LongArray): Int = guarded { nCallGetStats(handle, call, out) }
    override fun callTransfer(handle: Long, call: Int, destination: ByteArray): Int =
        guarded { nCallTransfer(handle, call, destination) }
    override fun callStartRecording(handle: Long, call: Int, outputPath: ByteArray): Int =
        guarded { nCallStartRecording(handle, call, outputPath) }
    override fun callStopRecording(handle: Long, call: Int): Int =
        guarded { nCallStopRecording(handle, call) }
    override fun callGetRecordingState(handle: Long, call: Int, outState: IntArray, outDurationMs: LongArray): Int =
        guarded { nCallGetRecordingState(handle, call, outState, outDurationMs) }
    override fun callTransferAttended(handle: Long, call: Int, consultation: Int): Int =
        guarded { nCallTransferAttended(handle, call, consultation) }

    override fun audioDeviceCount(handle: Long, outCount: IntArray): Int = guarded { nAudioDeviceCount(handle, outCount) }
    override fun audioDeviceGet(handle: Long, index: Int, ints: IntArray, strings: Array<ByteArray?>): Int =
        guarded { nAudioDeviceGet(handle, index, ints, strings) }
    override fun audioSetDevices(handle: Long, captureId: Int, playbackId: Int): Int =
        guarded { nAudioSetDevices(handle, captureId, playbackId) }
    override fun audioGetDevices(handle: Long, out: IntArray): Int = guarded { nAudioGetDevices(handle, out) }
    override fun audioRefreshDevices(handle: Long): Int = guarded { nAudioRefreshDevices(handle) }
    override fun audioSessionSetActive(handle: Long, active: Boolean): Int = guarded { nAudioSessionSetActive(handle, active) }

    override fun savedAccountPut(
        handle: Long, uuid: ByteArray, displayName: ByteArray, username: ByteArray, domain: ByteArray,
        authUsername: ByteArray, outboundProxy: ByteArray, transport: Int, srtp: Int, srtpAllowInsecureSignaling: Boolean,
        regExpirySec: Int, enabled: Boolean, sortOrder: Int, outUuid: ByteArray,
    ): Int = guarded {
        nSavedAccountPut(
            handle, uuid, displayName, username, domain, authUsername, outboundProxy, transport, srtp,
            srtpAllowInsecureSignaling, regExpirySec, enabled, sortOrder, outUuid,
        )
    }

    override fun savedAccountCount(handle: Long, outCount: IntArray): Int = guarded { nSavedAccountCount(handle, outCount) }
    override fun savedAccountGet(handle: Long, index: Int, ints: IntArray, longs: LongArray, strings: Array<ByteArray?>): Int =
        guarded { nSavedAccountGet(handle, index, ints, longs, strings) }
    override fun savedAccountDelete(handle: Long, uuid: ByteArray): Int = guarded { nSavedAccountDelete(handle, uuid) }

    override fun historyCount(handle: Long, outCount: IntArray): Int = guarded { nHistoryCount(handle, outCount) }
    override fun historyGet(handle: Long, offset: Int, ints: IntArray, longs: LongArray, strings: Array<ByteArray?>): Int =
        guarded { nHistoryGet(handle, offset, ints, longs, strings) }
    override fun historyList(
        handle: Long, offset: Int, capacity: Int, ints: IntArray, longs: LongArray, strings: Array<ByteArray?>,
        outCount: IntArray,
    ): Int = guarded { nHistoryList(handle, offset, capacity, ints, longs, strings, outCount) }
    override fun historyDelete(handle: Long, id: Long): Int = guarded { nHistoryDelete(handle, id) }
    override fun historyClear(handle: Long): Int = guarded { nHistoryClear(handle) }

    // ---- JNI surface (jni/dringg_jni_*.cpp) -------------------------------------------------------------------------

    @JvmStatic private external fun nAbiVersion(): Int
    @JvmStatic private external fun nVersionString(): ByteArray?
    @JvmStatic private external fun nStatusString(status: Int): ByteArray?
    @JvmStatic private external fun nLastErrorMessage(): ByteArray?

    // Debug-only numeric evidence, read reflectively by the disposable live fixture on its IO worker.
    // Eight longs per row: sequence, monotonicNs, type, account, call, callState, direction, regState.
    // Negative type markers contain no exception text: -1 callback exception, -2 local frame, -3 JVM attachment.
    // The Release/NDEBUG shim returns an empty array. No engine handle, text, URI or token is exposed.
    @JvmStatic private external fun nDebugCallEvents(): LongArray

    @JvmStatic private external fun nEngineCreate(
        userAgent: ByteArray?, logLevel: Int, udpPort: Int, tcpPort: Int, tlsPort: Int, enableTls: Boolean,
        tlsCaFile: ByteArray?, stunServer: ByteArray?, nullAudio: Boolean, tlsInsecureSkipVerify: Boolean,
        tlsTrustMode: Int, dnsServers: ByteArray?, dbPath: ByteArray?, audioSessionMode: Int,
        eventSink: NativeEventSink, logSink: NativeLogSink?, outHandle: LongArray,
    ): Int
    @JvmStatic private external fun nEngineDestroy(handle: Long): Int
    @JvmStatic private external fun nHandleNetworkChange(handle: Long): Int
    @JvmStatic private external fun nSetDnsServers(handle: Long, dnsServers: ByteArray?): Int

    @JvmStatic private external fun nAccountAdd(
        handle: Long, displayName: ByteArray?, username: ByteArray?, domain: ByteArray?, authUsername: ByteArray?,
        password: ByteArray?, outboundProxy: ByteArray?, transport: Int, srtp: Int, regExpirySec: Int,
        registerOnAdd: Boolean, srtpAllowInsecureSignaling: Boolean, uuid: ByteArray?,
        pushProvider: ByteArray?, pushParam: ByteArray?, pushPrid: ByteArray?, outId: IntArray,
    ): Int
    @JvmStatic private external fun nAccountRemove(handle: Long, id: Int): Int
    @JvmStatic private external fun nAccountRemoveIfIdle(handle: Long, id: Int): Int
    @JvmStatic private external fun nAccountSetRegistered(handle: Long, id: Int, registered: Boolean): Int

    @JvmStatic private external fun nCallMake(handle: Long, account: Int, destination: ByteArray, outId: IntArray): Int
    @JvmStatic private external fun nPresenceSubscribe(handle: Long, account: Int, destination: ByteArray, outId: IntArray): Int
    @JvmStatic private external fun nPresenceUnsubscribe(handle: Long, id: Int): Int
    @JvmStatic private external fun nCallAnswer(handle: Long, call: Int): Int
    @JvmStatic private external fun nCallHangup(handle: Long, call: Int, sipStatus: Int): Int
    @JvmStatic private external fun nCallSetHold(handle: Long, call: Int, hold: Boolean): Int
    @JvmStatic private external fun nCallSetMute(handle: Long, call: Int, mute: Boolean): Int
    @JvmStatic private external fun nCallSendDtmf(handle: Long, call: Int, digits: ByteArray): Int
    @JvmStatic private external fun nCallGetStats(handle: Long, call: Int, out: LongArray): Int
    @JvmStatic private external fun nCallTransfer(handle: Long, call: Int, destination: ByteArray): Int
    @JvmStatic private external fun nCallStartRecording(handle: Long, call: Int, outputPath: ByteArray): Int
    @JvmStatic private external fun nCallStopRecording(handle: Long, call: Int): Int
    @JvmStatic private external fun nCallGetRecordingState(
        handle: Long, call: Int, outState: IntArray, outDurationMs: LongArray,
    ): Int
    @JvmStatic private external fun nCallTransferAttended(handle: Long, call: Int, consultation: Int): Int

    @JvmStatic private external fun nAudioDeviceCount(handle: Long, outCount: IntArray): Int
    @JvmStatic private external fun nAudioDeviceGet(handle: Long, index: Int, ints: IntArray, strings: Array<ByteArray?>): Int
    @JvmStatic private external fun nAudioSetDevices(handle: Long, captureId: Int, playbackId: Int): Int
    @JvmStatic private external fun nAudioGetDevices(handle: Long, out: IntArray): Int
    @JvmStatic private external fun nAudioRefreshDevices(handle: Long): Int
    @JvmStatic private external fun nAudioSessionSetActive(handle: Long, active: Boolean): Int

    @JvmStatic private external fun nSavedAccountPut(
        handle: Long, uuid: ByteArray, displayName: ByteArray, username: ByteArray, domain: ByteArray,
        authUsername: ByteArray, outboundProxy: ByteArray, transport: Int, srtp: Int, srtpAllowInsecureSignaling: Boolean,
        regExpirySec: Int, enabled: Boolean, sortOrder: Int, outUuid: ByteArray,
    ): Int
    @JvmStatic private external fun nSavedAccountCount(handle: Long, outCount: IntArray): Int
    @JvmStatic private external fun nSavedAccountGet(
        handle: Long, index: Int, ints: IntArray, longs: LongArray, strings: Array<ByteArray?>,
    ): Int
    @JvmStatic private external fun nSavedAccountDelete(handle: Long, uuid: ByteArray): Int

    @JvmStatic private external fun nHistoryCount(handle: Long, outCount: IntArray): Int
    @JvmStatic private external fun nHistoryGet(
        handle: Long, offset: Int, ints: IntArray, longs: LongArray, strings: Array<ByteArray?>,
    ): Int
    @JvmStatic private external fun nHistoryList(
        handle: Long, offset: Int, capacity: Int, ints: IntArray, longs: LongArray, strings: Array<ByteArray?>,
        outCount: IntArray,
    ): Int
    @JvmStatic private external fun nHistoryDelete(handle: Long, id: Long): Int
    @JvmStatic private external fun nHistoryClear(handle: Long): Int
}
