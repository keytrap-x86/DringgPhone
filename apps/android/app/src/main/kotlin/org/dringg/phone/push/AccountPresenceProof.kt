package org.dringg.phone.push

import java.net.IDN
import java.nio.charset.StandardCharsets
import java.security.MessageDigest
import java.util.Locale
import org.dringg.app.core.domain.StoredAccount

/** Credential-derived account capability. Never log, persist or put its result in UI state. */
object AccountPresenceProof {
    fun derive(settings: StoredAccount, password: String): String {
        require(password.isNotEmpty())
        val digest = MessageDigest.getInstance("SHA-256")
        digest.update("DRINGGPHONE-ACCOUNT-V1\n".toByteArray(StandardCharsets.US_ASCII))
        val fields = listOf(canonicalHost(settings.domain), settings.username,
            settings.authUsername?.takeIf { it.isNotEmpty() } ?: settings.username, password)
        for (field in fields) {
            val bytes = field.toByteArray(StandardCharsets.UTF_8)
            try {
                digest.update(bytes.size.toString().toByteArray(StandardCharsets.US_ASCII))
                digest.update(':'.code.toByte())
                digest.update(bytes)
            } finally { bytes.fill(0) }
        }
        return digest.digest().joinToString("") { "%02x".format(it.toInt() and 255) }
    }

    internal fun canonicalHost(raw: String): String {
        var host = raw.trim()
        if (host.startsWith("sips:", ignoreCase = true)) host = host.substring(5)
        else if (host.startsWith("sip:", ignoreCase = true)) host = host.substring(4)
        host = host.substringBefore(';')
        require(host.isNotEmpty() && host.none { it.isWhitespace() || it == '@' || it == '/' || it == '?' || it.code < 32 })
        if (host.startsWith('[')) {
            val end = host.indexOf(']')
            require(end > 1 && (end == host.lastIndex || host.substring(end + 1).matches(Regex(":[0-9]+"))))
            host = host.substring(1, end)
        } else if (host.count { it == ':' } == 1) {
            require(host.substringAfter(':').matches(Regex("[0-9]+")))
            host = host.substringBefore(':')
        }
        host = host.removeSuffix(".").lowercase(Locale.ROOT)
        require(host.isNotEmpty())
        return if (host.contains(':')) canonicalIpv6(host) else IDN.toASCII(host, IDN.USE_STD3_ASCII_RULES).lowercase(Locale.ROOT)
    }

    /** RFC 5952 hexadecimal form, including embedded IPv4. Parsing never performs DNS or network I/O. */
    private fun canonicalIpv6(host: String): String {
        require(host.matches(Regex("[0-9a-f:.]+")))
        val halves = host.split("::")
        require(halves.size <= 2)
        fun words(part: String): List<Int> {
            if (part.isEmpty()) return emptyList()
            val tokens = part.split(':')
            return tokens.flatMapIndexed { index, token ->
                if ('.' in token) {
                    require(index == tokens.lastIndex && host.endsWith(token))
                    val bytes = token.split('.').map {
                        val value = it.toIntOrNull() ?: error("Invalid IP literal")
                        require(value in 0..255 && it == value.toString())
                        value
                    }
                    require(bytes.size == 4)
                    listOf((bytes[0] shl 8) or bytes[1], (bytes[2] shl 8) or bytes[3])
                } else {
                    require(token.matches(Regex("[0-9a-f]{1,4}")))
                    listOf(token.toInt(16))
                }
            }
        }
        val left = words(halves[0])
        val right = if (halves.size == 2) words(halves[1]) else emptyList()
        val all = if (halves.size == 2) {
            require(left.size + right.size < 8)
            left + List(8 - left.size - right.size) { 0 } + right
        } else left.also { require(it.size == 8) }
        var bestStart = -1
        var bestLength = 1
        var index = 0
        while (index < all.size) {
            if (all[index] != 0) { index++; continue }
            val start = index
            while (index < all.size && all[index] == 0) index++
            if (index - start > bestLength) { bestStart = start; bestLength = index - start }
        }
        if (bestStart < 0) return all.joinToString(":") { it.toString(16) }
        return all.take(bestStart).joinToString(":") { it.toString(16) } + "::" +
            all.drop(bestStart + bestLength).joinToString(":") { it.toString(16) }
    }
}
