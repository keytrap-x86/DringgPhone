package org.dringg.app.core

import org.dringg.app.core.handoff.HandoffAction
import org.dringg.app.core.handoff.HandoffOffer
import org.dringg.app.core.handoff.HandoffRole
import org.dringg.app.core.handoff.HandoffState
import org.dringg.app.core.handoff.HandoffStatus
import org.dringg.app.core.handoff.HandoffWire
import org.dringg.app.core.handoff.ParkProblem
import org.dringg.app.core.handoff.ParkSettings
import org.dringg.app.core.handoff.Pickup
import org.dringg.app.core.handoff.PickupProblem
import org.dringg.app.core.handoff.validHandoffSlot
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Port of the desktop realtime/handoff_test.go decoding cases and domain/handoff_test.go, domain/pickup_test.go. */
class HandoffWireTest {
    private fun hex32(c: Char) = c.toString().repeat(32)
    private fun ins(c: Char) = "ins_" + hex32(c)
    private fun acc(c: Char) = "acc_" + hex32(c)

    /** A listing record; a field mapped to "" is left out, "extra" adds an unknown field. */
    private fun handoffJson(fields: Map<String, String> = emptyMap()): String {
        val base = linkedMapOf(
            "handoff_id" to "\"hof_${hex32('5')}\"", "account_id" to "\"${acc('3')}\"", "role" to "\"target\"", "state" to "\"offered\"",
            "from" to "{\"installation_id\":\"${ins('2')}\",\"name\":\"Phone\",\"kind\":\"mobile\"}",
            "caller_name" to "\"Alice Martin\"", "caller_number" to "\"0612345678\"", "claimed_by" to "null", "expires_in" to "30",
        )
        for ((k, v) in fields) if (v.isEmpty()) base.remove(k) else base[k] = v
        return "{" + base.entries.joinToString(",") { "\"${it.key}\":${it.value}" } + "}"
    }

    @Test fun decodeListIsStrict() {
        val good = "{\"handoffs\":[${handoffJson()}]}"
        val list = HandoffWire.decodeList(good)
        assertNotNull("valid listing", list)
        val h = list!!.single()
        assertEquals(HandoffRole.Target, h.role)
        assertEquals(HandoffState.Offered, h.state)
        assertEquals("Phone", h.from.name)
        assertEquals("Alice Martin", h.callerName)
        assertEquals("0612345678", h.callerNumber)
        assertNull(h.claimedBy)
        assertEquals(30L, h.expiresIn)
        val claimed = HandoffWire.decodeList("{\"handoffs\":[${handoffJson(mapOf("state" to "\"claimed\"",
            "claimed_by" to "{\"installation_id\":\"${ins('4')}\",\"name\":\"Old PC\",\"kind\":\"desktop\"}"))}]}")
        assertEquals(ins('4'), claimed!!.single().claimedBy?.installationId)
        assertEquals(0, HandoffWire.decodeList("{\"handoffs\":[]}")!!.size)
        assertEquals("whitespace is fine", 0, HandoffWire.decodeList(" {\n \"handoffs\" : [ ] } ")!!.size)
        // A record failing the strict rules is dropped alone: the rest of the listing is kept.
        val badRecords = mapOf(
            "unknown handoff field" to handoffJson(mapOf("extra" to "1")),
            "unknown device field" to handoffJson(mapOf("from" to "{\"installation_id\":\"${ins('2')}\",\"name\":\"P\",\"kind\":\"mobile\",\"x\":1}")),
            "missing claimed_by" to handoffJson(mapOf("claimed_by" to "")),
            "missing caller" to handoffJson(mapOf("caller_number" to "")),
            "null from" to handoffJson(mapOf("from" to "null")),
            "unknown state" to handoffJson(mapOf("state" to "\"parked\"")),
            "unknown role" to handoffJson(mapOf("role" to "\"both\"")),
            "bad handoff id" to handoffJson(mapOf("handoff_id" to "\"hof_x\"")),
            "bad account id" to handoffJson(mapOf("account_id" to "\"acc_1\"")),
            "bad device kind" to handoffJson(mapOf("from" to "{\"installation_id\":\"${ins('2')}\",\"name\":\"P\",\"kind\":\"tablet\"}")),
            "control in name" to handoffJson(mapOf("caller_name" to "\"a\\u0007b\"")),
            "name too long" to handoffJson(mapOf("caller_name" to "\"" + "é".repeat(129) + "\"")),
            "number too long" to handoffJson(mapOf("caller_number" to "\"" + "1".repeat(65) + "\"")),
            "string expires_in" to handoffJson(mapOf("expires_in" to "\"30\"")),
            "negative expires_in" to handoffJson(mapOf("expires_in" to "-1")),
            "fractional expires_in" to handoffJson(mapOf("expires_in" to "30.0")),
            "exponent expires_in" to handoffJson(mapOf("expires_in" to "3e1")),
            "expires_in too large" to handoffJson(mapOf("expires_in" to "3601")),
            "duplicate key in a record" to handoffJson().dropLast(1) + ",\"state\":\"offered\"}",
            "slot leaked into the record" to handoffJson(mapOf("extra" to "\"705\"")),
            "boolean as string" to handoffJson(mapOf("role" to "true")),
            "not an object" to "[]",
        )
        val other = handoffJson(mapOf("handoff_id" to "\"hof_${hex32('6')}\""))
        for ((what, record) in badRecords) {
            val kept = HandoffWire.decodeList("{\"handoffs\":[$record,$other]}")
            assertEquals("$what: the record is dropped, the rest kept", listOf("hof_" + hex32('6')), kept?.map { it.id })
        }
        assertEquals("a repeated id is dropped", 1, HandoffWire.decodeList("{\"handoffs\":[${handoffJson()},${handoffJson()}]}")!!.size)
        // The envelope itself stays strict.
        val bad = mapOf(
            "unknown top-level field" to "{\"handoffs\":[],\"x\":1}",
            "duplicate key" to "{\"handoffs\":[],\"handoffs\":[]}",
            "not an array" to "{\"handoffs\":{}}",
            "null list" to "{\"handoffs\":null}",
            "trailing data" to good + "x",
            "two documents" to good + good,
            "not an object" to "[]",
            "empty" to "",
            "unescaped control" to "{\"handoffs\":[${handoffJson(mapOf("caller_name" to "\"a\u0001b\""))}]}",
            "lone surrogate" to "{\"handoffs\":[${handoffJson(mapOf("caller_name" to "\"a\\ud800b\""))}]}",
            "too many" to "{\"handoffs\":[" + (0 until 65).joinToString(",") { i ->
                handoffJson(mapOf("handoff_id" to "\"hof_${"%032x".format(i)}\"")) } + "]}",
        )
        for ((what, body) in bad) assertNull("$what: accepted", HandoffWire.decodeList(body))
    }

    @Test fun decodePeersIsStrict() {
        fun dev(extra: String = "") = "{\"installation_id\":\"${ins('2')}\",\"name\":\"Phone\",\"kind\":\"mobile\",\"online\":true$extra}"
        val d = HandoffWire.decodePeers("{\"devices\":[${dev()}]}")
        assertTrue("valid", d != null && d.size == 1 && d[0].online)
        assertEquals(0, HandoffWire.decodePeers("{\"devices\":[]}")!!.size)
        // One invalid device record (or a repeated id) is dropped alone; the rest is kept.
        val other = dev().replace(ins('2'), ins('6'))
        for ((what, record) in mapOf(
            "unknown field" to dev(",\"x\":1"),
            "missing online" to "{\"installation_id\":\"${ins('2')}\",\"name\":\"Phone\",\"kind\":\"mobile\"}",
            "string online" to dev().replace("true", "\"true\""),
            "bad id" to dev().replace(ins('2'), "ins_1"),
            "bad kind" to dev().replace("mobile", "watch"),
            "empty name" to dev().replace("Phone", ""),
            "duplicate key in a record" to dev(",\"online\":true"),
            "not an object" to "[]",
        )) assertEquals("$what: dropped alone", listOf(ins('6')), HandoffWire.decodePeers("{\"devices\":[$record,$other]}")?.map { it.device.installationId })
        assertEquals("a repeated device is dropped", 1, HandoffWire.decodePeers("{\"devices\":[${dev()},${dev()}]}")!!.size)
        // A malformed envelope is rejected.
        for ((what, body) in mapOf(
            "unknown top" to "{\"devices\":[],\"x\":1}",
            "duplicate key" to "{\"devices\":[],\"devices\":[]}",
            "null" to "{\"devices\":null}",
            "not an array" to "{\"devices\":{}}",
            "trailing data" to "{\"devices\":[]}x",
            "more than 7" to "{\"devices\":[" + (1..8).joinToString(",") { i -> dev().replace(ins('2'), "ins_" + "%032x".format(i)) } + "]}",
        )) assertNull("$what: accepted", HandoffWire.decodePeers(body))
    }

    @Test fun requestBodiesAndReplies() {
        val offer = HandoffOffer(acc('3'), listOf(ins('2')), "705", "Alice\nMartin", "0612345678")
        assertEquals("{\"account_id\":\"${acc('3')}\",\"targets\":[\"${ins('2')}\"],\"slot\":\"705\",\"caller_name\":\"AliceMartin\",\"caller_number\":\"0612345678\"}",
            HandoffWire.offerBody(offer))
        assertEquals("caller text is bounded", 128, HandoffWire.boundedText("é".repeat(200), 128).length)
        assertNull("invalid slot refused locally", HandoffWire.offerBody(HandoffOffer(acc('3'), listOf(ins('2')), "70 5", "", "")))
        assertNull("no target", HandoffWire.offerBody(HandoffOffer(acc('3'), emptyList(), "705", "", "")))
        assertNull("eight targets", HandoffWire.offerBody(HandoffOffer(acc('3'), (1..8).map { "ins_" + "%032x".format(it) }, "705", "", "")))
        assertEquals("{\"account_id\":\"${acc('3')}\"}", HandoffWire.peersBody(acc('3')))
        assertEquals("{\"handoff_id\":\"hof_${hex32('5')}\"}", HandoffWire.actBody("hof_" + hex32('5')))
        assertEquals("\"a\\\"b\\\\c\\u0001\"", HandoffWire.quote("a\"b\\c\u0001"))
        assertFalse("malformed id refused locally", HandoffWire.validActRequest("hof_nope"))

        val hid = "hof_" + hex32('5')
        val ok = HandoffWire.offerReply(201, "{\"handoff_id\":\"$hid\",\"expires_in\":30}")
        assertEquals(HandoffStatus.Ok, ok.status)
        assertEquals(hid, ok.handoffId)
        assertEquals(HandoffStatus.Conflict, HandoffWire.offerReply(409, "{\"error\":\"handoff_active\"}").status)
        assertEquals(HandoffStatus.Unreachable, HandoffWire.offerReply(201, "{\"handoff_id\":\"$hid\"}").status)
        assertEquals(HandoffStatus.Unreachable, HandoffWire.offerReply(null, null).status)

        data class Case(val action: HandoffAction, val status: Int?, val body: String, val want: HandoffStatus, val slot: String = "")
        for (k in listOf(
            Case(HandoffAction.Claim, 200, "{\"slot\":\"705\"}", HandoffStatus.Ok, "705"),
            Case(HandoffAction.Claim, 409, "{\"error\":\"handoff_unavailable\"}", HandoffStatus.Conflict),
            Case(HandoffAction.Claim, 403, "{\"error\":\"forbidden\"}", HandoffStatus.Rejected),
            Case(HandoffAction.Claim, 404, "{\"error\":\"not_found\"}", HandoffStatus.Rejected),
            Case(HandoffAction.Claim, 400, "{}", HandoffStatus.Rejected),
            Case(HandoffAction.Claim, 401, "{}", HandoffStatus.Unreachable),
            Case(HandoffAction.Claim, 500, "{}", HandoffStatus.Unreachable),
            Case(HandoffAction.Claim, 429, "{}", HandoffStatus.Unreachable),
            Case(HandoffAction.Claim, null, "", HandoffStatus.Unreachable),
            Case(HandoffAction.Claim, 200, "{\"slot\":\"705\",\"x\":1}", HandoffStatus.Unreachable),
            Case(HandoffAction.Claim, 200, "{\"slot\":\"7a5\"}", HandoffStatus.Unreachable),
            Case(HandoffAction.Claim, 200, "{\"slot\":705}", HandoffStatus.Unreachable),
            Case(HandoffAction.Complete, 200, "{\"state\":\"completed\"}", HandoffStatus.Ok),
            Case(HandoffAction.Release, 200, "{\"state\":\"failed\"}", HandoffStatus.Ok),
            Case(HandoffAction.Decline, 200, "{\"state\":\"offered\"}", HandoffStatus.Ok),
            Case(HandoffAction.Cancel, 200, "{\"state\":\"cancelled\"}", HandoffStatus.Ok),
            Case(HandoffAction.Cancel, 409, "{\"error\":\"handoff_unavailable\"}", HandoffStatus.Conflict),
            Case(HandoffAction.Cancel, 200, "{\"state\":\"gone\"}", HandoffStatus.Unreachable),
        )) {
            val r = HandoffWire.actReply(k.action, hid, k.status, k.body)
            assertEquals("${k.action} ${k.status} ${k.body}", k.want, r.status)
            assertEquals("${k.action} ${k.status} ${k.body} slot", k.slot, r.slot)
        }
        assertEquals(HandoffState.Cancelled, HandoffWire.actReply(HandoffAction.Cancel, hid, 200, "{\"state\":\"cancelled\"}").state)
        assertEquals("/v1/handoff/claim", HandoffWire.actionPath(HandoffAction.Claim))
    }

    @Test fun parkSettingsCheck() {
        val (plan, p) = ParkSettings(" 8{slot} ", "701-720").check()
        assertEquals(ParkProblem.Ok, p)
        assertEquals(20L, plan!!.size)
        assertEquals("701", plan.slot(0))
        assertEquals("720", plan.slot(19))
        assertEquals("8705", plan.parkDestination("705"))
        val (single, sp) = ParkSettings("*{slot}#", "0-0").check()
        assertEquals(ParkProblem.Ok, sp)
        assertEquals("*0#", single!!.parkDestination(single.slot(0)))
        for ((s, want) in mapOf(
            ParkSettings() to ParkProblem.NotConfigured,
            ParkSettings(" ", "") to ParkProblem.NotConfigured,
            ParkSettings("8{slot}") to ParkProblem.SlotsMissing,
            ParkSettings(slots = "701-720") to ParkProblem.TemplateMissing,
            ParkSettings("8", "701-720") to ParkProblem.TemplateInvalid,
            ParkSettings("8{slot}}", "1-2") to ParkProblem.TemplateInvalid,
            ParkSettings("8 {slot}", "1-2") to ParkProblem.TemplateInvalid,
            ParkSettings("8{slot}\u0000", "1-2") to ParkProblem.TemplateInvalid,
            ParkSettings("8{slot}" + "1".repeat(60), "1-2") to ParkProblem.TemplateInvalid,
            ParkSettings("8{slot}", "720-701") to ParkProblem.SlotsInvalid,
            ParkSettings("8{slot}", "701") to ParkProblem.SlotsInvalid,
            ParkSettings("8{slot}", "07-20") to ParkProblem.SlotsInvalid,
            ParkSettings("8{slot}", "a-b") to ParkProblem.SlotsInvalid,
            ParkSettings("8{slot}", "1-2-3") to ParkProblem.SlotsInvalid,
            ParkSettings("8{slot}", "-5") to ParkProblem.SlotsInvalid,
            ParkSettings("8{slot}", "1-1234567890") to ParkProblem.SlotsInvalid,
        )) assertEquals("$s", want, s.check().second)
        for (s in listOf("1", "0*#+", "1".repeat(32))) assertTrue("$s refused", validHandoffSlot(s))
        for (s in listOf("", "1 2", "12a", "1".repeat(33))) assertFalse("$s accepted", validHandoffSlot(s))
        assertEquals(HandoffState.Claimed, HandoffState.fromWire("claimed"))
        assertFalse(HandoffState.Claimed.isFinished)
        assertTrue(HandoffState.Expired.isFinished)
        assertNull("empty state", HandoffState.fromWire(""))
    }

    @Test fun pickupCodeExtensionAndDialString() {
        for ((input, want) in mapOf(
            "" to ("" to PickupProblem.NotConfigured), "   " to ("" to PickupProblem.NotConfigured),
            "**" to ("**" to PickupProblem.Ok), " *8# " to ("*8#" to PickupProblem.Ok), "12345678" to ("12345678" to PickupProblem.Ok),
            "123456789" to ("" to PickupProblem.Invalid), "+8" to ("" to PickupProblem.Invalid), "8 8" to ("" to PickupProblem.Invalid),
            "a" to ("" to PickupProblem.Invalid), "8{slot}" to ("" to PickupProblem.Invalid),
        )) assertEquals("'$input'", want, Pickup.checkCode(input))
        for ((input, want) in mapOf(
            "1001" to "1001", "1001@pbx.example.org" to "1001", "sip:1001@pbx.example.org" to "1001",
            "SIPS:1001@pbx.example.org" to "1001", "Alice <sip:1001@x;user=phone>" to "1001", "sip:1001;phone-context=x@h" to "1001",
            "tel:+33123456" to "+33123456", "*55#" to "*55#",
            "alice@pbx.example.org" to null, "sip:alice@pbx.example.org" to null, "sip:10 01@x" to null, "" to null,
            "sip:@x" to null, "Alice <sip:1001@x" to null, "sip:10%2301@x" to null, "1".repeat(33) to null,
        )) assertEquals("'$input'", want, Pickup.extension(input))
        assertEquals("**1001", Pickup.dialString("**", "1001"))
        assertEquals("*8#+33", Pickup.dialString("*8#", "+33"))
    }
}
