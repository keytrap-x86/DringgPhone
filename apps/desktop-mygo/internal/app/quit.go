package app

import (
	"sync"
	"time"

	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

// ---- decisions (pure; the screens call them, tables test them) ----

// CloseAction is what closing the main window does.
type CloseAction int

const (
	// KeepRunning: the window is closed (not hidden), the engine, registrations and calls keep running; the tray reopens it.
	KeepRunning CloseAction = iota
	// QuitApp: the app quits (the engine is shut down first).
	QuitApp
)

// DecideWindowClosed is the window-closed hook of Rust `app::init`: when the user closes the main window the app keeps
// running only if it has a tray icon that is actually shown AND the keep-running preference is on; otherwise (no OS
// integration, no tray, preference off) it quits. `quitting` (a quit already runs) never starts another.
func DecideWindowClosed(osIntegration, trayShown, keepRunningPref, quitting bool) CloseAction {
	if quitting {
		return KeepRunning // the quit in progress finishes by itself
	}
	if osIntegration && trayShown && keepRunningPref {
		return KeepRunning
	}
	return QuitApp
}

// DecideStartHidden is the `--start-in-tray` rule: the window is not opened only when the flag is given and the app
// would keep running without a window (a tray is shown and the preference is on). Otherwise the window opens normally and
// the flag has no effect, without a message.
func DecideStartHidden(startInTray, keepsRunningAfterClose bool) bool {
	return startInTray && keepsRunningAfterClose
}

// QuitDecision is the answer of the quit rule for a request from the tray or the menu.
type QuitDecision struct {
	// Confirm: the user must confirm first (a call is live); Live is how many.
	Confirm bool
	Live    int
}

// DecideQuit is the quit rule (Rust `quit_confirming_calls`, present.QuitNeedsConfirmation), shared by every path: with live calls
// the main window comes forward and asks; otherwise the app quits at once. (The confirmation panel's own button calls
// ConfirmPendingQuit.)
func DecideQuit(s *state.AppState) QuitDecision { return DecideQuitWith(s, false) }

// DecideQuitWith is DecideQuit when this device may also be the source of a handoff in progress (handoff): its call is parked
// at the provider and only this device would retrieve it, so it counts as one live call.
func DecideQuitWith(s *state.AppState, handoff bool) QuitDecision {
	live := present.LiveCallCount(s)
	if handoff {
		live = max(live, 1)
	}
	if live > 0 {
		return QuitDecision{Confirm: true, Live: live}
	}
	return QuitDecision{}
}

// CloseRequest is the answer of the close-request rule: the user asked to close the main window.
type CloseRequest int

const (
	// CloseAllow: the window may close (the close hook then decides whether the app keeps running or quits).
	CloseAllow CloseRequest = iota
	// CloseAsk: the window stays open and the pending-quit confirmation is shown in it (a call is live and closing the
	// window would end the app).
	CloseAsk
)

// DecideCloseRequest is the rule applied BEFORE the window closes (MyGo's preventable close event): when the close would
// quit the app (see DecideWindowClosed) and a call is live, the window must not vanish with the question unanswered, so the
// close is refused and the confirmation is asked in the window that is still open. Everything else is allowed: a close
// that keeps the app running (the call goes on in the tray), a close with no live call (the app quits at once), a close
// while a quit already runs, and the OS ending the session (it cannot wait).
func DecideCloseRequest(osIntegration, trayShown, keepRunningPref, quitting, sessionEnding bool, s *state.AppState) CloseRequest {
	return decideCloseRequest(osIntegration, trayShown, keepRunningPref, quitting, sessionEnding, DecideQuit(s))
}

func decideCloseRequest(osIntegration, trayShown, keepRunningPref, quitting, sessionEnding bool, d QuitDecision) CloseRequest {
	if sessionEnding || quitting {
		return CloseAllow
	}
	if DecideWindowClosed(osIntegration, trayShown, keepRunningPref, quitting) == KeepRunning {
		return CloseAllow
	}
	if d.Confirm {
		return CloseAsk
	}
	return CloseAllow
}

// NativeQuit is the answer of the OS quit rule (the macOS menu Quit and Cmd+Q, SIGINT, SIGTERM, any request of the toolkit to
// quit, and the OS ending the session).
type NativeQuit int

const (
	// NativeQuitDone: the shutdown has finished; the toolkit goes on (nothing to prevent).
	NativeQuitDone NativeQuit = iota
	// NativeQuitSession: the OS ends the session; the shutdown ran synchronously (nothing may be prevented or asked).
	NativeQuitSession
	// NativeQuitRunning: a quit is already running; the toolkit's own quit is prevented (the process ends with App.Exit).
	NativeQuitRunning
	// NativeQuitAsk: a call is live; the toolkit's quit is prevented and the confirmation is asked in the main window.
	NativeQuitAsk
	// NativeQuitNow: no call is live; the toolkit's quit is prevented and the shutdown starts (the process ends with
	// App.Exit(code), which keeps the exit code).
	NativeQuitNow
	// NativeQuitRefused: the registered quit asker (SetQuitAsker) refused for now; the toolkit's quit is prevented, the main window
	// is brought forward (its guard is there), and nothing quits until the asker calls proceed, which asks the whole question
	// again.
	NativeQuitRefused
)

// Prevent reports whether the toolkit's own quit must be prevented (everything but the two that let it go on).
func (n NativeQuit) Prevent() bool { return n != NativeQuitDone && n != NativeQuitSession }

// DecideNativeQuit is the OS quit rule, pure. The session end never asks (it cannot wait), a finished or running shutdown
// never asks again (no loop: after the user confirmed, the quit proceeds once), otherwise a live call asks first.
func DecideNativeQuit(sessionEnding, done, quitting bool, s *state.AppState) NativeQuit {
	return decideNativeQuit(sessionEnding, done, quitting, DecideQuit(s))
}

func decideNativeQuit(sessionEnding, done, quitting bool, d QuitDecision) NativeQuit {
	switch {
	case done:
		return NativeQuitDone
	case sessionEnding:
		return NativeQuitSession
	case quitting:
		return NativeQuitRunning
	case d.Confirm:
		return NativeQuitAsk
	}
	return NativeQuitNow
}

// OnNativeQuit is the toolkit's before-quit hook (main.go calls it and prevents the toolkit's default when Prevent is
// true). It performs the decision of DecideNativeQuit: the session end runs ShutdownSession (synchronous, bounded, engine
// first), a live call asks (askQuitOnce: the toolkit's quit is prevented, the app stays, the call is untouched until the user
// answers: ConfirmPendingQuit quits, CancelQuit stays; a repeated OS quit only brings the window forward again), anything else
// starts the shutdown.
func (c *Core) OnNativeQuit(sessionEnding bool) NativeQuit {
	done := false
	select {
	case <-c.quitDone:
		done = true
	default:
	}
	d := decideNativeQuit(sessionEnding, done, c.quitting.Load(), c.decideQuit())
	switch d {
	case NativeQuitSession:
		c.ShutdownSession(SessionShutdownBudget)
	case NativeQuitAsk:
		// Never QuitConfirming: its "a second request confirms" would let a repeated or doubly delivered OS quit (a held Cmd+Q,
		// the menu item and the window shortcut for one press) end the app over the call unanswered. Only the screens' Quit
		// button (ConfirmPendingQuit) answers a question raised from here.
		c.askQuitOnce()
	case NativeQuitNow:
		// no call is live: the only thing that can still hold the quit is the screens' own unsaved work
		if !c.askQuitAsker(func() { c.OnNativeQuit(false) }) {
			return NativeQuitRefused
		}
		c.RequestQuit(nil)
	}
	return d
}

// SetQuitAsker registers the screens' "may I quit?" question for the quits that do NOT pass through the window: the OS menu and
// Cmd+Q, a signal (OnNativeQuit) and the tray's Quit. It has the shape of the shell's Leaver.CanLeave: ask(proceed) returns true
// when the app may quit now (proceed must NOT be called); it returns false when it may not: the screen shows its own guard
// ("Discard the changes?") and, if the user confirms, calls proceed (UI goroutine, later, at most once), which STARTS THE
// QUIT OVER (the live-call question is asked again, then ask again, which then answers true). If the user cancels, the screen
// never calls proceed.
//
// The contract, for the screen:
//   - Register ONCE (at mount), not per render or per window: every registration, like every ask, invalidates the proceed of
//     the guard that is showing.
//   - On EVERY ask replace the proceed you stored: only the newest one works, an older one does nothing (the user asked again;
//     a guard that lingers can never quit the app on an old question).
//   - A screen that no longer exists (unmounted, its window gone for good) must answer true, or unregister with nil: the core
//     cannot tell, and a refusal nobody can answer would leave the tray's Quit doing nothing. A refusal brings the main window
//     forward through UIHooks.ShowMain (reopening it when it was closed to the tray), which is the screen's chance to draw the
//     guard; ShowMain is asynchronous, so the guard may appear a moment after ask returned.
//   - ask must not panic: if it does, the core logs it (the panic's type only) and lets the quit proceed (fail open; the app is
//     never unquittable and the graceful shutdown runs).
//
// Threads: ask runs on the UI goroutine. OnNativeQuit is already called there (the toolkit's before-quit hook); the tray's click
// arrives on its own goroutine and is posted through UIHooks.Dispatch first.
//
// Not asked: the OS ending the session (it cannot wait; ShutdownSession), a quit started in the window (the shell asks its
// Leaver itself, then ConfirmPendingQuit), and a quit that needs the live-call confirmation (that question is answered in the
// window, which asks): with a call live, including one that only rings, the asker is not consulted by the OS or tray quit.
// With no asker registered nothing changes. nil removes it.
//
// LIMITATION, read from MyGo v0.10.0 (events.go, app.go, signal_unix.go): the before-quit event carries only SessionEnding.
// SIGINT and SIGTERM "quit the application like Quit, cancelable", through the same event, so a termination signal cannot be
// told from the menu's Quit and the asker is consulted for it too. MyGo ends the process on a second signal, so a refused
// signal does not make the app unkillable, and a process manager's SIGKILL is not a quit at all. Nothing here guesses a
// signal from the call's timing.
func (c *Core) SetQuitAsker(ask func(proceed func()) bool) {
	c.quitAskMu.Lock()
	c.quitAsker = ask
	c.quitAskGen++
	c.quitAskMu.Unlock()
}

// askQuitAsker asks the registered asker; true when the quit may go on. again re-runs the whole request when the asker later
// calls proceed. A refusal brings the main window forward, because the guard is drawn in it.
func (c *Core) askQuitAsker(again func()) bool {
	c.quitAskMu.Lock()
	ask := c.quitAsker
	c.quitAskGen++
	gen := c.quitAskGen
	c.quitAskMu.Unlock()
	if ask == nil {
		return true
	}
	var once sync.Once
	proceed := func() {
		once.Do(func() {
			c.quitAskMu.Lock()
			stale := gen != c.quitAskGen
			c.quitAskMu.Unlock()
			if !stale && !c.quitting.Load() {
				again()
			}
		})
	}
	if c.callAsker(ask, proceed) {
		return true
	}
	c.showMain()
	return false
}

// callAsker runs the asker; a panic is logged (its type only: a panic value could carry anything) and the quit may proceed.
func (c *Core) callAsker(ask func(proceed func()) bool, proceed func()) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			c.log.printf("the quit asker panicked (%T): the quit goes on", r)
			ok = true
		}
	}()
	return ask(proceed)
}

// quitFromOS is the tray's Quit: QuitConfirming with the asker consulted where the app would quit at once. It is called from the
// tray's goroutine; the question itself runs on the UI goroutine.
func (c *Core) quitFromOS() {
	c.quitAskMu.Lock()
	has := c.quitAsker != nil
	c.quitAskMu.Unlock()
	if !has {
		c.QuitConfirming()
		return
	}
	c.deliver(func() {
		defer func() {
			if r := recover(); r != nil { // whatever failed in the question, the app must stay quittable
				c.log.printf("the tray quit failed (%T): the quit goes on", r)
				c.RequestQuit(nil)
			}
		}()
		c.quitConfirming(true)
	})
}

// CloseRequested is the main window's close-request hook (MainUI wires it to the toolkit's preventable close event): it
// reports whether the close must be prevented. See DecideCloseRequest. When it is, the pending-quit confirmation is raised
// (QuitConfirming: the hook or Snapshot.QuitPending) and the window is brought forward; a second close request while the
// question is open only brings it forward again (it never answers it: only the screens' Quit or Stay buttons do, or a second
// QUIT request from the tray, the menu or Cmd+Q).
//
// With no call live, a close that WOULD quit (no tray shown, or keep-running off) asks the quit asker (SetQuitAsker, same contract
// as the OS quit): yes lets the close go on (and WindowClosed does not ask again); no returns true (the close is prevented, the
// main window is brought forward and the screen shows its guard), and the screen's later proceed starts the close-quit decision
// over (closeQuitAgain: live-call question first, then the asker). A close that only hides to the tray never asks: the window is
// closed, not hidden, but the shell Window (main.go's root, which only unbinds) keeps its destinations, so an unsaved form is still
// there when the tray reopens the window. The return value and its meaning for the toolkit are unchanged: true prevents the close.
func (c *Core) CloseRequested() (prevent bool) {
	if c.sessionEnding.Load() {
		return false
	}
	if decideCloseRequest(c.os != nil, c.TrayStatus().Availability == TrayShown, c.keepRunning.Load(), c.quitting.Load(), false, c.decideQuit()) == CloseAsk {
		c.askQuitOnce() // the live-call question, answered in the window (whose Quit button asks the screen's own Leaver)
		return true
	}
	if !c.closeWouldQuit() {
		return false // a close to the tray (or a quit already running): the window goes, the screens' state stays
	}
	// The close quits and no call is live: the screens may still hold unsaved work, so the quit asker is asked (SetQuitAsker).
	if !c.askQuitAsker(c.closeQuitAgain) {
		return true
	}
	c.closeAsked.Store(true) // WindowClosed, which follows, does not ask a second time
	return false
}

// closeWouldQuit: closing the main window now would end the app (no tray shown or keep-running off, and no quit already running).
func (c *Core) closeWouldQuit() bool {
	return DecideWindowClosed(c.os != nil, c.TrayStatus().Availability == TrayShown, c.keepRunning.Load(), c.quitting.Load()) == QuitApp
}

// closeQuitAgain is the proceed of a refused close: the close-quit decision starts over from the top. A live call asks the
// live-call question (once; the window's Quit button then asks the screen's Leaver itself); otherwise the asker is asked
// again, and when it agrees the app quits. If the app would meanwhile keep running after a close (the tray appeared, or the
// preference was turned on) nothing quits: the window is still open and the user closes it again.
func (c *Core) closeQuitAgain() {
	if c.sessionEnding.Load() || !c.closeWouldQuit() {
		return
	}
	if c.decideQuit().Confirm {
		c.askQuitOnce()
		return
	}
	if !c.askQuitAsker(c.closeQuitAgain) {
		return
	}
	c.RequestQuit(nil)
}

// askQuitOnce asks the quit confirmation, or only brings the window forward when the question is already open.
func (c *Core) askQuitOnce() {
	if c.quitPending.Load() {
		c.showMain()
		return
	}
	c.QuitConfirming()
}

// WindowClosed is the main window's closed hook: it decides and, for QuitApp, starts the quit. It returns the decision.
//
// It never blocks: the keep-running preference is read from a cached value (SetKeepRunningInTray updates it), not from the
// preferences file. The main window no longer has the focus nor exists: the foreground mark is cleared (otherwise an
// incoming-call notification would be suppressed while the app sits in the tray).
//
// A close that reaches here with a call live (the window was not asked first, or a call began after CloseRequested) does
// not quit over it: the quit is asked (QuitConfirming brings the window back) and the app keeps running (KeepRunning).
func (c *Core) WindowClosed() CloseAction {
	c.SetMainForeground(false)
	c.mainShown.Store(false)
	c.MainWindowHidden() // no settings pane is on screen any more
	a := DecideWindowClosed(c.os != nil, c.TrayStatus().Availability == TrayShown, c.keepRunning.Load(), c.quitting.Load())
	if a == QuitApp {
		if !c.sessionEnding.Load() && c.decideQuit().Confirm {
			c.askQuitOnce()
			return KeepRunning
		}
		// The close already got its yes from the asker in CloseRequested; a window that could not be asked first (its close is
		// not preventable) is asked now: a refusal reopens the window (the guard is drawn there) and the app keeps running.
		if !c.sessionEnding.Load() && !c.closeAsked.Swap(false) && !c.askQuitAsker(c.closeQuitAgain) {
			return KeepRunning
		}
		c.RequestQuit(nil)
	}
	return a
}

// QuitConfirming is the tray / menu quit: with live calls the main window comes forward and asks the user; otherwise it
// quits at once.
//
//   - With a ConfirmQuit hook installed, the hook asks (and the screens then call RequestQuit).
//   - Without one (the screens lot has not wired it) the quit is DEFERRED, not lost and not forced: Snapshot.QuitPending
//     becomes true (with QuitLive), the window comes forward, and the screens render the confirmation and answer with
//     ConfirmPendingQuit or CancelQuit. A SECOND quit request while it is pending confirms (the user asked twice).
//     The pending quit is dropped when the last live call ends.
func (c *Core) QuitConfirming() { c.quitConfirming(false) }

// quitConfirming is QuitConfirming; asking: consult the quit asker (SetQuitAsker) before the app quits at once, or before a
// second request confirms a pending quit.
func (c *Core) quitConfirming(asking bool) {
	d := c.decideQuit()
	if !d.Confirm {
		if asking && !c.askQuitAsker(func() { c.quitConfirming(true) }) {
			return
		}
		c.RequestQuit(nil)
		return
	}
	c.showMain()
	if h := c.uiHooks().ConfirmQuit; h != nil {
		h(d.Live)
		return
	}
	if c.quitPending.Swap(true) {
		if asking && !c.askQuitAsker(func() { c.quitConfirming(true) }) {
			return
		}
		c.RequestQuit(nil)
		return
	}
	c.signalUI()
}

// ConfirmPendingQuit answers a pending quit confirmation with "quit": it starts the shutdown.
func (c *Core) ConfirmPendingQuit() {
	c.quitPending.Store(false)
	c.RequestQuit(nil)
}

// CancelQuit answers a pending quit confirmation with "stay".
func (c *Core) CancelQuit() {
	if c.quitPending.Swap(false) {
		c.signalUI()
	}
}

// Quitting reports whether a quit has begun.
func (c *Core) Quitting() bool { return c.quitting.Load() }

// ---- shutdown ----

// Bounds of the shutdown (each step has its own, the whole has one).
const (
	// normal quit: the lanes drain in turn, then the engine; the total is the bound of the whole sequence
	callDrainBound     = 2 * time.Second
	slowDrainBound     = 3 * time.Second
	withdrawBound      = 3 * time.Second
	engineBound        = 8 * time.Second
	pumpJoinBound      = 3 * time.Second
	shutdownTotalBound = 25 * time.Second

	// The OS ends the session: no drain at all (the lanes are abandoned, a running job is never waited for), the engine
	// comes first, every other step has at most sessionStepBound. The real engine shuts down in about 1 s (measured), so
	// the engine and its pump have 4 s and 1 s (4x margin); the instance and realtime latch steps before them cost at most
	// sessionStepBound each. Worst case until the engine is down: 2 x 0.75 + 4 + 1 = 6.5 s. SessionShutdownBudget (what
	// main.go gives ShutdownSession) adds 1.5 s for the OS pieces after it; typical total is about 1.3 s.
	sessionEngineBound = 4 * time.Second
	sessionPumpBound   = 1 * time.Second
	sessionStepBound   = 750 * time.Millisecond
	// SessionShutdownBudget is how long ShutdownSession (the main thread is blocked) waits.
	SessionShutdownBudget = 8 * time.Second

	// The watchdog (exit code 3): a bounded engine shutdown before the process ends, never a hang.
	watchdogEngineBound = 1500 * time.Millisecond
)

// RequestQuit starts the shutdown on a worker goroutine and returns at once; it is idempotent (a second call only adds its
// callback). onDone (optional) receives the exit code when the shutdown has finished; call os.Exit / App.Exit there.
// Safe from any goroutine, including the UI's: nothing here blocks the caller.
func (c *Core) RequestQuit(onDone func(exit int)) {
	c.quitMu.Lock()
	already := c.quitting.Swap(true)
	finished := c.exited.Load()
	if !finished && onDone != nil {
		c.quitCBs = append(c.quitCBs, onDone)
	}
	c.quitMu.Unlock()
	c.quitPending.Store(false)
	// what arrived for screens that never attached is dropped: nothing may be delivered after a quit began
	c.uiMu.Lock()
	c.pendingShow, c.pendingPrefill = false, ""
	c.uiMu.Unlock()
	if finished {
		if onDone != nil {
			onDone(c.ExitCode())
		}
		return
	}
	if already {
		return
	}
	go c.shutdownSequence()
}

// OnExit registers a callback that receives the exit code when the shutdown has finished (immediately when it already
// has). It does NOT start a shutdown: the process ends there (App.Exit with the code), whoever asked for the quit.
func (c *Core) OnExit(onDone func(exit int)) {
	c.quitMu.Lock()
	if c.exited.Load() {
		c.quitMu.Unlock()
		onDone(c.ExitCode())
		return
	}
	c.quitCBs = append(c.quitCBs, onDone)
	c.quitMu.Unlock()
}

// ShutdownSession is for the one caller that cannot continue: the OS ends the session and the toolkit's main thread is
// blocked here. No queue is drained (a stuck job would eat the whole budget before the engine is touched): the engine is
// shut down FIRST, then the OS pieces, every step bounded (see the constants). It waits at most timeout; pass
// SessionShutdownBudget.
func (c *Core) ShutdownSession(timeout time.Duration) bool {
	c.sessionEnding.Store(true)
	return c.Shutdown(timeout)
}

// Shutdown is RequestQuit and waiting for its end (at most timeout; false when it is still running). For the one caller that
// cannot continue (the OS ends the session): never call it from a job of a lane.
func (c *Core) Shutdown(timeout time.Duration) bool {
	c.RequestQuit(nil)
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-c.quitDone:
		return true
	case <-t.C:
		return false
	}
}

// Done is closed when the shutdown has finished.
func (c *Core) Done() <-chan struct{} { return c.quitDone }

// shutdownSequence is Rust `request_quit` + the quit hook of `main`, bounded and idempotent. NORMAL quit:
//
//	instance closed, URL watcher stopped                                      (nothing new arrives; a relaunch finds it free)
//	os sources stopped, ringtone stopped, tray removed                        (Rust `os::shutdown`, FIRST: a ringing call
//	                                                                           stops ringing at once; only when the OS
//	                                                                           integration has started)
//	realtime stop latch                                                       (Rust `client.stop()`)
//	call lane drained (<= 2 s), then slow lane drained (<= 3 s)               (the jobs already submitted; a stuck job is
//	                                                                           abandoned: the lane is cut off)
//	the OS teardown AGAIN (every piece is idempotent)
//	realtime StopAndWithdraw (<= 3 s), notifications withdrawn (<= 5 s)
//	store shutdown -> engine shutdown (<= 8 s), pump joined (<= 3 s)          (Rust `store.shutdown()`)
//	controllers closed, publisher stopped (<= 1 s), credential store closed
//	watchdog and timers stopped, exit callbacks                               (the watchdog stays armed through the whole
//	                                                                           sequence: a hung quit still exits 3)
//
// SESSION END (ShutdownSession): instance, realtime latch, the lanes are closed WITHOUT waiting (a running job is
// abandoned), STORE AND ENGINE SHUTDOWN (<= 4 s), pump join (<= 1 s), then the OS pieces, each <= 0.75 s. Every step,
// including the publisher stop and the source, ringtone and watcher stops, is bounded: a step that does not end is
// reported (Steps shows "<name> (timed out)") and abandoned, never waited for.
//
// The engine hand-off with a start job still creating the engine: see Core.engineDownStarted.
//
// Every step is announced in Steps(). Safe when start-up failed half-way: each step checks what exists.
func (c *Core) shutdownSequence() {
	defer func() {
		c.timers.stopAll()
		c.stopTick()
		if c.watchdog != nil {
			c.watchdog.Stop() // only now: the sequence is over
		}
		c.steps.add("exit")
		c.quitMu.Lock()
		c.exited.Store(true)
		cbs := c.quitCBs
		c.quitCBs = nil
		c.quitMu.Unlock()
		close(c.quitDone)
		for _, f := range cbs {
			f(c.ExitCode())
		}
	}()
	engineFirst := c.sessionEnding.Load()
	total := shutdownTotalBound
	if engineFirst {
		total = SessionShutdownBudget
	}
	deadline := time.Now().Add(total)
	// bounded runs f on its own goroutine and waits at most d (in a session end: at most sessionStepBound, whatever d)
	bounded := func(name string, d time.Duration, f func()) bool {
		if engineFirst {
			d = min(d, sessionStepBound)
		}
		return c.boundedStep(name, d, deadline, f)
	}
	c.steps.add("quit requested")
	c.log.printf("quitting")

	// the instance server first: no launch is accepted any more, and a relaunch must find the endpoint free
	if c.stopWatchers != nil {
		bounded("url watcher stopped", 2*time.Second, c.stopWatchers)
	}
	if c.server != nil {
		bounded("instance closed", 3*time.Second, func() { _ = c.server.Close() }) // BEFORE any relaunch: see PrepareRelaunch
	}
	// os::shutdown, first pass (only what a finished start job published: the flag is the happens-before edge)
	osDown := func(record bool) {
		if c.os == nil || !c.os.started.Load() {
			return
		}
		name := func(n string) string {
			if record {
				return n
			}
			return "(again) " + n
		}
		bounded(name("os sources stopped"), 3*time.Second, c.os.stopSources)
		bounded(name("ringtone stopped"), 3*time.Second, c.os.stopRingtone)
		bounded(name("tray removed"), 3*time.Second, c.os.closeTray)
	}
	if !engineFirst {
		osDown(true)
	}
	// realtime.stop(): the latch (nothing more is published); the withdrawal follows below
	if c.realtime != nil {
		bounded("realtime stopped", 2*time.Second, c.realtime.Stop)
	}
	c.timers.stopAll() // the exit-after and network-poll timers; the watchdog stays armed
	c.stopTick()

	// the lanes: what was submitted before the quit finishes (normal quit); nothing new starts. A session end does not wait:
	// the jobs that wait are cancelled and a running one (possibly stuck for minutes) is abandoned.
	if engineFirst {
		for _, l := range []struct {
			name string
			q    *Queue
		}{{"call lane", c.calls}, {"slow lane", c.slow}} {
			n, running := l.q.Abandon()
			c.steps.add(l.name + " abandoned")
			c.log.printf("shutdown: %s abandoned (%d waiting jobs cancelled, a job is running: %t)", l.name, n, running)
		}
	} else {
		if c.calls.Close(callDrainBound) {
			c.steps.add("call lane drained")
		} else {
			c.steps.add("call lane drain (timed out)")
			c.log.printf("shutdown: the call lane did not drain in %s; going on", callDrainBound)
		}
		if c.slow.Close(slowDrainBound) {
			c.steps.add("slow lane drained")
		} else {
			c.steps.add("slow lane drain (timed out)")
			c.log.printf("shutdown: the slow lane did not drain in %s; going on", slowDrainBound)
		}
	}

	engineDown := func() {
		storeBound, pumpBound := engineBound, pumpJoinBound
		if engineFirst {
			storeBound, pumpBound = sessionEngineBound, sessionPumpBound
		}
		c.engMu.Lock()
		c.engineDownStarted = true // from here on a start job that creates the engine shuts it down itself
		b := c.bundle
		c.engMu.Unlock()
		c.boundedStep("store shutdown", storeBound, deadline, c.store.Shutdown)
		if b != nil && !c.guarded.down.Load() {
			// the engine was created but the store never ran it (start-up failed half-way): shut it down directly, or the
			// next engine of this process fails with AlreadyExists
			c.boundedStep("engine shutdown", storeBound, deadline, b.Client.Shutdown)
		}
		if b != nil {
			c.boundedStep("pump joined", pumpBound, deadline, func() { b.Pump.Join(pumpBound) })
		}
	}
	if engineFirst {
		engineDown()
		osDown(true)
	} else {
		osDown(false) // second pass: idempotent
	}
	if c.realtime != nil {
		bounded("realtime withdrawn", withdrawBound, c.realtime.StopAndWithdraw)
	}
	bounded("notifications withdrawn", 5*time.Second, c.os.withdrawNotifications)
	if !engineFirst {
		engineDown()
	}
	bounded("controllers closed", 6*time.Second, c.os.closeControllers)
	if c.pub.close(sessionStepBound * 2) {
		c.steps.add("publisher stopped")
	} else {
		c.steps.add("publisher stopped (timed out)")
		c.log.printf("shutdown: the publisher did not end (a reaction or a subscriber is stuck); abandoned")
	}
	if c.closeSec != nil {
		bounded("credential store closed", 3*time.Second, c.closeSec)
	}
	c.engMu.Lock()
	b, pumpOn := c.bundle, c.pumpOn
	c.engMu.Unlock()
	c.log.printf("quit: engine stopped, event thread joined=%t; exit %d", b == nil || pumpOn, c.ExitCode())
	c.log.j.closeFile(time.Second)
}

// boundedStep runs f on its own goroutine and waits for it at most d (and not past the sequence's deadline, with a floor of
// 200 ms). A step that does not end is recorded as "<name> (timed out)" and abandoned.
func (c *Core) boundedStep(name string, d time.Duration, deadline time.Time, f func()) bool {
	left := time.Until(deadline)
	if left < 200*time.Millisecond {
		left = 200 * time.Millisecond
	}
	d = min(d, left)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			if r := recover(); r != nil {
				c.log.printf("shutdown: %s panicked: %v", name, r)
			}
		}()
		f()
	}()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-done:
		c.steps.add(name)
		return true
	case <-t.C:
		c.steps.add(name + " (timed out)")
		c.log.printf("shutdown: %s did not finish in %s; going on", name, d)
		return false
	}
}

// emergencyEngineShutdown is the watchdog's attempt before exit code 3: a bounded shutdown of the engine when one was
// created (never when it was not), so the core is not killed in the middle of a database write. It never waits longer than
// bound, whatever the engine does.
func (c *Core) emergencyEngineShutdown(bound time.Duration) {
	c.engMu.Lock()
	c.engineDownStarted = true
	b := c.bundle
	c.engMu.Unlock()
	if b == nil {
		c.steps.add("watchdog: no engine to shut down")
		return
	}
	c.boundedStep("watchdog: engine shutdown", bound, time.Now().Add(bound), func() {
		c.store.Shutdown()
		if !c.guarded.down.Load() {
			b.Client.Shutdown()
		}
	})
}

// PrepareRelaunch must be called BEFORE the process spawns a replacement of itself (an update, a restart): it closes the
// single-instance server and releases the election lock. While the old primary still holds the endpoint the replacement
// finds it alive, forwards its launch to the dying instance, is acknowledged and exits: the user is left with no window.
// Idempotent; bounded (2 s).
func (c *Core) PrepareRelaunch() {
	if c.server != nil {
		_ = c.server.Close()
		c.steps.add("relaunch: instance closed")
	}
}
