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
