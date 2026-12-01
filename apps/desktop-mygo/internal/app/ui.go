package app

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"dringgphone/desktop/internal/core/domain"
)

// This file is everything of the main window's life that does not need the toolkit itself, so that main.go stays thin and
// the rules are tested with a fake window: one window at most, focus follows the real focus, results are always posted to the
// UI goroutine, and every way out of the process runs the shutdown.

// UIWindow is what MainUI needs from a window. *mygo.Window satisfies it as it is.
type UIWindow interface {
	// Show shows the window and focuses it.
	Show()
	IsFocused() bool
	OnFocus(fn func()) (off func())
	OnBlur(fn func()) (off func())
	OnClosed(fn func()) (off func())
	// Update runs fn on the UI goroutine (asynchronously) and redraws.
	Update(fn func())
}

// CloseRequestWindow is the optional second interface of a UIWindow whose close can be prevented (MyGo's Window.OnClose with
// CloseEvent.PreventDefault; main.go adapts it, this package imports no toolkit). fn runs on the UI goroutine just before the
// window closes and returns true to keep it open. MainUI uses it, when the window has it, to refuse a close that would quit
// the app over a live call and to ask the question in the window that is still open (Core.CloseRequested).
type CloseRequestWindow interface {
	OnCloseRequest(fn func() (prevent bool)) (off func())
}

// UIToolkit is what MainUI takes from the toolkit.
type UIToolkit struct {
	// Post runs fn on the UI goroutine, ALWAYS asynchronously and never inline on the caller (mygo.App.WhenReady: on a ready
	// app it is posted to the main thread; before that it waits for the app to be ready). A post after the event loop ended
	// is dropped by the toolkit.
	Post func(fn func())
	// NewWindow creates the main window. Called on the UI goroutine only.
	NewWindow func() (UIWindow, error)
	// Changed runs on the UI goroutine after the main window opens, closes or changes focus.
	// The incoming popup uses it to follow focus even when the core's state did not change.
	Changed func()
	// OpenFailed may show the failure to a user who has no terminal. It receives a fixed,
	// secret-free message; shutdown and exit code 1 are handled by MainUI.
	OpenFailed func(message string)
}

// MainUI owns the main window of the application: it opens it (at most one), keeps the core's foreground mark true to the
// window's real focus, tells the core when it closes, and provides the UIHooks the core calls from any goroutine.
type MainUI struct {
	core *Core
	tk   UIToolkit

	mu   sync.Mutex
	win  UIWindow
	offs []func()
}

// NewMainUI builds the controller. It opens nothing: call Open (on the UI goroutine) or let the core's ShowMain hook do it.
func NewMainUI(c *Core, tk UIToolkit) *MainUI { return &MainUI{core: c, tk: tk} }

// Window is the open main window, nil when there is none.
func (u *MainUI) Window() UIWindow {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.win
}

// Open shows the main window: IDEMPOTENT. When it exists it is shown and focused (a launch link, a second "Show" from the
// tray), when it does not (never opened, or closed to the tray) it is created. UI goroutine only.
//
// The foreground mark is NOT set here: an app that is launched in the background, or sits in the tray, has a window that is
// not focused, and an incoming-call notification must not be suppressed then. It follows the window's focus and blur
// events; if the window is already focused by the time the first frame is posted, it is set then.
func (u *MainUI) Open() {
	if u.core.Quitting() {
		return
	}
	u.mu.Lock()
	if w := u.win; w != nil {
		u.mu.Unlock()
		showMainWindow(w)
		return
	}
	u.mu.Unlock()
	w, err := u.tk.NewWindow()
	if err != nil || w == nil {
		// UI-017: window creation must fail through the normal, bounded shutdown,
		// with a useful message and status 1, rather than a nil dereference.
		const message = "the main window could not be opened"
		fmt.Fprintln(u.core.deps.Stderr, "[dringg] "+message)
		if u.tk.OpenFailed != nil {
			u.tk.OpenFailed(message)
		}
		u.core.SetExitCode(ExitFailed)
		u.core.RequestQuit(nil)
		return
	}
	u.mu.Lock()
	if u.win != nil { // another Open won (it cannot on the UI goroutine, but the invariant is cheap)
		other := u.win
		u.mu.Unlock()
		showMainWindow(other)
		return
	}
	u.win = w
	u.mu.Unlock()
	offs := []func(){
		w.OnFocus(func() {
			if u.current(w) {
				u.core.SetMainForeground(true)
				u.changed()
			}
		}),
		w.OnBlur(func() {
			if u.current(w) {
				u.core.SetMainForeground(false)
				u.changed()
			}
		}),
		w.OnClosed(func() { u.closed(w) }),
	}
	if cw, ok := w.(CloseRequestWindow); ok {
		offs = append(offs, cw.OnCloseRequest(u.core.CloseRequested))
	}
	u.mu.Lock()
	u.offs = offs
	u.mu.Unlock()
	u.core.WindowOpened()
	// Own this contract rather than relying on a toolkit's deferred first-show.
	// Handlers and the shell binding are installed before Show can deliver focus.
	showMainWindow(w)
	u.changed()
	w.Update(func() {
		if u.current(w) && w.IsFocused() {
			u.core.SetMainForeground(true)
		}
	})
}

// showMainWindow makes explicit user/launch requests visible even after minimization.
// MyGo's Show focuses but does not deminiaturize on every desktop backend.
func showMainWindow(w UIWindow) {
	if r, ok := w.(interface {
		IsMinimized() bool
		Restore()
	}); ok && r.IsMinimized() {
		r.Restore()
	}
	w.Show()
}

// OpenIncoming runs on the UI goroutine, after the appearance gate. The request
// may have waited while a short-lived fork ended; only a still-ringing call can
// open or activate a window. Ordinary store/registration updates never call it.
func (u *MainUI) OpenIncoming() {
	if u.core.Quitting() {
		return
	}
	for _, call := range u.core.store.State().Calls {
		if call.State == domain.CallIncoming {
			u.Open()
			return
		}
	}
	if u.core.handoff.ring.Load() { // a handoff offered to this device rings like a call (handoff.go)
		u.Open()
	}
}

func (u *MainUI) current(w UIWindow) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.win == w
}

func (u *MainUI) changed() {
	if u.tk.Changed != nil {
		u.tk.Changed()
	}
}

// closed is the window's close: the window is forgotten, the foreground mark cleared, and the core decides (keep running in
// the tray, or quit).
func (u *MainUI) closed(w UIWindow) {
	u.mu.Lock()
	if u.win != w {
		u.mu.Unlock()
		return
	}
	u.win = nil
	offs := u.offs
	u.offs = nil
	u.mu.Unlock()
	for _, off := range offs {
		if off != nil {
			off()
		}
	}
	u.core.WindowClosed() // clears SetMainForeground itself
	u.changed()
}

// Hooks are the UIHooks of the core. Dispatch posts to the UI goroutine through the window when there is one and through the
// toolkit when there is none: never inline on the caller. ShowMain opens or shows the window on the UI goroutine.
func (u *MainUI) Hooks() UIHooks {
	return UIHooks{
		Dispatch: func(fn func()) {
			if w := u.Window(); w != nil {
				w.Update(fn)
				return
			}
			u.tk.Post(fn)
		},
		ShowMain: func() { u.tk.Post(u.Open) },
	}
}

// FinishShutdownBudget is how long FinishRun waits for a shutdown that was not complete when the toolkit returned.
const FinishShutdownBudget = 10 * time.Second

// FinishRun is what the process does when the toolkit's Run returns, on EVERY path: with no core (it was never built: the
// instance server, URL watcher and watchdog of phase 1 are released), with a core (the shutdown is run now unless it has
// finished, bounded), after an error of the toolkit (reported on stderr, exit code 1) or a normal return (the core's exit
// code). Idempotent.
func FinishRun(b *Boot, c *Core, runErr error, stderr io.Writer) int {
	if runErr != nil {
		fmt.Fprintln(stderr, runErr)
	}
	if c == nil {
		b.Abort()
		if runErr != nil {
			return ExitFailed
		}
		return ExitOK
	}
	if !c.Shutdown(FinishShutdownBudget) {
		fmt.Fprintln(stderr, "[dringg] the shutdown did not finish in time; exiting")
	}
	if runErr != nil {
		return ExitFailed
	}
	return c.ExitCode()
}

// StderrIsTerminal reports whether f is a terminal: a launch from a terminal reads stderr, a launch from the Dock, the Start
// menu or a launcher does not, and a failure must then be shown in a message box.
func StderrIsTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
