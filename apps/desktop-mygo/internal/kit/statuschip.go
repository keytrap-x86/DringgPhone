package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// ChipState is the aggregate state a StatusChip shows (docs/ui-spec.md 5).
// Every state has its own glyph shape, so that the collapsed chip never relies
// on colour.
type ChipState uint8

const (
	// ChipOK: everything works ("Ready"). Check mark in the success colour.
	ChipOK ChipState = iota
	// ChipConnecting: registering or reconnecting. A turning spinner (still
	// under reduced motion), muted.
	ChipConnecting
	// ChipWarning: degraded, needs attention ("Reconnecting", "Offline, will
	// retry" when the network is the cause). Triangle in the warning colour.
	ChipWarning
	// ChipError: failed ("Failed: 403"). Circle with a bang in the danger colour.
	ChipError
	// ChipOffline: no network, nothing to receive calls. Wi-Fi slash, muted.
	ChipOffline
	// ChipOtherDevice: everything is registered and another device receives
	// the calls ("Rings on {device}"), informational: a laptop in the info
	// colour.
	ChipOtherDevice
	// ChipNoAccount: no account is configured. A person crossed out, muted.
	ChipNoAccount
	// ChipBusy: the user's own availability is do not disturb or busy. A
	// circle with a bar in the danger colour on the soft danger tint.
	ChipBusy
)

// StatusChipProps describes one StatusChip, the compact status control of the
// title bar (docs/ui-spec.md 3.2, 5, 8.2).
type StatusChipProps struct {
	State ChipState
	// Text is the short status ("Ready . rings here"), already translated. It
	// truncates with an ellipsis when the chip is squeezed. Required: it names
	// the chip even when only the glyph shows.
	Text string
	// Detail is the optional longer line read after the name and shown in the
	// tooltip ("Office: registered, rings on this device").
	Detail string
	// AccessLabel overrides the accessible name; it defaults to Text.
	AccessLabel string
	// Collapsed shows the glyph only. WindowWidth, when set, collapses the
	// chip below tokens.ChipCollapseWidth (340) as well; pass c.Size()'s width.
	// It is the coarse rule of a chip that does not know its room: in a
	// TitleBar, Fit replaces it with the room the chip really has.
	Collapsed   bool
	WindowWidth float32
	// Fit is the room a TitleBar gives the chip (the Status callback receives
	// it): with it the chip shows its whole text when the room is enough,
	// truncates it while at least tokens.ChipMinText of it show, and collapses
	// to its glyph below that, never to a fragment. nil keeps the layout's own
	// squeeze (the chip shrinks, down to the glyph box).
	Fit *ChipFit
	// Chevron adds the down chevron that tells the chip opens something;
	// Open says it is open now (the chevron turns up, aria-expanded is set).
	// The chip advertises a popup to assistive technology (HasPopup,
	// Expanded) only when one of them is set: a chip that opens nothing
	// claims nothing. The caller builds the popover and reads Clicked() on the
	// result, and anchors it to the Rect of the result.
	Chevron, Open bool
	Key           any
}

// ChipFit is the room the title bar gives its status chip. The bar owns one
// and hands it to the Status callback; the chip reads the width available to
// it and reports its natural width, so that the bar can decide, in the order of
// docs/ui-spec.md 3.2, what goes first: the wordmark, then the chip's text, then
// the chip's text altogether.
type ChipFit struct {
	avail   float32 // width available to the chip this frame, 0 when unknown
	natural float32 // width of the chip with its whole text (capped), 0 when unknown
}

// ChipMode is how much of itself a chip shows.
type ChipMode uint8

const (
	// ChipFull: glyph, the whole text and the chevron.
	ChipFull ChipMode = iota
	// ChipTruncated: glyph, text cut with an ellipsis, chevron.
	ChipTruncated
	// ChipIconOnly: the glyph in a 24 DIP square.
	ChipIconOnly
)

// chipMetrics are the widths of a chip for a text: natural is the width with the
// whole text (capped at tokens.ChipMaxText), floor the least width that still
// shows tokens.ChipMinText of the text, raw the uncapped natural width.
type chipMetrics struct{ natural, floor, raw float32 }

func (p StatusChipProps) metrics(textWidth float32) chipMetrics {
	chrome := 2*tokens.ChipPadX + tokens.ChipGlyph + tokens.ChipGap
	if p.Chevron || p.Open {
		chrome += tokens.ChipGap + tokens.ChipChevron
	}
	raw := chrome + textWidth
	nat := min(raw, tokens.ChipMaxText)
	// A text shorter than ChipMinText is shown whole or not at all.
	return chipMetrics{natural: nat, floor: min(chrome+tokens.ChipMinText, nat), raw: raw}
}

// ChipModeFor decides what a chip shows given the width available to it (0 when
// unknown: the whole text, capped), the metrics of its text and whether the
// caller forced the glyph only. Pure; tested.
func chipModeFor(avail float32, m chipMetrics, forced bool) ChipMode {
	switch {
	case forced:
		return ChipIconOnly
	case avail <= 0 || avail >= m.natural:
		if m.raw > m.natural {
			return ChipTruncated // the cap cuts it
		}
		return ChipFull
	case avail >= m.floor:
		return ChipTruncated
	}
	return ChipIconOnly
}

// collapsedByWindow is the coarse rule of a chip without a Fit.
func (p StatusChipProps) collapsedByWindow() bool {
	return p.Collapsed || (p.Fit == nil && p.WindowWidth > 0 && p.WindowWidth < tokens.ChipCollapseWidth)
}

// ChipLookOf is the colors of a chip in a state.
type ChipLookOf struct {
	Glyph, Text, Background ui.Color
}

// ChipLook returns what a chip draws. The glyph is the state's color: success,
// muted, warning, danger, muted, info, muted, danger; the text stays the
// secondary text color (the state is told by the glyph shape and by the words,
// never by the color alone). The busy chip rests on the soft danger tint.
func ChipLook(env theme.Env, state ChipState, s State, open bool) ChipLookOf {
	p := env.P
	l := ChipLookOf{Text: p.TextSecondary, Background: ui.Transparent}
	switch state {
	case ChipOK:
		l.Glyph = p.Success
	case ChipWarning:
		l.Glyph = p.Warning
	case ChipError:
		l.Glyph = p.Danger
	case ChipOtherDevice:
		l.Glyph = p.Info
	case ChipBusy:
		l.Glyph, l.Background = p.Danger, p.DangerSoft
	default:
		l.Glyph = p.TextMuted
	}
	switch {
	case open && state == ChipBusy:
		l.Background, l.Text = p.Text.Alpha(tokens.ChipBusyOpenAlpha).Over(p.DangerSoft), p.Text
	case open:
		l.Background, l.Text = p.SurfaceMuted, p.Text
	case s.Hovered && !s.Disabled && state == ChipBusy:
		l.Background, l.Text = p.Text.Alpha(tokens.ChipBusyHoverAlpha).Over(p.DangerSoft), p.Text
	case s.Hovered && !s.Disabled:
		l.Background, l.Text = p.Hover, p.Text
	}
	return l
}

// ChipGlyph returns the shape that goes with a state: a different outline for
// each, so that the state survives without color. Connecting returns nil (the
// chip draws the Spinner there).
func ChipGlyph(state ChipState) *ui.SVG {
	switch state {
	case ChipOK:
		return IconCheck
	case ChipWarning:
		return IconTriangleAlert
	case ChipError:
		return IconCircleAlert
	case ChipOffline:
		return IconWifiOff
	case ChipOtherDevice:
		return IconLaptop
	case ChipNoAccount:
		return IconUserRoundX
	case ChipBusy:
		return IconBellOff
	}
	return nil
}

// StatusChipResult is what StatusChip returns: the chip's element, which has
// Clicked(), Bounds() and the rest (embedded), and its rectangle in the
// previous frame, the anchor of the popover the caller opens (as Segmented and
// NavBar report theirs).
type StatusChipResult struct {
	ui.Element
	Rect ui.Rect
}

// StatusChip draws the chip; read Clicked() on the result and open the
// caller's popover under Rect. The chip is a button with the name Text;
// collapsed, it is a 24 DIP square holding the state's glyph. It carries a
// tooltip (Text, then Detail) whenever it is not showing everything: collapsed,
// truncated by the room or the cap, or when a Detail is set. Keyboard focus
// shows the 2 DIP accent outline inside the box, like the other title bar
// buttons.
func StatusChip(c *ui.Context, p StatusChipProps) StatusChipResult {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	e := ui.ButtonBase(cc)
	st := stateOf(e, false)
	look := ChipLook(env, p.State, st, p.Open)
	m := p.metrics(measureLine(c, p.Text, tokens.ChipText))
	avail := float32(0)
	if p.Fit != nil {
		avail = p.Fit.avail
		p.Fit.natural = m.natural
	}
	mode := chipModeFor(avail, m, p.collapsedByWindow())
	name := p.AccessLabel
	if name == "" {
		name = p.Text
	}
	popup := p.Chevron || p.Open
	rect := e.Bounds()
	e = e.Label(name).Radius(tokens.Radius).AlignItems(ui.Center).Gap(tokens.ChipGap).
		Cursor(ui.CursorPointer).FocusRing(false).
		Background(fade(e, env, "bg", look.Background)).TextColor(fade(e, env, "fg", look.Text))
	if textScale(c) > 1 {
		e = e.MinHeight(tokens.ChipHeight)
	} else {
		e = e.Height(tokens.ChipHeight)
	}
	if popup {
		e = e.HasPopup(ui.PopupDialog).Expanded(p.Open)
	}
	if mode == ChipIconOnly {
		e = e.Width(tokens.ChipCollapsed).Justify(ui.Center).Shrink(0)
	} else {
		maxW := tokens.ChipMaxText
		if avail > 0 {
			maxW = min(maxW, avail)
		}
		e = e.Padding(0, tokens.ChipPadX).MaxWidth(maxW).Shrink(1).MinWidth(tokens.ChipCollapsed)
	}
	if p.Detail != "" {
		e = e.Description(p.Detail)
	}
	// The tooltip tells what the chip does not show: it is there when it is
	// collapsed, when its text is cut (by the cap, by the room given or, for a
	// chip left to the layout, by the squeeze of the previous frame) and
	// whenever a Detail exists.
	cut := mode == ChipTruncated || (mode == ChipFull && rect.W > 0 && rect.W+0.5 < m.natural)
	if mode == ChipIconOnly || cut || p.Detail != "" {
		tip := p.Text
		if p.Detail != "" {
			tip += " - " + p.Detail
		}
		e = e.Tooltip(tip)
	}
	e = supportOutline(e, env, tokens.OutlineOffsetInset)
	e = e.Children(func() {
		if g := ChipGlyph(p.State); g != nil {
			ui.Icon(c, g).FontSize(tokens.ChipGlyph).Shrink(0).TextColor(look.Glyph)
		} else {
			Spinner(c, tokens.ChipGlyph).TextColor(look.Glyph)
		}
		if mode == ChipIconOnly {
			return
		}
		Text(c, p.Text, tokens.ChipText).SingleLine().Shrink(1).MinWidth(0)
		if popup {
			icon := IconChevronDown
			if p.Open {
				icon = IconChevronUp
			}
			ui.Icon(c, icon).FontSize(tokens.ChipChevron).Shrink(0).TextColor(env.P.TextMuted)
		}
	})
	return StatusChipResult{Element: e, Rect: rect}
}
