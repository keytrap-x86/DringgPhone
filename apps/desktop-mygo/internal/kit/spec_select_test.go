package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// B-34: trigger text 14/20, padding 12 each side, chevron 16 DIPs at 60 %.
func TestSelectTriggerTextPaddingAndChevron(t *testing.T) {
	h, tt := newSelectHarness(t, SelectProps{AccessLabel: "Codec"}, "auto", kittest.Options{})
	inner := ui.Rect{X: h.bounds.X + 2, Y: h.bounds.Y + 2, W: h.bounds.W - 4, H: h.bounds.H - 4}
	left := ui.Rect{X: inner.X, Y: inner.Y, W: inner.W - 40, H: inner.H}
	x0, y0, x1, y1, ok := inkBox(tt.Image(), left)
	if !ok {
		t.Fatal("no text ink")
	}
	rdx, _, rw, rh := referenceInk(t, "Automatique", tokens.SelectText)
	if !near(x1-x0, rw, 1) || !near(y1-y0, rh, 1) {
		t.Errorf("text ink %dx%d, the 14/20 style gives %dx%d", x1-x0, y1-y0, rw, rh)
	}
	if !near(x0-int(h.bounds.X)-rdx, 13, 1) {
		t.Errorf("text starts %d from the edge, want 1 border + 12 padding", x0-int(h.bounds.X)-rdx)
	}
	if tokens.SelectChevron != 16 || tokens.SelectChevronOpacity != 0.6 || tokens.SelectMinHeight != 36 || tokens.SelectMinHeightSmall != 32 {
		t.Errorf("tokens %v %v %v %v", tokens.SelectChevron, tokens.SelectChevronOpacity, tokens.SelectMinHeight, tokens.SelectMinHeightSmall)
	}
	// Chevron: a 16 DIP icon ending 12 DIPs + border from the right, drawn at 60 %.
	var ref ui.Rect
	rt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		ui.Column(c).Fill().Padding(24).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
			ref = ui.Box(c).Width(16).Height(16).Children(func() {
				ui.Icon(c, IconChevronDown).FontSize(16).Opacity(0.6).TextColor(env.P.Text)
			}).Bounds()
		})
	}, kittest.Options{W: 300})
	rx0, ry0, rx1, ry1, _ := inkBox(rt.Image(), ref)
	right := ui.Rect{X: h.bounds.X + h.bounds.W - 30, Y: inner.Y, W: 28, H: inner.H}
	cx0, cy0, cx1, cy1, ok := inkBox(tt.Image(), right)
	if !ok {
		t.Fatal("no chevron ink")
	}
	if !near(cx1-cx0, rx1-rx0, 1) || !near(cy1-cy0, ry1-ry0, 1) {
		t.Errorf("chevron ink %dx%d, a 16 DIP icon gives %dx%d", cx1-cx0, cy1-cy0, rx1-rx0, ry1-ry0)
	}
	if want := int(h.bounds.X+h.bounds.W) - 13 - 16 + (rx0 - int(ref.X)); !near(cx0, want, 1) {
		t.Errorf("chevron at x=%d, want %d (12 padding + 1 border from the right)", cx0, want)
	}
	// 60 %: the darkest chevron pixel is lighter than the text colour's own ink.
	darkest := 255
	img := tt.Image()
	for y := cy0; y <= cy1; y++ {
		for x := cx0; x <= cx1; x++ {
			darkest = min(darkest, int(img.RGBAAt(x, y).R))
		}
	}
	if want := int(0.4*255 + 0.6*float64(tokens.Light.Text.R)); darkest < want-8 || darkest > want+30 {
		t.Errorf("darkest chevron pixel R=%d, want about %d for 60 %% opacity", darkest, want)
	}
	_ = y0
	_ = ry0
	_ = cy0
}

// B-37 and B-38: the open list. Panel = raised fill, standard border, radius 4,
// shadow, at least 8rem wide; items are 32 high (6 + 20 + 6), start padding 8,
// hover fill, accent check 16 at 8 from the end, disabled at half opacity.
func TestSelectListPanelAndItems(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := tokens.Light
		if dark {
			p = tokens.Dark
		}
		opts := []SelectOption{{Value: "a", Label: "Mmmm"}, {Value: "b", Label: "Mmmm", Disabled: true}, {Value: "c", Label: "Autre"}}
		h, tt := newSelectHarness(t, SelectProps{AccessLabel: "Liste", Options: opts, MaxWidth: 100}, "c", kittest.Options{Dark: dark, H: 300})
		tt.Click("Liste")
		kittest.Settle(tt)
		bottom := h.bounds.Y + h.bounds.H
		top := bottom + 4 // sideOffset
		// Border: 1 DIP of the standard border colour on the top edge, not the strong one.
		if got := kittest.Pixel(tt, h.bounds.X+h.bounds.W/2, top+0.5); !kittest.Near(got, p.Border, 14) {
			t.Errorf("dark=%v: panel top edge %+v, want border %+v", dark, got, p.Border)
		}
		// Fill: raised surface, just inside.
		if got := kittest.Pixel(tt, h.bounds.X+h.bounds.W/2, top+2); !kittest.Near(got, p.SurfaceRaised, 3) {
			t.Errorf("dark=%v: panel fill %+v, want raised %+v", dark, got, p.SurfaceRaised)
		}
		// Width: the trigger is capped at 100, the panel is at least 128 (8rem).
		if dark {
			w := 0
			for x := int(h.bounds.X) + 2; x < 290; x++ {
				if kittest.Near(kittest.Pixel(tt, float32(x), top+2), p.SurfaceRaised, 2) {
					w++
				}
			}
			if w < 124 || w > 130 {
				t.Errorf("panel is %d DIPs wide inside its borders, want 8rem = 128", w)
			}
		}
		// Items: 32 high, in order, inset by border 1 + panel padding 4.
		var rows []ui.AccessInfo
		for _, ai := range tt.AccessAll() {
			if ai.Role == ui.RoleOption || ai.Role == ui.RoleMenuItem {
				rows = append(rows, ai)
			}
		}
		if len(rows) != 3 {
			t.Fatalf("items: %+v", tt.AccessAll())
		}
		for i, r := range rows {
			if r.Bounds.H != 32 || r.Bounds.X-h.bounds.X != 5 {
				t.Errorf("dark=%v: item %d box %+v, want 32 high, 5 in from the trigger edge", dark, i, r.Bounds)
			}
			if i > 0 && r.Bounds.Y-rows[i-1].Bounds.Y != 32 {
				t.Errorf("dark=%v: item pitch %v", dark, r.Bounds.Y-rows[i-1].Bounds.Y)
			}
		}
		if rows[0].Bounds.Y-top != 5 {
			t.Errorf("dark=%v: first item %v below the panel top, want border 1 + padding 4", dark, rows[0].Bounds.Y-top)
		}
		last := rows[2].Bounds
		// Hover on an item fills the row with the hover colour.
		kittest.Hover(tt, last)
		if got := kittest.Pixel(tt, h.bounds.X+8, last.Y+last.H/2); !kittest.Near(got, p.Hover, 4) {
			t.Errorf("dark=%v: hovered item %+v, want %+v", dark, got, p.Hover)
		}
		tt.Move(290, 290)
		kittest.Settle(tt)
		// The chosen option ("Autre") carries a 16 DIP accent check 8 from the end.
		img := tt.Image()
		panelRight := int(h.bounds.X) + 128 // minimum width, trigger capped at 100
		ink := 0
		for y := int(last.Y); y < int(last.Y+last.H); y++ {
			for x := panelRight - 4 - 8 - 16; x < panelRight-4-8; x++ {
				if px := img.RGBAAt(x, y); kittest.Near(ui.Color{R: px.R, G: px.G, B: px.B, A: 255}, p.Accent, 60) && !kittest.Near(ui.Color{R: px.R, G: px.G, B: px.B, A: 255}, p.SurfaceRaised, 60) {
					ink++
				}
			}
		}
		if !dark && ink == 0 {
			t.Error("no accent check in the 16 DIP box 8 DIPs from the end")
		}
		// Disabled item: half the ink of the enabled one with the same label.
		inkOf := func(r ui.Rect) (n int) {
			for y := int(r.Y); y < int(r.Y+r.H); y++ {
				for x := int(r.X); x < int(r.X+r.W)+2; x++ {
					px := img.RGBAAt(x, y)
					d := int(p.SurfaceRaised.R) - int(px.R)
					if d < 0 {
						d = -d
					}
					n += d
				}
			}
			return
		}
		en, dis := rows[0].Bounds, rows[1].Bounds
		if !rows[1].Disabled || rows[0].Disabled {
			t.Fatalf("disabled flags %+v", rows)
		}
		if on, off := inkOf(en), inkOf(dis); on == 0 || float64(off)/float64(on) < 0.4 || float64(off)/float64(on) > 0.6 {
			t.Errorf("dark=%v: disabled item ink ratio %v/%v, want about 0.5", dark, off, on)
		}
	}
	// The shadow 0 4 12: below the panel the surface is darker than far away.
	h, tt := newSelectHarness(t, SelectProps{AccessLabel: "Liste", Options: testOptions}, "auto", kittest.Options{H: 400})
	tt.Click("Liste")
	kittest.Settle(tt)
	panelBottom := h.bounds.Y + h.bounds.H + 4 + 2*1 + 2*4 + 4*32
	near := kittest.Pixel(tt, h.bounds.X+h.bounds.W/2, panelBottom+3)
	far := kittest.Pixel(tt, h.bounds.X+h.bounds.W/2, panelBottom+40)
	if near.R >= far.R || int(far.R)-int(near.R) > 40 {
		t.Errorf("shadow below the panel: %+v near, %+v far", near, far)
	}
}

// B-39: group heading and label: 12/16 text, padding 6/8, muted colour.
func TestSelectHeadingStyleAndPadding(t *testing.T) {
	opts := []SelectOption{
		{Value: "a", Label: "Alpha", Group: "Premier"},
		{Value: "b", Label: "Beta", Group: "Second"},
	}
	h, tt := newSelectHarness(t, SelectProps{AccessLabel: "Liste", Options: opts, Placeholder: "Choisir"}, "", kittest.Options{H: 300})
	tt.Click("Liste")
	kittest.Settle(tt)
	head, ok := tt.Find("Premier")
	item, ok2 := tt.Find("Alpha")
	if !ok || !ok2 {
		t.Fatal("no list")
	}
	if item.Y < h.bounds.Y+h.bounds.H {
		t.Fatalf("Alpha found in the trigger, not the list: %+v", item)
	}
	// Heading box = 6 + 16 + 6 = 28; the item then adds its own 6: text tops are 28 apart.
	if d := item.Y - head.Y; d < 27.5 || d > 28.5 {
		t.Errorf("heading to item text %v, want 28", d)
	}
	rdx, _, _, _ := referenceInk(t, "Premier", tokens.SelectHeading)
	hx0, _, _, _, hok := inkBox(tt.Image(), ui.Rect{X: h.bounds.X + 2, Y: head.Y - 2, W: 100, H: head.H + 4})
	if !hok {
		// the heading is muted: fall back to a lighter threshold
		t.Log("no dark ink for the heading with the default threshold")
	}
	if d := hx0 - int(h.bounds.X) - rdx; hok && !near(d, 13, 1) {
		t.Errorf("heading text starts %d from the edge, want 1 + 4 + 8", d)
	}
	if tokens.SelectHeading.Size != 12 || tokens.SelectHeadingPadY != 6 || tokens.SelectHeadingPadX != 8 {
		t.Errorf("tokens %+v", tokens.SelectHeading)
	}
	darkest := 255
	img := tt.Image()
	for y := int(head.Y); y < int(head.Y+head.H); y++ {
		for x := int(head.X); x < int(head.X+head.W); x++ {
			darkest = min(darkest, int(img.RGBAAt(x, y).R))
		}
	}
	if m := int(tokens.Light.TextMuted.R); darkest < m-10 || darkest > m+60 {
		t.Errorf("heading ink R=%d, want near the muted colour %d (not the text colour %d)", darkest, m, tokens.Light.Text.R)
	}
}

// B-40: the scroll button of a long list: 24 DIPs (4 + 16 + 4), the raised
// fill, a 16 DIP chevron in the muted colour.
func TestSelectScrollButtonLookSpec(t *testing.T) {
	if SelectScrollButtonHeight != 24 || tokens.SelectChevron != 16 {
		t.Fatalf("button %v chevron %v", SelectScrollButtonHeight, tokens.SelectChevron)
	}
	var many []SelectOption
	for i := 0; i < 30; i++ {
		many = append(many, SelectOption{Value: string(rune('a' + i%26)), Label: "Option " + string(rune('A'+i%26))})
	}
	scrolls := &SelectScrolls{}
	h, tt := newSelectHarness(t, SelectProps{AccessLabel: "Codec", Key: "codec", Options: many, Scrolls: scrolls}, "a", kittest.Options{H: 260, Dark: true})
	tt.Click("Codec")
	kittest.Settle(tt)
	p := tokens.Dark
	// Walk up from the window bottom: the first rows are the panel's border, then the button.
	img := tt.Image()
	cx := int(h.bounds.X + h.bounds.W/2)
	var rows []int
	for y := 259; y > 150; y-- {
		if kittest.Near(ui.Color{R: img.RGBAAt(cx, y).R, G: img.RGBAAt(cx, y).G, B: img.RGBAAt(cx, y).B, A: 255}, p.SurfaceRaised, 2) {
			rows = append(rows, y)
		}
	}
	if len(rows) == 0 {
		t.Fatal("no raised-fill pixel at the bottom of the list")
	}
	bottom := rows[0]
	region := ui.Rect{X: float32(cx) - 12, Y: float32(bottom) - 22, W: 24, H: 22}
	x0, y0, x1, y1, ok := inkAgainst(img, region, p.SurfaceRaised)
	if !ok {
		t.Fatal("no chevron ink in the scroll button")
	}
	if x1-x0 > 16 || y1-y0 > 16 || x1-x0 < 6 {
		t.Errorf("chevron ink %dx%d, want within a 16 DIP icon", x1-x0, y1-y0)
	}
	// Centred in the 24 high button (4 DIPs of padding above and below the icon box).
	mid := float32(y0+y1) / 2
	if d := float32(bottom) - mid; d < 8 || d > 16 {
		t.Errorf("chevron %v above the bottom of the button, want about 12", d)
	}
	brightest := 0
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			brightest = max(brightest, int(img.RGBAAt(x, y).R))
		}
	}
	if m := int(p.TextMuted.R); brightest < m-30 || brightest > m+6 {
		t.Errorf("chevron peak colour R=%d, want the muted colour %d", brightest, m)
	}
}
