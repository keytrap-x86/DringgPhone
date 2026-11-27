package org.dringg.phone

import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.platform.AppIdentity
import org.dringg.app.core.platform.InMemoryPreferences
import org.dringg.app.core.platform.InMemorySecretStore
import org.dringg.app.core.platform.ManualClock
import org.dringg.app.core.state.EngineStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AppContainerStartupTest {
    @Test fun manualExitBeforeStartSuppressesEngineCreationAndReentry() = runBlocking {
        val created = AtomicInteger()
        val container = AppContainer(AppIdentity("org.dringg.phone.exit-test"), InMemoryPreferences(), InMemorySecretStore(),
            ManualClock(Timestamp(0)), EngineMode.Injected, { _, _ -> created.incrementAndGet(); FakeEngine() })
        container.beginManualExit()
        container.start()
        container.shutdownForManualExit()
        assertEquals(0, created.get())
        assertEquals(EngineStatus.Stopped, container.store.state.engine)
        container.start()
        assertEquals(0, created.get())
    }

    @Test fun engineCreationCompletingAfterManualExitNeverRestoresAccounts() = runBlocking {
        val entered = CountDownLatch(1)
        val release = CountDownLatch(1)
        val engine = FakeEngine()
        val container = AppContainer(AppIdentity("org.dringg.phone.exit-test"), InMemoryPreferences(), InMemorySecretStore(),
            ManualClock(Timestamp(0)), EngineMode.Injected, { _, _ -> entered.countDown(); release.await(3, TimeUnit.SECONDS); engine })
        try {
            container.start()
            assertTrue(entered.await(3, TimeUnit.SECONDS))
            container.beginManualExit()
            release.countDown()
            withTimeout(3_000) { while (engine.shutdownCount == 0) kotlinx.coroutines.delay(10) }
            assertTrue(engine.addedConfigs().isEmpty())
            assertEquals(EngineStatus.Stopped, container.store.state.engine)
        } finally { release.countDown(); container.shutdownForManualExit() }
    }

    @Test fun manualExitShutsNativeEngineOnceAndPreservesSavedAccountsAndPasswords() = runBlocking {
        val engine = FakeEngine()
        val secrets = InMemorySecretStore()
        val container = AppContainer(AppIdentity("org.dringg.phone.exit-test"), InMemoryPreferences(), secrets,
            ManualClock(Timestamp(0)), EngineMode.Injected, { event, _ -> engine.setEventSink(event); engine })
        container.start()
        withTimeout(3_000) { container.store.stateFlow.first { it.engine == EngineStatus.Running } }
        val account = StoredAccount(Uuid.of(1), "alice", "provider.example")
        container.queue.submit { container.store.saveAccount(account, "provider-fixture") }.await()
        container.shutdownForManualExit()
        container.start()
        assertEquals(1, engine.shutdownCount)
        assertEquals(account.username, container.store.state.profiles.single().settings.username)
        assertEquals("provider-fixture", secrets.password(account.id))
        assertEquals(EngineStatus.Stopped, container.store.state.engine)
    }

    @Test fun trustPreparationFailureIsVisibleAndDoesNotCreateEngineOrLogMessage() = runBlocking {
        val created = AtomicInteger()
        val container = AppContainer(
            identity = AppIdentity("org.dringg.phone.startup-test"),
            prefs = InMemoryPreferences(), secrets = InMemorySecretStore(), clock = ManualClock(Timestamp(0)),
            engineMode = EngineMode.Injected,
            engineFactory = { _, _ -> created.incrementAndGet(); FakeEngine() },
            tlsTrust = { throw SecurityException("private-trust-input") },
        )
        try {
            container.start()
            val state = withTimeout(5_000) { container.store.stateFlow.first { it.engine is EngineStatus.Failed } }
            assertEquals(0, created.get())
            assertTrue(requireNotNull(container.startupFailure).text.contains("stage=tls-trust"))
            assertTrue((state.engine as EngineStatus.Failed).error.detail.contains("java.lang.SecurityException"))
            assertFalse(container.logs.lines().joinToString { it.message }.contains("private-trust-input"))
        } finally {
            container.queue.close()
            container.scope.cancel()
        }
    }
}
