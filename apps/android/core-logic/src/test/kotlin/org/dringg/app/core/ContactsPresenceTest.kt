package org.dringg.app.core

import org.dringg.app.core.contacts.Contact
import org.dringg.app.core.contacts.ContactsPresence
import org.dringg.app.core.domain.*
import org.dringg.app.core.platform.NetworkStatus
import org.junit.Assert.*
import org.junit.Test

class ContactsPresenceTest {
    private fun ready() = Rig.started().also {
        assertNull(it.store.saveAccount(stored(1, "1003"), "pw"))
        registered(it, 1)
    }
    private fun contact(n: Long) = Contact(Uuid.of(n), "Contact $n", "$n", "", "")
    private fun event(id: Int, state: ContactAvailability, account: Int = 1) =
        Event.PresenceChanged(PresenceId(id), AccountId(account), state, "sip:600@pbx", 200, "")

    @Test fun registeredAccountStartsUnknownAndOnlyRemoteEventsChangeAvailability() {
        val r = ready()
        val p = ContactsPresence()
        val c = contact(600)
        p.reconcile(r.store, listOf(c), null, true)
        assertEquals(mapOf(c.id to ContactAvailability.Unknown), p.statuses())
        for (state in ContactAvailability.entries) {
            p.receive(event(1, state))
            assertEquals(state, p.statuses()[c.id])
        }
        p.receive(event(99, ContactAvailability.Available))
        p.receive(event(1, ContactAvailability.Available, 2))
        assertEquals(ContactAvailability.InCall, p.statuses()[c.id])
        assertEquals(ContactAvailability.Ringing, ContactAvailability.fromRaw(5))
        assertEquals(ContactAvailability.InCall, ContactAvailability.fromRaw(6))
        assertEquals(ContactAvailability.Unknown, ContactAvailability.fromRaw(100))
    }

    @Test fun capsFilteredRowsAndReconcilesWithoutChurn() {
        val r = ready()
        val p = ContactsPresence()
        val rows = (1L..70L).map(::contact)
        p.reconcile(r.store, rows, null, true)
        assertEquals(64, p.statuses().size)
        assertEquals(64, r.engine.calls().count { it.startsWith("subscribePresence:") })
        p.reconcile(r.store, rows, null, true)
        assertEquals(64, r.engine.calls().count { it.startsWith("subscribePresence:") })
        val remaining = rows.drop(64)
        p.reconcile(r.store, remaining, null, true)
        assertEquals(remaining.map { it.id }.toSet(), p.statuses().keys)
        assertEquals(64, r.engine.calls().count { it.startsWith("unsubscribePresence:") })
        p.receive(event(1, ContactAvailability.Available))
        assertTrue(p.statuses().values.all { it == ContactAvailability.Unknown })
        p.clear(r.store)
        assertTrue(p.statuses().isEmpty())
        assertEquals(70, r.engine.calls().count { it.startsWith("unsubscribePresence:") })
    }

    @Test fun selectedAccountFallbackDisconnectAndAddressEditsClearOldState() {
        val r = ready()
        assertNull(r.store.saveAccount(stored(2, "1004"), "pw"))
        registered(r, 2)
        val p = ContactsPresence()
        val c = contact(600)
        p.reconcile(r.store, listOf(c), Uuid.of(2), true)
        assertTrue("subscribePresence:2:600" in r.engine.calls())
        p.receive(event(1, ContactAvailability.Busy, 2))
        assertEquals(ContactAvailability.Busy, p.statuses()[c.id])
        assertTrue(p.statusesFor(AccountId(1)).isEmpty())
        r.send(Event.Registration(AccountId(2), RegistrationState.Unregistered, 0, ""))
        p.reconcile(r.store, listOf(c), Uuid.of(2), true)
        assertTrue("unsubscribePresence:1" in r.engine.calls())
        assertTrue("subscribePresence:1:600" in r.engine.calls())
        assertEquals(ContactAvailability.Unknown, p.statuses()[c.id])
        p.reconcile(r.store, listOf(c.copy(address = "601")), Uuid.of(2), true)
        assertTrue("unsubscribePresence:2" in r.engine.calls())
        assertTrue("subscribePresence:1:601" in r.engine.calls())
        r.send(Event.Registration(AccountId(1), RegistrationState.Unregistered, 0, ""))
        p.reconcile(r.store, listOf(c), null, true)
        assertTrue(p.statuses().isEmpty())
        registered(r, 1)
        p.reconcile(r.store, listOf(c), null, false)
        assertTrue(p.statuses().isEmpty())
        r.store.shutdown()
        p.reconcile(r.store, listOf(c), null, true)
        assertTrue(p.statuses().isEmpty())
    }

    @Test fun failedSubscriptionDoesNotRetryOnEachRefreshButMayRetryAfterReactivation() {
        val r = ready()
        val p = ContactsPresence()
        val rows = listOf(contact(600))
        r.engine.failOp("subscribePresence", EngineException.fromStatus(7, "unsupported"))
        p.reconcile(r.store, rows, null, true)
        r.engine.failOp("subscribePresence", null)
        repeat(5) { p.reconcile(r.store, rows, null, true) }
        assertTrue(p.statuses().isEmpty())
        assertFalse(r.engine.calls().any { it.startsWith("subscribePresence:") })
        p.reconcile(r.store, rows, null, false)
        p.reconcile(r.store, rows, null, true)
        assertEquals(ContactAvailability.Unknown, p.statuses().values.single())
    }

    @Test fun offlineNetworkClearsRemoteStateEvenWhileRegistrationIsRetained() {
        val r = ready()
        val p = ContactsPresence()
        val rows = listOf(contact(600))
        p.reconcile(r.store, rows, null, true)
        p.receive(event(1, ContactAvailability.Available))
        r.store.setNetwork(NetworkStatus.Offline)
        p.reconcile(r.store, rows, null, true)
        assertTrue(r.store.state.dialableProfiles.isNotEmpty())
        assertTrue(p.statuses().isEmpty())
        assertTrue("unsubscribePresence:1" in r.engine.calls())
        p.receive(event(1, ContactAvailability.Available))
        assertTrue(p.statuses().isEmpty())
        r.store.setNetwork(NetworkStatus.Online)
        p.reconcile(r.store, rows, null, true)
        assertEquals(ContactAvailability.Unknown, p.statuses().values.single())
    }
}
