package org.dringg.binding

import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicBoolean

/**
 * BIND-022 (callback lifetime) against the REAL native library. Skipped (assumption) when the module was built without
 * -Pdringg.native=true, so the suite stays green without the core; run it on the emulator once the core is built.
 */
@RunWith(AndroidJUnit4::class)
class EngineLifecycleTest {
    private val config = EngineConfiguration(nullAudio = true, databasePath = ":memory:", logLevel = LogLevel.Debug)

    @Before
    fun requireNative() {
        assumeTrue("native library not packaged (built without -Pdringg.native=true)", DringgEngine.isNativeAvailable)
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
    fun aSecondEngineIsRefused() {
        DringgEngine.create(config).use {
            val err = runCatching { DringgEngine.create(config) }.exceptionOrNull() as DringgException
            assertEquals(StatusCode.AlreadyExists, err.code)
        }
    }
}
