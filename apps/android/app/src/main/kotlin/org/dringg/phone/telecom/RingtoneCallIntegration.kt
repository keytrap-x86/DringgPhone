package org.dringg.phone.telecom

import org.dringg.app.core.domain.CallState
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.EngineStatus

/** Playback methods run on the serial dispatcher supplied to [RingtoneCallIntegration]. */
interface RingtonePlayback {
    fun start()
    fun stop()
}

/**
 * One loop for all unhandled incoming calls and offered "Move to device" handoffs, independent of the visible screen or
 * notification permission. While the background service owns the alert, Android plays it with the call notification.
 */
class RingtoneCallIntegration(
    private val playback: RingtonePlayback,
    private val dispatch: (() -> Unit) -> Unit,
) : CallIntegration {
    @Volatile private var requested = false
    private var notificationOwned = false
    private var handoffRinging = false
    private var latestState: AppState? = null
    private var playing = false // dispatcher confined
    private var shuttingDown = false

    @Synchronized
    override fun stateChanged(old: AppState, new: AppState) { latestState = new; update(new) }

    @Synchronized
    override fun setNotificationRingtoneOwned(owned: Boolean, current: AppState) {
        notificationOwned = owned
        // Store subscriber order is authoritative. The caller's snapshot can race a newer Ended event.
        update(latestState ?: current)
    }

    @Synchronized
    override fun setHandoffRinging(ringing: Boolean, current: AppState) {
        handoffRinging = ringing
        update(latestState ?: current)
    }

    @Synchronized override fun shutdown() {
        shuttingDown = true
        requested = false
        dispatch { playing = false; playback.stop() }
    }

    private fun update(new: AppState) {
        val wanted = !shuttingDown && !notificationOwned && new.engine == EngineStatus.Running &&
            (handoffRinging || new.calls.values.any { it.state == CallState.Incoming && !it.userHandled })
        if (wanted == requested) return
        requested = wanted
        dispatch {
            // A call may already have ended before the playback thread receives the start request.
            val latest = requested
            if (playing != latest) {
                playing = latest
                if (latest) playback.start() else playback.stop()
            }
        }
    }
}
