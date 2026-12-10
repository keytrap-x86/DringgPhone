package present

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
)

// The expanded call card: the call-state table of spec section 8 as a pure mapping. Ported from
// `CallCardPresentation.swift` through Rust `presentation/call_card.rs`.

// CardAction is an action button of the expanded call card.
type CardAction int

// CardAction values.
const (
	CardAnswer CardAction = iota
	CardDecline
	CardMute
	CardHold
	CardTransfer
	CardKeypad
	CardHangUp
	CardDismiss
	// CardMoveToDevice is "Move to device" (the call handoff). The presentation never lists it: the screens add it when the
	// handoff is available for the call (ui/vm.MoveActionOf).
	CardMoveToDevice
	// CardRecord toggles local WAV call recording. Added by ui/vm for active calls.
	CardRecord
)

// Security is the encryption indicator of a card.
type Security int

// Security values.
const (
	SecurityHidden Security = iota
	SecurityEncrypted
	SecurityNotEncrypted
)

// CallCardPresentation is the expanded call card.
type CallCardPresentation struct {
	// RemoteName is sanitised (control/bidi characters removed, at most RemoteNameLimit characters).
	RemoteName    string
	RemoteURI     string
	AccountTitle  domain.Option[string]
	State         StatePresentation
	ShowsDuration bool
	Codec         domain.Option[string]
	Security      Security
	// Actions are in display order.
	Actions []CardAction
	// HoldIsResume: the hold button reads "Resume".
	HoldIsResume bool
	Muted        bool
	// Transfer is the progress of a blind transfer (absent when none was started or its message was dismissed).
	Transfer domain.Option[TransferPresentation]
	// TransferEnabled: Transfer is offered and no transfer of this call is in flight.
	TransferEnabled bool
	// AutoDismissAfterSecs: absent = stays until dismissed (failures, missed calls and unread transfer messages are
	// never hidden by a timer).
	AutoDismissAfterSecs domain.Option[float64]
	Recording            domain.RecordingState
	RecordingPath        string
	RecordingError       string
}

// RemoteNameLimit is the longest remote name a call card or row shows.
const RemoteNameLimit = 120

// EndedCollapseSeconds is the delay after which an ordinarily ended card collapses.
const EndedCollapseSeconds = 3.0

func containsCardAction(a []CardAction, x CardAction) bool {
	for _, v := range a {
		if v == x {
			return true
		}
	}
	return false
}

// MakeCallCardPresentation builds the card of a call; accountTitle is the title of the call's account, if known.
func MakeCallCardPresentation(loc i18n.Localizer, c domain.CallInfo, accountTitle domain.Option[string]) CallCardPresentation {
	st := CallPresentation(loc, PresentationInput(c))
	duration := false
	showCodec := false
	security := SecurityHidden
	autoDismiss := domain.None[float64]()
	var actions []CardAction
	switch c.State {
	case domain.CallDialing:
		actions = []CardAction{CardHangUp}
	case domain.CallRinging:
		showCodec = true // early media only; the codec is empty otherwise
		actions = []CardAction{CardHangUp}
	case domain.CallIncoming:
		actions = []CardAction{CardAnswer, CardDecline}
	case domain.CallConnecting:
		duration = true
		actions = []CardAction{CardHangUp}
	case domain.CallActive:
		duration = true
		showCodec = true
		// Before the first media event the core has not said anything about encryption: show nothing.
		if c.Media != domain.MediaInactive {
			if c.SrtpActive {
				security = SecurityEncrypted
			} else {
				security = SecurityNotEncrypted
			}
		}
		switch c.Media {
		case domain.MediaLocalHold, domain.MediaRemoteHold, domain.MediaError:
			actions = []CardAction{CardHold, CardTransfer, CardHangUp}
		default:
			actions = []CardAction{CardMute, CardHold, CardTransfer, CardKeypad, CardHangUp}
		}
	case domain.CallEnded:
		duration = c.WasConnected()
		missed := !c.WasConnected() && c.Direction == domain.DirectionIncoming
		failed := c.SipStatus >= 400 && c.SipStatus != 486 && c.SipStatus != 600 && c.SipStatus != 603 && c.SipStatus != 487 && !missed
		transferNote := false
		if t, ok := MakeTransferPresentation(loc, c.Transfer).Get(); ok {
			transferNote = t.Kind == TransferKindOutcomeUnknown || t.Kind == TransferKindFailed
		}
		if !(failed || missed || transferNote) {
			autoDismiss = domain.Some(EndedCollapseSeconds)
		}
		actions = []CardAction{CardDismiss}
	default:
		// Idle and Unknown(_)
		actions = []CardAction{}
	}
	codec := domain.None[string]()
	if showCodec && c.Codec != "" {
		codec = domain.Some(c.Codec)
	}
	transferEnabled := containsCardAction(actions, CardTransfer) && CanStartTransfer(c.Transfer)
	return CallCardPresentation{
		RemoteName:           Sanitize(RemotePartyName(loc, c.RemoteURI), RemoteNameLimit),
		RemoteURI:            c.RemoteURI,
		AccountTitle:         accountTitle,
		State:                st,
		ShowsDuration:        duration,
		Codec:                codec,
		Security:             security,
		Actions:              actions,
		HoldIsResume:         c.IsLocallyHeld(),
		Muted:                c.MuteRequested,
		Transfer:             MakeTransferPresentation(loc, c.Transfer),
		TransferEnabled:      transferEnabled,
		AutoDismissAfterSecs: autoDismiss,
		Recording:            c.Recording,
		RecordingPath:        c.RecordingPath,
		RecordingError:       c.RecordingError,
	}
}

// SecurityText is the text of the encryption indicator, absent when hidden.
func (p CallCardPresentation) SecurityText(loc i18n.Localizer) domain.Option[string] {
	switch p.Security {
	case SecurityEncrypted:
		return domain.Some(loc.T(i18n.EncryptedSrtp))
	case SecurityNotEncrypted:
		return domain.Some(loc.T(i18n.NotEncrypted))
	}
	return domain.None[string]()
}
