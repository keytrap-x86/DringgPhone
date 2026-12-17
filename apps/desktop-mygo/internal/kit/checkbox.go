package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// CheckboxProps describes one check box. Exactly one of Checked and State
// drives it: State (ui.CheckOff, CheckOn, CheckMixed) is for a box that can be
// mixed (B-29), where a press checks it, or unchecks it once checked.
type CheckboxProps struct {
	Checked *bool
	State   *ui.CheckState
	// Label is the visible text. With it, the whole row (box and text) is
	// the control, as a <label for> makes the text toggle its box; the
	// returned element is that row. Without it the element is a 24x24 hit
	// target centered around the 16x16 box.
	Label string
	// Compact selects the .check-field layout (gap 9, box 1 down, 11px
	// secondary label) instead of .support-check (gap 10, box 3 down, 13px).
	Compact bool
	// AccessLabel names the box for screen readers; defaults to Label.
	AccessLabel string
	Disabled    bool
	// Invalid draws the destructive border.
	Invalid bool
	// SupportOutline adds the 2 DIP accent outline at offset 3 that
	// .support-theme puts on buttons (a Checkbox renders as one) on top of
	// the ring on keyboard focus (ui-spec 1.9).
	SupportOutline bool
	Key            any
}

// CheckboxLook is what the 16x16 box draws.
type CheckboxLook struct {
	Background ui.Color // transparent when none
	Border     ui.Color
	Icon       ui.Color
	Ring       ui.Color
	Ringed     bool // the 3 DIP ring shows (keyboard focus)
	Mark       *ui.SVG
}

// CheckboxBoxLook returns what the box draws for a check state. Unchecked is
// transparent (30 % input fill in dark); checked and mixed fill with the
// accent, border accent and an on-accent mark of 14 DIPs. Keyboard focus sets
// the border to the accent and shows the 3 DIP ring; invalid wins the border.
func CheckboxBoxLook(env theme.Env, cs ui.CheckState, s State, invalid bool) CheckboxLook {
	p := env.P
	l := CheckboxLook{Background: ui.Transparent, Border: p.BorderStrong, Icon: p.OnAccent, Ring: ringColor(env)}
	if env.Dark {
		l.Background = p.BorderStrong.Alpha(tokens.InputDarkFillAlpha)
	}
	switch cs {
	case ui.CheckOn:
		l.Background, l.Border, l.Mark = p.Accent, p.Accent, IconCheck
	case ui.CheckMixed:
		l.Background, l.Border, l.Mark = p.Accent, p.Accent, IconMinus
	}
	if s.Focus && !s.Disabled {
		l.Border, l.Ringed = p.Accent, true
	}
	if invalid {
		// Keep the 70 % Focus ring (ringColor) so a focused invalid checkbox keeps a >= 3:1
		// focus indicator on the Focus token; the destructive border tells the invalid state
		// (using Danger in dark so the border stays >= 3:1 against the dark checkbox fill).
		l.Border = p.DangerSolid
		if env.Dark {
			l.Border = p.Danger
		}
	}
	return l
}

// Checkbox draws a check box. Read Changed() on the result:
//
//	if kit.Checkbox(c, kit.CheckboxProps{Checked: &w.remember, Label: tr("Mémoriser")}).Changed() { ... }
//
// Space and a click toggle it; a disabled one takes neither, no focus, and
// shows at half opacity with the not-allowed cursor. Assistive technology
// sees a check box, checked, unchecked or mixed.
func Checkbox(c *ui.Context, p CheckboxProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	var e ui.Element
	cs := ui.CheckOff
	if p.State != nil {
		e = ui.CheckboxStateBase(cc, p.State)
		cs = *p.State
	} else {
		var on bool
		if p.Checked != nil {
			on = *p.Checked
		}
		e = ui.CheckboxBase(cc, p.Checked)
		if on {
			cs = ui.CheckOn
		}
	}
	st := stateOf(e, p.Disabled)
	look := CheckboxBoxLook(env, cs, st, p.Invalid)

	name := p.AccessLabel
	if name == "" {
		name = p.Label
	}
	e = e.Label(name).FocusRing(false).Disabled(p.Disabled).Shrink(0)
	if p.Disabled {
		e = e.Cursor(ui.CursorNotAllowed)
	} else {
		e = e.Cursor(ui.CursorPointer)
	}
	if p.Invalid {
		e = e.Invalid(true)
	}
	if p.Label == "" {
		e = e.MinWidth(tokens.MinTargetSize).MinHeight(tokens.MinTargetSize).Center()
		return e.Children(func() {
			box := checkboxStyle(env, ui.Box(c), look)
			box.Children(func() { checkboxMark(c, look); checkboxOutline(c, env, look, p.SupportOutline) })
		})
	}

	gap, top, ls := tokens.CheckGapSupport, tokens.CheckMarginTopSupport, LabelCheck
	if p.Compact {
		gap, top, ls = tokens.CheckGapCompact, tokens.CheckMarginTopCompact, LabelCheckCompact
	}
	e = e.Row().Gap(gap).AlignItems(ui.Start)
	return e.Children(func() {
		box := checkboxStyle(env, ui.Box(c).Margin(top, 0, 0, 0), look)
		box.Children(func() { checkboxMark(c, look); checkboxOutline(c, env, look, p.SupportOutline) })
		Label(c, LabelProps{Text: p.Label, Variant: ls, Disabled: false}).Grow(1).Shrink(1)
	})
}

// checkboxStyle makes box the 16x16 square of the look.
func checkboxStyle(env theme.Env, box ui.Element, look CheckboxLook) ui.Element {
	b := box.Width(tokens.CheckboxSize).Height(tokens.CheckboxSize).Radius(tokens.Radius).Center().Shrink(0)
	b = b.Background(fade(b, env, "bg", look.Background)).
		Border(tokens.BorderWidth, fade(b, env, "border", look.Border))
	b = b.Shadow(tokens.ShadowXS.X, tokens.ShadowXS.Y, tokens.ShadowXS.Blur, tokens.ShadowXS.Spread, tokens.ShadowXS.Resolve(env.P))
	return focusRing(b, look.Ringed, look.Ring)
}

// checkboxMark draws the check or dash, 14 DIPs, in the on-accent color.
func checkboxMark(c *ui.Context, look CheckboxLook) {
	if look.Mark != nil {
		ui.Icon(c, look.Mark).FontSize(tokens.CheckboxIconSize).TextColor(look.Icon)
	}
}

// checkboxOutline draws the support theme's 2 DIP accent outline at offset 3
// around the box, following its radius, while the keyboard focus is on it.
func checkboxOutline(c *ui.Context, env theme.Env, look CheckboxLook, on bool) {
	if !on || !look.Ringed {
		return
	}
	edge := tokens.OutlineOffsetSupport + tokens.OutlineWidth
	ui.Box(c).Absolute().Top(-edge).Right(-edge).Bottom(-edge).Left(-edge).
		Radius(tokens.Radius+edge).Border(tokens.OutlineWidth, env.P.Accent).IgnoreInput(true)
}
