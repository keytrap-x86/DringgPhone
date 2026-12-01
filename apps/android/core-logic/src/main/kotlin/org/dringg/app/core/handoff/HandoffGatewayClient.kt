package org.dringg.app.core.handoff

import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.launch

/** The outcome of a listing or peers fetch: the value, or why there is none. */
class HandoffFetch<out T>(
    val value: T?,
    /** 404 on the path: the gateway has no handoff endpoints. */
    val unsupported: Boolean = false,
    /** 429 with Retry-After (milliseconds). */
    val retryAfterMillis: Long? = null,
) {
    override fun toString(): String = "HandoffFetch{${value != null} unsupported:$unsupported retryAfter:$retryAfterMillis}"

    companion object {
        fun <T> of(value: T) = HandoffFetch(value)
        fun <T> failed() = HandoffFetch<T>(null)
    }
}

/**
 * The HTTP side of the handoff endpoints, bound to the current installation session by the app (HostedGatewayHttpClient
 * does the exchange and the strict parsing through [HandoffWire]). Every call blocks.
 */
interface HandoffEndpoints {
    fun peers(accountId: String): HandoffFetch<List<HandoffPeer>>
    fun list(): HandoffFetch<List<HandoffRecord>>
    fun offer(offer: HandoffOffer): HandoffReply
    fun act(action: HandoffAction, handoffId: String): HandoffReply
}

/** The handoff listing of this device, delivered after every successful /v1/handoff/list. */
class HandoffObservation(
    /** The handoff revision the listing was fetched for. */
    val revision: Long,
    /** The handoffs this device is the source or a target of. Their caller fields are personal data. */
    val handoffs: List<HandoffRecord>,
) {
    override fun toString(): String = "HandoffObservation{$revision ${handoffs.size} handoffs}"
}

/**
 * The client side of the call handoff, under the gateway's handoff contract:
 * - capability: only a sync answer carrying `handoff_revision` (the client asks with `X-Dringg-Realtime-Handoff: 1`)
 *   enables the feature; without it, or with no linked account, NO /v1/handoff request is made;
 * - the listing is fetched once when support is first seen, then only when `handoff_revision` changes (never on the
 *   global revision);
 * - the peers are never fetched in the background: only on demand ([fetchPeers], the Move sheet);
 * - a failed listing or peers fetch backs off 2, 4, 8 … 60 s whatever the revisions do and honours Retry-After on 429;
 *   only a 404 on /v1/handoff/list means unsupported (no listing or device fetch for 15 minutes); a 404 on /peers is an
 *   ordinary failure (not a member of that account yet) and a 404 on an action means "unknown handoff";
 * - a budget of [BUDGET_PER_MINUTE] handoff requests per sliding minute: refreshes (listing, peers) may use
 *   [REFRESH_BUDGET_PER_MINUTE] of it and starting requests (offer, claim) the rest; finishing actions (cancel, complete,
 *   release, decline) are counted but never refused or delayed, so a move always ends cleanly.
 *
 * Actions (offer, claim, complete, release, decline, cancel) run in order on `dispatcher`; refreshes on
 * `refreshDispatcher`, so a claim never waits behind a slow listing. Callers only enqueue; results are delivered on those
 * workers and their receivers must only enqueue. After [stop], every request is answered at once (Unreachable / failed).
 * Nothing here logs.
 */
class HandoffGatewayClient(
    private val endpoints: HandoffEndpoints,
    scope: CoroutineScope,
    dispatcher: CoroutineDispatcher,
    /** Monotonic milliseconds (the realtime clock). */
    private val clockMillis: () -> Long,
    private val onListing: (HandoffObservation) -> Unit,
    /** The capability may have changed: the screens re-read it. Must only enqueue or publish. */
    private val onSupportChanged: () -> Unit = {},
    refreshDispatcher: CoroutineDispatcher = dispatcher,
) {
    /** Answered exactly once: run by the worker, or answered Unreachable by [stop], whichever comes first. */
    private class Request(private val body: () -> Unit, private val fail: () -> Unit) {
        private val taken = java.util.concurrent.atomic.AtomicBoolean(false)
        fun run() { if (taken.compareAndSet(false, true)) body() }
        fun unreachable() { if (taken.compareAndSet(false, true)) fail() }
    }
    private val pending = java.util.concurrent.ConcurrentLinkedQueue<Request>()

    private val lock = Any()
    // all guarded by lock
    private var revision: Long? = null
    private var accounts: List<String> = emptyList()
    private var listed: Long? = null
    private var listing = false
    private var failures = 0
    private var retryAt = Long.MIN_VALUE
    private var unsupportedUntil = Long.MIN_VALUE
    private val sent = ArrayDeque<Long>()
    private val refreshSent = ArrayDeque<Long>()
    private val peersAsked = HashMap<String, Long>()
    @Volatile private var stopping = false
    // A job handed to the worker as it is cancelled (stop) is still answered: never left waiting.
    private val jobs = Channel<Request>(QUEUE_SIZE, onUndeliveredElement = { it.unreachable() })
    private val refreshes = Channel<() -> Unit>(Channel.UNLIMITED)
    private val worker: kotlinx.coroutines.Job
    private val refresher: kotlinx.coroutines.Job

    init {
        worker = scope.launch(dispatcher) {
            try { for (j in jobs) { pending.remove(j); if (stopping) j.unreachable() else j.run() } } finally { drain() }
        }
        refresher = scope.launch(refreshDispatcher) { for (r in refreshes) r() }
    }

    private fun drain() {
        while (true) (jobs.tryReceive().getOrNull() ?: return).unreachable()
    }

    /** The handoff endpoints may be used now (the last sync carried handoff_revision, a 404 is not being honoured). */
    val supported: Boolean get() = synchronized(lock) { supportedLocked(clockMillis()) }

    private fun supportedLocked(now: Long) = !stopping && revision != null && accounts.isNotEmpty() && now >= unsupportedUntil

    /**
     * Takes one budget unit: every request counts in the total of [BUDGET_PER_MINUTE] per sliding minute; refreshes are
     * also held to [REFRESH_BUDGET_PER_MINUTE], so the rest stays for the actions of a move. Under lock.
     */
    private fun spend(now: Long, refresh: Boolean): Boolean {
        while (sent.isNotEmpty() && now - sent.first() >= 60_000) sent.removeFirst()
        while (refreshSent.isNotEmpty() && now - refreshSent.first() >= 60_000) refreshSent.removeFirst()
        if (sent.size >= BUDGET_PER_MINUTE || refresh && refreshSent.size >= REFRESH_BUDGET_PER_MINUTE) return false
        sent.addLast(now)
        if (refresh) refreshSent.addLast(now)
        return true
    }

    /**
     * Records an accepted sync: its `handoff_revision` (null: the gateway does not support handoff) and the hosted
     * accounts linked here. Asks for a listing when support is first seen or the handoff revision changed, within the
     * backoff and the budget. Never blocks.
     */
    fun observe(handoffRevision: Long?, hostedAccounts: Collection<String>, @Suppress("UNUSED_PARAMETER") startedMillis: Long = 0) {
        val now = clockMillis()
        var changed: Boolean
        val fetch = synchronized(lock) {
            val before = supportedLocked(now)
            revision = handoffRevision
            accounts = hostedAccounts.distinct()
            changed = before != supportedLocked(now)
            val rev = revision
            if (!supportedLocked(now) || rev == null || listing || rev == listed || now < retryAt || !spend(now, true)) null
            else { listing = true; rev }
        }
        if (changed) onSupportChanged()
        if (fetch != null) refreshes.trySend { list(fetch) }
    }

    private fun failed(r: HandoffFetch<*>, now: Long) {
        // under lock
        if (r.unsupported) { unsupportedUntil = now + UNSUPPORTED_MS; failures = 0; return }
        failures++
        val backoff = minOf(BACKOFF_MAX_MS, BACKOFF_FIRST_MS shl minOf(failures - 1, 10))
        retryAt = now + maxOf(backoff, r.retryAfterMillis ?: 0)
    }

    private fun list(rev: Long) {
        val r = if (stopping) HandoffFetch.failed() else runCatching { endpoints.list() }.getOrElse { HandoffFetch.failed() }
        val now = clockMillis()
        var latched = false
        synchronized(lock) {
            listing = false
            if (r.value != null) { listed = rev; failures = 0; retryAt = Long.MIN_VALUE }
            else if (!stopping) { failed(r, now); latched = r.unsupported }
        }
        if (r.value != null && !stopping) onListing(HandoffObservation(rev, r.value))
        if (latched) onSupportChanged()
    }

    /**
     * Fetches the other devices of one hosted account (the Move sheet), at most every [PEERS_MIN_INTERVAL_MS] per account,
     * within the backoff and the budget; `done` gets null when nothing was fetched (refused or failed).
     */
    fun fetchPeers(accountId: String, done: (List<HandoffPeer>?) -> Unit) {
        val now = clockMillis()
        val ok = synchronized(lock) {
            val last = peersAsked[accountId]
            if (!supportedLocked(now) || accountId !in accounts || now < retryAt ||
                (last != null && now - last < PEERS_MIN_INTERVAL_MS) || !spend(now, true)) false
            else { peersAsked[accountId] = now; true }
        }
        if (!ok) { done(null); return }
        val sentOk = refreshes.trySend {
            val fetched = if (stopping) HandoffFetch.failed() else runCatching { endpoints.peers(accountId) }.getOrElse { HandoffFetch.failed() }
            // A 404 on /peers is an ordinary answer (not a member of that account yet): ordinary backoff, no 15-minute pause.
            val r = if (fetched.unsupported) HandoffFetch<List<HandoffPeer>>(null) else fetched
            var latched = false
            synchronized(lock) {
                if (r.value == null && !stopping) { failed(r, clockMillis()); latched = r.unsupported }
                else if (r.value != null) { failures = 0; retryAt = Long.MIN_VALUE }
            }
            done(r.value)
            if (latched) onSupportChanged()
        }.isSuccess
        if (!sentOk) done(null)
    }

    /**
     * Posts an offer; `started` runs when its exchange actually starts (it may wait in the queue), `done` with the reply,
     * both on the action worker (or `done` at once when refused) and must only enqueue.
     */
    fun offer(offer: HandoffOffer, started: () -> Unit = {}, done: (HandoffReply) -> Unit) {
        if (offer.targets.isEmpty() || offer.targets.size > HandoffWire.MAX_TARGETS || !validHandoffSlot(offer.slot)) {
            done(HandoffReply(HandoffStatus.Rejected))
            return
        }
        enqueue(reply(gated = true, { started(); endpoints.offer(offer) }, done))
    }

    /** Posts claim, complete, release, decline or cancel. Same delivery rules as [offer]. */
    fun act(action: HandoffAction, handoffId: String, done: (HandoffReply) -> Unit) {
        if (!HandoffWire.validActRequest(handoffId)) {
            done(HandoffReply(HandoffStatus.Rejected))
            return
        }
        // Only a claim starts something; finishing actions (cancel, complete, release, decline) are never refused by the budget.
        enqueue(reply(gated = action == HandoffAction.Claim, { endpoints.act(action, handoffId) }, done))
    }

    /** Fetches the listing once on the action lane (after a lost offer reply); `done` gets null on any failure. */
    fun fetchList(done: (List<HandoffRecord>?) -> Unit) {
        enqueue(Request({
            val r = if (stopping || !spend(true)) HandoffFetch.failed() else runCatching { endpoints.list() }.getOrElse { HandoffFetch.failed() }
            done(r.value)
        }, { done(null) }))
    }

    private fun spend(refresh: Boolean): Boolean = synchronized(lock) { spend(clockMillis(), refresh) }

    /** Counts a finishing action in the budget without ever refusing it. */
    private fun count() = synchronized(lock) { sent.addLast(clockMillis()) }

    private fun reply(gated: Boolean, run: () -> HandoffReply, done: (HandoffReply) -> Unit) = Request(
        {
            val allowed = if (gated) spend(false) else { count(); true }
            done(if (!allowed) HandoffReply(HandoffStatus.Unreachable) else runCatching(run).getOrElse { HandoffReply(HandoffStatus.Unreachable) })
        },
        { done(HandoffReply(HandoffStatus.Unreachable)) },
    )

    private fun enqueue(j: Request) {
        pending.add(j)
        if (stopping || jobs.trySend(j).isFailure) { pending.remove(j); j.unreachable(); return }
        // A stop between the check and the send: the job is answered now, never left waiting.
        if (stopping) drain()
    }

    /** Stops for good: queued and later requests are answered at once and nothing more is sent. */
    fun stop() {
        stopping = true
        jobs.close()
        refreshes.close()
        worker.cancel()
        refresher.cancel()
        drain()
        // Also a job already handed to the (now cancelled) worker: answered here, synchronously.
        while (true) (pending.poll() ?: break).unreachable()
    }

    /** Requests counted in the last minute (tests, diagnostics). */
    fun requestsInLastMinute(): Int = synchronized(lock) { val now = clockMillis(); sent.count { now - it < 60_000 } }

    companion object {
        const val QUEUE_SIZE = 16
        const val BACKOFF_FIRST_MS = 2_000L
        const val BACKOFF_MAX_MS = 60_000L
        /** A 404 on a handoff path: no handoff request for this long. */
        const val UNSUPPORTED_MS = 15 * 60_000L
        /** The open Move sheet refreshes one account's devices at most this often. */
        const val PEERS_MIN_INTERVAL_MS = 5_000L
        /**
         * Every handoff request counts; starting requests (offer, claim) stop at the total, refreshes at
         * [REFRESH_BUDGET_PER_MINUTE]; finishing actions (cancel, complete, release, decline) are counted, never refused.
         */
        const val BUDGET_PER_MINUTE = 30
        const val REFRESH_BUDGET_PER_MINUTE = 20
        /** Bounds one handoff request (a claim and its one retry fit the gateway's claim window). */
        const val REQUEST_TIMEOUT_MS = HandoffTiming.REQUEST_TIMEOUT_MS
    }
}
