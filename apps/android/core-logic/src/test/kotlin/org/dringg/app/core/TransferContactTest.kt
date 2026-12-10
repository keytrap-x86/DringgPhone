package org.dringg.app.core

import org.dringg.app.core.contacts.Contact
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.intents.Store
import org.dringg.app.core.intents.StoreConfig
import org.dringg.app.core.intents.TransferContact
import org.dringg.app.core.intents.TransferSheetModel
import org.dringg.app.core.platform.AppIdentity
import org.dringg.app.core.platform.InMemoryPreferences
import org.dringg.app.core.platform.InMemorySecretStore
import org.dringg.app.core.platform.ManualClock
import org.dringg.app.core.state.TransferMode
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class TransferContactTest {
    private val bobMobile = Contact(Uuid.of(1), "Bob Martin", "602", notes = "Mobile\nSecond line")
    private val bobDesk = Contact(Uuid.of(2), "  bob martin ", "604", notes = "Desk")
    private val alice = Contact(Uuid.of(3), "Alice Smith", "601", notes = "")

    @Test fun groupsEntriesByCaseInsensitiveNameAndKeepsAllNumbers() {
        val book = listOf(alice, bobMobile, bobDesk)
        val grouped = TransferContact.group(listOf(bobDesk), book)
        assertEquals(1, grouped.size)
        assertEquals("Bob Martin", grouped[0].name)
        assertTrue(grouped[0].needsNumberChoice)
        assertEquals(listOf(bobMobile, bobDesk), grouped[0].numbers)
    }

    @Test fun numberLabelUsesFirstLineOfNotesWhenPresent() {
        assertEquals("602 \u00B7 Mobile", TransferContact.numberLabel(bobMobile))
        assertEquals("601", TransferContact.numberLabel(alice))
    }

    @Test fun transferSheetModelHandlesMultiNumberSelectionManualOverrideAndModes() {
        val engine = FakeEngine()
        val store = Store(StoreConfig(engine, ManualClock(Timestamp(1_000_000)), InMemorySecretStore(), InMemoryPreferences(), AppIdentity("org.dringg.test")))
        engine.setEventSink(store::applyEvent)
        store.start()
        engine.emit(Event.Registration(AccountId(1), RegistrationState.Registered, 200, "OK"))
        engine.emit(Event.CallStateChanged(CallId(1), AccountId(1), CallState.Active, CallDirection.Incoming, "sip:caller@pbx.example", 200, ""))

        val sheet = TransferSheetModel(CallId(1), "Caller", listOf(alice, bobMobile, bobDesk))
        assertTrue(sheet.hasContacts)
        assertEquals(2, sheet.contactChoices.size)

        // Single-number contact populates destination immediately.
        sheet.selectContact(alice.id)
        assertEquals("601", sheet.destination)
        assertNull(sheet.disabledReason(store.state))

        // Multi-number contact requires explicit number choice.
        sheet.selectContact(bobMobile.id)
        assertEquals("", sheet.destination)
        assertNotNull(sheet.disabledReason(store.state))
        sheet.selectNumber(bobDesk.id)
        assertEquals("604", sheet.destination)
        assertNull(sheet.disabledReason(store.state))

        // Typing manually clears contact selection.
        sheet.destinationChanged("604", "605")
        assertNull(sheet.selectedContact)
        assertEquals("605", sheet.destination)

        // Supervised mode submits via beginSupervisedTransfer.
        sheet.setMode(TransferMode.Supervised)
        assertTrue(sheet.submit(store))
        assertNotNull(store.state.supervisedTransfer)
        assertEquals("605", store.state.supervisedTransfer!!.destination)
    }

    @Test fun manualEntryStaysAvailableWhenContactsFailToLoad() {
        val engine = FakeEngine()
        val store = Store(StoreConfig(engine, ManualClock(Timestamp(1_000_000)), InMemorySecretStore(), InMemoryPreferences(), AppIdentity("org.dringg.test")))
        engine.setEventSink(store::applyEvent)
        store.start()
        engine.emit(Event.CallStateChanged(CallId(1), AccountId(1), CallState.Active, CallDirection.Incoming, "sip:caller@pbx.example", 200, ""))

        val sheet = TransferSheetModel(CallId(1), "Caller")
        sheet.updateContacts(emptyList(), PresentableError("Unavailable", "I/O error"))
        assertFalse(sheet.hasContacts)
        sheet.destinationChanged("", "609")
        assertNull(sheet.disabledReason(store.state))
        assertTrue(sheet.submit(store))
        assertTrue("transfer:1:609" in engine.calls())
    }
}
