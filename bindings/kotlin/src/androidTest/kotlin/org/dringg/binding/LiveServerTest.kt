package org.dringg.binding

import android.util.Log
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Live tests against the SIP test server (infrastructure/sip-test-server) with the REAL native library and the null
 * audio device. Instrumentation arguments (all optional; without them the tests are SKIPPED, reported as such):
 *
 * - `dringgServer`          host the emulator reaches the server on (10.0.2.2 = the host's 127.0.0.1)
 * - `dringgPassword1002`    the password of 1002 (from test-accounts.env; never logged)
 * - `dringgMedia=true`      the server advertises an address the emulator can reach (EXTERNAL_ADDRESS=10.0.2.2): only
 *                           then are the call tests (RTP, hold, DTMF, incoming call) run; with the default
 *                           EXTERNAL_ADDRESS=127.0.0.1 only registration works from the emulator.
 *
 * Evidence lines are logged under the tag "DringgLive" (logcat) and in the assertion messages.
 */
@RunWith(AndroidJUnit4::class)
class LiveServerTest {
    private val args = InstrumentationRegistry.getArguments()
    private val server: String? = args.getString("dringgServer")?.takeIf { it.isNotBlank() }
    private val password: String? = args.getString("dringgPassword1002")?.takeIf { it.isNotEmpty() }
    private val media: Boolean = args.getString("dringgMedia") == "true"

    private val rec = EventRecorder()
    private var engine: DringgEngine? = null

    @Before
    fun requireServer() {
        assumeTrue("native library not packaged", DringgEngine.isNativeAvailable)
        assumeTrue("no SIP test server given (instrumentation arguments dringgServer + dringgPassword1002)", server != null && password != null)
        grantLocalNetwork()
    }

    @After
    fun tearDown() {
        engine?.close()
    }

    private fun evidence(line: String) = Log.i("DringgLive", line)

    private fun start(): DringgEngine =
        DringgEngine.create(EngineConfiguration(nullAudio = true, databasePath = ":memory:", logLevel = LogLevel.Info), rec.onEvent)
            .also { engine = it }

    private fun register(e: DringgEngine, transport: Transport, pw: String = password!!): Pair<AccountId, Event.Registration> {
        val domain = if (transport == Transport.Udp) server!! else "$server:5060"
        val from = rec.mark()
        val id = e.addAccount(AccountConfiguration(username = "1002", domain = domain, password = pw, transport = transport))
        val ev = rec.await(20_000, "final registration state of 1002 over $transport", from) { ev ->
            (ev as? Event.Registration)?.takeIf {
                it.account == id && (it.state == RegistrationState.Registered || it.state == RegistrationState.Failed)
            }
        }
        evidence("REG $transport 1002@$domain -> ${ev.state} ${ev.sipStatus} ${ev.reason}")
        return id to ev
    }

    private fun awaitCall(call: CallId, state: CallState, from: Int, timeoutMs: Long = 20_000): Event.CallStateChanged =
        rec.await(timeoutMs, "call $call $state", from) { ev ->
            (ev as? Event.CallStateChanged)?.takeIf { it.call == call && (it.state == state || it.state == CallState.Ended) }
        }.also {
            if (it.state != state) throw AssertionError("call $call ended (${it.sipStatus} ${it.reason}) instead of reaching $state")
        }

    private fun awaitMedia(call: CallId, state: MediaState, from: Int): Event.CallMedia =
        rec.await(15_000, "media $state on $call", from) { ev -> (ev as? Event.CallMedia)?.takeIf { it.call == call && it.state == state } }

    /** Waits up to [ms] for RTP to flow both ways (the null device still clocks frames out). */
    private fun rtpBothWays(e: DringgEngine, call: CallId, ms: Long = 8_000): CallStatistics {
        val deadline = System.currentTimeMillis() + ms
        var s = e.statistics(call)
        while ((s.rxPackets < 50 || s.txPackets < 50) && System.currentTimeMillis() < deadline) {
            Thread.sleep(250)
            s = e.statistics(call)
        }
        return s
    }

    @Test
    fun registersOverUdp() {
        val e = start()
        val (_, ev) = register(e, Transport.Udp)
        assertEquals("UDP registration: $ev", RegistrationState.Registered, ev.state)
        assertEquals(200, ev.sipStatus)
    }

    @Test
    fun registersOverTcp() {
        val e = start()
        val (_, ev) = register(e, Transport.Tcp)
        assertEquals("TCP registration: $ev", RegistrationState.Registered, ev.state)
        assertEquals(200, ev.sipStatus)
    }

    @Test
    fun wrongPasswordFailsWith401Or403() {
        val e = start()
        val (_, ev) = register(e, Transport.Udp, pw = "not-the-password-" + System.nanoTime())
        assertEquals("wrong password: $ev", RegistrationState.Failed, ev.state)
        assertTrue("401/403 expected: $ev", ev.sipStatus == 401 || ev.sipStatus == 403)
    }

    @Test
    fun echoCallWithRtpBothWaysHoldResumeDtmfAndHangUp() {
        assumeTrue("media tests need the server to advertise an emulator-reachable address (dringgMedia=true)", media)
        val e = start()
        val (acc, reg) = register(e, Transport.Udp)
        assertEquals(RegistrationState.Registered, reg.state)

        var from = rec.mark()
        val call = e.makeCall(acc, "600")
        awaitCall(call, CallState.Active, from)
        val m = awaitMedia(call, MediaState.Active, from)
        val s = rtpBothWays(e, call)
        evidence("CALL 600 active, codec ${m.codec}; RTP rx=${s.rxPackets} tx=${s.txPackets} lost=${s.rxLost} duration=${s.durationMs}ms")
        assertTrue("RTP received from the echo: $s", s.rxPackets >= 50)
        assertTrue("RTP sent: $s", s.txPackets >= 50)

        from = rec.mark()
        e.setHold(true, call)
        awaitMedia(call, MediaState.LocalHold, from)
        from = rec.mark()
        e.setHold(false, call)
        awaitMedia(call, MediaState.Active, from)
        val before = e.statistics(call)
        Thread.sleep(2_000)
        val after = e.statistics(call)
        evidence("CALL 600 resumed; RTP rx ${before.rxPackets} -> ${after.rxPackets}, tx ${before.txPackets} -> ${after.txPackets}")
        assertTrue("RTP flows again after resume: $before -> $after", after.rxPackets > before.rxPackets && after.txPackets > before.txPackets)

        e.sendDtmf("123#", call) // RFC 4733; accepted by the core while media is active
        evidence("CALL 600 DTMF 123# sent")

        from = rec.mark()
        e.hangUp(call)
        val ended = awaitCall(call, CallState.Ended, from)
        evidence("CALL 600 ended ${ended.sipStatus} ${ended.reason}")
        rec.await(10_000, "history row", from) { ev -> ev as? Event.HistoryChanged }
        assertTrue("history row recorded", e.historyCount() >= 1)
        val row = e.history(0, 1).single()
        evidence("HISTORY ${row.remoteUri} answered=${row.answered} ${row.durationMs}ms codec ${row.codec}")
        assertTrue(row.answered)
    }

    @Test
    fun receivesDtmfFromTheServer() {
        assumeTrue("media tests need dringgMedia=true", media)
        val e = start()
        val (acc, reg) = register(e, Transport.Udp)
        assertEquals(RegistrationState.Registered, reg.state)
        val from = rec.mark()
        val call = e.makeCall(acc, "606") // answers, sends 1234# (RFC 4733), then echo
        awaitCall(call, CallState.Active, from)
        rec.await(20_000, "DTMF # from 606", from) { ev -> (ev as? Event.Dtmf)?.takeIf { it.call == call && it.digit == '#' } }
        val digits = rec.events.drop(from).filterIsInstance<Event.Dtmf>().filter { it.call == call }.joinToString("") { it.digit.toString() }
        evidence("DTMF received from 606: $digits")
        assertEquals("1234#", digits)
        e.hangUp(call)
    }

    @Test
    fun incomingCallBackIsAnsweredAndEnded() {
        assumeTrue("media tests need dringgMedia=true", media)
        val e = start()
        val (acc, reg) = register(e, Transport.Udp)
        assertEquals(RegistrationState.Registered, reg.state)
        var from = rec.mark()
        val out = e.makeCall(acc, "603") // answers, hangs up after ~1 s, calls us back 2 s later
        awaitCall(out, CallState.Ended, from, 20_000)
        val incoming = rec.await(30_000, "incoming call from 603", from) { ev ->
            (ev as? Event.CallStateChanged)?.takeIf { it.state == CallState.Incoming && it.direction == CallDirection.Incoming }
        }
        evidence("INCOMING call ${incoming.call} from ${incoming.remoteUri}")
        from = rec.mark()
        e.answer(incoming.call)
        awaitCall(incoming.call, CallState.Active, from)
        val s = rtpBothWays(e, incoming.call)
        evidence("INCOMING answered; RTP rx=${s.rxPackets} tx=${s.txPackets}")
        assertTrue("RTP both ways on the answered call: $s", s.rxPackets >= 50 && s.txPackets >= 50)
        from = rec.mark()
        e.hangUp(incoming.call)
        val ended = awaitCall(incoming.call, CallState.Ended, from)
        evidence("INCOMING ended ${ended.sipStatus} ${ended.reason}")
    }
}

/** Android 17 (API 37) blocks traffic to private addresses (10.0.2.2) with EPERM unless ACCESS_LOCAL_NETWORK is granted. */
internal fun grantLocalNetwork() {
    if (android.os.Build.VERSION.SDK_INT < 37) return
    val inst = InstrumentationRegistry.getInstrumentation()
    inst.uiAutomation.grantRuntimePermission(inst.targetContext.packageName, "android.permission.ACCESS_LOCAL_NETWORK")
}
