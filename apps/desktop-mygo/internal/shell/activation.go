package shell

import "sync"

// Activation defers requests to show a window until it exists and is ready.
// The zero value queues requests, including those that arrive before the
// window is created (second launch, tray, viewer "open home"). It was copied
// from the former app's activation helper (wails-final:internal/webviewruntime).
//
// Safe for concurrent use. Request never blocks on the window: the callback
// runs on the caller's goroutine, outside the lock.
type Activation struct {
	mu       sync.Mutex
	activate func()
	pending  bool
}

// Request activates a ready window, or remembers one pending activation
// (any number of queued requests coalesce into one).
func (a *Activation) Request() {
	a.mu.Lock()
	activate := a.activate
	if activate == nil {
		a.pending = true
	}
	a.mu.Unlock()
	if activate != nil {
		activate()
	}
}

// Ready installs the activation callback and delivers a queued request.
// Later calls are ignored.
func (a *Activation) Ready(activate func()) {
	a.mu.Lock()
	if a.activate != nil {
		a.mu.Unlock()
		return
	}
	a.activate = activate
	pending := a.pending
	a.pending = false
	a.mu.Unlock()
	if pending {
		activate()
	}
}
