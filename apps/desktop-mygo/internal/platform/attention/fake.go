package attention

import "sync"

// FakeWindow records the calls made on it. The zero value is ready.
type FakeWindow struct {
	mu        sync.Mutex
	Focusable bool // Focus() succeeds
	Minimized bool
	focused   bool
	calls     []string
}

func (f *FakeWindow) rec(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }

// Calls is the ordered call log.
func (f *FakeWindow) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// Restore implements Window.
func (f *FakeWindow) Restore() { f.rec("restore"); f.mu.Lock(); f.Minimized = false; f.mu.Unlock() }

// Show implements Window.
func (f *FakeWindow) Show() { f.rec("show") }

// Focus implements Window.
func (f *FakeWindow) Focus() { f.rec("focus"); f.mu.Lock(); f.focused = f.Focusable; f.mu.Unlock() }

// SetAlwaysOnTop implements Window.
func (f *FakeWindow) SetAlwaysOnTop(v bool) {
	if v {
		f.rec("top")
	} else {
		f.rec("untop")
	}
}

// FlashFrame implements Window.
func (f *FakeWindow) FlashFrame(v bool) {
	if v {
		f.rec("flash")
	} else {
		f.rec("unflash")
	}
}

// IsFocused implements Window.
func (f *FakeWindow) IsFocused() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.focused }

// IsMinimized implements Window.
func (f *FakeWindow) IsMinimized() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.Minimized }
