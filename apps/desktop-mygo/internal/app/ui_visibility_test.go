package app

import (
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
)

func windowVisibility(w *fakeWindow) (shown, restored int, visible, minimized, focused bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.shows, w.restores, w.visible, w.minimized, w.focused
}

// Launch/tray requests must actively show the new window instead of depending on
// the toolkit factory's deferred auto-show. Existing minimized windows are restored.
func TestMainWindowExplicitlyShowsFirstWindowAndRestoresExisting(t *testing.T) {
	f := newUIFixture(t)
	f.h.waitRunning()
	f.h.ui.run(f.mainUI.Open)
	w := f.last()
	if shows, restores, visible, minimized, focused := windowVisibility(w); shows != 1 || restores != 0 || !visible || minimized || !focused {
		t.Fatalf("first open: shows=%d restores=%d visible=%v minimized=%v focused=%v", shows, restores, visible, minimized, focused)
	}
	w.mu.Lock()
	w.minimized, w.focused = true, false
	w.mu.Unlock()
	f.h.ui.run(f.mainUI.Open)
	if shows, restores, visible, minimized, focused := windowVisibility(w); shows != 2 || restores != 1 || !visible || minimized || !focused {
		t.Fatalf("second open: shows=%d restores=%d visible=%v minimized=%v focused=%v", shows, restores, visible, minimized, focused)
	}
	if f.count() != 1 {
		t.Fatal("restore replaced the existing window")
	}
	f.h.quit()
}

// A new incoming call must show a usable main surface when startup never opened
// one, or the user closed, hid or minimized it. Repeated registration/publication
// and a subsequent user blur do not reclaim focus; a second new call may do so.
func TestIncomingPresentationShowsMainOncePerNewRingingCall(t *testing.T) {
	for _, initial := range []string{"never-opened", "closed-to-tray", "hidden", "minimized"} {
		t.Run(initial, func(t *testing.T) {
			f := newUIFixture(t)
			f.h.waitRunning()
			account := f.h.registered("fixture")
			f.h.waitTray()
			if initial != "never-opened" {
				f.h.ui.run(f.mainUI.Open)
				if initial == "closed-to-tray" {
					f.last().close()
				} else {
					w := f.last()
					w.mu.Lock()
					w.focused = false
					w.visible = initial != "hidden"
					w.minimized = initial == "minimized"
					w.mu.Unlock()
				}
			}
			u := NewIncomingUI(f.c, IncomingToolkit{
				Post:       func(fn func()) { f.h.ui.q <- fn },
				Foreground: func() bool { w := f.mainUI.Window(); return w != nil && w.IsFocused() },
				NewWindow:  func() IncomingWindow { return &incomingPanel{} },
				Present:    f.mainUI.OpenIncoming,
			})
			f.mainUI.tk.Changed = u.Refresh
			f.h.ui.run(u.Start)
			f.h.incoming(71, account)
			waitFor(t, "new incoming call shows the main window", 5*time.Second, func() bool {
				w := f.mainUI.Window()
				return w != nil && w.IsFocused()
			})
			w := f.last()
			shows, restores, visible, minimized, focused := windowVisibility(w)
			if !visible || minimized || !focused || initial == "minimized" && restores != 1 {
				t.Fatalf("incoming: shows=%d restores=%d visible=%v minimized=%v focused=%v", shows, restores, visible, minimized, focused)
			}
			w.focus(false)
			f.h.pump.emit(domain.NewRegistrationEvent(account, domain.RegistrationRegistered, 200, "OK"))
			for range 20 {
				f.h.ui.run(u.Refresh)
			}
			if after, _, _, _, focus := windowVisibility(w); after != shows || focus {
				t.Fatalf("repeated publication reclaimed focus: shows=%d->%d focused=%v", shows, after, focus)
			}
			f.h.incoming(72, account)
			waitFor(t, "second incoming call can raise again", 5*time.Second, w.IsFocused)
			if after, _, _, _, _ := windowVisibility(w); after != shows+1 {
				t.Fatalf("second call raised %d times, want once", after-shows)
			}
			f.h.ui.run(u.Stop)
			f.h.quit()
		})
	}
}

func TestDeferredIncomingPresentationChecksCurrentCallAndShutdown(t *testing.T) {
	for _, finish := range []string{"ended", "shutdown"} {
		t.Run(finish, func(t *testing.T) {
			f := newUIFixture(t)
			f.h.waitRunning()
			account := f.h.registered("fixture")
			f.h.incoming(71, account)
			// The appearance gate retained this request while the call ended or
			// shutdown began. Releasing it must not activate an obsolete window.
			deferred := f.mainUI.OpenIncoming
			if finish == "ended" {
				f.h.pump.emit(domain.NewCallStateEvent(71, account, domain.CallEnded, domain.DirectionIncoming, "sip:fixture@invalid.example", 487, "Cancelled"))
				waitFor(t, "call ended", 5*time.Second, func() bool { return f.c.Snapshot().State.Calls[71].IsEnded() })
			} else {
				f.h.quit()
			}
			f.h.ui.run(deferred)
			if f.count() != 0 {
				t.Fatal("obsolete incoming request opened a window")
			}
			if finish != "shutdown" {
				f.h.quit()
			}
		})
	}
}
