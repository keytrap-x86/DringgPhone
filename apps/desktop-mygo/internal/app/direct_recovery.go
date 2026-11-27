package app

import (
	"sync"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/realtime"
)

// Recovery tokens never contain credentials and never use a global revision as
// a registration trigger. Each enabled direct native identity earns a baseline
// first; only a later per-provider withdrawal epoch can create pending work.
type directRecoveryIdentity struct {
	settings domain.StoredAccount
	engine   domain.AccountID
	config   state.AccountSummary
}
type directRecoveryEntry struct {
	identity     directRecoveryIdentity
	remote       string
	installation string
	seen         uint64
	pending      domain.Option[uint64]
}
type directRecoveryState struct {
	mu         sync.Mutex
	entries    map[domain.UUID]*directRecoveryEntry
	latest     realtime.DirectRecoveryObservation
	validUntil time.Time
	queued     bool
}

func recoveryIdentity(st *state.AppState, id domain.UUID) (directRecoveryIdentity, bool) {
	if st.Engine.Kind != state.EngineRunning {
		return directRecoveryIdentity{}, false
	}
	for _, p := range st.Profiles {
		if p.ID() != id || !p.Settings.Enabled || p.PasswordRequired {
			continue
		}
		eid, ok := p.EngineID.Get()
		if !ok {
			return directRecoveryIdentity{}, false
		}
		a, ok := st.Accounts[eid]
		if !ok {
			return directRecoveryIdentity{}, false
		}
		config, ok := a.Config.Get()
		// Hosted native rewrites differ from the saved provider settings.
		if !ok || config != state.AccountSummaryFromConfig(p.Settings.Configuration()) {
			return directRecoveryIdentity{}, false
		}
		return directRecoveryIdentity{settings: p.Settings, engine: eid, config: config}, true
	}
	return directRecoveryIdentity{}, false
}

// Store notifications retain every intermediate transition. Reset a deleted or
// replaced incarnation here, before a coalesced final state could look identical
// again (for example a native handle reused after delete/recreate).
func (c *Core) invalidateDirectRecoveryIdentity(old, cur *state.AppState) {
	r := &c.directRecovery
	r.mu.Lock()
	for id := range r.entries {
		before, had := recoveryIdentity(old, id)
		after, has := recoveryIdentity(cur, id)
		if !had || !has || before != after {
			delete(r.entries, id)
		}
	}
	r.mu.Unlock()
}

// observeDirectRecovery runs under the realtime publication mutex. It takes no
// gateway/engine lock, reads no secrets and only schedules the serial SLOW lane.
func (c *Core) observeDirectRecovery(update realtime.DirectRecoveryObservation) {
	if c.quitting.Load() {
		return
	}
	st := c.store.State()
	r := &c.directRecovery
	r.mu.Lock()
	update.View = update.View.Clone()
	r.latest = update
	r.validUntil = c.deps.Now().Add(time.Duration(min(update.View.ValidForMs, 3000)) * time.Millisecond)
	if r.entries == nil {
		r.entries = map[domain.UUID]*directRecoveryEntry{}
	}
	if update.View.Connected && update.NativeRevision == st.PresenceRevision {
		present := map[domain.UUID]bool{}
		if observation, ok := update.View.Observation.Get(); ok {
			for _, link := range update.View.Links {
				id, valid := domain.ParseUUID(link.ClientAccountID).Get()
				if !valid || link.Mode != "direct" {
					continue
				}
				identity, valid := recoveryIdentity(st, id)
				if !valid {
					continue
				}
				for _, account := range observation.Accounts {
					if account.AccountID != link.ID {
						continue
					}
					epoch, valid := account.DirectRegistrationEpoch.Get()
					if !valid {
						continue
					}
					present[id] = true
					e := r.entries[id]
					own, hasOwn := update.View.InstallationID.Get()
					master, hasMaster := account.Master.Get()
					self := hasOwn && hasMaster && master.InstallationID == own
					if e == nil || e.remote != link.ID || e.identity != identity || e.installation != own {
						r.entries[id] = &directRecoveryEntry{identity: identity, remote: link.ID, installation: own, seen: epoch}
					} else if epoch < e.seen {
						// Backend restore/reset earns a new baseline, never a storm.
						e.seen, e.pending = epoch, domain.None[uint64]()
					} else if epoch > e.seen {
						e.seen, e.pending = epoch, domain.None[uint64]()
						if self {
							e.pending = domain.Some(epoch)
						}
					} else if !self {
						// A new owner takes responsibility; returning to self
						// later at the same epoch must not reuse an old retry.
						e.pending = domain.None[uint64]()
					}
				}
			}
		}
		for id := range r.entries {
			if !present[id] {
				delete(r.entries, id)
			}
		}
	}
	r.mu.Unlock()
	c.kickDirectRecovery()
}

// eligible is called with recovery.mu held. A fresh self-master observation is
// required again at execution, not only when the withdrawal hint arrived.
func (c *Core) recoveryEligible(st *state.AppState, id domain.UUID, e *directRecoveryEntry) bool {
	r := &c.directRecovery
	if e.pending.IsNone() || !r.latest.RoutingReady || st.Network != platform.NetworkOnline || c.quitting.Load() || c.acct.busy(id) || r.latest.NativeRevision != st.PresenceRevision || !c.deps.Now().Before(r.validUntil) {
		return false
	}
	v := r.latest.View
	if !v.Connected || !v.Enrolled || v.InstallationID.IsNone() {
		return false
	}
	o, ok := v.Observation.Get()
	if !ok {
		return false
	}
	linked := false
	for _, l := range v.Links {
		if l.ClientAccountID == id.String() && l.ID == e.remote && l.Mode == "direct" {
			linked = true
			break
		}
	}
	if !linked {
		return false
	}
	for _, a := range o.Accounts {
		if a.AccountID != e.remote || a.DirectRegistrationEpoch != e.pending {
			continue
		}
		master, ok := a.Master.Get()
		if !ok || domain.Some(master.InstallationID) != v.InstallationID {
			return false
		}
		for _, call := range st.LiveCalls() {
			if call.Account == domain.Some(e.identity.engine) || call.Account.IsNone() {
				return false
			}
		}
		return true
	}
	return false
}

// kickDirectRecovery also runs after store batches: a call ending releases a
// deferred recovery even when the realtime epoch/owner did not change again.
func (c *Core) kickDirectRecovery() {
	if c.quitting.Load() || c.slow == nil {
		return
	}
	st := c.store.State()
	r := &c.directRecovery
	r.mu.Lock()
	needed := false
	for id, e := range r.entries {
		identity, ok := recoveryIdentity(st, id)
		if !ok || identity != e.identity {
			delete(r.entries, id)
			continue
		}
		if c.recoveryEligible(st, id, e) {
			needed = true
		}
	}
	if r.queued || !needed {
		r.mu.Unlock()
		return
	}
	r.queued = true
	r.mu.Unlock()
	if !c.slow.Submit(c.runDirectRecovery) {
		r.mu.Lock()
		r.queued = false
		r.mu.Unlock()
	}
}

func (c *Core) runDirectRecovery() {
	r := &c.directRecovery
	defer func() { r.mu.Lock(); r.queued = false; r.mu.Unlock(); c.kickDirectRecovery() }()
	r.mu.Lock()
	ids := make([]domain.UUID, 0, len(r.entries))
	for id := range r.entries {
		ids = append(ids, id)
	}
	r.mu.Unlock()
	for _, id := range ids {
		if c.quitting.Load() {
			return
		}
		// Route mutations and account edits are serialized with this job.
		// Never register a reserved/hosted identity directly, even if a
		// previous provider-shaped native summary is temporarily still there.
		c.gateway.RoutesMu.Lock()
		_, hosted := c.gateway.Routes[id]
		c.gateway.RoutesMu.Unlock()
		if hosted {
			r.mu.Lock()
			delete(r.entries, id)
			r.mu.Unlock()
			continue
		}
		st := c.store.State()
		r.mu.Lock()
		e := r.entries[id]
		identity, valid := recoveryIdentity(st, id)
		if e == nil || !valid || identity != e.identity || !c.recoveryEligible(st, id, e) {
			r.mu.Unlock()
			continue
		}
		// Consume before dispatch: synchronous RegInProgress/Registered
		// callbacks must not cause the same withdrawal to register twice.
		e.pending = domain.None[uint64]()
		eid := e.identity.engine
		r.mu.Unlock()
		if err := c.store.SetRegistered(true, eid); err != nil {
			c.log.printf("direct SIP registration recovery failed")
		}
	}
}
