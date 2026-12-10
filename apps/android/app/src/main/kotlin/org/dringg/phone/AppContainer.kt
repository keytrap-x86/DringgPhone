package org.dringg.phone

import org.dringg.app.core.i18n.Action
import org.dringg.app.core.i18n.L10n
import android.content.Context
import android.os.Build
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.engine.EngineClient
import org.dringg.app.core.intents.IntentQueue
import org.dringg.app.core.intents.IntentResult
import org.dringg.app.core.intents.NetworkCoordinator
import org.dringg.app.core.intents.Store
import org.dringg.app.core.intents.StoreConfig
import org.dringg.app.core.intents.Subscriber
import org.dringg.app.core.platform.AppIdentity
import org.dringg.app.core.platform.Clock
import org.dringg.app.core.platform.IdGenerator
import org.dringg.app.core.platform.Preferences
import org.dringg.app.core.platform.SecretStore
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.presentation.DiagnosticsLogLevel
import org.dringg.app.core.presentation.LogRingBuffer
import org.dringg.app.core.presentation.NetworkSummary
import org.dringg.app.core.presentation.TlsTrustSummary
import org.dringg.binding.LogLevel
import org.dringg.phone.demo.DemoSupport
import org.dringg.phone.engine.EngineHolder
import org.dringg.phone.engine.NativeEngine
import org.dringg.phone.engine.StartupFailure
import org.dringg.phone.engine.StartupStage
import org.dringg.phone.platform.AndroidClock
import org.dringg.phone.platform.AndroidNetworkMonitor
import org.dringg.phone.platform.NetworkMonitor
import org.dringg.phone.platform.NetworkReading
import org.dringg.phone.platform.SharedPreferencesStore
import org.dringg.phone.platform.SystemCaBundle
import org.dringg.phone.security.AesGcmCipherBox
import org.dringg.phone.security.AndroidKeystoreKey
import org.dringg.phone.security.FileSecretStore
import org.dringg.phone.telecom.AndroidTelecomDriver
import org.dringg.phone.telecom.CallIntegration
import org.dringg.phone.telecom.CompositeCallIntegration
import org.dringg.phone.telecom.AndroidRingtone
import org.dringg.phone.telecom.NoCallIntegration
import org.dringg.phone.telecom.TelecomCallIntegration
import org.dringg.phone.telecom.TelecomSystemActions
import org.dringg.phone.telecom.CallEvidenceProbe
import org.dringg.phone.telecom.IncomingAvailabilityGuard
import org.dringg.phone.push.PushSupport
import org.dringg.phone.push.HostedGatewaySupport
import java.io.File
import java.security.SecureRandom

/** Which engine this process runs. */
enum class EngineMode { Native, Demo, Injected }

/**
 * Composition root: one per process (created by [DringgApplication], or by tests with fakes). Owns the store, the serial
 * intent queue, the engine holder, the engine log ring and the network coordinator. No DI framework.
 */
class AppContainer(
    val identity: AppIdentity,
    val prefs: Preferences,
    val secrets: SecretStore,
    val clock: Clock,
    val engineMode: EngineMode,
    /** Creates the engine (off the main thread); `onEvent` is the store's event sink. */
    private val engineFactory: (onEvent: (Event) -> Unit, onLog: (org.dringg.app.core.presentation.LogSeverity, String) -> Unit) -> EngineClient,
    private val network: NetworkMonitor? = null,
    val appVersion: String = "",
    /** Prepares TLS trust before the engine starts (exports the system CAs); null when the engine has no TLS. */
    private val tlsTrust: (() -> Pair<TlsTrustSummary, String?>)? = null,
    val ids: IdGenerator = IdGenerator { randomUuid() },
    val callIntegration: CallIntegration = NoCallIntegration,
    val contactsRepository: org.dringg.app.core.contacts.ContactsRepository = org.dringg.app.core.contacts.MemoryContactsRepository(),
    private val startupAllowed: () -> Boolean = { true },
    networkCoalesceSecs: Double = 1.0,
) {
    val holder = EngineHolder()
    val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    @OptIn(ExperimentalCoroutinesApi::class)
    val queue = IntentQueue(scope, Dispatchers.IO.limitedParallelism(1))
    val store = Store(StoreConfig(holder, clock, secrets, prefs, identity, schedule = { block -> queue.offer(block) }))
    val logs = LogRingBuffer(1000)
    val coordinator = NetworkCoordinator(networkCoalesceSecs)
    private val incomingAvailability = IncomingAvailabilityGuard(
        state = { store.state },
        hostedEnabled = { id -> HostedGatewaySupport.controllerFor(this)?.desiredEnabled(id) },
        // The provider's park ring-back of a live "Move to device" handoff stays answerable whichever device is master.
        masterAllows = { id -> HostedGatewaySupport.controllerFor(this)?.acceptsIncoming(id) != false || handoff.liveSourceProfile() == id },
        rejectBranch = { call -> queue.submit {
            try { (holder.target as? NativeEngine)?.declineIncoming(call) } catch (_: EngineException) { }
        }; Unit },
        reject = { call -> queue.submit {
            try { holder.hangUp(call) } catch (_: EngineException) {
                // It may already have ended. Never log a caller, native exception or provider response here.
            }
        }; Unit },
    )

    /**
     * "Move to device" and the call pickup, owned by the process (not a screen) so the call screen, the limited incoming
     * screen and the background service share one model. Its model runs on [queue]; the hosted controller attaches the
     * gateway side when hosted calling is initialised (none: the feature stays unavailable).
     */
    val handoff = org.dringg.app.core.handoff.HandoffCoordinator(
        store,
        submit = { block -> queue.offer(block) },
        timer = { delayMillis, action -> val job = scope.launch { delay(delayMillis); action() }; { job.cancel() } },
        prefs = org.dringg.app.core.handoff.HandoffPrefs(prefs, identity),
        log = { line -> logs.append(org.dringg.app.core.presentation.LogSeverity.Info, "[app] $line", clock.now()) },
    )

    init {
        // Process lifetime, so changing screens/activities cannot leave a call ringing or duplicate the player.
        store.subscribe(Subscriber { old, new -> callIntegration.stateChanged(old, new) })
        // An offered handoff rings through the same process-owned ringtone as a ringing call.
        scope.launch {
            handoff.snapshot.collect { h -> callIntegration.setHandoffRinging(h.ringing.isNotEmpty(), store.state) }
        }
    }

    /** The engine log level chosen for THIS launch (a stored Trace choice is consumed). */
    val logLevelThisLaunch: DiagnosticsLogLevel = run {
        val key = identity.prefKey(DiagnosticsLogLevel.KEY)
        val (now, next) = DiagnosticsLogLevel.forLaunch(DiagnosticsLogLevel.fromStored(prefs.getString(key)))
        prefs.setString(key, next.name)
        now
    }

    @Volatile var networkSummary: NetworkSummary? = null
        private set

    /** TLS trust as prepared for this engine (Diagnostics): certificate authority count, bundle presence. */
    @Volatile var tlsTrustSummary: TlsTrustSummary? = null
        private set

    /** Path of the CA bundle the engine was given (null: none). */
    @Volatile var tlsBundlePath: String? = null
        private set

    /** Whether the bundle file exists right now (Diagnostics shows presence, never contents). */
    fun tlsBundleExists(): Boolean = tlsBundlePath?.let { File(it).isFile } ?: false

    /** The DNS servers currently applied to the running engine (updated at runtime on network changes). */
    private val dnsLock = Any()
    private var engineDnsServers: List<String>? = null
    private var pendingDnsServers: List<String>? = null
    private var pollJob: Job? = null
    @Volatile private var started = false
    @Volatile private var manuallyExiting = false
    private val lifecycleLock = Any()
    private var shutdownRequest: Deferred<Unit>? = null
    @Volatile internal var startupFailure: StartupFailure? = null
        private set

    /** Creates the engine and starts the store. Idempotent; returns at once. */
    fun start() {
        synchronized(lifecycleLock) {
            if (started || manuallyExiting || !startupAllowed()) return
            started = true
        }
        scope.launch(Dispatchers.IO) {
            var stage = StartupStage.TlsTrust
            val engine = try {
                tlsTrust?.invoke()?.let { (summary, path) ->
                    tlsTrustSummary = summary
                    tlsBundlePath = path
                }
                stage = StartupStage.NetworkSnapshot
                val initialDns = network?.readNow()?.dnsServers
                synchronized(dnsLock) {
                    engineDnsServers = initialDns
                    pendingDnsServers = initialDns
                }
                stage = StartupStage.EngineCreation
                engineFactory({ event ->
                    if (manuallyExiting || !startupAllowed()) return@engineFactory
                    try { if (incomingAvailability.shouldProject(event)) store.applyEvent(event) } finally {
                        when (event) {
                            is Event.CallStateChanged -> CallEvidenceProbe.record(1, 2, event.account.raw, event.call.raw,
                                store.state.calls[event.call]?.state?.raw ?: -1)
                            is Event.Registration -> CallEvidenceProbe.record(1, 1, event.account.raw, 0,
                                store.state.accounts[event.account]?.registration?.raw ?: -1)
                            else -> Unit
                        }
                    }
                }) { level, message -> logs.append(level, message, clock.now()) }
            } catch (e: Throwable) {
                val failure = StartupFailure.capture(stage, e)
                startupFailure = failure
                logs.append(org.dringg.app.core.presentation.LogSeverity.Error, "[app] startup failed: ${failure.text}", clock.now())
                store.failStart(if (e is EngineException) PresentableError.fromEngine(e, L10n.s.action(Action.StartEngine)) else
                    PresentableError(L10n.s.actionFailed(L10n.s.action(Action.StartEngine)), failure.text))
                return@launch
            }
            val accepted = synchronized(lifecycleLock) {
                if (manuallyExiting || !startupAllowed()) false else {
                    holder.target = engine
                    queue.submit { if (!manuallyExiting && startupAllowed()) store.start() else engine.shutdown() }
                    true
                }
            }
            if (!accepted) { engine.shutdown(); return@launch }
            CallEvidenceProbe.engineReady(engine)
            if (!manuallyExiting && startupAllowed()) startNetwork()
        }
    }

    /** Closes all native intent entry immediately; blocking shutdown stays on the serial IO queue. */
    fun beginManualExit() {
        val jobToCancel: Job?
        synchronized(lifecycleLock) {
            if (manuallyExiting) return
            manuallyExiting = true
            shutdownRequest = queue.submit { store.shutdown() }
            queue.close()
            jobToCancel = pollJob
            pollJob = null
        }
        jobToCancel?.cancel()
        network?.stop()
        handoff.close()
        callIntegration.shutdown()
    }

    suspend fun shutdownForManualExit() {
        beginManualExit()
        try { shutdownRequest?.await() } finally { scope.cancel() }
    }

    private fun startNetwork() {
        if (manuallyExiting || !startupAllowed()) return
        val n = network ?: return
        coordinator.start()
        n.start { reading ->
            if (manuallyExiting || !startupAllowed()) return@start
            networkSummary = reading.summary
            val dnsChanged = updateDnsIfNeeded(reading)
            coordinator.receivePath(store, reading.snapshot, clock.now(), dnsChanged = dnsChanged)
            schedulePoll()
        }
    }

    /**
     * Pushes updated DNS servers to the running native engine on the serial [queue] before [coordinator] triggers
     * `store.handleNetworkChange()`. Empty server lists (offline) are never sent so the engine keeps its last known
     * servers until a satisfied network provides valid ones.
     */
    private fun updateDnsIfNeeded(reading: NetworkReading): Boolean {
        if (!reading.snapshot.satisfied) return false
        val now = reading.dnsServers
        if (now.isEmpty()) return false
        val shouldSubmit = synchronized(dnsLock) {
            val current = pendingDnsServers ?: engineDnsServers ?: return false
            if (now == current) false else {
                pendingDnsServers = now
                true
            }
        }
        if (!shouldSubmit) return false
        val queued = queue.offer {
            if (manuallyExiting || !startupAllowed()) return@offer
            val previous = synchronized(dnsLock) { engineDnsServers } ?: emptyList()
            if (now == previous) return@offer
            when (val r = store.setDnsServers(now)) {
                is IntentResult.Ok -> {
                    synchronized(dnsLock) { engineDnsServers = now }
                    logs.append(
                        org.dringg.app.core.presentation.LogSeverity.Info,
                        "[app] updated DNS servers (${previous.size} -> ${now.size} servers)",
                        clock.now(),
                    )
                }
                is IntentResult.Err -> {
                    synchronized(dnsLock) {
                        if (pendingDnsServers == now) pendingDnsServers = engineDnsServers
                    }
                    logs.append(
                        org.dringg.app.core.presentation.LogSeverity.Warn,
                        "[app] failed to update DNS servers (${previous.size} -> ${now.size} servers): ${r.error.detail}",
                        clock.now(),
                    )
                }
            }
        }
        if (!queued) {
            synchronized(dnsLock) {
                if (pendingDnsServers == now) pendingDnsServers = engineDnsServers
            }
            return false
        }
        return true
    }

    /** The app returned to the foreground: re-register (coalesced like a wake on the desktop). */
    fun onForeground() {
        if (!started || manuallyExiting || !startupAllowed()) return
        coordinator.receiveWake(clock.now())
        schedulePoll()
    }

    private fun schedulePoll() {
        synchronized(lifecycleLock) {
            if (manuallyExiting || !startupAllowed()) return
            if (coordinator.nextDeadline == null) return
            if (pollJob?.isActive == true) return
            pollJob = scope.launch {
                while (!manuallyExiting && startupAllowed()) {
                    val deadline = coordinator.nextDeadline ?: break
                    val remaining = deadline.millis - clock.now().millis
                    if (remaining > 0) {
                        delay(remaining)
                        continue
                    }
                    try {
                        queue.submit { if (!manuallyExiting && startupAllowed()) coordinator.pollAndRun(store, clock.now()) }.await()
                    } catch (e: kotlinx.coroutines.CancellationException) {
                        throw e
                    } catch (_: IllegalStateException) {
                        break
                    }
                }
            }
        }
    }

    fun currentNetworkSummary(): NetworkSummary? = network?.readNow()?.summary ?: networkSummary

    companion object {
        private val random = SecureRandom()

        fun randomUuid(): Uuid = Uuid.fromRandomBytes(ByteArray(16).also(random::nextBytes))

        /**
         * The production wiring: Keystore secrets, SharedPreferences, the native engine (or the debug demo engine).
         * `nullAudio` (no sound device) is a debug/test switch: -Pdringg.nullAudio=true for debug builds, never in release.
         */
        fun forApp(context: Context, nullAudio: Boolean = BuildConfig.NULL_AUDIO): AppContainer {
            val identity = AppIdentity(BuildConfig.APPLICATION_ID)
            val prefs = SharedPreferencesStore.open(context)
            val secrets = FileSecretStore(
                File(context.noBackupFilesDir, "credentials"),
                AesGcmCipherBox(AndroidKeystoreKey(identity.keystoreAlias)),
            )
            val demo = BuildConfig.DEMO_MODE && DemoSupport.AVAILABLE
            return native(
                context, identity, prefs, secrets,
                databasePath = File(context.filesDir, AppIdentity.DATABASE_FILE_NAME).path,
                nullAudio = nullAudio,
                demo = demo,
            )
        }

        /**
         * A container over the NATIVE engine with the given stores (instrumented end-to-end tests use in-memory
         * preferences and secrets, a scratch database and `nullAudio = true`). `extraCaPem` (tests only) is appended to
         * the exported system CAs in a separate bundle file; the system bundle itself is never modified.
         */
        fun native(
            context: Context,
            identity: AppIdentity,
            prefs: Preferences,
            secrets: SecretStore,
            databasePath: String,
            nullAudio: Boolean,
            demo: Boolean = false,
            extraCaPem: String? = null,
        ): AppContainer {
            val network = AndroidNetworkMonitor(context)
            val version = "${BuildConfig.VERSION_NAME} (${BuildConfig.VERSION_CODE})"
            val caDir = File(context.noBackupFilesDir, "tls")
            var trust: SystemCaBundle.Status? = null // written before the engine factory runs, on the same thread
            var caFile: String? = null
            val prepareTrust: () -> Pair<TlsTrustSummary, String?> = {
                val st = SystemCaBundle.export(caDir)
                trust = st
                caFile = when {
                    !st.usable -> null
                    extraCaPem == null -> st.path
                    else -> File(caDir, "test-ca-bundle.pem").apply { writeText(File(st.path).readText() + extraCaPem) }.path
                }
                TlsTrustSummary(
                    enabled = false, // set once the engine accepted the bundle (see diagnostics)
                    caCount = st.count,
                    bundlePresent = st.exists,
                    source = "system certificate authorities exported from AndroidCAStore (file only)" +
                        if (extraCaPem != null) " + test CA" else "",
                    reason = st.error,
                ) to caFile
            }
            lateinit var container: AppContainer
            val factory: (onEvent: (Event) -> Unit, onLog: (org.dringg.app.core.presentation.LogSeverity, String) -> Unit) -> EngineClient =
                { onEvent, onLog ->
                    if (demo) {
                        DemoSupport.createEngine(onEvent)
                    } else {
                        if (!NativeEngine.isNativeAvailable) {
                            throw EngineException.fromStatus(
                                2,
                                "The phone engine library is not part of this build (built without -Pdringg.native=true). " +
                                    "Debug builds can use the demo engine (-Pdringg.demo=true).",
                            )
                        }
                        NativeEngine.create(
                            databasePath = databasePath,
                            dnsServers = network.readNow().dnsServers,
                            logLevel = when (container.logLevelThisLaunch) {
                                DiagnosticsLogLevel.Info -> LogLevel.Info
                                DiagnosticsLogLevel.Debug -> LogLevel.Debug
                                DiagnosticsLogLevel.Trace -> LogLevel.Trace
                            },
                            userAgent = "DringgPhone-Android/${BuildConfig.VERSION_NAME}",
                            onEvent = onEvent,
                            onLog = onLog,
                            tlsCaFile = caFile,
                            tlsUnavailableReason = NativeEngine.TLS_UNAVAILABLE_REASON, // the detail (trust.error) is in the diagnostics report
                            nullAudio = nullAudio,
                            pushRegistration = PushSupport::configuration,
                            gatewayRoute = HostedGatewaySupport::route,
                        )
                    }
                }
            val telecomScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
            val integration: CallIntegration = if (nullAudio || demo) {
                NoCallIntegration
            } else {
                val systemActions = object : TelecomSystemActions {
                    override fun answer(callId: org.dringg.app.core.domain.CallId) {
                        container.queue.submit {
                            if (container.store.state.calls[callId]?.state == org.dringg.app.core.domain.CallState.Incoming) {
                                container.store.answer(callId)
                            }
                        }
                    }

                    override fun hangUp(callId: org.dringg.app.core.domain.CallId) {
                        container.queue.submit {
                            if (container.store.state.calls[callId]?.isEnded == false) {
                                container.store.hangUp(callId)
                            }
                        }
                    }

                    override fun hold(callId: org.dringg.app.core.domain.CallId) {
                        container.queue.submit {
                            val call = container.store.state.calls[callId]
                            if (call != null && !call.isEnded && !call.isLocallyHeld) {
                                container.store.hold(callId)
                            }
                        }
                    }

                    override fun resume(callId: org.dringg.app.core.domain.CallId) {
                        container.queue.submit {
                            val call = container.store.state.calls[callId]
                            if (call != null && !call.isEnded && call.isLocallyHeld) {
                                container.store.toggleHold(callId)
                            }
                        }
                    }
                }
                CompositeCallIntegration(
                    ringtone = AndroidRingtone.integration(context),
                    telecom = TelecomCallIntegration(
                        driver = AndroidTelecomDriver(context.applicationContext, telecomScope),
                        scope = telecomScope,
                        systemActions = systemActions,
                    ),
                )
            }
            container = AppContainer(
                identity = identity,
                prefs = prefs,
                secrets = secrets,
                clock = AndroidClock,
                engineMode = if (demo) EngineMode.Demo else EngineMode.Native,
                engineFactory = factory,
                network = network,
                appVersion = version,
                tlsTrust = if (demo) null else prepareTrust,
                callIntegration = integration,
                contactsRepository = org.dringg.app.core.contacts.FileContactsRepository(File(File(databasePath).absoluteFile.parentFile, "contacts.csv")),
                startupAllowed = { !ManualExit.blocked(context.applicationContext) },
            )
            if (!demo && !nullAudio) {
                CallEvidenceProbe.initialize(context.applicationContext,
                    { container.coordinator.triggerCount }, { container.coordinator.lastTriggerCause },
                    { container.coordinator.lastPathChangeMask })
                HostedGatewaySupport.initialize(context.applicationContext, container)
                PushSupport.initialize(context.applicationContext, container)
            }
            return container
        }

        val systemDescription: String get() = "Android ${Build.VERSION.RELEASE} (API ${Build.VERSION.SDK_INT})"

        /**
         * A container over an injected engine (tests, previews): in-memory or given stores, no network monitor. The engine
         * receives the store's event sink through `connect`.
         */
        fun injected(
            engine: EngineClient,
            connect: ((Event) -> Unit) -> Unit,
            prefs: Preferences = org.dringg.app.core.platform.InMemoryPreferences(),
            secrets: SecretStore = org.dringg.app.core.platform.InMemorySecretStore(),
            clock: Clock = AndroidClock,
            ids: IdGenerator = IdGenerator { randomUuid() },
            callIntegration: CallIntegration = NoCallIntegration,
        ): AppContainer = AppContainer(
            identity = AppIdentity("org.dringg.phone.test"),
            prefs = prefs,
            secrets = secrets,
            clock = clock,
            engineMode = EngineMode.Injected,
            engineFactory = { onEvent, _ -> connect(onEvent); engine },
            network = null,
            appVersion = "test",
            ids = ids,
            callIntegration = callIntegration,
        )
    }
}
