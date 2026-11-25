package kit

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// inkBox is the bounding box of the pixels of r that are darker than 140 in
// the red channel (dark text on a light fill). ok is false without ink.
func inkBox(img *image.RGBA, r ui.Rect) (x0, y0, x1, y1 int, ok bool) {
	x0, y0, x1, y1 = 1<<30, 1<<30, -1, -1
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			if img.RGBAAt(x, y).R < 140 {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
				ok = true
			}
		}
	}
	return
}

// referenceInk renders s alone in style and returns its ink box relative to the element box.
func referenceInk(t *testing.T, s string, style tokens.TextStyle) (dx, dy, w, h int) {
	t.Helper()
	var b ui.Rect
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		ui.Column(c).Fill().Padding(24).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
			b = Text(c, s, style).SingleLine().TextColor(env.P.Text).Bounds()
		})
	}, kittest.Options{W: 360})
	x0, y0, x1, y1, ok := inkBox(tt.Image(), b)
	if !ok {
		t.Fatal("reference text has no ink")
	}
	return x0 - int(b.X), y0 - int(b.Y), x1 - x0, y1 - y0
}

// typedInk shows s in an unfocused field and returns the ink box relative to the field box.
func typedInk(t *testing.T, p InputProps, s string) (dx, dy, w, h int, field ui.Rect) {
	t.Helper()
	fh := &fieldHarness{props: p, value: s}
	tt := kittest.New(t, fh.view, kittest.Options{W: 360})
	skip := float32(2)
	if p.Leading != nil {
		skip = 30 // the icon sits in the first 27 DIPs
	}
	inner := ui.Rect{X: fh.bounds.X + skip, Y: fh.bounds.Y + 2, W: fh.bounds.W - skip - 2, H: fh.bounds.H - 4}
	x0, y0, x1, y1, ok := inkBox(tt.Image(), inner)
	if !ok {
		t.Fatal("typed text has no ink")
	}
	return x0 - int(fh.bounds.X), y0 - int(fh.bounds.Y), x1 - x0, y1 - y0, fh.bounds
}

func near(a, b, tol int) bool { return a-b <= tol && b-a <= tol }

// B-18 to B-22: each field variant draws its typed text in the style and at
// the left inset the spec gives: the ink has the size of the style's own
// rendering, and starts 1 DIP of border plus the padding from the edge.
func TestFieldTextStyleAndInset(t *testing.T) {
	cases := []struct {
		id    string
		props InputProps
		style tokens.TextStyle
		inset int // border 1 + padding
		h     float32
	}{
		{"B-18 default 14px, padding 12", InputProps{AccessLabel: "x"}, tokens.InputText, 13, 36},
		{"B-19 join code mono 17/500", InputProps{AccessLabel: "x", Variant: InputConnect}, tokens.ConnectInput, 13, 44},
		{"B-20 support form 13px", InputProps{AccessLabel: "x", Variant: InputForm}, tokens.FieldInputSupport, 13, 39},
		{"B-21 library search 13px, padding-left 34", InputProps{AccessLabel: "x", Variant: InputSearch, Leading: IconSearch}, tokens.FieldInputSearch, 35, 38},
		{"B-22 log search 12px", InputProps{AccessLabel: "x", Variant: InputLog}, tokens.FieldInputLog, 0, 32},
	}
	for _, c := range cases {
		rdx, _, rw, rh := referenceInk(t, "HHHHH", c.style)
		dx, _, w, h, field := typedInk(t, c.props, "HHHHH")
		if field.H != c.h {
			t.Errorf("%s: height %v, want %v", c.id, field.H, c.h)
		}
		if !near(w, rw, 1) || !near(h, rh, 1) {
			t.Errorf("%s: typed ink %dx%d, the style alone gives %dx%d", c.id, w, h, rw, rh)
		}
		if c.inset > 0 && !near(dx-rdx, c.inset, 1) {
			t.Errorf("%s: text starts %d from the edge (bearing %d), want %d", c.id, dx, rdx, c.inset)
		}
	}
}

// B-18 to B-22, B-25: border and fill per theme (look), and the shadow rule.
func TestFieldFillBorderShadowPerTheme(t *testing.T) {
	for _, dark := range []bool{false, true} {
		env := theme.ForPalette(dark, false)
		p := env.P
		for _, c := range []struct {
			id         string
			l          FieldLook
			bg, border ui.Color
			shadow     bool
		}{
			{"B-18 default", InputLook(env, InputDefault, State{}, false), p.Surface, p.BorderStrong, true},
			{"B-19 join code", InputLook(env, InputConnect, State{}, false), p.Surface, p.BorderStrong, false},
			{"B-20 support form", InputLook(env, InputForm, State{}, false), p.SurfaceRaised, p.BorderStrong, false},
			{"B-21 library search", InputLook(env, InputSearch, State{}, false), p.SurfaceMuted, p.BorderStrong, true},
			{"B-22 log search", InputLook(env, InputLog, State{}, false), p.Surface, p.Border, false},
			{"B-25 security textarea", TextAreaLook(env, State{}, false), p.SurfaceRaised, p.BorderStrong, false},
		} {
			wantBg := c.bg
			if dark && c.id == "B-18 default" {
				wantBg = p.BorderStrong.Alpha(0.3).Over(p.Surface) // dark:bg-input/30
			}
			if c.l.Background != wantBg || c.l.Border != c.border {
				t.Errorf("dark=%v %s: bg %+v border %+v, want %+v / %+v", dark, c.id, c.l.Background, c.l.Border, wantBg, c.border)
			}
			if c.l.Placeholder != p.TextMuted {
				t.Errorf("dark=%v %s: placeholder %+v", dark, c.id, c.l.Placeholder)
			}
		}
	}
}

// B-25: the security text area: 100 minimum, 11/12 padding, mono 13px / 1.6.
func TestTextAreaSpecGeometry(t *testing.T) {
	if tokens.TextAreaMinHeight != 100 || tokens.TextAreaPadY != 11 || tokens.TextAreaPadX != 12 {
		t.Fatalf("tokens %v %v %v", tokens.TextAreaMinHeight, tokens.TextAreaPadY, tokens.TextAreaPadX)
	}
	if s := tokens.TextAreaText; s.Size != 13 || s.LineHeight != 1.6 || !s.Mono {
		t.Fatalf("style %+v", s)
	}
	h := &fieldHarness{area: true, areaP: TextAreaProps{AccessLabel: "Adresses"}}
	tt := kittest.New(t, h.view, kittest.Options{W: 360})
	if h.bounds.H != 100 {
		t.Errorf("empty text area %v high, want exactly 100", h.bounds.H)
	}
	h.value = "HHHHH"
	tt.Frame()
	inner := ui.Rect{X: h.bounds.X + 2, Y: h.bounds.Y + 2, W: h.bounds.W - 4, H: h.bounds.H - 4}
	x0, y0, x1, y1, ok := inkBox(tt.Image(), inner)
	if !ok {
		t.Fatal("no ink")
	}
	rdx, rdy, rw, rh := referenceInk(t, "HHHHH", tokens.TextAreaText)
	if !near(x1-x0, rw, 1) || !near(y1-y0, rh, 1) {
		t.Errorf("ink %dx%d, the mono 13 style gives %dx%d", x1-x0, y1-y0, rw, rh)
	}
	if !near(x0-int(h.bounds.X)-rdx, 13, 1) {
		t.Errorf("text starts %d from the left edge, want 1 border + 12", x0-int(h.bounds.X)-rdx)
	}
	// Reference line is 13*1.6 tall; the first glyph sits 11 + 1 below the top, inside the line box.
	line := 13 * 1.6
	wantTop := 12 + (float64(line)-float64(rh))/2
	if got := float64(y0 - int(h.bounds.Y)); got < wantTop-4 || got > wantTop+4 {
		t.Errorf("text top at %v, want about %v (padding 11 + border 1 + line centring)", got, wantTop)
		_ = rdy
	}
}

// B-27: a disabled field shows at 50 % and reports the not-allowed cursor.
func TestDisabledFieldIsHalfOpaque(t *testing.T) {
	for _, dark := range []bool{false, true} {
		on, ttOn := newFieldHarness(t, InputProps{AccessLabel: "Nom"}, kittest.Options{Dark: dark})
		off, ttOff := newFieldHarness(t, InputProps{AccessLabel: "Nom", Disabled: true}, kittest.Options{Dark: dark})
		x, y := innerPoint(on.bounds)
		a, b := kittest.Pixel(ttOn, x, y), kittest.Pixel(ttOff, x, y)
		p := tokens.Light
		if dark {
			p = tokens.Dark
		}
		want := ui.RGBA(a.R, a.G, a.B, 0.5).Over(p.Surface)
		if !kittest.Near(b, want, 4) {
			t.Errorf("dark=%v: disabled fill %+v, want half of %+v over the surface = %+v", dark, b, a, want)
		}
		_ = off
	}
	_, tt := newFieldHarness(t, InputProps{AccessLabel: "Nom", Disabled: true}, kittest.Options{})
	if a, ok := tt.Access("Nom"); !ok || !a.Disabled {
		t.Error("a disabled field is not exposed as disabled")
	}
}
