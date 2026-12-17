package org.dringg.phone.push

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.launch
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.isActive
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.withTimeoutOrNull
import kotlin.coroutines.coroutineContext
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.state.EngineStatus
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.intents.Subscriber
import org.dringg.app.core.platform.NetworkStatus
import org.dringg.phone.AppContainer
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

/** Safe UI projection. No invite, bearer, password, token or secret-bearing API response belongs here. */
data class HostedGatewayUiState(
    val loaded: Boolean = false,
    val busy: Boolean = false,
    val enrolled: Boolean = false,
    val pushEnabled: Boolean = false,
    val pushRegistered: Boolean = false,
    val routed: Set<Uuid> = emptySet(),
    val awaitingReconfiguration: Set<Uuid> = emptySet(),
    val desiredEnabled: Map<Uuid, Boolean> = emptyMap(),
    val pendingAvailability: Set<Uuid> = emptySet(),
    val accountStatuses: Map<Uuid, HostedAccountStatus> = emptyMap(),
    val cleanupPending: Boolean = false,
    val setupPending: Set<Uuid> = emptySet(),
    val realtimeConnected: Boolean = false,
    val masterDevices: Map<Uuid, HostedMasterDevice?> = emptyMap(),
    val presenceAccounts: Set<Uuid> = emptySet(),
    val installationId: String? = null,
    val readyAccounts: Set<Uuid> = emptySet(),
    val pendingMasterChanges: Set<Uuid> = emptySet(),
    val masterChangeProblems: Map<Uuid, HostedGatewayProblem> = emptyMap(),
    val localAvailabilityOnly: Set<Uuid> = emptySet(),
    val problem: HostedGatewayProblem? = null,
)

class HostedGatewayController(
    private val container: AppContainer,
    private val api: HostedGatewayApi,
    private val storage: HostedGatewayStorage,
    private val gatewayDomain: String,
    private val pushEnabled: () -> Boolean,
    private val enablePush: () -> Boolean,
    private val disablePush: () -> Boolean,
    private val currentToken: () -> String?,
    private val automaticEnrollment: (() -> HostedGatewaySession)? = null,
    private val clearEnrollmentIdentity: () -> Unit = {},
    private val statusClockSeconds: () -> Long = { System.currentTimeMillis() / 1000 },
    private val visibleRefreshMillis: Long = 15_000,
    val pushHostingAvailable: Boolean = true,
    private val realtimeClockMillis: () -> Long = { android.os.SystemClock.elapsedRealtime() },
) {
    private val operationLock = Mutex()
    private val realtimeTransportLock = Mutex()
    private val realtimeAuthorityLock = Any()
    @Volatile private var realtimeSession: HostedGatewaySession? = null
    private val statusJobs = mutableMapOf<Uuid, Job>()
    private val statusReceivedAt = mutableMapOf<Uuid, Long>()
    private val visibilityLock = Any()
    private val visibleReaders = mutableSetOf<Long>()
    private var nextVisibleReader = 0L
    private var visibleGeneration = 0L
    private var visibleStatusJob: Job? = null
    private class VisibleStatusRequest(val account: Uuid, val route: HostedRouteMetadata,
        val session: HostedGatewaySession, val generation: Long)
    private data class ConsentedSetup(val settings: org.dringg.app.core.domain.StoredAccount, val nativeId: AccountId?,
        val nativeIdentity: org.dringg.app.core.engine.NativeAccountIdentity?, val expires: Long)
    private val pendingSetups = mutableMapOf<Uuid, ConsentedSetup>()
    private val setupExpiry = mutableMapOf<Uuid, Job>()
    private val _state = MutableStateFlow(HostedGatewayUiState())
    val state: StateFlow<HostedGatewayUiState> = _state.asStateFlow()
    private data class RefreshRequest(val revision: Long, val expectedNative: AccountId?,
        val expectedIdentity: org.dringg.app.core.engine.NativeAccountIdentity?, val onlyIfIdle: Boolean = false)
    private val pendingRefresh = MutableStateFlow<Map<Uuid, RefreshRequest>>(emptyMap())
    private val revision = AtomicLong()
    private val startupReady = CountDownLatch(1)
    @Volatile private var realtimeJob: Job? = null
    @Volatile private var realtimeExpiry: Job? = null
    private val realtimeExpiresAt = AtomicLong()
    private val realtimeObservedAt = AtomicLong()
    private val realtimeHeartbeatDeadline = AtomicLong()
    private data class IncomingAuthority(val observed: Long, val deadline: Long, val installation: String,
        val masters: Map<Uuid, HostedMasterDevice?>, val groups: Map<Uuid, String>)
    @Volatile private var incomingAuthority: IncomingAuthority? = null
    private val realtimeGeneration = AtomicLong()
    @Volatile private var adoptingRoutes: Set<Uuid> = emptySet()
    private val realtimeInputGeneration = AtomicLong()
    private val realtimeInputLock = Any()
    private var observedRealtimeInputs: RealtimeInputs? = null
    private val realtimeWake = Channel<Unit>(Channel.CONFLATED)
    private val presenceWake = Channel<Unit>(Channel.CONFLATED)
    private val directRecoveryWake = Channel<Unit>(Channel.CONFLATED)
    private data class RealtimeInputs(val engine: EngineStatus, val network: NetworkStatus,
        val profiles: List<PresenceInput>, val registration: List<Pair<Uuid, RegistrationState?>>,
        val routes: Set<Uuid>, val desired: Map<Uuid, Boolean>, val pending: Set<Uuid>, val refreshing: Set<Uuid>)
    private var acceptedRealtimeRevision = -1L // realtimeAuthorityLock protects held-poll/mutation ordering
    private var acceptedRealtimeRequestStarted = -1L
    private var acceptedRealtimeInputGeneration = -1L
    private val masterRequestLock = Any()
    @Volatile private var latestMasterModes: Map<Uuid, Boolean> = emptyMap()
    @Volatile private var ownInstallation: String? = null
    @Volatile private var presenceBindings: Map<Uuid, HostedPresenceAccount> = emptyMap()
    private data class PresenceInput(val settings: org.dringg.app.core.domain.StoredAccount, val nativeId: AccountId?,
        val nativeIdentity: org.dringg.app.core.engine.NativeAccountIdentity?)
    private fun presenceInput(profile: org.dringg.app.core.state.AccountProfile) =
        PresenceInput(profile.settings, profile.engineId, profile.engineId?.let(container.holder::accountIdentity))
    private data class DirectRecoveryIdentity(val installation: String, val tenant: String, val remote: String,
        val input: PresenceInput, val profileGeneration: Long)
    private val directRecoveryProfileVersions = java.util.concurrent.ConcurrentHashMap<Uuid, AtomicLong>()
    private data class DirectRecovery(val identity: DirectRecoveryIdentity, val epoch: Long, val pending: Long? = null,
        val routingGeneration: Long = 0)
    // Protected by realtimeAuthorityLock. No secret, password or proof is retained.
    private val directRecoveries = mutableMapOf<Uuid, DirectRecovery>()
    private val directRecoveryRoutingGeneration = AtomicLong()
    @Volatile private var appliedPresenceRoutingGeneration = -1L
    @Volatile private var lastPresenceInput: List<PresenceInput>? = null // metadata only; proofs/passwords are never retained here
    @Volatile private var claimedInputs: Map<Uuid, PresenceInput> = emptyMap()
    @Volatile private var manualExitRequested = false
    @Volatile private var realtimeName = "Android"
    @Volatile private var initializationFailed = false
    @Volatile private var routes: Map<Uuid, HostedRouteMetadata> = emptyMap()
    @Volatile private var desiredToken: String? = null
    @Volatile private var lastUploadedToken: String? = null // private transient comparison only, never part of state
    // The native route latch covers cold restoration. Only accounts that predate this controller need late refresh.
    private val preexistingNativeProfiles = container.store.state.profiles.mapNotNull { profile ->
        profile.engineId?.let { profile.id to it }
    }.toMap()
    private val preexistingNativeIdentities = preexistingNativeProfiles.mapValues { container.holder.accountIdentity(it.value) }

    // "Move to device": the handoff endpoints bound to the current installation session, run one at a time on their own
    // worker (never under the realtime transport or operation locks, never on the intent queue). The listing and the
    // per-account peers are fetched at start and whenever an accepted sync moves the revision; listings go to the
    // process-owned coordinator (container.handoff), which runs the model on the intent queue.
    private val handoffEndpoints = object : org.dringg.app.core.handoff.HandoffEndpoints {
        private fun session() = realtimeSession?.takeIf { !manualExitRequested }
        override fun peers(accountId: String) = session()?.let { api.handoffPeers(it, accountId) } ?: org.dringg.app.core.handoff.HandoffFetch.failed()
        override fun list() = session()?.let { api.handoffList(it) } ?: org.dringg.app.core.handoff.HandoffFetch.failed()
        override fun offer(offer: org.dringg.app.core.handoff.HandoffOffer) = session()?.let { api.handoffOffer(it, offer) }
            ?: org.dringg.app.core.handoff.HandoffReply(org.dringg.app.core.handoff.HandoffStatus.Unreachable)
        override fun act(action: org.dringg.app.core.handoff.HandoffAction, handoffId: String) = session()?.let { api.handoffAct(it, action, handoffId) }
            ?: org.dringg.app.core.handoff.HandoffReply(org.dringg.app.core.handoff.HandoffStatus.Unreachable)
    }
    @OptIn(kotlinx.coroutines.ExperimentalCoroutinesApi::class)
    private val handoffClient = org.dringg.app.core.handoff.HandoffGatewayClient(handoffEndpoints, container.scope,
        Dispatchers.IO.limitedParallelism(1), realtimeClockMillis, { container.handoff.observe(it) }, { container.handoff.refreshInputs() },
        Dispatchers.IO.limitedParallelism(1)) // claims never queue behind a listing or peers refresh

    /** The gateway side of "Move to device" for the coordinator. Cheap reads; any thread. */
    val handoffGateway: org.dringg.app.core.handoff.HandoffGateway = object : org.dringg.app.core.handoff.HandoffGateway {
        override fun offer(offer: org.dringg.app.core.handoff.HandoffOffer, started: () -> Unit, done: (org.dringg.app.core.handoff.HandoffReply) -> Unit) =
            handoffClient.offer(offer, started, done)
        override fun act(action: org.dringg.app.core.handoff.HandoffAction, handoffId: String, done: (org.dringg.app.core.handoff.HandoffReply) -> Unit) =
            handoffClient.act(action, handoffId, done)
        override fun list(done: (List<org.dringg.app.core.handoff.HandoffRecord>?) -> Unit) = handoffClient.fetchList(done)
        override fun peers(accountId: String, done: (List<org.dringg.app.core.handoff.HandoffPeer>?) -> Unit) = handoffClient.fetchPeers(accountId, done)
        override fun view(): org.dringg.app.core.handoff.HandoffGatewayView {
            val session = realtimeSession
            val enrolled = session != null && _state.value.enrolled && !initializationFailed && !manualExitRequested
            return org.dringg.app.core.handoff.HandoffGatewayView(enrolled, session?.installationId.orEmpty(),
                if (enrolled) authorityGroups() else emptyMap(), enrolled && handoffClient.supported)
        }
    }

    init {
        require(visibleRefreshMillis > 0)
        container.handoff.gateway = handoffGateway
        // StateFlow may conflate a rapid disable/re-enable back to identical settings.
        // Record every profile mutation synchronously; the observer never waits or invokes native work.
        val stopRecoveryObservation = container.store.observe(Subscriber { old, new ->
            val before = old.profiles.associateBy { it.id }
            val after = new.profiles.associateBy { it.id }
            for (id in before.keys + after.keys) {
                if (before[id]?.settings != after[id]?.settings || before[id]?.engineId != after[id]?.engineId) {
                    directRecoveryProfileVersions.computeIfAbsent(id) { AtomicLong() }.incrementAndGet()
                    directRecoveryWake.trySend(Unit)
                }
            }
        })
        container.scope.coroutineContext[Job]?.invokeOnCompletion { stopRecoveryObservation() }
        container.scope.launch(Dispatchers.IO) {
            operationLock.withLock {
                try {
                    storage.removeDeprecatedDeviceSetup()
                    val savedSession = storage.session()
                    val enrolled = savedSession != null
                    _state.update { it.copy(enrolled = enrolled) }
                    val storedRoutes = storage.routes()
                    if (storedRoutes.values.any { !it.domain.equals(gatewayDomain, ignoreCase = true) }) {
                        throw HostedGatewayFailure(HostedGatewayProblem.Response)
                    }
                    if (storedRoutes.isNotEmpty() && !enrolled) throw HostedGatewayFailure(HostedGatewayProblem.Storage)
                    routes = storedRoutes
                    publishRealtimeSession(savedSession)
                    for (id in routes.keys.intersect(preexistingNativeProfiles.keys)) {
                        requestRefresh(setOf(id), preexistingNativeProfiles, onlyIfIdle = routes[id]?.localAvailabilityOnly == true,
                            expectedIdentities = preexistingNativeIdentities)
                    }
                    _state.value = HostedGatewayUiState(loaded = true, enrolled = enrolled,
                        pushEnabled = pushEnabled(), routed = routes.keys,
                        desiredEnabled = routes.mapValues { it.value.desiredEnabled },
                        pendingAvailability = routes.filterValues { it.pendingAvailability }.keys,
                        localAvailabilityOnly = routes.filterValues { it.localAvailabilityOnly }.keys,
                        awaitingReconfiguration = pendingRefresh.value.keys,
                        cleanupPending = storage.pendingTokenRemoval())
                } catch (error: HostedGatewayFailure) {
                    initializationFailed = true
                    _state.update { it.copy(loaded = true, problem = error.problem) }
                } catch (_: Exception) {
                    initializationFailed = true
                    _state.update { it.copy(loaded = true, problem = HostedGatewayProblem.Storage) }
                } finally {
                    // Native account creation waits only for local routing metadata, never a network request.
                    startupReady.countDown()
                }
                if (!initializationFailed && _state.value.enrolled && _state.value.cleanupPending) {
                    try { cleanupPushIfUnused() } catch (error: HostedGatewayFailure) { _state.update { it.copy(problem = error.problem) } }
                }
                if (!initializationFailed && _state.value.enrolled && pushEnabled() && !_state.value.cleanupPending) {
                    try { uploadToken() } catch (error: CancellationException) {
                        throw error
                    } catch (error: HostedGatewayFailure) {
                        _state.update { it.copy(problem = error.problem) }
                    } catch (_: Exception) {
                        _state.update { it.copy(problem = HostedGatewayProblem.Network) }
                    }
                }
            }
        }
        container.scope.launch {
            combine(container.store.stateFlow, _state) { state, hosted -> state to hosted }.first { (state, hosted) ->
                hosted.loaded && state.engine == EngineStatus.Running && state.liveCalls.isEmpty()
            }
            // One cold-start retry only. Failed network work stays explicit and never loops on its own state emissions.
            operation(showBusy = false) {
                // Running is published before Store.start finishes restoring accounts. Queue behind that restoration.
                val profiles = container.queue.submit { container.store.state.profiles }.await()
                for ((id, record) in routes.toMap()) {
                    val profile = profiles.find { it.id == id } ?: continue
                    if (record.pendingAvailability || profile.settings.enabled != record.desiredEnabled) {
                        changeAvailability(id, record.desiredEnabled)
                    }
                }
            }
        }
        container.scope.launch {
            combine(container.store.stateFlow, _state, container.holder.identityChanges) { app, hosted, _ ->
                RealtimeInputs(app.engine, app.network, app.profiles.map(::presenceInput),
                    app.profiles.map { it.id to app.registrationOf(it)?.registration }, hosted.routed, hosted.desiredEnabled,
                    hosted.pendingAvailability, hosted.awaitingReconfiguration)
            }.distinctUntilChanged().collect { refreshRealtimeInputs(); directRecoveryWake.trySend(Unit) }
        }
        container.scope.launch {
            var hadLiveCalls = false
            container.store.stateFlow.collect { state ->
                if (state.network == NetworkStatus.Offline) clearRealtime()
                val hasLiveCalls = state.liveCalls.isNotEmpty()
                if (hadLiveCalls && !hasLiveCalls) operation(showBusy = false) {
                    if (_state.value.pushRegistered) resumePendingSetups()
                }
                hadLiveCalls = hasLiveCalls
                directRecoveryWake.trySend(Unit)
            }
        }
        container.scope.launch {
            // Snapshot/heartbeat handling only wakes this worker. Native calls stay on the existing serial queue.
            for (ignored in directRecoveryWake) {
                try {
                    val pending = synchronized(realtimeAuthorityLock) { directRecoveries.filterValues { it.pending != null }.toMap() }
                    for ((id, request) in pending) container.queue.submit { attemptDirectRecovery(id, request) }.await()
                } catch (error: CancellationException) { throw error }
                catch (_: Exception) { /* Queue shutdown or a failed attempt never creates an automatic retry loop. */ }
            }
        }
        container.scope.launch {
            combine(container.store.stateFlow, pendingRefresh) { state, pending -> state to pending }
                .collect { (state, pending) ->
                    // A call parked by "Move to device" counts as live: re-adding its account would cost the retrieve.
                    if (pending.isEmpty() || state.engine != EngineStatus.Running || state.liveCalls.isNotEmpty() || container.handoff.holdsCall) return@collect
                    val completed = try {
                        container.queue.submit {
                            val latest = container.store.state
                            if (latest.engine != EngineStatus.Running || latest.liveCalls.isNotEmpty() || container.handoff.holdsCall) emptySet()
                            else pending.keys.filter { id ->
                                // combine may already have buffered an account-state emission with an older pending map.
                                if (pendingRefresh.value[id] != pending[id]) return@filter false
                                latest.profiles.find { it.id == id }?.let { profile ->
                                    val expected = pending[id]?.expectedNative
                                    if (expected != null && (profile.engineId != expected ||
                                            container.holder.accountIdentity(expected) != pending[id]?.expectedIdentity)) true
                                    else container.store.saveAccount(profile.settings, null, onlyIfIdle = pending[id]?.onlyIfIdle == true) == null
                                } ?: true
                            }.toSet()
                        }.await()
                    } catch (error: CancellationException) {
                        throw error
                    } catch (_: IllegalStateException) {
                        return@collect
                    }
                    if (completed.isNotEmpty()) pendingRefresh.update { latest ->
                        latest.filterNot { (id, version) -> id in completed && pending[id] == version }
                    }
                    publishReconfiguration()
                }
        }
    }

    fun isRouted(id: Uuid): Boolean = routes.containsKey(id)

    /** Runs only while the process is scheduled. Suspended phones remain eligible for the gateway's push fallback.
     * One-second held HTTPS requests keep connection work off the native queue and never need a foreground service.
     */
    @Synchronized
    fun startRealtime(deviceName: String): Job {
        realtimeJob?.takeIf { it.isActive }?.let { return it }
        val name = boundedLabel(deviceName).ifBlank { "Android" }
        realtimeName = name
        return container.scope.launch(Dispatchers.IO) {
            if (manualExitRequested) return@launch
            val maintenance = launch(Dispatchers.IO) { maintainPresenceAccounts() }
            var after: Long? = null
            var currentInstallation: String? = null
            var offlineWithdrawn: String? = null
            var retryMillis = 250L
            try {
                while (true) {
                    coroutineContext.ensureActive()
                    while (realtimeWake.tryReceive().isSuccess) { /* coalesce native/profile changes */ }
                    var requestGeneration = realtimeInputGeneration.get()
                    try {
                        // Heartbeats never wait behind provider/token/route RPCs or secure-presence maintenance.
                        val session = realtimeSession.takeIf { _state.value.loaded && !initializationFailed }
                        if (session == null) {
                            after = null; currentInstallation = null
                            clearRealtime()
                            awaitRealtimeWake(500)
                            continue
                        }
                        if (container.store.state.network == NetworkStatus.Offline) {
                            clearRealtime()
                            after = null
                            if (offlineWithdrawn != session.installationId) {
                                offlineWithdrawn = session.installationId
                                // Keep enabled intent/token for suspended-phone push fallback; only readiness is withdrawn.
                                try { synchronizeRealtime(session, name, emptySet(), null, ringingReadiness().second) }
                                catch (error: CancellationException) { throw error }
                                catch (_: Exception) {}
                            }
                            awaitRealtimeWake(500)
                            continue
                        }
                        offlineWithdrawn = null
                        if (session.installationId != currentInstallation) {
                            after = null; currentInstallation = session.installationId
                        }
                        refreshRealtimeInputs()
                        requestGeneration = realtimeInputGeneration.get()
                        val (ready, enabled) = ringingReadiness()
                        val observation = synchronizeRealtime(session, name, ready, after, enabled)
                        coroutineContext.ensureActive()
                        refreshRealtimeInputs()
                        val accepted = requestGeneration == realtimeInputGeneration.get() && acceptRealtimeSnapshot(session, observation)
                        if (!accepted) { after = null; continue }
                        after = observation.snapshot.revision
                        retryMillis = 250
                        // Avoid a tight loop with immediate snapshots and synthetic/test transports.
                        awaitRealtimeWake(50)
                    } catch (error: CancellationException) { throw error }
                    catch (error: Exception) {
                        after = null
                        if (error is HostedGatewayFailure && error.problem == HostedGatewayProblem.Busy) continue
                        if (requestGeneration != realtimeInputGeneration.get()) { retryMillis = 250; continue }
                        expireRealtimeOnResume()
                        awaitRealtimeWake(retryMillis)
                        retryMillis = (retryMillis * 2).coerceAtMost(1_000)
                    }
                }
            } finally { maintenance.cancel() }
        }.also { realtimeJob = it }
    }

    private suspend fun maintainPresenceAccounts() {
        var retryMillis = 500L
        while (true) {
            coroutineContext.ensureActive()
            while (presenceWake.tryReceive().isSuccess) { /* one authoritative account replacement */ }
            try {
                val cached = realtimeSession.takeIf { _state.value.loaded && !initializationFailed &&
                    container.store.state.network != NetworkStatus.Offline && !manualExitRequested }
                val session = cached ?: operationLock.withLock {
                    val app = container.store.state
                    if (!_state.value.loaded || initializationFailed || app.network == NetworkStatus.Offline || manualExitRequested) null
                    else {
                        if (!_state.value.enrolled && app.engine == EngineStatus.Running && app.profiles.isNotEmpty()) ensureEnrollment()
                        realtimeSession
                    }
                }
                if (session != null) reconcilePresenceAccounts(session)
                retryMillis = 500
                withTimeoutOrNull(500) { presenceWake.receive() }
            } catch (error: CancellationException) { throw error }
            catch (_: Exception) {
                withTimeoutOrNull(retryMillis) { presenceWake.receive() }
                retryMillis = (retryMillis * 2).coerceAtMost(2_000)
            }
        }
    }

    private fun publishRealtimeSession(session: HostedGatewaySession?) = synchronized(realtimeAuthorityLock) {
        if (realtimeSession?.installationId != session?.installationId) {
            clearRealtime()
            acceptedRealtimeRevision = -1
            acceptedRealtimeRequestStarted = -1
            acceptedRealtimeInputGeneration = -1
            presenceBindings = emptyMap(); claimedInputs = emptyMap(); lastPresenceInput = null
            directRecoveries.clear()
            directRecoveryRoutingGeneration.set(0); appliedPresenceRoutingGeneration = -1
        }
        realtimeSession = session
        ownInstallation = session?.installationId
        requestRealtimeRefresh()
    }

    private fun requestRealtimeRefresh() {
        realtimeInputGeneration.incrementAndGet()
        realtimeWake.trySend(Unit)
        presenceWake.trySend(Unit)
    }

    private fun refreshRealtimeInputs() = synchronized(realtimeInputLock) {
        val app = container.store.state
        val hosted = _state.value
        val latest = RealtimeInputs(app.engine, app.network, app.profiles.map(::presenceInput),
            app.profiles.map { it.id to app.registrationOf(it)?.registration }, hosted.routed, hosted.desiredEnabled,
            hosted.pendingAvailability, hosted.awaitingReconfiguration)
        if (latest != observedRealtimeInputs) {
            observedRealtimeInputs = latest
            requestRealtimeRefresh()
            pruneRealtimeProjection()
        }
    }

    private suspend fun awaitRealtimeWake(millis: Long) { withTimeoutOrNull(millis) { realtimeWake.receive() } }
    private data class RealtimeObservation(val snapshot: HostedRealtimeSnapshot, val started: Long, val received: Long, val renewsLease: Boolean)
    private suspend fun synchronizeRealtime(session: HostedGatewaySession, name: String, ready: Set<String>, after: Long?, enabled: Set<String>) =
        realtimeTransportLock.withLock {
            refreshRealtimeInputs()
            if (!manualExitRequested && ringingReadiness() != (ready to enabled))
                throw HostedGatewayFailure(HostedGatewayProblem.Busy)
            val started = realtimeClockMillis()
            val snapshot = api.realtimeSync(session, name, ready, after, enabled, gatewayReadiness(ready))
            RealtimeObservation(snapshot, started, realtimeClockMillis(), true)
        }

    private fun requestMasterPreference(session: HostedGatewaySession, remote: String, receiveHere: Boolean): RealtimeObservation {
        val started = realtimeClockMillis()
        val snapshot = api.setMasterPreference(session, remote, receiveHere)
        return RealtimeObservation(snapshot, started, realtimeClockMillis(), false)
    }

    private fun gatewayReadiness(ready: Set<String>): Set<String> {
        val app = container.store.state
        return app.profiles.filter { profile ->
            profile.settings.enabled && app.registrationOf(profile)?.registration == RegistrationState.Registered
        }.mapNotNull { verifiedNativeRoute(it)?.remoteId }.filter { it in ready }.toSet()
    }

    private fun verifiedNativeRoute(profile: org.dringg.app.core.state.AccountProfile): HostedRouteMetadata? {
        val route = routes[profile.id] ?: return null
        val binding = currentProofBinding(profile)
        if (binding != null && binding.remoteId != route.remoteId) return null
        val applied = presenceInput(profile).nativeIdentity?.gateway ?: return null
        return route.takeIf { applied.accountId == route.remoteId && applied.username == route.username && applied.domain.equals(route.domain, true) }
    }

    private fun acceptedGroup(profile: org.dringg.app.core.state.AccountProfile): String? {
        if (profile.id in routes) return verifiedNativeRoute(profile)?.remoteId
        return currentProofBinding(profile)?.remoteId
    }

    private fun currentProofBinding(profile: org.dringg.app.core.state.AccountProfile): HostedPresenceAccount? =
        presenceBindings[profile.id]?.takeIf { claimedInputs[profile.id] == presenceInput(profile) }

    private fun desiredGroup(profile: org.dringg.app.core.state.AccountProfile): String? {
        val route = routes[profile.id] ?: return acceptedGroup(profile)
        val binding = currentProofBinding(profile)
        return route.remoteId.takeIf { binding == null || binding.remoteId == route.remoteId }
    }

    private fun authorityGroups(): Map<Uuid, String> = container.store.state.profiles.mapNotNull { profile -> acceptedGroup(profile)?.let { profile.id to it } }.toMap()

    private fun pruneRealtimeProjection() = synchronized(realtimeAuthorityLock) {
        pruneDirectRecoveryIdentities()
        val authority = incomingAuthority ?: return@synchronized
        val groups = authorityGroups()
        val retained = authority.groups.filter { (id, remote) -> groups[id] == remote }
        if (retained == authority.groups) return@synchronized
        val masters = authority.masters.filterKeys { it in retained }
        incomingAuthority = authority.copy(masters = masters, groups = retained)
        _state.update { it.copy(masterDevices = masters, readyAccounts = it.readyAccounts.intersect(retained.keys)) }
    }

    private fun clearRealtime() = synchronized(realtimeAuthorityLock) {
        container.handoff.refreshInputs() // the devices are no longer known online
        realtimeGeneration.incrementAndGet()
        incomingAuthority = null
        realtimeExpiresAt.set(0)
        realtimeHeartbeatDeadline.set(0)
        _state.update { it.copy(realtimeConnected = false, masterDevices = emptyMap(), readyAccounts = emptySet()) }
    }

    private fun ringingReadiness(): Pair<Set<String>, Set<String>> {
        val app = container.store.state
        val groups = authorityGroups()
        val enabledProfiles = app.profiles.filter { profile ->
            profile.settings.enabled && routes[profile.id]?.desiredEnabled != false
        }
        // Stored hosted intent retains push fallback while its native engine is asleep; it never proves readiness.
        val enabled = enabledProfiles.mapNotNull(::desiredGroup).toSet()
        val withheld = (pendingRefresh.value.keys + adoptingRoutes).flatMap { id -> listOfNotNull(routes[id]?.remoteId, presenceBindings[id]?.remoteId) }.toSet()
        val ready = if (app.engine != EngineStatus.Running || app.network == NetworkStatus.Offline) emptySet()
        else enabledProfiles.filter { profile ->
            routes[profile.id]?.pendingAvailability != true && profile.id !in _state.value.awaitingReconfiguration &&
                presenceInput(profile).nativeIdentity != null &&
                app.registrationOf(profile)?.registration == RegistrationState.Registered
        }.mapNotNull { groups[it.id] }.filterNot { it in withheld }.toSet()
        return ready to enabled
    }

    /** Never waits for maintenance. Mutation revisions and request ages fence delayed held responses. */
    private fun acceptRealtimeSnapshot(session: HostedGatewaySession, observation: RealtimeObservation): Boolean = synchronized(realtimeAuthorityLock) {
        val snapshot = observation.snapshot
        if (manualExitRequested || realtimeSession?.installationId != session.installationId || !_state.value.enrolled ||
            container.store.state.network == NetworkStatus.Offline || snapshot.revision < acceptedRealtimeRevision) return@synchronized false
        val now = realtimeClockMillis()
        if (observation.started < 0 || observation.received < observation.started || now < observation.received || snapshot.leaseSeconds !in 1..60)
            return@synchronized false
        val groups = authorityGroups()
        val masters = groups.mapValues { (_, remote) -> snapshot.accounts.find { it.accountId == remote }?.master }
        if (snapshot.revision == acceptedRealtimeRevision && observation.started < acceptedRealtimeRequestStarted) {
            // A newer heartbeat may already confirm this exact mutation. Acknowledge it without moving any deadline.
            val current = incomingAuthority
            return@synchronized current != null && current.groups == groups && current.masters == masters &&
                RealtimeLeasePolicy.isFresh(now, current.observed, current.deadline)
        }
        val deadline = RealtimeLeasePolicy.deadline(observation.started, observation.received, snapshot.leaseSeconds)
            ?.let { if (observation.renewsLease) it else minOf(it, realtimeHeartbeatDeadline.get()) }
        if (deadline == null || !RealtimeLeasePolicy.isFresh(now, observation.received, deadline)) {
            if (!RealtimeLeasePolicy.isFresh(now, realtimeObservedAt.get(), realtimeExpiresAt.get())) clearRealtime()
            return@synchronized false
        }
        acceptedRealtimeRevision = snapshot.revision
        acceptedRealtimeRequestStarted = observation.started
        acceptedRealtimeInputGeneration = realtimeInputGeneration.get()
        // Only a gateway that sends handoff_revision gets handoff requests: the listing when that revision moves (never on
        // the global revision); devices are fetched by the Move sheet only. Never blocks here.
        // Only a sync answer speaks for the capability (it alone carries the handoff header and field); the answer to the
        // main-receiver request ("master") never changes it.
        if (observation.renewsLease) handoffClient.observe(snapshot.handoffRevision, groups.values, observation.started)
        realtimeObservedAt.set(observation.received)
        realtimeExpiresAt.set(deadline)
        if (observation.renewsLease) realtimeHeartbeatDeadline.set(deadline)
        val generation = realtimeGeneration.incrementAndGet()
        realtimeExpiry?.cancel()
        realtimeExpiry = container.scope.launch {
            delay((deadline - now).coerceAtLeast(1))
            synchronized(realtimeAuthorityLock) {
                if (realtimeGeneration.get() == generation &&
                    !RealtimeLeasePolicy.isFresh(realtimeClockMillis(), realtimeObservedAt.get(), realtimeExpiresAt.get())) clearRealtime()
            }
        }
        val ready = ringingReadiness().first
        incomingAuthority = IncomingAuthority(observation.received, deadline, session.installationId, masters, groups)
        val liveStatuses = mutableMapOf<Uuid, HostedAccountStatus>()
        val nowSeconds = statusClockSeconds()
        for ((id, remoteId) in groups) {
            val route = routes[id] ?: continue
            val account = snapshot.accounts.find { it.accountId == remoteId } ?: continue
            val providerStatus = account.providerStatus ?: continue
            statusReceivedAt[id] = nowSeconds
            val previous = _state.value.accountStatuses[id]
            liveStatuses[id] = HostedAccountStatus(
                remoteId = remoteId,
                revision = maxOf(route.revision, previous?.revision ?: route.revision),
                desiredEnabled = route.desiredEnabled,
                providerStatus = providerStatus,
                observedAt = account.observedAt,
                configurationReady = previous?.configurationReady ?: true,
            )
        }
        _state.update { ui -> ui.copy(realtimeConnected = true, presenceAccounts = presenceBindings.keys,
            installationId = session.installationId, readyAccounts = groups.filterValues { it in ready }.keys,
            masterDevices = masters,
            accountStatuses = if (liveStatuses.isEmpty()) ui.accountStatuses else ui.accountStatuses + liveStatuses,
            masterChangeProblems = ui.masterChangeProblems.filterNot { (id, _) ->
                latestMasterModes[id] == true && id !in ui.pendingMasterChanges && masters[id]?.installationId == session.installationId
            }) }
        expireStatuses()
        observeDirectRecovery(session, snapshot, groups)
        directRecoveryWake.trySend(Unit)
        true
    }

    /** Only proof-bound, enabled provider accounts with the same applied native lifetime qualify. */
    private fun directRecoveryIdentity(id: Uuid, session: HostedGatewaySession): DirectRecoveryIdentity? {
        val profile = container.store.state.profiles.find { it.id == id } ?: return null
        if (!profile.settings.enabled || id in routes) return null
        val input = presenceInput(profile)
        val native = input.nativeId ?: return null
        if (input.nativeIdentity == null || input.nativeIdentity.gateway != null || container.holder.isGatewayRoutedAccount(native)) return null
        val binding = currentProofBinding(profile)?.takeUnless { it.gateway } ?: return null
        return DirectRecoveryIdentity(session.installationId, session.tenantId, binding.remoteId, input,
            directRecoveryProfileVersions[id]?.get() ?: 0)
    }

    private fun pruneDirectRecoveryIdentities() {
        val session = realtimeSession
        directRecoveries.entries.removeAll { (id, request) ->
            session == null || directRecoveryIdentity(id, session) != request.identity
        }
    }

    // First observation, even nonzero, is a baseline. Only a later increase can
    // request a repair; missing/decreased epochs or identity changes rebaseline.
    private fun observeDirectRecovery(session: HostedGatewaySession, snapshot: HostedRealtimeSnapshot, groups: Map<Uuid, String>) {
        pruneDirectRecoveryIdentities()
        for (id in groups.keys + directRecoveries.keys.toSet()) {
            val identity = directRecoveryIdentity(id, session)
            val account = snapshot.accounts.find { it.accountId == groups[id] }
            val epoch = account?.directRegistrationEpoch
            if (identity == null || groups[id] != identity.remote || epoch == null || epoch < 0) {
                directRecoveries.remove(id); continue
            }
            val previous = directRecoveries[id]
            val ownMaster = account.master?.installationId == session.installationId
            directRecoveries[id] = when {
                previous == null || previous.identity != identity || epoch < previous.epoch -> DirectRecovery(identity, epoch)
                epoch > previous.epoch && ownMaster -> {
                    // A withdrawal may accompany a routing-plan change. Refresh the proof-bound group mode before repairing.
                    val routingGeneration = directRecoveryRoutingGeneration.incrementAndGet()
                    requestRealtimeRefresh()
                    DirectRecovery(identity, epoch, epoch, routingGeneration)
                }
                epoch > previous.epoch -> DirectRecovery(identity, epoch)
                !ownMaster -> previous.copy(pending = null)
                else -> previous
            }
        }
    }

    /** Executes on container.queue; no save, removal, flag edit or global network recovery is permitted here. */
    private fun attemptDirectRecovery(id: Uuid, request: DirectRecovery) {
        // Refresh outside authorityLock: the input collector takes inputLock before authorityLock.
        refreshRealtimeInputs()
        val native = synchronized(realtimeAuthorityLock) {
            val current = directRecoveries[id]
            val session = realtimeSession
            if (!container.scope.isActive || manualExitRequested || session == null || current != request || current.pending == null) return@synchronized null
            if (directRecoveryIdentity(id, session) != request.identity) { directRecoveries.remove(id); return@synchronized null }
            val app = container.store.state
            val ui = _state.value
            val authority = incomingAuthority ?: return@synchronized null
            if (app.engine != EngineStatus.Running || app.network != NetworkStatus.Online || app.liveCalls.isNotEmpty() ||
                ui.busy || id in ui.pendingMasterChanges || id in ui.setupPending || id in ui.pendingAvailability ||
                id in ui.awaitingReconfiguration || id in adoptingRoutes || !ui.realtimeConnected || !ui.enrolled ||
                acceptedRealtimeInputGeneration != realtimeInputGeneration.get() || authority.installation != session.installationId ||
                appliedPresenceRoutingGeneration < request.routingGeneration ||
                authority.groups[id] != request.identity.remote || authority.masters[id]?.installationId != session.installationId ||
                !RealtimeLeasePolicy.isFresh(realtimeClockMillis(), authority.observed, authority.deadline)) return@synchronized null
            val profile = app.profiles.find { it.id == id } ?: return@synchronized null
            if (app.registrationOf(profile)?.registration == RegistrationState.InProgress) return@synchronized null
            // Consume before synchronous registration callbacks can wake the collector again.
            directRecoveries[id] = current.copy(pending = null)
            request.identity.input.nativeId
        } ?: return
        container.store.setRegistered(true, native)
    }

    fun receiveCallsHere(id: Uuid): Job = changeMasterPreference(id, true)
    fun useAutomaticRinging(id: Uuid): Job = changeMasterPreference(id, false)

    private fun changeMasterPreference(id: Uuid, receiveHere: Boolean): Job = synchronized(masterRequestLock) {
        if (id in _state.value.pendingMasterChanges) return@synchronized Job().apply { complete() }
        latestMasterModes = latestMasterModes + (id to receiveHere)
        _state.update { it.copy(pendingMasterChanges = it.pendingMasterChanges + id,
            masterChangeProblems = it.masterChangeProblems - id) }
        container.scope.launch(Dispatchers.IO) {
            try {
                var adoption: MasterRouteAdoption? = null
                operationLock.withLock {
                    if (manualExitRequested) return@withLock
                    val now = realtimeClockMillis()
                    if (!_state.value.realtimeConnected || !RealtimeLeasePolicy.isFresh(now, realtimeObservedAt.get(), realtimeExpiresAt.get()))
                        throw HostedGatewayFailure(HostedGatewayProblem.Network)
                    val session = requireSession()
                    val inputs = masterMutationInputs(id)
                    val remote = inputs.remote
                    val ready = inputs.ready
                    val enabled = inputs.enabled
                    if (receiveHere && remote !in ready) throw HostedGatewayFailure(HostedGatewayProblem.DeviceNotReady)
                    // Renew this device's exact current readiness before requesting a persistent preference.
                    val heartbeat = synchronizeRealtime(session, realtimeName, ready, null, enabled)
                    verifyMasterMutationInputs(id, inputs)
                    if (!acceptRealtimeSnapshot(session, heartbeat)) throw HostedGatewayFailure(HostedGatewayProblem.Network)
                    if (receiveHere && remote !in ringingReadiness().first) throw HostedGatewayFailure(HostedGatewayProblem.DeviceNotReady)
                    val snapshot = try { requestMasterPreference(session, remote, receiveHere) }
                    catch (error: HostedGatewayFailure) {
                        verifyMasterMutationInputs(id, inputs)
                        if (!receiveHere || error.problem != HostedGatewayProblem.GatewayRouteRequired || id in routes) throw error
                        adoption = MasterRouteAdoption(session, remote, adoptExistingRouteForRinging(id, remote, session))
                        null
                    }
                    if (snapshot != null) {
                        verifyMasterMutationInputs(id, inputs)
                        acceptMasterPreferenceResponse(session, snapshot, remote, receiveHere)
                    }
                }
                adoption?.let { request ->
                    // Waiting for calls/REGISTER must not block heartbeat observations or another device's new master.
                    awaitExistingRouteRegistration(id, request.original)
                    operationLock.withLock {
                        if (manualExitRequested || storage.session()?.installationId != request.session.installationId ||
                            routes[id]?.remoteId != request.remote || container.store.state.profiles.find { it.id == id }?.settings != request.original.settings)
                            throw HostedGatewayFailure(HostedGatewayProblem.Conflict)
                        val inputs = masterMutationInputs(id)
                        if (request.remote !in inputs.ready) throw HostedGatewayFailure(HostedGatewayProblem.DeviceNotReady)
                        val heartbeat = synchronizeRealtime(request.session, realtimeName, inputs.ready, null, inputs.enabled)
                        verifyMasterMutationInputs(id, inputs)
                        if (!acceptRealtimeSnapshot(request.session, heartbeat))
                            throw HostedGatewayFailure(HostedGatewayProblem.Network)
                        val snapshot = requestMasterPreference(request.session, request.remote, true)
                        verifyMasterMutationInputs(id, inputs)
                        acceptMasterPreferenceResponse(request.session, snapshot, request.remote, true)
                    }
                }
            } catch (error: CancellationException) { throw error }
            catch (error: HostedGatewayFailure) {
                if (error.problem == HostedGatewayProblem.Unauthorized) clearRealtime()
                else if (error.problem == HostedGatewayProblem.Network) expireRealtimeOnResume()
                _state.update { it.copy(masterChangeProblems = it.masterChangeProblems + (id to error.problem)) }
            }
            catch (_: Exception) { expireRealtimeOnResume(); _state.update { it.copy(masterChangeProblems = it.masterChangeProblems + (id to HostedGatewayProblem.Network)) } }
            finally { _state.update { it.copy(pendingMasterChanges = it.pendingMasterChanges - id) } }
        }
    }

    private class MasterRouteAdoption(val session: HostedGatewaySession, val remote: String,
        val original: PresenceInput)

    private data class MasterMutationInputs(val profile: PresenceInput, val registration: RegistrationState?, val remote: String,
        val route: HostedRouteMetadata?, val binding: Pair<Uuid, String>, val engine: EngineStatus, val network: NetworkStatus,
        val ready: Set<String>, val enabled: Set<String>, val gatewayReady: Set<String>, val generation: Long)

    private fun masterMutationInputs(id: Uuid): MasterMutationInputs {
        // Account events can arrive before the flow collector resumes. Record their generation synchronously too.
        refreshRealtimeInputs()
        val app = container.store.state
        val profile = app.profiles.find { it.id == id } ?: throw HostedGatewayFailure(HostedGatewayProblem.DeviceNotReady)
        val remote = acceptedGroup(profile) ?: throw HostedGatewayFailure(HostedGatewayProblem.DeviceNotReady)
        val readiness = ringingReadiness()
        return MasterMutationInputs(presenceInput(profile), app.registrationOf(profile)?.registration,
            remote, routes[id], id to remote, app.engine, app.network,
            readiness.first, readiness.second, gatewayReadiness(readiness.first), realtimeInputGeneration.get())
    }

    private fun verifyMasterMutationInputs(id: Uuid, expected: MasterMutationInputs) {
        if (manualExitRequested) throw CancellationException("Calling is stopping")
        if (runCatching { masterMutationInputs(id) }.getOrNull() != expected) {
            synchronized(realtimeAuthorityLock) {
                if (acceptedRealtimeInputGeneration != realtimeInputGeneration.get() ||
                    !RealtimeLeasePolicy.isFresh(realtimeClockMillis(), realtimeObservedAt.get(), realtimeExpiresAt.get())) clearRealtime()
            }
            realtimeWake.trySend(Unit)
            presenceWake.trySend(Unit)
            throw HostedGatewayFailure(HostedGatewayProblem.Conflict)
        }
    }

    private fun acceptMasterPreferenceResponse(session: HostedGatewaySession, observation: RealtimeObservation, remote: String, receiveHere: Boolean) {
        if (!acceptRealtimeSnapshot(session, observation)) throw HostedGatewayFailure(HostedGatewayProblem.Conflict)
        if (receiveHere && observation.snapshot.accounts.find { it.accountId == remote }?.master?.installationId != session.installationId)
            throw HostedGatewayFailure(HostedGatewayProblem.DeviceNotReady)
    }

    /** Explicit Receive-here only: attach this member's generated credentials without uploading/enabling a provider. */
    private suspend fun adoptExistingRouteForRinging(id: Uuid, remote: String, session: HostedGatewaySession): PresenceInput {
        val original = container.store.state.profiles.find { it.id == id }
            ?: throw HostedGatewayFailure(HostedGatewayProblem.DeviceNotReady)
        val originalInput = presenceInput(original)
        adoptingRoutes = adoptingRoutes + id
        publishReconfiguration()
        try {
            val withdrawn = ringingReadiness()
            if (!acceptRealtimeSnapshot(session, synchronizeRealtime(session, realtimeName, withdrawn.first, null, withdrawn.second)))
                throw HostedGatewayFailure(HostedGatewayProblem.Network)
            val response = api.existingAccountRoute(session, remote)
            val created = HostedCreatedAccount(response.remoteId, response.revision, response.route, localAvailabilityOnly = true)
            if (created.remoteId != remote || !created.route.desiredEnabled || !created.route.domain.equals(gatewayDomain, ignoreCase = true))
                throw HostedGatewayFailure(HostedGatewayProblem.Response)
            container.queue.submit {
                if (manualExitRequested || container.store.state.profiles.find { it.id == id }?.let(::presenceInput) != originalInput)
                    throw HostedGatewayFailure(HostedGatewayProblem.Conflict)
                storage.saveRoute(id, created)
                storage.saveAvailability(id, true, false)
                routes = routes + (id to HostedRouteMetadata(id, remote, created.revision, created.route.username, created.route.domain, localAvailabilityOnly = true))
                publishRoutes()
            }.await()
            requestRefresh(setOf(id), originalInput.nativeId?.let { mapOf(id to it) }.orEmpty(), onlyIfIdle = true,
                expectedIdentities = mapOf(id to originalInput.nativeIdentity))
        } finally { adoptingRoutes = adoptingRoutes - id; publishReconfiguration() }
        return originalInput
    }

    private suspend fun awaitExistingRouteRegistration(id: Uuid, original: PresenceInput) {
        val registered = withTimeoutOrNull(30_000) {
            combine(container.store.stateFlow, pendingRefresh, container.holder.identityChanges) { _, _, _ ->
                container.store.state to pendingRefresh.value
            }
                .first { (app, pending) ->
                    val profile = app.profiles.find { it.id == id }
                    manualExitRequested || app.network == NetworkStatus.Offline || profile == null ||
                        profile.settings != original.settings ||
                        (id !in pending && presenceInput(profile).nativeIdentity != null && presenceInput(profile) != original &&
                            app.registrationOf(profile)?.registration == RegistrationState.Registered)
                }.first
        }
        if (manualExitRequested) throw CancellationException("Calling is stopping")
        val profile = registered?.profiles?.find { it.id == id }
        if (registered == null || profile == null || profile.settings != original.settings || registered.network == NetworkStatus.Offline ||
            presenceInput(profile) == original || verifiedNativeRoute(profile) == null || registered.registrationOf(profile)?.registration != RegistrationState.Registered) {
            throw HostedGatewayFailure(if (container.store.state.liveCalls.isNotEmpty()) HostedGatewayProblem.CallInProgress else HostedGatewayProblem.DeviceNotReady)
        }
    }

    /** Only a fresh authoritative decision can silence a newly arriving provider fork. Existing calls are preserved. */
    fun acceptsIncoming(id: Uuid): Boolean {
        val authority = incomingAuthority ?: return true
        val now = realtimeClockMillis()
        if (!RealtimeLeasePolicy.isFresh(now, authority.observed, authority.deadline)) return true
        val master = authority.masters[id] ?: return true
        val profile = container.store.state.profiles.find { it.id == id } ?: return true
        if (authority.groups[id] != acceptedGroup(profile)) return true
        return master.installationId == authority.installation
    }

    /** Automatically identifies saved accounts; it never changes their native route or uploads provider credentials. */
    private suspend fun reconcilePresenceAccounts(session: HostedGatewaySession) {
        val input = container.store.state.profiles.map(::presenceInput)
        val routingGeneration = directRecoveryRoutingGeneration.get()
        if (input == lastPresenceInput && appliedPresenceRoutingGeneration == routingGeneration) return
        val claims = container.queue.submit {
            if (manualExitRequested) throw CancellationException("Calling is stopping")
            val current = container.store.state.profiles.map(::presenceInput)
            if (current != input) throw HostedGatewayFailure(HostedGatewayProblem.Busy)
            val identified = current.filter { it.settings.hasPassword }
            if (identified.size > 3) throw HostedGatewayFailure(HostedGatewayProblem.UnsupportedSettings)
            identified.map { account ->
                val password = container.secrets.password(account.settings.id)
                    ?: throw HostedGatewayFailure(HostedGatewayProblem.PasswordRequired)
                HostedPresenceClaim(account.settings.id, boundedLabel(account.settings.title), AccountPresenceProof.derive(account.settings, password))
            }
        }.await()
        val linked = api.replacePresenceAccounts(session, claims)
        coroutineContext.ensureActive()
        synchronized(realtimeAuthorityLock) {
            if (manualExitRequested || realtimeSession?.installationId != session.installationId ||
                container.store.state.profiles.map(::presenceInput) != input) {
                throw HostedGatewayFailure(HostedGatewayProblem.Busy)
            }
            val previousGroups = authorityGroups()
            presenceBindings = linked.associateBy { it.account }
            claimedInputs = input.associateBy { it.settings.id }
            lastPresenceInput = input
            // Generation zero is ordinary legacy reconciliation; keep its existing master-request semantics.
            val routingChanged = routingGeneration > 0 && appliedPresenceRoutingGeneration != routingGeneration
            appliedPresenceRoutingGeneration = routingGeneration
            _state.update { it.copy(presenceAccounts = presenceBindings.keys) }
            pruneRealtimeProjection()
            if (routingChanged || previousGroups != authorityGroups()) requestRealtimeRefresh()
            else realtimeWake.trySend(Unit)
        }
    }

    fun beginManualExit() {
        manualExitRequested = true
        handoffClient.stop()
        realtimeJob?.cancel()
        realtimeExpiry?.cancel()
        clearRealtime()
        val cancel = api.pendingRealtimeWaitCancellation()
        if (cancel != null) container.scope.launch(Dispatchers.IO) { runCatching { cancel() } }
    }

    /** Only this device relinquishes ringing and wake delivery. Never pause or delete the shared account. */
    suspend fun releaseForManualExit() {
        beginManualExit()
        val session = realtimeSession ?: return
        coroutineScope {
            launch(Dispatchers.IO) {
                try { synchronizeRealtime(session, realtimeName, emptySet(), null, emptySet()) }
                catch (error: CancellationException) { throw error }
                catch (_: Exception) {}
            }
            launch(Dispatchers.IO) { runCatching { api.deleteToken(session) } }
        }
    }

    /** Android can suspend both the HTTP loop and its watchdog; check the lease before showing resumed UI. */
    fun expireRealtimeOnResume() {
        if (!RealtimeLeasePolicy.isFresh(realtimeClockMillis(), realtimeObservedAt.get(), realtimeExpiresAt.get())) clearRealtime()
    }

    fun desiredEnabled(id: Uuid): Boolean? = routes[id]?.desiredEnabled
    fun requiresHostedCleanup(id: Uuid): Boolean = !_state.value.loaded || initializationFailed || isRouted(id) || id in _state.value.setupPending

    /** The native adapter calls this on its serial IO path; an unreadable routed secret never silently falls back. */
    fun route(config: AccountConfiguration): GatewayRoute? {
        if (manualExitRequested) throw EngineException.fromStatus(2, "Calling is stopped until the app is reopened")
        val id = config.uuid ?: return null
        val ready = try { startupReady.await(5, TimeUnit.SECONDS) } catch (_: InterruptedException) {
            Thread.currentThread().interrupt()
            false
        }
        if (!ready || initializationFailed) unavailableRoute()
        if (!isRouted(id)) return null
        return try {
            storage.route(id)?.takeIf { it.domain.equals(gatewayDomain, ignoreCase = true) }
                ?: throw HostedGatewayFailure(HostedGatewayProblem.Storage)
        } catch (_: Exception) {
            unavailableRoute()
        }
    }

    /** Native automatic setup seam; normal callers are the saved-account realtime loop. */
    fun connectRealtime() = operation { ensureEnrollment() }

    fun startPush() = operation {
        startPushNow()
    }

    private fun startPushNow() {
        requireSession()
        if (!enablePush()) throw HostedGatewayFailure(HostedGatewayProblem.NotificationsRequired)
        storage.setPendingTokenRemoval(false)
        _state.update { it.copy(pushEnabled = true, cleanupPending = false) }
        uploadToken() // A token still being issued is pending, not a failed enrollment.
    }

    /** Called only after the account-specific provider credential consent. Device setup is automatic, not a second signup. */
    fun enableAccount(id: Uuid) = operation {
        requireNoLiveCalls()
        if (isRouted(id) || id in pendingSetups) return@operation
        val profile = container.store.state.profiles.find { it.id == id }
            ?: throw HostedGatewayFailure(HostedGatewayProblem.Rejected)
        pendingSetups[id] = ConsentedSetup(profile.settings, profile.engineId, presenceInput(profile).nativeIdentity, System.nanoTime() + 120_000_000_000L)
        _state.update { it.copy(setupPending = pendingSetups.keys.toSet()) }
        setupExpiry[id] = container.scope.launch(Dispatchers.IO) {
            delay(120_000)
            operationLock.withLock { clearSetup(id) }
        }
        try { completeSetup(id) } catch (error: Exception) { clearSetup(id); throw error }
    }

    private suspend fun completeSetup(id: Uuid) {
        val consent = pendingSetups[id] ?: return
        val profile = container.store.state.profiles.find { it.id == id }
            ?: throw HostedGatewayFailure(HostedGatewayProblem.Rejected)
        if (profile.settings != consent.settings || profile.engineId != consent.nativeId || presenceInput(profile).nativeIdentity != consent.nativeIdentity || System.nanoTime() >= consent.expires) {
            throw HostedGatewayFailure(HostedGatewayProblem.Conflict)
        }
        val original = profile.settings
        if (!original.hasPassword) throw HostedGatewayFailure(HostedGatewayProblem.PasswordRequired)
        ensureEnrollment()
        if (!enablePush()) throw HostedGatewayFailure(HostedGatewayProblem.NotificationsRequired)
        _state.update { it.copy(pushEnabled = true) }
        if (!uploadToken()) {
            _state.update { it.copy(problem = HostedGatewayProblem.PushRegistrationPending) }
            return
        }
        if (container.store.state.liveCalls.isNotEmpty()) return
        val password = container.queue.submit {
            val latest = container.store.state.profiles.find { it.id == id }
            if (latest?.settings != consent.settings || latest.engineId != consent.nativeId || presenceInput(latest).nativeIdentity != consent.nativeIdentity || System.nanoTime() >= consent.expires) {
                throw HostedGatewayFailure(HostedGatewayProblem.Conflict)
            }
            container.secrets.password(id) ?: throw HostedGatewayFailure(HostedGatewayProblem.PasswordRequired)
        }.await()
        val upload = HostedProviderParser.from(original, password)
        val created = api.createAccount(requireSession(), id, boundedLabel(original.title), upload)
        if (!created.route.domain.equals(gatewayDomain, ignoreCase = true)) throw HostedGatewayFailure(HostedGatewayProblem.Response)
        container.queue.submit {
            val latest = container.store.state.profiles.find { it.id == id }
            if (latest?.settings != consent.settings || latest.engineId != consent.nativeId || presenceInput(latest).nativeIdentity != consent.nativeIdentity || System.nanoTime() >= consent.expires) {
                // The request already left the phone. Never attach stale credentials or auto-delete a possibly shared remote account.
                throw HostedGatewayFailure(HostedGatewayProblem.Cleanup)
            }
            storage.saveRoute(id, created)
            storage.saveAvailability(id, original.enabled, !original.enabled)
            routes = routes + (id to HostedRouteMetadata(id, created.remoteId, created.revision,
                created.route.username, created.route.domain, original.enabled, !original.enabled))
            storage.setPendingTokenRemoval(false)
            publishRoutes()
            _state.update { it.copy(cleanupPending = false) }
        }.await()
        clearSetup(id)
        requestRefresh(setOf(id))
        if (!original.enabled) changeAvailability(id, false)
        else { refreshStatusNow(id); pollStatus(id) }
    }

    private suspend fun resumePendingSetups() {
        if (container.store.state.liveCalls.isNotEmpty()) return
        val wasBusy = _state.value.busy
        _state.update { it.copy(busy = true) }
        try {
            for (id in pendingSetups.keys.toList()) {
                if (container.store.state.liveCalls.isNotEmpty()) break
                try { completeSetup(id) }
                catch (error: CancellationException) { throw error }
                catch (error: HostedGatewayFailure) { clearSetup(id); _state.update { it.copy(problem = error.problem) } }
                catch (_: Exception) { clearSetup(id); _state.update { it.copy(problem = HostedGatewayProblem.Storage) } }
            }
        } finally { _state.update { it.copy(busy = wasBusy) } }
    }

    fun cancelSetup(id: Uuid) = operation(showBusy = false) { clearSetup(id) }

    private fun clearSetup(id: Uuid) {
        pendingSetups.remove(id)
        setupExpiry.remove(id)?.cancel()
        _state.update { it.copy(setupPending = pendingSetups.keys.toSet()) }
    }

    /** Routing change only: explicitly return to the provider, preserving the independent On/Off preference. */
    fun disableAccount(id: Uuid) = operation {
        requireNoLiveCalls()
        val record = routes[id]
        if (record == null) { cleanupPushIfUnused(); return@operation }
        if (!record.desiredEnabled) applyLocalAvailability(id, false)
        api.deleteAccount(requireSession(), record.remoteId)
        // Commit retry state before discarding the last route; a token-removal failure remains actionable after restart.
        if (routes.size == 1) {
            storage.setPendingTokenRemoval(true)
            _state.update { it.copy(cleanupPending = true) }
        }
        storage.removeRoute(id)
        statusJobs.remove(id)?.cancel()
        routes = routes - id
        publishRoutes()
        _state.update { it.copy(accountStatuses = it.accountStatuses - id) }
        statusReceivedAt.remove(id)
        requestRefresh(setOf(id), onlyIfIdle = record.localAvailabilityOnly)
        if (routes.isEmpty()) cleanupPushIfUnused()
    }

    /** Availability is independent of routing. Retain the route on all errors; never fall back to direct SIP. */
    fun setAccountEnabled(id: Uuid, enabled: Boolean) = operation {
        requireNoLiveCalls()
        if (enabled && routes[id]?.localAvailabilityOnly != true) {
            if (!enablePush()) throw HostedGatewayFailure(HostedGatewayProblem.NotificationsRequired)
            _state.update { it.copy(pushEnabled = true) }
            if (!uploadToken()) throw HostedGatewayFailure(HostedGatewayProblem.PushRegistrationPending)
        }
        changeAvailability(id, enabled)
    }

    fun retryAvailability(id: Uuid) = operation {
        requireNoLiveCalls()
        val record = routes[id] ?: return@operation
        changeAvailability(id, record.desiredEnabled)
    }

    private suspend fun changeAvailability(id: Uuid, enabled: Boolean) {
        val record = routes[id] ?: throw HostedGatewayFailure(HostedGatewayProblem.Rejected)
        // This encrypted intent survives process death even if the following SQLite write/native operation fails.
        storage.saveAvailability(id, enabled, true)
        routes = routes + (id to record.copy(desiredEnabled = enabled, pendingAvailability = true))
        statusJobs.remove(id)?.cancel()
        publishRoutes()
        applyLocalAvailability(id, enabled, forceRefresh = enabled && !record.desiredEnabled)
        requireNoLiveCalls()
        if (record.localAvailabilityOnly) {
            storage.saveAvailability(id, enabled, false)
            routes = routes + (id to record.copy(desiredEnabled = enabled, pendingAvailability = false))
            publishRoutes()
            return
        }
        val response = api.setAccountEnabled(requireSession(), record.remoteId, enabled)
        if (response.remoteId != record.remoteId || response.desiredEnabled != enabled || response.revision < record.revision) {
            throw HostedGatewayFailure(HostedGatewayProblem.Response)
        }
        storage.saveAvailability(id, enabled, false, response.revision)
        routes = routes + (id to record.copy(revision = response.revision, desiredEnabled = enabled, pendingAvailability = false))
        publishRoutes()
        acceptStatus(id, response)
        pollStatus(id)
    }

    private suspend fun applyLocalAvailability(id: Uuid, enabled: Boolean, forceRefresh: Boolean = false) {
        val result = container.queue.submit {
            requireNoLiveCalls()
            val profile = container.store.state.profiles.find { it.id == id }
                ?: throw HostedGatewayFailure(HostedGatewayProblem.Rejected)
            when {
                // Paused native accounts intentionally contain no push token; rebuild before resuming registration.
                enabled && (forceRefresh || !profile.settings.enabled || profile.engineId == null) ->
                    container.store.saveAccount(profile.settings.copy(enabled = true), null, onlyIfIdle = routes[id]?.localAvailabilityOnly == true)
                profile.settings.enabled == enabled -> null
                else -> container.store.setAccountEnabled(enabled, id)
            }
        }.await()
        if (result != null) throw HostedGatewayFailure(HostedGatewayProblem.Storage)
    }

    /** Disconnecting hosted access first takes its accounts offline; it never silently restores online direct SIP. */
    fun disconnect() = operation {
        requireNoLiveCalls()
        val session = requireSession()
        val ids = routes.keys.toSet() + if (initializationFailed) container.store.state.profiles.map { it.id } else emptyList()
        for (id in ids) {
            routes[id]?.let { record ->
                // A previous confirmed revoke may already have deleted some local route records before cleanup failed.
                if (storage.route(id) != null) storage.saveAvailability(id, false, true)
                routes = routes + (id to record.copy(desiredEnabled = false, pendingAvailability = true))
                publishRoutes()
            }
            applyLocalAvailability(id, false)
        }
        requireNoLiveCalls()
        api.revokeInstallation(session)
        pendingSetups.keys.toList().forEach(::clearSetup)
        clearEnrollmentIdentity()
        storage.clearRoutes()
        storage.removeSession()
        publishRealtimeSession(null)
        storage.removeDeprecatedDeviceSetup()
        routes = emptyMap()
        presenceBindings = emptyMap(); claimedInputs = emptyMap(); lastPresenceInput = null; ownInstallation = null
        initializationFailed = false
        statusJobs.values.forEach { it.cancel() }; statusJobs.clear()
        statusReceivedAt.clear()
        disablePush()
        desiredToken = null
        lastUploadedToken = null
        _state.update { it.copy(enrolled = false, pushEnabled = false, pushRegistered = false, routed = emptySet(),
            desiredEnabled = emptyMap(), pendingAvailability = emptySet(), accountStatuses = emptyMap(), cleanupPending = false,
            realtimeConnected = false, masterDevices = emptyMap(), presenceAccounts = emptySet(), installationId = null,
            readyAccounts = emptySet(), masterChangeProblems = emptyMap(), localAvailabilityOnly = emptySet()) }
        requestRefresh(ids)
    }

    fun retryCleanup() = operation { cleanupPushIfUnused() }

    private fun cleanupPushIfUnused() {
        if (routes.isNotEmpty() || !_state.value.cleanupPending) return
        api.deleteToken(requireSession())
        disablePush()
        storage.setPendingTokenRemoval(false)
        desiredToken = null; lastUploadedToken = null
        _state.update { it.copy(pushEnabled = false, pushRegistered = false, cleanupPending = false) }
    }

    fun refreshStatuses() = operation(showBusy = false) {
        expireStatuses()
        for (id in routes.keys.toList()) refreshStatusNow(id)
    }

    /** Each visible Settings instance owns a lease. Rotation/disposal cannot cancel a newer visible reader. */
    fun observeStatusWhileVisible(): () -> Unit {
        val reader = synchronized(visibilityLock) {
            val id = ++nextVisibleReader
            if (visibleReaders.isEmpty()) visibleGeneration++
            visibleReaders += id
            if (visibleStatusJob == null) visibleStatusJob = container.scope.launch(Dispatchers.IO) {
                while (true) {
                    val requests = operationLock.withLock {
                        val generation = synchronized(visibilityLock) {
                            visibleGeneration.takeIf { visibleReaders.isNotEmpty() }
                        }
                        if (generation != null && routes.isNotEmpty()) {
                            expireStatuses()
                            val session = try { storage.session() } catch (_: Exception) { null }
                            if (session != null) {
                                routes.map { (account, route) -> VisibleStatusRequest(account, route, session, generation) }
                            } else emptyList()
                        } else emptyList()
                    }
                    // Automatic HTTP reads never hold the mutation lock or delay explicit Off/Disconnect.
                    for (request in requests) refreshVisibleStatus(request)
                    delay(visibleRefreshMillis)
                }
            }
            id
        }
        return {
            synchronized(visibilityLock) {
                visibleReaders -= reader
                if (visibleReaders.isEmpty()) { visibleStatusJob?.cancel(); visibleStatusJob = null }
            }
        }
    }

    private suspend fun refreshVisibleStatus(request: VisibleStatusRequest) {
        if (!operationLock.withLock { visibleRequestCurrent(request) }) return
        val result = try { Result.success(api.accountStatus(request.session, request.route.remoteId)) }
        catch (error: CancellationException) { throw error }
        catch (error: Exception) { Result.failure(error) }
        operationLock.withLock {
            if (!visibleRequestCurrent(request)) return@withLock
            result.fold(onSuccess = { acceptStatus(request.account, it) }, onFailure = { error ->
                statusReceivedAt.remove(request.account)
                val problem = (error as? HostedGatewayFailure)?.problem ?: HostedGatewayProblem.Network
                _state.update { it.copy(accountStatuses = it.accountStatuses - request.account, problem = problem) }
            })
        }
    }

    /** Called under operationLock. An old read cannot overwrite a newer availability intent or another session. */
    private fun visibleRequestCurrent(request: VisibleStatusRequest): Boolean {
        if (!synchronized(visibilityLock) { visibleReaders.isNotEmpty() && visibleGeneration == request.generation }) return false
        if (routes[request.account] != request.route) return false
        val session = storage.session() ?: return false
        return session.installationId == request.session.installationId && session.tenantId == request.session.tenantId &&
            session.bearer == request.session.bearer
    }

    private fun expireStatuses() {
        val now = statusClockSeconds()
        val expired = _state.value.accountStatuses.filter { (id, status) ->
            val received = statusReceivedAt[id]
            val observed = if (received == null) null else minOf(received, status.observedAt ?: received)
            observed == null || now < observed || now - observed > 60
        }.keys
        if (expired.isNotEmpty()) {
            expired.forEach(statusReceivedAt::remove)
            _state.update { it.copy(accountStatuses = it.accountStatuses - expired) }
        }
    }

    private fun refreshStatusNow(id: Uuid) {
        val record = routes[id] ?: return
        try { acceptStatus(id, api.accountStatus(requireSession(), record.remoteId)) }
        catch (error: HostedGatewayFailure) {
            statusReceivedAt.remove(id)
            _state.update { it.copy(accountStatuses = it.accountStatuses - id, problem = error.problem) }
        }
    }

    private fun acceptStatus(id: Uuid, observation: HostedAccountStatus) {
        val record = routes[id] ?: return
        val previous = _state.value.accountStatuses[id]
        if (observation.remoteId != record.remoteId || observation.revision < record.revision ||
            previous != null && observation.revision < previous.revision) return
        statusReceivedAt[id] = statusClockSeconds()
        _state.update { it.copy(accountStatuses = it.accountStatuses + (id to observation)) }
        expireStatuses()
    }

    private fun pollStatus(id: Uuid) {
        statusJobs.remove(id)?.cancel()
        val expected = routes[id] ?: return
        statusJobs[id] = container.scope.launch(Dispatchers.IO) {
            for (wait in listOf(1_000L, 2_000L, 4_000L, 8_000L)) {
                delay(wait)
                val done = operationLock.withLock {
                    val current = routes[id]
                    if (current?.remoteId != expected.remoteId || current.revision != expected.revision || current.desiredEnabled != expected.desiredEnabled) true
                    else {
                        refreshStatusNow(id)
                        val status = _state.value.accountStatuses[id]
                        status != null && status.providerStatus != HostedProviderStatus.Pending
                    }
                }
                if (done) break
            }
        }
    }

    private fun publishRoutes() {
        _state.update { it.copy(routed = routes.keys, desiredEnabled = routes.mapValues { entry -> entry.value.desiredEnabled },
            pendingAvailability = routes.filterValues { entry -> entry.pendingAvailability }.keys,
            localAvailabilityOnly = routes.filterValues { entry -> entry.localAvailabilityOnly }.keys) }
    }

    private fun ensureEnrollment() {
        storage.session()?.let { existing ->
            if (realtimeSession?.installationId != existing.installationId) publishRealtimeSession(existing)
            return
        }
        val session = automaticEnrollment?.invoke() ?: throw HostedGatewayFailure(HostedGatewayProblem.Unauthorized)
        storage.saveSession(session)
        lastUploadedToken = null; desiredToken = null
        _state.update { it.copy(enrolled = true, pushRegistered = false) }
        publishRealtimeSession(session)
    }

    /** Called after secure token persistence, also on initial token load. No network request occurs without enrollment. */
    fun synchronizeToken(token: String) {
        if (!PushRegistration.validToken(token)) return
        desiredToken = token
        if (token != lastUploadedToken) _state.update { it.copy(pushRegistered = false) }
        operation(showBusy = false) {
            if (_state.value.enrolled && pushEnabled() && uploadToken()) resumePendingSetups()
        }
    }

    fun pushDisabled() {
        desiredToken = null
        lastUploadedToken = null
        _state.update { it.copy(pushEnabled = false, pushRegistered = false) }
    }

    fun editingRequiresDisable(id: Uuid? = null) {
        _state.update { it.copy(problem = if (id != null && id in it.setupPending) HostedGatewayProblem.SetupInProgress else HostedGatewayProblem.DisableBeforeEdit) }
    }
    fun dismissProblem() { _state.update { it.copy(problem = null) } }

    private fun requestRefresh(ids: Set<Uuid>, expectedNative: Map<Uuid, AccountId> = emptyMap(), onlyIfIdle: Boolean = false,
        expectedIdentities: Map<Uuid, org.dringg.app.core.engine.NativeAccountIdentity?> = expectedNative.mapValues { container.holder.accountIdentity(it.value) }) {
        if (ids.isEmpty()) return
        pendingRefresh.update { it + ids.associateWith { id -> RefreshRequest(revision.incrementAndGet(), expectedNative[id], expectedIdentities[id], onlyIfIdle) } }
        publishReconfiguration()
    }

    private fun publishReconfiguration() { _state.update { it.copy(awaitingReconfiguration = pendingRefresh.value.keys + adoptingRoutes) } }

    private fun uploadToken(): Boolean {
        if (manualExitRequested) throw CancellationException("Calling is stopping")
        val token = desiredToken ?: currentToken()
        if (token == null || !pushEnabled()) {
            _state.update { it.copy(pushRegistered = false) }
            return false
        }
        if (token == lastUploadedToken) return _state.value.pushRegistered
        _state.update { it.copy(pushRegistered = false) }
        api.registerToken(requireSession(), token)
        if (manualExitRequested) throw CancellationException("Calling is stopping")
        lastUploadedToken = token
        val current = token == (desiredToken ?: currentToken()) && pushEnabled() && _state.value.enrolled
        _state.update { it.copy(pushRegistered = current,
            problem = if (current && it.problem == HostedGatewayProblem.PushRegistrationPending) null else it.problem) }
        return current
    }

    private fun requireSession(): HostedGatewaySession = storage.session()
        ?: throw HostedGatewayFailure(HostedGatewayProblem.Unauthorized)

    private fun requireNoLiveCalls() {
        if (container.store.state.liveCalls.isNotEmpty()) throw HostedGatewayFailure(HostedGatewayProblem.CallInProgress)
    }

    private fun unavailableRoute(): Nothing {
        _state.update { it.copy(problem = HostedGatewayProblem.Storage) }
        throw EngineException.fromStatus(2, "Hosted calling credentials are unavailable. Check hosted calling in Settings.")
    }

    private fun operation(showBusy: Boolean = true, block: suspend () -> Unit) = container.scope.launch(Dispatchers.IO) {
        operationLock.withLock {
            if (manualExitRequested) return@withLock
            if (showBusy) _state.update { it.copy(busy = true, problem = null) }
            try { block() }
            catch (error: CancellationException) { throw error }
            catch (error: HostedGatewayFailure) { _state.update { it.copy(problem = error.problem) } }
            catch (_: Exception) { _state.update { it.copy(problem = HostedGatewayProblem.Storage) } }
            finally { if (showBusy) _state.update { it.copy(busy = false) } }
        }
    }

    private fun boundedLabel(label: String): String {
        val out = StringBuilder()
        var bytes = 0
        var index = 0
        while (index < label.length) {
            val point = label.codePointAt(index)
            val text = String(Character.toChars(point))
            val size = text.encodeToByteArray().size
            if (bytes + size > 80) break
            if (point >= 32 && point != 127) { out.append(text); bytes += size }
            index += Character.charCount(point)
        }
        return out.toString()
    }

}
