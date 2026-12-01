package engine

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/dgcore"
)

// Rust: map.rs::every_event_maps_with_raw_values_kept
// Parity: ENG-057, ENG-058, ENG-060, ENG-061, ENG-062, ENG-063, ENG-064, ENG-065, ENG-066, ENG-067, ENG-068.
func TestEveryEventMapsWithRawValuesKept(t *testing.T) {
	cases := []struct {
		name string
		in   dgcore.Event
		want domain.Event
	}{
		{"registration failed", dgcore.Event{Type: dgcore.EventRegState, AccountID: 3, RegState: dgcore.RegFailed, SIPStatus: 403, Reason: "Forbidden"},
			domain.RegistrationEvent{Account: 3, State: domain.RegistrationFailed, SipStatus: 403, Reason: "Forbidden"}},
		{"registration none is unregistered", dgcore.Event{Type: dgcore.EventRegState, AccountID: 1, RegState: dgcore.RegNone},
			domain.RegistrationEvent{Account: 1, State: domain.RegistrationUnregistered}},
		{"registration in progress", dgcore.Event{Type: dgcore.EventRegState, AccountID: 1, RegState: dgcore.RegInProgress},
			domain.RegistrationEvent{Account: 1, State: domain.RegistrationInProgress}},
		{"registration registered", dgcore.Event{Type: dgcore.EventRegState, AccountID: 1, RegState: dgcore.RegRegistered, SIPStatus: 200, Reason: "OK"},
			domain.RegistrationEvent{Account: 1, State: domain.RegistrationRegistered, SipStatus: 200, Reason: "OK"}},
		{"registration unknown state", dgcore.Event{Type: dgcore.EventRegState, AccountID: 1, RegState: 9},
			domain.RegistrationEvent{Account: 1, State: domain.RegistrationStateFromRaw(9)}},
		{"call state, unknown state, incoming, push token dropped", dgcore.Event{Type: dgcore.EventCallState, AccountID: 1, CallID: 7, CallState: 42,
			Direction: 1, RemoteURI: "sip:600@h", SIPStatus: 180, Reason: "Ringing", PushToken: "123e4567-e89b-42d3-a456-426614174000"},
			domain.CallStateEvent{Call: 7, Account: 1, State: domain.CallStateFromRaw(42), Direction: domain.DirectionIncoming, RemoteURI: "sip:600@h", SipStatus: 180, Reason: "Ringing"}},
		{"call state ended, unknown direction", dgcore.Event{Type: dgcore.EventCallState, AccountID: 2, CallID: 8, CallState: 6, Direction: 5},
			domain.CallStateEvent{Call: 8, Account: 2, State: domain.CallEnded, Direction: domain.CallDirectionFromRaw(5)}},
		{"media local hold", dgcore.Event{Type: dgcore.EventCallMedia, CallID: 7, MediaState: 2, SRTPActive: true, Codec: "opus/48000"},
			domain.CallMediaEvent{Call: 7, State: domain.MediaLocalHold, SrtpActive: true, Codec: "opus/48000"}},
		{"media unknown", dgcore.Event{Type: dgcore.EventCallMedia, CallID: 7, MediaState: 77},
			domain.CallMediaEvent{Call: 7, State: domain.MediaStateFromRaw(77)}},
		{"dtmf", dgcore.Event{Type: dgcore.EventDTMF, CallID: 2, DTMFDigit: '#'}, domain.DtmfEvent{Call: 2, Digit: '#'}},
		{"dtmf high byte is a rune of that value", dgcore.Event{Type: dgcore.EventDTMF, CallID: 2, DTMFDigit: 0xe9}, domain.DtmfEvent{Call: 2, Digit: 0xe9}},
		{"audio devices changed", dgcore.Event{Type: dgcore.EventAudioDevicesChged}, domain.AudioDevicesChangedEvent{}},
		{"history changed", dgcore.Event{Type: dgcore.EventHistoryChanged}, domain.HistoryChangedEvent{}},
		{"transfer accepted", dgcore.Event{Type: dgcore.EventCallTransfer, AccountID: 1, CallID: 2, TransferState: 2, SIPStatus: 202, Reason: "Accepted"},
			domain.CallTransferEvent{Account: 1, Call: 2, State: domain.TransferAccepted, SipStatus: 202, Reason: "Accepted"}},
		{"transfer none", dgcore.Event{Type: dgcore.EventCallTransfer, AccountID: 1, CallID: 2},
			domain.CallTransferEvent{Account: 1, Call: 2, State: domain.TransferNotATransfer}},
		{"transfer unknown", dgcore.Event{Type: dgcore.EventCallTransfer, AccountID: 1, CallID: 2, TransferState: 9},
			domain.CallTransferEvent{Account: 1, Call: 2, State: domain.TransferStateFromRaw(9)}},
		{"audio failed", dgcore.Event{Type: dgcore.EventAudioState, AudioState: 3, Reason: "no device"}, domain.AudioStateEvent{State: domain.AudioFailed, Reason: "no device"}},
		{"audio waiting for session", dgcore.Event{Type: dgcore.EventAudioState, AudioState: 5}, domain.AudioStateEvent{State: domain.AudioWaitingForSession}},
		{"audio none", dgcore.Event{Type: dgcore.EventAudioState}, domain.AudioStateEvent{State: domain.AudioNotAnAudioState}},
		{"audio unknown", dgcore.Event{Type: dgcore.EventAudioState, AudioState: 77}, domain.AudioStateEvent{State: domain.AudioStateFromRaw(77)}},
		{"presence available", dgcore.Event{Type: dgcore.EventPresence, PresenceID: 4, AccountID: 1, PresenceState: 1, RemoteURI: "sip:600@h", SIPStatus: 200, Reason: "OK"},
			domain.PresenceEvent{Subscription: 4, Account: 1, State: domain.PresenceAvailable, RemoteURI: "sip:600@h", SipStatus: 200, Reason: "OK"}},
		{"presence offline", dgcore.Event{Type: dgcore.EventPresence, PresenceID: 4, PresenceState: 4}, domain.PresenceEvent{Subscription: 4, State: domain.PresenceOffline}},
		{"presence ringing", dgcore.Event{Type: dgcore.EventPresence, PresenceID: 4, PresenceState: dgcore.PresenceRinging}, domain.PresenceEvent{Subscription: 4, State: domain.PresenceRinging}},
		{"presence in call", dgcore.Event{Type: dgcore.EventPresence, PresenceID: 4, PresenceState: dgcore.PresenceInCall}, domain.PresenceEvent{Subscription: 4, State: domain.PresenceInCall}},
		{"presence future value", dgcore.Event{Type: dgcore.EventPresence, PresenceID: 4, PresenceState: 7}, domain.PresenceEvent{Subscription: 4, State: domain.PresenceUnknown}},
		// domain.PresenceState has no unknown value: the app type collapses what it does not know to Unknown.
		{"presence unrecognised value", dgcore.Event{Type: dgcore.EventPresence, PresenceID: 4, PresenceState: 12}, domain.PresenceEvent{Subscription: 4, State: domain.PresenceUnknown}},
		{"unknown type 99", dgcore.Event{Type: 99}, domain.UnknownEvent{TypeID: 99}},
		{"unknown type 0", dgcore.Event{Type: 0}, domain.UnknownEvent{TypeID: 0}},
		{"unknown type negative", dgcore.Event{Type: -7}, domain.UnknownEvent{TypeID: -7}},
		{"unknown type max", dgcore.Event{Type: 1 << 30}, domain.UnknownEvent{TypeID: 1 << 30}},
	}
	for _, c := range cases {
		got := MapEvent(c.in)
		if got != c.want {
			t.Errorf("%s:\n got %#v\nwant %#v", c.name, got, c.want)
		}
		// Events are value types, never pointers.
		if fmt.Sprintf("%T", got) != fmt.Sprintf("%T", c.want) || strings.HasPrefix(fmt.Sprintf("%T", got), "*") {
			t.Errorf("%s: dynamic type %T", c.name, got)
		}
	}
}

// Every event type of the header has a case above, and no type of the header falls through to Unknown.
// Parity: ENG-067.
func TestEveryCoreEventTypeIsMappedAndNothingIsDropped(t *testing.T) {
	for typ := dgcore.EventRegState; typ <= dgcore.EventPresence; typ++ {
		if u, ok := MapEvent(dgcore.Event{Type: typ}).(domain.UnknownEvent); ok {
			t.Errorf("event type %d fell through to %+v", typ, u)
		}
	}
	// The overflow marker is NOT a core event: IsOverflow tells it apart, and mapped it would be the Rust
	// wildcard arm Unknown(-1).
	ov := dgcore.Event{Type: dgcore.EventOverflow}
	if !IsOverflow(ov) || IsOverflow(dgcore.Event{Type: dgcore.EventRegState}) {
		t.Fatal("IsOverflow")
	}
	if MapEvent(ov) != (domain.UnknownEvent{TypeID: -1}) {
		t.Fatalf("overflow mapped to %#v", MapEvent(ov))
	}
}

// Rust: map.rs::errors_keep_status_and_message
// Parity: ENG-069.
func TestErrorsKeepStatusAndMessage(t *testing.T) {
	cases := []struct {
		status dgcore.Status
		kind   domain.ErrorKind
		name   string
	}{
		{dgcore.ErrInvalidArg, domain.ErrInvalidArgument, "InvalidArgument"}, {dgcore.ErrInvalidState, domain.ErrInvalidState, "InvalidState"},
		{dgcore.ErrNotFound, domain.ErrNotFound, "NotFound"}, {dgcore.ErrAlreadyExists, domain.ErrAlreadyExists, "AlreadyExists"},
		{dgcore.ErrABIMismatch, domain.ErrAbiMismatch, "AbiMismatch"}, {dgcore.ErrSIP, domain.ErrSip, "Sip"},
		{dgcore.ErrMedia, domain.ErrMedia, "Media"}, {dgcore.ErrStorage, domain.ErrStorage, "Storage"},
		{dgcore.ErrLimit, domain.ErrLimit, "Limit"}, {dgcore.ErrInternal, domain.ErrInternal, "Internal"},
		{77, domain.ErrorKindUnknown(77), "Unknown(77)"}, {0, domain.ErrorKindUnknown(0), "Unknown(0)"}, {-3, domain.ErrorKindUnknown(-3), "Unknown(-3)"},
	}
	for _, c := range cases {
		m := MapError(&dgcore.Error{Op: "dg_x", Status: c.status, Message: "disk"})
		if m.Kind != c.kind || m.Status != int32(c.status) || m.Message != "disk" || m.Kind.String() != c.name {
			t.Errorf("status %d: %+v (%s)", c.status, m, m.Kind)
		}
		// The text of a wrapped error maps the same way (errors.As through fmt.Errorf %w).
		if w := MapError(fmt.Errorf("wrapped: %w", &dgcore.Error{Status: c.status, Message: "disk"})); w != m {
			t.Errorf("wrapped %d: %+v != %+v", c.status, w, m)
		}
	}
	// Errors that did not come from a dg_* call.
	d := MapError(dgcore.ErrDestroyed)
	if d.Kind != domain.ErrInvalidState || d.Status != 2 || d.Message != "engine has been shut down" {
		t.Errorf("destroyed: %+v", d)
	}
	o := MapError(dgcore.ErrNotLoaded)
	if o.Kind != domain.ErrOther || o.Status != 0 || !strings.Contains(o.Message, "not loaded") {
		t.Errorf("not loaded: %+v", o)
	}
	var e error = result(&dgcore.Error{Status: dgcore.ErrNotFound, Message: "m"})
	var ee domain.EngineError
	if !errors.As(e, &ee) || ee.Kind != domain.ErrNotFound {
		t.Errorf("result() = %v", e)
	}
	if result(nil) != nil {
		t.Error("result(nil) must be a nil error, not a typed nil")
	}
}

// Rust: map.rs::account_config_carries_everything_and_password_only_when_given
// Parity: ENG-029, ENG-030, ENG-031.
func TestAccountConfigCarriesEverythingAndPasswordOnlyWhenGiven(t *testing.T) {
	c := domain.NewAccountConfiguration("1003", "127.0.0.1:5060")
	c.DisplayName = domain.Some("Desk")
	c.AuthUsername = domain.Some("auth")
	c.OutboundProxy = domain.Some("sip:proxy")
	c.Transport = domain.TransportTCP
	c.Srtp = domain.SrtpMandatory
	c.SrtpAllowInsecureSignaling = true
	c.RegistrationExpirySeconds = 300
	c.RegisterOnAdd = false
	c.UUID = domain.Some(domain.UUIDFromUint64(0xABCD))
	a := accountConfig(c, domain.SomeSecret("pw"))
	if a.Username != "1003" || a.Domain != "127.0.0.1:5060" || a.DisplayName != "Desk" || a.AuthUsername != "auth" || a.OutboundProxy != "sip:proxy" {
		t.Errorf("strings: %+v", a)
	}
	if a.Transport != dgcore.TransportTCP || a.SRTP != dgcore.SRTPMandatory {
		t.Errorf("transport/srtp: %+v", a)
	}
	if !a.SRTPAllowInsecureSignaling || a.RegisterOnAdd || a.RegExpirySec != 300 {
		t.Errorf("flags: %+v", a)
	}
	if a.UUID != "00000000-0000-0000-0000-00000000abcd" || a.Password != "pw" {
		t.Errorf("uuid/password: %q %q", a.UUID, "…")
	}
	if strings.Contains(fmt.Sprintf("%v %+v %#v", a, a, a), "pw\"") || strings.Contains(fmt.Sprintf("%v", a), "Password:\"pw") {
		t.Error("the binding must redact the password when formatted")
	}
	if accountConfig(c, domain.NoSecret()).Password != "" {
		t.Error("no password was given")
	}
	// An unknown transport / srtp value survives the round trip.
	c.Transport, c.Srtp = domain.TransportFromRaw(9), domain.SrtpModeFromRaw(8)
	if a := accountConfig(c, domain.NoSecret()); a.Transport != 9 || a.SRTP != 8 {
		t.Errorf("unknown raw values lost: %+v", a)
	}
	// Defaults: UUID absent -> "".
	if accountConfig(domain.NewAccountConfiguration("u", "d"), domain.NoSecret()).UUID != "" {
		t.Error("absent uuid must stay empty")
	}
}

// Rust: map.rs::saved_accounts_round_trip
// Parity: ENG-048, ENG-049.
func TestSavedAccountsRoundTrip(t *testing.T) {
	s := domain.NewSavedAccount("1003", "pbx:5061")
	s.UUID = domain.Some(domain.UUID{0x12, 0x34, 0x56, 0x78, 0x9a, 0xbc, 0x4d, 0xef, 0x81, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef})
	s.DisplayName = domain.Some("Office")
	s.Transport = domain.TransportTLS
	s.Srtp = domain.SrtpOptional
	s.RegistrationExpiry = 600
	s.Enabled = false
	s.SortOrder = 3
	s.CreatedAt = domain.Some(domain.Timestamp(1_700_000_000_123))
	b := savedToBinding(s)
	if b.UUID != "12345678-9abc-4def-8123-456789abcdef" || b.CreatedAt.UnixMilli() != 1_700_000_000_123 {
		t.Fatalf("binding form: %+v", b)
	}
	if back := savedFromBinding(b); back != s {
		t.Fatalf("round trip:\n got %+v\nwant %+v", back, s)
	}
	bad := savedToBinding(s)
	bad.UUID = "not-a-uuid"
	if savedFromBinding(bad).UUID.IsSome() {
		t.Error("an unparsable uuid must leave the uuid absent")
	}
	// Timestamps: only > 0 are written; zero/negative are absent both ways.
	z := domain.NewSavedAccount("u", "d")
	z.CreatedAt = domain.Some(domain.Timestamp(0))
	z.UpdatedAt = domain.Some(domain.Timestamp(-5))
	if bz := savedToBinding(z); !bz.CreatedAt.IsZero() || !bz.UpdatedAt.IsZero() {
		t.Errorf("non-positive timestamps must not be written: %+v", bz)
	}
}

// Rust: map.rs::history_devices_selection_and_stats
// Parity: ENG-027, ENG-045, ENG-051, ENG-053, ENG-054.
func TestHistoryDevicesSelectionAndStats(t *testing.T) {
	h := dgcore.HistoryEntry{ID: 9, Direction: 0, Answered: true, SRTP: true, EndSIPStatus: 200,
		StartedAt: time.UnixMilli(1_000), AnsweredAt: time.UnixMilli(2_000), EndedAt: time.UnixMilli(5_500), Duration: 3500 * time.Millisecond,
		RemoteURI: "sip:600@h", RemoteDisplay: "Echo", AccountUUID: "00000000-0000-0000-0000-00000000abcd", AccountLabel: "1003@h", EndReason: "Normal", Codec: "opus/48000"}
	m := history(h)
	if m.ID != 9 || !m.Answered || !m.Srtp || m.EndSipStatus != 200 {
		t.Errorf("%+v", m)
	}
	if m.StartedAt != domain.Some(domain.Timestamp(1_000)) || m.EndedAt != domain.Some(domain.Timestamp(5_500)) || m.AnsweredAt != domain.Some(domain.Timestamp(2_000)) {
		t.Errorf("timestamps: %+v", m)
	}
	if m.DurationSecs != 3.5 || m.AccountUUID != domain.Some(domain.UUIDFromUint64(0xabcd)) || m.RemoteDisplay != "Echo" || m.Codec != "opus/48000" {
		t.Errorf("%+v", m)
	}
	if e := history(dgcore.HistoryEntry{}); e.StartedAt.IsSome() || e.AccountUUID.IsSome() || e.DurationSecs != 0 {
		t.Errorf("empty row: %+v", e)
	}
	d := device(dgcore.AudioDevice{ID: 2, Name: "Mic", Driver: "CoreAudio", InputChannels: 1, IsDefaultInput: true})
	if d.ID != 2 || d.Name != "Mic" || d.InputChannels != 1 || !d.IsDefaultInput || d.IsDefaultOutput || d.Driver != "CoreAudio" {
		t.Errorf("%+v", d)
	}
	for _, s := range []domain.AudioDeviceSelection{domain.SystemDefaultSelection(), domain.DeviceSelection(4), domain.DeviceSelection(0)} {
		if got := selectionFromBinding(selectionToBinding(s)); got != s {
			t.Errorf("selection %v round-tripped to %v", s, got)
		}
	}
	if selectionToBinding(domain.SystemDefaultSelection()) != dgcore.DeviceDefault || selectionFromBinding(-5) != domain.DeviceSelection(-5) {
		t.Error("-1 is the default; other negative ids are kept (the core refuses them)")
	}
	st := statistics(dgcore.CallStats{DurationMs: 1, RxPackets: 2, TxPackets: 3, RxLost: 4, RxJitterUsec: 5, RttUsec: 6})
	if st.DurationMs != 1 || st.RxPackets != 2 || st.TxPackets != 3 || st.RxLost != 4 || st.RxJitterMicroseconds != 5 || st.RttMicroseconds != 6 {
		t.Errorf("%+v", st)
	}
	for _, a := range []domain.Availability{domain.AvailabilityAvailable, domain.AvailabilityBusy, domain.AvailabilityAway, domain.AvailabilityDoNotDisturb} {
		if int32(availability(a)) != int32(a) {
			t.Errorf("availability %v -> %d", a, availability(a))
		}
	}
}
