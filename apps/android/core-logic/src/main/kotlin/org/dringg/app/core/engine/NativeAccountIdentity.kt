package org.dringg.app.core.engine

import java.util.concurrent.atomic.AtomicLong

/** Configuration identity only. Generated passwords and account proofs never belong here. */
data class AppliedGatewayIdentity(val accountId: String, val username: String, val domain: String)
data class NativeAccountIdentity(val instanceId: Long, val gateway: AppliedGatewayIdentity? = null)

/** Process-wide identity prevents a recycled native account number from reusing a prior credential claim. */
object NativeAccountInstances {
    private val sequence = AtomicLong()
    fun nextId(): Long = sequence.incrementAndGet()
}
