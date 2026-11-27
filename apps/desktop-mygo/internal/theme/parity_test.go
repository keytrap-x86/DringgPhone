package theme

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

// MyGo's sRGB color interpolation is the same independent-channel linear
// interpolation used by Rust mix_tokens, including integer rounding.
// Parity rows: UI-229 (mix; token/theme mapping in TestBuildMapsTokens).
func TestThemeColorMixIsLinearPerChannel(t *testing.T) {
	a, b := ui.Color{R: 20, G: 80, B: 180, A: 100}, ui.Color{R: 220, G: 160, B: 20, A: 200}
	for _, tc := range []struct {
		f    float32
		want ui.Color
	}{{0, a}, {.25, ui.Color{R: 70, G: 100, B: 140, A: 125}}, {.5, ui.Color{R: 120, G: 120, B: 100, A: 150}}, {1, b}} {
		if got := a.Mix(b, tc.f); got != tc.want {
			t.Fatalf("mix%v=%+v want%+v", tc.f, got, tc.want)
		}
	}
}
