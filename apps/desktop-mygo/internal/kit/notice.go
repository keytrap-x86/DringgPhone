package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// NoticeSeverity is the tone of an ErrorNotice (ui-spec 4.2).
type NoticeSeverity uint8

const (
	NoticeError   NoticeSeverity = iota // danger-soft, danger border and text, CircleAlert
	NoticeWarning                       // warning-soft, warning border and text, CircleAlert
	NoticeInfo                          // muted fill, standard border, secondary text, Info
)

// NoticeColors is what a severity draws.
type NoticeColors struct {
	Background, Border, Foreground ui.Color
}

// NoticeLook returns the colors of a severity.
func NoticeLook(env theme.Env, s NoticeSeverity) NoticeColors {
	p := env.P
	switch s {
	case NoticeWarning:
		return NoticeColors{p.WarningSoft, p.WarningBorder, p.Warning}
	case NoticeInfo:
		return NoticeColors{p.SurfaceMuted, p.Border, p.TextSecondary}
	}
	return NoticeColors{p.DangerSoft, p.DangerBorder, p.Danger}
}

// NoticeProps describes an ErrorNotice.
type NoticeProps struct {
	Severity NoticeSeverity
	Title    string
	Message  string
	// Details is the technical text (monospace 11, wrapped, not capped: the
	// notice scrolls) under a "summary" row labeled DetailsLabel. DetailsOpen is owned
	// by the caller; nil shows the details without a summary toggle.
	Details      string
	DetailsLabel string
	DetailsOpen  *bool
	// OnDismiss, when set, shows the 32 DIP close button (size-8 ghost icon
	// button); DismissLabel names it.
	OnDismiss    func()
	DismissLabel string
	// MaxHeight overrides the 35 % of the window height cap; the notice
	// scrolls when its content is taller.
	MaxHeight float32
	Key       any
}

// NoticeMaxHeight is the cap of a notice in a window of height h: max-height 35vh.
func NoticeMaxHeight(h float32) float32 { return h * tokens.NoticeMaxHeightVH }

// ErrorNotice draws an inline message with an icon, title, text, optional
// details and an optional close button. It is a live region (alert for
// error/warning, status for info). It never grows past 35 % of the window
// height: longer content scrolls inside it.
func ErrorNotice(c *ui.Context, p NoticeProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	look := NoticeLook(env, p.Severity)
	maxH := p.MaxHeight
	if maxH == 0 {
		_, wh := c.Size()
		maxH = NoticeMaxHeight(wh)
	}
	icon := IconCircleAlert
	role := ui.RoleAlert
	if p.Severity == NoticeInfo {
		icon, role = IconInfo, ui.RoleStatus
	}
	label := p.Title
	if label == "" {
		label = p.Message
	}
	outer := ui.Scroll(cc).ScrollbarStyle(ScrollbarStyleOf(env)).MaxHeight(maxH).Shrink(0).
		Background(look.Background).Border(tokens.BorderWidth, look.Border).Radius(tokens.Radius).
		TextColor(look.Foreground).Role(role).Label(label)
	padY, padX, gap := tokens.NoticePaddingY, tokens.NoticePaddingX, tokens.NoticeGap
	if env.Compact {
		padY, padX, gap = tokens.CompactNoticePaddingY, tokens.CompactNoticePaddingX, tokens.CompactNoticeGap
	}
	return outer.Children(func() {
		ui.Row(c).AlignItems(ui.Start).Gap(gap).
			Padding(padY, padX).Children(func() {
			ui.Icon(c, icon).FontSize(tokens.NoticeIconSize).Shrink(0).TextColor(look.Foreground).
				Margin(tokens.NoticeIconOffset, 0, 0, 0)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				if p.Title != "" {
					Text(c, p.Title, tokens.ErrorNoticeTitle).LineHeight(1.5).TextColor(look.Foreground)
				}
				if p.Message != "" {
					t := Text(c, p.Message, tokens.ErrorNoticeBody).LineHeight(1.5).TextColor(look.Foreground)
					if p.Title != "" {
						t.Margin(tokens.NoticeMessageTop, 0, 0, 0)
					}
				}
				if p.Details != "" {
					noticeDetails(c, env, p, look)
				}
			})
			if p.OnDismiss != nil {
				if inlineClose(c, env, inlineCloseProps{
					Label: p.DismissLabel, Size: tokens.NoticeCloseSize, IconSize: 16, Color: look.Foreground,
				}).Clicked() {
					p.OnDismiss()
				}
			}
		})
	})
}

// noticeDetails is <details><summary>...</summary><pre>: the browser's own
// disclosure marker, and a pre that is not capped (the notice itself scrolls at
// 35 % of the window, ErrorNotice.svelte:15 and its style).
func noticeDetails(c *ui.Context, env theme.Env, p NoticeProps, look NoticeColors) {
	pre := func() {
		Text(c, p.Details, tokens.NoticePreText).TextColor(look.Foreground).Margin(tokens.NoticePreTop, 0, 0, 0).Selectable()
	}
	ui.Column(c).Margin(tokens.NoticeDetailsTop, 0, 0, 0).Children(func() {
		if p.DetailsOpen == nil {
			pre()
			return
		}
		Disclosure(c, DisclosureProps{
			Key: "notice-details", Label: p.DetailsLabel, Open: p.DetailsOpen,
			Style: tokens.NoticeSummaryText, Color: look.Foreground, Body: pre,
		})
	})
}

// inlineCloseProps describes the small transparent close button of notices
// and bands: `color: inherit`, transparent, hover fill --ui-hover.
type inlineCloseProps struct {
	Label         string
	Size          float32 // square side; Width overrides the width
	Width         float32
	MinHeight     float32
	IconSize      float32
	Color         ui.Color
	OutlineColor  ui.Color // keyboard focus outline; zero uses the Focus token
	OutlineOffset float32
	Key           string
	// Disabled dims the button and reports no click.
	Disabled bool
}

func inlineClose(c *ui.Context, env theme.Env, p inlineCloseProps) ui.Element {
	key := p.Key
	if key == "" {
		key = "close"
	}
	e := ui.ButtonBase(c.Key(key))
	st := stateOf(e, p.Disabled)
	bg := ui.Transparent
	if st.Hovered {
		bg = env.P.Hover
	}
	w := p.Size
	if p.Width > 0 {
		w = p.Width
	}
	e = e.Label(p.Label).Width(w).Height(p.Size).Shrink(0).Radius(tokens.Radius).
		Background(fade(e, env, "bg", bg)).Cursor(ui.CursorPointer).AlignItems(ui.Center).Justify(ui.Center)
	if p.MinHeight > 0 {
		e = e.Height(p.MinHeight)
	}
	if p.Disabled {
		e = e.Disabled(true).Cursor(ui.CursorNotAllowed)
	}
	e = e.FocusRing(true).FocusRingColor(env.P.Focus).FocusRingOffset(p.OutlineOffset)
	if p.OutlineColor != (ui.Color{}) {
		e = e.FocusRingColor(p.OutlineColor)
	}
	return e.Children(func() {
		ui.Icon(c, IconX).FontSize(p.IconSize).TextColor(p.Color).Shrink(0)
	})
}
