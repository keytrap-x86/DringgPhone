package org.dringg.app.core

import org.dringg.app.core.handoff.HandoffAction
import org.dringg.app.core.handoff.HandoffOffer
import org.dringg.app.core.handoff.HandoffStatus
import org.dringg.app.core.handoff.HandoffWire
import org.dringg.app.core.handoff.JsonValue
import org.dringg.app.core.handoff.StrictJson
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

/**
 * Contract check: the strict decoders and the request encoders agree with what the REAL gateway code sends and accepts.
 * The fixture is captured from infrastructure/hosted-push-gateway by tests/handoff_contract_capture.py (the gateway suite
 * fails when it is stale); the iOS suite reads the same file (HandoffGatewayContractTests.swift).
 */
class HandoffGatewayContractTest {
    private class Exchange(val label: String, val action: String, val request: String, val status: Int, val response: String)

    private fun fixture(): List<Exchange> {
        var dir: File? = File("").absoluteFile
        while (dir != null && !File(dir, FIXTURE).isFile) dir = dir.parentFile
        assertNotNull("$FIXTURE not found above the working directory", dir)
        val root = StrictJson.parse(File(dir, FIXTURE).readText()) as JsonValue.Obj
        return (root.fields.getValue("exchanges") as JsonValue.Arr).items.map {
            val f = (it as JsonValue.Obj).fields
            fun s(k: String) = (f.getValue(k) as JsonValue.Str).value
            Exchange(s("label"), s("action"), s("request"), (f.getValue("status") as JsonValue.Num).text.toInt(), s("response"))
        }
    }

    private fun obj(text: String) = (StrictJson.parse(text) as JsonValue.Obj).fields
    private fun str(v: JsonValue?) = (v as JsonValue.Str).value

    private fun expectedStatus(http: Int) = when (http) {
        in 200..299 -> HandoffStatus.Ok
        409 -> HandoffStatus.Conflict
        400, 403, 404 -> HandoffStatus.Rejected
        else -> HandoffStatus.Unreachable
    }

    @Test fun everyGatewayAnswerIsDecodedAndEveryRequestEncodedAlike() {
        val exchanges = fixture()
        assertTrue("fixture has exchanges", exchanges.size > 20)
        val states = mutableSetOf<String>()
        var nullClaimer = 0
        var claimer = 0
        for (e in exchanges) {
            // Sync exchanges (with and without X-Dringg-Realtime-Handoff) are checked by the app's sync decoder test
            // (HostedGatewayHandoffHttpTest), which owns that parser.
            if (e.action == "sync") continue
            val what = "${e.label} (${e.status})"
            assertEquals(what, expectedStatus(e.status), HandoffWire.statusOf(e.status))
            when (e.action) {
                "peers" -> {
                    assertEquals(what, HandoffWire.peersBody(str(obj(e.request)["account_id"])), e.request)
                    val raw = (obj(e.response).getValue("devices") as JsonValue.Arr).items
                    val peers = HandoffWire.decodePeers(e.response)
                    assertNotNull("$what: peers refused", peers)
                    assertEquals(what, raw.map { str((it as JsonValue.Obj).fields["name"]) }, peers!!.map { it.device.name })
                }
                "list" -> {
                    assertEquals(what, HandoffWire.LIST_BODY, e.request)
                    val raw = (obj(e.response).getValue("handoffs") as JsonValue.Arr).items.map { (it as JsonValue.Obj).fields }
                    val list = HandoffWire.decodeList(e.response)
                    assertNotNull("$what: listing refused", list)
                    assertEquals("$what: a record was dropped", raw.size, list!!.size)
                    raw.zip(list).forEach { (r, rec) ->
                        assertEquals(what, str(r["state"]), rec.state.wire)
                        assertEquals(what, str(r["role"]), rec.role.wire)
                        assertEquals(what, str(r["caller_name"]), rec.callerName)
                        assertEquals(what, str(r["caller_number"]), rec.callerNumber)
                        assertEquals(what, r["claimed_by"] is JsonValue.Null, rec.claimedBy == null)
                        states += rec.state.wire
                        if (rec.claimedBy == null) nullClaimer++ else claimer++
                    }
                }
                "offer" -> {
                    val f = obj(e.request)
                    if (f.size == 5) {
                        val offer = HandoffOffer(str(f["account_id"]), (f.getValue("targets") as JsonValue.Arr).items.map { str(it) },
                            str(f["slot"]), str(f["caller_name"]), str(f["caller_number"]))
                        assertEquals(what, e.request, HandoffWire.offerBody(offer))
                    }
                    val reply = HandoffWire.offerReply(e.status, e.response)
                    assertEquals(what, expectedStatus(e.status), reply.status)
                    if (e.status == 201) assertEquals(what, str(obj(e.response)["handoff_id"]), reply.handoffId)
                }
                else -> {
                    val action = HandoffAction.entries.single { it.path == e.action }
                    val id = str(obj(e.request)["handoff_id"])
                    assertEquals(what, HandoffWire.actBody(id), e.request)
                    val reply = HandoffWire.actReply(action, id, e.status, e.response)
                    assertEquals(what, expectedStatus(e.status), reply.status)
                    if (e.status == 200 && action == HandoffAction.Claim) assertEquals(what, str(obj(e.response)["slot"]), reply.slot)
                    if (e.status == 200 && action != HandoffAction.Claim) assertEquals(what, str(obj(e.response)["state"]), reply.state?.wire)
                }
            }
        }
        assertEquals(setOf("offered", "claimed", "completed", "failed", "declined", "cancelled", "expired"), states)
        assertTrue("claimed_by null and non-null both covered", nullClaimer > 0 && claimer > 0)
    }

    private companion object {
        const val FIXTURE = "infrastructure/hosted-push-gateway/tests/handoff_contract.json"
    }
}
