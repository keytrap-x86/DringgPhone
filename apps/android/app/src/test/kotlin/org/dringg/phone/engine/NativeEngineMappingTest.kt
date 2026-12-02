package org.dringg.phone.engine

import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.AudioState
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.TransferState
import org.dringg.app.core.engine.NoEngine
import org.dringg.app.core.presentation.LogSeverity
import org.dringg.binding.LogLevel
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.dringg.binding.Event as B

/** The binding -> app mapping of NativeEngine (no native library needed). */
class NativeEngineMappingTest {
    private val acc = org.dringg.binding.AccountId(1)
    private val call = org.dringg.binding.CallId(7)

    @Test fun pausedHostedRouteNeverRegistersOrFallsBackToOriginalProvider() {
        val original = org.dringg.app.core.domain.StoredAccount(org.dringg.app.core.domain.Uuid.of(7), "alice", "provider.example").configuration()
        val route = org.dringg.phone.push.GatewayRoute("gateway-user", "phone.dringg.com:5061", "private-fixture", false)
        val paused = NativeEngine.routedConfiguration(original, route)
        assertEquals(false, paused.registerOnAdd)
        val forwarded = NativeEngine.bindingConfiguration(original, paused, route.password, null)
        assertEquals(false, forwarded.registerOnAdd)
        assertEquals("phone.dringg.com:5061", forwarded.domain)
        assertEquals(null, forwarded.pushPrid)
        assertEquals("phone.dringg.com:5061", paused.domain)
        assertEquals("gateway-user", paused.username)
        assertEquals("provider.example", original.domain)
        assertEquals(false, NativeEngine.routedConfiguration(original.copy(registerOnAdd = false),
            org.dringg.phone.push.GatewayRoute("gateway-user", "phone.dringg.com:5061", "private-fixture", true)).registerOnAdd)
    }

    @Test fun diagnosticsRedactEveryPushTokenWithoutChangingOtherContactParameters() {
        val input = "Contact: <sip:phone@pbx;pn-provider=fcm;pn-prid=secret:device-token;transport=tls>\nPN-PRID=another.secret]"
        val redacted = NativeEngine.redactPushTokens(input)
        assertEquals("Contact: <sip:phone@pbx;pn-provider=fcm;pn-prid=<redacted>;transport=tls>\nPN-PRID=<redacted>]", redacted)
        assertEquals("registration complete", NativeEngine.redactPushTokens("registration complete"))
    }

    @Test fun presenceEventsMapAndFutureAvailabilityStaysUnknown() {
        for (state in 0..7) {
            assertEquals(
                Event.PresenceChanged(org.dringg.app.core.domain.PresenceId(8), AccountId(1), org.dringg.app.core.domain.ContactAvailability.fromRaw(state), "sip:alice@pbx", 200, "OK"),
                NativeEngine.toAppEvent(B.PresenceChanged(org.dringg.binding.PresenceId(8), acc, org.dringg.binding.PresenceState.fromRaw(state), "sip:alice@pbx", 200, "OK")),
            )
        }
    }

    @Test
    fun everyEventMapsAndUnknownValuesStayUnknown() {
        assertEquals(
            Event.Registration(AccountId(1), RegistrationState.Failed, 408, "no answer from the server (x)"),
            NativeEngine.toAppEvent(B.Registration(acc, org.dringg.binding.RegistrationState.Failed, 408, "no answer from the server (x)")),
        )
        assertEquals(
            Event.CallStateChanged(CallId(7), AccountId(1), CallState.Unknown(42), CallDirection.Incoming, "sip:a@b", 0, ""),
            NativeEngine.toAppEvent(
                B.CallStateChanged(call, acc, org.dringg.binding.CallState.Unknown(42), org.dringg.binding.CallDirection.Incoming, "sip:a@b", 0, ""),
            ),
        )
        assertEquals(
            Event.CallMedia(CallId(7), MediaState.LocalHold, true, "opus/48000"),
            NativeEngine.toAppEvent(B.CallMedia(call, org.dringg.binding.MediaState.LocalHold, true, "opus/48000")),
        )
        assertEquals(Event.Dtmf(CallId(7), '5'), NativeEngine.toAppEvent(B.Dtmf(call, '5')))
        assertEquals(Event.AudioDevicesChanged, NativeEngine.toAppEvent(B.AudioDevicesChanged))
        assertEquals(
            Event.CallTransfer(AccountId(1), CallId(7), TransferState.Progress, 180, "Ringing"),
            NativeEngine.toAppEvent(B.CallTransfer(acc, call, org.dringg.binding.TransferState.Progress, 180, "Ringing")),
        )
        assertEquals(Event.HistoryChanged, NativeEngine.toAppEvent(B.HistoryChanged))
        assertEquals(
            Event.AudioStateChanged(AudioState.Failed, "busy"),
            NativeEngine.toAppEvent(B.AudioStateChanged(org.dringg.binding.AudioState.Failed, "busy")),
        )
        assertEquals(Event.AudioStateChanged(AudioState.Open, ""), NativeEngine.toAppEvent(B.AudioStateChanged(org.dringg.binding.AudioState.Open, null)))
        assertEquals(Event.Unknown(99), NativeEngine.toAppEvent(B.Unknown(99)))
    }

    @Test
    fun logLevelsMapToSeverities() {
        assertEquals(LogSeverity.Error, NativeEngine.severity(LogLevel.Error))
        assertEquals(LogSeverity.Trace, NativeEngine.severity(LogLevel.Trace))
        assertEquals(LogSeverity.Other, NativeEngine.severity(LogLevel.Unknown(9)))
    }

    @Test
    fun theHolderBehavesLikeNoEngineUntilAnEngineExists() {
        val h = EngineHolder()
        assertTrue(runCatching { h.makeCall(AccountId(1), "600") }.isFailure)
        assertEquals(NoEngine.persistenceStatus, h.persistenceStatus)
    }

    @Test
    fun withoutTheNativeLibraryNothingCrashes() {
        // JVM unit tests never have libdringg_jni.so: the binding reports it instead of throwing UnsatisfiedLinkError.
        assertEquals(false, NativeEngine.isNativeAvailable)
        assertTrue(NativeEngine.nativeLoadError!!.isNotEmpty())
    }
}
