package org.dringg.app.core.handoff

import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.TransferPhase
import org.dringg.app.core.domain.TransferProgress
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.engine.MAX_CALLS
import org.dringg.app.core.intents.IntentResult
import org.dringg.app.core.intents.Store
import org.dringg.app.core.presentation.Text
import org.dringg.app.core.presentation.TransferPresentation
import org.dringg.app.core.state.AppState
import kotlin.random.Random

// "Move to device": move an active call to another device of the same account through provider call parking. Port of
// the desktop app's intents/handoff.go (same phases, enums, constants and rules).
//
// SOURCE (the device with the call): begin() parks the call with the existing blind transfer (Store.transfer) to the
// account's park template filled with a slot of its range. Only a SUCCEEDED transfer posts the offer (the core ends the
// source call itself). The gateway then tells (listings, see observe) whether another device took it (claimed, then
// completed: Taken) or not (declined, expired, failed, or the user's Cancel while offered): then the source retrieves the
// call itself by calling the slot on the same account (Retrieving, then Retrieved). A failed transfer leaves the call as it
// is (Failed, Transfer); a failed offer after a successful park retrieves at once.
//
// TARGET (another device): an offered handoff of the listing is an IncomingHandoff (it rings). accept() claims it; the
// winner gets the slot, calls it on that account and posts complete once the call is ACTIVE (release when the call fails
// first). decline() posts decline. A handoff that leaves "offered" while it is shown is Lost with a reason.
//
// Not thread-safe: the app runs every call on its serial intent queue (it blocks on the engine through the store, never
// on the network). Gateway work comes out as HandoffRequest values the caller runs elsewhere and feeds back to result().
// Time is the store's clock; the caller re-runs reconcile() at nextDeadline() and after every state change.
//
// Privacy: the slot, the caller name and the caller number never leave the model except in HandoffRequest (to the
// gateway) and in the engine calls; every type here that holds them prints a redacted toString.

/** Named timeouts of the handoff (milliseconds). */
object HandoffTiming {
    /** After the offer was accepted, the source gives up and retrieves when no further state arrived within this time
     * (the offer itself lives 20 s at the gateway). */
    const val GIVE_UP_MS = 25_000L
    /** Once another device claimed the call, the source waits this long for "completed" (> the gateway's 12 s). */
    const val CLAIMED_WAIT_MS = 15_000L
    /** The gateway's claim deadline: the takeover must be complete (or released) before it. */
    const val CLAIM_DEADLINE_MS = 12_000L
    /** Bounds the retrieve call (source) until ACTIVE. */
    const val CALL_SETUP_MS = 15_000L
    /** The takeover call's setup is budgeted from the first claim so it ends before the claim deadline; at most this. */
    const val TAKEOVER_SETUP_MAX_MS = 8_000L
    /** Safety margin kept before the gateway's claim deadline. */
    const val TAKEOVER_MARGIN_MS = 500L
    /** After a lost claim (409), how long the next listing is awaited for the reason before "taken elsewhere". */
    const val CONFLICT_WAIT_MS = 5_000L
    /** A retrieve call answered and ended within this time found an empty slot: the other party hung up while parked. */
    const val EMPTY_SLOT_MS = 2_000L
    /** A slot this device used is avoided for this long. */
    const val SLOT_REUSE_MS = 60_000L
    /** A finished source handoff or a lost/connected incoming one stays in the snapshot this long, then goes. */
    const val LINGER_MS = 5_000L
    /** The gateway's limit of targets per offer. */
    const val MAX_TARGETS = 7
    /** The gateway's offer lifetime. */
    const val OFFER_LIFETIME_MS = 20_000L
    /** Bounds one handoff request exchange. */
    const val REQUEST_TIMEOUT_MS = 3_000L
    /** Margin after the gateway's deadlines. */
    const val DEADLINE_MARGIN_MS = 2_000L
    /**
     * The blind bound: when the gateway's answer about a live offer is unknown (lost offer reply, unconfirmed cancel), the
     * slot is not dialled before this long after the offer exchange STARTED: a claim made just before the offer expired
     * runs to its own deadline (20 s + 12 s + 3 s request + 2 s = 37 s). Ended earlier by a listing showing no live offer
     * of ours, a confirmed cancel or a 404 on the cancel; a 409 follows the claimed path.
     */
    const val LOST_OFFER_WAIT_MS = OFFER_LIFETIME_MS + CLAIM_DEADLINE_MS + REQUEST_TIMEOUT_MS + DEADLINE_MARGIN_MS
    /** Retry pace of the listing / cancel after a lost offer reply. */
    const val RECOVERY_RETRY_MS = 2_000L
    /** A move is refused when the sheet's devices were fetched longer ago than this. */
    const val PEERS_FRESH_MS = 15_000L
}

/** Why a handoff cannot start or an action is refused (the unavailability reason of [HandoffAvailability] too). */
enum class HandoffRefusal(val english: String) {
    Allowed("allowed"),
    /** The call is unknown, ended, or not active (ringing, connecting). */
    CallNotActive("the call is not active"),
    /** A transfer of the call is in flight. */
    TransferInProgress("a transfer is in progress"),
    /** The call's account is not a saved account linked to the hosted service (or, target, not usable here). */
    NoAccount("no usable account"),
    /** The account's park template or slot range is missing or invalid. */
    NotConfigured("park settings missing or invalid"),
    /** The realtime client is not enrolled. */
    NotEnrolled("real time not enrolled"),
    /** No other device is online. */
    NoDevice("no other device online"),
    /** The chosen targets are empty, more than 7, repeated, or not online candidates. */
    InvalidTargets("invalid target devices"),
    /** The four calls of the core are in use (the retrieve or takeover call would have no line). */
    NoLine("no free line"),
    /** A handoff of this device is already in progress. */
    Busy("a handoff is already in progress"),
    /** Nothing to cancel, or the handoff left "offered". */
    NotCancellable("the handoff can no longer be cancelled"),
    /** No such incoming handoff, or it is no longer ringing. */
    UnknownHandoff("unknown handoff"),
    /** The devices of the call's account are not known yet (not fetched, the fetch failed, or it is older than 15 s). */
    PeersUnknown("the devices of the account are not known yet"),
    /** The gateway does not support handoff (no handoff_revision in its sync answers, or 404 on the endpoints). */
    Unsupported("the gateway does not support moving calls");

    /** A short English description, for logs and tests (the UI uses its own text). */
    val message: String get() = "handoff: $english"
}

/** What the gateway client and the preferences know, read by the caller for one decision. */
data class HandoffInputs(
    val enrolled: Boolean = false,
    val installationId: String = "",
    /** The other installations of each hosted account, by hosted account id; an absent account is not known yet. */
    val peers: Map<String, List<HandoffPeer>> = emptyMap(),
    /** A local profile to its hosted account id. */
    val links: Map<Uuid, String> = emptyMap(),
    /** The per-account park settings. */
    val park: Map<Uuid, ParkSettings> = emptyMap(),
    /** The gateway supports handoff (its last sync carried handoff_revision). */
    val supported: Boolean = true,
    /** When the devices of each hosted account were last fetched (the sheet's fetch). */
    val peersAt: Map<String, Timestamp> = emptyMap(),
)

/** Whether a call can be handed off now, and to which devices. */
data class HandoffAvailability(
    val available: Boolean = false,
    /** The first unmet condition ([HandoffRefusal.Allowed] when available). */
    val reason: HandoffRefusal = HandoffRefusal.Allowed,
    /** The other devices of the call's account (online or not); only online ones can be chosen. */
    val candidates: List<HandoffPeer> = emptyList(),
    /** The saved account of the call (when known). */
    val profile: Uuid? = null,
)

// ---- source ----

enum class HandoffSourcePhase {
    /** The park transfer was sent; waiting for the core's outcome. */
    Parking,
    /** The call is parked and offered to the targets (ringing there). */
    Offering,
    /** A target accepted and is connecting ([SourceHandoff.claimedBy]). */
    Claimed,
    /** The other device has the call. Final. */
    Taken,
    /** Nobody took it ([SourceHandoff.retrieve] says why); this device is calling the slot. */
    Retrieving,
    /** The call is back on this device. Final. */
    Retrieved,
    /** See [SourceHandoff.failure]. Final. */
    Failed;

    val isFinal: Boolean get() = this == Taken || this == Retrieved || this == Failed
}

enum class HandoffFailure {
    None,
    /** The park transfer failed: the original call is unchanged. */
    Transfer,
    /** The call ended before it was parked. */
    CallEnded,
    /** The retrieve call could not be placed, failed or was not answered in time; the call may still be parked. */
    Retrieve,
    /** The retrieve call was answered and ended at once: the other party hung up while parked. */
    RemoteHungUp,
    /** No free line for the retrieve call. */
    NoLine,
    /** The retrieve call found the slot empty after another device had claimed the call. Neutral. */
    TakenOrEnded,
}

enum class HandoffRetrieveReason {
    None,
    /** Every target declined. */
    Declined,
    /** Nobody answered within the offer's 20 s. */
    Expired,
    /** The device that accepted could not connect. */
    TargetFailed,
    /** The user cancelled the offer. */
    Cancelled,
    /** The offer could not be posted. */
    OfferFailed,
    /** The gateway gave no further state in time. */
    NoAnswer,
    /** The call ended before the core reported the park transfer's outcome; it is probably parked, so it is retrieved. */
    ParkUnknown,
}

/** The handoff of this device's call. [party] (the original remote URI) is personal data: toString redacts it. */
data class SourceHandoff(
    /** The original call (ended by the core once parked). */
    val call: CallId,
    /** The original call's remote URI, to show the retrieve call as the original party (not the slot). */
    val party: String,
    val profile: Uuid,
    val targets: List<String>,
    val phase: HandoffSourcePhase,
    /** The gateway's id once the offer was accepted. */
    val handoffId: String = "",
    val claimedBy: HandoffDevice? = null,
    val retrieve: HandoffRetrieveReason = HandoffRetrieveReason.None,
    /** The call to the slot (Retrieving, Retrieved, and some failures). */
    val retrieveCall: CallId? = null,
    val failure: HandoffFailure = HandoffFailure.None,
    /** Cancel is accepted now (offered, no cancel in flight). */
    val canCancel: Boolean = false,
) {
    override fun toString(): String =
        "SourceHandoff{call:${call.raw} phase:$phase id:$handoffId retrieve:$retrieve failure:$failure party:$REDACTED}"
}

// ---- target ----

enum class HandoffTargetPhase {
    /** Offered to this device (ringing). */
    Incoming,
    /** Accept posted the claim. */
    Claiming,
    /** The claim was won; this device is calling the slot. */
    Connecting,
    /** The call is here; complete was posted. Final. */
    Connected,
    /** See [IncomingHandoff.lost]. Final. */
    Lost,
}

enum class HandoffLostReason {
    None,
    /** Another device took the call (or won the claim). */
    TakenElsewhere,
    /** The source cancelled. */
    Cancelled,
    /** Nobody answered in time, or the handoff left the listing. */
    Expired,
    /** Every target declined. */
    Declined,
    /** This device won the claim but could not connect (or the claim failed). */
    Failed,
    /** The takeover call was answered and ended within the empty-slot window: the call had ended. */
    CallEnded,
}

/** A handoff offered to this device. The caller fields are personal data: toString redacts them. */
data class IncomingHandoff(
    val id: String,
    /** The hosted account; [profile] the local account it maps to (none: accept is refused). */
    val accountId: String,
    val profile: Uuid?,
    val from: HandoffDevice,
    val callerName: String,
    val callerNumber: String,
    val phase: HandoffTargetPhase,
    val lost: HandoffLostReason = HandoffLostReason.None,
    /** The takeover call (Connecting, Connected). */
    val call: CallId? = null,
) {
    override fun toString(): String = "IncomingHandoff{$id phase:$phase lost:$lost caller:$REDACTED}"
}

/** Who a retrieve or takeover call really is with (its dialled URI is the park slot). Personal data: redacted. */
data class HandoffParty(val uri: String = "", val name: String = "", val number: String = "") {
    override fun toString(): String = "HandoffParty{$REDACTED}"
}

/** The model as the UI sees it (a copy). */
data class HandoffSnapshot(val source: SourceHandoff? = null, val incoming: List<IncomingHandoff> = emptyList()) {
    /**
     * Whether `call` is a retrieve or takeover call placed by the handoff and who it is with. Only while the handoff is in
     * the snapshot (it lingers 5 s after the outcome): a screen that needs it longer keeps its own copy (PartyMemo).
     */
    fun partyFor(call: CallId): HandoffParty? {
        source?.let { if (it.retrieveCall == call) return HandoffParty(uri = it.party) }
        incoming.firstOrNull { it.call == call }?.let { return HandoffParty(name = it.callerName, number = it.callerNumber) }
        return null
    }

    /** The incoming handoffs that ring now (phase Incoming), by id. */
    val ringing: List<IncomingHandoff> get() = incoming.filter { it.phase == HandoffTargetPhase.Incoming }.sortedBy { it.id }

    override fun toString(): String = "HandoffSnapshot{source:$source incoming:$incoming}"
}

// ---- gateway requests ----

/**
 * Gateway work the model asks for. [action] null is an offer (the offer fields). [seq] identifies the reply. The slot and
 * the offer's caller fields are personal data: toString redacts them.
 */
class HandoffRequest(
    val seq: Long,
    val action: HandoffAction? = null,
    val handoffId: String = "",
    val accountId: String = "",
    val targets: List<String> = emptyList(),
    val slot: String = "",
    val offerName: String = "",
    val offerNumber: String = "",
    /** A /v1/handoff/list fetch (answered with [HandoffModel.listed]), not an offer. */
    val listing: Boolean = false,
) {
    val isOffer: Boolean get() = action == null && !listing

    fun offer(): HandoffOffer = HandoffOffer(accountId, targets, slot, offerName, offerNumber)

    override fun toString(): String = "HandoffRequest{$seq ${action?.path ?: if (listing) "list" else "offer"} $handoffId $REDACTED}"
}

/** The gateway's reply to request [seq]. */
data class HandoffResult(val seq: Long, val reply: HandoffReply)

/** What an intent of the model returns: gateway requests to run, or why nothing was done. */
class HandoffOutcome(
    val requests: List<HandoffRequest> = emptyList(),
    val refusal: HandoffRefusal? = null,
    /** The park transfer's engine error (begin only). */
    val error: PresentableError? = null,
) {
    val isOk: Boolean get() = refusal == null && error == null

    override fun toString(): String = "HandoffOutcome{${requests.size} requests refusal:$refusal error:${error != null}}"

    companion object {
        fun refused(r: HandoffRefusal) = HandoffOutcome(refusal = r)
    }
}

// ---- availability ----

private class HandoffPlan(val profile: Uuid, val account: AccountId, val hosted: String, val park: ParkPlan)

/**
 * Whether `call` can be handed off now: the account has valid park settings and a hosted link, the realtime client is
 * enrolled, another device is online, and the call is active (or locally held) with no transfer in progress. Pure.
 */
fun handoffAvailability(st: AppState, call: CallId, inputs: HandoffInputs): HandoffAvailability = availability(st, call, inputs).first

private fun availability(st: AppState, call: CallId, inputs: HandoffInputs): Pair<HandoffAvailability, HandoffPlan?> {
    var out = HandoffAvailability()
    fun refuse(r: HandoffRefusal) = out.copy(reason = r) to null
    val c = st.calls[call]
    if (c == null || c.state != CallState.Active) return refuse(HandoffRefusal.CallNotActive)
    if (!TransferPresentation.canStart(c.transfer)) return refuse(HandoffRefusal.TransferInProgress)
    val account = c.account ?: return refuse(HandoffRefusal.NoAccount)
    val p = st.profiles.firstOrNull { it.engineId == account } ?: return refuse(HandoffRefusal.NoAccount)
    out = out.copy(profile = p.id)
    val hosted = inputs.links[p.id]
    if (hosted.isNullOrEmpty()) return refuse(HandoffRefusal.NoAccount)
    val (park, problem) = (inputs.park[p.id] ?: ParkSettings()).check()
    if (problem != ParkProblem.Ok || park == null) return refuse(HandoffRefusal.NotConfigured)
    if (!inputs.enrolled || inputs.installationId.isEmpty()) return refuse(HandoffRefusal.NotEnrolled)
    if (!inputs.supported) return refuse(HandoffRefusal.Unsupported)
    // The control does not depend on the devices (fetched only by the open sheet); they are the sheet's candidates.
    out = out.copy(candidates = inputs.peers[hosted].orEmpty().filter { it.device.installationId != inputs.installationId })
    return out.copy(available = true) to HandoffPlan(p.id, account, hosted, park)
}

// ---- the model ----

/**
 * Announces who a call the model is about to place is with, BEFORE it is placed (the call may appear in the state before
 * the engine returns its id), then binds it (or withdraws the announcement on failure). The app's PartyMemo.
 */
interface HandoffPartyHook {
    fun expect(dial: String, party: String)
    fun bind(call: CallId, dial: String, party: String)
    fun unexpect(dial: String)
}

private class SourceSession(
    var pub: SourceHandoff,
    val account: AccountId,
    val slot: String,
    val callerName: String,
    val callerNumber: String,
    val hosted: String,
) {
    var offerSeq = 0L
    var cancelSeq = 0L
    var cancelByUser = false
    var deadline: Timestamp? = null
    var retrieveAt = Timestamp(0)
    var wasClaimed = false
    var answeredAt: Timestamp? = null
    var doneAt = Timestamp(0)
    /** The offer's reply was lost (transport error): the listing is being read before deciding. */
    var recovering = false
    var recoverSeq = 0L
    var recoverCancel = false
    /** Why the call is retrieved once an unconfirmed cancel's retries end at the blind bound. */
    var recoverWhy = HandoffRetrieveReason.OfferFailed
    var exitCancelled = false
    /** When the offer was sent: the give-up counts from there, not from the reply. */
    var offerSentAt = Timestamp(0)
    /** The calls that existed at begin: a new incoming call on the account is the provider's park ring-back. */
    var knownCalls: Set<CallId> = emptySet()
    var ringBack = false
}

private class TargetSession(var pub: IncomingHandoff) {
    var claimSeq = 0L
    var claimTries = 0
    var claimStartedAt = Timestamp(0)
    /** The claim was answered 409: the next listing gives the reason. */
    var conflicted = false
    /** When the takeover call became ACTIVE (complete waits out the empty-slot window). */
    var activeAt: Timestamp? = null
    var completeSeq = 0L
    var completeTries = 0
    /** The offer's local expiry (the listing's expires_in + a margin), refreshed by every newer listing. */
    var offerDeadline: Timestamp? = null
    var deadline: Timestamp? = null
    var doneAt = Timestamp(0)
}

private fun at(t: Timestamp, ms: Long) = Timestamp(t.millis + ms)

/** The call handoff state machine of this device (both roles). See the file comment. */
class HandoffModel(
    /** A uniform number in [0, n); tests set it. */
    private val random: (Long) -> Long = { n -> Random.nextLong(n) },
    /** Who the retrieve and takeover calls are with, announced before they are placed. */
    var partyHook: HandoffPartyHook? = null,
) {
    /** Cancels this model sent for live source handoffs it did not know (their replies are ignored). */
    private val orphanCancels = HashSet<String>()
    private var source: SourceSession? = null
    private val incoming = ArrayList<TargetSession>()
    private val seen = HashSet<String>()
    private val used = HashMap<Pair<Uuid, String>, Timestamp>()
    private var seq = 0L

    private fun nextSeq(): Long = ++seq

    override fun toString(): String = "HandoffModel{$REDACTED}"

    /** A copy of the current handoffs. */
    fun snapshot(): HandoffSnapshot = HandoffSnapshot(source?.pub, incoming.map { it.pub })

    /** A source handoff that is not final. */
    val busy: Boolean get() = source?.let { !it.pub.phase.isFinal } ?: false

    /** When reconcile() must run again at the latest (null: nothing timed is pending). */
    fun nextDeadline(): Timestamp? {
        var best: Timestamp? = null
        fun take(t: Timestamp) { if (best == null || t < best!!) best = t }
        source?.let { s ->
            when {
                s.pub.phase.isFinal -> take(at(s.doneAt, HandoffTiming.LINGER_MS))
                s.pub.phase == HandoffSourcePhase.Retrieving ->
                    s.answeredAt?.let { take(at(it, HandoffTiming.EMPTY_SLOT_MS)) } ?: take(at(s.retrieveAt, HandoffTiming.CALL_SETUP_MS))
                else -> s.deadline?.let(::take)
            }
        }
        for (t in incoming) {
            if (t.pub.phase == HandoffTargetPhase.Connected || t.pub.phase == HandoffTargetPhase.Lost) take(at(t.doneAt, HandoffTiming.LINGER_MS))
            else if (t.pub.phase == HandoffTargetPhase.Connecting && t.activeAt != null) take(at(t.activeAt!!, HandoffTiming.EMPTY_SLOT_MS))
            else if (t.pub.phase == HandoffTargetPhase.Incoming) t.offerDeadline?.let(::take)
            else t.deadline?.let(::take)
        }
        return best
    }

    /** A slot at random among those this device did not use on that account in the last minute (all when every slot was). */
    private fun pickSlot(profile: Uuid, plan: ParkPlan, now: Timestamp): String {
        used.entries.removeAll { now.millis - it.value.millis >= HandoffTiming.SLOT_REUSE_MS }
        val size = plan.size
        fun fresh(i: Long) = (profile to plan.slot(i)) !in used
        if (size <= 4096) {
            val free = (0 until size).filter(::fresh)
            if (free.isNotEmpty()) return plan.slot(free[random(free.size.toLong()).toInt()])
        } else {
            repeat(64) {
                val i = random(size)
                if (fresh(i)) return plan.slot(i)
            }
        }
        return plan.slot(random(size))
    }

    /**
     * Hands `call` off to `targets` (installation ids of online candidates): checks the availability and that a line is
     * free for a later retrieve, picks a slot and sends the park transfer. `party` overrides the original call's remote
     * URI (a call whose shown party is not its URI). Blocks on the engine.
     */
    fun begin(store: Store, call: CallId, targets: List<String>, inputs: HandoffInputs, party: String? = null): HandoffOutcome {
        if (busy) return HandoffOutcome.refused(HandoffRefusal.Busy)
        val st = store.state
        val (av, plan) = availability(st, call, inputs)
        if (!av.available || plan == null) return HandoffOutcome.refused(av.reason)
        // The targets are validated against the sheet's last fetch, which must be recent.
        val fetchedAt = inputs.peersAt[plan.hosted]
        if (inputs.peers[plan.hosted] == null || fetchedAt == null || store.clock.now().millis - fetchedAt.millis > HandoffTiming.PEERS_FRESH_MS) {
            return HandoffOutcome.refused(HandoffRefusal.PeersUnknown)
        }
        if (av.candidates.none { it.online }) return HandoffOutcome.refused(HandoffRefusal.NoDevice)
        if (targets.isEmpty() || targets.size > HandoffTiming.MAX_TARGETS) return HandoffOutcome.refused(HandoffRefusal.InvalidTargets)
        for ((i, t) in targets.withIndex()) {
            if (t in targets.subList(0, i) || av.candidates.none { it.online && it.device.installationId == t }) {
                return HandoffOutcome.refused(HandoffRefusal.InvalidTargets)
            }
        }
        if (st.liveCalls.size >= MAX_CALLS) return HandoffOutcome.refused(HandoffRefusal.NoLine)
        val now = store.clock.now()
        val slot = pickSlot(plan.profile, plan.park, now)
        val previous = st.calls[call]?.transfer
        when (val r = store.transfer(call, plan.park.parkDestination(slot))) {
            is IntentResult.Err -> return HandoffOutcome(error = r.error)
            is IntentResult.Ok -> Unit
        }
        // The call shows "Requested" at once, so an older final outcome (a failed earlier transfer) is not read as this
        // park's outcome before the core's REQUESTED event arrives.
        store.update { s ->
            val c = s.calls[call]
            if (c != null && c.transfer == previous) s.copy(calls = s.calls + (call to c.copy(transfer = TransferProgress(TransferPhase.Requested)))) else s
        }
        used[plan.profile to slot] = now
        val remote = party ?: st.calls[call]?.remoteUri.orEmpty()
        val (name, number) = partyOf(remote)
        source = SourceSession(
            SourceHandoff(call, remote, plan.profile, targets.toList(), HandoffSourcePhase.Parking),
            plan.account, slot, name, number, plan.hosted,
        ).also { it.knownCalls = st.calls.keys.toSet() }
        return HandoffOutcome()
    }

    /** Withdraws the offer (only while offered and no other cancel is in flight). The retrieve follows the reply. */
    fun cancel(): HandoffOutcome {
        val s = source
        if (s == null || !s.pub.canCancel) return HandoffOutcome.refused(HandoffRefusal.NotCancellable)
        return HandoffOutcome(cancelOffer(true))
    }

    private fun cancelOffer(byUser: Boolean): List<HandoffRequest> {
        val s = source!!
        s.pub = s.pub.copy(canCancel = false)
        s.cancelByUser = byUser
        s.cancelSeq = nextSeq()
        return listOf(HandoffRequest(s.cancelSeq, HandoffAction.Cancel, s.pub.handoffId))
    }

    /** Calls the slot on the source's account. Blocks on the engine. */
    private fun retrieve(store: Store, why: HandoffRetrieveReason) {
        val s = source!!
        val now = store.clock.now()
        s.pub = s.pub.copy(retrieve = why, canCancel = false)
        s.deadline = null
        fun fail(f: HandoffFailure) {
            s.pub = s.pub.copy(phase = HandoffSourcePhase.Failed, failure = f)
            s.doneAt = now
        }
        val st = store.state
        if (st.liveCalls.size >= MAX_CALLS) { fail(HandoffFailure.NoLine); return }
        // The account of the call at begin, resolved again: the engine account may have been re-added.
        val account = st.profiles.firstOrNull { it.id == s.pub.profile }?.engineId ?: s.account
        val party = s.pub.party.ifBlank { org.dringg.app.core.presentation.PartyMemo.partyOrUnknown("", "") }
        partyHook?.expect(s.slot, party)
        when (val r = store.placeCallOn(account, s.slot)) {
            is IntentResult.Err -> { partyHook?.unexpect(s.slot); fail(HandoffFailure.Retrieve) }
            is IntentResult.Ok -> {
                partyHook?.bind(r.value, s.slot, party)
                s.pub = s.pub.copy(phase = HandoffSourcePhase.Retrieving, retrieveCall = r.value)
                s.retrieveAt = now
            }
        }
    }

    /** Claims an incoming handoff (refused without a usable account or a free line). Blocks on nothing. */
    fun accept(store: Store, handoffId: String, inputs: HandoffInputs): HandoffOutcome {
        val t = target(handoffId)
        if (t == null || t.pub.phase != HandoffTargetPhase.Incoming) return HandoffOutcome.refused(HandoffRefusal.UnknownHandoff)
        for ((profile, hosted) in inputs.links) if (hosted == t.pub.accountId) t.pub = t.pub.copy(profile = profile)
        val st = store.state
        if (engineAccount(st, t.pub.profile) == null) return HandoffOutcome.refused(HandoffRefusal.NoAccount)
        if (st.liveCalls.size >= MAX_CALLS) return HandoffOutcome.refused(HandoffRefusal.NoLine)
        t.pub = t.pub.copy(phase = HandoffTargetPhase.Claiming)
        t.claimStartedAt = store.clock.now()
        t.claimTries = 1
        t.claimSeq = nextSeq()
        return HandoffOutcome(listOf(HandoffRequest(t.claimSeq, HandoffAction.Claim, handoffId)))
    }

    /** Declines an incoming handoff: it leaves the snapshot at once and is never shown again. */
    fun decline(handoffId: String): HandoffOutcome {
        val t = target(handoffId)
        if (t == null || t.pub.phase != HandoffTargetPhase.Incoming) return HandoffOutcome.refused(HandoffRefusal.UnknownHandoff)
        incoming.remove(t)
        return HandoffOutcome(listOf(HandoffRequest(nextSeq(), HandoffAction.Decline, handoffId)))
    }

    private fun target(id: String): TargetSession? = incoming.firstOrNull { it.pub.id == id }

    private fun engineAccount(st: AppState, profile: Uuid?): AccountId? =
        profile?.let { id -> st.profiles.firstOrNull { it.id == id }?.engineId }

    private fun lose(t: TargetSession, why: HandoffLostReason, now: Timestamp) {
        t.pub = t.pub.copy(phase = HandoffTargetPhase.Lost, lost = why)
        t.doneAt = now
        t.deadline = null
    }

    private fun lostReason(s: HandoffState): HandoffLostReason = when (s) {
        HandoffState.Cancelled -> HandoffLostReason.Cancelled
        HandoffState.Expired -> HandoffLostReason.Expired
        HandoffState.Declined -> HandoffLostReason.Declined
        else -> HandoffLostReason.TakenElsewhere // claimed, completed or failed by another device
    }

    /**
     * Applies a gateway listing. `installationId` is this device; `resolve` maps a hosted account id to the local profile
     * linked to it. Blocks on the engine only to hang up a takeover call whose claim the gateway dropped.
     */
    fun observe(store: Store, list: List<HandoffRecord>, installationId: String, resolve: ((String) -> Uuid?)?): List<HandoffRequest> {
        val now = store.clock.now()
        val out = ArrayList<HandoffRequest>()
        source?.let { s ->
            if (s.pub.handoffId.isNotEmpty() && (s.pub.phase == HandoffSourcePhase.Offering || s.pub.phase == HandoffSourcePhase.Claimed)) {
                list.firstOrNull { it.id == s.pub.handoffId && it.role == HandoffRole.Source }?.let { observeSource(store, it, now) }
            }
        }
        // A live source handoff this device does not know (a lost offer reply, a restart) is withdrawn, not ignored; the
        // offer in flight (or being recovered) of the current session is not touched.
        val cur = source
        for (r in list) {
            if (r.role != HandoffRole.Source || r.state != HandoffState.Offered || r.id in orphanCancels) continue
            if (cur != null && r.id == cur.pub.handoffId) continue
            if (cur != null && r.accountId == cur.hosted && cur.pub.phase == HandoffSourcePhase.Offering && (cur.offerSeq != 0L || cur.recovering)) continue
            orphanCancels += r.id
            out += HandoffRequest(nextSeq(), HandoffAction.Cancel, r.id)
        }
        orphanCancels.retainAll { id -> list.any { it.id == id } }
        val listed = HashSet<String>()
        for (r in list) {
            if (r.role != HandoffRole.Target) continue
            listed += r.id
            val t = target(r.id)
            when {
                t == null -> if (r.state == HandoffState.Offered && seen.add(r.id)) {
                    incoming += TargetSession(IncomingHandoff(r.id, r.accountId, resolve?.invoke(r.accountId), r.from, r.callerName,
                        r.callerNumber, HandoffTargetPhase.Incoming)).also { it.offerDeadline = at(now, r.expiresIn * 1000 + EXPIRY_MARGIN_MS) }
                }
                (t.pub.phase == HandoffTargetPhase.Incoming || t.pub.phase == HandoffTargetPhase.Claiming && t.conflicted) &&
                    r.state != HandoffState.Offered -> lose(t, lostReason(r.state), now)
                t.pub.phase == HandoffTargetPhase.Incoming && r.state == HandoffState.Offered ->
                    t.offerDeadline = at(now, r.expiresIn * 1000 + EXPIRY_MARGIN_MS)
                t.pub.phase == HandoffTargetPhase.Connecting -> {
                    val by = r.claimedBy
                    val mine = r.state == HandoffState.Claimed && (by == null || by.installationId == installationId || installationId.isEmpty())
                    val c = t.pub.call?.let { store.state.calls[it] }
                    // An ACTIVE takeover call is real: a listing applied late never hangs it up.
                    if (!mine && r.state != HandoffState.Completed && c?.state != CallState.Active) {
                        // The gateway gave up on this claim (deadline): the source retrieves; the takeover must not compete.
                        if (c != null && !c.isEnded) store.hangUp(c.id)
                        lose(t, HandoffLostReason.Failed, now)
                    }
                }
            }
        }
        for (t in incoming) {
            if ((t.pub.phase == HandoffTargetPhase.Incoming || t.pub.phase == HandoffTargetPhase.Claiming && t.conflicted) && t.pub.id !in listed) {
                lose(t, HandoffLostReason.Expired, now)
            }
        }
        seen.removeAll { it !in listed && target(it) == null }
        return out
    }

    private fun observeSource(store: Store, r: HandoffRecord, now: Timestamp) {
        val s = source!!
        when (r.state) {
            HandoffState.Offered -> Unit
            HandoffState.Claimed -> if (s.pub.phase == HandoffSourcePhase.Offering) {
                s.pub = s.pub.copy(phase = HandoffSourcePhase.Claimed, claimedBy = r.claimedBy, canCancel = false)
                s.wasClaimed = true
                s.deadline = at(now, HandoffTiming.CLAIMED_WAIT_MS)
            }
            HandoffState.Completed -> {
                s.pub = s.pub.copy(phase = HandoffSourcePhase.Taken, canCancel = false, claimedBy = r.claimedBy ?: s.pub.claimedBy)
                s.doneAt = now
                s.deadline = null
            }
            HandoffState.Failed -> retrieve(store, HandoffRetrieveReason.TargetFailed)
            HandoffState.Declined -> retrieve(store, HandoffRetrieveReason.Declined)
            HandoffState.Expired -> retrieve(store, HandoffRetrieveReason.Expired)
            HandoffState.Cancelled -> retrieve(store, HandoffRetrieveReason.Cancelled)
        }
    }

    /** Applies the gateway's reply to a request. Blocks on the engine (retrieve and takeover calls). */
    fun result(store: Store, res: HandoffResult): List<HandoffRequest> {
        val now = store.clock.now()
        val reply = res.reply
        val s = source
        if (s != null && res.seq != 0L) {
            if (res.seq == s.offerSeq) {
                s.offerSeq = 0
                if (s.pub.phase != HandoffSourcePhase.Offering) return emptyList()
                if (reply.status == HandoffStatus.Ok) {
                    s.pub = s.pub.copy(handoffId = reply.handoffId, canCancel = true)
                    s.deadline = at(s.offerSentAt, HandoffTiming.GIVE_UP_MS)
                    return emptyList()
                }
                if (reply.status == HandoffStatus.Unreachable) {
                    // The offer may have been applied: the slot is not dialled before a listing showed no live offer of ours
                    // (or our cancel of it was confirmed), or 22 s after the offer was sent; listing and cancel are retried.
                    s.recovering = true
                    s.recoverSeq = nextSeq()
                    s.deadline = recoverUntil(s)
                    return listOf(HandoffRequest(s.recoverSeq, listing = true))
                }
                retrieve(store, HandoffRetrieveReason.OfferFailed)
                return emptyList()
            }
            if (res.seq == s.cancelSeq) {
                s.cancelSeq = 0
                if (s.pub.phase != HandoffSourcePhase.Offering) return emptyList()
                val why = when {
                    s.recoverCancel -> s.recoverWhy
                    s.cancelByUser -> HandoffRetrieveReason.Cancelled
                    else -> HandoffRetrieveReason.NoAnswer
                }
                if (reply.status == HandoffStatus.Unreachable) {
                    // Not confirmed (transport error, timeout, budget): a claim may still be live. Retry the cancel until it
                    // is confirmed, and never dial before the blind bound; this holds for the user's and the give-up cancel.
                    if (!s.recoverCancel) { s.recoverCancel = true; s.recoverWhy = why }
                    s.pub = s.pub.copy(canCancel = false)
                    s.deadline = minOf(at(now, HandoffTiming.RECOVERY_RETRY_MS), recoverUntil(s))
                    return emptyList()
                }
                when {
                    reply.status == HandoffStatus.Ok -> retrieve(store, why)
                    // Claimed (or finished) meanwhile: the handoff is live and claimed. Follow the claimed path, bounded; never
                    // cancel again; ask the listing what happened.
                    reply.status == HandoffStatus.Conflict -> {
                        s.pub = s.pub.copy(phase = HandoffSourcePhase.Claimed, canCancel = false)
                        s.wasClaimed = true
                        s.deadline = at(now, HandoffTiming.CLAIMED_WAIT_MS)
                        return listOf(HandoffRequest(nextSeq(), listing = true))
                    }
                    // 404 (unknown handoff: gone) or 400/403: no live offer to wait for.
                    else -> retrieve(store, why)
                }
                return emptyList()
            }
        }
        for (t in incoming) {
            if (res.seq != 0L && res.seq == t.completeSeq) {
                t.completeSeq = 0
                if (reply.status == HandoffStatus.Unreachable && t.completeTries < 2) {
                    t.completeTries++
                    t.completeSeq = nextSeq()
                    return listOf(HandoffRequest(t.completeSeq, HandoffAction.Complete, t.pub.id))
                }
                return emptyList()
            }
            if (res.seq == 0L || res.seq != t.claimSeq) continue
            t.claimSeq = 0
            if (t.pub.phase != HandoffTargetPhase.Claiming) return emptyList()
            when {
                reply.status == HandoffStatus.Ok -> return takeOver(store, t, reply.slot, now)
                // Lost the race: the next listing says why (taken elsewhere, cancelled, expired); bounded.
                reply.status == HandoffStatus.Conflict -> { t.conflicted = true; t.deadline = at(now, HandoffTiming.CONFLICT_WAIT_MS) }
                reply.status == HandoffStatus.Unreachable && t.claimTries < 2 -> {
                    // A won claim may repeat before its deadline (the gateway answers the same slot): retry once.
                    t.claimTries++
                    t.claimSeq = nextSeq()
                    return listOf(HandoffRequest(t.claimSeq, HandoffAction.Claim, t.pub.id))
                }
                else -> lose(t, HandoffLostReason.Failed, now)
            }
            return emptyList()
        }
        return emptyList()
    }

    /**
     * The listing asked for after a lost offer reply (null: it failed too). A live source handoff of this device on the
     * call's account is withdrawn first (cancel; a 409 means another device claimed it and the claimed path follows) or
     * followed when already claimed; otherwise the call is retrieved. Blocks on the engine (retrieve).
     */
    fun listed(store: Store, seq: Long, list: List<HandoffRecord>?): List<HandoffRequest> {
        val s = source ?: return emptyList()
        if (!s.recovering || seq != s.recoverSeq) return emptyList()
        s.recoverSeq = 0
        val now = store.clock.now()
        if (list == null) {
            // No listing: ask again (bounded by the lost-offer wait); never dial on a guess.
            s.deadline = minOf(at(now, HandoffTiming.RECOVERY_RETRY_MS), recoverUntil(s))
            return emptyList()
        }
        s.recovering = false
        val live = list?.firstOrNull { it.role == HandoffRole.Source && it.accountId == s.hosted &&
            (it.state == HandoffState.Offered || it.state == HandoffState.Claimed) }
        when (live?.state) {
            HandoffState.Offered -> {
                s.pub = s.pub.copy(handoffId = live.id)
                s.recoverCancel = true
                return cancelOffer(false)
            }
            HandoffState.Claimed -> {
                s.pub = s.pub.copy(handoffId = live.id, phase = HandoffSourcePhase.Claimed, claimedBy = live.claimedBy, canCancel = false)
                s.wasClaimed = true
                s.deadline = at(now, HandoffTiming.CLAIMED_WAIT_MS)
            }
            else -> retrieve(store, HandoffRetrieveReason.OfferFailed)
        }
        return emptyList()
    }

    private fun recoverUntil(s: SourceSession) = at(s.offerSentAt, HandoffTiming.LOST_OFFER_WAIT_MS)

    /**
     * The offer request's exchange actually started (it may have waited in the client's queue): the give-up and the blind
     * bound count from here.
     */
    fun offerStarted(seq: Long, startedAt: Timestamp) {
        val s = source ?: return
        if (seq != s.offerSeq || startedAt < s.offerSentAt) return
        s.offerSentAt = startedAt
        if (s.pub.phase == HandoffSourcePhase.Offering) s.deadline = at(startedAt, HandoffTiming.GIVE_UP_MS)
    }

    /** A recovery of a lost offer reply is under way (no id yet): Exit reads the listing itself. The hosted account. */
    val exitRecoveringHosted: String? get() = source?.takeIf {
        it.pub.phase == HandoffSourcePhase.Offering && it.pub.handoffId.isEmpty() && it.recovering }?.hosted

    /**
     * Exit was confirmed while this device is the source: withdraw the offer if the gateway may still take it (offered or
     * claimed; a 409 is fine). Empty when there is nothing to withdraw yet or any more ([exitMustWait] says whether an offer
     * is still in flight). The reply goes through [result] as usual.
     */
    fun cancelForExit(): List<HandoffRequest> {
        val s = source ?: return emptyList()
        if (s.pub.phase != HandoffSourcePhase.Offering && s.pub.phase != HandoffSourcePhase.Claimed) return emptyList()
        if (s.pub.handoffId.isEmpty() || s.cancelSeq != 0L || s.exitCancelled) return emptyList()
        s.exitCancelled = true
        return cancelOffer(true)
    }

    /** An offer of this device is in flight (or its reply was lost): its id is not known yet, so exit waits for it. */
    val exitMustWait: Boolean get() = source?.let { it.pub.phase == HandoffSourcePhase.Offering && it.pub.handoffId.isEmpty() } ?: false

    /** Places the takeover call to the won slot. Blocks on the engine. */
    private fun takeOver(store: Store, t: TargetSession, slot: String, now: Timestamp): List<HandoffRequest> {
        val release = listOf(HandoffRequest(nextSeq(), HandoffAction.Release, t.pub.id))
        val st = store.state
        val account = engineAccount(st, t.pub.profile)
        // Claim, one retry, the call setup and the empty-slot window end before the gateway's claim deadline; no budget: no call.
        val budget = minOf(HandoffTiming.TAKEOVER_SETUP_MAX_MS,
            t.claimStartedAt.millis + HandoffTiming.CLAIM_DEADLINE_MS - HandoffTiming.TAKEOVER_MARGIN_MS -
                HandoffTiming.EMPTY_SLOT_MS - now.millis)
        if (account == null || st.liveCalls.size >= MAX_CALLS || !validHandoffSlot(slot) || budget <= 0) {
            lose(t, HandoffLostReason.Failed, now)
            return release
        }
        val party = org.dringg.app.core.presentation.PartyMemo.partyOrUnknown(t.pub.callerName, t.pub.callerNumber)
        partyHook?.expect(slot, party)
        when (val r = store.placeCallOn(account, slot)) {
            is IntentResult.Err -> { partyHook?.unexpect(slot); lose(t, HandoffLostReason.Failed, now); return release }
            is IntentResult.Ok -> {
                partyHook?.bind(r.value, slot, party)
                t.pub = t.pub.copy(phase = HandoffTargetPhase.Connecting, call = r.value)
                t.deadline = at(now, budget)
            }
        }
        return emptyList()
    }

    /**
     * Follows the calls and the clock: the park transfer's outcome, the retrieve and takeover calls, the deadlines and the
     * end of the lingering outcomes. Call it after every state change and at nextDeadline(). Blocks on the engine.
     */
    fun reconcile(store: Store): List<HandoffRequest> {
        val now = store.clock.now()
        val st = store.state
        val out = ArrayList<HandoffRequest>()
        if (source != null) out += reconcileSource(store, st, now)
        for (t in incoming.toList()) {
            when (t.pub.phase) {
                HandoffTargetPhase.Connecting -> {
                    val id = t.pub.call!!
                    val c = st.calls[id]
                    when {
                        c != null && c.state == CallState.Active -> {
                            // An empty slot is answered then ended at once: complete only once it stayed up 2 s.
                            val since = t.activeAt ?: (c.startTime ?: now).also { t.activeAt = it }
                            if (now.millis - since.millis >= HandoffTiming.EMPTY_SLOT_MS) {
                                t.pub = t.pub.copy(phase = HandoffTargetPhase.Connected)
                                t.doneAt = now
                                t.deadline = null
                                t.completeTries = 1
                                t.completeSeq = nextSeq()
                                out += HandoffRequest(t.completeSeq, HandoffAction.Complete, t.pub.id)
                            }
                        }
                        c != null && c.isEnded -> {
                            lose(t, if (t.activeAt != null || c.startTime != null) HandoffLostReason.CallEnded else HandoffLostReason.Failed, now)
                            out += HandoffRequest(nextSeq(), HandoffAction.Release, t.pub.id)
                        }
                        now >= (t.deadline ?: Timestamp(now.millis + 1)) -> {
                            // Not active in time (or the call never appeared in the state).
                            if (c != null) store.hangUp(id)
                            lose(t, HandoffLostReason.Failed, now)
                            out += HandoffRequest(nextSeq(), HandoffAction.Release, t.pub.id)
                        }
                    }
                }
                HandoffTargetPhase.Claiming ->
                    if (t.conflicted && now >= (t.deadline ?: now)) lose(t, HandoffLostReason.TakenElsewhere, now)
                // No newer listing before the offer's own expiry: no longer available (stops the ring and the notification).
                HandoffTargetPhase.Incoming -> t.offerDeadline?.let { if (now >= it) lose(t, HandoffLostReason.Expired, now) }
                HandoffTargetPhase.Connected, HandoffTargetPhase.Lost ->
                    if (now >= at(t.doneAt, HandoffTiming.LINGER_MS)) incoming.remove(t)
                else -> Unit
            }
        }
        return out
    }

    private fun reconcileSource(store: Store, st: AppState, now: Timestamp): List<HandoffRequest> {
        val s = source!!
        if (!s.pub.phase.isFinal && !s.ringBack) {
            // The provider's own parking timeout rings the parked party back here as an ordinary incoming call.
            s.ringBack = st.calls.values.any { it.id !in s.knownCalls && it.direction == org.dringg.app.core.domain.CallDirection.Incoming && it.account == s.account }
        }
        when (s.pub.phase) {
            HandoffSourcePhase.Parking -> {
                val c = st.calls[s.pub.call]
                val phase = c?.transfer?.phase
                when {
                    phase == TransferPhase.Succeeded -> {
                        s.pub = s.pub.copy(phase = HandoffSourcePhase.Offering)
                        s.offerSeq = nextSeq()
                        s.offerSentAt = now
                        s.deadline = at(now, HandoffTiming.GIVE_UP_MS)
                        return listOf(HandoffRequest(s.offerSeq, accountId = s.hosted, targets = s.pub.targets.toList(), slot = s.slot,
                            offerName = s.callerName, offerNumber = s.callerNumber))
                    }
                    phase == TransferPhase.Failed -> {
                        s.pub = s.pub.copy(phase = HandoffSourcePhase.Failed, failure = HandoffFailure.Transfer)
                        s.doneAt = now
                    }
                    phase == TransferPhase.OutcomeUnknown -> retrieve(store, HandoffRetrieveReason.ParkUnknown)
                    c == null || c.isEnded -> {
                        s.pub = s.pub.copy(phase = HandoffSourcePhase.Failed, failure = HandoffFailure.CallEnded)
                        s.doneAt = now
                    }
                }
            }
            HandoffSourcePhase.Offering, HandoffSourcePhase.Claimed -> {
                val d = s.deadline
                if (s.pub.phase == HandoffSourcePhase.Offering && (s.recovering || s.recoverCancel)) {
                    // Lost offer reply: wait for the request in flight; then retry, or dial once the 22 s are over.
                    if (s.recoverSeq != 0L || s.cancelSeq != 0L || d == null || now < d) return emptyList()
                    if (now >= recoverUntil(s)) {
                        val why = if (s.recovering) HandoffRetrieveReason.OfferFailed else s.recoverWhy
                        s.recovering = false
                        retrieve(store, why)
                        return emptyList()
                    }
                    s.deadline = recoverUntil(s)
                    if (s.recovering) {
                        s.recoverSeq = nextSeq()
                        return listOf(HandoffRequest(s.recoverSeq, listing = true))
                    }
                    return cancelOffer(false)
                }
                if (d == null || now < d) return emptyList()
                if (s.pub.phase == HandoffSourcePhase.Offering && s.pub.handoffId.isNotEmpty() && s.cancelSeq == 0L && s.offerSeq == 0L) {
                    // Give up: withdraw the offer first (best effort) so no target claims a slot this device is about to call.
                    s.deadline = null
                    return cancelOffer(false)
                }
                if (s.cancelSeq == 0L && s.offerSeq == 0L && !s.recovering) retrieve(store, HandoffRetrieveReason.NoAnswer)
            }
            HandoffSourcePhase.Retrieving -> {
                val id = s.pub.retrieveCall!!
                val c = st.calls[id]
                when {
                    c != null && c.isEnded -> {
                        val start = c.startTime
                        val end = c.endTime ?: now
                        s.pub = when {
                            start == null -> s.pub.copy(phase = HandoffSourcePhase.Failed, failure = HandoffFailure.Retrieve)
                            end.millis - start.millis < HandoffTiming.EMPTY_SLOT_MS && (s.wasClaimed || s.ringBack) ->
                                s.pub.copy(phase = HandoffSourcePhase.Failed, failure = HandoffFailure.TakenOrEnded)
                            end.millis - start.millis < HandoffTiming.EMPTY_SLOT_MS ->
                                s.pub.copy(phase = HandoffSourcePhase.Failed, failure = HandoffFailure.RemoteHungUp)
                            else -> s.pub.copy(phase = HandoffSourcePhase.Retrieved)
                        }
                        s.doneAt = now
                    }
                    c != null && c.state == CallState.Active && c.startTime != null -> {
                        val start = c.startTime!!
                        s.answeredAt = start
                        if (now.millis - start.millis >= HandoffTiming.EMPTY_SLOT_MS) {
                            s.pub = s.pub.copy(phase = HandoffSourcePhase.Retrieved)
                            s.doneAt = now
                        }
                    }
                    now >= at(s.retrieveAt, HandoffTiming.CALL_SETUP_MS) -> {
                        // Not answered in time (or the call never appeared in the state).
                        if (c != null) store.hangUp(id)
                        s.pub = s.pub.copy(phase = HandoffSourcePhase.Failed, failure = HandoffFailure.Retrieve)
                        s.doneAt = now
                    }
                }
            }
            else -> if (now >= at(s.doneAt, HandoffTiming.LINGER_MS)) source = null
        }
        return emptyList()
    }

    companion object {
        /** The margin added to the listing's expires_in before an offered prompt is dropped locally. */
        const val EXPIRY_MARGIN_MS = 2_000L

        /**
         * The caller name and number the offer shows on the targets, from a remote URI: the display name (none when there
         * is only an address) and the user part of the address.
         */
        fun partyOf(uri: String): Pair<String, String> {
            val address = remotePartyAddress(uri)
            val number = address.substringBefore('@')
            val t = uri.trim()
            val lt = t.indexOf('<')
            val raw = if (lt > 0) t.substring(0, lt).trim(' ', '"', '\t') else ""
            // Both lose Cc, Cf, Zl and Zp and are cut to 128 / 64 code points, as the desktop does.
            val name = HandoffWire.boundedText(Text.sanitize(raw, 128), 128).trim()
            return (if (name == address) "" else name) to HandoffWire.boundedText(number, 64)
        }

        /** user@host of a remote URI, without the display name, scheme or parameters ("" when there is none). */
        fun remotePartyAddress(uri: String): String {
            val t = uri.trim()
            val lt = t.indexOf('<')
            val gt = t.indexOf('>')
            var core = if (lt >= 0 && gt > lt) t.substring(lt + 1, gt) else t
            for (scheme in listOf("sips:", "sip:", "tel:")) {
                if (core.length >= scheme.length && core.substring(0, scheme.length).equals(scheme, ignoreCase = true)) {
                    core = core.substring(scheme.length)
                    break
                }
            }
            return core.substringBefore(';')
        }
    }
}
