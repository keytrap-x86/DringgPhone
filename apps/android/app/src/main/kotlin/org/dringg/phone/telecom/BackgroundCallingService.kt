package org.dringg.phone.telecom

import android.Manifest
import android.app.Activity
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Intent
import android.content.pm.ServiceInfo
import android.content.pm.PackageManager
import android.media.AudioAttributes
import android.os.ResultReceiver
import android.os.Build
import android.os.IBinder
import android.os.PowerManager
import android.os.SystemClock
import android.util.Log
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.core.app.Person
import androidx.core.content.ContextCompat
import androidx.core.net.toUri
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.EngineStatus
import org.dringg.phone.AppContainer
import org.dringg.phone.DringgApplication
import org.dringg.phone.MainActivity
import org.dringg.phone.R
import org.dringg.phone.ManualExit

/**
 * User-enabled SIP registration waiting for calls from providers without push. Promote before engine startup, which
 * AppContainer dispatches to IO. specialUse describes waiting for calls; phoneCall requires ongoing Telecom calls.
 * START_STICKY restores the same preference/accounts after system reclamation, never after the user's Force stop.
 */
class BackgroundCallingService : Service() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private lateinit var container: AppContainer
    private lateinit var notifications: NotificationManager
    private var observeJob: Job? = null
    private var wakeJob: Job? = null
    private var wakeLock: PowerManager.WakeLock? = null
    private var lastNotice: IncomingCallNotice? = null
    /** The "Take over" prompt shown in the call notification's place (handoff id), when no SIP call rings. */
    private var lastHandoff: String? = null
    private var lastStatus: String? = null
    private var pushDeadline = 0L
    private var pushTimeout: Job? = null
    private val microphoneCalls = mutableMapOf<CallId, Long>()
    private var microphonePromoted = false
    private var callOwned = false
    private var ownsSystemRingtone = false

    override fun onCreate() {
        super.onCreate()
        notifications = getSystemService(NotificationManager::class.java)
        notifications.createNotificationChannel(
            NotificationChannel(STATUS_CHANNEL, getString(R.string.background_status_channel), NotificationManager.IMPORTANCE_LOW)
                .apply { setSound(null, null); setShowBadge(false) },
        )
        if (ManualExit.blocked(this)) {
            // Satisfy Android 8+ startForegroundService contract before stopping immediately.
            try {
                ServiceCompat.startForeground(
                    this, STATUS_ID, statusNotification(getString(R.string.background_status_starting)),
                    if (Build.VERSION.SDK_INT >= 34) ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE else 0,
                )
            } catch (_: RuntimeException) {}
            stopSelf()
            return
        }
        // A killed process can leave its last notification behind; none of its call IDs survive engine restart.
        notifications.cancel(CALL_ID)
        createIncomingChannel()
        try {
            ServiceCompat.startForeground(
                this, STATUS_ID, statusNotification(getString(R.string.background_status_starting)),
                if (Build.VERSION.SDK_INT >= 34) ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE else 0,
            )
        } catch (error: RuntimeException) {
            // Log only the failure type, never Intent or account/credential contents.
            Log.e("DringgBackgroundCalls", "Foreground promotion failed: ${error.javaClass.simpleName}")
            BackgroundCalling.setEnabled(this, false)
            stopSelf()
            return
        }
        container = (application as DringgApplication).container
        running = true
        updateRingtoneOwner()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (ManualExit.blocked(this)) { stopSelf(); return START_NOT_STICKY }
        if (intent?.action == PUSH_WAKE) {
            pushDeadline = SystemClock.elapsedRealtime() + PUSH_WAIT_MILLIS
            pushTimeout?.cancel()
            pushTimeout = scope.launch {
                delay(PUSH_WAIT_MILLIS)
                stopExpiredPushWake()
            }
        }
        if (intent?.action == PREPARE_MICROPHONE) prepareMicrophone(intent)
        if (!::container.isInitialized || (!BackgroundCalling.isEnabled(this) && pushDeadline == 0L && !callOwned) ||
            (!BackgroundCalling.notificationsAllowed(this) && !callOwned)) {
            stopSelf()
            return START_NOT_STICKY
        }
        updateRingtoneOwner()
        // A fresh engine uses the current network already. Only existing sockets need wake recovery.
        val recoverExistingEngine = intent?.action == PUSH_WAKE && container.store.state.engine == EngineStatus.Running
        container.start()
        if (recoverExistingEngine) container.onForeground()
        if (observeJob == null) observeJob = scope.launch {
            kotlinx.coroutines.flow.combine(container.store.stateFlow, container.handoff.snapshot) { s, _ -> s }.collect { state ->
                if (ManualExit.blocked(this@BackgroundCallingService)) { stopSelf(); return@collect }
                maintainMicrophone(state)
                updateRingtoneOwner()
                val status = statusText(state)
                if (status != lastStatus) {
                    lastStatus = status
                    notifications.notify(STATUS_ID, statusNotification(status))
                }
                val incoming = IncomingCallNotice.from(state)
                showIncoming(incoming)
                // A ringing SIP call keeps the notification; otherwise an offered handoff takes its place.
                showHandoff(if (incoming == null && state.engine == EngineStatus.Running) container.handoff.snapshot.value.ringing.firstOrNull() else null)
                state.calls.values.forEach { call -> CallEvidenceProbe.record(2, 2, call.account?.raw ?: 0, call.id.raw, call.state.raw) }
                CallEvidenceProbe.record(3, 0, 0, incoming?.call?.raw ?: 0, state.liveCalls.size)
                keepRegistrationAwake(state.engine == EngineStatus.Running &&
                    (state.profiles.any { it.settings.enabled } || state.liveCalls.isNotEmpty() || container.handoff.holdsCall))
                stopExpiredPushWake()
            }
        }
        return if (BackgroundCalling.isEnabled(this)) START_STICKY else START_NOT_STICKY
    }

    private fun stopExpiredPushWake() {
        // A call parked or being taken over by "Move to device" is a live call: the service stays.
        if (::container.isInitialized && container.store.state.liveCalls.isEmpty() && !container.handoff.holdsCall &&
            (!BackgroundCalling.notificationsAllowed(this) || !BackgroundCalling.isEnabled(this) &&
                (callOwned || pushDeadline != 0L && SystemClock.elapsedRealtime() >= pushDeadline))) stopSelf()
    }

    @Suppress("DEPRECATION")
    private fun prepareMicrophone(intent: Intent) {
        val result = if (Build.VERSION.SDK_INT >= 33) intent.getParcelableExtra(PREPARE_RESULT, ResultReceiver::class.java)
            else intent.getParcelableExtra(PREPARE_RESULT)
        val request = IncomingCallRequest(intent.getStringExtra(IncomingCallActionReceiver.SESSION).orEmpty(),
            CallId(intent.getIntExtra(IncomingCallActionReceiver.CALL, -1)))
        val allowed = ::container.isInitialized && intent.hasExtra(IncomingCallActionReceiver.CALL) &&
            request.isIncoming(IncomingCallActionReceiver.session, container.store.state) &&
            ContextCompat.checkSelfPermission(this, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
        if (!allowed || !setMicrophoneType(true)) {
            result?.send(Activity.RESULT_CANCELED, null)
            return
        }
        callOwned = true
        microphoneCalls[request.call] = SystemClock.elapsedRealtime() + MICROPHONE_PREPARE_MILLIS
        scope.launch {
            delay(MICROPHONE_PREPARE_MILLIS)
            maintainMicrophone(container.store.state)
            stopExpiredPushWake()
        }
        // Acknowledge only after startForeground has granted the microphone type while the answering UI is visible.
        result?.send(Activity.RESULT_OK, null)
    }

    private fun maintainMicrophone(state: AppState) {
        val now = SystemClock.elapsedRealtime()
        microphoneCalls.entries.removeAll { (id, deadline) ->
            val call = state.calls[id]
            call == null || call.state == CallState.Ended ||
                (call.state == CallState.Incoming && now >= deadline)
        }
        microphoneCalls.keys.toList().forEach { id ->
            if (state.calls[id]?.state != CallState.Incoming) microphoneCalls[id] = Long.MAX_VALUE
        }
        setMicrophoneType(microphoneCalls.isNotEmpty())
    }

    private fun setMicrophoneType(wanted: Boolean): Boolean {
        if (wanted == microphonePromoted) return true
        return try {
            val types = (if (Build.VERSION.SDK_INT >= 34) ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE else 0) or
                (if (wanted && Build.VERSION.SDK_INT >= 30) ServiceInfo.FOREGROUND_SERVICE_TYPE_MICROPHONE else 0)
            ServiceCompat.startForeground(this, STATUS_ID, statusNotification(lastStatus ?: getString(R.string.background_status_starting)), types)
            microphonePromoted = wanted
            true
        } catch (_: RuntimeException) { false }
    }

    private fun createIncomingChannel() {
        if (notifications.getNotificationChannel(CALL_CHANNEL) != null) return
        val old = notifications.getNotificationChannel(LEGACY_CALL_CHANNEL)
        val channel = NotificationChannel(CALL_CHANNEL, getString(R.string.background_call_channel),
            old?.importance ?: NotificationManager.IMPORTANCE_HIGH)
        val attributes = AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_NOTIFICATION_RINGTONE)
            .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION).build()
        // The previous app-created channel was silent. Respect an observable user override, including user silence.
        val userSound = old != null && (if (Build.VERSION.SDK_INT >= 30) old.hasUserSetSound() else old.sound != null)
        channel.setSound(if (userSound) old.sound else "android.resource://$packageName/raw/ringtone".toUri(), attributes)
        channel.enableVibration(old?.shouldVibrate() ?: true)
        notifications.createNotificationChannel(channel)
    }

    private fun statusText(state: AppState): String = when {
        state.engine is EngineStatus.Failed || state.engine == EngineStatus.Stopped -> getString(R.string.background_status_unavailable)
        state.engine == EngineStatus.Starting -> getString(R.string.background_status_starting)
        state.accounts.values.any { it.registration == RegistrationState.Registered } -> getString(R.string.background_status_registered)
        state.profiles.none { it.settings.enabled } -> getString(R.string.background_status_no_accounts)
        else -> getString(R.string.background_status_registering)
    }

    private fun openCalls(): PendingIntent = PendingIntent.getActivity(
        this, 0, Intent(this, MainActivity::class.java).setAction("org.dringg.phone.SHOW_CALLS")
            .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP),
        PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
    )

    private fun statusNotification(text: String): Notification = NotificationCompat.Builder(this, STATUS_CHANNEL)
        .setSmallIcon(R.drawable.ic_call_notification)
        .setContentTitle(getString(R.string.background_status_title))
        .setContentText(text)
        .setContentIntent(openCalls())
        .setOngoing(true).setOnlyAlertOnce(true).setSilent(true)
        .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)
        .setCategory(NotificationCompat.CATEGORY_SERVICE)
        .build()

    private fun updateRingtoneOwner() {
        val wanted = !ManualExit.blocked(this) && BackgroundCalling.notificationsAllowed(this)
        if (wanted == ownsSystemRingtone) return
        if (!wanted) { notifications.cancel(CALL_ID); lastNotice = null }
        ownsSystemRingtone = wanted
        // Main executes immediately: the process player stops before NotificationManager starts its sound.
        container.callIntegration.setNotificationRingtoneOwned(wanted, container.store.state)
    }

    private fun showIncoming(notice: IncomingCallNotice?) {
        if (!ownsSystemRingtone) { notifications.cancel(CALL_ID); lastNotice = null; lastHandoff = null; return }
        if (notice == lastNotice) return
        if (notice != null) lastHandoff = null
        lastNotice = notice
        if (notice == null) {
            notifications.cancel(CALL_ID)
            return
        }
        val decline = PendingIntent.getBroadcast(
            this, 0, Intent(this, IncomingCallActionReceiver::class.java)
                .setAction(IncomingCallActionReceiver.DECLINE)
                .setData("dringg-call:${IncomingCallActionReceiver.session}/${notice.call.raw}".toUri())
                .putExtra(IncomingCallActionReceiver.SESSION, IncomingCallActionReceiver.session)
                .putExtra(IncomingCallActionReceiver.CALL, notice.call.raw),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val caller = notice.caller.ifEmpty { getString(R.string.background_incoming_unknown) }
        val open = IncomingCallIntents.pending(this, notice.call)
        val answer = IncomingCallIntents.pending(this, notice.call, answer = true)
        val person = Person.Builder().setName(caller).setImportant(true).build()
        val audible = container.callIntegration !== NoCallIntegration
        val builder = NotificationCompat.Builder(this, CALL_CHANNEL)
            .setSmallIcon(R.drawable.ic_call_notification)
            .setContentTitle(getString(R.string.background_incoming_title))
            .setContentText(caller)
            .setContentIntent(open)
            .setStyle(NotificationCompat.CallStyle.forIncomingCall(person, decline, answer))
            .setCategory(NotificationCompat.CATEGORY_CALL)
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
            .setOngoing(true)
        if (IncomingCallAccess.canUseFullScreen(this) &&
            notifications.getNotificationChannel(CALL_CHANNEL)?.importance == NotificationManager.IMPORTANCE_HIGH) builder.setFullScreenIntent(open, true)
        if (!audible) builder.setSilent(true)
        val notification = builder.build().apply { if (audible) flags = flags or Notification.FLAG_INSISTENT }
        notifications.notify(CALL_ID, notification)
    }

    /**
     * The "Take over call from <device>" prompt of an offered handoff, through the incoming call's own path: the same
     * channel (Android plays the ringtone), CallStyle with Take over (the limited call screen, behind the same microphone
     * gate as Answer) and Decline (a broadcast queued on the intent queue), the optional full-screen intent. Only the opaque
     * handoff id and the process session travel in the intents; the caller is shown, never logged.
     */
    private fun showHandoff(h: org.dringg.app.core.handoff.IncomingHandoff?) {
        if (!ownsSystemRingtone || lastNotice != null) return
        if (h?.id == lastHandoff) return
        lastHandoff = h?.id
        if (h == null) { notifications.cancel(CALL_ID); return }
        val caller = org.dringg.app.core.presentation.Text.sanitize(h.callerName, 128)
            .ifEmpty { org.dringg.app.core.presentation.Text.sanitize(h.callerNumber, 64) }
            .ifEmpty { getString(R.string.background_incoming_unknown) }
        val device = org.dringg.app.core.presentation.Text.sanitize(h.from.name, 80)
        val decline = PendingIntent.getBroadcast(
            this, 0, Intent(this, IncomingCallActionReceiver::class.java)
                .setAction(IncomingCallActionReceiver.DECLINE_HANDOFF)
                .setData("dringg-handoff:${IncomingCallActionReceiver.session}/${h.id}".toUri())
                .putExtra(IncomingCallActionReceiver.SESSION, IncomingCallActionReceiver.session)
                .putExtra(IncomingCallIntents.HANDOFF, h.id),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val open = IncomingCallIntents.handoffPending(this, h.id)
        val accept = IncomingCallIntents.handoffPending(this, h.id, accept = true)
        val person = Person.Builder().setName(caller).setImportant(true).build()
        val audible = container.callIntegration !== NoCallIntegration
        val builder = NotificationCompat.Builder(this, CALL_CHANNEL)
            .setSmallIcon(R.drawable.ic_call_notification)
            .setContentTitle(getString(R.string.handoff_notification_title, device))
            .setContentText(caller)
            .setContentIntent(open)
            .setStyle(NotificationCompat.CallStyle.forIncomingCall(person, decline, accept))
            .setCategory(NotificationCompat.CATEGORY_CALL)
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
            .setOngoing(true)
        if (IncomingCallAccess.canUseFullScreen(this) &&
            notifications.getNotificationChannel(CALL_CHANNEL)?.importance == NotificationManager.IMPORTANCE_HIGH) builder.setFullScreenIntent(open, true)
        if (!audible) builder.setSilent(true)
        val notification = builder.build().apply { if (audible) flags = flags or Notification.FLAG_INSISTENT }
        notifications.notify(CALL_ID, notification)
    }

    /** Keep SIP timers/sockets alive with the screen off; Doze still requires the user's battery-settings exemption. */
    private fun keepRegistrationAwake(wanted: Boolean) {
        if (!wanted) {
            wakeJob?.cancel()
            wakeJob = null
            wakeLock?.let { if (it.isHeld) it.release() }
            return
        }
        if (wakeJob != null) return
        val lock = wakeLock ?: getSystemService(PowerManager::class.java)
            .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "$packageName:incoming-calls")
            .apply { setReferenceCounted(false) }.also { wakeLock = it }
        wakeJob = scope.launch {
            while (true) {
                lock.acquire(10 * 60 * 1000L)
                delay(5 * 60 * 1000L)
            }
        }
    }

    override fun onDestroy() {
        keepRegistrationAwake(false)
        scope.cancel()
        if (::notifications.isInitialized) notifications.cancel(CALL_ID)
        if (::container.isInitialized) container.callIntegration.setNotificationRingtoneOwned(false, container.store.state)
        running = false
        ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
        // The Activity may still own a live call. Removing the keep-alive must not shut down the shared engine.
        super.onDestroy()
    }

    override fun onBind(intent: Intent?): IBinder? = null

    companion object {
        internal const val STATUS_CHANNEL = "background-calling"
        internal const val LEGACY_CALL_CHANNEL = "incoming-calls"
        internal const val CALL_CHANNEL = "incoming-calls-v2"
        internal const val STATUS_ID = 1001
        internal const val CALL_ID = 1002
        @Volatile internal var running = false
        internal const val PREPARE_MICROPHONE = "org.dringg.phone.PREPARE_CALL_MICROPHONE"
        internal const val PREPARE_RESULT = "microphone_result"
        internal const val MICROPHONE_PREPARE_MILLIS = 15_000L
        internal const val RECONCILE = "org.dringg.phone.RECONCILE_CALL_SERVICE"
        internal const val PUSH_WAKE = "org.dringg.phone.PUSH_WAKE"
        internal const val PUSH_WAIT_MILLIS = 30_000L
    }
}
