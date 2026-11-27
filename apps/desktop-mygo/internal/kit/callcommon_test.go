package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

func tokensKeyCapMono() bool { return tokens.KeyCap.Mono }

func TestCallToneColorsAliasThePalette(t *testing.T) {
	for _, dark := range []bool{false, true} {
		env := theme.ForPalette(dark, false)
		p := env.P
		for tone, want := range map[CallTone]ToneColors{
			ToneLive:    {p.CallLive, p.CallLiveSoft, p.CallLiveBorder},
			ToneHeld:    {p.CallHeld, p.CallHeldSoft, p.CallHeldBorder},
			ToneRinging: {p.CallRinging, p.CallRingingSoft, p.CallRingingBorder},
			ToneEnded:   {p.CallEnded, p.CallEndedSoft, p.CallEndedBorder},
			ToneDanger:  {p.Danger, p.DangerSoft, p.DangerBorder},
			ToneNone:    {p.TextSecondary, p.SurfaceMuted, p.Border},
		} {
			if got := CallToneColors(env, tone); got != want {
				t.Errorf("dark=%v tone %d: %+v, want %+v", dark, tone, got, want)
			}
		}
	}
}

func TestCallActionLookTable(t *testing.T) {
	light, dark := theme.ForPalette(false, false), theme.ForPalette(true, false)
	bg, fg, border := CallActionLook(light, State{}, false, ToneNone)
	if bg != tokens.Light.Surface || fg != tokens.Light.Text || border != tokens.Light.Border {
		t.Errorf("rest: %+v %+v %+v", bg, fg, border)
	}
	bg, fg, border = CallActionLook(light, State{}, true, ToneNone)
	if bg != tokens.Light.AccentSoft || fg != tokens.Light.Accent || border != tokens.Light.Accent {
		t.Errorf("on: %+v %+v %+v", bg, fg, border)
	}
	bg, fg, border = CallActionLook(dark, State{}, true, ToneHeld)
	if bg != tokens.Dark.CallHeldSoft || fg != tokens.Dark.CallHeld || border != tokens.Dark.CallHeldBorder {
		t.Errorf("held on: %+v %+v %+v", bg, fg, border)
	}
	bg, fg, _ = CallActionLook(light, State{Hovered: true}, false, ToneNone)
	if bg != tokens.Light.AccentSoft || fg != tokens.Light.Accent {
		t.Errorf("hover: %+v %+v", bg, fg)
	}
	if _, _, b := CallActionLook(light, State{Focus: true}, false, ToneNone); b != tokens.Light.Accent {
		t.Errorf("focus border %+v", b)
	}
	// Not pressed means not toggled: a disabled hover shows nothing.
	if bg, _, _ := CallActionLook(light, State{Disabled: true, Hovered: true}, false, ToneNone); bg != tokens.Light.Surface {
		t.Errorf("disabled hover %+v", bg)
	}
}

func TestActionButtonKeyboardAndFocusRing(t *testing.T) {
	pressed := 0
	tt := stretchView(t, kittest.Options{W: 360, H: 200}, func(c *ui.Context, env theme.Env) {
		if actionButton(c, ActionProps{Label: "Clavier", Icon: IconGrid3x3, Hint: "Ctrl+Maj+K"}, tokens.CallActionHeight, true, false, false).Clicked() {
			pressed++
		}
	})
	kittest.Tab(tt)
	if !tt.Focused("Clavier") {
		t.Fatal("Tab does not reach the action")
	}
	a, _ := tt.Access("Clavier")
	// The 2 DIP outline is full accent, kept 3 DIPs off the box (like the solid call buttons),
	// from the keyboard only: its 50 % ring was under 3:1 on the surface.
	want := tokens.Light.Accent
	if got := kittest.Pixel(tt, a.Bounds.X+a.Bounds.W/2, a.Bounds.Y-4); !kittest.Near(got, want, 12) {
		t.Errorf("focus outline %+v, want about %+v", got, want)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if pressed != 1 {
		t.Errorf("Enter pressed %d times", pressed)
	}
	// A pointer click shows no ring.
	tt2 := stretchView(t, kittest.Options{W: 360, H: 200}, func(c *ui.Context, env theme.Env) {
		actionButton(c, ActionProps{Label: "Clavier", Icon: IconGrid3x3}, tokens.CallActionHeight, true, false, false)
	})
	a2, _ := tt2.Access("Clavier")
	clickRect(tt2, a2.Bounds)
	kittest.Settle(tt2)
	if got := kittest.Pixel(tt2, a2.Bounds.X+a2.Bounds.W/2, a2.Bounds.Y-1.5); !kittest.Near(got, tokens.Light.Surface, 3) {
		t.Errorf("a pointer click drew the keyboard ring: %+v", got)
	}
}

func TestPulseHaloMotionAndReducedMotion(t *testing.T) {
	view := func(c *ui.Context, env theme.Env) { ringingAvatar(c, env, "Alice Martin", tokens.AvatarHuge) }
	tt := stretchView(t, kittest.Options{W: 200, H: 200}, view)
	a := tt.Image()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if string(a.Pix) == string(tt.Image().Pix) {
		t.Error("no pulse with motion")
	}
	rm := stretchView(t, kittest.Options{W: 200, H: 200, ReduceMotion: true}, view)
	rm.Frame()
	b := rm.Image()
	rm.Advance(400 * time.Millisecond)
	rm.Frame()
	if string(b.Pix) != string(rm.Image().Pix) {
		t.Error("the ring moves under reduced motion")
	}
	// The still ring is drawn: a pixel just outside the avatar is the ringing colour.
	rm2 := stretchView(t, kittest.Options{W: 200, H: 200, ReduceMotion: true}, func(c *ui.Context, env theme.Env) {
		ringingAvatar(c, env, "Alice Martin", tokens.AvatarHuge)
	})
	found := false
	for y := 8; y < 18 && !found; y++ {
		got := kittest.Pixel(rm2, 52, float32(y))
		if kittest.Near(got, tokens.Light.CallRinging, 4) {
			found = true
		}
	}
	if !found {
		t.Error("no still ring in the ringing colour above the avatar under reduced motion")
	}
}
