package org.dringg.phone.demo

import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.RegistrationState
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.concurrent.CopyOnWriteArrayList

/** The debug demo engine scripts a plausible server (testDebugUnitTest compiles the debug source set). */
class DemoEngineTest {
    private fun await(timeoutMs: Long = 5_000, check: () -> Boolean) {
        val end = System.currentTimeMillis() + timeoutMs
        while (!check()) {
            if (System.currentTimeMillis() > end) throw AssertionError("timed out")
            Thread.sleep(10)
        }
    }

    @Test
    fun registersCallsAndRecordsHistory() {
        val events = CopyOnWriteArrayList<Event>()
        val e = DemoSupport.createEngine { events += it } as DemoEngine
        val acc = e.addAccount(AccountConfiguration("1003", "demo.invalid"), "pw")
        await { events.any { it is Event.Registration && it.state == RegistrationState.Registered } }
        val call = e.makeCall(acc, "600")
        await { events.any { it is Event.CallStateChanged && it.call == call && it.state == CallState.Active } }
        e.hangUp(call)
        await { events.any { it is Event.HistoryChanged } }
        assertTrue(e.history(0, 10).single().answered)
        val timeout = e.addAccount(AccountConfiguration("1004", "timeout.demo.invalid"), null)
        await { events.any { it is Event.Registration && it.account == timeout && it.reason.startsWith("no answer from the server") } }
        e.shutdown()
    }
}
