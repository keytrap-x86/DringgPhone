package app

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/platform/instance"
)

// fakeWindow is a UIWindow whose events the test plays.
type fakeWindow struct {
	ui            *fakeUI
	mu            sync.Mutex
	shows         int
	focused       bool
	visible       bool
	minimized     bool
	restores      int
	denyShowFocus bool
	onFocus       []func()
	onBlur        []func()
	onClose       []func()
	onAsk         []func() bool
	closes        int // close requests that were refused
}

func (w *fakeWindow) Show() {
	w.mu.Lock()
	w.shows++
	w.visible = true
	if !w.denyShowFocus {
		w.focused = true
	}
	w.mu.Unlock()
}
func (w *fakeWindow) IsMinimized() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.minimized }
func (w *fakeWindow) Restore()          { w.mu.Lock(); w.restores++; w.minimized = false; w.mu.Unlock() }
func (w *fakeWindow) IsFocused() bool   { w.mu.Lock(); defer w.mu.Unlock(); return w.focused }
func (w *fakeWindow) Update(fn func())  { w.ui.q <- fn }
func (w *fakeWindow) OnFocus(fn func()) func() {
	w.mu.Lock()
	w.onFocus = append(w.onFocus, fn)
	w.mu.Unlock()
	return func() {}
}
func (w *fakeWindow) OnBlur(fn func()) func() {
	w.mu.Lock()
	w.onBlur = append(w.onBlur, fn)
	w.mu.Unlock()
	return func() {}
}
func (w *fakeWindow) OnClosed(fn func()) func() {
	w.mu.Lock()
	w.onClose = append(w.onClose, fn)
	w.mu.Unlock()
	return func() {}
}
func (w *fakeWindow) OnCloseRequest(fn func() bool) func() {
	w.mu.Lock()
	w.onAsk = append(w.onAsk, fn)
	w.mu.Unlock()
	return func() {}
}

// requestClose is the user's click on the close button: the toolkit asks the handlers first (any of them may refuse),
// and closes the window unless one did. It reports whether the window closed.
func (w *fakeWindow) requestClose() (closed bool) {
	w.mu.Lock()
	l := w.onAsk
	w.mu.Unlock()
	prevented := false
	w.ui.run(func() {
		for _, f := range l {
			if f() {
				prevented = true
			}
		}
	})
	if prevented {
		w.mu.Lock()
		w.closes++
		w.mu.Unlock()
		return false
	}
	w.close()
	return true
}
func (w *fakeWindow) fire(l []func()) {
	for _, f := range l {
		f()
	}
}
func (w *fakeWindow) focus(on bool) {
	w.mu.Lock()
	w.focused = on
	l := w.onBlur
	if on {
		l = w.onFocus
	}
	w.mu.Unlock()
	w.ui.run(func() { w.fire(l) })
}
func (w *fakeWindow) close() {
	w.mu.Lock()
	w.focused = false
	l := w.onClose
	w.mu.Unlock()
	w.ui.run(func() { w.fire(l) })
}

type uiFixture struct {
	h       *harness
	c       *Core
	mainUI  *MainUI
	mu      sync.Mutex
	windows []*fakeWindow
	// startFocused: the windows are created already focused
	startFocused  bool
	denyShowFocus bool // the OS may reject an activation request
}

func newUIFixture(t *testing.T, args ...string) *uiFixture {
	h := newHarness(t)
	f := &uiFixture{h: h}
	f.c = h.up(args...)
	f.mainUI = NewMainUI(f.c, UIToolkit{
		Post: func(fn func()) { h.ui.q <- fn },
		NewWindow: func() (UIWindow, error) {
			w := &fakeWindow{ui: h.ui, focused: f.startFocused, denyShowFocus: f.denyShowFocus}
			f.mu.Lock()
			f.windows = append(f.windows, w)
			f.mu.Unlock()
			return w, nil
		},
	})
	f.c.SetUI(f.mainUI.Hooks())
	return f
}

func (f *uiFixture) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.windows) }
func (f *uiFixture) last() *fakeWindow {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.windows[len(f.windows)-1]
}

// openWindow is idempotent: a launch link and a double "Show" open ONE window and show the existing one.
// UI-031: existing window is raised; closed main is recreated without duplicate windows.
func TestOpenWindowIsIdempotent(t *testing.T) {
	f := newUIFixture(t)
	f.h.waitRunning()
	f.h.waitTray()
	f.h.ui.run(f.mainUI.Open)
	f.h.ui.run(f.mainUI.Open)
	if f.count() != 1 {
		t.Fatalf("%d windows after two Open", f.count())
	}
	// the core's ShowMain hook (a second launch's link, the tray's Show, from any goroutine) shows the same window
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); f.c.showMain() }()
	}
	wg.Wait()
	f.h.ui.run(func() {})
	f.c.HandleForwarded(instance.Forwarded{Links: []string{"tel:600"}})
	f.h.ui.run(func() {})
	if f.count() != 1 {
		t.Fatalf("%d windows after Show requests and a launch link", f.count())
	}
	if w := f.last(); w.shows < 2 {
		t.Errorf("the existing window was shown %d times", w.shows)
	}
	// closed to the tray, then shown again: a new window
	f.last().close()
	f.h.ui.run(f.mainUI.Open)
	if f.count() != 2 {
		t.Errorf("%d windows after close and Open", f.count())
	}
	f.h.quit()
}

// Parity row UI-017: both an explicit factory error and a nil result produce
// the same safe diagnostic, bounded shutdown and failure exit status.
func TestMainWindowCreationFailureShutsDown(t *testing.T) {
	for _, factory := range []func() (UIWindow, error){
		func() (UIWindow, error) { return nil, errors.New("a native error with a private path") },
		func() (UIWindow, error) { return nil, nil },
	} {
		f := newUIFixture(t, "--no-os-integration")
		t.Cleanup(func() { f.h.quit() }) // cleanup also runs if the assertion below fails
		f.h.waitRunning()
		f.mainUI.tk.NewWindow = factory
		exited := make(chan int, 1)
		f.c.OnExit(func(code int) { exited <- code }) // observes shutdown; never initiates it
		var notice string
		f.mainUI.tk.OpenFailed = func(message string) { notice = message }
		f.h.ui.run(f.mainUI.Open)
		if notice != "the main window could not be opened" {
			t.Fatalf("notice %q", notice)
		}
		if !f.c.Quitting() {
			t.Fatal("window creation failure did not initiate shutdown")
		}
		select {
		case code := <-exited:
			if code != ExitFailed {
				t.Fatalf("exit=%d", code)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("window creation failure did not finish shutdown")
		}
		out := f.h.stderr.String()
		if !strings.Contains(out, notice) || strings.Contains(out, "private path") {
			t.Fatalf("diagnostic %q", out)
		}
		if f.mainUI.Window() != nil || f.count() != 0 {
			t.Fatal("failed window was retained")
		}
		f.h.ui.run(f.mainUI.Open)
		if f.count() != 0 {
			t.Fatal("window opened after shutdown")
		}
	}
}

func TestMainWindowIgnoresOldWindowCallbacks(t *testing.T) {
	f := newUIFixture(t)
	f.h.waitRunning()
	f.h.waitTray()
	f.h.ui.run(f.mainUI.Open)
	old := f.last()
	old.close()
	f.h.ui.run(f.mainUI.Open)
	current := f.last()
	current.focus(false)
	old.focus(true) // callbacks that were already queued when the first window closed
	old.close()
	f.h.ui.run(func() {})
	if f.mainUI.Window() != current || !f.c.mainShown.Load() || f.c.os.fgMain.Load() {
		t.Fatal("callbacks from the old window changed the current window or its focus")
	}
	f.h.quit()
}

// The Dispatch fallback never runs the callback inline on the caller: with no window it is posted to the UI goroutine.
func TestDispatchIsNeverInline(t *testing.T) {
	f := newUIFixture(t)
	f.h.waitRunning()
	if f.mainUI.Window() != nil {
		t.Fatal("a window before Open")
	}
	caller := goid()
	ran := make(chan uint64, 2)
	f.mainUI.Hooks().Dispatch(func() { ran <- goid() })
	select {
	case g := <-ran:
		if g == caller || g != f.h.ui.id.Load() {
			t.Errorf("the callback ran on goroutine %d (caller %d, UI %d)", g, caller, f.h.ui.id.Load())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("not run")
	}
	// with a window: through the window, also on the UI goroutine
	f.h.ui.run(f.mainUI.Open)
	f.mainUI.Hooks().Dispatch(func() { ran <- goid() })
	if g := <-ran; g != f.h.ui.id.Load() {
		t.Errorf("with a window: goroutine %d", g)
	}
	// results of the core's own jobs arrive there too
	got := make(chan bool, 1)
	f.c.HistoryReload(func(HistoryData) { got <- f.h.ui.isUI() })
	if !<-got {
		t.Error("a result was not delivered on the UI goroutine")
	}
	f.h.quit()
}

// SetMainForeground follows the REAL focus: not set at open (unless the window is focused), cleared on close; incoming-call
// notifications are not suppressed while the app sits in the tray.
// UI-029, UI-270: native callback doubles publish focus and clear it on close.
func TestMainForegroundFollowsTheRealFocus(t *testing.T) {
	f := newUIFixture(t)
	f.denyShowFocus = true
	f.h.waitRunning()
	c := f.c
	acc := f.h.registered("alice")
	f.h.ui.run(f.mainUI.Open)
	f.h.ui.run(func() {}) // the first-frame check ran
	if c.os.fgMain.Load() {
		t.Error("the main window is open but not focused: the foreground mark must be false")
	}
	if !c.mainShown.Load() {
		t.Error("the window exists")
	}
	f.last().focus(true)
	if !c.os.fgMain.Load() {
		t.Error("focus did not set the mark")
	}
	f.last().focus(false)
	if c.os.fgMain.Load() {
		t.Error("blur did not clear the mark")
	}
	// focused, then closed to the tray: the mark is cleared, the app keeps running, and a ringing call notifies
	f.last().focus(true)
	f.h.waitTray()
	f.last().close()
	if c.os.fgMain.Load() || c.mainShown.Load() {
		t.Error("the foreground mark survived the window's close")
	}
	if c.Quitting() {
		t.Fatal("the app quit instead of staying in the tray")
	}
	f.h.incoming(71, acc)
	waitFor(t, "an incoming-call notification while the app sits in the tray", 5*time.Second, func() bool {
		return slices.ContainsFunc(f.h.os.notify.Log(), func(s string) bool { return strings.Contains(s, platform.IncomingID(71)) })
	})
	f.h.quit()
}

func TestWindowOpenedAlreadyFocusedSetsTheMarkOnTheFirstFrame(t *testing.T) {
	f := newUIFixture(t)
	f.startFocused = true
	f.h.waitRunning()
	f.h.ui.run(f.mainUI.Open)
	f.h.ui.run(func() {})
	f.h.ui.run(func() {})
	if !f.c.os.fgMain.Load() {
		t.Error("a window that is already focused must set the mark")
	}
	f.h.quit()
}

func (h *harness) waitTray() {
	h.t.Helper()
	if st := h.core.AwaitTray(2 * time.Second); st.Availability != TrayShown {
		h.t.Fatalf("tray %+v", st)
	}
}

// A quit asked for from the tray while a call is live and no screen hook is installed is DEFERRED and reported through the
// snapshot; a second request confirms; the screens can confirm or cancel; the pending quit goes when the call ends.
func TestQuitDuringALiveCallWithoutAConfirmHook(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	hooks := h.ui.hooks()
	hooks.ConfirmQuit = nil
	c.SetUI(hooks)
	h.waitRunning()
	acc := h.registered("alice")
	h.active(81, acc)

	c.QuitConfirming()
	snap := c.Snapshot()
	if !snap.QuitPending || snap.QuitLive != 1 || snap.Quitting || c.Quitting() {
		t.Fatalf("after one request: %+v", snap)
	}
	h.ui.mu.Lock()
	shown := h.ui.showMain
	h.ui.mu.Unlock()
	if shown == 0 {
		t.Error("the window did not come forward")
	}
	// the screens' "stay"
	c.CancelQuit()
	if c.Snapshot().QuitPending || c.Quitting() {
		t.Error("CancelQuit did not clear the pending quit")
	}
	// ask again, then the screens' "quit"
	c.QuitConfirming()
	if !c.Snapshot().QuitPending {
		t.Fatal("not pending again")
	}
	c.CancelQuit()
	c.QuitConfirming()
	c.QuitConfirming() // a second request confirms
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the second quit request did not quit")
	}
	if c.Snapshot().QuitPending {
		t.Error("still pending after the quit")
	}
}

func TestPendingQuitConfirmAndDropWhenTheCallEnds(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	hooks := h.ui.hooks()
	hooks.ConfirmQuit = nil
	c.SetUI(hooks)
	h.waitRunning()
	acc := h.registered("alice")
	h.active(82, acc)
	c.QuitConfirming()
	if !c.Snapshot().QuitPending {
		t.Fatal("not pending")
	}
	// the call ends: the pending quit is dropped (nothing to confirm any more), the app does not quit by itself
	h.pump.emit(domain.NewCallStateEvent(82, acc, domain.CallEnded, domain.DirectionOutgoing, "sip:bob@127.0.0.1", 200, ""))
	waitFor(t, "the pending quit to be dropped", 5*time.Second, func() bool { return !c.Snapshot().QuitPending })
	if c.Quitting() {
		t.Error("the app quit by itself")
	}
	// with no live call the tray quit quits at once
	c.QuitConfirming()
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("no quit without a live call")
	}
	// and ConfirmPendingQuit also starts the shutdown (idempotent here)
	c.ConfirmPendingQuit()
}

// With a ConfirmQuit hook installed the hook asks, as before; nothing is deferred.
func TestQuitDuringALiveCallWithAConfirmHook(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	acc := h.registered("alice")
	h.active(83, acc)
	c.QuitConfirming()
	h.ui.mu.Lock()
	confirms := append([]int(nil), h.ui.confirms...)
	h.ui.mu.Unlock()
	if len(confirms) != 1 || confirms[0] != 1 || c.Snapshot().QuitPending || c.Quitting() {
		t.Errorf("confirms %v", confirms)
	}
	h.quit()
}

// The preference setters never touch a file on the UI goroutine, and the close hook reads a cached value: a blocked slow lane
// delays neither.
func TestPreferenceSettersGoThroughTheSlowLane(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	h.waitTray()
	release := h.blockSlowLane()
	defer release()
	c.SetKeepRunningInTray(false, nil) // returns at once; the file is written later
	start := time.Now()
	var action CloseAction
	h.ui.run(func() { action = c.WindowClosed() }) // the UI goroutine
	if d := time.Since(start); d > time.Second {
		t.Errorf("WindowClosed took %s while the slow lane was blocked", d)
	}
	if action != QuitApp {
		t.Errorf("WindowClosed followed the old preference: %v", action)
	}
	done := make(chan struct{}, 3)
	c.SetAppearance(present.AppearanceModeDark, func() { done <- struct{}{} })
	c.SetSettingsPane(present.SettingsPaneAudio, func() { done <- struct{}{} })
	select {
	case <-done:
		t.Fatal("a preference was written while the slow lane was blocked: it does not go through the lane")
	case <-time.After(100 * time.Millisecond):
	}
	release()
	<-done
	<-done
	if c.appPrefs.Appearance() != present.AppearanceModeDark || c.appPrefs.SettingsPane() != present.SettingsPaneAudio || c.appPrefs.KeepRunningInTray() {
		t.Errorf("preferences not written: %v %v %v", c.appPrefs.Appearance(), c.appPrefs.SettingsPane(), c.appPrefs.KeepRunningInTray())
	}
	<-c.Done()
}

// Without OS integration the settings actions still call done.
func TestSettingsActionsWithoutOSIntegrationCallDone(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	got := make(chan string, 3)
	c.SetShowTrayItem(true, func(s TrayStatus) { got <- "tray" })
	c.SetAutostart(true, func(OSStatus) { got <- "autostart" })
	c.RegisterCallLinkHandler(func(OSStatus) { got <- "handler" })
	for i := 0; i < 3; i++ {
		select {
		case <-got:
		case <-time.After(2 * time.Second):
			t.Fatal("done was not called")
		}
	}
	h.quit()
}

// What arrived for screens that never attached (a launch link) is dropped at quit: nothing is delivered afterwards.
func TestPendingLaunchIsClearedAtQuit(t *testing.T) {
	h := newHarness(t)
	r := h.bootWith()
	h.boot = r.Boot
	c, err := r.Boot.Build()
	if err != nil {
		t.Fatal(err)
	}
	h.core = c
	c.HandleForwarded(instance.Forwarded{Links: []string{"sip:100@example.com"}}) // no screens yet
	c.uiMu.Lock()
	pending := c.pendingPrefill
	c.uiMu.Unlock()
	if pending == "" {
		t.Fatalf("not pending: %q", pending)
	}
	c.Start()
	h.quit()
	c.uiMu.Lock()
	left, show := c.pendingPrefill, c.pendingShow
	c.uiMu.Unlock()
	if left != "" || show {
		t.Errorf("pending state left after the quit: %q %v", left, show)
	}
	c.SetUI(h.ui.hooks())
	if got := h.ui.prefills(); len(got) != 0 {
		t.Errorf("a prefill was delivered after the quit: %v", got)
	}
}

// Credential-store errors reach the user in the language of the app (the store localises them with the app's localizer).
func TestCredentialErrorsAreLocalised(t *testing.T) {
	for _, tc := range []struct{ lang, want string }{{"fr", "échec d’écriture dans le magasin d’identifiants"}, {"en", "credential store write failed"}} {
		t.Run(tc.lang, func(t *testing.T) {
			h := newHarness(t)
			h.deps.Secrets = func(platform.AppIdentity, func() bool, func(time.Duration)) (platform.SecretStore, func(), error) {
				return failingSecrets{}, nil, nil
			}
			c := h.up("--lang", tc.lang)
			h.waitRunning()
			id := domain.UUIDFromUint64(0x4242)
			errc := make(chan error, 1)
			c.SaveAccount(domain.NewStoredAccount(id, "alice", "127.0.0.1:1"), domain.Some(domain.NewSecret("pw")), func(err error) { errc <- err })
			err := <-errc
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %v, want text %q", err, tc.want)
			}
			h.quit()
		})
	}
}

type failingSecrets struct{}

func (failingSecrets) Password(domain.UUID) (domain.Option[domain.Secret], error) {
	return domain.None[domain.Secret](), nil
}
func (failingSecrets) SetPassword(domain.Secret, domain.UUID) error {
	return platform.SecretStoreError{Operation: "write", Message: "denied"}
}
func (failingSecrets) DeletePassword(domain.UUID) error { return nil }

// FinishRun: every way out of the toolkit's Run releases what exists.
// UI-024: process-run cleanup covers early, failure and normal exits with fake resources.
func TestFinishRunOnEveryPath(t *testing.T) {
	t.Run("no core: the instance server and the watchdog of phase 1 are released", func(t *testing.T) {
		h := newHarness(t)
		fired := &fakeTimers{}
		h.deps.AfterFunc = fired.after
		r := h.bootWith("--watchdog", "9")
		var errOut syncBuf
		if code := FinishRun(r.Boot, nil, nil, &errOut); code != ExitOK {
			t.Errorf("code %d", code)
		}
		if !h.mgr.Server().Closed() {
			t.Error("the instance server was not closed")
		}
		if len(fired.l) != 1 || !fired.l[0].stopped.Load() {
			t.Error("the watchdog was not stopped")
		}
		// an error of the toolkit with no core
		h2 := newHarness(t)
		r2 := h2.bootWith()
		if code := FinishRun(r2.Boot, nil, errors.New("no display"), &errOut); code != ExitFailed || !strings.Contains(errOut.String(), "no display") || !h2.mgr.Server().Closed() {
			t.Errorf("code %d, log %q", code, errOut.String())
		}
	})
	t.Run("a core: the shutdown runs, the exit code is the core's", func(t *testing.T) {
		h := newHarness(t)
		c := h.up()
		h.waitRunning()
		c.SetExitCode(0)
		var errOut syncBuf
		if code := FinishRun(h.boot, c, nil, &errOut); code != 0 {
			t.Errorf("code %d", code)
		}
		select {
		case <-c.Done():
		default:
			t.Error("the shutdown did not run")
		}
		if h.fe.ShutdownCount() != 1 {
			t.Errorf("engine shutdown %d", h.fe.ShutdownCount())
		}
	})
	t.Run("an error after the core exists: shutdown and exit 1", func(t *testing.T) {
		h := newHarness(t)
		c := h.up()
		h.waitRunning()
		var errOut syncBuf
		if code := FinishRun(h.boot, c, errors.New("the event loop failed"), &errOut); code != ExitFailed {
			t.Errorf("code %d", code)
		}
		if h.fe.ShutdownCount() != 1 || !strings.Contains(errOut.String(), "event loop failed") {
			t.Errorf("engine shutdown %d, log %q", h.fe.ShutdownCount(), errOut.String())
		}
	})
	t.Run("a shutdown that was already done", func(t *testing.T) {
		h := newHarness(t)
		c := h.up()
		h.waitRunning()
		h.quit()
		var errOut syncBuf
		if code := FinishRun(h.boot, c, nil, &errOut); code != 0 || h.fe.ShutdownCount() != 1 {
			t.Errorf("code %d, shutdowns %d", code, h.fe.ShutdownCount())
		}
	})
}
