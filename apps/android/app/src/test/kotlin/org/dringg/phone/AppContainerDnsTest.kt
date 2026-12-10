package org.dringg.phone

import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.platform.AppIdentity
import org.dringg.app.core.platform.InMemoryPreferences
import org.dringg.app.core.platform.InMemorySecretStore
import org.dringg.app.core.platform.InterfaceKind
import org.dringg.app.core.platform.ManualClock
import org.dringg.app.core.platform.NetworkPathSnapshot
import org.dringg.app.core.presentation.LogSeverity
import org.dringg.app.core.presentation.NetworkSummary
import org.dringg.app.core.state.EngineStatus
import org.dringg.phone.platform.NetworkMonitor
import org.dringg.phone.platform.NetworkReading
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AppContainerDnsTest {
    private class FakeNetworkMonitor(private var current: NetworkReading) : NetworkMonitor {
        @Volatile private var listener: ((NetworkReading) -> Unit)? = null
        override fun readNow(): NetworkReading = current
        override fun start(onChange: (NetworkReading) -> Unit) {
            listener = onChange
            onChange(current)
        }
        override fun stop() { listener = null }
        fun emit(reading: NetworkReading) {
            current = reading
            listener?.invoke(reading)
        }
    }

    private fun reading(
        satisfied: Boolean,
        primary: InterfaceKind?,
        ifaces: Set<String>,
        dns: List<String>,
    ) = NetworkReading(
        snapshot = NetworkPathSnapshot(satisfied, primary, ifaces, supportsIpv4 = satisfied, supportsIpv6 = satisfied),
        dnsServers = dns,
        summary = NetworkSummary(
            connected = satisfied,
            validated = satisfied,
            interfaces = listOfNotNull(primary),
            ipv4 = satisfied,
            ipv6 = satisfied,
            metered = primary == InterfaceKind.Cellular,
            dnsServerCount = dns.size,
        ),
    )

    private fun wifi(dns: List<String>) = reading(true, InterfaceKind.Wifi, setOf("wlan0"), dns)
    private fun cellular(dns: List<String>) = reading(true, InterfaceKind.Cellular, setOf("rmnet0"), dns)
    private fun offline() = reading(false, null, emptySet(), emptyList())

    private fun startContainer(engine: FakeEngine, monitor: FakeNetworkMonitor): AppContainer =
        AppContainer(
            identity = AppIdentity("org.dringg.phone.dns-test"),
            prefs = InMemoryPreferences(),
            secrets = InMemorySecretStore(),
            clock = ManualClock(Timestamp(10_000)),
            engineMode = EngineMode.Injected,
            engineFactory = { event, _ -> engine.setEventSink(event); engine },
            network = monitor,
            networkCoalesceSecs = 0.0,
        )

    private suspend fun awaitCalls(engine: FakeEngine, predicate: (List<String>) -> Boolean) {
        withTimeout(3_000) {
            while (!predicate(engine.calls())) delay(10)
        }
    }

    @Test fun wifiToCellularUpdatesDnsBeforeHandleNetworkChangeAndLogsInfoWithoutRawIps() = runBlocking {
        val engine = FakeEngine()
        val monitor = FakeNetworkMonitor(wifi(listOf("192.0.2.53")))
        val container = startContainer(engine, monitor)
        try {
            container.start()
            withTimeout(3_000) { container.store.stateFlow.first { it.engine == EngineStatus.Running } }
            container.queue.submit { }.await()

            monitor.emit(cellular(listOf("198.51.100.53", "[2001:db8::53]")))
            awaitCalls(engine) { calls -> calls.contains("handleNetworkChange") }

            val calls = engine.calls()
            val setIdx = calls.indexOf("setDnsServers:198.51.100.53,[2001:db8::53]")
            val netIdx = calls.indexOf("handleNetworkChange")
            assertTrue("expected setDnsServers call, got $calls", setIdx >= 0)
            assertTrue("expected handleNetworkChange call, got $calls", netIdx >= 0)
            assertTrue("setDnsServers must run before handleNetworkChange: $calls", setIdx < netIdx)

            val lines = container.logs.lines()
            val info = lines.find { it.severity == LogSeverity.Info && it.message.contains("updated DNS servers (1 -> 2 servers)") }
            assertTrue("expected info log for DNS update, got $lines", info != null)
            val allText = lines.joinToString("\n") { it.message }
            assertFalse(allText.contains("until the app is restarted"))
            assertFalse(allText.contains("198.51.100.53"))
            assertFalse(allText.contains("2001:db8::53"))
        } finally {
            container.shutdownForManualExit()
        }
    }

    @Test fun offlineEmptyDnsListIsSuppressedAndSameDnsDoesNotRedundantlyUpdate() = runBlocking {
        val engine = FakeEngine()
        val monitor = FakeNetworkMonitor(wifi(listOf("192.0.2.53")))
        val container = startContainer(engine, monitor)
        try {
            container.start()
            withTimeout(3_000) { container.store.stateFlow.first { it.engine == EngineStatus.Running } }
            container.queue.submit { }.await()

            monitor.emit(offline())
            container.queue.submit { }.await()
            assertTrue(engine.calls().none { it.startsWith("setDnsServers:") })

            monitor.emit(wifi(listOf("192.0.2.53")))
            awaitCalls(engine) { calls -> calls.contains("handleNetworkChange") }
            assertTrue(engine.calls().none { it.startsWith("setDnsServers:") })
        } finally {
            container.shutdownForManualExit()
        }
    }

    @Test fun startupOfflineThenOnlineUpdatesDnsServers() = runBlocking {
        val engine = FakeEngine()
        val monitor = FakeNetworkMonitor(offline())
        val container = startContainer(engine, monitor)
        try {
            container.start()
            withTimeout(3_000) { container.store.stateFlow.first { it.engine == EngineStatus.Running } }
            container.queue.submit { }.await()

            monitor.emit(wifi(listOf("1.1.1.1", "8.8.8.8")))
            awaitCalls(engine) { calls -> calls.contains("handleNetworkChange") }

            val calls = engine.calls()
            val setIdx = calls.indexOf("setDnsServers:1.1.1.1,8.8.8.8")
            val netIdx = calls.indexOf("handleNetworkChange")
            assertTrue(setIdx >= 0 && netIdx > setIdx)
            assertTrue(container.logs.lines().any {
                it.severity == LogSeverity.Info && it.message.contains("updated DNS servers (0 -> 2 servers)")
            })
        } finally {
            container.shutdownForManualExit()
        }
    }

    @Test fun dnsOnlyChangeOnSameInterfaceTriggersUpdateAndRecovery() = runBlocking {
        val engine = FakeEngine()
        val monitor = FakeNetworkMonitor(wifi(listOf("192.0.2.1")))
        val container = startContainer(engine, monitor)
        try {
            container.start()
            withTimeout(3_000) { container.store.stateFlow.first { it.engine == EngineStatus.Running } }
            container.queue.submit { }.await()

            // Same wlan0 interface and IP families, only DNS servers changed.
            monitor.emit(wifi(listOf("198.51.100.2")))
            awaitCalls(engine) { calls -> calls.contains("handleNetworkChange") }

            val calls = engine.calls()
            val setIdx = calls.indexOf("setDnsServers:198.51.100.2")
            val netIdx = calls.indexOf("handleNetworkChange")
            assertTrue("setDnsServers must precede handleNetworkChange: $calls", setIdx >= 0 && setIdx < netIdx)
            assertEquals(32, container.coordinator.lastPathChangeMask)
        } finally {
            container.shutdownForManualExit()
        }
    }

    @Test fun setDnsServersFailureLogsWarningAndAllowsRetry() = runBlocking {
        val engine = FakeEngine()
        val monitor = FakeNetworkMonitor(wifi(listOf("192.0.2.1")))
        val container = startContainer(engine, monitor)
        try {
            container.start()
            withTimeout(3_000) { container.store.stateFlow.first { it.engine == EngineStatus.Running } }
            container.queue.submit { }.await()

            engine.failOp("setDnsServers", EngineException.fromStatus(2, "engine busy"))
            monitor.emit(wifi(listOf("198.51.100.2")))
            withTimeout(3_000) {
                while (container.logs.lines().none { it.severity == LogSeverity.Warn && it.message.contains("failed to update DNS servers") }) {
                    delay(10)
                }
            }
            val warn = container.logs.lines().last { it.severity == LogSeverity.Warn }
            assertTrue(warn.message.contains("failed to update DNS servers (1 -> 1 servers)"))
            assertFalse(warn.message.contains("198.51.100.2"))

            // Next identical reading retries because the failed update was not recorded as applied.
            monitor.emit(wifi(listOf("198.51.100.2")))
            awaitCalls(engine) { calls -> calls.contains("setDnsServers:198.51.100.2") }
            assertTrue(container.logs.lines().any {
                it.severity == LogSeverity.Info && it.message.contains("updated DNS servers (1 -> 1 servers)")
            })
        } finally {
            container.shutdownForManualExit()
        }
    }
}
