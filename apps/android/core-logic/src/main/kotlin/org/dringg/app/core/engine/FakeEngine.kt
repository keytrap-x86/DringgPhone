package org.dringg.app.core.engine

import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.AudioDevice
import org.dringg.app.core.domain.AudioDeviceSelection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallStatistics
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.ErrorKind
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.HistoryEntry
import org.dringg.app.core.domain.PersistenceStatus
import org.dringg.app.core.domain.SavedAccount
import org.dringg.app.core.domain.TlsStatus
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.domain.PresenceId

/**
 * Records every call and returns scripted results. Account ids start at 1, call ids at 10 (so they differ in logs).
 * Used by the unit tests and, wrapped with scripted events, by the app's debug-only demo mode. Thread-safe.
 */
open class FakeEngine : EngineClient {
    private val lock = Any()

    /** Operation log, e.g. "makeCall:1:600", "answer:2", "hold:1:false", "dtmf:10:5", "transfer:10:602". */
    private val calls = ArrayList<String>()
    /** Persistence/audio operations, e.g. "history:0:50", "deleteHistoryEntry:2", "clearHistory". */
    private val dbCalls = ArrayList<String>()
    private var nextAccount = 1
    private var nextCall = 1
    private var nextPresence = 1
    /** Tests may inject a NOTIFY before subscribe returns, as the native engine is allowed to do. */
    var presenceBeforeReturn: org.dringg.app.core.domain.ContactAvailability? = null
    private var failAll: EngineException? = null
    private val failOps = HashMap<String, EngineException>()
    private val failCounts = HashMap<String, Pair<EngineException, Int>>()
    private var eventsBeforeReturn: List<Event> = emptyList()
    private var sink: ((Event) -> Unit)? = null
    private val passwords = ArrayList<String?>()
    private val added = ArrayList<AccountConfiguration>()
    private val saved = ArrayList<SavedAccount>()
    private val historyRows = ArrayList<HistoryEntry>()
    private var devices: List<AudioDevice> = emptyList()
    private var devicesAfterRefresh: List<AudioDevice>? = null
    private var selected: Pair<AudioDeviceSelection, AudioDeviceSelection>? = null
    private var persistence: PersistenceStatus? = null
    private var tls: TlsStatus? = null
    private var shutdownCalls = 0
    private val gatewayAccounts = java.util.concurrent.ConcurrentHashMap.newKeySet<AccountId>()
    var gatewayRouteOnAdd: ((AccountConfiguration) -> Boolean)? = null
    var gatewayIdentityOnAdd: ((AccountConfiguration) -> AppliedGatewayIdentity?)? = null
    private val identities = java.util.concurrent.ConcurrentHashMap<AccountId, NativeAccountIdentity>()
    fun reuseNextAccountId(id: AccountId) = synchronized(lock) { nextAccount = id.raw }
    fun markGatewayIdentity(id: AccountId, gateway: AppliedGatewayIdentity) { identities.computeIfPresent(id) { _, identity -> identity.copy(gateway = gateway) } }
    override fun accountIdentity(id: AccountId) = identities[id]
    fun markGatewayRouted(id: AccountId, value: Boolean) { if (value) gatewayAccounts += id else gatewayAccounts -= id }
    override fun isGatewayRoutedAccount(id: AccountId): Boolean = id in gatewayAccounts

    /** Every engine operation fails with `e` until cleared with null. */
    fun failWith(e: EngineException?) = synchronized(lock) { failAll = e }

    /** The named operation (the method name as logged, e.g. "makeCall", "saveAccount") fails with `e`. */
    fun failOp(op: String, e: EngineException?) = synchronized(lock) { if (e == null) failOps.remove(op) else failOps[op] = e }

    /** The next `count` calls of the named operation fail with `e`. */
    fun failNext(op: String, e: EngineException, count: Int) = synchronized(lock) { failCounts[op] = e to count }

    /** Where the fake delivers events (the store's `applyEvent`). */
    fun setEventSink(sink: (Event) -> Unit) = synchronized(lock) { this.sink = sink }

    /** Events delivered (through the sink) BEFORE `makeCall` returns, as the core may do. */
    fun setEventsBeforeMakeCallReturns(events: List<Event>) = synchronized(lock) { eventsBeforeReturn = events }

    /** Delivers an event through the sink, as the core's event thread would. */
    fun emit(event: Event) {
        val s = synchronized(lock) { sink }
        s?.invoke(event)
    }

    fun calls(): List<String> = synchronized(lock) { calls.toList() }
    fun dbCalls(): List<String> = synchronized(lock) { dbCalls.toList() }
    fun passwords(): List<String?> = synchronized(lock) { passwords.toList() }
    fun addedConfigs(): List<AccountConfiguration> = synchronized(lock) { added.toList() }
    fun saved(): List<SavedAccount> = synchronized(lock) { saved.toList() }
    fun seedSaved(rows: List<SavedAccount>) = synchronized(lock) { saved.clear(); saved += rows }
    fun setHistory(rows: List<HistoryEntry>) = synchronized(lock) { historyRows.clear(); historyRows += rows }
    fun setDevices(list: List<AudioDevice>) = synchronized(lock) { devices = list }
    fun setDevicesAfterRefresh(list: List<AudioDevice>) = synchronized(lock) { devicesAfterRefresh = list }
    fun setSelected(capture: AudioDeviceSelection, playback: AudioDeviceSelection) = synchronized(lock) { selected = capture to playback }
    fun setPersistence(p: PersistenceStatus) = synchronized(lock) { persistence = p }
    fun setTls(t: TlsStatus) = synchronized(lock) { tls = t }
    val shutdownCount: Int get() = synchronized(lock) { shutdownCalls }

    protected fun check(op: String) = synchronized(lock) {
        failCounts[op]?.let { (e, n) ->
            if (n > 0) {
                failCounts[op] = e to (n - 1)
                throw e
            }
        }
        failOps[op]?.let { throw it }
        failAll?.let { throw it }
    }

    private fun log(entry: String) = synchronized(lock) { calls += entry }
    private fun logDb(entry: String) = synchronized(lock) { dbCalls += entry }

    private fun persistenceEnabled() {
        if (!persistenceStatus.isEnabled) throw EngineException.of(ErrorKind.InvalidState, "persistence is not enabled")
    }

    override fun addAccount(config: AccountConfiguration, password: String?): AccountId {
        check("addAccount")
        return synchronized(lock) {
            val id = nextAccount++
            calls += "addAccount:${config.username}@${config.domain}"
            passwords += password
            added += config
            if (gatewayRouteOnAdd?.invoke(config) == true) gatewayAccounts += AccountId(id)
            identities[AccountId(id)] = NativeAccountIdentity(NativeAccountInstances.nextId(), gatewayIdentityOnAdd?.invoke(config))
            AccountId(id)
        }
    }

    override fun removeAccount(id: AccountId) { check("removeAccount"); identities.remove(id); gatewayAccounts -= id; log("removeAccount:${id.raw}") }
    override fun removeAccountIfIdle(id: AccountId) { check("removeAccountIfIdle"); identities.remove(id); gatewayAccounts -= id; log("removeAccountIfIdle:${id.raw}") }
    override fun setRegistered(id: AccountId, registered: Boolean) { check("setRegistered"); log("setRegistered:${id.raw}:$registered") }

    override fun makeCall(account: AccountId, destination: String): CallId {
        check("makeCall")
        val (id, s, events) = synchronized(lock) {
            val id = nextCall + 9 // call ids start at 10 so they differ from account ids in logs
            nextCall++
            calls += "makeCall:${account.raw}:$destination"
            val ev = eventsBeforeReturn
            eventsBeforeReturn = emptyList()
            Triple(id, sink, ev)
        }
        if (s != null) events.forEach(s)
        return CallId(id)
    }

    override fun subscribePresence(account: AccountId, destination: String): PresenceId {
        check("subscribePresence")
        val id = synchronized(lock) { calls += "subscribePresence:${account.raw}:$destination"; PresenceId(nextPresence++) }
        presenceBeforeReturn?.let { emit(Event.PresenceChanged(id, account, it, destination, 200, "")) }
        return id
    }
    override fun unsubscribePresence(id: PresenceId) {
        check("unsubscribePresence")
        synchronized(lock) { calls += "unsubscribePresence:${id.raw}" }
    }

    override fun answer(call: CallId) { check("answer"); log("answer:${call.raw}") }
    override fun hangUp(call: CallId) { check("hangUp"); log("hangUp:${call.raw}") }
    override fun setHold(call: CallId, hold: Boolean) { check("setHold"); log("hold:${call.raw}:$hold") }
    override fun setMute(call: CallId, mute: Boolean) { check("setMute"); log("mute:${call.raw}:$mute") }
    override fun sendDtmf(call: CallId, digits: String) { check("sendDtmf"); log("dtmf:${call.raw}:$digits") }
    override fun transfer(call: CallId, destination: String) { check("transfer"); log("transfer:${call.raw}:$destination") }
    override fun transferAttended(call: CallId, consultation: CallId) {
        check("transferAttended")
        log("transferAttended:${call.raw}:${consultation.raw}")
    }
    override fun handleNetworkChange() { check("handleNetworkChange"); log("handleNetworkChange") }
    override fun setDnsServers(servers: List<String>) { check("setDnsServers"); log("setDnsServers:${servers.joinToString(",")}") }
    override fun statistics(call: CallId): CallStatistics { check("statistics"); return CallStatistics() }

    override fun saveAccount(account: SavedAccount): Uuid {
        check("saveAccount")
        persistenceEnabled()
        return synchronized(lock) {
            val uuid = account.uuid ?: Uuid.of(0x1000L + saved.size)
            dbCalls += "saveAccount:$uuid"
            val row = account.copy(uuid = uuid)
            val i = saved.indexOfFirst { it.uuid == uuid }
            if (i >= 0) saved[i] = row else saved += row
            uuid
        }
    }

    override fun savedAccounts(): List<SavedAccount> {
        check("savedAccounts")
        persistenceEnabled()
        logDb("savedAccounts")
        return synchronized(lock) { saved.sortedBy { it.sortOrder } } // stable: ties keep creation order
    }

    override fun deleteSavedAccount(uuid: Uuid) {
        check("deleteSavedAccount")
        persistenceEnabled()
        logDb("deleteSavedAccount:$uuid")
        synchronized(lock) {
            if (!saved.removeIf { it.uuid == uuid }) throw EngineException.fromStatus(3, "no such account")
        }
    }

    override fun history(offset: Int, limit: Int): List<HistoryEntry> {
        check("history")
        persistenceEnabled()
        logDb("history:$offset:$limit")
        return synchronized(lock) { historyRows.drop(offset).take(limit) }
    }

    override fun historyCount(): Int {
        check("historyCount")
        persistenceEnabled()
        return synchronized(lock) { historyRows.size }
    }

    override fun deleteHistoryEntry(id: Long) {
        check("deleteHistoryEntry")
        persistenceEnabled()
        logDb("deleteHistoryEntry:$id")
        synchronized(lock) {
            if (!historyRows.removeIf { it.id == id }) throw EngineException.fromStatus(3, "no such history entry")
        }
    }

    override fun clearHistory() {
        check("clearHistory")
        persistenceEnabled()
        logDb("clearHistory")
        synchronized(lock) { historyRows.clear() }
    }

    override val persistenceStatus: PersistenceStatus
        get() = synchronized(lock) { persistence ?: PersistenceStatus.Enabled("/fake/dringg.sqlite") }

    override val tlsStatus: TlsStatus get() = synchronized(lock) { tls ?: TlsStatus.Available }

    override fun audioDevices(): List<AudioDevice> { check("audioDevices"); return synchronized(lock) { devices } }

    override fun selectedAudioDevices(): Pair<AudioDeviceSelection, AudioDeviceSelection> {
        check("selectedAudioDevices")
        return synchronized(lock) { selected ?: (AudioDeviceSelection.SystemDefault to AudioDeviceSelection.SystemDefault) }
    }

    override fun setAudioDevices(capture: AudioDeviceSelection, playback: AudioDeviceSelection) {
        check("setAudioDevices")
        fun fmt(s: AudioDeviceSelection) = when (s) { AudioDeviceSelection.SystemDefault -> "default"; is AudioDeviceSelection.Device -> s.id.toString() }
        logDb("setAudioDevices:${fmt(capture)}:${fmt(playback)}")
        synchronized(lock) { selected = capture to playback }
    }

    override fun refreshAudioDevices() {
        check("refreshAudioDevices")
        logDb("refreshAudioDevices")
        synchronized(lock) {
            val newList = devicesAfterRefresh ?: return
            devicesAfterRefresh = null
            val oldList = devices
            devices = newList
            fun remap(sel: AudioDeviceSelection): AudioDeviceSelection = when (sel) {
                AudioDeviceSelection.SystemDefault -> sel
                is AudioDeviceSelection.Device -> oldList.find { it.id == sel.id }
                    ?.let { o -> newList.find { it.name == o.name && it.driver == o.driver } }
                    ?.let { AudioDeviceSelection.Device(it.id) } ?: AudioDeviceSelection.SystemDefault
            }
            selected = selected?.let { (c, p) -> remap(c) to remap(p) }
        }
    }

    override fun shutdown() = synchronized(lock) { identities.clear(); gatewayAccounts.clear(); shutdownCalls++; Unit }
}
