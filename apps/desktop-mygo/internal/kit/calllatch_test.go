package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// latchView draws the call card (with its own Hang up), or, when short, the card without it and a standalone HangUpButton, as a
// screen does when the window gets short. latch nil keeps each control's own latch (the behaviour before CallLatch).
type latchView struct {
	short, hide bool
	id          any
	rearm       uint64
	latch       *CallLatch
	reports     int
}

func (v *latchView) draw(c *ui.Context, env theme.Env) {
	res := CallCard(c, CallCardProps{Name: "Carl", Status: liveStatus, Mute: ActionProps{Label: "Muet", Icon: IconMic}, HangUp: ActionProps{Label: "Raccrocher"},
		NoHangUp: v.short, Width: 480, CallID: v.id, Rearm: v.rearm, Latch: v.latch})
	if res.HangUp {
		v.reports++
	}
	if v.short && !v.hide {
		if HangUpButton(c, HangUpProps{Label: "Raccrocher", CallID: v.id, Rearm: v.rearm, Latch: v.latch}).HangUp {
			v.reports++
		}
	}
}

func newLatchView(t *testing.T, latch *CallLatch) (*latchView, *ui.Tester) {
	v := &latchView{id: "A", latch: latch}
	return v, stretchView(t, kittest.Options{W: 520, H: 700, ReduceMotion: true}, v.draw)
}

// Reviewer scenario (a): the card reports Hang up, the layout flips to NoHangUp + the standalone button with the same CallID, a
// click there must NOT report again. And the reverse flip. Without a shared latch it does (what the screens had).
func TestCallLatchSwapBetweenCardAndStandalone(t *testing.T) {
	for _, shared := range []bool{false, true} {
		for _, startShort := range []bool{false, true} {
			var l *CallLatch
			if shared {
				l = &CallLatch{}
			}
			v, tt := newLatchView(t, l)
			v.short = startShort
			tt.Frame()
			if err := tt.Click("Raccrocher"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if v.reports != 1 {
				t.Fatalf("shared=%v startShort=%v: first click reported %d", shared, startShort, v.reports)
			}
			v.short = !startShort // the layout flips
			tt.Frame()
			tt.Frame()
			if err := tt.Click("Raccrocher"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			want := 2 // today's behaviour without a latch
			if shared {
				want = 1
			}
			if v.reports != want {
				t.Errorf("shared=%v startShort=%v: %d reports after the swap, want %d", shared, startShort, v.reports, want)
			}
		}
	}
}

// Reviewer scenario (b): the standalone button hidden for a frame (a resize across a threshold) and shown again.
func TestCallLatchSurvivesAHiddenFrame(t *testing.T) {
	for _, shared := range []bool{false, true} {
		var l *CallLatch
		if shared {
			l = &CallLatch{}
		}
		v, tt := newLatchView(t, l)
		v.short = true
		tt.Frame()
		tt.Click("Raccrocher")
		tt.Frame()
		v.hide = true
		tt.Frame()
		tt.Frame()
		v.hide = false
		tt.Frame()
		tt.Frame()
		tt.Click("Raccrocher")
		tt.Frame()
		want := 2
		if shared {
			want = 1
		}
		if v.reports != want {
			t.Errorf("shared=%v: %d reports after the remount, want %d", shared, v.reports, want)
		}
	}
}

// Rearm re-enables the group once, whichever control the next press is on; another CallID is independent.
func TestCallLatchRearmAndIndependentCalls(t *testing.T) {
	l := &CallLatch{}
	v, tt := newLatchView(t, l)
	v.short = true
	tt.Frame()
	click := func() { tt.Click("Raccrocher"); tt.Frame() }
	click()
	click()
	if v.reports != 1 {
		t.Fatalf("%d reports for two clicks", v.reports)
	}
	v.rearm++ // the hang up failed
	tt.Frame()
	click()
	if v.reports != 2 {
		t.Errorf("Rearm did not re-enable: %d reports", v.reports)
	}
	click()
	if v.reports != 2 {
		t.Errorf("Rearm re-enabled more than once: %d reports", v.reports)
	}
	// the card swapped back in with the same rearm counter does not report either
	v.short = false
	tt.Frame()
	click()
	if v.reports != 2 {
		t.Errorf("the card reported after the swap: %d", v.reports)
	}
	// a different call has its own entry
	v.id, v.rearm = "B", 0
	tt.Frame()
	click()
	if v.reports != 3 {
		t.Errorf("call B did not report once: %d", v.reports)
	}
	// both calls are still latched
	v.id = "A"
	v.rearm = 1
	tt.Frame()
	click()
	if v.reports != 3 {
		t.Errorf("call A reported again after B: %d", v.reports)
	}
}

// Retain drops the entries of calls no longer presented, and a call id that comes back is a fresh call.
func TestCallLatchRetainEvicts(t *testing.T) {
	l := &CallLatch{}
	if !l.take("A", 1, 0) || l.take("A", 1, 0) {
		t.Fatal("take must claim once")
	}
	l.take("B", 1, 0)
	l.Retain("B")
	if l.Len() != 1 {
		t.Errorf("Len %d after Retain(B), want 1", l.Len())
	}
	if !l.take("A", 1, 0) {
		t.Error("an evicted call must be claimable again")
	}
	if l.take("B", 1, 0) {
		t.Error("a retained call lost its latch")
	}
	// independent groups of one call
	if !l.take("B", 0, 0) || !l.take("B", 2, 0) {
		t.Error("groups of one call are independent")
	}
	var nilLatch *CallLatch
	nilLatch.Retain("x") // must not panic
	// the cap bounds a screen that never calls Retain
	big := &CallLatch{}
	for i := 0; i < 3*callLatchCap; i++ {
		big.take(i, 1, 0)
	}
	if big.Len() > callLatchCap {
		t.Errorf("Len %d beyond the cap", big.Len())
	}
}

// The latch is shared between the incoming banner and the card that replaces it (and between Answer and Decline).
func TestCallLatchSharedBetweenIncomingBannerAndCard(t *testing.T) {
	for _, shared := range []bool{false, true} {
		var l *CallLatch
		if shared {
			l = &CallLatch{}
		}
		variant := IncomingBanner
		var answers, declines int
		tt := stretchView(t, kittest.Options{W: 560, H: 700, ReduceMotion: true}, func(c *ui.Context, env theme.Env) {
			r := IncomingCallCard(c, IncomingCallProps{Variant: variant, Key: int(variant), CallID: "X", Label: "Appel entrant", Name: "Bob", Address: "602", Account: "sur Bureau",
				AnswerLabel: "Répondre", DeclineLabel: "Refuser", AnswerAccess: "Répondre à Bob", DeclineAccess: "Refuser Bob", Latch: l})
			if r.Answer {
				answers++
			}
			if r.Decline {
				declines++
			}
		})
		tt.Frame()
		if err := tt.Click("Répondre à Bob"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		variant = IncomingSurface // the hosted card takes over
		tt.Frame()
		tt.Frame()
		tt.Click("Répondre à Bob")
		tt.Frame()
		tt.Click("Refuser Bob")
		tt.Frame()
		wantA, wantD := 2, 0 // no shared latch: the card that takes over is another element with a fresh latch (Answer then Decline: one group)
		if shared {
			wantA, wantD = 1, 0
		}
		if answers != wantA || declines != wantD {
			t.Errorf("shared=%v: answers=%d declines=%d, want %d and %d", shared, answers, declines, wantA, wantD)
		}
	}
}

// The latch is also honoured by CallBar and CallControlRow, which draw the same Hang up.
func TestCallLatchSharedByCallBarAndControlRow(t *testing.T) {
	l := &CallLatch{}
	var n int
	bar := true
	tt := stretchView(t, kittest.Options{W: 520, H: 400, ReduceMotion: true}, func(c *ui.Context, env theme.Env) {
		if bar {
			if CallBar(c, CallBarProps{Name: "Carl", Status: liveStatus, MuteLabel: "Muet", HangUpLabel: "Raccrocher", CallID: "A", Width: 480, Latch: l}).HangUp {
				n++
			}
			return
		}
		if CallControlRow(c, CallControlRowProps{Mute: ActionProps{Label: "Muet", Icon: IconMic}, HangUp: ActionProps{Label: "Raccrocher"}, CallID: "A", Latch: l}).HangUp {
			n++
		}
	})
	tt.Frame()
	tt.Click("Raccrocher")
	tt.Frame()
	bar = false
	tt.Frame()
	tt.Click("Raccrocher")
	tt.Frame()
	if n != 1 {
		t.Errorf("%d reports across CallBar and CallControlRow, want 1", n)
	}
}

// A control that appears under a held key (the layout flips while Enter is down on another button) must not fire: the 600 ms
// guard starts at the focus of the control, and a remount never shortens it.
func TestCallLatchHeldKeyAcrossSwapDoesNotFire(t *testing.T) {
	l := &CallLatch{}
	v, tt := newLatchView(t, l)
	tabToExact(t, tt, "Muet", 14)
	tt.KeyDown(ui.KeyEnter)
	v.short = true
	tt.Frame()
	tt.Advance(33 * time.Millisecond)
	tt.KeyRepeat(0, ui.KeyEnter)
	tt.Frame()
	tt.KeyUp(ui.KeyEnter)
	tt.Frame()
	if v.reports != 0 {
		t.Errorf("a held key fired the Hang up that appeared under it: %d", v.reports)
	}
	// and a key press right after the remount, inside the guard window of the new control, is dropped
	tabToExact(t, tt, "Raccrocher", 14)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if v.reports != 0 {
		t.Errorf("a key inside the guard window of the remounted control fired: %d", v.reports)
	}
	tt.Advance(tokens.IncomingGuard + 50*time.Millisecond)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if v.reports != 1 {
		t.Errorf("after the guard the control must report once: %d", v.reports)
	}
}
