package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
)

const longButtonLabel = "Utiliser Dringg Phone pour les liens d'appel"

func wrapButtonRect(t *testing.T, wrap bool, label string, avail float32, o kittest.Options) (ui.Rect, *ui.Tester) {
	t.Helper()
	var r ui.Rect
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		ui.Column(c).Fill().Padding(16).Background(env.P.Surface).Children(func() {
			ui.Column(c.Key("box")).Width(avail).AlignItems(ui.Start).Children(func() {
				r = Button(c, ButtonProps{Key: "b", Label: label, Variant: VariantOutline, Wrap: wrap}).Bounds()
			})
		})
	}, o)
	kittest.Settle(tt)
	return r, tt
}

// Wrap lets a long label take several lines: the button stays inside the room its parent gives it, grows in height, and
// the default (no Wrap) stays one line at the size's height.
func TestButtonWrapGrowsInHeightAndStaysInsideItsParent(t *testing.T) {
	for _, w := range []float32{256, 296, 320} {
		one, _ := wrapButtonRect(t, false, longButtonLabel, w, kittest.Options{W: 360, H: 300})
		many, _ := wrapButtonRect(t, true, longButtonLabel, w, kittest.Options{W: 360, H: 300})
		if one.H != 36 {
			t.Errorf("w=%v: the default button is %.1f high, want 36", w, one.H)
		}
		if many.W > w+0.5 {
			t.Errorf("w=%v: the wrapping button is %.1f wide, wider than its parent", w, many.W)
		}
		if one.W > w && many.H <= one.H+10 {
			t.Errorf("w=%v: a label too long for one line (%.0f wide) did not wrap: height %.1f", w, one.W, many.H)
		}
	}
	// a short label keeps the size's height and its natural width
	short, _ := wrapButtonRect(t, true, "OK", 256, kittest.Options{W: 360, H: 300})
	def, _ := wrapButtonRect(t, false, "OK", 256, kittest.Options{W: 360, H: 300})
	if short.H != def.H || short.W != def.W {
		t.Errorf("a short label changes the box with Wrap: %+v vs %+v", short, def)
	}
}

// Every line of a wrapped label is inside the button (nothing clipped), in both themes, and the button still clicks.
func TestButtonWrapKeepsAllLinesInsideAndClicks(t *testing.T) {
	for _, dark := range []bool{false, true} {
		clicked := false
		tt := kittest.New(t, func(c *ui.Context) {
			env := theme.Of(c)
			c.SetTheme(theme.Build(env.Dark, c.Preferences()))
			ui.Column(c).Fill().Padding(16).Background(env.P.Surface).Children(func() {
				ui.Column(c.Key("box")).Width(240).AlignItems(ui.Start).Children(func() {
					if Button(c, ButtonProps{Key: "b", Label: longButtonLabel, Variant: VariantOutline, Wrap: true}).Clicked() {
						clicked = true
					}
				})
			})
		}, kittest.Options{W: 360, H: 300, Dark: dark})
		kittest.Settle(tt)
		btn, _ := tt.Access(longButtonLabel)
		txt, ok := tt.Find(longButtonLabel)
		if !ok {
			t.Fatal("label not found")
		}
		if txt.Y < btn.Bounds.Y || txt.Y+txt.H > btn.Bounds.Y+btn.Bounds.H+0.5 || txt.X < btn.Bounds.X || txt.X+txt.W > btn.Bounds.X+btn.Bounds.W+0.5 {
			t.Errorf("dark=%v: the label %+v is not inside the button %+v", dark, txt, btn.Bounds)
		}
		if txt.H < 2*20-1 {
			t.Errorf("dark=%v: the label is %.1f high, expected two or more lines", dark, txt.H)
		}
		if err := tt.Click(longButtonLabel); err != nil || !clicked {
			t.Errorf("dark=%v: the button did not click (%v)", dark, err)
		}
		kittest.AssertAllNamed(t, tt)
	}
}
