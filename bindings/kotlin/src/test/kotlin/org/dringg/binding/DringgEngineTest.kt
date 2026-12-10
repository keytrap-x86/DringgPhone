package org.dringg.binding

import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.take
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.async
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.yield
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

/** JVM tests of the Kotlin binding against [FakeNativeBridge] (no native library). Mirrors bindings/swift DringgKitTests. */
class DringgEngineTest {

    private fun engine(
        bridge: FakeNativeBridge = FakeNativeBridge(),
        config: EngineConfiguration = EngineConfiguration(),
        onEvent: ((Event) -> Unit)? = null,
        onLog: ((LogLevel, String) -> Unit)? = null,
    ) = DringgEngine.create(bridge, config, onEvent, onLog)

    private inline fun expectStatus(code: StatusCode, block: () -> Unit): DringgException {
        try {
            block()
        } catch (e: DringgException) {
            assertEquals(code, e.code)
            return e
        }
        fail("expected $code")
        throw AssertionError()
    }

    // ---- enums ------------------------------------------------------------------------------------------------

    @Test
    fun enumsRoundTripAndKeepUnknownValues() {
        for (r in -3..12) {
            assertEquals(r, CallState.fromRaw(r).raw)
            assertEquals(r, MediaState.fromRaw(r).raw)
            assertEquals(r, TransferState.fromRaw(r).raw)
            assertEquals(r, AudioState.fromRaw(r).raw)
            assertEquals(r, PresenceState.fromRaw(r).raw)
            assertEquals(r, Transport.fromRaw(r).raw)
            assertEquals(r, SrtpMode.fromRaw(r).raw)
            assertEquals(r, RegistrationState.fromRaw(r).raw)
            assertEquals(r, CallDirection.fromRaw(r).raw)
            assertEquals(r, LogLevel.fromRaw(r).raw)
            assertEquals(r, StatusCode.fromRaw(r).raw)
        }
        assertEquals(CallState.Active, CallState.fromRaw(5))
        assertEquals(CallState.Unknown(99), CallState.fromRaw(99))
        assertEquals(AudioState.WaitingForSession, AudioState.fromRaw(5))
        assertEquals(StatusCode.Internal, StatusCode.fromRaw(100))
        assertEquals(AudioDeviceSelection.SystemDefault, AudioDeviceSelection.fromRaw(-1))
        assertEquals(AudioDeviceSelection.Device(3), AudioDeviceSelection.fromRaw(3))
    }

    // ---- event decoding ---------------------------------------------------------------------------------------

    @Test
    fun everyEventTypeDecodes() {
        assertEquals(
            Event.Registration(AccountId(1), RegistrationState.Failed, 0, "no answer from the server (nothing received over IPv4)"),
            decodeEvent(raw(1, account = 1, reg = 3, reason = "no answer from the server (nothing received over IPv4)")),
        )
        assertEquals(
            Event.CallStateChanged(CallId(7), AccountId(1), CallState.Incoming, CallDirection.Incoming, "sip:a@b", 0, ""),
            decodeEvent(raw(2, account = 1, call = 7, callState = 2, direction = 1, uri = "sip:a@b")),
        )
        assertEquals(
            Event.CallMedia(CallId(7), MediaState.LocalHold, true, "opus/48000"),
            decodeEvent(raw(3, call = 7, media = 2, srtp = 1, codec = "opus/48000")),
        )
        assertEquals(Event.Dtmf(CallId(7), '#'), decodeEvent(raw(4, call = 7, dtmf = '#'.code)))
        assertEquals(Event.AudioDevicesChanged, decodeEvent(raw(5)))
        assertEquals(
            Event.CallTransfer(AccountId(1), CallId(7), TransferState.Failed, 486, "Busy Here"),
            decodeEvent(raw(6, account = 1, call = 7, transfer = 5, sip = 486, reason = "Busy Here")),
        )
        assertEquals(Event.HistoryChanged, decodeEvent(raw(7)))
        assertEquals(Event.AudioStateChanged(AudioState.Failed, "device busy"), decodeEvent(raw(8, audio = 3, reason = "device busy")))
        assertEquals(Event.AudioStateChanged(AudioState.Open, null), decodeEvent(raw(8, audio = 2)))
        assertEquals(Event.Unknown(42), decodeEvent(raw(42)))
    }

    @Test
    fun fieldsAnOlderCoreDidNotSetDecodeToNone() {
        // The shim passes 0 for fields beyond the core's struct_size: transfer/audio state then read as "none".
        assertEquals(TransferState.None, (decodeEvent(raw(6, call = 1)) as Event.CallTransfer).state)
        assertEquals(AudioState.None, (decodeEvent(raw(8)) as Event.AudioStateChanged).state)
        val unknown = decodeEvent(raw(2, callState = 77, direction = 9)) as Event.CallStateChanged
        assertEquals(CallState.Unknown(77), unknown.state)
        assertEquals(CallDirection.Unknown(9), unknown.direction)
        assertEquals("", unknown.remoteUri)
    }

    @Test
    fun stringsAreRealUtf8AndInvalidBytesAreRepaired() {
        val emoji = "Al\uD83D\uDE00ce" // a supplementary character: invalid in JNI's modified UTF-8, fine here
        val e = decodeEvent(raw(2, uri = "\"$emoji\" <sip:a@b>")) as Event.CallStateChanged
        assertEquals("\"$emoji\" <sip:a@b>", e.remoteUri)
        val broken = RawEvent(1, 1, 0, 3, 0, 0, 0, 0, 0, 0, null, byteArrayOf('o'.code.toByte(), 0xC3.toByte()), null, 0, 0)
        assertEquals("o\uFFFD", (decodeEvent(broken) as Event.Registration).reason)
    }

    // ---- lifecycle --------------------------------------------------------------------------------------------

    @Test
    fun trustModeIsPassedAsIsWithTlsOrACaFile() {
        val b = FakeNativeBridge()
        engine(b, EngineConfiguration(enableTls = true, tlsCaFile = "/data/ca.pem")).close()
        assertEquals(TlsTrustMode.FileOnly.raw, b.createArgs["trust"])
        val b2 = FakeNativeBridge()
        engine(b2, EngineConfiguration(enableTls = true, tlsTrustMode = TlsTrustMode.System)).close()
        assertEquals(TlsTrustMode.System.raw, b2.createArgs["trust"])
    }

    @Test
    fun createPassesConfigurationAndFailuresCarryStatusAndMessage() {
        val b = FakeNativeBridge()
        val e = engine(b, EngineConfiguration(dnsServers = listOf("192.0.2.53", "[2001:db8::53]:5353"), databasePath = ""))
        assertEquals("192.0.2.53,[2001:db8::53]:5353", b.createArgs["dns"])
        assertNull("an empty database path disables persistence", b.createArgs["db"])
        assertEquals("without TLS and CA file the (irrelevant) mode is SYSTEM", TlsTrustMode.System.raw, b.createArgs["trust"])
        val second = expectStatus(StatusCode.AlreadyExists) { engine(b) }
        assertTrue(second.message!!.contains("already exists"))
        e.close()
        val b2 = FakeNativeBridge().apply { failNext["engineCreate"] = 8 to "database is newer than this core" }
        val err = expectStatus(StatusCode.Storage) { engine(b2) }
        assertEquals("database is newer than this core", err.message)
        expectStatus(StatusCode.InvalidArgument) { engine(FakeNativeBridge(), EngineConfiguration(udpPort = 70000)) }
    }

    @Test
    fun missingNativeLibraryIsAnInvalidStateNotACrash() {
        val e = expectStatus(StatusCode.InvalidState) { engine(FakeNativeBridge(isAvailable = false)) }
        assertTrue(e.message!!.contains("not part of this build"))
    }

    @Test
    fun closeIsIdempotentAndLaterCallsThrowInvalidState() {
        val b = FakeNativeBridge()
        val e = engine(b)
        e.close()
        e.close()
        assertEquals(1, b.destroyCount)
        assertTrue(e.isClosed)
        expectStatus(StatusCode.InvalidState) { e.makeCall(AccountId(1), "600") }
        expectStatus(StatusCode.InvalidState) { e.history(limit = 1) }
        // A new engine may be created after close.
        engine(b).close()
        assertEquals(2, b.destroyCount)
    }

    @Test
    fun closeFromTheEventThreadIsDeferredToAnotherThread() {
        val b = FakeNativeBridge()
        val closed = CountDownLatch(1)
        lateinit var e: DringgEngine
        e = engine(b, onEvent = { ev ->
            if (ev is Event.HistoryChanged) {
                e.close() // the core refuses destroy on its event thread: the binding hops
                closed.countDown()
            }
        })
        val eventThread = Thread { b.emit(raw(7)) }
        eventThread.start()
        eventThread.join(2000)
        assertTrue(closed.await(2, TimeUnit.SECONDS))
        val deadline = System.currentTimeMillis() + 2000
        while (b.destroyCount == 0 && System.currentTimeMillis() < deadline) Thread.sleep(5)
        assertEquals(1, b.destroyCount)
    }

    @Test
    fun aListenerCallingTheEngineDuringCloseGivesUpInsteadOfDeadlocking() {
        val b = FakeNativeBridge()
        val e = engine(b)
        val readerStarted = CountDownLatch(1)
        // Simulate close() holding the write lock while another thread wants the engine.
        val lockField = DringgEngine::class.java.getDeclaredField("lock").apply { isAccessible = true }
        val rw = lockField.get(e) as java.util.concurrent.locks.ReentrantReadWriteLock
        rw.writeLock().lock()
        var outcome: Throwable? = null
        val t = Thread {
            readerStarted.countDown()
            outcome = runCatching { e.handleNetworkChange() }.exceptionOrNull()
        }
        t.start()
        readerStarted.await()
        Thread.sleep(50)
        val closingField = DringgEngine::class.java.getDeclaredField("closing").apply { isAccessible = true }
        (closingField.get(e) as java.util.concurrent.atomic.AtomicBoolean).set(true)
        t.join(2000)
        rw.writeLock().unlock()
        assertFalse(t.isAlive)
        assertEquals(StatusCode.InvalidState, (outcome as DringgException).code)
    }

    // ---- events -----------------------------------------------------------------------------------------------

    @Test
    fun listenerSeesEveryEventInOrderAndItsExceptionsAreContained() {
        val b = FakeNativeBridge()
        val seen = mutableListOf<Event>()
        val e = engine(b, onEvent = { ev ->
            seen += ev
            if (ev is Event.Dtmf) throw IllegalStateException("listener bug")
        })
        b.emit(raw(1, account = 1, reg = 1))
        b.emit(raw(4, call = 3, dtmf = '5'.code))
        b.emit(raw(1, account = 1, reg = 2, sip = 200, reason = "OK"))
        assertEquals(3, seen.size)
        assertEquals(RegistrationState.Registered, (seen[2] as Event.Registration).state)
        assertEquals(1, e.listenerFailureCount)
        e.close()
    }

    @Test
    fun sharedFlowDeliversToCollectors() = runBlocking {
        val b = FakeNativeBridge()
        val e = engine(b)
        val collected = async { e.events.take(2).toList() }
        withTimeout(2000) { while (e.eventCollectors == 0) yield() }
        b.emit(raw(7))
        b.emit(raw(5))
        assertEquals(listOf(Event.HistoryChanged, Event.AudioDevicesChanged), withTimeout(2000) { collected.await() })
        assertEquals(0, e.droppedEvents)
        val first = async { e.events.first() }
        withTimeout(2000) { while (e.eventCollectors == 0) yield() }
        b.emit(raw(1, account = 2, reg = 2))
        assertEquals(AccountId(2), (withTimeout(2000) { first.await() } as Event.Registration).account)
        e.close()
    }

    @Test
    fun logLinesReachTheHandlerDecoded() {
        val b = FakeNativeBridge()
        val lines = mutableListOf<Pair<LogLevel, String>>()
        val e = engine(b, onLog = { l, m -> lines += l to m })
        b.logSink!!.onLog(2, "REGISTER timed out".encodeToByteArray())
        b.logSink!!.onLog(9, null)
        assertEquals(listOf(LogLevel.Warn to "REGISTER timed out", LogLevel.Unknown(9) to ""), lines)
        e.close()
        assertNull("no sink without a handler", FakeNativeBridge().also { engine(it).close() }.logSink)
    }

    // ---- intents ----------------------------------------------------------------------------------------------

    @Test
    fun callsMapToTheAbiAndThePasswordIsWiped() {
        val b = FakeNativeBridge()
        val e = engine(b)
        val acc = e.addAccount(
            AccountConfiguration(
                username = "1003", domain = "pbx.example", password = "hunter2", transport = Transport.Tcp,
                uuid = "0A1B2C3D-0000-4000-8000-000000000001",
            ),
        )
        assertEquals(AccountId(1), acc)
        assertEquals(listOf<String?>("hunter2"), b.passwords)
        assertTrue("the binding wipes its copy", b.lastPasswordArray!!.all { it == 0.toByte() })
        val call = e.makeCall(acc, "600")
        assertEquals(CallId(10), call)
        e.answer(call)
        e.setHold(true, call)
        e.setMute(true, call)
        e.sendDtmf("12#", call)
        e.transfer(call, "602")
        e.hangUp(call)
        e.setRegistered(false, acc)
        e.handleNetworkChange()
        e.removeAccount(acc)
        assertEquals(CallStatistics(1, 2, 3, 4, 5, 6), e.statistics(call))
        assertEquals(
            listOf(
                "engineCreate", "accountAdd:1003@pbx.example:t1:uuid=0a1b2c3d-0000-4000-8000-000000000001",
                "callMake:1:600", "answer:10", "hold:10:true", "mute:10:true", "dtmf:10:12#", "transfer:10:602",
                "hangup:10:0", "setRegistered:1:false", "handleNetworkChange", "accountRemove:1", "stats:10",
            ),
            b.log.toList(),
        )
        e.close()
    }

    @Test
    fun errorsCarryTheThreadLocalMessageAndNulsAreRefused() {
        val b = FakeNativeBridge()
        val e = engine(b)
        b.failNext["callMake"] = 1 to "invalid destination"
        val err = expectStatus(StatusCode.InvalidArgument) { e.makeCall(AccountId(1), "bad dest") }
        assertEquals("invalid destination", err.message)
        expectStatus(StatusCode.InvalidArgument) { e.makeCall(AccountId(1), "60\u00000") }
        expectStatus(StatusCode.InvalidArgument) { e.addAccount(AccountConfiguration("u", "d", uuid = "not-a-uuid")) }
        expectStatus(StatusCode.InvalidState) { e.setAudioSessionActive(true) }
        assertFalse(AccountConfiguration("u", "d", password = "hunter2").toString().contains("hunter2"))
        e.close()
    }

    // ---- saved accounts ---------------------------------------------------------------------------------------

    @Test fun atomicIdleRemovalMapsNativeBusyWithoutFallingBackToDestructiveRemoval() {
        val bridge = FakeNativeBridge()
        val engine = engine(bridge)
        val account = engine.addAccount(AccountConfiguration("alice", "example.test"))
        bridge.failNext["accountRemoveIfIdle"] = 2 to "Account has a live call"
        expectStatus(StatusCode.InvalidState) { engine.removeAccountIfIdle(account) }
        assertFalse(bridge.log.any { it.startsWith("accountRemove:") })
        engine.removeAccountIfIdle(account)
        assertTrue(bridge.log.contains("accountRemoveIfIdle:${account.raw}"))
        engine.close()
    }

    @Test
    fun savedAccountsRoundTripWithoutTruncation() {
        val b = FakeNativeBridge()
        val e = engine(b)
        val uuid = e.saveAccount(SavedAccount(username = "1003", domain = "pbx", transport = Transport.Tls, sortOrder = 2))
        assertTrue(uuid.matches(Regex("[0-9a-f-]{36}")))
        e.saveAccount(SavedAccount(uuid = "AAAAAAAA-0000-4000-8000-000000000000", username = "a", domain = "d", sortOrder = 1))
        val all = e.savedAccounts()
        assertEquals(listOf("a", "1003"), all.map { it.username })
        assertEquals("aaaaaaaa-0000-4000-8000-000000000000", all[0].uuid)
        assertEquals(Transport.Tls, all[1].transport)
        assertEquals(1000L, all[0].createdAt)
        // Field limits are bytes: 127 fit, 128 do not; a multi-byte character counts double.
        e.saveAccount(SavedAccount(username = "u".repeat(127), domain = "d"))
        expectStatus(StatusCode.InvalidArgument) { e.saveAccount(SavedAccount(username = "u".repeat(128), domain = "d")) }
        expectStatus(StatusCode.InvalidArgument) { e.saveAccount(SavedAccount(username = "\u00E9".repeat(64), domain = "d")) }
        expectStatus(StatusCode.InvalidArgument) { e.saveAccount(SavedAccount(username = "u", domain = "d".repeat(256))) }
        expectStatus(StatusCode.InvalidArgument) { e.saveAccount(SavedAccount(username = "u\u0000", domain = "d")) }
        expectStatus(StatusCode.InvalidArgument) { e.saveAccount(SavedAccount(uuid = "xyz", username = "u", domain = "d")) }
        e.deleteSavedAccount("AAAAAAAA-0000-4000-8000-000000000000")
        expectStatus(StatusCode.NotFound) { e.deleteSavedAccount("aaaaaaaa-0000-4000-8000-000000000000") }
        e.close()
    }

    @Test
    fun readingToleratesAListThatShrinks() {
        val b = FakeNativeBridge()
        val e = engine(b)
        repeat(3) { e.saveAccount(SavedAccount(username = "u$it", domain = "d", sortOrder = it)) }
        b.shrinkSavedTo = 1
        assertEquals(1, e.savedAccounts().size)
        e.close()
    }

    // ---- history and audio ------------------------------------------------------------------------------------

    @Test
    fun historyPagesFromTheNewestAndStopsAtTheEnd() {
        val b = FakeNativeBridge()
        val e = engine(b)
        for (id in 5L downTo 1L) {
            b.history += HistoryEntry(
                id, CallDirection.Incoming, answered = false, missed = true, srtp = false, endSipStatus = 487,
                startedAt = 1000 * id, answeredAt = null, endedAt = 1000 * id + 5, durationMs = 0,
                remoteUri = "sip:$id@x", remoteDisplay = "", accountUuid = null, accountLabel = "1003@x",
                endReason = "Request Terminated", codec = "",
            )
        }
        assertEquals(5, e.historyCount())
        assertEquals(listOf(5L, 4L), e.history(0, 2).map { it.id })
        assertEquals(listOf(2L, 1L), e.history(3, 10).map { it.id })
        assertEquals(emptyList<HistoryEntry>(), e.history(5, 10))
        assertEquals(emptyList<HistoryEntry>(), e.history(0, 0))
        assertEquals(listOf(5L, 4L, 3L, 2L, 1L), e.history(0, HISTORY_MAX_ROWS + 999).map { it.id })
        assertTrue(b.log.contains("historyList:0:$HISTORY_MAX_ROWS"))
        val row = e.history(0, 1).single()
        assertTrue(row.missed && !row.answered)
        assertNull(row.answeredAt)
        assertNull(row.accountUuid)
        expectStatus(StatusCode.InvalidArgument) { e.history(-1, 1) }
        e.deleteHistoryEntry(3)
        expectStatus(StatusCode.NotFound) { e.deleteHistoryEntry(3) }
        e.clearHistory()
        assertEquals(0, e.historyCount())
        e.close()
    }

    @Test
    fun audioDevicesAndSelection() {
        val b = FakeNativeBridge()
        b.devices += AudioDevice(0, "Built-in mic", "Oboe", 1, 0, true, false)
        b.devices += AudioDevice(1, "Speaker", "Oboe", 0, 2, false, true)
        val e = engine(b)
        assertEquals(listOf("Built-in mic", "Speaker"), e.audioDevices().map { it.name })
        e.setAudioDevices(AudioDeviceSelection.Device(0), AudioDeviceSelection.SystemDefault)
        assertArrayEquals(intArrayOf(0, -1), b.selected)
        assertEquals(AudioDeviceSelection.Device(0) to AudioDeviceSelection.SystemDefault, e.selectedAudioDevices())
        e.refreshAudioDevices()
        assertNotNull(b.log.find { it == "refreshDevices" })
        e.close()
    }

    @Test
    fun setDnsServersForwardsCommaSeparatedListAndValidatesInput() {
        val b = FakeNativeBridge()
        val e = engine(b)
        e.setDnsServers(listOf("1.1.1.1", "[2606:4700:4700::1111]"))
        assertTrue(b.log.contains("setDnsServers:1.1.1.1,[2606:4700:4700::1111]"))

        expectStatus(StatusCode.InvalidArgument) { e.setDnsServers(emptyList()) }

        b.failNext["setDnsServers"] = StatusCode.InvalidArgument.raw to "dns_servers: bad literal"
        val err = expectStatus(StatusCode.InvalidArgument) { e.setDnsServers(listOf("not-an-ip")) }
        assertTrue(err.message!!.contains("bad literal"))

        b.failNext["setDnsServers"] = StatusCode.InvalidState.raw to "system resolver is active"
        expectStatus(StatusCode.InvalidState) { e.setDnsServers(listOf("8.8.8.8")) }

        e.close()
        expectStatus(StatusCode.InvalidState) { e.setDnsServers(listOf("8.8.8.8")) }
    }

    @Test
    fun transferAttendedForwardsCallIdsAndErrors() {
        val b = FakeNativeBridge()
        val e = engine(b)
        e.transferAttended(CallId(10), CallId(11))
        assertTrue("transferAttended:10:11" in b.log)
        b.failNext["callTransferAttended"] = StatusCode.InvalidState.raw to "consultation call is not active"
        val err = expectStatus(StatusCode.InvalidState) { e.transferAttended(CallId(10), CallId(12)) }
        assertTrue(err.message!!.contains("consultation call is not active"))
        e.close()
        expectStatus(StatusCode.InvalidState) { e.transferAttended(CallId(10), CallId(11)) }
    }
}
