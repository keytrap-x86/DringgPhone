package org.dringg.phone.telecom

import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.EngineStatus
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class IncomingCallRequestTest {
    private val call = CallInfo(CallId(7), direction = CallDirection.Incoming, state = CallState.Incoming)
    private fun state(call: CallInfo = this.call) = AppState(engine = EngineStatus.Running, calls = mapOf(call.id to call))

    @Test fun staleProcessOrUnknownCallCannotShowOrAnswer() {
        assertFalse(IncomingCallRequest("old", call.id).isViewable("new", state()))
        assertFalse(IncomingCallRequest("old", call.id).isIncoming("new", state()))
        assertFalse(IncomingCallRequest("new", CallId(8)).isIncoming("new", state()))
        assertFalse(IncomingCallRequest("new", call.id).isIncoming("new", state().copy(engine = EngineStatus.Stopped)))
    }

    @Test fun answerRequiresCurrentUnhandledIncomingCall() {
        val request = IncomingCallRequest("current", call.id)
        assertTrue(request.isIncoming("current", state()))
        for (next in listOf(call.copy(userHandled = true), call.copy(state = CallState.Ended),
            call.copy(state = CallState.Active), call.copy(direction = CallDirection.Outgoing))) {
            assertFalse(request.isIncoming("current", state(next)))
        }
    }

    @Test fun limitedCallScreenStaysAvailableWhileAnswerConnectsAndEndsOnTermination() {
        val request = IncomingCallRequest("current", call.id)
        for (next in listOf(call.copy(userHandled = true), call.copy(state = CallState.Connecting), call.copy(state = CallState.Active))) {
            assertTrue(request.isViewable("current", state(next)))
        }
        for (phase in listOf(CallState.Ended, CallState.Idle, CallState.Dialing, CallState.Unknown(99))) {
            assertFalse(request.isViewable("current", state(call.copy(state = phase))))
        }
    }
}
