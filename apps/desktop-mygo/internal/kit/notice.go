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
	return outer.Children(func() {
		ui.Row(c).AlignItems(ui.Start).Gap(tokens.NoticeGap).
			Padding(tokens.NoticePaddingY, tokens.NoticePaddingX).Children(func() {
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
	OutlineColor  ui.Color // keyboard focus outline; zero uses the accent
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
	e = e.FocusRing(true).FocusRingColor(env.P.Accent).FocusRingOffset(p.OutlineOffset)
	if p.OutlineColor != (ui.Color{}) {
		e = e.FocusRingColor(p.OutlineColor)
	}
	return e.Children(func() {
		ui.Icon(c, IconX).FontSize(p.IconSize).TextColor(p.Color).Shrink(0)
	})
}

// NoticeWidth is the width cap of a floating notice in a window of width w:
// min(max, w - 2*margin), the CSS min(380px, 100vw - 32px) of the toast and
// min(440px, 100vw - 40px) of the arrival notice. It never goes below 0.
func NoticeWidth(w, max, margin float32) float32 {
	v := w - 2*margin
	if v > max {
		v = max
	}
	if v < 0 {
		return 0
	}
	return v
}

// bottomRight pins e to the bottom-right corner of its parent, margin DIPs
// from both edges, above its siblings (position fixed in the Svelte app).
// Build it as the last child of the window's root element.
func bottomRight(e ui.Element, margin float32, z int) ui.Element {
	return e.Absolute().Right(margin).Bottom(margin).ZIndex(z)
}

// ToastProps describes the clipboard error toast.
type ToastProps struct {
	Message string
	// OnClose, when set, shows the 24 DIP close button named CloseLabel.
	OnClose    func()
	CloseLabel string
	Key        any
}

// ClipboardToast is the red toast at the bottom right (16 DIPs from the
// edges, z 90): at most min(380, window width - 32) wide, 12/14 padding,
// 12 / 1.6 text, shadow 0 4 16. Build it as the last child of the root view;
// it floats above its siblings. It is a live region (alert); the message
// scrolls when taller than the window.
func ClipboardToast(c *ui.Context, p ToastProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	ww, wh := c.Size()
	look := NoticeLook(env, NoticeError)
	e := ui.Scroll(cc).ScrollbarStyle(ScrollbarStyleOf(env)).
		MaxWidth(NoticeWidth(ww, tokens.ToastMaxWidth, tokens.ToastMargin)).
		MaxHeight(wh-2*tokens.ToastMargin).
		Background(look.Background).Border(tokens.BorderWidth, look.Border).Radius(tokens.Radius).
		TextColor(look.Foreground).Role(ui.RoleAlert).Label(p.Message).
		Shadow(tokens.ShadowToast.X, tokens.ShadowToast.Y, tokens.ShadowToast.Blur, tokens.ShadowToast.Spread, tokens.ShadowToast.Resolve(env.P))
	e = bottomRight(e, tokens.ToastMargin, tokens.ZToast)
	return e.Children(func() {
		ui.Row(c).AlignItems(ui.Start).Gap(tokens.NoticeGap).
			Padding(tokens.ToastPaddingY, tokens.ToastPaddingX).Children(func() {
			Text(c, p.Message, tokens.ToastText).TextColor(look.Foreground).Grow(1).MinWidth(0)
			if p.OnClose != nil {
				if inlineClose(c, env, inlineCloseProps{
					Label: p.CloseLabel, Size: tokens.ToastCloseSize, IconSize: 16, Color: look.Foreground,
				}).Clicked() {
					p.OnClose()
				}
			}
		})
	})
}

// ArrivalNoticeProps describes the notice shown when someone asks to connect.
type ArrivalNoticeProps struct {
	// Label names the live region for assistive technology.
	Label string
	// Body builds the content (text and action buttons) in a row with a 12 DIP gap.
	Body func()
	Key  any
}

// ArrivalNotice is the notice at the bottom right (20 DIPs from the edges,
// z 100): background surface, standard border, 4 DIP radius, 12/16 padding,
// 12 DIP gap, at most min(440, window width - 40) wide. Build it as the last
// child of the root view.
func ArrivalNotice(c *ui.Context, p ArrivalNoticeProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	ww, wh := c.Size()
	e := ui.Scroll(cc).ScrollbarStyle(ScrollbarStyleOf(env)).
		MaxWidth(NoticeWidth(ww, tokens.ArrivalMaxWidth, tokens.ArrivalMargin)).
		MaxHeight(wh-2*tokens.ArrivalMargin).
		Background(env.P.Surface).Border(tokens.BorderWidth, env.P.Border).Radius(tokens.Radius).
		TextColor(env.P.Text).Role(ui.RoleStatus).Label(p.Label)
	e = bottomRight(e, tokens.ArrivalMargin, tokens.ZOverlay)
	return e.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(tokens.ArrivalGap).
			Padding(tokens.ArrivalPaddingY, tokens.ArrivalPaddingX).Children(func() {
			if p.Body != nil {
				p.Body()
			}
		})
	})
}
