package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/design"
	"dringgphone/desktop/internal/tokens"
)

// The brand mark comes from design/brand, never from a copy: a white handset
// on a transparent square (viewBox -12 -12 72 72, so the handset has room around
// it inside the badge). Parse it once (MyGo asks for it).
//
// The Dringg wordmark of the source app is not part of DringgPhone: this file
// holds the badge only.
var markSVG = mustAsset("brand/mark.svg")

func mustAsset(path string) *ui.SVG {
	data, err := design.Assets.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(data)
}

// DefaultAppName is the product name the kit uses for the accessible name of the brand badge when the caller gives none. It is
// the spelling the application shows ("Dringg Phone", with a space: internal/ui/shell and the root view). The kit has ONE copy
// of it, here; a caller that spells it otherwise passes its own name to BrandBadgeNamed.
const DefaultAppName = "Dringg Phone"

// BrandBadge draws the DringgPhone badge: a cobalt square of the shared 4 DIP
// radius holding the white handset, size DIPs wide. Cobalt is the same in light
// and dark. Its accessible name is DefaultAppName.
func BrandBadge(c *ui.Context, size float32) ui.Element {
	return BrandBadgeNamed(c, size, DefaultAppName)
}

// BrandBadgeNamed is BrandBadge with the product name the caller uses (an empty name takes DefaultAppName), so that the
// accessibility tree names the app the way the rest of the window does.
func BrandBadgeNamed(c *ui.Context, size float32, name string) ui.Element {
	if name == "" {
		name = DefaultAppName
	}
	return ui.Box(c).Size(size, size).Shrink(0).Background(tokens.BrandCobalt).Radius(tokens.BadgeCornerRadius).Clip().
		Label(name).Children(func() {
		ui.Image(c, markSVG).Size(size, size)
	})
}
