package org.dringg.phone.platform

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import java.net.Inet4Address
import java.net.Inet6Address
import java.net.InetAddress

enum class HostLocality {
    Local,
    Public,
    NeedsDns,
}

/**
 * Classifies SIP account hosts (domain and optional outboundProxy) to determine whether traffic targets a
 * private/LAN address that requires Android 17's `ACCESS_LOCAL_NETWORK` permission.
 *
 * Literal IPv4/IPv6 addresses and `.local` hostnames are classified synchronously without touching DNS.
 * Other hostnames are resolved asynchronously off the main thread with a bounded timeout, falling back
 * cleanly to `false` if DNS is slow or unavailable.
 */
class LocalNetworkClassifier(
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
    private val timeoutMs: Long = DEFAULT_DNS_TIMEOUT_MS,
    private val dnsLookup: suspend (String) -> List<InetAddress> = { host ->
        InetAddress.getAllByName(host).toList()
    },
) {
    private val dnsScope = CoroutineScope(SupervisorJob() + ioDispatcher)

    /** Returns true if either `domain` or `outboundProxy` is synchronously known to be local. */
    fun isKnownLocalAccount(domain: String, outboundProxy: String?): Boolean =
        candidateHosts(domain, outboundProxy).any { classifyHostSync(it) == HostLocality.Local }

    /** Returns true if either `domain` or `outboundProxy` requires asynchronous DNS resolution. */
    fun needsDnsResolution(domain: String, outboundProxy: String?): Boolean {
        val hosts = candidateHosts(domain, outboundProxy)
        if (hosts.any { classifyHostSync(it) == HostLocality.Local }) return false
        return hosts.any { classifyHostSync(it) == HostLocality.NeedsDns }
    }

    /**
     * Classifies an account's `domain` and optional `outboundProxy`.
     * Runs DNS lookups off the main thread with a bounded timeout (`timeoutMs`); returns `false` on timeout or error.
     */
    suspend fun isLocalAccount(domain: String, outboundProxy: String?): Boolean {
        val hosts = candidateHosts(domain, outboundProxy)
        if (hosts.isEmpty()) return false
        val pendingDns = mutableListOf<String>()
        for (host in hosts) {
            when (classifyHostSync(host)) {
                HostLocality.Local -> return true
                HostLocality.Public -> Unit
                HostLocality.NeedsDns -> pendingDns += host
            }
        }
        if (pendingDns.isEmpty()) return false
        return withTimeoutOrNull(timeoutMs) {
            val result = CompletableDeferred<Boolean>()
            dnsScope.launch {
                val matched = runCatching {
                    pendingDns.any { host ->
                        val addresses = runCatching { dnsLookup(host) }.getOrDefault(emptyList())
                        addresses.any { isPrivateOrLinkLocal(it) }
                    }
                }.getOrDefault(false)
                result.complete(matched)
            }
            result.await()
        } ?: false
    }

    companion object {
        const val DEFAULT_DNS_TIMEOUT_MS: Long = 1_500L

        fun candidateHosts(domain: String, outboundProxy: String?): List<String> =
            listOfNotNull(extractHost(outboundProxy), extractHost(domain)).distinct()

        /**
         * Extracts the bare host/IP from a SIP domain or outbound proxy value such as:
         * `192.168.1.10`, `192.168.1.10:5060`, `pbx.local`, `[fd00::1]:5061`,
         * `sip:10.0.0.5:5060;lr`, or `<sips:user@pbx.local:5061;transport=tls>`.
         */
        fun extractHost(raw: String?): String? {
            if (raw.isNullOrBlank()) return null
            var s = raw.trim()
            if (s.startsWith('<') && s.endsWith('>') && s.length >= 2) {
                s = s.substring(1, s.length - 1).trim()
            }
            val lower = s.lowercase()
            when {
                lower.startsWith("sips:") -> s = s.substring(5)
                lower.startsWith("sip:") -> s = s.substring(4)
            }
            // Strip URI parameters, query, or path.
            val cutIdx = s.indexOfAny(charArrayOf(';', '?', '/'))
            if (cutIdx >= 0) s = s.substring(0, cutIdx)
            // Strip optional userinfo (user@host).
            val atIdx = s.lastIndexOf('@')
            if (atIdx >= 0) s = s.substring(atIdx + 1)
            s = s.trim()
            if (s.isEmpty()) return null

            val host = if (s.startsWith('[')) {
                val closeIdx = s.indexOf(']')
                if (closeIdx <= 1) return null
                s.substring(1, closeIdx).substringBefore('%')
            } else {
                val firstColon = s.indexOf(':')
                val lastColon = s.lastIndexOf(':')
                when {
                    firstColon < 0 -> s
                    firstColon == lastColon -> s.substring(0, firstColon) // host:port
                    else -> s.substringBefore('%') // unbracketed IPv6
                }
            }
            val cleaned = host.trim().trimEnd('.')
            return cleaned.ifEmpty { null }
        }

        /** Synchronously classifies an extracted host without performing any DNS queries. */
        fun classifyHostSync(host: String): HostLocality {
            val normalized = host.trim().trimEnd('.').lowercase()
            if (normalized.isEmpty()) return HostLocality.Public
            if (normalized == "local" || normalized.endsWith(".local")) return HostLocality.Local
            val literal = parseIpLiteral(normalized)
            if (literal != null) {
                return if (isPrivateOrLinkLocal(literal)) HostLocality.Local else HostLocality.Public
            }
            return HostLocality.NeedsDns
        }

        /**
         * Returns true if [address] is in RFC 1918 IPv4 (`10/8`, `172.16/12`, `192.168/16`),
         * link-local IPv4 (`169.254/16`), IPv6 ULA (`fc00::/7`), or IPv6 link-local (`fe80::/10`).
         */
        fun isPrivateOrLinkLocal(address: InetAddress): Boolean = when (address) {
            is Inet4Address -> {
                val bytes = address.address
                val b0 = bytes[0].toInt() and 0xFF
                val b1 = bytes[1].toInt() and 0xFF
                b0 == 10 ||
                    (b0 == 172 && b1 in 16..31) ||
                    (b0 == 192 && b1 == 168) ||
                    (b0 == 169 && b1 == 254)
            }
            is Inet6Address -> {
                val bytes = address.address
                val b0 = bytes[0].toInt() and 0xFF
                val b1 = bytes[1].toInt() and 0xFF
                (b0 and 0xFE) == 0xFC || // fc00::/7 (ULA)
                    (b0 == 0xFE && (b1 and 0xC0) == 0x80) // fe80::/10 (link-local)
            }
            else -> false
        }

        private fun parseIpLiteral(host: String): InetAddress? {
            parseIpv4Literal(host)?.let { return it }
            if (':' in host && host.all { it in '0'..'9' || it in 'a'..'f' || it in 'A'..'F' || it == ':' || it == '.' }) {
                return runCatching { InetAddress.getByName("[$host]") }.getOrNull()
            }
            return null
        }

        private fun parseIpv4Literal(host: String): InetAddress? {
            val parts = host.split('.')
            if (parts.size != 4) return null
            val bytes = ByteArray(4)
            for (i in 0 until 4) {
                val p = parts[i]
                if (p.isEmpty() || p.length > 3 || !p.all { it in '0'..'9' }) return null
                val v = p.toIntOrNull() ?: return null
                if (v !in 0..255) return null
                bytes[i] = v.toByte()
            }
            return runCatching { InetAddress.getByAddress(bytes) }.getOrNull()
        }
    }
}
