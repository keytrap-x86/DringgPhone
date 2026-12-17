package org.dringg.phone.push

import org.junit.Assert.*
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.net.URI
import java.net.URL
import java.security.cert.Certificate
import javax.net.ssl.HttpsURLConnection

/** Actual request/parser execution over an in-memory HTTPS connection; no socket, TLS override or secret store. */
class HostedGatewayHttpClientRecoveryTest {
    private val own = "ins_" + "1".repeat(32)
    private val remote = "acc_" + "3".repeat(32)
    private val session = HostedGatewaySession(own, "ten_" + "2".repeat(32), "dpi_" + "a".repeat(43))

    private fun payload(epoch: String? = null) = """{"revision":7,"lease_seconds":3,"accounts":[{"account_id":"$remote","label":"Office","master":{"installation_id":"$own","name":"Phone","kind":"mobile"}${epoch?.let { ",\"direct_registration_epoch\":$it" }.orEmpty()}}],"devices":[{"installation_id":"$own","name":"Phone","kind":"mobile","online":true}]}"""

    private class Connection(payload: String, private val status: Int = 200) : HttpsURLConnection(URL("https://gateway.example")) {
        var inputClosed = false
        var outputClosed = false
        var disconnected = false
        val request = object : ByteArrayOutputStream() { override fun close() { outputClosed = true; super.close() } }
        private val response = object : ByteArrayInputStream(payload.toByteArray()) { override fun close() { inputClosed = true; super.close() } }
        override fun getOutputStream() = request
        override fun getInputStream() = response
        override fun getResponseCode() = status
        override fun getContentLengthLong() = -1L
        override fun disconnect() { disconnected = true }
        override fun usingProxy() = false
        override fun connect() { fail("fake connection must never open a socket") }
        override fun getCipherSuite() = "test-only"
        override fun getLocalCertificates(): Array<Certificate>? = null
        override fun getServerCertificates(): Array<Certificate> = emptyArray()
    }

    private fun client(connection: Connection, opened: MutableList<URI> = mutableListOf()) =
        HostedGatewayHttpClient("https://gateway.example", "phone.example:5061") { uri -> opened += uri; connection }

    @Test fun syncAndMasterNegotiateRecoveryAndKeepRequestBounds() {
        for (master in listOf(false, true)) {
            val connection = Connection(payload("1")); val opened = mutableListOf<URI>()
            val client = client(connection, opened)
            val snapshot = if (master) client.setMasterPreference(session, remote, true)
                else client.realtimeSync(session, "Phone", setOf(remote), null, setOf(remote), emptySet())
            assertEquals(1L, snapshot.accounts.single().directRegistrationEpoch)
            assertEquals(listOf(URI("https://gateway.example/v1/realtime/${if (master) "master" else "sync"}")), opened)
            assertEquals("POST", connection.requestMethod)
            assertEquals("1", connection.getRequestProperty("X-Dringg-Realtime-Direct-Recovery"))
            assertEquals("1", connection.getRequestProperty("X-Dringg-Realtime-Provider-Status"))
            assertEquals("3", connection.getRequestProperty("X-Dringg-Realtime-Lease"))
            assertEquals(1_250, connection.connectTimeout); assertEquals(1_750, connection.readTimeout)
            assertFalse(connection.instanceFollowRedirects)
            assertTrue(connection.outputClosed && connection.inputClosed && connection.disconnected)
            val body = connection.request.toString("UTF-8")
            assertFalse(body.contains(session.bearer))
            assertTrue(if (master) body.contains("this_device") else body.contains("enabled_accounts"))
        }
    }

    @Test fun oldServerAndIntegerBoundsAreParsedWithoutCoercion() {
        for ((wire, expected) in listOf(null to null, "0" to 0L, "9223372036854775807" to Long.MAX_VALUE)) {
            val connection = Connection(payload(wire))
            assertEquals(expected, client(connection).realtimeSync(session, "Phone", setOf(remote), null, setOf(remote), emptySet()).accounts.single().directRegistrationEpoch)
            assertTrue(connection.disconnected && connection.inputClosed && connection.outputClosed)
        }
        for (wire in listOf("-1", "true", "null", "\"1\"", "1.5", "1.0", "9223372036854775808", "1e30")) {
            val connection = Connection(payload(wire))
            try { client(connection).realtimeSync(session, "Phone", setOf(remote), null, setOf(remote), emptySet()); fail("malformed epoch accepted: $wire") }
            catch (error: HostedGatewayFailure) { assertEquals(HostedGatewayProblem.Response, error.problem) }
            assertTrue(connection.disconnected && connection.inputClosed && connection.outputClosed)
        }
    }

    @Test fun responseSizeFailureClosesStreamsAndUnrelatedRequestsDoNotNegotiate() {
        val oversized = Connection(" ".repeat(70_000))
        try { client(oversized).realtimeSync(session, "Phone", setOf(remote), null, setOf(remote), emptySet()); fail("oversized response accepted") }
        catch (error: HostedGatewayFailure) { assertEquals(HostedGatewayProblem.Response, error.problem) }
        assertTrue(oversized.disconnected && oversized.inputClosed && oversized.outputClosed)
        val delete = Connection("", 204); val opened = mutableListOf<URI>()
        client(delete, opened).deleteAccount(session, remote)
        assertEquals("DELETE", delete.requestMethod)
        assertEquals("/v1/accounts/$remote", opened.single().path)
        assertNull(delete.getRequestProperty("X-Dringg-Realtime-Direct-Recovery"))
        assertNull(delete.getRequestProperty("X-Dringg-Realtime-Provider-Status"))
        assertEquals(5_000, delete.readTimeout); assertTrue(delete.disconnected)
    }

    @Test fun negotiatedProviderStatusAndObservedAtAreParsedStrictly() {
        val okPayload = """{"revision":8,"lease_seconds":3,"accounts":[{"account_id":"$remote","label":"Office","master":{"installation_id":"$own","name":"Phone","kind":"mobile"},"direct_registration_epoch":0,"provider_status":"failed","observed_at":1700000000}],"devices":[{"installation_id":"$own","name":"Phone","kind":"mobile","online":true}]}"""
        val okConn = Connection(okPayload)
        val okSnap = client(okConn).realtimeSync(session, "Phone", setOf(remote), null, setOf(remote), emptySet())
        assertEquals(HostedProviderStatus.Failed, okSnap.accounts.single().providerStatus)
        assertEquals(1_700_000_000L, okSnap.accounts.single().observedAt)

        val nullObsPayload = """{"revision":8,"lease_seconds":3,"accounts":[{"account_id":"$remote","label":"Office","master":null,"provider_status":"pending","observed_at":null}],"devices":[{"installation_id":"$own","name":"Phone","kind":"mobile","online":true}]}"""
        val nullObsSnap = client(Connection(nullObsPayload)).realtimeSync(session, "Phone", emptySet(), null, setOf(remote), emptySet())
        assertEquals(HostedProviderStatus.Pending, nullObsSnap.accounts.single().providerStatus)
        assertNull(nullObsSnap.accounts.single().observedAt)

        for (bad in listOf(
            """{"revision":8,"lease_seconds":3,"accounts":[{"account_id":"$remote","label":"Office","master":null,"provider_status":"bogus","observed_at":1700000000}],"devices":[{"installation_id":"$own","name":"Phone","kind":"mobile","online":true}]}""",
            """{"revision":8,"lease_seconds":3,"accounts":[{"account_id":"$remote","label":"Office","master":null,"provider_status":"registered"}],"devices":[{"installation_id":"$own","name":"Phone","kind":"mobile","online":true}]}""",
            """{"revision":8,"lease_seconds":3,"accounts":[{"account_id":"$remote","label":"Office","master":null,"observed_at":1700000000}],"devices":[{"installation_id":"$own","name":"Phone","kind":"mobile","online":true}]}""",
        )) {
            try {
                client(Connection(bad)).realtimeSync(session, "Phone", emptySet(), null, setOf(remote), emptySet())
                fail("malformed provider status accepted: $bad")
            } catch (error: HostedGatewayFailure) {
                assertEquals(HostedGatewayProblem.Response, error.problem)
            }
        }
    }

    @Test fun publicConstructorRetainsStrictHttpsOriginValidation() {
        for (origin in listOf("http://gateway.example", "https://user:secret@gateway.example", "https://gateway.example/path", "https://gateway.example:444")) {
            try { HostedGatewayHttpClient(origin, "phone.example:5061"); fail("unsafe origin accepted") }
            catch (_: IllegalArgumentException) { /* expected before a connection exists */ }
        }
    }
}
