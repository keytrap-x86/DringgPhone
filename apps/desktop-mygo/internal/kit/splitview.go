package kit

import (
	"math"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// LayoutMode is the adaptive mode of the main window (docs/ui-spec.md 3.1).
// The zero value ModeUnset means "no previous mode", for the first frame.
type LayoutMode uint8

const (
	// ModeUnset has no mode yet: ModeFor then uses the raw breakpoints.
	ModeUnset LayoutMode = iota
	// ModeCompact (W < 680): one pane at a time, bottom bar.
	ModeCompact
	// ModeMedium (680 <= W < 1000): rail of 56, list and detail.
	ModeMedium
	// ModeWide (W >= 1000): rail of 176 with labels, list and detail.
	ModeWide
)

// String names the mode.
func (m LayoutMode) String() string {
	switch m {
	case ModeCompact:
		return "compact"
	case ModeMedium:
		return "medium"
	case ModeWide:
		return "wide"
	}
	return "unset"
}

// breakpoint is the width at which a mode starts.
func (m LayoutMode) breakpoint() float32 {
	switch m {
	case ModeMedium:
		return tokens.BreakpointMedium
	case ModeWide:
		return tokens.BreakpointWide
	}
	return 0
}

// ModeFor decides the mode of a window of the given width from the previous
// one, with the hysteresis of docs/ui-spec.md 3.1: going down a mode happens
// as the width falls below its breakpoint; going up needs tokens.Hysteresis
// (16) DIPs more than the breakpoint (696 for medium, 1016 for wide). So a
// window resized across 680 does not flap: it stays compact up to 695 and
// medium down to 680. With ModeUnset (the first frame) the raw breakpoints
// apply. A jump across both breakpoints settles in one call. A width that is
// not a number or is negative is compact. Pure.
func ModeFor(width float32, prev LayoutMode) LayoutMode {
	if width != width || width < 0 { // NaN
		return ModeCompact
	}
	if prev < ModeCompact || prev > ModeWide {
		switch {
		case width >= tokens.BreakpointWide:
			return ModeWide
		case width >= tokens.BreakpointMedium:
			return ModeMedium
		}
		return ModeCompact
	}
	m := prev
	for m > ModeCompact && width < m.breakpoint() {
		m--
	}
	for m < ModeWide && width >= (m+1).breakpoint()+tokens.Hysteresis {
		m++
	}
	return m
}

// SplitLayout is what SplitView tells its builders: the mode, and the width of
// each pane (the nav width is 0 in the compact mode, where the bar is at the
// bottom).
type SplitLayout struct {
	Mode                             LayoutMode
	Width                            float32
	NavWidth, ListWidth, DetailWidth float32
	// ShowDetail is true when the single pane of the compact mode is the detail.
	ShowDetail bool
}

// NavVariant is the NavBar variant that goes with the mode.
func (l SplitLayout) NavVariant() NavVariant {
	switch l.Mode {
	case ModeMedium:
		return NavRail
	case ModeWide:
		return NavRailLabels
	}
	return NavBottom
}

// SplitWidths returns the pane widths of a mode in a window of width w. The
// list pane takes tokens.ListPaneFraction of the room beside the rail,
// clamped to 280..320 in the medium mode and fixed at 320 in the wide one; the
// detail pane takes the rest. The spec's minimum detail widths (360 and 504)
// are soft: at 680 the detail is 344 because the list cannot go below 280.
// The widths always add up to w or less, down to a width of 0, so no width
// from 320 to 1600 makes the layout overflow. Pure.
func SplitWidths(w float32, mode LayoutMode) (nav, list, detail float32) {
	return SplitWidthsCompact(w, mode, false)
}

// SplitWidthsCompact returns the pane widths of a mode, using the compact rail
// widths when compact mode is active. Pure.
func SplitWidthsCompact(w float32, mode LayoutMode, compact bool) (nav, list, detail float32) {
	if w < 0 || w != w {
		w = 0
	}
	railW, railLabelsW := tokens.NavRailWidth, tokens.NavRailWidthLabels
	if compact {
		railW, railLabelsW = tokens.CompactNavRailWidth, tokens.CompactNavRailWidthLabels
	}
	switch mode {
	case ModeMedium, ModeWide:
		nav = railW
		list = float32(math.Floor(float64((w - nav) * tokens.ListPaneFraction)))
		list = min(max(list, tokens.ListPaneMin), tokens.ListPaneMax)
		if mode == ModeWide {
			nav, list = railLabelsW, tokens.ListPaneMax
		}
		nav = min(nav, w)
		list = min(list, w-nav)
		return nav, list, w - nav - list
	}
	return 0, w, w
}

// SplitViewProps describes the adaptive container of the main window.
type SplitViewProps struct {
	// Width is the room the container gets; zero uses the window width.
	Width float32
	// Mode is the application's current mode, updated in place with ModeFor
	// each frame (so the hysteresis has its previous value); nil decides from
	// the width alone, without hysteresis.
	Mode *LayoutMode
	// ShowDetail is the top of the compact stack: false shows the list, true
	// the detail. Medium and wide show both.
	ShowDetail bool
	// Nav builds the navigation: placed at the bottom in the compact mode, on
	// the left otherwise. List and Detail build the two panes; each receives
	// the layout. Any may be nil.
	Nav, List, Detail func(l SplitLayout)
	Key               any
}

// SplitViewResult is what the container reports.
type SplitViewResult struct {
	Layout SplitLayout
	Rect   ui.Rect
	// Pane is the pane the compact mode builds this frame (PaneList or
	// PaneDetail; PaneBoth in the medium and wide modes). Swapped is true in the
	// first frame after the compact mode changed pane (a push or a pop): the pane
	// that had the focus is no longer built, so the focus is on nothing, and the
	// application restores it then: Focus() on the row it came from when the list
	// is back, on the detail's first control when it was pushed.
	Pane    SplitPane
	Swapped bool
}

// SplitPane names what SplitView builds in a frame.
type SplitPane uint8

const (
	// PaneBoth: list and detail side by side (medium and wide).
	PaneBoth SplitPane = iota
	// PaneList and PaneDetail: the single pane of the compact mode.
	PaneList
	PaneDetail
)

// SplitView lays out [nav][list][detail] by mode and never overflows its
// width. In the compact mode it shows the list or the detail alone above the
// bottom bar, with the slide of docs/ui-spec.md 10 (240 ms, instant under
// reduced motion) between them; a pane that is no longer shown is not built,
// so it takes no focus. The panes are clipped at their widths and take the
// room the layout gave them: a child that is wider than its pane is the
// child's defect, not an overflow of the window.
func SplitView(c *ui.Context, p SplitViewProps) SplitViewResult {
	var res SplitViewResult
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	env := theme.Of(cc)
	w := p.Width
	if w == 0 {
		ww, _ := cc.Size()
		w = ww
	}
	prev := ModeUnset
	if p.Mode != nil {
		prev = *p.Mode
	}
	mode := ModeFor(w, prev)
	if p.Mode != nil {
		*p.Mode = mode
	}
	pane := PaneBoth
	if mode == ModeCompact {
		pane = PaneList
		if p.ShowDetail {
			pane = PaneDetail
		}
	}
	nav, list, detail := SplitWidthsCompact(w, mode, env.Compact)
	l := SplitLayout{Mode: mode, Width: w, NavWidth: nav, ListWidth: list, DetailWidth: detail, ShowDetail: p.ShowDetail}
	res.Layout = l
	call := func(f func(SplitLayout)) {
		if f != nil {
			f(l)
		}
	}
	root := ui.Box(cc).Fill().Background(env.P.Surface).TextColor(env.P.Text).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch)
	if mode == ModeCompact {
		root = root.Column()
	} else {
		root = root.Row()
	}
	res.Rect = root.Bounds()
	res.Pane = pane
	last := ui.Local(root, "pane", func() SplitPane { return pane })
	res.Swapped = *last != pane
	*last = pane
	root.Children(func() {
		if mode == ModeCompact {
			pane := ui.Column(c.Key(p.ShowDetail)).Grow(1).Shrink(1).MinWidth(0).MinHeight(0).Justify(ui.Start).Clip().
				Transition(slideTransition(env, p.ShowDetail))
			pane.Children(func() {
				if p.ShowDetail {
					call(p.Detail)
				} else {
					call(p.List)
				}
			})
			call(p.Nav)
			return
		}
		call(p.Nav)
		ui.Column(c.Key("list")).Width(list).Shrink(0).MinHeight(0).Justify(ui.Start).Clip().BorderWidth(0, tokens.BorderWidth, 0, 0).BorderColor(env.P.Border).
			Children(func() { call(p.List) })
		ui.Column(c.Key("detail")).Grow(1).Shrink(1).MinWidth(0).MinHeight(0).Justify(ui.Start).Clip().Children(func() { call(p.Detail) })
	})
	return res
}

// slideTransition is the compact push and pop: the pane comes in sliding from
// the side it is on, over MotionSlideDuration; none under reduced motion.
func slideTransition(env theme.Env, detail bool) ui.ElementTransition {
	tr := ui.ElementTransition{Duration: tokens.MotionSlideDuration, Ease: ui.CubicBezier(tokens.MotionSlideEase[0], tokens.MotionSlideEase[1], tokens.MotionSlideEase[2], tokens.MotionSlideEase[3])}
	x := -tokens.MotionSlideOffsetPercent
	if detail {
		x = tokens.MotionSlideOffsetPercent
	}
	tr.Enter = &ui.Motion{XPercent: x, Opacity: tokens.MotionSlideStartOpacity}
	if env.ReduceMotion {
		tr.Duration = -1
	}
	return tr
}
