package org.dringg.binding

import org.junit.Assert.*
import org.junit.Test

class PushTest {
    @Test fun optionalPushParametersForwardUnchangedAndTokenBytesAreWiped() {
        val bridge = FakeNativeBridge()
        DringgEngine.create(bridge, EngineConfiguration()).use { engine ->
            engine.addAccount(AccountConfiguration("1003", "pbx.example"))
            assertNull(bridge.lastPushProvider)
            assertNull(bridge.lastPushParam)
            assertNull(bridge.lastPushPrid)

            val token = "Synthetic_FCM.Token:Case-Sensitive~Value"
            val configuration = AccountConfiguration(
                "1003", "pbx.example", password = "synthetic-password",
                pushProvider = "fcm", pushParam = "project-123.sender", pushPrid = token,
            )
            engine.addAccount(configuration)
            assertEquals("fcm", bridge.lastPushProvider)
            assertEquals("project-123.sender", bridge.lastPushParam)
            assertEquals(token, bridge.lastPushPrid)
            assertTrue(bridge.lastPushPridArray!!.all { it == 0.toByte() })
            assertTrue(bridge.lastPasswordArray!!.all { it == 0.toByte() })
            assertFalse(configuration.toString().contains(token))
            assertFalse(configuration.toString().contains("synthetic-password"))
            assertTrue(configuration.toString().contains("pushPrid=<redacted>"))
            assertTrue(bridge.log.none { it.contains(token) })

            // The temporary copies are wiped even when the native call fails.
            bridge.failNext["accountAdd"] = StatusCode.Sip.raw to "account unavailable"
            assertEquals(StatusCode.Sip, assertThrows(DringgException::class.java) { engine.addAccount(configuration) }.code)
            assertTrue(bridge.lastPushPridArray!!.all { it == 0.toByte() })
            assertTrue(bridge.lastPasswordArray!!.all { it == 0.toByte() })
        }
    }

    @Test fun exactCorePushBoundsAndOptionalParameterAreAccepted() {
        val bridge = FakeNativeBridge()
        DringgEngine.create(bridge, EngineConfiguration()).use { engine ->
            engine.addAccount(AccountConfiguration("u", "pbx", pushProvider = "fcm", pushPrid = "Token"))
            assertNull(bridge.lastPushParam)
            engine.addAccount(AccountConfiguration("u", "pbx", pushProvider = "", pushParam = "", pushPrid = ""))
            assertEquals("", bridge.lastPushPrid)
            engine.addAccount(AccountConfiguration(
                "u", "pbx", pushProvider = "p".repeat(32), pushParam = "a".repeat(255), pushPrid = "T".repeat(512),
            ))
            assertEquals(512, bridge.lastPushPrid!!.length)
        }
    }

    @Test fun incompleteOversizedAndUriInjectionParametersFailBeforeNativeCall() {
        val bridge = FakeNativeBridge()
        DringgEngine.create(bridge, EngineConfiguration()).use { engine ->
            val base = AccountConfiguration("u", "pbx", pushProvider = "fcm", pushParam = "project", pushPrid = "SyntheticToken")
            val invalid = listOf(
                base.copy(pushProvider = null),
                base.copy(pushPrid = ""),
                base.copy(pushProvider = "p".repeat(33)),
                base.copy(pushParam = "a".repeat(256)),
                base.copy(pushPrid = "t".repeat(513)),
                base.copy(pushProvider = "fcm;other=value"),
                base.copy(pushParam = "project?other=value"),
            ) + listOf(";", "=", "<", ">", "?", "&", "%", " ", "\u0000", "\r\n", "é", "😀", "/").map {
                base.copy(pushPrid = "Synthetic${it}Token")
            }
            for (configuration in invalid) {
                val error = assertThrows(DringgException::class.java) { engine.addAccount(configuration) }
                assertEquals(StatusCode.InvalidArgument, error.code)
                assertFalse(error.message.orEmpty().contains("Synthetic"))
            }
            assertNull(bridge.lastPushPridArray)
            assertEquals(listOf("engineCreate"), bridge.log.toList())
        }
    }

    @Test fun callbackRetainsCallTokenWithoutPrintingItAndOldCoreDefaultsToNull() {
        val bridge = FakeNativeBridge()
        val received = mutableListOf<Event>()
        DringgEngine.create(bridge, EngineConfiguration(), received::add).use {
            val token = "f2ed2c30-1234-4567-89ab-0123456789ab"
            val event = raw(2, account = 2, call = 3, callState = 2, direction = 1, pushToken = token)
            bridge.emit(event)
            event.pushToken!!.fill(0)
            val call = received.single() as Event.CallStateChanged
            assertEquals(token, call.pushToken)
            assertFalse(call.toString().contains(token))
            assertTrue(call.toString().contains("pushToken=<redacted>"))
            assertEquals(token, call.copy(state = CallState.Active).pushToken)

            bridge.emit(raw(2, call = 4))
            assertNull((received.last() as Event.CallStateChanged).pushToken)
            bridge.emit(raw(2, call = 5, pushToken = ""))
            assertNull((received.last() as Event.CallStateChanged).pushToken)
        }
    }
}
