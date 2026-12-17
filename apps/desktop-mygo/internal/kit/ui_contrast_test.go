package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// TestUIStateContrastAllPalettes computes the contrast of what the kit draws (not only of the tokens) for the three states
// the dark theme got wrong: the switch on and off, the disabled solid button and the focused text field, in light, dark and
// both high-contrast palettes. 3:1 for UI components, 4.5:1 for text.
func TestUIStateContrastAllPalettes(t *testing.T) {
	for _, hc := range []bool{false, true} {
		for _, dark := range []bool{false, true} {
			env := theme.Env{Dark: dark, P: tokens.PaletteFor(dark, hc)}
			name := map[bool]string{false: "light", true: "dark"}[dark]
			if hc {
				name += "-hc"
			}
			p := env.P
			// switch: the track on the surface and the thumb on the track, on and off
			for _, on := range []bool{false, true} {
				l := ToggleSwitchLook(env, on, State{})
				if r := contrastRatio(l.Track, p.Surface); r < 3 {
					t.Errorf("%s toggle on=%v: track on surface %.2f:1", name, on, r)
				}
				if r := contrastRatio(l.Thumb, l.Track); r < 3 {
					t.Errorf("%s toggle on=%v: thumb on track %.2f:1", name, on, r)
				}
				t.Logf("%-8s toggle on=%-5v track on surface %.2f:1, thumb on track %.2f:1", name, on, contrastRatio(l.Track, p.Surface), contrastRatio(l.Thumb, l.Track))
			}
			if r := contrastRatio(p.Focus, p.Surface); r < 3 {
				t.Errorf("%s toggle focus outline on surface %.2f:1", name, r)
			}
			off, on := ToggleSwitchLook(env, false, State{}), ToggleSwitchLook(env, true, State{})
			if off.Track == on.Track || off.ThumbX == on.ThumbX {
				t.Errorf("%s toggle: on and off must differ in track and thumb position", name)
			}
			// disabled solid buttons: the label is text, 4.5:1 on its own fill
			for vn, v := range map[string]ButtonVariant{"default": VariantDefault, "destructive": VariantDestructive, "success": VariantSuccess, "danger": VariantDanger} {
				bg, fg, ok := DisabledSolidLook(env, v)
				if !ok {
					t.Fatalf("%s %s: no disabled look", name, vn)
				}
				if r := contrastRatio(fg, bg); r < 4.5 {
					t.Errorf("%s disabled %s: label %.2f:1 on its fill, want 4.5:1", name, vn, r)
				}
				t.Logf("%-8s disabled %-11s label on fill %.2f:1", name, vn, contrastRatio(fg, bg))
			}
			// shared focus ring (Button, Checkbox, DialKey), destructive offset outline, invalid Checkbox, and InputLog borders across all surfaces
			surfaces := map[string]ui.Color{"surface": p.Surface, "raised": p.SurfaceRaised, "muted": p.SurfaceMuted}
			ring := ringColor(env)
			destructive := ButtonLook(env, VariantDestructive, State{Focus: true})
			if destructive.Ring != p.Focus {
				t.Errorf("%s destructive focus ring is %+v, want Focus token %+v", name, destructive.Ring, p.Focus)
			}
			invCheck := CheckboxBoxLook(env, ui.CheckOff, State{Focus: true}, true)
			wantInvBorder := p.DangerSolid
			if dark {
				wantInvBorder = p.Danger
			}
			if invCheck.Border != wantInvBorder {
				t.Errorf("%s invalid checkbox border is %+v, want %+v", name, invCheck.Border, wantInvBorder)
			}
			if r := contrastRatio(invCheck.Border, invCheck.Background.Over(p.Surface)); r < 3 {
				t.Errorf("%s invalid checkbox border vs fill %.2f:1, want >= 3.0", name, r)
			}
			if r := contrastRatio(destructive.Background.Over(p.Surface), p.Surface); r < 3 {
				t.Errorf("%s destructive fill vs surface %.2f:1, want >= 3.0", name, r)
			}
			if invCheck.Ring != ring {
				t.Errorf("%s invalid checkbox focus ring is %+v, want ringColor %+v", name, invCheck.Ring, ring)
			}
			logRest := InputLook(env, InputLog, State{}, false)
			if logRest.Border != p.BorderStrong {
				t.Errorf("%s InputLog resting border is %+v, want BorderStrong %+v", name, logRest.Border, p.BorderStrong)
			}
			logFocus := InputLook(env, InputLog, State{Focus: true}, false)
			if !logFocus.Outline {
				t.Errorf("%s InputLog focused must draw offset outline", name)
			}
			for sn, s := range surfaces {
				if r := contrastRatio(ring.Over(s), s); r < 3 {
					t.Errorf("%s shared ringColor on %s: %.2f:1, want >= 3.0", name, sn, r)
				}
				if r := contrastRatio(destructive.Ring.Over(s), s); r < 3 {
					t.Errorf("%s destructive focus outline on %s: %.2f:1, want >= 3.0", name, sn, r)
				}
				if r := contrastRatio(invCheck.Ring.Over(s), s); r < 3 {
					t.Errorf("%s invalid checkbox focus ring on %s: %.2f:1, want >= 3.0", name, sn, r)
				}
				if r := contrastRatio(p.BorderStrong.Over(s), s); r < 3 {
					t.Errorf("%s BorderStrong on %s: %.2f:1, want >= 3.0", name, sn, r)
				}
				if r := contrastRatio(logRest.Border.Over(s), s); r < 3 {
					t.Errorf("%s InputLog resting border on %s: %.2f:1, want >= 3.0", name, sn, r)
				}
				if r := contrastRatio(logFocus.Border.Over(s), s); r < 3 {
					t.Errorf("%s InputLog focus border on %s: %.2f:1, want >= 3.0", name, sn, r)
				}
			}
			// focused text field: border 3:1 on the surface and on the field fill, ring 3:1 on the surface
			for vn, v := range map[string]InputVariant{"default": InputDefault, "form": InputForm, "app": InputApp, "search": InputSearch, "code": InputCode, "log": InputLog} {
				l := InputLook(env, v, State{Focus: true}, false)
				if r := contrastRatio(l.Border, p.Surface); r < 3 {
					t.Errorf("%s field %s: focus border on surface %.2f:1", name, vn, r)
				}
				if r := contrastRatio(l.Border, l.Background.Over(p.Surface)); r < 3 {
					t.Errorf("%s field %s: focus border on the field fill %.2f:1", name, vn, r)
				}
				if r := contrastRatio(l.Foreground, l.Selection); r < 4.5 {
					t.Errorf("%s field %s: text on the selection %.2f:1", name, vn, r)
				}
				t.Logf("%-8s field %-7s focus border on surface %.2f:1, on fill %.2f:1, ring %.2f:1, text on selection %.2f:1", name, vn,
					contrastRatio(l.Border, p.Surface), contrastRatio(l.Border, l.Background.Over(p.Surface)), contrastRatio(l.Ring.Over(p.Surface), p.Surface), contrastRatio(l.Foreground, l.Selection))
				if r := contrastRatio(l.Foreground, l.Background.Over(p.Surface)); r < 4.5 {
					t.Errorf("%s field %s: text on the field fill %.2f:1", name, vn, r)
				}
				if l.RingWidth == tokens.RingWidth {
					if r := contrastRatio(l.Ring.Over(p.Surface), p.Surface); r < 3 {
						t.Errorf("%s field %s: focus ring on surface %.2f:1", name, vn, r)
					}
				}
				inv := InputLook(env, v, State{}, true)
				if r := contrastRatio(inv.Border, inv.Background.Over(p.Surface)); r < 3 {
					t.Errorf("%s field %s: invalid border on fill %.2f:1, want >= 3.0", name, vn, r)
				}
				if r := contrastRatio(inv.Border, p.Surface); r < 3 {
					t.Errorf("%s field %s: invalid border on surface %.2f:1, want >= 3.0", name, vn, r)
				}
			}
		}
	}
}

// A disabled solid label keeps 4.5:1 on its fill whatever the button sits on (page, raised or muted surface, via
// DisabledSolidLookOn), and a label that had to move is a NEUTRAL grey (not the dimmed navy or green of the variant).
func TestDisabledSolidOnEverySurfaceAndNeutralLabel(t *testing.T) {
	grey := func(c ui.Color) bool {
		d := func(a, b uint8) int {
			if a > b {
				return int(a - b)
			}
			return int(b - a)
		}
		return d(c.R, c.G) <= 1 && d(c.G, c.B) <= 1
	}
	for _, hc := range []bool{false, true} {
		for _, dark := range []bool{false, true} {
			p := tokens.PaletteFor(dark, hc)
			env := theme.Env{Dark: dark, P: p}
			for sn, s := range map[string]ui.Color{"surface": p.Surface, "raised": p.SurfaceRaised, "muted": p.SurfaceMuted} {
				for vn, v := range map[string]ButtonVariant{"default": VariantDefault, "destructive": VariantDestructive, "success": VariantSuccess, "danger": VariantDanger} {
					bg, fg, ok := DisabledSolidLookOn(env, v, s)
					if !ok {
						t.Fatal("no disabled look")
					}
					if r := contrastRatio(fg, bg); r < 4.5 {
						t.Errorf("dark=%v hc=%v %s on %s: label %.2f:1 on its fill", dark, hc, vn, sn, r)
					}
					wantBG := p.SurfaceMuted
					if s == p.SurfaceMuted {
						wantBG = p.SurfaceRaised
					}
					if bg != wantBG {
						t.Errorf("dark=%v hc=%v %s on %s: the fill %+v is not the calm neutral fill (%+v)", dark, hc, vn, sn, bg, wantBG)
					}
					if !grey(fg) {
						t.Errorf("dark=%v hc=%v %s on %s: disabled label %+v is not neutral grey", dark, hc, vn, sn, fg)
					}
				}
			}
		}
	}
}

// The switch on the raised and muted surfaces too, and the code input's focus halo (accent-border ring: the border carries the
// 3:1, the halo is decoration and is asserted only against the surface it replaces).
func TestSwitchOnEverySurfaceAndCodeInputFocus(t *testing.T) {
	for _, hc := range []bool{false, true} {
		for _, dark := range []bool{false, true} {
			p := tokens.PaletteFor(dark, hc)
			env := theme.Env{Dark: dark, P: p}
			for sn, s := range map[string]ui.Color{"surface": p.Surface, "raised": p.SurfaceRaised, "muted": p.SurfaceMuted} {
				for _, on := range []bool{false, true} {
					l := ToggleSwitchLook(env, on, State{})
					if r := contrastRatio(l.Track, s); r < 3 {
						t.Errorf("dark=%v hc=%v on=%v: track on %s %.2f:1", dark, hc, on, sn, r)
					}
				}
			}
			code := InputLook(env, InputCode, State{Focus: true}, false)
			if r := contrastRatio(code.Border, p.Surface); r < 3 {
				t.Errorf("dark=%v hc=%v: the code input's focus border is %.2f:1 on the surface", dark, hc, r)
			}
			if r := contrastRatio(code.Ring.Over(p.Surface), p.Surface); r < 1.5 {
				t.Errorf("dark=%v hc=%v: the code input's halo %.2f:1 on the surface: invisible", dark, hc, r)
			}
		}
	}
}

// TestAlertContrastAllPalettes checks WCAG 2.2 AA contrast for AlertError and AlertDestructive across
// light, dark, light-hc, and dark-hc palettes: 4.5:1 for title and alpha-composited description text
// (SC 1.4.3 / Technique G18) and 3:1 for the leading icon foreground (SC 1.4.11 / Technique G207).
func TestAlertContrastAllPalettes(t *testing.T) {
	for _, hc := range []bool{false, true} {
		for _, dark := range []bool{false, true} {
			env := theme.Env{Dark: dark, P: tokens.PaletteFor(dark, hc), HighContrast: hc}
			name := map[bool]string{false: "light", true: "dark"}[dark]
			if hc {
				name += "-hc"
			}
			for _, tc := range []struct {
				label   string
				variant AlertVariant
			}{
				{"error", AlertError},
				{"destructive", AlertDestructive},
			} {
				l := AlertLook(env, tc.variant)
				titleRatio := contrastRatio(l.Title, l.Background)
				descRatio := contrastRatio(l.Description.Over(l.Background), l.Background)
				fgRatio := contrastRatio(l.Foreground, l.Background)
				if titleRatio < 4.5 {
					t.Errorf("%s alert %s: title %.2f:1 on background, want at least 4.5:1", name, tc.label, titleRatio)
				}
				if descRatio < 4.5 {
					t.Errorf("%s alert %s: description %.2f:1 on background, want at least 4.5:1", name, tc.label, descRatio)
				}
				if fgRatio < 3 {
					t.Errorf("%s alert %s: icon foreground %.2f:1 on background, want at least 3.0:1", name, tc.label, fgRatio)
				}
				t.Logf("%-8s alert %-11s title %.2f:1, description %.2f:1, icon %.2f:1", name, tc.label, titleRatio, descRatio, fgRatio)
			}
		}
	}
}
