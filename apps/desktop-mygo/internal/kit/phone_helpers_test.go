package kit

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
)

// phoneView renders body on the surface of the theme, padded by 24, the way
// the button harness does, and returns the tester.
func phoneView(t testing.TB, o kittest.Options, body func(c *ui.Context, env theme.Env)) *ui.Tester {
	t.Helper()
	return kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		ui.Column(c).Fill().Padding(24).AlignItems(ui.Start).Gap(12).Background(env.P.Surface).TextColor(env.P.Text).Children(func() {
			body(c, env)
		})
	}, o)
}

// ink counts how many pixels of r differ from bg by more than 24 in any channel.
func ink(tt *ui.Tester, r ui.Rect, bg ui.Color) int {
	img := kittest.ImageOf(tt) // one render for the whole region, not one per pixel
	n := 0
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			if !kittest.Near(kittest.PixelAt(img, float32(x), float32(y)), bg, 24) {
				n++
			}
		}
	}
	return n
}

// inkMask is the set of pixels of r that differ from bg, as a string of 0 and 1
// per row, to compare the shapes of two glyphs regardless of their colour.
func inkMask(tt *ui.Tester, r ui.Rect, bg ui.Color) []bool {
	img := kittest.ImageOf(tt)
	m := make([]bool, 0, int(r.W*r.H))
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			m = append(m, !kittest.Near(kittest.PixelAt(img, float32(x), float32(y)), bg, 24))
		}
	}
	return m
}

// maskDiff is the share of pixels in which two equal-sized masks differ.
func maskDiff(a, b []bool) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 1
	}
	d := 0
	for i := range a {
		if a[i] != b[i] {
			d++
		}
	}
	return float64(d) / float64(len(a))
}

func approx(a, b float32) bool { return math.Abs(float64(a-b)) < 0.51 }

// wcag returns the contrast ratio of fg over bg (fg composited over bg when translucent).
func wcag(fg, bg ui.Color) float64 {
	fg = fg.Over(bg)
	lum := func(c ui.Color) float64 {
		f := func(v uint8) float64 {
			x := float64(v) / 255
			if x <= 0.03928 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*f(c.R) + 0.7152*f(c.G) + 0.0722*f(c.B)
	}
	a, b := lum(fg), lum(bg)
	if a < b {
		a, b = b, a
	}
	return (a + 0.05) / (b + 0.05)
}
