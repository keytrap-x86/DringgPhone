package attention

import (
	"reflect"
	"testing"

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
func TestUnknownTitleIsNotFound(t *testing.T) {
	o := Options{Window: func() Window { return nil }}
	if Raise(o, false) != NotFound {
		t.Fatal("not found")
	}
	Release(o)
}

// new (no Rust test): PLAT foreground: raise sequence, restore of a minimised window, flash when focus is refused.
func TestRaiseSequence(t *testing.T) {
	w := &FakeWindow{Focusable: true, Minimized: true}
	o := Options{Window: func() Window { return w }}
	if Raise(o, true) != Focused {
		t.Fatal("focused")
	}
	if got, want := w.Calls(), []string{"restore", "top", "show", "focus"}; !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	w2 := &FakeWindow{}
	if Raise(Options{Window: func() Window { return w2 }}, false) != OnTop {
		t.Fatal("on top")
	}
	if got, want := w2.Calls(), []string{"show", "focus", "flash"}; !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	Release(Options{Window: func() Window { return w2 }})
	if got := w2.Calls(); got[len(got)-2] != "untop" || got[len(got)-1] != "unflash" {
		t.Fatal(got)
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
	want := []string{"top", "show", "focus", "untop", "unflash"}
	if got := w.Calls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
}
