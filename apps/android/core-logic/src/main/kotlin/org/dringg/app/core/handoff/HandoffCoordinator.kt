package org.dringg.app.core.handoff

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.ContactAvailability
import org.dringg.app.core.domain.TransferPhase
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.intents.IntentResult
import org.dringg.app.core.intents.Store
import org.dringg.app.core.intents.Subscriber
import org.dringg.app.core.presentation.PartyMemo
import org.dringg.app.core.presentation.PickupPresentation
import org.dringg.app.core.state.AppState
import java.util.concurrent.atomic.AtomicBoolean

/** What the realtime client knows now, for one decision. Cheap; any thread. */
class HandoffGatewayView(
    val enrolled: Boolean,
    val installationId: String,
    /** A local profile to its hosted account id (the realtime links of this device). */
    val links: Map<Uuid, String>,
    /** The gateway supports handoff now (its last sync carried handoff_revision, no 404 being honoured). */
    val supported: Boolean = true,
) {
    override fun toString(): String = "HandoffGatewayView{enrolled:$enrolled ${links.size} links}"
}

/** The gateway part the coordinator needs (the app's HandoffGatewayClient behind the hosted controller). */
interface HandoffGateway {
    /** `done` runs on the gateway's worker (or at once) and must only enqueue. */
    /** `started` runs when the exchange actually starts (the blind bound counts from it). */
    fun offer(offer: HandoffOffer, started: () -> Unit, done: (HandoffReply) -> Unit)
    fun act(action: HandoffAction, handoffId: String, done: (HandoffReply) -> Unit)
    /** The other devices of one hosted account (on demand: the Move sheet); null when nothing was fetched. */
    fun peers(accountId: String, done: (List<HandoffPeer>?) -> Unit)
    /** One listing fetch; null on any failure. Same delivery rules. */
    fun list(done: (List<HandoffRecord>?) -> Unit)
    fun view(): HandoffGatewayView
}

/** Runs `action` once after `delayMillis`; the returned function cancels it. */
fun interface HandoffTimer {
    fun schedule(delayMillis: Long, action: () -> Unit): () -> Unit
}

/**
 * The glue of "Move to device" and of the call pickup (port of the desktop app/handoff.go), owned by the process (the app
 * container), so the call screen, the limited incoming-call screen and the background service all see one model.
 *
 * Threading: the model runs only through `submit` (the app's serial intent queue, which owns every engine call). Store
 * subscribers and gateway callbacks only enqueue. Gateway requests run on the gateway's own worker, never on the queue.
 * A state change re-runs reconcile (coalesced) and one replaceable timer runs it at the model's next deadline.
 *
 * Logs carry ids, actions, statuses and phases only: never the slot, the caller name or number.
 */
class HandoffCoordinator(
    val store: Store,
    /** Runs `block` on the serial intent queue; false when the queue refused it (closed): the caller answers at once. */
    private val submit: (() -> Unit) -> Boolean,
    private val timer: HandoffTimer,
    val prefs: HandoffPrefs,
    private val log: (String) -> Unit = {},
    random: (Long) -> Long = { n -> kotlin.random.Random.nextLong(n) },
) {
    private val model = HandoffModel(random)
    @Volatile var gateway: HandoffGateway? = null
        set(value) { field = value; refreshInputs() }
    private val _snapshot = MutableStateFlow(HandoffSnapshot())
    /** The model as the screens see it. */
    val snapshot: StateFlow<HandoffSnapshot> = _snapshot.asStateFlow()
    private val memoLock = Any()
    private val memo = PartyMemo()

    init {
        // The retrieve and takeover calls are announced before they are placed: the slot never reaches a screen.
        model.partyHook = object : HandoffPartyHook {
            override fun expect(dial: String, party: String) = synchronized(memoLock) { memo.expect(dial, party) }
            override fun bind(call: CallId, dial: String, party: String) = synchronized(memoLock) { memo.bind(call, dial, party) }
            override fun unexpect(dial: String) = synchronized(memoLock) { memo.unexpect(dial) }
        }
    }
    private val reconcilePending = AtomicBoolean(false)
    @Volatile private var active = false
    @Volatile private var closed = false
    private var cancelTimer: (() -> Unit)? = null // queue-confined
    private var firedFor: org.dringg.app.core.domain.Timestamp? = null // queue-confined
    /** Exit confirmed: gateway results and timers are held (nothing is dialled) until the exit happens or is refused. */
    @Volatile private var exitHold = false
    private val heldWork = ArrayList<() -> Unit>() // queue-confined
    private var exitDone: (() -> Unit)? = null // queue-confined
    private var exitSeq = 0L // queue-confined
    private var exitListing = false // queue-confined
    /** The devices fetched by the Move sheet, by hosted account, with the time of the fetch. */
    @Volatile private var peersCache: Map<String, Pair<List<HandoffPeer>, org.dringg.app.core.domain.Timestamp>> = emptyMap()
    private val unsubscribe: () -> Unit = store.observe(Subscriber { _, _ -> if (active) scheduleReconcile() })

    override fun toString(): String = "HandoffCoordinator{$REDACTED}"

    private fun queue(block: () -> Unit) {
        if (!closed) submit { if (!closed) block() }
    }

    /** Model work driven by the gateway or the clock: held while an exit is pending (it could dial the slot). */
    private fun gated(block: () -> Unit) = queue { if (exitHold) heldWork += block else block() }

    private fun scheduleReconcile() {
        if (reconcilePending.compareAndSet(false, true)) gated {
            reconcilePending.set(false)
            after(model.reconcile(store))
        }
    }

    /**
     * This device holds a call through a handoff: a source handoff that is not final (the call is parked at the provider,
     * or being retrieved) or a target that is claiming or connecting. The app is then not idle.
     */
    val holdsCall: Boolean get() = _snapshot.value.let { h ->
        h.source?.phase?.isFinal == false || h.incoming.any { it.phase == HandoffTargetPhase.Claiming || it.phase == HandoffTargetPhase.Connecting }
    }

    /** The saved account of a live source handoff: its incoming calls (the provider's park ring-back) stay answerable. */
    fun liveSourceProfile(): Uuid? = _snapshot.value.source?.takeIf { !it.phase.isFinal }?.profile

    // ---- inputs and availability (pure reads, any thread) ----

    private val _inputs = MutableStateFlow(HandoffInputs())
    /**
     * The handoff inputs as the screens observe them: republished when the gateway's devices (peers, online states,
     * links, enrolment) or the parking settings change, so the Move control and the open sheet follow them at once.
     */
    val inputsFlow: StateFlow<HandoffInputs> = _inputs.asStateFlow()

    /** Re-reads the inputs (the gateway client after a peers fetch or a sync, the settings after a save). Any thread. */
    fun refreshInputs() { _inputs.value = inputs() }

    fun inputs(st: AppState = store.state): HandoffInputs {
        val park = st.profiles.associate { it.id to prefs.park(it.id) }
        val v = gateway?.view() ?: return HandoffInputs(park = park, supported = false)
        val cache = peersCache
        return HandoffInputs(v.enrolled, v.installationId, cache.mapValues { it.value.first }, v.links, park, v.supported,
            cache.mapValues { it.value.second })
    }

    /** When the devices of `call`'s account were last fetched (null: never). */
    fun peersFetchedAt(call: CallId, inputs: HandoffInputs = inputs()): org.dringg.app.core.domain.Timestamp? {
        val st = store.state
        val profile = st.calls[call]?.account?.let { a -> st.profiles.firstOrNull { it.engineId == a } } ?: return null
        return inputs.links[profile.id]?.let { inputs.peersAt[it] }
    }

    /**
     * Fetches the devices of `call`'s account (the open Move sheet; the gateway client spaces it 5 s per account).
     * `done(true)` when they were fetched; the inputs flow then carries them with their time.
     */
    fun fetchPeers(call: CallId, done: (Boolean) -> Unit = {}) {
        val st = store.state
        val gw = gateway
        val profile = st.calls[call]?.account?.let { a -> st.profiles.firstOrNull { it.engineId == a } }
        val hosted = profile?.let { gateway?.view()?.links?.get(it.id) }
        if (gw == null || hosted == null) { done(false); return }
        gw.peers(hosted) { list ->
            if (list != null) peersCache = peersCache + (hosted to (list to store.clock.now()))
            refreshInputs()
            done(list != null)
        }
    }

    /** Whether `call` can be moved now and to which devices (also refused while this device moves another call). */
    fun availability(st: AppState, call: CallId, inputs: HandoffInputs = inputs(st)): HandoffAvailability {
        val a = handoffAvailability(st, call, inputs)
        val src = _snapshot.value.source
        return if (a.available && src != null && !src.phase.isFinal) a.copy(available = false, reason = HandoffRefusal.Busy) else a
    }

    // ---- intents (results arrive on the queue's thread) ----

    fun begin(call: CallId, targets: List<String>, done: (HandoffOutcome) -> Unit = {}) = op(done) {
        val party = synchronized(memoLock) { memo.partyOf(call) }
        model.begin(store, call, targets, inputs(store.state), party).also { if (it.isOk) log("handoff: call ${call.raw} parking") }
    }

    fun cancel(done: (HandoffOutcome) -> Unit = {}) = op(done) { model.cancel() }

    fun accept(handoffId: String, done: (HandoffOutcome) -> Unit = {}) = op(done) { model.accept(store, handoffId, inputs(store.state)) }

    fun decline(handoffId: String, done: (HandoffOutcome) -> Unit = {}) = op(done) { model.decline(handoffId) }

    /** Every intent is answered: run on the queue, or refused at once when the coordinator or the queue is closed. */
    private fun op(done: (HandoffOutcome) -> Unit, block: () -> HandoffOutcome) {
        val refused = HandoffOutcome.refused(HandoffRefusal.Unsupported)
        if (closed || !submit { if (closed) done(refused) else { val out = block(); after(out.requests); done(out) } }) done(refused)
    }

    /** A gateway listing (the gateway worker): applied on the queue. */
    fun observe(o: HandoffObservation) = gated { after(observeNow(o.handoffs)) }

    private fun observeNow(list: List<HandoffRecord>): List<HandoffRequest> {
        val v = gateway?.view()
        val links = v?.links.orEmpty()
        val resolve: (String) -> Uuid? = { hosted -> links.entries.firstOrNull { it.value == hosted }?.key }
        return model.observe(store, list, v?.installationId.orEmpty(), resolve)
    }

    /**
     * The user CONFIRMED Exit while this device is the source of a live handoff: the offer is withdrawn where the gateway
     * may still take it (offered, claimed; an offer still in flight is withdrawn once its id is known) and nothing is
     * dialled meanwhile (gateway results and timers are held). `done` runs once the cancel was answered, or at once when
     * there is nothing to withdraw. The coordinator is NOT closed here: the app's exit closes it; if the exit is refused,
     * [exitRefused] resumes everything (the held results apply, the fallback retrieve happens).
     */
    fun prepareExit(done: () -> Unit) {
        val ran = !closed && submit {
            if (closed) { done(); return@submit }
            exitHold = true
            exitDone = done
            tryExitCancel()
        }
        if (!ran) done()
    }

    private fun tryExitCancel() {
        val done = exitDone ?: return
        if (exitSeq != 0L) return
        val reqs = model.cancelForExit()
        if (reqs.isNotEmpty()) {
            exitSeq = reqs.first().seq
            reqs.forEach(::send)
            return
        }
        val hosted = model.exitRecoveringHosted
        val gw = gateway
        if (hosted != null && gw != null && !exitListing) {
            // A lost offer reply is being recovered: read the listing and withdraw a live offer of ours before leaving.
            exitListing = true
            gw.list { list -> queue {
                val live = list?.firstOrNull { it.role == HandoffRole.Source && it.accountId == hosted &&
                    (it.state == HandoffState.Offered || it.state == HandoffState.Claimed) }
                if (live == null) finishExit() else gw.act(HandoffAction.Cancel, live.id) { queue { finishExit() } }
            } }
            return
        }
        if (model.exitMustWait) return // the offer's reply (let through) brings the id, or starts the recovery
        finishExit()
    }

    private fun finishExit() {
        val d = exitDone ?: return
        exitDone = null
        d()
    }

    /** The exit did not happen (refused by the app): the handoff continues normally. */
    fun exitRefused() = queue {
        exitHold = false
        exitDone = null
        exitSeq = 0
        exitListing = false
        val work = heldWork.toList()
        heldWork.clear()
        work.forEach { it() }
        after(model.reconcile(store))
    }

    /** Stops for good (manual exit): nothing more runs. */
    fun close() {
        if (closed) return
        closed = true
        unsubscribe()
        submit { cancelTimer?.invoke(); cancelTimer = null; heldWork.clear(); exitDone?.invoke(); exitDone = null }
    }

    // ---- glue ----

    private fun send(r: HandoffRequest) {
        val seq = r.seq
        val what = r.action?.path ?: "offer"
        var id = r.handoffId
        val reply: (HandoffReply) -> Unit = { rep ->
            log("handoff: $what ${if (r.isOffer) rep.handoffId else id}: ${rep.status}")
            queue {
                val apply = { after(model.result(store, HandoffResult(seq, rep))) }
                // While an exit is pending only an offer that was accepted or lost applies (it brings the id to withdraw, or
                // starts the recovery that Exit reads; it dials nothing).
                if (!exitHold || r.isOffer && (rep.status == HandoffStatus.Ok || rep.status == HandoffStatus.Unreachable)) apply() else {
                    heldWork += apply
                    if (seq == exitSeq) { exitSeq = 0; val d = exitDone; exitDone = null; d?.invoke() }
                }
            }
        }
        val gw = gateway
        if (r.listing) {
            // A recovery (lost offer reply) or a refresh (a cancel answered 409): the listing is applied either way.
            val done: (List<HandoffRecord>?) -> Unit = { list -> gated { after(model.listed(store, seq, list) + (list?.let(::observeNow) ?: emptyList())) } }
            if (gw == null) done(null) else gw.list(done)
            return
        }
        if (gw == null) { reply(HandoffReply(HandoffStatus.Unreachable)); return }
        if (r.isOffer) {
            val started = { val at = store.clock.now(); queue { model.offerStarted(seq, at) } }
            gw.offer(r.offer(), started) { rep -> id = rep.handoffId; reply(rep) }
        } else gw.act(r.action!!, r.handoffId, reply)
    }

    /** Runs the model's gateway requests, publishes its snapshot, tidies the parked call and re-arms the timer (queue). */
    private fun after(reqs: List<HandoffRequest>) {
        for (r in reqs) send(r)
        val cur = model.snapshot()
        val old = _snapshot.value
        if (cur != old) {
            logChange(old, cur)
            _snapshot.value = cur
        }
        active = cur.source != null || cur.incoming.isNotEmpty()
        // Learn the parties now (not only when a screen draws): the handoff leaves the snapshot before its call ends.
        synchronized(memoLock) { memo.apply(store.state, cur) }
        tidyParkedCall(cur.source)
        if (exitHold) tryExitCancel()
        cancelTimer?.invoke()
        cancelTimer = null
        val d = model.nextDeadline()
        val now = store.clock.now()
        // Never re-arm on a deadline already past that has already fired without progress (no busy loop).
        if (d != null && !closed && !(d <= now && d == firedFor && cur == old)) {
            val wait = (d.millis - now.millis).coerceAtLeast(0) + 10
            cancelTimer = timer.schedule(wait) { gated { firedFor = d; after(model.reconcile(store)) } }
        }
    }

    /**
     * The parked call is not a transfer to the user: once the core ended it (parked), its card goes (the status banner
     * replaces it); a park that failed leaves the call with no "transfer failed" line (the banner says so).
     */
    private fun tidyParkedCall(src: SourceHandoff?) {
        src ?: return
        val c = store.state.calls[src.call] ?: return
        if (c.isEnded && src.phase != HandoffSourcePhase.Parking && src.failure != HandoffFailure.CallEnded) {
            store.dismissCall(src.call)
        } else if (src.failure == HandoffFailure.Transfer && c.transfer?.phase == TransferPhase.Failed && c.transfer?.messageDismissed == false) {
            store.dismissTransferMessage(src.call)
        }
    }

    private fun logChange(old: HandoffSnapshot, cur: HandoffSnapshot) {
        val s = cur.source
        val o = old.source
        if (s != null && (o == null || o.phase != s.phase || o.handoffId != s.handoffId)) {
            log("handoff: source call ${s.call.raw} phase ${s.phase} id ${s.handoffId} retrieve ${s.retrieve} failure ${s.failure}")
        }
        for (t in cur.incoming) {
            val before = old.incoming.firstOrNull { it.id == t.id }?.phase
            if (before != t.phase) log("handoff: incoming ${t.id} phase ${t.phase} lost ${t.lost}")
        }
    }

    // ---- the one party override (retrieve, takeover and pickup calls) ----

    /**
     * `st` as the screens show it: the retrieve, takeover and pickup calls with their real party instead of the dialled
     * slot or code, and the call being parked without its transfer progress. Engine decisions keep reading the raw state.
     */
    fun display(st: AppState): AppState {
        val h = _snapshot.value
        var out = synchronized(memoLock) { memo.apply(st, h) }
        val src = h.source
        if (src != null && src.phase == HandoffSourcePhase.Parking) {
            out.calls[src.call]?.takeIf { it.transfer != null }?.let { c ->
                out = out.copy(calls = out.calls + (src.call to c.copy(transfer = null)))
            }
        }
        return out
    }

    /** The party the screens show for `call` (its remembered override), null when none. */
    fun partyOf(call: CallId): String? = synchronized(memoLock) { memo.partyOf(call) }

    // ---- directed call pickup ----

    /** The pickup codes of the saved accounts. */
    fun pickupCodes(st: AppState = store.state): Map<Uuid, String> =
        st.profiles.associate { it.id to prefs.pickupCode(it.id) }.filterValues { it.isNotEmpty() }

    /**
     * Picks up the call ringing for a contact: the conditions are checked again on the queue at press time, the party is
     * announced before the call is placed (it can appear in the state first) and bound to its id. `done` gets the new call
     * or the reason (null when a condition no longer holds).
     */
    fun pickUp(name: String, address: String, subscription: AccountId?, presence: ContactAvailability,
        done: (IntentResult<CallId>?) -> Unit = {}) {
        // Always answered: refused at once when closed.
        if (closed || !submit { if (closed) done(null) else pickUpNow(name, address, subscription, presence, done) }) done(null)
    }

    private fun pickUpNow(name: String, address: String, subscription: AccountId?, presence: ContactAvailability,
        done: (IntentResult<CallId>?) -> Unit) {
        val st = store.state
        val action = PickupPresentation.action(st, pickupCodes(st), subscription, presence, address)
        val account = st.profiles.firstOrNull { it.id == action.account }?.engineId
        if (!action.shown || account == null) { done(null); return }
        val party = PickupPresentation.party(name, action.extension)
        synchronized(memoLock) { memo.expect(action.dial, party) }
        val r = store.placeCallOn(account, action.dial)
        synchronized(memoLock) {
            when (r) {
                is IntentResult.Ok -> memo.bind(r.value, action.dial, party)
                is IntentResult.Err -> memo.unexpect(action.dial)
            }
        }
        done(r)
    }
}
