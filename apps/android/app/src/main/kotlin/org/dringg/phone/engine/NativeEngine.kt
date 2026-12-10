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
import org.dringg.app.core.domain.PresenceId
import org.dringg.app.core.domain.ContactAvailability
import org.dringg.app.core.engine.EngineClient
import org.dringg.app.core.engine.NoEngine
import org.dringg.app.core.presentation.LogSeverity
import org.dringg.binding.DringgEngine
import org.dringg.binding.DringgException
import org.dringg.binding.EngineConfiguration
import org.dringg.binding.LogLevel
import org.dringg.binding.StatusCode
import org.dringg.binding.TlsTrustMode
import org.dringg.phone.push.PushRegistration
import org.dringg.phone.push.GatewayRoute
import org.dringg.phone.push.AppliedPushRegistrations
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
    private val pushRegistration: (AccountConfiguration) -> PushRegistration?,
    private val gatewayRoute: (AccountConfiguration) -> GatewayRoute?,
) : EngineClient {
    private val appliedPush = AppliedPushRegistrations()
    private val presenceRoutes = PresenceRoutePolicy()
    private val identities = java.util.concurrent.ConcurrentHashMap<AccountId, org.dringg.app.core.engine.NativeAccountIdentity>()

    private inline fun <T> mapped(block: () -> T): T = try {
        block()
    } catch (e: DringgException) {
        throw EngineException.fromStatus(e.status, e.message ?: "")
    }

    /** Called only on serial native IO. Avoid replacing a correctly configured live SIP account on token load. */
    fun pushRegistrationChanged(config: AccountConfiguration, nativeId: AccountId?): Boolean {
        val uuid = config.uuid ?: return true
        val live = routedConfiguration(config, gatewayRoute(config))
        return appliedPush.changed(uuid, nativeId, if (live.registerOnAdd) pushRegistration(live) else null)
    }

    override fun addAccount(config: AccountConfiguration, password: String?): AccountId = mapped {
        // Original provider settings/credentials stay in their existing stores. Generated gateway credentials are
        // transient native-call inputs and never replace the saved account or enter AppState.
        val route = gatewayRoute(config)
        val live = routedConfiguration(config, route)
        val push = if (live.registerOnAdd) pushRegistration(live) else null
        val id = AccountId(
            engine.addAccount(
                bindingConfiguration(config, live, route?.password ?: password, push),
            ).raw,
        )
        config.uuid?.let { appliedPush.recorded(it, id, push) }
        presenceRoutes.recorded(id, route != null)
        identities[id] = org.dringg.app.core.engine.NativeAccountIdentity(org.dringg.app.core.engine.NativeAccountInstances.nextId(),
            route?.remoteId?.let { org.dringg.app.core.engine.AppliedGatewayIdentity(it, route.username, route.domain) })
        id
    }

    override fun removeAccount(id: AccountId) = mapped {
        engine.removeAccount(org.dringg.binding.AccountId(id.raw))
        identities.remove(id)
        appliedPush.removed(id)
        presenceRoutes.removed(id)
    }
    override fun removeAccountIfIdle(id: AccountId) = mapped {
        engine.removeAccountIfIdle(org.dringg.binding.AccountId(id.raw))
        identities.remove(id)
        appliedPush.removed(id)
        presenceRoutes.removed(id)
    }
    override fun isGatewayRoutedAccount(id: AccountId): Boolean = presenceRoutes.isHosted(id)
    override fun accountIdentity(id: AccountId) = identities[id]
    override fun subscribePresence(account: AccountId, destination: String): PresenceId = presenceRoutes.subscribe(account) {
        mapped { PresenceId(engine.subscribePresence(org.dringg.binding.AccountId(account.raw), destination).raw) }
    }
    override fun unsubscribePresence(id: PresenceId) = mapped { engine.unsubscribePresence(org.dringg.binding.PresenceId(id.raw)) }
    override fun setRegistered(id: AccountId, registered: Boolean) =
        mapped { engine.setRegistered(registered, org.dringg.binding.AccountId(id.raw)) }
    override fun makeCall(account: AccountId, destination: String): CallId =
        mapped { CallId(engine.makeCall(org.dringg.binding.AccountId(account.raw), destination).raw) }
    override fun answer(call: CallId) = mapped { engine.answer(org.dringg.binding.CallId(call.raw)) }
    override fun hangUp(call: CallId) = mapped { engine.hangUp(org.dringg.binding.CallId(call.raw)) }
    /** A branch-local response leaves another device's provider fork ringing. */
    fun declineIncoming(call: CallId) = mapped { engine.hangUp(org.dringg.binding.CallId(call.raw), 486) }
    override fun setHold(call: CallId, hold: Boolean) = mapped { engine.setHold(hold, org.dringg.binding.CallId(call.raw)) }
    override fun setMute(call: CallId, mute: Boolean) = mapped { engine.setMute(mute, org.dringg.binding.CallId(call.raw)) }
    override fun sendDtmf(call: CallId, digits: String) = mapped { engine.sendDtmf(digits, org.dringg.binding.CallId(call.raw)) }
    override fun transfer(call: CallId, destination: String) =
        mapped { engine.transfer(org.dringg.binding.CallId(call.raw), destination) }
    override fun transferAttended(call: CallId, consultation: CallId) =
        mapped { engine.transferAttended(org.dringg.binding.CallId(call.raw), org.dringg.binding.CallId(consultation.raw)) }
    override fun handleNetworkChange() = mapped { engine.handleNetworkChange() }
    override fun setDnsServers(servers: List<String>) = mapped { engine.setDnsServers(servers) }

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

    override fun shutdown() {
        engine.close()
        appliedPush.clear()
        presenceRoutes.clear()
        identities.clear()
    }

    private fun toApp(s: BSelection) = when (s) {
        BSelection.SystemDefault -> AudioDeviceSelection.SystemDefault
        is BSelection.Device -> AudioDeviceSelection.Device(s.id)
    }

    private fun toBinding(s: AudioDeviceSelection) = when (s) {
        AudioDeviceSelection.SystemDefault -> BSelection.SystemDefault
        is AudioDeviceSelection.Device -> BSelection.Device(s.id)
    }

    companion object {
        /** The exact binding input used by addAccount; paused routes must reach JNI with registerOnAdd=false. */
        internal fun bindingConfiguration(
            config: AccountConfiguration, live: AccountConfiguration, effectivePassword: String?, push: PushRegistration?,
        ): BAccountConfiguration = BAccountConfiguration(
            username = live.username, domain = live.domain, displayName = config.displayName,
            authUsername = live.authUsername, password = effectivePassword, outboundProxy = live.outboundProxy,
            transport = org.dringg.binding.Transport.fromRaw(live.transport.raw),
            srtp = org.dringg.binding.SrtpMode.fromRaw(live.srtp.raw),
            registrationExpirySeconds = config.registrationExpirySeconds, registerOnAdd = live.registerOnAdd,
            srtpAllowInsecureSignaling = live.srtpAllowInsecureSignaling, uuid = config.uuid?.toString(),
            pushProvider = push?.provider, pushParam = push?.param, pushPrid = push?.prid,
        )

        internal fun routedConfiguration(config: AccountConfiguration, route: GatewayRoute?): AccountConfiguration =
        if (route == null) config else config.copy(
            username = route.username, domain = route.domain, authUsername = route.username,
            registerOnAdd = config.registerOnAdd && route.desiredEnabled,
            // The shared SIP core adds sip:, the transport parameter and ;lr to this host:port.
            outboundProxy = route.domain,
            transport = Transport.Tls, srtp = SrtpMode.Mandatory, srtpAllowInsecureSignaling = false,
        )


        /**
         * Why TLS is off when no certificate bundle could be prepared. The core has no Android system trust store
         * (dringg.h, DG_TLS_TRUST_SYSTEM: "Windows, Android, iOS: not implemented"); the app exports the system CAs to a
         * PEM bundle (platform/SystemCaBundle.kt). Certificate verification is never switched off instead.
         */
        val TLS_UNAVAILABLE_REASON: String get() = org.dringg.app.core.i18n.L10n.s.tlsCaUnavailable

        val isNativeAvailable: Boolean get() = DringgEngine.isNativeAvailable
        val nativeLoadError: String? get() = DringgEngine.nativeLoadError
        val coreVersion: String get() = runCatching { DringgEngine.versionString }.getOrDefault("")

        /**
         * Creates the engine with the database at `databasePath`. A database the core refuses (corrupt, newer schema,
         * in use) is left untouched and the engine runs without persistence (history off; the reason is shown).
         *
         * @param tlsCaFile PEM bundle of trust anchors (the exported system CAs): TLS is enabled with
         *   DG_TLS_TRUST_FILE_ONLY. null => no TLS transport, [tlsUnavailableReason] is shown instead. A bundle the core
         *   refuses also leaves TLS off (with the core's reason); verification is never disabled.
         * @param nullAudio no sound device (instrumented tests, headless emulators). Never the default: debug builds
         *   only switch it on with -Pdringg.nullAudio=true, tests pass it explicitly.
         */
        fun create(
            databasePath: String,
            dnsServers: List<String>,
            logLevel: LogLevel,
            userAgent: String,
            onEvent: (Event) -> Unit,
            onLog: (LogSeverity, String) -> Unit,
            tlsCaFile: String? = null,
            tlsUnavailableReason: String = TLS_UNAVAILABLE_REASON,
            nullAudio: Boolean = false,
            pushRegistration: (AccountConfiguration) -> PushRegistration? = { null },
            gatewayRoute: (AccountConfiguration) -> GatewayRoute? = { null },
        ): NativeEngine {
            val plain = EngineConfiguration(
                userAgent = userAgent,
                logLevel = logLevel,
                enableTls = false,
                tlsTrustMode = TlsTrustMode.FileOnly,
                dnsServers = dnsServers,
                databasePath = databasePath,
                nullAudio = nullAudio,
            )
            val withTls = tlsCaFile?.let { plain.copy(enableTls = true, tlsCaFile = it, tlsTrustMode = TlsTrustMode.FileOnly) }
            val eventSink: (BEvent) -> Unit = { onEvent(toAppEvent(it)) }
            val logSink: (LogLevel, String) -> Unit = { l, m -> onLog(severity(l), redactPushTokens(m)) }

            // TLS first (when a bundle exists); a bundle the core refuses => the same engine without TLS, reason shown.
            fun createTlsOrPlain(db: String?): Pair<DringgEngine, TlsStatus> {
                if (withTls != null) {
                    try {
                        return DringgEngine.create(withTls.copy(databasePath = db), eventSink, logSink) to TlsStatus.Available
                    } catch (e: DringgException) {
                        if (e.code != StatusCode.InvalidArgument && e.code != StatusCode.InvalidState) throw e
                        val why = org.dringg.app.core.i18n.L10n.s.tlsBundleRefused(e.message ?: e.code.toString())
                        return DringgEngine.create(plain.copy(databasePath = db), eventSink, logSink) to TlsStatus.Unavailable(why)
                    }
                }
                return DringgEngine.create(plain.copy(databasePath = db), eventSink, logSink) to TlsStatus.Unavailable(tlsUnavailableReason)
            }

            return try {
                val (e, tls) = createTlsOrPlain(databasePath)
                NativeEngine(e, PersistenceStatus.Enabled(databasePath), tls, pushRegistration, gatewayRoute)
            } catch (e: DringgException) {
                if (e.code != StatusCode.Storage) throw EngineException.fromStatus(e.status, e.message ?: "")
                val reason = e.message ?: "the database could not be opened"
                try {
                    val (e2, tls) = createTlsOrPlain(null)
                    NativeEngine(e2, PersistenceStatus.Unavailable(databasePath, reason), tls, pushRegistration, gatewayRoute)
                } catch (e2: DringgException) {
                    throw EngineException.fromStatus(e2.status, e2.message ?: "")
                }
            }
        }

        private val pushTokenRegex = Regex("(?i)(pn-prid=)[^;>\\s\\]\\\"']+")

        /** RFC 8599 device tokens must not enter Diagnostics even at the core's trace log level. */
        fun redactPushTokens(message: String): String {
            if (!message.contains("pn-prid=", ignoreCase = true)) return message
            return pushTokenRegex.replace(message) { "${it.groupValues[1]}<redacted>" }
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
            is BEvent.PresenceChanged -> Event.PresenceChanged(PresenceId(e.subscription.raw), AccountId(e.account.raw), ContactAvailability.fromRaw(e.state.raw), e.remoteUri, e.sipStatus, e.reason)
            is BEvent.CallRecording -> Event.Unknown(10)
            is BEvent.Unknown -> Event.Unknown(e.type)
        }
    }
}

/**
 * The store's engine: delegates to whatever engine exists now. The store is created before the engine (the engine's
 * event sink is the store), and until [target] is set every call fails like [NoEngine].
 */
class EngineHolder : EngineClient {
    private val _identityChanges = kotlinx.coroutines.flow.MutableStateFlow(0L)
    val identityChanges: kotlinx.coroutines.flow.StateFlow<Long> = _identityChanges
    @Volatile var target: EngineClient = NoEngine
        set(value) { field = value; identityChanged() }
    private fun identityChanged() {
        do { val previous = _identityChanges.value; if (_identityChanges.compareAndSet(previous, previous + 1)) return } while (true)
    }

    override fun addAccount(config: AccountConfiguration, password: String?) = target.addAccount(config, password).also { identityChanged() }
    override fun removeAccount(id: AccountId) { try { target.removeAccount(id) } finally { identityChanged() } }
    override fun removeAccountIfIdle(id: AccountId) { try { target.removeAccountIfIdle(id) } finally { identityChanged() } }
    override fun isGatewayRoutedAccount(id: AccountId): Boolean = target.isGatewayRoutedAccount(id)
    override fun accountIdentity(id: AccountId) = target.accountIdentity(id)
    override fun setRegistered(id: AccountId, registered: Boolean) = target.setRegistered(id, registered)
    override fun subscribePresence(account: AccountId, destination: String) = target.subscribePresence(account, destination)
    override fun unsubscribePresence(id: PresenceId) = target.unsubscribePresence(id)
    override fun makeCall(account: AccountId, destination: String) = target.makeCall(account, destination)
    override fun answer(call: CallId) = target.answer(call)
    override fun hangUp(call: CallId) = target.hangUp(call)
    override fun setHold(call: CallId, hold: Boolean) = target.setHold(call, hold)
    override fun setMute(call: CallId, mute: Boolean) = target.setMute(call, mute)
    override fun sendDtmf(call: CallId, digits: String) = target.sendDtmf(call, digits)
    override fun transfer(call: CallId, destination: String) = target.transfer(call, destination)
    override fun transferAttended(call: CallId, consultation: CallId) = target.transferAttended(call, consultation)
    override fun handleNetworkChange() = target.handleNetworkChange()
    override fun setDnsServers(servers: List<String>) = target.setDnsServers(servers)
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
    override fun shutdown() { try { target.shutdown() } finally { identityChanged() } }
}
