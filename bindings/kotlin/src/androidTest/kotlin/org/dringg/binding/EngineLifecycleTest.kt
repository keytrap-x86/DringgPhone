package org.dringg.binding

import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference

/**
 * BIND-022 against the REAL native library (no SIP server needed): create/destroy, callback lifetime, the threads events
 * and logs arrive on, and the mapping of core failures to [DringgException]. Skipped (assumption) when the module was
 * built without -Pdringg.native=true.
 */
@RunWith(AndroidJUnit4::class)
class EngineLifecycleTest {
    private val config = EngineConfiguration(nullAudio = true, databasePath = ":memory:", logLevel = LogLevel.Debug)

    @Before
    fun requireNative() {
        assumeTrue("native library not packaged (built without -Pdringg.native=true): ${DringgEngine.nativeLoadError}", DringgEngine.isNativeAvailable)
    }

    private fun expectStatus(code: StatusCode, block: () -> Unit): DringgException {
        val e = runCatching(block).exceptionOrNull()
        assertTrue("expected DringgException($code), got $e", e is DringgException)
        assertEquals("status of $e", code, (e as DringgException).code)
        return e
    }

    @Test
    fun abiVersionMatches() {
        assertEquals(DringgEngine.ABI_VERSION, DringgEngine.abiVersion)
        assertTrue(DringgEngine.versionString.isNotEmpty())
    }

    @Test
    fun repeatedCreateDestroyWithEventsAndLogsInFlight() {
        repeat(20) { round ->
            val closed = AtomicBoolean(false)
            val lateCallbacks = CopyOnWriteArrayList<String>()
            val e = DringgEngine.create(
                config,
                onEvent = { if (closed.get()) lateCallbacks += "event $it" },
                onLog = { _, _ -> if (closed.get()) lateCallbacks += "log" },
            )
            // A failing registration produces REG_STATE events and log lines while we tear down.
            e.addAccount(AccountConfiguration(username = "u$round", domain = "127.0.0.1:9", password = "pw"))
            e.close()
            closed.set(true)
            Thread.sleep(20)
            assertTrue("no callback after close: $lateCallbacks", lateCallbacks.isEmpty())
        }
    }

    @Test
    fun eventsArriveInOrderOnTheCoreEventThreadAndLogsOnTheShimLogThread() {
        val rec = EventRecorder()
        val logThreads = CopyOnWriteArrayList<String>()
        val testThread = Thread.currentThread().name
        DringgEngine.create(config, rec.onEvent, onLog = { _, _ -> logThreads += Thread.currentThread().name }).use { e ->
            val id = e.addAccount(AccountConfiguration(username = "events", domain = "127.0.0.1:9", password = "pw"))
            rec.await(10_000, "REG_STATE in progress") { ev ->
                (ev as? Event.Registration)?.takeIf { it.account == id && it.state == RegistrationState.InProgress }
            }
            val threads = rec.all.map { it.thread }.toSet()
            assertEquals("every event on the shim-attached core event thread", setOf("dringg-events"), threads)
            assertFalse(threads.contains(testThread))
        }
        assertTrue("log lines were delivered", logThreads.isNotEmpty())
        assertEquals(setOf("dringg-log"), logThreads.toSet())
    }

    @Test
    fun closeFromTheEventThreadIsDeferredAndCompletes() {
        val closedOn = AtomicReference<String>()
        val done = CountDownLatch(1)
        lateinit var engine: DringgEngine
        engine = DringgEngine.create(config, onEvent = { ev ->
            if (ev is Event.Registration && closedOn.compareAndSet(null, Thread.currentThread().name)) {
                engine.close() // must not deadlock: handed to a new thread
                done.countDown()
            }
        })
        engine.addAccount(AccountConfiguration(username = "closer", domain = "127.0.0.1:9", password = "pw"))
        assertTrue("listener returned after close()", done.await(10, TimeUnit.SECONDS))
        assertEquals("dringg-events", closedOn.get())
        assertTrue(engine.isClosed)
        // The deferred destroy finishes; a new engine can then be created (one engine per process).
        val deadline = System.currentTimeMillis() + 10_000
        var created: DringgEngine? = null
        while (created == null && System.currentTimeMillis() < deadline) {
            created = runCatching { DringgEngine.create(config) }.getOrNull() ?: run { Thread.sleep(100); null }
        }
        assertTrue("engine re-created after the deferred close", created != null)
        created!!.close()
    }

    @Test
    fun coreFailuresMapToStatusAndThreadLocalMessage() {
        DringgEngine.create(config).use { e ->
            val missing = expectStatus(StatusCode.NotFound) { e.hangUp(CallId(4242)) }
            assertTrue("message from dg_last_error_message: ${missing.message}", !missing.message.isNullOrBlank())
            expectStatus(StatusCode.NotFound) { e.makeCall(AccountId(4242), "600") }
            val bad = expectStatus(StatusCode.InvalidArgument) { e.addAccount(AccountConfiguration(username = "", domain = "127.0.0.1")) }
            assertTrue(bad.message!!.isNotBlank())
            expectStatus(StatusCode.InvalidArgument) { e.addAccount(AccountConfiguration(username = "a", domain = "0.0.0.0:5060")) }
            expectStatus(StatusCode.NotFound) { e.deleteSavedAccount("00000000-0000-4000-8000-000000000001") }
        }
        // Configuration errors: dg_engine_create refuses them (status + message), and no engine is left behind.
        val noCa = expectStatus(StatusCode.InvalidArgument) {
            DringgEngine.create(config.copy(enableTls = true, tlsTrustMode = TlsTrustMode.FileOnly))
        }
        assertTrue(noCa.message!!, noCa.message!!.contains("tls_ca_file"))
        val system = expectStatus(StatusCode.InvalidState) {
            DringgEngine.create(config.copy(enableTls = true, tlsTrustMode = TlsTrustMode.System))
        }
        assertTrue("Android has no SYSTEM trust in the core: ${system.message}", system.message!!.isNotBlank())
        val ctx = InstrumentationRegistry.getInstrumentation().targetContext
        val empty = File(ctx.cacheDir, "empty-ca.pem").apply { writeText("") }
        expectStatus(StatusCode.InvalidArgument) {
            DringgEngine.create(config.copy(enableTls = true, tlsCaFile = empty.path))
        }
        expectStatus(StatusCode.InvalidArgument) { DringgEngine.create(config.copy(dnsServers = listOf("dns.example"))) }
        DringgEngine.create(config).close() // still possible: the failed creates left nothing behind
    }

    @Test
    fun aClosedEngineRefusesCalls() {
        val e = DringgEngine.create(config)
        e.close()
        e.close() // idempotent
        expectStatus(StatusCode.InvalidState) { e.historyCount() }
    }

    @Test
    fun persistenceRoundTripInMemory() {
        DringgEngine.create(config).use { e ->
            val uuid = e.saveAccount(SavedAccount(username = "1003", domain = "pbx.example"))
            assertEquals(listOf(uuid), e.savedAccounts().map { it.uuid })
            assertEquals(0, e.historyCount())
            e.deleteSavedAccount(uuid)
            assertTrue(e.savedAccounts().isEmpty())
        }
    }

    @Test
    fun persistenceOnDiskSurvivesARestart() {
        val ctx = InstrumentationRegistry.getInstrumentation().targetContext
        val db = File(ctx.filesDir, "lifecycle-test.sqlite").apply { delete() }
        val uuid = DringgEngine.create(config.copy(databasePath = db.path)).use { it.saveAccount(SavedAccount(username = "1002", domain = "10.0.2.2")) }
        DringgEngine.create(config.copy(databasePath = db.path)).use { e ->
            assertEquals(listOf("1002"), e.savedAccounts().map { it.username })
            assertEquals(uuid, e.savedAccounts().single().uuid)
        }
        db.parentFile!!.listFiles { f -> f.name.startsWith("lifecycle-test.sqlite") }!!.forEach { it.delete() }
    }

    @Test
    fun aSecondEngineIsRefused() {
        DringgEngine.create(config).use {
            val err = runCatching { DringgEngine.create(config) }.exceptionOrNull() as DringgException
            assertEquals(StatusCode.AlreadyExists, err.code)
            assertNotEquals("", err.message)
        }
    }
}
