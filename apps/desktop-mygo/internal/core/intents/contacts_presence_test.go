package intents_test

import (
	. "dringgphone/desktop/internal/core/intents"
	"strconv"
	"testing"

	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

func presenceReady(t *testing.T) *Rig {
	r := newRig()
	assertNoErr(t, r.Store.SaveAccount(domain.NewStoredAccount(uuid(1), "1001", "pbx.example"), domain.SomeSecret("secret")), "save")
	r.Send(domain.RegistrationEvent{Account: 1, State: domain.RegistrationRegistered, SipStatus: 200})
	return r
}

func presenceContact(id uint64) contacts.Contact {
	return contacts.Contact{ID: cuuid(id), Name: "Contact " + strconv.FormatUint(id, 10), Address: strconv.FormatUint(id, 10)}
}

func presenceEvent(id, account int32, state domain.PresenceState) domain.Event {
	return domain.PresenceEvent{Subscription: domain.PresenceID(id), Account: domain.AccountID(account), State: state,
		RemoteURI: "sip:600@pbx.example", SipStatus: 200}
}

// Rust: contacts_presence.rs::presence_uses_notifications_and_clears_on_disconnect_without_guessing_offline
// Pins CORE-459, CORE-460, CORE-461.
func TestPresenceUsesNotificationsAndClearsOnDisconnectWithoutGuessingOffline(t *testing.T) {
	r := presenceReady(t)
	var m ContactsPresence
	c := presenceContact(600)
	none := domain.None[domain.UUID]()
	m.Reconcile(r.Store, []contacts.Contact{c}, none, true)
	assertEq(t, m.Snapshot()[c.ID], domain.PresenceUnknown, "new watch is Unknown")
	for _, status := range []domain.PresenceState{domain.PresenceAvailable, domain.PresenceBusy, domain.PresenceAway, domain.PresenceOffline, domain.PresenceUnknown} {
		m.Apply(r.Store, presenceEvent(1, 1, status))
		assertEq(t, m.Snapshot()[c.ID], status, "status")
	}
	m.Apply(r.Store, presenceEvent(1, 2, domain.PresenceAvailable))
	assertEq(t, m.Snapshot()[c.ID], domain.PresenceUnknown, "wrong account ignored")
	r.Store.SetNetwork(platform.NetworkOffline)
	m.Apply(r.Store, presenceEvent(1, 1, domain.PresenceAvailable))
	assertEq(t, len(m.Snapshot()), 0, "cleared")
	assertTrue(t, contains(r.Engine.DBCalls(), "unsubscribePresence:1"), "unsubscribed")
}

// Rust: contacts_presence.rs::edits_filters_and_account_changes_retire_old_watch_ids
// Pins CORE-458, CORE-565.
func TestEditsFiltersAndAccountChangesRetireOldWatchIds(t *testing.T) {
	r := presenceReady(t)
	var m ContactsPresence
	c := presenceContact(600)
	none := domain.None[domain.UUID]()
	m.Reconcile(r.Store, []contacts.Contact{c}, none, true)
	m.Apply(r.Store, presenceEvent(1, 1, domain.PresenceAvailable))
	c.Address = "601"
	m.Reconcile(r.Store, []contacts.Contact{c}, none, true)
	m.Apply(r.Store, presenceEvent(1, 1, domain.PresenceAvailable))
	assertEq(t, m.Snapshot()[c.ID], domain.PresenceUnknown, "old id retired")
	m.Apply(r.Store, presenceEvent(2, 1, domain.PresenceBusy))
	assertEq(t, m.Snapshot()[c.ID], domain.PresenceBusy, "new id")
	assertNoErr(t, r.Store.SaveAccount(domain.NewStoredAccount(uuid(2), "1002", "other.example"), domain.SomeSecret("secret")), "save 2")
	r.Send(domain.RegistrationEvent{Account: 2, State: domain.RegistrationRegistered, SipStatus: 200})
	m.Reconcile(r.Store, []contacts.Contact{c}, domain.Some(uuid(2)), true)
	assertEq(t, m.Snapshot()[c.ID], domain.PresenceUnknown, "account change restarts the watches")
	assertTrue(t, contains(r.Engine.DBCalls(), "subscribePresence:2:601"), "subscribed through account 2")
	m.Reconcile(r.Store, nil, domain.Some(uuid(2)), true)
	assertEq(t, len(m.Snapshot()), 0, "filtered out")
	m.Apply(r.Store, presenceEvent(3, 2, domain.PresenceAvailable))
	assertEq(t, len(m.Snapshot()), 0, "late event ignored")
}

// Rust: contacts_presence.rs::subscriptions_are_bounded_and_failure_does_not_cause_retry_storms
// Pins CORE-458.
func TestSubscriptionsAreBoundedAndFailureDoesNotCauseRetryStorms(t *testing.T) {
	r := presenceReady(t)
	var m ContactsPresence
	var list []contacts.Contact
	for i := uint64(1); i <= 100; i++ {
		list = append(list, presenceContact(i))
	}
	r.Engine.FailOp("subscribePresence", domain.Some(domain.NewEngineError(domain.ErrSip, "unsupported")))
	none := domain.None[domain.UUID]()
	for i := 0; i < 3; i++ {
		m.Reconcile(r.Store, list, none, true)
	}
	assertEq(t, len(hasPrefix(r.Engine.DBCalls(), "subscribePresence:")), 64, "bounded, no retry storm")
	assertEq(t, len(m.Snapshot()), 64, "watches kept")
	for _, s := range m.Snapshot() {
		assertEq(t, s, domain.PresenceUnknown, "unknown")
	}
	m.Reconcile(r.Store, list, none, false)
	assertEq(t, len(m.Snapshot()), 0, "inactive: cleared")
}
