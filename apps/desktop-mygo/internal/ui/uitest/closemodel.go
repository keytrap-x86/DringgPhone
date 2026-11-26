package uitest

import (
	"dringgphone/desktop/internal/app"
)

// The close of the main window, as a MODEL of internal/app/quit.go (CloseRequested, closeQuitAgain, askQuitOnce, WindowClosed), not the
// real *app.Core: the real core needs its lanes, its goroutines and the OS integrations (its own harness is test-only in package app),
// which the explicit queues of the Fake cannot drain. What is shared with the real code is every DECISION: the model calls the exported
// pure rules (app.DecideCloseRequest, app.DecideWindowClosed, app.DecideQuit) with the facts of the FullCore (the tray status, the
// keep-running preference, the live calls), and keeps the same bookkeeping (closeAsked, the quit asker's generation and proceed). What
// it does not reproduce: concurrency, the bounded shutdown, the toolkit's own close event (the caller drives the two hooks in the order
// the toolkit does: CloseRequested, then WindowClosed unless it was prevented), UIHooks.ShowMain (counted: Window.Shown).

// CloseRequested is app.Core.CloseRequested: it reports whether the close must be prevented.
func (c *FullCore) CloseRequested() (prevent bool) {
	if c.quitting() {
		return false
	}
	if app.DecideCloseRequest(true, c.trayShown(), c.keepRunning(), false, false, c.Fake.Rig.Store.State()) == app.CloseAsk {
		c.askQuitOnce()
		return true
	}
	if !c.closeWouldQuit() {
		return false
	}
	if !c.Fake.askQuitAsker(c.closeQuitAgain) {
		return true
	}
	c.closeAsked = true
	return false
}

// WindowClosed is app.Core.WindowClosed: it decides and, for QuitApp, starts the quit.
func (c *FullCore) WindowClosed() app.CloseAction {
	a := app.DecideWindowClosed(true, c.trayShown(), c.keepRunning(), c.quitting())
	if a == app.QuitApp {
		if app.DecideQuit(c.Fake.Rig.Store.State()).Confirm {
			c.askQuitOnce()
			return app.KeepRunning
		}
		asked := c.closeAsked
		c.closeAsked = false
		if !asked && !c.Fake.askQuitAsker(c.closeQuitAgain) {
			return app.KeepRunning
		}
		c.Fake.startQuit()
	}
	return a
}

func (c *FullCore) closeWouldQuit() bool {
	return app.DecideWindowClosed(true, c.trayShown(), c.keepRunning(), c.quitting()) == app.QuitApp
}

// closeQuitAgain is the proceed of a refused close: the decision starts over from the top.
func (c *FullCore) closeQuitAgain() {
	if !c.closeWouldQuit() {
		return
	}
	if app.DecideQuit(c.Fake.Rig.Store.State()).Confirm {
		c.askQuitOnce()
		return
	}
	if !c.Fake.askQuitAsker(c.closeQuitAgain) {
		return
	}
	c.Fake.startQuit()
}

// askQuitOnce asks the quit confirmation, or only brings the window forward when the question is already open.
func (c *FullCore) askQuitOnce() {
	if c.Fake.quitPending {
		c.Fake.window.Shown++
		return
	}
	c.Fake.QuitConfirming()
}

func (c *FullCore) trayShown() bool { return c.Tray.Availability == app.TrayShown }

func (c *FullCore) keepRunning() bool {
	c.Fake.signals.mu.Lock()
	defer c.Fake.signals.mu.Unlock()
	return c.Fake.signals.keepRunning
}

func (c *FullCore) quitting() bool {
	c.Fake.signals.mu.Lock()
	defer c.Fake.signals.mu.Unlock()
	return c.Fake.signals.quitting
}
