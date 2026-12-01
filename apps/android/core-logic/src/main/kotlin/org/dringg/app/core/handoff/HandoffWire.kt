package org.dringg.app.core.handoff

/**
 * The wire side of the /v1/handoff/ endpoints (gateway README, "Call handoff between devices of one account"): request bodies and the
 * strict reading of every answer. Unknown fields, a duplicate key, a missing field, a wrong type or an invalid value
 * anywhere rejects the whole answer. Port of the desktop app's realtime/handoff.go decoding. Pure: the HTTP exchange is the
 * app's (HostedGatewayHttpClient).
 *
 * Privacy: the slot and the caller fields travel in bodies only; nothing here logs.
 */
object HandoffWire {
    const val PATH_PEERS = "/v1/handoff/peers"
    const val PATH_OFFER = "/v1/handoff/offer"
    const val PATH_LIST = "/v1/handoff/list"
    const val PATH_BASE = "/v1/handoff/"

    /** The gateway's limit of targets per offer (and of other members listed by /peers). */
    const val MAX_TARGETS = 7
    /** Bounds a listing (one live offer per account and source, plus finished ones for 10 s). */
    const val MAX_LISTED = 64

    fun actionPath(action: HandoffAction): String = PATH_BASE + action.path

    // ---- request bodies ----

    fun peersBody(accountId: String): String = "{" + field("account_id", accountId) + "}"

    const val LIST_BODY = "{}"

    fun actBody(handoffId: String): String = "{" + field("handoff_id", handoffId) + "}"

    /** null when the offer is refused locally (no target, more than 7, or an invalid slot). */
    fun offerBody(offer: HandoffOffer): String? {
        if (offer.targets.isEmpty() || offer.targets.size > MAX_TARGETS || !validHandoffSlot(offer.slot)) return null
        return "{" + listOf(
            field("account_id", offer.accountId),
            "\"targets\":[" + offer.targets.joinToString(",") { quote(it) } + "]",
            field("slot", offer.slot),
            field("caller_name", boundedText(offer.callerName, 128)),
            field("caller_number", boundedText(offer.callerNumber, 64)),
        ).joinToString(",") + "}"
    }

    /** A claim, complete, release, decline or cancel is refused locally for a malformed handoff id. */
    fun validActRequest(handoffId: String): Boolean = opaque(handoffId, "hof_")

    // ---- answers ----

    /**
     * The status class of an HTTP answer: null (a transport failure) and everything but 2xx, 409, 400, 403 and 404 are
     * Unreachable.
     */
    fun statusOf(httpStatus: Int?): HandoffStatus = when {
        httpStatus == null -> HandoffStatus.Unreachable
        httpStatus == 409 -> HandoffStatus.Conflict
        httpStatus == 400 || httpStatus == 403 || httpStatus == 404 -> HandoffStatus.Rejected
        httpStatus in 200..299 -> HandoffStatus.Ok
        else -> HandoffStatus.Unreachable
    }

    /** The reply to an offer: Ok with the new handoff id, or the status class (an invalid body is Unreachable). */
    fun offerReply(httpStatus: Int?, body: String?): HandoffReply {
        val status = statusOf(httpStatus)
        if (status != HandoffStatus.Ok) return HandoffReply(status)
        val o = body?.let(JsonFields::parse) ?: return HandoffReply(HandoffStatus.Unreachable)
        val id = o.str("handoff_id")
        o.u64("expires_in")
        o.denyUnknown()
        if (o.failed || !opaque(id, "hof_")) return HandoffReply(HandoffStatus.Unreachable)
        return HandoffReply(HandoffStatus.Ok, handoffId = id)
    }

    /** The reply to claim (the slot of a won claim) or to the other actions (the state the gateway reports). */
    fun actReply(action: HandoffAction, handoffId: String, httpStatus: Int?, body: String?): HandoffReply {
        val status = statusOf(httpStatus)
        if (status != HandoffStatus.Ok) return HandoffReply(status)
        val o = body?.let(JsonFields::parse) ?: return HandoffReply(HandoffStatus.Unreachable, handoffId = handoffId)
        var reply = HandoffReply(HandoffStatus.Ok, handoffId = handoffId)
        if (action == HandoffAction.Claim) {
            val slot = o.str("slot")
            if (!validHandoffSlot(slot)) o.fail()
            reply = reply.copy(slot = slot)
        } else {
            val st = HandoffState.fromWire(o.str("state"))
            if (st == null) o.fail()
            reply = reply.copy(state = st)
        }
        o.denyUnknown()
        if (o.failed) return HandoffReply(HandoffStatus.Unreachable, handoffId = handoffId)
        return reply
    }

    /** {"devices":[{installation_id,name,kind,online}]} (at most 7 other members); null when the envelope is invalid. */
    fun decodePeers(body: String): List<HandoffPeer>? {
        val o = JsonFields.parse(body) ?: return null
        val items = o.array("devices")
        o.denyUnknown()
        if (o.failed || items.size > MAX_TARGETS) return null
        val out = ArrayList<HandoffPeer>()
        for (raw in items) {
            // One invalid device record (or a repeated id) is dropped alone; the envelope above stays strict.
            val d = JsonFields.of(raw) ?: continue
            val device = HandoffDevice(d.str("installation_id"), d.str("name"), d.str("kind"))
            val online = d.bool("online")
            d.denyUnknown()
            if (d.failed || !validDevice(device) || out.any { it.device.installationId == device.installationId }) continue
            out += HandoffPeer(device, online)
        }
        return out
    }

    /**
     * {"handoffs":[...]}; null when the envelope is invalid. One record that fails the strict rules (or repeats an id) is
     * dropped alone: the rest of the listing is kept, so one bad record cannot hide every other handoff.
     */
    fun decodeList(body: String): List<HandoffRecord>? {
        val o = JsonFields.parse(body) ?: return null
        val items = o.array("handoffs")
        o.denyUnknown()
        if (o.failed || items.size > MAX_LISTED) return null
        val out = ArrayList<HandoffRecord>(items.size)
        for (raw in items) {
            val rec = decodeHandoff(raw) ?: continue
            if (out.any { it.id == rec.id }) continue
            out += rec
        }
        return out
    }

    private fun decodeDevice(o: JsonFields): HandoffDevice {
        val d = HandoffDevice(o.str("installation_id"), o.str("name"), o.str("kind"))
        o.denyUnknown()
        if (!o.failed && !validDevice(d)) o.fail()
        return d
    }

    private fun decodeHandoff(raw: JsonValue): HandoffRecord? {
        val o = JsonFields.of(raw) ?: return null
        val id = o.str("handoff_id")
        val account = o.str("account_id")
        val callerName = o.str("caller_name")
        val callerNumber = o.str("caller_number")
        val expires = o.u64("expires_in")
        val role = when (o.str("role")) {
            "source" -> HandoffRole.Source
            "target" -> HandoffRole.Target
            else -> { o.fail(); HandoffRole.Target }
        }
        val state = HandoffState.fromWire(o.str("state")) ?: run { o.fail(); HandoffState.Offered }
        val fromFields = o.optObject("from")
        val from = if (fromFields != null) {
            decodeDevice(fromFields).also { if (fromFields.failed) o.fail() }
        } else {
            o.fail() // required, never null
            HandoffDevice("", "", "")
        }
        val claimedBy = if (o.has("claimed_by")) {
            o.optObject("claimed_by")?.let { by -> decodeDevice(by).also { if (by.failed) o.fail() } }
        } else {
            o.fail() // required (null allowed)
            null
        }
        o.denyUnknown()
        if (o.failed || !opaque(id, "hof_") || !opaque(account, "acc_") || expires > 3600 ||
            !boundedPlain(callerName, 128) || !boundedPlain(callerNumber, 64)) return null
        return HandoffRecord(id, account, role, state, from, callerName, callerNumber, claimedBy, expires)
    }

    // ---- value rules (the gateway's) ----

    /** `prefix` followed by exactly 32 lower-case hex digits. */
    fun opaque(value: String, prefix: String): Boolean {
        if (!value.startsWith(prefix)) return false
        val rest = value.substring(prefix.length)
        return rest.length == 32 && rest.all { it in '0'..'9' || it in 'a'..'f' }
    }

    private fun isControl(cp: Int) = Character.getType(cp) == Character.CONTROL.toInt()

    /** 1 to 80 UTF-8 bytes, no control character. */
    fun validName(value: String): Boolean =
        value.isNotEmpty() && value.encodeToByteArray().size <= 80 && value.codePoints().noneMatch(::isControl)

    fun validDevice(d: HandoffDevice): Boolean =
        opaque(d.installationId, "ins_") && validName(d.name) && (d.kind == "desktop" || d.kind == "mobile")

    /** At most `max` characters (code points), no control character. */
    fun boundedPlain(s: String, max: Int): Boolean =
        s.codePointCount(0, s.length) <= max && s.codePoints().noneMatch(::isControl)

    /** Unicode Cc, Cf, Zl and Zp: what the gateway's display text refuses (control, format, line/paragraph separators). */
    fun isUndisplayable(cp: Int): Boolean = when (Character.getType(cp).toByte()) {
        Character.CONTROL, Character.FORMAT, Character.LINE_SEPARATOR, Character.PARAGRAPH_SEPARATOR -> true
        else -> false
    }

    /**
     * Drops Cc, Cf, Zl and Zp and cuts to `max` characters (code points), as the desktop does, so an offer never fails
     * on the caller's text (a number carrying U+200B or U+202E would otherwise be refused with 400 after the park).
     */
    fun boundedText(s: String, max: Int): String {
        val out = StringBuilder()
        var n = 0
        var i = 0
        while (i < s.length && n < max) {
            val cp = s.codePointAt(i)
            i += Character.charCount(cp)
            if (isUndisplayable(cp)) continue
            out.appendCodePoint(cp)
            n++
        }
        return out.toString()
    }

    private fun field(key: String, value: String) = quote(key) + ":" + quote(value)

    /** JSON string as serde_json writes it: quotes, backslash and control characters below 0x20 escaped. */
    fun quote(s: String): String {
        val b = StringBuilder("\"")
        for (c in s) {
            when {
                c == '"' -> b.append("\\\"")
                c == '\\' -> b.append("\\\\")
                c == '\b' -> b.append("\\b")
                c == '\u000C' -> b.append("\\f")
                c == '\n' -> b.append("\\n")
                c == '\r' -> b.append("\\r")
                c == '\t' -> b.append("\\t")
                c.code < 0x20 -> b.append("\\u00").append("0123456789abcdef"[c.code shr 4]).append("0123456789abcdef"[c.code and 0xf])
                else -> b.append(c)
            }
        }
        return b.append('"').toString()
    }
}

/** A candidate target device of a handoff. */
data class HandoffPeer(val device: HandoffDevice, val online: Boolean)

/** The body of /v1/handoff/offer. The slot and the caller fields are personal data: toString redacts them. */
class HandoffOffer(
    val accountId: String,
    val targets: List<String>,
    val slot: String,
    val callerName: String,
    val callerNumber: String,
) {
    override fun toString(): String = "HandoffOffer{$accountId targets:${targets.joinToString(",")} $REDACTED}"
}
