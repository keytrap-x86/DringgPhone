package present

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
)

// How a state is shown: colour + icon + text, never colour alone (spec 1.3, 5.2). Ported from
// `StatePresentation.swift` (call state table of spec section 8) through Rust `presentation/state_view.rs`.

// Icon is a semantic icon name; the GUI maps it to its icon set.
type Icon int

// Icon values.
const (
	IconPhone Icon = iota
	IconPhoneFilled
	IconPhoneDown
	IconPhoneDownFilled
	IconPhoneIncoming
	IconPhoneOutgoing
	IconPhoneForwarded
	IconCheckCircleFilled
	IconWarningFilled
	IconQuestionCircle
	IconWifiOff
	IconWifiWarning
	IconPause
	IconMicOff
	IconSpeakerOff
	IconLock
)

// StateIconKind is the kind of a [StateIcon].
type StateIconKind int

// StateIconKind values.
const (
	// StateIconStatic is a plain icon, never animated (the zero value).
	StateIconStatic StateIconKind = iota
	// StateIconSpinner is the rotating indicator; it carries no icon.
	StateIconSpinner
	// StateIconRinging names the icon that carries the ring pulse (static under reduced motion; CORE-654).
	StateIconRinging
)

// StateIcon is how a state's icon is drawn. Comparable. Build it with [StaticIcon], [SpinnerIcon] or [RingingIcon].
type StateIcon struct {
	Kind StateIconKind
	// Icon is only meaningful for Static and Ringing.
	Icon Icon
}

// StaticIcon is a plain icon.
func StaticIcon(i Icon) StateIcon { return StateIcon{Kind: StateIconStatic, Icon: i} }

// SpinnerIcon is the spinner.
func SpinnerIcon() StateIcon { return StateIcon{Kind: StateIconSpinner} }

// RingingIcon is the icon with the ring pulse.
func RingingIcon(i Icon) StateIcon { return StateIcon{Kind: StateIconRinging, Icon: i} }

// StatePresentation is colour + icon + text (+ user-facing detail + optional technical detail). Comparable.
type StatePresentation struct {
	Color ColorToken
	Icon  StateIcon
	Text  string
	// Detail is user-facing secondary/tooltip text (never raw SIP codes).
	Detail domain.Option[string]
	// TechnicalDetail holds sanitized raw SIP status and server reason for expandable "Technical details" or Diagnostics.
	TechnicalDetail domain.Option[string]
}

// NewStatePresentation builds a presentation.
func NewStatePresentation(c ColorToken, i StateIcon, text string, detail domain.Option[string]) StatePresentation {
	return StatePresentation{Color: c, Icon: i, Text: text, Detail: detail}
}

// NewStatePresentationWithTechnical builds a presentation with a sanitized technical detail.
func NewStatePresentationWithTechnical(c ColorToken, i StateIcon, text string, detail, techDetail domain.Option[string]) StatePresentation {
	return StatePresentation{Color: c, Icon: i, Text: text, Detail: detail, TechnicalDetail: techDetail}
}

// CallPresentationInput are the inputs for the call-state table of spec section 8.
type CallPresentationInput struct {
	State     domain.CallState
	Media     domain.MediaState
	Direction domain.CallDirection
	Muted     bool
	SipStatus int32
	Reason    string
	// WasConnected is true once the call reached ACTIVE (distinguishes "Missed call" from a normal end).
	WasConnected bool
	// Transferred: our blind transfer succeeded: the call ended because it was handed over.
	Transferred bool
}

// NewCallPresentationInput is an input with the defaults of Rust `CallPresentationInput::new`: media Inactive,
// direction Outgoing, not muted, no status, no reason, not connected, not transferred.
func NewCallPresentationInput(state domain.CallState) CallPresentationInput {
	return CallPresentationInput{
		State:     state,
		Media:     domain.MediaInactive,
		Direction: domain.DirectionOutgoing,
	}
}

// PresentationInput is Rust `CallInfo::presentation_input`: muted <- mute_requested, was_connected <- start_time is
// set, transferred <- the transfer succeeded. user_handled is not copied.
func PresentationInput(c domain.CallInfo) CallPresentationInput {
	transferred := false
	if t, ok := c.Transfer.Get(); ok {
		transferred = t.Phase == domain.PhaseSucceeded
	}
	return CallPresentationInput{
		State:        c.State,
		Media:        c.Media,
		Direction:    c.Direction,
		Muted:        c.MuteRequested,
		SipStatus:    c.SipStatus,
		Reason:       c.Reason,
		WasConnected: c.WasConnected(),
		Transferred:  transferred,
	}
}

func noDetail() domain.Option[string] { return domain.None[string]() }

// CallPresentation is the call state table of spec section 8.
func CallPresentation(loc i18n.Localizer, i CallPresentationInput) StatePresentation {
	sp := NewStatePresentation
	switch i.State {
	case domain.CallIdle:
		return sp(colorStateEnded(), StaticIcon(IconPhone), loc.T(i18n.CallIdle), noDetail())
	case domain.CallDialing:
		return sp(colorStateWarn(), SpinnerIcon(), loc.T(i18n.CallCalling), noDetail())
	case domain.CallRinging:
		return sp(colorStateWarn(), RingingIcon(IconPhoneFilled), loc.T(i18n.CallRinging), noDetail())
	case domain.CallIncoming:
		return sp(colorStateIncoming(), RingingIcon(IconPhoneIncoming), loc.T(i18n.IncomingCall), noDetail())
	case domain.CallConnecting:
		return sp(colorStateWarn(), SpinnerIcon(), loc.T(i18n.CallConnecting), noDetail())
	case domain.CallActive:
		switch {
		case i.Media == domain.MediaLocalHold:
			return sp(colorStateWarn(), StaticIcon(IconPause), loc.T(i18n.CallOnHold), noDetail())
		case i.Media == domain.MediaRemoteHold:
			return sp(colorStateWarn(), StaticIcon(IconPause), loc.T(i18n.CallHeldByRemote), noDetail())
		case i.Media == domain.MediaError:
			r := Sanitize(i.Reason, 120)
			d := noDetail()
			if r != "" {
				d = domain.Some(r)
			}
			return sp(colorStateError(), StaticIcon(IconWarningFilled), loc.T(i18n.CallNoAudio), d)
		case i.Muted:
			return sp(colorStateWarn(), StaticIcon(IconMicOff), loc.T(i18n.CallMuted), noDetail())
		default:
			return sp(colorStateOK(), StaticIcon(IconPhoneFilled), loc.T(i18n.CallConnected), noDetail())
		}
	case domain.CallEnded:
		if i.Transferred {
			return sp(colorStateEnded(), StaticIcon(IconPhoneForwarded), loc.T(i18n.CallTransferred), noDetail())
		}
		if !i.WasConnected && i.Direction == domain.DirectionIncoming {
			return sp(colorStateError(), StaticIcon(IconPhoneIncoming), loc.T(i18n.MissedCall), noDetail())
		}
		if IsConnectionLost(i.SipStatus, i.Reason) {
			return NewStatePresentationWithTechnical(colorStateError(), StaticIcon(IconWifiWarning), loc.T(i18n.CallEndedConnectionLost), noDetail(), sipTechnicalDetail(i.SipStatus, i.Reason, 80))
		}
		switch {
		case i.SipStatus == 486:
			return NewStatePresentationWithTechnical(colorStateEnded(), StaticIcon(IconPhoneDownFilled), loc.T(i18n.CallBusy), noDetail(), sipTechnicalDetail(i.SipStatus, i.Reason, 80))
		case i.SipStatus == 600 || i.SipStatus == 603:
			return NewStatePresentationWithTechnical(colorStateEnded(), StaticIcon(IconPhoneDownFilled), loc.T(i18n.CallDeclined), noDetail(), sipTechnicalDetail(i.SipStatus, i.Reason, 80))
		case i.SipStatus == 487:
			// request terminated: the caller cancelled, a normal end
			return NewStatePresentationWithTechnical(colorStateEnded(), StaticIcon(IconPhoneDownFilled), loc.T(i18n.CallEnded), noDetail(), sipTechnicalDetail(i.SipStatus, i.Reason, 80))
		case i.SipStatus >= 400:
			return NewStatePresentationWithTechnical(
				colorStateError(),
				StaticIcon(IconWarningFilled),
				sipErrorMessage(loc, i.SipStatus, true),
				noDetail(),
				sipTechnicalDetail(i.SipStatus, i.Reason, 80),
			)
		default:
			return sp(colorStateEnded(), StaticIcon(IconPhoneDownFilled), loc.T(i18n.CallEnded), noDetail())
		}
	}
	// Rust CallState::Unknown(_)
	return sp(colorStateEnded(), StaticIcon(IconQuestionCircle), loc.T(i18n.Unknown), noDetail())
}
