package power

import (
	"sync/atomic"
	"testing"
	"time"
)

// Rust: wake.rs::jump_decision
func TestJumpDecision(t *testing.T) {
	s := func(n int) time.Duration { return time.Duration(n) * time.Second }
	if IsWakeJump(s(5), s(5), s(15)) || IsWakeJump(s(6), s(5), s(15)) || IsWakeJump(s(0), s(5), s(15)) {
		t.Fatal("false positive")
	}
	if !IsWakeJump(s(3600), s(5), s(15)) || !IsWakeJump(s(21), s(5), s(15)) {
		t.Fatal("missed jump")
	}
}

// Rust: wake.rs::start_and_stop_do_not_fire_without_a_jump
func TestStartAndStopDoNotFireWithoutAJump(t *testing.T) {
	src := &ClockJumpSource{Period: 5 * time.Millisecond, Threshold: 15 * time.Second}
	var fired atomic.Bool
	src.Start(func() { fired.Store(true) })
	time.Sleep(50 * time.Millisecond)
	src.Stop()
	if fired.Load() {
		t.Fatal("fired")
	}
}

// new (no Rust test): PLAT sleep-wake: a resume reaches the callback off the delivering goroutine; Stop unregisters
// and later events are dropped; Start replaces the earlier registration.
func TestWakeEventDelivery(t *testing.T) {
	h := &FakeHooks{}
	src := NewSource(h)
	got := make(chan struct{}, 4)
	src.Start(func() { got <- struct{}{} })
	src.Start(func() { got <- struct{}{} })
	if h.Registered() != 1 {
		t.Fatalf("registrations %d", h.Registered())
	}
	h.Resume()
	select {
	case <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("not delivered")
	}
	src.Stop()
	src.Stop()
	h.Resume()
	select {
	case <-got:
		t.Fatal("delivered after Stop")
	case <-time.After(50 * time.Millisecond):
	}
}
