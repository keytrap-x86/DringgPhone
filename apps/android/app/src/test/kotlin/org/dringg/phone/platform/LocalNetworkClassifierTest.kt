package org.dringg.phone.platform

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.InetAddress
import java.net.UnknownHostException

class LocalNetworkClassifierTest {
    @Test
    fun extractsHostsFromDomainsAndSipUris() {
        assertEquals("192.168.1.10", LocalNetworkClassifier.extractHost("192.168.1.10"))
        assertEquals("192.168.1.10", LocalNetworkClassifier.extractHost("192.168.1.10:5060"))
        assertEquals("pbx.local", LocalNetworkClassifier.extractHost("pbx.local."))
        assertEquals("pbx.local", LocalNetworkClassifier.extractHost("sip:1042@pbx.local:5060;transport=tcp"))
        assertEquals("10.0.2.2", LocalNetworkClassifier.extractHost("<sips:10.0.2.2:5061;lr>"))
        assertEquals("fe80::1", LocalNetworkClassifier.extractHost("[fe80::1%wlan0]:5060"))
        assertEquals("fd00::42", LocalNetworkClassifier.extractHost("fd00::42"))
        assertNull(LocalNetworkClassifier.extractHost("   "))
        assertNull(LocalNetworkClassifier.extractHost(null))
    }

    @Test
    fun classifiesPrivateAndLinkLocalLiteralsSynchronously() {
        val localHosts = listOf(
            "10.0.0.1",
            "10.0.2.2",
            "10.255.255.254",
            "172.16.0.1",
            "172.31.255.254",
            "192.168.0.1",
            "192.168.1.10",
            "169.254.0.1",
            "169.254.169.254",
            "fc00::1",
            "fd12:3456:789a::1",
            "fe80::1",
            "febf::dead:beef",
            "pbx.local",
            "OFFICE.LOCAL.",
        )
        for (host in localHosts) {
            assertEquals("Expected $host to be Local", HostLocality.Local, LocalNetworkClassifier.classifyHostSync(host))
        }

        val publicLiterals = listOf(
            "8.8.8.8",
            "1.1.1.1",
            "172.15.255.255",
            "172.32.0.1",
            "192.169.1.1",
            "169.253.0.1",
            "2001:db8::1",
            "2606:4700:4700::1111",
        )
        for (host in publicLiterals) {
            assertEquals("Expected $host to be Public", HostLocality.Public, LocalNetworkClassifier.classifyHostSync(host))
        }

        assertEquals(HostLocality.NeedsDns, LocalNetworkClassifier.classifyHostSync("sip.example.com"))
        assertEquals(HostLocality.NeedsDns, LocalNetworkClassifier.classifyHostSync("pbx.corp.internal"))
    }

    @Test
    fun inspectsBothDomainAndOutboundProxy() = runBlocking {
        val classifier = LocalNetworkClassifier(
            ioDispatcher = Dispatchers.IO,
            dnsLookup = { listOf(InetAddress.getByAddress(byteArrayOf(93, 184.toByte(), 216.toByte(), 34))) },
        )
        assertTrue(classifier.isKnownLocalAccount("192.168.1.10", null))
        assertTrue(classifier.isKnownLocalAccount("sip.example.com", "sip:10.0.2.2:5060;lr"))
        assertFalse(classifier.isKnownLocalAccount("sip.example.com", "sip:proxy.example.com:5061;lr"))
        assertFalse(classifier.isLocalAccount("sip.example.com", "sip:proxy.example.com:5061;lr"))
    }

    @Test
    fun asyncDnsClassifiesResolvedPrivateAndPublicAddresses() = runBlocking {
        val classifier = LocalNetworkClassifier(
            ioDispatcher = Dispatchers.IO,
            dnsLookup = { host ->
                when (host) {
                    "pbx.corp.internal" -> listOf(InetAddress.getByAddress(byteArrayOf(192.toByte(), 168.toByte(), 10, 5)))
                    "ipv6.corp.internal" -> listOf(InetAddress.getByName("fd00::10"))
                    "sip.example.com" -> listOf(InetAddress.getByAddress(byteArrayOf(93, 184.toByte(), 216.toByte(), 34)))
                    else -> throw UnknownHostException(host)
                }
            },
        )
        assertTrue(classifier.isLocalAccount("pbx.corp.internal", null))
        assertTrue(classifier.isLocalAccount("ipv6.corp.internal", null))
        assertFalse(classifier.isLocalAccount("sip.example.com", null))
        assertFalse(classifier.isLocalAccount("missing.invalid", null))
    }

    @Test
    fun slowDnsTimesOutCleanlyWithoutBlocking() = runBlocking {
        val classifier = LocalNetworkClassifier(
            ioDispatcher = Dispatchers.IO,
            timeoutMs = 100L,
            dnsLookup = {
                Thread.sleep(2_000L)
                listOf(InetAddress.getByAddress(byteArrayOf(192.toByte(), 168.toByte(), 1, 10)))
            },
        )
        val start = System.currentTimeMillis()
        val local = classifier.isLocalAccount("slow.corp.internal", null)
        val elapsed = System.currentTimeMillis() - start
        assertFalse(local)
        assertTrue("Expected timeout near 100ms, took ${elapsed}ms", elapsed < 1_000L)
    }
}
