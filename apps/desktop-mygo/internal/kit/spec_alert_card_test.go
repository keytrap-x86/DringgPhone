package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/tokens"
)

// B-48 and B-49: the error alert and the warning keep 20 DIPs
// below them, with their own soft fill and border drawn on the box.
func TestAlertOverridesMarginAndColours(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := palette(dark)
		for _, c := range []struct {
			id         string
			v          AlertVariant
			bg, border ui.Color
		}{
			{"B-48 error alert", AlertError, p.DangerSoft, p.DangerBorder},
			{"B-49 warning", AlertWarning, p.WarningSoft, p.WarningBorder},
		} {
			var first, second ui.Rect
			tt := bsurface(t, kittest.Options{Dark: dark, W: 480, H: 300}, func(ctx *ui.Context) {
				first = Alert(ctx, AlertProps{Variant: c.v, Title: "Titre", Description: "Texte.", MarginBottom: 20, Key: "1"}).Bounds()
				second = Alert(ctx, AlertProps{Variant: AlertDefault, Title: "Suivant", Key: "2"}).Bounds()
			})
			if g := second.Y - (first.Y + first.H); g != 20 {
				t.Errorf("dark=%v %s: %v below, want 20", dark, c.id, g)
			}
			if got := kittest.Pixel(tt, first.X+first.W-8, first.Y+first.H/2); !kittest.Near(got, c.bg, 2) {
				t.Errorf("dark=%v %s: fill %+v, want %+v", dark, c.id, got, c.bg)
			}
			if got := kittest.Pixel(tt, first.X+first.W/2, first.Y); !kittest.Near(got, c.border, 4) {
				t.Errorf("dark=%v %s: border %+v, want %+v", dark, c.id, got, c.border)
			}
		}
	}
}

// B-54: title 14 / 600 on a 14 DIP line, description 14/20 in the muted colour,
// 6 DIPs between them, 24 DIPs of side padding.
func TestCardTitleAndDescriptionStyle(t *testing.T) {
	if tokens.CardTitle.Size != 14 || tokens.CardTitle.Weight != 600 || tokens.CardDescription.Size != 14 || tokens.CardDescription.Weight != 400 {
		t.Fatalf("styles %+v %+v", tokens.CardTitle, tokens.CardDescription)
	}
	for _, dark := range []bool{false, true} {
		p := palette(dark)
		var title, desc ui.Rect
		tt := bsurface(t, kittest.Options{Dark: dark, W: 480, H: 200}, func(c *ui.Context) {
			Card(c, CardProps{}, func() {
				CardHeader(c, CardHeaderProps{}, func() {
					title = CardTitle(c, "MMMM").Bounds()
					desc = CardDescription(c, "MMMM").Bounds()
				})
			})
		})
		if title.H != 14 || desc.H != 20 || desc.Y-(title.Y+title.H) != 6 {
			t.Errorf("dark=%v: title %v desc %v gap %v, want 14 / 20 / 6", dark, title.H, desc.H, desc.Y-(title.Y+title.H))
		}
		// Ink: the title reaches the text colour, the description only the muted one.
		img := tt.Image()
		extreme := func(r ui.Rect) int { // most contrasting red value against the card fill
			best, fill := int(p.SurfaceRaised.R), int(p.SurfaceRaised.R)
			for y := int(r.Y); y < int(r.Y+r.H); y++ {
				for x := int(r.X); x < int(r.X+r.W); x++ {
					if v := int(img.RGBAAt(x, y).R); absInt(v-fill) > absInt(best-fill) {
						best = v
					}
				}
			}
			return best
		}
		if got, want := extreme(title), int(p.Text.R); absInt(got-want) > 14 {
			t.Errorf("dark=%v: title ink R=%d, want the text colour %d", dark, got, want)
		}
		if got, want := extreme(desc), int(p.TextMuted.R); absInt(got-want) > 14 {
			t.Errorf("dark=%v: description ink R=%d, want the muted colour %d", dark, got, want)
		}
	}
}

func absInt(a int) int {
	if a < 0 {
		return -a
	}
	return a
}
