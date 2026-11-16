package org.dringg.phone.engine

import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.ErrorKind

/** Native account lifetime only. The hosted gateway does not relay provider SUBSCRIBE/NOTIFY. */
internal class PresenceRoutePolicy {
    private val hosted = mutableSetOf<AccountId>() // bounded by the native engine's account limit

    @Synchronized fun recorded(account: AccountId, isHosted: Boolean) {
        if (isHosted) hosted += account else hosted -= account
    }
    @Synchronized fun removed(account: AccountId) { hosted -= account }
    @Synchronized fun clear() { hosted.clear() }

    fun <T> subscribe(account: AccountId, action: () -> T): T {
        val unsupported = synchronized(this) { account in hosted }
        if (unsupported) throw EngineException.of(ErrorKind.InvalidState, "Provider presence is unavailable through hosted calling")
        return action()
    }
}
