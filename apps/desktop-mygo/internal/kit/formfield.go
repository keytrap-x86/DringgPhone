package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// RequiredAccessLabel formats the accessible name of a required field: the
// label followed by the localized required word (for example "Name, required").
func RequiredAccessLabel(label, requiredText string) string {
	if requiredText == "" {
		return label
	}
	return label + ", " + requiredText
}

// FormFieldProps describes a labelled form field with optional required state
// and an inline error alert programmatically linked to the wrapped control via
// ui.Element.ErrorMessage.
type FormFieldProps struct {
	Key any
	// Label is the base field label.
	Label string
	// LabelText optionally overrides the visible label text; when empty it uses
	// Label, appending " *" if Required is true.
	LabelText string
	// Required marks the field as required in its visible label (unless
	// LabelText is set) and in its accessible name when RequiredText is set.
	Required bool
	// RequiredText is the localized word announced after a required field's
	// name (for example "required" or "obligatoire").
	RequiredText string
	// Error is the inline validation message shown below the control as a
	// RoleAlert and linked to the control with ErrorMessage.
	Error string
	// Invalid marks the control invalid even when Error is empty.
	Invalid bool
	// Gap is the vertical spacing between label, control, and error; zero uses
	// tokens.DialFieldGap.
	Gap float32
	// Control builds the input element given its computed accessible label and
	// invalid state.
	Control func(accessLabel string, invalid bool) ui.Element
	// AfterError optionally builds extra elements directly under the error line
	// when Error is non-empty (for example a recovery action button).
	AfterError func()
}

// FormField draws a labelled control with an optional inline error alert linked
// to the control via ErrorMessage, and returns the control element.
func FormField(c *ui.Context, p FormFieldProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	gap := p.Gap
	if gap <= 0 {
		gap = tokens.DialFieldGap
		if env.Compact {
			gap = tokens.CompactFormFieldGap
		}
	}
	visible := p.LabelText
	if visible == "" {
		visible = p.Label
		if p.Required {
			visible += " *"
		}
	}
	access := p.Label
	if p.Required {
		access = RequiredAccessLabel(p.Label, p.RequiredText)
	}
	invalid := p.Invalid || p.Error != ""
	var el ui.Element
	ui.Column(cc).AlignItems(ui.Stretch).Gap(gap).Children(func() {
		Text(c, visible, tokens.FieldLabel).TextColor(env.P.Text)
		if p.Control != nil {
			el = p.Control(access, invalid)
		}
		if p.Error != "" {
			errEl := Text(c, p.Error, tokens.FieldError).TextColor(env.P.Danger).Role(ui.RoleAlert)
			if el.Valid() {
				el.ErrorMessage(errEl)
			}
			if p.AfterError != nil {
				p.AfterError()
			}
		}
	})
	return el
}
