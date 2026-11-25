package domain

// Event is an event of the core. Events may arrive BEFORE the call that creates their subject returns, and
// CallMediaEvent ACTIVE may arrive BEFORE CallStateEvent ACTIVE: the reducer tolerates both.
//
// The variants are the concrete types below; the interface is sealed to this package. Variants are comparable value
// types, always passed by value.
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
	}
	return PresenceUnknown
}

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
	}
	return "PresenceState(?)"
}
