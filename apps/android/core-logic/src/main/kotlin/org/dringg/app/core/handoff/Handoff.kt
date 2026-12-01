package org.dringg.app.core.handoff

// Vocabulary of "Move to device" (the call handoff between devices of one account, the hosted gateway's /v1/handoff/ endpoints
// endpoints) and of the directed call pickup. Port of the desktop app's domain/handoff.go and domain/pickup.go.
//
// Personal data. The park slot, the caller name and the caller number never reach a log, a snapshot file or persistent
// storage. Every type below that carries them prints a redacted form (toString); never log a field of theirs directly.

/** What every redacted `toString` prints in place of personal data. */
const val REDACTED = "<redacted>"

/** The gateway state of a handoff. */
enum class HandoffState(val wire: String) {
    Offered("offered"), Claimed("claimed"), Completed("completed"), Failed("failed"), Declined("declined"),
    Cancelled("cancelled"), Expired("expired");

    /** A final state (everything but offered and claimed). */
    val isFinished: Boolean get() = this >= Completed

    companion object {
        /** The state of the wire text; null for anything else. */
        fun fromWire(s: String): HandoffState? = entries.find { it.wire == s }
    }
}

/** What this device is for a handoff. */
enum class HandoffRole(val wire: String) { Source("source"), Target("target") }

/** A device of the gateway: installation id, user-visible name, "desktop" or "mobile". Not personal data. */
data class HandoffDevice(val installationId: String, val name: String, val kind: String)

/** One handoff of /v1/handoff/list. The listing never carries the slot. The caller fields are personal data. */
data class HandoffRecord(
    val id: String,
    val accountId: String,
    val role: HandoffRole,
    val state: HandoffState,
    val from: HandoffDevice,
    val callerName: String,
    val callerNumber: String,
    val claimedBy: HandoffDevice? = null,
    /** The gateway's remaining time of the current state, in seconds. */
    val expiresIn: Long = 0,
) {
    override fun toString(): String = "HandoffRecord{$id ${role.wire} ${state.wire} caller:$REDACTED}"
}

/** A gateway request on an existing handoff; [path] is the endpoint's last element. */
enum class HandoffAction(val path: String) {
    Claim("claim"), Complete("complete"), Release("release"), Decline("decline"), Cancel("cancel");
}

/** The outcome class of a gateway request. */
enum class HandoffStatus {
    /** 2xx with a valid body. */
    Ok,
    /** 409 (handoff_unavailable, or handoff_active for an offer). */
    Conflict,
    /** 400, 403 or 404 (invalid request, wrong role, unknown handoff). */
    Rejected,
    /**
     * The outcome is unknown: transport error, timeout, 401, 429, 5xx, an invalid body, no enrolment yet, or the client
     * stopped. The request may or may not have been applied.
     */
    Unreachable,
}

/** The result of a gateway request. [slot] (claim only) is personal data: toString redacts it. */
data class HandoffReply(
    val status: HandoffStatus,
    /** The new handoff of an accepted offer. */
    val handoffId: String = "",
    /** The retrieve dial string of a won claim. */
    val slot: String = "",
    /** The state the gateway reported (complete, release, decline, cancel), when it did. */
    val state: HandoffState? = null,
) {
    override fun toString(): String = "HandoffReply{$status $handoffId}"
}

/** The gateway's slot rule: 1 to 32 characters of 0-9 * # +. */
fun validHandoffSlot(s: String): Boolean =
    s.isNotEmpty() && s.length <= 32 && s.all { it in '0'..'9' || it == '*' || it == '#' || it == '+' }

// ---- per-account park settings ----

/**
 * The two per-account settings of the handoff, as the user typed them: the park transfer template (contains "{slot}",
 * e.g. "8{slot}") and the slot range ("first-last", e.g. "701-720"). Both empty (the default) means the feature is off for
 * the account. Not personal data (a provider configuration).
 */
data class ParkSettings(val template: String = "", val slots: String = "") {
    /** Validates the settings (spaces around each value are ignored). */
    fun check(): Pair<ParkPlan?, ParkProblem> {
        val t = template.trim()
        val r = slots.trim()
        when {
            t.isEmpty() && r.isEmpty() -> return null to ParkProblem.NotConfigured
            t.isEmpty() -> return null to ParkProblem.TemplateMissing
            r.isEmpty() -> return null to ParkProblem.SlotsMissing
        }
        val rest = t.replace(SLOT_TOKEN, "")
        if (!t.contains(SLOT_TOKEN) || t.encodeToByteArray().size > 64 || rest.contains('{') || rest.contains('}') ||
            t.codePoints().anyMatch { Character.isISOControl(it) || Character.isWhitespace(it) || Character.isSpaceChar(it) }) {
            return null to ParkProblem.TemplateInvalid
        }
        val dash = r.indexOf('-')
        if (dash < 0) return null to ParkProblem.SlotsInvalid
        val first = parkNumber(r.substring(0, dash))
        val last = parkNumber(r.substring(dash + 1))
        if (first == null || last == null || first > last) return null to ParkProblem.SlotsInvalid
        return ParkPlan(t, first, last) to ParkProblem.Ok
    }

    companion object {
        /** The placeholder of the template. */
        const val SLOT_TOKEN = "{slot}"

        private fun parkNumber(s: String): Long? {
            if (s.isEmpty() || s.length > 9 || (s.length > 1 && s[0] == '0') || !s.all { it in '0'..'9' }) return null
            return s.toLong()
        }
    }
}

/** Why [ParkSettings] are not usable. */
enum class ParkProblem {
    Ok,
    /** Both settings are empty (the feature is off). */
    NotConfigured,
    /** One setting is set, the other is empty. */
    TemplateMissing, SlotsMissing,
    /** No "{slot}", another brace, a space or control character, or longer than 64 bytes. */
    TemplateInvalid,
    /** Not "first-last" with 1 to 9 digits each (no leading zero), first <= last. */
    SlotsInvalid,
}

/** Valid [ParkSettings], ready to use. */
class ParkPlan internal constructor(private val template: String, private val first: Long, private val last: Long) {
    /** The number of slots of the range. */
    val size: Long get() = last - first + 1

    /** The retrieve dial string of the i-th slot of the range (0 <= i < size). */
    fun slot(i: Long): String = (first + i).toString()

    /** The blind-transfer destination that parks the call in `slot`. */
    fun parkDestination(slot: String): String = template.replace(ParkSettings.SLOT_TOKEN, slot)

    override fun toString(): String = "ParkPlan{$size slots}"
}

// ---- directed call pickup ----

/** Why a pickup code is not usable. */
enum class PickupProblem {
    Ok,
    /** Empty (the feature is off for the account). */
    NotConfigured,
    /** Longer than [Pickup.CODE_MAX_LEN] or a character other than 0-9 * #. */
    Invalid,
}

/**
 * Directed call pickup: the user sees that a colleague's phone rings and dials the provider's pickup code followed by the
 * colleague's extension. The code is a per-account preference; empty (the default) means the feature is off.
 */
object Pickup {
    const val CODE_MAX_LEN = 8

    /** Validates what the user typed (spaces around it are ignored) and returns the code to keep. */
    fun checkCode(s: String): Pair<String, PickupProblem> {
        val t = s.trim()
        if (t.isEmpty()) return "" to PickupProblem.NotConfigured
        if (t.length > CODE_MAX_LEN || !t.all { it in '0'..'9' || it == '*' || it == '#' }) return "" to PickupProblem.Invalid
        return t to PickupProblem.Ok
    }

    /**
     * The extension of a contact address: the user part of "1001", "1001@host", "sip:1001@host",
     * "Name <sips:1001@host;transport=tls>" or "tel:+331234". null when there is none or when it holds anything but
     * 0-9 * # +.
     */
    fun extension(address: String): String? {
        var a = address.trim()
        val lt = a.indexOf('<')
        if (lt >= 0) {
            val gt = a.indexOf('>', lt)
            if (gt < 0) return null
            a = a.substring(lt + 1, gt)
        }
        for (scheme in listOf("sips:", "sip:", "tel:")) {
            if (a.length >= scheme.length && a.substring(0, scheme.length).equals(scheme, ignoreCase = true)) {
                a = a.substring(scheme.length)
                break
            }
        }
        var user = a.substringBefore('@')
        user = user.substringBefore(';')
        if (user.isEmpty() || user.length > 32) return null
        if (!user.all { it in '0'..'9' || it == '*' || it == '#' || it == '+' }) return null
        return user
    }

    /** What is dialled to pick up the call that rings at `extension`: the code, then the extension. */
    fun dialString(code: String, extension: String): String = code + extension
}
