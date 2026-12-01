package org.dringg.app.core.domain

@JvmInline value class PresenceId(val raw: Int)

/** Received from the remote SIP NOTIFY. An unavailable subscription stays Unknown, not Offline. */
enum class ContactAvailability(val raw: Int) {
    Unknown(0), Available(1), Busy(2), Away(3), Offline(4), Ringing(5), InCall(6);
    companion object { fun fromRaw(raw: Int) = entries.find { it.raw == raw } ?: Unknown }
}
