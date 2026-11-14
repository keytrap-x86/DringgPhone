package org.dringg.app.core.intents

import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.platform.NetworkPathSnapshot

/**
 * Turns path updates and wake notifications into `Store.handleNetworkChange` calls and keeps the store's network status
 * current (port of intents/network.rs, NetworkPath.swift and NetworkMonitor.swift). Pure decision logic with injected
 * time: the caller feeds events and polls [poll] at [nextDeadline]; nothing here sleeps.
 *
 * - The first path report only sets the baseline (and the online/offline state); it never triggers.
 * - Later reports trigger when [PathChangePolicy] says so. Triggers (path changes and wakes) are coalesced: the first one
 *   opens a window of `coalesceSecs` (about 1 s) and one call is made when it ends. The core debounces again (500 ms).
 * - A call is skipped when the path is unsatisfied at the end of the window; the return of connectivity triggers.
 */
object PathChangePolicy {
    /**
     * True when the usable path changed in a way that can leave the SIP sockets dead: unsatisfied -> satisfied
     * (connectivity returned); while satisfied: another primary interface type, another set of available interface
     * names, or a different IPv4/IPv6 support. Becoming unsatisfied does not trigger (the return does), and an update
     * identical in these respects does not either.
     */
    fun shouldTrigger(old: NetworkPathSnapshot, new: NetworkPathSnapshot): Boolean {
        if (!new.satisfied) return false
        if (!old.satisfied) return true
        return old.primary != new.primary || old.interfaceNames != new.interfaceNames ||
            old.supportsIpv4 != new.supportsIpv4 || old.supportsIpv6 != new.supportsIpv6
    }
}

class NetworkCoordinator(private val coalesceSecs: Double) {
    private val lock = Any()
    private var started = false
    private var last: NetworkPathSnapshot? = null
    /** End of the open coalescing window. */
    private var pending: Timestamp? = null
    /** Number of `handleNetworkChange` requests made so far (tests, diagnostics). */
    var triggerCount: Int = 0
        private set

    /** The latest snapshot (Diagnostics). */
    val lastSnapshot: NetworkPathSnapshot? get() = synchronized(lock) { last }

    fun start() = synchronized(lock) { started = true }
    fun stop() = synchronized(lock) { started = false; pending = null }

    /** When the caller should poll next (null = nothing pending). */
    val nextDeadline: Timestamp? get() = synchronized(lock) { pending }

    /** A path report from the OS. */
    fun receivePath(store: Store, snapshot: NetworkPathSnapshot, now: Timestamp) {
        val previous: NetworkPathSnapshot?
        synchronized(lock) {
            if (!started) return
            previous = last
            last = snapshot
        }
        store.setNetwork(snapshot.status)
        if (previous == null) return // baseline
        if (PathChangePolicy.shouldTrigger(previous, snapshot)) request(now)
    }

    /** The device woke up / the app returned to the foreground. */
    fun receiveWake(now: Timestamp) = synchronized(lock) { if (started) request(now) }

    private fun request(now: Timestamp) = synchronized(lock) {
        if (pending == null) pending = now.plusSecs(coalesceSecs)
    }

    /** true when the window ended and the engine must be told now (counted). Skipped when the path is unsatisfied. */
    fun poll(now: Timestamp): Boolean = synchronized(lock) {
        val deadline = pending ?: return false
        if (now < deadline) return false
        pending = null
        if (last?.satisfied == false) return false
        triggerCount++
        true
    }

    /** [poll] + the engine call (best effort: the result is not shown). */
    fun pollAndRun(store: Store, now: Timestamp): Boolean {
        if (!poll(now)) return false
        store.handleNetworkChange()
        return true
    }
}
