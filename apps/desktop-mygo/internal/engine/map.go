package engine

// Pure conversions between the dgcore binding types and the app's domain types (port of map.rs). No engine
// needed. Every enum is converted through its raw value, so a value from a newer core survives as an
// unknown value instead of being dropped.

import (
	"errors"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/dgcore"
)

// ErrorShutDown is the message of the error of every call on a shut-down engine (the Rust binding's
// `Error::shut_down`: InvalidState, "engine has been shut down").
const ErrorShutDown = "engine has been shut down"

// MapError converts a binding error to domain.EngineError{Kind, Status, Message}; Status is the core's
// dg_status, Message the core's detail text.
//
// Errors that did not come from a dg_* call: dgcore.ErrDestroyed is the Rust shut_down error (status 2,
// "engine has been shut down"); anything else (library not loaded, ...) has no Rust analogue and becomes
// ErrOther (Status 0) with the error's text.
func MapError(err error) domain.EngineError {
	var ce *dgcore.Error
	switch {
	case errors.As(err, &ce):
		return domain.EngineErrorFromStatus(int32(ce.Status), ce.Message)
	case errors.Is(err, dgcore.ErrDestroyed):
		return domain.EngineErrorFromStatus(int32(dgcore.ErrInvalidState), ErrorShutDown)
	}
	return domain.NewEngineError(domain.ErrOther, err.Error())
}

// result turns a binding error into the app's error (nil stays nil: never a typed-nil error value).
func result(err error) error {
	if err == nil {
		return nil
	}
	return MapError(err)
}

func timestamp(t time.Time) domain.Option[domain.Timestamp] {
	if t.IsZero() || t.UnixMilli() < 0 {
		return domain.None[domain.Timestamp]()
	}
	return domain.Some(domain.Timestamp(t.UnixMilli()))
}

// systemTime is Rust `system_time`: only a timestamp > 0 becomes a time.
func systemTime(t domain.Option[domain.Timestamp]) time.Time {
	if ts, ok := t.Get(); ok && ts > 0 {
		return time.UnixMilli(int64(ts))
	}
	return time.Time{}
}

// IsOverflow reports dgcore's in-band overflow marker (events were lost): it is not a core event and is
// never mapped; the pump turns it into Sink.Resync.
func IsOverflow(e dgcore.Event) bool { return e.Type == dgcore.EventOverflow }

// MapEvent converts a binding event to the domain event, by value, keeping raw values. The binding's
// RegNone is Unregistered (same raw value 0). An event type this adapter does not know is
// UnknownEvent{TypeID: type}. push_token is dropped (as in Rust). The overflow marker must be intercepted
// with IsOverflow before: mapped here it would be UnknownEvent{-1}, the Rust wildcard arm.
func MapEvent(e dgcore.Event) domain.Event {
	switch e.Type {
	case dgcore.EventPresence:
		return domain.NewPresenceEvent(domain.PresenceID(e.PresenceID), domain.AccountID(e.AccountID),
			domain.PresenceStateFromRaw(e.PresenceState), e.RemoteURI, e.SIPStatus, e.Reason)
	case dgcore.EventRegState:
		return domain.NewRegistrationEvent(domain.AccountID(e.AccountID), domain.RegistrationStateFromRaw(int32(e.RegState)), e.SIPStatus, e.Reason)
	case dgcore.EventCallState:
		return domain.NewCallStateEvent(domain.CallID(e.CallID), domain.AccountID(e.AccountID), domain.CallStateFromRaw(e.CallState),
			domain.CallDirectionFromRaw(e.Direction), e.RemoteURI, e.SIPStatus, e.Reason)
	case dgcore.EventCallMedia:
		return domain.NewCallMediaEvent(domain.CallID(e.CallID), domain.MediaStateFromRaw(e.MediaState), e.SRTPActive, e.Codec)
	case dgcore.EventDTMF:
		return domain.NewDtmfEvent(domain.CallID(e.CallID), rune(e.DTMFDigit))
	case dgcore.EventAudioDevicesChged:
		return domain.NewAudioDevicesChangedEvent()
	case dgcore.EventCallTransfer:
		return domain.NewCallTransferEvent(domain.AccountID(e.AccountID), domain.CallID(e.CallID),
			domain.TransferStateFromRaw(e.TransferState), e.SIPStatus, e.Reason)
	case dgcore.EventHistoryChanged:
		return domain.NewHistoryChangedEvent()
	case dgcore.EventAudioState:
		return domain.NewAudioStateEvent(domain.AudioStateFromRaw(e.AudioState), e.Reason)
	case dgcore.EventCallRecording:
		return domain.NewCallRecordingEvent(domain.CallID(e.CallID), domain.RecordingStateFromRaw(e.RecordingState),
			uint64(e.RecordingDurationMs), e.RecordingPath, e.Reason)
	}
	return domain.NewUnknownEvent(int32(e.Type))
}

// accountConfig is the engine account configuration. The password goes into the binding struct only for
// the duration of AddAccount (the binding zeroes its byte copy afterwards); None gives no password.
func accountConfig(c domain.AccountConfiguration, password domain.Option[domain.Secret]) dgcore.AccountConfig {
	a := dgcore.AccountConfig{
		DisplayName: c.DisplayName.UnwrapOr(""), Username: c.Username, Domain: c.Domain, AuthUsername: c.AuthUsername.UnwrapOr(""),
		Password: domain.RevealOr(password, ""), OutboundProxy: c.OutboundProxy.UnwrapOr(""),
		Transport: dgcore.Transport(c.Transport.Raw()), SRTP: dgcore.SRTPMode(c.Srtp.Raw()),
		SRTPAllowInsecureSignaling: c.SrtpAllowInsecureSignaling, RegExpirySec: c.RegistrationExpirySeconds,
		RegisterOnAdd: c.RegisterOnAdd,
	}
	if u, ok := c.UUID.Get(); ok {
		a.UUID = u.String()
	}
	return a
}

func savedToBinding(s domain.SavedAccount) dgcore.SavedAccount {
	b := dgcore.SavedAccount{
		DisplayName: s.DisplayName.UnwrapOr(""), Username: s.Username, Domain: s.Domain, AuthUsername: s.AuthUsername.UnwrapOr(""),
		OutboundProxy: s.OutboundProxy.UnwrapOr(""), Transport: dgcore.Transport(s.Transport.Raw()), SRTP: dgcore.SRTPMode(s.Srtp.Raw()),
		SRTPAllowInsecureSignaling: s.SrtpAllowInsecureSignaling, RegExpirySec: s.RegistrationExpiry, Enabled: s.Enabled,
		SortOrder: s.SortOrder, CreatedAt: systemTime(s.CreatedAt), UpdatedAt: systemTime(s.UpdatedAt),
	}
	if u, ok := s.UUID.Get(); ok {
		b.UUID = u.String()
	}
	return b
}

func someNonEmpty(s string) domain.Option[string] {
	if s == "" {
		return domain.None[string]()
	}
	return domain.Some(s)
}

// savedFromBinding: a row whose uuid does not parse keeps no uuid (the storage layer then skips it as unusable).
func savedFromBinding(b dgcore.SavedAccount) domain.SavedAccount {
	return domain.SavedAccount{
		UUID: domain.ParseUUID(b.UUID), DisplayName: someNonEmpty(b.DisplayName), Username: b.Username, Domain: b.Domain,
		AuthUsername: someNonEmpty(b.AuthUsername), OutboundProxy: someNonEmpty(b.OutboundProxy),
		Transport: domain.TransportFromRaw(int32(b.Transport)), Srtp: domain.SrtpModeFromRaw(int32(b.SRTP)),
		SrtpAllowInsecureSignaling: b.SRTPAllowInsecureSignaling, RegistrationExpiry: b.RegExpirySec, Enabled: b.Enabled,
		SortOrder: b.SortOrder, CreatedAt: timestamp(b.CreatedAt), UpdatedAt: timestamp(b.UpdatedAt),
	}
}

func history(h dgcore.HistoryEntry) domain.HistoryEntry {
	return domain.HistoryEntry{
		ID: h.ID, Direction: domain.CallDirectionFromRaw(h.Direction), Answered: h.Answered, Missed: h.Missed, Srtp: h.SRTP,
		EndSipStatus: h.EndSIPStatus, StartedAt: timestamp(h.StartedAt), AnsweredAt: timestamp(h.AnsweredAt), EndedAt: timestamp(h.EndedAt),
		DurationSecs: h.Duration.Seconds(), RemoteURI: h.RemoteURI, RemoteDisplay: h.RemoteDisplay,
		AccountUUID: domain.ParseUUID(h.AccountUUID), AccountLabel: h.AccountLabel, EndReason: h.EndReason, Codec: h.Codec,
		RecordingStatus: domain.RecordingStateFromRaw(h.RecordingStatus), RecordingDurationMs: uint64(h.RecordingDuration.Milliseconds()),
		RecordingPath: h.RecordingPath,
	}
}

func device(a dgcore.AudioDevice) domain.AudioDevice {
	return domain.AudioDevice{ID: a.ID, Name: a.Name, Driver: a.Driver, InputChannels: a.InputChannels,
		OutputChannels: a.OutputChannels, IsDefaultInput: a.IsDefaultInput, IsDefaultOutput: a.IsDefaultOutput}
}

func selectionFromBinding(v int32) domain.AudioDeviceSelection {
	if v == dgcore.DeviceDefault {
		return domain.SystemDefaultSelection()
	}
	return domain.DeviceSelection(v)
}

func selectionToBinding(s domain.AudioDeviceSelection) int32 {
	if id, ok := s.Device(); ok {
		return id
	}
	return dgcore.DeviceDefault
}

func statistics(s dgcore.CallStats) domain.CallStatistics {
	return domain.CallStatistics{DurationMs: s.DurationMs, RxPackets: s.RxPackets, TxPackets: s.TxPackets, RxLost: s.RxLost,
		RxJitterMicroseconds: s.RxJitterUsec, RttMicroseconds: s.RttUsec}
}

func availability(a domain.Availability) dgcore.Availability {
	switch a {
	case domain.AvailabilityBusy:
		return dgcore.AvailabilityBusy
	case domain.AvailabilityAway:
		return dgcore.AvailabilityAway
	case domain.AvailabilityDoNotDisturb:
		return dgcore.AvailabilityDoNotDisturb
	}
	return dgcore.AvailabilityAvailable
}
