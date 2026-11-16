package org.dringg.phone.telecom

import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.presentation.Text
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.EngineStatus

/** The oldest unhandled incoming call; safe to show outside the app without exposing raw SIP text. */
data class IncomingCallNotice(val call: CallId, val caller: String) {
    companion object {
        fun from(state: AppState): IncomingCallNotice? {
            if (state.engine != EngineStatus.Running) return null
            val call = state.callList.firstOrNull { it.state == CallState.Incoming && !it.userHandled } ?: return null
            // Sanitize before parsing and cap the result, including the sanitizer's optional ellipsis, at 160 scalars.
            val safe = Text.sanitize(call.remoteUri, maxCharacters = 159)
            val caller = if (safe.isEmpty()) "" else Text.sanitize(Text.remotePartyName(safe), maxCharacters = 159)
            return IncomingCallNotice(call.id, caller)
        }
    }
}
