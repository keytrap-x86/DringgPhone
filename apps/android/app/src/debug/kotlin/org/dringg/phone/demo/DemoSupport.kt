package org.dringg.phone.demo

import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.AudioState
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.HistoryEntry
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.domain.PersistenceStatus
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.TlsStatus
import org.dringg.app.core.domain.TransferState
import org.dringg.app.core.engine.EngineClient
import org.dringg.app.core.engine.FakeEngine
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

/**
 * DEBUG BUILDS ONLY (src/debug): the scripted demo engine, so the UI can be exercised without the native library
 * (`-Pdringg.demo=true`). Nothing here talks to a network. Release builds get the stub in src/release.
 */
object DemoSupport {
    const val AVAILABLE = true

    fun createEngine(onEvent: (Event) -> Unit): EngineClient = DemoEngine().also { it.setEventSink(onEvent) }

    /** Diagnostics button in demo mode: a ringing incoming call. */
    fun simulateIncomingCall(engine: EngineClient) {
        (engine as? DemoEngine)?.simulateIncoming()
    }
}

/**
 * [FakeEngine] that answers like a cooperative server: accounts register after a short delay, calls ring and connect,
 * hang-ups produce history rows. Special destinations / domains: "busy" (486), domains containing "timeout" (no answer
 * from the server), "reject" (403).
 */
class DemoEngine : FakeEngine() {
    private val timer = Executors.newSingleThreadScheduledExecutor { r -> Thread(r, "dringg-demo").apply { isDaemon = true } }
    private val lock = Any()
    private data class DemoCall(val account: AccountId, val direction: CallDirection, val uri: String, val started: Long, var answeredAt: Long = 0)
    private val calls = HashMap<Int, DemoCall>()
    private val rows = ArrayList<HistoryEntry>()
    private var nextIncoming = 100
    private var nextRow = 1L
    private var firstAccount: AccountId? = null
    private val domains = HashMap<Int, String>()

    init {
        setPersistence(PersistenceStatus.Enabled("demo (in memory)"))
        setTls(TlsStatus.Unavailable("this version cannot verify server certificates on Android yet (no CA bundle is configured)."))
    }

    private fun later(ms: Long, block: () -> Unit) {
        timer.schedule({ runCatching(block) }, ms, TimeUnit.MILLISECONDS)
    }

    private fun register(id: AccountId) {
        val domain = synchronized(lock) { domains[id.raw] ?: "" }
        emit(Event.Registration(id, RegistrationState.InProgress, 0, ""))
        later(700) {
            when {
                "timeout" in domain -> emit(
                    Event.Registration(id, RegistrationState.Failed, 408, "no answer from the server (nothing received over IPv4; 408 Request Timeout)"),
                )
                "reject" in domain -> emit(Event.Registration(id, RegistrationState.Failed, 403, "Forbidden"))
                else -> emit(Event.Registration(id, RegistrationState.Registered, 200, "OK"))
            }
        }
    }

    override fun addAccount(config: AccountConfiguration, password: String?): AccountId {
        val id = super.addAccount(config, password)
        synchronized(lock) {
            domains[id.raw] = config.domain
            if (firstAccount == null) firstAccount = id
        }
        if (config.registerOnAdd) later(50) { register(id) }
        return id
    }

    override fun setRegistered(id: AccountId, registered: Boolean) {
        super.setRegistered(id, registered)
        if (registered) later(50) { register(id) } else later(50) { emit(Event.Registration(id, RegistrationState.Unregistered, 0, "")) }
    }

    private fun connect(call: CallId) {
        val c = synchronized(lock) { calls[call.raw] } ?: return
        emit(Event.CallStateChanged(call, c.account, CallState.Connecting, c.direction, c.uri, 200, "OK"))
        emit(Event.AudioStateChanged(AudioState.Opening, ""))
        later(300) {
            synchronized(lock) { calls[call.raw]?.answeredAt = System.currentTimeMillis() }
            emit(Event.CallMedia(call, MediaState.Active, false, "opus/48000"))
            emit(Event.CallStateChanged(call, c.account, CallState.Active, c.direction, c.uri, 200, "OK"))
            emit(Event.AudioStateChanged(AudioState.Open, ""))
        }
    }

    private fun end(call: CallId, status: Int, reason: String) {
        val c = synchronized(lock) { calls.remove(call.raw) } ?: return
        emit(Event.CallStateChanged(call, c.account, CallState.Ended, c.direction, c.uri, status, reason))
        val now = System.currentTimeMillis()
        val answered = c.answeredAt > 0
        synchronized(lock) {
            HistoryEntry(
                id = nextRow++, direction = c.direction, answered = answered,
                missed = c.direction == CallDirection.Incoming && !answered && status !in listOf(480, 486, 600, 603),
                srtp = false, endSipStatus = status, startedAt = Timestamp(c.started),
                answeredAt = if (answered) Timestamp(c.answeredAt) else null, endedAt = Timestamp(now),
                durationSecs = if (answered) (now - c.answeredAt) / 1000.0 else 0.0, remoteUri = c.uri.substringAfter('<').substringBefore('>'),
                remoteDisplay = c.uri.substringBefore('<').trim().trim('"'), accountUuid = null, accountLabel = "demo@demo.invalid",
                endReason = reason, codec = if (answered) "opus/48000" else "",
            ).also { rows.add(0, it); setHistory(rows.toList()) }
        }
        if (synchronized(lock) { calls.isEmpty() }) later(200) { emit(Event.AudioStateChanged(AudioState.Closed, "")) }
        emit(Event.HistoryChanged)
    }

    override fun makeCall(account: AccountId, destination: String): CallId {
        val id = super.makeCall(account, destination)
        val uri = if (destination.startsWith("sip:")) destination else "sip:$destination@demo.invalid"
        synchronized(lock) { calls[id.raw] = DemoCall(account, CallDirection.Outgoing, uri, System.currentTimeMillis()) }
        later(30) { emit(Event.CallStateChanged(id, account, CallState.Dialing, CallDirection.Outgoing, uri, 0, "")) }
        later(400) { emit(Event.CallStateChanged(id, account, CallState.Ringing, CallDirection.Outgoing, uri, 180, "Ringing")) }
        if ("busy" in destination) later(1500) { end(id, 486, "Busy Here") } else later(2000) { connect(id) }
        return id
    }

    override fun answer(call: CallId) {
        super.answer(call)
        later(50) { connect(call) }
    }

    override fun hangUp(call: CallId) {
        super.hangUp(call)
        val ringing = synchronized(lock) { calls[call.raw]?.let { it.direction == CallDirection.Incoming && it.answeredAt == 0L } } ?: false
        later(50) { if (ringing) end(call, 603, "Decline") else end(call, 200, "Normal call clearing") }
    }

    override fun setHold(call: CallId, hold: Boolean) {
        super.setHold(call, hold)
        later(150) { emit(Event.CallMedia(call, if (hold) MediaState.LocalHold else MediaState.Active, false, "opus/48000")) }
    }

    override fun transfer(call: CallId, destination: String) {
        super.transfer(call, destination)
        val acc = synchronized(lock) { calls[call.raw]?.account } ?: return
        later(100) { emit(Event.CallTransfer(acc, call, TransferState.Requested, 0, "")) }
        later(500) { emit(Event.CallTransfer(acc, call, TransferState.Accepted, 202, "Accepted")) }
        later(1000) { emit(Event.CallTransfer(acc, call, TransferState.Progress, 180, "Ringing")) }
        later(2000) {
            emit(Event.CallTransfer(acc, call, TransferState.Succeeded, 200, "OK"))
            end(call, 200, "Normal call clearing")
        }
    }

    fun simulateIncoming() {
        val (id, acc) = synchronized(lock) {
            val a = firstAccount ?: AccountId(1)
            val id = nextIncoming++
            calls[id] = DemoCall(a, CallDirection.Incoming, "\"Demo Caller\" <sip:2001@demo.invalid>", System.currentTimeMillis())
            id to a
        }
        emit(Event.CallStateChanged(CallId(id), acc, CallState.Incoming, CallDirection.Incoming, "\"Demo Caller\" <sip:2001@demo.invalid>", 0, ""))
        // The caller gives up after 30 s if nobody answers (a missed call).
        later(30_000) { if (synchronized(lock) { calls[id]?.answeredAt == 0L }) end(CallId(id), 487, "Request Terminated") }
    }

    override fun shutdown() {
        super.shutdown()
        timer.shutdownNow()
    }
}
