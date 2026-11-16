package org.dringg.phone.telecom

import org.dringg.app.core.domain.CallState
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.EngineStatus

/** Playback methods run on the serial dispatcher supplied to [RingtoneCallIntegration]. */
interface RingtonePlayback {
    fun start()
    fun stop()
}

/** One loop for all unhandled incoming calls, independent of the visible screen or notification permission. */
class RingtoneCallIntegration(
    private val playback: RingtonePlayback,
    private val dispatch: (() -> Unit) -> Unit,
) : CallIntegration {
    @Volatile private var requested = false
    private var playing = false // dispatcher confined

    override fun stateChanged(old: AppState, new: AppState) {
        val wanted = new.engine == EngineStatus.Running &&
            new.calls.values.any { it.state == CallState.Incoming && !it.userHandled }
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
