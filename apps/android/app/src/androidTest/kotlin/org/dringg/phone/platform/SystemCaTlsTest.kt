package org.dringg.phone.platform

import android.util.Base64
import android.util.Log
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.TlsStatus
import org.dringg.app.core.domain.Transport
import org.dringg.phone.engine.NativeEngine
import org.dringg.binding.LogLevel
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit

/**
 * TLS trust from the device's SYSTEM certificate authorities (SystemCaBundle) with the real Keystore and the real core.
 *
 * Instrumentation arguments for the live part (skipped without them):
 * - `dringgPassword1002`
 * - `dringgTlsServer`          "host:port" whose certificate names match the host (the test server's certificate covers
 *                              localhost / 127.0.0.1 / ::1 only: reach it as 127.0.0.1:5061 through `adb reverse tcp:5061 tcp:5061`)
 * - `dringgTlsMismatchServer`  "host:port" of the same server under a name its certificate does NOT cover (10.0.2.2:5061)
 * - `dringgTlsCa`              the test server's CA certificate (certs/ca.crt), base64 of the PEM; appended to a COPY of
 *                              the system bundle in this test only
 */
@RunWith(AndroidJUnit4::class)
class SystemCaTlsTest {
    private val ctx = InstrumentationRegistry.getInstrumentation().targetContext
    private val args = InstrumentationRegistry.getArguments()
    private val password = args.getString("dringgPassword1002")?.takeIf { it.isNotEmpty() }
    private val tlsServer = args.getString("dringgTlsServer")?.takeIf { it.isNotBlank() }
    private val mismatchServer = args.getString("dringgTlsMismatchServer")?.takeIf { it.isNotBlank() }
    private val testCa: String? = args.getString("dringgTlsCa")?.takeIf { it.isNotBlank() }
        ?.let { String(Base64.decode(it, Base64.DEFAULT), Charsets.US_ASCII) }
    private val dir = File(ctx.cacheDir, "tls-test")
    private var engine: NativeEngine? = null

    @After
    fun tearDown() {
        engine?.shutdown()
        dir.deleteRecursively()
    }

    @Test
    fun systemBundleIsCreatedNonEmptyAndOnlyRewrittenOnChange() {
        dir.deleteRecursively()
        val st = SystemCaBundle.export(dir)
        Log.i("DringgTls", "system CA bundle: ${st.count} certificates, ${File(st.path).length()} bytes, error=${st.error}")
        assertTrue("usable: $st", st.usable)
        assertTrue("a real device has many system CAs: ${st.count}", st.count >= 50)
        val text = File(st.path).readText()
        assertEquals(st.count, Regex("-----BEGIN CERTIFICATE-----").findAll(text).count())
        assertTrue(st.rewritten)
        val again = SystemCaBundle.export(dir)
        assertFalse("same set => not rewritten", again.rewritten)
        assertEquals(st.count, again.count)
    }

    private fun bundle(withTestCa: Boolean): String {
        val st = SystemCaBundle.export(dir)
        assertTrue(st.usable)
        if (!withTestCa) return st.path
        return File(dir, "with-test-ca.pem").apply { writeText(File(st.path).readText() + testCa!!) }.path
    }

    /** Registers 1002 over TLS at `server` with the given bundle; returns the final registration event. */
    private fun registerTls(caFile: String, server: String): Event.Registration {
        org.dringg.phone.grantLocalNetwork()
        val events = LinkedBlockingQueue<Event>()
        val e = NativeEngine.create(
            databasePath = ":memory:", dnsServers = emptyList(), logLevel = LogLevel.Info, userAgent = "DringgPhone-Android-test",
            onEvent = { events.add(it) }, onLog = { _, _ -> }, tlsCaFile = caFile, nullAudio = true,
        )
        engine = e
        assertEquals("the engine accepted the bundle", TlsStatus.Available, e.tlsStatus)
        val id = e.addAccount(AccountConfiguration(username = "1002", domain = server, transport = Transport.Tls), password)
        val deadline = System.currentTimeMillis() + 30_000
        while (System.currentTimeMillis() < deadline) {
            val ev = events.poll(500, TimeUnit.MILLISECONDS) ?: continue
            if (ev is Event.Registration && ev.account == id &&
                (ev.state == RegistrationState.Registered || ev.state == RegistrationState.Failed)
            ) {
                Log.i("DringgTls", "REG TLS 1002@$server (${File(caFile).name}) -> ${ev.state} ${ev.sipStatus} ${ev.reason}")
                e.shutdown()
                engine = null
                return ev
            }
        }
        throw AssertionError("no final registration state for TLS 1002@$server within 30 s")
    }

    private fun looksLikeCertificateFailure(reason: String) =
        Regex("certif|verif|x509|trust|issuer|handshake|tls|ssl", RegexOption.IGNORE_CASE).containsMatchIn(reason)

    @Test
    fun tlsRegistrationNeedsTheTestCaAndSucceedsWithIt() {
        assumeTrue("live TLS arguments missing (dringgPassword1002, dringgTlsServer, dringgTlsCa)", password != null && tlsServer != null && testCa != null)
        val without = registerTls(bundle(withTestCa = false), tlsServer!!)
        assertEquals("system CAs only: the test CA is unknown => verification fails: $without", RegistrationState.Failed, without.state)
        assertTrue("a certificate error: ${without.reason}", looksLikeCertificateFailure(without.reason))
        val with = registerTls(bundle(withTestCa = true), tlsServer)
        assertEquals("system CAs + test CA: $with", RegistrationState.Registered, with.state)
        assertEquals(200, with.sipStatus)
    }

    @Test
    fun tlsToANameTheCertificateDoesNotCoverFailsEvenWithTheTestCa() {
        assumeTrue("live TLS arguments missing (dringgPassword1002, dringgTlsMismatchServer, dringgTlsCa)", password != null && mismatchServer != null && testCa != null)
        val ev = registerTls(bundle(withTestCa = true), mismatchServer!!)
        assertEquals("host name not in the certificate => verification fails: $ev", RegistrationState.Failed, ev.state)
        assertTrue("a certificate error: ${ev.reason}", looksLikeCertificateFailure(ev.reason))
    }
}
