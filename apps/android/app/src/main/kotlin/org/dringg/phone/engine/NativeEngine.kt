package org.dringg.phone.engine

import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.AudioDevice
import org.dringg.app.core.domain.AudioDeviceSelection
import org.dringg.app.core.domain.AudioState
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.CallStatistics
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.HistoryEntry
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.domain.PersistenceStatus
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.SavedAccount
import org.dringg.app.core.domain.SrtpMode
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.TlsStatus
import org.dringg.app.core.domain.TransferState
import org.dringg.app.core.domain.Transport
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.engine.EngineClient
import org.dringg.app.core.engine.NoEngine
import org.dringg.app.core.presentation.LogSeverity
import org.dringg.binding.DringgEngine
import org.dringg.binding.DringgException
import org.dringg.binding.EngineConfiguration
import org.dringg.binding.LogLevel
import org.dringg.binding.StatusCode
import org.dringg.binding.TlsTrustMode
import org.dringg.binding.Event as BEvent
import org.dringg.binding.AccountConfiguration as BAccountConfiguration
import org.dringg.binding.SavedAccount as BSavedAccount
import org.dringg.binding.AudioDeviceSelection as BSelection

/**
 * [EngineClient] over the Kotlin binding ([DringgEngine]). Maps the binding's types to the app's domain types (the two
 * are separate on purpose, as in the desktop app: core-logic has no Android dependency) and forwards every core event,
 * synchronously and in order, to `onEvent` (the store's `applyEvent`).
 */
class NativeEngine private constructor(
    private val engine: DringgEngine,
    override val persistenceStatus: PersistenceStatus,
    override val tlsStatus: TlsStatus,
) : EngineClient {

    private inline fun <T> mapped(block: () -> T): T = try {
        block()
    } catch (e: DringgException) {
        throw EngineException.fromStatus(e.status, e.message ?: "")
    }

    override fun addAccount(config: AccountConfiguration, password: String?): AccountId = mapped {
        AccountId(
            engine.addAccount(
                BAccountConfiguration(
                    username = config.username,
                    domain = config.domain,
                    displayName = config.displayName,
                    authUsername = config.authUsername,
                    password = password,
                    outboundProxy = config.outboundProxy,
                    transport = org.dringg.binding.Transport.fromRaw(config.transport.raw),
                    srtp = org.dringg.binding.SrtpMode.fromRaw(config.srtp.raw),
                    registrationExpirySeconds = config.registrationExpirySeconds,
                    registerOnAdd = config.registerOnAdd,
                    srtpAllowInsecureSignaling = config.srtpAllowInsecureSignaling,
                    uuid = config.uuid?.toString(),
                ),
            ).raw,
        )
    }

    override fun removeAccount(id: AccountId) = mapped { engine.removeAccount(org.dringg.binding.AccountId(id.raw)) }
    override fun setRegistered(id: AccountId, registered: Boolean) =
        mapped { engine.setRegistered(registered, org.dringg.binding.AccountId(id.raw)) }
    override fun makeCall(account: AccountId, destination: String): CallId =
        mapped { CallId(engine.makeCall(org.dringg.binding.AccountId(account.raw), destination).raw) }
    override fun answer(call: CallId) = mapped { engine.answer(org.dringg.binding.CallId(call.raw)) }
    override fun hangUp(call: CallId) = mapped { engine.hangUp(org.dringg.binding.CallId(call.raw)) }
    override fun setHold(call: CallId, hold: Boolean) = mapped { engine.setHold(hold, org.dringg.binding.CallId(call.raw)) }
    override fun setMute(call: CallId, mute: Boolean) = mapped { engine.setMute(mute, org.dringg.binding.CallId(call.raw)) }
    override fun sendDtmf(call: CallId, digits: String) = mapped { engine.sendDtmf(digits, org.dringg.binding.CallId(call.raw)) }
    override fun transfer(call: CallId, destination: String) =
        mapped { engine.transfer(org.dringg.binding.CallId(call.raw), destination) }
    override fun handleNetworkChange() = mapped { engine.handleNetworkChange() }

    override fun statistics(call: CallId): CallStatistics = mapped {
        val s = engine.statistics(org.dringg.binding.CallId(call.raw))
        CallStatistics(s.durationMs, s.rxPackets, s.txPackets, s.rxLost, s.rxJitterMicroseconds, s.rttMicroseconds)
    }

    override fun saveAccount(account: SavedAccount): Uuid = mapped {
        val u = engine.saveAccount(
            BSavedAccount(
                uuid = account.uuid?.toString(),
                displayName = account.displayName,
                username = account.username,
                domain = account.domain,
                authUsername = account.authUsername,
                outboundProxy = account.outboundProxy,
                transport = org.dringg.binding.Transport.fromRaw(account.transport.raw),
                srtp = org.dringg.binding.SrtpMode.fromRaw(account.srtp.raw),
                srtpAllowInsecureSignaling = account.srtpAllowInsecureSignaling,
                registrationExpiry = account.registrationExpiry,
                enabled = account.enabled,
                sortOrder = account.sortOrder,
            ),
        )
        Uuid.parse(u) ?: throw EngineException.fromStatus(StatusCode.Internal.raw, "core returned a malformed uuid")
    }

    override fun savedAccounts(): List<SavedAccount> = mapped {
        engine.savedAccounts().map { a ->
            SavedAccount(
                username = a.username,
                domain = a.domain,
                uuid = a.uuid?.let(Uuid::parse),
                displayName = a.displayName,
                authUsername = a.authUsername,
                outboundProxy = a.outboundProxy,
                transport = Transport.fromRaw(a.transport.raw),
                srtp = SrtpMode.fromRaw(a.srtp.raw),
                srtpAllowInsecureSignaling = a.srtpAllowInsecureSignaling,
                registrationExpiry = a.registrationExpiry,
                enabled = a.enabled,
                sortOrder = a.sortOrder,
                createdAt = a.createdAt?.let(::Timestamp),
                updatedAt = a.updatedAt?.let(::Timestamp),
            )
        }
    }

    override fun deleteSavedAccount(uuid: Uuid) = mapped { engine.deleteSavedAccount(uuid.toString()) }

    override fun history(offset: Int, limit: Int): List<HistoryEntry> = mapped {
        engine.history(offset, limit).map { h ->
            HistoryEntry(
                id = h.id,
                direction = CallDirection.fromRaw(h.direction.raw),
                answered = h.answered,
                missed = h.missed,
                srtp = h.srtp,
                endSipStatus = h.endSipStatus,
                startedAt = h.startedAt?.let(::Timestamp),
                answeredAt = h.answeredAt?.let(::Timestamp),
                endedAt = h.endedAt?.let(::Timestamp),
                durationSecs = h.durationMs / 1000.0,
                remoteUri = h.remoteUri,
                remoteDisplay = h.remoteDisplay,
                accountUuid = h.accountUuid?.let(Uuid::parse),
                accountLabel = h.accountLabel,
                endReason = h.endReason,
                codec = h.codec,
            )
        }
    }

    override fun historyCount(): Int = mapped { engine.historyCount() }
    override fun deleteHistoryEntry(id: Long) = mapped { engine.deleteHistoryEntry(id) }
    override fun clearHistory() = mapped { engine.clearHistory() }

    override fun audioDevices(): List<AudioDevice> = mapped {
        engine.audioDevices().map { AudioDevice(it.id, it.name, it.driver, it.inputChannels, it.outputChannels, it.isDefaultInput, it.isDefaultOutput) }
    }

    override fun selectedAudioDevices(): Pair<AudioDeviceSelection, AudioDeviceSelection> = mapped {
        val (c, p) = engine.selectedAudioDevices()
        toApp(c) to toApp(p)
    }

    override fun setAudioDevices(capture: AudioDeviceSelection, playback: AudioDeviceSelection) =
        mapped { engine.setAudioDevices(toBinding(capture), toBinding(playback)) }

    override fun refreshAudioDevices() = mapped { engine.refreshAudioDevices() }

    override fun shutdown() = engine.close()

    private fun toApp(s: BSelection) = when (s) {
        BSelection.SystemDefault -> AudioDeviceSelection.SystemDefault
        is BSelection.Device -> AudioDeviceSelection.Device(s.id)
    }

    private fun toBinding(s: AudioDeviceSelection) = when (s) {
        AudioDeviceSelection.SystemDefault -> BSelection.SystemDefault
        is AudioDeviceSelection.Device -> BSelection.Device(s.id)
    }

    companion object {
        /**
         * Why TLS is off on Android in this version. The core has no Android system trust store (dringg.h,
         * DG_TLS_TRUST_SYSTEM: "Windows, Android, iOS: not implemented") and the app ships no CA bundle yet; certificate
         * verification is never switched off instead.
         */
        const val TLS_UNAVAILABLE_REASON =
            "this version cannot verify server certificates on Android yet (no CA bundle is configured)."

        val isNativeAvailable: Boolean get() = DringgEngine.isNativeAvailable
        val nativeLoadError: String? get() = DringgEngine.nativeLoadError
        val coreVersion: String get() = runCatching { DringgEngine.versionString }.getOrDefault("")

        /**
         * Creates the engine with the database at `databasePath`. A database the core refuses (corrupt, newer schema,
         * in use) is left untouched and the engine runs without persistence (history off; the reason is shown).
         */
        fun create(
            databasePath: String,
            dnsServers: List<String>,
            logLevel: LogLevel,
            userAgent: String,
            onEvent: (Event) -> Unit,
            onLog: (LogSeverity, String) -> Unit,
        ): NativeEngine {
            val base = EngineConfiguration(
                userAgent = userAgent,
                logLevel = logLevel,
                enableTls = false,
                tlsTrustMode = TlsTrustMode.FileOnly,
                dnsServers = dnsServers,
                databasePath = databasePath,
            )
            val eventSink: (BEvent) -> Unit = { onEvent(toAppEvent(it)) }
            val logSink: (LogLevel, String) -> Unit = { l, m -> onLog(severity(l), m) }
            val tls = TlsStatus.Unavailable(TLS_UNAVAILABLE_REASON)
            return try {
                NativeEngine(DringgEngine.create(base, eventSink, logSink), PersistenceStatus.Enabled(databasePath), tls)
            } catch (e: DringgException) {
                if (e.code != StatusCode.Storage) throw EngineException.fromStatus(e.status, e.message ?: "")
                val reason = e.message ?: "the database could not be opened"
                try {
                    NativeEngine(
                        DringgEngine.create(base.copy(databasePath = null), eventSink, logSink),
                        PersistenceStatus.Unavailable(databasePath, reason),
                        tls,
                    )
                } catch (e2: DringgException) {
                    throw EngineException.fromStatus(e2.status, e2.message ?: "")
                }
            }
        }

        fun severity(l: LogLevel): LogSeverity = when (l) {
            LogLevel.Error -> LogSeverity.Error
            LogLevel.Warn -> LogSeverity.Warn
            LogLevel.Info -> LogSeverity.Info
            LogLevel.Debug -> LogSeverity.Debug
            LogLevel.Trace -> LogSeverity.Trace
            is LogLevel.Unknown -> LogSeverity.Other
        }

        /** Binding event -> app event (raw values pass through, so unknown values stay unknown). */
        fun toAppEvent(e: BEvent): Event = when (e) {
            is BEvent.Registration -> Event.Registration(AccountId(e.account.raw), RegistrationState.fromRaw(e.state.raw), e.sipStatus, e.reason)
            is BEvent.CallStateChanged -> Event.CallStateChanged(
                CallId(e.call.raw), AccountId(e.account.raw), CallState.fromRaw(e.state.raw), CallDirection.fromRaw(e.direction.raw),
                e.remoteUri, e.sipStatus, e.reason,
            )
            is BEvent.CallMedia -> Event.CallMedia(CallId(e.call.raw), MediaState.fromRaw(e.state.raw), e.srtpActive, e.codec)
            is BEvent.Dtmf -> Event.Dtmf(CallId(e.call.raw), e.digit)
            BEvent.AudioDevicesChanged -> Event.AudioDevicesChanged
            is BEvent.CallTransfer -> Event.CallTransfer(
                AccountId(e.account.raw), CallId(e.call.raw), TransferState.fromRaw(e.state.raw), e.sipStatus, e.reason,
            )
            BEvent.HistoryChanged -> Event.HistoryChanged
            is BEvent.AudioStateChanged -> Event.AudioStateChanged(AudioState.fromRaw(e.state.raw), e.reason ?: "")
            is BEvent.Unknown -> Event.Unknown(e.type)
        }
    }
}

/**
 * The store's engine: delegates to whatever engine exists now. The store is created before the engine (the engine's
 * event sink is the store), and until [target] is set every call fails like [NoEngine].
 */
class EngineHolder : EngineClient {
    @Volatile var target: EngineClient = NoEngine

    override fun addAccount(config: AccountConfiguration, password: String?) = target.addAccount(config, password)
    override fun removeAccount(id: AccountId) = target.removeAccount(id)
    override fun setRegistered(id: AccountId, registered: Boolean) = target.setRegistered(id, registered)
    override fun makeCall(account: AccountId, destination: String) = target.makeCall(account, destination)
    override fun answer(call: CallId) = target.answer(call)
    override fun hangUp(call: CallId) = target.hangUp(call)
    override fun setHold(call: CallId, hold: Boolean) = target.setHold(call, hold)
    override fun setMute(call: CallId, mute: Boolean) = target.setMute(call, mute)
    override fun sendDtmf(call: CallId, digits: String) = target.sendDtmf(call, digits)
    override fun transfer(call: CallId, destination: String) = target.transfer(call, destination)
    override fun handleNetworkChange() = target.handleNetworkChange()
    override fun statistics(call: CallId) = target.statistics(call)
    override fun saveAccount(account: SavedAccount) = target.saveAccount(account)
    override fun savedAccounts() = target.savedAccounts()
    override fun deleteSavedAccount(uuid: Uuid) = target.deleteSavedAccount(uuid)
    override fun history(offset: Int, limit: Int) = target.history(offset, limit)
    override fun historyCount() = target.historyCount()
    override fun deleteHistoryEntry(id: Long) = target.deleteHistoryEntry(id)
    override fun clearHistory() = target.clearHistory()
    override val persistenceStatus: PersistenceStatus get() = target.persistenceStatus
    override val tlsStatus: TlsStatus get() = target.tlsStatus
    override fun audioDevices() = target.audioDevices()
    override fun selectedAudioDevices() = target.selectedAudioDevices()
    override fun setAudioDevices(capture: AudioDeviceSelection, playback: AudioDeviceSelection) = target.setAudioDevices(capture, playback)
    override fun refreshAudioDevices() = target.refreshAudioDevices()
    override fun shutdown() = target.shutdown()
}
