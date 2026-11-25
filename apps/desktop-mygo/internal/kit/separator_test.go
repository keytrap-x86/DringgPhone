package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
)

func TestSeparatorSolid(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var h, v ui.Rect
		tt := bsurface(t, kittest.Options{Dark: dark, W: 300, H: 200}, func(c *ui.Context) {
			ui.Column(c).Width(200).Children(func() {
				h = Separator(c, SeparatorProps{Label: "Séparateur"}).Bounds()
			})
			ui.Row(c).Height(40).Children(func() {
				v = Separator(c, SeparatorProps{Vertical: true}).Bounds()
			})
		})
		if h.H != 1 || h.W != 200 {
			t.Errorf("horizontal rule %+v, want 200x1", h)
		}
		if v.W != 1 || v.H != 40 {
			t.Errorf("vertical rule %+v, want 1x40", v)
		}
		want := palette(dark).Border
		if got := kittest.Pixel(tt, h.X+50, h.Y); !kittest.Near(got, want, 2) {
			t.Errorf("dark=%v rule color %+v, want %+v", dark, got, want)
		}
		if _, ok := tt.Access("Séparateur"); !ok {
			t.Error("labelled separator is not exposed")
		}
	}
}

func TestSeparatorDashedDrawsGaps(t *testing.T) {
	var r ui.Rect
	tt := bsurface(t, kittest.Options{W: 300, H: 100}, func(c *ui.Context) {
		ui.Column(c).Width(200).Children(func() {
			r = Separator(c, SeparatorProps{Dashed: true}).Bounds()
		})
	})
	if r.H != 1 || r.W != 200 {
		t.Fatalf("dashed rule %+v", r)
	}
	border, surface := palette(false).Border, palette(false).Surface
	var ink, gap int
	for x := r.X; x < r.X+r.W; x++ {
		got := kittest.Pixel(tt, x, r.Y)
		switch {
		case kittest.Near(got, border, 4):
			ink++
		case kittest.Near(got, surface, 4):
			gap++
		}
	}
	if ink < 40 || gap < 20 {
		t.Errorf("dashed rule should alternate ink and gaps: %d ink, %d gap pixels", ink, gap)
	}
}

func TestRuleSides(t *testing.T) {
	var top, bottom ui.Rect
	var inTop, inBottom ui.Rect
	bsurface(t, kittest.Options{W: 300, H: 200}, func(c *ui.Context) {
		env := theme.Of(c)
		top = Rule(ui.Column(c).Width(100), env, RuleTop, false).Padding(10).Children(func() {
			inTop = ui.Box(c).Size(10, 10).Bounds()
		}).Bounds()
		bottom = Rule(ui.Column(c).Width(100), env, RuleBottom, true).Padding(10).Children(func() {
			inBottom = ui.Box(c).Size(10, 10).Bounds()
		}).Bounds()
	})
	if inTop.Y-top.Y != 11 || top.H != 31 {
		t.Errorf("top rule takes room above: content at %v, box %v high", inTop.Y-top.Y, top.H)
	}
	if inBottom.Y-bottom.Y != 10 || bottom.H != 31 {
		t.Errorf("bottom rule takes room below: content at %v, box %v high", inBottom.Y-bottom.Y, bottom.H)
	}
}
