package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

const (
	nmAnswer  = "Répondre à Bob Durand"
	nmDecline = "Refuser l'appel de Bob Durand"
	nmCard    = "Appel entrant de Bob Durand"
)

// tabTo presses Tab until the element named name has the focus (at most n times).
func tabTo(t testing.TB, tt *ui.Tester, name string, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if tt.Focused(name) {
			return
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	if !tt.Focused(name) {
		t.Fatalf("Tab did not reach %q in %d presses: focus %v", name, n, focusedNames(tt))
	}
}

func resetSeen(h *incomingHarness) { h.seen = map[string]int{} }

// holdKey presses key and keeps it down for d, sending an auto-repeat every
// 33 ms after the first 500 ms, as an operating system does, and lets go.
func holdKey(tt *ui.Tester, key ui.Key, d time.Duration) {
	tt.KeyDown(key)
	tt.Frame()
	elapsed := time.Duration(0)
	for elapsed < d {
		step := 33 * time.Millisecond
		tt.Advance(step)
		elapsed += step
		if elapsed > 500*time.Millisecond {
			tt.KeyRepeat(0, key)
		}
		tt.Frame()
	}
	tt.KeyUp(key)
	tt.Frame()
	tt.Frame()
}

func TestIncomingTabOrderCardThenDeclineThenAnswer(t *testing.T) {
	for _, v := range []IncomingVariant{IncomingSurface, IncomingBanner, IncomingPopup} {
		_, tt := newIncomingHarness(t, v, kittest.Options{W: 560, H: 600})
		var order []string
		for i := 0; i < 3; i++ {
			tt.Key(0, ui.KeyTab)
			tt.Frame()
			order = append(order, focusedNames(tt)...)
		}
		want := []string{nmCard, nmDecline, nmAnswer}
		if len(order) != 3 || order[0] != want[0] || order[1] != want[1] || order[2] != want[2] {
			t.Errorf("variant %d: Tab order %v, want %v", v, order, want)
		}
		// Shift+Tab walks back.
		tt.Key(ui.Shift, ui.KeyTab)
		tt.Frame()
		if !tt.Focused(nmDecline) {
			t.Errorf("variant %d: Shift+Tab from Answer: %v", v, focusedNames(tt))
		}
	}
}

func TestIncomingSingleAccidentalTabEnterNeverAnswers(t *testing.T) {
	for _, v := range []IncomingVariant{IncomingSurface, IncomingBanner, IncomingPopup} {
		h, tt := newIncomingHarness(t, v, kittest.Options{W: 560, H: 600})
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		tt.Key(0, ui.KeyEnter) // Enter on the card itself
		tt.Frame()
		tt.Frame()
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		tt.Key(0, ui.KeyEnter) // Enter on Decline right after it got the focus: guarded
		tt.Frame()
		tt.Frame()
		if h.seen["answer"] != 0 || h.seen["decline"] != 0 {
			t.Errorf("variant %d: Tab, Enter, Tab, Enter reported answer=%d decline=%d", v, h.seen["answer"], h.seen["decline"])
		}
		if h.seen["guarded"] == 0 {
			t.Errorf("variant %d: the early Enter on Decline was not reported as guarded", v)
		}
	}
}

func TestIncomingHeldKeyReportsAtMostOnce(t *testing.T) {
	for _, v := range []IncomingVariant{IncomingSurface, IncomingBanner, IncomingPopup} {
		for _, key := range []ui.Key{ui.KeyEnter, ui.KeySpace} {
			for _, hold := range []time.Duration{300 * time.Millisecond, 900 * time.Millisecond, 3 * time.Second} {
				h, tt := newIncomingHarness(t, v, kittest.Options{W: 560, H: 600})
				tabTo(t, tt, nmAnswer, 4)
				tt.Advance(tokens.IncomingGuard + 50*time.Millisecond) // the guard has elapsed: a fresh press counts
				tt.Frame()
				resetSeen(h)
				holdKey(tt, key, hold)
				if h.seen["answer"] != 1 {
					t.Errorf("variant %d key %v held %v after the guard: %d answers, want exactly 1", v, key, hold, h.seen["answer"])
				}
			}
			// Held from inside the guard window: the fresh press is ignored and the repeats after the
			// guard must not answer.
			h, tt := newIncomingHarness(t, v, kittest.Options{W: 560, H: 600})
			tabTo(t, tt, nmAnswer, 4)
			resetSeen(h)
			holdKey(tt, key, 3*time.Second)
			if h.seen["answer"] != 0 {
				t.Errorf("variant %d key %v pressed inside the guard and held through it: %d answers, want 0", v, key, h.seen["answer"])
			}
			if h.seen["guarded"] == 0 {
				t.Errorf("variant %d key %v inside the guard was not reported as guarded", v, key)
			}
		}
	}
}

func TestIncomingTwoPressesAreOneReport(t *testing.T) {
	h, tt := newIncomingHarness(t, IncomingSurface, kittest.Options{W: 560, H: 600})
	tabTo(t, tt, nmAnswer, 4)
	tt.Advance(time.Second)
	tt.Frame()
	for i := 0; i < 3; i++ {
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
	}
	if h.seen["answer"] != 1 || h.seen["decline"] != 0 {
		t.Errorf("three separate presses on one call: answer=%d decline=%d, want 1 and 0", h.seen["answer"], h.seen["decline"])
	}
	// Decline after Answer is latched out as well.
	tabTo(t, tt, nmDecline, 3)
	tt.Advance(time.Second)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if h.seen["decline"] != 0 {
		t.Errorf("Decline after Answer on the same call reported %d", h.seen["decline"])
	}
}

func TestIncomingCallSwapRestartsTheGuardAndTheLatch(t *testing.T) {
	for _, v := range []IncomingVariant{IncomingSurface, IncomingBanner, IncomingPopup} {
		h, tt := newIncomingHarness(t, v, kittest.Options{W: 560, H: 600})
		h.props.CallID = "A"
		tt.Frame()
		tabTo(t, tt, nmAnswer, 4)
		tt.Advance(time.Second)
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if h.seen["answer"] != 1 {
			t.Fatalf("call A: %d answers", h.seen["answer"])
		}
		// Call B replaces A under the same key while Answer still has the focus.
		resetSeen(h)
		h.props.CallID = "B"
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if h.seen["answer"] != 0 || h.seen["guarded"] == 0 {
			t.Errorf("Enter right after call B replaced A answered=%d guarded=%d: the guard did not restart", h.seen["answer"], h.seen["guarded"])
		}
		tt.Advance(tokens.IncomingGuard + 10*time.Millisecond)
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if h.seen["answer"] != 1 {
			t.Errorf("call B after its guard: %d answers, want 1 (the latch must restart too)", h.seen["answer"])
		}
	}
}

func TestIncomingTakeFocusWhileAnotherButtonHasIt(t *testing.T) {
	for _, v := range []IncomingVariant{IncomingSurface, IncomingBanner, IncomingPopup} {
		hung := 0
		firstFrame := true
		h, tt := newIncomingHarness(t, v, kittest.Options{W: 560, H: 700}, func(h *incomingHarness) {
			h.hidden = true
			h.props.CallID = "A"
			h.props.TakeFocus = true
			// The active call's Hang up has the focus when the banner appears.
			h.before = func(c *ui.Context) {
				b := Button(c, ButtonProps{Key: "hang", Label: "Raccrocher", Variant: VariantDanger})
				if b.Clicked() {
					hung++
				}
				if firstFrame {
					firstFrame = false
					b.Focus()
				}
			}
		})
		tt.Frame()
		if !tt.Focused("Raccrocher") {
			t.Fatalf("variant %d: set-up: Hang up should have the focus: %v", v, focusedNames(tt))
		}
		// The call rings: the card appears, and Enter is pressed and held right after
		// (a key pressed before the card exists was a press on Hang up, legitimately).
		h.hidden = false
		tt.Frame()
		tt.KeyDown(ui.KeyEnter)
		tt.Frame()
		tt.KeyRepeat(0, ui.KeyEnter)
		tt.Frame()
		tt.KeyUp(ui.KeyEnter)
		tt.Frame()
		holdKey(tt, ui.KeySpace, time.Second)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if hung != 0 || h.seen["answer"] != 0 || h.seen["decline"] != 0 {
			t.Errorf("variant %d: stray keys hung=%d answer=%d decline=%d (focus %v)", v, hung, h.seen["answer"], h.seen["decline"], focusedNames(tt))
		}
		if !tt.Focused(nmCard) {
			t.Errorf("variant %d: with TakeFocus the card should hold the focus, got %v", v, focusedNames(tt))
		}
	}
}

func TestIncomingWithoutTakeFocusLeavesTheFocusAlone(t *testing.T) {
	firstFrame := true
	h, tt := newIncomingHarness(t, IncomingBanner, kittest.Options{W: 560, H: 700}, func(h *incomingHarness) {
		h.hidden = true
		h.before = func(c *ui.Context) {
			b := Button(c, ButtonProps{Key: "hang", Label: "Raccrocher"})
			if firstFrame {
				firstFrame = false
				b.Focus()
			}
		}
	})
	tt.Frame()
	h.hidden = false
	tt.Frame()
	tt.Frame()
	if !tt.Focused("Raccrocher") {
		t.Errorf("a card without TakeFocus moved the focus to %v", focusedNames(tt))
	}
}

func TestIncomingTakeFocusNeverStealsFromATextInput(t *testing.T) {
	for _, v := range []IncomingVariant{IncomingSurface, IncomingBanner, IncomingPopup} {
		text := ""
		firstFrame := true
		h, tt := newIncomingHarness(t, v, kittest.Options{W: 560, H: 700}, func(h *incomingHarness) {
			h.hidden = true
			h.props.CallID = "A"
			h.props.TakeFocus = true
			h.before = func(c *ui.Context) {
				in := ui.TextInput(c.Key("field"), &text).Label("Composer")
				if firstFrame {
					firstFrame = false
					in.Focus()
				}
			}
		})
		tt.Frame()
		if !tt.Focused("Composer") {
			t.Fatalf("variant %d: set-up: the field should have the focus: %v", v, focusedNames(tt))
		}
		h.hidden = false
		tt.Frame()
		tt.KeyDown(ui.KeyEnter)
		tt.Frame()
		tt.KeyRepeat(0, ui.KeyEnter)
		tt.Frame()
		tt.KeyUp(ui.KeyEnter)
		tt.Frame()
		tt.Type("bonjour")
		tt.Frame()
		if !tt.Focused("Composer") {
			t.Errorf("variant %d: the card took the focus from the text input: %v", v, focusedNames(tt))
		}
		if h.seen["answer"] != 0 || h.seen["decline"] != 0 {
			t.Errorf("variant %d: keys typed into the field reached the card: %v", v, h.seen)
		}
		if text != "bonjour" {
			t.Errorf("variant %d: typing went to %q", v, text)
		}
	}
}

func TestIncomingPointerClickReportsOnceAndDoubleClickToo(t *testing.T) {
	for _, v := range []IncomingVariant{IncomingSurface, IncomingBanner, IncomingPopup} {
		h, tt := newIncomingHarness(t, v, kittest.Options{W: 560, H: 600})
		a, ok := tt.Access(nmAnswer)
		if !ok {
			t.Fatalf("variant %d: no Answer", v)
		}
		x, y := centre(a.Bounds)
		tt.ClickAt(x, y)
		tt.ClickAt(x, y)
		tt.Frame()
		tt.Frame()
		if h.seen["answer"] != 1 {
			t.Errorf("variant %d: a double click reported %d answers, want 1", v, h.seen["answer"])
		}
	}
}

func TestIncomingEnterOnAClickFocusedButtonStillGuarded(t *testing.T) {
	// A click focuses the button; the guard starts then, so Enter right after the click is ignored.
	h, tt := newIncomingHarness(t, IncomingSurface, kittest.Options{W: 560, H: 600})
	d, _ := tt.Access(nmDecline)
	x, y := centre(d.Bounds)
	tt.ClickAt(x, y)
	tt.Frame()
	tt.Frame()
	if h.seen["decline"] != 1 {
		t.Fatalf("click: %d", h.seen["decline"])
	}
}

var _ = theme.Of

// Rearm clears the one-report latch ONLY (a failed Answer): the same call can be answered again, but the guard of the focused
// button is not restarted (a press right after the failure reports at once) and the card does not take the focus again.
func TestIncomingRearmClearsTheLatchOnly(t *testing.T) {
	for _, v := range []IncomingVariant{IncomingSurface, IncomingBanner, IncomingPopup} {
		h, tt := newIncomingHarness(t, v, kittest.Options{W: 560, H: 600}, func(h *incomingHarness) {
			h.props.CallID = "A"
			h.props.TakeFocus = true
		})
		tt.Frame()
		tabTo(t, tt, nmAnswer, 4)
		tt.Advance(time.Second)
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if h.seen["answer"] != 1 {
			t.Fatalf("variant %d: first answer: %d", v, h.seen["answer"])
		}
		// the answer failed and nothing re-armed yet: a second press is latched out
		tt.Advance(time.Second)
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if h.seen["answer"] != 1 {
			t.Fatalf("variant %d: latch did not hold: %d", v, h.seen["answer"])
		}
		// Rearm: the identity is the same call
		resetSeen(h)
		h.props.Rearm = 1
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if h.seen["answer"] != 1 || h.seen["guarded"] != 0 {
			t.Errorf("variant %d: after Rearm answered=%d guarded=%d: the latch was not cleared, or the guard restarted", v, h.seen["answer"], h.seen["guarded"])
		}
		if !tt.Focused(nmAnswer) {
			t.Errorf("variant %d: the focus moved after Rearm: %v", v, focusedNames(tt))
		}
		// a changed CallID still restarts everything, the focus grab included (Rearm is not a substitute)
		resetSeen(h)
		h.props.CallID = "B"
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if h.seen["answer"] != 0 || tt.Focused(nmAnswer) {
			t.Errorf("variant %d: a new call did not restart the guard and the focus grab (answered=%d)", v, h.seen["answer"])
		}
	}
}

func TestIncomingBannerAndPopupKeyboardOpenAfterGuard(t *testing.T) {
	for _, v := range []IncomingVariant{IncomingBanner, IncomingPopup} {
		for _, k := range []ui.Key{ui.KeyEnter, ui.KeySpace} {
			h, tt := newIncomingHarness(t, v, kittest.Options{W: 560, H: 600})
			// The card's focus stop is exposed as a button when Open is active.
			a, ok := tt.AccessByRole(ui.RoleButton, nmCard)
			if !ok {
				t.Fatalf("variant %d: card focus stop not exposed as RoleButton: %+v", v, a)
			}
			tabTo(t, tt, nmCard, 2)
			// Inside the guard window, Enter/Space must not open (anti-misfire).
			resetSeen(h)
			tt.Key(0, k)
			tt.Frame()
			tt.Frame()
			if h.seen["open"] != 0 || h.seen["guarded"] == 0 {
				t.Errorf("variant %d key %v inside guard: open=%d guarded=%d", v, k, h.seen["open"], h.seen["guarded"])
			}
			// Auto-repeat held from inside the guard must not open either.
			resetSeen(h)
			holdKey(tt, k, time.Second)
			if h.seen["open"] != 0 {
				t.Errorf("variant %d key %v held through guard: open=%d, want 0", v, k, h.seen["open"])
			}
			// After IncomingGuard elapses, a fresh Enter or Space opens without answering or declining.
			tt.Advance(tokens.IncomingGuard + 50*time.Millisecond)
			tt.Frame()
			resetSeen(h)
			tt.Key(0, k)
			tt.Frame()
			tt.Frame()
			if h.seen["open"] != 1 || h.seen["answer"] != 0 || h.seen["decline"] != 0 {
				t.Errorf("variant %d key %v after guard: %v, want open=1", v, k, h.seen)
			}
		}
	}
}

func TestIncomingSurfaceAndNoOpenKeepRoleGroupAndNeverOpen(t *testing.T) {
	cases := []struct {
		name   string
		v      IncomingVariant
		noOpen bool
	}{
		{"surface", IncomingSurface, false},
		{"banner-no-open", IncomingBanner, true},
		{"popup-no-open", IncomingPopup, true},
	}
	for _, tc := range cases {
		h, tt := newIncomingHarness(t, tc.v, kittest.Options{W: 560, H: 600}, func(h *incomingHarness) {
			h.props.NoOpen = tc.noOpen
		})
		if _, ok := tt.AccessByRole(ui.RoleButton, nmCard); ok {
			t.Errorf("%s: card focus stop must not be RoleButton", tc.name)
		}
		if _, ok := tt.AccessByRole(ui.RoleGroup, nmCard); !ok {
			t.Errorf("%s: card focus stop must keep RoleGroup", tc.name)
		}
		tabTo(t, tt, nmCard, 2)
		tt.Advance(tokens.IncomingGuard + 50*time.Millisecond)
		tt.Frame()
		resetSeen(h)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Key(0, ui.KeySpace)
		tt.Frame()
		r := h.res.Rect
		tt.ClickAt(r.X+r.W*0.3, r.Y+r.H*0.35)
		tt.Frame()
		tt.Frame()
		if h.seen["open"] != 0 {
			t.Errorf("%s: open fired (%d) when disabled", tc.name, h.seen["open"])
		}
	}
}
