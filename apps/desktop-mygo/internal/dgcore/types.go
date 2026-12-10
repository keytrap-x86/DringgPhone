package dgcore

import (
	"fmt"
	"io"
	"time"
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
	EventCallRecording     EventType = 10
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

// SRTPMode is dg_srtp_mode (media encryption policy of an account).
type SRTPMode int32

const (
	SRTPDisabled  SRTPMode = 0
	SRTPOptional  SRTPMode = 1
	SRTPMandatory SRTPMode = 2
)

// TLSTrustMode is dg_tls_trust (trust anchors for TLS server verification).
type TLSTrustMode int32

const (
	// TLSTrustSystem: the operating system's trust store (macOS, Linux; NOT implemented on Windows,
	// Android, iOS: dg_engine_create with EnableTLS fails there) plus TLSCAFile if given.
	TLSTrustSystem TLSTrustMode = 0
	// TLSTrustFileOnly: only the certificates of TLSCAFile (then required).
	TLSTrustFileOnly TLSTrustMode = 1
)

// AudioSessionMode is dg_audio_session_mode: who decides when the sound device may be opened.
type AudioSessionMode int32

const (
	// AudioSessionAutomatic: the core opens the device as soon as a call needs it (desktop).
	AudioSessionAutomatic AudioSessionMode = 0
	// AudioSessionAppControlled: only after AudioSessionSetActive(true) (iOS CallKit). Ignored with NullAudio.
	AudioSessionAppControlled AudioSessionMode = 1
)

// Availability is dg_availability: the global own SIP presence / local DND policy.
type Availability int32

const (
	AvailabilityAvailable    Availability = 0
	AvailabilityBusy         Availability = 1
	AvailabilityAway         Availability = 2
	AvailabilityDoNotDisturb Availability = 3
)

// DeviceDefault is DG_AUDIO_DEVICE_DEFAULT: "follow the system default" in AudioSetDevices/AudioGetDevices.
const DeviceDefault int32 = -1

// Limits of the header (DG_MAX_CALLS, DG_MAX_PRESENCE_SUBSCRIPTIONS, DG_MAX_SAVED_ACCOUNTS,
// DG_HISTORY_MAX_ROWS, DG_UUID_SIZE); a test compares them with the header.
const (
	MaxCalls                = 4
	MaxPresenceSubscription = 64
	MaxSavedAccounts        = 64
	HistoryMaxRows          = 5000
	UUIDSize                = 40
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
	PushToken           string
	PresenceID          int32
	PresenceState       int32
	RecordingState      int32
	RecordingDurationMs uint32
	RecordingPath       string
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

// PushParams are the RFC 8599 push parameters of an account (dg_account_config.push_*): added to the
// Contact of every REGISTER. The core requires Provider (1..32 of [A-Za-z0-9-]) and PRID (1..512 of
// [A-Za-z0-9._:~-]); Param is optional (<= 255 of [A-Za-z0-9._-]). Anything else is refused by the core
// (InvalidArg with its message). PRID is a device token: String redacts it.
type PushParams struct {
	Provider string
	Param    string
	PRID     string
}

// String redacts PRID so formatting a PushParams never leaks the device token.
func (p PushParams) String() string {
	prid := ""
	if p.PRID != "" {
		prid = "<redacted>"
	}
	return fmt.Sprintf("PushParams{Provider:%q Param:%q PRID:%q}", p.Provider, p.Param, prid)
}

// GoString implements fmt.GoStringer (the %#v form).
func (p PushParams) GoString() string { return "dgcore." + p.String() }

// Format implements fmt.Formatter so every verb uses the redacting form.
func (p PushParams) Format(f fmt.State, verb rune) {
	if verb == 'v' && f.Flag('#') {
		_, _ = io.WriteString(f, p.GoString())
		return
	}
	_, _ = io.WriteString(f, p.String())
}

// AccountConfig is dg_account_config: a live account (not persisted: see SavedAccount).
type AccountConfig struct {
	DisplayName  string
	Username     string // required
	Domain       string // required, "host[:port]"
	AuthUsername string // "" = Username
	Password     string // held by the core in memory only; never logged by this package
	// OutboundProxy is "host[:port]" or "".
	OutboundProxy string
	Transport     Transport
	SRTP          SRTPMode
	// SRTPAllowInsecureSignaling: with TCP/UDP and SRTP != disabled the SDES keys travel in clear text;
	// the core refuses (InvalidArg) unless this is true. Ignored with TLS.
	SRTPAllowInsecureSignaling bool
	RegExpirySec               uint32 // 0 = 300
	RegisterOnAdd              bool
	// UUID links the account to its SavedAccount (8-4-4-4-12 hex); labels call history rows. "" = none.
	UUID string
	// Push is nil for no push parameters.
	Push *PushParams
}

// String, GoString and Format redact the password and the push token: %v, %+v, %#v, %s, %q and
// friends never print them. (fmt cannot call methods on UNEXPORTED struct fields, so an AccountConfig
// held in an unexported field of another type, printed with %v, would bypass this: keep it exported
// or do not print it.)
func (c AccountConfig) String() string {
	pw := ""
	if c.Password != "" {
		pw = "<redacted>"
	}
	push := "none"
	if c.Push != nil {
		push = fmt.Sprintf("{Provider:%q Param:%q PRID:<redacted>}", c.Push.Provider, c.Push.Param)
	}
	return fmt.Sprintf("AccountConfig{DisplayName:%q Username:%q Domain:%q AuthUsername:%q Password:%q OutboundProxy:%q Transport:%d SRTP:%d SRTPAllowInsecureSignaling:%t RegExpirySec:%d RegisterOnAdd:%t UUID:%q Push:%s}",
		c.DisplayName, c.Username, c.Domain, c.AuthUsername, pw, c.OutboundProxy, int32(c.Transport), int32(c.SRTP),
		c.SRTPAllowInsecureSignaling, c.RegExpirySec, c.RegisterOnAdd, c.UUID, push)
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

// CallStats is dg_call_stats.
type CallStats struct {
	DurationMs   uint32 // since ACTIVE
	RxPackets    uint64
	TxPackets    uint64
	RxLost       uint64
	RxJitterUsec uint32 // mean
	RttUsec      uint32 // mean, 0 if unknown
}

// SavedAccount is dg_saved_account: the stored NON-SECRET settings of an account (no password field exists).
// UUID is "" when saving a new account (the core generates a version 4 uuid); lower case on every value
// read back. CreatedAt/UpdatedAt are output only (zero when the core reports none).
type SavedAccount struct {
	UUID                       string
	DisplayName                string
	Username                   string
	Domain                     string
	AuthUsername               string
	OutboundProxy              string
	Transport                  Transport
	SRTP                       SRTPMode
	SRTPAllowInsecureSignaling bool
	RegExpirySec               uint32 // 0 = 300 when the account is added; <= 86400
	Enabled                    bool
	SortOrder                  int32
	CreatedAt, UpdatedAt       time.Time
}

// HistoryEntry is dg_history_entry: one call history row recorded by the core when a call ends. Text fields
// come from remote peers (stored as data, control characters stripped): render them as text only.
type HistoryEntry struct {
	ID            int64
	Direction     int32 // dg_call_direction
	Answered      bool
	Missed        bool
	SRTP          bool
	EndSIPStatus  int32
	StartedAt     time.Time // zero when the core reports none
	AnsweredAt    time.Time
	EndedAt       time.Time
	Duration      time.Duration // talk time
	RemoteURI     string
	RemoteDisplay string
	AccountUUID   string // "" if none
	AccountLabel      string
	EndReason         string
	Codec             string
	RecordingStatus   int32
	RecordingDuration time.Duration
	RecordingPath     string
}

// Config configures an engine (every field of dg_engine_config except the callbacks, which are OnEvent
// and OnLog). Every path must be set by the caller; this package never derives a data directory.
type Config struct {
	UserAgent string   // "" = the core's "DringgPhone/<version>"
	LogLevel  LogLevel // 0 = LogInfo (the core's own default; made explicit by Create)
	NullAudio bool
	// DBPath is the SQLite database of saved accounts and call history. Empty disables persistence
	// (every SavedAccount*/History* call then fails with ErrInvalidState).
	DBPath string

	// Local listening ports; 0 = ephemeral.
	UDPPort, TCPPort, TLSPort uint16
	// EnableTLS creates a TLS transport (needed for accounts with TransportTLS).
	EnableTLS bool
	// TLSCAFile is a PEM file of extra (TLSTrustSystem) or only (TLSTrustFileOnly) trust anchors.
	TLSCAFile    string
	TLSTrustMode TLSTrustMode
	// TLSInsecureSkipVerify disables certificate verification for ALL TLS connections of the engine.
	// Debugging only; never set by the desktop adapter.
	TLSInsecureSkipVerify bool
	// StunServer is "host[:port]".
	StunServer string
	// DNSServers: 1..4 IP literals with optional port; empty = the core discovers the system resolvers where
	// it can (macOS, Linux; NOT Windows, Android, iOS). Joined with "," for the core.
	DNSServers []string
	// AudioSessionMode: AudioSessionAutomatic (default) or AudioSessionAppControlled (iOS only).
	AudioSessionMode AudioSessionMode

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
