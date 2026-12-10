package domain

// TransferProgress is the progress of a blind transfer we started on a call, folded from CallTransferEvent by the
// reducer.
type TransferProgress struct {
	Phase TransferPhase
	// SipStatus is the SIP status of the last event (0 = none yet, or no final status for a failure).
	SipStatus int32
	Reason    string
	// MessageDismissed: the user dismissed the failure / outcome-unknown message.
	MessageDismissed bool
}

// TransferPhase is forward-only (Progress may repeat); Succeeded, Failed and OutcomeUnknown are final. The order of
// the constants is the Rust derive(Ord) order.
type TransferPhase int

// TransferPhase values.
const (
	PhaseRequested TransferPhase = 1 + iota
	PhaseAccepted
	PhaseProgress
	PhaseSucceeded
	PhaseFailed
	// PhaseOutcomeUnknown: the call ended after the transfer was requested/accepted but before the core reported a
	// final state. The core documents this as UNKNOWN (the transferee proceeds on its own, RFC 3515): never shown as
	// a failure.
	PhaseOutcomeUnknown
)

// String is the name of the value ("Unknown(n)" for a raw value this app does not know).
func (p TransferPhase) String() string {
	switch p {
	case PhaseRequested:
		return "Requested"
	case PhaseAccepted:
		return "Accepted"
	case PhaseProgress:
		return "Progress"
	case PhaseSucceeded:
		return "Succeeded"
	case PhaseFailed:
		return "Failed"
	case PhaseOutcomeUnknown:
		return "OutcomeUnknown"
	}
	return "TransferPhase(?)"
}

// TransferPhaseFromState maps a core transfer state to a phase; NotATransfer and unknown values are absent.
func TransferPhaseFromState(s TransferState) Option[TransferPhase] {
	switch s {
	case TransferRequested:
		return Some(PhaseRequested)
	case TransferAccepted:
		return Some(PhaseAccepted)
	case TransferProgressing:
		return Some(PhaseProgress)
	case TransferSucceeded:
		return Some(PhaseSucceeded)
	case TransferFailed:
		return Some(PhaseFailed)
	}
	return None[TransferPhase]()
}

// NewTransferProgress is a fresh progress in the given phase.
func NewTransferProgress(phase TransferPhase) TransferProgress {
	return TransferProgress{Phase: phase}
}

// TransferProgressWith is a progress with a SIP status and reason.
func TransferProgressWith(phase TransferPhase, sipStatus int32, reason string) TransferProgress {
	return TransferProgress{Phase: phase, SipStatus: sipStatus, Reason: reason}
}

// IsInProgress: still waiting for the outcome (no final state yet).
func (t TransferProgress) IsInProgress() bool { return t.Phase < PhaseSucceeded }

// CallInfo is one call as the state holds it. A value type: copy it freely.
type CallInfo struct {
	ID        CallID
	Account   Option[AccountID]
	Direction CallDirection
	RemoteURI string
	State     CallState
	Media     MediaState
	Codec     string
	// SrtpActive is whether the media is protected by SRTP.
	SrtpActive bool
	// HoldRequested and MuteRequested are the hold/mute the user asked for through the intents (the core reports
	// hold via Media).
	HoldRequested bool
	MuteRequested bool
	// StartTime is set when the call first becomes ACTIVE.
	StartTime Option[Timestamp]
	EndTime   Option[Timestamp]
	SipStatus int32
	Reason    string
	// Sequence is the monotonic creation order, for stable listing.
	Sequence uint64
	// UserHandled: the user answered or declined this call (so its end is not a missed call).
	UserHandled bool
	Transfer    Option[TransferProgress]
	// Recording state, start timestamp (while active), recorded duration in ms, WAV path, and failure reason.
	Recording           RecordingState
	RecordingStartTime  Option[Timestamp]
	RecordingDurationMs uint64
	RecordingPath       string
	RecordingError      string
}

// IsEnded reports whether the call has ended.
func (c CallInfo) IsEnded() bool { return c.State == CallEnded }

// IsRecording reports whether local call recording is currently active.
func (c CallInfo) IsRecording() bool { return c.Recording == RecordingActive }

// RecordingDurationSecs returns the elapsed recording duration in seconds while active,
// or the final recorded duration when stopped.
func (c CallInfo) RecordingDurationSecs(now Timestamp) Option[float64] {
	if c.Recording == RecordingActive {
		if start, ok := c.RecordingStartTime.Get(); ok {
			d := now.SecsSince(start)
			if d < 0 || d != d {
				d = 0
			}
			return Some(d)
		}
		return Some(float64(c.RecordingDurationMs) / 1000.0)
	}
	if c.RecordingDurationMs > 0 {
		return Some(float64(c.RecordingDurationMs) / 1000.0)
	}
	return None[float64]()
}

// WasConnected reports whether the call ever became active.
func (c CallInfo) WasConnected() bool { return c.StartTime.IsSome() }

// IsLocallyHeld reports whether the local side holds the call.
func (c CallInfo) IsLocallyHeld() bool { return c.Media == MediaLocalHold || c.HoldRequested }

// DurationSecs is the connected duration in seconds, frozen at the end time once ended; absent when the call never
// started.
func (c CallInfo) DurationSecs(now Timestamp) Option[float64] {
	start, ok := c.StartTime.Get()
	if !ok {
		return None[float64]()
	}
	end := c.EndTime.UnwrapOr(now)
	d := end.SecsSince(start)
	if d < 0 || d != d { // Rust f64::max(0.0): a NaN input yields 0.0
		d = 0
	}
	return Some(d)
}
