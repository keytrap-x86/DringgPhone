package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// Pressed (a toggle button) has a real look when it is on: ButtonLook with State.On.
func TestToggleOnLookTable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		env := theme.ForPalette(dark, false)
		p := env.P
		a := tokens.ToggleOnAlpha(dark)
		for _, v := range []ButtonVariant{VariantOutline, VariantSecondary, VariantGhost} {
			off := ButtonLook(env, v, State{})
			on := ButtonLook(env, v, State{On: true})
			if on.Background == off.Background || on.Foreground != p.Accent || on.Border != p.Accent || on.BorderWidth != tokens.BorderWidth {
				t.Errorf("dark=%v variant %d: on %+v vs off %+v", dark, v, on, off)
			}
			base := p.Surface
			if v == VariantSecondary && !dark {
				base = p.SurfaceMuted
			}
			if on.Background != p.Accent.Alpha(a).Over(base) {
				t.Errorf("dark=%v variant %d: on fill %+v", dark, v, on.Background)
			}
			// Hovering an on toggle strengthens the tint a little.
			hov := ButtonLook(env, v, State{On: true, Hovered: true})
			if hov.Background == on.Background {
				t.Errorf("dark=%v variant %d: hover over an on toggle shows nothing", dark, v)
			}
		}
		for _, v := range []ButtonVariant{VariantDefault, VariantDestructive, VariantSuccess, VariantDanger} {
			off := ButtonLook(env, v, State{})
			on := ButtonLook(env, v, State{On: true})
			if on.Background == off.Background || on.Background.A != 255 && v != VariantDefault {
				t.Errorf("dark=%v solid variant %d: on %+v vs off %+v", dark, v, on.Background, off.Background)
			}
			if on.Foreground != off.Foreground {
				t.Errorf("dark=%v solid variant %d: the text color must not change", dark, v)
			}
		}
		// Focus is independent of on.
		if got := ButtonLook(env, VariantOutline, State{On: true, Focus: true}).Border; got != p.Focus {
			t.Errorf("focus border %+v", got)
		}
	}
}

func TestToggleButtonShowsOnInPixelsAndAccessInfo(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		for _, on := range []bool{false, true} {
			pressed := on
			var bounds ui.Rect
			tt := kittest.New(t, func(c *ui.Context) {
				env := theme.Of(c)
				c.SetTheme(theme.Build(env.Dark, c.Preferences()))
				ui.Column(c).Fill().Padding(24).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
					bounds = Button(c, ButtonProps{Label: "Muet", Icon: IconMicOff, Variant: VariantOutline, Pressed: &pressed}).Bounds()
				})
			}, kittest.Options{Dark: dark, ReduceMotion: true})
			kittest.Settle(tt)
			a, ok := tt.AccessByRole(ui.RoleToggleButton, "Muet")
			if !ok || a.Checked != on {
				t.Fatalf("dark=%v on=%v: access %+v %v", dark, on, a, ok)
			}
			x, y := pad(bounds)
			got := kittest.Pixel(tt, x+2, y)
			want := pal.Surface
			if dark {
				want = pal.SurfaceRaised
			}
			if on {
				want = pal.Accent.Alpha(tokens.ToggleOnAlpha(dark)).Over(pal.Surface)
			}
			if !kittest.Near(got, want, 4) {
				t.Errorf("dark=%v on=%v: fill %+v, want %+v", dark, on, got, want)
			}
			// The border is the accent when on (not colour alone: fill, border and the aria state).
			edge := kittest.Pixel(tt, bounds.X+bounds.W/2, bounds.Y+0.5)
			if on != kittest.Near(edge, pal.Accent, 30) {
				t.Errorf("dark=%v on=%v: edge %+v", dark, on, edge)
			}
		}
	}
}

// VariantDestructive (delete confirmations) and VariantDanger (call actions) both keep
// full DangerSolid strength in light and dark so fill-vs-surface stays >= 3:1 (WCAG 1.4.11).
func TestDestructiveAndDangerKeepFullContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		env := theme.ForPalette(dark, false)
		d, g := ButtonLook(env, VariantDestructive, State{}).Background, ButtonLook(env, VariantDanger, State{}).Background
		if d != env.P.DangerSolid || g != env.P.DangerSolid {
			t.Errorf("dark=%v: destructive %+v, danger %+v, want %+v", dark, d, g, env.P.DangerSolid)
		}
		if r := contrastRatio(d, env.P.Surface); r < 3 {
			t.Errorf("dark=%v: destructive fill vs surface %.2f:1, want >= 3.0", dark, r)
		}
	}
}
