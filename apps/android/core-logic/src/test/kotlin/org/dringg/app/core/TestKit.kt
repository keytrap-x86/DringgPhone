package org.dringg.app.core

import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.HistoryEntry
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.intents.IntentResult
import org.dringg.app.core.intents.Store
import org.dringg.app.core.intents.StoreConfig
import org.dringg.app.core.platform.AppIdentity
import org.dringg.app.core.platform.InMemoryPreferences
import org.dringg.app.core.platform.InMemorySecretStore
import org.dringg.app.core.platform.ManualClock
import org.junit.Assert.fail

/** A store over fakes (port of intents::testkit::Rig). */
class Rig private constructor() {
    val engine = FakeEngine()
    val secrets = InMemorySecretStore()
    val prefs = InMemoryPreferences()
    val clock = ManualClock(Timestamp.fromSecs(1_000))
    val store = Store(StoreConfig(engine, clock, secrets, prefs, AppIdentity("org.dringg.phone.test")))

    init {
        engine.setEventSink { store.applyEvent(it) }
    }

    fun send(e: Event) = store.applyEvent(e)

    companion object {
        /** NOT started (engine status Starting). */
        fun unstarted() = Rig()

        /** Started: engine running, saved accounts restored. */
        fun started() = Rig().also { it.store.start() }
    }
}

val ACC = AccountId(1)

fun callEv(id: Int, st: CallState, dir: CallDirection, uri: String, status: Int, account: AccountId = ACC) =
    Event.CallStateChanged(CallId(id), account, st, dir, uri, status, "")

fun active(r: Rig, id: Int) {
    r.send(callEv(id, CallState.Active, CallDirection.Outgoing, "sip:600@x", 200))
    r.send(Event.CallMedia(CallId(id), MediaState.Active, true, "opus"))
}

fun registered(r: Rig, acc: Int) =
    r.send(Event.Registration(AccountId(acc), RegistrationState.Registered, 200, "OK"))

fun stored(n: Long, user: String) = StoredAccount(Uuid.of(n), user, "pbx")

/** A call fixture (port of call_card::tests::call). */
fun call(state: CallState) = CallInfo(
    id = CallId(1), account = AccountId(1), direction = CallDirection.Outgoing, remoteUri = "sip:600@pbx", state = state,
)

/** A history fixture (port of history_row::tests::entry). */
fun entry(id: Long) = HistoryEntry(
    id = id,
    direction = CallDirection.Outgoing,
    answered = true,
    missed = false,
    srtp = false,
    endSipStatus = 200,
    startedAt = Timestamp.fromSecs(1_600_000_000),
    answeredAt = Timestamp.fromSecs(1_600_000_000),
    endedAt = Timestamp.fromSecs(1_600_000_012),
    durationSecs = 12.0,
    remoteUri = "sip:600@pbx.example",
    remoteDisplay = "",
    accountUuid = null,
    accountLabel = "1003@pbx.example",
    endReason = "",
    codec = "",
)

fun <T> IntentResult<T>.unwrap(): T = when (this) {
    is IntentResult.Ok -> value
    is IntentResult.Err -> { fail("expected Ok, got $error"); throw AssertionError() }
}

fun <T> IntentResult<T>.unwrapErr(): PresentableError = when (this) {
    is IntentResult.Ok -> { fail("expected Err, got $value"); throw AssertionError() }
    is IntentResult.Err -> error
}
