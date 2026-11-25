package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

type incomingHarness struct {
	props IncomingCallProps
	res   IncomingCallResult
	seen  map[string]int
}

func newIncomingHarness(t *testing.T, v IncomingVariant, o kittest.Options) (*incomingHarness, *ui.Tester) {
	h := &incomingHarness{seen: map[string]int{}, props: IncomingCallProps{
		Variant: v, Label: "Appel entrant", Name: "Bob Durand", Address: "+33 4 56 78 90 12", Account: "sur Maison", AppName: "DringgPhone",
		AccessLabel: "Appel entrant de Bob Durand", AnswerLabel: "Répondre", DeclineLabel: "Refuser",
		AnswerAccess: "Répondre à Bob Durand", DeclineAccess: "Refuser l'appel de Bob Durand", AnswerHint: "Ctrl+Entrée", DeclineHint: "Ctrl+D"}}
	tt := stretchView(t, o, func(c *ui.Context, env theme.Env) {
		// A text-free control before the card, as the app has: the card must not steal the focus.
		h.res = IncomingCallCard(c, h.props)
		for n, on := range map[string]bool{"answer": h.res.Answer, "decline": h.res.Decline, "guarded": h.res.Guarded, "open": h.res.Open} {
			if on {
				h.seen[n]++
			}
		}
	})
	return h, tt
}

func TestIncomingNothingIsFocusedAndStrayKeysDoNothing(t *testing.T) {
	for _, v := range []IncomingVariant{IncomingSurface, IncomingBanner, IncomingPopup} {
		h, tt := newIncomingHarness(t, v, kittest.Options{W: 560, H: 500})
		for _, a := range tt.AccessAll() {
			if a.Focused {
				t.Errorf("variant %d: %q has the focus when the card appears", v, a.Name)
			}
		}
		// Enter and Space straight after the card appears, as a stray key from typing.
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Key(0, ui.KeySpace)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if h.seen["answer"] != 0 || h.seen["decline"] != 0 {
			t.Errorf("variant %d: a stray key answered=%d declined=%d", v, h.seen["answer"], h.seen["decline"])
		}
	}
}

func TestIncomingTabReachesAnswerThenDeclineAndGuardsTheKeyboard(t *testing.T) {
	h, tt := newIncomingHarness(t, IncomingSurface, kittest.Options{W: 560, H: 600})
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !tt.Focused("Répondre à Bob Durand") {
		t.Fatalf("first Tab did not reach Answer: %+v", focusedNames(tt))
	}
	// Enter right after the focus arrived is ignored: the 600 ms guard.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if h.seen["answer"] != 0 || h.seen["guarded"] == 0 {
		t.Errorf("guard: answer=%d guarded=%d", h.seen["answer"], h.seen["guarded"])
	}
	tt.Advance(tokens.IncomingGuard - 50*time.Millisecond)
	tt.Frame()
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	tt.Frame()
	if h.seen["answer"] != 0 {
		t.Errorf("space inside the guard answered")
	}
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if h.seen["answer"] != 1 {
		t.Errorf("Enter after the guard: answered=%d", h.seen["answer"])
	}
	// The second Tab reaches Decline.
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !tt.Focused("Refuser l'appel de Bob Durand") {
		t.Errorf("second Tab: %+v", focusedNames(tt))
	}
	tt.Advance(tokens.IncomingGuard + time.Millisecond)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if h.seen["decline"] != 1 {
		t.Errorf("decline: %d", h.seen["decline"])
	}
}

func focusedNames(tt *ui.Tester) []string {
	var out []string
	for _, a := range tt.AccessAll() {
		if a.Focused {
			out = append(out, a.Name)
		}
	}
	return out
}

func TestIncomingPointerIsNeverGuarded(t *testing.T) {
	h, tt := newIncomingHarness(t, IncomingSurface, kittest.Options{W: 560, H: 600})
	a, ok := tt.Access("Répondre à Bob Durand")
	if !ok {
		t.Fatal("no Answer button")
	}
	clickRect(tt, a.Bounds)
	if h.seen["answer"] != 1 {
		t.Errorf("a click right after the card appeared: answered=%d", h.seen["answer"])
	}
	d, _ := tt.Access("Refuser l'appel de Bob Durand")
	clickRect(tt, d.Bounds)
	if h.seen["decline"] != 1 {
		t.Errorf("click decline: %d", h.seen["decline"])
	}
}

func TestIncomingGuardActive(t *testing.T) {
	now := time.Now()
	if IncomingGuardActive(now, time.Time{}) {
		t.Error("no focus time must not guard")
	}
	if !IncomingGuardActive(now.Add(599*time.Millisecond), now) || IncomingGuardActive(now.Add(600*time.Millisecond), now) {
		t.Error("the guard is 600 ms")
	}
}

func TestIncomingVariantsHaveTheirSizes(t *testing.T) {
	h, _ := newIncomingHarness(t, IncomingBanner, kittest.Options{W: 560, H: 300})
	if h.res.Rect.H != tokens.IncomingBannerHeight {
		t.Errorf("banner height %v, want 80", h.res.Rect.H)
	}
	h, _ = newIncomingHarness(t, IncomingPopup, kittest.Options{W: 380, H: 148})
	if h.res.Rect.H != tokens.IncomingPopupHeight || h.res.Rect.W > tokens.IncomingPopupWidth {
		t.Errorf("popup %+v, want 380 x 148", h.res.Rect)
	}
	h, _ = newIncomingHarness(t, IncomingSurface, kittest.Options{W: 360, H: 600})
	if h.res.Rect.W > 360 || h.res.Rect.H < 280 {
		t.Errorf("surface %+v", h.res.Rect)
	}
}

func TestIncomingButtonsAreAlertWithNamedButtons(t *testing.T) {
	_, tt := newIncomingHarness(t, IncomingSurface, kittest.Options{W: 480, H: 600})
	if _, ok := tt.AccessByRole(ui.RoleAlert, "Appel entrant de Bob Durand"); !ok {
		t.Error("the card is not an alert named by the announcement")
	}
	for _, name := range []string{"Répondre à Bob Durand", "Refuser l'appel de Bob Durand"} {
		a, ok := tt.Access(name)
		if !ok || a.Role != ui.RoleButton {
			t.Errorf("%q: ok=%v role=%v", name, ok, a.Role)
		}
	}
	// Decline is on the left, Answer on the right, though Answer comes first for Tab.
	a, _ := tt.Access("Répondre à Bob Durand")
	d, _ := tt.Access("Refuser l'appel de Bob Durand")
	if !(d.Bounds.X < a.Bounds.X) {
		t.Errorf("Decline %+v must be left of Answer %+v", d.Bounds, a.Bounds)
	}
	if a.Bounds.H != tokens.ControlHeightLg || d.Bounds.H != tokens.ControlHeightLg {
		t.Errorf("surface buttons %v and %v high, want 56", a.Bounds.H, d.Bounds.H)
	}
	// The shortcut hints are shown under the buttons.
	if !tt.HasText("Ctrl+Entrée") || !tt.HasText("Ctrl+D") {
		t.Error("shortcut hints missing under the buttons")
	}
}

func TestIncomingButtonColoursAndReducedMotionRing(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		h, tt := newIncomingHarness(t, IncomingSurface, kittest.Options{W: 480, H: 600, Dark: dark, ReduceMotion: true})
		kittest.Settle(tt)
		a, _ := tt.Access("Répondre à Bob Durand")
		d, _ := tt.Access("Refuser l'appel de Bob Durand")
		if got := kittest.Pixel(tt, a.Bounds.X+3, a.Bounds.Y+a.Bounds.H/2); !kittest.Near(got, pal.SuccessSolid, 3) {
			t.Errorf("dark=%v: answer fill %+v, want %+v", dark, got, pal.SuccessSolid)
		}
		if got := kittest.Pixel(tt, d.Bounds.X+3, d.Bounds.Y+d.Bounds.H/2); !kittest.Near(got, pal.DangerSolid, 3) {
			t.Errorf("dark=%v: decline fill %+v, want %+v", dark, got, pal.DangerSolid)
		}
		// Reduced motion: a still ring around the avatar, nothing animates.
		before := tt.Image()
		tt.Advance(700 * time.Millisecond)
		tt.Frame()
		after := tt.Image()
		if string(before.Pix) != string(after.Pix) {
			t.Errorf("dark=%v: the ring moves under reduced motion", dark)
		}
		_ = h
	}
}

func TestIncomingRingPulsesWithMotion(t *testing.T) {
	_, tt := newIncomingHarness(t, IncomingSurface, kittest.Options{W: 480, H: 600})
	tt.Frame()
	a := tt.Image()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	b := tt.Image()
	if string(a.Pix) == string(b.Pix) {
		t.Error("the ring pulse does not animate with motion allowed")
	}
}
