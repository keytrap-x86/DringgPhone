package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

func TestAlertLooks(t *testing.T) {
	light, dark := theme.ForPalette(false, false), theme.ForPalette(true, false)
	l := AlertLook(light, AlertDefault)
	if l.Background != ui.Hex("#ffffff") || l.Title != ui.Hex("#0c0a09") || l.Description != ui.Hex("#6b645e") || l.Border != ui.Hex("#e7e5e4") {
		t.Errorf("default light %+v", l)
	}
	l = AlertLook(dark, AlertDefault)
	if l.Background != ui.Hex("#1a1a1a") || l.Title != ui.Hex("#f5f5f5") || l.Description != ui.Hex("#a3a3a3") {
		t.Errorf("default dark %+v", l)
	}
	l = AlertLook(light, AlertDestructive)
	if l.Background != ui.Hex("#ffffff") || l.Border != ui.Hex("#e7e5e4") || l.Foreground != light.P.Danger || l.Title != light.P.Danger || l.Description != light.P.Danger.Alpha(tokens.AlertDestructiveDescriptionAlpha) {
		t.Errorf("destructive light %+v", l)
	}
	l = AlertLook(dark, AlertDestructive)
	if l.Background != ui.Hex("#1a1a1a") || l.Foreground != dark.P.Danger || l.Title != dark.P.Danger || l.Description != dark.P.Danger.Alpha(tokens.AlertDestructiveDescriptionAlpha) {
		t.Errorf("destructive dark %+v", l)
	}
	l = AlertLook(light, AlertError)
	if l.Background != ui.Hex("#fff3f4") || l.Border != ui.Hex("#edcbd1") || l.Foreground != light.P.Danger || l.Title != light.P.Danger || l.Description != light.P.Danger.Alpha(tokens.AlertDestructiveDescriptionAlpha) {
		t.Errorf("error light %+v", l)
	}
	l = AlertLook(dark, AlertError)
	if l.Background != ui.Hex("#493139") || l.Border != ui.Hex("#a16a76") || l.Foreground != dark.P.Danger || l.Title != dark.P.Danger || l.Description != dark.P.Danger.Alpha(tokens.AlertDestructiveDescriptionAlpha) {
		t.Errorf("error dark %+v", l)
	}
	for _, darkMode := range []bool{false, true} {
		hcEnv := theme.Env{Dark: darkMode, P: tokens.PaletteFor(darkMode, true), HighContrast: true}
		for _, v := range []AlertVariant{AlertDestructive, AlertError} {
			l = AlertLook(hcEnv, v)
			if l.Foreground != hcEnv.P.Danger || l.Title != hcEnv.P.Danger || l.Description != hcEnv.P.Danger {
				t.Errorf("high-contrast dark=%v variant=%v: got %+v, want full-opacity Danger %+v", darkMode, v, l, hcEnv.P.Danger)
			}
			if v == AlertError && l.Border != hcEnv.P.Danger {
				t.Errorf("high-contrast dark=%v error border %+v, want %+v", darkMode, l.Border, hcEnv.P.Danger)
			}
		}
	}
	l = AlertLook(light, AlertWarning)
	if l.Background != ui.Hex("#fff8e9") || l.Border != ui.Hex("#ead8b0") || l.Title != ui.Hex("#8a601b") {
		t.Errorf("warning %+v", l)
	}
}

func TestAlertGeometry(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var a ui.Rect
		tt := bsurface(t, kittest.Options{Dark: dark, W: 480, H: 300}, func(c *ui.Context) {
			a = Alert(c, AlertProps{Icon: IconCircleAlert, Title: "Titre court", Description: "Une description.", Key: "a"}).Bounds()
		})
		// 1 border + 12 padding above, title 20, gap 2, description 14*1.625 = 22.75, 12 + 1 below.
		want := float32(1 + 12 + 20 + 2 + 22.75 + 12 + 1)
		if a.H < want-1.5 || a.H > want+1.5 {
			t.Errorf("dark=%v alert height %v, want about %v", dark, a.H, want)
		}
		if got := kittest.Pixel(tt, a.X+a.W-8, a.Y+a.H/2); !kittest.Near(got, palette(dark).SurfaceRaised, 2) {
			t.Errorf("dark=%v alert fill %+v", dark, got)
		}
		if _, ok := tt.Access("Titre court"); !ok {
			t.Error("alert has no accessible name")
		}
	}
}

func TestAlertIconColumn(t *testing.T) {
	var withIcon, without, p1, p2 ui.Rect
	bsurface(t, kittest.Options{W: 480, H: 300}, func(c *ui.Context) {
		withIcon = Alert(c, AlertProps{Icon: IconCircleAlert, Title: "Titre", Key: "1",
			Body: func() { p1 = ui.Box(c).Size(1, 1).Bounds() }}).Bounds()
		without = Alert(c, AlertProps{Title: "Titre", Key: "2",
			Body: func() { p2 = ui.Box(c).Size(1, 1).Bounds() }}).Bounds()
	})
	// Border 1 + padding 16, then the 16 DIP icon and the 12 DIP gap.
	if d := p1.X - withIcon.X; d != 1+16+16+12 {
		t.Errorf("text offset with icon %v, want 45", d)
	}
	if d := p2.X - without.X; d != 1+16 {
		t.Errorf("text offset without icon %v, want 17", d)
	}
}

func TestAlertTitleClampsToOneLine(t *testing.T) {
	var short, long ui.Rect
	bsurface(t, kittest.Options{W: 300, H: 300}, func(c *ui.Context) {
		short = Alert(c, AlertProps{Title: "Court", Key: "s"}).Bounds()
		long = Alert(c, AlertProps{Title: "Un titre extrêmement long qui ne tient pas sur une seule ligne de l'alerte étroite", Key: "l"}).Bounds()
	})
	if short.H != long.H {
		t.Errorf("a long title must stay on one line: %v vs %v", short.H, long.H)
	}
}

func TestAlertNarrowDescriptionWraps(t *testing.T) {
	var a ui.Rect
	bsurface(t, kittest.Options{W: 480, H: 300}, func(c *ui.Context) {
		a = Alert(c, AlertProps{Title: "Erreur", Variant: AlertError, MarginBottom: 20,
			Description: "Ceci est une description beaucoup trop longue pour tenir sur une seule ligne dans une fenêtre de quatre cent quatre-vingts DIP de large."}).Bounds()
	})
	if a.H < 1+12+20+2+2*22+12+1-2 {
		t.Errorf("description should wrap onto several lines: %v high", a.H)
	}
	if a.X+a.W > 480 {
		t.Errorf("alert overflows: %+v", a)
	}
}
