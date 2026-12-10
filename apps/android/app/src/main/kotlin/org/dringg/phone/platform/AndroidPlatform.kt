package org.dringg.phone.platform

import android.content.Context
import android.content.SharedPreferences
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import androidx.core.content.edit
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.platform.Clock
import org.dringg.app.core.platform.InterfaceKind
import org.dringg.app.core.platform.NetworkPathSnapshot
import org.dringg.app.core.platform.Preferences
import org.dringg.app.core.presentation.NetworkSummary
import java.net.Inet4Address
import java.net.Inet6Address
import java.util.TimeZone

/** [Preferences] over a private SharedPreferences file (non-secret settings and hints only). */
class SharedPreferencesStore(private val prefs: SharedPreferences) : Preferences {
    override fun getString(key: String): String? = prefs.getString(key, null)
    override fun setString(key: String, value: String) = prefs.edit { putString(key, value) }
    override fun remove(key: String) = prefs.edit { remove(key) }

    companion object {
        fun open(context: Context) = SharedPreferencesStore(context.getSharedPreferences("dringg.settings", Context.MODE_PRIVATE))
    }
}

/** The wall clock with the device's current time zone. */
object AndroidClock : Clock {
    override fun now(): Timestamp = Timestamp(System.currentTimeMillis())
    override fun utcOffsetMinutes(at: Timestamp): Int = TimeZone.getDefault().getOffset(at.millis) / 60_000
}

/** What the app reads from the default network: the path snapshot, the DNS servers for the core and a diagnostics line. */
data class NetworkReading(val snapshot: NetworkPathSnapshot, val dnsServers: List<String>, val summary: NetworkSummary)

/** Observes the active network path and DNS servers. Production uses [AndroidNetworkMonitor]; tests inject a fake. */
interface NetworkMonitor {
    fun readNow(): NetworkReading
    fun start(onChange: (NetworkReading) -> Unit)
    fun stop()
}

/**
 * Follows the default network with `ConnectivityManager.registerDefaultNetworkCallback` and reports a
 * [NetworkPathSnapshot] on every change (callbacks arrive on a ConnectivityManager thread). Interface names are kept
 * only for comparison and never logged; no addresses leave this class except the DNS server literals the core needs
 * (dringg.h: Android apps must pass the active network's DNS servers).
 */
class AndroidNetworkMonitor(context: Context) : NetworkMonitor {
    private val cm = context.getSystemService(ConnectivityManager::class.java)
    @Volatile private var callback: ConnectivityManager.NetworkCallback? = null
    @Volatile var latest: NetworkReading? = null
        private set

    /** The current default network right now (also before [start]). */
    override fun readNow(): NetworkReading {
        val n = cm?.activeNetwork
        return read(n?.let { cm.getNetworkCapabilities(it) }, n?.let { cm.getLinkProperties(it) })
    }

    override fun start(onChange: (NetworkReading) -> Unit) {
        if (callback != null || cm == null) return
        val cb = object : ConnectivityManager.NetworkCallback() {
            private var current: Network? = null
            private var caps: NetworkCapabilities? = null
            private var link: LinkProperties? = null

            private fun emit() {
                // API 26+ delivers capabilities and link properties after onAvailable. Wait for both so the
                // initial baseline does not look like an interface/IP change and restart a newly registered call.
                if (caps == null || link == null) return
                val r = read(caps, link)
                latest = r
                onChange(r)
            }

            override fun onAvailable(network: Network) {
                current = network
                caps = null
                link = null
            }

            override fun onCapabilitiesChanged(network: Network, networkCapabilities: NetworkCapabilities) {
                if (current != network) return
                caps = networkCapabilities
                emit()
            }

            override fun onLinkPropertiesChanged(network: Network, linkProperties: LinkProperties) {
                if (current != network) return
                link = linkProperties
                emit()
            }

            override fun onLost(network: Network) {
                if (current != network) return
                current = null
                caps = null
                link = null
                val r = read(null, null)
                latest = r
                onChange(r)
            }
        }
        callback = cb
        cm.registerDefaultNetworkCallback(cb)
        if (cm.activeNetwork == null) {
            val r = read(null, null)
            latest = r
            onChange(r)
        }
    }

    override fun stop() {
        callback?.let { runCatching { cm?.unregisterNetworkCallback(it) } }
        callback = null
    }

    private fun read(caps: NetworkCapabilities?, link: LinkProperties?): NetworkReading {
        val satisfied = caps?.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET) == true
        val kinds = buildList {
            if (caps == null) return@buildList
            if (caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)) add(InterfaceKind.Wifi)
            if (caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR)) add(InterfaceKind.Cellular)
            if (caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET)) add(InterfaceKind.Wired)
            if (caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) add(InterfaceKind.Vpn)
            if (isEmpty()) add(InterfaceKind.Other)
        }
        val addresses = link?.linkAddresses?.map { it.address }.orEmpty()
        val v4 = addresses.any { it is Inet4Address && !it.isLoopbackAddress }
        val v6 = addresses.any { it is Inet6Address && !it.isLinkLocalAddress && !it.isLoopbackAddress }
        val names = setOfNotNull(link?.interfaceName)
        val dns = link?.dnsServers.orEmpty().mapNotNull { a ->
            when (a) {
                is Inet4Address -> a.hostAddress
                // Zone ids ("%wlan0") are refused by the core; link-local DNS servers are skipped.
                is Inet6Address -> if (a.isLinkLocalAddress) null else "[${a.hostAddress?.substringBefore('%')}]"
                else -> null
            }
        }.take(4)
        val snapshot = NetworkPathSnapshot(
            satisfied = satisfied,
            primary = kinds.firstOrNull { it != InterfaceKind.Vpn } ?: kinds.firstOrNull(),
            interfaceNames = names,
            supportsIpv4 = if (link == null) true else v4,
            supportsIpv6 = if (link == null) true else v6,
        )
        val summary = NetworkSummary(
            connected = satisfied,
            validated = caps?.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED) == true,
            interfaces = kinds,
            ipv4 = v4,
            ipv6 = v6,
            metered = caps?.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED) == false,
            dnsServerCount = dns.size,
        )
        return NetworkReading(snapshot, dns, summary)
    }
}
