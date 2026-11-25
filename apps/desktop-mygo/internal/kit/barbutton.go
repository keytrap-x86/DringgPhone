package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// BarButtonProps describes a title bar or tool bar button: the transparent
// controls of an integrated title bar (help, settings), the window controls
// (minimise, maximise, close) and a toolbar. They differ from Button: no
// shadow, no press scale (they are .ui-color-motion, motion.css:15-17, and sit
// on native window geometry), the fill is the shared hover color, disabled is
// 45 %, and keyboard focus is the 2 DIP accent outline inside the box.
type BarButtonProps struct {
	// Label is the visible text; HideLabel keeps it as the accessible name only.
	Label     string
	HideLabel bool
	// AccessLabel names an icon-only button; Tooltip is the title attribute.
	AccessLabel string
	Tooltip     string
	Icon        *ui.SVG
	IconSize    float32
	// Width of 0 fits the content; Height is required.
	Width, Height float32
	PaddingX, Gap float32
	Text          tokens.TextStyle
	// Danger is the close button: hover fill #c52c43 with white text.
	Danger   bool
	Disabled bool
	// DefaultCursor keeps the arrow (window controls: cursor:default).
	DefaultCursor bool
	// SkipTab takes the button out of the Tab order: it stays named, pressable
	// and focusable by click, by Focus and by assistive technology (the window
	// controls, which are not tab stops, like the native ones).
	SkipTab bool
	// MaximizeButton marks the button as the window's maximise button (MyGo's
	// Element.MaximizeButton): on Windows 11 the snap layouts show over it. Only
	// the first such button of a frame counts.
	MaximizeButton bool
	Key            any
}

// BarButtonLook returns background and foreground for a state (pure; tested).
func BarButtonLook(env theme.Env, danger bool, s State) (bg, fg ui.Color) {
	p := env.P
	bg, fg = ui.Transparent, p.TextSecondary
	if s.Hovered && !s.Disabled {
		bg, fg = p.Hover, p.Text
		if danger {
			bg, fg = p.DangerSolid, p.OnDanger
		}
	}
	return
}

// BarButton draws one bar button; read Clicked() on the result.
func BarButton(c *ui.Context, p BarButtonProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	e := ui.ButtonBase(cc)
	st := stateOf(e, p.Disabled)
	bg, fg := BarButtonLook(env, p.Danger, st)

	name := p.AccessLabel
	if name == "" {
		name = p.Label
	}
	gap := p.Gap
	e = e.Label(name).Radius(tokens.Radius).Height(p.Height).Gap(gap).Shrink(0).
		Padding(0, p.PaddingX).Disabled(p.Disabled).DimDisabled(false)
	if p.Width > 0 {
		e = e.Width(p.Width)
	}
	if p.Tooltip != "" {
		e = e.Tooltip(p.Tooltip)
	}
	if p.SkipTab {
		e = e.TabStop(false)
	}
	if p.MaximizeButton {
		e = e.MaximizeButton()
	}
	if !p.DefaultCursor && !p.Disabled {
		e = e.Cursor(ui.CursorPointer)
	}
	if p.Disabled {
		e = e.Opacity(tokens.DisabledOpacityBar)
	}
	e = e.Background(fade(e, env, "bg", bg)).TextColor(fade(e, env, "fg", fg))
	// Keyboard focus: outline 2 DIP, accent, offset -2.
	e = supportOutline(e, env, tokens.OutlineOffsetInset)

	return e.Children(func() {
		if p.Icon != nil {
			size := p.IconSize
			if size == 0 {
				size = 16
			}
			ui.Icon(c, p.Icon).FontSize(size).Shrink(0)
		}
		if p.Label != "" && !p.HideLabel {
			Text(c, p.Label, p.Text).SingleLine().Shrink(0)
		}
	})
}
