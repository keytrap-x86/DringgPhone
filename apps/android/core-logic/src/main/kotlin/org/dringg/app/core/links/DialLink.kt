package org.dringg.app.core.links

import org.dringg.app.core.presentation.Dial
import java.net.Inet6Address
import java.net.InetAddress
import java.util.Locale

/**
 * Strict parser for external `tel:`, `sip:`, and `sips:` call links (modeled on Desktop `links.go` and iOS
 * `DialLink.swift`). Parsed destinations are ONLY used to prefill the keypad input field; links must never auto-dial.
 *
 * Security rules:
 * - Rejects raw strings longer than [MAX_LINK_LENGTH], any control characters, non-ASCII characters, or unknown schemes.
 * - Rejects malformed `%XX` percent-escapes or escapes that decode to control / non-ASCII bytes.
 * - `tel:`: drops `;` parameters, rejects letters or unexpected characters or misplaced `+`, sanitizes separators, and
 *   requires at least one digit.
 * - `sip:` / `sips:`: drops `?` SIP headers before decoding, drops host `;` parameters, strips `user:password@`
 *   passwords, validates host/IPv6/port and RFC 3261 user characters (plus `#`).
 * - Caps output at [MAX_LENGTH] characters.
 */
object DialLink {
    const val MAX_LINK_LENGTH = 2048
    const val MAX_LENGTH = 256

    val schemes: Set<String> = setOf("tel", "sip", "sips")

    /** Returns the sanitized dial destination to prefill, or null if the URI is unsupported, malformed, or hostile. */
    fun parse(raw: String?): String? {
        if (raw.isNullOrEmpty() || raw.length > MAX_LINK_LENGTH) return null
        if (hasControlChar(raw)) return null
        val trimmed = raw.trim()
        val colon = trimmed.indexOf(':')
        if (colon <= 0) return null
        val scheme = trimmed.substring(0, colon).lowercase(Locale.ROOT)
        if (scheme !in schemes) return null
        val rest = trimmed.substring(colon + 1)
        if (!isAscii(rest)) return null
        val dest = if (scheme == "tel") parseTel(rest) else parseSip(scheme, rest)
        if (dest.isNullOrEmpty() || dest.length > MAX_LENGTH) return null
        val finalDest = dest.trim()
        if (finalDest.isEmpty() || finalDest.length > MAX_LENGTH) return null
        return finalDest
    }

    private fun hasControlChar(s: String): Boolean {
        var i = 0
        while (i < s.length) {
            val cp = s.codePointAt(i)
            if (Character.isISOControl(cp)) return true
            i += Character.charCount(cp)
        }
        return false
    }

    private fun isAscii(s: String): Boolean {
        for (i in 0 until s.length) {
            if (s[i].code >= 0x80) return false
        }
        return true
    }

    private fun hexVal(c: Char): Int = when (c) {
        in '0'..'9' -> c - '0'
        in 'a'..'f' -> c - 'a' + 10
        in 'A'..'F' -> c - 'A' + 10
        else -> -1
    }

    /** Decodes `%XX` escapes; fails on malformed escapes or decoded bytes outside printable ASCII (0x20..0x7E). */
    private fun percentDecode(s: String): String? {
        val out = StringBuilder(s.length)
        var i = 0
        while (i < s.length) {
            val c = s[i]
            if (c != '%') {
                if (c.code < 0x20 || c.code >= 0x7F) return null
                out.append(c)
                i++
                continue
            }
            if (i + 3 > s.length) return null
            val hi = hexVal(s[i + 1])
            val lo = hexVal(s[i + 2])
            if (hi < 0 || lo < 0) return null
            val byte = (hi shl 4) or lo
            if (byte < 0x20 || byte >= 0x7F) return null
            out.append(byte.toChar())
            i += 3
        }
        return out.toString()
    }

    private fun parseTel(rawRest: String): String? {
        val rest = rawRest.removePrefix("//")
        val number = percentDecode(rest.substringBefore(';')) ?: return null
        if (number.isEmpty()) return null
        for (c in number) {
            if (c in 'a'..'z' || c in 'A'..'Z') return null
            if (!(c in '0'..'9' || c in "+*#-.() ")) return null
        }
        if (number.length > 1 && number.indexOf('+', startIndex = 1) >= 0) return null
        val digits = Dial.sanitisePaste(number)
        if (digits.none { it in '0'..'9' }) return null
        return digits
    }

    private fun parseSip(scheme: String, rawRest: String): String? {
        // Drop optional "//" and drop SIP headers (?Subject=...) before decoding.
        val rest = rawRest.removePrefix("//").substringBefore('?')
        val at = rest.lastIndexOf('@')
        val hasUser = at >= 0
        val userinfo = if (hasUser) rest.substring(0, at) else ""
        val hostpart = if (hasUser) rest.substring(at + 1) else rest
        // Drop URI parameters after the host (;transport=..., ;maddr=...).
        val hostport = percentDecode(hostpart.substringBefore(';')) ?: return null
        if (!validHostPort(hostport)) return null
        if (!hasUser) return "$scheme:$hostport"
        val decodedUser = percentDecode(userinfo) ?: return null
        // Strip password from user:password@
        val user = decodedUser.substringBefore(':')
        if (!validUser(user)) return null
        return "$scheme:$user@$hostport"
    }

    private fun isAlnum(c: Char): Boolean = c in 'a'..'z' || c in 'A'..'Z' || c in '0'..'9'

    private fun validHost(host: String): Boolean {
        if (host.isEmpty() || host.length > 253) return false
        if (host.startsWith('[') && host.endsWith(']')) {
            val inner = host.substring(1, host.length - 1)
            if (inner.isEmpty() || '%' in inner || ':' !in inner) return false
            if (!inner.all { it in '0'..'9' || it in 'a'..'f' || it in 'A'..'F' || it == ':' || it == '.' }) return false
            return try {
                InetAddress.getByName(inner) is Inet6Address
            } catch (_: Exception) {
                false
            }
        }
        if (host.startsWith('.') || host.startsWith('-')) return false
        return host.all { isAlnum(it) || it == '.' || it == '-' }
    }

    private fun validPort(port: String): Boolean {
        if (port.isEmpty() || port.length > 5) return false
        if (!port.all { it in '0'..'9' }) return false
        val n = port.toIntOrNull() ?: return false
        return n in 1..65535
    }

    private fun validHostPort(hp: String): Boolean {
        if (hp.startsWith('[')) {
            val end = hp.indexOf(']')
            if (end < 0) return false
            val host = hp.substring(0, end + 1)
            val rest = hp.substring(end + 1)
            if (!validHost(host)) return false
            if (rest.isEmpty()) return true
            if (!rest.startsWith(':')) return false
            return validPort(rest.substring(1))
        }
        val colon = hp.lastIndexOf(':')
        if (colon >= 0) {
            return validHost(hp.substring(0, colon)) && validPort(hp.substring(colon + 1))
        }
        return validHost(hp)
    }

    /** RFC 3261 `user` characters (unreserved + user-unreserved), plus `#` (DTMF digit). */
    private fun validUser(user: String): Boolean {
        if (user.isEmpty()) return false
        return user.all { isAlnum(it) || it in "-_.!~*'()&=+$,;?/#" }
    }
}
