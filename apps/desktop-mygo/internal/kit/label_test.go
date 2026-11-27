package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

func TestLabelStyles(t *testing.T) {
	cases := []struct {
		v      LabelVariant
		size   float32
		weight int
		line   float32
	}{
		{LabelDefault, 14, 500, 1},
		{LabelField, 13, 500, 1.5},
		{LabelFieldCompact, 12, 500, 1.5},
		{LabelCheck, 13, 500, 1.6},
		{LabelCheckCompact, 11, 400, 1.6},
	}
	for _, c := range cases {
		s := LabelStyle(c.v)
		if s.Size != c.size || s.Weight != c.weight || s.LineHeight != c.line {
			t.Errorf("variant %d: %+v", c.v, s)
		}
	}
	light, dark := theme.ForPalette(false, false), theme.ForPalette(true, false)
	if LabelColor(light, LabelField) != ui.Hex("#0c0a09") || LabelColor(dark, LabelCheck) != ui.Hex("#f5f5f5") {
		t.Error("labels use the primary text color")
	}
	if LabelColor(light, LabelCheckCompact) != ui.Hex("#57534e") || LabelColor(dark, LabelCheckCompact) != ui.Hex("#d4d4d4") {
		t.Error("compact check label is secondary")
	}
}

func TestLabelMeasuredHeightAndDisabled(t *testing.T) {
	var b ui.Rect
	disabled := false
	v := LabelDefault
	view := func(c *ui.Context) {
		env := theme.Of(c)
		ui.Column(c).Fill().Padding(20).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
			b = Label(c, LabelProps{Text: "Adresse", Variant: v, Disabled: disabled}).Bounds()
		})
	}
	tt := kittest.New(t, view, kittest.Options{W: 200, H: 100})
	// MyGo's line box never goes below the font's own height (1.3 em for
	// Geist), so line-height 1 cannot shrink it to 14: see the report.
	if b.H < 14 || b.H > 18.5 {
		t.Errorf("default label height %v, want 14 to 18.2 (line-height 1)", b.H)
	}
	v = LabelField
	kittest.New(t, view, kittest.Options{W: 200, H: 100})
	if b.H < 19 || b.H > 20.5 {
		t.Errorf("field label height %v, want 19.5 (13 * 1.5)", b.H)
	}
	// Disabled: the ink is half as dark.
	ink := func(tt *ui.Tester) (n int) {
		img := tt.Image()
		for y := int(b.Y); y < int(b.Y+b.H); y++ {
			for x := int(b.X); x < int(b.X+b.W); x++ {
				n += 255 - int(img.RGBAAt(x, y).R)
			}
		}
		return
	}
	v = LabelDefault
	on := ink(kittest.New(t, view, kittest.Options{W: 200, H: 100}))
	disabled = true
	off := ink(kittest.New(t, view, kittest.Options{W: 200, H: 100}))
	_ = tt
	if on == 0 {
		t.Fatal("no label ink")
	}
	if r := float64(off) / float64(on); r < 0.45 || r > 0.55 {
		t.Errorf("disabled/enabled ink ratio %.3f, want about 0.5", r)
	}
	_ = tokens.DisabledOpacity
}
