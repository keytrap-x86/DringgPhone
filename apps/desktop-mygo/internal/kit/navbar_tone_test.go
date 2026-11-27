package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// A count badge has a tone: a live-call count is success green, a missed-call count danger red, and the count text reads
// at 4.5:1 on either fill in all four palettes. The tone never carries the meaning alone: the accessible label does.
func TestNavBadgeTones(t *testing.T) {
	for _, hc := range []bool{false, true} {
		for _, dark := range []bool{false, true} {
			env := theme.Env{Dark: dark, P: tokens.PaletteFor(dark, hc)}
			for tone, name := range map[NavBadgeTone]string{NavBadgeAlert: "alert", NavBadgeLive: "live"} {
				fill, text := NavBadgeColors(env, tone)
				if r := contrastRatio(text, fill); r < 4.5 {
					t.Errorf("dark=%v hc=%v %s badge: text on fill %.2f:1", dark, hc, name, r)
				}
			}
			a, _ := NavBadgeColors(env, NavBadgeAlert)
			l, _ := NavBadgeColors(env, NavBadgeLive)
			if a == l {
				t.Errorf("dark=%v hc=%v: the two tones are the same colour", dark, hc)
			}
		}
	}
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		items := []NavItem{
			{Icon: IconPhone, Label: "Appels", AccessLabel: "Appels, 2 en cours", Badge: 2, BadgeTone: NavBadgeLive},
			{Icon: IconHistory, Label: "Historique", AccessLabel: "Historique, 3 manqués", Badge: 3},
		}
		_, tt := newNav(t, NavBarProps{Variant: NavBottom, Items: items}, kittest.Options{W: 360, H: 200, Dark: dark})
		calls, _ := tt.AccessByRole(ui.RoleTab, "Appels, 2 en cours")
		hist, _ := tt.AccessByRole(ui.RoleTab, "Historique, 3 manqués")
		img := kittest.ImageOf(tt)
		count := func(r ui.Rect, c ui.Color) int {
			n := 0
			for y := int(r.Y); y < int(r.Y+r.H); y++ {
				for x := int(r.X); x < int(r.X+r.W); x++ {
					if kittest.Near(kittest.PixelAt(img, float32(x), float32(y)), c, 6) {
						n++
					}
				}
			}
			return n
		}
		if count(calls.Bounds, pal.SuccessSolid) < 60 || count(calls.Bounds, pal.DangerSolid) != 0 {
			t.Errorf("dark=%v: the live badge is not green", dark)
		}
		if count(hist.Bounds, pal.DangerSolid) < 60 || count(hist.Bounds, pal.SuccessSolid) != 0 {
			t.Errorf("dark=%v: the default badge is not red", dark)
		}
	}
}
