package org.dringg.phone.push

import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import org.dringg.phone.telecom.BackgroundCalling

/** Data-only gateway wakes may restore SIP; only a real engine INVITE may produce call UI or a ringtone. */
class DringgMessagingService : FirebaseMessagingService() {
    @Suppress("DEPRECATION", "OVERRIDE_DEPRECATION") // The RFC 8599 gateway uses classic FCM registration tokens.
    override fun onNewToken(token: String) {
        PushSupport.newToken(this, token)
    }

    override fun onMessageReceived(message: RemoteMessage) {
        if (!PushSupport.isEnabled(this) || message.notification != null) return
        policy.accept(
            message.data,
            nowSeconds = System.currentTimeMillis() / 1000,
            highPriority = message.priority == RemoteMessage.PRIORITY_HIGH,
        ) ?: return
        // Caller strings and the opaque correlation token are never rendered or logged.
        BackgroundCalling.wakeForPush(this)
    }

    companion object { private val policy = PushPayloadPolicy() }
}
