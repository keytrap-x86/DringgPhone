package app

import (
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
)

type incomingSource struct {
	snap     Snapshot
	wake     func()
	quitting bool
	detached int
}

func (s *incomingSource) Snapshot() Snapshot        { return s.snap }
func (s *incomingSource) Quitting() bool            { return s.quitting }
func (s *incomingSource) Subscribe(f func()) func() { s.wake = f; return func() { s.detached++ } }

type incomingPanel struct {
	shows, closes, redraws int
	closed                 func()
}

func (p *incomingPanel) ShowInactive()   { p.shows++ }
func (p *incomingPanel) Update(f func()) { p.redraws++; f() }
func (p *incomingPanel) Close() {
	p.closes++
	if p.closed != nil {
		p.closed()
	}
}
func (p *incomingPanel) OnClosed(f func()) func() { p.closed = f; return func() { p.closed = nil } }

func TestIncomingPresentationIsReentrantAndOnlyNewRingingIDsRaise(t *testing.T) {
	source := &incomingSource{snap: Snapshot{State: &state.AppState{Calls: map[domain.CallID]domain.CallInfo{}}}}
	presented := 0
	var u *IncomingUI
	u = NewIncomingUI(source, IncomingToolkit{
		Post:       func(fn func()) { fn() },
		Foreground: func() bool { return true },
		NewWindow:  func() IncomingWindow { t.Fatal("focused main already shows the call"); return nil },
		Present: func() {
			presented++
			if presented > 2 {
				t.Fatal("reentrant focus callback repeated a presentation")
			}
			u.Refresh() // Show can synchronously deliver focus/Changed.
		},
	})
	u.Start()
	source.snap.State.Calls[10] = domain.CallInfo{ID: 10, State: domain.CallIncoming}
	u.Refresh()
	for range 20 {
		source.snap.Revision++ // registration/presence/clock publication, same call
		u.Refresh()
	}
	if presented != 1 {
		t.Fatalf("same ringing call presented %d times", presented)
	}
	source.snap.State.Calls[11] = domain.CallInfo{ID: 11, State: domain.CallIncoming}
	u.Refresh()
	if presented != 2 {
		t.Fatalf("second new call presented total=%d", presented)
	}
	source.snap.State.Calls[10] = domain.CallInfo{ID: 10, State: domain.CallActive}
	source.snap.State.Calls[11] = domain.CallInfo{ID: 11, State: domain.CallEnded}
	u.Refresh()
	u.Stop()
	source.snap.State.Calls[12] = domain.CallInfo{ID: 12, State: domain.CallIncoming}
	u.Refresh()
	if presented != 2 {
		t.Fatal("late incoming presentation after Stop")
	}
}

// Parity rows UI-061, UI-272: policy evidence is headless, not an executed native window.
func TestIncomingPanelLifecycle(t *testing.T) {
	source := &incomingSource{snap: Snapshot{State: &state.AppState{Calls: map[domain.CallID]domain.CallInfo{}}}}
	foreground := false
	var queue []func()
	var panels []*incomingPanel
	u := NewIncomingUI(source, IncomingToolkit{
		Post:       func(f func()) { queue = append(queue, f) },
		Foreground: func() bool { return foreground },
		NewWindow:  func() IncomingWindow { p := &incomingPanel{}; panels = append(panels, p); return p },
	})
	drain := func() {
		q := queue
		queue = nil
		for _, f := range q {
			f()
		}
	}
	u.Start()
	u.Start()
	if len(panels) != 0 {
		t.Fatal("a panel opened with no ringing call")
	}
	source.snap.State.Calls[10] = domain.CallInfo{ID: 10, State: domain.CallIncoming}
	for i := 0; i < 100; i++ {
		source.wake()
	}
	if len(queue) != 1 {
		t.Fatalf("%d queued refreshes, want one", len(queue))
	}
	drain()
	if len(panels) != 1 || panels[0].shows != 1 {
		t.Fatal("ringing did not show one inactive panel")
	}
	u.Refresh()
	if len(panels) != 1 || panels[0].redraws != 1 {
		t.Fatal("a second publication created a second panel")
	}
	foreground = true
	u.Refresh()
	if panels[0].closes != 1 {
		t.Fatal("main focus did not close the panel")
	}
	foreground = false
	u.Refresh()
	if len(panels) != 2 {
		t.Fatal("losing main focus while ringing did not reopen")
	}
	// A native close event must not leave the controller pointing at a destroyed window.
	panels[1].Close()
	u.Refresh()
	if len(panels) != 3 {
		t.Fatal("a native close left a stale panel")
	}
	delete(source.snap.State.Calls, 10)
	source.snap.State.Calls[11] = domain.CallInfo{ID: 11, State: domain.CallIncoming}
	u.Refresh()
	if len(panels) != 3 {
		t.Fatal("a second ringing call replaced the native window")
	}
	source.snap.State.Calls[11] = domain.CallInfo{ID: 11, State: domain.CallActive}
	u.Refresh()
	if panels[2].closes != 1 {
		t.Fatal("answering did not close the panel")
	}
	source.snap.State.Calls[11] = domain.CallInfo{ID: 11, State: domain.CallIncoming}
	u.Refresh()
	source.quitting = true
	u.Refresh()
	if panels[3].closes != 1 {
		t.Fatal("shutdown did not close the panel")
	}
	source.quitting = false
	source.wake() // in-flight post before detaching
	u.Stop()
	u.Stop()
	drain()
	source.wake() // late publisher callback
	drain()
	if source.detached != 1 || len(panels) != 4 {
		t.Fatalf("after Stop: detached=%d panels=%d", source.detached, len(panels))
	}
}

func TestIncomingPanelDoesNotOpenOverFocusedMainOrDuringQuit(t *testing.T) {
	source := &incomingSource{snap: Snapshot{State: &state.AppState{Calls: map[domain.CallID]domain.CallInfo{1: {ID: 1, State: domain.CallIncoming}}}}}
	foreground := true
	created := 0
	u := NewIncomingUI(source, IncomingToolkit{Post: func(f func()) { f() }, Foreground: func() bool { return foreground }, NewWindow: func() IncomingWindow { created++; return nil }})
	u.Start()
	foreground = false
	source.snap.Quitting = true
	u.Refresh()
	if created != 0 {
		t.Fatal("a panel opened over the focused main window or during shutdown")
	}
	source.snap.Quitting = false
	u.Refresh() // failed creation is tolerated; notifications and ringtone remain independent
	if created != 1 {
		t.Fatal("the panel factory was not called")
	}
	u.Stop()
}

// Pressing a button of the panel can hand the focus to the main window before
// the release (Windows): the panel must outlive that, or the click is lost.
func TestIncomingPanelSurvivesFocusPassingThroughMain(t *testing.T) {
	source := &incomingSource{snap: Snapshot{State: &state.AppState{Calls: map[domain.CallID]domain.CallInfo{7: {ID: 7, State: domain.CallIncoming}}}}}
	foreground := false
	var timers []func()
	var panels []*incomingPanel
	u := NewIncomingUI(source, IncomingToolkit{
		Post:       func(f func()) { f() },
		Foreground: func() bool { return foreground },
		NewWindow:  func() IncomingWindow { p := &incomingPanel{}; panels = append(panels, p); return p },
		After: func(d time.Duration, f func()) {
			if d != IncomingFocusGrace {
				t.Fatalf("grace %v, want %v", d, IncomingFocusGrace)
			}
			timers = append(timers, f)
		},
	})
	fire := func() {
		q := timers
		timers = nil
		for _, f := range q {
			f()
		}
	}
	u.Start()
	if len(panels) != 1 {
		t.Fatal("no panel for the ringing call")
	}
	// The press: the main window takes the focus, then the panel takes it back.
	foreground = true
	u.Refresh()
	u.Refresh()
	if panels[0].closes != 0 || len(timers) != 1 {
		t.Fatalf("closes=%d timers=%d: main focus must only arm one deferred close", panels[0].closes, len(timers))
	}
	foreground = false
	u.Refresh()
	fire()
	if panels[0].closes != 0 || len(panels) != 1 {
		t.Fatal("the panel closed although the main window lost the focus again")
	}
	// A stale timer must not cut a later grace short.
	foreground = true
	u.Refresh()
	stale := timers
	foreground = false
	u.Refresh()
	foreground = true
	u.Refresh()
	for _, f := range stale {
		f()
	}
	if panels[0].closes != 0 {
		t.Fatal("a stale timer closed the panel")
	}
	// The main window keeps the focus: the panel closes after the grace.
	fire()
	if panels[0].closes != 1 {
		t.Fatal("the panel stayed over a focused main window")
	}
	// The call ending never waits for the grace.
	foreground = false
	u.Refresh()
	foreground = true
	u.Refresh()
	source.snap.State.Calls[7] = domain.CallInfo{ID: 7, State: domain.CallActive}
	u.Refresh()
	if len(panels) != 2 || panels[1].closes != 1 {
		t.Fatal("answering waited for the focus grace")
	}
	fire()
	u.Stop()
	if panels[1].closes != 1 {
		t.Fatal("a late timer closed twice")
	}
}
