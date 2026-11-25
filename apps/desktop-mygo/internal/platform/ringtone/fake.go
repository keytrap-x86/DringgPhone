package ringtone

import "sync"

// FakeBackend is a Backend that makes no sound. The zero value is ready. Safe for concurrent use.
type FakeBackend struct {
	mu       sync.Mutex
	active   bool
	starts   int
	stops    int
	overlap  int
	FailNext bool
	// BlockStart, when set, is received from before Start returns (tests hold Start in flight).
	BlockStart chan struct{}
}

// Start implements Backend; counts an overlap when already active.
func (f *FakeBackend) Start() error {
	if f.BlockStart != nil {
		<-f.BlockStart
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.FailNext {
		f.FailNext = false
		return errFake
	}
	if f.active {
		f.overlap++
	}
	f.active = true
	f.starts++
	return nil
}

// Stop implements Backend.
func (f *FakeBackend) Stop() { f.mu.Lock(); f.active = false; f.stops++; f.mu.Unlock() }

// Active reports whether the fake sound is playing.
func (f *FakeBackend) Active() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.active }

// Counts are the number of Start calls, Stop calls and overlapping Starts.
func (f *FakeBackend) Counts() (starts, stops, overlaps int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.starts, f.stops, f.overlap
}

type fakeErr struct{}

func (fakeErr) Error() string { return "fake start failure" }

var errFake error = fakeErr{}
