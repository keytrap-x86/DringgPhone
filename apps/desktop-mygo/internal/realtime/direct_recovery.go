package realtime

const maxDirectRegistrationEpoch = uint64(1<<63 - 1)

// DirectRecoveryObservation carries only a credential-free view and the native
// presence revision for which it was accepted. Applications must revalidate it
// when their queued recovery executes. Invalidations are disconnected views.
type DirectRecoveryObservation struct {
	View           View
	NativeRevision uint64
	// RoutingReady proves a stable successful routing pass after the latest
	// observed withdrawal epoch. A pending hosted plan must block direct retry.
	RoutingReady bool
}

// Called under publishMu, after stale/expired responses were rejected. A renewal
// can see a withdrawal before the main worker does; revoke old direct-plan
// evidence here and enqueue reconciliation without waiting for it.
func (c *Client) observeDirectEpochs(v View) {
	if !v.Connected {
		return
	}
	o, ok := v.Observation.Get()
	if !ok {
		return
	}
	next := map[string]uint64{}
	changed := false
	for _, link := range v.Links {
		if link.Mode != "direct" {
			continue
		}
		for _, account := range o.Accounts {
			if account.AccountID != link.ID {
				continue
			}
			if epoch, ok := account.DirectRegistrationEpoch.Get(); ok {
				next[link.ID] = epoch
				if previous, seen := c.directEpochs[link.ID]; seen && previous != epoch {
					changed = true
				}
			}
		}
	}
	c.directEpochs = next
	if changed {
		c.directRouteGeneration.Add(1)
		c.directRoutingReady.Store(0)
		c.Refresh()
	}
}
