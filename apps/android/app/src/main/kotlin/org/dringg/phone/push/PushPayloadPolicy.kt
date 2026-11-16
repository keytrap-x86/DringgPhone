package org.dringg.phone.push

import java.util.Locale

/** Only an opaque correlation token survives validation. Push caller text never becomes a call or a ringtone. */
class PushWakePayload internal constructor(val callToken: String) {
    override fun toString(): String = "PushWakePayload(<redacted>)"
}

/** Bounded, process-local replay suppression for the gateway's data-only, high-priority call wake messages. */
class PushPayloadPolicy(private val capacity: Int = 128) {
    private val seen = LinkedHashMap<String, Long>()

    init { require(capacity in 1..1024) { "Invalid replay capacity" } }

    @Synchronized
    fun accept(data: Map<String, String>, nowSeconds: Long, highPriority: Boolean): PushWakePayload? {
        if (!highPriority || data.keys != KEYS || nowSeconds < 60 || nowSeconds > Long.MAX_VALUE - 70) return null
        val rawToken = data.getValue("call_token")
        if (!UUID.matches(rawToken)) return null
        val timestampText = data.getValue("ts")
        if (timestampText.length !in 1..20 || timestampText.any { it !in '0'..'9' }) return null
        val timestamp = timestampText.toLongOrNull() ?: return null
        if (timestamp < nowSeconds - 60 || timestamp > nowSeconds + 10) return null
        // Caller details are not trusted presentation data. Bound them, then discard them.
        if (data.getValue("caller_name").length > 512 || data.getValue("caller_number").length > 512) return null
        val token = rawToken.lowercase(Locale.ROOT)
        seen.entries.removeAll { it.value < nowSeconds }
        if (seen.containsKey(token)) return null
        while (seen.size >= capacity) seen.remove(seen.keys.first())
        seen[token] = maxOf(timestamp, nowSeconds) + 60
        return PushWakePayload(token)
    }

    companion object {
        private val KEYS = setOf("call_token", "ts", "caller_name", "caller_number")
        private val UUID = Regex("[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}")
    }
}
