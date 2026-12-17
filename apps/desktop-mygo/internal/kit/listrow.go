package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// Presence is the online state shown under a list row's name.
type Presence uint8

const (
	PresenceNone    Presence = iota // nothing shown
	PresenceOnline                  // "En ligne": success
	PresenceOffline                 // "Hors ligne": muted
	PresenceBlocked                 // "Bloqué": danger
)

// PresenceColor is the color of the dot and text of a presence.
func PresenceColor(env theme.Env, p Presence) ui.Color {
	switch p {
	case PresenceOnline:
		return env.P.Success
	case PresenceBlocked:
		return env.P.Danger
	}
	return env.P.TextMuted
}

// ListRowProps describes a list row (ui-spec 5.3.1): leading icon,
// name, mono metadata, optional presence, actions on the right.
type ListRowProps struct {
	// Icon is the 20 DIP muted icon.
	Icon *ui.SVG
	Name string
	// Meta is the mono 11 muted line (an identifier or an address).
	Meta string
	// Meta2 is a second mono 11 muted line under Meta.
	Meta2 string
	// Presence and PresenceLabel show the dot and the label under Meta.
	Presence      Presence
	PresenceLabel string
	// Actions builds the buttons, in a row with a 4 DIP gap that never shrinks.
	Actions func()
	// Width is the width of the list container, to switch to the narrow layout
	// at 460 and under (the Svelte container query). Zero uses the window width.
	Width float32
	// Divider draws the 1 DIP rule above the row (a list row does; the
	// first row of a list leaves it off).
	Divider bool
	// PaddingY overrides the 16 DIP vertical padding; Gap the 10 DIP gap.
	PaddingY, Gap float32
	Key           any
}

// ListRowNarrow reports whether a container of width w uses the narrow layout:
// actions drop below the name, full width and right-aligned.
func ListRowNarrow(w float32) bool { return w <= tokens.ListRowNarrowWidth }

// ListRow draws one row of a list. The name wraps anywhere (long
// IDs break); in the narrow layout the actions take their own line. The row is
// a group named by Name for assistive technology.
func ListRow(c *ui.Context, p ListRowProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	w := p.Width
	if w == 0 {
		w, _ = c.Size()
	}
	narrow := ListRowNarrow(w)
	padY, gap := tokens.ListRowPaddingY, tokens.ListRowGap
	if env.Compact {
		padY, gap = tokens.CompactListRowPaddingY, tokens.CompactListRowGap
	}
	if p.PaddingY > 0 {
		padY = p.PaddingY
	}
	if p.Gap > 0 {
		gap = p.Gap
	}
	e := ui.Row(cc).AlignItems(ui.Center).Gap(gap).Padding(padY, 0).TextColor(env.P.TextSecondary).
		Role(ui.RoleGroup).Label(p.Name)
	if narrow {
		e = e.Wrap()
	}
	if p.Divider {
		e = Rule(e, env, RuleTop, false)
	}
	return e.Children(func() {
		if p.Icon != nil {
			ui.Icon(c, p.Icon).FontSize(tokens.ListRowIconSize).Shrink(0).TextColor(env.P.TextMuted)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(tokens.ListRowTextGap).Children(func() {
			Text(c, p.Name, tokens.ListRowName).TextColor(env.P.Text)
			if p.Meta != "" {
				Text(c, p.Meta, tokens.ListRowMeta).TextColor(env.P.TextMuted)
			}
			if p.Meta2 != "" {
				Text(c, p.Meta2, tokens.ListRowMeta).TextColor(env.P.TextMuted)
			}
			if p.Presence != PresenceNone {
				presenceLine(c, env, p)
			}
		})
		if p.Actions != nil {
			a := ui.Row(c).AlignItems(ui.Center).Gap(tokens.ListRowActionsGap)
			if narrow {
				a = a.WidthPercent(100).Justify(ui.End)
			} else {
				a = a.Shrink(0)
			}
			a.Children(p.Actions)
		}
	})
}

func presenceLine(c *ui.Context, env theme.Env, p ListRowProps) {
	col := PresenceColor(env, p.Presence)
	ui.Row(c).AlignItems(ui.Center).Gap(tokens.ListRowPresenceDot).Margin(tokens.ListRowPresenceTop, 0, 0, 0).Children(func() {
		ui.Box(c).Size(tokens.ListRowPresenceDot, tokens.ListRowPresenceDot).Radius(tokens.ListRowPresenceDot).
			Background(col).Shrink(0)
		Text(c, p.PresenceLabel, tokens.ListRowPresenceText).TextColor(col)
	})
}
