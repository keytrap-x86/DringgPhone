package org.dringg.phone.telecom

import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import androidx.core.net.toUri
import org.dringg.app.core.domain.CallId

internal object IncomingCallIntents {
    const val SHOW = "org.dringg.phone.SHOW_INCOMING_CALL"
    const val ANSWER = "org.dringg.phone.ANSWER_INCOMING_CALL"
    const val SHOW_HANDOFF = "org.dringg.phone.SHOW_HANDOFF"
    const val ACCEPT_HANDOFF = "org.dringg.phone.ACCEPT_HANDOFF"
    const val HANDOFF = "handoff"

    /** A "Take over" prompt for handoff `id` of this process session (only the opaque id and the session travel). */
    fun handoffRequest(intent: Intent?): String? {
        if (intent?.action !in listOf(SHOW_HANDOFF, ACCEPT_HANDOFF) || intent == null) return null
        if (intent.getStringExtra(IncomingCallActionReceiver.SESSION) != IncomingCallActionReceiver.session) return null
        return intent.getStringExtra(HANDOFF)?.takeIf { org.dringg.app.core.handoff.HandoffWire.opaque(it, "hof_") }
    }

    fun handoffIntent(context: Context, id: String, accept: Boolean = false): Intent =
        Intent(context, IncomingCallActivity::class.java)
            .setAction(if (accept) ACCEPT_HANDOFF else SHOW_HANDOFF)
            .setData("dringg-handoff:${IncomingCallActionReceiver.session}/$id/${if (accept) "accept" else "show"}".toUri())
            .putExtra(IncomingCallActionReceiver.SESSION, IncomingCallActionReceiver.session)
            .putExtra(HANDOFF, id)
            .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_NEW_TASK)

    fun handoffPending(context: Context, id: String, accept: Boolean = false): PendingIntent = PendingIntent.getActivity(
        context, 0, handoffIntent(context, id, accept), PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
    )

    fun request(intent: Intent?): IncomingCallRequest? {
        if (intent?.action !in listOf(SHOW, ANSWER) || intent == null || !intent.hasExtra(IncomingCallActionReceiver.CALL)) return null
        return IncomingCallRequest(intent.getStringExtra(IncomingCallActionReceiver.SESSION) ?: return null,
            CallId(intent.getIntExtra(IncomingCallActionReceiver.CALL, -1)))
    }

    fun intent(context: Context, call: CallId, answer: Boolean = false): Intent =
        Intent(context, IncomingCallActivity::class.java)
            .setAction(if (answer) ANSWER else SHOW)
            .setData("dringg-call:${IncomingCallActionReceiver.session}/${call.raw}/${if (answer) "answer" else "show"}".toUri())
            .putExtra(IncomingCallActionReceiver.SESSION, IncomingCallActionReceiver.session)
            .putExtra(IncomingCallActionReceiver.CALL, call.raw)
            .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_NEW_TASK)

    fun pending(context: Context, call: CallId, answer: Boolean = false): PendingIntent = PendingIntent.getActivity(
        context, 0, intent(context, call, answer), PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
    )
}
