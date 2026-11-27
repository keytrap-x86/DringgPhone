package kit

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// inkAgainst is the bounding box of the pixels of r that differ from bg by
// more than 60 in some channel.
func inkAgainst(img *image.RGBA, r ui.Rect, bg ui.Color) (x0, y0, x1, y1 int, ok bool) {
	x0, y0, x1, y1 = 1<<30, 1<<30, -1, -1
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			c := img.RGBAAt(x, y)
			if !kittest.Near(ui.Color{R: c.R, G: c.G, B: c.B, A: 255}, bg, 60) {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
				ok = true
			}
		}
	}
	return
}

// B-42, B-44, B-45: each badge draws its label in the spec's style, inset by
// the border and the padding the spec gives (8, 11 and 10 DIPs), with a 1 DIP
// border and a radius of 4.
func TestBadgeTextStyleAndPadding(t *testing.T) {
	cases := []struct {
		id         string
		v          BadgeVariant
		style      tokens.TextStyle
		padX, padY float32
	}{
		{"B-42 default", BadgeDefault, tokens.TextStyle{Size: 12, LineHeight: 16.0 / 12, Weight: 500}, 8, 2},
		{"B-42 secondary", BadgeSecondary, tokens.TextStyle{Size: 12, LineHeight: 16.0 / 12, Weight: 500}, 8, 2},
		{"B-44 status", BadgeStatus, tokens.TextStyle{Size: 12, LineHeight: 16.0 / 12, Weight: 400}, 11, 7},
		{"B-45 privacy", BadgePrivacy, tokens.TextStyle{Size: 10, LineHeight: 16.0 / 10, Weight: 500}, 10, 6},
	}
	for _, dark := range []bool{false, true} {
		p := palette(dark)
		for _, c := range cases {
			var r ui.Rect
			tt := bsurface(t, kittest.Options{Dark: dark, W: 300}, func(ctx *ui.Context) {
				r = Badge(ctx, BadgeProps{Label: "MMMMM", Variant: c.v}).Bounds()
			})
			look := BadgeLook(theme.ForPalette(dark, false), c.v)
			bg := look.Background.Over(p.Surface)
			inner := ui.Rect{X: r.X + 3, Y: r.Y + 3, W: r.W - 6, H: r.H - 6}
			x0, y0, x1, y1, ok := inkAgainst(tt.Image(), inner, bg)
			if !ok {
				t.Fatalf("%s: no label ink", c.id)
			}
			// Reference: the same label in the same style, on the badge's fill.
			rdx, rdy, rw, rh := referenceInkAgainst(t, "MMMMM", c.style, look.Foreground, bg, dark)
			if !near(x1-x0, rw, 1) || !near(y1-y0, rh, 1) {
				t.Errorf("dark=%v %s: label ink %dx%d, the style gives %dx%d", dark, c.id, x1-x0, y1-y0, rw, rh)
			}
			if got := float32(x0 - int(r.X) - rdx); !near(int(got), int(c.padX)+1, 1) {
				t.Errorf("dark=%v %s: label starts %v from the edge, want 1 border + %v padding", dark, c.id, got, c.padX)
			}
			// The line box is 16 high: the first ink row sits border + padding + the same offset inside the line.
			if got := float32(y0-int(r.Y)) - float32(rdy); got < c.padY+1-1.5 || got > c.padY+1+1.5 {
				t.Errorf("dark=%v %s: label top %v from the edge, want about 1 border + %v padding", dark, c.id, got, c.padY)
			}
			if r.H != 2*c.padY+16+2 {
				t.Errorf("%s: height %v, want %v", c.id, r.H, 2*c.padY+16+2)
			}
			// Radius 4: the outer corner pixel is the surface.
			if got := kittest.Pixel(tt, r.X+0.5, r.Y+0.5); !kittest.Near(got, p.Surface, 14) {
				t.Errorf("dark=%v %s: corner %+v is not rounded", dark, c.id, got)
			}
		}
	}
}

// referenceInkAgainst renders s alone in style, colour fg on bg, and returns
// its ink box relative to the element box.
func referenceInkAgainst(t *testing.T, s string, style tokens.TextStyle, fg, bg ui.Color, dark bool) (dx, dy, w, h int) {
	t.Helper()
	var b ui.Rect
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		ui.Column(c).Fill().Padding(24).AlignItems(ui.Start).Background(bg).Children(func() {
			b = Text(c, s, style).SingleLine().TextColor(fg).Bounds()
		})
		_ = env
	}, kittest.Options{W: 300, Dark: dark})
	x0, y0, x1, y1, ok := inkAgainst(tt.Image(), b, bg)
	if !ok {
		t.Fatal("reference text has no ink")
	}
	return x0 - int(b.X), y0 - int(b.Y), x1 - x0, y1 - y0
}
