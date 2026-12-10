package dgcore

// Go mirrors of the C structs of core/include/dringg/dringg.h (ABI version 1, 64-bit pointers).
// The layout is pinned by abi_test.go against core/tests/test_abi_layout.cpp. Rules:
//   - pointer fields to NUL-terminated strings are *byte (kept alive by the Go GC while the
//     struct is reachable; callers add runtime.KeepAlive after the call);
//   - function pointers and the user_data tokens are uintptr: a function pointer comes from
//     purego.NewCallback and is not a Go pointer, and user_data is an INTEGER handle, never a
//     pointer to Go memory (the core stores it and calls back from foreign threads);
//   - enums are int32 (the core pins them to 4 bytes).

import "unsafe"

// ABIVersion is the DG_ABI_VERSION this binding was written for.
const ABIVersion = 1

type cEvent struct {
	StructSize    uint32
	Type          int32
	AccountID     int32
	CallID        int32
	RegState      int32
	CallState     int32
	Direction     int32
	MediaState    int32
	SIPStatus     int32
	SRTPActive    int32
	DTMFDigit     int8
	RemoteURI     *byte
	Reason        *byte
	Codec         *byte
	TransferState int32
	AudioState    int32
	PushToken           *byte
	PresenceID          int32
	PresenceState       int32
	RecordingState      int32
	RecordingDurationMs uint32
	RecordingPath       *byte
}

type cEngineConfig struct {
	StructSize            uint32
	ABIVersion            uint32
	UserAgent             *byte
	OnEvent               uintptr
	EventUserData         uintptr
	OnLog                 uintptr
	LogUserData           uintptr
	LogLevel              int32
	UDPPort               uint16
	TCPPort               uint16
	TLSPort               uint16
	EnableTLS             int32
	TLSCAFile             *byte
	StunServer            *byte
	NullAudio             int32
	TLSInsecureSkipVerify int32
	TLSTrustMode          int32
	DNSServers            *byte
	DBPath                *byte
	AudioSessionMode      int32
	Reserved0             int32
}

type cAccountConfig struct {
	StructSize                 uint32
	DisplayName                *byte
	Username                   *byte
	Domain                     *byte
	AuthUsername               *byte
	Password                   *byte
	OutboundProxy              *byte
	Transport                  int32
	SRTP                       int32
	RegExpirySec               uint32
	RegisterOnAdd              int32
	SRTPAllowInsecureSignaling int32
	UUID                       *byte
	PushProvider               *byte
	PushParam                  *byte
	PushPrid                   *byte
}

// String does not print the password pointer's target (it is only an address anyway).
func (c cAccountConfig) String() string { return "dg_account_config{...}" }

type cCallStats struct {
	StructSize   uint32
	DurationMs   uint32
	RxPackets    uint64
	TxPackets    uint64
	RxLost       uint64
	RxJitterUsec uint32
	RttUsec      uint32
}

type cAudioDevice struct {
	StructSize      uint32
	ID              int32
	InputChannels   int32
	OutputChannels  int32
	IsDefaultInput  int32
	IsDefaultOutput int32
	Name            [128]byte
	Driver          [32]byte
}

type cSavedAccount struct {
	StructSize                 uint32
	Transport                  int32
	SRTP                       int32
	SRTPAllowInsecureSignaling int32
	RegExpirySec               uint32
	Enabled                    int32
	SortOrder                  int32
	Reserved0                  int32
	CreatedAt                  int64
	UpdatedAt                  int64
	UUID                       [40]byte
	DisplayName                [128]byte
	Username                   [128]byte
	Domain                     [256]byte
	AuthUsername               [128]byte
	OutboundProxy              [256]byte
}

type cHistoryEntry struct {
	StructSize    uint32
	Direction     int32
	Answered      int32
	Missed        int32
	SRTP          int32
	EndSIPStatus  int32
	ID            int64
	StartedAt     int64
	AnsweredAt    int64
	EndedAt       int64
	DurationMs    int64
	RemoteURI     [256]byte
	RemoteDisplay [128]byte
	AccountUUID   [40]byte
	AccountLabel        [256]byte
	EndReason           [128]byte
	Codec               [32]byte
	RecordingStatus     int32
	Reserved0           int32
	RecordingDurationMs int64
	RecordingPath       [512]byte
}

var _ = unsafe.Sizeof(cEvent{})
