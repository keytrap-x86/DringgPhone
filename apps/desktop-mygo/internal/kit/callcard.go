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
	// CopyLabel and CopiedLabel put the copy affordance at the END of the address
	// line (a CopyButton: icon only, named CopyLabel, "copied" confirmation
	// CopiedLabel for tokens.CopiedConfirmation): "Copy number of Alice". Both are
	// required to show it; empty CopyLabel (or an empty Address, or an Ended card)
	// shows none. The kit never touches the clipboard: CallCardResult.Copy tells the
	// application to copy the address.
	CopyLabel, CopiedLabel string
	// Status is the state line: icon kind, text, detail, tone.
	Status CallStatus
	// Duration is the already formatted time ("02:14"), empty to hide it;
	// DurationLabel is its accessible name ("Duration 02:14").
	Duration, DurationLabel string
	// Security and SecurityLabel are the encryption indicator.
	Security      SecurityKind
	SecurityLabel string
	// RecordingLabel is the active recording indicator (e.g. "Recording 01:27"), empty when not recording.
	RecordingLabel string
	// RecordingAccessLabel is its accessible name (defaults to RecordingLabel).
	RecordingAccessLabel string
	// RecordingTooltip optionally shows the recording output path on hover/focus.
	RecordingTooltip string
	// Held tints the card with the held colours; Ended collapses it to one line
	// (state, name, Dismiss). Both come from the call state; a failed call is an
	// Ended card with a ToneDanger status.
	Held, Ended bool
	// Notice is the transfer progress line; nil shows none.
	Notice *CallNotice
	// Actions are the call's actions in display order (present.CallCardPresentation.
	// Actions, minus HangUp, which is HangUp below): zero to four of them. An
	// action with neither Label nor Icon is absent. Their Toggle, On and
	// Disabled/Reason come from the call. The card lays out the ones it is given:
	// one full-width row up to four wide; below tokens.CallCardCompactWidth one
	// or two share a row, three or four are a grid of two columns.
	Actions []ActionProps
	// Mute, Hold, Keypad and Transfer are the legacy form of Actions (used only
	// when Actions is empty): the four fixed slots in this order, each absent
	// when it has neither Label nor Icon. CallCardResult reports them by name.
	Mute, Hold, Keypad, Transfer ActionProps
	// HangUp is the full-width hang up button (its Label and AccessLabel are
	// required); Dismiss is the button of an ended card.
	HangUp, Dismiss ActionProps
	// HangUpProbe names the actual guarded button for development automation.
	HangUpProbe string
	// NoHangUp draws the card without its own Hang up button: the screen pins a guarded Hang up of its own (HangUpButton) where
	// the card has no room for one, at a small window height. HangUp is then ignored, CallCardResult.HangUp and Guarded stay
	// false and the card is shorter by the button and its gap. An Ended card has none either way.
	NoHangUp bool
	// CompactVertical tightens avatar, vertical spacing and action buttons so the card fits short zoomed panes (such as
	// 1366x768 or 1600x900 at 150% Windows scale) without pushing Hang up below the fold.
	CompactVertical bool
	// Width is the width the card gets (its pane's, never the window's); below
	// tokens.CallCardCompactWidth the actions are a grid of two columns. Zero uses the
	// card's own width of the previous frame.
	Width float32
	// CallID identifies the call the card shows (the application passes the
	// call's id). It must be comparable. The guard of the Hang up button and
	// its one-report latch are kept per CallID and start over when it changes,
	// so a card that comes to show another call never carries an armed button
	// over to it. nil is one call.
	CallID any
	// Rearm re-arms Hang up after a hang up that failed: the application raises
	// the counter (monotonically) and the button reports once more.
	Rearm uint64

	// Voice is the voice visualizer painted behind the avatar of a call whose media flows (nil: none). It changes no layout.
	Voice *VoiceViz

	// Latch is the screen's shared report latch (see CallLatch): set it when this control can be swapped for, or shown beside,
	// another one of the same call. Nil keeps the control's own.
	Latch *CallLatch
	Key   any
}

// CallCardResult is what the card reports for one frame: which action was
// pressed, and the card's rectangle.
type CallCardResult struct {
	// ActionPressed is set when action number Action of Actions was pressed.
	Action        int
	ActionPressed bool
	// Mute, Hold, Keypad and Transfer report the legacy slots.
	Mute, Hold, Keypad, Transfer, HangUp, Dismiss bool
	// DismissNotice: the dismiss button of the transfer line was pressed.
	DismissNotice bool
	// Copy: the copy button at the end of the address line was pressed.
	Copy bool
	// Guarded: a key press on Hang up was dropped by the guard in this frame.
	Guarded bool
	Rect    ui.Rect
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
	name := p.AccessLabel
	if name == "" {
		name = p.Name
	}
	pad, gap := tokens.CallCardPad, tokens.CallCardGap
	actGap, secTop := tokens.CallActionGap, tokens.CallSectionTop
	if env.Compact {
		pad, gap = tokens.CompactCallCardPad, tokens.CompactCallCardGap
		actGap, secTop = tokens.CompactCallActionGap, tokens.CompactCallSectionTop
	}
	if p.CompactVertical {
		pad, gap = min(pad, tokens.CallCardPadCompact), min(gap, tokens.CallCardGapCompact)
	}
	tint := callCardTone(&p)
	card := ui.Column(cc).AlignSelf(ui.Stretch).MaxWidth(tokens.CallCardMaxWidth).MinWidth(0).Shrink(1).
		Padding(pad).Gap(gap).Radius(tokens.Radius).Role(ui.RoleGroup).Label(name).
		Background(env.P.Surface).Border(tokens.BorderWidth, env.P.Border).TextColor(env.P.Text)
	if tint != ToneNone {
		t := CallToneColors(env, tint)
		card = card.Background(t.Soft).Border(tokens.CallTintBorderWidth, t.Border)
	}
	w := paneWidth(cc, card, p.Width)
	g, _ := guardOfL(card, p.CallID, p.Rearm, p.Latch)
	res.Rect = card.Bounds()
	if p.Ended {
		return endedCard(c, env, g, card, &p, w, &res)
	}
	card.AlignItems(ui.Center).Children(func() {
		// the avatar's slot always reserves the room of the voice visualizer (tokens.VoiceReachCard), whatever the call's state and
		// the setting: the card's height never changes when the media starts, a call is held or the style is switched
		avSize := tokens.CallCardAvatar
		avAbove, avBelow := tokens.CallCardAvatarAbove, tokens.CallCardAvatarBelow
		if p.CompactVertical {
			avSize, avAbove, avBelow = tokens.AvatarLarge, 0, 0
		}
		slot := ui.Box(c.Key("avatar-slot")).Size(avSize, avSize).Shrink(0).
			Margin(avAbove, 0, avBelow, 0)
		slot.Children(func() {
			VoiceAvatar(c, env, AvatarProps{Key: "avatar", Name: p.Name, Size: avSize}, p.Voice)
		})
		roomy := w >= tokens.CallCardRoomyWidth && !p.CompactVertical
		ns := tokens.CallerName
		if roomy {
			ns = tokens.CallerNameRoomy
		}
		Text(c, p.Name, ns).TextAlign(ui.Center).MaxLines(2).AlignSelf(ui.Stretch).MinWidth(0).Role(ui.RoleHeading).Level(2)
		switch {
		case p.Address != "" && p.CopyLabel != "":
			// the address and its copy button share the line: the text truncates, the button never shrinks
			ui.Row(c.Key("address")).AlignSelf(ui.Stretch).MinWidth(0).Justify(ui.Center).AlignItems(ui.Center).Gap(tokens.CallGapSmall).Children(func() {
				Text(c, p.Address, tokens.CallerNumber).TextColor(env.P.TextSecondary).TruncateMiddle().SingleLine().Shrink(1).MinWidth(0)
				if CopyButton(c, CopyButtonProps{Key: "copy", Label: p.CopyLabel, CopiedLabel: p.CopiedLabel}) {
					res.Copy = true
				}
			})
		case p.Address != "":
			Text(c, p.Address, tokens.CallerNumber).TextColor(env.P.TextSecondary).TruncateMiddle().SingleLine().TextAlign(ui.Center).AlignSelf(ui.Stretch).MinWidth(0)
		}
		if p.Caption != "" {
			Text(c, p.Caption, tokens.CallCaption).TextColor(env.P.TextSecondary).SingleLine().TextAlign(ui.Center).AlignSelf(ui.Stretch).MinWidth(0)
		}
		ui.Row(c.Key("state")).Wrap().Justify(ui.Center).AlignItems(ui.Center).Gap(actGap).AlignSelf(ui.Stretch).Margin(secTop, 0, 0, 0).Children(func() {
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
			if p.RecordingLabel != "" {
				recordingBadge(c, env, p.RecordingLabel, p.RecordingAccessLabel, p.RecordingTooltip)
			}
		})
		if n := p.Notice; n != nil {
			if noticeLine(c, env, n) {
				res.DismissNotice = true
			}
		}
		actionRows(c, g, &p, w, &res)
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

// recordingBadge draws the crimson inline recording indicator ("Recording 01:27") in the active call card state row.
func recordingBadge(c *ui.Context, env theme.Env, label, accessLabel, tooltip string) {
	if accessLabel == "" {
		accessLabel = label
	}
	tone := CallToneColors(env, ToneDanger)
	badge := ui.Row(c.Key("recording")).AlignItems(ui.Center).Gap(tokens.BadgeGap).Shrink(0).
		Padding(tokens.BadgePaddingY, tokens.BadgePaddingX).Radius(tokens.Radius).
		Background(tone.Soft).Border(tokens.BorderWidth, tone.Border).TextColor(tone.Text).
		Role(ui.RoleStatus).Label(accessLabel).Children(func() {
		ui.Icon(c, IconRecord).FontSize(tokens.BadgeIconSize).Shrink(0).TextColor(tone.Text).AccessHidden(true)
		Text(c, label, tokens.CallTimerSmall).SingleLine().Shrink(0).TextColor(tone.Text)
	})
	if tooltip != "" {
		Tooltip(c, badge, TooltipProps{Text: tooltip})
	}
}

// noticeLine is the transfer progress line with its dismiss button: the
// tone's tint and border, the glyph and the text, an alert for a failure, and
// the dismiss button of a dismissible one. It reports whether that button was
// pressed. CallRow and the collapsed card draw the same line.
func noticeLine(c *ui.Context, env theme.Env, n *CallNotice) (dismissed bool) {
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
			if BarButton(c, BarButtonProps{Key: "dismiss-notice", AccessLabel: n.DismissLabel, Tooltip: n.DismissLabel, Icon: IconX, IconSize: tokens.CallNoticeIcon, Width: tokens.CallNoticeButton, Height: tokens.CallNoticeButton}).Clicked() {
				dismissed = true
			}
		}
	})
	return dismissed
}

// present reports whether an action is drawn: one without a label and an icon is absent.
func (a ActionProps) present() bool { return a.Label != "" || a.Icon != nil }

// cardActions returns the actions to draw, in order, with the caller index of
// each (for Actions, the index into p.Actions; for legacy fields, 0..3).
func cardActions(p *CallCardProps, buf *[4]ActionProps, idxBuf *[4]int) ([]ActionProps, []int) {
	if len(p.Actions) > 0 {
		n := 0
		for _, a := range p.Actions {
			if a.present() {
				n++
			}
		}
		if n == len(p.Actions) {
			return p.Actions, nil
		}
		out := make([]ActionProps, 0, n)
		orig := make([]int, 0, n)
		for i, a := range p.Actions {
			if a.present() {
				out = append(out, a)
				orig = append(orig, i)
			}
		}
		return out, orig
	}
	n := 0
	for i, a := range [4]*ActionProps{&p.Mute, &p.Hold, &p.Keypad, &p.Transfer} {
		if a.present() {
			buf[n], idxBuf[n] = *a, i
			n++
		}
	}
	return buf[:n], idxBuf[:n]
}

// actionRows lays out the actions and the hang up button.
func actionRows(c *ui.Context, g *callGuard, p *CallCardProps, w float32, res *CallCardResult) {
	var buf [4]ActionProps
	var idxBuf [4]int
	acts, origIdx := cardActions(p, &buf, &idxBuf)
	legacy := len(p.Actions) == 0
	compact := CallCardCompact(w)
	// The row split: up to four actions share one wide row; five or more wrap into
	// balanced rows of three so actions never overflow 480 DIP cards or crush labels;
	// narrow cards use two columns.
	perRow := max(len(acts), 1)
	if compact && len(acts) > 2 {
		perRow = 2
	} else if !compact && len(acts) > 4 {
		perRow = 3
	}
	env := theme.Of(c)
	actGap, secTop := tokens.CallActionGap, tokens.CallSectionTop
	pad := tokens.CallCardPad
	if env.Compact {
		actGap, secTop, pad = tokens.CompactCallActionGap, tokens.CompactCallSectionTop, tokens.CompactCallCardPad
	}
	if p.CompactVertical {
		pad = min(pad, tokens.CallCardPadCompact)
	}
	useShort := compact
	if !useShort && w > 0 && perRow > 0 {
		perBtn := (w - 2*pad - float32(perRow-1)*actGap) / float32(perRow)
		if perBtn < 110 || (p.CompactVertical && perBtn < 170) {
			useShort = true
		}
	}
	stacked := !p.CompactVertical
	var reason string
	reasons := 0
	for _, a := range acts {
		if a.Disabled && a.Reason != "" {
			reason = a.Reason
			reasons++
		}
	}
	ui.Column(c.Key("actions")).AlignSelf(ui.Stretch).Gap(actGap).Margin(secTop, 0, 0, 0).Children(func() {
		for from, r := 0, 0; from < len(acts); from, r = from+perRow, r+1 {
			to := min(from+perRow, len(acts))
			ui.Row(c.Key(r)).AlignSelf(ui.Stretch).Gap(actGap).Children(func() {
				for i := from; i < to; i++ {
					a := acts[i]
					orig := i
					if origIdx != nil {
						orig = origIdx[i]
					}
					a.Key = orig
					if g.press(c, actionButton(c, a, tokens.CallActionHeight, true, stacked, useShort), ControlNone, a.Disabled, nil, nil) {
						res.Action, res.ActionPressed = orig, true
						if legacy {
							switch orig {
							case 0:
								res.Mute = true
							case 1:
								res.Hold = true
							case 2:
								res.Keypad = true
							case 3:
								res.Transfer = true
							}
						}
					}
				}
			})
		}
		if compact && reasons == 1 {
			// The one reason, visible without hover on a narrow card.
			Text(c, reason, tokens.CallCaption).TextColor(theme.Of(c).P.TextSecondary).MaxLines(2).TextAlign(ui.Center).AlignSelf(ui.Stretch).MinWidth(0)
		}
		if !p.NoHangUp {
			ui.Row(c.Key("hang")).AlignSelf(ui.Stretch).Children(func() {
				if hangUpControl(c, g, p.HangUp.Label, p.HangUp.AccessLabel, p.HangUp.Hint, false, p.HangUp.Disabled, &res.Guarded, p.HangUpProbe) {
					res.HangUp = true
				}
			})
		}
	})
}

// endedCard is the collapsed card: state, name and the Dismiss button on one line.
func endedCard(c *ui.Context, env theme.Env, g *callGuard, card ui.Element, p *CallCardProps, w float32, res *CallCardResult) CallCardResult {
	gap, minH, padY, padX := tokens.CallCardGap, tokens.CallEndedCollapsedH, tokens.CallEndedPadY, tokens.CallCardPad
	if env.Compact {
		gap, minH, padY, padX = tokens.CompactCallCardGap, tokens.CompactCallEndedCollapsedH, tokens.CompactCallEndedPadY, tokens.CompactCallCardPad
	}
	card.Row().AlignItems(ui.Center).Gap(gap).MinHeight(minH).Padding(padY, padX).Children(func() {
		Avatar(c, AvatarProps{Key: "avatar", Name: p.Name, Size: tokens.AvatarMedium})
		ui.Column(c.Key("text")).Grow(1).Shrink(1).MinWidth(0).Gap(tokens.CallGapTight).Children(func() {
			Text(c, p.Name, tokens.CallRowName).SingleLine()
			statusLine(c, env, p.Status, tokens.CallState, "status")
			if n := p.Notice; n != nil {
				if noticeLine(c, env, n) {
					res.DismissNotice = true
				}
			}
		})
		if p.Duration != "" {
			Text(c, p.Duration, tokens.CallTimerSmall).SingleLine().Shrink(0).TextColor(env.P.TextSecondary)
		}
		if p.Dismiss.Label != "" {
			bp := ButtonProps{Key: "dismiss", Label: p.Dismiss.Label, AccessLabel: p.Dismiss.AccessLabel, Icon: IconCircleCheck, Variant: VariantOutline, Size: SizeSm, StrongFocus: true}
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
			if g.press(c, b, ControlNone, false, nil, nil) {
				res.Dismiss = true
			}
		}
	})
	return *res
}
