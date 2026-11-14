package org.dringg.phone

import android.content.Context
import android.os.Build
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.engine.EngineClient
import org.dringg.app.core.intents.IntentQueue
import org.dringg.app.core.intents.NetworkCoordinator
import org.dringg.app.core.intents.Store
import org.dringg.app.core.intents.StoreConfig
import org.dringg.app.core.platform.AppIdentity
import org.dringg.app.core.platform.Clock
import org.dringg.app.core.platform.IdGenerator
import org.dringg.app.core.platform.Preferences
import org.dringg.app.core.platform.SecretStore
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.presentation.DiagnosticsLogLevel
import org.dringg.app.core.presentation.LogRingBuffer
import org.dringg.app.core.presentation.NetworkSummary
import org.dringg.binding.LogLevel
import org.dringg.phone.demo.DemoSupport
import org.dringg.phone.engine.EngineHolder
import org.dringg.phone.engine.NativeEngine
import org.dringg.phone.platform.AndroidClock
import org.dringg.phone.platform.AndroidNetworkMonitor
import org.dringg.phone.platform.SharedPreferencesStore
import org.dringg.phone.security.AesGcmCipherBox
import org.dringg.phone.security.AndroidKeystoreKey
import org.dringg.phone.security.FileSecretStore
import org.dringg.phone.telecom.CallIntegration
import org.dringg.phone.telecom.NoCallIntegration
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
    private val network: AndroidNetworkMonitor? = null,
    val appVersion: String = "",
    val ids: IdGenerator = IdGenerator { randomUuid() },
    val callIntegration: CallIntegration = NoCallIntegration,
) {
    val holder = EngineHolder()
    val store = Store(StoreConfig(holder, clock, secrets, prefs, identity))
    val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    @OptIn(ExperimentalCoroutinesApi::class)
    val queue = IntentQueue(scope, Dispatchers.IO.limitedParallelism(1))
    val logs = LogRingBuffer(1000)
    val coordinator = NetworkCoordinator(1.0)

    /** The engine log level chosen for THIS launch (a stored Trace choice is consumed). */
    val logLevelThisLaunch: DiagnosticsLogLevel = run {
        val key = identity.prefKey(DiagnosticsLogLevel.KEY)
        val (now, next) = DiagnosticsLogLevel.forLaunch(DiagnosticsLogLevel.fromStored(prefs.getString(key)))
        prefs.setString(key, next.name)
        now
    }

    @Volatile var networkSummary: NetworkSummary? = null
        private set
    private var pollJob: Job? = null
    @Volatile private var started = false

    /** Creates the engine and starts the store. Idempotent; returns at once. */
    fun start() {
        if (started) return
        started = true
        scope.launch(Dispatchers.IO) {
            val engine = try {
                engineFactory(store::applyEvent) { level, message -> logs.append(level, message, clock.now()) }
            } catch (e: EngineException) {
                store.failStart(PresentableError.fromEngine(e, "Start phone engine"))
                return@launch
            } catch (e: Throwable) {
                store.failStart(PresentableError("Start phone engine failed", e.message ?: e.javaClass.simpleName))
                return@launch
            }
            holder.target = engine
            queue.submit { store.start() }
            startNetwork()
        }
    }

    private fun startNetwork() {
        val n = network ?: return
        coordinator.start()
        n.start { reading ->
            networkSummary = reading.summary
            coordinator.receivePath(store, reading.snapshot, clock.now())
            schedulePoll()
        }
    }

    /** The app returned to the foreground: re-register (coalesced like a wake on the desktop). */
    fun onForeground() {
        if (!started) return
        coordinator.receiveWake(clock.now())
        schedulePoll()
    }

    private fun schedulePoll() {
        val deadline = coordinator.nextDeadline ?: return
        if (pollJob?.isActive == true) return
        pollJob = scope.launch {
            delay((deadline.millis - clock.now().millis).coerceAtLeast(0))
            queue.submit { coordinator.pollAndRun(store, clock.now()) }
        }
    }

    fun currentNetworkSummary(): NetworkSummary? = network?.readNow()?.summary ?: networkSummary

    companion object {
        private val random = SecureRandom()

        fun randomUuid(): Uuid = Uuid.fromRandomBytes(ByteArray(16).also(random::nextBytes))

        /** The production wiring: Keystore secrets, SharedPreferences, the native engine (or the debug demo engine). */
        fun forApp(context: Context): AppContainer {
            val identity = AppIdentity(BuildConfig.APPLICATION_ID)
            val prefs = SharedPreferencesStore.open(context)
            val secrets = FileSecretStore(
                File(context.noBackupFilesDir, "credentials"),
                AesGcmCipherBox(AndroidKeystoreKey(identity.keystoreAlias)),
            )
            val network = AndroidNetworkMonitor(context)
            val demo = BuildConfig.DEMO_MODE && DemoSupport.AVAILABLE
            val version = "${BuildConfig.VERSION_NAME} (${BuildConfig.VERSION_CODE})"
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
                            databasePath = File(context.filesDir, AppIdentity.DATABASE_FILE_NAME).path,
                            dnsServers = network.readNow().dnsServers,
                            logLevel = when (container.logLevelThisLaunch) {
                                DiagnosticsLogLevel.Info -> LogLevel.Info
                                DiagnosticsLogLevel.Debug -> LogLevel.Debug
                                DiagnosticsLogLevel.Trace -> LogLevel.Trace
                            },
                            userAgent = "DringgPhone-Android/${BuildConfig.VERSION_NAME}",
                            onEvent = onEvent,
                            onLog = onLog,
                        )
                    }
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
            )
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
        )
    }
}
