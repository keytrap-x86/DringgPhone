package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// SeparatorProps describes a rule (ui-spec 4.1 Separator, 1.4 dashed rules).
type SeparatorProps struct {
	// Vertical draws a 1 DIP wide rule that fills the height of its row;
	// otherwise a 1 DIP high rule that fills the width of its column.
	Vertical bool
	// Dashed draws the "1px dashed" metadata rule instead of the solid fill.
	Dashed bool
	// Label names the rule for assistive technology; a decorative rule leaves it empty.
	Label string
}

// Separator draws a rule in the --border color: bg-border, 1 DIP, shrink 0.
// A dashed rule is a one-sided dashed border of the same color. It never takes
// the focus.
func Separator(c *ui.Context, p SeparatorProps) ui.Element {
	env := theme.Of(c)
	e := ui.Box(c).Shrink(0).Role(ui.RoleSeparator)
	if p.Label != "" {
		e = e.Label(p.Label)
	}
	if p.Vertical {
		e = e.Width(tokens.BorderWidth).AlignSelf(ui.Stretch)
		if p.Dashed {
			return Rule(e, env, RuleRight, true)
		}
		return e.Background(env.P.Border)
	}
	e = e.Height(tokens.BorderWidth).AlignSelf(ui.Stretch)
	if p.Dashed {
		return Rule(e, env, RuleTop, true)
	}
	return e.Background(env.P.Border)
}

// RuleSide is the edge of a container that carries a rule.
type RuleSide uint8

const (
	RuleTop RuleSide = iota
	RuleBottom
	RuleRight
)

// Rule draws a 1 DIP border in the --border color on one edge of e, solid or
// dashed, as border-top / border-bottom do in the spec (dashed: HostSessions,
// log entries, UpdateSettings; solid: library rows, blocked computers). Call it
// before adding padding that must sit inside the border.
func Rule(e ui.Element, env theme.Env, side RuleSide, dashed bool) ui.Element {
	w := tokens.BorderWidth
	switch side {
	case RuleBottom:
		e = e.BorderWidth(0, 0, w, 0)
	case RuleRight:
		e = e.BorderWidth(0, w, 0, 0)
	default:
		e = e.BorderWidth(w, 0, 0, 0)
	}
	e = e.BorderColor(env.P.Border)
	if dashed {
		e = e.BorderStyle(ui.BorderDashed)
	}
	return e
}
