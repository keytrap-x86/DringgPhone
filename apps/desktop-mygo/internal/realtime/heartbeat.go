package realtime

import (
	"slices"
	"sync"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
)

// This file is heartbeat.rs: the native-only renewal cache and the renewal goroutine. Slow secret-store and
// configuration work never owns the renewal path: everything the renewal needs is cached by the worker.

// identity is what the renewal and the withdrawal need to talk to the service.
type identity struct {
	bearer         domain.Secret
	name           string
	installationID string
}

type cacheEntry struct {
	profile state.AccountProfile
	// gateway is the hosted account id of the route applied to the profile, when there is one.
	gateway domain.Option[string]
}

// cache is the renewal cache (heartbeat::Cache). It is guarded by Client.heartbeat.mu; its methods do not lock.
type cache struct {
	identity domain.Option[identity]
	links    []Link
	accounts map[domain.UUID]cacheEntry
}

func (c *cache) clone() cache {
	out := cache{identity: c.identity, links: slices.Clone(c.links), accounts: make(map[domain.UUID]cacheEntry, len(c.accounts))}
	for k, v := range c.accounts {
		out.accounts[k] = v
	}
	return out
}

func (c *cache) entry(link Link) (cacheEntry, bool) {
	id, ok := domain.ParseUUID(link.ClientAccountID).Get()
	if !ok {
		return cacheEntry{}, false
	}
	e, ok := c.accounts[id]
	return e, ok
}

// acceptedLinks keeps the links whose local account is cached, still equal to the current profile, and whose applied
// route (if any) belongs to this link.
func (c *cache) acceptedLinks(st *state.AppState) []Link {
	var out []Link
	for _, link := range c.links {
		e, ok := c.entry(link)
		if !ok || !slices.Contains(st.Profiles, e.profile) {
			continue
		}
		if g, has := e.gateway.Get(); has && g != link.ID {
			continue
		}
		out = append(out, link)
	}
	return out
}

// inputs is Cache::inputs: the ready, enabled and gateway account ids to advertise.
func (c *cache) inputs(st *state.AppState) (ready, enabled, gateway []string) {
	var accepted []Link
	for _, link := range c.acceptedLinks(st) {
		e, ok := c.entry(link)
		if !ok || e.gateway.IsNone() || link.Mode == "gateway" {
			accepted = append(accepted, link)
		}
	}
	ready, enabled = advertised(accepted, st)
	gateway = []string{}
	for _, remote := range ready {
		for _, link := range accepted {
			e, ok := c.entry(link)
			if link.ID != remote || !ok || e.gateway != domain.Some(link.ID) {
				continue
			}
			if r, _ := advertised([]Link{link}, st); contains(r, remote) {
				gateway = append(gateway, remote)
				break
			}
		}
	}
	return ready, enabled, gateway
}

// project is Cache::project: only accounts of accepted links, only this device and the masters of those accounts.
func (c *cache) project(o Observation, st *state.AppState) (Observation, []Link, error) {
	if err := validateObservationShape(o); err != nil {
		return Observation{}, nil, err
	}
	links := c.acceptedLinks(st)
	o.Accounts = slices.DeleteFunc(slices.Clone(o.Accounts), func(a Account) bool {
		return !slices.ContainsFunc(links, func(l Link) bool { return l.ID == a.AccountID })
	})
	own := ""
	hasOwn := false
	if id, ok := c.identity.Get(); ok {
		own, hasOwn = id.installationID, true
	}
	accounts := o.Accounts
	o.Devices = slices.DeleteFunc(slices.Clone(o.Devices), func(d Device) bool {
		if hasOwn && d.InstallationID == own {
			return false
		}
		return !slices.ContainsFunc(accounts, func(a Account) bool {
			m, ok := a.Master.Get()
			return ok && m.InstallationID == d.InstallationID
		})
	})
	if err := validateObservation(o, links); err != nil {
		return Observation{}, nil, err
	}
	return o, links, nil
}

// invalidateChanged forgets the profiles whose native account configuration changed or that no longer exist.
func (c *cache) invalidateChanged(old, now *state.AppState) {
	for _, profile := range old.Profiles {
		changed := false
		if id, ok := profile.EngineID.Get(); ok {
			oa, oldOK := old.Accounts[id]
			na, newOK := now.Accounts[id]
			changed = oldOK != newOK || (oldOK && oa.Config != na.Config)
		}
		if changed || !slices.Contains(now.Profiles, profile) {
			delete(c.accounts, profile.ID())
		}
	}
}

type heartbeat struct {
	mu sync.Mutex
	c  cache
}

// renewSender sends one renewal and returns the observation.
type renewSender func(id identity, ready, enabled, gateway []string) (Observation, error)

// renewDuringMaintenance is `renew_during_maintenance`: the goroutine "dringg-renewal". While the worker is not in a
// held sync, it keeps the lease alive with zero-wait syncs.
func (c *Client) renewDuringMaintenance(h *httpClient) {
	c.renewLoop(c.store.State, renewSend(h))
}

// renewSend is the sender of the renewal: a zero-wait sync with no after_revision.
func renewSend(h *httpClient) renewSender {
	return func(id identity, ready, enabled, gateway []string) (Observation, error) {
		body := newWriter().str("kind", "desktop").str("name", id.name).raw("ready_accounts", stringList(ready)).
			raw("enabled_accounts", stringList(enabled)).u64("wait_seconds", 0).bytes()
		raw, err := h.postBearer(pathSync, domain.Some(id.bearer), gateway, body)
		if err != nil {
			return Observation{}, err
		}
		o, derr := decodeObservation(raw)
		if derr != nil {
			return Observation{}, ErrFailure
		}
		return o, nil
	}
}

// wakeRenew signals renewLoop to re-evaluate its wait immediately without blocking the caller.
func (c *Client) wakeRenew() {
	if c.renewWake == nil {
		return
	}
	select {
	case c.renewWake <- struct{}{}:
	default:
	}
}

// renewLoop is renew_loop (RT-047): unless the worker holds a sync (maintenance_active false and no
// urgent renewal) it renews when 1200 ms passed since the last sync (or at once when urgent), under the transport
// lock taken with TryLock. Uses a wake channel plus an exact deadline timer to avoid 20 Hz idle wakeups.
func (c *Client) renewLoop(native func() *state.AppState, send renewSender) {
	const (
		renewInterval = 1200 * time.Millisecond
		busyRetry     = 50 * time.Millisecond
		idlePoll      = 60 * time.Second
	)
	for !c.stopping.Load() {
		wait := idlePoll
		if c.renewUrgent.Load() {
			wait = busyRetry
		} else if c.maintenanceActive.Load() {
			c.lastSyncMu.Lock()
			rem := renewInterval - c.d.clock.Now().Sub(c.lastSync)
			c.lastSyncMu.Unlock()
			if rem < busyRetry {
				rem = busyRetry
			}
			wait = rem
		}
		t := c.d.clock.NewTimer(wait)
		select {
		case <-t.C():
		case <-c.renewWake:
			t.Stop()
		}
		if c.stopping.Load() {
			return
		}
		if c.renewOnce(native, send) {
			return
		}
	}
}

// renewOnce is one iteration of the loop; it reports true when the loop must end (Rust `break`).
func (c *Client) renewOnce(native func() *state.AppState, send renewSender) (quit bool) {
	if !c.maintenanceActive.Load() && !c.renewUrgent.Load() {
		return false
	}
	if !c.renewUrgent.Load() {
		c.lastSyncMu.Lock()
		recent := c.d.clock.Now().Sub(c.lastSync) < 1200*time.Millisecond
		c.lastSyncMu.Unlock()
		if recent {
			return false
		}
	}
	if !c.transport.TryLock() {
		return false
	}
	defer c.transport.Unlock()
	if c.stopping.Load() {
		return true
	}
	epoch := c.epoch.Load()
	c.heartbeat.mu.Lock()
	snapshot := c.heartbeat.c.clone()
	c.heartbeat.mu.Unlock()
	id, ok := snapshot.identity.Get()
	if !ok {
		return false
	}
	st := native()
	ready, enabled, gateway := snapshot.inputs(st)
	if c.epoch.Load() != epoch || native().PresenceRevision != st.PresenceRevision {
		return false
	}
	started := c.d.clock.Now()
	c.lastSyncMu.Lock()
	c.lastSync = started
	c.lastSyncMu.Unlock()
	c.renewUrgent.Store(false)
	o, err := send(id, ready, enabled, gateway)
	var links []Link
	if err == nil {
		raw := o
		if o, links, err = snapshot.project(o, st); err == nil {
			c.observeHandoffs(raw, started) // the raw devices and revision: the projection keeps only the masters
		}
	}
	if c.epoch.Load() != epoch || native().PresenceRevision != st.PresenceRevision {
		return false
	}
	view := View{Enrolled: true, InstallationID: domain.Some(id.installationID)}
	if err != nil {
		view.Error = domain.Some(errText(err))
	} else {
		view.Connected = true
		view.Observation = domain.Some(o)
		view.Links = links
	}
	c.publishCurrentAt(view, epoch, st.PresenceRevision, started)
	return false
}
