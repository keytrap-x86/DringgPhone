package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// PresenceStatus is the availability of a contact (docs/ui-spec.md 4.8:
// Available success, Busy danger, Away warning, Offline and Unknown muted).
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
)

// PresenceStatusColor is the glyph colour of a status.
func PresenceStatusColor(env theme.Env, s PresenceStatus) ui.Color {
	switch s {
	case StatusAvailable:
		return env.P.Success
	case StatusBusy:
		return env.P.Danger
	case StatusAway:
		return env.P.Warning
	}
	return env.P.TextMuted
}

// PresenceGlyph draws the small round glyph of a status at the given diameter
// (tokens.PresenceGlyph by default): available a filled dot, busy a filled dot
// with a bar, away a ring with a dot, offline an empty ring, so that the
// status does not rest on colour alone. It is decorative (hidden from
// assistive technology) and takes no input. ring is the colour of the 2 DIP
// halo that separates it from what is under it (the row's background).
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
	default:
		g = g.Background(ring).Border(tokens.PresenceOfflineBorder, col)
	}
	return g.Children(func() {
		switch s {
		case StatusBusy:
			ui.Box(c.Key("bar")).Size(size-2*tokens.PresenceBarInset, tokens.PresenceBarHeight).Radius(tokens.PresenceBarHeight / 2).Background(ring)
		case StatusAway:
			ui.Box(c.Key("dot")).Size(tokens.PresenceDotSize, tokens.PresenceDotSize).Radius(tokens.PresenceDotSize / 2).Background(col)
		}
	})
}

// avatarWithPresence draws an avatar with the glyph at its bottom right corner.
func avatarWithPresence(c *ui.Context, env theme.Env, name string, size float32, s PresenceStatus, ring ui.Color) {
	w := ui.Box(c.Key("avwrap")).Size(size, size).Shrink(0)
	w.Children(func() {
		Avatar(c, AvatarProps{Key: "av", Name: name, Size: size})
		if s != StatusNone {
			g := tokens.PresenceGlyph + 2*tokens.PresenceHaloOffset
			ui.Box(c.Key("pos")).Absolute().Right(-tokens.PresenceHaloOffset).Bottom(-tokens.PresenceHaloOffset).Size(g, g).Radius(g / 2).Background(ring).Center().Children(func() {
				PresenceGlyph(c, env, s, tokens.PresenceGlyph, ring)
			})
		}
	})
}
