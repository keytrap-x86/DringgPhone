package calls_test

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

func pollers(h *uitest.Harness) int { return h.Calls.VoicePollers() }

func within(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(2 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out: %s", what)
}

// connected is a harness with one connected call, the Calls destination on screen.
func connected(t *testing.T, w int) (*uitest.Harness, domain.AccountID) {
	t.Helper()
	h, a := newH(t, "en", w)
	h.Fake.Connect(20, a, uitest.Bob, domain.DirectionIncoming)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	return h, a
}

// The poller exists exactly while the call's card shows flowing media and the style is not Off; it reads the engine from its own
// goroutine, never from the UI goroutine's frames (the harness guard would fail the frame), and it ends with the card.
func TestVoicePollerFollowsTheCard(t *testing.T) {
	for _, w := range []int{480, 1040} { // the compact surface and the wide card
		h, a := connected(t, w)
		if n := pollers(h); n != 1 {
			t.Fatalf("w=%d: %d pollers for a connected call, want 1", w, n)
		}
		h.Fake.Rig.Engine.SetAudioLevel(0.5, 0)
		within(t, "the poller to read the engine", func() bool { return h.Fake.Rig.Engine.AudioLevelReads() > 2 })

		// hold: no media flows
		h.Fake.Media(20, domain.MediaLocalHold)
		h.Settle()
		if n := pollers(h); n != 0 {
			t.Errorf("w=%d: %d pollers for a held call", w, n)
		}
		h.Fake.Media(20, domain.MediaActive)
		h.Settle()
		if n := pollers(h); n != 1 {
			t.Errorf("w=%d: %d pollers after resume", w, n)
		}

		// the style is live: Off stops it, a style starts it again, no restart
		h.Fake.SetVoiceViz(present.VoiceVisualizerOff)
		h.Settle()
		if n := pollers(h); n != 0 {
			t.Errorf("w=%d: %d pollers with the visualizer off", w, n)
		}
		reads := h.Fake.Rig.Engine.AudioLevelReads()
		time.Sleep(120 * time.Millisecond)
		if got := h.Fake.Rig.Engine.AudioLevelReads(); got != reads {
			t.Errorf("w=%d: the engine was still read %d times with the visualizer off", w, got-reads)
		}
		h.Fake.SetVoiceViz(present.VoiceVisualizerRipples)
		h.Settle()
		if n := pollers(h); n != 1 {
			t.Errorf("w=%d: %d pollers after choosing ripples", w, n)
		}

		// the in-call keypad replaces the card (no avatar): the poller goes, and returns with the card
		h.Calls.ToggleKeypad(20)
		h.Settle()
		if n := pollers(h); n != 0 {
			t.Errorf("w=%d: %d pollers while the keypad replaces the card", w, n)
		}
		h.Calls.ToggleKeypad(20)
		h.Settle()
		if n := pollers(h); n != 1 {
			t.Errorf("w=%d: %d pollers after the keypad closed", w, n)
		}

		// leaving the destination and coming back
		h.Win.Go(shell.DestDial)
		h.Settle()
		if n := pollers(h); n != 0 {
			t.Errorf("w=%d: %d pollers on another destination", w, n)
		}
		h.Win.Go(shell.DestCalls)
		h.Settle()
		if n := pollers(h); n != 1 {
			t.Errorf("w=%d: %d pollers back on Calls", w, n)
		}

		// the window closes to the tray (Hidden): nothing keeps polling
		h.Calls.Hidden()
		if n := pollers(h); n != 0 {
			t.Errorf("w=%d: %d pollers after Hidden", w, n)
		}
		h.Settle()
		if n := pollers(h); n != 1 {
			t.Errorf("w=%d: the next window did not get its poller back (%d)", w, n)
		}

		// the call ends
		h.Fake.End(20, a, uitest.Bob, domain.DirectionIncoming, 200, "OK")
		h.Settle()
		if n := pollers(h); n != 0 {
			t.Errorf("w=%d: %d pollers for an ended call", w, n)
		}
	}
}

// A ringing call has no flowing media: no poller (the ringing halo is another thing and stays).
func TestVoiceNoPollerWhileRinging(t *testing.T) {
	h, a := newH(t, "en", 480)
	h.Fake.Outgoing(21, a, uitest.Bob, domain.CallRinging)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	if n := pollers(h); n != 0 {
		t.Errorf("%d pollers for a ringing call", n)
	}
	h.Fake.Incoming(22, a, uitest.Alice)
	h.Settle()
	if n := pollers(h); n != 0 {
		t.Errorf("%d pollers for an incoming call", n)
	}
}

// Every goroutine a poller started ends: after many start/stop cycles nothing is left running.
func TestVoicePollersDoNotLeak(t *testing.T) {
	h, a := connected(t, 480)
	runtime.GC()
	time.Sleep(50 * time.Millisecond)
	base := runtime.NumGoroutine()
	for i := 0; i < 20; i++ {
		h.Fake.SetVoiceViz(present.VoiceVisualizerOff)
		h.Settle()
		h.Fake.SetVoiceViz(present.VoiceVisualizerBlob)
		h.Settle()
	}
	h.Fake.End(20, a, uitest.Bob, domain.DirectionIncoming, 200, "OK")
	h.Settle()
	within(t, "the pollers' goroutines to end", func() bool { return runtime.NumGoroutine() <= base-1 })
}

// shot is the window of a connected call with the remote speaking loudly, the visualizer in the given style, after the clock moved
// (the painter smooths by time): the image, the name's box and how many times the engine was read.
func shot(t *testing.T, w, hgt int, style present.VoiceVisualizer) (*uitest.Harness, ui.Rect) {
	t.Helper()
	h := uitest.New(t, uitest.Options{Lang: "en", W: w, H: hgt})
	a := uitest.Office(h)
	h.Fake.SetVoiceViz(style)
	h.Fake.Connect(20, a, uitest.Bob, domain.DirectionIncoming)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	h.Fake.Rig.Engine.SetAudioLevel(0.9, 0)
	if style != present.VoiceVisualizerOff {
		within(t, "the poller to read the loud level", func() bool { return h.Fake.Rig.Engine.AudioLevelReads() > 3 })
	}
	for i := 0; i < 6; i++ { // 6 x 100 ms: the attack reaches its target; the poller's value arrives in the painter's next paint
		h.TT.Advance(100 * time.Millisecond)
		h.TT.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	var name ui.Rect
	for _, a := range h.TT.AccessAll() {
		if a.Role == ui.RoleHeading && strings.Contains(a.Name, "Bob Durand") {
			name = a.Bounds
		}
	}
	if name.W == 0 {
		t.Fatalf("no heading with the name: %v", h.TT.Texts())
	}
	return h, name
}

// The wiring from the destination to the painter, in the three places the avatar shows: the 72 DIP card, the compact surface at
// 48 DIP and at 32 DIP. With the remote speaking loudly each draws something around the avatar that Off does not, the layout (the
// name's box) is identical, and nothing is painted on the name.
func TestVoiceVisualizerShowsInTheCardAndTheCompactSurface(t *testing.T) {
	for _, c := range []struct {
		name    string
		w, h    int
		avatar  float32
		compact bool
	}{{"card 72", 480, 900, 72, false}, {"compact 48", 360, 568, 48, true}, {"compact 32", 360, 400, 32, true}} {
		t.Run(c.name, func(t *testing.T) {
			off, nameOff := shot(t, c.w, c.h, present.VoiceVisualizerOff)
			ioff := kittest.ImageOf(off.TT)
			for _, style := range []present.VoiceVisualizer{present.VoiceVisualizerBlob, present.VoiceVisualizerRipples, present.VoiceVisualizerHalo} {
				on, nameOn := shot(t, c.w, c.h, style)
				if got := on.Calls.CompactPinnedBarBounds().W > 0; got != c.compact {
					t.Fatalf("%v: the compact surface (pinned bar) is %v, this case expects %v: the avatar of another path was tested", style, got, c.compact)
				}
				if nameOn != nameOff {
					t.Errorf("%v: the layout moved: name %v, off %v", style, nameOn, nameOff)
				}
				ion := kittest.ImageOf(on.TT)
				changed := 0
				for y := 0; y < c.h; y++ {
					for x := 0; x < c.w; x++ {
						if kittest.Near(kittest.PixelAt(ioff, float32(x), float32(y)), kittest.PixelAt(ion, float32(x), float32(y)), 1) {
							continue
						}
						changed++
						if float32(x) >= nameOn.X && float32(x) <= nameOn.X+nameOn.W && float32(y) >= nameOn.Y && float32(y) <= nameOn.Y+nameOn.H {
							t.Fatalf("%v: painted on the name at (%d,%d)", style, x, y)
						}
					}
				}
				// ripples draw thin rings: fewer pixels than the filled shapes
				if changed < 60 {
					t.Errorf("%v: the visualizer drew only %d pixels around the avatar of a loud remote", style, changed)
				}
			}
		})
	}
}
