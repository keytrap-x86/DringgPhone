package org.dringg.phone.push

import android.content.Context
import android.app.Application
import android.util.Log
import androidx.core.content.edit
import com.google.firebase.FirebaseApp
import com.google.firebase.messaging.FirebaseMessaging
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.state.EngineStatus
import org.dringg.phone.AppContainer
import org.dringg.phone.BuildConfig
import org.dringg.phone.DringgApplication
import org.dringg.phone.ManualExit
import org.dringg.phone.telecom.BackgroundCalling
import org.dringg.phone.R
import org.dringg.phone.engine.NativeEngine
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

/**
 * Optional FCM integration. Local opt-in only; gateway enrollment/credential upload is a separate explicit operation.
 * Tokens stay in encrypted no-backup storage and transient native configuration, never AppState, prefs or logs.
 */
object PushSupport {
    private const val PREFERENCES = "push-calling"
    private const val ENABLED = "enabled"
    private const val TAG = "DringgPush"
    private val tokenLock = Any()
    private val generation = MutableStateFlow(0L)
    @Volatile private var application: Application? = null
    @Volatile private var container: AppContainer? = null
    @Volatile private var token: String? = null
    @Volatile private var sender: String? = null
    private var refreshJob: Job? = null
    @Volatile private var startupReady = CountDownLatch(0)

    @Synchronized
    fun initialize(context: Context, container: AppContainer) {
        if (ManualExit.blocked(context)) return
        val appContext = context.applicationContext as Application
        if (this.container === container) return
        this.application = appContext
        this.container = container
        val ready = CountDownLatch(1)
        startupReady = ready
        refreshJob?.cancel()
        observeRegistrationChanges(appContext, container)
        container.scope.launch(Dispatchers.IO) {
            var messaging: FirebaseMessaging? = null
            try {
                messaging = messaging(appContext)
                val stored = synchronized(tokenLock) { PushTokenVault(appContext).read().also { token = it } }
                if (stored != null) {
                    generation.update { it + 1 }
                    if (isEnabled(appContext)) HostedGatewaySupport.pushToken(appContext, stored)
                }
            } catch (error: Exception) {
                noteFailure("Push token storage unavailable", error)
            } finally {
                // Only cached local configuration is awaited by native IO; never wait for Google's network callback.
                ready.countDown()
            }
            if (messaging == null) return@launch
            if (isEnabled(appContext)) requestToken(appContext, messaging)
            else messaging.isAutoInitEnabled = false
        }
    }

    fun isEnabled(context: Context): Boolean = !ManualExit.blocked(context) && preferences(context).getBoolean(ENABLED, false)
    fun tokenForEnrollment(context: Context): String? = token.takeIf { isEnabled(context) }

    /** Called only after explicit gateway opt-in; it never sends SIP credentials or enrolls an account. */
    fun setEnabled(context: Context, enabled: Boolean): Boolean {
        if (ManualExit.blocked(context)) return false
        val appContext = context.applicationContext
        if (enabled && (!BackgroundCalling.notificationsAllowed(appContext) ||
                BuildConfig.PUSH_GATEWAY_SIP_DOMAIN.isBlank())) return false
        val messaging = messaging(appContext)
        if (enabled && messaging == null) return false
        val changed = isEnabled(appContext) != enabled
        preferences(appContext).edit { putBoolean(ENABLED, enabled) }
        if (changed) generation.update { it + 1 }
        val appContainer = container ?: (appContext as DringgApplication).container
        if (enabled) {
            requestToken(appContext, messaging!!)
        } else {
            HostedGatewaySupport.pushDisabled(appContext)
            messaging?.isAutoInitEnabled = false
            @Suppress("DEPRECATION")
            messaging?.deleteToken()
            appContainer.scope.launch(Dispatchers.IO) {
                synchronized(tokenLock) {
                    if (isEnabled(appContext)) return@synchronized
                    token = null
                    try { PushTokenVault(appContext).delete() } catch (error: Exception) {
                        noteFailure("Push token removal unavailable", error)
                    }
                }
            }
        }
        return true
    }

    fun configuration(config: AccountConfiguration): PushRegistration? {
        val appContext = application ?: return null
        if (!isEnabled(appContext) || !PushRegistrationPolicy.isGateway(config, BuildConfig.PUSH_GATEWAY_SIP_DOMAIN)) return null
        val ready = try { startupReady.await(5, TimeUnit.SECONDS) } catch (_: InterruptedException) {
            Thread.currentThread().interrupt()
            false
        }
        if (!isEnabled(appContext)) return null
        if (!ready) throw EngineException.fromStatus(2, "Push calling configuration is not ready")
        val currentToken = token ?: throw EngineException.fromStatus(2, "Push calling configuration is not ready")
        val projectNumber = sender ?: throw EngineException.fromStatus(2, "Push calling configuration is not ready")
        return if (isEnabled(appContext)) PushRegistration("fcm", projectNumber, currentToken) else null
    }

    internal fun newToken(context: Context, nextToken: String) {
        if (!PushRegistration.validToken(nextToken) || !isEnabled(context)) return
        val appContext = context.applicationContext
        val appContainer = container ?: (appContext as DringgApplication).container
        appContainer.scope.launch(Dispatchers.IO) {
            try {
                val changed = synchronized(tokenLock) {
                    if (!isEnabled(appContext) || token == nextToken) false
                    else {
                        PushTokenVault(appContext).write(nextToken)
                        token = nextToken
                        true
                    }
                }
                if (changed) {
                    generation.update { it + 1 }
                    HostedGatewaySupport.pushToken(appContext, nextToken)
                }
            } catch (error: Exception) {
                noteFailure("Push token storage unavailable", error)
            }
        }
    }

    @Suppress("DEPRECATION") // Gateway's RFC 8599 pn-prid contract uses the classic FCM registration token.
    private fun requestToken(context: Context, messaging: FirebaseMessaging) {
        if (ManualExit.blocked(context)) return
        messaging.isAutoInitEnabled = true
        messaging.token.addOnCompleteListener { result ->
            if (result.isSuccessful) result.result?.let { newToken(context, it) }
        }
    }

    @Suppress("DEPRECATION") // Keep SDK-wide collection off; only explicit messaging opt-in obtains a device token.
    private fun messaging(context: Context): FirebaseMessaging? {
        return try {
            val app = FirebaseApp.initializeApp(context) ?: return null
            if (app.options.projectId != context.getString(R.string.project_id)) return null
            val projectNumber = app.options.gcmSenderId?.takeIf { it.matches(Regex("[0-9]{1,32}")) } ?: return null
            sender = projectNumber
            app.setDataCollectionDefaultEnabled(false)
            FirebaseMessaging.getInstance()
        } catch (error: RuntimeException) {
            noteFailure("Firebase configuration unavailable", error)
            null
        }
    }

    private fun observeRegistrationChanges(context: Context, appContainer: AppContainer) {
        val initialGeneration = generation.value
        refreshJob = appContainer.scope.launch {
            var applied = initialGeneration
            val retryBudget = PushRefreshRetryBudget()
            val retrySignal = MutableStateFlow(0L)
            combine(appContainer.store.stateFlow, generation, retrySignal) { state, revision, _ -> state to revision }
                .collect { (state, revision) ->
                    if (ManualExit.blocked(context)) return@collect
                    if (revision == applied || state.engine != EngineStatus.Running || state.liveCalls.isNotEmpty()) return@collect
                    if (isEnabled(context) && (token == null || sender == null)) return@collect
                    if (!retryBudget.permits(revision)) return@collect
                    val refreshed = try {
                        appContainer.queue.submit {
                            val current = appContainer.store.state
                            if (current.engine != EngineStatus.Running || current.liveCalls.isNotEmpty()) null
                            else {
                                var failures = 0
                                for (profile in current.profiles.filter {
                                    HostedGatewaySupport.isRouted(it.id) ||
                                        PushRegistrationPolicy.isGateway(it.settings.configuration(), BuildConfig.PUSH_GATEWAY_SIP_DOMAIN)
                                }) {
                                    val changed = try {
                                        (appContainer.holder.target as? NativeEngine)?.pushRegistrationChanged(
                                            profile.settings.configuration(), profile.engineId,
                                        ) ?: true
                                    } catch (_: EngineException) {
                                        // Keep the existing account until a complete desired configuration is available.
                                        failures++
                                        continue
                                    }
                                    if (changed && appContainer.store.saveAccount(profile.settings, null) != null) failures++
                                }
                                if (failures > 0) Log.w(TAG, "Push registration refresh could not update every gateway account")
                                failures == 0
                            }
                        }.await()
                    } catch (e: kotlinx.coroutines.CancellationException) {
                        throw e
                    } catch (_: IllegalStateException) {
                        return@collect
                    }
                    if (refreshed == null) return@collect // A newly live call defers without consuming a retry.
                    if (refreshed) {
                        applied = revision
                    } else {
                        retryBudget.failed(revision)?.let { backoff ->
                            delay(backoff)
                            retrySignal.update { it + 1 }
                        }
                    }
                }
        }
    }

    fun stopForManualExit(context: Context) {
        refreshJob?.cancel()
        // Preserve user opt-in and the encrypted token; normal launch uploads it again after clearing the exit gate.
        runCatching { FirebaseMessaging.getInstance().isAutoInitEnabled = false }
    }

    private fun preferences(context: Context) = context.getSharedPreferences(PREFERENCES, Context.MODE_PRIVATE)

    private fun noteFailure(message: String, error: Exception) {
        Log.w(TAG, "$message (${error.javaClass.simpleName})")
    }
}
