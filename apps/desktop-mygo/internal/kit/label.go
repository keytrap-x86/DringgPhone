package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// LabelVariant is the text of a Label (ui-spec 4.1 Label and its overrides).
type LabelVariant uint8

const (
	// LabelDefault is label.svelte: 14px, line height 1, weight 500.
	LabelDefault LabelVariant = iota
	// LabelField is a support-theme field label: 13px/1.5, weight 500, text color.
	LabelField
	// LabelFieldCompact is the home connection-entry field label: 12px/1.5.
	LabelFieldCompact
	// LabelCheck is the label of a support check box: 13px/1.6, weight 500.
	LabelCheck
	// LabelCheckCompact is the label of a .check-field: 11px/1.6, weight 400, secondary color.
	LabelCheckCompact
)

// LabelProps describes one label.
type LabelProps struct {
	Text    string
	Variant LabelVariant
	// Disabled shows the label at 50 % and out of the pointer's reach, as the
	// peer-disabled control it names.
	Disabled bool
	Key      any
}

// LabelStyle returns the text style of a variant.
func LabelStyle(v LabelVariant) tokens.TextStyle {
	switch v {
	case LabelField:
		return tokens.LabelField
	case LabelFieldCompact:
		return tokens.LabelFieldCompact
	case LabelCheck:
		return tokens.LabelCheck
	case LabelCheckCompact:
		return tokens.LabelCheckCompact
	}
	return tokens.LabelDefault
}

// LabelColor returns the text color of a variant: the primary text, or the
// secondary one for the compact check label (app.css:67).
func LabelColor(env theme.Env, v LabelVariant) ui.Color {
	if v == LabelCheckCompact {
		return env.P.TextSecondary
	}
	return env.P.Text
}

// Label draws the text that names a control. It is not selectable (select-none)
// and takes no input. To make the text toggle its control, use Checkbox's Label
// prop, which makes the whole row the control, as an HTML label does.
func Label(c *ui.Context, p LabelProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	e := Text(cc, p.Text, LabelStyle(p.Variant)).TextColor(LabelColor(env, p.Variant)).Unselectable()
	if p.Disabled {
		e = e.Opacity(tokens.DisabledOpacity).IgnoreInput(true)
	}
	return e
}
