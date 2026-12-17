package kit

import (
	"strconv"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// NavVariant is the shape of a NavBar (docs/ui-spec.md 3.1, 8.2).
type NavVariant uint8

const (
	// NavBottom is the compact layout's bottom bar: 56 high, full width, the
	// items share the width, icon over label.
	NavBottom NavVariant = iota
	// NavRail is the medium layout's left rail collapsed to 56 wide: icons
	// only, the label is the tooltip.
	NavRail
	// NavRailLabels is the wide layout's left rail, 176 wide: icon and label.
	NavRailLabels
)

// NavItem is one destination of a NavBar.
type NavItem struct {
	// Probe is an optional development automation name for the actual tab.
	Probe string
	// Icon is the 20 DIP glyph.
	Icon *ui.SVG
	// Label is the visible text (bottom bar, expanded rail) and the tooltip
	// when it is hidden, already translated.
	Label string
	// AccessLabel is the accessible name when it must say more than the label
	// ("Calls, 2 active"); empty uses Label. Icon-only items need one of the two.
	AccessLabel string
	// Badge is a count drawn over the icon (collapsed) or at the end of the
	// row (expanded); 0 draws none, above 99 it reads "99+". The badge is
	// decoration for sighted users: put the count in AccessLabel.
	Badge int
	// BadgeTone is the colour of the count badge: NavBadgeAlert (the default, danger red: a missed call) or NavBadgeLive
	// (success green: calls in progress), so two items that both carry a count tell their kind apart. The colour is never the
	// only signal: the badge is decoration, and what it means goes in AccessLabel ("Calls, 2 active", "History, 3 missed").
	BadgeTone NavBadgeTone
	// Ringing marks the item as the one a call is coming in on (the Calls
	// item): a green round badge with a phone glyph and a pulse around it,
	// drawn in the place of the count (the glyph tells it without colour; the
	// halo is a still ring under reduced motion). It is decoration: say it in
	// AccessLabel ("Calls, incoming call").
	Ringing  bool
	Disabled bool
}

// NavBadgeTone is the colour family of the count badge of a NavItem.
type NavBadgeTone uint8

const (
	// NavBadgeAlert is danger-solid with on-danger text: something that wants attention (missed calls).
	NavBadgeAlert NavBadgeTone = iota
	// NavBadgeLive is success-solid with on-success text: something in progress (calls in progress).
	NavBadgeLive
)

// NavBadgeColors returns the fill and the text colour of a count badge of the given tone.
func NavBadgeColors(env theme.Env, t NavBadgeTone) (fill, text ui.Color) {
	if t == NavBadgeLive {
		return env.P.SuccessSolid, env.P.OnSuccess
	}
	return env.P.DangerSolid, env.P.OnDanger
}

// NavBarProps describes one NavBar.
type NavBarProps struct {
	Items []NavItem
	// Selected is the chosen item (the bar writes it when the user chooses another).
	Selected *int
	// NoSelection draws the bar with no item chosen (the current destination is not one of the items, as Settings is: it is
	// opened from the title bar): no item has the accent, the selection bar or the selected state for assistive technology.
	// Selected may then be nil or stale; it is ignored for the look. Tab enters at the first item. An item chosen by the
	// keyboard (arrows, Home, End) or pressed is reported in Pressed, and Changed is true, and Selected (when set) takes
	// its index, so the caller can navigate; the next frame it clears NoSelection.
	NoSelection bool
	Variant     NavVariant
	// HideLabels drops the labels of a bottom bar (they become tooltips).
	// WindowWidth, when set, drops them below tokens.NavBottomLabelsWidth
	// (360) as the spec asks; pass c.Size()'s width.
	HideLabels  bool
	WindowWidth float32
	// AccessLabel names the navigation landmark and its tab list ("Main").
	AccessLabel string
	Key         any
}

// NavBarResult is what a NavBar reports for one frame.
type NavBarResult struct {
	// Changed is true in the frame the user chose another destination.
	Changed bool
	// Pressed is the index activated in this frame, even when it was already
	// selected (a view may pop to its root), -1 when none.
	Pressed int
	// Rect is the bar's rectangle.
	Rect ui.Rect
}

// labelsShown reports whether a bottom bar draws its labels.
func (p NavBarProps) labelsShown() bool {
	switch p.Variant {
	case NavRail:
		return false
	case NavRailLabels:
		return true
	}
	return !p.HideLabels && !(p.WindowWidth > 0 && p.WindowWidth < tokens.NavBottomLabelsWidth)
}

// NavItemLookOf is the colors of one item in a state.
type NavItemLookOf struct {
	Background, Foreground ui.Color
	// Indicator is the color of the selection bar (accent), transparent when not selected.
	Indicator ui.Color
}

// NavItemLook returns what an item draws. The chosen one has the accent text,
// a bar on its leading edge (rail) or top edge (bottom) and, in the rail, the
// soft accent fill; it is also exposed as selected to assistive technology.
func NavItemLook(env theme.Env, v NavVariant, selected bool, s State) NavItemLookOf {
	p := env.P
	l := NavItemLookOf{Background: ui.Transparent, Foreground: p.TextSecondary, Indicator: ui.Transparent}
	switch {
	case selected:
		l.Foreground, l.Indicator = p.Accent, p.Accent
		if v != NavBottom {
			l.Background = p.AccentSoft
		}
		if s.Hovered && !s.Disabled && v == NavBottom {
			l.Background = p.Hover
		}
	case s.Hovered && !s.Disabled:
		l.Background, l.Foreground = p.Hover, p.Text
	}
	return l
}

// badgeText is the text of a count badge: the number, or "99+".
func badgeText(n int) string {
	if n > 99 {
		return "99+"
	}
	return strconv.Itoa(n)
}

// NavBar builds the bottom bar or the side rail and reports what the user did.
// Both are one tab list: Tab enters it at the chosen item, the arrows (all
// four) move the focus and the choice, Home and End jump to the ends. Build
// it every frame with the same Key.
func NavBar(c *ui.Context, p NavBarProps) NavBarResult {
	res := NavBarResult{Pressed: -1}
	n := len(p.Items)
	if n == 0 || (p.Selected == nil && !p.NoSelection) {
		return res
	}
	sel := p.Selected
	var scratch int
	if p.NoSelection {
		sel = &scratch // the tab list needs a chosen index: it is the first item, which is not drawn as chosen
	}
	key := p.Key
	if key == nil {
		key = "navbar"
	}
	cc := c.Key(key)
	env := theme.Of(cc)
	if *sel < 0 || *sel >= n {
		*sel = 0
	}
	before := *sel
	bottom := p.Variant == NavBottom
	labels := p.labelsShown()

	navBG := env.P.Surface
	if env.Dark {
		navBG = env.P.SurfaceRaised
	}
	scaled := textScale(c) > 1
	bottomH := tokens.NavBottomHeight
	railW, railLabelsW := tokens.NavRailWidth, tokens.NavRailWidthLabels
	railItemH, railPad, railGap := tokens.NavRailItemHeight, tokens.NavRailPad, tokens.NavRailGap
	railLabelGap, railItemPadX := tokens.NavRailLabelGap, tokens.NavRailItemPadX
	if env.Compact {
		bottomH = tokens.CompactNavBottomHeight
		railW, railLabelsW = tokens.CompactNavRailWidth, tokens.CompactNavRailWidthLabels
		railItemH, railPad, railGap = tokens.CompactNavRailItemHeight, tokens.CompactNavRailPad, tokens.CompactNavRailGap
		railLabelGap, railItemPadX = tokens.CompactNavRailLabelGap, tokens.CompactNavRailItemPadX
	}
	outer := ui.Box(cc).Role(ui.RoleNavigation).Label(p.AccessLabel).Background(navBG).Shrink(0)
	if bottom {
		if scaled {
			outer = outer.MinHeight(bottomH)
		} else {
			outer = outer.Height(bottomH)
		}
		outer = outer.AlignSelf(ui.Stretch).BorderWidth(tokens.BorderWidth, 0, 0, 0).BorderColor(env.P.Border)
	} else {
		w := railW
		if p.Variant == NavRailLabels {
			w = railLabelsW
		}
		outer = outer.Width(w).AlignSelf(ui.Stretch).BorderWidth(0, tokens.BorderWidth, 0, 0).BorderColor(env.P.Border)
	}
	res.Rect = outer.Bounds()
	outer.Children(func() {
		parts := ui.TabsBase(c, sel, n)
		list := parts.List.Label(p.AccessLabel)
		if bottom {
			list = list.Fill().Padding(0)
		} else {
			// The 1 DIP right border is part of the 56 or 176: pad 1 less there so the items are 40 and 160 wide.
			list = list.Column().Fill().Padding(railPad, railPad-tokens.BorderWidth, railPad, railPad).Gap(railGap)
		}
		list.Children(func() {
			for i, it := range p.Items {
				tab := parts.Tab(i).Disabled(it.Disabled).DimDisabled(false)
				tab = Probe(c, it.Probe, tab)
				st := stateOf(tab, it.Disabled)
				chosen := i == *sel && !p.NoSelection
				look := NavItemLook(env, p.Variant, chosen, st)
				name := it.AccessLabel
				if name == "" {
					name = it.Label
				}
				if p.NoSelection {
					tab = tab.Selected(false).AccessSelected(false)
				}
				tab = tab.Label(name).Radius(tokens.Radius).FocusRing(false).Shrink(0).
					Background(fade(tab, env, "bg", look.Background)).TextColor(fade(tab, env, "fg", look.Foreground))
				switch {
				case bottom:
					tab = tab.Grow(1).Shrink(1).MinWidth(0).AlignSelf(ui.Stretch).Column().AlignItems(ui.Center).Justify(ui.Center).Gap(tokens.NavBottomLabelGap).Padding(0, tokens.NavBottomItemPadX)
				case p.Variant == NavRail:
					tab = tab.Height(railItemH).AlignSelf(ui.Stretch).AlignItems(ui.Center).Justify(ui.Center)
				default:
					if scaled {
						tab = tab.MinHeight(railItemH).Padding(tokens.CallGapSmall, railItemPadX)
					} else {
						tab = tab.Height(railItemH).Padding(0, railItemPadX)
					}
					tab = tab.AlignSelf(ui.Stretch).AlignItems(ui.Center).Gap(railLabelGap)
				}
				if it.Disabled {
					tab = tab.Opacity(tokens.DisabledOpacityBar)
				} else {
					tab = tab.Cursor(ui.CursorPointer)
				}
				if !labels && it.Label != "" {
					tab = tab.Tooltip(it.Label)
				}
				if st.Focus {
					tab = supportOutline(tab, env, tokens.OutlineOffsetInset)
				}
				if !it.Disabled && tab.Clicked() {
					res.Pressed = i
				}
				tab.Children(func() {
					navItemBody(c, env, p, it, look, labels, bottom)
				})
			}
		})
	})
	res.Changed = *sel != before
	if p.NoSelection && res.Changed {
		// the keyboard moved the (hidden) choice: it is the user's choice now
		if res.Pressed < 0 {
			res.Pressed = *sel
		}
		if p.Selected != nil {
			*p.Selected = *sel
		}
	}
	return res
}

// navItemBody draws the icon, label, badge and selection bar of one item.
func navItemBody(c *ui.Context, env theme.Env, p NavBarProps, it NavItem, look NavItemLookOf, labels, bottom bool) {
	iconSize := tokens.NavIconSize
	if bottom {
		iconSize = tokens.NavBottomIconSize
	}
	// The selection bar: top edge of a bottom item, leading edge of a rail item.
	if look.Indicator != ui.Transparent {
		bar := ui.Box(c.Key("indicator")).Absolute().Background(look.Indicator).Radius(tokens.Radius).IgnoreInput(true).AccessHidden(true)
		if bottom {
			bar.Top(0).Left(0).Right(0).Margin(0, tokens.NavIndicatorInsetX).Height(tokens.TabsIndicatorHeight)
		} else {
			bar.Left(0).Top(tokens.NavIndicatorInsetY).Bottom(tokens.NavIndicatorInsetY).Width(tokens.NavSelectedBarWidth)
		}
	}
	badge := func(place badgePlace) {
		if it.Ringing {
			navRingBadge(c, env, place)
		} else if it.Badge > 0 {
			navBadge(c, env, it.Badge, it.BadgeTone, place)
		}
	}
	hasBadge := it.Ringing || it.Badge > 0
	ui.Box(c.Key("icon")).Shrink(0).Center().AccessHidden(true).Children(func() {
		if it.Icon != nil {
			ui.Icon(c, it.Icon).FontSize(iconSize).Shrink(0)
		}
		if hasBadge && bottom {
			badge(badgeCornerMid)
		}
	})
	if hasBadge && !bottom && !labels {
		badge(badgeCornerEdge)
	}
	if labels && it.Label != "" {
		Text(c, it.Label, tokens.NavLabel).SingleLine().Shrink(1).MinWidth(0)
	}
	if hasBadge && !bottom && labels {
		ui.Box(c.Key("grow")).Grow(1).AccessHidden(true)
		badge(badgeInline)
	}
}

// badgePlace says where a count pill sits.
type badgePlace uint8

const (
	badgeInline     badgePlace = iota // at the end of an expanded rail row
	badgeCornerMid                    // hanging on the icon's top right, from its middle (bottom bar: room on both sides)
	badgeCornerEdge                   // on the item's top right corner (collapsed rail: laid out against the 40 DIP item, not the 20 DIP icon, so a wide pill is not squeezed)
)

// navBadge is the count pill, 16 high: danger-solid with on-danger text (NavBadgeAlert) or success-solid with on-success text (NavBadgeLive).
func navBadge(c *ui.Context, env theme.Env, n int, tone NavBadgeTone, place badgePlace) {
	fill, text := NavBadgeColors(env, tone)
	b := ui.Row(c.Key("badge")).MinHeight(tokens.NavBadgeHeight).MinWidth(tokens.NavBadgeMinWidth).Padding(0, tokens.NavBadgePadX).
		Shrink(0).Center().Radius(tokens.NavBadgeHeight / 2).Background(fill).TextColor(text).IgnoreInput(true).AccessHidden(true)
	overhangY := tokens.NavBadgeOverhang
	if env.Compact {
		overhangY = tokens.NavBadgeOverhang - tokens.TabsIndicatorHeight
	}
	switch place {
	case badgeCornerMid:
		b = b.Absolute().Top(-overhangY).Left(tokens.NavIconSize - tokens.NavBadgeOverhang)
	case badgeCornerEdge:
		b = b.Absolute().Top(0).Right(tokens.NavBadgeEdgeRight)
	}
	b.Children(func() { Text(c, badgeText(n), tokens.NavBadgeText).SingleLine().Shrink(0).TextColor(text) })
}

// navRingBadge is the ringing badge: a round success-solid pill with a phone
// glyph in on-success (the colors of the Answer button) and the call pulse
// around it, a still ring under reduced motion. Same places as the count.
func navRingBadge(c *ui.Context, env theme.Env, place badgePlace) {
	size := tokens.NavRingBadgeSize
	b := ui.Row(c.Key("badge")).Size(size, size).Shrink(0).Center().Radius(size / 2).
		Background(env.P.SuccessSolid).TextColor(env.P.OnSuccess).IgnoreInput(true).AccessHidden(true)
	overhangY := tokens.NavBadgeOverhang
	if env.Compact {
		overhangY = tokens.NavBadgeOverhang - tokens.TabsIndicatorHeight
	}
	switch place {
	case badgeCornerMid:
		b = b.Absolute().Top(-overhangY).Left(tokens.NavIconSize - tokens.NavBadgeOverhang)
	case badgeCornerEdge:
		b = b.Absolute().Top(0).Right(tokens.NavBadgeEdgeRight)
	}
	b.Children(func() {
		ui.Icon(c, IconPhoneIncoming).FontSize(tokens.NavRingBadgeIcon).Shrink(0)
		col := env.P.SuccessSolid
		if !env.ReduceMotion {
			side := size*tokens.PulseScale + 2*tokens.PulseStaticWidth
			off := (side - size) / 2
			ui.Box(c.Key("halo")).Absolute().Left(-off).Top(-off).Size(side, side).IgnoreInput(true).AccessHidden(true).
				Draw(pulsePainter(col, size, tokens.PulseScale, tokens.PulseAlpha, tokens.PulseStaticWidth))
			return
		}
		gap := tokens.PulseStaticWidth + tokens.PulseStaticGap
		ui.Box(c.Key("halo")).Absolute().Left(-gap).Top(-gap).Size(size+2*gap, size+2*gap).Radius(size/2+gap).
			Border(tokens.PulseStaticWidth, col).IgnoreInput(true).AccessHidden(true)
	})
}
