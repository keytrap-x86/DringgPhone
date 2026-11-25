package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// BandSeverity is the tone of an announcement band (ui-spec 4.2).
type BandSeverity uint8

const (
	BandInfo    BandSeverity = iota // accent text on accent-soft, accent-border
	BandDanger                      // danger
	BandWarning                     // warning
	BandSuccess                     // success
)

// BandColors is what a severity draws.
type BandColors struct {
	Text, Surface, Border ui.Color
}

// BandLook returns the colors of a severity: the --announcement-* variables.
func BandLook(env theme.Env, s BandSeverity) BandColors {
	p := env.P
	switch s {
	case BandDanger:
		return BandColors{p.Danger, p.DangerSoft, p.DangerBorder}
	case BandWarning:
		return BandColors{p.Warning, p.WarningSoft, p.WarningBorder}
	case BandSuccess:
		return BandColors{p.Success, p.SuccessSoft, p.SuccessBorder}
	}
	return BandColors{p.Accent, p.AccentSoft, p.AccentBorder}
}

// BandProps describes the announcement band.
type BandProps struct {
	Severity BandSeverity
	// Icon is the 17 DIP icon before the message.
	Icon *ui.SVG
	// Message is the strong 13 / 550 line.
	Message string
	// ActionLabel is the "Ouvrir" button; OnAction runs when it is clicked.
	ActionLabel string
	OnAction    func()
	// AccessLabel names the band for assistive technology; the source uses the
	// severity label ("Urgent", "Attention"...). Defaults to Message.
	AccessLabel string
	// DismissDisabled disables the close button (the receipt is on its way).
	DismissDisabled bool
	// FocusAction moves the keyboard focus to the "Ouvrir" button this frame
	// (the dialog it opened closed and the band stayed).
	FocusAction bool
	// OnDismiss, when set, shows the 30 DIP wide close button named DismissLabel.
	OnDismiss    func()
	DismissLabel string
	// Error is the line under the band's content, indented 26, 12 / 1.5.
	Error string
	Key   any
}

// bandLayout holds the narrow-window values (at 480 and under).
type bandLayout struct {
	padX, gapX, actionsGap float32
}

func bandLayoutFor(w float32) bandLayout {
	if w <= tokens.TitlebarCompactWidth {
		return bandLayout{tokens.BandCompactPaddingX, tokens.BandCompactGapX, tokens.BandActionsGapCompact}
	}
	return bandLayout{tokens.BandPaddingX, tokens.BandGapX, tokens.BandActionsGap}
}

// AnnouncementBand is the full-width strip under the title bar: severity
// colors, a 1 DIP bottom border, content that wraps onto a second line when
// the window is narrow. It does not grow: place it in a column with Shrink(0)
// siblings. The caller reads its own OnAction and OnDismiss callbacks, which
// run on the UI thread during the frame.
func AnnouncementBand(c *ui.Context, p BandProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	w, _ := c.Size()
	lay := bandLayoutFor(w)
	look := BandLook(env, p.Severity)
	label := p.AccessLabel
	if label == "" {
		label = p.Message
	}
	e := ui.Row(cc).Wrap().AlignItems(ui.Center).GapX(lay.gapX).GapY(tokens.BandGapY).Shrink(0).
		Padding(tokens.BandPaddingY, lay.padX).Background(look.Surface).TextColor(look.Text).
		BorderWidth(0, 0, tokens.BorderWidth, 0).BorderColor(look.Border).
		Role(ui.RoleRegion).Label(label)
	return e.Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(tokens.BandCopyGap).Role(ui.RoleStatus).Label(p.Message).Children(func() {
			if p.Icon != nil {
				ui.Icon(c, p.Icon).FontSize(tokens.BandIconSize).Shrink(0).TextColor(look.Text)
			}
			Text(c, p.Message, tokens.AnnouncementStrong).TextColor(look.Text).Grow(1).MinWidth(0)
		})
		if p.ActionLabel != "" || p.OnDismiss != nil {
			ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(lay.actionsGap).Children(func() {
				if p.ActionLabel != "" {
					open := bandOpenButton(c, env, p, look)
					if p.FocusAction {
						open.Focus()
					}
					if open.Clicked() && p.OnAction != nil {
						p.OnAction()
					}
				}
				if p.OnDismiss != nil {
					if inlineClose(c, env, inlineCloseProps{
						Label: p.DismissLabel, Size: tokens.BandButtonMinHeight, Width: tokens.BandDismissWidth,
						IconSize: tokens.BandIconSize, Color: look.Text, OutlineColor: look.Text,
						OutlineOffset: tokens.BandFocusOffset, Key: "dismiss", Disabled: p.DismissDisabled,
					}).Clicked() {
						p.OnDismiss()
					}
				}
			})
		}
		if p.Error != "" {
			// role="alert" (AnnouncementBand.svelte:61).
			Text(c, p.Error, tokens.FieldError).WidthPercent(100).Role(ui.RoleAlert).
				Padding(0, 0, 0, tokens.BandErrorIndent).TextColor(look.Text)
		}
	})
}

// bandOpenButton is the outline "Ouvrir" button: 1 DIP border in the band's
// border color, 3/10 padding, at least 30 high, hover fill --ui-hover.
func bandOpenButton(c *ui.Context, env theme.Env, p BandProps, look BandColors) ui.Element {
	e := ui.ButtonBase(c.Key("open"))
	st := stateOf(e, false)
	bg := ui.Transparent
	if st.Hovered {
		bg = env.P.Hover
	}
	e = e.Label(p.ActionLabel).MinHeight(tokens.BandButtonMinHeight).Padding(tokens.BandOpenPaddingY, tokens.BandOpenPaddingX).
		Radius(tokens.Radius).Border(tokens.BorderWidth, look.Border).Background(fade(e, env, "bg", bg)).
		TextColor(look.Text).AlignItems(ui.Center).Justify(ui.Center).Cursor(ui.CursorPointer).
		FocusRing(true).FocusRingColor(look.Text).FocusRingOffset(tokens.BandFocusOffset)
	return e.Children(func() {
		Text(c, p.ActionLabel, tokens.BandOpenText).SingleLine().TextColor(look.Text)
	})
}

// UpdateBannerProps describes the update banner.
type UpdateBannerProps struct {
	Title  string
	Detail string
	// AccessLabel names the banner as a section ("Mise à jour de Dringg");
	// it defaults to Title. Only the text block is a live status region.
	AccessLabel string
	// InstallLabel names the button; OnInstall runs on click. Busy disables it.
	InstallLabel string
	OnInstall    func()
	Busy         bool
	// Error is the danger line under the banner, 12 / 1.5.
	Error string
	Key   any
}

// UpdateBanner is the strip announcing a new version: accent-soft fill and
// accent-border bottom rule, a Download icon in the accent, the title and a
// secondary detail, and a small default button.
func UpdateBanner(c *ui.Context, p UpdateBannerProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	label := p.AccessLabel
	if label == "" {
		label = p.Title
	}
	e := ui.Row(cc).Wrap().AlignItems(ui.Center).GapX(tokens.UpdateBannerGapX).GapY(tokens.UpdateBannerGapY).Shrink(0).
		Padding(tokens.UpdateBannerPaddingY, tokens.UpdateBannerPaddingX).Background(env.P.AccentSoft).TextColor(env.P.Text).
		BorderWidth(0, 0, tokens.BorderWidth, 0).BorderColor(env.P.AccentBorder).
		Role(ui.RoleRegion).Label(label)
	return e.Children(func() {
		ui.Row(c).Grow(1).MinWidth(tokens.UpdateBannerCopyMin).AlignItems(ui.Center).Gap(tokens.UpdateBannerCopyGap).Role(ui.RoleStatus).Label(p.Title).Children(func() {
			ui.Icon(c, IconDownload).FontSize(tokens.UpdateBannerIconSize).Shrink(0).TextColor(env.P.Accent)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				Text(c, p.Title, tokens.AnnouncementStrong).TextColor(env.P.Text)
				if p.Detail != "" {
					Text(c, p.Detail, tokens.NoticeSummaryText).TextColor(env.P.TextSecondary).
						Margin(tokens.UpdateBannerDetailTop, 0, 0, 0)
				}
			})
		})
		if p.InstallLabel != "" {
			if Button(c, ButtonProps{Label: p.InstallLabel, Size: SizeSm, Disabled: p.Busy, Key: "install"}).Clicked() && p.OnInstall != nil {
				p.OnInstall()
			}
		}
		if p.Error != "" {
			// role="alert" (UpdateBanner.svelte:27).
			Text(c, p.Error, tokens.FieldError).WidthPercent(100).Role(ui.RoleAlert).TextColor(env.P.Danger)
		}
	})
}

// UpdateSettingsSection is the block of the settings dialog that holds the
// update controls: 24 DIPs above, 20 DIPs of padding under a dashed top rule.
func UpdateSettingsSection(c *ui.Context, body func()) ui.Element {
	env := theme.Of(c)
	e := ui.Column(c).Margin(tokens.UpdateSettingsMarginTop, 0, 0, 0)
	e = Rule(e, env, RuleTop, true)
	return e.Padding(tokens.UpdateSettingsPaddingTop, 0, 0, 0).Children(body)
}
