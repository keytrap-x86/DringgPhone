package domain

// HistoryEntry is one row of the call history, recorded by the core when a call ends.
type HistoryEntry struct {
	// ID is increasing, never reused.
	ID        int64
	Direction CallDirection
	// Answered: the call became ACTIVE.
	Answered bool
	// Missed: an incoming call never answered that the user did not decline. The core INFERS "declined" from an end
	// status of 480, 486, 600 or 603; any other end status counts as missed.
	Missed       bool
	Srtp         bool
	EndSipStatus int32
	StartedAt    Option[Timestamp]
	AnsweredAt   Option[Timestamp]
	EndedAt      Option[Timestamp]
	// DurationSecs is the talk time in seconds; 0 if never answered.
	DurationSecs  float64
	RemoteURI     string
	RemoteDisplay string
	AccountUUID   Option[UUID]
	// AccountLabel is "user@domain" of the live account at call time.
	AccountLabel string
	EndReason           string
	Codec               string
	RecordingStatus     RecordingState
	RecordingDurationMs uint64
	RecordingPath       string
}
