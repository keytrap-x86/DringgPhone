package state

import (
	"fmt"
	"slices"

	"dringgphone/desktop/internal/core/domain"
)

// Tolerances of the reducer (all tested):
//   - events for ids not yet known create the entry (events may precede AddAccount/MakeCall returning);
//   - duplicate events are idempotent;
//   - once a call is ENDED, further events for it are ignored;
//   - unknown enum values are stored as-is; an unknown direction or empty URI never overwrites a known value;
//   - DTMF and unknown event types do not change state;
//   - transfer events are folded per call (forward-only); when the call ends before a final transfer state the outcome
//     becomes OutcomeUnknown (never "failed");
//   - the audio focus is derived here (see AppState.AudioFocus); AudioDevicesChangedEvent bumps a revision;
//   - AudioStateEvent is folded into AppState.Audio.

// Reduce is the pure event reducer: it clones the state and returns the clone with the event applied when the event
// changed something, otherwise an unchanged clone. `state` is never modified. No clocks (`now` is injected), no
// engine, no I/O. Safe for concurrent use as long as `state` is not mutated concurrently.
//
// Contract:
//   - A nil `state` is treated as a new default state (NewAppState); the result is always a fresh, non-nil state.
//   - Events are values. A non-nil pointer to any of the ten variants (for example *domain.CallStateEvent) is handled
//     exactly as its value, so a pointer is never silently dropped. A nil pointer and a nil interface are ignored (the
//     result is an unchanged clone).
//   - Any other dynamic type panics ("pass domain events by value"): it is a programming error, not an event. A
//     core event this app does not know is carried by domain.UnknownEvent.
func Reduce(state *AppState, event domain.Event, now domain.Timestamp) *AppState {
	if state == nil {
		state = NewAppState()
	}
	s := state.Clone()
	if ev, ok := normalizeEvent(event); ok && apply(s, ev, now) {
		return s
	}
	return state.Clone()
}

// normalizeEvent turns a pointer to a variant into the variant and reports whether there is an event to apply (false
// for a nil interface or a nil pointer). Panics for a dynamic type that is not one of the ten variants.
func normalizeEvent(event domain.Event) (domain.Event, bool) {
	switch e := event.(type) {
	case nil:
		return nil, false
	case domain.PresenceEvent, domain.RegistrationEvent, domain.CallStateEvent, domain.CallMediaEvent, domain.DtmfEvent,
		domain.AudioDevicesChangedEvent, domain.CallTransferEvent, domain.HistoryChangedEvent, domain.AudioStateEvent,
		domain.CallRecordingEvent, domain.UnknownEvent:
		return e, true
	case *domain.PresenceEvent:
		if e != nil {
			return *e, true
		}
	case *domain.RegistrationEvent:
		if e != nil {
			return *e, true
		}
	case *domain.CallStateEvent:
		if e != nil {
			return *e, true
		}
	case *domain.CallMediaEvent:
		if e != nil {
			return *e, true
		}
	case *domain.DtmfEvent:
		if e != nil {
			return *e, true
		}
	case *domain.AudioDevicesChangedEvent:
		if e != nil {
			return *e, true
		}
	case *domain.CallTransferEvent:
		if e != nil {
			return *e, true
		}
	case *domain.HistoryChangedEvent:
		if e != nil {
			return *e, true
		}
	case *domain.AudioStateEvent:
		if e != nil {
			return *e, true
		}
	case *domain.CallRecordingEvent:
		if e != nil {
			return *e, true
		}
	case *domain.UnknownEvent:
		if e != nil {
			return *e, true
		}
	default:
		panic(fmt.Sprintf("state.Reduce: unsupported event type %T: pass domain events by value", event))
	}
	return nil, false // a nil pointer to a variant
}

// apply returns whether the event changed anything (a false result may leave s dirty: Reduce discards it).
func apply(s *AppState, event domain.Event, now domain.Timestamp) bool {
	s.ensure()
	switch e := event.(type) {
	case domain.RegistrationEvent:
		if _, removed := s.removedAccounts[e.Account]; removed {
			return false
		}
		a, ok := s.Accounts[e.Account]
		if !ok {
			a = NewAccountState(e.Account)
		}
		a.Registration = e.State
		a.LastSipStatus = e.SipStatus
		a.LastReason = e.Reason
		s.Accounts[e.Account] = a
		return true

	case domain.CallStateEvent:
		if c, ok := s.Calls[e.Call]; ok && c.IsEnded() {
			return false
		}
		c := callOrNew(s, e.Call)
		prior := c.State
		c.Account = domain.Some(e.Account)
		c.State = e.State
		if !e.Direction.IsUnknown() {
			c.Direction = e.Direction
		}
		if e.RemoteURI != "" {
			c.RemoteURI = e.RemoteURI
		}
		c.SipStatus = e.SipStatus
		c.Reason = e.Reason
		if e.State == domain.CallActive && c.StartTime.IsNone() {
			c.StartTime = domain.Some(now)
		}
		if e.State == domain.CallEnded {
			c.EndTime = domain.Some(now)
			if s.AudioFocus == domain.Some(e.Call) {
				s.AudioFocus = domain.None[domain.CallID]()
			}
			// The core reports no transfer event after ENDED. A transfer that was requested or accepted but never
			// reached a final state has an UNKNOWN outcome (RFC 3515): the transferee proceeds on its own.
			if t, ok := c.Transfer.Get(); ok && t.IsInProgress() {
				t.Phase = domain.PhaseOutcomeUnknown
				t.MessageDismissed = false
				c.Transfer = domain.Some(t)
			}
		}
		missed := e.State == domain.CallEnded &&
			prior == domain.CallIncoming &&
			c.Direction == domain.DirectionIncoming &&
			!c.UserHandled &&
			c.StartTime.IsNone() &&
			!slices.ContainsFunc(s.MissedCalls, func(m MissedCall) bool { return m.ID == e.Call })
		if missed {
			s.MissedCalls = append(s.MissedCalls, MissedCall{ID: e.Call, Account: c.Account, RemoteURI: c.RemoteURI, Time: now})
			if len(s.MissedCalls) > MissedCallLimit {
				excess := len(s.MissedCalls) - MissedCallLimit
				s.MissedCalls = slices.Delete(s.MissedCalls, 0, excess)
			}
		}
		s.Calls[e.Call] = c
		return true

	case domain.CallMediaEvent:
		if c, ok := s.Calls[e.Call]; ok && c.IsEnded() {
			return false
		}
		c := callOrNew(s, e.Call)
		prior := c.Media
		c.Media = e.State
		c.SrtpActive = e.SrtpActive
		if e.Codec != "" {
			c.Codec = e.Codec
		}
		if e.State == domain.MediaLocalHold {
			c.HoldRequested = true
		} else if e.State == domain.MediaActive {
			c.HoldRequested = false
		}
		s.Calls[e.Call] = c
		// Audio focus (core policy): media becoming ACTIVE from nothing or from local hold = answered, resumed or a
		// dialled call whose media started. A remote resume or a repeated ACTIVE does not move it. Another call that
		// stays ACTIVE (its automatic hold was refused) simply stops being the focused one.
		if e.State == domain.MediaActive && (prior == domain.MediaInactive || prior == domain.MediaLocalHold) {
			s.AudioFocus = domain.Some(e.Call)
		}
		return true

	case domain.AudioDevicesChangedEvent:
		s.AudioDevicesRevision++
		return true

	case domain.CallTransferEvent:
		// States only move forward (ACCEPTED may be skipped, PROGRESS repeats); SUCCEEDED is final; FAILED is final
		// until the user starts a new transfer (REQUESTED). Nothing counts after the call ended.
		phase, ok := domain.TransferPhaseFromState(e.State).Get()
		if !ok {
			return false
		}
		if c, ok := s.Calls[e.Call]; ok && c.IsEnded() {
			return false
		}
		c := callOrNew(s, e.Call)
		if cur, ok := c.Transfer.Get(); ok {
			var allowed bool
			switch cur.Phase {
			case domain.PhaseSucceeded, domain.PhaseOutcomeUnknown:
				allowed = false
			case domain.PhaseFailed:
				allowed = phase == domain.PhaseRequested
			default:
				allowed = phase >= cur.Phase
			}
			if !allowed {
				return false
			}
		}
		c.Transfer = domain.Some(domain.TransferProgressWith(phase, e.SipStatus, e.Reason))
		s.Calls[e.Call] = c
		return true

	case domain.HistoryChangedEvent:
		s.HistoryRevision++
		return true

	case domain.AudioStateEvent:
		// opening -> "Connecting audio...", failed -> message with reason, open/closed clear the notice.
		switch e.State {
		case domain.AudioOpening:
			s.Audio = AudioOpeningStatus()
		case domain.AudioOpen:
			s.Audio = AudioOpenStatus()
		case domain.AudioFailed:
			s.Audio = AudioFailedStatus(e.Reason)
		case domain.AudioClosed:
			s.Audio = AudioIdleStatus()
		case domain.AudioWaitingForSession:
			s.Audio = AudioWaitingForSessionStatus()
		default: // NotAnAudioState and unknown values
			return false
		}
		return true

	case domain.CallRecordingEvent:
		if c, ok := s.Calls[e.Call]; ok && c.IsEnded() {
			return false
		}
		c := callOrNew(s, e.Call)
		c.Recording = e.State
		c.RecordingDurationMs = e.DurationMs
		if e.Path != "" {
			c.RecordingPath = e.Path
		}
		switch e.State {
		case domain.RecordingActive:
			c.RecordingStartTime = domain.Some(now)
			c.RecordingError = ""
		case domain.RecordingStopped:
			c.RecordingStartTime = domain.None[domain.Timestamp]()
			c.RecordingError = ""
		case domain.RecordingFailed:
			c.RecordingStartTime = domain.None[domain.Timestamp]()
			c.RecordingError = e.Reason
		default:
			c.RecordingStartTime = domain.None[domain.Timestamp]()
		}
		s.Calls[e.Call] = c
		return true

	case domain.PresenceEvent, domain.DtmfEvent, domain.UnknownEvent:
		return false
	}
	// An Event value that is not one of the variants (a nil interface): nothing to fold.
	return false
}

// callOrNew is `s.calls.get(call).cloned().unwrap_or_else(|| new_call(call, s))`.
func callOrNew(s *AppState, id domain.CallID) domain.CallInfo {
	if c, ok := s.Calls[id]; ok {
		return c
	}
	return newCall(id, s)
}

func newCall(id domain.CallID, s *AppState) domain.CallInfo {
	sequence := s.nextSequence
	s.nextSequence++
	return domain.CallInfo{
		ID:        id,
		Direction: domain.DirectionUnset,
		State:     domain.CallIdle,
		Media:     domain.MediaInactive,
		Sequence:  sequence,
	}
}
