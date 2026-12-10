package org.dringg.binding

import java.util.concurrent.CopyOnWriteArrayList

/**
 * A scriptable stand-in for the C ABI behind [NativeBridge]. It behaves like the core where the binding depends on it:
 * one engine per process, status codes with a thread-local last error, ids from 1, events pushed to the sink, saved
 * accounts and history paged by index/offset.
 */
internal class FakeNativeBridge(override val isAvailable: Boolean = true) : NativeBridge {
    override val loadError: String? = if (isAvailable) null else "UnsatisfiedLinkError: fake"

    private val lastError = ThreadLocal.withInitial { "" }
    val log = CopyOnWriteArrayList<String>()
    var eventSink: NativeEventSink? = null
    var logSink: NativeLogSink? = null
    var liveHandles = 0
    var destroyCount = 0
    var nextAccount = 1
    var nextCall = 1
    var nextPresence = 1
    /** Status the next call of the named operation returns (then cleared). */
    val failNext = HashMap<String, Pair<Int, String>>()
    /** Passwords as the shim would receive them (copied before the binding wipes its array). */
    val passwords = CopyOnWriteArrayList<String?>()
    /** A copy of the last password array reference handed in (to check that the binding wipes it). */
    var lastPasswordArray: ByteArray? = null
    var lastPushProvider: String? = null
    var lastPushParam: String? = null
    var lastPushPrid: String? = null
    var lastPushPridArray: ByteArray? = null
    val saved = ArrayList<SavedAccount>()
    val history = ArrayList<HistoryEntry>()
    val devices = ArrayList<AudioDevice>()
    var selected = intArrayOf(-1, -1)
    var createArgs: Map<String, Any?> = emptyMap()

    private fun fail(op: String): Int? {
        val f = failNext.remove(op) ?: return null
        lastError.set(f.second)
        return f.first
    }

    private fun ok(entry: String): Int {
        log += entry
        lastError.set("")
        return 0
    }

    private fun s(b: ByteArray?) = b?.let { String(it, Charsets.UTF_8) }

    fun emit(raw: RawEvent) {
        val e = eventSink ?: error("no engine")
        e.onEvent(
            raw.type, raw.accountId, raw.callId, raw.regState, raw.callState, raw.direction, raw.mediaState,
            raw.sipStatus, raw.srtpActive, raw.dtmfDigit, raw.remoteUri, raw.reason, raw.codec, raw.transferState,
            raw.audioState, raw.presenceId, raw.presenceState, raw.pushToken,
            raw.recordingState, raw.recordingDurationMs, raw.recordingPath,
        )
    }

    override fun abiVersion() = 1
    override fun versionString() = "fake"
    override fun statusString(status: Int) = "status $status"
    override fun lastErrorMessage(): String = lastError.get() ?: ""

    override fun engineCreate(
        userAgent: ByteArray?, logLevel: Int, udpPort: Int, tcpPort: Int, tlsPort: Int, enableTls: Boolean,
        tlsCaFile: ByteArray?, stunServer: ByteArray?, nullAudio: Boolean, tlsInsecureSkipVerify: Boolean,
        tlsTrustMode: Int, dnsServers: ByteArray?, dbPath: ByteArray?, audioSessionMode: Int,
        eventSink: NativeEventSink, logSink: NativeLogSink?, outHandle: LongArray,
    ): Int {
        fail("engineCreate")?.let { return it }
        if (liveHandles > 0) {
            lastError.set("an engine already exists in this process")
            return StatusCode.AlreadyExists.raw
        }
        createArgs = mapOf(
            "userAgent" to s(userAgent), "logLevel" to logLevel, "dns" to s(dnsServers), "db" to s(dbPath),
            "trust" to tlsTrustMode, "nullAudio" to nullAudio, "sessionMode" to audioSessionMode,
        )
        this.eventSink = eventSink
        this.logSink = logSink
        liveHandles++
        outHandle[0] = 0x1234L
        return ok("engineCreate")
    }

    override fun engineDestroy(handle: Long): Int {
        destroyCount++
        liveHandles--
        eventSink = null
        logSink = null
        return ok("engineDestroy")
    }

    override fun handleNetworkChange(handle: Long) = fail("handleNetworkChange") ?: ok("handleNetworkChange")
    override fun setDnsServers(handle: Long, dnsServers: ByteArray?) =
        fail("setDnsServers") ?: ok("setDnsServers:${s(dnsServers)}")

    override fun accountAdd(
        handle: Long, displayName: ByteArray?, username: ByteArray?, domain: ByteArray?, authUsername: ByteArray?,
        password: ByteArray?, outboundProxy: ByteArray?, transport: Int, srtp: Int, regExpirySec: Int,
        registerOnAdd: Boolean, srtpAllowInsecureSignaling: Boolean, uuid: ByteArray?,
        pushProvider: ByteArray?, pushParam: ByteArray?, pushPrid: ByteArray?, outId: IntArray,
    ): Int {
        passwords += s(password)
        lastPasswordArray = password
        lastPushProvider = s(pushProvider)
        lastPushParam = s(pushParam)
        lastPushPrid = s(pushPrid)
        lastPushPridArray = pushPrid
        fail("accountAdd")?.let { return it }
        if (s(username).isNullOrEmpty()) {
            lastError.set("username is required")
            return StatusCode.InvalidArgument.raw
        }
        outId[0] = nextAccount++
        return ok("accountAdd:${s(username)}@${s(domain)}:t$transport:uuid=${s(uuid)}")
    }

    override fun accountRemove(handle: Long, id: Int) = fail("accountRemove") ?: ok("accountRemove:$id")
    override fun accountRemoveIfIdle(handle: Long, id: Int) = fail("accountRemoveIfIdle") ?: ok("accountRemoveIfIdle:$id")
    override fun accountSetRegistered(handle: Long, id: Int, registered: Boolean) =
        fail("accountSetRegistered") ?: ok("setRegistered:$id:$registered")

    override fun callMake(handle: Long, account: Int, destination: ByteArray, outId: IntArray): Int {
        fail("callMake")?.let { return it }
        outId[0] = 9 + nextCall++
        return ok("callMake:$account:${s(destination)}")
    }
    override fun presenceSubscribe(handle: Long, account: Int, destination: ByteArray, outId: IntArray): Int {
        fail("presenceSubscribe")?.let { return it }
        outId[0] = nextPresence++
        return ok("presenceSubscribe:$account:${s(destination)}")
    }
    override fun presenceUnsubscribe(handle: Long, id: Int) = fail("presenceUnsubscribe") ?: ok("presenceUnsubscribe:$id")

    override fun callAnswer(handle: Long, call: Int) = fail("callAnswer") ?: ok("answer:$call")
    override fun callHangup(handle: Long, call: Int, sipStatus: Int) = fail("callHangup") ?: ok("hangup:$call:$sipStatus")
    override fun callSetHold(handle: Long, call: Int, hold: Boolean) = fail("callSetHold") ?: ok("hold:$call:$hold")
    override fun callSetMute(handle: Long, call: Int, mute: Boolean) = fail("callSetMute") ?: ok("mute:$call:$mute")
    override fun callSendDtmf(handle: Long, call: Int, digits: ByteArray) = fail("callSendDtmf") ?: ok("dtmf:$call:${s(digits)}")
    override fun callGetStats(handle: Long, call: Int, out: LongArray): Int {
        fail("callGetStats")?.let { return it }
        for (i in out.indices) out[i] = (i + 1).toLong()
        return ok("stats:$call")
    }
    override fun callTransfer(handle: Long, call: Int, destination: ByteArray) =
        fail("callTransfer") ?: ok("transfer:$call:${s(destination)}")
    override fun callStartRecording(handle: Long, call: Int, outputPath: ByteArray) =
        fail("callStartRecording") ?: ok("startRecording:$call:${s(outputPath)}")
    override fun callStopRecording(handle: Long, call: Int) =
        fail("callStopRecording") ?: ok("stopRecording:$call")
    override fun callGetRecordingState(handle: Long, call: Int, outState: IntArray, outDurationMs: LongArray): Int {
        fail("callGetRecordingState")?.let { return it }
        outState[0] = RecordingState.None.raw
        outDurationMs[0] = 0L
        return ok("recordingState:$call")
    }
    override fun callTransferAttended(handle: Long, call: Int, consultation: Int) =
        fail("callTransferAttended") ?: ok("transferAttended:$call:$consultation")

    override fun audioDeviceCount(handle: Long, outCount: IntArray): Int {
        outCount[0] = devices.size
        return ok("audioDeviceCount")
    }

    override fun audioDeviceGet(handle: Long, index: Int, ints: IntArray, strings: Array<ByteArray?>): Int {
        val d = devices.getOrNull(index) ?: return StatusCode.NotFound.raw
        ints[0] = d.id; ints[1] = d.inputChannels; ints[2] = d.outputChannels
        ints[3] = if (d.isDefaultInput) 1 else 0; ints[4] = if (d.isDefaultOutput) 1 else 0
        strings[0] = d.name.encodeToByteArray(); strings[1] = d.driver.encodeToByteArray()
        return 0
    }

    override fun audioSetDevices(handle: Long, captureId: Int, playbackId: Int): Int {
        selected = intArrayOf(captureId, playbackId)
        return ok("setDevices:$captureId:$playbackId")
    }

    override fun audioGetDevices(handle: Long, out: IntArray): Int {
        out[0] = selected[0]; out[1] = selected[1]
        return 0
    }

    override fun audioRefreshDevices(handle: Long) = ok("refreshDevices")
    override fun audioSessionSetActive(handle: Long, active: Boolean): Int {
        lastError.set("audio session is not app-controlled")
        return StatusCode.InvalidState.raw
    }

    override fun savedAccountPut(
        handle: Long, uuid: ByteArray, displayName: ByteArray, username: ByteArray, domain: ByteArray,
        authUsername: ByteArray, outboundProxy: ByteArray, transport: Int, srtp: Int, srtpAllowInsecureSignaling: Boolean,
        regExpirySec: Int, enabled: Boolean, sortOrder: Int, outUuid: ByteArray,
    ): Int {
        fail("savedAccountPut")?.let { return it }
        val u = s(uuid)!!.ifEmpty { "00000000-0000-4000-8000-%012d".format(saved.size + 1) }
        val row = SavedAccount(
            uuid = u, displayName = s(displayName)!!.ifEmpty { null }, username = s(username)!!, domain = s(domain)!!,
            authUsername = s(authUsername)!!.ifEmpty { null }, outboundProxy = s(outboundProxy)!!.ifEmpty { null },
            transport = Transport.fromRaw(transport), srtp = SrtpMode.fromRaw(srtp),
            srtpAllowInsecureSignaling = srtpAllowInsecureSignaling, registrationExpiry = regExpirySec,
            enabled = enabled, sortOrder = sortOrder, createdAt = 1000, updatedAt = 2000,
        )
        val i = saved.indexOfFirst { it.uuid == u }
        if (i >= 0) saved[i] = row else saved += row
        val bytes = u.encodeToByteArray()
        bytes.copyInto(outUuid)
        outUuid[bytes.size] = 0
        return ok("savedAccountPut:$u")
    }

    override fun savedAccountCount(handle: Long, outCount: IntArray): Int {
        fail("savedAccountCount")?.let { return it }
        outCount[0] = saved.size
        return 0
    }

    /** When set, the list shrinks to this size after the count was read (concurrent delete). */
    var shrinkSavedTo: Int? = null

    override fun savedAccountGet(handle: Long, index: Int, ints: IntArray, longs: LongArray, strings: Array<ByteArray?>): Int {
        shrinkSavedTo?.let { n -> while (saved.size > n) saved.removeAt(saved.size - 1) }
        val a = saved.sortedBy { it.sortOrder }.getOrNull(index) ?: return StatusCode.NotFound.raw
        ints[0] = a.transport.raw; ints[1] = a.srtp.raw; ints[2] = if (a.srtpAllowInsecureSignaling) 1 else 0
        ints[3] = a.registrationExpiry; ints[4] = if (a.enabled) 1 else 0; ints[5] = a.sortOrder
        longs[0] = a.createdAt ?: 0; longs[1] = a.updatedAt ?: 0
        strings[0] = a.uuid!!.uppercase().encodeToByteArray()
        strings[1] = (a.displayName ?: "").encodeToByteArray()
        strings[2] = a.username.encodeToByteArray()
        strings[3] = a.domain.encodeToByteArray()
        strings[4] = (a.authUsername ?: "").encodeToByteArray()
        strings[5] = (a.outboundProxy ?: "").encodeToByteArray()
        return 0
    }

    override fun savedAccountDelete(handle: Long, uuid: ByteArray): Int {
        val u = s(uuid)
        if (!saved.removeIf { it.uuid == u }) {
            lastError.set("no saved account with this uuid")
            return StatusCode.NotFound.raw
        }
        return ok("savedAccountDelete:$u")
    }

    override fun historyCount(handle: Long, outCount: IntArray): Int {
        outCount[0] = history.size
        return 0
    }

    override fun historyGet(handle: Long, offset: Int, ints: IntArray, longs: LongArray, strings: Array<ByteArray?>): Int {
        val e = history.getOrNull(offset) ?: return StatusCode.NotFound.raw
        ints[0] = e.direction.raw; ints[1] = if (e.answered) 1 else 0; ints[2] = if (e.missed) 1 else 0
        ints[3] = if (e.srtp) 1 else 0; ints[4] = e.endSipStatus
        if (ints.size > 5) ints[5] = e.recordingStatus.raw
        longs[0] = e.id; longs[1] = e.startedAt ?: 0; longs[2] = e.answeredAt ?: 0; longs[3] = e.endedAt ?: 0
        longs[4] = e.durationMs
        if (longs.size > 5) longs[5] = e.recordingDurationMs
        strings[0] = e.remoteUri.encodeToByteArray(); strings[1] = e.remoteDisplay.encodeToByteArray()
        strings[2] = (e.accountUuid ?: "").encodeToByteArray(); strings[3] = e.accountLabel.encodeToByteArray()
        strings[4] = e.endReason.encodeToByteArray(); strings[5] = e.codec.encodeToByteArray()
        if (strings.size > 6) strings[6] = e.recordingPath.encodeToByteArray()
        return 0
    }

    override fun historyList(
        handle: Long, offset: Int, capacity: Int, ints: IntArray, longs: LongArray, strings: Array<ByteArray?>,
        outCount: IntArray,
    ): Int {
        log += "historyList:$offset:$capacity"
        if (offset < 0 || capacity < 0 || capacity > HISTORY_MAX_ROWS) return StatusCode.InvalidArgument.raw
        if (offset >= history.size || capacity == 0) {
            outCount[0] = 0
            return 0
        }
        val slice = history.subList(offset, (offset + capacity).coerceAtMost(history.size))
        for ((i, e) in slice.withIndex()) {
            val i6 = i * 6
            val i7 = i * 7
            ints[i6 + 0] = e.direction.raw; ints[i6 + 1] = if (e.answered) 1 else 0; ints[i6 + 2] = if (e.missed) 1 else 0
            ints[i6 + 3] = if (e.srtp) 1 else 0; ints[i6 + 4] = e.endSipStatus; ints[i6 + 5] = e.recordingStatus.raw
            longs[i6 + 0] = e.id; longs[i6 + 1] = e.startedAt ?: 0; longs[i6 + 2] = e.answeredAt ?: 0
            longs[i6 + 3] = e.endedAt ?: 0; longs[i6 + 4] = e.durationMs; longs[i6 + 5] = e.recordingDurationMs
            strings[i7 + 0] = e.remoteUri.encodeToByteArray(); strings[i7 + 1] = e.remoteDisplay.encodeToByteArray()
            strings[i7 + 2] = (e.accountUuid ?: "").encodeToByteArray(); strings[i7 + 3] = e.accountLabel.encodeToByteArray()
            strings[i7 + 4] = e.endReason.encodeToByteArray(); strings[i7 + 5] = e.codec.encodeToByteArray()
            strings[i7 + 6] = e.recordingPath.encodeToByteArray()
        }
        outCount[0] = slice.size
        return 0
    }

    override fun historyDelete(handle: Long, id: Long): Int {
        if (!history.removeIf { it.id == id }) return StatusCode.NotFound.raw
        return ok("historyDelete:$id")
    }

    override fun historyClear(handle: Long): Int {
        history.clear()
        return ok("historyClear")
    }
}

internal fun raw(
    type: Int, account: Int = 0, call: Int = 0, reg: Int = 0, callState: Int = 0, direction: Int = 0, media: Int = 0,
    sip: Int = 0, srtp: Int = 0, dtmf: Int = 0, uri: String? = null, reason: String? = null, codec: String? = null,
    transfer: Int = 0, audio: Int = 0, presence: Int = 0, presenceState: Int = 0, pushToken: String? = null,
) = RawEvent(
    type, account, call, reg, callState, direction, media, sip, srtp, dtmf,
    uri?.encodeToByteArray(), reason?.encodeToByteArray(), codec?.encodeToByteArray(), transfer, audio, presence, presenceState,
    pushToken?.encodeToByteArray(),
)
