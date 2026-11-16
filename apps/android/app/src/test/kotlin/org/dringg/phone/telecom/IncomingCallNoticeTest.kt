package org.dringg.phone.telecom

import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.EngineStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class IncomingCallNoticeTest {
    private fun incoming(id: Int, uri: String = "\"Bob\" <sip:200@pbx.example;transport=tcp>") = CallInfo(
        id = CallId(id),
        direction = CallDirection.Incoming,
        state = CallState.Incoming,
        remoteUri = uri,
        sequence = id.toLong(),
    )

    private fun state(vararg calls: CallInfo) = AppState(
        engine = EngineStatus.Running,
        calls = calls.associateBy { it.id },
    )

    @Test fun usesDisplayNameOrAddressWithoutSipParameters() {
        assertEquals(IncomingCallNotice(CallId(1), "Bob"), IncomingCallNotice.from(state(incoming(1))))
        assertEquals("200@pbx.example", IncomingCallNotice.from(state(incoming(1, "sip:200@pbx.example;transport=tcp")))?.caller)
    }

    @Test fun oldestCallWinsRegardlessOfMapOrderAndNextCallAppearsWhenHandled() {
        val first = incoming(1)
        val second = incoming(2)
        assertEquals(CallId(1), IncomingCallNotice.from(state(second, first))?.call)
        assertEquals(CallId(2), IncomingCallNotice.from(state(second, first.copy(userHandled = true)))?.call)
        assertEquals(CallId(2), IncomingCallNotice.from(state(second, first.copy(state = CallState.Ended)))?.call)
    }

    @Test fun callerCancellationAnswerAndDeclineRemoveNotice() {
        val call = incoming(1)
        for (next in listOf(
            state(),
            state(call.copy(state = CallState.Ended)),
            state(call.copy(state = CallState.Connecting)),
            state(call.copy(state = CallState.Active)),
            state(call.copy(userHandled = true)),
        )) assertNull(IncomingCallNotice.from(next))
    }

    @Test fun engineMustBeRunningEvenWhenIncomingCallRemainsInState() {
        val s = state(incoming(1))
        for (engine in listOf(
            EngineStatus.Starting,
            EngineStatus.Stopped,
            EngineStatus.Failed(PresentableError("Unavailable", "Engine stopped")),
        )) assertNull(IncomingCallNotice.from(s.copy(engine = engine)))
    }

    @Test fun outgoingCallsNeverShowAnIncomingNotice() {
        val call = incoming(1).copy(direction = CallDirection.Outgoing)
        for (phase in listOf(CallState.Dialing, CallState.Ringing, CallState.Connecting, CallState.Active, CallState.Ended)) {
            assertNull(IncomingCallNotice.from(state(call.copy(state = phase))))
        }
    }

    @Test fun hostileCallerTextIsSafeAndBoundedWithoutSplittingUnicode() {
        val raw = "\"\u202EBob\u0000\n\tSmith\u2066\" <sip:200@pbx.example>"
        assertEquals("Bob Smith", IncomingCallNotice.from(state(incoming(1, raw)))?.caller)
        val caller = IncomingCallNotice.from(state(incoming(1, "\uD83D\uDE00".repeat(400))))!!.caller
        assertTrue(caller.codePointCount(0, caller.length) <= 160)
        assertTrue(caller.endsWith("\u2026"))
        assertTrue(caller.codePoints().noneMatch { it in 0xD800..0xDFFF })
    }

    @Test fun emptyOrInvisibleOnlyCallerDefersToLocalizedNotificationFallback() {
        for (uri in listOf("", " \n\t\r", "\u0000\u202E\u2066")) {
            assertEquals("", IncomingCallNotice.from(state(incoming(1, uri)))?.caller)
        }
    }
}
