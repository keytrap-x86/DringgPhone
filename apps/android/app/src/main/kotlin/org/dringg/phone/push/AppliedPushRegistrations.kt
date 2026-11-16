package org.dringg.phone.push

import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.Uuid

/** Native-only comparison cache. Neither its values nor registration tokens enter app state or diagnostics. */
internal class AppliedPushRegistrations(private val capacity: Int = 64) {
    private class Entry(val account: AccountId, val push: PushRegistration?)
    private val applied = LinkedHashMap<Uuid, Entry>()

    init { require(capacity > 0) }

    @Synchronized fun recorded(uuid: Uuid, account: AccountId, push: PushRegistration?) {
        applied.remove(uuid)
        applied[uuid] = Entry(account, push)
        while (applied.size > capacity) applied.remove(applied.keys.first())
    }

    @Synchronized fun changed(uuid: Uuid, account: AccountId?, desired: PushRegistration?): Boolean {
        val previous = applied[uuid] ?: return true
        if (previous.account != account) return true
        val old = previous.push
        return if (old == null || desired == null) old !== desired else
            old.provider != desired.provider || old.param != desired.param || old.prid != desired.prid
    }

    @Synchronized fun removed(account: AccountId) { applied.entries.removeAll { it.value.account == account } }
    @Synchronized fun clear() { applied.clear() }
    override fun toString(): String = "AppliedPushRegistrations(<redacted>)"
}
