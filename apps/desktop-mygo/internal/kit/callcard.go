package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// SecurityKind is the encryption indicator of a call (present.Security
// without the import).
type SecurityKind uint8

const (
	// SecurityHidden shows nothing (dialling, ringing, connecting).
	SecurityHidden SecurityKind = iota
	// SecurityEncrypted: a lock and the label in the success colour.
	SecurityEncrypted
	// SecurityPlain: a warning triangle and the label in the warning colour.
	SecurityPlain
)

// CallNotice is the line under the state of a card or row: the progress of a
// blind transfer. It is a status line with an optional dismiss button (failures
// and unknown outcomes can be dismissed, present.TransferPresentation.IsDismissible).
type CallNotice struct {
	CallStatus
	// Dismissible shows the dismiss button named DismissLabel (required with it).
	Dismissible  bool
	DismissLabel string
}

// CallCardProps describes the card of the focused call (docs/ui-spec.md 4.3).
// Strings are already translated and sanitised by the application.
type CallCardProps struct {
	// Name is the remote name (two lines at most, ellipsis); Address the remote
	// address in Geist Mono (middle-truncated); Caption the account and codec line
	// ("To Office . G.711"). Any of the last two may be empty.
	Name, Address, Caption string
	// AccessLabel names the card ("Alice Martin, Connected"); empty uses Name.
	AccessLabel string
	// Status is the state line: icon kind, text, detail, tone.
	Status CallStatus
	// Duration is the already formatted time ("02:14"), empty to hide it;
	// DurationLabel is its accessible name ("Duration 02:14").
	Duration, DurationLabel string
	// Security and SecurityLabel are the encryption indicator.
	Security      SecurityKind
	SecurityLabel string
	// Held tints the card with the held colours; Ended collapses it to one line
	// (state, name, Dismiss). Both come from the call state; a failed call is an
	// Ended card with a ToneDanger status.
	Held, Ended bool
	// Notice is the transfer progress line; nil shows none.
	Notice *CallNotice
	// Mute, Hold, Keypad and Transfer are the four actions in this order; their
	// Toggle, On and Disabled/Reason come from the call. HangUp is the full-width
	// hang up button (its Label and AccessLabel are required); Dismiss is the
	// button of an ended card.
	Mute, Hold, Keypad, Transfer ActionProps
	HangUp, Dismiss              ActionProps
	// Width is the width the card gets; below tokens.CallCardCompactWidth the
	// actions are a 2x2 grid. Zero uses the window width.
	Width float32
	Key   any
}

// CallCardResult is what the card reports for one frame: which action was
// pressed, and the card's rectangle.
type CallCardResult struct {
	Mute, Hold, Keypad, Transfer, HangUp, Dismiss bool
	// DismissNotice: the dismiss button of the transfer line was pressed.
	DismissNotice bool
	Rect          ui.Rect
}

// CallCardCompact reports whether a card of width w lays its actions out as a
// 2x2 grid.
func CallCardCompact(w float32) bool { return w < tokens.CallCardCompactWidth }

// callCardTone is the tone that tints the card itself: held, ended, failed.
func callCardTone(p *CallCardProps) CallTone {
	switch {
	case p.Held:
		return ToneHeld
	case p.Ended && p.Status.Tone == ToneDanger:
		return ToneDanger
	case p.Ended:
		return ToneEnded
	}
	return ToneNone
}

// CallCard draws the focused call: avatar, name, address and account, state
// line, duration, security, transfer notice and the action row. It is rebuilt
// every frame while the duration ticks, so it allocates little: no formatting,
// no joins; the caller hands in finished strings.
func CallCard(c *ui.Context, p CallCardProps) CallCardResult {
	var res CallCardResult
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
		name = p.Name
	}
	tint := callCardTone(&p)
	card := ui.Column(cc).AlignSelf(ui.Stretch).MaxWidth(tokens.CallCardMaxWidth).MinWidth(0).Shrink(1).
		Padding(tokens.CallCardPad).Gap(tokens.CallCardGap).Radius(tokens.Radius).Role(ui.RoleGroup).Label(name).
		Background(env.P.Surface).Border(tokens.BorderWidth, env.P.Border).TextColor(env.P.Text)
	if tint != ToneNone {
		t := CallToneColors(env, tint)
		card = card.Background(t.Soft).Border(tokens.CallTintBorderWidth, t.Border)
	}
	res.Rect = card.Bounds()
	if p.Ended {
		return endedCard(c, env, card, &p, w, &res)
	}
	card.AlignItems(ui.Center).Children(func() {
		Avatar(c, AvatarProps{Key: "avatar", Name: p.Name, Size: tokens.CallCardAvatar})
		roomy := w >= tokens.CallCardRoomyWidth
		ns := tokens.CallerName
		if roomy {
			ns = tokens.CallerNameRoomy
		}
		Text(c, p.Name, ns).TextAlign(ui.Center).MaxLines(2).AlignSelf(ui.Stretch).MinWidth(0).Role(ui.RoleHeading)
		if p.Address != "" {
			Text(c, p.Address, tokens.CallerNumber).TextColor(env.P.TextSecondary).TruncateMiddle().SingleLine().TextAlign(ui.Center).AlignSelf(ui.Stretch).MinWidth(0)
		}
		if p.Caption != "" {
			Text(c, p.Caption, tokens.CallCaption).TextColor(env.P.TextSecondary).SingleLine().TextAlign(ui.Center).AlignSelf(ui.Stretch).MinWidth(0)
		}
		ui.Row(c.Key("state")).Wrap().Justify(ui.Center).AlignItems(ui.Center).Gap(tokens.CallActionGap).AlignSelf(ui.Stretch).Margin(tokens.CallSectionTop, 0, 0, 0).Children(func() {
			statusLine(c, env, p.Status, tokens.CallState, "status")
			if p.Duration != "" {
				t := Text(c, p.Duration, tokens.CallTimer).SingleLine().Shrink(0).Role(ui.RoleTimer).TextColor(env.P.Text)
				if p.DurationLabel != "" {
					t.Label(p.DurationLabel)
				}
			}
			if p.Security != SecurityHidden {
				securityLine(c, env, p.Security, p.SecurityLabel)
			}
		})
		if n := p.Notice; n != nil {
			noticeLine(c, env, n, &res)
		}
		actionRows(c, &p, w, &res)
	})
	return res
}

// securityLine is the lock and its label.
func securityLine(c *ui.Context, env theme.Env, k SecurityKind, label string) {
	col, icon := env.P.Success, IconLock
	if k == SecurityPlain {
		col, icon = env.P.Warning, IconTriangleAlert
	}
	ui.Row(c.Key("security")).AlignItems(ui.Center).Gap(tokens.CallGapSmall).Shrink(1).MinWidth(0).Role(ui.RoleStatus).Label(label).TextColor(col).Children(func() {
		ui.Icon(c, icon).FontSize(tokens.SecurityIconSize).Shrink(0)
		Text(c, label, tokens.CallCaption).SingleLine().Shrink(1).MinWidth(0).TextColor(col)
	})
}

// noticeLine is the transfer progress line with its dismiss button.
func noticeLine(c *ui.Context, env theme.Env, n *CallNotice, res *CallCardResult) {
	tone := CallToneColors(env, n.Tone)
	row := ui.Row(c.Key("notice")).AlignSelf(ui.Stretch).MinHeight(tokens.CallTransferLineHeight).AlignItems(ui.Center).Gap(tokens.CallGapNormal).
		Padding(tokens.CallGapSmall, tokens.CallGapNormal).Radius(tokens.Radius).Background(tone.Soft).Border(tokens.BorderWidth, tone.Border).TextColor(tone.Text)
	if n.Tone == ToneDanger {
		row = row.Role(ui.RoleAlert)
	}
	row.Children(func() {
		line := statusLine(c, env, n.CallStatus, tokens.CallCaption, "line")
		line.Grow(1)
		if n.Dismissible {
			if BarButton(c, BarButtonProps{Key: "dismiss-notice", AccessLabel: n.DismissLabel, Tooltip: n.DismissLabel, Icon: IconX, IconSize: 14, Width: 24, Height: 24}).Clicked() {
				res.DismissNotice = true
			}
		}
	})
}

// actionRows lays out the four actions and the hang up button.
func actionRows(c *ui.Context, p *CallCardProps, w float32, res *CallCardResult) {
	h := tokens.CallActionHeight
	acts := [4]*ActionProps{&p.Mute, &p.Hold, &p.Keypad, &p.Transfer}
	var hit [4]bool
	stacked := !CallCardCompact(w)
	row := func(key string, from, to int) {
		ui.Row(c.Key(key)).AlignSelf(ui.Stretch).Gap(tokens.CallActionGap).Children(func() {
			for i := from; i < to; i++ {
				a := *acts[i]
				a.Key = i
				hit[i] = actionButton(c, a, h, true, stacked).Clicked() && !a.Disabled
			}
		})
	}
	ui.Column(c.Key("actions")).AlignSelf(ui.Stretch).Gap(tokens.CallActionGap).Margin(tokens.CallSectionTop, 0, 0, 0).Children(func() {
		if CallCardCompact(w) {
			row("r1", 0, 2)
			row("r2", 2, 4)
		} else {
			row("r1", 0, 4)
		}
		ui.Row(c.Key("hang")).AlignSelf(ui.Stretch).Children(func() {
			b := Button(c, ButtonProps{Key: "hangup", Label: p.HangUp.Label, AccessLabel: p.HangUp.AccessLabel, Icon: IconPhoneOff, Variant: VariantDanger, Size: SizeCall, Disabled: p.HangUp.Disabled}).Grow(1)
			if p.HangUp.Hint != "" {
				Tooltip(c, b, TooltipProps{Text: p.HangUp.Hint})
			}
			if b.Clicked() {
				res.HangUp = true
			}
		})
	})
	res.Mute, res.Hold, res.Keypad, res.Transfer = hit[0], hit[1], hit[2], hit[3]
}

// endedCard is the collapsed card: state, name and the Dismiss button on one line.
func endedCard(c *ui.Context, env theme.Env, card ui.Element, p *CallCardProps, w float32, res *CallCardResult) CallCardResult {
	card.Row().AlignItems(ui.Center).Gap(tokens.CallCardGap).MinHeight(tokens.CallEndedCollapsedH).Padding(tokens.CallEndedPadY, tokens.CallCardPad).Children(func() {
		Avatar(c, AvatarProps{Key: "avatar", Name: p.Name, Size: tokens.AvatarMedium})
		ui.Column(c.Key("text")).Grow(1).Shrink(1).MinWidth(0).Gap(tokens.CallGapTight).Children(func() {
			Text(c, p.Name, tokens.CallRowName).SingleLine()
			statusLine(c, env, p.Status, tokens.CallState, "status")
			if n := p.Notice; n != nil {
				Text(c, n.Text, tokens.CallCaption).TextColor(env.P.TextSecondary).SingleLine()
			}
		})
		if p.Duration != "" {
			Text(c, p.Duration, tokens.CallTimerSmall).SingleLine().Shrink(0).TextColor(env.P.TextSecondary)
		}
		if p.Dismiss.Label != "" {
			bp := ButtonProps{Key: "dismiss", Label: p.Dismiss.Label, AccessLabel: p.Dismiss.AccessLabel, Icon: IconCircleCheck, Variant: VariantOutline, Size: SizeSm}
			if w < tokens.CallCardCompactWidth {
				// Narrow: the button is its icon, so the state text keeps its room.
				bp.Label, bp.Size = "", SizeIconSm
				if bp.AccessLabel == "" {
					bp.AccessLabel = p.Dismiss.Label
				}
			}
			b := Button(c, bp)
			if bp.Label == "" {
				Tooltip(c, b, TooltipProps{Text: bp.AccessLabel})
			}
			if b.Clicked() {
				res.Dismiss = true
			}
		}
	})
	return *res
}
