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
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.state.EngineStatus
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
) {
    private val operationLock = Mutex()
    private val statusJobs = mutableMapOf<Uuid, Job>()
    private val statusReceivedAt = mutableMapOf<Uuid, Long>()
    private val visibilityLock = Any()
    private val visibleReaders = mutableSetOf<Long>()
    private var nextVisibleReader = 0L
    private var visibleGeneration = 0L
    private var visibleStatusJob: Job? = null
    private class VisibleStatusRequest(val account: Uuid, val route: HostedRouteMetadata,
        val session: HostedGatewaySession, val generation: Long)
    private data class ConsentedSetup(val settings: org.dringg.app.core.domain.StoredAccount, val nativeId: AccountId?, val expires: Long)
    private val pendingSetups = mutableMapOf<Uuid, ConsentedSetup>()
    private val setupExpiry = mutableMapOf<Uuid, Job>()
    private val _state = MutableStateFlow(HostedGatewayUiState())
    val state: StateFlow<HostedGatewayUiState> = _state.asStateFlow()
    private data class RefreshRequest(val revision: Long, val expectedNative: AccountId?)
    private val pendingRefresh = MutableStateFlow<Map<Uuid, RefreshRequest>>(emptyMap())
    private val revision = AtomicLong()
    private val startupReady = CountDownLatch(1)
    @Volatile private var initializationFailed = false
    @Volatile private var routes: Map<Uuid, HostedRouteMetadata> = emptyMap()
    @Volatile private var desiredToken: String? = null
    @Volatile private var lastUploadedToken: String? = null // private transient comparison only, never part of state
    // The native route latch covers cold restoration. Only accounts that predate this controller need late refresh.
    private val preexistingNativeProfiles = container.store.state.profiles.mapNotNull { profile ->
        profile.engineId?.let { profile.id to it }
    }.toMap()

    init {
        require(visibleRefreshMillis > 0)
        container.scope.launch(Dispatchers.IO) {
            operationLock.withLock {
                try {
                    val enrolled = storage.session() != null
                    _state.update { it.copy(enrolled = enrolled) }
                    val storedRoutes = storage.routes()
                    if (storedRoutes.values.any { !it.domain.equals(gatewayDomain, ignoreCase = true) }) {
                        throw HostedGatewayFailure(HostedGatewayProblem.Response)
                    }
                    if (storedRoutes.isNotEmpty() && !enrolled) throw HostedGatewayFailure(HostedGatewayProblem.Storage)
                    routes = storedRoutes
                    _state.value = HostedGatewayUiState(loaded = true, enrolled = enrolled,
                        pushEnabled = pushEnabled(), routed = routes.keys,
                        desiredEnabled = routes.mapValues { it.value.desiredEnabled },
                        pendingAvailability = routes.filterValues { it.pendingAvailability }.keys,
                        cleanupPending = storage.pendingTokenRemoval())
                    requestRefresh(routes.keys.intersect(preexistingNativeProfiles.keys), preexistingNativeProfiles)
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
                    try { uploadToken() } catch (error: HostedGatewayFailure) {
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
            var hadLiveCalls = false
            container.store.stateFlow.collect { state ->
                val hasLiveCalls = state.liveCalls.isNotEmpty()
                if (hadLiveCalls && !hasLiveCalls) operation(showBusy = false) {
                    if (_state.value.pushRegistered) resumePendingSetups()
                }
                hadLiveCalls = hasLiveCalls
            }
        }
        container.scope.launch {
            combine(container.store.stateFlow, pendingRefresh) { state, pending -> state to pending }
                .collect { (state, pending) ->
                    if (pending.isEmpty() || state.engine != EngineStatus.Running || state.liveCalls.isNotEmpty()) return@collect
                    val completed = container.queue.submit {
                        val latest = container.store.state
                        if (latest.engine != EngineStatus.Running || latest.liveCalls.isNotEmpty()) emptySet()
                        else pending.keys.filter { id ->
                            // combine may already have buffered an account-state emission with an older pending map.
                            if (pendingRefresh.value[id] != pending[id]) return@filter false
                            latest.profiles.find { it.id == id }?.let { profile ->
                                val expected = pending[id]?.expectedNative
                                if (expected != null && profile.engineId != expected) true
                                else container.store.saveAccount(profile.settings, null) == null
                            } ?: true
                        }.toSet()
                    }.await()
                    if (completed.isNotEmpty()) pendingRefresh.update { latest ->
                        latest.filterNot { (id, version) -> id in completed && pending[id] == version }
                    }
                    _state.update { it.copy(awaitingReconfiguration = pendingRefresh.value.keys) }
                }
        }
    }

    fun isRouted(id: Uuid): Boolean = routes.containsKey(id)
    fun desiredEnabled(id: Uuid): Boolean? = routes[id]?.desiredEnabled
    fun requiresHostedCleanup(id: Uuid): Boolean = !_state.value.loaded || initializationFailed || isRouted(id) || id in _state.value.setupPending

    /** The native adapter calls this on its serial IO path; an unreadable routed secret never silently falls back. */
    fun route(config: AccountConfiguration): GatewayRoute? {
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

    fun enroll(invite: String) = operation {
        if (storage.session() != null) return@operation
        val session = api.enroll(invite.trim())
        try { storage.saveSession(session) } catch (error: Exception) {
            try { api.revokeInstallation(session) } catch (_: Exception) {
                throw HostedGatewayFailure(HostedGatewayProblem.Cleanup)
            }
            throw error
        }
        lastUploadedToken = null
        desiredToken = null
        _state.update { it.copy(enrolled = true, pushRegistered = false) }
        startPushNow()
    }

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
        pendingSetups[id] = ConsentedSetup(profile.settings, profile.engineId, System.nanoTime() + 120_000_000_000L)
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
        if (profile.settings != consent.settings || profile.engineId != consent.nativeId || System.nanoTime() >= consent.expires) {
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
            if (latest?.settings != consent.settings || latest.engineId != consent.nativeId || System.nanoTime() >= consent.expires) {
                throw HostedGatewayFailure(HostedGatewayProblem.Conflict)
            }
            container.secrets.password(id) ?: throw HostedGatewayFailure(HostedGatewayProblem.PasswordRequired)
        }.await()
        val upload = HostedProviderParser.from(original, password)
        val created = api.createAccount(requireSession(), id, boundedLabel(original.title), upload)
        if (!created.route.domain.equals(gatewayDomain, ignoreCase = true)) throw HostedGatewayFailure(HostedGatewayProblem.Response)
        container.queue.submit {
            val latest = container.store.state.profiles.find { it.id == id }
            if (latest?.settings != consent.settings || latest.engineId != consent.nativeId || System.nanoTime() >= consent.expires) {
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
        requestRefresh(setOf(id))
        if (routes.isEmpty()) cleanupPushIfUnused()
    }

    /** Availability is independent of routing. Retain the route on all errors; never fall back to direct SIP. */
    fun setAccountEnabled(id: Uuid, enabled: Boolean) = operation {
        requireNoLiveCalls()
        if (enabled) {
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
                    container.store.saveAccount(profile.settings.copy(enabled = true), null)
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
        routes = emptyMap()
        initializationFailed = false
        statusJobs.values.forEach { it.cancel() }; statusJobs.clear()
        statusReceivedAt.clear()
        disablePush()
        desiredToken = null
        lastUploadedToken = null
        _state.update { it.copy(enrolled = false, pushEnabled = false, pushRegistered = false, routed = emptySet(),
            desiredEnabled = emptyMap(), pendingAvailability = emptySet(), accountStatuses = emptyMap(), cleanupPending = false) }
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
                            val session = requireSession()
                            routes.map { (account, route) -> VisibleStatusRequest(account, route, session, generation) }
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
            pendingAvailability = routes.filterValues { entry -> entry.pendingAvailability }.keys) }
    }

    private fun ensureEnrollment() {
        if (storage.session() != null) return
        val session = automaticEnrollment?.invoke() ?: throw HostedGatewayFailure(HostedGatewayProblem.Unauthorized)
        storage.saveSession(session)
        lastUploadedToken = null; desiredToken = null
        _state.update { it.copy(enrolled = true, pushRegistered = false) }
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

    private fun requestRefresh(ids: Set<Uuid>, expectedNative: Map<Uuid, AccountId> = emptyMap()) {
        if (ids.isEmpty()) return
        pendingRefresh.update { it + ids.associateWith { id -> RefreshRequest(revision.incrementAndGet(), expectedNative[id]) } }
        _state.update { it.copy(awaitingReconfiguration = pendingRefresh.value.keys) }
    }

    private fun uploadToken(): Boolean {
        val token = desiredToken ?: currentToken()
        if (token == null || !pushEnabled()) {
            _state.update { it.copy(pushRegistered = false) }
            return false
        }
        if (token == lastUploadedToken) return _state.value.pushRegistered
        _state.update { it.copy(pushRegistered = false) }
        api.registerToken(requireSession(), token)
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
            if (showBusy) _state.update { it.copy(busy = true, problem = null) }
            try { block() }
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
