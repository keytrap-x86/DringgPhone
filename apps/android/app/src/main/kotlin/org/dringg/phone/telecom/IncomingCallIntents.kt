package org.dringg.phone.telecom

import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import androidx.core.net.toUri
import org.dringg.app.core.domain.CallId

internal object IncomingCallIntents {
    const val SHOW = "org.dringg.phone.SHOW_INCOMING_CALL"
    const val ANSWER = "org.dringg.phone.ANSWER_INCOMING_CALL"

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
