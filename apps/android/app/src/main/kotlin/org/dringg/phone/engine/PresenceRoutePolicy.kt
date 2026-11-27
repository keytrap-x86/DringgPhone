package org.dringg.phone.engine

import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.ErrorKind
import java.util.concurrent.ConcurrentHashMap

/** Native account lifetime only. The hosted gateway does not relay provider SUBSCRIBE/NOTIFY. */
internal class PresenceRoutePolicy {
    // R8 monitor inlining broke NativeEngine verification; membership updates must not introduce monitor handlers.
    private val hosted = ConcurrentHashMap.newKeySet<AccountId>() // bounded by the native engine's account limit

    fun recorded(account: AccountId, isHosted: Boolean) {
        if (isHosted) hosted += account else hosted -= account
    }
    fun removed(account: AccountId) { hosted -= account }
    fun clear() { hosted.clear() }
    fun isHosted(account: AccountId): Boolean = account in hosted

    fun <T> subscribe(account: AccountId, action: () -> T): T {
        if (account in hosted) throw EngineException.of(ErrorKind.InvalidState, "Provider presence is unavailable through hosted calling")
        return action()
    }
}
