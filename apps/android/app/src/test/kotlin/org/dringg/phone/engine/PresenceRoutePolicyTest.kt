package org.dringg.phone.engine

import kotlinx.coroutines.cancel
import org.dringg.app.core.contacts.Contact
import org.dringg.app.core.contacts.ContactsPresence
import org.dringg.app.core.domain.*
import org.dringg.app.core.engine.FakeEngine
import org.dringg.app.core.platform.NetworkStatus
import org.dringg.phone.AppContainer
import org.junit.Assert.*
import org.junit.Test

class PresenceRoutePolicyTest {
    @Test fun hostedPresenceFailsBeforeNativeSubscriptionWithoutDirectFallback() {
        val policy = PresenceRoutePolicy()
        val account = AccountId(2)
        policy.recorded(account, true)
        var calls = 0
        val error = runCatching { policy.subscribe(account) { calls++; PresenceId(7) } }.exceptionOrNull()
        assertTrue(error is EngineException)
        assertEquals(ErrorKind.InvalidState, (error as EngineException).kind)
        assertEquals(0, calls)
    }

    @Test fun directPassesThroughAndRetiredAccountCannotChangeReplacementCapability() {
        val policy = PresenceRoutePolicy()
        policy.recorded(AccountId(1), true)
        policy.recorded(AccountId(2), true)
        policy.removed(AccountId(1))
        assertEquals(7, policy.subscribe(AccountId(1)) { 7 })
        assertTrue(runCatching { policy.subscribe(AccountId(2)) { 8 } }.isFailure)
        policy.recorded(AccountId(2), false)
        assertEquals(9, policy.subscribe(AccountId(2)) { 9 })
        policy.recorded(AccountId(3), true)
        policy.clear()
        assertEquals(10, policy.subscribe(AccountId(3)) { 10 })
    }

    @Test fun unsupportedHostedContactStaysUnknownAndDirectPresenceStillUsesRealEvents() {
        val policy = PresenceRoutePolicy()
        val engine = object : FakeEngine() {
            override fun subscribePresence(account: AccountId, destination: String): PresenceId =
                policy.subscribe(account) { super.subscribePresence(account, destination) }
        }
        val container = AppContainer.injected(engine, engine::setEventSink)
        try {
            container.holder.target = engine
            engine.setEventSink(container.store::applyEvent)
            container.store.start()
            val profile = StoredAccount(Uuid.of(8), "fixture", "provider.example")
            assertNull(container.store.saveAccount(profile, "fixture-private"))
            val account = container.store.state.profiles.single().engineId!!
            engine.emit(Event.Registration(account, RegistrationState.Registered, 200, "OK"))
            container.store.setNetwork(NetworkStatus.Online)
            policy.recorded(account, true)
            val contact = Contact(Uuid.of(9), "Fixture", "sip:contact@provider.example")
            val presence = ContactsPresence()
            presence.reconcile(container.store, listOf(contact), profile.id, true)
            presence.receive(Event.PresenceChanged(PresenceId(1), account, ContactAvailability.Offline, contact.address, 0, ""))
            assertEquals(ContactAvailability.Unknown, presence.statusesFor(account)[contact.id] ?: ContactAvailability.Unknown)
            assertFalse(engine.calls().any { it.startsWith("subscribePresence:") })
            policy.recorded(account, false)
            presence.clear(container.store)
            presence.reconcile(container.store, listOf(contact), profile.id, true)
            presence.receive(Event.PresenceChanged(PresenceId(1), account, ContactAvailability.Available, contact.address, 0, ""))
            assertEquals(ContactAvailability.Available, presence.statusesFor(account)[contact.id])
            assertEquals(1, engine.calls().count { it.startsWith("subscribePresence:") })
            presence.clear(container.store)
        } finally { container.queue.close(); container.scope.cancel() }
    }
}
