package org.dringg.phone.telecom

import android.content.Context
import android.content.Intent
import android.app.NotificationManager
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import androidx.core.content.edit
import org.dringg.phone.ManualExit

/** Explicit user preference, independent of Activity and engine lifetimes. No boot or alarm restart. */
object BackgroundCalling {
    private const val PREFERENCES = "background-calling"
    private const val ENABLED = "enabled"

    fun isEnabled(context: Context): Boolean = preferences(context).getBoolean(ENABLED, false)

    fun setEnabled(context: Context, enabled: Boolean): Boolean {
        if (ManualExit.blocked(context)) return false
        if (!enabled) {
            preferences(context).edit { putBoolean(ENABLED, false) }
            if (BackgroundCallingService.running) {
                // Keep the microphone service for an answered call; opting out only stops waiting for new calls.
                try { context.startService(Intent(context, BackgroundCallingService::class.java).setAction(BackgroundCallingService.RECONCILE)) }
                catch (_: RuntimeException) { /* The existing service will reconcile on the next call event. */ }
            }
            return true
        }
        if (!notificationsAllowed(context)) return false
        preferences(context).edit { putBoolean(ENABLED, true) }
        if (start(context)) return true
        preferences(context).edit { putBoolean(ENABLED, false) }
        return false
    }

    /** Only called from the resumed Activity; never attempts a prohibited background launch. */
    fun resume(context: Context) {
        if (ManualExit.blocked(context)) return
        if (!isEnabled(context)) return
        if (notificationsAllowed(context)) start(context)
        else if (BackgroundCallingService.running) {
            try { context.startService(Intent(context, BackgroundCallingService::class.java).setAction(BackgroundCallingService.RECONCILE)) }
            catch (_: RuntimeException) { /* The service rechecks on the next call state. */ }
        }
    }

    /** A validated high-priority FCM callback supplies Android's temporary background-start exemption. */
    fun wakeForPush(context: Context): Boolean {
        if (ManualExit.blocked(context)) return false
        if (!notificationsAllowed(context)) return false
        return start(context, BackgroundCallingService.PUSH_WAKE)
    }

    internal fun notificationsAllowed(context: Context): Boolean {
        if (!NotificationManagerCompat.from(context).areNotificationsEnabled()) return false
        val manager = context.getSystemService(NotificationManager::class.java)
        val callChannel = manager.getNotificationChannel(BackgroundCallingService.CALL_CHANNEL)
            ?: manager.getNotificationChannel(BackgroundCallingService.LEGACY_CALL_CHANNEL)
        return manager.getNotificationChannel(BackgroundCallingService.STATUS_CHANNEL)?.importance != NotificationManager.IMPORTANCE_NONE &&
            callChannel?.importance != NotificationManager.IMPORTANCE_NONE
    }

    private fun preferences(context: Context) = context.getSharedPreferences(PREFERENCES, Context.MODE_PRIVATE)

    private fun start(context: Context, action: String? = null): Boolean = try {
        if (ManualExit.blocked(context)) return false
        ContextCompat.startForegroundService(context, Intent(context, BackgroundCallingService::class.java).setAction(action))
        true
    } catch (_: IllegalStateException) {
        // A lifecycle race can remove the foreground-start exemption before Android processes the request.
        false
    } catch (_: SecurityException) {
        false
    }
}
