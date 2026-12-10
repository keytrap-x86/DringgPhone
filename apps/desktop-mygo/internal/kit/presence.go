package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// PresenceStatus is the availability of a contact (docs/ui-spec.md 4.8:
// Available success, Busy and Ringing danger, Away warning, Offline and Unknown muted).
// It is the shape-and-colour glyph of PresenceGlyph; the status is also always
// written as text (the row's accessible name, a label in the detail).
type PresenceStatus uint8

const (
	// StatusNone shows no glyph (the zero value: unknown or not subscribed).
	StatusNone PresenceStatus = iota
	StatusAvailable
	StatusBusy
	StatusAway
	StatusOffline
	// StatusRinging: a call rings there (busy-like colour, drawn as a ring with two offset dots so it is told from Busy and Away without colour).
	StatusRinging
)

// PresenceStatusColor is the glyph colour of a status.
func PresenceStatusColor(env theme.Env, s PresenceStatus) ui.Color {
	switch s {
	case StatusAvailable:
		return env.P.Success
	case StatusBusy, StatusRinging:
		return env.P.Danger
	case StatusAway:
		return env.P.Warning
	}
	return env.P.TextMuted
}

// PresenceGlyph draws the small round glyph of a status at the given diameter
// (tokens.PresenceGlyph by default): available a filled dot, busy a filled dot
// with a bar, away a ring with a dot, ringing a ring with two offset dots,
// offline an empty ring, so that the status does not rest on colour alone. It
// is decorative (hidden from assistive technology) and takes no input. ring is
// the colour of the 2 DIP halo that separates it from what is under it (the
// row's background).
func PresenceGlyph(c *ui.Context, env theme.Env, s PresenceStatus, size float32, ring ui.Color) ui.Element {
	if size <= 0 {
		size = tokens.PresenceGlyph
	}
	col := PresenceStatusColor(env, s)
	g := ui.Box(c.Key("presence")).Size(size, size).Shrink(0).Radius(size / 2).Center().IgnoreInput(true).AccessHidden(true)
	switch s {
	case StatusAvailable:
		g = g.Background(col)
	case StatusBusy:
		g = g.Background(col)
	case StatusAway:
		g = g.Background(ring).Border(tokens.PresenceAwayBorder, col)
	case StatusRinging:
		g = g.Background(ring).Border(tokens.PresenceOfflineBorder, col)
	default:
		g = g.Background(ring).Border(tokens.PresenceOfflineBorder, col)
	}
	return g.Children(func() {
		switch s {
		case StatusBusy:
			ui.Box(c.Key("bar")).Size(size-2*tokens.PresenceBarInset, tokens.PresenceBarHeight).Radius(tokens.PresenceBarHeight / 2).Background(ring)
		case StatusAway:
			dot := max(tokens.PresenceDotSize, size*0.25)
			ui.Box(c.Key("dot")).Size(dot, dot).Radius(dot / 2).Background(col)
		case StatusRinging:
			dot := min(tokens.PresenceDotSize, size*0.25)
			gap := max(float32(1), size*0.125)
			ui.Row(c.Key("dots")).AlignItems(ui.Center).Gap(gap).Children(func() {
				ui.Box(c.Key("d1")).Size(dot, dot).Radius(dot / 2).Background(col)
				ui.Box(c.Key("d2")).Size(dot, dot).Radius(dot / 2).Background(col)
			})
		}
	})
}
