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

// TestCallTokenContrast checks WCAG AA for the pairs of TOKENS the call and
// phone components draw, in light, dark and both high-contrast palettes: 4.5:1
// for text, 3:1 for large text, UI glyphs and focus-relevant shapes. It covers
// the solid call pairs, the call tones on their tints, the focus outline (the
// accent) against every surface it can sit on, the avatar tones under their
// initials and the success text colour kept for text and tints. What the
// components compose from the tokens (the key flash fill, the chip, segmented
// and nav fills, hover and selected states) is checked in the kit package by
// TestPhoneLookContrast; disabled states are exempt and listed there by
// TestPhoneContrastExemptions.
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
			// The focus outline of the solid call buttons, of the segmented control, the nav bar and
			// the chip is the full accent: against the surface and the muted fills it sits on.
			{"focus outline (accent) on surface", p.Accent, p.Surface, 3},
			{"focus outline (accent) on surface-muted", p.Accent, p.SurfaceMuted, 3},
			{"focus outline (accent) on hover fill", p.Accent, p.Hover, 3},
			// Success as text and as a tint (Dark.Success need not equal the solid).
			{"success text on surface", p.Success, p.Surface, 4.5},
			{"success text on its tint", p.Success, p.SuccessSoft, 4.5},
			{"text on danger-soft (chip busy)", p.TextSecondary, p.DangerSoft, 4.5},
			{"danger glyph on danger-soft (chip busy)", p.Danger, p.DangerSoft, 3},
			{"info glyph on surface (chip other device)", p.Info, p.Surface, 3},
		}
		for n := 1; n <= AvatarToneCount; n++ {
			pairs = append(pairs, pair{"avatar initials on tone " + string(rune('0'+n)), p.Text, AvatarToneFill(p, n), 4.5})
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
	// Dark: a deeper green with white text (the pale mint #8dd7ae with dark text shouted
	// louder than the red hang-up), of the visual weight of the danger solid: text 4.9:1 (the
	// danger one is 5.5:1), 3.8:1 on the surface (danger 3.4:1).
	if Dark.SuccessSolid != ui.Hex("#23804f") || Dark.OnSuccess != ui.Hex("#ffffff") {
		t.Errorf("dark success pair %+v %+v", Dark.SuccessSolid, Dark.OnSuccess)
	}
	for _, p := range []*Palette{&Dark, &DarkContrast} {
		if r := contrast(p.OnSuccess, p.SuccessSolid); r < 4.5 || r > 6.5 {
			t.Errorf("dark success text contrast %.2f:1", r)
		}
		if r := contrast(p.SuccessSolid, p.Surface); r < 3 {
			t.Errorf("dark success solid on the surface %.2f:1", r)
		}
		// Similar weight to the danger solid: within 1.0:1 of its two ratios.
		if d := contrast(p.OnSuccess, p.SuccessSolid) - contrast(p.OnDanger, p.DangerSolid); d < -1 || d > 1 {
			t.Errorf("success and danger solids differ in weight by %.2f", d)
		}
	}
	// The text and tint green stays legible and is no longer the solid in dark.
	if Dark.Success != ui.Hex("#8dd7ae") || Dark.SuccessSolid == Dark.Success {
		t.Errorf("Dark.Success %+v must stay the mint for text and tints, apart from the solid", Dark.Success)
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

func TestPhoneStateTokens(t *testing.T) {
	if KeyFlashAlpha(false) != 0.18 || KeyFlashAlpha(true) != 0.30 {
		t.Errorf("key flash alpha %v %v", KeyFlashAlpha(false), KeyFlashAlpha(true))
	}
	if ToggleOnAlpha(false) >= ToggleOnAlpha(true) {
		t.Error("the toggle tint is stronger in dark")
	}
	for _, dark := range []bool{false, true} {
		p := &Light
		if dark {
			p = &Dark
		}
		fill, border := SegmentedThumb(p, dark)
		if fill == p.SurfaceMuted || border == p.Accent || fill.A != 255 {
			t.Errorf("dark=%v segmented thumb %+v %+v", dark, fill, border)
		}
	}
	// Avatar initials: never under 11 DIPs, 0.4 of the diameter above that.
	for size, want := range map[float32]float32{24: 11, 32: 12.8, 48: 19.2, 72: 28.8, 10: 11} {
		if got := AvatarInitials(size).Size; got < want-0.01 || got > want+0.01 {
			t.Errorf("AvatarInitials(%v) = %v, want %v", size, got, want)
		}
	}
	if AvatarInitialsSmall.Size != 11 || AvatarInitialsHuge.Size < 28.79 || AvatarInitialsHuge.Size > 28.81 {
		t.Errorf("per-size styles %v %v", AvatarInitialsSmall.Size, AvatarInitialsHuge.Size)
	}
	seen := map[ui.Color]bool{}
	for n := 1; n <= AvatarToneCount; n++ {
		seen[AvatarToneFill(&Light, n)] = true
	}
	if len(seen) != AvatarToneCount || AvatarToneFill(&Light, 7) != AvatarToneFill(&Light, 1) || AvatarToneFill(&Light, 0) != AvatarToneFill(&Light, 6) {
		t.Errorf("tones %v", seen)
	}
	if KeyRoomyMinWidth != 480 {
		t.Error("key roomy breakpoint")
	}
}
