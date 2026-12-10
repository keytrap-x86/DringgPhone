package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// ringColor is the color of the shadcn focus ring: the Focus token (--ui-focus: the accent in light, a mid blue in dark, the accent in the
// high-contrast palettes) at tokens.RingAlpha (70 %). EVERY focus indicator of the kit is the Focus token (TestEveryFocusIndicatorIsTheFocusToken).
func ringColor(env theme.Env) ui.Color { return env.P.Focus.Alpha(tokens.RingAlpha) }

// focusRing draws the shadcn ring on e when it shows keyboard focus: a 3 DIP
// ring outside the box (a shadow with spread 3 and no blur). Pass the ring
// color (ringColor, or a variant's own). MyGo's built-in ring must already be
// off (FocusRing(false)). The border change that goes with it is part of the
// component's look().
func focusRing(e ui.Element, visible bool, color ui.Color) ui.Element {
	if !visible {
		return e
	}
	return e.Shadow(0, 0, 0, tokens.RingWidth, color)
}

// supportOutline keeps MyGo's own ring for the app-level 2 DIP accent outline
// (support theme: offset 3; titlebar buttons: offset -2; select: 2). It is the
// opposite of focusRing: use one or the other.
func supportOutline(e ui.Element, env theme.Env, offset float32) ui.Element {
	return e.FocusRing(true).FocusRingColor(env.P.Focus).FocusRingOffset(offset)
}

// hcInputOutline draws, in the high-contrast palettes, the full-accent 2 DIP
// outline 3 DIPs off the edge of a text input, around its positioned parent: MyGo
// draws no ring of its own on a text input and the kit's 50 % accent ring does not
// reach 3:1 against the surface. Call it inside the parent box of the input while
// the input is focused.
func hcInputOutline(c *ui.Context, env theme.Env) {
	g := tokens.OutlineOffsetSupport + tokens.FocusOutlineWidth
	ui.Box(c.Key("hc-focus")).Absolute().Left(-g).Top(-g).Right(-g).Bottom(-g).Radius(tokens.Radius+tokens.OutlineOffsetSupport).
		Border(tokens.FocusOutlineWidth, env.P.Focus).IgnoreInput(true).AccessHidden(true)
}
