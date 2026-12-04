package app

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/store"
)

// The per-account call pickup code ("Pick up" on a ringing contact): a preference per account, published with the snapshot
// (Snapshot.PickupCodes) so a screen reads it without blocking.

func (c *Core) pickupPrefs() store.PickupPrefs {
	return store.PickupPrefs{Prefs: c.prefs, Identity: c.identity}
}

// PickupCode reads the pickup code of a saved account ("" when none; an in-memory read of the preferences).
func (c *Core) PickupCode(profile domain.UUID) string { return c.pickupPrefs().Get(profile) }

// SetPickupCode validates and saves the pickup code of a saved account on the slow lane (empty turns the feature off for it).
// done gets domain.PickupOK, or the problem when nothing was saved.
func (c *Core) SetPickupCode(profile domain.UUID, code string, done func(domain.PickupProblem)) {
	Run(c, func(e *Env) (domain.PickupProblem, error) { return c.pickupPrefs().Set(profile, code), nil },
		func(p domain.PickupProblem, err error) {
			c.signalUI() // Snapshot.PickupCodes
			if done != nil {
				if err != nil {
					p = domain.PickupNotConfigured
				}
				done(p)
			}
		})
}

// pickupCodes reads the codes of the accounts that have one (cheap; safe from any goroutine).
func (c *Core) pickupCodes(st *state.AppState) map[domain.UUID]string {
	out := map[domain.UUID]string{}
	prefs := c.pickupPrefs()
	for _, p := range st.Profiles {
		if code := prefs.Get(p.ID()); code != "" {
			out[p.ID()] = code
		}
	}
	return out
}

// PickupAlone reads whether the pickup code of a saved account is dialled alone, without the extension (an in-memory read).
func (c *Core) PickupAlone(profile domain.UUID) bool { return c.pickupPrefs().Alone(profile) }

// SetPickupAlone saves, on the slow lane, whether the pickup code of a saved account is dialled alone (a group pickup code such as
// "*8") or followed by the extension (the default). done (may be nil) runs on the UI goroutine.
func (c *Core) SetPickupAlone(profile domain.UUID, alone bool, done func()) {
	Run(c, func(e *Env) (struct{}, error) { c.pickupPrefs().SetAlone(profile, alone); return struct{}{}, nil },
		func(struct{}, error) {
			c.signalUI() // Snapshot.PickupAlone
			if done != nil {
				done()
			}
		})
}

// pickupAlone lists the accounts whose code is dialled alone (cheap; safe from any goroutine).
func (c *Core) pickupAlone(st *state.AppState) map[domain.UUID]bool {
	out := map[domain.UUID]bool{}
	prefs := c.pickupPrefs()
	for _, p := range st.Profiles {
		if prefs.Alone(p.ID()) {
			out[p.ID()] = true
		}
	}
	return out
}
