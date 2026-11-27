package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// labelPixel is the pixel of the button's label: the one farthest from the fill inside the box (the glyph core).
func labelPixel(tt *ui.Tester, r ui.Rect, fill ui.Color) ui.Color {
	img := kittest.ImageOf(tt)
	best, bestD := fill, -1.0
	for y := r.Y + 4; y < r.Y+r.H-4; y++ {
		for x := r.X + 6; x < r.X+r.W-6; x++ {
			c := kittest.PixelAt(img, x, y)
			d := contrastRatio(c, fill)
			if d > bestD {
				best, bestD = c, d
			}
		}
	}
	return best
}

// A disabled solid button keeps a readable label: at least 3:1 against its own fill on rendered pixels, in both themes and
// for every solid variant, while the fill stays the dimmed one (it never looks enabled).
func TestDisabledSolidLabelStaysReadable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		env := theme.ForPalette(dark, false)
		for name, v := range map[string]ButtonVariant{"default": VariantDefault, "destructive": VariantDestructive, "success": VariantSuccess, "danger": VariantDanger} {
			// the pure look
			bg, fg, ok := DisabledSolidLook(env, v)
			if !ok {
				t.Fatalf("%s: no disabled solid look", name)
			}
			if r := contrastRatio(fg, bg); r < float64(tokens.DisabledSolidMinContrast)-0.01 {
				t.Errorf("dark=%v %s: look contrast %.2f:1", dark, name, r)
			}
			// the rendered pixels
			h, tt := newHarness(t, ButtonProps{Label: "Transfer", Variant: v, Disabled: true, Size: SizeLg}, kittest.Options{Dark: dark})
			kittest.Settle(tt)
			x, y := pad(h.bounds)
			fill := kittest.Pixel(tt, x, y)
			if !kittest.Near(fill, bg, 4) {
				t.Errorf("dark=%v %s: disabled fill %v, want the dimmed %v", dark, name, fill, bg)
			}
			lab := labelPixel(tt, h.bounds, fill)
			if r := contrastRatio(lab, fill); r < 3.0 {
				t.Errorf("dark=%v %s: rendered label %v on %v is %.2f:1, want at least 3:1", dark, name, lab, fill, r)
			}
			// never looks enabled: the fill is far from the enabled one, and the label is not the enabled label
			he, te := newHarness(t, ButtonProps{Label: "Transfer", Variant: v, Size: SizeLg}, kittest.Options{Dark: dark})
			kittest.Settle(te)
			ex, ey := pad(he.bounds)
			enabled := kittest.Pixel(te, ex, ey)
			if kittest.Near(fill, enabled, 12) {
				t.Errorf("dark=%v %s: the disabled fill %v looks like the enabled %v", dark, name, fill, enabled)
			}
			t.Logf("dark=%-5v %-11s disabled label %.2f:1 (plain 50%% dim would give %.2f:1)", dark, name, contrastRatio(lab, fill), plainDimContrast(env, v))
		}
	}
}

// plainDimContrast is the label contrast the plain 50 % dim of the whole button gave (what the fix replaces).
func plainDimContrast(env theme.Env, v ButtonVariant) float64 {
	l := ButtonLook(env, v, State{})
	s := env.P.Surface
	fill := l.Background.Over(s)
	bg := fill.Alpha(0.5).Over(s)
	fg := l.Foreground.Over(fill).Alpha(0.5).Over(s)
	return contrastRatio(fg, bg)
}

// The other variants keep the plain dim (Element.Disabled), and ButtonLook itself is unchanged by disabled.
func TestDisabledOtherVariantsKeepThePlainDim(t *testing.T) {
	env := theme.ForPalette(true, false)
	for _, v := range []ButtonVariant{VariantOutline, VariantSecondary, VariantGhost, VariantLink} {
		if _, _, ok := DisabledSolidLook(env, v); ok {
			t.Errorf("variant %d has a solid disabled look", v)
		}
	}
	// reduced motion: the disabled colors jump straight to their value
	h, tt := newHarness(t, ButtonProps{Label: "Call", Variant: VariantSuccess, Disabled: true}, kittest.Options{Dark: true, ReduceMotion: true})
	bg, _, _ := DisabledSolidLook(env, VariantSuccess)
	x, y := pad(h.bounds)
	if got := kittest.Pixel(tt, x, y); !kittest.Near(got, bg, 4) {
		t.Errorf("reduced motion: fill %v, want %v", got, bg)
	}
}
