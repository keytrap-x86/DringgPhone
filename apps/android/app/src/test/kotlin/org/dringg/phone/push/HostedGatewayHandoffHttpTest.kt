package org.dringg.phone.push

import org.dringg.app.core.handoff.HandoffAction
import org.dringg.app.core.handoff.HandoffOffer
import org.dringg.app.core.handoff.HandoffState
import org.dringg.app.core.handoff.HandoffStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.net.URI
import java.net.URL
import java.security.cert.Certificate
import javax.net.ssl.HttpsURLConnection

/** The eight /v1/handoff endpoints over an in-memory HTTPS connection: bodies, bearer, bounds and the status mapping. */
class HostedGatewayHandoffHttpTest {
    private val own = "ins_" + "1".repeat(32)
    private val peer = "ins_" + "2".repeat(32)
    private val account = "acc_" + "3".repeat(32)
    private val hid = "hof_" + "5".repeat(32)
    private val session = HostedGatewaySession(own, "ten_" + "2".repeat(32), "dpi_" + "a".repeat(43))

    private class Connection(payload: String, private val status: Int = 200, private val fail: Boolean = false,
        private val retryAfter: String? = null) : HttpsURLConnection(URL("https://gateway.example")) {
        override fun getHeaderField(name: String?): String? = if (name.equals("Retry-After", true)) retryAfter else null
        var disconnected = false
        val request = ByteArrayOutputStream()
        private val response = ByteArrayInputStream(payload.toByteArray())
        override fun getOutputStream() = request
        override fun getInputStream() = response
        override fun getResponseCode(): Int { if (fail) throw IOException("reset"); return status }
        override fun getContentLengthLong() = -1L
        override fun disconnect() { disconnected = true }
        override fun usingProxy() = false
        override fun connect() { fail("fake connection must never open a socket") }
        override fun getCipherSuite() = "test-only"
        override fun getLocalCertificates(): Array<Certificate>? = null
        override fun getServerCertificates(): Array<Certificate> = emptyArray()
    }

    private fun client(c: Connection, opened: MutableList<URI> = mutableListOf()) =
        HostedGatewayHttpClient("https://gateway.example", "phone.example:5061") { uri -> opened += uri; c }

    @Test fun endpointsBodiesAndBounds() {
        val opened = mutableListOf<URI>()
        val peers = Connection("{\"devices\":[{\"installation_id\":\"$peer\",\"name\":\"Phone\",\"kind\":\"mobile\",\"online\":true}]}")
        assertEquals(peer, client(peers, opened).handoffPeers(session, account).value!!.single().device.installationId)
        assertEquals("{\"account_id\":\"$account\"}", peers.request.toString("UTF-8"))
        assertEquals("POST", peers.requestMethod)
        assertEquals("Bearer ${session.bearer}", peers.getRequestProperty("Authorization"))
        assertFalse(peers.instanceFollowRedirects)
        assertTrue("connect + read stay within the 3 s request budget", peers.connectTimeout + peers.readTimeout <= 4_000)
        assertTrue(peers.disconnected)

        val list = Connection("{\"handoffs\":[]}")
        assertEquals(0, client(list, opened).handoffList(session).value!!.size)
        assertEquals("{}", list.request.toString("UTF-8"))

        val offer = Connection("{\"handoff_id\":\"$hid\",\"expires_in\":20}", 201)
        val reply = client(offer, opened).handoffOffer(session, HandoffOffer(account, listOf(peer), "705", "Alice", "0612"))
        assertEquals(HandoffStatus.Ok, reply.status)
        assertEquals(hid, reply.handoffId)
        assertTrue(offer.request.toString("UTF-8").contains("\"slot\":\"705\""))

        for ((action, body) in listOf(HandoffAction.Claim to "{\"slot\":\"705\"}", HandoffAction.Complete to "{\"state\":\"completed\"}",
            HandoffAction.Release to "{\"state\":\"failed\"}", HandoffAction.Decline to "{\"state\":\"offered\"}",
            HandoffAction.Cancel to "{\"state\":\"cancelled\"}")) {
            val c = Connection(body)
            val r = client(c, opened).handoffAct(session, action, hid)
            assertEquals("$action", HandoffStatus.Ok, r.status)
            assertEquals("{\"handoff_id\":\"$hid\"}", c.request.toString("UTF-8"))
            if (action == HandoffAction.Claim) assertEquals("705", r.slot)
            if (action == HandoffAction.Cancel) assertEquals(HandoffState.Cancelled, r.state)
        }
        assertEquals(listOf("peers", "list", "offer", "claim", "complete", "release", "decline", "cancel").map { URI("https://gateway.example/v1/handoff/$it") }, opened)
    }

    @Test fun statusMappingAndFailures() {
        for ((status, want) in listOf(409 to HandoffStatus.Conflict, 400 to HandoffStatus.Rejected, 403 to HandoffStatus.Rejected,
            404 to HandoffStatus.Rejected, 401 to HandoffStatus.Unreachable, 429 to HandoffStatus.Unreachable, 500 to HandoffStatus.Unreachable)) {
            assertEquals("$status", want, client(Connection("{}", status)).handoffAct(session, HandoffAction.Claim, hid).status)
        }
        assertEquals("transport error", HandoffStatus.Unreachable, client(Connection("", fail = true)).handoffAct(session, HandoffAction.Claim, hid).status)
        assertEquals("invalid body", HandoffStatus.Unreachable, client(Connection("{\"slot\":\"705\",\"x\":1}")).handoffAct(session, HandoffAction.Claim, hid).status)
        assertNull("a failed listing is null", client(Connection("{}", 500)).handoffList(session).value)
        assertNull(client(Connection("", fail = true)).handoffPeers(session, account).value)
        assertNull("oversized", client(Connection("{\"handoffs\":[" + " ".repeat(70_000) + "]}")).handoffList(session).value)
        val old = client(Connection("{\"error\":\"not_found\"}", 404)).handoffList(session)
        assertTrue("404: the gateway has no handoff endpoints", old.unsupported && old.value == null)
        val limited = client(Connection("{}", 429, retryAfter = "7")).handoffPeers(session, account)
        assertEquals("429 honours Retry-After", 7_000L, limited.retryAfterMillis)
        // Refused locally: nothing is opened.
        val none = mutableListOf<URI>()
        val c = Connection("{}")
        assertEquals(HandoffStatus.Rejected, client(c, none).handoffAct(session, HandoffAction.Claim, "hof_nope").status)
        assertEquals(HandoffStatus.Rejected, client(c, none).handoffOffer(session, HandoffOffer(account, listOf(peer), "70 5", "", "")).status)
        assertNull(client(c, none).handoffPeers(session, "acc_1").value)
        assertTrue(none.isEmpty())
    }

    /** The sync decoder against the two sync exchanges of the shared contract fixture (with and without the header). */
    @Test fun syncAcceptsTheOptionalHandoffRevisionFromTheContractFixture() {
        var dir: java.io.File? = java.io.File("").absoluteFile
        val path = "infrastructure/hosted-push-gateway/tests/handoff_contract.json"
        while (dir != null && !java.io.File(dir, path).isFile) dir = dir.parentFile
        val fixture = org.json.JSONObject(java.io.File(dir!!, path).readText()).getJSONArray("exchanges")
        val syncs = (0 until fixture.length()).map { fixture.getJSONObject(it) }.filter { it.getString("action") == "sync" }
        assertEquals(2, syncs.size)
        for (e in syncs) {
            val asked = e.getJSONObject("headers").optString("X-Dringg-Realtime-Handoff") == "1"
            val body = e.getString("response")
            val own = org.json.JSONObject(body).getJSONArray("devices").getJSONObject(0).getString("installation_id")
            val connection = Connection(body)
            val snapshot = HostedGatewayHttpClient("https://gateway.example", "phone.example:5061") { connection }
                .realtimeSync(HostedGatewaySession(own, session.tenantId, session.bearer), "Phone", emptySet(), null, emptySet(), emptySet())
            assertEquals("${e.getString("label")}: handoff_revision only when asked", asked, snapshot.handoffRevision != null)
            assertEquals("the client always asks", "1", connection.getRequestProperty("X-Dringg-Realtime-Handoff"))
        }
        // Any other unknown key, or a non-integer handoff_revision, is still refused.
        val with = syncs.first { it.getJSONObject("headers").has("X-Dringg-Realtime-Handoff") }.getString("response")
        val own = org.json.JSONObject(with).getJSONArray("devices").getJSONObject(0).getString("installation_id")
        for (bad in listOf(with.replaceFirst("{", "{\"x\":1,"), with.replace(Regex("\"handoff_revision\":\\d+"), "\"handoff_revision\":\"1\""),
            with.replace(Regex("\"handoff_revision\":\\d+"), "\"handoff_revision\":-1"))) {
            try {
                HostedGatewayHttpClient("https://gateway.example", "phone.example:5061") { Connection(bad) }
                    .realtimeSync(HostedGatewaySession(own, session.tenantId, session.bearer), "Phone", emptySet(), null, emptySet(), emptySet())
                fail("accepted: $bad")
            } catch (error: HostedGatewayFailure) { assertEquals(HostedGatewayProblem.Response, error.problem) }
        }
    }
}
