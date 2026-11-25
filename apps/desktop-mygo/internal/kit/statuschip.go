package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// ChipState is the aggregate state a StatusChip shows (docs/ui-spec.md 5).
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
	// ChipOffline: no account, no network, nothing to receive calls. Wi-Fi
	// slash, muted.
	ChipOffline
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
	Collapsed   bool
	WindowWidth float32
	// Chevron adds the down chevron that tells the chip opens something;
	// Open says it is open now (the chevron turns up, aria-expanded is set).
	// The caller builds the popover and reads Clicked() on the result.
	Chevron, Open bool
	Key           any
}

// collapsed reports whether the chip shows its glyph only.
func (p StatusChipProps) collapsed() bool {
	return p.Collapsed || (p.WindowWidth > 0 && p.WindowWidth < tokens.ChipCollapseWidth)
}

// ChipLookOf is the colors of a chip in a state.
type ChipLookOf struct {
	Glyph, Text, Background ui.Color
}

// ChipLook returns what a chip draws. The glyph is the state's color: success,
// muted, warning, danger, muted; the text stays the secondary text color (the
// state is told by the glyph shape and by the words, never by the color alone).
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
	default:
		l.Glyph = p.TextMuted
	}
	switch {
	case open:
		l.Background, l.Text = p.SurfaceMuted, p.Text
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
	}
	return nil
}

// StatusChip draws the chip; read Clicked() on the result and open the
// caller's popover. The chip is a button with the name Text; collapsed, it is
// a 24 DIP square holding the state's glyph, with Text (and Detail) as its
// tooltip. Keyboard focus shows the 2 DIP accent outline inside the box, like
// the other title bar buttons.
func StatusChip(c *ui.Context, p StatusChipProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	e := ui.ButtonBase(cc)
	st := stateOf(e, false)
	look := ChipLook(env, p.State, st, p.Open)
	collapsed := p.collapsed()
	name := p.AccessLabel
	if name == "" {
		name = p.Text
	}
	e = e.Label(name).Height(tokens.ChipHeight).Radius(tokens.Radius).AlignItems(ui.Center).Gap(tokens.ChipGap).
		Cursor(ui.CursorPointer).HasPopup(ui.PopupMenu).Expanded(p.Open).FocusRing(false).
		Background(fade(e, env, "bg", look.Background)).TextColor(fade(e, env, "fg", look.Text))
	if collapsed {
		e = e.Width(tokens.ChipCollapsed).Justify(ui.Center).Shrink(0)
	} else {
		e = e.Padding(0, tokens.ChipPadX).MaxWidth(tokens.ChipMaxText).Shrink(1).MinWidth(tokens.ChipCollapsed)
	}
	if p.Detail != "" {
		e = e.Description(p.Detail)
	}
	if collapsed {
		tip := p.Text
		if p.Detail != "" {
			tip += " - " + p.Detail
		}
		e = e.Tooltip(tip)
	}
	e = supportOutline(e, env, tokens.OutlineOffsetInset)
	return e.Children(func() {
		if g := ChipGlyph(p.State); g != nil {
			ui.Icon(c, g).FontSize(tokens.ChipGlyph).Shrink(0).TextColor(look.Glyph)
		} else {
			Spinner(c, tokens.ChipGlyph).TextColor(look.Glyph)
		}
		if collapsed {
			return
		}
		Text(c, p.Text, tokens.ChipText).SingleLine().Shrink(1).MinWidth(0)
		if p.Chevron {
			icon := IconChevronDown
			if p.Open {
				icon = IconChevronUp
			}
			ui.Icon(c, icon).FontSize(tokens.ChipChevron).Shrink(0).TextColor(env.P.TextMuted)
		}
	})
}
