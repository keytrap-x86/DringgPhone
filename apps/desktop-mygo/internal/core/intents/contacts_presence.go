package intents

import (
	"bytes"
	"slices"

	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
)

// MaxContactPresence is the number of contacts whose presence is watched at once.
const MaxContactPresence = 64

// PresenceSnapshot maps a contact id to the presence of the contact.
type PresenceSnapshot map[contacts.Uuid]domain.PresenceState

// PresenceAccount is the engine account presence is watched through: absent unless the engine runs and the network is
// online; the selected profile when dialable, else the first dialable one.
func PresenceAccount(st *state.AppState, selected domain.Option[domain.UUID]) domain.Option[domain.AccountID] {
	if st.Engine != state.EngineRunningStatus() || st.Network != platform.NetworkOnline {
		return domain.None[domain.AccountID]()
	}
	profiles := st.DialableProfiles()
	for _, p := range profiles {
		if selected == domain.Some(p.ID()) {
			return p.EngineID
		}
	}
	if len(profiles) > 0 {
		return profiles[0].EngineID
	}
	return domain.None[domain.AccountID]()
}

type presenceWatch struct {
	address      string
	subscription domain.Option[domain.PresenceID]
	state        domain.PresenceState
}

// ContactsPresence is the set of ephemeral presence watches for the filtered contacts list, meant to run on the
// serial intent queue: not safe for concurrent use (the caller serialises, like Rust's `&mut self`). Events are queued
// behind subscribe calls so an event delivered before subscribe returns is not lost. Reconcile and Clear block on the
// engine (subscribe and unsubscribe), and so can Apply: when the presence revision changed or watching is no longer
// allowed it calls Clear. Run all three on the intent queue, never on the UI goroutine. The zero value is ready.
type ContactsPresence struct {
	account  domain.Option[domain.AccountID]
	revision uint64
	watches  map[contacts.Uuid]*presenceWatch
}

// sortedWatchIDs lists the watch ids in ascending id order (the iteration order of Rust's BTreeMap, which fixes the
// order of subscribe and unsubscribe calls and so the presence ids the engine hands out).
func (c *ContactsPresence) sortedWatchIDs() []contacts.Uuid {
	ids := make([]contacts.Uuid, 0, len(c.watches))
	for id := range c.watches {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b contacts.Uuid) int { return bytes.Compare(a[:], b[:]) })
	return ids
}

// Snapshot is the presence of every watched contact (new watches are Unknown, never guessed Offline).
func (c *ContactsPresence) Snapshot() PresenceSnapshot {
	out := make(PresenceSnapshot, len(c.watches))
	for id, w := range c.watches {
		out[id] = w.state
	}
	return out
}

// Clear unsubscribes every watch that has a subscription (errors ignored) and forgets them all.
func (c *ContactsPresence) Clear(store *Store) {
	for _, id := range c.sortedWatchIDs() {
		if sub, ok := c.watches[id].subscription.Get(); ok {
			_ = store.unsubscribePresence(sub)
		}
	}
	c.watches = nil
	c.account = domain.None[domain.AccountID]()
}

// Reconcile makes the watches match the first MaxContactPresence contacts. Only when active and an account is
// available; all watches are cleared when the account or the presence revision changed. A failed subscribe keeps the
// watch (state Unknown) so a failure does not cause a retry storm.
func (c *ContactsPresence) Reconcile(store *Store, list []contacts.Contact, selected domain.Option[domain.UUID], active bool) {
	st := store.State()
	account := domain.None[domain.AccountID]()
	if active {
		account = PresenceAccount(st, selected)
	}
	if c.account != account || c.revision != st.PresenceRevision {
		c.Clear(store)
	}
	c.revision = st.PresenceRevision
	c.account = account
	acc, ok := account.Get()
	if !ok {
		return
	}
	desired := map[contacts.Uuid]string{}
	for _, ct := range list[:min(len(list), MaxContactPresence)] {
		desired[ct.ID] = ct.Address // a later duplicate id wins, like collecting into a BTreeMap
	}
	for _, id := range c.sortedWatchIDs() {
		w := c.watches[id]
		if addr, in := desired[id]; in && addr == w.address {
			continue
		}
		delete(c.watches, id)
		if sub, ok := w.subscription.Get(); ok {
			_ = store.unsubscribePresence(sub)
		}
	}
	ids := make([]contacts.Uuid, 0, len(desired))
	for id := range desired {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b contacts.Uuid) int { return bytes.Compare(a[:], b[:]) })
	for _, id := range ids {
		if _, exists := c.watches[id]; exists {
			continue
		}
		address := desired[id]
		w := &presenceWatch{address: address, state: domain.PresenceUnknown}
		if sub, err := store.subscribePresence(acc, address); err == nil {
			w.subscription = domain.Some(sub)
		}
		if c.watches == nil {
			c.watches = map[contacts.Uuid]*presenceWatch{}
		}
		c.watches[id] = w
	}
}

// Apply folds a presence event into the watches. When the presence revision changed, or the engine, the network or
// the account no longer allow watching, everything is cleared instead. Blocks on the engine in that case (Clear
// unsubscribes each watch); otherwise it only updates memory.
func (c *ContactsPresence) Apply(store *Store, event domain.Event) {
	st := store.State()
	invalid := false
	if acc, ok := c.account.Get(); ok {
		dialable := false
		for _, p := range st.DialableProfiles() {
			if p.EngineID == domain.Some(acc) {
				dialable = true
				break
			}
		}
		invalid = st.Engine != state.EngineRunningStatus() || st.Network != platform.NetworkOnline || !dialable
	}
	if c.revision != st.PresenceRevision || invalid {
		c.Clear(store)
		c.revision = st.PresenceRevision
		return
	}
	if e, ok := event.(domain.PresenceEvent); ok {
		if c.account != domain.Some(e.Account) {
			return
		}
		for _, w := range c.watches {
			if w.subscription == domain.Some(e.Subscription) {
				w.state = e.State
			}
		}
	}
}
