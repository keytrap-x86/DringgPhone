//! Ephemeral presence watches for the filtered contacts list, run on the serial intent queue.
//! Events are queued behind subscribe calls so an event delivered before subscribe returns is not lost.
use super::Store;
use crate::contacts::Contact;
use crate::domain::*;
use crate::platform::NetworkStatus;
use crate::state::{AppState, EngineStatus};
use std::collections::BTreeMap;

pub const MAX_CONTACT_PRESENCE: usize = 64;
pub type PresenceSnapshot = BTreeMap<Uuid, PresenceState>;

pub fn presence_account(state: &AppState, selected: Option<Uuid>) -> Option<AccountId> {
    if state.engine != EngineStatus::Running || state.network != NetworkStatus::Online { return None; }
    let profiles = state.dialable_profiles();
    profiles.iter().find(|p| Some(p.id()) == selected).or_else(|| profiles.first()).and_then(|p| p.engine_id)
}


struct Watch {
    address: String,
    subscription: Option<PresenceId>,
    state: PresenceState,
}

#[derive(Default)]
pub struct ContactsPresence {
    account: Option<AccountId>,
    revision: u64,
    watches: BTreeMap<Uuid, Watch>,
}

impl ContactsPresence {
    pub fn snapshot(&self) -> PresenceSnapshot {
        self.watches.iter().map(|(id, watch)| (*id, watch.state)).collect()
    }

    pub fn clear(&mut self, store: &Store) {
        for watch in self.watches.values() {
            if let Some(id) = watch.subscription { let _ = store.unsubscribe_presence(id); }
        }
        self.watches.clear();
        self.account = None;
    }

    pub fn reconcile(&mut self, store: &Store, contacts: &[Contact], selected: Option<Uuid>, active: bool) {
        let state = store.state();
        let account = active.then(|| presence_account(&state, selected)).flatten();
        if self.account != account || self.revision != state.presence_revision { self.clear(store); }
        self.revision = state.presence_revision;
        self.account = account;
        let Some(account) = account else { return };
        let desired: BTreeMap<_, _> = contacts.iter().take(MAX_CONTACT_PRESENCE).map(|c| (c.id, c.address.as_str())).collect();
        let obsolete: Vec<_> = self.watches.iter().filter(|(id, watch)| desired.get(id).copied() != Some(watch.address.as_str())).map(|(id, _)| *id).collect();
        for id in obsolete {
            if let Some(watch) = self.watches.remove(&id) {
                if let Some(subscription) = watch.subscription { let _ = store.unsubscribe_presence(subscription); }
            }
        }
        for (id, address) in desired {
            self.watches.entry(id).or_insert_with(|| Watch {
                address: address.to_string(), subscription: store.subscribe_presence(account, address).ok(), state: PresenceState::Unknown,
            });
        }
    }

    pub fn apply(&mut self, store: &Store, event: &Event) {
        let state = store.state();
        if self.revision != state.presence_revision || self.account.is_some_and(|account| state.engine != EngineStatus::Running || state.network != NetworkStatus::Online
            || !state.dialable_profiles().iter().any(|p| p.engine_id == Some(account))) {
            self.clear(store);
            self.revision = state.presence_revision;
            return;
        }
        if let Event::Presence { subscription, account, state, .. } = event {
            if self.account != Some(*account) { return; }
            for watch in self.watches.values_mut() {
                if watch.subscription == Some(*subscription) { watch.state = *state; }
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::intents::testkit::Rig;

    fn ready() -> Rig {
        let r = Rig::new();
        assert!(r.store.save_account(&StoredAccount::new(Uuid(1), "1001", "pbx.example"), Some("secret")).is_none());
        r.send(Event::Registration { account: AccountId(1), state: RegistrationState::Registered, sip_status: 200, reason: String::new() });
        r
    }
    fn contact(id: u128) -> Contact {
        Contact { id: Uuid(id), name: format!("Contact {id}"), address: format!("{id}"), email: String::new(), notes: String::new() }
    }
    fn event(id: i32, account: i32, state: PresenceState) -> Event {
        Event::Presence { subscription: PresenceId(id), account: AccountId(account), state, remote_uri: "sip:600@pbx.example".into(), sip_status: 200, reason: String::new() }
    }

    #[test]
    fn presence_uses_notifications_and_clears_on_disconnect_without_guessing_offline() {
        let r = ready(); let mut m = ContactsPresence::default(); let c = contact(600);
        m.reconcile(&r.store, std::slice::from_ref(&c), None, true);
        assert_eq!(m.snapshot()[&c.id], PresenceState::Unknown);
        for status in [PresenceState::Available, PresenceState::Busy, PresenceState::Away, PresenceState::Offline, PresenceState::Unknown] {
            m.apply(&r.store, &event(1, 1, status));
            assert_eq!(m.snapshot()[&c.id], status);
        }
        m.apply(&r.store, &event(1, 2, PresenceState::Available));
        assert_eq!(m.snapshot()[&c.id], PresenceState::Unknown, "wrong account ignored");
        r.store.set_network(NetworkStatus::Offline);
        m.apply(&r.store, &event(1, 1, PresenceState::Available));
        assert!(m.snapshot().is_empty());
        assert!(r.engine.db_calls().contains(&"unsubscribePresence:1".to_string()));
    }

    #[test]
    fn edits_filters_and_account_changes_retire_old_watch_ids() {
        let r = ready(); let mut m = ContactsPresence::default(); let mut c = contact(600);
        m.reconcile(&r.store, std::slice::from_ref(&c), None, true);
        m.apply(&r.store, &event(1, 1, PresenceState::Available));
        c.address = "601".into();
        m.reconcile(&r.store, std::slice::from_ref(&c), None, true);
        m.apply(&r.store, &event(1, 1, PresenceState::Available));
        assert_eq!(m.snapshot()[&c.id], PresenceState::Unknown);
        m.apply(&r.store, &event(2, 1, PresenceState::Busy));
        assert_eq!(m.snapshot()[&c.id], PresenceState::Busy);
        assert!(r.store.save_account(&StoredAccount::new(Uuid(2), "1002", "other.example"), Some("secret")).is_none());
        r.send(Event::Registration { account: AccountId(2), state: RegistrationState::Registered, sip_status: 200, reason: String::new() });
        m.reconcile(&r.store, std::slice::from_ref(&c), Some(Uuid(2)), true);
        assert_eq!(m.snapshot()[&c.id], PresenceState::Unknown);
        assert!(r.engine.db_calls().contains(&"subscribePresence:2:601".to_string()));
        m.reconcile(&r.store, &[], Some(Uuid(2)), true);
        assert!(m.snapshot().is_empty());
        m.apply(&r.store, &event(3, 2, PresenceState::Available));
        assert!(m.snapshot().is_empty());
    }

    #[test]
    fn subscriptions_are_bounded_and_failure_does_not_cause_retry_storms() {
        let r = ready(); let mut m = ContactsPresence::default();
        let contacts: Vec<_> = (1..=100).map(contact).collect();
        r.engine.fail_op("subscribePresence", Some(EngineError::new(ErrorKind::Sip, "unsupported")));
        for _ in 0..3 { m.reconcile(&r.store, &contacts, None, true); }
        assert_eq!(r.engine.db_calls().iter().filter(|v| v.starts_with("subscribePresence:")).count(), 64);
        assert_eq!(m.snapshot().len(), 64);
        assert!(m.snapshot().values().all(|s| *s == PresenceState::Unknown));
        m.reconcile(&r.store, &contacts, None, false);
        assert!(m.snapshot().is_empty());
    }
}
