package platform

import "sync"

// AudioHardwareSource delivers OS notifications that audio hardware was plugged or unplugged (WASAPI
// `IMMNotificationClient`, PipeWire/ALSA/udev). The platform implementation debounces a burst into one callback; the
// app then asks the engine to re-enumerate. Implementations must be safe for concurrent use; the callback may be called
// from any goroutine.
type AudioHardwareSource interface {
	Start(callback func())
	Stop()
}

// FakeAudioHardwareSource is the test double: tests call Fire. Safe for concurrent use. The zero value is ready.
type FakeAudioHardwareSource struct {
	mu sync.Mutex
	cb func()
}

// NewFakeAudioHardwareSource returns a stopped fake.
func NewFakeAudioHardwareSource() *FakeAudioHardwareSource { return &FakeAudioHardwareSource{} }

// Fire calls the registered callback, if any (with the lock held, as in Rust).
func (f *FakeAudioHardwareSource) Fire() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cb != nil {
		f.cb()
	}
}

// IsStarted reports whether a callback is registered.
func (f *FakeAudioHardwareSource) IsStarted() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cb != nil
}

// Start registers the callback (replacing any earlier one).
func (f *FakeAudioHardwareSource) Start(callback func()) {
	f.mu.Lock()
	f.cb = callback
	f.mu.Unlock()
}

// Stop drops the callback.
func (f *FakeAudioHardwareSource) Stop() {
	f.mu.Lock()
	f.cb = nil
	f.mu.Unlock()
}
