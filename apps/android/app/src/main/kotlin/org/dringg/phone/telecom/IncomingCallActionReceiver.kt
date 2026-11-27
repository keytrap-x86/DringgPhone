package org.dringg.phone.telecom

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.phone.DringgApplication
import org.dringg.phone.ManualExit
import java.util.UUID

/** Only explicit immutable notification PendingIntents can reach this non-exported receiver. */
class IncomingCallActionReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (ManualExit.blocked(context)) return
        // Call IDs can be reused after process restart. Never let an old action decline an unrelated new call.
        if (intent.action != DECLINE || intent.getStringExtra(SESSION) != session || !intent.hasExtra(CALL)) return
        val call = CallId(intent.getIntExtra(CALL, -1))
        val container = (context.applicationContext as DringgApplication).container
        val pending = goAsync()
        container.scope.launch {
            try {
                val action = container.queue.submit {
                    val current = container.store.state.calls[call]
                    if (current?.state == CallState.Incoming && !current.userHandled) container.store.hangUp(call)
                }
                // The service owns the queued action. Release the broadcast even if earlier native work is delayed.
                withTimeoutOrNull(8_000) { action.await() }
            } finally {
                pending.finish()
            }
        }
    }

    companion object {
        internal const val DECLINE = "org.dringg.phone.DECLINE_INCOMING_CALL"
        internal const val SESSION = "session"
        internal const val CALL = "call"
        internal val session: String = UUID.randomUUID().toString()
    }
}
