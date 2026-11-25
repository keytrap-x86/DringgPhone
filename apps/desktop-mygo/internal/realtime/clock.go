package realtime

import (
	"sort"
	"sync"
	"time"
)

// Clock is the monotonic time source of the package. Rust reads std::time::Instant (elapsed times, lease validity) and
// SystemTime (the enrolment challenge expiry) and sleeps with std::thread::sleep / mpsc::recv_timeout. Everything that
// waits goes through this interface so tests drive time by hand and never sleep.
type Clock interface {
	// Now is the current time. For the system clock it carries a monotonic reading, so Sub is an Instant difference;
	// Unix() of it is the wall time used for the challenge expiry (Rust unix_now).
	Now() time.Time
	// NewTimer starts a timer that fires once after d.
	NewTimer(d time.Duration) Timer
}

// Timer is a one-shot timer.
type Timer interface {
	// C delivers the time the timer fired.
	C() <-chan time.Time
	// Stop cancels the timer; it reports whether it was still pending.
	Stop() bool
}

// SystemClock is the wall clock.
type SystemClock struct{}

// Now is time.Now.
func (SystemClock) Now() time.Time { return time.Now() }

// NewTimer wraps time.NewTimer.
func (SystemClock) NewTimer(d time.Duration) Timer { return sysTimer{time.NewTimer(d)} }

type sysTimer struct{ t *time.Timer }

func (s sysTimer) C() <-chan time.Time { return s.t.C }
func (s sysTimer) Stop() bool          { return s.t.Stop() }

// sleep waits d on the clock (std::thread::sleep). A non-positive d returns at once.
func sleep(c Clock, d time.Duration) {
	if d <= 0 {
		return
	}
	t := c.NewTimer(d)
	<-t.C()
}

// unixNow is Rust unix_now: seconds since the epoch, 0 before it.
func unixNow(c Clock) uint64 {
	s := c.Now().Unix()
	if s < 0 {
		return 0
	}
	return uint64(s)
}

// FakeClock is a clock moved by hand. It is a test helper but is exported (and lives in a regular file) so that the
// application's wiring tests can drive a Client without sleeping. Safe for concurrent use.
//
// Advance fires every timer that comes due, in deadline order. Goroutines woken by a fired timer run asynchronously:
// a test that needs them to have registered their next timer calls WaitTimers before advancing again.
type FakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

type fakeTimer struct {
	clock    *FakeClock
	deadline time.Time
	ch       chan time.Time
	pending  bool
}

// NewFakeClock starts at start (the zero time is replaced by a fixed instant in 2026 so that Unix() is positive).
func NewFakeClock(start time.Time) *FakeClock {
	if start.IsZero() {
		start = time.Date(2026, time.March, 1, 12, 0, 0, 0, time.UTC)
	}
	return &FakeClock{now: start}
}

// Now is the fake time.
func (c *FakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// NewTimer registers a timer. A non-positive d fires at once.
func (c *FakeClock) NewTimer(d time.Duration) Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{clock: c, deadline: c.now.Add(d), ch: make(chan time.Time, 1), pending: true}
	if d <= 0 {
		t.pending = false
		t.ch <- c.now
		return t
	}
	c.timers = append(c.timers, t)
	return t
}

func (t *fakeTimer) C() <-chan time.Time { return t.ch }

func (t *fakeTimer) Stop() bool {
	c := t.clock
	c.mu.Lock()
	defer c.mu.Unlock()
	if !t.pending {
		return false
	}
	t.pending = false
	for i, o := range c.timers {
		if o == t {
			c.timers = append(c.timers[:i], c.timers[i+1:]...)
			break
		}
	}
	return true
}

// Advance moves the clock forward by d, firing the timers that come due on the way.
func (c *FakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	target := c.now.Add(d)
	for {
		sort.SliceStable(c.timers, func(i, j int) bool { return c.timers[i].deadline.Before(c.timers[j].deadline) })
		if len(c.timers) == 0 || c.timers[0].deadline.After(target) {
			break
		}
		t := c.timers[0]
		c.timers = c.timers[1:]
		t.pending = false
		if t.deadline.After(c.now) {
			c.now = t.deadline
		}
		t.ch <- c.now
	}
	c.now = target
	c.mu.Unlock()
}

// Pending is the number of timers that have not fired.
func (c *FakeClock) Pending() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.timers)
}

// WaitTimers blocks until at least n timers are pending or the real timeout elapses; it reports whether n were
// pending. The real timeout is only a guard against a hung test.
func (c *FakeClock) WaitTimers(n int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		c.mu.Lock()
		got := len(c.timers)
		c.mu.Unlock()
		if got >= n {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Microsecond)
	}
}
