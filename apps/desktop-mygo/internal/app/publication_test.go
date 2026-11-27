package app

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/present"
)

// fakeTimers is a Deps.AfterFunc that records every timer; tests fire them by hand.
type fakeTimers struct {
	mu sync.Mutex
	l  []*fakeTimer
}

type fakeTimer struct {
	d       time.Duration
	f       func()
	stopped atomic.Bool
	fired   atomic.Bool
}

func (t *fakeTimer) Stop() bool { return !t.stopped.Swap(true) }

func (ft *fakeTimers) after(d time.Duration, f func()) Timer {
	t := &fakeTimer{d: d, f: f}
	ft.mu.Lock()
	ft.l = append(ft.l, t)
	ft.mu.Unlock()
	return t
}

// pending are the armed (not stopped, not fired) timers of duration d.
func (ft *fakeTimers) pending(d time.Duration) []*fakeTimer {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	var out []*fakeTimer
	for _, t := range ft.l {
		if t.d == d && !t.stopped.Load() && !t.fired.Load() {
			out = append(out, t)
		}
	}
	return out
}

func (ft *fakeTimers) total(d time.Duration) int {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	n := 0
	for _, t := range ft.l {
		if t.d == d {
			n++
		}
	}
	return n
}

// The 1 Hz tick: core-driven, only while a displayed call duration runs, one timer at a time, stopped when not needed.
// UI-038, UI-037: one timer publishes duration ticks and stops after the final duration ends.
func TestDurationTickRunsOnlyWhileADurationIsDisplayed(t *testing.T) {
	h := newHarness(t)
	ft := &fakeTimers{}
	h.deps.AfterFunc = ft.after
	c := h.up("--no-os-integration")
	h.waitRunning()
	var wakes atomic.Int32
	c.Subscribe(func() { wakes.Add(1) })
	acc := h.registered("alice")
	if len(ft.pending(time.Second)) != 0 || c.Snapshot().Ticking {
		t.Fatal("a tick without a call")
	}
	h.active(51, acc)
	waitFor(t, "the tick to be needed", 5*time.Second, func() bool { return c.Snapshot().Ticking })
	if !present.NeedsDurationTicker(c.Snapshot().State) {
		t.Fatal("the fixture call shows no running duration")
	}
	waitFor(t, "the tick timer", 5*time.Second, func() bool { return len(ft.pending(time.Second)) == 1 })
	for i := 0; i < 3; i++ {
		before := wakes.Load()
		rev := c.Snapshot().Revision
		p := ft.pending(time.Second)
		if len(p) != 1 {
			t.Fatalf("%d tick timers pending, want exactly one", len(p))
		}
		p[0].fired.Store(true)
		p[0].f()
		waitFor(t, "the tick's wake-up", 5*time.Second, func() bool { return wakes.Load() > before })
		if c.Snapshot().Revision <= rev {
			t.Error("the tick did not publish a new revision")
		}
		waitFor(t, "the tick to be re-armed", 5*time.Second, func() bool { return len(ft.pending(time.Second)) == 1 })
	}
	if n := ft.total(time.Second); n > 6 {
		t.Errorf("%d tick timers created for 3 ticks: they accumulate", n)
	}
	// the call ends: the tick stops and does not come back
	h.pump.emit(domain.NewCallStateEvent(51, acc, domain.CallEnded, domain.DirectionOutgoing, "sip:bob@127.0.0.1", 200, ""))
	waitFor(t, "the tick to stop", 5*time.Second, func() bool { return !c.Snapshot().Ticking && len(ft.pending(time.Second)) == 0 })
	h.quit()
}

// Snapshot is one consistent publication: the State, Meta, Unverified, Tray of ONE revision; a store change, a meta change
// and the unverified set all show up in the very next Snapshot.
// UI-037: State, Meta and Unverified are copied as one immutable revision.
func TestSnapshotIsOnePublicationWithARevision(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	waitFor(t, "store started", 5*time.Second, func() bool { return stepIndex(c.Steps(), "store-started") >= 0 })
	s1 := c.Snapshot()
	if !s1.Meta.TLS.IsAvailable() && !s1.Meta.TLS.IsUnavailable() {
		t.Errorf("the meta read right after store-started is stale: %#v", s1.Meta.TLS)
	}
	if s2 := c.Snapshot(); s2.Revision != s1.Revision || s2.State != s1.State {
		t.Error("two reads without a change are not the same publication")
	}
	acc := h.registered("alice")
	h.active(61, acc)
	h.pump.resync()
	s3 := c.Snapshot()
	if s3.Revision <= s1.Revision || !s3.Unverified[61] || s3.State.Calls[61].ID != 61 {
		t.Errorf("rev %d -> %d, unverified %v", s1.Revision, s3.Revision, s3.Unverified)
	}
	// everything in a snapshot agrees: no unverified call that the state of the same snapshot does not have
	for id := range s3.Unverified {
		if _, ok := s3.State.Calls[id]; !ok {
			t.Errorf("unverified call %d is not in the state of the same snapshot", id)
		}
	}
	h.pump.emit(domain.NewCallStateEvent(61, acc, domain.CallEnded, domain.DirectionOutgoing, "sip:bob@127.0.0.1", 200, ""))
	waitFor(t, "the ended call to leave the unverified set", 5*time.Second, func() bool { return len(c.Snapshot().Unverified) == 0 })
	h.quit()
}

// Supervised.Reconcile submissions coalesce behind a stuck call-lane job.
// UI-037: a blocked reconciliation coalesces dirty-state work.
func TestSupervisedReconcileJobsCoalesceBehindAStuckJob(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	acc := h.registered("alice")
	stuck, started := make(chan struct{}), make(chan struct{})
	c.SubmitCall(func(*CallEnv) { close(started); <-stuck })
	<-started
	base := c.calls.Pending()
	for i := 0; i < 30; i++ { // 30 state changes behind the stuck job
		h.active(domain.CallID(100+i), acc)
	}
	if n := c.calls.Pending() - base; n > 1 {
		t.Errorf("%d reconcile jobs queued behind the stuck job, want at most 1", n)
	}
	close(stuck)
	waitFor(t, "the call lane to drain", 5*time.Second, func() bool { return c.calls.Idle() })
	// and a later change queues the next one again
	h.active(200, acc)
	waitFor(t, "a reconcile after the drain", 5*time.Second, func() bool { return c.calls.Idle() })
	h.quit()
}
