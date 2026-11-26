package power

import (
	"sync/atomic"
	"testing"
	"time"
)

// Rust: wake.rs::jump_decision
// Parity rows: PLAT-198.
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

// new: the source selection per OS name, with fakes.
func TestSelectSource(t *testing.T) {
	h := &FakeHooks{}
	yes, no := func() bool { return true }, func() bool { return false }
	if _, ok := SelectSource("linux", h, no).(*ClockJumpSource); !ok {
		t.Fatal("Linux without logind must fall back")
	}
	if _, ok := SelectSource("linux", h, nil).(*ClockJumpSource); !ok {
		t.Fatal("unknown logind must fall back")
	}
	for _, c := range []struct {
		os string
		f  func() bool
	}{{"linux", yes}, {"darwin", no}, {"windows", no}, {"darwin", nil}} {
		if _, ok := SelectSource(c.os, h, c.f).(*Source); !ok {
			t.Fatalf("%s must use MyGo's hook", c.os)
		}
	}
	cj := SelectSource("linux", h, no).(*ClockJumpSource)
	if cj.Period != 5*time.Second || cj.Threshold != 15*time.Second {
		t.Fatalf("Rust values: %v %v", cj.Period, cj.Threshold)
	}
	// the hook source really registers and delivers
	got := make(chan struct{}, 1)
	s := SelectSource("darwin", h, nil)
	s.Start(func() { got <- struct{}{} })
	h.Resume()
	select {
	case <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("no wake")
	}
	s.Stop()
	if h.Registered() != 0 {
		t.Fatal("still registered")
	}
	if SystemSource() == nil {
		t.Fatal("SystemSource")
	}
}

func TestParseGdbusBool(t *testing.T) {
	for in, want := range map[string]bool{"(true,)\n": true, "(false,)": false} {
		if got, err := ParseGdbusBool(in); err != nil || got != want {
			t.Errorf("%q", in)
		}
	}
	for _, in := range []string{"", "Error", "(true, 1)"} {
		if _, err := ParseGdbusBool(in); err == nil {
			t.Errorf("accepted %q", in)
		}
	}
}
