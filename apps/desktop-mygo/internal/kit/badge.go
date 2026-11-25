package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// BadgeVariant is the look of a Badge (ui-spec 4.1, badge.svelte:5-14 and the
// app.css overrides).
type BadgeVariant uint8

const (
	BadgeDefault      BadgeVariant = iota // accent fill, on-accent text
	BadgeSecondary                        // muted fill, secondary text
	BadgeDestructive                      // #c52c43 fill (70 % in dark), white text
	BadgeOutline                          // transparent, text color, border color
	BadgeStatus                           // .status-badge: outline, 7/11 padding, 400, wraps, max 310
	BadgeStatusActive                     // .status-active: accent text and border, soft accent fill
	BadgePrivacy                          // .privacy-badge: muted fill, 10/500, 6/10 padding
)

// BadgeProps describes one Badge.
type BadgeProps struct {
	Label   string
	Variant BadgeVariant
	// Icon is drawn before the text at 12 DIPs.
	Icon *ui.SVG
	Key  any
}

// BadgeLookOf is what a variant draws; a pure function of the theme.
type BadgeLookOf struct {
	Background, Foreground, Border ui.Color
}

// BadgeLook returns the colors of a variant. The 1 DIP border exists on every
// variant and is transparent where the spec has none.
func BadgeLook(env theme.Env, v BadgeVariant) BadgeLookOf {
	p := env.P
	l := BadgeLookOf{Background: ui.Transparent, Foreground: p.Text, Border: ui.Transparent}
	switch v {
	case BadgeDefault:
		l.Background, l.Foreground = p.Accent, p.OnAccent
	case BadgeSecondary:
		l.Background, l.Foreground = p.SurfaceMuted, p.TextSecondary
	case BadgeDestructive:
		l.Background, l.Foreground = p.DangerSolid, p.OnDanger
		if env.Dark {
			l.Background = p.DangerSolid.Alpha(tokens.BadgeDarkDestructiveAlpha)
		}
	case BadgeOutline:
		l.Border = p.Border
	case BadgeStatus:
		l.Foreground, l.Border = p.TextSecondary, p.Border
	case BadgeStatusActive:
		l.Background, l.Foreground, l.Border = p.AccentSoft, p.Accent, p.Accent
	case BadgePrivacy:
		l.Background, l.Border = p.SurfaceMuted, p.Border
	}
	return l
}

// Badge draws a small inline label. It is as wide as its content (it does not
// stretch in a column) and one line high, except the status badge, which
// wraps within 310 DIPs. A badge is not interactive. The default box is
// 22 DIPs high: 16 line, 2+2 padding and the 1 DIP border (the spec's "about
// 20" leaves the border out).
func Badge(c *ui.Context, p BadgeProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	look := BadgeLook(env, p.Variant)
	style := tokens.BadgeText
	gap, padX, padY := tokens.BadgeGap, tokens.BadgePaddingX, tokens.BadgePaddingY
	wrap := false
	var maxW float32
	switch p.Variant {
	case BadgeStatus, BadgeStatusActive:
		style, gap, padX, padY = tokens.BadgeStatusText, tokens.BadgeStatusGap, tokens.BadgeStatusPaddingX, tokens.BadgeStatusPaddingY
		wrap, maxW = true, tokens.BadgeStatusMaxWidth
	case BadgePrivacy:
		style, gap, padX, padY = tokens.BadgePrivacyText, tokens.BadgePrivacyGap, tokens.BadgePrivacyPaddingX, tokens.BadgePrivacyPaddingY
	}
	e := ui.Row(cc).AlignSelf(ui.Start).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Gap(gap).
		Padding(padY, padX).Radius(tokens.Radius).Background(look.Background).
		Border(tokens.BorderWidth, look.Border).TextColor(look.Foreground).Clip()
	if maxW > 0 {
		e = e.MaxWidth(maxW)
	}
	if p.Label != "" {
		e = e.Label(p.Label)
	}
	return e.Children(func() {
		if p.Icon != nil {
			ui.Icon(c, p.Icon).FontSize(tokens.BadgeIconSize).Shrink(0)
		}
		t := Text(c, p.Label, style).TextColor(look.Foreground)
		if !wrap {
			t = t.SingleLine().Shrink(0)
		}
	})
}
