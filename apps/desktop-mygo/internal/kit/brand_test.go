package kit

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

func inkOf(t *testing.T, svg *ui.SVG, size int) int {
	t.Helper()
	img := svg.Image(size*3, size, color.Black)
	n := 0
	for i := 3; i < len(img.Pix); i += 4 { // alpha channel
		n += int(img.Pix[i])
	}
	return n
}

func TestBrandVectorsFullySupported(t *testing.T) {
	if u := markSVG.Unsupported(); len(u) != 0 {
		t.Errorf("mark uses unsupported SVG features: %v", u)
	}
	if inkOf(t, markSVG, 96) == 0 {
		t.Error("the handset mark draws nothing")
	}
}

// Controlled proof that MyGo honours fill-rule: two nested squares wound the
// same way leave a hole under evenodd and none under nonzero.
func TestMyGoFillRule(t *testing.T) {
	const path = `M0 0H24V24H0Z M6 6H18V18H6Z`
	svg := func(rule string) *ui.SVG {
		return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="` + path + `" fill-rule="` + rule + `"/></svg>`))
	}
	odd, non := inkOf(t, svg("evenodd"), 24), inkOf(t, svg("nonzero"), 24)
	if odd >= non {
		t.Errorf("evenodd ink %d must be less than nonzero ink %d: fill-rule is ignored", odd, non)
	}
}

func TestBadgeInThemes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		view := func(c *ui.Context) {
			env := theme.Of(c)
			ui.Row(c).Fill().Padding(10).Gap(10).AlignItems(ui.Center).Background(env.P.Surface).Children(func() {
				BrandBadge(c, 38)
			})
		}
		tt := kittest.New(t, view, kittest.Options{W: 80, H: 60, Dark: dark})
		// Badge: cobalt in both themes near the top-left corner, white handset ink inside.
		if got := kittest.Pixel(tt, 12, 12); !kittest.Near(got, tokens.BrandCobalt, 2) {
			t.Errorf("dark=%v: badge %+v", dark, got)
		}
		found := false
		for y := 12; y < 48 && !found; y++ {
			for x := 12; x < 48; x++ {
				if kittest.Near(kittest.Pixel(tt, float32(x), float32(y)), tokens.BrandWhite, 2) {
					found = true
					break
				}
			}
		}
		if !found {
			t.Errorf("dark=%v: no white handset pixel inside the badge", dark)
		}
	}
}

// The badge is named from ONE constant, the spelling the application uses, and from a prop when the caller has its own.
func TestBrandBadgeName(t *testing.T) {
	if DefaultAppName != "Dringg Phone" {
		t.Errorf("DefaultAppName %q: internal/ui passes %q", DefaultAppName, "Dringg Phone")
	}
	for name, want := range map[string]string{"": DefaultAppName, "Dringg Phone": "Dringg Phone", "Autre": "Autre"} {
		tt := kittest.New(t, func(c *ui.Context) {
			ui.Row(c).Fill().Padding(10).Children(func() { BrandBadgeNamed(c, 38, name) })
		}, kittest.Options{W: 80, H: 60})
		if _, ok := tt.Access(want); !ok {
			t.Errorf("BrandBadgeNamed(%q): no element named %q", name, want)
		}
	}
	tt := kittest.New(t, func(c *ui.Context) {
		ui.Row(c).Fill().Padding(10).Children(func() { BrandBadge(c, 38) })
	}, kittest.Options{W: 80, H: 60})
	if _, ok := tt.Access(DefaultAppName); !ok {
		t.Error("BrandBadge is not named DefaultAppName")
	}
	if _, ok := tt.Access("DringgPhone"); ok {
		t.Error("the badge is still named with the literal \"DringgPhone\"")
	}
}
