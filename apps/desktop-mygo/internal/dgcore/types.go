package dgcore

import (
	"fmt"
	"io"
)

// Status is dg_status.
type Status int32

const (
	OK               Status = 0
	ErrInvalidArg    Status = 1
	ErrInvalidState  Status = 2
	ErrNotFound      Status = 3
	ErrAlreadyExists Status = 4
	ErrABIMismatch   Status = 5
	ErrSIP           Status = 6
	ErrMedia         Status = 7
	ErrStorage       Status = 8
	ErrLimit         Status = 9
	ErrInternal      Status = 100
)

// LogLevel is dg_log_level.
type LogLevel int32

const (
	LogError LogLevel = 1
	LogWarn  LogLevel = 2
	LogInfo  LogLevel = 3
	LogDebug LogLevel = 4
	LogTrace LogLevel = 5
)

// EventType is dg_event_type. Unknown values are delivered as they are.
type EventType int32

// EventOverflow is NOT a core event type. It is a marker this package inserts in-band, in
// order, into the event stream when the (very large, see eventQueueLimit) event queue hit
// its safety cap because the consumer did not keep up: events after the previously delivered
// one were discarded, so any state derived from events may be stale. The consumer must resync
// from the core (re-read accounts, devices, calls). Exactly one marker is delivered per
// overflow episode, and normal queuing resumes after it. The value is negative so it can
// never equal a dg_event_type, which is a positive enum in the header; the marker's other
// fields are zero. Engine.EventQueueStats() reports how many events were lost.
const EventOverflow EventType = -1

const (
	EventRegState          EventType = 1
	EventCallState         EventType = 2
	EventCallMedia         EventType = 3
	EventDTMF              EventType = 4
	EventAudioDevicesChged EventType = 5
	EventCallTransfer      EventType = 6
	EventHistoryChanged    EventType = 7
	EventAudioState        EventType = 8
	EventPresence          EventType = 9
)

// RegState is dg_reg_state.
type RegState int32

const (
	RegNone       RegState = 0
	RegInProgress RegState = 1
	RegRegistered RegState = 2
	RegFailed     RegState = 3
)

// Transport is dg_transport.
type Transport int32

const (
	TransportUDP Transport = 0
	TransportTCP Transport = 1
	TransportTLS Transport = 2
)

// Event is a fully copied dg_event: nothing in it points into core memory.
type Event struct {
	Type          EventType
	AccountID     int32
	CallID        int32
	RegState      RegState
	CallState     int32
	Direction     int32
	MediaState    int32
	SIPStatus     int32
	SRTPActive    bool
	DTMFDigit     byte
	RemoteURI     string
	Reason        string
	Codec         string
	TransferState int32
	AudioState    int32
	PushToken     string
	PresenceID    int32
	PresenceState int32
}

// AudioDevice is a dg_audio_device.
type AudioDevice struct {
	ID              int32
	InputChannels   int32
	OutputChannels  int32
	IsDefaultInput  bool
	IsDefaultOutput bool
	Name            string
	Driver          string
}

// AccountConfig is the subset of dg_account_config the prototype needs.
type AccountConfig struct {
	DisplayName   string
	Username      string
	Domain        string
	AuthUsername  string
	Password      string // held by the core in memory only; never logged by this package
	Transport     Transport
	RegExpirySec  uint32
	RegisterOnAdd bool
}

// String, GoString and Format redact the password: %v, %+v, %#v, %s, %q and friends never
// print it. (fmt cannot call methods on UNEXPORTED struct fields, so an AccountConfig held in
// an unexported field of another type, printed with %v, would bypass this: keep it exported
// or do not print it.)
func (c AccountConfig) String() string {
	pw := ""
	if c.Password != "" {
		pw = "<redacted>"
	}
	return fmt.Sprintf("AccountConfig{DisplayName:%q Username:%q Domain:%q AuthUsername:%q Password:%q Transport:%d RegExpirySec:%d RegisterOnAdd:%t}",
		c.DisplayName, c.Username, c.Domain, c.AuthUsername, pw, int32(c.Transport), c.RegExpirySec, c.RegisterOnAdd)
}

// GoString implements fmt.GoStringer (the %#v form).
func (c AccountConfig) GoString() string { return "dgcore." + c.String() }

// Format implements fmt.Formatter so that every verb goes through the redacting forms.
func (c AccountConfig) Format(f fmt.State, verb rune) {
	if verb == 'v' && f.Flag('#') {
		_, _ = io.WriteString(f, c.GoString())
		return
	}
	_, _ = io.WriteString(f, c.String())
}

// Config configures an engine. Every path must be set by the caller; this package never
// derives a data directory. Empty DBPath disables persistence (dg_saved_account_* unavailable).
type Config struct {
	UserAgent string
	LogLevel  LogLevel // 0 = LogInfo (the core's own default; made explicit by Create)
	NullAudio bool
	DBPath    string

	// OnEvent receives copied events, serially, in core order, on a Go goroutine owned by
	// the engine (never the core's thread, never the UI thread: marshal with Window.Update).
	// It may call Engine methods other than Destroy. Required.
	OnEvent func(Event)
	// OnLog receives log lines the same way. Optional.
	OnLog func(LogLevel, string)
	// OnError is told about a panic in OnEvent or OnLog (*HandlerPanic). The panic is
	// recovered, counted (Engine.HandlerPanics) and delivery continues with the next item.
	// It runs on the same delivery goroutine; a panic inside OnError is swallowed. Optional:
	// without it one line (panic value and stack, no event contents) goes to os.Stderr.
	OnError func(error)
}

// HandlerPanic is a recovered panic of a consumer handler.
type HandlerPanic struct {
	Handler string // "OnEvent" or "OnLog"
	Value   any
	Stack   []byte
}

func (p *HandlerPanic) Error() string {
	return fmt.Sprintf("dgcore: panic in %s: %v", p.Handler, p.Value)
}
