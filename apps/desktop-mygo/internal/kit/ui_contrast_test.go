package kit

import (
	"testing"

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
			// focused text field: border 3:1 on the surface and on the field fill, ring 3:1 on the surface
			for vn, v := range map[string]InputVariant{"default": InputDefault, "form": InputForm, "app": InputApp, "search": InputSearch, "code": InputCode} {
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
			}
		}
	}
}
