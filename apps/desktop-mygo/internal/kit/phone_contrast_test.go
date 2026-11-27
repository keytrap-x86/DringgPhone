package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// phonePalettes are the four palettes a window can show: light, dark and the two
// high-contrast derivations (tokens.ContrastPalette).
func phonePalettes() []struct {
	name string
	env  theme.Env
} {
	var out []struct {
		name string
		env  theme.Env
	}
	for _, dark := range []bool{false, true} {
		for _, hc := range []bool{false, true} {
			name := map[bool]string{false: "light", true: "dark"}[dark]
			if hc {
				name += "-hc"
			}
			out = append(out, struct {
				name string
				env  theme.Env
			}{name, theme.Env{Dark: dark, P: tokens.PaletteFor(dark, hc), HighContrast: hc}})
		}
	}
	return out
}

// TestPhoneLookContrast checks, in the four palettes, the text and glyph contrast of
// every state the lot 1 components draw: text 4.5:1, glyphs, outlines and the shapes
// that carry a state 3:1, each against the fill it really sits on (a translucent fill
// composited over the surface). The token pairs themselves are in
// tokens.TestCallTokenContrast. Disabled states are exempt (WCAG 1.4.3: inactive
// components) and are listed by TestPhoneContrastExemptions, with the other known gaps.
func TestPhoneLookContrast(t *testing.T) {
	for _, pc := range phonePalettes() {
		env := pc.env
		p := env.P
		check := func(name string, fg, bg ui.Color, min float64) {
			t.Helper()
			if r := wcag(fg, bg.Over(p.Surface)); r < min {
				t.Errorf("%s: %s: %.2f:1, want >= %.1f:1", pc.name, name, r, min)
			}
		}
		// Solid call buttons: rest, hover, on (toggled), and the focus outline.
		for _, v := range []struct {
			name string
			v    ButtonVariant
		}{{"success", VariantSuccess}, {"danger", VariantDanger}} {
			for sn, s := range map[string]State{"rest": {}, "hover": {Hovered: true}, "on": {On: true}, "focus": {Focus: true}} {
				l := ButtonLook(env, v.v, s)
				check(v.name+" button text, "+sn, l.Foreground, l.Background, 4.5)
				if sn == "rest" {
					// The fill at rest is a shape on the surface (hover and on are darker steps of it,
					// and the text carries the button).
					check(v.name+" button fill on the surface, rest", l.Background, ui.Transparent, 3)
				}
				// The pressed look is the 0.985 scale: no colour change to test.
			}
			l := ButtonLook(env, v.v, State{Focus: true})
			check(v.name+" focus outline on the surface", l.Ring, ui.Transparent, 3)
			// The outline is told from the fill by a 3 DIP gap of surface, and by being a different color.
			if wcag(l.Ring, l.Background) < 1.2 {
				t.Errorf("%s: %s: the outline %v and the fill %v are the same", pc.name, v.name, l.Ring, l.Background)
			}
		}
		// Toggled-on look of the other variants: text on the tint.
		for vn, v := range map[string]ButtonVariant{"outline": VariantOutline, "secondary": VariantSecondary, "ghost": VariantGhost, "default": VariantDefault} {
			for sn, s := range map[string]State{"on": {On: true}, "on+hover": {On: true, Hovered: true}} {
				l := ButtonLook(env, v, s)
				bg := l.Background
				if bg == ui.Transparent {
					bg = p.Surface
				}
				check(vn+" toggle text, "+sn, l.Foreground, bg, 4.5)
			}
		}
		// Dial key: digit and letters on every fill, the flash border and the focus ring.
		for sn, s := range map[string]State{"rest": {}, "hover": {Hovered: true}, "pressed": {Pressed: true}} {
			l := DialKeyLook(env, s, false)
			check("key digit, "+sn, l.Foreground, l.Background, 4.5)
			check("key letters, "+sn, l.Letters, l.Background, 4.5)
		}
		fl := DialKeyLook(env, State{}, true)
		check("key digit, flash", fl.Foreground, fl.Background, 4.5)
		check("key letters, flash", fl.Letters, fl.Background, 4.5)
		check("key flash border on the surface", fl.Border, ui.Transparent, 3)
		// Keyboard focus: the accent border (3:1) beside the 3 DIP ring (accent at 50 %, below 3:1 in
		// light, so it is never the only mark).
		check("key focus border on the surface", DialKeyLook(env, State{Focus: true}, false).Border, ui.Transparent, 3)
		// The flash fill is clearly not the rest or hover fill.
		restFill, hoverFill := p.Surface, p.SurfaceMuted
		flashFill := fl.Background.Over(p.Surface)
		if d := colourDistance(flashFill, restFill); d < 60 {
			t.Errorf("%s: flash fill %v is too near the rest fill (%d)", pc.name, flashFill, d)
		}
		if d := colourDistance(flashFill, hoverFill); d < 40 {
			t.Errorf("%s: flash fill %v is too near the hover fill (%d)", pc.name, flashFill, d)
		}
		// Status chip, all states and fills.
		for _, st := range allChipStates {
			for sn, s := range map[string]State{"rest": {}, "hover": {Hovered: true}} {
				for _, open := range []bool{false, true} {
					l := ChipLook(env, st, s, open)
					check("chip text", l.Text, l.Background, 4.5)
					check("chip glyph", l.Glyph, l.Background, 3)
					_ = sn
				}
			}
		}
		// Segmented: text on the pill, on the track and on the hover fill; the focus outline on the
		// pill and on the track.
		track := p.SurfaceMuted
		for sn, l := range map[string]SegmentedLook{
			"selected": SegmentedOptionLook(env, true, State{}), "rest": SegmentedOptionLook(env, false, State{}),
			"hover": SegmentedOptionLook(env, false, State{Hovered: true}), "selected+hover": SegmentedOptionLook(env, true, State{Hovered: true}),
		} {
			if l.Background.Over(track) != track.Over(p.Surface) || sn == "selected" || sn == "selected+hover" {
				check("segmented text, "+sn, l.Foreground, l.Background.Over(track), 4.5)
			} else {
				check("segmented text, "+sn, l.Foreground, l.Background.Over(track), 4.5)
			}
		}
		pill := SegmentedOptionLook(env, true, State{}).Background
		check("segmented focus outline on the pill", p.Accent, pill, 3)
		check("segmented focus outline on the track", p.Accent, track, 3)
		// Nav bar: every variant, selected or not, hovered or not.
		for _, v := range []NavVariant{NavBottom, NavRail, NavRailLabels} {
			for _, sel := range []bool{false, true} {
				for sn, s := range map[string]State{"rest": {}, "hover": {Hovered: true}} {
					l := NavItemLook(env, v, sel, s)
					check("nav item text", l.Foreground, l.Background, 4.5)
					if sel {
						check("nav selection bar on the surface", l.Indicator, ui.Transparent, 3)
					}
					_ = sn
					// The focus outline (accent) on the item's fill.
					check("nav focus outline", p.Accent, l.Background, 3)
				}
			}
		}
		// Ringing badge: glyph on the success fill; the halo on the surface; the count pill text.
		check("ringing badge glyph", p.OnSuccess, p.SuccessSolid, 4.5)
		check("ringing badge halo on the surface", p.SuccessSolid, ui.Transparent, 3)
		check("count badge text", p.OnDanger, p.DangerSolid, 4.5)
		// Avatar initials on every tone and on the neutral disc.
		for n := 1; n <= tokens.AvatarToneCount; n++ {
			check("avatar initials on tone", p.Text, tokens.AvatarToneFill(p, n), 4.5)
		}
		check("avatar initials on the neutral disc", p.TextSecondary, p.SurfaceMuted, 4.5)
		// Title bar window controls and actions (transparent fills).
		for _, danger := range []bool{false, true} {
			bg, fg := BarButtonLook(env, danger, State{})
			check("bar button rest", fg, bg, 4.5)
			bg, fg = BarButtonLook(env, danger, State{Hovered: true})
			check("bar button hover", fg, bg, 4.5)
		}
	}
}

func colourDistance(a, b ui.Color) int {
	d := func(x, y uint8) int { return abs(int(x) - int(y)) }
	return d(a.R, b.R) + d(a.G, b.G) + d(a.B, b.B)
}

// TestPhoneContrastExemptions lists what the contrast tests deliberately do not hold to 3:1 or
// 4.5:1, with the measured value, so that an exemption is a decision on record, not a hole.
func TestPhoneContrastExemptions(t *testing.T) {
	t.Log("Disabled states are exempt (WCAG 1.4.3: inactive components): Button (50 % opacity), DialKey, nav items (45 %), Segmented options (50 %), BarButton (45 %).")
	for _, pc := range phonePalettes() {
		p := pc.env.P
		rest := wcag(DialKeyLook(pc.env, State{}, false).Border, p.Surface)
		hover := wcag(DialKeyLook(pc.env, State{Hovered: true}, false).Border, p.Surface)
		t.Logf("%-8s dial key border at rest %.2f:1, hovered %.2f:1 on the surface", pc.name, rest, hover)
		if pc.env.HighContrast {
			// High contrast turns every border into the text color.
			if rest < 3 {
				t.Errorf("%s: the key border at rest must reach 3:1 in high contrast, %.2f", pc.name, rest)
			}
			continue
		}
		// The spec draws the key with the regular border: it identifies the key by its shape and its
		// digit (4.5:1), and pressing, focus and flash add the accent border (3:1, checked above). The
		// resting outline is a known gap against WCAG 1.4.11, kept as the design says and reported
		// (see the report of this lot): the values above are the record.
	}
}
