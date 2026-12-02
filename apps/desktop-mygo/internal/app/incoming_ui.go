package app

import (
	"sync/atomic"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
)

// handoffKey is the key of an incoming handoff among the ringing calls of IncomingUI.
type handoffKey string

// IncomingWindow is the inactive incoming-call panel. Unlike the main window,
// showing it must not activate the app or steal the user's keyboard.
type IncomingWindow interface {
	ShowInactive()
	Close()
	Update(func())
	OnClosed(func()) func()
}

// IncomingToolkit supplies the UI-only operations of IncomingUI. Post must enqueue
// asynchronously. Foreground reports the MAIN window's focus, never the panel's.
type IncomingToolkit struct {
	Post       func(func())
	Foreground func() bool
	NewWindow  func() IncomingWindow
	// Present brings the call UI forward once per newly ringing call. It runs on
	// the UI goroutine and must recheck ringing/quitting after any deferred gate.
	// The existing incoming card is available over every main-window destination.
	Present func()
	// After runs f on the UI goroutine once d has passed. It delays the close that
	// main-window focus asks for (IncomingFocusGrace). Nil closes at once.
	After func(d time.Duration, f func())
}

// IncomingFocusGrace is how long the panel outlives the main window gaining the
// focus while a call still rings. Owner observation (Windows, 2026-11-30): the
// panel vanished the moment Answer was pressed, the main window came forward and
// the call was not answered. Presumed cause, not verified natively: the press
// itself passes the focus through the main window, and closing at once destroyed
// the panel before the release. The close is therefore rechecked after the grace
// and happens only if the main window still has the focus then. Answer, decline,
// end and shutdown close at once.
const IncomingFocusGrace = 500 * time.Millisecond

type incomingCore interface {
	Snapshot() Snapshot
	Subscribe(func()) func()
	Quitting() bool
}

// IncomingUI owns at most one incoming panel (UI-061, UI-272). Start, Refresh and
// Stop run on the UI goroutine; subscriber wake-ups only enqueue a coalesced refresh.
// It keeps the panel while any call rings and the main window lacks focus, and
// closes it on answer/end, main-window focus, or shutdown. No core call blocks here.
type IncomingUI struct {
	core      incomingCore
	tk        IncomingToolkit
	win       IncomingWindow
	closedOff func()
	off       func()
	queued    atomic.Bool
	stopped   atomic.Bool
	// seen are the ringing calls (domain.CallID) and incoming handoffs (handoffKey) already presented.
	seen map[any]struct{}
	// grace counts the deferred focus closes asked for; a later one, or anything
	// that settles the panel first, makes the earlier ones stale.
	grace     uint64
	graceOpen bool
}

func NewIncomingUI(c incomingCore, tk IncomingToolkit) *IncomingUI {
	return &IncomingUI{core: c, tk: tk}
}

// Start attaches once. Nothing opens unless the current snapshot contains a ringing call.
func (u *IncomingUI) Start() {
	if u.off != nil || u.stopped.Load() {
		return
	}
	u.off = u.core.Subscribe(u.wake)
	u.Refresh()
}

func (u *IncomingUI) wake() {
	if u.stopped.Load() || u.queued.Swap(true) {
		return
	}
	u.tk.Post(func() {
		u.queued.Store(false)
		u.Refresh()
	})
}

// Refresh follows both state publications and changes of the main window's focus.
func (u *IncomingUI) Refresh() {
	if u.stopped.Load() {
		return
	}
	s := u.core.Snapshot()
	ringing := false
	newCall := false
	now := make(map[any]struct{})
	ring := func(key any) {
		ringing = true
		now[key] = struct{}{}
		if _, known := u.seen[key]; !known {
			newCall = true
		}
	}
	if s.State != nil {
		for _, call := range s.State.Calls {
			if call.State == domain.CallIncoming {
				ring(call.ID)
			}
		}
	}
	// a handoff offered to this device rings like a call: the same panel, the same presentation (the panel shows the SIP call
	// first when both ring, see shell.PopupView)
	for _, in := range s.Handoff.Incoming {
		if in.Phase == intents.TargetIncoming {
			ring(handoffKey(in.ID))
		}
	}
	// Present may synchronously focus the main window and reenter Refresh.
	// Remember IDs first; blur/registration publications must not steal focus again.
	u.seen = now
	if newCall && !s.Quitting && !u.core.Quitting() && u.tk.Present != nil {
		u.tk.Present()
	}
	if !ringing || s.Quitting || u.core.Quitting() {
		u.close()
		return
	}
	if u.tk.Foreground() {
		u.closeForFocus()
		return
	}
	u.graceOpen = false // the main window lost the focus again: the panel stays
	if u.win == nil {
		u.win = u.tk.NewWindow()
		if u.win != nil {
			w := u.win
			u.closedOff = w.OnClosed(func() {
				if u.win == w {
					u.win = nil
					if u.closedOff != nil {
						u.closedOff()
						u.closedOff = nil
					}
				}
			})
			u.win.ShowInactive()
		}
		return
	}
	u.win.Update(func() {})
}

// closeForFocus closes the panel because the main window has the focus: at once
// when there is no timer, else after IncomingFocusGrace if that is still so.
func (u *IncomingUI) closeForFocus() {
	if u.win == nil || u.tk.After == nil {
		u.close()
		return
	}
	if u.graceOpen {
		return
	}
	u.graceOpen = true
	u.grace++
	asked := u.grace
	u.tk.After(IncomingFocusGrace, func() {
		if u.stopped.Load() || !u.graceOpen || u.grace != asked {
			return
		}
		u.graceOpen = false
		if u.tk.Foreground() {
			u.close()
			return
		}
		u.Refresh()
	})
}

func (u *IncomingUI) close() {
	u.graceOpen = false
	w := u.win
	u.win = nil
	if u.closedOff != nil {
		u.closedOff()
		u.closedOff = nil
	}
	if w != nil {
		w.Close()
	}
}

// Stop detaches subscriptions and closes the panel. Queued or late wake-ups then do nothing.
func (u *IncomingUI) Stop() {
	if u.stopped.Swap(true) {
		return
	}
	if u.off != nil {
		u.off()
		u.off = nil
	}
	u.close()
}
