package calls

import (
	"os"
	"strings"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

// cardBlock draws the card of the focused call with the panels that belong to it (keypad, transfer), or the consultation panel
// when a supervised transfer is in progress. It reports whether something was drawn.
func (d *Dest) cardBlock(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, width float32) bool {
	s := f.Snap.State
	// an open transfer panel takes the place of the card, whatever else is going on (the panel is the call surface while it is open,
	// as Rust's sheet replaces the content area): a panel the user opened never disappears under a consultation panel, it says why
	// Transfer is disabled instead (UI-146) and Cancel brings the rest back
	sp := vm.Space(env)
	if t := d.transfer; t != nil {
		if tc, in := s.Calls[t.call]; in {
			ui.Column(c.Key("transfer-block")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
				d.callSummary(c, env, loc, f, tc, false)
				d.transferView(c, env, loc, f, width)
			})
			return true
		}
	}
	if m := d.move; m != nil {
		if mc, in := s.Calls[m.call]; in {
			ui.Column(c.Key("move-block")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
				d.callSummary(c, env, loc, f, mc, false)
				d.moveView(c, env, loc, f, width)
			})
			return true
		}
	}
	if cs, ok := d.svc.Consultation().Get(); ok {
		if _, in := s.Calls[cs.Source]; in {
			d.consultPanel(c, env, loc, f, cs, width)
			return true
		}
	}
	call, ok := d.cardCall(f)
	if !ok {
		return false
	}
	// with the keypad open the card gives way to a summary line, so that the keys and the controls fit above the fold
	if k, ok := d.keypad.Get(); ok && k == call.ID {
		d.keypadScreen(c, env, loc, f, call, width)
		return true
	}
	if _, ok := d.pinned(f); ok {
		d.compactSurface(c, env, loc, f, call, width)
	} else {
		d.callCard(c, env, loc, f, call, width)
	}
	return true
}

// cardProps are the props and the actions of the card of a call.
func (d *Dest) cardProps(loc i18n.Localizer, f shell.Frame, call domain.CallInfo) vm.Card {
	s := f.Snap.State
	mute, hold, keypad, transfer := d.svc.Hints()
	card := vm.CardProps(vm.CardInput{
		Loc: loc, State: s, Call: call, Now: f.Now, AccountTitle: intents.AccountTitleIn(s, call),
		KeypadOpen: d.keypad == domain.Some(call.ID), ConsultBlocksTransfer: d.svc.Consultation().IsSome(),
		Hints: vm.Hints{Mute: mute, Hold: hold, Keypad: keypad, Transfer: transfer},
		Move:  vm.MoveActionOf(loc, d.svc.MoveAvailability(call.ID), s),
	})
	return card
}

func (d *Dest) callCard(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, call domain.CallInfo, width float32) {
	card := d.cardProps(loc, f, call)
	p := card.Props
	p.HangUpProbe = hangUpProbe(call.ID)
	for i, action := range card.Actions {
		if action == present.CardTransfer {
			p.Actions[i].Handle = d.transferOpener(call.ID, anchorCard)
		}
		if action == present.CardMoveToDevice {
			p.Actions[i].Handle = d.moveOpener(call.ID, anchorCard)
		}
	}
	p.Key, p.Width, p.CallID, p.Rearm, p.Latch = call.ID, width, call.ID, d.svc.Rearm(call.ID), d.svc.Latch()
	reach := tokens.VoiceReachCard
	if !f.Compact() {
		p.CompactVertical = d.detailCompact(f)
		if p.CompactVertical {
			reach = tokens.VoiceReachCompact
		}
		if pinCall, pinned := d.detailPinned(f); pinned && pinCall.ID == call.ID {
			p.NoHangUp = true
		}
	}
	p.Voice = d.voiceViz(f, call, reach)
	if !call.IsEnded() {
		// the copy affordance sits at the end of the address line
		p.CopyLabel, p.CopiedLabel = loc.Tr(i18n.CopyNumberOf, i18n.A("name", card.Presentation.RemoteName)), loc.T(i18n.NumberCopied)
	}
	if call.IsRecording() && call.RecordingPath != "" {
		p.RecordingTooltip = uistr.T(loc, uistr.SavingWavTo, i18n.A("path", displayRecordingPath(call.RecordingPath)))
	}
	sp := vm.Space(env)
	col := ui.Column(c.Key("card")).AlignItems(ui.Stretch).Gap(sp.GapSmall)
	if h := col.Bounds().H; h > 0 {
		if f.Compact() {
			d.need = cardNeed{call: call.ID, width: width, sig: needSig(f, call), h: h}
		} else {
			fullH := h
			if p.NoHangUp {
				actGap := tokens.CallActionGap
				if env.Compact {
					actGap = tokens.CompactCallActionGap
				}
				fullH += tokens.ControlHeightLg + actGap
			}
			d.detailNeed = cardNeed{call: call.ID, width: width, sig: needSig(f, call), h: fullH}
		}
	}
	col.Children(func() {
		if f.Snap.Unverified[call.ID] {
			kit.Alert(c, kit.AlertProps{Key: "unverified", Variant: kit.AlertWarning, Icon: kit.IconTriangleAlert,
				Title: uistr.T(loc, uistr.UnverifiedTitle), Description: uistr.T(loc, uistr.UnverifiedDetail)})
		}
		res := kit.CallCard(c, p)
		switch {
		case res.ActionPressed && res.Action >= 0 && res.Action < len(card.Actions):
			d.act(f, loc, call, card.Actions[res.Action], p.Actions[res.Action].Handle)
		case res.HangUp:
			d.hangUp(call.ID)
		case res.Dismiss:
			d.svc.DismissCall(call.ID)
		case res.DismissNotice:
			d.svc.DismissTransferMessage(call.ID)
		}
		if res.Copy {
			c.WriteClipboard(copyText(call.RemoteURI))
		}
		if call.IsRecording() && call.RecordingPath != "" {
			kit.Text(c, uistr.T(loc, uistr.SavingWavTo, i18n.A("path", displayRecordingPath(call.RecordingPath))), tokens.CallerNumber).
				TextColor(env.P.TextSecondary).TextAlign(ui.Center).TruncateMiddle().SingleLine().AlignSelf(ui.Stretch).MinWidth(0)
		}
	})
}

func displayRecordingPath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(p, home) {
		return "~" + p[len(home):]
	}
	return p
}

// copyText is the address to copy: the display form without the name, at most present.CopyLimit characters.
func copyText(uri string) string {
	return present.Sanitize(present.RemotePartyAddress(uri), present.CopyLimit)
}

func (d *Dest) toggleKeypad(id domain.CallID) {
	if d.keypad == domain.Some(id) {
		d.keypad, d.sent = domain.None[domain.CallID](), ""
		return
	}
	d.keypad, d.sent = domain.Some(id), ""
}

// keypadScreen is the call surface while the in-call keypad is open: the call's summary with its Hang up (and Mute and Hold) at the
// top, so the call can be ended however short the window is, then the keypad and the button that closes it.
func (d *Dest) keypadScreen(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, call domain.CallInfo, width float32) {
	name := present.Sanitize(present.RemotePartyName(loc, call.RemoteURI), present.RemoteNameLimit)
	sp := vm.Space(env)
	ui.Column(c.Key("keypad-screen")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
		d.callSummary(c, env, loc, f, call, true)
		d.keypadView(c, env, loc, f, call, width)
		on := true
		if kit.Button(c, kit.ButtonProps{Key: "hide-keypad", Label: loc.T(i18n.Keypad), AccessLabel: uistr.T(loc, uistr.DTMFHeading, i18n.A("name", name)),
			Icon: kit.IconGrid3x3, Variant: kit.VariantOutline, Size: kit.SizeSm, Pressed: &on}).AlignSelf(ui.End).Clicked() {
			d.toggleKeypad(call.ID)
		}
	})
}

// keypadView is the in-call keypad: its keys are tones for this call (UI-108..110).
func (d *Dest) keypadView(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, call domain.CallInfo, width float32) {
	name := present.Sanitize(present.RemotePartyName(loc, call.RemoteURI), present.RemoteNameLimit)
	if d.flashKey != "" {
		d.flash.Trigger(c.Now(), d.flashKey)
		d.flashKey = ""
	}
	kit.Card(c, kit.CardProps{Key: "keypad-card", Variant: kit.CardSettings, Label: uistr.T(loc, uistr.DTMFHeading, i18n.A("name", name))}, func() {
		kit.Text(c, uistr.T(loc, uistr.DTMFHeading, i18n.A("name", name)), tokens.CardTitle)
		kit.Text(c, loc.T(i18n.CallKeypadHint), tokens.FieldHelp).TextColor(env.P.TextSecondary)
		if d.sent != "" {
			kit.Text(c, loc.Tr(i18n.KeysSentAsTonesList, i18n.A("tones", d.sent)), tokens.FieldHelp).TextColor(env.P.TextSecondary)
		}
		keys := make([]kit.KeyDef, 0, len(present.Keys))
		for _, k := range present.Keys {
			keys = append(keys, kit.KeyDef{Value: string(k.Digit), Digit: string(k.Digit), Letters: k.Letters, AccessLabel: present.AccessibilityLabel(loc, k.Digit, k.Letters)})
		}
		ui.Row(c.Key("keys")).AlignSelf(ui.Center).Children(func() {
			var availH float32
			if f.Height > 0 {
				availH = max(0, f.Height-190)
			}
			r := kit.Keypad(c, kit.KeypadProps{Key: "incall-keypad", Keys: keys, Size: kit.KeySizeForSpace(f.Layout.Width, width-42, availH), Flash: &d.flash, AccessLabel: loc.T(i18n.DialPad)})
			if r.Pressed {
				for _, ch := range r.Value {
					d.tone(call.ID, ch)
				}
			}
		})
	})
}

// consultPanel is the supervised transfer in progress: the original call is on hold, the consultation call is the one the user is
// talking to; Complete transfer, Return to the original, and the consultation call's own controls.
func (d *Dest) consultPanel(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, cs intents.Consultation, width float32) {
	s := f.Snap.State
	nameOf := func(id domain.CallID, fallback string) string {
		if call, ok := s.Calls[id]; ok {
			return present.Sanitize(present.RemotePartyName(loc, call.RemoteURI), present.RemoteNameLimit)
		}
		return present.Sanitize(fallback, present.RemoteNameLimit)
	}
	other := nameOf(cs.Call, cs.Destination)
	source := nameOf(cs.Source, "")
	var status kit.CallStatus
	var hint string
	switch cs.Phase {
	case intents.ConsultCalling:
		status = kit.CallStatus{Tone: kit.ToneRinging, Glyph: kit.GlyphSpinner, Text: loc.T(i18n.CallCalling)}
		hint = loc.T(i18n.ConsultationCalling)
	case intents.ConsultReady:
		status = kit.CallStatus{Tone: kit.ToneLive, Icon: kit.IconCircleCheck, Text: uistr.T(loc, uistr.ChipReady)}
		hint = loc.T(i18n.ConsultationReady)
	case intents.ConsultCompleting:
		status = kit.CallStatus{Tone: kit.ToneRinging, Glyph: kit.GlyphSpinner, Text: loc.T(i18n.Transferring)}
		hint = loc.T(i18n.WaitForTransferOutcome)
	default:
		status = kit.CallStatus{Tone: kit.ToneDanger, Icon: kit.IconCircleAlert, Text: loc.T(i18n.Failed)}
		hint = loc.T(i18n.ConsultationFailed)
	}
	status.Detail = hint
	var dur, durLabel string
	call, live := s.Calls[cs.Call]
	if live {
		dur, durLabel = vm.DurationOf(loc, call, f.Now, call.State == domain.CallActive || call.State == domain.CallConnecting)
	}
	p := kit.ConsultPanelProps{
		Key: "consult", Title: uistr.T(loc, uistr.ConsultTitle, i18n.A("name", other)), Subtitle: uistr.T(loc, uistr.ConsultSubtitle, i18n.A("name", source)),
		Duration: dur, DurationLabel: durLabel, Status: status,
		CompleteLabel: loc.T(i18n.CompleteTransfer), ReturnLabel: uistr.T(loc, uistr.ConsultReturnTo, i18n.A("name", source)),
		CompleteDisabled: cs.Phase != intents.ConsultReady, ReturnDisabled: cs.Phase == intents.ConsultCompleting,
		CallID: cs.Call, Rearm: d.svc.Rearm(cs.Call), Width: width, Latch: d.svc.Latch(),
	}
	if live && !call.IsEnded() {
		p.Controls = func() { d.consultControls(c, loc, call, other) }
	}
	sp := vm.Space(env)
	ui.Column(c.Key("consult-block")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
		res := kit.ConsultPanel(c, p)
		kit.Text(c, hint, tokens.FieldHelp).TextColor(env.P.TextSecondary)
		switch {
		case res.Complete:
			d.svc.SupervisedComplete(cs.Source)
		case res.Return:
			d.svc.SupervisedCancel(cs.Source)
		}
	})
}

// consultControls are the Mute, Hold and Hang up buttons of the consultation call.
func (d *Dest) consultControls(c *ui.Context, loc i18n.Localizer, call domain.CallInfo, name string) {
	pres := present.MakeCallCardPresentation(loc, call, domain.None[string]())
	hold := kit.ActionProps{Label: loc.T(i18n.Hold), AccessLabel: loc.Tr(i18n.HoldCallWith, i18n.A("name", name)), Icon: kit.IconPause, On: pres.HoldIsResume, OnTone: kit.ToneHeld}
	if pres.HoldIsResume {
		hold.Label, hold.AccessLabel, hold.Icon = loc.T(i18n.Resume), loc.T(i18n.ResumeCall), kit.IconPlay
	}
	mute := kit.ActionProps{Label: loc.T(i18n.Mute), AccessLabel: loc.T(i18n.Mute), Icon: kit.IconMic, Toggle: true, On: pres.Muted}
	if pres.Muted {
		mute.Icon = kit.IconMicOff
	}
	r := kit.CallControlRow(c, kit.CallControlRowProps{
		HangUpProbe: hangUpProbe(call.ID),
		Key:         "consult-controls", Mute: mute, Hold: hold,
		HangUp: kit.ActionProps{Label: loc.T(i18n.HangUp), AccessLabel: loc.Tr(i18n.HangUpCallWith, i18n.A("name", name)), Icon: kit.IconPhoneOff},
		CallID: call.ID, Rearm: d.svc.Rearm(call.ID), Latch: d.svc.Latch(),
	})
	switch {
	case r.HangUp:
		d.hangUp(call.ID)
	case r.Mute:
		d.svc.ToggleMute(call.ID)
	case r.Hold:
		d.svc.ToggleHold(call.ID)
	}
}
