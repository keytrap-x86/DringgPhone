package kit

import (
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/tokens"
)

// CopyButtonProps describes an icon button that copies something (an address, a
// number). The kit never touches the clipboard: the application copies when
// CopyButton reports a press.
type CopyButtonProps struct {
	// Label names the button ("Copy address"); CopiedLabel is the confirmation
	// ("Address copied"), supplied by the caller (strings are translated outside
	// the kit). Both are required.
	Label, CopiedLabel string
	// Variant and Size default to the ghost variant at the small icon size.
	Variant ButtonVariant
	Size    ButtonSize
	// Disabled disables the button.
	Disabled bool
	Key      any
}

// copyState is the time the confirmation shows until.
type copyState struct{ until time.Time }

// CopyButton draws the button and reports whether it was pressed in this frame.
// For tokens.CopiedConfirmation (1.5 s) after a press the glyph is a check mark and
// the button's name, tooltip and a screen reader announcement say CopiedLabel;
// then it goes back to Label by itself (the view asks for a frame at that time).
// The confirmation is not an animation, so reduced motion keeps it; only the
// colour fade of the button goes (fade).
func CopyButton(c *ui.Context, p CopyButtonProps) (pressed bool) {
	size := p.Size
	if size == SizeDefault {
		size = SizeIconSm
	}
	variant := p.Variant
	if variant == VariantDefault {
		variant = VariantGhost
	}
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	wrap := ui.Row(cc).Shrink(0)
	st := ui.Local(wrap, "copy", func() copyState { return copyState{} })
	now := c.Now()
	copied := now.Before(st.until)
	label, icon := p.Label, IconCopy
	if copied {
		label, icon = p.CopiedLabel, IconCheck
		c.After(st.until.Sub(now))
	}
	wrap.Children(func() {
		b := Button(c, ButtonProps{Key: "copy", AccessLabel: label, Icon: icon, Variant: variant, Size: size, Disabled: p.Disabled, StrongFocus: true})
		Tooltip(c, b, TooltipProps{Text: label})
		if b.Clicked() && !p.Disabled {
			st.until = now.Add(tokens.CopiedConfirmation)
			c.Announce(p.CopiedLabel)
			pressed = true
		}
	})
	return pressed
}
