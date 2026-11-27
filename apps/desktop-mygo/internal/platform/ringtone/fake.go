package ringtone

import "sync"

// FakeBackend is a Backend that makes no sound. The zero value is ready. Safe for concurrent use.
type FakeBackend struct {
	mu       sync.Mutex
	active   bool
	starts   int
	attempts int
	stops    int
	overlap  int
	FailNext bool
	// FailAlways makes every Start fail (a broken backend).
	FailAlways bool
	// StaleErrorWhilePlaying reproduces the MyGo bug of the first version: Start begins playing and still returns
	// an error (a stale device error). The controller must end silent and not believe the sound plays.
	StaleErrorWhilePlaying bool
	// Entered, when set, receives one value each time Start has been entered (before BlockStart is awaited); tests
	// wait on it (with a timeout) so they never depend on goroutine scheduling. It must be buffered or read.
	Entered chan struct{}
	// BlockStart, when set, is received from before Start returns (tests hold Start in flight).
	BlockStart chan struct{}
}

// Start implements Backend; counts an overlap when already active.
func (f *FakeBackend) Start() error {
	f.mu.Lock()
	f.attempts++
	f.mu.Unlock()
	if f.Entered != nil {
		f.Entered <- struct{}{}
	}
	if f.BlockStart != nil {
		<-f.BlockStart
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.FailNext {
		f.FailNext = false
		return errFake
	}
	if f.FailAlways {
		return errFake
	}
	if f.active {
		f.overlap++
	}
	f.active = true
	f.starts++
	if f.StaleErrorWhilePlaying {
		return errFake
	}
	return nil
}

// Stop implements Backend.
func (f *FakeBackend) Stop() { f.mu.Lock(); f.active = false; f.stops++; f.mu.Unlock() }

// Active reports whether the fake sound is playing.
func (f *FakeBackend) Active() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.active }

// Attempts is the number of Start calls, successful or not.
func (f *FakeBackend) Attempts() int { f.mu.Lock(); defer f.mu.Unlock(); return f.attempts }

// Counts are the number of successful sound starts, Stop calls and overlapping Starts.
func (f *FakeBackend) Counts() (starts, stops, overlaps int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.starts, f.stops, f.overlap
}

type fakeErr struct{}

func (fakeErr) Error() string { return "fake start failure" }

var errFake error = fakeErr{}
