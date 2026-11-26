package domain

import (
	"testing"

	"dringgphone/desktop/internal/core/i18n"
)

// CORE-053, CORE-054: the raw integer of every value of every core enum.
func TestParityARawValuesOfEveryEnum(t *testing.T) {
	check := func(name string, got, want int32) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %d, want %d", name, got, want)
		}
	}
	check("TransportUDP", TransportUDP.Raw(), 0)
	check("TransportTCP", TransportTCP.Raw(), 1)
	check("TransportTLS", TransportTLS.Raw(), 2)
	check("SrtpDisabled", SrtpDisabled.Raw(), 0)
	check("SrtpOptional", SrtpOptional.Raw(), 1)
	check("SrtpMandatory", SrtpMandatory.Raw(), 2)
	check("RegistrationUnregistered", RegistrationUnregistered.Raw(), 0)
	check("RegistrationInProgress", RegistrationInProgress.Raw(), 1)
	check("RegistrationRegistered", RegistrationRegistered.Raw(), 2)
	check("RegistrationFailed", RegistrationFailed.Raw(), 3)
	check("CallIdle", CallIdle.Raw(), 0)
	check("CallDialing", CallDialing.Raw(), 1)
	check("CallIncoming", CallIncoming.Raw(), 2)
	check("CallRinging", CallRinging.Raw(), 3)
	check("CallConnecting", CallConnecting.Raw(), 4)
	check("CallActive", CallActive.Raw(), 5)
	check("CallEnded", CallEnded.Raw(), 6)
	check("DirectionOutgoing", int32(DirectionOutgoing), 0)
	check("DirectionIncoming", int32(DirectionIncoming), 1)
	check("MediaInactive", MediaInactive.Raw(), 0)
	check("MediaActive", MediaActive.Raw(), 1)
	check("MediaLocalHold", MediaLocalHold.Raw(), 2)
	check("MediaRemoteHold", MediaRemoteHold.Raw(), 3)
	check("MediaError", MediaError.Raw(), 4)
	check("TransferNotATransfer", TransferNotATransfer.Raw(), 0)
	check("TransferRequested", TransferRequested.Raw(), 1)
	check("TransferAccepted", TransferAccepted.Raw(), 2)
	check("TransferProgressing", TransferProgressing.Raw(), 3)
	check("TransferSucceeded", TransferSucceeded.Raw(), 4)
	check("TransferFailed", TransferFailed.Raw(), 5)
	check("AudioNotAnAudioState", AudioNotAnAudioState.Raw(), 0)
	check("AudioOpening", AudioOpening.Raw(), 1)
	check("AudioOpen", AudioOpen.Raw(), 2)
	check("AudioFailed", AudioFailed.Raw(), 3)
	check("AudioClosed", AudioClosed.Raw(), 4)
	check("AudioWaitingForSession", AudioWaitingForSession.Raw(), 5)
	if AvailabilityAvailable != 0 || AvailabilityBusy != 1 || AvailabilityAway != 2 || AvailabilityDoNotDisturb != 3 {
		t.Error("Availability order")
	}
}

// CORE-065: the error kind decode of every status and the Display form.
func TestParityAErrorKindDecode(t *testing.T) {
	for raw, want := range map[int32]ErrorKind{1: ErrInvalidArgument, 2: ErrInvalidState, 3: ErrNotFound, 4: ErrAlreadyExists,
		5: ErrAbiMismatch, 6: ErrSip, 7: ErrMedia, 8: ErrStorage, 9: ErrLimit, 100: ErrInternal} {
		if got := ErrorKindFromRaw(raw); got != want {
			t.Errorf("%d: %v", raw, got)
		}
	}
	if k := ErrorKindFromRaw(42); k != ErrorKindUnknown(42) || k.String() != "Unknown(42)" {
		t.Errorf("unknown: %v", k)
	}
	if got := EngineErrorFromStatus(9, "m").Error(); got != "Limit(9): m" {
		t.Errorf("display %q", got)
	}
}

// CORE-066, CORE-067, CORE-557: the detail hint of every kind, the space-joined engine message, the title and the code.
func TestParityAPresentableErrorHints(t *testing.T) {
	loc := i18n.Localizer{}
	for _, c := range []struct {
		kind ErrorKind
		want string
	}{
		{ErrInvalidArgument, "The value was rejected."},
		{ErrInvalidState, "The phone engine is not in a state that allows this."},
		{ErrNotFound, "The account or call no longer exists."},
		{ErrAlreadyExists, "Another phone engine is already running."},
		{ErrSip, "The SIP request failed."},
		{ErrMedia, "Audio setup failed."},
		{ErrStorage, "The phone engine reported an error."},
		{ErrOther, "The phone engine reported an error."},
		{ErrorKindUnknown(77), "The phone engine reported an error."},
	} {
		p := PresentableErrorFromEngine(loc, NewEngineError(c.kind, ""), i18n.ActionHold)
		if p.Detail != c.want || p.Code != Some(c.kind) || p.Title != "Hold failed" {
			t.Errorf("%v: %+v", c.kind, p)
		}
		if p := PresentableErrorFromEngine(loc, NewEngineError(c.kind, "why"), i18n.ActionHold); p.Detail != c.want+" why" {
			t.Errorf("%v with message: %q", c.kind, p.Detail)
		}
	}
}

// CORE-071, CORE-074: StoredAccount::new defaults and a saved row without timestamps and password.
func TestParityAStoredAccountDefaultsAndSaved(t *testing.T) {
	a := NewStoredAccount(UUIDFromUint64(1), "u", "d")
	if a.Transport != StoredUDP || a.Srtp != StoredSrtpDisabled || a.RegistrationExpirySeconds != 0 || a.SrtpAllowInsecureSignaling ||
		!a.Enabled || a.HasPassword || a.SortOrder != 0 || a.DisplayName.IsSome() || a.AuthUsername.IsSome() || a.OutboundProxy.IsSome() {
		t.Errorf("defaults %+v", a)
	}
	s := a.Saved()
	if s.CreatedAt.IsSome() || s.UpdatedAt.IsSome() {
		t.Errorf("created/updated must be absent: %+v", s)
	}
}

// CORE-075: every transport and SRTP value of a saved row maps; unknown ones fail closed.
func TestParityAFromSavedMapping(t *testing.T) {
	for tr, want := range map[Transport]StoredTransport{TransportUDP: StoredUDP, TransportTCP: StoredTCP, TransportTLS: StoredTLS, TransportFromRaw(9): StoredUDP} {
		s := NewSavedAccount("u", "d")
		s.UUID = Some(UUIDFromUint64(1))
		s.Transport = tr
		if got := StoredAccountFromSaved(s, false).Unwrap().Transport; got != want {
			t.Errorf("transport %v: %v", tr, got)
		}
	}
	for m, want := range map[SrtpMode]StoredSrtp{SrtpDisabled: StoredSrtpDisabled, SrtpOptional: StoredSrtpOptional, SrtpMandatory: StoredSrtpMandatory, SrtpModeFromRaw(-1): StoredSrtpMandatory} {
		s := NewSavedAccount("u", "d")
		s.UUID = Some(UUIDFromUint64(1))
		s.Srtp = m
		if got := StoredAccountFromSaved(s, false).Unwrap().Srtp; got != want {
			t.Errorf("srtp %v: %v", m, got)
		}
	}
}
