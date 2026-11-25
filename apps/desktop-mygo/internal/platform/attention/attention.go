// Package attention brings the app window in front, flashes the taskbar button or bounces the Dock icon when a call
// comes in (ported from Rust `foreground.rs`), over the MyGo window calls: Restore, Show, SetAlwaysOnTop, FlashFrame.
//
// What happens is a POLICY chosen per event from the window's state (ModeFor):
//
//	PolicySpec (default, ui-spec 2.4 / 6, PDN-4): an incoming call never un-hides, restores or focuses a window that
//	  is hidden, minimised or in the tray: it only flashes (the popup window and the tray carry the call). A window
//	  that is already visible and not minimised is brought to the front and focused unless it is focused already.
//	PolicyAlwaysRaise (the old app, owner requirement 2026-11-14 "always push the caller window in front"): restore,
//	  show and focus whatever the state.
//
//	state (visible, minimised, focused)      PolicySpec        PolicyAlwaysRaise
//	hidden (any)                             FlashOnly         RaiseAndFocus
//	visible, minimised                       FlashOnly         RaiseAndFocus
//	visible, not minimised, not focused      RaiseAndFocus     RaiseAndFocus
//	visible, not minimised, focused          None              RaiseAndFocus
//
// The product owner has not finally decided (PDN-4): the policy is configuration (Options.Policy), default spec.
//
// MyGo's Window.Show already focuses on every OS (verified in the MyGo source: Windows ShowWindow(SW_SHOW) +
// SetForegroundWindow; macOS showAboveParent(true), which for a window without a parent is makeKeyAndOrderFront:,
// then activateIgnoringOtherApps; Linux gtk_widget_show + gtk_window_present), so no separate Focus call follows it
// (Focus would repeat the same calls; on Windows it also restores a minimised window, which Restore does here). A MINIMISED window is restored first (Windows Show does not restore; macOS and
// Linux Restore deminiaturize/deiconify). MyGo has no foreground-lock workaround: on Windows Show may leave the
// window behind (then FlashFrame flashes the taskbar button), on Linux compositors decide (the window is marked
// urgent), on macOS the Dock icon bounces while the app is inactive. Rust used raw Win32 (TOPMOST, AttachThreadInput)
// and was a no-op on macOS/Linux.
//
// Goroutines: Update never blocks; one worker goroutine runs the window calls in order (MyGo window methods hop to
// the main thread themselves and block until done), so the window state is read on that goroutine, at the moment of
// the event. Close/Flush are bounded by CloseTimeout (do not call them from the MyGo main thread: it would wait for
// itself; they return ErrCloseTimeout / false after the bound and the worker is abandoned).
package attention

import (
	"errors"
	"strconv"
	"sync"
	"time"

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
	// Flashed: the window was left where it is (hidden, minimised) and only the flash was requested (FlashOnly).
	Flashed
	// NoAction: nothing was needed (the window is already visible and focused, mode None).
	NoAction
)

// Mode is what an incoming call does to the window.
type Mode int

// Mode values.
const (
	// RaiseAndFocus restores a minimised window, shows it, keeps it on top while ringing and focuses it.
	RaiseAndFocus Mode = iota
	// FlashOnly leaves the window as it is and flashes the taskbar button / bounces the Dock icon.
	FlashOnly
	// None does nothing.
	None
)

// String names the mode (never the empty string).
func (m Mode) String() string {
	switch m {
	case RaiseAndFocus:
		return "RaiseAndFocus"
	case FlashOnly:
		return "FlashOnly"
	case None:
		return "None"
	}
	return "Mode(" + strconv.Itoa(int(m)) + ")"
}

// Policy decides the Mode from the window state.
type Policy int

// Policy values.
const (
	// PolicySpec is the default: never un-hide, restore or focus a hidden or minimised window (ui-spec 2.4, PDN-4).
	PolicySpec Policy = iota
	// PolicyAlwaysRaise is the old app: always restore, show and focus.
	PolicyAlwaysRaise
)

// ModeFor is the pure decision table of the package doc. An unknown policy behaves as PolicySpec.
func ModeFor(visible, minimized, focused bool, policy Policy) Mode {
	if policy == PolicyAlwaysRaise {
		return RaiseAndFocus
	}
	switch {
	case !visible, minimized:
		return FlashOnly
	case focused:
		return None
	}
	return RaiseAndFocus
}

// CloseTimeout bounds every wait for the worker (Close, Flush).
const CloseTimeout = 2 * time.Second

// closeTimeout is the value in force (a variable only so that tests can shorten it).
var closeTimeout = CloseTimeout

// ErrCloseTimeout is returned by Close when the worker did not end within CloseTimeout and was abandoned.
var ErrCloseTimeout = errors.New("attention: worker did not stop in time; abandoned")

// Window is the MyGo window surface used (real: MyGoWindow; tests: FakeWindow).
type Window interface {
	Restore()
	Show()
	SetAlwaysOnTop(bool)
	FlashFrame(bool)
	// IsVisible: shown and not hidden (a minimised window is still visible, MyGo Window.IsVisible).
	IsVisible() bool
	IsFocused() bool
	IsMinimized() bool
}

// Options configures a Controller.
type Options struct {
	// Window returns the main window, nil when there is none (yet).
	Window func() Window
	// Policy chooses what an incoming call does per window state (default PolicySpec).
	Policy Policy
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

// Flush waits until everything queued before it ran (tests, shutdown), at most CloseTimeout; false when that did
// not happen (timeout or closed).
func (c *Controller) Flush() bool {
	ch := make(chan struct{})
	if !c.push(func() { close(ch) }) {
		return false
	}
	t := time.NewTimer(closeTimeout)
	defer t.Stop()
	select {
	case <-ch:
		return true
	case <-c.done:
		return false
	case <-t.C:
		return false
	}
}

// Close ends the worker after the queue ran, waiting at most CloseTimeout (then ErrCloseTimeout and the worker is
// abandoned). A second Close returns nil at once. Not for the MyGo main thread.
func (c *Controller) Close() error {
	c.mu.Lock()
	if c.shut {
		c.mu.Unlock()
		return nil
	}
	c.shut = true
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
	t := time.NewTimer(closeTimeout)
	defer t.Stop()
	select {
	case <-c.done:
		return nil
	case <-t.C:
		return ErrCloseTimeout
	}
}

func (c *Controller) push(f func()) bool {
	c.mu.Lock()
	if c.shut {
		c.mu.Unlock()
		return false
	}
	c.q = append(c.q, f)
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
	return true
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

// Raise performs the window calls synchronously (the pure sequence, testable with a fake window): it reads the window
// state, applies ModeFor(o.Policy) and
//   - RaiseAndFocus: restores a minimised window, puts it on top (when keepOnTop), shows it (which focuses it); if it
//     still has no focus, flashes;
//   - FlashOnly: only FlashFrame(true);
//   - None: nothing.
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
	minimized := w.IsMinimized()
	switch ModeFor(w.IsVisible(), minimized, w.IsFocused(), o.Policy) {
	case None:
		return NoAction
	case FlashOnly:
		w.FlashFrame(true)
		return Flashed
	}
	if minimized {
		w.Restore()
	}
	if keepOnTop {
		w.SetAlwaysOnTop(true)
	}
	w.Show() // shows and focuses on every OS (MyGo window.Show); no separate Focus call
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
