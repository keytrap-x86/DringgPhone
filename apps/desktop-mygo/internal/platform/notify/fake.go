package notify

import (
	"context"
	"sync"
)

// FakeSurface records Show/Close and lets tests click. Safe for concurrent use; the zero value is ready.
type FakeSurface struct {
	mu          sync.Mutex
	unsupported bool
	denyNext    bool
	showErr     error
	block       chan struct{}
	entered     chan struct{}
	log         []string // "show:<id>" / "close:<id>" in order
	shown       []Request
	clicks      map[string]func()
}

// SetUnsupported makes Supported false.
func (f *FakeSurface) SetUnsupported(v bool) { f.mu.Lock(); f.unsupported = v; f.mu.Unlock() }

// DenyNext makes every Show fail with ErrDenied.
func (f *FakeSurface) DenyNext(v bool) { f.mu.Lock(); f.denyNext = v; f.mu.Unlock() }

// SetShowError makes every Show fail with err (nil: succeed again). ErrDenied is handled like a denial.
func (f *FakeSurface) SetShowError(err error) { f.mu.Lock(); f.showErr = err; f.mu.Unlock() }

// BlockShows makes every Show wait for a value on ch or for its context (a permission prompt left open). entered
// (optional, buffered) receives one value per Show that started waiting.
func (f *FakeSurface) BlockShows(ch, entered chan struct{}) {
	f.mu.Lock()
	f.block, f.entered = ch, entered
	f.mu.Unlock()
}

// Supported implements Surface.
func (f *FakeSurface) Supported() bool { f.mu.Lock(); defer f.mu.Unlock(); return !f.unsupported }

// Show implements Surface.
func (f *FakeSurface) Show(ctx context.Context, r Request) error {
	f.mu.Lock()
	block, entered := f.block, f.entered
	f.mu.Unlock()
	if block != nil {
		if entered != nil {
			entered <- struct{}{}
		}
		select {
		case <-block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.denyNext {
		return ErrDenied
	}
	if f.showErr != nil {
		return f.showErr
	}
	f.log = append(f.log, "show:"+r.ID)
	f.shown = append(f.shown, r)
	if f.clicks == nil {
		f.clicks = map[string]func(){}
	}
	f.clicks[r.ID] = r.OnClick
	return nil
}

// Close implements Surface.
func (f *FakeSurface) Close(id string) {
	f.mu.Lock()
	f.log = append(f.log, "close:"+id)
	delete(f.clicks, id)
	f.mu.Unlock()
}

// Log is the ordered operations.
func (f *FakeSurface) Log() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.log...)
}

// Shown is every Request shown.
func (f *FakeSurface) Shown() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Request(nil), f.shown...)
}

// Click simulates the user clicking the notification; false if none is live.
func (f *FakeSurface) Click(id string) bool {
	f.mu.Lock()
	fn := f.clicks[id]
	f.mu.Unlock()
	if fn == nil {
		return false
	}
	fn()
	return true
}
