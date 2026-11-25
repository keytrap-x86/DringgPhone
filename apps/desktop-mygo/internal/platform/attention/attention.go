// Package attention brings the app window in front, flashes the taskbar button or bounces the Dock icon when a call
// comes in (ported from Rust `foreground.rs`, owner requirement 2026-11-14: "always push the caller window in front
// when a call is received"), over the MyGo window calls: Restore, Show, Focus, SetAlwaysOnTop, FlashFrame.
//
// Policy comes from present.IncomingAttentionBetween (Raise / Release / Unchanged); this package only maps it to
// window calls. Differences from Rust (parity notes in the report): Rust used raw Win32 (SetWindowPos TOPMOST,
// AttachThreadInput to pass the foreground lock, FlashWindowEx) and was a no-op on macOS/Linux; MyGo has no
// foreground-lock workaround, so on Windows Focus() may leave the window behind (then FlashFrame flashes the taskbar
// button), on Linux compositors decide (the window is marked urgent), on macOS the Dock icon bounces while the app is
// inactive.
//
// Goroutines: Update never blocks; one worker goroutine runs the window calls in order (MyGo window methods hop to
// the main thread themselves and block until done).
package attention

import (
	"sync"

	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

// Raised is what a raise achieved (Rust `Raised`).
type Raised int

// Raised values.
const (
	// Focused: the window is in front and has keyboard focus.
	Focused Raised = iota
	// OnTop: in front, but the OS did not hand over focus (the taskbar button flashes / the Dock bounces).
	OnTop
	// NotFound: there is no window.
	NotFound
	// Unsupported: nothing to do here.
	Unsupported
)

// Window is the MyGo window surface used (real: MyGoWindow; tests: FakeWindow).
type Window interface {
	Restore()
	Show()
	Focus()
	SetAlwaysOnTop(bool)
	FlashFrame(bool)
	IsFocused() bool
	IsMinimized() bool
}

// Options configures a Controller.
type Options struct {
	// Window returns the main window, nil when there is none (yet).
	Window func() Window
	// Unsupported turns every request into a no-op reporting Unsupported.
	Unsupported bool
	// OnResult (optional) receives each raise result on the worker goroutine.
	OnResult func(Raised)
}

// Controller applies attention requests.
type Controller struct {
	opts Options
	mu   sync.Mutex
	q    []func()
	wake chan struct{}
	done chan struct{}
	shut bool
}

// New starts the worker goroutine; Close ends it.
func New(o Options) *Controller {
	c := &Controller{opts: o, wake: make(chan struct{}, 1), done: make(chan struct{})}
	go c.run()
	return c
}

// Update compares two states with present.IncomingAttentionBetween and queues Raise or Release.
func (c *Controller) Update(old, next *state.AppState) {
	switch present.IncomingAttentionBetween(old, next) {
	case present.AttentionRaise:
		c.Raise(true)
	case present.AttentionRelease:
		c.Release()
	}
}

// Raise queues a raise; keepOnTop keeps the window above the others until Release (the ringing period).
func (c *Controller) Raise(keepOnTop bool) { c.push(func() { c.report(Raise(c.opts, keepOnTop)) }) }

// Release queues the end of the insistence: the window returns to the normal z-order and the flash stops.
func (c *Controller) Release() { c.push(func() { Release(c.opts) }) }

func (c *Controller) report(r Raised) {
	if c.opts.OnResult != nil {
		c.opts.OnResult(r)
	}
}

// Flush blocks until everything queued before it ran (tests, shutdown).
func (c *Controller) Flush() {
	ch := make(chan struct{})
	c.push(func() { close(ch) })
	select {
	case <-ch:
	case <-c.done:
	}
}

// Close ends the worker after the queue ran.
func (c *Controller) Close() {
	c.mu.Lock()
	if c.shut {
		c.mu.Unlock()
		return
	}
	c.shut = true
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
	<-c.done
}

func (c *Controller) push(f func()) {
	c.mu.Lock()
	if c.shut {
		c.mu.Unlock()
		return
	}
	c.q = append(c.q, f)
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *Controller) run() {
	defer close(c.done)
	for {
		c.mu.Lock()
		batch, shut := c.q, c.shut
		c.q = nil
		c.mu.Unlock()
		for _, f := range batch {
			f()
		}
		if len(batch) == 0 {
			if shut {
				return
			}
			<-c.wake
		}
	}
}

// Raise performs the window calls synchronously (the pure sequence, testable with a fake window): restore a
// minimised window, put it on top (when keepOnTop), show and focus it; if it did not get focus, flash.
func Raise(o Options, keepOnTop bool) Raised {
	if o.Unsupported {
		return Unsupported
	}
	var w Window
	if o.Window != nil {
		w = o.Window()
	}
	if w == nil {
		return NotFound
	}
	if w.IsMinimized() {
		w.Restore()
	}
	if keepOnTop {
		w.SetAlwaysOnTop(true)
	}
	w.Show()
	w.Focus()
	if w.IsFocused() {
		return Focused
	}
	w.FlashFrame(true)
	return OnTop
}

// Release puts the window back in the normal z-order and stops the flash (Rust `release`).
func Release(o Options) {
	if o.Unsupported || o.Window == nil {
		return
	}
	if w := o.Window(); w != nil {
		w.SetAlwaysOnTop(false)
		w.FlashFrame(false)
	}
}
