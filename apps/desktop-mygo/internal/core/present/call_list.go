package present

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/state"
)

// Per-row actions of the multi-call list. Only operations the core supports exist: blind transfer yes; attended
// transfer, transfer to another call and conference/merge do not exist. Ported from `CallListPresentation.swift`
// through Rust `presentation/call_list.rs`.

// CallRowAction is an action of a call row.
type CallRowAction int

// CallRowAction values.
const (
	RowAnswer CallRowAction = iota
	RowDecline
	RowSwitchTo
	RowHold
	RowTransfer
	RowHangUp
	RowDismiss
)

// CallRowPresentation is one row of the multi-call list.
type CallRowPresentation struct {
	ID domain.CallID
	// RemoteName is sanitised, like CallCardPresentation.RemoteName.
	RemoteName    string
	State         StatePresentation
	ShowsDuration bool
	// Actions are in display order, left to right; hang up / decline last.
	Actions []CallRowAction
	// Prominent is the action to emphasise, if any.
	Prominent domain.Option[CallRowAction]
	// OnSpeaker: this call is connected to the speaker and microphone.
	OnSpeaker bool
	Transfer  domain.Option[TransferPresentation]
	// TransferEnabled: the Transfer action is present and no transfer of this call is in flight.
	TransferEnabled bool
	// Recording: local WAV call recording is currently active for this call.
	Recording bool
}

func containsRowAction(a []CallRowAction, x CallRowAction) bool {
	for _, v := range a {
		if v == x {
			return true
		}
	}
	return false
}

// Rows lists all calls in creation order, at most engine.MaxCalls live ones plus ended ones awaiting dismissal.
func Rows(loc i18n.Localizer, s *state.AppState) []CallRowPresentation {
	nothingOnSpeaker := !s.HasCallOnSpeaker()
	list := s.CallList()
	out := make([]CallRowPresentation, 0, len(list))
	for _, c := range list {
		actions := ActionsFor(c, s.AudioFocus)
		// With nothing on the speaker (the focused call ended or was put on hold) the user must choose: Switch leads.
		prominent := domain.None[CallRowAction]()
		if c.State == domain.CallIncoming {
			prominent = domain.Some(RowAnswer)
		} else if containsRowAction(actions, RowSwitchTo) && nothingOnSpeaker {
			prominent = domain.Some(RowSwitchTo)
		}
		out = append(out, CallRowPresentation{
			ID:              c.ID,
			RemoteName:      Sanitize(RemotePartyName(loc, c.RemoteURI), RemoteNameLimit),
			State:           StateFor(loc, c, s.AudioFocus),
			ShowsDuration:   rowShowsDuration(c),
			Actions:         actions,
			Prominent:       prominent,
			OnSpeaker:       s.IsOnSpeaker(c),
			Transfer:        MakeTransferPresentation(loc, c.Transfer),
			TransferEnabled: containsRowAction(actions, RowTransfer) && CanStartTransfer(c.Transfer),
			Recording:       c.IsRecording(),
		})
	}
	return out
}

// RowsBelowIncomingBanner lists the calls below the shell's incoming banner. The banner already exposes Answer /
// Decline for its call, so that call has no second row. Further incoming calls remain actionable here until they
// become the banner's call.
func RowsBelowIncomingBanner(loc i18n.Localizer, s *state.AppState) []CallRowPresentation {
	banner := incomingBannerCall(s)
	out := []CallRowPresentation{}
	for _, row := range Rows(loc, s) {
		if banner != domain.Some(row.ID) {
			out = append(out, row)
		}
	}
	return out
}

// ActionsFor are the row actions per call, given which call holds the audio focus.
//
//   - incoming (call waiting): Answer, Decline. Answering holds the others (core policy), nothing is held beforehand.
//   - active, media ACTIVE and focused: Hold, Transfer, Hang up.
//   - active, media ACTIVE, not focused (automatic hold refused): Switch, Hold, Transfer, Hang up.
//   - local hold: Switch, Transfer, Hang up. Held by the remote: Switch unless it is the focused call.
//   - Transfer (blind, REFER) is offered on every ACTIVE call, focused or held; the core refuses other states.
//   - dialling, ringing, connecting: Hang up. Ended: Dismiss.
func ActionsFor(c domain.CallInfo, audioFocus domain.Option[domain.CallID]) []CallRowAction {
	focused := audioFocus == domain.Some(c.ID)
	switch c.State {
	case domain.CallIncoming:
		return []CallRowAction{RowAnswer, RowDecline}
	case domain.CallEnded:
		return []CallRowAction{RowDismiss}
	case domain.CallDialing, domain.CallRinging, domain.CallConnecting:
		return []CallRowAction{RowHangUp}
	case domain.CallActive:
		switch c.Media {
		case domain.MediaActive:
			if focused {
				return []CallRowAction{RowHold, RowTransfer, RowHangUp}
			}
			return []CallRowAction{RowSwitchTo, RowHold, RowTransfer, RowHangUp}
		case domain.MediaLocalHold:
			return []CallRowAction{RowSwitchTo, RowTransfer, RowHangUp}
		case domain.MediaRemoteHold:
			if focused {
				return []CallRowAction{RowTransfer, RowHangUp}
			}
			return []CallRowAction{RowSwitchTo, RowTransfer, RowHangUp}
		default:
			return []CallRowAction{RowTransfer, RowHangUp}
		}
	}
	// Idle and Unknown(_)
	return []CallRowAction{}
}

// StateFor is the badge. An ACTIVE call that is not the focused one says so, because its party hears silence.
func StateFor(loc i18n.Localizer, c domain.CallInfo, audioFocus domain.Option[domain.CallID]) StatePresentation {
	if c.State == domain.CallActive && c.Media == domain.MediaActive && audioFocus != domain.Some(c.ID) && !c.IsLocallyHeld() {
		return NewStatePresentation(
			colorStateWarn(),
			StaticIcon(IconSpeakerOff),
			loc.T(i18n.CallActiveNotOnSpeaker),
			domain.Some(loc.T(i18n.CallActiveNotOnSpeakerDetail)),
		)
	}
	return CallPresentation(loc, PresentationInput(c))
}

func rowShowsDuration(c domain.CallInfo) bool {
	switch c.State {
	case domain.CallConnecting, domain.CallActive:
		return true
	case domain.CallEnded:
		return c.WasConnected()
	}
	return false
}

// NothingOnSpeakerHint is the hint above the list when connected calls exist but none is on the speaker.
func NothingOnSpeakerHint(loc i18n.Localizer, s *state.AppState) domain.Option[string] {
	connected := 0
	for _, c := range s.LiveCalls() {
		if c.State == domain.CallActive {
			connected++
		}
	}
	if connected == 0 || s.HasCallOnSpeaker() {
		return domain.None[string]()
	}
	if connected == 1 {
		return domain.Some(loc.T(i18n.CallNotOnSpeakerHint))
	}
	return domain.Some(loc.T(i18n.NoCallOnSpeakerHint))
}

// ExpandedCallID is the call shown as the expanded card: the focused call unless the user put it on hold, or the only
// call while it is not connected yet or already over. Held calls and unfocused ACTIVE calls are always rows, so
// "Switch to this call" is visible; absent when the user must choose.
func ExpandedCallID(s *state.AppState) domain.Option[domain.CallID] {
	if c, ok := s.AudioFocusCall().Get(); ok {
		if c.State != domain.CallIncoming && c.Media != domain.MediaLocalHold {
			return domain.Some(c.ID)
		}
	}
	var candidates []domain.CallInfo
	for _, c := range s.CallList() {
		if c.State != domain.CallIncoming {
			candidates = append(candidates, c)
		}
	}
	if len(candidates) != 1 {
		return domain.None[domain.CallID]()
	}
	c := candidates[0]
	if c.State == domain.CallActive && (c.Media == domain.MediaLocalHold || c.Media == domain.MediaActive) {
		return domain.None[domain.CallID]()
	}
	return domain.Some(c.ID)
}
