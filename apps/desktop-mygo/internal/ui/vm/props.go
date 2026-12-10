package vm

import (
	"slices"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/kit"
	uistr "dringgphone/desktop/internal/ui"
)

// Hints are the shortcut texts shown in the tooltips of the call actions ("Cmd+Shift+M"); the shell fills them per OS, a
// zero value shows none. Answer, Decline and Hang up never have one: a key must not reach a guarded call control (kit/doc.go
// rule 11).
type Hints struct {
	Mute, Hold, Keypad, Transfer string
}

// CardInput is everything CardProps needs about one call.
type CardInput struct {
	Loc          i18n.Localizer
	State        *state.AppState
	Call         domain.CallInfo
	Now          domain.Timestamp
	AccountTitle domain.Option[string]
	// KeypadOpen is the state of the in-call keypad panel of this call.
	KeypadOpen bool
	// ConsultBlocksTransfer: a supervised transfer exists, so another one cannot start (the reason says so).
	ConsultBlocksTransfer bool
	Hints                 Hints
	// Move is the "Move to device" action (MoveActionOf); the zero value hides it.
	Move MoveAction
}

// Card is a call card ready for kit.CallCard: Actions[i] is what the kit's Actions[i] does, in the same order.
type Card struct {
	Props        kit.CallCardProps
	Actions      []present.CardAction
	Presentation present.CallCardPresentation
}

// CardProps builds the card of a call. The order of the actions is the spec's (Mute, Hold, Keypad, Transfer; the presentation
// lists Transfer before Keypad), Hang up and Dismiss are the card's own buttons. CallID and Rearm are the caller's.
func CardProps(in CardInput) Card {
	loc, c := in.Loc, in.Call
	pres := present.MakeCallCardPresentation(loc, c, in.AccountTitle)
	onSpeaker := OnSpeaker(in.State, c)
	status := StatusOf(c, onSpeaker, present.StateFor(loc, c, in.State.AudioFocus))
	dur, durLabel := DurationOf(loc, c, in.Now, pres.ShowsDuration)
	name := pres.RemoteName
	p := kit.CallCardProps{
		Name:          name,
		Address:       AddressLine(c.RemoteURI, name),
		Caption:       Caption(loc, pres.AccountTitle, pres.Codec),
		AccessLabel:   CallTitle(loc, name, status.Text),
		Status:        status,
		Duration:      dur,
		DurationLabel: durLabel,
		Security:      SecurityOf(pres.Security),
		Held:          c.State == domain.CallActive && (c.IsLocallyHeld() || c.Media == domain.MediaRemoteHold),
		Ended:         c.State == domain.CallEnded,
		Notice:        NoticeOf(loc, pres.Transfer),
	}
	p.SecurityLabel = pres.SecurityText(loc).UnwrapOr("")
	if c.IsRecording() {
		p.RecordingLabel = uistr.T(loc, uistr.RecordingElapsed, i18n.A("duration", present.FormatDuration(c.RecordingDurationSecs(in.Now).UnwrapOr(0))))
	}
	card := Card{Presentation: pres}
	dtmf := present.DTMFTarget(in.State.AudioFocusCall()) == domain.Some(c.ID)
	for _, a := range ordered(pres.Actions) {
		var ap kit.ActionProps
		switch a {
		case present.CardMute:
			ap = kit.ActionProps{Label: loc.T(i18n.Mute), ShortLabel: uistr.T(loc, uistr.ActionMuteShort), Icon: kit.IconMic,
				Toggle: true, On: pres.Muted, Hint: in.Hints.Mute}
			if pres.Muted {
				ap.Icon = kit.IconMicOff
			}
		case present.CardHold:
			ap = kit.ActionProps{Label: loc.T(i18n.Hold), AccessLabel: loc.Tr(i18n.HoldCallWith, i18n.A("name", name)),
				ShortLabel: uistr.T(loc, uistr.ActionHoldShort), Icon: kit.IconPause, On: pres.HoldIsResume, OnTone: kit.ToneHeld, Hint: in.Hints.Hold}
			if pres.HoldIsResume {
				ap.Label, ap.AccessLabel, ap.Icon = loc.T(i18n.Resume), loc.T(i18n.ResumeCall), kit.IconPlay
				ap.ShortLabel = loc.T(i18n.Resume)
			}
		case present.CardKeypad:
			ap = kit.ActionProps{Label: loc.T(i18n.Keypad), AccessLabel: uistr.T(loc, uistr.DTMFHeading, i18n.A("name", name)),
				ShortLabel: uistr.T(loc, uistr.ActionKeypadShort), Icon: kit.IconGrid3x3, Toggle: true, On: in.KeypadOpen, Hint: in.Hints.Keypad}
			if !dtmf {
				ap.Disabled, ap.Reason = true, loc.T(i18n.NoCallOnSpeaker)
			}
		case present.CardTransfer:
			ap = kit.ActionProps{Label: loc.T(i18n.TransferEllipsis), AccessLabel: loc.Tr(i18n.TransferCallWith, i18n.A("name", name)),
				ShortLabel: uistr.T(loc, uistr.ActionTransferShort), Icon: kit.IconArrowRightLeft, Hint: in.Hints.Transfer}
			switch {
			case in.ConsultBlocksTransfer:
				ap.Disabled, ap.Reason = true, loc.T(i18n.FinishConsultationFirst)
			case !pres.TransferEnabled:
				ap.Disabled, ap.Reason = true, loc.T(i18n.TransferAlreadyInProgress)
			}
		default:
			continue
		}
		p.Actions = append(p.Actions, ap)
		card.Actions = append(card.Actions, a)
	}
	if c.State == domain.CallActive {
		ap := kit.ActionProps{
			Label:       uistr.T(loc, uistr.ActionRecord),
			AccessLabel: uistr.T(loc, uistr.RecordCallWith, i18n.A("name", name)),
			Icon:        kit.IconRecord,
		}
		if c.IsRecording() {
			ap = kit.ActionProps{
				Label:       uistr.T(loc, uistr.ActionStop),
				AccessLabel: uistr.T(loc, uistr.StopRecordingCallWith, i18n.A("name", name)),
				Icon:        kit.IconSquare,
				On:          true,
				OnTone:      kit.ToneDanger,
			}
		}
		p.Actions = append(p.Actions, ap)
		card.Actions = append(card.Actions, present.CardRecord)
	}
	if in.Move.Shown && c.State == domain.CallActive {
		// after Transfer: the two ways a call leaves this device sit together
		// the wide card has five actions in a row: "Move…" (as "Transfer…": both open a panel) fits where "Move to device" is cut; the
		// accessible name and the panel's title say the whole thing
		ap := kit.ActionProps{Label: loc.H(i18n.MoveToDeviceEllipsis), AccessLabel: loc.H(i18n.MoveToDeviceCallWith, i18n.A("name", name)),
			ShortLabel: loc.H(i18n.MoveToDeviceShort), Icon: kit.IconMonitorUp, Disabled: in.Move.Disabled, Reason: in.Move.Reason}
		p.Actions = append(p.Actions, ap)
		card.Actions = append(card.Actions, present.CardMoveToDevice)
	}
	for _, a := range pres.Actions {
		switch a {
		case present.CardHangUp:
			p.HangUp = kit.ActionProps{Label: loc.T(i18n.HangUp), AccessLabel: loc.Tr(i18n.HangUpCallWith, i18n.A("name", name)), ShortLabel: loc.T(i18n.HangUp), Icon: kit.IconPhoneOff}
		case present.CardDismiss:
			p.Dismiss = kit.ActionProps{Label: loc.T(i18n.Dismiss), AccessLabel: loc.T(i18n.Dismiss), ShortLabel: loc.T(i18n.Dismiss), Icon: kit.IconCircleCheck}
		}
	}
	card.Props = p
	return card
}

// ordered puts the in-call actions in the spec's order: Mute, Hold, Keypad, Transfer.
func ordered(in []present.CardAction) []present.CardAction {
	var out []present.CardAction
	for _, want := range []present.CardAction{present.CardMute, present.CardHold, present.CardKeypad, present.CardTransfer} {
		for _, a := range in {
			if a == want {
				out = append(out, a)
			}
		}
	}
	return out
}

// RowInput is everything RowProps needs about one call.
type RowInput struct {
	Loc   i18n.Localizer
	State *state.AppState
	Row   present.CallRowPresentation
	Now   domain.Timestamp
	// ConsultSource is the call that is held for a supervised transfer: its Switch, Hold and Transfer are disabled.
	ConsultSource domain.Option[domain.CallID]
	Selected      bool
}

// Row is a call row ready for kit.CallRow: Actions[i] is what the kit's Actions[i] does.
type Row struct {
	Props   kit.CallRowProps
	Actions []present.CallRowAction
}

// RowProps builds the row of a call. The inline buttons are the first two actions: the prominent one (Switch when nothing is on the
// speaker) first, then Hang up; a ringing call has Decline first and Answer second, as the incoming card does; Hold, Transfer and the rest go to the overflow menu.
func RowProps(in RowInput) Row {
	loc, r := in.Loc, in.Row
	c := in.State.Calls[r.ID]
	status := StatusOf(c, r.OnSpeaker, present.StateFor(loc, c, in.State.AudioFocus))
	dur, durLabel := DurationOf(loc, c, in.Now, r.ShowsDuration)
	name := r.RemoteName
	p := kit.CallRowProps{
		Name: name, AccessLabel: CallTitle(loc, name, status.Text), Status: status, Duration: dur, DurationLabel: durLabel,
		Selected: in.Selected, CallID: r.ID, OnSpeaker: r.OnSpeaker, OnSpeakerLabel: uistr.T(loc, uistr.CallsOnSpeaker),
		OverflowLabel: uistr.T(loc, uistr.CallsMoreActions), Notice: NoticeOf(loc, r.Transfer),
	}
	if r.Recording {
		p.RecordingLabel = uistr.T(loc, uistr.RecordingBadge)
	}
	row := Row{}
	ringing := slices.Contains(r.Actions, present.RowAnswer) && slices.Contains(r.Actions, present.RowDecline)
	for _, a := range rowOrder(r.Actions, r.Prominent) {
		// the kit draws the Prominent action first: a ringing row keeps Decline first, Answer second (its green says what it is)
		ra := kit.RowAction{Prominent: r.Prominent == domain.Some(a) && !ringing}
		switch a {
		case present.RowAnswer:
			ra.Label, ra.AccessLabel, ra.Icon, ra.Kind, ra.Control = loc.T(i18n.Answer), loc.Tr(i18n.AnswerCallFrom, i18n.A("name", name)), kit.IconPhone, kit.RowActionSuccess, kit.ControlAnswer
		case present.RowDecline:
			ra.Label, ra.AccessLabel, ra.Icon, ra.Kind, ra.Control = loc.T(i18n.Decline), loc.Tr(i18n.DeclineCallFrom, i18n.A("name", name)), kit.IconPhoneOff, kit.RowActionDanger, kit.ControlDecline
		case present.RowSwitchTo:
			ra.Label, ra.AccessLabel, ra.Icon = loc.T(i18n.Switch), loc.Tr(i18n.SwitchToCallWith, i18n.A("name", name)), kit.IconArrowRightLeft
		case present.RowHold:
			ra.Label, ra.AccessLabel, ra.Icon = loc.T(i18n.Hold), loc.Tr(i18n.HoldCallWith, i18n.A("name", name)), kit.IconPause
		case present.RowTransfer:
			ra.Label, ra.AccessLabel, ra.Icon = loc.T(i18n.TransferEllipsis), loc.Tr(i18n.TransferCallWith, i18n.A("name", name)), kit.IconArrowRightLeft
			if !r.TransferEnabled {
				ra.Disabled, ra.Reason = true, loc.T(i18n.TransferAlreadyInProgress)
			}
		case present.RowHangUp:
			ra.Label, ra.AccessLabel, ra.Icon, ra.Kind, ra.Control = loc.T(i18n.HangUp), loc.Tr(i18n.HangUpCallWith, i18n.A("name", name)), kit.IconPhoneOff, kit.RowActionDanger, kit.ControlHangUp
		case present.RowDismiss:
			ra.Label, ra.AccessLabel, ra.Icon = loc.T(i18n.Dismiss), loc.T(i18n.Dismiss), kit.IconCircleCheck
		}
		if src, ok := in.ConsultSource.Get(); ok && src == r.ID && (a == present.RowSwitchTo || a == present.RowHold || a == present.RowTransfer) {
			ra.Disabled, ra.Reason = true, loc.T(i18n.FinishConsultationFirst)
		}
		p.Actions = append(p.Actions, ra)
		row.Actions = append(row.Actions, a)
	}
	row.Props = p
	return row
}

// rowOrder is the order of the row's actions: the prominent one (else the first) leads, then the one that ends the call (Decline,
// Hang up, Dismiss) so that it stays an inline button whatever the others are, then the rest in the presentation's order.
func rowOrder(in []present.CallRowAction, prominent domain.Option[present.CallRowAction]) []present.CallRowAction {
	var out []present.CallRowAction
	used := map[present.CallRowAction]bool{}
	add := func(a present.CallRowAction) {
		if !used[a] {
			used[a] = true
			out = append(out, a)
		}
	}
	has := func(x present.CallRowAction) bool {
		for _, a := range in {
			if a == x {
				return true
			}
		}
		return false
	}
	ends := func(a present.CallRowAction) bool {
		return a == present.RowDecline || a == present.RowHangUp || a == present.RowDismiss
	}
	if has(present.RowAnswer) && has(present.RowDecline) {
		// a ringing call: Decline first (left, first in the tab order), Answer second, as the incoming card has them
		add(present.RowDecline)
		add(present.RowAnswer)
	} else if a, ok := prominent.Get(); ok && has(a) {
		add(a)
	} else if len(in) > 0 && !ends(in[0]) {
		add(in[0])
	}
	for _, e := range []present.CallRowAction{present.RowDecline, present.RowHangUp, present.RowDismiss} {
		if has(e) {
			add(e)
		}
	}
	for _, a := range in {
		add(a)
	}
	return out
}

// Bar is the docked call bar: its props and the call it shows.
type Bar struct {
	Props kit.CallBarProps
	Call  domain.CallID
}

// BarCall is the live call the docked bar shows: the one on the speaker, else the first connected one, else the first that is
// not over. Ringing incoming calls are the incoming card's, not the bar's. n is how many calls the bar stands for.
func BarCall(s *state.AppState) (c domain.CallInfo, n int, ok bool) {
	var live []domain.CallInfo
	for _, x := range s.LiveCalls() {
		if x.State != domain.CallIncoming {
			live = append(live, x)
		}
	}
	if len(live) == 0 {
		return domain.CallInfo{}, 0, false
	}
	if f, fok := s.AudioFocusCall().Get(); fok && f.State != domain.CallIncoming {
		return f, len(live), true
	}
	for _, x := range live {
		if x.State == domain.CallActive {
			return x, len(live), true
		}
	}
	return live[0], len(live), true
}

// BarProps builds the bar of a call. Width, CallID and Rearm are the caller's.
func BarProps(loc i18n.Localizer, s *state.AppState, c domain.CallInfo, n int, now domain.Timestamp, hints Hints) Bar {
	name := present.Sanitize(present.RemotePartyName(loc, c.RemoteURI), present.RemoteNameLimit)
	status := StatusOf(c, OnSpeaker(s, c), present.StateFor(loc, c, s.AudioFocus))
	dur, durLabel := DurationOf(loc, c, now, c.State == domain.CallActive || c.State == domain.CallConnecting)
	p := kit.CallBarProps{
		Name: name, AccessLabel: loc.Tr(i18n.CallWithState, i18n.A("name", name), i18n.A("state", status.Text)), Status: status,
		Duration: dur, DurationLabel: durLabel,
		MuteLabel: loc.T(i18n.Mute), MuteHint: hints.Mute, MuteOn: c.MuteRequested,
		HangUpLabel: loc.Tr(i18n.HangUpCallWith, i18n.A("name", name)),
		CallID:      c.ID,
	}
	if n > 1 {
		p.Count, p.CountLabel = n, loc.Tr(i18n.TabCallsCount, i18n.A("n", n))
	}
	return Bar{Props: p, Call: c.ID}
}

// IncomingProps builds an incoming call card for a call of the banner presentation. The variant, Width and TakeFocus are
// the caller's. attempt is the failure counter of the call: it goes to the card's Rearm, which clears the one-report latch only
// (the guard clock and the focus grab belong to the call, not to the attempt).
func IncomingProps(loc i18n.Localizer, b present.IncomingBannerPresentation, v kit.IncomingVariant, attempt uint64) kit.IncomingCallProps {
	p := kit.IncomingCallProps{
		Variant: v, CallID: b.Call, Rearm: attempt,
		Label: loc.T(i18n.IncomingCall), Name: b.Caller, Address: AddressLine(b.URI, b.Caller),
		AccessLabel: b.Announcement,
		AnswerLabel: loc.T(i18n.Answer), DeclineLabel: loc.T(i18n.Decline),
		AnswerAccess: loc.Tr(i18n.AnswerCallFrom, i18n.A("name", b.Caller)), DeclineAccess: loc.Tr(i18n.DeclineCallFrom, i18n.A("name", b.Caller)),
	}
	// The accessible name carries the whole address, whatever the card has to cut or wrap to draw it: the domain is the part that
	// tells a caller from a look-alike.
	if p.Address != "" {
		p.AccessLabel = b.Announcement + ", " + p.Address
	}
	if a, ok := b.Account.Get(); ok {
		p.Account = loc.Tr(i18n.ToAccount, i18n.A("account", a))
		p.AccessLabel += ", " + p.Account
	}
	return p
}

// OtherRinging is how many ringing calls there are besides the one the incoming card shows.
func OtherRinging(s *state.AppState, shown domain.CallID) int {
	n := 0
	for _, c := range s.LiveCalls() {
		if c.State == domain.CallIncoming && c.ID != shown {
			n++
		}
	}
	return n
}
