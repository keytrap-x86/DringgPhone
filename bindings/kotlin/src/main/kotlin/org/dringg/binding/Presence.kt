package org.dringg.binding

/** The core never reuses subscription ids within an engine lifetime. */
@JvmInline value class PresenceId(val raw: Int)
const val MAX_PRESENCE_SUBSCRIPTIONS = 64

/** Remote SIP presence. Unknown includes unsupported or failed subscriptions, never inferred offline. */
sealed class PresenceState(val raw: Int) {
    data object Unknown : PresenceState(0)
    data object Available : PresenceState(1)
    data object Busy : PresenceState(2)
    data object Away : PresenceState(3)
    data object Offline : PresenceState(4)
    data object Ringing : PresenceState(5)
    data object InCall : PresenceState(6)
    data class Unrecognized(val value: Int) : PresenceState(value)
    companion object {
        fun fromRaw(raw: Int): PresenceState = when (raw) {
            0 -> Unknown; 1 -> Available; 2 -> Busy; 3 -> Away; 4 -> Offline; 5 -> Ringing; 6 -> InCall
            else -> Unrecognized(raw)
        }
    }
}
