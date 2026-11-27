package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// Tab describes one tab of a Tabs strip.
type Tab struct {
	// Label is the visible text, already translated. Accessible name too.
	Label string
	// Icon is drawn before the label.
	Icon *ui.SVG
	// Disabled leaves the tab out of the arrow keys and the pointer.
	Disabled bool
}

// TabsProps describes one strip. The tabs are a roving group: one tab takes
// the keyboard focus, Left and Right move it and wrap, Home and End jump to
// the ends, and the selection follows the focus.
type TabsProps struct {
	// Key identifies the strip when a view builds several; default "tabs".
	Key any
	// Selected is the application's index of the chosen tab; the strip
	// writes it when the user chooses another.
	Selected *int
	Tabs     []Tab
	// AccessLabel names the tab list for screen readers (aria-label).
	AccessLabel string
	// Gutter is the dialog gutter the strip lines up with: the strip pads
	// its sides by Gutter - 10. Zero means tokens.SettingsGutter.
	Gutter float32
}

// TabsResult is what a strip reports for one frame.
type TabsResult struct {
	// Changed is true in the frame the user chose another tab.
	Changed bool
	// Pressed is the index of the tab the user pressed in this frame, even when
	// it was already selected (a re-selection is not a Changed), -1 when none.
	// A view that refreshes its panel on every press uses it.
	Pressed int
	// Rect is the strip's committed rectangle of the previous frame.
	Rect ui.Rect
}

// Tabs builds a tab strip and returns what the user did in this frame.
// Build it every frame with the same Key; it keeps no state of its own but
// the sliding indicator's animation.
func Tabs(c *ui.Context, p TabsProps) TabsResult {
	res := TabsResult{Pressed: -1}
	n := len(p.Tabs)
	if p.Selected == nil || n == 0 {
		return res
	}
	key := p.Key
	if key == nil {
		key = "tabs"
	}
	cc := c.Key(key)
	env := theme.Of(cc)
	if *p.Selected < 0 || *p.Selected >= n {
		*p.Selected = 0
	}
	before := *p.Selected

	res.Rect = stripTabs(cc, env, p, &res.Pressed)
	res.Changed = *p.Selected != before
	return res
}

// stripTabs builds the strip: a row of text tabs with a sliding indicator and
// a rule below.
func stripTabs(c *ui.Context, env theme.Env, p TabsProps, pressed *int) (rect ui.Rect) {
	sel := *p.Selected
	gutter := p.Gutter
	if gutter == 0 {
		gutter = tokens.SettingsGutter
	}
	// The outer row carries the rule and the horizontal padding; the list
	// scrolls inside it when the tabs do not fit (overflow-x: auto).
	pad := gutter - tokens.TabsPaddingX
	style := tokens.SettingsTab
	gap := tokens.TabsIconGap
	icon := tokens.TabsIconSize
	outer := ui.Row(c.Key("strip")).Shrink(0).Padding(0, pad).
		BorderWidth(0, 0, tokens.BorderWidth, 0).BorderColor(env.P.Border)
	outer.Children(func() {
		sc := ui.ScrollHorizontal(c.Key("scroll")).Grow(1).MinWidth(0)
		// The list fills the scroll area and overflows it when the tabs do not fit: the area's width of the
		// previous frame is its minimum width.
		scrollW := sc.Bounds().W
		sc.Children(func() {
			parts := ui.TabsBase(c, p.Selected, len(p.Tabs))
			list := parts.List.Label(p.AccessLabel)
			rect = list.Bounds()
			var selBounds ui.Rect
			list.Gap(tokens.TabsGap).Grow(1).Shrink(0).MinWidth(scrollW).Children(func() {
				for i, t := range p.Tabs {
					tab := parts.Tab(i).Disabled(t.Disabled)
					st := stateOf(tab, t.Disabled)
					selected := i == sel
					if selected {
						selBounds = tab.Bounds()
					}
					bg, fg := ui.Transparent, env.P.TextMuted
					switch {
					case selected:
						fg = env.P.Accent
					case st.Hovered:
						bg, fg = env.P.Hover, env.P.Text
					}
					if st.Hovered && selected {
						fg = env.P.Accent
					}
					tab = tab.Label(t.Label).Padding(tokens.TabsPaddingY, tokens.TabsPaddingX).MinHeight(tokens.TabsMinHeight).
						AlignItems(ui.Center).Gap(gap).Shrink(0).FocusRing(false).
						Background(fade(tab, env, "bg", bg)).TextColor(fade(tab, env, "fg", fg))
					if !t.Disabled {
						tab = tab.Cursor(ui.CursorPointer)
					}
					if st.Focus {
						tab = supportOutline(tab, env, tokens.OutlineOffsetInset)
					}
					if !t.Disabled && tab.Clicked() {
						*pressed = i
					}
					tab.Children(func() {
						if t.Icon != nil {
							ui.Icon(c, t.Icon).FontSize(icon).Shrink(0)
						}
						Text(c, t.Label, style).SingleLine().Shrink(0)
					})
				}
				slidingIndicator(c, env, selBounds, rect)
			})
		})
	})
	return rect
}

// slidingIndicator draws the 2 DIP accent bar under the selected tab
// (SlidingTabIndicator): hidden until the tab was measured, then it slides
// and resizes over 240 ms (snaps under reduced motion).
func slidingIndicator(c *ui.Context, env theme.Env, tb, lb ui.Rect) {
	if tb.W <= 0 || lb.W <= 0 {
		return
	}
	ind := ui.Box(c.Key("indicator")).Absolute().Bottom(0).Height(tokens.TabsIndicatorHeight).
		Radius(tokens.Radius).Background(env.P.Accent).IgnoreInput(true)
	x, w := tb.X-lb.X, tb.W
	if !env.ReduceMotion {
		x = ind.AnimateWith("x", x, tokens.MotionSlideDuration, tokens.SlideEase)
		w = ind.AnimateWith("w", w, tokens.MotionSlideDuration, tokens.SlideEase)
	}
	ind.Left(x).Width(w)
}
