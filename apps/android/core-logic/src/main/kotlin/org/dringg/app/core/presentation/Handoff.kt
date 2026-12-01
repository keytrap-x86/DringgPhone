package org.dringg.app.core.presentation

import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.ContactAvailability
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.engine.MAX_CALLS
import org.dringg.app.core.handoff.HandoffAvailability
import org.dringg.app.core.handoff.HandoffFailure
import org.dringg.app.core.handoff.HandoffInputs
import org.dringg.app.core.handoff.HandoffLostReason
import org.dringg.app.core.handoff.HandoffRefusal
import org.dringg.app.core.handoff.HandoffRetrieveReason
import org.dringg.app.core.handoff.HandoffSnapshot
import org.dringg.app.core.handoff.HandoffSourcePhase
import org.dringg.app.core.handoff.HandoffTargetPhase
import org.dringg.app.core.handoff.IncomingHandoff
import org.dringg.app.core.handoff.Pickup
import org.dringg.app.core.handoff.REDACTED
import org.dringg.app.core.handoff.SourceHandoff
import org.dringg.app.core.i18n.L10n
import org.dringg.app.core.state.AppState

// "Move to device" (the call handoff) and the directed call pickup as the screens present them (port of the desktop
// ui/vm/handoff.go and ui/vm/pickup.go). The decisions are here so they are tested without a device.

// ---- who a retrieve, takeover or pickup call is with ----

/**
 * Remembers who the calls the app placed itself really are with, for as long as the call is in the state: the retrieve and
 * takeover calls of the handoff (their dialled URI is the park slot) and the call a directed pickup placed (its dialled URI
 * is the pickup code and the extension). It is the ONE place that substitutes the party: the app applies it to every state
 * the screens draw. An entry replaces the core's remote URI, so a different identity the core reports later changes
 * nothing. Not thread-safe (the owner serialises it). Personal data: toString redacts.
 */
class PartyMemo {
    private class Entry(var uri: String, var seen: Boolean)
    private class Pending(val dial: String, val uri: String)

    private val entries = HashMap<CallId, Entry>()
    private val pending = ArrayList<Pending>()

    override fun toString(): String = "PartyMemo{${entries.size} calls $REDACTED}"

    /**
     * Announces that the next outgoing call dialled to `dial` (the string handed to the core) is with the party `uri`.
     * Call it before the call is placed: the call can be in a state before the placing intent reports its id.
     */
    fun expect(dial: String, uri: String) {
        val user = dialledUser(dial)
        unexpect(user)
        pending += Pending(user, uri)
    }

    /** Drops the announcement for `dial` (the call was refused or failed to be placed). */
    fun unexpect(dial: String) {
        val user = dialledUser(dial)
        pending.removeAll { it.dial == user }
    }

    /** Sets the party of a call whose id is known, taking the announcement for `dial` with it. A known call keeps its party. */
    fun bind(call: CallId, dial: String, uri: String) {
        unexpect(dial)
        if (call !in entries) entries[call] = Entry(uri, false)
    }

    /** The party remembered for `call`, null when none. */
    fun partyOf(call: CallId): String? = entries[call]?.uri

    /**
     * Learns the parties of the app's own calls and returns `st` with their remote URI replaced (`st` itself when no call
     * needs it). Calls that left the state are forgotten.
     */
    fun apply(st: AppState, h: HandoffSnapshot): AppState {
        entries.entries.removeAll { (id, e) ->
            if (id in st.calls) { e.seen = true; false } else e.seen
        }
        for ((id, c) in st.calls) {
            val uri = partyUri(h, id)
            if (uri != null) {
                val e = entries[id]
                if (e == null) entries[id] = Entry(uri, true) else { e.uri = uri; e.seen = true }
                continue
            }
            if (id in entries || pending.isEmpty() || c.direction != CallDirection.Outgoing) continue
            val i = pending.indexOfFirst { it.dial == dialledUser(c.remoteUri) }
            if (i >= 0) {
                entries[id] = Entry(pending[i].uri, true)
                pending.removeAt(i)
            }
        }
        if (entries.isEmpty()) return st
        var calls = st.calls
        for ((id, e) in entries) {
            val c = calls[id] ?: continue
            if (c.remoteUri != e.uri) calls = calls + (id to c.copy(remoteUri = e.uri))
        }
        return if (calls === st.calls) st else st.copy(calls = calls)
    }

    companion object {
        /**
         * `"name" <tel:number>` (or `<tel:number>` without a name), with what would break the syntax removed; null when both
         * are empty.
         */
        fun nameAddr(name: String, number: String): String? {
            val n = name.trim().filter { it != '"' && it != '\\' && it != '<' && it != '>' && it.code >= 0x20 }
            val num = number.filter { it != '<' && it != '>' && it != '@' && it != ';' && it != '?' && it.code > 0x20 }
            return when {
                n.isEmpty() && num.isEmpty() -> null
                n.isEmpty() -> "<tel:$num>"
                else -> "\"$n\" <tel:$num>"
            }
        }

        /** [nameAddr], or a localized "Unknown caller" party when both are empty (never the dialled slot). */
        fun partyOrUnknown(name: String, number: String): String =
            nameAddr(name, number) ?: nameAddr(L10n.s.unknownCaller, "")!!

        /**
         * The remote URI to show for a call the handoff placed: the original call's URI (source), or a name-address of the
         * gateway's caller name and number (target). null for any other call.
         */
        fun partyUri(h: HandoffSnapshot, call: CallId): String? {
            val p = h.partyFor(call) ?: return null
            if (p.uri.isNotEmpty()) return p.uri
            return partyOrUnknown(p.name, p.number)
        }

        /** The user part of a remote URI as the call was dialled (percent escapes undone), "" when there is none. */
        fun dialledUser(uri: String): String {
            var a = uri.trim()
            val lt = a.indexOf('<')
            if (lt >= 0) {
                val gt = a.indexOf('>', lt)
                if (gt > lt) a = a.substring(lt + 1, gt)
            }
            val colon = a.indexOf(':')
            if (colon >= 0) a = a.substring(colon + 1)
            a = a.substringBefore('@').substringBefore(';')
            return percentDecode(a) ?: a
        }

        private fun percentDecode(s: String): String? {
            if ('%' !in s) return s
            val bytes = java.io.ByteArrayOutputStream()
            var i = 0
            while (i < s.length) {
                val c = s[i]
                if (c == '%') {
                    if (i + 3 > s.length) return null
                    val h = s.substring(i + 1, i + 3)
                    if (!h.all { Character.digit(it, 16) >= 0 }) return null
                    val v = h.toInt(16)
                    bytes.write(v)
                    i += 3
                } else {
                    bytes.write(c.toString().toByteArray(Charsets.UTF_8))
                    i++
                }
            }
            return bytes.toString(Charsets.UTF_8.name())
        }
    }
}

// ---- the call card's "Move" control ----

/** The "Move to device" action of a call card. */
data class MoveAction(
    /** The account has valid parking settings and the call can be acted on. Disabled with [reason] otherwise. */
    val shown: Boolean = false,
    val disabled: Boolean = false,
    val reason: String = "",
)

object HandoffPresentation {
    /**
     * The action from the availability. Hidden when the account has no (valid) parking settings or is not shared with other
     * devices, and for a call that is not active; disabled with the reason for everything else.
     */
    fun moveAction(a: HandoffAvailability, st: AppState): MoveAction = when (a.reason) {
        // Unsupported (no handoff_revision from the gateway): hidden, with no spinner.
        HandoffRefusal.NotConfigured, HandoffRefusal.NoAccount, HandoffRefusal.CallNotActive, HandoffRefusal.Unsupported -> MoveAction()
        HandoffRefusal.Allowed ->
            if (a.available && st.liveCalls.size >= MAX_CALLS) MoveAction(true, true, refusalText(HandoffRefusal.NoLine))
            else MoveAction(true, !a.available, "")
        else -> MoveAction(true, true, refusalText(a.reason))
    }

    /** The user's text of a refusal or an unavailability reason. */
    fun refusalText(r: HandoffRefusal?): String {
        val s = L10n.s
        return when (r) {
            HandoffRefusal.CallNotActive -> s.moveReasonCallNotActive
            HandoffRefusal.TransferInProgress -> s.moveReasonTransfer
            HandoffRefusal.NoAccount -> s.moveReasonNoAccount
            HandoffRefusal.NotConfigured -> s.moveReasonNotConfigured
            HandoffRefusal.NotEnrolled -> s.moveReasonNotEnrolled
            HandoffRefusal.NoDevice -> s.moveReasonNoDevice
            HandoffRefusal.InvalidTargets -> s.moveReasonChooseDevice
            HandoffRefusal.NoLine -> s.moveReasonNoLine
            HandoffRefusal.Busy -> s.moveReasonBusy
            HandoffRefusal.NotCancellable -> s.moveReasonTooLateToCancel
            HandoffRefusal.UnknownHandoff -> s.moveReasonNoLongerOffered
            HandoffRefusal.PeersUnknown -> s.moveReasonPeersUnknown
            HandoffRefusal.Unsupported -> s.moveReasonUnsupported
            HandoffRefusal.Allowed, null -> s.moveFailed
        }
    }

    // ---- the device sheet ----

    /** A device of the sheet: online ones first, then offline ones (disabled), each group in the gateway's order. */
    data class MoveChoice(val id: String, val label: String, val kind: String, val isPhone: Boolean, val online: Boolean)

    fun moveChoices(a: HandoffAvailability): List<MoveChoice> {
        val s = L10n.s
        val (on, off) = a.candidates.partition { it.online }
        fun choice(p: org.dringg.app.core.handoff.HandoffPeer): MoveChoice {
            val phone = p.device.kind == "mobile"
            val name = Text.sanitize(p.device.name, 80)
            return MoveChoice(p.device.installationId, if (p.online) name else s.moveDeviceOffline(name),
                if (phone) s.moveKindPhone else s.moveKindComputer, phone, p.online)
        }
        return on.map(::choice) + off.map(::choice)
    }

    /** What the sheet selects when it opens: the only online device when there is exactly one, else nothing. */
    fun initialSelection(choices: List<MoveChoice>): Set<String> =
        choices.filter { it.online }.singleOrNull()?.let { setOf(it.id) } ?: emptySet()

    /** The selected online devices, in the sheet's order (an offline device is never sent). */
    fun targets(choices: List<MoveChoice>, selected: Set<String>): List<String> =
        choices.filter { it.online && it.id in selected }.map { it.id }

    // ---- the source's status banner ----

    enum class NoticeKind { Progress, Done, Back, Failed, Neutral }

    /** The status of this device's handoff; it outlives the original call's card (which disappears once parked). */
    data class Notice(val kind: NoticeKind, val title: String, val busy: Boolean = false, val canCancel: Boolean = false)

    /** The name of a device of the inputs (any account), "another device" when unknown. */
    fun deviceName(inputs: HandoffInputs, id: String): String {
        for (list in inputs.peers.values) for (p in list) {
            if (p.device.installationId == id && p.device.name.isNotEmpty()) return Text.sanitize(p.device.name, 80)
        }
        return L10n.s.moveAnotherDevice
    }

    /** Progress, then the outcome (the model removes it after its linger time). */
    fun sourceNotice(src: SourceHandoff, inputs: HandoffInputs): Notice {
        val s = L10n.s
        val claimed = src.claimedBy?.name?.takeIf { it.isNotEmpty() }?.let { Text.sanitize(it, 80) } ?: s.moveAnotherDevice
        return when (src.phase) {
            HandoffSourcePhase.Parking -> Notice(NoticeKind.Progress, s.moveStatusParking, busy = true)
            HandoffSourcePhase.Offering -> Notice(NoticeKind.Progress,
                s.moveStatusRinging(src.targets.joinToString(", ") { deviceName(inputs, it) }), busy = true, canCancel = src.canCancel)
            HandoffSourcePhase.Claimed -> Notice(NoticeKind.Progress, s.moveStatusAnswering(claimed), busy = true)
            HandoffSourcePhase.Taken -> Notice(NoticeKind.Done, s.moveStatusTaken(claimed))
            HandoffSourcePhase.Retrieving -> Notice(NoticeKind.Progress, s.moveStatusRetrieving, busy = true)
            HandoffSourcePhase.Retrieved -> Notice(NoticeKind.Back, when (src.retrieve) {
                HandoffRetrieveReason.Expired, HandoffRetrieveReason.NoAnswer -> s.moveBackNobodyAnswered
                HandoffRetrieveReason.Declined -> s.moveBackDeclined
                HandoffRetrieveReason.Cancelled -> s.moveBackCancelled
                HandoffRetrieveReason.TargetFailed -> s.moveBackTargetFailed
                HandoffRetrieveReason.OfferFailed -> s.moveBackUnreachable
                else -> s.moveBack
            })
            HandoffSourcePhase.Failed -> when (src.failure) {
                // Neutral: the call may well be on the other device.
                HandoffFailure.TakenOrEnded -> Notice(NoticeKind.Neutral, s.moveFailTakenOrEnded)
                HandoffFailure.Transfer -> Notice(NoticeKind.Failed, s.moveFailTransfer)
                HandoffFailure.CallEnded -> Notice(NoticeKind.Failed, s.moveFailCallEnded)
                HandoffFailure.RemoteHungUp -> Notice(NoticeKind.Failed, s.moveFailRemoteHungUp)
                HandoffFailure.NoLine -> Notice(NoticeKind.Failed, s.moveFailNoLine)
                else -> Notice(NoticeKind.Failed, s.moveFailRetrieve)
            }
        }
    }

    // ---- the target's takeover prompt ----

    /**
     * How an incoming handoff is presented: [ringing] (the incoming-call presentation), [busy] (claiming, connecting) or an
     * [outcome] (lost: shown briefly). Connected shows nothing: the call's own card has taken over.
     */
    data class TakeOver(
        val id: String,
        val ringing: Boolean = false,
        val label: String = "",
        val name: String = "",
        val address: String = "",
        val announcement: String = "",
        val answerLabel: String = "",
        val answerAccess: String = "",
        val busy: Boolean = false,
        val outcome: String = "",
        val text: String = "",
    ) {
        override fun toString(): String = "TakeOver{$id ringing:$ringing busy:$busy $REDACTED}"
    }

    /** The caller as a takeover prompt names it: the name, else the number, else "Unknown caller" (sanitised). */
    fun callerName(h: IncomingHandoff): String =
        Text.sanitize(h.callerName, 128).ifEmpty { Text.sanitize(h.callerNumber, 64) }.ifEmpty { L10n.s.unknownCaller }

    /** The sending device's name (sanitised), "another device" when unknown. */
    fun fromDevice(h: IncomingHandoff): String = Text.sanitize(h.from.name, 80).ifEmpty { L10n.s.moveAnotherDevice }

    fun takeOver(h: IncomingHandoff): TakeOver {
        val s = L10n.s
        val name = callerName(h)
        val device = fromDevice(h)
        return when (h.phase) {
            HandoffTargetPhase.Incoming -> {
                val number = Text.sanitize(h.callerNumber, 64)
                val address = if (number == name) "" else number
                val announcement = s.takeOverAnnouncement(device, name) + if (address.isNotEmpty()) ", $address" else ""
                TakeOver(h.id, ringing = true, label = s.takeOverFrom(device), name = name, address = address,
                    announcement = announcement, answerLabel = s.takeOver, answerAccess = s.takeOverCallFrom(name, device))
            }
            HandoffTargetPhase.Claiming, HandoffTargetPhase.Connecting -> TakeOver(h.id, busy = true, text = s.takingOver)
            HandoffTargetPhase.Lost -> TakeOver(h.id, outcome = when (h.lost) {
                HandoffLostReason.TakenElsewhere -> s.takeOverLostTaken
                HandoffLostReason.Cancelled -> s.takeOverLostCancelled
                HandoffLostReason.Failed -> s.takeOverLostFailed
                HandoffLostReason.CallEnded -> s.takeOverLostEnded
                else -> s.takeOverLostUnavailable
            }, text = name)
            HandoffTargetPhase.Connected -> TakeOver(h.id)
        }
    }
}

// ---- directed call pickup ----

/** The "Pick up" action of one contact row. */
data class PickupAction(
    /** Every condition holds; false means the row has no such action at all (never a disabled one). */
    val shown: Boolean = false,
    /** The account the presence subscription belongs to, the one the call leaves from. */
    val account: Uuid? = null,
    val extension: String = "",
    /** What is dialled: the account's code, then the extension. */
    val dial: String = "",
)

object PickupPresentation {
    /**
     * The row shows the action only while ALL of these hold: the contact's presence is Ringing; the presence subscription
     * (engine account `subscription`) belongs to a saved account that has a pickup code and is registered now; the contact's
     * address has an extension (0-9 * # + only); a line is free.
     */
    fun action(st: AppState?, codes: Map<Uuid, String>, subscription: AccountId?, presence: ContactAvailability, address: String): PickupAction {
        if (st == null || presence != ContactAvailability.Ringing || subscription == null) return PickupAction()
        val p = st.profiles.firstOrNull { it.engineId == subscription } ?: return PickupAction()
        val code = codes[p.id].orEmpty()
        if (code.isEmpty()) return PickupAction()
        if (st.registrationOf(p)?.registration != RegistrationState.Registered) return PickupAction()
        if (st.liveCalls.size >= MAX_CALLS) return PickupAction()
        val ext = Pickup.extension(address) ?: return PickupAction()
        return PickupAction(true, p.id, ext, Pickup.dialString(code, ext))
    }

    /**
     * The remote URI every screen shows for the call a pickup placed: "Picked up from {name}" as the name and the extension
     * as the number (never the dialled string with its code).
     */
    fun party(name: String, extension: String): String =
        PartyMemo.nameAddr(L10n.s.pickupCallFrom(Text.sanitize(name, 80)), extension) ?: "<tel:$extension>"
}
