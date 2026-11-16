package org.dringg.app.core.contacts

import org.dringg.app.core.domain.*
import org.dringg.app.core.intents.Store
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.EngineStatus
import org.dringg.app.core.platform.NetworkStatus

/** Transient subscriptions only. Run reconciliation and events on the same serial intent queue. */
class ContactsPresence {
    private data class Target(val contact: Uuid, val account: AccountId, val address: String)
    private data class Watch(val target: Target, val subscription: PresenceId, var state: ContactAvailability = ContactAvailability.Unknown)
    private val watches = linkedMapOf<Uuid, Watch>()
    private val attempted = mutableSetOf<Target>()

    fun reconcile(store: Store, rows: List<Contact>, selected: Uuid?, active: Boolean) {
        val account = if (active) selectedAccount(store.state, selected) else null
        val targets = if (account == null) emptyMap() else rows.take(LIMIT).associate { it.id to Target(it.id, account, it.address) }
        val removed = watches.filter { (id, watch) -> targets[id] != watch.target }.keys.toList()
        for (id in removed) watches.remove(id)?.let { store.unsubscribePresence(it.subscription) }
        attempted.retainAll(targets.values.toSet())
        for ((id, target) in targets) {
            if (id in watches || !attempted.add(target)) continue
            val subscription = store.subscribePresence(target.account, target.address).getOrNull() ?: continue
            if (subscription.raw > 0) watches[id] = Watch(target, subscription)
        }
    }
    fun receive(event: Event.PresenceChanged) {
        val watch = watches.values.firstOrNull { it.subscription == event.subscription && it.target.account == event.account } ?: return
        watch.state = event.state
    }
    fun statuses(): Map<Uuid, ContactAvailability> = watches.mapValues { it.value.state }
    fun statusesFor(account: AccountId?): Map<Uuid, ContactAvailability> =
        watches.filterValues { it.target.account == account }.mapValues { it.value.state }
    fun clear(store: Store) = reconcile(store, emptyList(), null, false)

    companion object {
        const val LIMIT = 64
        fun selectedAccount(state: AppState, selected: Uuid?): AccountId? {
            if (state.engine != EngineStatus.Running || state.network != NetworkStatus.Online) return null
            val profiles = state.dialableProfiles
            return (profiles.find { it.id == selected } ?: profiles.firstOrNull())?.engineId
        }
    }
}
