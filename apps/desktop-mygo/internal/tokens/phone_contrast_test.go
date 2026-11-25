package tokens

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

// luminance is the WCAG 2.x relative luminance of an opaque color.
func luminance(c ui.Color) float64 {
	f := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*f(c.R) + 0.7152*f(c.G) + 0.0722*f(c.B)
}

// contrast is the WCAG contrast ratio of fg over bg; a translucent fg is
// composited over bg first, as the screen shows it.
func contrast(fg, bg ui.Color) float64 {
	fg = fg.Over(bg)
	a, b := luminance(fg), luminance(bg)
	if a < b {
		a, b = b, a
	}
	return (a + 0.05) / (b + 0.05)
}

// TestCallTokenContrast checks WCAG AA for every text pair and glyph pair the
// call components draw, in both themes (and the high-contrast variants):
// 4.5:1 for text, 3:1 for large text, UI glyphs and focus-relevant shapes.
func TestCallTokenContrast(t *testing.T) {
	type pair struct {
		name   string
		fg, bg ui.Color
		min    float64
	}
	for _, tc := range []struct {
		name string
		p    *Palette
	}{{"light", &Light}, {"dark", &Dark}, {"light-hc", &LightContrast}, {"dark-hc", &DarkContrast}} {
		p := tc.p
		pairs := []pair{
			{"on-success on success-solid", p.OnSuccess, p.SuccessSolid, 4.5},
			{"on-success on success-solid hover 90%", p.OnSuccess, p.SuccessSolid.Alpha(0.9).Over(p.Surface), 4.5},
			{"on-danger on danger-solid", p.OnDanger, p.DangerSolid, 4.5},
			{"on-danger on danger-solid hover 90%", p.OnDanger, p.DangerSolid.Alpha(0.9).Over(p.Surface), 4.5},
			{"success-solid on surface (glyph)", p.SuccessSolid, p.Surface, 3},
			{"danger-solid on surface (glyph)", p.DangerSolid, p.Surface, 3},
			{"call-live text on its tint", p.CallLive, p.CallLiveSoft, 4.5},
			{"call-held text on its tint", p.CallHeld, p.CallHeldSoft, 4.5},
			{"call-ringing text on its tint", p.CallRinging, p.CallRingingSoft, 4.5},
			{"call-ended text on its tint", p.CallEnded, p.CallEndedSoft, 4.5},
			{"call-live on surface", p.CallLive, p.Surface, 4.5},
			{"call-held on surface", p.CallHeld, p.Surface, 4.5},
			{"call-ringing on surface", p.CallRinging, p.Surface, 4.5},
			{"call-ended on surface", p.CallEnded, p.Surface, 4.5},
			{"call-ringing border on surface (UI shape)", p.CallRingingBorder, p.Surface, 3},
		}
		for _, c := range pairs {
			min := c.min
			if got := contrast(c.fg, c.bg); got < min {
				t.Errorf("%s: %s: %.2f:1, want >= %.1f:1", tc.name, c.name, got, min)
			}
		}
	}
}

// TestSuccessSolidValues pins the two solid pairs (docs/ui-spec.md 9).
func TestSuccessSolidValues(t *testing.T) {
	if Light.SuccessSolid != ui.Hex("#236e4e") || Light.OnSuccess != ui.Hex("#ffffff") {
		t.Errorf("light success pair %+v %+v", Light.SuccessSolid, Light.OnSuccess)
	}
	if Dark.SuccessSolid != ui.Hex("#8dd7ae") || Dark.OnSuccess != ui.Hex("#0f2a1c") {
		t.Errorf("dark success pair %+v %+v", Dark.SuccessSolid, Dark.OnSuccess)
	}
	if Light.CallLive != Light.Success || Dark.CallHeld != Dark.Warning || Dark.CallRinging != Dark.Info || Light.CallRinging != Light.Accent {
		t.Error("call tints must alias the success, warning, accent and info tokens")
	}
}

func TestPhoneMetrics(t *testing.T) {
	if NavRailWidth != 56 || NavRailWidthLabels != 176 || NavBottomHeight != 56 {
		t.Errorf("nav metrics %v %v %v", NavRailWidth, NavRailWidthLabels, NavBottomHeight)
	}
	if KeyCompactWidth != 72 || KeyCompactHeight != 56 || KeyRoomyWidth != 88 || KeyWideWidth != 96 || KeyWideHeight != 64 {
		t.Error("dial key sizes")
	}
	if 3*KeyCompactWidth+2*KeyGap > 320-2*16 {
		t.Error("three compact keys must fit the 320 DIP minimum window with 16 DIP gutters")
	}
	if WindowControlWinW != 46 || WindowControlWinH != 31 || WindowControlLinuxW != 32 || WindowControlLinuxH != 28 {
		t.Error("window control sizes")
	}
	if MotionFlash.Milliseconds() != 180 {
		t.Errorf("flash %v", MotionFlash)
	}
}
