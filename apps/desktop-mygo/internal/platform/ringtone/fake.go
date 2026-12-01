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
	preloads int
	customs  []*Decoded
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

var _ Library = (*FakeBackend)(nil)

// Preload implements Library; counts the calls.
func (f *FakeBackend) Preload() error { f.mu.Lock(); f.preloads++; f.mu.Unlock(); return nil }

// SetCustom implements Library; records every argument, nil included.
func (f *FakeBackend) SetCustom(d *Decoded) {
	f.mu.Lock()
	f.customs = append(f.customs, d)
	f.mu.Unlock()
}

// Preloads is the number of Preload calls.
func (f *FakeBackend) Preloads() int { f.mu.Lock(); defer f.mu.Unlock(); return f.preloads }

// Customs is every SetCustom argument, in call order.
func (f *FakeBackend) Customs() []*Decoded {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*Decoded(nil), f.customs...)
}

// Custom is the current custom sound (the last SetCustom argument, nil if none or cleared).
func (f *FakeBackend) Custom() *Decoded {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.customs) == 0 {
		return nil
	}
	return f.customs[len(f.customs)-1]
}

type fakeErr struct{}

func (fakeErr) Error() string { return "fake start failure" }

var errFake error = fakeErr{}
