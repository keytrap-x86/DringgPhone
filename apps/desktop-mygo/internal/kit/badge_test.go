package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
)

func TestBadgeLooks(t *testing.T) {
	light, dark := theme.ForPalette(false, false), theme.ForPalette(true, false)
	cases := []struct {
		name           string
		env            theme.Env
		v              BadgeVariant
		bg, fg, border ui.Color
	}{
		{"default light", light, BadgeDefault, ui.Hex("#013dc4"), ui.Hex("#ffffff"), ui.Transparent},
		{"default dark", dark, BadgeDefault, ui.Hex("#ffffff"), ui.Hex("#013dc4"), ui.Transparent},
		{"secondary light", light, BadgeSecondary, ui.Hex("#f5f5f4"), ui.Hex("#57534e"), ui.Transparent},
		{"secondary dark", dark, BadgeSecondary, ui.Hex("#242424"), ui.Hex("#d4d4d4"), ui.Transparent},
		{"destructive light", light, BadgeDestructive, ui.Hex("#c52c43"), ui.Hex("#ffffff"), ui.Transparent},
		{"destructive dark 70%", dark, BadgeDestructive, ui.Hex("#c52c43").Alpha(0.7), ui.Hex("#ffffff"), ui.Transparent},
		{"outline light", light, BadgeOutline, ui.Transparent, ui.Hex("#0c0a09"), ui.Hex("#e7e5e4")},
		{"outline dark", dark, BadgeOutline, ui.Transparent, ui.Hex("#f5f5f5"), ui.Hex("#393939")},
		{"status", light, BadgeStatus, ui.Transparent, ui.Hex("#57534e"), ui.Hex("#e7e5e4")},
		{"status active", light, BadgeStatusActive, ui.Hex("#f5f5f4"), ui.Hex("#013dc4"), ui.Hex("#013dc4")},
		{"privacy", dark, BadgePrivacy, ui.Hex("#242424"), ui.Hex("#f5f5f5"), ui.Hex("#393939")},
	}
	for _, c := range cases {
		l := BadgeLook(c.env, c.v)
		if l.Background != c.bg || l.Foreground != c.fg || l.Border != c.border {
			t.Errorf("%s: %+v", c.name, l)
		}
	}
}

func TestBadgeSizesAndPixels(t *testing.T) {
	cases := []struct {
		name string
		v    BadgeVariant
		h    float32
	}{
		{"default", BadgeDefault, 22}, // 16 line + 2+2 padding + 2 border
		{"outline", BadgeOutline, 22},
		{"privacy", BadgePrivacy, 6 + 6 + 16 + 2},
		{"status", BadgeStatus, 7 + 7 + 16 + 2},
	}
	for _, dark := range []bool{false, true} {
		for _, c := range cases {
			var r ui.Rect
			tt := bsurface(t, kittest.Options{Dark: dark}, func(ctx *ui.Context) {
				r = Badge(ctx, BadgeProps{Label: "En ligne", Variant: c.v}).Bounds()
			})
			if r.H != c.h {
				t.Errorf("%s dark=%v: height %v, want %v", c.name, dark, r.H, c.h)
			}
			if r.W > 140 || r.W < 40 {
				t.Errorf("%s dark=%v: width %v should fit the content", c.name, dark, r.W)
			}
			if c.v == BadgeDefault {
				// Inside the padding, left of the text.
				if got := kittest.Pixel(tt, r.X+4, r.Y+r.H/2); !kittest.Near(got, palette(dark).Accent, 2) {
					t.Errorf("default dark=%v fill %+v", dark, got)
				}
			}
		}
	}
}

func TestBadgeRadius(t *testing.T) {
	var r ui.Rect
	tt := bsurface(t, kittest.Options{}, func(c *ui.Context) {
		r = Badge(c, BadgeProps{Label: "Prêt"}).Bounds()
	})
	// The corner pixel is rounded off (surface shows), the middle of the edge is filled.
	if got := kittest.Pixel(tt, r.X, r.Y); !kittest.Near(got, palette(false).Surface, 12) {
		t.Errorf("corner %+v should be the surface", got)
	}
	if got := kittest.Pixel(tt, r.X+10, r.Y+1); !kittest.Near(got, palette(false).Accent, 3) {
		t.Errorf("top edge %+v should be filled", got)
	}
}

func TestBadgeStatusWrapsAndCaps(t *testing.T) {
	long := "Cet ordinateur est prêt à recevoir des connexions depuis un autre appareil du réseau local sans autre réglage"
	var r, one ui.Rect
	bsurface(t, kittest.Options{W: 480}, func(c *ui.Context) {
		r = Badge(c, BadgeProps{Label: long, Variant: BadgeStatus}).Bounds()
		one = Badge(c, BadgeProps{Label: long, Variant: BadgeDefault}).Bounds()
	})
	if r.W > 310 {
		t.Errorf("status badge %v wide, max 310", r.W)
	}
	if r.H < 40 {
		t.Errorf("status badge should wrap onto lines: %v high", r.H)
	}
	if one.H != 22 {
		t.Errorf("ordinary badge keeps one line: %v high", one.H)
	}
}

func TestBadgeNarrowWindow(t *testing.T) {
	var r ui.Rect
	bsurface(t, kittest.Options{W: 200}, func(c *ui.Context) {
		r = Badge(c, BadgeProps{Label: "Sur ce poste", Variant: BadgePrivacy, Icon: IconShieldCheck}).Bounds()
	})
	if r.X+r.W > 200 {
		t.Errorf("badge overflows 200: %+v", r)
	}
}
