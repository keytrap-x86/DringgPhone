package org.dringg.binding

import org.junit.Assert.*
import org.junit.Test

class PresenceTest {
    @Test fun nativePresenceEventRetainsAllFieldsAndUnknownStates() {
        assertEquals(PresenceState.Ringing, PresenceState.fromRaw(5))
        assertEquals(PresenceState.InCall, PresenceState.fromRaw(6))
        assertEquals(PresenceState.Unrecognized(99), PresenceState.fromRaw(99))
        assertEquals(5, PresenceState.Ringing.raw); assertEquals(6, PresenceState.InCall.raw)
        for (state in 0..7) {
            assertEquals(
                Event.PresenceChanged(PresenceId(42), AccountId(3), PresenceState.fromRaw(state), "sip:alice@pbx", 403, "Denied"),
                decodeEvent(raw(9, account = 3, uri = "sip:alice@pbx", sip = 403, reason = "Denied", presence = 42, presenceState = state)),
            )
        }
        val missing = decodeEvent(raw(9)) as Event.PresenceChanged
        assertEquals(PresenceState.Unknown, missing.state)
        assertEquals(PresenceId(0), missing.subscription)
    }

    @Test fun subscribeUnsubscribeAndNativeCallbackUseTheSameSubscriptionId() {
        val bridge = FakeNativeBridge()
        val received = mutableListOf<Event>()
        DringgEngine.create(bridge, EngineConfiguration(), received::add, null).use { engine ->
            val id = engine.subscribePresence(AccountId(3), "sip:alice@pbx")
            bridge.emit(raw(9, account = 3, uri = "sip:alice@pbx", presence = id.raw, presenceState = 1))
            assertEquals(Event.PresenceChanged(id, AccountId(3), PresenceState.Available, "sip:alice@pbx", 0, ""), received.single())
            engine.unsubscribePresence(id)
            assertTrue("presenceSubscribe:3:sip:alice@pbx" in bridge.log)
            assertTrue("presenceUnsubscribe:${id.raw}" in bridge.log)
            bridge.failNext["presenceSubscribe"] = StatusCode.AlreadyExists.raw to "already watched"
            val error = assertThrows(DringgException::class.java) { engine.subscribePresence(AccountId(3), "600") }
            assertEquals(StatusCode.AlreadyExists, error.code)
            assertEquals(StatusCode.InvalidArgument, assertThrows(DringgException::class.java) {
                engine.subscribePresence(AccountId(3), "600\u0000evil")
            }.code)
        }
    }

    @Test fun eventCallbackSignatureMatchesJniDescriptor() {
        val parameters = NativeEventSink::class.java.declaredMethods.single { it.name == "onEvent" }.parameterTypes.toList()
        assertEquals(
            List(10) { Int::class.javaPrimitiveType } + List(3) { ByteArray::class.java } +
                List(4) { Int::class.javaPrimitiveType } + ByteArray::class.java +
                listOf(Int::class.javaPrimitiveType, Long::class.javaPrimitiveType, ByteArray::class.java),
            parameters,
        )
        assertEquals(64, MAX_PRESENCE_SUBSCRIPTIONS)
    }
}
