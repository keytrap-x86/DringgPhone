package domain

import "strconv"

// Enums whose values originate from the core. Each keeps unknown raw values (Rust `Unknown(i32)`) so a newer core never
// breaks the app: see the package documentation. FromRaw/Raw are identity conversions kept for parity with Rust.

// unknownName is Rust's `Unknown(n)` display of a raw value this app does not know.
func unknownName(v int32) string { return "Unknown(" + strconv.Itoa(int(v)) + ")" }

// Transport is the SIP transport.
type Transport int32

// Transport values.
const (
	TransportUDP Transport = 0
	TransportTCP Transport = 1
	TransportTLS Transport = 2
)

// TransportFromRaw decodes the core's integer; unknown values are kept.
func TransportFromRaw(raw int32) Transport { return Transport(raw) }

// Raw is the core's integer.
func (v Transport) Raw() int32 { return int32(v) }

// String is the name of the value ("Unknown(n)" for a raw value this app does not know).
func (v Transport) String() string {
	switch v {
	case TransportUDP:
		return "Udp"
	case TransportTCP:
		return "Tcp"
	case TransportTLS:
		return "Tls"
	}
	return unknownName(int32(v))
}

// SrtpMode is the media-protection mode of an account.
type SrtpMode int32

// SrtpMode values.
const (
	SrtpDisabled  SrtpMode = 0
	SrtpOptional  SrtpMode = 1
	SrtpMandatory SrtpMode = 2
)

// SrtpModeFromRaw decodes the core's integer; unknown values are kept.
func SrtpModeFromRaw(raw int32) SrtpMode { return SrtpMode(raw) }

// Raw is the core's integer.
func (v SrtpMode) Raw() int32 { return int32(v) }

// String is the name of the value ("Unknown(n)" for a raw value this app does not know).
func (v SrtpMode) String() string {
	switch v {
	case SrtpDisabled:
		return "Disabled"
	case SrtpOptional:
		return "Optional"
	case SrtpMandatory:
		return "Mandatory"
	}
	return unknownName(int32(v))
}

// RegistrationState is the registration state of a live account.
type RegistrationState int32

// RegistrationState values.
const (
	RegistrationUnregistered RegistrationState = 0
	RegistrationInProgress   RegistrationState = 1
	RegistrationRegistered   RegistrationState = 2
	RegistrationFailed       RegistrationState = 3
)

// RegistrationStateFromRaw decodes the core's integer; unknown values are kept.
func RegistrationStateFromRaw(raw int32) RegistrationState { return RegistrationState(raw) }

// Raw is the core's integer.
func (v RegistrationState) Raw() int32 { return int32(v) }

// String is the name of the value ("Unknown(n)" for a raw value this app does not know).
func (v RegistrationState) String() string {
	switch v {
	case RegistrationUnregistered:
		return "Unregistered"
	case RegistrationInProgress:
		return "InProgress"
	case RegistrationRegistered:
		return "Registered"
	case RegistrationFailed:
		return "Failed"
	}
	return unknownName(int32(v))
}

// CallState is the state of a call.
type CallState int32

// CallState values.
const (
	CallIdle       CallState = 0
	CallDialing    CallState = 1
	CallIncoming   CallState = 2
	CallRinging    CallState = 3
	CallConnecting CallState = 4
	CallActive     CallState = 5
	CallEnded      CallState = 6
)

// CallStateFromRaw decodes the core's integer; unknown values are kept.
func CallStateFromRaw(raw int32) CallState { return CallState(raw) }

// Raw is the core's integer.
func (v CallState) Raw() int32 { return int32(v) }

// String is the name of the value ("Unknown(n)" for a raw value this app does not know).
func (v CallState) String() string {
	switch v {
	case CallIdle:
		return "Idle"
	case CallDialing:
		return "Dialing"
	case CallIncoming:
		return "Incoming"
	case CallRinging:
		return "Ringing"
	case CallConnecting:
		return "Connecting"
	case CallActive:
		return "Active"
	case CallEnded:
		return "Ended"
	}
	return unknownName(int32(v))
}

// CallDirection is the direction of a call. Note that the zero value is Outgoing; the reducer creates calls with
// the unknown direction -1 (see DirectionUnset) until an event reports one.
type CallDirection int32

// CallDirection values.
const (
	DirectionOutgoing CallDirection = 0
	DirectionIncoming CallDirection = 1
)

// DirectionUnset is `CallDirection::Unknown(-1)`, the direction of a call the reducer has not heard about yet.
const DirectionUnset CallDirection = -1

// CallDirectionFromRaw decodes the core's integer; unknown values are kept.
func CallDirectionFromRaw(raw int32) CallDirection { return CallDirection(raw) }

// Raw is the core's integer.
func (v CallDirection) Raw() int32 { return int32(v) }

// String is the name of the value ("Unknown(n)" for a raw value this app does not know).
func (v CallDirection) String() string {
	switch v {
	case DirectionOutgoing:
		return "Outgoing"
	case DirectionIncoming:
		return "Incoming"
	}
	return unknownName(int32(v))
}

// IsUnknown reports whether the value is not one of the known directions (Rust `Unknown(_)`).
func (v CallDirection) IsUnknown() bool { return v != DirectionOutgoing && v != DirectionIncoming }

// MediaState is the media state of a call.
type MediaState int32

// MediaState values.
const (
	MediaInactive   MediaState = 0
	MediaActive     MediaState = 1
	MediaLocalHold  MediaState = 2
	MediaRemoteHold MediaState = 3
	MediaError      MediaState = 4
)

// MediaStateFromRaw decodes the core's integer; unknown values are kept.
func MediaStateFromRaw(raw int32) MediaState { return MediaState(raw) }

// Raw is the core's integer.
func (v MediaState) Raw() int32 { return int32(v) }

// String is the name of the value ("Unknown(n)" for a raw value this app does not know).
func (v MediaState) String() string {
	switch v {
	case MediaInactive:
		return "Inactive"
	case MediaActive:
		return "Active"
	case MediaLocalHold:
		return "LocalHold"
	case MediaRemoteHold:
		return "RemoteHold"
	case MediaError:
		return "Error"
	}
	return unknownName(int32(v))
}

// TransferState is the progress of a blind transfer (`dg_transfer_state`). Per transfer the states only move forward.
type TransferState int32

// TransferState values.
const (
	// TransferNotATransfer means "not a transfer event".
	TransferNotATransfer TransferState = 0
	TransferRequested    TransferState = 1
	TransferAccepted     TransferState = 2
	TransferProgressing  TransferState = 3
	TransferSucceeded    TransferState = 4
	TransferFailed       TransferState = 5
)

// TransferStateFromRaw decodes the core's integer; unknown values are kept.
func TransferStateFromRaw(raw int32) TransferState { return TransferState(raw) }

// Raw is the core's integer.
func (v TransferState) Raw() int32 { return int32(v) }

// String is the name of the value ("Unknown(n)" for a raw value this app does not know).
func (v TransferState) String() string {
	switch v {
	case TransferNotATransfer:
		return "NotATransfer"
	case TransferRequested:
		return "Requested"
	case TransferAccepted:
		return "Accepted"
	case TransferProgressing:
		return "Progress"
	case TransferSucceeded:
		return "Succeeded"
	case TransferFailed:
		return "Failed"
	}
	return unknownName(int32(v))
}

// AudioState is the state of the sound device (`dg_audio_state`), reported by AudioStateEvent.
type AudioState int32

// AudioState values.
const (
	// AudioNotAnAudioState means "not an audio-state event" (also what an older core decodes to).
	AudioNotAnAudioState   AudioState = 0
	AudioOpening           AudioState = 1
	AudioOpen              AudioState = 2
	AudioFailed            AudioState = 3
	AudioClosed            AudioState = 4
	AudioWaitingForSession AudioState = 5
)

// AudioStateFromRaw decodes the core's integer; unknown values are kept.
func AudioStateFromRaw(raw int32) AudioState { return AudioState(raw) }

// Raw is the core's integer.
func (v AudioState) Raw() int32 { return int32(v) }

// String is the name of the value ("Unknown(n)" for a raw value this app does not know).
func (v AudioState) String() string {
	switch v {
	case AudioNotAnAudioState:
		return "NotAnAudioState"
	case AudioOpening:
		return "Opening"
	case AudioOpen:
		return "Open"
	case AudioFailed:
		return "Failed"
	case AudioClosed:
		return "Closed"
	case AudioWaitingForSession:
		return "WaitingForSession"
	}
	return unknownName(int32(v))
}

// Availability is the global own SIP presence and local incoming-call policy, explicitly opted into by the app.
// The zero value is Available (Rust `#[default]`).
type Availability int

// Availability values.
const (
	AvailabilityAvailable Availability = iota
	AvailabilityBusy
	AvailabilityAway
	AvailabilityDoNotDisturb
)

// String is the name of the value ("Unknown(n)" for a raw value this app does not know).
func (v Availability) String() string {
	switch v {
	case AvailabilityAvailable:
		return "Available"
	case AvailabilityBusy:
		return "Busy"
	case AvailabilityAway:
		return "Away"
	case AvailabilityDoNotDisturb:
		return "DoNotDisturb"
	}
	return "Availability(" + strconv.Itoa(int(v)) + ")"
}

// RecordingState is the local call recording state (`dg_recording_state`).
type RecordingState int32

// RecordingState values.
const (
	RecordingNone    RecordingState = 0
	RecordingActive  RecordingState = 1
	RecordingStopped RecordingState = 2
	RecordingFailed  RecordingState = 3
)

// RecordingStateFromRaw decodes the core's integer; unknown values are kept.
func RecordingStateFromRaw(raw int32) RecordingState { return RecordingState(raw) }

// Raw is the core's integer.
func (v RecordingState) Raw() int32 { return int32(v) }

// String is the name of the value ("Unknown(n)" for a raw value this app does not know).
func (v RecordingState) String() string {
	switch v {
	case RecordingNone:
		return "None"
	case RecordingActive:
		return "Active"
	case RecordingStopped:
		return "Stopped"
	case RecordingFailed:
		return "Failed"
	}
	return unknownName(int32(v))
}
