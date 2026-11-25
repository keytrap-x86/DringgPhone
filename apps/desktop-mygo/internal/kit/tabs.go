package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// TabsVariant selects one of the three tab looks of the app.
type TabsVariant uint8

const (
	// TabsSettings is .settings-tabs of the settings dialog (ui-spec 4.3):
	// 13 / 500 labels, min height 32, padding 6 / 10, muted until selected
	// (accent), hover fill, 2 DIP sliding indicator, 1 DIP rule below.
	TabsSettings TabsVariant = iota
	// TabsLibrary is .library-tabs of the computer library (ui-spec 5.3):
	// the same strip with 14 DIP icons, 7 DIP gap and a rule below. A tab
	// with Right set sits at the far end (margin-left: auto).
	TabsLibrary
	// TabsViewer is the strip of the viewer window (ui-spec 5.2): boxes of
	// at most 190 DIPs with a state dot, a 11 px mono label, a 2 DIP accent
	// underline when selected, a close button and a new-session button.
	TabsViewer
)

// Tab describes one tab of a Tabs strip.
type Tab struct {
	// Label is the visible text, already translated. Accessible name too.
	Label string
	// Icon is drawn before the label (library variant).
	Icon *ui.SVG
	// Disabled leaves the tab out of the arrow keys and the pointer.
	Disabled bool
	// Right pushes the tab to the far end of the strip (library variant).
	Right bool

	// Viewer variant only.

	// Tooltip is the text of the native title tooltip of the tab.
	Tooltip string
	// Dot is the color of the 5 DIP state dot; the zero Color means muted.
	// NoDot hides it, DotFaded draws it at 50 % (ended sessions).
	Dot             ui.Color
	NoDot, DotFaded bool
	// Heading builds extra inline content after the label and Metrics a
	// second line below it; both are only built on the selected tab, as the
	// source shows the connection line and the metrics there.
	Heading, Metrics func()
	// CloseLabel, when set, shows the 25 x 27 close button named so.
	CloseLabel string
	// CloseTooltip is the native title tip of the close button (it may differ
	// from its accessible name: "Fermer la session" and "Fermer la session
	// {code}"). Empty shows none.
	CloseTooltip string
}

// TabsProps describes one strip. The tabs are a roving group: one tab takes
// the keyboard focus, Left and Right move it and wrap, Home and End jump to
// the ends, and the selection follows the focus.
type TabsProps struct {
	// Key identifies the strip when a view builds several; default "tabs".
	Key any
	// Variant picks the look.
	Variant TabsVariant
	// Selected is the application's index of the chosen tab; the strip
	// writes it when the user chooses another.
	Selected *int
	Tabs     []Tab
	// AccessLabel names the tab list for screen readers (aria-label).
	AccessLabel string
	// Width is the width of the container of the library strip (the container
	// query of the source): at 460 or less the labels are 12 px with a 6 DIP
	// icon gap. Zero uses the window width.
	Width float32
	// Gutter is the dialog gutter of the settings variant: the strip pads
	// its sides by Gutter - 10. Zero means tokens.SettingsGutter.
	Gutter float32
	// NewLabel, when set, shows the viewer's "+" button named so.
	NewLabel string
	// Rects, when set, receives the rectangles of the viewer tabs' tooltips
	// while they show (see Tooltip).
	Rects *OverlayRects

	// Viewer variant only; all three are per frame, like ScrollIntoView and
	// Focus (the application raises them in the frame they apply to).

	// ScrollSelected scrolls the selected tab's box into view as little as
	// shows it (scrollIntoView, block and inline nearest), for when the
	// selection or the strip's size changed.
	ScrollSelected bool
	// FocusSelected gives the keyboard focus to the selected tab, for after
	// a tab was activated or closed.
	FocusSelected bool
	// Panel, when set, returns the element holding the content of the selected
	// tab, built earlier in the same frame: the selected tab gets aria-controls
	// to it. It is called during the build and never kept.
	Panel func() ui.Element
	// OnSelectedTab, when set, is called during the build with the selected
	// tab's element, valid for this frame only: the panel it controls takes its
	// name with LabelledBy. The element must not be kept after the call.
	OnSelectedTab func(tab ui.Element)
}

// TabsResult is what a strip reports for one frame.
type TabsResult struct {
	// Changed is true in the frame the user chose another tab.
	Changed bool
	// Pressed is the index of the tab the user pressed in this frame, even when
	// it was already selected (a re-selection is not a Changed), -1 when none.
	// The library strip uses it: "Mon compte" refreshes on every press.
	Pressed int
	// Closed is the index of the tab whose close button was pressed, -1
	// when none. The application removes the tab and fixes Selected.
	Closed int
	// New is true when the new-session button was pressed.
	New bool
	// Rect is the strip's committed rectangle of the previous frame.
	Rect ui.Rect
	// ViewW is the width of the scrolling area that shows the tabs (viewer
	// variant, previous frame), which the source's ResizeObserver watches:
	// it changes with the window, not with what the tabs hold.
	ViewW float32
}

// Tabs builds a tab strip and returns what the user did in this frame.
// Build it every frame with the same Key; it keeps no state of its own but
// the sliding indicator's animation.
func Tabs(c *ui.Context, p TabsProps) TabsResult {
	res := TabsResult{Closed: -1, Pressed: -1}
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

	switch p.Variant {
	case TabsViewer:
		res.Rect = viewerTabs(cc, env, p, &res)
	default:
		res.Rect = stripTabs(cc, env, p, &res.Pressed)
	}
	res.Changed = *p.Selected != before
	return res
}

// stripTabs builds the settings and library variants: a bordered row of
// text tabs with a sliding indicator.
func stripTabs(c *ui.Context, env theme.Env, p TabsProps, pressed *int) (rect ui.Rect) {
	sel := *p.Selected
	gutter := p.Gutter
	if gutter == 0 {
		gutter = tokens.SettingsGutter
	}
	// The outer row carries the rule and the horizontal padding; the list
	// scrolls inside it when the tabs do not fit (overflow-x: auto).
	pad := float32(0)
	if p.Variant == TabsSettings {
		pad = gutter - tokens.TabsPaddingX
	}
	style := tokens.SettingsTab
	gap := float32(0)
	icon := tokens.TabsLibraryIconSize
	if p.Variant == TabsLibrary {
		style = tokens.LibraryTab
		gap = tokens.TabsLibraryIconGap
		cw := p.Width
		if cw == 0 {
			cw, _ = c.Size()
		}
		if cw <= tokens.LibraryNarrowWidth {
			style, gap = tokens.LibraryTabNarrow, tokens.TabsLibraryIconGapNarrow
		}
	}
	outer := ui.Row(c.Key("strip")).Shrink(0).Padding(0, pad).
		BorderWidth(0, 0, tokens.BorderWidth, 0).BorderColor(env.P.Border)
	outer.Children(func() {
		sc := ui.ScrollHorizontal(c.Key("scroll")).Grow(1).MinWidth(0)
		// The list fills the scroll area (the right-aligned tab sits at its far
		// end) and overflows it when the tabs do not fit: the area's width of the
		// previous frame is its minimum width.
		scrollW := sc.Bounds().W
		sc.Children(func() {
			parts := ui.TabsBase(c, p.Selected, len(p.Tabs))
			list := parts.List.Label(p.AccessLabel)
			rect = list.Bounds()
			var selBounds ui.Rect
			list.Gap(tokens.TabsGap).Grow(1).Shrink(0).MinWidth(scrollW).Children(func() {
				for i, t := range p.Tabs {
					if p.Variant == TabsLibrary && t.Right {
						ui.Box(c.Key("spacer")).Grow(1) // margin-left: auto
					}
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
					if p.Variant == TabsLibrary {
						tab = tab.Radius(tokens.Radius)
					}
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

// viewerTabs builds the viewer's session strip (ui-spec 5.2, ViewerWindow
// 141-160): each session is a box holding the tab button and its close
// button; the strip ends with the new-session button.
func viewerTabs(c *ui.Context, env theme.Env, p TabsProps, res *TabsResult) (rect ui.Rect) {
	sel := *p.Selected
	ui.Row(c.Key("strip")).Shrink(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
		// scrollbar-width: none: the strip scrolls by wheel, touch and focus only.
		sc := ui.ScrollHorizontal(c.Key("scroll")).Shrink(1).MinWidth(0).Scrollbars(false)
		res.ViewW = sc.Bounds().W
		sc.Children(func() {
			parts := ui.TabsBase(c, p.Selected, len(p.Tabs))
			list := parts.List.Label(p.AccessLabel)
			rect = list.Bounds()
			list.Shrink(0).AlignItems(ui.Stretch).Children(func() {
				for i, t := range p.Tabs {
					i, t := i, t
					selected := i == sel
					box := ui.Row(c.Key(i)).Shrink(0).AlignItems(ui.Center).Height(tokens.ViewerTabHeight + tokens.BorderWidthActive)
					if !selected {
						box = box.MaxWidth(tokens.ViewerTabMaxWidth)
					}
					hovered := box.Hovered()
					bg := ui.Transparent
					switch {
					case selected:
						bg = env.P.SurfaceRaised
					case hovered:
						bg = env.P.Hover
					}
					under := ui.Transparent
					if selected {
						under = env.P.Accent
					}
					box = box.Background(fade(box, env, "bg", bg)).
						BorderWidth(0, 0, tokens.BorderWidthActive, 0).BorderColor(fade(box, env, "under", under))
					if selected && p.ScrollSelected {
						box = box.ScrollIntoView()
					}
					box.Children(func() {
						tab := parts.Tab(i).Disabled(t.Disabled)
						st := stateOf(tab, t.Disabled)
						fg := env.P.TextSecondary
						if selected {
							fg = env.P.Text
						}
						tab = tab.Label(t.Label).Height(tokens.ViewerTabHeight).
							Padding(0, tokens.ViewerTabPadEnd, 0, tokens.ViewerTabPadStart).Gap(tokens.ViewerTabGap).
							AlignItems(ui.Center).Shrink(1).MinWidth(0).FocusRing(false).TextColor(fade(tab, env, "fg", fg))
						if st.Focus {
							tab = supportOutline(tab, env, tokens.OutlineOffsetInset)
						}
						if selected {
							if p.FocusSelected {
								tab = tab.Focus()
							}
							if p.Panel != nil {
								tab = tab.Controls(p.Panel())
							}
							if p.OnSelectedTab != nil {
								p.OnSelectedTab(tab)
							}
						}
						tab.Children(func() {
							if !t.NoDot {
								dot := t.Dot
								if dot == (ui.Color{}) {
									dot = env.P.TextMuted
								}
								if t.DotFaded {
									dot = dot.Alpha(tokens.ViewerTabDotFaded)
								}
								d := ui.Box(c.Key("dot")).Width(tokens.ViewerTabDot).Height(tokens.ViewerTabDot).Radius(tokens.ViewerTabDot / 2).
									Background(dot).Shrink(0)
								if selected {
									d.AlignSelf(ui.Start).Margin(tokens.ViewerTabDotSelected, 0, 0, 0)
								}
							}
							ui.Column(c.Key("content")).Shrink(1).MinWidth(0).Children(func() {
								ui.Row(c.Key("heading")).AlignItems(ui.Center).Gap(tokens.ViewerTabGap).MinWidth(0).Children(func() {
									Text(c, t.Label, tokens.ViewerTabTitle).SingleLine().Shrink(1).MinWidth(0)
									if selected && t.Heading != nil {
										t.Heading()
									}
								})
								if selected && t.Metrics != nil {
									t.Metrics()
								}
							})
						})
						if t.Tooltip != "" {
							Tooltip(c, tab, TooltipProps{Text: t.Tooltip, Rects: p.Rects})
						}
						if t.CloseLabel != "" {
							cb := ui.ButtonBase(c.Key("close"))
							cst := stateOf(cb, false)
							cbg, cfg := ui.Transparent, env.P.TextMuted
							if cst.Hovered {
								cbg, cfg = env.P.SurfaceMuted, env.P.Text
							}
							cb = cb.Label(t.CloseLabel).Width(tokens.ViewerTabCloseWidth).Height(tokens.ViewerTabCloseHeight).
								Margin(0, tokens.ViewerTabCloseMargin).Shrink(0).Center().Radius(tokens.Radius).FocusRing(false).
								Cursor(ui.CursorPointer).Background(fade(cb, env, "bg", cbg)).TextColor(fade(cb, env, "fg", cfg))
							if cst.Focus {
								cb = supportOutline(cb, env, tokens.OutlineOffsetInset)
							}
							cb.Children(func() { ui.Icon(c, IconX).FontSize(tokens.ViewerTabCloseIcon) })
							Tooltip(c, cb, TooltipProps{Text: t.CloseTooltip, Rects: p.Rects})
							if cb.Clicked() && res.Closed < 0 {
								res.Closed = i
							}
						}
						// Right rule (border-inline-end); the underline is the box's bottom border.
						ui.Box(c.Key("rule")).Absolute().Top(0).Bottom(0).Right(0).Width(tokens.BorderWidth).
							Background(env.P.Border).IgnoreInput(true)
					})
				}
			})
		})
		if p.NewLabel != "" {
			nb := ui.ButtonBase(c.Key("new"))
			nst := stateOf(nb, false)
			nbg, nfg := ui.Transparent, env.P.TextMuted
			if nst.Hovered {
				nbg, nfg = env.P.SurfaceMuted, env.P.Text
			}
			nb = nb.Label(p.NewLabel).Width(tokens.ViewerNewTabWidth).Height(tokens.ViewerNewTabHeight).
				Margin(0, tokens.ViewerNewTabMargin).Shrink(0).Center().Radius(tokens.Radius).FocusRing(false).
				Cursor(ui.CursorPointer).Background(fade(nb, env, "bg", nbg)).TextColor(fade(nb, env, "fg", nfg))
			if nst.Focus {
				nb = supportOutline(nb, env, tokens.OutlineOffsetInset)
			}
			nb.Children(func() { ui.Icon(c, IconPlus).FontSize(tokens.ViewerNewTabIcon) })
			Tooltip(c, nb, TooltipProps{Text: p.NewLabel, Rects: p.Rects})
			if nb.Clicked() {
				res.New = true
			}
		}
	})
	return rect
}
