package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// NoHangUp draws the card without its own Hang up: no button, a shorter card, nothing reported.
func TestCallCardNoHangUpHasNoButton(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var with, without CallCardResult
		draw := func(no bool, out *CallCardResult) *ui.Tester {
			return stretchView(t, kittest.Options{W: 480, H: 700, Dark: dark}, func(c *ui.Context, env theme.Env) {
				*out = CallCard(c, CallCardProps{Name: "Carl", Address: "sip:carl@example.org", Status: liveStatus, Duration: "02:14",
					Mute: ActionProps{Label: "Muet", Icon: IconMic}, HangUp: ActionProps{Label: "Raccrocher"}, NoHangUp: no, Width: 480, CallID: "A"})
			})
		}
		tw := draw(false, &with)
		tn := draw(true, &without)
		kittest.Settle(tw)
		kittest.Settle(tn)
		if _, ok := tw.Access("Raccrocher"); !ok {
			t.Fatal("the default card lost its Hang up")
		}
		if _, ok := tn.Access("Raccrocher"); ok {
			t.Error("NoHangUp still draws a Hang up button")
		}
		if without.Rect.H >= with.Rect.H-tokens.ControlHeightLg+1 {
			t.Errorf("dark=%v: the card without Hang up is %.1f high, the one with is %.1f: it should be shorter by the 56 DIP button", dark, without.Rect.H, with.Rect.H)
		}
		kittest.AssertAllNamed(t, tn)
	}
}

// Rule 11 on the standalone control, in one place: claims Enter and Space, ignores auto-repeat, 600 ms from the focus, once
// per CallID, Rearm re-arms, a new CallID starts afresh. (The whole battery also runs on it through protectedCases.)
func TestHangUpButtonFollowsRule11(t *testing.T) {
	cs := ctlCase{name: "standalone", btn: "Raccrocher", draw: func(c *ui.Context, h *ctlHarness) {
		res := HangUpButton(c, HangUpProps{Label: "Raccrocher", CallID: h.id, Rearm: h.rearm})
		h.report(res.HangUp, res.Guarded)
	}}
	h, tt := newCtlHarness(t, cs)
	tabToExact(t, tt, "Raccrocher", 12)
	// a key inside the guard window is dropped
	h.reset()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(h.fired) != 0 || h.guarded == 0 {
		t.Fatalf("Enter inside the guard: reports=%d guarded=%d", len(h.fired), h.guarded)
	}
	tt.Advance(tokens.IncomingGuard + 50*time.Millisecond)
	tt.Frame()
	h.reset()
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if len(h.fired) != 1 {
		t.Fatalf("Space after the guard: %d reports, want 1", len(h.fired))
	}
	// once per call: a second press reports nothing
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(h.fired) != 1 {
		t.Errorf("a second press reported again (%d)", len(h.fired))
	}
	// Rearm re-arms
	h.rearm++
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(h.fired) != 2 {
		t.Errorf("after Rearm the button reported %d times, want 2", len(h.fired))
	}
	// a pointer press is never guarded, but is latched: a new CallID has a fresh latch and a fresh guard
	h.id = "B"
	tt.Frame()
	h.reset()
	tt.Key(0, ui.KeyEnter) // the guard restarted with the new call? the focus is still on the button: the clock restarted
	tt.Frame()
	if len(h.fired) != 0 {
		t.Errorf("a new CallID did not restart the guard: %d reports", len(h.fired))
	}
	if err := tt.Click("Raccrocher"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(h.fired) != 1 {
		t.Errorf("a click on a new call reported %d times, want 1", len(h.fired))
	}
}
