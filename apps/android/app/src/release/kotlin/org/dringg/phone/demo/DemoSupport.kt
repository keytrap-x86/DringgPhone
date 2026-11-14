package org.dringg.phone.demo

import org.dringg.app.core.domain.Event
import org.dringg.app.core.engine.EngineClient

/** Release builds contain no demo engine (src/debug has the real one). */
object DemoSupport {
    const val AVAILABLE = false

    fun createEngine(@Suppress("UNUSED_PARAMETER") onEvent: (Event) -> Unit): EngineClient =
        error("the demo engine exists only in debug builds")

    fun simulateIncomingCall(@Suppress("UNUSED_PARAMETER") engine: EngineClient) = Unit
}
