package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// EmptyStateProps describes one EmptyState (docs/ui-spec.md 4.1, 4.4, 8.2).
type EmptyStateProps struct {
	// Icon is the 40 DIP glyph above the title, in a muted 64 DIP square.
	// Draw it thin with StrokeIcon(name, tokens.StrokeEmpty) when wanted.
	Icon *ui.SVG
	// Title and Body are already translated. The title is required: it is
	// also the accessible name of the group. The body is optional.
	Title, Body string
	// Action builds the optional action, usually a kit.Button; the caller
	// reads its Clicked() inside the function.
	Action func()
	// Fill makes the state take the room of its parent and centre vertically.
	Fill bool
	Key  any
}

// EmptyState is a centred icon, title, body and optional action for a list or
// screen with nothing to show: "No calls", "No account". It is not interactive
// itself; it is a status group named by the title.
func EmptyState(c *ui.Context, p EmptyStateProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	gap, pad, actTop := tokens.EmptyGap, tokens.EmptyPad, tokens.EmptyActionTop
	if env.Compact {
		gap, pad, actTop = tokens.CompactEmptyGap, tokens.CompactEmptyPad, tokens.CompactEmptyActionTop
	}
	e := ui.Column(cc).AlignItems(ui.Center).Justify(ui.Center).Gap(gap).Padding(pad).
		MaxWidth(tokens.EmptyMaxWidth).AlignSelf(ui.Center).Role(ui.RoleGroup).Label(p.Title).TextColor(env.P.Text)
	if p.Fill {
		e = e.Grow(1)
	}
	return e.Children(func() {
		if p.Icon != nil {
			ui.Box(c.Key("icon")).Size(tokens.EmptyIconBox, tokens.EmptyIconBox).Shrink(0).Center().
				Radius(tokens.Radius).Background(env.P.SurfaceMuted).AccessHidden(true).Children(func() {
				ui.Icon(c, p.Icon).FontSize(tokens.EmptyIconSize).TextColor(env.P.TextMuted)
			})
		}
		Text(c, p.Title, tokens.EmptyTitle).TextAlign(ui.Center)
		if p.Body != "" {
			Text(c, p.Body, tokens.EmptyBody).TextAlign(ui.Center).TextColor(env.P.TextSecondary)
		}
		if p.Action != nil {
			ui.Row(c.Key("action")).Margin(actTop, 0, 0, 0).Justify(ui.Center).Children(p.Action)
		}
	})
}
