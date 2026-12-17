package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// AlertVariant is the look of an Alert (ui-spec 4.1, alert.svelte).
type AlertVariant uint8

const (
	AlertDefault     AlertVariant = iota // card surface and text
	AlertDestructive                     // card surface, danger text, description at 90 % (full opacity in high contrast)
	AlertError                           // destructive text on danger-soft with a danger border
	AlertWarning                         // warning text on warning-soft with a warning border
)

// AlertColors is what a variant draws.
type AlertColors struct {
	Background, Border, Foreground, Title, Description ui.Color
}

// AlertLook returns the colors of a variant; a pure function of the theme.
func AlertLook(env theme.Env, v AlertVariant) AlertColors {
	p := env.P
	l := AlertColors{Background: p.SurfaceRaised, Border: p.Border, Foreground: p.Text, Title: p.Text, Description: p.TextMuted}
	switch v {
	case AlertDestructive, AlertError:
		l.Foreground, l.Title = p.Danger, p.Danger
		if env.HighContrast {
			l.Description = p.Danger
		} else {
			l.Description = p.Danger.Alpha(tokens.AlertDestructiveDescriptionAlpha)
		}
		if v == AlertError {
			l.Background, l.Border = p.DangerSoft, p.DangerBorder
		}
	case AlertWarning:
		l.Background, l.Border = p.WarningSoft, p.WarningBorder
		l.Foreground, l.Title = p.Warning, p.Warning
	}
	return l
}

// AlertProps describes one Alert.
type AlertProps struct {
	Variant AlertVariant
	// Icon is the 16 DIP leading icon; without one the text takes the full width.
	Icon *ui.SVG
	// Title is one line (clipped with an ellipsis) and at least 16 DIPs high.
	Title string
	// Description wraps with a 1.625 line height.
	Description string
	// Body adds content below the description, in the same column.
	Body func()
	// MarginBottom is 20 for the error and warning variants.
	MarginBottom float32
	Key          any
}

// Alert draws a bordered message: icon column, title, description. It is a
// live region (RoleAlert), so screen readers announce it when it appears.
func Alert(c *ui.Context, p AlertProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	look := AlertLook(env, p.Variant)
	padY, padX, iconGap := tokens.AlertPaddingY, tokens.AlertPaddingX, tokens.AlertIconGap
	if env.Compact {
		padY, padX, iconGap = tokens.CompactAlertPaddingY, tokens.CompactAlertPaddingX, tokens.CompactAlertIconGap
	}
	e := ui.Row(cc).AlignItems(ui.Start).Gap(iconGap).
		Padding(padY, padX).Radius(tokens.Radius).
		Background(look.Background).Border(tokens.BorderWidth, look.Border).TextColor(look.Foreground).
		Role(ui.RoleAlert)
	if p.MarginBottom > 0 {
		e = e.Margin(0, 0, p.MarginBottom, 0)
	}
	if p.Title != "" {
		e = e.Label(p.Title)
	}
	return e.Children(func() {
		if p.Icon != nil {
			ui.Icon(c, p.Icon).FontSize(tokens.AlertIconSize).Shrink(0).TextColor(look.Foreground).
				Margin(tokens.AlertIconOffset, 0, 0, 0)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(tokens.AlertRowGap).Children(func() {
			if p.Title != "" {
				Text(c, p.Title, tokens.AlertTitle).SingleLine().MinHeight(tokens.AlertTitleMinHeight).TextColor(look.Title)
			}
			if p.Description != "" {
				Text(c, p.Description, tokens.AlertText).LineHeight(tokens.AlertDescriptionLineHeight).TextColor(look.Description)
			}
			if p.Body != nil {
				p.Body()
			}
		})
	})
}
