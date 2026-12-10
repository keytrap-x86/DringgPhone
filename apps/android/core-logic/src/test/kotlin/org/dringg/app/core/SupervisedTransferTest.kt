package org.dringg.app.core

import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.TransferState
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.intents.IntentResult
import org.dringg.app.core.intents.Store
import org.dringg.app.core.intents.StoreConfig
import org.dringg.app.core.platform.AppIdentity
import org.dringg.app.core.platform.InMemoryPreferences
import org.dringg.app.core.platform.InMemorySecretStore
import org.dringg.app.core.platform.ManualClock
import org.dringg.app.core.state.SupervisedTransferPhase
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class SupervisedTransferTest {
    private fun setup(): Pair<FakeEngine, Store> {
        val engine = FakeEngine()
        val store = Store(StoreConfig(engine, ManualClock(Timestamp(1_000_000)), InMemorySecretStore(), InMemoryPreferences(), AppIdentity("org.dringg.test")))
        engine.setEventSink(store::applyEvent)
        store.start()
        engine.emit(Event.Registration(AccountId(1), RegistrationState.Registered, 200, "OK"))
        engine.emit(Event.CallStateChanged(CallId(1), AccountId(1), CallState.Active, CallDirection.Incoming, "sip:caller@pbx.example", 200, ""))
        engine.emit(Event.CallMedia(CallId(1), MediaState.Active, true, "opus"))
        return engine to store
    }

    @Test fun fullAttendedTransferFlowHoldsSourceConsultsCompletesAndHangsUpConsultationOnSuccess() {
        val (engine, store) = setup()

        val begin = store.beginSupervisedTransfer(CallId(1), "602")
        assertTrue(begin is IntentResult.Ok)
        val started = store.state.supervisedTransfer
        assertNotNull(started)
        assertEquals(CallId(1), started!!.sourceId)
        val consultId = started.consultationId!!
        assertEquals(SupervisedTransferPhase.Dialing, started.phase)
        assertFalse(started.canComplete)
        assertTrue(started.canCancel)
        assertTrue("hold:1:true" in engine.calls())
        assertTrue(engine.calls().any { it.startsWith("makeCall:1:602") })

        // Conflicting actions on source call are locked while supervised transfer is active.
        assertTrue(store.hold(CallId(1)) is IntentResult.Err)
        assertTrue(store.switchTo(CallId(1)) is IntentResult.Err)
        assertTrue(store.transfer(CallId(1), "999") is IntentResult.Err)

        // Consultation call answers -> phase becomes Ready and canComplete is true.
        engine.emit(Event.CallStateChanged(consultId, AccountId(1), CallState.Active, CallDirection.Outgoing, "sip:602@pbx.example", 200, ""))
        val ready = store.state.supervisedTransfer!!
        assertEquals(SupervisedTransferPhase.Ready, ready.phase)
        assertTrue(ready.canComplete)

        // Complete transfer calls transferAttended and enters Transferring.
        val complete = store.completeSupervisedTransfer(CallId(1))
        assertTrue(complete is IntentResult.Ok)
        assertTrue("transferAttended:1:${consultId.raw}" in engine.calls())
        assertEquals(SupervisedTransferPhase.Transferring, store.state.supervisedTransfer!!.phase)
        assertFalse(store.state.supervisedTransfer!!.canCancel)
        assertFalse("hangUp:${consultId.raw}" in engine.calls())

        // Confirmed transfer success hangs up consultation call and clears session.
        engine.emit(Event.CallTransfer(AccountId(1), CallId(1), TransferState.Succeeded, 200, "OK"))
        assertTrue("hangUp:${consultId.raw}" in engine.calls())
        assertNull(store.state.supervisedTransfer)
    }

    @Test fun cancelSupervisedTransferHangsUpConsultationAndResumesSource() {
        val (engine, store) = setup()
        assertTrue(store.beginSupervisedTransfer(CallId(1), "602") is IntentResult.Ok)
        val consultId = store.state.supervisedTransfer!!.consultationId!!

        val cancel = store.cancelSupervisedTransfer(CallId(1))
        assertTrue(cancel is IntentResult.Ok)
        assertTrue("hangUp:${consultId.raw}" in engine.calls())
        assertTrue("hold:1:false" in engine.calls())
        assertNull(store.state.supervisedTransfer)
    }

    @Test fun failedTransferMarksFailedWithoutHangingUpConsultationSoUserCanReturn() {
        val (engine, store) = setup()
        assertTrue(store.beginSupervisedTransfer(CallId(1), "602") is IntentResult.Ok)
        val consultId = store.state.supervisedTransfer!!.consultationId!!
        engine.emit(Event.CallStateChanged(consultId, AccountId(1), CallState.Active, CallDirection.Outgoing, "sip:602@pbx.example", 200, ""))
        assertTrue(store.completeSupervisedTransfer(CallId(1)) is IntentResult.Ok)

        engine.emit(Event.CallTransfer(AccountId(1), CallId(1), TransferState.Failed, 503, "Unavailable"))
        val failed = store.state.supervisedTransfer!!
        assertEquals(SupervisedTransferPhase.Failed, failed.phase)
        assertTrue(failed.canCancel)
        assertFalse(failed.canComplete)
        assertFalse("hangUp:${consultId.raw}" in engine.calls())
    }

    @Test fun failedConsultationCallPlacementResumesSourceAndClearsSession() {
        val (engine, store) = setup()
        engine.failNext("makeCall", EngineException.fromStatus(5, "Busy"), 1)

        val result = store.beginSupervisedTransfer(CallId(1), "602")
        assertTrue(result is IntentResult.Err)
        assertNull(store.state.supervisedTransfer)
        assertTrue("hold:1:false" in engine.calls())
    }
}
