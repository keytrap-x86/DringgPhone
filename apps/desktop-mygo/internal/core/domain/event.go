package domain

// Event is an event of the core. Events may arrive BEFORE the call that creates their subject returns, and
// CallMediaEvent ACTIVE may arrive BEFORE CallStateEvent ACTIVE: the reducer tolerates both.
//
// The variants are the concrete types below; the interface is sealed to this package. Variants are comparable value
// types, always passed by value (state.Reduce also accepts a non-nil pointer to a variant and treats it as the value, but
// any other dynamic type panics).
type Event interface{ isEvent() }

// PresenceEvent reports a remote presence change.
type PresenceEvent struct {
	Subscription PresenceID
	Account      AccountID
	State        PresenceState
	RemoteURI    string
	SipStatus    int32
	Reason       string
}

// RegistrationEvent reports a registration change of a live account.
type RegistrationEvent struct {
	Account   AccountID
	State     RegistrationState
	SipStatus int32
	Reason    string
}

// CallStateEvent reports a call state change.
type CallStateEvent struct {
	Call      CallID
	Account   AccountID
	State     CallState
	Direction CallDirection
	RemoteURI string
	SipStatus int32
	Reason    string
}

// CallMediaEvent reports the media state of a call.
type CallMediaEvent struct {
	Call       CallID
	State      MediaState
	SrtpActive bool
	Codec      string
}

// DtmfEvent reports a received DTMF digit.
type DtmfEvent struct {
	Call  CallID
	Digit rune
}

// AudioDevicesChangedEvent: the audio device list or the effective devices changed; re-read the list.
type AudioDevicesChangedEvent struct{}

// CallTransferEvent is the progress of a transfer we started.
type CallTransferEvent struct {
	Account   AccountID
	Call      CallID
	State     TransferState
	SipStatus int32
	Reason    string
}

// HistoryChangedEvent: call history rows were added or deleted; re-read the pages you display.
type HistoryChangedEvent struct{}

// AudioStateEvent is the state of the sound device (`DG_EVENT_AUDIO_STATE`). Reason says why when Failed.
type AudioStateEvent struct {
	State  AudioState
	Reason string
}

// CallRecordingEvent reports a local call recording state change (`DG_EVENT_CALL_RECORDING`).
type CallRecordingEvent struct {
	Call       CallID
	State      RecordingState
	DurationMs uint64
	Path       string
	Reason     string
}

// UnknownEvent is an event type from a newer core.
type UnknownEvent struct{ TypeID int32 }

func (PresenceEvent) isEvent()            {}
func (RegistrationEvent) isEvent()        {}
func (CallStateEvent) isEvent()           {}
func (CallMediaEvent) isEvent()           {}
func (DtmfEvent) isEvent()                {}
func (AudioDevicesChangedEvent) isEvent() {}
func (CallTransferEvent) isEvent()        {}
func (HistoryChangedEvent) isEvent()      {}
func (AudioStateEvent) isEvent()          {}
func (CallRecordingEvent) isEvent()       {}
func (UnknownEvent) isEvent()             {}

// PresenceState is the remote availability supplied by the server; absence or failure is Unknown, never Offline.
// The zero value is Unknown (Rust `#[default]`).
type PresenceState int

// PresenceState values.
const (
	PresenceUnknown PresenceState = iota
	PresenceAvailable
	PresenceBusy
	PresenceAway
	PresenceOffline
	// PresenceRinging: an incoming call is ringing there (a directed pickup candidate). PresenceInCall: in a call (answered, on
	// hold or dialling out). Both are the core's raw 5 and 6.
	PresenceRinging
	PresenceInCall
)

// PresenceStateFromRaw decodes the core's integer (anything unrecognised is Unknown).
func PresenceStateFromRaw(raw int32) PresenceState {
	switch raw {
	case 1:
		return PresenceAvailable
	case 2:
		return PresenceBusy
	case 3:
		return PresenceAway
	case 4:
		return PresenceOffline
	case 5:
		return PresenceRinging
	case 6:
		return PresenceInCall
	}
	return PresenceUnknown
}

// String is the name of the value ("Unknown(n)" for a raw value this app does not know).
func (p PresenceState) String() string {
	switch p {
	case PresenceUnknown:
		return "Unknown"
	case PresenceAvailable:
		return "Available"
	case PresenceBusy:
		return "Busy"
	case PresenceAway:
		return "Away"
	case PresenceOffline:
		return "Offline"
	case PresenceRinging:
		return "Ringing"
	case PresenceInCall:
		return "InCall"
	}
	return "PresenceState(?)"
}

// Constructors. The core adapter builds events through these: every field that has a hazardous zero value (for example
// CallDirection, whose zero value is Outgoing) is a required parameter, so a forgotten field cannot silently become a
// valid-looking value. The structs stay exported for tests and pattern matching.

// NewPresenceEvent builds a PresenceEvent.
func NewPresenceEvent(subscription PresenceID, account AccountID, state PresenceState, remoteURI string, sipStatus int32, reason string) PresenceEvent {
	return PresenceEvent{Subscription: subscription, Account: account, State: state, RemoteURI: remoteURI, SipStatus: sipStatus, Reason: reason}
}

// NewRegistrationEvent builds a RegistrationEvent.
func NewRegistrationEvent(account AccountID, state RegistrationState, sipStatus int32, reason string) RegistrationEvent {
	return RegistrationEvent{Account: account, State: state, SipStatus: sipStatus, Reason: reason}
}

// NewCallStateEvent builds a CallStateEvent. direction is required: pass DirectionUnset (or CallDirectionFromRaw of an
// unknown raw value) when the core did not report one; the reducer then keeps the known direction.
func NewCallStateEvent(call CallID, account AccountID, state CallState, direction CallDirection, remoteURI string, sipStatus int32, reason string) CallStateEvent {
	return CallStateEvent{Call: call, Account: account, State: state, Direction: direction, RemoteURI: remoteURI, SipStatus: sipStatus, Reason: reason}
}

// NewCallMediaEvent builds a CallMediaEvent.
func NewCallMediaEvent(call CallID, state MediaState, srtpActive bool, codec string) CallMediaEvent {
	return CallMediaEvent{Call: call, State: state, SrtpActive: srtpActive, Codec: codec}
}

// NewDtmfEvent builds a DtmfEvent.
func NewDtmfEvent(call CallID, digit rune) DtmfEvent { return DtmfEvent{Call: call, Digit: digit} }

// NewAudioDevicesChangedEvent builds an AudioDevicesChangedEvent.
func NewAudioDevicesChangedEvent() AudioDevicesChangedEvent { return AudioDevicesChangedEvent{} }

// NewCallTransferEvent builds a CallTransferEvent.
func NewCallTransferEvent(account AccountID, call CallID, state TransferState, sipStatus int32, reason string) CallTransferEvent {
	return CallTransferEvent{Account: account, Call: call, State: state, SipStatus: sipStatus, Reason: reason}
}

// NewHistoryChangedEvent builds a HistoryChangedEvent.
func NewHistoryChangedEvent() HistoryChangedEvent { return HistoryChangedEvent{} }

// NewAudioStateEvent builds an AudioStateEvent.
func NewAudioStateEvent(state AudioState, reason string) AudioStateEvent {
	return AudioStateEvent{State: state, Reason: reason}
}

// NewCallRecordingEvent builds a CallRecordingEvent.
func NewCallRecordingEvent(call CallID, state RecordingState, durationMs uint64, path, reason string) CallRecordingEvent {
	return CallRecordingEvent{Call: call, State: state, DurationMs: durationMs, Path: path, Reason: reason}
}

// NewUnknownEvent builds an UnknownEvent for a core event type this app does not know.
func NewUnknownEvent(typeID int32) UnknownEvent { return UnknownEvent{TypeID: typeID} }
