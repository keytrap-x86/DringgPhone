package org.dringg.app.core.engine

import org.dringg.app.core.i18n.L10n
import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.AudioDevice
import org.dringg.app.core.domain.AudioDeviceSelection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallStatistics
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.ErrorKind
import org.dringg.app.core.domain.HistoryEntry
import org.dringg.app.core.domain.PersistenceStatus
import org.dringg.app.core.domain.SavedAccount
import org.dringg.app.core.domain.TlsStatus
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.domain.PresenceId

/** Maximum number of live calls the core accepts (`DG_MAX_CALLS`). */
const val MAX_CALLS = 4

/**
 * What the app needs from the phone engine. `NativeEngine` (app module) implements it over the Kotlin binding; tests and
 * the debug demo mode use [FakeEngine].
 *
 * Events are PUSHED: the implementation forwards every core event to `Store.applyEvent` (on any thread). All methods
 * block briefly on the core's engine thread, so the app calls them off its UI thread (the store's intent queue).
 * Failures are thrown as [EngineException].
 */
interface EngineClient {
    /** `password` is forwarded to the engine only; it is never retained. */
    fun addAccount(config: AccountConfiguration, password: String?): AccountId
    fun removeAccount(id: AccountId)
    fun removeAccountIfIdle(id: AccountId)
    /** Nonblocking configuration observation for this native account lifetime, never inferred from saved routes. */
    fun isGatewayRoutedAccount(id: AccountId): Boolean = false
    fun accountIdentity(id: AccountId): NativeAccountIdentity? = null
    fun setRegistered(id: AccountId, registered: Boolean)
    fun subscribePresence(account: AccountId, destination: String): PresenceId
    fun unsubscribePresence(id: PresenceId)
    fun makeCall(account: AccountId, destination: String): CallId
    fun answer(call: CallId)
    fun hangUp(call: CallId)
    fun setHold(call: CallId, hold: Boolean)
    fun setMute(call: CallId, mute: Boolean)
    fun sendDtmf(call: CallId, digits: String)
    /** Blind transfer (REFER). Progress arrives as `Event.CallTransfer`. */
    fun transfer(call: CallId, destination: String)
    /** Attended transfer (RFC 3891 REFER with Replaces). Progress arrives as `Event.CallTransfer`. */
    fun transferAttended(call: CallId, consultation: CallId)
    /** The network changed (or the device woke): the core re-registers and re-INVITEs live calls. */
    fun handleNetworkChange()
    /** Replaces the engine's explicit DNS servers at runtime (1..4 IP literals). */
    fun setDnsServers(servers: List<String>)
    fun statistics(call: CallId): CallStatistics

    // Persistence. All throw InvalidState when `persistenceStatus` is not Enabled.
    fun saveAccount(account: SavedAccount): Uuid
    fun savedAccounts(): List<SavedAccount>
    fun deleteSavedAccount(uuid: Uuid)
    fun history(offset: Int, limit: Int): List<HistoryEntry>
    fun historyCount(): Int
    fun deleteHistoryEntry(id: Long)
    fun clearHistory()
    val persistenceStatus: PersistenceStatus
    val tlsStatus: TlsStatus

    fun audioDevices(): List<AudioDevice>
    fun selectedAudioDevices(): Pair<AudioDeviceSelection, AudioDeviceSelection>
    fun setAudioDevices(capture: AudioDeviceSelection, playback: AudioDeviceSelection)
    fun refreshAudioDevices()

    /** Blocks about a second. Never call on the UI thread. */
    fun shutdown()
}

/** Stand-in used when the engine could not be created: every operation fails with a clear message. */
object NoEngine : EngineClient {
    private fun err(): Nothing = throw EngineException.of(ErrorKind.InvalidState, L10n.s.engineNotRunning)
    override fun addAccount(config: AccountConfiguration, password: String?): AccountId = err()
    override fun removeAccount(id: AccountId) = err()
    override fun removeAccountIfIdle(id: AccountId) = err()
    override fun setRegistered(id: AccountId, registered: Boolean) = err()
    override fun subscribePresence(account: AccountId, destination: String): PresenceId = err()
    override fun unsubscribePresence(id: PresenceId) = err()
    override fun makeCall(account: AccountId, destination: String): CallId = err()
    override fun answer(call: CallId) = err()
    override fun hangUp(call: CallId) = err()
    override fun setHold(call: CallId, hold: Boolean) = err()
    override fun setMute(call: CallId, mute: Boolean) = err()
    override fun sendDtmf(call: CallId, digits: String) = err()
    override fun transfer(call: CallId, destination: String) = err()
    override fun transferAttended(call: CallId, consultation: CallId) = err()
    override fun handleNetworkChange() = err()
    override fun setDnsServers(servers: List<String>) = err()
    override fun statistics(call: CallId): CallStatistics = err()
    override fun saveAccount(account: SavedAccount): Uuid = err()
    override fun savedAccounts(): List<SavedAccount> = err()
    override fun deleteSavedAccount(uuid: Uuid) = err()
    override fun history(offset: Int, limit: Int): List<HistoryEntry> = err()
    override fun historyCount(): Int = err()
    override fun deleteHistoryEntry(id: Long) = err()
    override fun clearHistory() = err()
    override val persistenceStatus: PersistenceStatus get() = PersistenceStatus.Unknown
    override val tlsStatus: TlsStatus get() = TlsStatus.Unknown
    override fun audioDevices(): List<AudioDevice> = err()
    override fun selectedAudioDevices(): Pair<AudioDeviceSelection, AudioDeviceSelection> = err()
    override fun setAudioDevices(capture: AudioDeviceSelection, playback: AudioDeviceSelection) = err()
    override fun refreshAudioDevices() = err()
    override fun shutdown() {}
}
