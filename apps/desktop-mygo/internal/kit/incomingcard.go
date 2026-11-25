package kit

import (
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// IncomingVariant is the form of an IncomingCallCard (docs/ui-spec.md 4.2, 6).
type IncomingVariant uint8

const (
	// IncomingSurface is the full card of the call surface: large avatar with
	// the ring pulse, label, name, address, account line and two 56 high
	// buttons with their shortcut hints under them.
	IncomingSurface IncomingVariant = iota
	// IncomingBanner is the 80 high bar pinned above an active call: small
	// avatar, name and address, compact buttons.
	IncomingBanner
	// IncomingPopup is the content of the small always-on-top window
	// (tokens.IncomingPopupWidth x IncomingPopupHeight).
	IncomingPopup
)

// IncomingCallProps describes the card of a ringing call. Strings are already
// translated; the name and address are sanitised by the core (UI-234).
type IncomingCallProps struct {
	Variant IncomingVariant
	// Label is "Incoming call"; Name the caller; Address the address in Geist
	// Mono; Account the "to Office" line; AppName the application's name
	// (popup only, optional).
	Label, Name, Address, Account, AppName string
	// AccessLabel is the announcement of the alert ("Incoming call from Bob
	// Durand, to Home"); empty uses Label and Name.
	AccessLabel string
	// AnswerLabel and DeclineLabel are the visible texts; AnswerAccess and
	// DeclineAccess the accessible names ("Answer call from Bob Durand"), which
	// default to the labels. AnswerHint and DeclineHint are the shortcut texts
	// ("Cmd+Enter"): shown under the buttons of the surface, in the tooltip of
	// the others.
	AnswerLabel, DeclineLabel   string
	AnswerAccess, DeclineAccess string
	AnswerHint, DeclineHint     string
	// Width is the width the card gets; the banner shows icon-only buttons
	// below tokens.IncomingBannerLabelWidth (500). Zero uses the window width.
	Width float32
	Key   any
}

// IncomingCallResult is what the card reports for one frame.
type IncomingCallResult struct {
	// Answer and Decline: the button was pressed and the guard allowed it.
	Answer, Decline bool
	// Guarded: a keyboard press on Answer or Decline was ignored by the guard
	// in this frame (the application may flash a hint).
	Guarded bool
	// Open: the body of the banner or popup, outside the buttons, was pressed
	// (the application raises the main window).
	Open bool
	Rect ui.Rect
}

// IncomingGuardActive reports whether a keyboard activation of a button that
// has had the focus since `since` is still ignored at now: the anti-misfire
// guard of docs/ui-spec.md 4.2 (tokens.IncomingGuard, 600 ms). A zero since
// (the control does not have the focus) never guards: only a key can activate
// it, and a pointer press is never guarded.
func IncomingGuardActive(now, since time.Time) bool {
	return !since.IsZero() && now.Sub(since) < tokens.IncomingGuard
}

// guardState is the time a button has had the keyboard focus, kept on it.
type guardState struct{ since time.Time }

// keyboardClick reports whether a click reported in this frame came from the
// keyboard: Enter or Space is down in it. A pointer click has neither.
func keyboardClick(c *ui.Context) bool { return c.KeyDown(ui.KeyEnter) || c.KeyDown(ui.KeySpace) }

// guarded reads the button's keyboard focus time (set when it first shows
// focus-visible, cleared when it loses it) and reports whether the guard
// window of a keyboard activation is open now.
func (g *guardState) guarded(now time.Time, focusVisible bool) bool {
	if !focusVisible {
		g.since = time.Time{}
		return false
	}
	if g.since.IsZero() {
		g.since = now
	}
	return IncomingGuardActive(now, g.since)
}

// IncomingCallCard draws the incoming call card in one of its three forms. It
// takes no focus by itself and no button is focused when it appears: a stray
// Enter or Space from typing elsewhere answers nothing, and Tab reaches Answer
// first, then Decline (document order; the buttons are shown the other way
// round, Decline on the left, by a reversed row). The application handles the
// shortcuts. Enter or Space on a focused button is ignored for
// tokens.IncomingGuard after the button received the focus (Guarded reports
// it); a pointer press is never ignored.
func IncomingCallCard(c *ui.Context, p IncomingCallProps) IncomingCallResult {
	var res IncomingCallResult
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	env := theme.Of(cc)
	w := p.Width
	if w == 0 {
		ww, _ := cc.Size()
		w = ww
	}
	name := p.AccessLabel
	if name == "" {
		name = p.Label
	}
	root := ui.Column(cc).AlignSelf(ui.Stretch).MinWidth(0).Shrink(0).Radius(tokens.Radius).Role(ui.RoleAlert).Label(name).
		Background(env.P.Surface).TextColor(env.P.Text).Border(tokens.IncomingBorderWidth, env.P.CallRingingBorder)
	switch p.Variant {
	case IncomingBanner:
		root = root.Row().AlignItems(ui.Center).Height(tokens.IncomingBannerHeight).Padding(0, tokens.IncomingPad).Gap(tokens.IncomingGap)
	case IncomingPopup:
		root = root.Height(tokens.IncomingPopupHeight).MaxWidth(tokens.IncomingPopupWidth).Padding(tokens.IncomingGap, tokens.IncomingPad).Gap(tokens.CallGapNormal)
	default:
		root = root.AlignItems(ui.Center).Padding(tokens.IncomingPad+tokens.IncomingSurfaceExtraY, tokens.IncomingPad).Gap(tokens.IncomingGap).MaxWidth(tokens.CallCardMaxWidth)
	}
	res.Rect = root.Bounds()
	var answered, declined, guarded bool
	root.Children(func() {
		switch p.Variant {
		case IncomingBanner:
			incomingBanner(c, env, &p, w, &answered, &declined, &guarded)
		case IncomingPopup:
			incomingPopup(c, env, &p, &answered, &declined, &guarded)
		default:
			incomingSurface(c, env, &p, &answered, &declined, &guarded)
		}
	})
	res.Answer, res.Decline, res.Guarded = answered, declined, guarded
	if p.Variant != IncomingSurface {
		res.Open = root.Clicked() && !answered && !declined && !guarded
	}
	return res
}

// answerButton and declineButton draw the two buttons and apply the guard.
func answerDecline(c *ui.Context, p *IncomingCallProps, size ButtonSize, iconOnly, grow bool, key string, isAnswer bool, hit, guarded *bool) {
	label, access, hint := p.DeclineLabel, p.DeclineAccess, p.DeclineHint
	variant, icon := VariantDanger, IconPhoneOff
	if isAnswer {
		label, access, hint = p.AnswerLabel, p.AnswerAccess, p.AnswerHint
		variant, icon = VariantSuccess, IconPhone
	}
	if access == "" {
		access = label
	}
	bp := ButtonProps{Key: key, AccessLabel: access, Variant: variant, Size: size, Icon: icon, MinWidth: tokens.IncomingButtonMin}
	if iconOnly {
		bp.Size = SizeIconLg
		bp.MinWidth = 0
	} else {
		bp.Label = label
	}
	b := Button(c, bp)
	if grow {
		b = b.Grow(1)
	}
	if size != SizeCall || iconOnly {
		tip := label
		if hint != "" {
			tip = hint
		}
		Tooltip(c, b, TooltipProps{Text: tip})
	}
	g := ui.Local(b, "guard", func() guardState { return guardState{} })
	window := g.guarded(c.Now(), b.FocusVisible())
	if b.Clicked() {
		if window && keyboardClick(c) {
			*guarded = true // a key too soon after the focus arrived: ignored
			return
		}
		*hit = true // a pointer press is never guarded
	}
}

func incomingSurface(c *ui.Context, env theme.Env, p *IncomingCallProps, answered, declined, guarded *bool) {
	ui.Row(c.Key("label")).AlignItems(ui.Center).Gap(tokens.CallGapMid).TextColor(env.P.CallRinging).Children(func() {
		ui.Icon(c, IconPhoneIncoming).FontSize(tokens.StateIconSizeLarge).Shrink(0)
		Text(c, p.Label, tokens.IncomingLabel).SingleLine()
	})
	ringingAvatar(c, env, p.Name, tokens.IncomingSurfaceAvatar)
	Text(c, p.Name, tokens.CallerNameRoomy).TextAlign(ui.Center).MaxLines(2).AlignSelf(ui.Stretch).MinWidth(0).Margin(tokens.CallGapNormal, 0, 0, 0).Role(ui.RoleHeading)
	if p.Address != "" {
		Text(c, p.Address, tokens.CallerNumber).TextColor(env.P.TextSecondary).TruncateMiddle().SingleLine().TextAlign(ui.Center).AlignSelf(ui.Stretch).MinWidth(0)
	}
	if p.Account != "" {
		Text(c, p.Account, tokens.CallCaption).TextColor(env.P.TextSecondary).SingleLine().TextAlign(ui.Center).AlignSelf(ui.Stretch).MinWidth(0)
	}
	// Answer first in the tree (Tab reaches it first), the row reversed so that
	// Decline is on the left.
	ui.Row(c.Key("buttons")).Reverse().AlignSelf(ui.Stretch).Gap(tokens.CallActionGap).Margin(tokens.IncomingGap, 0, 0, 0).Children(func() {
		for _, isAnswer := range [2]bool{true, false} {
			hint := p.DeclineHint
			key, hit := "decline", declined
			if isAnswer {
				hint, key, hit = p.AnswerHint, "answer", answered
			}
			ui.Column(c.Key(key)).Grow(1).Shrink(1).MinWidth(0).Gap(tokens.CallActionHintGap).AlignItems(ui.Stretch).Children(func() {
				answerDecline(c, p, SizeCall, false, false, key+"-btn", isAnswer, hit, guarded)
				if hint != "" {
					Text(c, hint, tokens.ShortcutHint).TextColor(env.P.TextMuted).TextAlign(ui.Center).SingleLine()
				}
			})
		}
	})
}

func incomingBanner(c *ui.Context, env theme.Env, p *IncomingCallProps, w float32, answered, declined, guarded *bool) {
	ringingAvatar(c, env, p.Name, tokens.IncomingBannerAvatar)
	ui.Column(c.Key("text")).Grow(1).Shrink(1).MinWidth(0).Gap(tokens.CallBarTextGap).Children(func() {
		Text(c, p.Name, tokens.IncomingBannerName).SingleLine()
		Text(c, p.Label, tokens.CallRowState).TextColor(env.P.CallRinging).SingleLine()
		if p.Address != "" {
			Text(c, p.Address, tokens.CallerNumber).TextColor(env.P.TextSecondary).TruncateMiddle().SingleLine()
		}
	})
	iconOnly := w < tokens.IncomingBannerLabelWidth
	ui.Row(c.Key("buttons")).Reverse().Shrink(0).Gap(tokens.CallActionGap).Children(func() {
		answerDecline(c, p, SizeLg, iconOnly, false, "answer", true, answered, guarded)
		answerDecline(c, p, SizeLg, iconOnly, false, "decline", false, declined, guarded)
	})
}

func incomingPopup(c *ui.Context, env theme.Env, p *IncomingCallProps, answered, declined, guarded *bool) {
	ui.Row(c.Key("app")).AlignItems(ui.Center).Gap(tokens.CallGapMid).TextColor(env.P.CallRinging).Children(func() {
		ui.Icon(c, IconPhoneIncoming).FontSize(tokens.StateIconSize).Shrink(0)
		if p.AppName != "" {
			Text(c, p.AppName, tokens.IncomingLabel).SingleLine().Shrink(1).MinWidth(0).TextColor(env.P.TextSecondary)
		}
		Text(c, p.Label, tokens.IncomingLabel).SingleLine().Shrink(1).MinWidth(0)
	})
	ui.Row(c.Key("who")).AlignItems(ui.Center).Gap(tokens.IncomingGap).Children(func() {
		ringingAvatar(c, env, p.Name, tokens.IncomingPopupAvatar)
		ui.Column(c.Key("text")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			Text(c, p.Name, tokens.IncomingBannerName).SingleLine()
			if p.Address != "" {
				Text(c, p.Address, tokens.CallerNumber).TextColor(env.P.TextSecondary).TruncateMiddle().SingleLine()
			}
			if p.Account != "" {
				Text(c, p.Account, tokens.CallCaption).TextColor(env.P.TextSecondary).SingleLine()
			}
		})
	})
	ui.Row(c.Key("buttons")).Reverse().Gap(tokens.CallActionGap).Children(func() {
		for _, isAnswer := range [2]bool{true, false} {
			key, hit := "decline", declined
			if isAnswer {
				key, hit = "answer", answered
			}
			ui.Row(c.Key(key)).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				answerDecline(c, p, SizeLg, false, true, key+"-btn", isAnswer, hit, guarded)
			})
		}
	})
}
