package intents

import (
	"maps"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

// ShouldTriggerPathChange says whether a path update warrants Store.HandleNetworkChange. True when the usable path
// changed in a way that can leave the SIP sockets dead:
//   - unsatisfied -> satisfied (connectivity returned);
//   - while satisfied: another primary interface type, another set of available interface names, or a different
//     IPv4/IPv6 support.
//
// Becoming unsatisfied does not trigger (there is nothing to re-register on; the return does), and an update that is
// identical in these respects (sources repeat updates for cost or constraint changes) does not either.
func ShouldTriggerPathChange(old, new platform.NetworkPathSnapshot) bool {
	if !new.Satisfied {
		return false
	}
	if !old.Satisfied {
		return true
	}
	return old.Primary != new.Primary ||
		!maps.Equal(old.InterfaceNames, new.InterfaceNames) ||
		old.SupportsIPv4 != new.SupportsIPv4 ||
		old.SupportsIPv6 != new.SupportsIPv6
}

// NetworkCoordinator turns path updates and wake notifications into Store.HandleNetworkChange calls and keeps the
// store's network status current. Pure decision logic with injected time: the caller feeds events and polls
// Poll(now) (a timer or the UI loop), nothing here sleeps and no goroutine is started. Not safe for concurrent use:
// the caller serialises (Rust's `&mut self`). Only PollAndRun blocks on the engine.
//
//   - The first path report only sets the baseline (and the online/offline state); it never triggers.
//   - Later reports trigger when ShouldTriggerPathChange says so. Triggers (path changes and wakes) are coalesced: the
//     first one opens a window of coalesceSecs (about 1 s) and one call is made when it ends. The core debounces again
//     (500 ms).
//   - A call is skipped when the path is unsatisfied at the end of the window; the return of connectivity triggers.
type NetworkCoordinator struct {
	coalesceSecs float64
	started      bool
	last         domain.Option[platform.NetworkPathSnapshot]
	// pending is the end of the open coalescing window.
	pending      domain.Option[domain.Timestamp]
	triggerCount int
}

// NewNetworkCoordinator builds a stopped coordinator.
func NewNetworkCoordinator(coalesceSecs float64) *NetworkCoordinator {
	return &NetworkCoordinator{coalesceSecs: coalesceSecs}
}

// Start makes the coordinator react to reports.
func (c *NetworkCoordinator) Start() { c.started = true }

// Stop ignores further reports and drops an open window.
func (c *NetworkCoordinator) Stop() {
	c.started = false
	c.pending = domain.None[domain.Timestamp]()
}

// TriggerCount is the number of HandleNetworkChange requests decided so far (tests, diagnostics).
func (c *NetworkCoordinator) TriggerCount() int { return c.triggerCount }

// NextDeadline is when the caller should poll next (absent = nothing pending).
func (c *NetworkCoordinator) NextDeadline() domain.Option[domain.Timestamp] { return c.pending }

// ReceivePath handles a path report from the OS (ignored when not started). The report is stored as the last one and
// the store's network status is updated; a later report may open a coalescing window.
func (c *NetworkCoordinator) ReceivePath(store *Store, snapshot platform.NetworkPathSnapshot, now domain.Timestamp) {
	if !c.started {
		return
	}
	snapshot.InterfaceNames = maps.Clone(snapshot.InterfaceNames)
	previous := c.last
	c.last = domain.Some(snapshot)
	store.SetNetwork(snapshot.Status())
	prev, ok := previous.Get()
	if !ok { // baseline
		return
	}
	if ShouldTriggerPathChange(prev, snapshot) {
		c.request(now)
	}
}

// ReceiveWake handles "the machine woke from sleep".
func (c *NetworkCoordinator) ReceiveWake(now domain.Timestamp) {
	if c.started {
		c.request(now)
	}
}

func (c *NetworkCoordinator) request(now domain.Timestamp) {
	if c.pending.IsNone() {
		c.pending = domain.Some(now.PlusSecs(c.coalesceSecs))
	}
}

// Poll is true when the window ended and the engine must be told now (counted). Skipped (false) when the path is
// unsatisfied; the window is closed either way.
func (c *NetworkCoordinator) Poll(now domain.Timestamp) bool {
	deadline, ok := c.pending.Get()
	if !ok || now < deadline {
		return false
	}
	c.pending = domain.None[domain.Timestamp]()
	if last, ok := c.last.Get(); ok && !last.Satisfied {
		return false
	}
	c.triggerCount++
	return true
}

// PollAndRun is Poll plus the engine call (best effort: the result is dropped, not shown). Blocks on the engine when
// it returns true.
func (c *NetworkCoordinator) PollAndRun(store *Store, now domain.Timestamp) bool {
	if c.Poll(now) {
		_ = store.HandleNetworkChange()
		return true
	}
	return false
}
