package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// bsurface renders body on the theme surface, left aligned with 24 DIPs of
// room, and returns the Tester. Shared by the tests of card, badge, alert,
// notice, band, listrow, separator and scroll.
func bsurface(t *testing.T, o kittest.Options, body func(c *ui.Context)) *ui.Tester {
	t.Helper()
	return kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		ui.Column(c).Fill().Padding(24).AlignItems(ui.Start).Background(env.P.Surface).Children(func() { body(c) })
	}, o)
}

func palette(dark bool) *tokens.Palette {
	if dark {
		return &tokens.Dark
	}
	return &tokens.Light
}

func TestCardBoxes(t *testing.T) {
	cases := []struct {
		v    CardVariant
		want CardBox
	}{
		{CardDefault, CardBox{PaddingY: 24, Gap: 24, Side: 24, Shadow: true}},
		{CardSettings, CardBox{PaddingY: 21, Gap: 18, Side: 21}},
		{CardFlush, CardBox{Side: 24, Clip: true}},
		{CardControls, CardBox{PaddingY: 20, Side: 24, Shadow: true}},
		{CardRates, CardBox{PaddingY: 24, Gap: 16, Side: 24, MarginTop: 18, Shadow: true}},
	}
	for _, c := range cases {
		if got := CardBoxOf(c.v); got != c.want {
			t.Errorf("variant %d: %+v, want %+v", c.v, got, c.want)
		}
	}
}

func TestCardMeasuredParts(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var card, title, desc, content, footer ui.Rect
		tt := bsurface(t, kittest.Options{Dark: dark, W: 480, H: 400}, func(c *ui.Context) {
			e := Card(c, CardProps{Label: "Carte"}, func() {
				CardHeader(c, CardHeaderProps{Action: func() {
					Badge(c, BadgeProps{Label: "Action"})
				}}, func() {
					title = CardTitle(c, "Titre").Bounds()
					desc = CardDescription(c, "Description").Bounds()
				})
				CardContent(c, CardDefault, func() { content = Text(c, "Contenu", tokens.Body).Bounds() })
				CardFooter(c, CardDefault, func() { footer = Text(c, "Pied", tokens.Body).Bounds() })
			})
			card = e.Bounds()
		})
		p := palette(dark)
		// Border (1) + side padding (24) before the title; 24 on top.
		if got := title.X - card.X; got != 25 {
			t.Errorf("dark=%v title x offset %v, want 25", dark, got)
		}
		if got := title.Y - card.Y; got != 25 {
			t.Errorf("dark=%v title y offset %v, want 25", dark, got)
		}
		if got := content.X - card.X; got != 25 {
			t.Errorf("dark=%v content x offset %v, want 25", dark, got)
		}
		// 6 DIP gap between title and description; 24 DIP between header, content and footer.
		if g := desc.Y - (title.Y + title.H); g != 6 {
			t.Errorf("dark=%v title/description gap %v, want 6", dark, g)
		}
		if g := footer.Y - (content.Y + content.H); g != 24 {
			t.Errorf("dark=%v content/footer gap %v, want 24", dark, g)
		}
		// Title line height 1 of 14; description 20.
		if title.H != 14 || desc.H != 20 {
			t.Errorf("dark=%v title %v / description %v high, want 14 / 20", dark, title.H, desc.H)
		}
		// The footer ends 24 + 1 above the card's bottom edge.
		if g := card.Y + card.H - (footer.Y + footer.H); g != 25 {
			t.Errorf("dark=%v bottom padding %v, want 25", dark, g)
		}
		if got := kittest.Pixel(tt, card.X+12, card.Y+card.H/2); !kittest.Near(got, p.SurfaceRaised, 2) {
			t.Errorf("dark=%v card fill %+v, want %+v", dark, got, p.SurfaceRaised)
		}
		if got := kittest.Pixel(tt, card.X+card.W/2, card.Y); !kittest.Near(got, p.Border, 3) {
			t.Errorf("dark=%v card border %+v, want %+v", dark, got, p.Border)
		}
		if _, ok := tt.Access("Carte"); !ok {
			t.Error("card group is not named")
		}
	}
}

func TestCardAction(t *testing.T) {
	var card, act ui.Rect
	bsurface(t, kittest.Options{W: 480, H: 300}, func(c *ui.Context) {
		e := Card(c, CardProps{Variant: CardSettings}, func() {
			CardHeader(c, CardHeaderProps{Variant: CardSettings, Action: func() {
				act = CardAction(c, func() { Text(c, "Plus", tokens.Body) }).Bounds()
			}}, func() { CardTitle(c, "Titre") })
		})
		card = e.Bounds()
	})
	// The action sits at the right edge, inside the 21 DIP side padding and the border.
	if g := card.X + card.W - (act.X + act.W); g < 21.99 || g > 22.01 {
		t.Errorf("action right inset %v, want 22", g)
	}
}

func TestCardFlushHasNoPadding(t *testing.T) {
	var card, inner ui.Rect
	bsurface(t, kittest.Options{W: 480, H: 300}, func(c *ui.Context) {
		e := Card(c, CardProps{Variant: CardFlush}, func() {
			inner = ui.Box(c).Height(40).Background(tokens.Light.Accent).Bounds()
		})
		card = e.Bounds()
	})
	if inner.Y-card.Y != 1 || card.H != 42 { // the 1 DIP border takes room, no padding
		t.Errorf("flush card: inner at %v, card %v high (want 1, 42)", inner.Y-card.Y, card.H)
	}
}

func TestCardNarrowWindow(t *testing.T) {
	var card, desc ui.Rect
	bsurface(t, kittest.Options{W: 360, H: 400}, func(c *ui.Context) {
		card = Card(c, CardProps{}, func() {
			CardHeader(c, CardHeaderProps{}, func() {
				CardTitle(c, "Un titre de carte")
				desc = CardDescription(c, "Une description assez longue pour qu'elle passe sur plusieurs lignes dans une fenêtre étroite de test").Bounds()
			})
		}).Bounds()
	})
	if desc.H < 40 {
		t.Errorf("description should wrap in 360: %v high", desc.H)
	}
	if card.X+card.W > 360 {
		t.Errorf("card overflows the window: %+v", card)
	}
}
