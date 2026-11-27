package app

import (
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
)

func busyState() *state.AppState {
	s := state.NewAppState()
	s.Calls[1] = domain.CallInfo{ID: 1, State: domain.CallActive}
	return s
}

// The native-quit rule, as a table: path x state -> behaviour.
func TestDecideNativeQuitTable(t *testing.T) {
	idle, busy := state.NewAppState(), busyState()
	for _, c := range []struct {
		name                    string
		session, done, quitting bool
		s                       *state.AppState
		want                    NativeQuit
		prevent                 bool
	}{
		{"no call", false, false, false, idle, NativeQuitNow, true},
		{"live call asks", false, false, false, busy, NativeQuitAsk, true},
		{"session end never asks (idle)", true, false, false, idle, NativeQuitSession, false},
		{"session end never asks (live call)", true, false, false, busy, NativeQuitSession, false},
		{"quit running: no second question", false, false, true, busy, NativeQuitRunning, true},
		{"shutdown finished: toolkit goes on", false, true, true, busy, NativeQuitDone, false},
		{"session end while quitting keeps the session rule", true, false, true, busy, NativeQuitSession, false},
	} {
		got := DecideNativeQuit(c.session, c.done, c.quitting, c.s)
		if got != c.want || got.Prevent() != c.prevent {
			t.Errorf("%s: %v prevent=%v, want %v prevent=%v", c.name, got, got.Prevent(), c.want, c.prevent)
		}
	}
}

// The close-request rule: only a close that would quit the app over a live call is refused.
func TestDecideCloseRequestTable(t *testing.T) {
	idle, busy := state.NewAppState(), busyState()
	for _, c := range []struct {
		name                              string
		os, tray, pref, quitting, session bool
		s                                 *state.AppState
		want                              CloseRequest
	}{
		{"no tray, no call", false, false, false, false, false, idle, CloseAllow},
		{"no tray, live call", false, false, false, false, false, busy, CloseAsk},
		{"tray shown, keep running, live call: the call goes on in the tray", true, true, true, false, false, busy, CloseAllow},
		{"tray shown, preference off, live call", true, true, false, false, false, busy, CloseAsk},
		{"tray hidden, preference on, live call", true, false, true, false, false, busy, CloseAsk},
		{"quit already running", false, false, false, true, false, busy, CloseAllow},
		{"session end", false, false, false, false, true, busy, CloseAllow},
	} {
		if got := DecideCloseRequest(c.os, c.tray, c.pref, c.quitting, c.session, c.s); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func hungUp(h *harness) bool {
	for _, s := range h.fe.Calls() {
		if strings.HasPrefix(s, "hangUp") {
			return true
		}
	}
	return false
}

// Native quit (menu Quit, Cmd+Q) with no call: the shutdown starts, the toolkit's quit is prevented.
func TestNativeQuitWithoutACall(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	if n := c.OnNativeQuit(false); n != NativeQuitNow || !n.Prevent() {
		t.Fatalf("%v", n)
	}
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("no quit")
	}
	if n := c.OnNativeQuit(false); n != NativeQuitDone || n.Prevent() {
		t.Errorf("after the shutdown: %v", n)
	}
}

// Native quit with a live call: the app asks, nothing happens to the call; cancel stays; confirm quits ONCE (the second
// pass asks nothing).
func TestNativeQuitAsksWhileACallIsLive(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	hooks := h.ui.hooks()
	hooks.ConfirmQuit = nil
	c.SetUI(hooks)
	h.waitRunning()
	acc := h.registered("alice")
	h.active(91, acc)

	if n := c.OnNativeQuit(false); n != NativeQuitAsk || !n.Prevent() {
		t.Fatalf("%v", n)
	}
	if s := c.Snapshot(); !s.QuitPending || s.QuitLive != 1 || c.Quitting() {
		t.Fatalf("not asked: %+v", s)
	}
	// cancel: the app stays, the call is untouched
	c.CancelQuit()
	if c.Snapshot().QuitPending || c.Quitting() || hungUp(h) || len(c.Snapshot().State.LiveCalls()) != 1 {
		t.Fatal("cancel did not leave everything as it was")
	}
	// ask again, confirm: the real quit proceeds
	c.OnNativeQuit(false)
	c.ConfirmPendingQuit()
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("confirm did not quit")
	}
	// the toolkit asks again on its way out (App.Exit may not have ended the process yet): no new question, no loop
	if n := c.OnNativeQuit(false); n != NativeQuitDone || c.Snapshot().QuitPending {
		t.Errorf("second pass: %v pending=%v", n, c.Snapshot().QuitPending)
	}
}

// A repeated OS quit (a held Cmd+Q, the menu and the window shortcut for one press) while the question is open does NOT answer it:
// it only brings the window forward; the screens' Quit button does.
func TestRepeatedNativeQuitDoesNotConfirm(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	hooks := h.ui.hooks()
	hooks.ConfirmQuit = nil
	c.SetUI(hooks)
	h.waitRunning()
	h.active(92, h.registered("alice"))
	for i := 0; i < 5; i++ {
		if n := c.OnNativeQuit(false); n != NativeQuitAsk {
			t.Fatalf("request %d: %v", i, n)
		}
	}
	if c.Quitting() || !c.Snapshot().QuitPending || hungUp(h) {
		t.Fatal("a repeated OS quit answered the question")
	}
	c.ConfirmPendingQuit()
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the button did not quit")
	}
}

// The OS ends the session with a live call: no question, the shutdown runs (the engine is shut down).
func TestSessionEndNeverAsks(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	hooks := h.ui.hooks()
	hooks.ConfirmQuit = nil
	c.SetUI(hooks)
	h.waitRunning()
	h.active(93, h.registered("alice"))
	if n := c.OnNativeQuit(true); n != NativeQuitSession || n.Prevent() {
		t.Fatalf("%v", n)
	}
	select {
	case <-c.Done():
	default:
		t.Fatal("the session shutdown did not finish synchronously")
	}
	if c.Snapshot().QuitPending {
		t.Error("a question was asked")
	}
	h.ui.mu.Lock()
	n := len(h.ui.confirms)
	h.ui.mu.Unlock()
	if n != 0 {
		t.Error("the confirm hook was called")
	}
}

// Closing the window with no tray and a live call: the close is refused, the window stays and shows the question; confirm
// quits, cancel keeps everything; with no call the window closes and the app quits at once.
func TestCloseWithoutTrayAsksWhileACallIsLive(t *testing.T) {
	f := newUIFixture(t, "--no-os-integration")
	hooks := f.mainUI.Hooks()
	f.c.SetUI(hooks)
	f.h.waitRunning()
	f.h.ui.run(f.mainUI.Open)
	w := f.last()
	acc := f.h.registered("alice")
	f.h.active(94, acc)

	if w.requestClose() {
		t.Fatal("the window closed over a live call")
	}
	if w.closes != 1 || f.mainUI.Window() == nil {
		t.Fatal("the window is gone")
	}
	s := f.c.Snapshot()
	if !s.QuitPending || s.QuitLive != 1 || f.c.Quitting() || hungUp(f.h) {
		t.Fatalf("the question was not asked: %+v", s)
	}
	// a second click on the close button does not answer the question
	if w.requestClose() || f.c.Quitting() || !f.c.Snapshot().QuitPending {
		t.Fatal("a second close answered the question")
	}
	// stay
	f.c.CancelQuit()
	if f.c.Quitting() || len(f.c.Snapshot().State.LiveCalls()) != 1 {
		t.Fatal("cancel did not leave the call alone")
	}
	// ask again, then confirm
	w.requestClose()
	f.c.ConfirmPendingQuit()
	select {
	case <-f.c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("confirm did not quit")
	}
}

func TestCloseWithoutTrayAndWithoutACallQuits(t *testing.T) {
	f := newUIFixture(t, "--no-os-integration")
	f.h.waitRunning()
	f.h.ui.run(f.mainUI.Open)
	if !f.last().requestClose() {
		t.Fatal("the window did not close")
	}
	select {
	case <-f.c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("no quit")
	}
}

// A close that reaches WindowClosed with a call live (a window that cannot refuse, or a call that began meanwhile) never
// quits over it: the question comes back with the window.
func TestWindowClosedOverALiveCallAsks(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	hooks := h.ui.hooks()
	hooks.ConfirmQuit = nil
	c.SetUI(hooks)
	h.waitRunning()
	h.active(95, h.registered("alice"))
	if a := c.WindowClosed(); a != KeepRunning || c.Quitting() {
		t.Fatalf("%v quitting=%v", a, c.Quitting())
	}
	h.ui.mu.Lock()
	shown := h.ui.showMain
	h.ui.mu.Unlock()
	if !c.Snapshot().QuitPending || shown == 0 {
		t.Error("no question, or the window did not come back")
	}
	h.quit()
}
