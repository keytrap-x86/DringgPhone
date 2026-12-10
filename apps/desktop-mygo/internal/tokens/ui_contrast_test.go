package tokens

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestToggleAndFocusTokenContrast computes, from the palettes, the contrast of the switch and of the focused text field in
// light, dark and both high-contrast palettes (WCAG 1.4.11: 3:1 for the parts of a control that tell its state, 1.4.3:
// 4.5:1 for text). The pairs are the ones the kit draws: the track (off and on) on every surface a switch sits on, the
// thumb on each track (so "on" is never a pale track under a pale thumb), and the focus border and ring of a text field
// against the field fill and the surface around it.
func TestToggleAndFocusTokenContrast(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    *Palette
		dark bool
	}{{"light", &Light, false}, {"dark", &Dark, true}, {"light-hc", &LightContrast, false}, {"dark-hc", &DarkContrast, true}} {
		p := tc.p
		surfaces := map[string]ui.Color{"surface": p.Surface, "raised": p.SurfaceRaised, "muted": p.SurfaceMuted}
		type pair struct {
			name   string
			fg, bg ui.Color
			min    float64
		}
		var pairs []pair
		for sn, s := range surfaces {
			pairs = append(pairs,
				pair{"toggle off track on " + sn, p.ToggleTrack, s, 3},
				pair{"toggle on track on " + sn, p.ToggleOn, s, 3},
				pair{"strong border on " + sn, p.BorderStrong, s, 3},
				pair{"focus border on " + sn, p.Focus, s, 3},
				pair{"shared focus ring on " + sn, p.Focus.Alpha(RingAlpha), s, 3},
				pair{"focus ring on " + sn, p.Focus.Alpha(FieldRingAlpha), s, 3},
			)
		}
		// the field fill of a dark default input: the strong border at 30 % over the surface
		fill := p.Surface
		if tc.dark {
			fill = p.BorderStrong.Alpha(InputDarkFillAlpha).Over(p.Surface)
		}
		pairs = append(pairs,
			pair{"thumb on the off track", p.ToggleThumb, p.ToggleTrack, 3},
			pair{"thumb on the on track", p.ToggleThumb, p.ToggleOn, 3},
			pair{"focus border on the field fill", p.Focus, fill, 3},
			pair{"focus border on the muted field fill", p.Focus, p.SurfaceMuted, 3},
			pair{"text on the focused field fill", p.Text, fill, 4.5},
			pair{"text on the selection (field)", p.Text, p.Selection, 4.5},
			pair{"toggle focus outline on the surface", p.Focus, p.Surface, 3},
			pair{"toggle focus outline on the raised surface", p.Focus, p.SurfaceRaised, 3},
			pair{"placeholder on the field fill", p.TextMuted, fill, 4.5},
			pair{"danger text on the raised surface", p.Danger, p.SurfaceRaised, 4.5},
			pair{"danger description (90%) on the raised surface", p.Danger.Alpha(AlertDestructiveDescriptionAlpha), p.SurfaceRaised, 4.5},
			pair{"danger text on danger soft", p.Danger, p.DangerSoft, 4.5},
			pair{"danger description (90%) on danger soft", p.Danger.Alpha(AlertDestructiveDescriptionAlpha), p.DangerSoft, 4.5},
		)
		for _, pr := range pairs {
			if r := contrast(pr.fg, pr.bg); r < pr.min {
				t.Errorf("%s: %s is %.2f:1, want at least %.1f:1", tc.name, pr.name, r, pr.min)
			}
			{
				t.Logf("%-8s %-44s %.2f:1 (min %.1f)", tc.name, pr.name, contrast(pr.fg, pr.bg), pr.min)
			}
		}
		if p.ToggleOn == p.ToggleThumb || p.ToggleOn == p.ToggleTrack {
			t.Errorf("%s: the on track must differ from the thumb and from the off track", tc.name)
		}
	}
}
