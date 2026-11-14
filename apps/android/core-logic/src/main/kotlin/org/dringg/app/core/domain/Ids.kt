package org.dringg.app.core.domain

/** Id of a live account in the engine (assigned increasingly by the core). */
@JvmInline
value class AccountId(val raw: Int) : Comparable<AccountId> {
    override fun compareTo(other: AccountId): Int = raw.compareTo(other.raw)
    override fun toString(): String = "AccountId($raw)"
}

/** Id of a call in the engine. */
@JvmInline
value class CallId(val raw: Int) : Comparable<CallId> {
    override fun compareTo(other: CallId): Int = raw.compareTo(other.raw)
    override fun toString(): String = "CallId($raw)"
}

/**
 * A UUID (identity of a saved account; also the secret-store key), 128 bits as two longs. No randomness here: new ids
 * come from [org.dringg.app.core.platform.IdGenerator].
 */
data class Uuid(val high: Long, val low: Long) : Comparable<Uuid> {
    override fun compareTo(other: Uuid): Int {
        val h = java.lang.Long.compareUnsigned(high, other.high)
        return if (h != 0) h else java.lang.Long.compareUnsigned(low, other.low)
    }

    /** Lowercase hyphenated form, as the core stores it. */
    override fun toString(): String {
        val h = "%016x%016x".format(high, low)
        return "${h.substring(0, 8)}-${h.substring(8, 12)}-${h.substring(12, 16)}-${h.substring(16, 20)}-${h.substring(20, 32)}"
    }

    companion object {
        /** A small test id (`Uuid(5)` in the Rust tests): the value in the low bits. */
        fun of(n: Long): Uuid = Uuid(0, n)

        /** Builds a version-4 UUID from 16 random bytes (sets the version and variant bits). */
        fun fromRandomBytes(b: ByteArray): Uuid {
            require(b.size == 16)
            var hi = 0L
            var lo = 0L
            for (i in 0 until 8) hi = (hi shl 8) or (b[i].toLong() and 0xFF)
            for (i in 8 until 16) lo = (lo shl 8) or (b[i].toLong() and 0xFF)
            hi = (hi and 0xF000L.inv()) or 0x4000L
            lo = (lo and (0x3L shl 62).inv()) or (0x2L shl 62)
            return Uuid(hi, lo)
        }

        /** Parses the hyphenated or plain 32-digit hex form (any case). Anything else is null. */
        fun parse(s: String): Uuid? {
            val hex = if (s.length == 36) {
                if (listOf(8, 13, 18, 23).any { s[it] != '-' }) return null
                s.filter { it != '-' }
            } else {
                s
            }
            if (hex.length != 32 || !hex.all { it in '0'..'9' || it in 'a'..'f' || it in 'A'..'F' }) return null
            return Uuid(java.lang.Long.parseUnsignedLong(hex.substring(0, 16), 16), java.lang.Long.parseUnsignedLong(hex.substring(16), 16))
        }
    }
}

/** A point in time, milliseconds since the Unix epoch. Time is always injected (see `platform.Clock`). */
@JvmInline
value class Timestamp(val millis: Long) : Comparable<Timestamp> {
    override fun compareTo(other: Timestamp): Int = millis.compareTo(other.millis)

    fun plusSecs(s: Double): Timestamp = Timestamp(saturatingAdd(millis, (s * 1000.0).toLong()))

    /** Seconds from `earlier` to this (negative when `earlier` is later). */
    fun secsSince(earlier: Timestamp): Double = (millis - earlier.millis) / 1000.0

    override fun toString(): String = "Timestamp($millis)"

    companion object {
        fun fromSecs(s: Long): Timestamp = Timestamp(s * 1000)

        private fun saturatingAdd(a: Long, b: Long): Long {
            val r = a + b
            return if (((a xor r) and (b xor r)) < 0) (if (a < 0) Long.MIN_VALUE else Long.MAX_VALUE) else r
        }
    }
}
