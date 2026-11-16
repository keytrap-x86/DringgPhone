package org.dringg.phone.telecom

import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.EngineStatus

/** Call IDs are scoped to one engine process; old PendingIntents must never act on a reused ID. */
internal data class IncomingCallRequest(val session: String, val call: CallId) {
    fun isIncoming(currentSession: String, state: AppState): Boolean =
        isViewable(currentSession, state) && state.calls[call]?.let { it.state == CallState.Incoming && !it.userHandled } == true

    fun isViewable(currentSession: String, state: AppState): Boolean =
        session == currentSession && state.engine == EngineStatus.Running && state.calls[call]?.let {
            it.direction == CallDirection.Incoming && it.state in listOf(CallState.Incoming, CallState.Connecting, CallState.Active)
        } == true
}
