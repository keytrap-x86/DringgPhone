package kit

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/design"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// markBox is the bounding box of the pixels near want inside r.
func markBox(tt *ui.Tester, r ui.Rect, want ui.Color) (w, h int) {
	img := tt.Image()
	x0, y0, x1, y1 := 1<<30, 1<<30, -1, -1
	for y := int(r.Y) + 2; y < int(r.Y+r.H)-2; y++ {
		for x := int(r.X) + 2; x < int(r.X+r.W)-2; x++ {
			c := img.RGBAAt(x, y)
			if kittest.Near(ui.Color{R: c.R, G: c.G, B: c.B, A: 255}, want, 90) {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			}
		}
	}
	return x1 - x0 + 1, y1 - y0 + 1
}

// B-28 and B-29: the check and the dash are 14 DIP icons of the on-accent
// colour (the ink is that of the icon alone at 14, not at 12 or 16), the box
// is 16x16 with a radius of 4.
func TestCheckboxMarkIs14AndRadius4(t *testing.T) {
	if tokens.CheckboxIconSize != 14 {
		t.Fatalf("token %v", tokens.CheckboxIconSize)
	}
	for _, dark := range []bool{false, true} {
		p := tokens.Light
		if dark {
			p = tokens.Dark
		}
		for _, mixed := range []bool{false, true} {
			icon := IconCheck
			props := CheckboxProps{AccessLabel: "Option"}
			if mixed {
				icon = IconMinus
				props = CheckboxProps{AccessLabel: "Option", State: new(ui.CheckState)}
			}
			h, tt := newCheckHarness(t, props, kittest.Options{Dark: dark})
			if mixed {
				h.state = ui.CheckMixed
			} else {
				h.on = true
			}
			tt.Frame()
			kittest.Settle(tt)
			bx, by := checkboxVisualOrigin(h.bounds)
			visual := ui.Rect{X: bx, Y: by, W: tokens.CheckboxSize, H: tokens.CheckboxSize}
			gw, gh := markBox(tt, visual, p.OnAccent)
			ref := func(size float32) (int, int) {
				var b ui.Rect
				rt := kittest.New(t, func(c *ui.Context) {
					env := theme.Of(c)
					ui.Column(c).Fill().Padding(24).AlignItems(ui.Start).Background(env.P.Accent).Children(func() {
						b = ui.Box(c).Width(16).Height(16).Children(func() { ui.Icon(c, icon).FontSize(size).TextColor(env.P.OnAccent) }).Bounds()
					})
				}, kittest.Options{W: 300, Dark: dark})
				return markBox(rt, b, p.OnAccent)
			}
			w14, h14 := ref(14)
			w16, h16 := ref(16)
			if !near(gw, w14, 1) || !near(gh, h14, 1) {
				t.Errorf("dark=%v mixed=%v: mark %dx%d, the 14 DIP icon gives %dx%d (16 DIP: %dx%d)", dark, mixed, gw, gh, w14, h14, w16, h16)
			}
			if w14 == w16 && h14 == h16 {
				t.Errorf("dark=%v mixed=%v: the reference does not tell 14 from 16", dark, mixed)
			}
		}
	}
	// Radius 4 on a 16 DIP box: the corner pixel is the surface, 1.5 in is the fill.
	h, tt := newCheckHarness(t, CheckboxProps{AccessLabel: "Option"}, kittest.Options{})
	h.on = true
	tt.Frame()
	kittest.Settle(tt)
	bx, by := checkboxVisualOrigin(h.bounds)
	if got := kittest.Pixel(tt, bx+0.5, by+0.5); !kittest.Near(got, tokens.Light.Surface, 20) {
		t.Errorf("corner %+v is not outside a 4 DIP radius", got)
	}
	if got := kittest.Pixel(tt, bx+2.5, by+2.5); !kittest.Near(got, tokens.Light.Accent, 20) {
		t.Errorf("2.5 DIPs in %+v is not the fill", got)
	}
}

// B-33: the switch: 40x24 box, 18 DIP thumb with 3 DIPs of margin, 16 DIPs
// of travel, a 0.15 s slide, 50 % when disabled (TestToggleDisabledRejectsInput).
func TestToggleThumbTravelAndDuration(t *testing.T) {
	if tokens.SwitchThumb != 18 || tokens.SwitchTravel != 16 || tokens.SwitchDuration.Milliseconds() != 150 {
		t.Fatalf("tokens %v %v %v", tokens.SwitchThumb, tokens.SwitchTravel, tokens.SwitchDuration)
	}
	for _, dark := range []bool{false, true} {
		p := tokens.Light
		if dark {
			p = tokens.Dark
		}
		h, tt := newToggleHarness(t, ToggleProps{AccessLabel: "x"}, kittest.Options{Dark: dark})
		cy := h.bounds.Y + h.bounds.H/2
		at := func(x float32) ui.Color { return kittest.Pixel(tt, h.bounds.X+x, cy) }
		// Off: the thumb covers x = 3..21; outside it the track shows.
		if !kittest.Near(at(5), p.ToggleThumb, 3) || !kittest.Near(at(18), p.ToggleThumb, 3) || !kittest.Near(at(24), p.ToggleTrack, 6) || !kittest.Near(at(1.5), p.ToggleTrack, 6) {
			t.Errorf("dark=%v off: thumb 5 %+v 18 %+v, track 24 %+v 1.5 %+v", dark, at(5), at(18), at(24), at(1.5))
		}
		// Thumb height 18 inside a 24 box: 3 DIPs of track above and below.
		if !kittest.Near(kittest.Pixel(tt, h.bounds.X+12, h.bounds.Y+1.5), p.ToggleTrack, 3) || !kittest.Near(kittest.Pixel(tt, h.bounds.X+12, h.bounds.Y+5), p.ToggleThumb, 3) {
			t.Errorf("dark=%v: thumb is not 18 high with a 3 DIP margin", dark)
		}
		// A-35: the thumb is a circle: the corner of its square is still the track.
		if !kittest.Near(at(3.7), p.ToggleTrack, 6) && kittest.Near(kittest.Pixel(tt, h.bounds.X+3.7, h.bounds.Y+3.7), p.ToggleThumb, 3) {
			t.Errorf("dark=%v: the thumb is square", dark)
		}
		tt.Click("x")
		kittest.Settle(tt)
		// On: the thumb moved 16 DIPs to x = 19..37. In the dark theme the
		// track and the thumb are both white, so only the light theme can tell.
		if !dark && (!kittest.Near(at(22), p.ToggleThumb, 3) || !kittest.Near(at(33), p.ToggleThumb, 3) || !kittest.Near(at(39), p.Accent, 6) || !kittest.Near(at(17), p.Accent, 6)) {
			t.Errorf("on: thumb 22 %+v 33 %+v, track 39 %+v 17 %+v", at(22), at(33), at(39), at(17))
		}
	}
	// The slide lasts 150 ms: still travelling at 15 ms, done at 160 ms.
	h, tt := newToggleHarness(t, ToggleProps{AccessLabel: "x"}, kittest.Options{})
	tt.Click("x")
	tt.Advance(15 * 1000 * 1000)
	tt.Frame()
	if kittest.Near(kittest.Pixel(tt, h.bounds.X+33, h.bounds.Y+12), tokens.Light.ToggleThumb, 6) {
		t.Error("the thumb is at the end after 15 ms")
	}
	tt.Advance(145 * 1000 * 1000)
	tt.Frame()
	if !kittest.Near(kittest.Pixel(tt, h.bounds.X+33, h.bounds.Y+12), tokens.Light.ToggleThumb, 6) {
		t.Error("the thumb has not arrived after 160 ms")
	}
}

// A-57 (adapted): the badge is a cobalt square of the 4 DIP radius at 96 units
// holding the white DringgPhone handset (viewBox -12 -12 72 72, so one handset
// unit is 4/3 DIPs and the mark is inset by 16 DIPs).
func TestBadgeMarkGeometryAt96(t *testing.T) {
	raw, err := design.Assets.ReadFile("brand/mark.svg")
	if err != nil {
		t.Fatal(err)
	}
	if src := string(raw); !strings.Contains(src, `viewBox="-12 -12 72 72"`) {
		t.Errorf("mark.svg lacks its viewBox")
	}
	if tokens.BadgeReferenceSize != 96 || tokens.BadgeCornerRadius != 4 {
		t.Errorf("tokens %v %v", tokens.BadgeReferenceSize, tokens.BadgeCornerRadius)
	}
	var b ui.Rect
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		ui.Column(c).Fill().Padding(20).AlignItems(ui.Start).Background(env.P.Surface).Children(func() { b = BrandBadge(c, 96).Bounds() })
	}, kittest.Options{W: 200, H: 160})
	at := func(x, y float32) ui.Color { return kittest.Pixel(tt, b.X+x, b.Y+y) }
	white := ui.Hex("#ffffff")
	if !kittest.Near(at(0.5, 0.5), tokens.Light.Surface, 14) {
		t.Errorf("badge corner %+v: not rounded", at(0.5, 0.5))
	}
	if !kittest.Near(at(8, 48), tokens.BrandCobalt, 3) || !kittest.Near(at(88, 48), tokens.BrandCobalt, 3) {
		t.Errorf("badge fill %+v %+v, want cobalt", at(8, 48), at(88, 48))
	}
	// Handset units (6, 6) and (44, 44) lie in the two earpiece blobs: white.
	if !kittest.Near(at(24, 24), white, 12) || !kittest.Near(at(74.7, 74.7), white, 12) {
		t.Errorf("earpieces %+v %+v, want white", at(24, 24), at(74.7, 74.7))
	}
	// Handset unit (36, 12) is the empty corner inside the arc: cobalt.
	if !kittest.Near(at(64, 32), tokens.BrandCobalt, 6) {
		t.Errorf("inside the arc %+v, want cobalt", at(64, 32))
	}
}
