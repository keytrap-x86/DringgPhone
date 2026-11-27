package app

import (
	"sync/atomic"

	"dringgphone/desktop/internal/core/domain"
)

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
}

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
	seen      map[domain.CallID]struct{}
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
	now := make(map[domain.CallID]struct{})
	if s.State != nil {
		for _, call := range s.State.Calls {
			if call.State == domain.CallIncoming {
				ringing = true
				now[call.ID] = struct{}{}
				if _, known := u.seen[call.ID]; !known {
					newCall = true
				}
			}
		}
	}
	// Present may synchronously focus the main window and reenter Refresh.
	// Remember IDs first; blur/registration publications must not steal focus again.
	u.seen = now
	if newCall && !s.Quitting && !u.core.Quitting() && u.tk.Present != nil {
		u.tk.Present()
	}
	if !ringing || s.Quitting || u.core.Quitting() || u.tk.Foreground() {
		u.close()
		return
	}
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

func (u *IncomingUI) close() {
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
