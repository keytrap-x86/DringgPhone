// Package audiohw implements core/platform.AudioHardwareSource (audio device hot-plug) as Rust `audio.rs` decided:
// POLLING on every OS, no native listener (CoreAudio property listeners, WASAPI IMMNotificationClient and
// PipeWire/PulseAudio events all need native objects; not ported, so no purego code is added and the package is
// pure Go). The source fires its callback every Period (Rust: 3 s) ONLY while armed with SetActive(true) (the Audio
// settings pane is open or a call is live); the app then asks the engine to refresh/re-enumerate
// (intents.AudioDeviceModel.HardwareChanged, which the core emits only when something changed). Idle: the goroutine
// sleeps. Nothing is diffed here, so there is no debounce beyond the period.
//
// Shutdown: Stop never waits for the goroutine (no MyGo call is made here, so nothing can deadlock against the MyGo
// main thread; a callback in flight finishes by itself), and it is safe to call twice or from any thread.
//
// Goroutines: Start launches one goroutine; the callback runs on it, without the package lock held (it may call
// SetActive/Stop). The callback must not block for long.
//
// The microphone-permission probe of Rust audio.rs (Windows registry) is outside this package's brief (needs the
// registry helpers of lot A/C) and is not ported here.
package audiohw

import (
	"sync"
	"time"

	"dringgphone/desktop/internal/core/platform"
)

// DefaultPeriod is the Rust polling period.
const DefaultPeriod = 3 * time.Second

// Source implements platform.AudioHardwareSource.
type Source struct {
	period time.Duration

	mu      sync.Mutex
	cb      func()
	active  bool
	stopped bool
	running bool
	wake    chan struct{}
}

var _ platform.AudioHardwareSource = (*Source)(nil)

// New builds a stopped source; period <= 0 means DefaultPeriod.
func New(period time.Duration) *Source {
	if period <= 0 {
		period = DefaultPeriod
	}
	return &Source{period: period, wake: make(chan struct{}, 1)}
}

func (s *Source) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// SetActive arms (pane open or call live) or disarms polling.
func (s *Source) SetActive(active bool) {
	s.mu.Lock()
	changed := s.active != active
	s.active = active
	s.mu.Unlock()
	if changed {
		s.poke()
	}
}

// IsActive reports whether the source is armed and started.
func (s *Source) IsActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active && s.cb != nil
}

// Start registers the callback (replacing any earlier one).
func (s *Source) Start(callback func()) {
	s.mu.Lock()
	s.cb = callback
	s.stopped = false
	spawn := !s.running
	s.running = true
	s.mu.Unlock()
	if spawn {
		go s.run()
	}
	s.poke()
}

// Stop drops the callback and ends the goroutine; idempotent.
func (s *Source) Stop() {
	s.mu.Lock()
	s.cb = nil
	s.stopped = true
	s.mu.Unlock()
	s.poke()
}

func (s *Source) run() {
	for {
		s.mu.Lock()
		if s.stopped {
			s.running = false
			s.mu.Unlock()
			return
		}
		armed := s.active && s.cb != nil
		s.mu.Unlock()
		if !armed {
			<-s.wake
			continue
		}
		select {
		case <-s.wake:
			continue // state changed: re-evaluate
		case <-time.After(s.period):
		}
		s.mu.Lock()
		cb := s.cb
		fire := s.active && !s.stopped && cb != nil
		s.mu.Unlock()
		if fire {
			cb()
		}
	}
}
