// Package power implements core/platform.WakeSource ("the machine resumed from sleep", Rust `wake.rs`).
//
// MyGo v0.10.0 exposes `mygo.Power.OnResume` on all three desktop OSes (macOS NSWorkspaceDidWakeNotification, Windows
// WM_POWERBROADCAST PBT_APMRESUMEAUTOMATIC only, Linux logind PrepareForSleep), so Source uses it. Differences from
// Rust: Windows does not report PBT_APMRESUMESUSPEND (a user-initiated resume without the automatic one), and macOS
// and Linux now get a real OS event instead of the Rust clock-jump heuristic. ClockJumpSource (the Rust heuristic) is
// the fallback of SystemSource where the hook cannot work: Linux without logind (SelectSource).
//
// Use SystemSource() for the real thing; SelectSource is its pure, tested selection logic.
//
// Goroutines: the MyGo OnResume callback runs on the MyGo main thread; Source forwards to the app callback on a fresh
// goroutine so the UI thread never blocks. ClockJumpSource calls its callback from its own goroutine.
package power

import (
	"sync"
	"time"

	"dringgphone/desktop/internal/core/platform"
)

// Hooks is the MyGo-facing seam (real: MyGoHooks; tests: FakeHooks).
type Hooks interface {
	// OnResume registers fn for "resumed from sleep"; returns the unsubscribe function.
	OnResume(fn func()) (off func())
}

// Source implements platform.WakeSource over Hooks.
type Source struct {
	hooks Hooks
	mu    sync.Mutex
	off   func()
}

var _ platform.WakeSource = (*Source)(nil)

// NewSource builds a stopped source.
func NewSource(h Hooks) *Source { return &Source{hooks: h} }

// Start replaces any earlier registration.
func (s *Source) Start(callback func()) {
	s.Stop()
	off := s.hooks.OnResume(func() { go callback() })
	s.mu.Lock()
	s.off = off
	s.mu.Unlock()
}

// Stop unregisters; idempotent.
func (s *Source) Stop() {
	s.mu.Lock()
	off := s.off
	s.off = nil
	s.mu.Unlock()
	if off != nil {
		off()
	}
}

// IsWakeJump is true when the wall clock advanced more than threshold beyond the monotonic clock during one period.
func IsWakeJump(wallDelta, monoDelta, threshold time.Duration) bool {
	return wallDelta-monoDelta > threshold
}

// ClockJumpSource is the Rust Linux/macOS heuristic: a goroutine compares the wall clock with the monotonic clock
// every Period; a jump beyond Threshold means the machine slept.
type ClockJumpSource struct {
	Period, Threshold time.Duration
	mu                sync.Mutex
	stop              chan struct{}
}

var _ platform.WakeSource = (*ClockJumpSource)(nil)

// NewClockJumpSource uses Rust's 5 s period and 15 s threshold.
func NewClockJumpSource() *ClockJumpSource {
	return &ClockJumpSource{Period: 5 * time.Second, Threshold: 15 * time.Second}
}

// Start replaces any earlier run.
func (c *ClockJumpSource) Start(callback func()) {
	c.Stop()
	stop := make(chan struct{})
	c.mu.Lock()
	c.stop = stop
	c.mu.Unlock()
	period, threshold := c.Period, c.Threshold
	go func() {
		wall, mono := time.Now().Round(0), time.Now()
		t := time.NewTicker(period)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
			}
			w, m := time.Now().Round(0), time.Now()
			// Round(0) strips the monotonic reading: wall readings only.
			if IsWakeJump(w.Sub(wall), m.Sub(mono), threshold) {
				select {
				case <-stop:
					return
				default:
				}
				callback()
			}
			wall, mono = w, m
		}
	}()
}

// Stop ends the goroutine.
func (c *ClockJumpSource) Stop() {
	c.mu.Lock()
	s := c.stop
	c.stop = nil
	c.mu.Unlock()
	if s != nil {
		close(s)
	}
}

// FakeHooks lets tests deliver resume events.
type FakeHooks struct {
	mu  sync.Mutex
	fns map[int]func()
	n   int
}

// OnResume implements Hooks.
func (f *FakeHooks) OnResume(fn func()) func() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fns == nil {
		f.fns = map[int]func(){}
	}
	f.n++
	id := f.n
	f.fns[id] = fn
	return func() { f.mu.Lock(); delete(f.fns, id); f.mu.Unlock() }
}

// Resume delivers one resume event to every registered callback, on the caller's goroutine (as MyGo would).
func (f *FakeHooks) Resume() {
	f.mu.Lock()
	var fns []func()
	for _, fn := range f.fns {
		fns = append(fns, fn)
	}
	f.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// Registered is the number of live registrations.
func (f *FakeHooks) Registered() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.fns) }
