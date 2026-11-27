package power

import (
	"testing"
	"time"
)

// PLAT-199: a negative test threshold deterministically makes an ordinary tick
// a jump, so Stop/replacement can be observed without changing the system clock.
func TestClockJumpReplacementStopsThePreviousRun(t *testing.T) {
	c := &ClockJumpSource{Period: time.Millisecond, Threshold: -time.Hour}
	old, newRun := make(chan struct{}, 64), make(chan struct{}, 64)
	c.Start(func() {
		select {
		case old <- struct{}{}:
		default:
		}
	})
	select {
	case <-old:
	case <-time.After(time.Second):
		t.Fatal("old run did not tick")
	}
	c.mu.Lock()
	oldStop := c.stop
	c.mu.Unlock()
	c.Start(func() {
		select {
		case newRun <- struct{}{}:
		default:
		}
	})
	select {
	case <-oldStop:
	default:
		t.Fatal("replaced run was not stopped")
	}
	select {
	case <-newRun:
	case <-time.After(time.Second):
		t.Fatal("replacement did not tick")
	}
	c.mu.Lock()
	newStop := c.stop
	c.mu.Unlock()
	c.Stop()
	c.Stop()
	select {
	case <-newStop:
	default:
		t.Fatal("Stop did not close the active run")
	}
	c.mu.Lock()
	stillRunning := c.stop != nil
	c.mu.Unlock()
	if stillRunning {
		t.Fatal("Stop retained an active run")
	}
}
