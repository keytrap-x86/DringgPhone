package org.dringg.phone.telecom

import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.state.AppState

/** Stops late INVITEs from ringing after Offline, before they reach any UI or notification subscriber. */
internal class IncomingAvailabilityGuard(
    private val state: () -> AppState,
    /** Memory-only desired state; must never wait on storage or the gateway on the native event thread. */
    private val hostedEnabled: (Uuid) -> Boolean?,
    /** Schedules a real native rejection off the event thread. */
    private val reject: (CallId) -> Unit,
    private val masterAllows: (Uuid) -> Boolean = { true },
    /** Explicit 486/480 only. With no such adapter, withhold UI without issuing a global decline. */
    private val rejectBranch: (CallId) -> Unit = {},
) {
    private val rejected = LinkedHashSet<CallId>()

    @Synchronized
    fun shouldProject(event: Event): Boolean {
        val call = when (event) {
            is Event.CallStateChanged -> event.call
            is Event.CallMedia -> event.call
            else -> return true
        }
        // Let ENDED retire a media-only Idle placeholder, without ever presenting Incoming or a missed-call alert.
        if (call in rejected) return event is Event.CallStateChanged && event.state == CallState.Ended
        if (event !is Event.CallStateChanged || event.state != CallState.Incoming ||
            event.direction != CallDirection.Incoming) return true
        val snapshot = state()
        // An already presented or connected call survives availability changes. A media-only Idle placeholder does not.
        val existing = snapshot.calls[call]
        if (existing != null && existing.state != CallState.Idle) return true
        val profile = snapshot.profiles.firstOrNull { it.engineId == event.account }
        val offline = snapshot.wasAccountRemoved(event.account) ||
            profile?.let { !it.settings.enabled || hostedEnabled(it.id) == false } == true
        val anotherMaster = profile?.let { !masterAllows(it.id) } == true
        if (!offline && !anotherMaster) return true
        rejected += call
        // Native ids are monotonic; retaining recent rejected ids also filters terminal/duplicate callbacks.
        if (rejected.size > 128) rejected.remove(rejected.first())
        if (offline) reject(call) else rejectBranch(call)
        return false
    }
}
