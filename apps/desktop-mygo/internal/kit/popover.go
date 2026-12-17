package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// PopoverSide is the side of the anchor a Popover opens on.
type PopoverSide uint8

const (
	// PopoverBelow is the preferred side of a control in a top bar.
	PopoverBelow PopoverSide = iota
	// PopoverAbove is the preferred side of a control in a bottom bar.
	PopoverAbove
)

// PopoverAlign says which edge of the panel lines up with which edge of the anchor.
type PopoverAlign uint8

const (
	// PopoverAlignStart lines the start (left) edges up: the panel extends to the right of the anchor's start.
	PopoverAlignStart PopoverAlign = iota
	// PopoverAlignEnd lines the end (right) edges up: the panel extends to the left of the anchor's end.
	PopoverAlignEnd
)

// PopoverPlacement is where a panel of a given size goes.
type PopoverPlacement struct {
	// Side is the side it opens on after the flip.
	Side PopoverSide
	// X and Y are the top-left corner of the panel in window DIPs.
	X, Y float32
	// MaxHeight is the room on that side; a panel taller than it scrolls inside.
	MaxHeight float32
}

// PlacePopover is the pure placement rule of Popover: a panel of panelW x panelH (the size it had in the previous frame, the
// cap while unknown) opens on the preferred side of the anchor rectangle, kept PopoverOffset from it; it FLIPS to the other side
// when it would leave the window there and the other side has more room; its height is capped at the room of the side it took
// (never below PopoverMinHeight: it scrolls inside); horizontally its start or end edge lines up with the anchor's, and it is
// then moved into the window, PopoverEdgeGap from its edges (a panel wider than the window less the gaps is put at the gap).
func PlacePopover(anchor ui.Rect, panelW, panelH, winW, winH float32, prefer PopoverSide, align PopoverAlign) PopoverPlacement {
	off, edge := tokens.PopoverOffset, tokens.PopoverEdgeGap
	below := winH - (anchor.Y + anchor.H) - off - edge
	above := anchor.Y - off - edge
	side := prefer
	switch {
	case prefer == PopoverBelow && panelH > below && above > below:
		side = PopoverAbove
	case prefer == PopoverAbove && panelH > above && below > above:
		side = PopoverBelow
	}
	room := below
	if side == PopoverAbove {
		room = above
	}
	room = max(room, tokens.PopoverMinHeight)
	hh := min(panelH, room)
	var pl PopoverPlacement
	pl.Side, pl.MaxHeight = side, room
	if side == PopoverBelow {
		pl.Y = anchor.Y + anchor.H + off
	} else {
		pl.Y = anchor.Y - off - hh
	}
	pl.X = anchor.X
	if align == PopoverAlignEnd {
		pl.X = anchor.X + anchor.W - panelW
	}
	pl.X = max(edge, min(pl.X, winW-edge-panelW))
	return pl
}

// PopoverFits reports whether a window of this width shows the status-style panel as a Popover; narrower windows use a modal
// Dialog (tokens.PopoverMinWindowWidth).
func PopoverFits(windowWidth float32) bool { return windowWidth >= tokens.PopoverMinWindowWidth }

// PopoverProps describes one Popover.
type PopoverProps struct {
	// Open is the application's flag: the panel shows while *Open is true. Escape, a press outside, and the focus leaving set it
	// to false. Nil never shows.
	Open *bool
	// Key gives a stable identity; each popover of a view needs its own.
	Key any
	// Anchor is the control the panel hangs from (a StatusChipResult embeds it). It must be built earlier in the same frame:
	// its rectangle places the panel, a press on it is not "outside", and it gets the focus back when the panel closes.
	Anchor ui.Element
	// AccessLabel names the panel for screen readers (role dialog, not modal). Required.
	AccessLabel string
	// Prefer and Align place the panel (see PlacePopover). The defaults: below, start-aligned.
	Prefer PopoverSide
	Align  PopoverAlign
	// Width is the width of the panel; 0 uses tokens.PopoverWidth. It is capped at the window less the edge gaps, and a panel
	// never goes under tokens.PopoverMinWidth unless the window is narrower.
	Width float32
	// Body builds the content, in a scrolling column with the panel's padding.
	Body func()
	// NoRestoreOnClose skips returning focus to Anchor when the caller closes
	// the popover programmatically (e.g. a navigation button inside the popover
	// that opens a form which should keep focus).
	NoRestoreOnClose bool
	// Rects, when set, receives the panel's rectangle under RectKey (default "popover:<Key>") while it shows.
	Rects   *OverlayRects
	RectKey string
}

// PopoverResult is what a Popover reports for one frame.
type PopoverResult struct {
	// Shown is true while the panel is built in this frame.
	Shown bool
	// Closed is why it closed in this frame: CloseDismiss (Escape or a press outside), CloseFocus (the focus left it), else
	// CloseNone. A close by the application (it set *Open to false) is not reported.
	Closed CloseReason
	// Panel is the committed rectangle of the previous frame (zero until the second frame); Side the side it is on.
	Panel ui.Rect
	Side  PopoverSide
}

// CloseFocus is the CloseReason of a Popover whose focus left it (Tab moved on, or a click on another control that takes the
// focus).
const CloseFocus CloseReason = CloseDismiss + 1

type popoverState struct {
	shown   bool
	inside  bool
	w, h    float32
	side    PopoverSide
	hasSize bool
}

// ResetPopover clears remembered open state on anchor when a caller switches
// away from Popover (for example, to a Dialog at narrow widths) so returning
// later never mistakes the old state for an application close and steals focus.
func ResetPopover(anchor ui.Element) {
	if !anchor.Valid() {
		return
	}
	st := ui.Local(anchor, "kit-popover", func() popoverState { return popoverState{} })
	st.shown, st.inside = false, false
}

// Popover shows a non-modal panel anchored to a control while *p.Open is true: below it (or above, per Prefer) with a flip when
// it would leave the window, start- or end-aligned, as wide as tokens.PopoverWidth allows. Unlike Dialog it has no backdrop and
// does not trap the focus; the page behind stays usable and a press on it closes the panel.
//
// Keyboard and focus (WAI-ARIA, non-modal dialog): when it opens the focus moves into the panel (to the panel itself, the first
// Tab goes to its first control, in tree order; the panel is the anchor's popover, so Tab leaves the anchor into it and
// Shift+Tab walks back); Escape closes it and the focus returns to the anchor; a press outside closes it and the press goes on
// to what is under the pointer, which keeps the focus it took (the anchor does not steal it); when the focus moves out of the
// panel and the anchor (Tab past the last control) it closes. A close by the application (a button inside it that navigates)
// also returns the focus to the anchor. The panel has role dialog, named AccessLabel; the anchor should tell HasPopup and
// Expanded.
//
// Motion: it scales from 0.985 and fades in 140 ms (out 100 ms), at once under reduced motion. Build it every frame, after the
// anchor and the content it covers.
func Popover(c *ui.Context, p PopoverProps) PopoverResult {
	var res PopoverResult
	if p.Open == nil {
		return res
	}
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	env := theme.Of(cc)
	w, h := cc.Size()
	rectKey := rectID("popover", p.RectKey, p.Key)
	st := ui.Local(p.Anchor, "kit-popover", func() popoverState { return popoverState{} })
	// the application closed it between frames: the focus goes back to the anchor
	if st.shown && !*p.Open {
		st.shown, st.inside = false, false
		if !p.NoRestoreOnClose {
			p.Anchor.Focus()
		}
	}
	if !*p.Open {
		p.Rects.Remove(rectKey)
		return res
	}
	wasShown := st.shown
	st.shown = true
	res.Side = st.side

	width := p.Width
	if width == 0 {
		width = tokens.PopoverWidth
	}
	width = max(width, tokens.PopoverMinWidth)
	width = min(width, w-2*tokens.PopoverEdgeGap)
	pw, ph := width, float32(0)
	if st.hasSize {
		pw, ph = st.w, st.h
	}
	if ph == 0 {
		ph = h // unknown: the whole window, so the first frame does not flip on a guess
	}
	anchor := p.Anchor.Bounds()
	pl := PlacePopover(anchor, pw, ph, w, h, p.Prefer, p.Align)
	if !st.hasSize {
		pl.Side = p.Prefer
	}
	st.side = pl.Side
	res.Side = pl.Side

	var panelRect ui.Rect
	closedBy := CloseNone
	pop := ui.PopoverBase(cc, p.Anchor, p.Open, func(panel ui.Element) {
		sh := tokens.ShadowMenu
		tr := ui.ElementTransition{Duration: tokens.MotionDuration, ExitDuration: tokens.MotionExit, Ease: tokens.Ease, Shadows: true,
			Enter: &ui.Motion{Scale: tokens.MotionDialogScale, Flip: true}, Exit: &ui.Motion{Scale: tokens.MotionDialogScale, Flip: true}}
		if env.ReduceMotion {
			tr.Duration, tr.ExitDuration = -1, -1
		}
		at, self := ui.AnchorBottomLeft, ui.AnchorTopLeft
		switch {
		case pl.Side == PopoverBelow && p.Align == PopoverAlignEnd:
			at, self = ui.AnchorBottomRight, ui.AnchorTopRight
		case pl.Side == PopoverAbove && p.Align == PopoverAlignStart:
			at, self = ui.AnchorTopLeft, ui.AnchorBottomLeft
		case pl.Side == PopoverAbove:
			at, self = ui.AnchorTopRight, ui.AnchorBottomRight
		}
		// the gap to the anchor: MyGo keeps a top margin for a panel below, and its own flip puts the margin on the other side;
		// the side is chosen here, so the margin is given on the side facing the anchor
		gap := [4]float32{tokens.PopoverOffset, 0, 0, 0}
		if pl.Side == PopoverAbove {
			gap = [4]float32{0, 0, tokens.PopoverOffset, 0}
		}
		popPad, popGap := tokens.PopoverPadding, tokens.PopoverGap
		if env.Compact {
			popPad, popGap = tokens.CompactPopoverPadding, tokens.CompactPopoverGap
		}
		panel = panel.AttachTo(p.Anchor, at, self).Margin(gap[0], gap[1], gap[2], gap[3]).
			AttachEdgeMargin(tokens.PopoverEdgeGap).AttachedOrigin().
			Width(width).MaxHeight(pl.MaxHeight).
			Padding(popPad).Background(env.P.SurfaceRaised).Border(tokens.BorderWidth, env.P.Border).
			Radius(tokens.Radius).Shadow(sh.X, sh.Y, sh.Blur, sh.Spread, sh.Resolve(env.P)).TextColor(env.P.Text).
			Role(ui.RoleDialog).Label(p.AccessLabel).Focusable().FocusRing(false).Transition(tr)
		if !wasShown {
			panel = panel.AutoFocus()
		}
		panelRect = panel.Bounds()
		if panel.FocusWithin() {
			st.inside = true
		} else if st.inside && panel.FocusLeft() {
			closedBy = CloseFocus
		}
		ui.Scroll(cc.Key("popover-scroll")).MinHeight(0).Shrink(1).Children(func() {
			if p.Body != nil {
				ui.Column(cc.Key("popover-body")).AlignItems(ui.Stretch).Gap(popGap).Children(p.Body)
			}
		})
	})
	res.Panel = panelRect
	if panelRect.W > 0 && panelRect.H > 0 {
		st.w, st.h, st.hasSize = panelRect.W, panelRect.H, true
	}
	switch {
	case pop.Valid() && pop.Dismissed():
		// Escape or a press outside (which also moves the focus to what was pressed: that is the dismissal, not a focus close)
		res.Closed = CloseDismiss
		if !pop.PressedOutside() {
			p.Anchor.Focus() // Escape: the focus goes back to the control that opened it
		}
	case closedBy == CloseFocus:
		*p.Open = false
		res.Closed = CloseFocus
	}
	if res.Closed != CloseNone {
		st.shown, st.inside = false, false
	}
	res.Shown = *p.Open
	if res.Shown {
		p.Rects.Set(rectKey, panelRect)
	} else {
		p.Rects.Remove(rectKey)
	}
	return res
}
