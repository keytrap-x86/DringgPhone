package org.dringg.app.core

import org.dringg.app.core.domain.AudioState
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.ErrorKind
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.domain.SavedAccount
import org.dringg.app.core.domain.SrtpMode
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.StoredSrtp
import org.dringg.app.core.domain.StoredTransport
import org.dringg.app.core.domain.TransferState
import org.dringg.app.core.domain.Transport
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.platform.AppIdentity
import org.dringg.app.core.platform.InMemorySecretStore
import org.dringg.app.core.platform.SecretStoreException
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Ports of domain/{enums,ids,error,stored}.rs and platform/{secret_store,app_identity}.rs tests. */
class DomainTest {
    @Test
    fun rawRoundTripKeepsUnknownValues() {
        for (r in -3..11) {
            assertEquals(r, CallState.fromRaw(r).raw)
            assertEquals(r, MediaState.fromRaw(r).raw)
            assertEquals(r, TransferState.fromRaw(r).raw)
            assertEquals(r, AudioState.fromRaw(r).raw)
            assertEquals(r, Transport.fromRaw(r).raw)
        }
        assertEquals(CallState.Active, CallState.fromRaw(5))
        assertEquals(CallState.Unknown(99), CallState.fromRaw(99))
        assertEquals(AudioState.Failed, AudioState.fromRaw(3))
        assertEquals(TransferState.Failed, TransferState.fromRaw(5))
    }

    @Test
    fun uuidRoundTripAndVersionBits() {
        val u = Uuid.fromRandomBytes(ByteArray(16) { 0xFF.toByte() })
        val s = u.toString()
        assertEquals(36, s.length)
        assertEquals("version 4", "4", s.substring(14, 15))
        assertTrue("RFC 4122 variant: $s", s.substring(19, 20) in listOf("8", "9", "a", "b"))
        assertEquals(u, Uuid.parse(s))
        assertEquals(u, Uuid.parse(s.uppercase()))
        assertEquals(u, Uuid.parse(s.replace("-", "")))
        for (bad in listOf("", "x", "1234", s.substring(0, 35), s + "0", s.replace('-', '_'), "zzzzzzzz-zzzz-zzzz-zzzz-zzzzzzzzzzzz")) {
            assertNull(bad, Uuid.parse(bad))
        }
        assertEquals("00000000-0000-0000-0000-000000000005", Uuid.of(5).toString())
        assertTrue(Uuid.of(1) < Uuid.of(2))
    }

    // From PresentationTests.testPresentableErrorFromForeignError (adapted: foreign errors are Other).
    @Test
    fun presentableErrorMapping() {
        var e = PresentableError.fromEngine(EngineException.of(ErrorKind.Other, "boom"), "Answer")
        assertEquals("Answer failed", e.title)
        assertEquals(ErrorKind.Other, e.code)
        e = PresentableError.fromEngine(EngineException.fromStatus(1, "invalid destination"), "Place call")
        assertEquals("The value was rejected. invalid destination", e.detail)
        e = PresentableError.fromEngine(EngineException.fromStatus(7, ""), "Hold")
        assertEquals("Audio setup failed.", e.detail)
        assertEquals(ErrorKind.Internal, ErrorKind.fromRaw(100))
        assertEquals(ErrorKind.Unknown(-5), ErrorKind.fromRaw(-5))
    }

    // From AccountTests.SavedAccountMappingTests.
    @Test
    fun roundTripKeepsEverythingAndHasNoPasswordField() {
        val a = StoredAccount(
            id = Uuid.of(5), username = "1003", domain = "pbx.example:5060", displayName = "Home", authUsername = "auth",
            outboundProxy = "sip:proxy", transport = StoredTransport.Tcp, srtp = StoredSrtp.Mandatory,
            registrationExpirySeconds = 300, srtpAllowInsecureSignaling = true, enabled = false, hasPassword = true, sortOrder = 7,
        )
        val saved = a.saved()
        assertEquals(a.id, saved.uuid)
        assertEquals(Transport.Tcp, saved.transport)
        assertEquals(SrtpMode.Mandatory, saved.srtp)
        assertEquals(7, saved.sortOrder)
        assertFalse(saved.enabled)
        assertTrue(saved.srtpAllowInsecureSignaling)
        assertEquals(a, StoredAccount.fromSaved(saved, true))
        assertFalse(saved.toString().lowercase().contains("password"))
    }

    @Test
    fun unknownValuesFailClosed() {
        var s = SavedAccount("u", "d", uuid = Uuid.of(1), srtp = SrtpMode.Unknown(9), transport = Transport.Unknown(9))
        val a = StoredAccount.fromSaved(s, false)!!
        assertEquals("an unknown SRTP mode is never shown as off", StoredSrtp.Mandatory, a.srtp)
        assertEquals(StoredTransport.Udp, a.transport)
        s = s.copy(uuid = null)
        assertNull("a row without uuid is unusable", StoredAccount.fromSaved(s, false))
    }

    @Test
    fun configurationLinksHistoryByUuidAndRegisterFollowsEnabled() {
        var a = StoredAccount(
            Uuid.of(9), "u", "d", transport = StoredTransport.Tcp, srtp = StoredSrtp.Optional,
            srtpAllowInsecureSignaling = true, enabled = false,
        )
        val c = a.configuration()
        assertEquals(Transport.Tcp, c.transport)
        assertEquals(SrtpMode.Optional, c.srtp)
        assertEquals(Uuid.of(9), c.uuid)
        assertTrue(c.srtpAllowInsecureSignaling && !c.registerOnAdd)
        assertEquals("u@d", a.title)
        a = a.copy(displayName = "")
        assertEquals("an empty display name is no name", "u@d", a.title)
        a = a.copy(displayName = "Work")
        assertEquals("Work", a.title)
    }

    // From AccountTests.KeychainSecretStoreTests (against the in-memory fake).
    @Test
    fun secretStoreRoundTripAndErrorsAreSurfaced() {
        val s = InMemorySecretStore()
        val a = Uuid.of(1)
        assertNull(s.password(a))
        s.setPassword("first", a)
        s.setPassword("second", a)
        assertEquals("second", s.password(a))
        s.deletePassword(a)
        assertNull(s.password(a))
        s.deletePassword(a)
        s.setFailure(SecretStoreException("read", -25293, "denied"))
        val e = runCatching { s.password(a) }.exceptionOrNull() as SecretStoreException
        assertFalse(e.toString().contains("second"))
        assertTrue(e.toString().contains("denied"))
    }

    // From MenuBarTests.PreferencesAndIdentityTests, adapted to the Android application ids.
    @Test
    fun identitiesAreDisjointAndNeverFallBackToProduction() {
        val prod = AppIdentity.production()
        assertTrue(prod.isProduction)
        assertEquals("org.dringg.phone", prod.appId)
        assertEquals("org.dringg.phone.sip", prod.keystoreAlias)
        val dev = AppIdentity("org.dringg.phone.dev")
        assertFalse(dev.isProduction)
        assertNotEquals(dev.keystoreAlias, prod.keystoreAlias)
        assertNotEquals(dev.prefKey("x"), prod.prefKey("x"))
        assertEquals("org.dringg.phone.dev.pref.appearance", dev.prefKey("appearance"))
        assertEquals(AppIdentity.UNBUNDLED, AppIdentity(null).appId)
        assertEquals(AppIdentity.UNBUNDLED, AppIdentity("  ").appId)
        assertFalse(AppIdentity("../../x/y z").appId.contains('/'))
        assertTrue("trimmed, still production", AppIdentity("org.dringg.phone\n").isProduction)
        assertTrue(AppIdentity("a".repeat(500)).appId.length <= 120)
        assertTrue(AppIdentity("org.dringg.\u202Ex").appId.all { it.code < 128 })
    }
}
