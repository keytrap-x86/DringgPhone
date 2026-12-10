package org.dringg.app.core.intents

import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.CallState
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
    private var pendingPathChange = false
    private var pendingPathChangeMask = 0
    /** Number of `handleNetworkChange` requests made so far (tests, diagnostics). */
    @Volatile var triggerCount: Int = 0
        private set
    /** Numeric diagnostics for the last actual recovery: 0 none, 1 wake, 2 observed path change. */
    @Volatile var lastTriggerCause: Int = 0
        private set
    /** Changed path fields: connectivity=1, primary=2, interface names=4, IPv4=8, IPv6=16, DNS=32. No names or addresses. */
    @Volatile var lastPathChangeMask: Int = 0
        private set

    /** The latest snapshot (Diagnostics). */
    val lastSnapshot: NetworkPathSnapshot? get() = synchronized(lock) { last }

    fun start() = synchronized(lock) { started = true }
    fun stop() = synchronized(lock) {
        started = false; pending = null; pendingPathChange = false; pendingPathChangeMask = 0
    }

    /** When the caller should poll next (null = nothing pending). */
    val nextDeadline: Timestamp? get() = synchronized(lock) { pending }

    /** A path report from the OS. `dnsChanged` triggers recovery on a satisfied network even if the path snapshot is unchanged. */
    fun receivePath(store: Store, snapshot: NetworkPathSnapshot, now: Timestamp, dnsChanged: Boolean = false) {
        val previous: NetworkPathSnapshot?
        synchronized(lock) {
            if (!started) return
            previous = last
            last = snapshot
        }
        store.setNetwork(snapshot.status)
        val dnsTrigger = dnsChanged && snapshot.satisfied
        if (previous == null) {
            if (dnsTrigger) request(now, pathChange = true, pathMask = 32)
            return // baseline
        }
        if (PathChangePolicy.shouldTrigger(previous, snapshot) || dnsTrigger) {
            val mask = (if (previous.satisfied != snapshot.satisfied) 1 else 0) or
                (if (previous.primary != snapshot.primary) 2 else 0) or
                (if (previous.interfaceNames != snapshot.interfaceNames) 4 else 0) or
                (if (previous.supportsIpv4 != snapshot.supportsIpv4) 8 else 0) or
                (if (previous.supportsIpv6 != snapshot.supportsIpv6) 16 else 0) or
                (if (dnsTrigger) 32 else 0)
            request(now, pathChange = true, pathMask = mask)
        }
    }

    /** The device woke up / the app returned to the foreground. */
    fun receiveWake(now: Timestamp) = synchronized(lock) { if (started) request(now) }

    private fun request(now: Timestamp, pathChange: Boolean = false, pathMask: Int = 0) = synchronized(lock) {
        if (pending == null) pending = now.plusSecs(coalesceSecs)
        pendingPathChange = pendingPathChange || pathChange
        pendingPathChangeMask = pendingPathChangeMask or pathMask
    }

    /** true when the window ended and the engine must be told now (counted). Skipped when the path is unsatisfied. */
    fun poll(now: Timestamp, allowWakeRecovery: Boolean = true): Boolean = synchronized(lock) {
        val deadline = pending ?: return false
        if (now < deadline) return false
        pending = null
        val pathChanged = pendingPathChange
        val pathMask = pendingPathChangeMask
        pendingPathChange = false
        pendingPathChangeMask = 0
        if (last?.satisfied == false) return false
        if (!pathChanged && !allowWakeRecovery) return false
        lastTriggerCause = if (pathChanged) 2 else 1
        lastPathChangeMask = pathMask
        triggerCount++
        true
    }

    /** [poll] + the engine call (best effort: the result is not shown). */
    fun pollAndRun(store: Store, now: Timestamp): Boolean {
        // Opening the incoming-call UI must not reset its transport. Check at the end of the coalescing window:
        // an INVITE can arrive after the foreground wake was queued. Actual network changes still recover.
        val hasSetupCall = store.state.liveCalls.any { it.state != CallState.Active }
        if (!poll(now, allowWakeRecovery = !hasSetupCall)) return false
        store.handleNetworkChange()
        return true
    }
}
