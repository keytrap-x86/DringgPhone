package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// CardVariant selects the card's box: the shadcn default or one of the
// app.css overrides (ui-spec 4.1, Card).
type CardVariant uint8

const (
	CardDefault  CardVariant = iota // rounded, 1 DIP border, shadow-sm, py 24, gap 24
	CardSettings                    // .settings-card: gap 18, py 21, sides 21, no shadow
	CardFlush                       // padding 0, gap 0, clipped, no shadow (a card around media or a list)
)

// CardBox is the measured box of a variant, exported for tests of screens.
type CardBox struct {
	PaddingY, Gap, Side, MarginTop float32
	Shadow, Clip                   bool
}

// CardBoxOf returns the box of a variant.
func CardBoxOf(v CardVariant) CardBox {
	return cardBoxFor(v, false)
}

func cardBoxFor(v CardVariant, compact bool) CardBox {
	if compact {
		b := CardBox{PaddingY: tokens.CompactCardPaddingY, Gap: tokens.CompactCardGap, Side: tokens.CompactCardSide, Shadow: true}
		switch v {
		case CardSettings:
			b.PaddingY, b.Gap, b.Side, b.Shadow = tokens.CompactCardSettingsPaddingY, tokens.CompactCardSettingsGap, tokens.CompactCardSettingsSide, false
		case CardFlush:
			b.PaddingY, b.Gap, b.Shadow, b.Clip = 0, 0, false, true
		}
		return b
	}
	b := CardBox{PaddingY: tokens.CardPaddingY, Gap: tokens.CardGap, Side: tokens.CardSide, Shadow: true}
	switch v {
	case CardSettings:
		b.PaddingY, b.Gap, b.Side, b.Shadow = tokens.CardSettingsPaddingY, tokens.CardSettingsGap, tokens.CardSettingsSide, false
	case CardFlush:
		b.PaddingY, b.Gap, b.Shadow, b.Clip = 0, 0, false, true
	}
	return b
}

// CardProps describes the card root.
type CardProps struct {
	Variant CardVariant
	// Label names the card as a group for assistive technology.
	Label string
	Key   any
}

// Card is the card root: raised surface, text color, 4 DIP radius, 1 DIP
// border and shadow-sm, with its parts (CardHeader, CardContent, CardFooter)
// stacked in a column. body builds the parts.
func Card(c *ui.Context, p CardProps, body func()) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	b := cardBoxFor(p.Variant, env.Compact)
	e := ui.Column(cc).Background(env.P.SurfaceRaised).TextColor(env.P.Text).
		Radius(tokens.Radius).Border(tokens.BorderWidth, env.P.Border).
		Padding(b.PaddingY, 0).Gap(b.Gap)
	if b.MarginTop > 0 {
		e = e.Margin(b.MarginTop, 0, 0, 0)
	}
	if b.Shadow {
		e = e.Shadow(tokens.ShadowSM.X, tokens.ShadowSM.Y, tokens.ShadowSM.Blur, tokens.ShadowSM.Spread, tokens.ShadowSM.Resolve(env.P)).
			Shadow(tokens.ShadowSMInner.X, tokens.ShadowSMInner.Y, tokens.ShadowSMInner.Blur, tokens.ShadowSMInner.Spread, tokens.ShadowSMInner.Resolve(env.P))
	}
	if b.Clip {
		e = e.Clip()
	}
	if p.Label != "" {
		e = e.Role(ui.RoleGroup).Label(p.Label)
	}
	return e.Children(body)
}

// CardHeaderProps describes a card header.
type CardHeaderProps struct {
	Variant CardVariant // the card's variant, for the side padding
	// Action builds the CardAction slot: the right column, aligned to the top.
	Action func()
	// Bordered adds the bottom border and bottom padding of "[.border-b]:pb-6".
	Bordered bool
}

// CardHeader holds the title and description (gap 6, sides 24) and, when
// Action is set, the action on the right.
func CardHeader(c *ui.Context, p CardHeaderProps, body func()) ui.Element {
	env := theme.Of(c)
	b := cardBoxFor(p.Variant, env.Compact)
	hGap := tokens.CardHeaderGap
	if env.Compact {
		hGap = tokens.CompactCardHeaderGap
	}
	e := ui.Row(c).AlignItems(ui.Start).Gap(hGap).PaddingX(b.Side)
	if p.Bordered {
		padB := tokens.CardPaddingY
		if env.Compact {
			padB = tokens.CompactCardPaddingY
		}
		e = e.Padding(0, b.Side, padB, b.Side)
		e = Rule(e, env, RuleBottom, false)
	}
	return e.Children(func() {
		ui.Column(c).Gap(hGap).Grow(1).MinWidth(0).Children(body)
		if p.Action != nil {
			CardAction(c, p.Action)
		}
	})
}

// CardTitle is the card heading: 14, weight 600, line height 1. MyGo does not
// shorten a line below the font's own height (about 1.3), so the 14 DIP line
// is forced by the element's height; the glyphs overflow it evenly.
func CardTitle(c *ui.Context, text string) ui.Element {
	env := theme.Of(c)
	return Text(c, text, tokens.CardTitle).Height(tokens.CardTitle.Size * textScale(c) * tokens.CardTitleLineHeight).TextColor(env.P.Text).
		Role(ui.RoleHeading).Level(2)
}

// CardDescription is the muted 14/20 line under the title.
func CardDescription(c *ui.Context, text string) ui.Element {
	env := theme.Of(c)
	return Text(c, text, tokens.CardDescription).LineHeight(tokens.CardDescriptionLineHeight).TextColor(env.P.TextMuted)
}

// CardContent holds the card's main content, with the 24 DIP side padding of
// the variant.
func CardContent(c *ui.Context, v CardVariant, body func()) ui.Element {
	return ui.Column(c).PaddingX(cardBoxFor(v, theme.Of(c).Compact).Side).Children(body)
}

// CardFooter is a row, centered across, with the side padding of the variant.
func CardFooter(c *ui.Context, v CardVariant, body func()) ui.Element {
	return ui.Row(c).AlignItems(ui.Center).PaddingX(cardBoxFor(v, theme.Of(c).Compact).Side).Children(body)
}

// CardAction is the right column of a header (grid column 2, spanning the
// title and description rows), aligned to the top and never shrunk. CardHeader
// places it from CardHeaderProps.Action; call it directly only inside a custom
// header row.
func CardAction(c *ui.Context, body func()) ui.Element {
	gap := tokens.CardHeaderGap
	if theme.Of(c).Compact {
		gap = tokens.CompactCardHeaderGap
	}
	return ui.Row(c).Shrink(0).AlignSelf(ui.Start).AlignItems(ui.Center).Gap(gap).Children(body)
}
