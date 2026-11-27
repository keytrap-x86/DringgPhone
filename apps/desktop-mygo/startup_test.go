package main

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/theme"
)

// The start-up gate: every way the main window can open (the first window of the start, a second launch, a launch link, the tray's Show,
// a show that arrived before the screens attached) waits for the saved appearance or its fallback, through ONE gate; and no window
// opens after the shutdown began.

type fakeStart struct {
	mu       sync.Mutex
	opens    int
	links    int
	tray     int
	keeps    bool
	quitting atomic.Bool
	trayDone chan struct{}
}

func (f *fakeStart) Open()                        { f.mu.Lock(); f.opens++; f.mu.Unlock() }
func (f *fakeStart) ApplyStartupLinks()           { f.mu.Lock(); f.links++; f.mu.Unlock() }
func (f *fakeStart) KeepsRunningAfterClose() bool { return f.keeps }
func (f *fakeStart) Quitting() bool               { return f.quitting.Load() }
func (f *fakeStart) AwaitTray(time.Duration) app.TrayStatus {
	f.mu.Lock()
	f.tray++
	f.mu.Unlock()
	if f.trayDone != nil {
		<-f.trayDone
	}
	return app.TrayStatus{}
}
func (f *fakeStart) opened() int { f.mu.Lock(); defer f.mu.Unlock(); return f.opens }

// windows is how many windows exist: Open is idempotent (a second call shows the one that is there), as MainUI.Open is.
func (f *fakeStart) windows() int {
	if f.opened() > 0 {
		return 1
	}
	return 0
}

// newGate is the gate as run() wires it over a fake window controller: its show hook is what MainUI's ShowMain does (Open).
func newGate(f *fakeStart) *windowGate {
	return &windowGate{show: f.Open, quitting: f.Quitting}
}

func immediately(fn func()) { fn() }

type activationRecorder struct{ activate func(bool) }

func (h *activationRecorder) OnActivate(fn func(bool)) func() {
	h.activate = fn
	return func() { h.activate = nil }
}

func TestExplicitDockReopenUsesTheAppearanceGateAndHonorsShutdown(t *testing.T) {
	f := &fakeStart{}
	g := newGate(f)
	host := &activationRecorder{}
	bindMainActivation(host, g.Show) // the same registration seam used with mygo.App
	if host.activate == nil {
		t.Fatal("no native reopen callback was registered")
	}
	// Finder/Dock can reopen an already-running process without a new process
	// launch. Before the initial theme, remember the explicit request only.
	host.activate(false)
	if f.opened() != 0 {
		t.Fatal("native reopen bypassed the appearance gate")
	}
	g.Release(func() {}) // initial --start-in-tray must not open by itself
	if f.opened() != 1 {
		t.Fatal("explicit reopen did not open the tray-only app")
	}
	// macOS may report a minimized main as visible; this still requests Open,
	// whose restore-before-show contract is covered by the MainUI tests.
	host.activate(true)
	if f.opened() != 2 {
		t.Fatal("visible/minimized reopen was ignored")
	}
	f.quitting.Store(true)
	host.activate(false)
	host.activate(true)
	if f.opened() != 2 {
		t.Fatal("native reopen opened a window during shutdown")
	}

	// Merely binding the host at startup does not undo --start-in-tray.
	tray := &fakeStart{}
	trayGate := newGate(tray)
	bindMainActivation(&activationRecorder{}, trayGate.Show)
	trayGate.Release(func() {})
	if tray.opened() != 0 {
		t.Fatal("activation registration opened the tray-only app")
	}
}

// An incoming call before the saved appearance is ready must wait for the same
// gate as launch, then revalidate ringing. One pending presentation suffices.
func TestIncomingPresentationWaitsForAppearanceAndRechecksObsoleteRequests(t *testing.T) {
	for _, outcome := range []string{"ringing", "ended", "quitting"} {
		t.Run(outcome, func(t *testing.T) {
			f := &fakeStart{}
			g := newGate(f)
			ringing := true
			g.AfterRelease(func() { t.Fatal("an earlier pending presentation was retained") })
			g.AfterRelease(func() {
				if ringing {
					f.Open()
				}
			})
			if f.opened() != 0 {
				t.Fatal("incoming presentation bypassed appearance")
			}
			if outcome == "ended" {
				ringing = false
			}
			if outcome == "quitting" {
				f.quitting.Store(true)
			}
			g.Release(func() {}) // --start-in-tray can deliberately leave no main window
			want := 0
			if outcome == "ringing" {
				want = 1
			}
			if f.opened() != want {
				t.Fatalf("opened=%d, want %d", f.opened(), want)
			}
			g.Release(func() { t.Fatal("released twice") })
			g.AfterRelease(func() {
				if ringing {
					f.Open()
				}
			})
			if outcome == "ringing" {
				want++
			}
			if f.opened() != want {
				t.Fatalf("after release opened=%d, want %d", f.opened(), want)
			}
		})
	}
}

// Every show request before the release is only remembered: ONE window opens, after the appearance, whichever way it was asked for.
func TestEveryOpenPathWaitsForTheAppearance(t *testing.T) {
	paths := map[string]func(g *windowGate){
		"second instance activation": func(g *windowGate) { g.Show() },
		"--open-link":                func(g *windowGate) { g.Show() },
		"tray show":                  func(g *windowGate) { g.Show() },
		"pendingShow":                func(g *windowGate) { g.Show() },
	}
	for name, ask := range paths {
		t.Run(name, func(t *testing.T) {
			f := &fakeStart{}
			g := newGate(f)
			ask(g)
			ask(g)
			if f.opened() != 0 {
				t.Fatalf("a window opened before the appearance was applied: %d", f.opened())
			}
			g.Release(func() { openWindow(f, f, immediately, false) })
			if f.opened() < 1 || f.links != 1 {
				t.Fatalf("after the release: %d opens, %d link passes", f.opened(), f.links)
			}
			n := f.opened()
			ask(g) // released: a show goes through at once
			if f.opened() != n+1 {
				t.Fatalf("a show after the release did not open")
			}
			g.Release(func() { t.Fatal("the first window was opened twice") })
		})
	}
}

// The real chain: the seed of the appearance releases the gate, so a show asked while the preference is still being read waits for it
// (the lane is stuck here), and the fallback of appearanceWait releases it anyway.
func TestShowBeforeTheSeedWaitsForTheSeedOrItsFallback(t *testing.T) {
	old := appearanceWait
	appearanceWait = 30 * time.Millisecond
	defer func() { appearanceWait = old }()
	f := &fakeStart{}
	g := newGate(f)
	var late func(*app.Env)
	themes := theme.NewManager(&prefs.Memory{}, "", nil)
	released := make(chan struct{}, 2)
	seedAppearance(stuck{&late}, themes, immediately, func() {
		g.Release(func() { openWindow(f, f, immediately, false) })
		released <- struct{}{}
	})
	g.Show()
	if f.opened() != 0 {
		t.Fatalf("a show opened the window while the preference was being read")
	}
	select {
	case <-released:
	case <-time.After(5 * time.Second):
		t.Fatal("the fallback never released the gate")
	}
	if f.opened() < 1 {
		t.Fatalf("the window did not open after the fallback")
	}
	if f.windows() != 1 {
		t.Fatalf("the window opened %d times", f.opened())
	}
}

// A shutdown that began (--exit-after with a tiny delay) means no window: not the first one, not a show, not the one of the tray start.
func TestNoWindowOpensAfterTheShutdownBegan(t *testing.T) {
	t.Run("first window", func(t *testing.T) {
		f := &fakeStart{}
		g := newGate(f)
		f.quitting.Store(true)
		g.Release(func() { openWindow(f, f, immediately, false) })
		if f.opened() != 0 || f.links != 0 {
			t.Fatalf("opened %d, links %d", f.opened(), f.links)
		}
	})
	t.Run("queued show", func(t *testing.T) {
		f := &fakeStart{}
		g := newGate(f)
		g.Show()
		f.quitting.Store(true)
		g.Release(func() {})
		g.Show()
		if f.opened() != 0 {
			t.Fatalf("a show opened a window during the shutdown: %d", f.opened())
		}
	})
	t.Run("openWindow itself", func(t *testing.T) {
		f := &fakeStart{}
		f.quitting.Store(true)
		openWindow(f, f, immediately, false)
		openWindow(f, f, immediately, true)
		if f.opened() != 0 || f.tray != 0 {
			t.Fatalf("opened %d, tray waits %d", f.opened(), f.tray)
		}
	})
	t.Run("start in the tray: the quit comes while the tray is awaited", func(t *testing.T) {
		f := &fakeStart{trayDone: make(chan struct{})}
		posted := make(chan func(), 1)
		openWindow(f, f, func(fn func()) { posted <- fn }, true)
		f.quitting.Store(true)
		close(f.trayDone)
		select {
		case fn := <-posted:
			fn()
		case <-time.After(5 * time.Second):
			t.Fatal("the tray start never posted")
		}
		if f.opened() != 0 || f.links != 0 {
			t.Fatalf("opened %d, links %d during the shutdown", f.opened(), f.links)
		}
	})
}

// --start-in-tray: with the tray kept the window stays closed; a show asked meanwhile (the tray's Show) opens it after the gate.
// Parity rows: UI-004.
func TestStartInTrayKeepsTheWindowClosedUntilAShow(t *testing.T) {
	f := &fakeStart{keeps: true}
	g := newGate(f)
	done := make(chan struct{})
	g.Release(func() { openWindow(f, f, func(fn func()) { fn(); close(done) }, true) })
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("no tray decision")
	}
	if f.opened() != 0 || f.links != 1 {
		t.Fatalf("started in the tray but opened %d windows, %d link passes", f.opened(), f.links)
	}
	g.Show()
	if f.opened() != 1 {
		t.Fatalf("the tray's Show did not open the window")
	}
}
