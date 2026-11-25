package app

import (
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

// DecideQuit is the tray quit rule (Rust `quit_confirming_calls`, present.QuitNeedsConfirmation): with live calls the main
// window comes forward and asks; otherwise the app quits at once. (Mod+Q and the confirmation panel call RequestQuit
// directly, without confirmation.)
func DecideQuit(s *state.AppState) QuitDecision {
	if present.QuitNeedsConfirmation(s) {
		return QuitDecision{Confirm: true, Live: present.LiveCallCount(s)}
	}
	return QuitDecision{}
}

// WindowClosed is the main window's close hook: it decides and, for QuitApp, starts the quit. It returns the decision.
func (c *Core) WindowClosed() CloseAction {
	a := DecideWindowClosed(c.os != nil, c.TrayStatus().Availability == TrayShown, c.appPrefs.KeepRunningInTray(), c.quitting.Load())
	c.mainShown.Store(false)
	if a == QuitApp {
		c.RequestQuit(nil)
	}
	return a
}

// QuitConfirming is the tray / menu quit: with live calls the main window comes forward and asks the user (ConfirmQuit);
// otherwise it quits at once.
func (c *Core) QuitConfirming() {
	d := DecideQuit(c.store.State())
	if !d.Confirm {
		c.RequestQuit(nil)
		return
	}
	c.showMain()
	if h := c.uiHooks().ConfirmQuit; h != nil {
		h(d.Live)
		return
	}
	// no screen to ask: a quit that is asked for while a call is live and cannot be confirmed waits for the screens
}

// Quitting reports whether a quit has begun.
func (c *Core) Quitting() bool { return c.quitting.Load() }

// ---- shutdown ----

// Bounds of the shutdown (each step has its own, the whole has one).
const (
	queueDrainBound    = 5 * time.Second
	withdrawBound      = 3 * time.Second
	engineBound        = 8 * time.Second
	pumpJoinBound      = 3 * time.Second
	shutdownTotalBound = 25 * time.Second
)

// RequestQuit starts the shutdown on a worker goroutine and returns at once; it is idempotent (a second call only adds its
// callback). onDone (optional) receives the exit code when the shutdown has finished; call os.Exit / App.Exit there.
// Safe from any goroutine, including the UI's: nothing here blocks the caller.
func (c *Core) RequestQuit(onDone func(exit int)) {
	c.quitMu.Lock()
	if onDone != nil {
		c.quitCBs = append(c.quitCBs, onDone)
	}
	already := c.quitting.Swap(true)
	finished := c.exited.Load()
	c.quitMu.Unlock()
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
// blocked here. The engine is shut down BEFORE the OS pieces (see shutdownSequence). It waits at most timeout.
func (c *Core) ShutdownSession(timeout time.Duration) bool {
	c.sessionEnding.Store(true)
	return c.Shutdown(timeout)
}

// Shutdown is RequestQuit and waiting for its end (at most timeout; false when it is still running). For the one caller that
// cannot continue (the OS ends the session): never call it from a job of the queue.
func (c *Core) Shutdown(timeout time.Duration) bool {
	c.RequestQuit(nil)
	select {
	case <-c.quitDone:
		return true
	case <-time.After(timeout):
		return false
	}
}

// Done is closed when the shutdown has finished.
func (c *Core) Done() <-chan struct{} { return c.quitDone }

// shutdownSequence is Rust `request_quit` + the quit hook of `main`, bounded and idempotent:
//
//	instance closed, URL watcher stopped                                      (nothing new arrives; a relaunch finds it free)
//	os sources stopped, ringtone stopped, tray removed                        (Rust `os::shutdown`, FIRST: a ringing call
//	                                                                           stops ringing at once; only when the OS
//	                                                                           integration has started)
//	realtime stop latch                                                       (Rust `client.stop()`)
//	queue drained (bounded)                                                   (the jobs that were already submitted: the OS
//	                                                                           start and the engine start are among them)
//	the OS teardown AGAIN (every piece is idempotent)                         (it catches what a start job created while
//	                                                                           the first pass ran)
//	realtime StopAndWithdraw (bounded)                                        (Rust queue job)
//	notifications withdrawn                                                   (added: Rust leaves them)
//	store shutdown -> engine shutdown (bounded)                               (Rust `store.shutdown()`)
//	engine shut down directly when the store did not (start-up failed half-way)
//	pump joined (bounded)                                                     (Rust `join_event_thread`, 3 s)
//	ringtone / attention / credential store closed, publisher stopped
//	watchdog and timers stopped, exit callbacks                               (the watchdog stays armed through the whole
//	                                                                           sequence: a hung quit still exits 3)
//
// With sessionEnding (the OS ends the session and the caller is the toolkit's main thread) the engine comes first: the
// closings of the tray and the notifier wait for that very thread, so the order is instance, realtime latch, queue drain,
// STORE AND ENGINE SHUTDOWN, pump join, then the OS pieces (bounded, and if the process is gone by then, the data is safe).
//
// Every step is announced in Steps(). Safe when start-up failed half-way: each step checks what exists.
func (c *Core) shutdownSequence() {
	defer func() {
		c.timers.stopAll()
		if c.watchdog != nil {
			c.watchdog.Stop() // only now: the sequence is over
		}
		c.exited.Store(true)
		c.steps.add("exit")
		c.quitMu.Lock()
		cbs := c.quitCBs
		c.quitCBs = nil
		c.quitMu.Unlock()
		close(c.quitDone)
		for _, f := range cbs {
			f(c.ExitCode())
		}
	}()
	deadline := time.Now().Add(shutdownTotalBound)
	bounded := func(name string, d time.Duration, f func()) bool {
		left := time.Until(deadline)
		if left < 200*time.Millisecond {
			left = 200 * time.Millisecond
		}
		d = min(d, left)
		done := make(chan struct{})
		go func() { defer close(done); f() }()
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
	engineFirst := c.sessionEnding.Load()
	c.steps.add("quit requested")
	c.log.printf("quitting")

	// the instance server first: no launch is accepted any more, and a relaunch must find the endpoint free
	if c.stopWatchers != nil {
		c.stopWatchers()
	}
	if c.server != nil {
		_ = c.server.Close() // BEFORE any relaunch: see PrepareRelaunch
		c.steps.add("instance closed")
	}
	// os::shutdown, first pass (only what a finished start job published: the flag is the happens-before edge)
	osDown := func(record bool) {
		if c.os == nil || !c.os.started.Load() {
			return
		}
		c.os.stopSources()
		if record {
			c.steps.add("os sources stopped")
		}
		c.os.stopRingtone()
		if record {
			c.steps.add("ringtone stopped")
		}
		bounded("tray removed", 3*time.Second, c.os.closeTray)
	}
	if !engineFirst {
		osDown(true)
	}
	// realtime.stop(): the latch (nothing more is published); the withdrawal follows below
	if c.realtime != nil {
		c.realtime.Stop()
		c.steps.add("realtime stopped")
	}
	c.timers.stopAll() // the exit-after and network-poll timers; the watchdog stays armed

	// the queue: what was submitted before the quit finishes; nothing new starts
	if !c.queue.Close(queueDrainBound) {
		c.steps.add("queue drain (timed out)")
		c.log.printf("shutdown: the intent queue did not drain in %s; going on", queueDrainBound)
	} else {
		c.steps.add("queue drained")
	}

	engineDown := func() {
		bounded("store shutdown", engineBound, c.store.Shutdown)
		c.engMu.Lock()
		b := c.bundle
		c.engMu.Unlock()
		if b != nil && !c.guarded.down.Load() {
			// the engine was created but the store never ran it (start-up failed half-way): shut it down directly, or the
			// next engine of this process fails with AlreadyExists
			bounded("engine shutdown", engineBound, b.Client.Shutdown)
		}
		if b != nil {
			bounded("pump joined", pumpJoinBound, func() { b.Pump.Join(pumpJoinBound) })
		}
	}
	if engineFirst {
		engineDown()
		osDown(true)
	} else {
		osDown(false) // second pass, silent: idempotent
	}
	if c.realtime != nil {
		bounded("realtime withdrawn", withdrawBound, c.realtime.StopAndWithdraw)
	}
	bounded("notifications withdrawn", 5*time.Second, c.os.withdrawNotifications)
	if !engineFirst {
		engineDown()
	}
	bounded("controllers closed", 6*time.Second, c.os.closeControllers)
	c.pub.close()
	c.steps.add("publisher stopped")
	if c.closeSec != nil {
		bounded("credential store closed", 3*time.Second, c.closeSec)
	}
	c.engMu.Lock()
	b, pumpOn := c.bundle, c.pumpOn
	c.engMu.Unlock()
	c.log.printf("quit: engine stopped, event thread joined=%t; exit %d", b == nil || pumpOn, c.ExitCode())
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
