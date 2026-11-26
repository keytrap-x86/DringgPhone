package attention

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
)

// Rust: foreground.rs::other_platforms_do_nothing (adapted: the Unsupported option is the no-op case)
func TestOtherPlatformsDoNothing(t *testing.T) {
	w := &FakeWindow{}
	o := Options{Window: func() Window { return w }, Unsupported: true}
	if Raise(o, true) != Unsupported {
		t.Fatal("raise")
	}
	Release(o)
	if len(w.Calls()) != 0 {
		t.Fatal(w.Calls())
	}
}

// Rust: foreground.rs::unknown_title_is_not_found (adapted: no window)
// Parity rows: PLAT-162.
func TestUnknownTitleIsNotFound(t *testing.T) {
	o := Options{Window: func() Window { return nil }}
	if Raise(o, false) != NotFound {
		t.Fatal("not found")
	}
	Release(o)
}

// new (no Rust test): PLAT foreground: raise sequence, restore of a minimised window, flash when focus is refused.
// Spec policy: a minimised window is only flashed; AlwaysRaise reproduces the old app (restore, top, show; Show
// focuses, there is no separate Focus call).
// Parity rows: PLAT-149, PLAT-151, PLAT-152, PLAT-162.
func TestRaiseSequence(t *testing.T) {
	w := &FakeWindow{Focusable: true, Minimized: true}
	o := Options{Window: func() Window { return w }, Policy: PolicyAlwaysRaise}
	if Raise(o, true) != Focused {
		t.Fatal("focused")
	}
	if got, want := w.Calls(), []string{"restore", "top", "show"}; !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	w2 := &FakeWindow{}
	if Raise(Options{Window: func() Window { return w2 }}, false) != OnTop {
		t.Fatal("on top")
	}
	if got, want := w2.Calls(), []string{"show", "flash"}; !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	Release(Options{Window: func() Window { return w2 }})
	if got := w2.Calls(); got[len(got)-2] != "untop" || got[len(got)-1] != "unflash" {
		t.Fatal(got)
	}
}

// new: M6 the full decision table.
func TestModeForTable(t *testing.T) {
	rows := []struct {
		visible, minimized, focused bool
		spec, always                Mode
	}{
		{false, false, false, FlashOnly, RaiseAndFocus},
		{false, false, true, FlashOnly, RaiseAndFocus},
		{false, true, false, FlashOnly, RaiseAndFocus},
		{false, true, true, FlashOnly, RaiseAndFocus},
		{true, true, false, FlashOnly, RaiseAndFocus},
		{true, true, true, FlashOnly, RaiseAndFocus},
		{true, false, false, RaiseAndFocus, RaiseAndFocus},
		{true, false, true, None, RaiseAndFocus},
	}
	for _, r := range rows {
		if got := ModeFor(r.visible, r.minimized, r.focused, PolicySpec); got != r.spec {
			t.Errorf("spec %+v: %v", r, got)
		}
		if got := ModeFor(r.visible, r.minimized, r.focused, PolicyAlwaysRaise); got != r.always {
			t.Errorf("always %+v: %v", r, got)
		}
		if got := ModeFor(r.visible, r.minimized, r.focused, Policy(99)); got != r.spec {
			t.Errorf("unknown policy must behave as spec: %+v", r)
		}
	}
	for _, m := range []Mode{RaiseAndFocus, FlashOnly, None, Mode(7)} {
		if m.String() == "" {
			t.Fatal("empty name")
		}
	}
}

// new: M6 the spec default never touches a hidden or minimised window (no show, restore, top) and only flashes it.
func TestSpecPolicyNeverUnhidesOrFocuses(t *testing.T) {
	for _, w := range []*FakeWindow{{Hidden: true, Focusable: true}, {Minimized: true, Focusable: true}, {Hidden: true, Minimized: true}} {
		o := Options{Window: func() Window { return w }}
		if got := Raise(o, true); got != Flashed {
			t.Fatalf("%v", got)
		}
		if got, want := w.Calls(), []string{"flash"}; !reflect.DeepEqual(got, want) {
			t.Fatal(got)
		}
	}
	// visible, unfocused: raise and focus; visible and focused: nothing at all.
	w := &FakeWindow{Focusable: true}
	if got := Raise(Options{Window: func() Window { return w }}, true); got != Focused {
		t.Fatal(got)
	}
	if got, want := w.Calls(), []string{"top", "show"}; !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	f := &FakeWindow{Focused: true}
	if got := Raise(Options{Window: func() Window { return f }}, true); got != NoAction || len(f.Calls()) != 0 {
		t.Fatal(got, f.Calls())
	}
	// the old app: a hidden window is shown and focused.
	h := &FakeWindow{Hidden: true, Focusable: true}
	if got := Raise(Options{Window: func() Window { return h }, Policy: PolicyAlwaysRaise}, false); got != Focused {
		t.Fatal(got)
	}
	if got, want := h.Calls(), []string{"show"}; !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
}

// new: M3 Close/Flush are bounded when a window call never returns (main thread waiting for us); idempotent.
func TestCloseAndFlushAreBounded(t *testing.T) {
	old := closeTimeout
	closeTimeout = 150 * time.Millisecond
	defer func() { closeTimeout = old }()
	entered, release := make(chan struct{}, 1), make(chan struct{})
	defer close(release)
	c := New(Options{Window: func() Window { entered <- struct{}{}; <-release; return nil }})
	c.Raise(true)
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("worker not entered")
	}
	if c.Flush() {
		t.Fatal("Flush behind a stuck call")
	}
	if err := c.Close(); !errors.Is(err, ErrCloseTimeout) {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if c.Flush() {
		t.Fatal("Flush after Close")
	}
	c.Raise(false)
	c.Release()

	ok := New(Options{Window: func() Window { return nil }})
	ok.Raise(true)
	if !ok.Flush() || ok.Close() != nil {
		t.Fatal("healthy controller")
	}
}

// new (no Rust test): Update maps present.IncomingAttentionBetween (new ringing call -> raise; none left -> release).
func TestUpdateDrivenByIncomingAttention(t *testing.T) {
	w := &FakeWindow{Focusable: true}
	c := New(Options{Window: func() Window { return w }})
	defer c.Close()
	now := domain.TimestampFromSecs(1)
	s0 := state.NewAppState()
	s1 := state.Reduce(s0, domain.CallStateEvent{Call: 1, Account: 1, State: domain.CallIncoming, Direction: domain.DirectionIncoming, RemoteURI: "<sip:a@b>"}, now)
	s2 := state.Reduce(s1, domain.CallStateEvent{Call: 1, Account: 1, State: domain.CallEnded, Direction: domain.DirectionIncoming, RemoteURI: "<sip:a@b>"}, now)
	c.Update(s0, s0) // unchanged: nothing
	c.Update(s0, s1)
	c.Update(s1, s1)
	c.Update(s1, s2)
	c.Flush()
	want := []string{"top", "show", "untop", "unflash"}
	if got := w.Calls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
}
