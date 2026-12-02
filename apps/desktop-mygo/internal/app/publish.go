package app

import (
	"sync"
	"sync/atomic"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/state"
)

// change is one notification of the store: the state before and after.
type change struct{ old, cur *state.AppState }

// publisher is the ONE subscription point of the core to the store. The store calls its subscribers with its
// notification lock held, so a subscriber must never run UI code or call a mutator: onStoreChange only appends the pair to
// an ordered list and kicks this goroutine, which then runs the OS reactions (in order, none lost: the notification logic
// needs every transition) and wakes the UI subscribers once per burst, outside every lock of the store.
type publisher struct {
	mu       sync.Mutex
	pairs    []change
	kick     chan struct{}
	stop     chan struct{}
	done     chan struct{}
	closed   bool
	subs     map[int]func()
	next     int
	revision atomic.Uint64
	// gen moves with every push: a publication built for an older generation is stale.
	gen atomic.Uint64
}

func newPublisher() *publisher {
	return &publisher{kick: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{}), subs: map[int]func(){}}
}

// push appends a change (nil pair: a bare wake-up) and kicks the goroutine. Never blocks.
func (p *publisher) push(ch *change) {
	p.gen.Add(1)
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	if ch != nil {
		p.pairs = append(p.pairs, *ch)
	}
	p.mu.Unlock()
	select {
	case p.kick <- struct{}{}:
	default:
	}
}

func (p *publisher) subscribe(wake func()) func() {
	if wake == nil {
		return func() {}
	}
	p.mu.Lock()
	id := p.next
	p.next++
	p.subs[id] = wake
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		delete(p.subs, id)
		p.mu.Unlock()
	}
}

func (p *publisher) take() ([]change, []func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pairs := p.pairs
	p.pairs = nil
	subs := make([]func(), 0, len(p.subs))
	for _, f := range p.subs {
		subs = append(subs, f)
	}
	return pairs, subs
}

// run is the goroutine. react handles one change in order; after (optional) publishes once per batch, then the wake-ups
// follow (unless the publisher was closed meanwhile: a close that gave up waiting for a stuck react never lets a later wake
// run).
func (p *publisher) run(react func(old, cur *state.AppState), after func()) {
	defer close(p.done)
	for {
		select {
		case <-p.kick:
		case <-p.stop:
			return
		}
		pairs, _ := p.take()
		for _, ch := range pairs {
			react(ch.old, ch.cur)
		}
		if after != nil {
			after()
		}
		p.mu.Lock()
		if p.closed {
			p.mu.Unlock()
			return
		}
		subs := make([]func(), 0, len(p.subs))
		for _, f := range p.subs {
			subs = append(subs, f)
		}
		p.mu.Unlock()
		for _, f := range subs {
			safely(f)
		}
	}
}

// close stops the goroutine and waits for it at most timeout (a goroutine stuck in a reaction or a subscriber is abandoned:
// it ends by itself when it returns and never runs another wake-up). Reports whether it ended. Idempotent.
func (p *publisher) close(timeout time.Duration) bool {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		p.pairs = nil
		p.subs = map[int]func(){}
		close(p.stop)
	}
	p.mu.Unlock()
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-p.done:
		return true
	case <-t.C:
		return false
	}
}

func safely(f func()) {
	defer func() { _ = recover() }()
	f()
}

// onStoreChange is the store subscriber: enqueue, nothing else (it runs under the store's notification lock).
func (c *Core) onStoreChange(old, cur *state.AppState) {
	c.invalidateDirectRecoveryIdentity(old, cur)
	c.pub.push(&change{old, cur})
}

// onStoreEvent is the store's event subscriber (transient events): presence events go to the presence model on the queue.
func (c *Core) onStoreEvent(e domain.Event) bool {
	if _, ok := e.(domain.PresenceEvent); ok {
		c.slow.Submit(func() {
			c.env.Presence.Apply(c.store, e)
			c.presenceApplied()
		})
	}
	return !c.quitting.Load()
}

// signalUI wakes the UI subscribers without a state change (realtime view, unverified calls, tray availability).
func (c *Core) signalUI() { c.pub.push(nil) }

// react runs on the publisher goroutine for every state change, in order: the OS integrations follow the state, and the
// engine-driven models are kept current on the queue (the work of Rust `AppModel::refresh` that does not need a window).
func (c *Core) react(old, cur *state.AppState) {
	// the set is pruned against the LATEST state, not the pair's (the pair may be older than the marks): the snapshot
	// carries it and the wake-up after this batch publishes the change
	c.unv.prune(c.store.State())
	c.logTransitions(old, cur)
	if c.os != nil {
		c.os.stateChanged(old, cur)
	}
	c.modelReactions(old, cur)
}

// modelReactions keeps the models current: audio devices (start when the engine runs, reload on AudioDevicesChanged),
// the supervised transfer, and the history when it was loaded.
func (c *Core) modelReactions(old, cur *state.AppState) {
	if cur.Engine == state.EngineRunningStatus() && c.audioArmed.CompareAndSwap(false, true) {
		c.audioRev.Store(cur.AudioDevicesRevision)
		c.slow.Submit(func() { c.reloadingAudio(c.env, func() { c.env.Audio.EngineStarted(c.store) }) })
	} else if c.audioArmed.Load() && cur.AudioDevicesRevision != c.audioRev.Load() {
		c.audioRev.Store(cur.AudioDevicesRevision)
		c.slow.Submit(func() { c.reloadingAudio(c.env, func() { c.env.Audio.Reload(c.store, false) }) })
	}
	if len(cur.Calls) > 0 || len(old.Calls) > 0 {
		// coalesced: at most one reconcile is queued; it reads the state when it RUNS, so a pile of state changes behind a
		// stuck call-lane job becomes one job
		if c.supPending.CompareAndSwap(false, true) {
			if !c.calls.Submit(func() {
				c.supPending.Store(false) // before the read: a change after it queues the next one
				_ = c.cenv.Supervised.Reconcile(c.store)
				c.refreshConsult(c.cenv)
				c.reconcileHandoff(c.cenv)
			}) {
				c.supPending.Store(false)
			}
		}
	}
	if intents.HistoryNeedsReload(old, cur) {
		c.slow.Submit(func() {
			if c.env.History.Loaded() {
				c.env.History.Reload(c.store)
			}
		})
	}
}

// armAudio is called after the store started: if the engine already runs, start the audio model (a state change that
// happened before the publisher saw Running is not repeated).
func (c *Core) armAudio() {
	cur := c.store.State()
	if cur.Engine == state.EngineRunningStatus() && c.audioArmed.CompareAndSwap(false, true) {
		c.audioRev.Store(cur.AudioDevicesRevision)
		c.slow.Submit(func() { c.reloadingAudio(c.env, func() { c.env.Audio.EngineStarted(c.store) }) })
	}
}

// unverifiedSet is the "tracked calls may be stale" set of the resync policy (the state model has no place for it).
type unverifiedSet struct {
	mu sync.Mutex
	m  map[domain.CallID]struct{}
}

func (u *unverifiedSet) markAll(st *state.AppState) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.m == nil {
		u.m = map[domain.CallID]struct{}{}
	}
	for id, call := range st.Calls {
		if !call.IsEnded() {
			u.m[id] = struct{}{}
		}
	}
	return len(u.m)
}

// verify forgets the mark of a call; true when there was one.
func (u *unverifiedSet) verify(id domain.CallID) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	_, had := u.m[id]
	delete(u.m, id)
	return had
}

func (u *unverifiedSet) has(id domain.CallID) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	_, ok := u.m[id]
	return ok
}

// prune forgets calls the state no longer holds or that ended; true when the set changed.
func (u *unverifiedSet) prune(st *state.AppState) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	changed := false
	for id := range u.m {
		if call, ok := st.Calls[id]; !ok || call.IsEnded() {
			delete(u.m, id)
			changed = true
		}
	}
	return changed
}

func (u *unverifiedSet) copyFor() map[domain.CallID]bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := make(map[domain.CallID]bool, len(u.m))
	for id := range u.m {
		out[id] = true
	}
	return out
}

// refreshConsult re-reads the supervised transfer from its model (CALL lane only: the model belongs to it) and publishes it
// when it changed. It is cheap (no engine call), so it runs after every reconcile and every supervised step.
func (c *Core) refreshConsult(e *CallEnv) {
	cur := e.Supervised.Snapshot(e.Store.State())
	c.consultMu.Lock()
	changed := c.consult != cur
	c.consult = cur
	c.consultMu.Unlock()
	if changed {
		c.signalUI()
	}
}
