package dgcore

// Header enumerators of the integer fields of [Event] that the binding keeps as plain int32 (the
// adapter converts them through their raw values, so a value from a newer core survives). The constants
// exist so that TestHeaderEnumsAndLimitsMatchTheGoConstants can compare EVERY enumerator of the header with
// the Go side: a new or renumbered value fails that test until it is mirrored here.

// dg_call_state (Event.CallState).
const (
	CallIdle       int32 = 0
	CallDialing    int32 = 1
	CallIncoming   int32 = 2
	CallRinging    int32 = 3
	CallConnecting int32 = 4
	CallActive     int32 = 5
	CallEnded      int32 = 6
)

// dg_call_direction (Event.Direction).
const (
	DirOutgoing int32 = 0
	DirIncoming int32 = 1
)

// dg_media_state (Event.MediaState).
const (
	MediaNone       int32 = 0
	MediaActive     int32 = 1
	MediaLocalHold  int32 = 2
	MediaRemoteHold int32 = 3
	MediaError      int32 = 4
)

// dg_presence_state (Event.PresenceState).
const (
	PresenceUnknown   int32 = 0
	PresenceAvailable int32 = 1
	PresenceBusy      int32 = 2
	PresenceAway      int32 = 3
	PresenceOffline   int32 = 4
	PresenceRinging   int32 = 5
	PresenceInCall    int32 = 6
)

// dg_transfer_state (Event.TransferState).
const (
	TransferNone      int32 = 0
	TransferRequested int32 = 1
	TransferAccepted  int32 = 2
	TransferProgress  int32 = 3
	TransferSucceeded int32 = 4
	TransferFailed    int32 = 5
)

// dg_audio_state (Event.AudioState).
const (
	AudioStateNone              int32 = 0
	AudioStateOpening           int32 = 1
	AudioStateOpen              int32 = 2
	AudioStateFailed            int32 = 3
	AudioStateClosed            int32 = 4
	AudioStateWaitingForSession int32 = 5
)

// dg_recording_state (Event.RecordingState, HistoryEntry.RecordingStatus).
const (
	RecordingNone    int32 = 0
	RecordingActive  int32 = 1
	RecordingStopped int32 = 2
	RecordingFailed  int32 = 3
)

// InvalidID is DG_INVALID_ID: no account, call or subscription has this id.
const InvalidID int32 = 0
