package calls

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

// tallPane is the height of a compact pane from which the kit's call card (with the Hang up button at its foot) fits without
// scrolling. Below it the live call is drawn as the compact surface: a scrolling body and, outside the scroll area, the call's
// bar (name, state, time, Mute and Hang up), so the call can always be ended without scrolling. (CallCardProps.NoHangUp with the
// standalone kit.HangUpButton was tried and not adopted: see footer.) What was reported for a call is kept by the window
// (Window.Answer / Window.HangUp keep an in-flight set), so the switch between the two hosts never reports twice.
const tallPane = 560

// cardChrome is what the compact pane holds besides the card's block: the title line and the paddings.
const cardChrome = 72

// Medium/wide detail pane vertical thresholds (in logical DIPs):
//   - below detailFullHeight (580) the call card uses CompactVertical so the full
//     card and Audio devices button fit laptop scaled heights (e.g. 1366x768 @ 150%,
//     1600x900 @ 150%).
//   - below detailPinHeight (390) — or whenever the measured card exceeds the pane
//     height (e.g. incoming banner + active call, unverified alert, or 150% text
//     scale) — Hang up is pinned outside the scroll area so it never scrolls off.
const (
	detailFullHeight          float32 = 580
	detailPinHeight           float32 = 390
	detailCompactFooterHeight float32 = 420
	detailPinHysteresis       float32 = 4
)

// cardNeed is the height the kit's card block (the unverified alert and the card) took the last time it was drawn, at that width
// and with that content (sig: whether the alert and the transfer notice were there).
type cardNeed struct {
	call  domain.CallID
	width float32
	sig   uint8
	h     float32
}

// short reports whether the compact pane is too short for the kit's card: the pane is below tallPane, or the card block measured the
// last time it was drawn does not fit (an unverified alert, a transfer notice, a long name make it taller than the constant allows).
func (d *Dest) short(f shell.Frame) bool {
	if !f.Compact() || f.Height <= 0 {
		return false
	}
	if f.Height < tallPane {
		return true
	}
	call, ok := d.cardCall(f)
	if !ok {
		return false
	}
	n := d.need
	pad := vm.Pad
	if f.Snap.CompactMode {
		pad = tokens.CompactPad
	}
	inner := min(f.Width, vm.CardMaxWidth+2*pad) - 2*pad
	return n.h > 0 && n.call == call.ID && n.width == inner && n.sig == needSig(f, call) && n.h+cardChrome > f.Height+1
}

// needSig distinguishes the contents that change the height of the card block.
func needSig(f shell.Frame, call domain.CallInfo) (sig uint8) {
	if f.Snap.Unverified[call.ID] {
		sig |= 1
	}
	if call.Transfer.IsSome() {
		sig |= 2
	}
	if call.IsRecording() {
		sig |= 4
	}
	if f.Snap.CompactMode {
		sig |= 8
	}
	return sig
}

// pinned is the call whose compact surface is drawn (with its bar pinned below): the compact layout is short, the call is live
// and its card is the plain card (no panel open for it, no supervised transfer).
func (d *Dest) pinned(f shell.Frame) (domain.CallInfo, bool) {
	if !d.short(f) {
		return domain.CallInfo{}, false
	}
	if cs, ok := d.svc.Consultation().Get(); ok {
		if _, in := f.Snap.State.Calls[cs.Source]; in {
			return domain.CallInfo{}, false
		}
	}
	call, ok := d.cardCall(f)
	if !ok || call.IsEnded() || call.State == domain.CallIncoming {
		return domain.CallInfo{}, false
	}
	if t := d.transfer; t != nil { // the open panel is the call surface, for whichever call it was opened
		if _, in := f.Snap.State.Calls[t.call]; in {
			return domain.CallInfo{}, false
		}
	}
	if m := d.move; m != nil {
		if _, in := f.Snap.State.Calls[m.call]; in {
			return domain.CallInfo{}, false
		}
	}
	if k, ok := d.keypad.Get(); ok && k == call.ID {
		return domain.CallInfo{}, false
	}
	return call, true
}

// detailCompact reports whether the medium/wide detail pane should use the
// vertically compact CallCard layout so all controls fit short zoomed screens.
func (d *Dest) detailCompact(f shell.Frame) bool {
	return !f.Compact() && f.Height > 0 && f.Height < detailFullHeight
}

// detailPinned reports whether the medium/wide detail pane should pin Hang up
// below the scroll area (setting CallCardProps.NoHangUp) so the user can always
// end the call without scrolling.
func (d *Dest) detailPinned(f shell.Frame) (domain.CallInfo, bool) {
	if f.Compact() || f.Height <= 0 {
		return domain.CallInfo{}, false
	}
	if cs, ok := d.svc.Consultation().Get(); ok {
		if _, in := f.Snap.State.Calls[cs.Source]; in {
			return domain.CallInfo{}, false
		}
	}
	call, ok := d.cardCall(f)
	if !ok || call.IsEnded() || call.State == domain.CallIncoming {
		return domain.CallInfo{}, false
	}
	if t := d.transfer; t != nil {
		if _, in := f.Snap.State.Calls[t.call]; in {
			return domain.CallInfo{}, false
		}
	}
	if m := d.move; m != nil {
		if _, in := f.Snap.State.Calls[m.call]; in {
			return domain.CallInfo{}, false
		}
	}
	if k, ok := d.keypad.Get(); ok && k == call.ID {
		return domain.CallInfo{}, false
	}
	if f.Height < detailPinHeight {
		return call, true
	}
	n := d.detailNeed
	pad := vm.Pad
	if f.Snap.CompactMode {
		pad = tokens.CompactPad
	}
	inner := min(f.Width, vm.CardMaxWidth+2*pad) - 2*pad
	if n.h > 0 && n.call == call.ID && n.width == inner && n.sig == needSig(f, call) {
		limit := f.Height + 1
		if d.detailPin {
			limit = f.Height - detailPinHysteresis
		}
		if n.h+2*pad > limit {
			return call, true
		}
	}
	return domain.CallInfo{}, false
}

// detailFooter draws the guarded Hang up button pinned under the medium/wide detail scroll area.
func (d *Dest) detailFooter(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, call domain.CallInfo, cardW float32) {
	card := d.cardProps(loc, f, call)
	hu := card.Props.HangUp
	sp := vm.Space(env)
	ui.Column(c.Key("detail-hangup-footer")).AlignSelf(ui.Center).Width(cardW).MaxWidth(f.Width).
		AlignItems(ui.Stretch).Shrink(0).Padding(sp.GapSmall, sp.Pad, sp.Pad, sp.Pad).Children(func() {
		res := kit.HangUpButton(c, kit.HangUpProps{
			Key: "detail-hangup", Probe: hangUpProbe(call.ID),
			Label: hu.Label, AccessLabel: hu.AccessLabel, Hint: hu.Hint,
			Compact: f.Height < detailCompactFooterHeight, Disabled: hu.Disabled,
			CallID: call.ID, Rearm: d.svc.Rearm(call.ID), Latch: d.svc.Latch(),
		})
		if res.HangUp {
			d.hangUp(call.ID)
		}
	})
}

// footer is the pinned bar of the call of the compact surface: the same kit bar the shell docks on the other destinations, with
// the call's id and the failure counter, so Hang up keeps the guard of the kit's call controls. (The kit's standalone HangUpButton
// with CallCardProps.NoHangUp was tried here: its full-width button pushes the 320 x 480 and four-calls layouts into overlaps the
// layout tests refuse, and it would lose the bar's state, time and Mute. Not adopted; hangUp below is what carries the latch.)
func (d *Dest) footer(c *ui.Context, loc i18n.Localizer, f shell.Frame, call domain.CallInfo) {
	mute, _, _, _ := d.svc.Hints()
	n := len(f.Snap.State.LiveCalls())
	bar := vm.BarProps(loc, f.Snap.State, call, n, f.Now, vm.Hints{Mute: mute})
	p := bar.Props
	p.HangUpProbe = hangUpProbe(call.ID)
	p.NoMute = !slices.Contains(present.MakeCallCardPresentation(loc, call, domain.None[string]()).Actions, present.CardMute)
	p.Key, p.Width, p.CallID, p.Rearm, p.Latch = "pinned-bar", f.Width, call.ID, d.svc.Rearm(call.ID), d.svc.Latch()
	r := kit.CallBar(c, p)
	d.pinnedBar = r.Rect
	switch {
	case r.HangUp:
		d.hangUp(call.ID)
	case r.Mute:
		d.svc.ToggleMute(call.ID)
	}
}

// hangUp reports a hang up of a call to the core, once per attempt: the card's own Hang up, the standalone one of the compact
// surface, the summary's and the consultation's are different controls with a latch each, so a call whose hang up this screen has
// already reported is not reported again by whichever control the layout shows next (a resize across tallPane, a panel that opens),
// until the failure counter says the attempt failed (Rearm).
func (d *Dest) hangUp(id domain.CallID) {
	rearm := d.svc.Rearm(id)
	if r, ok := d.hung[id]; ok && r == rearm {
		return
	}
	if d.hung == nil {
		d.hung = map[domain.CallID]uint64{}
	}
	d.hung[id] = rearm
	d.svc.HangUp(id)
}

// compactSurface is the live call in a short compact pane: who (avatar sized by the height, name, address with its copy button, the
// account and codec line, the encryption indicator, the transfer notice) and the actions, in a body that
// scrolls. The state, the time, Mute and Hang up are the pinned bar's (footer). Hold, Keypad and Transfer keep their guards against auto-repeat (a held key
// presses once).
func (d *Dest) compactSurface(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, call domain.CallInfo, width float32) {
	card := d.cardProps(loc, f, call)
	in := card
	p := card.Props
	avatar := tokens.AvatarLarge
	if f.Height < 440 {
		avatar = tokens.AvatarMedium
	}
	sp := vm.Space(env)
	ui.Column(c.Key("compact-card")).AlignItems(ui.Center).Gap(sp.GapSmall).Children(func() {
		if f.Snap.Unverified[call.ID] {
			kit.Alert(c, kit.AlertProps{Key: "unverified", Variant: kit.AlertWarning, Icon: kit.IconTriangleAlert,
				Title: uistr.T(loc, uistr.UnverifiedTitle), Description: uistr.T(loc, uistr.UnverifiedDetail)})
		}
		reach := tokens.VoiceReachCompact
		kit.VoiceAvatar(c, env, kit.AvatarProps{Key: "avatar", Name: p.Name, Size: avatar}, d.voiceViz(f, call, reach))
		kit.Text(c, p.Name, tokens.CallerName).TextAlign(ui.Center).MaxLines(2).AlignSelf(ui.Stretch).MinWidth(0).Role(ui.RoleHeading).Level(2)
		if p.Address != "" {
			ui.Row(c.Key("address")).AlignSelf(ui.Stretch).MinWidth(0).Justify(ui.Center).AlignItems(ui.Center).Gap(tokens.CallGapSmall).Children(func() {
				kit.Text(c, p.Address, tokens.CallerNumber).TextColor(env.P.TextSecondary).TruncateMiddle().SingleLine().Shrink(1).MinWidth(0)
				if kit.CopyButton(c, kit.CopyButtonProps{Key: "copy", Label: loc.Tr(i18n.CopyNumberOf, i18n.A("name", in.Presentation.RemoteName)),
					CopiedLabel: loc.T(i18n.NumberCopied)}) {
					c.WriteClipboard(copyText(call.RemoteURI))
				}
			})
		}
		if p.Caption != "" && f.Height >= 480 {
			kit.Text(c, p.Caption, tokens.CallCaption).TextColor(env.P.TextSecondary).SingleLine().TextAlign(ui.Center).AlignSelf(ui.Stretch).MinWidth(0)
		}
		if p.Security != kit.SecurityHidden || p.RecordingLabel != "" {
			ui.Row(c.Key("badges")).Wrap().Justify(ui.Center).AlignItems(ui.Center).Gap(tokens.CallGapNormal).Children(func() {
				if p.Security != kit.SecurityHidden {
					col, icon := env.P.Success, kit.IconLock
					if p.Security == kit.SecurityPlain {
						col, icon = env.P.Warning, kit.IconTriangleAlert
					}
					sec := ui.Row(c.Key("security")).AlignItems(ui.Center).Gap(tokens.CallGapSmall).Role(ui.RoleStatus).Label(p.SecurityLabel).Children(func() {
						ui.Icon(c, icon).FontSize(tokens.SecurityIconSize).Shrink(0).TextColor(col)
						if p.Security == kit.SecurityPlain || f.Height >= 480 {
							kit.Text(c, p.SecurityLabel, tokens.CallCaption).TextColor(col).SingleLine().Shrink(1).MinWidth(0)
						}
					})
					if p.Security == kit.SecurityEncrypted && f.Height < 480 {
						kit.Tooltip(c, sec, kit.TooltipProps{Text: p.SecurityLabel})
					}
				}
				if p.RecordingLabel != "" {
					tone := kit.CallToneColors(env, kit.ToneDanger)
					recLabel := p.RecordingAccessLabel
					if recLabel == "" {
						recLabel = p.RecordingLabel
					}
					rec := ui.Row(c.Key("recording")).AlignItems(ui.Center).Gap(tokens.BadgeGap).Shrink(0).
						Padding(tokens.BadgePaddingY, tokens.BadgePaddingX).Radius(tokens.Radius).
						Background(tone.Soft).Border(tokens.BorderWidth, tone.Border).TextColor(tone.Text).
						Role(ui.RoleStatus).Label(recLabel).Children(func() {
						ui.Icon(c, kit.IconRecord).FontSize(tokens.BadgeIconSize).Shrink(0).TextColor(tone.Text).AccessHidden(true)
						kit.Text(c, p.RecordingLabel, tokens.CallTimerSmall).SingleLine().Shrink(0).TextColor(tone.Text)
					})
					if call.RecordingPath != "" {
						kit.Tooltip(c, rec, kit.TooltipProps{Text: uistr.T(loc, uistr.SavingWavTo, i18n.A("path", displayRecordingPath(call.RecordingPath)))})
					}
				}
			})
		}
		if n := p.Notice; n != nil {
			sev := kit.NoticeInfo
			if n.Tone == kit.ToneDanger {
				sev = kit.NoticeError
			}
			np := kit.NoticeProps{Key: "notice", Severity: sev, Title: n.Text, Message: n.Detail}
			if n.Dismissible {
				np.OnDismiss, np.DismissLabel = func() { d.svc.DismissTransferMessage(call.ID) }, n.DismissLabel
			}
			kit.ErrorNotice(c, np)
		}
		d.compactActions(c, env, loc, f, call, in)
	})
}

// compactActions are the in-call actions of the compact surface: two columns of outline buttons.
func (d *Dest) compactActions(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, call domain.CallInfo, card vm.Card) {
	var idx []int
	for i, a := range card.Actions {
		if a != present.CardMute { // Mute is the bar's
			idx = append(idx, i)
		}
	}
	reason := ""
	actGap := tokens.CallActionGap
	if env.Compact {
		actGap = tokens.CompactCallActionGap
	}
	ui.Column(c.Key("actions")).AlignSelf(ui.Stretch).Gap(actGap).Children(func() {
		for from, r := 0, 0; from < len(idx); from, r = from+2, r+1 {
			to := min(from+2, len(idx))
			ui.Row(c.Key(r)).AlignSelf(ui.Stretch).Gap(actGap).Children(func() {
				for _, i := range idx[from:to] {
					a := card.Props.Actions[i]
					on := a.On
					bp := kit.ButtonProps{Key: i, Label: a.ShortLabel, AccessLabel: a.AccessLabel, Icon: a.Icon, Variant: kit.VariantOutline, Disabled: a.Disabled}
					if bp.Label == "" {
						bp.Label = a.Label
					}
					if bp.AccessLabel == "" {
						bp.AccessLabel = a.Label
					}
					if a.Toggle {
						bp.Pressed = &on
					}
					b := kit.Button(c, bp).Grow(1).Shrink(1).MinWidth(0)
					var opener *ui.Handle
					if card.Actions[i] == present.CardTransfer {
						opener = d.transferOpener(call.ID, anchorCompact)
						b.Bind(opener)
					}
					if card.Actions[i] == present.CardMoveToDevice {
						opener = d.moveOpener(call.ID, anchorCompact)
						b.Bind(opener)
					}
					if a.Disabled && a.Reason != "" {
						reason = a.Reason
					}
					if pressedOnce(c, b, a.Disabled) {
						d.act(f, loc, call, card.Actions[i], opener)
					}
				}
			})
		}
		if reason != "" {
			kit.Text(c, reason, tokens.CallCaption).TextColor(env.P.TextSecondary).MaxLines(2).TextAlign(ui.Center).AlignSelf(ui.Stretch).MinWidth(0)
		}
	})
}

// pressedOnce reports a press of b that is not a key auto-repeat: Enter and Space are claimed (so the toolkit never turns them
// into a click) and a repeated one is dropped, as the kit's call actions do; a pointer or assistive press is the click.
func pressedOnce(c *ui.Context, b ui.Element, disabled bool) bool {
	if disabled {
		return false
	}
	en := b.Shortcut(0, ui.KeyEnter)
	enRepeat := en && c.ShortcutRepeated()
	sp := b.Shortcut(0, ui.KeySpace)
	spRepeat := sp && c.ShortcutRepeated()
	if (en && !enRepeat) || (sp && !spRepeat) {
		return true
	}
	return b.Clicked()
}

// act does what a card action means for a call.
func (d *Dest) act(f shell.Frame, loc i18n.Localizer, call domain.CallInfo, a present.CardAction, opener *ui.Handle) {
	switch a {
	case present.CardMute:
		d.svc.ToggleMute(call.ID)
	case present.CardHold:
		// the core lists a held call as a row; the user who just held (or resumed) it from the card stays on it
		d.selected = domain.Some(call.ID)
		d.svc.ToggleHold(call.ID)
	case present.CardKeypad:
		d.toggleKeypad(call.ID)
	case present.CardTransfer:
		d.openTransfer(f, loc, call.ID, opener)
	case present.CardMoveToDevice:
		d.openMove(f, loc, call.ID, opener)
	case present.CardRecord:
		d.svc.ToggleRecording(call.ID)
	}
}

// callSummary is the one-line summary of a call above its panels (the keypad, the transfer panel): who, the state and the time, and
// the guarded Hang up, so the call can be ended from every panel at every size.
func (d *Dest) callSummary(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, call domain.CallInfo, full bool) {
	s := f.Snap.State
	name := present.Sanitize(present.RemotePartyName(loc, call.RemoteURI), present.RemoteNameLimit)
	status := vm.StatusOf(call, vm.OnSpeaker(s, call), present.StateFor(loc, call, s.AudioFocus))
	dur, _ := vm.DurationOf(loc, call, f.Now, call.State == domain.CallActive || call.State == domain.CallConnecting)
	line := status.Text
	if dur != "" {
		line += " · " + dur
	}
	sp := vm.Space(env)
	ui.Row(c.Key("summary")).AlignSelf(ui.Stretch).AlignItems(ui.Center).Gap(sp.GapSmall).Role(ui.RoleGroup).Label(vm.CallTitle(loc, name, status.Text)).Children(func() {
		kit.Avatar(c, kit.AvatarProps{Key: "av", Name: name, Size: tokens.AvatarMedium})
		ui.Column(c.Key("who-text")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			kit.Text(c, name, tokens.CallRowName).SingleLine()
			kit.Text(c, line, tokens.CallState).TextColor(env.P.TextSecondary).SingleLine()
		})
		if call.IsEnded() { // nothing left to hang up: the summary only says who and that it ended
			return
		}
		props := kit.CallControlRowProps{Key: "summary-controls",
			HangUpProbe: hangUpProbe(call.ID),
			HangUp:      kit.ActionProps{Label: loc.T(i18n.HangUp), AccessLabel: loc.Tr(i18n.HangUpCallWith, i18n.A("name", name)), Icon: kit.IconPhoneOff},
			CallID:      call.ID, Rearm: d.svc.Rearm(call.ID), Latch: d.svc.Latch()}
		if full { // Mute and Hold beside Hang up (the keypad screen, where the call itself is the subject)
			pres := present.MakeCallCardPresentation(loc, call, domain.None[string]())
			props.Hold = kit.ActionProps{Label: loc.T(i18n.Hold), AccessLabel: loc.Tr(i18n.HoldCallWith, i18n.A("name", name)), Icon: kit.IconPause, On: pres.HoldIsResume, OnTone: kit.ToneHeld}
			if pres.HoldIsResume {
				props.Hold.Label, props.Hold.AccessLabel, props.Hold.Icon = loc.T(i18n.Resume), loc.T(i18n.ResumeCall), kit.IconPlay
			}
			props.Mute = kit.ActionProps{Label: loc.T(i18n.Mute), AccessLabel: loc.T(i18n.Mute), Icon: kit.IconMic, Toggle: true, On: pres.Muted}
			if pres.Muted {
				props.Mute.Icon = kit.IconMicOff
			}
		}
		r := kit.CallControlRow(c, props)
		switch {
		case r.HangUp:
			d.hangUp(call.ID)
		case r.Mute:
			d.svc.ToggleMute(call.ID)
		case r.Hold:
			d.svc.ToggleHold(call.ID)
		}
	})
}
