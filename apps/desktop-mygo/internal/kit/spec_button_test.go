package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// textWidth returns the width of label in the given style, laid out alone.
func textWidth(t *testing.T, label string, s tokens.TextStyle) (w, h float32) {
	t.Helper()
	var r ui.Rect
	kittest.New(t, func(c *ui.Context) {
		theme.Of(c)
		ui.Column(c).Fill().AlignItems(ui.Start).Children(func() { r = Text(c, label, s).SingleLine().Bounds() })
	}, kittest.Options{})
	return r.W, r.H
}

// B-01: default button: accent fill and text on accent (TestLookTable), 36 high,
// 16 DIPs of padding each side, 14/500 text, radius 4, gap 8 with an icon.
func TestDefaultButtonSpec(t *testing.T) {
	if tokens.ButtonText.Size != 14 || tokens.ButtonText.Weight != 500 {
		t.Errorf("button text %+v", tokens.ButtonText)
	}
	tw, _ := textWidth(t, "Connexion", tokens.ButtonText)
	h, _ := newHarness(t, ButtonProps{Label: "Connexion"}, kittest.Options{})
	if h.bounds.H != 36 || h.bounds.W != tw+32 {
		t.Errorf("box %vx%v, want 36 high and text %v + 2x16", h.bounds.W, h.bounds.H, tw)
	}
	// Gap 8 between a 16 DIP icon and the label, padding 12 around them.
	hi, _ := newHarness(t, ButtonProps{Label: "Connexion", Icon: IconCopy}, kittest.Options{})
	if want := tw + 16 + 8 + 24; hi.bounds.W != want {
		t.Errorf("icon button %v wide, want %v", hi.bounds.W, want)
	}
	// Radius 4: the corner pixel is outside the arc, the point 1.5 in is inside it.
	for _, dark := range []bool{false, true} {
		h, tt := newHarness(t, ButtonProps{Label: "Connexion"}, kittest.Options{Dark: dark})
		surface, accent := tokens.Light.Surface, tokens.Light.Accent
		if dark {
			surface, accent = tokens.Dark.Surface, tokens.Dark.Accent
		}
		if got := kittest.Pixel(tt, h.bounds.X+0.5, h.bounds.Y+0.5); !kittest.Near(got, surface, 12) {
			t.Errorf("dark=%v: outer corner %+v is not the surface", dark, got)
		}
		if got := kittest.Pixel(tt, h.bounds.X+1.5, h.bounds.Y+h.bounds.H/2); !kittest.Near(got, accent, 4) {
			t.Errorf("dark=%v: edge pixel %+v is not the fill", dark, got)
		}
		if got := kittest.Pixel(tt, h.bounds.X+1.5, h.bounds.Y+1.5); !kittest.Near(got, accent, 100) {
			t.Errorf("dark=%v: 1.5 px inside the corner %+v: radius is not 4", dark, got)
		}
	}
}

// B-07: size paddings: sm 12, lg 24 (default 16) around the same label.
func TestButtonSizePaddings(t *testing.T) {
	w := func(s ButtonSize) float32 {
		h, _ := newHarness(t, ButtonProps{Label: "Connexion", Size: s}, kittest.Options{})
		return h.bounds.W
	}
	tw, _ := textWidth(t, "Connexion", tokens.ButtonText)
	if w(SizeSm) != tw+24 || w(SizeDefault) != tw+32 || w(SizeLg) != tw+48 {
		t.Errorf("widths sm %v default %v lg %v, text %v", w(SizeSm), w(SizeDefault), w(SizeLg), tw)
	}
	// With an icon: sm 10, default 12, lg 16 each side; sm gap 6.
	wi := func(s ButtonSize) float32 {
		h, _ := newHarness(t, ButtonProps{Label: "Connexion", Icon: IconCopy, Size: s}, kittest.Options{})
		return h.bounds.W
	}
	if wi(SizeSm) != tw+16+6+20 || wi(SizeLg) != tw+16+8+32 {
		t.Errorf("icon widths sm %v lg %v", wi(SizeSm), wi(SizeLg))
	}
}

// B-06: the link variant has no fill, accent text, and underlines at hover
// with the underline pushed 4 DIPs below its natural place.
func TestLinkButtonUnderlineOffset(t *testing.T) {
	look := func(hover bool) Look {
		return ButtonLook(theme.ForPalette(false, false), VariantLink, State{Hovered: hover})
	}
	if look(false).Underline || !look(true).Underline || look(true).Background != ui.Transparent || look(true).Foreground != tokens.Light.Accent {
		t.Fatalf("link looks %+v %+v", look(false), look(true))
	}
	rowsOf := func(offset float32, useButton bool) []int {
		var bounds ui.Rect
		view := func(c *ui.Context) {
			env := theme.Of(c)
			ui.Column(c).Fill().Padding(20).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
				if useButton {
					bounds = Button(c, ButtonProps{Label: "Aide", Variant: VariantLink}).Bounds()
					return
				}
				bounds = Text(c, "Aide", tokens.ButtonText).Underline().UnderlineOffset(offset).TextColor(env.P.Accent).Bounds()
			})
		}
		tt := kittest.New(t, view, kittest.Options{W: 200, H: 120})
		if useButton {
			kittest.Hover(tt, bounds)
		}
		img := tt.Image()
		var rows []int
		for y := int(bounds.Y) - 2; y < int(bounds.Y+bounds.H)+10; y++ {
			n := 0
			for x := int(bounds.X); x < int(bounds.X+bounds.W); x++ {
				if px := img.RGBAAt(x, y); px.R < 40 && px.G < 80 && px.B > 120 {
					n++
				}
			}
			if n >= 20 { // a full-width accent line is the underline
				rows = append(rows, y-int(bounds.Y))
			}
		}
		return rows
	}
	got, want4, want0 := rowsOf(0, true), rowsOf(4, false), rowsOf(0, false)
	if len(got) == 0 {
		t.Fatal("hovered link draws no underline")
	}
	_, th := textWidth(t, "Aide", tokens.ButtonText)
	if len(want4) == 0 || got[0] != want4[0]+int((36-th)/2) {
		t.Errorf("underline row %v, want %v + %v (offset 4); offset 0 gives %v", got, want4, (36-th)/2, want0)
	}
	if len(want0) > 0 && want0[0] == want4[0] {
		t.Error("the reference does not tell offset 0 from offset 4")
	}
}

// A-45: the bar button's keyboard outline is 2 DIPs of accent drawn inside the
// box (offset -2); the select trigger and the checkbox outlines sit outside.
func TestBarButtonInsetFocusOutline(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := palette(dark)
		var b ui.Rect
		tt := kittest.New(t, func(c *ui.Context) {
			env := theme.Of(c)
			ui.Column(c).Fill().Padding(20).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
				b = BarButton(c, BarButtonProps{Icon: IconSettings, IconSize: 15, AccessLabel: "x", Width: 46, Height: 31}).Bounds()
			})
		}, kittest.Options{W: 200, H: 100, Dark: dark})
		kittest.Tab(tt)
		cy := b.Y + b.H/2
		for _, dx := range []float32{0.5, 1.5} {
			if got := kittest.Pixel(tt, b.X+dx, cy); !kittest.Near(got, p.Accent, 10) {
				t.Errorf("dark=%v: %v DIPs inside the left edge %+v, want the accent outline", dark, dx, got)
			}
		}
		if got := kittest.Pixel(tt, b.X+2.5, cy); kittest.Near(got, p.Accent, 10) {
			t.Errorf("dark=%v: the outline is thicker than 2 DIPs", dark)
		}
		if got := kittest.Pixel(tt, b.X-1.5, cy); !kittest.Near(got, p.Surface, 4) {
			t.Errorf("dark=%v: ink outside the box %+v: the outline must be inside (offset -2)", dark, got)
		}
	}
}
