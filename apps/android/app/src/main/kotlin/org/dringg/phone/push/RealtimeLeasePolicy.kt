package org.dringg.phone.push

/** All samples must use one monotonic clock that includes device sleep (elapsedRealtime on Android). */
object RealtimeLeasePolicy {
    const val MAX_LEASE_SECONDS = 3
    private const val MAX_LEASE_MILLIS = MAX_LEASE_SECONDS * 1_000L

    /** The request starts before the server renews its lease; receipt must never move that deadline forward. */
    fun deadline(requestStartedMillis: Long, receivedMillis: Long, leaseSeconds: Int): Long? {
        if (requestStartedMillis < 0 || receivedMillis < requestStartedMillis || leaseSeconds !in 1..60) return null
        // Older servers/clients may echo15 for compatibility; local authority still never exceeds3 seconds.
        val duration = leaseSeconds.coerceAtMost(MAX_LEASE_SECONDS) * 1_000L
        val deadline = if (requestStartedMillis > Long.MAX_VALUE - duration) Long.MAX_VALUE else requestStartedMillis + duration
        return deadline.takeIf { receivedMillis < it }
    }

    /** observedMillis is receipt time. Exact expiry or a backward clock sample discards authority. */
    fun isFresh(nowMillis: Long, observedMillis: Long, deadlineMillis: Long): Boolean =
        observedMillis >= 0 && deadlineMillis > observedMillis && deadlineMillis - observedMillis <= MAX_LEASE_MILLIS &&
            nowMillis >= observedMillis && nowMillis < deadlineMillis
}
