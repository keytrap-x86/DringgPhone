package org.dringg.phone

import android.os.SystemClock
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.ErrorKind
import org.dringg.app.core.domain.PersistenceStatus
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.platform.AppIdentity
import org.dringg.app.core.platform.InMemoryPreferences
import org.dringg.app.core.platform.InMemorySecretStore
import org.dringg.app.core.presentation.TlsTrustSummary
import org.dringg.app.core.state.EngineStatus
import org.dringg.binding.LogLevel
import org.dringg.phone.engine.NativeEngine
import org.dringg.phone.platform.AndroidClock
import org.dringg.phone.platform.SystemCaBundle
import org.dringg.phone.push.GatewayRoute
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class NativeStartupTest {
    @Test fun nativeContainerAcceptsSystemTrustAndCanRecreateAfterShutdown() {
        assumeTrue("native library not packaged", NativeEngine.isNativeAvailable)
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val scratch = File(context.cacheDir, "startup-${System.nanoTime()}").apply { mkdirs() }
        try {
            repeat(2) {
                var caPath: String? = null
                val container = AppContainer(
                    identity = AppIdentity("org.dringg.phone.startup-test"),
                    prefs = InMemoryPreferences(), secrets = InMemorySecretStore(), clock = AndroidClock,
                    engineMode = EngineMode.Native,
                    engineFactory = { events, logs ->
                        NativeEngine.create(File(scratch, "dringg.sqlite").path, emptyList(), LogLevel.Info,
                            "DringgStartupTest", events, logs, tlsCaFile = caPath, nullAudio = true,
                            gatewayRoute = { config -> if (config.uuid == Uuid.of(42))
                                GatewayRoute("fixture-gateway", "127.0.0.1:9", "fixture-generated", desiredEnabled = false, remoteId = "acc_" + "4".repeat(32)) else null })
                    },
                    tlsTrust = {
                        val trust = SystemCaBundle.export(File(scratch, "tls"))
                        check(trust.usable) { "System trust bundle unavailable" }
                        caPath = trust.path
                        TlsTrustSummary(false, trust.count, trust.exists, "startup-test system trust", null) to trust.path
                    },
                )
                try {
                    container.start()
                    val deadline = SystemClock.elapsedRealtime() + 15_000
                    while (container.store.state.engine == EngineStatus.Starting ||
                        container.store.state.engine == EngineStatus.Running && !container.store.meta.tls.isAvailable) {
                        assertTrue("Timed out waiting for native startup", SystemClock.elapsedRealtime() < deadline)
                        SystemClock.sleep(20)
                    }
                    assertEquals(container.startupFailure?.text, EngineStatus.Running, container.store.state.engine)
                    assertNull(container.startupFailure)
                    assertTrue(container.store.meta.tls.isAvailable)
                    assertTrue(container.store.meta.persistence is PersistenceStatus.Enabled)
                    assertTrue(container.store.state.profiles.isEmpty())
                    assertEquals(0, container.holder.target.historyCount())
                    runBlocking {
                        withTimeout(10_000) {
                            container.queue.submit {
                                val engine = container.holder.target
                                val account = engine.addAccount(AccountConfiguration(
                                    username = "startup-fixture", domain = "127.0.0.1:9", registerOnAdd = false,
                                    uuid = Uuid.of(41),
                                ), password = null)
                                assertTrue(account.raw > 0)
                                assertTrue(!engine.isGatewayRoutedAccount(account))
                                val instance = engine.accountIdentity(account)!!
                                assertTrue(instance.instanceId > 0)
                                engine.removeAccountIfIdle(account)
                                assertNull(engine.accountIdentity(account))
                                val failure = runCatching { engine.removeAccount(account) }.exceptionOrNull()
                                assertTrue(failure is EngineException)
                                assertEquals(ErrorKind.NotFound, (failure as EngineException).kind)
                                val gateway = engine.addAccount(AccountConfiguration(
                                    username = "startup-gateway-fixture", domain = "127.0.0.1:9", registerOnAdd = false,
                                    uuid = Uuid.of(42),
                                ), password = null)
                                assertTrue(engine.isGatewayRoutedAccount(gateway))
                                assertTrue(engine.accountIdentity(gateway)!!.instanceId > instance.instanceId)
                                assertEquals("acc_" + "4".repeat(32), engine.accountIdentity(gateway)!!.gateway!!.accountId)
                                assertEquals("fixture-gateway", engine.accountIdentity(gateway)!!.gateway!!.username)
                                engine.removeAccountIfIdle(gateway)
                                assertTrue(!engine.isGatewayRoutedAccount(gateway))
                                assertTrue(engine.savedAccounts().isEmpty())
                            }.await()
                        }
                    }
                } finally {
                    try {
                        runBlocking { withTimeout(10_000) { container.queue.submit { container.store.shutdown() }.await() } }
                    } finally {
                        container.queue.close()
                        container.scope.cancel()
                    }
                }
            }
        } finally {
            scratch.deleteRecursively()
        }
    }
}
