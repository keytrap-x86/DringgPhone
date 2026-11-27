package org.dringg.phone.telecom

import org.dringg.app.core.state.AppState

/** Process-owned call alert integration. Telecom audio endpoints remain a separate follow-up. */
interface CallIntegration {
    /** Called after every state change with the previous and the new state (on the thread that changed it). */
    fun stateChanged(old: AppState, new: AppState)

    /** A foreground service delegates its incoming ringtone to Android NotificationManager. */
    fun setNotificationRingtoneOwned(owned: Boolean, current: AppState) = Unit
    /** Permanently silence this process while its native engine is shutting down. */
    fun shutdown() = Unit
}

/** Silent test/demo/null-audio implementation. */
object NoCallIntegration : CallIntegration {
    override fun stateChanged(old: AppState, new: AppState) = Unit
}
