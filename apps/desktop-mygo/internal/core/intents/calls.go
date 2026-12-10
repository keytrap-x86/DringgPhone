package intents

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
)

// PlaceCallOn places a call on account and returns the core's error for inline display (no banner). Events for the
// new call may have been folded already (the reducer creates the entry from them). Blocks on the engine.
func (s *Store) PlaceCallOn(account domain.AccountID, destination string) (domain.CallID, error) {
	var id domain.CallID
	err := s.performResult(i18n.ActionPlaceCall, func(e engine.EngineClient) (err error) {
		id, err = e.MakeCall(account, destination)
		return err
	})
	return id, err
}

// PlaceCall places a call with the dial rules: engine running, an account, a registered account, fewer than 4 live
// calls and a non-empty destination (the reason is the error, inline). The account is selected when it is dialable,
// else the first registered one. The destination is trimmed; the core validates the rest. Blocks on the engine.
func (s *Store) PlaceCall(destination string, selected domain.Option[domain.UUID]) (domain.CallID, error) {
	return s.placeCall(destination, selected, true)
}

// PlaceCallStrictProfile applies the same dial rules but never falls back from
// profile to another account. The registration check and account resolution use
// ONE state snapshot, so a removed/unregistered test profile cannot select a
// different registered account between a caller's check and the engine call.
func (s *Store) PlaceCallStrictProfile(destination string, profile domain.UUID) (domain.CallID, error) {
	return s.placeCall(destination, domain.Some(profile), false)
}

func (s *Store) placeCall(destination string, selected domain.Option[domain.UUID], fallback bool) (domain.CallID, error) {
	st := s.State()
	dialable := st.DialableProfiles()
	if reason, ok := s.cfg.Rules.CallDisabledReason(s.cfg.Loc, st.Engine, len(st.Profiles) > 0, len(dialable) > 0, destination, false, len(st.LiveCalls())).Get(); ok {
		return 0, failure(s.cfg.Loc, i18n.ActionPlaceCall, reason)
	}
	var account domain.Option[domain.AccountID]
	chosen := false
	for _, p := range dialable {
		if selected == domain.Some(p.ID()) {
			account, chosen = p.EngineID, true
			break
		}
	}
	if !chosen && fallback && len(dialable) > 0 {
		account = dialable[0].EngineID
	}
	acc, ok := account.Get()
	if !ok {
		return 0, failure(s.cfg.Loc, i18n.ActionPlaceCall, s.cfg.Loc.T(i18n.NoAccountRegistered))
	}
	return s.PlaceCallOn(acc, s.cfg.Rules.Destination(destination))
}

// Answer answers a ringing call. A second answer (button and notification, double click) while one is running is
// ignored; a call that is no longer ringing is not answered. Failures go to the banner. Blocks on the engine.
func (s *Store) Answer(id domain.CallID) error {
	s.answeringMu.Lock()
	if _, busy := s.answering[id]; busy {
		s.answeringMu.Unlock()
		return nil
	}
	s.answering[id] = struct{}{}
	s.answeringMu.Unlock()
	defer func() {
		s.answeringMu.Lock()
		delete(s.answering, id)
		s.answeringMu.Unlock()
	}()
	s.update(func(st *state.AppState) { st.MarkUserHandled(id) })
	stillRinging := true
	if c, ok := s.State().Calls[id]; ok {
		stillRinging = c.State == domain.CallIncoming
	}
	if stillRinging {
		return s.perform(i18n.ActionAnswer, func(e engine.EngineClient) error { return e.Answer(id) })
	}
	return nil
}

// HangUp hangs up, or declines a ringing call (declining is not "missed"). Failures go to the banner. Blocks on the
// engine.
func (s *Store) HangUp(id domain.CallID) error {
	s.update(func(st *state.AppState) { st.MarkUserHandled(id) })
	return s.perform(i18n.ActionHangUp, func(e engine.EngineClient) error { return e.HangUp(id) })
}

// ToggleHold holds a call that is not held, resumes one that is (switch); an unknown call is a no-op. Blocks on the
// engine.
func (s *Store) ToggleHold(id domain.CallID) error {
	c, ok := s.State().Calls[id]
	if !ok {
		return nil
	}
	if !c.IsLocallyHeld() {
		return s.Hold(id)
	}
	return s.SwitchTo(id)
}

// Hold puts an ACTIVE call on local hold. Nothing else is resumed (the core never does). The hold flag is set only
// when the engine accepted. Blocks on the engine.
func (s *Store) Hold(id domain.CallID) error {
	if err := s.perform(i18n.ActionHold, func(e engine.EngineClient) error { return e.SetHold(id, true) }); err != nil {
		return err
	}
	s.update(func(st *state.AppState) { st.SetHoldRequested(id, true) })
	return nil
}

// SwitchTo is "switch to this call": SetHold(false) resumes it and makes it the focused call; the core then puts the
// other ACTIVE calls on hold. The reducer follows the resulting media events; the focus is also moved here because
// resuming a call whose media is already ACTIVE (automatic hold refused) may not produce an event. Blocks on the
// engine.
func (s *Store) SwitchTo(id domain.CallID) error {
	if err := s.perform(i18n.ActionSwitchCall, func(e engine.EngineClient) error { return e.SetHold(id, false) }); err != nil {
		return err
	}
	s.update(func(st *state.AppState) {
		st.SetHoldRequested(id, false)
		st.SetAudioFocus(id)
	})
	return nil
}

// ToggleMute mutes or unmutes a call (unknown call: no-op); the flag changes only when the engine accepted. Blocks on
// the engine.
func (s *Store) ToggleMute(id domain.CallID) error {
	c, ok := s.State().Calls[id]
	if !ok {
		return nil
	}
	mute := !c.MuteRequested
	action := i18n.ActionUnmute
	if mute {
		action = i18n.ActionMute
	}
	if err := s.perform(action, func(e engine.EngineClient) error { return e.SetMute(id, mute) }); err != nil {
		return err
	}
	s.update(func(st *state.AppState) { st.SetMuteRequested(id, mute) })
	return nil
}

// StartRecording begins local WAV recording for a call to wavPath. Blocks on the engine.
func (s *Store) StartRecording(id domain.CallID, wavPath string) error {
	return s.perform(i18n.ActionMute, func(e engine.EngineClient) error {
		return engine.StartCallRecording(e, id, wavPath)
	})
}

// StopRecording stops local WAV recording for a call. Blocks on the engine.
func (s *Store) StopRecording(id domain.CallID) error {
	return s.perform(i18n.ActionMute, func(e engine.EngineClient) error {
		return engine.StopCallRecording(e, id)
	})
}

// SendDTMF sends keypad tones to the call that may receive them: the audio-focus call with ACTIVE media, never
// another call. Blocks on the engine.
func (s *Store) SendDTMF(digits string) error {
	target, ok := s.DTMFTarget().Get()
	if !ok {
		return failure(s.cfg.Loc, i18n.ActionSendTone, s.cfg.Loc.T(i18n.NoCallOnSpeaker))
	}
	return s.SendDTMFTo(target, digits)
}

// SendDTMFTo sends tones to an explicit call: 1 to 32 bytes of 0-9 * #, and the call must be the DTMF target.
// Failures go to the banner. Blocks on the engine.
func (s *Store) SendDTMFTo(call domain.CallID, digits string) error {
	valid := digits != "" && len(digits) <= 32
	if valid {
		for _, c := range digits {
			if !s.cfg.Rules.IsDTMFCharacter(c) {
				valid = false
				break
			}
		}
	}
	if !valid {
		return failure(s.cfg.Loc, i18n.ActionSendTone, s.cfg.Loc.T(i18n.OnlyDtmfCharacters))
	}
	if target := s.cfg.Rules.DTMFTarget(s.State().AudioFocusCall()); target != domain.Some(call) {
		return failure(s.cfg.Loc, i18n.ActionSendTone, s.cfg.Loc.T(i18n.NoCallOnSpeaker))
	}
	return s.perform(i18n.ActionSendTone, func(e engine.EngineClient) error { return e.SendDtmf(call, digits) })
}

// DTMFTarget is the only call keypad tones may go to.
func (s *Store) DTMFTarget() domain.Option[domain.CallID] {
	return s.cfg.Rules.DTMFTarget(s.State().AudioFocusCall())
}

// Transfer starts a blind transfer of call to destination (trimmed). The core validates the destination; its error is
// returned for inline display (no banner). Nothing is sent when the call is not active or a transfer is already in
// flight. Progress arrives as domain.CallTransferEvent and is folded into CallInfo.Transfer. Blocks on the engine.
func (s *Store) Transfer(call domain.CallID, destination string) error {
	c, ok := s.State().Calls[call]
	if !ok || c.State != domain.CallActive {
		return failure(s.cfg.Loc, i18n.ActionTransfer, s.cfg.Loc.T(i18n.CallNoLongerActive))
	}
	if !s.cfg.Rules.CanStartTransfer(c.Transfer) {
		return failure(s.cfg.Loc, i18n.ActionTransfer, s.cfg.Loc.T(i18n.TransferAlreadyInProgress))
	}
	dest := s.cfg.Rules.Destination(destination)
	return s.performResult(i18n.ActionTransfer, func(e engine.EngineClient) error { return e.Transfer(call, dest) })
}

// TransferAttended completes an attended transfer of call to the consultation call. Both calls must exist, be
// distinct, be Active, belong to the same account and have no transfer in flight. The source shows "Requested" at
// once (state before the engine call) and the previous progress is restored when the engine refuses. Errors are
// inline (no banner). Blocks on the engine.
func (s *Store) TransferAttended(call, consultation domain.CallID) error {
	st := s.State()
	source, ok1 := st.Calls[call]
	target, ok2 := st.Calls[consultation]
	notActive := func() error {
		return failure(s.cfg.Loc, i18n.ActionTransfer, s.cfg.Loc.T(i18n.CallNoLongerActive))
	}
	if !ok1 || !ok2 {
		return notActive()
	}
	if call == consultation || source.Account.IsNone() || source.Account != target.Account ||
		source.State != domain.CallActive || target.State != domain.CallActive {
		return notActive()
	}
	if !s.cfg.Rules.CanStartTransfer(source.Transfer) || !s.cfg.Rules.CanStartTransfer(target.Transfer) {
		return failure(s.cfg.Loc, i18n.ActionTransfer, s.cfg.Loc.T(i18n.TransferAlreadyInProgress))
	}
	previous := source.Transfer
	requested := domain.NewTransferProgress(domain.PhaseRequested)
	s.update(func(st *state.AppState) {
		if c, ok := st.Calls[call]; ok {
			c.Transfer = domain.Some(requested)
			st.Calls[call] = c
		}
	})
	err := s.performResult(i18n.ActionTransfer, func(e engine.EngineClient) error { return e.TransferAttended(call, consultation) })
	if err != nil {
		s.update(func(st *state.AppState) {
			if c, ok := st.Calls[call]; ok && c.Transfer == domain.Some(requested) {
				c.Transfer = previous
				st.Calls[call] = c
			}
		})
	}
	return err
}

// NotificationRoute is what the GUI must do after a notification action was routed.
type NotificationRoute int

// NotificationRoute values.
const (
	// RouteDone: nothing more to do (the intent ran).
	RouteDone NotificationRoute = iota
	// RouteShowCalls: bring the window forward and select the Calls view.
	RouteShowCalls
)

// HandleNotificationAction routes what the user did with a notification: Answer / Decline run the intents (their
// errors are not returned: failures are in the banner), a click on the body asks the GUI to show the Calls view.
// Blocks on the engine for Answer and Decline.
func (s *Store) HandleNotificationAction(action platform.NotificationAction) NotificationRoute {
	switch action.Kind {
	case platform.ActionAnswer:
		_ = s.Answer(action.Call)
		return RouteDone
	case platform.ActionDecline:
		_ = s.HangUp(action.Call)
		return RouteDone
	}
	return RouteShowCalls
}
