package domain

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/i18n"
)

// Rust: domain/ids.rs::uuid_round_trip_and_version_bits
// Parity: CORE-057, CORE-058, CORE-059.
func TestUuidRoundTripAndVersionBits(t *testing.T) {
	var ff [16]byte
	for i := range ff {
		ff[i] = 0xff
	}
	u := UUIDFromRandomBytes(ff)
	s := u.String()
	if len(s) != 36 {
		t.Fatalf("len %d", len(s))
	}
	if s[14:15] != "4" {
		t.Fatalf("version 4: %s", s)
	}
	if !strings.Contains("89ab", s[19:20]) {
		t.Fatalf("RFC 4122 variant: %s", s)
	}
	if got := ParseUUID(s); got != Some(u) {
		t.Fatalf("parse %v", got)
	}
	if got := ParseUUID(strings.ToUpper(s)); got != Some(u) {
		t.Fatalf("parse upper %v", got)
	}
	if got := ParseUUID(strings.ReplaceAll(s, "-", "")); got != Some(u) {
		t.Fatalf("parse plain %v", got)
	}
	for _, bad := range []string{"", "x", "1234", s[:35], s + "0", strings.ReplaceAll(s, "-", "_"), "zzzzzzzz-zzzz-zzzz-zzzz-zzzzzzzzzzzz"} {
		if got := ParseUUID(bad); got.IsSome() {
			t.Errorf("%q parsed as %v", bad, got)
		}
	}
}

// Rust: domain/enums.rs::raw_round_trip_keeps_unknown_values
// Parity: CORE-052.
func TestRawRoundTripKeepsUnknownValues(t *testing.T) {
	for r := int32(-3); r < 12; r++ {
		if CallStateFromRaw(r).Raw() != r || MediaStateFromRaw(r).Raw() != r || TransferStateFromRaw(r).Raw() != r ||
			AudioStateFromRaw(r).Raw() != r || TransportFromRaw(r).Raw() != r {
			t.Fatalf("round trip failed for %d", r)
		}
	}
	if CallStateFromRaw(5) != CallActive {
		t.Error("CallState 5")
	}
	if CallStateFromRaw(99).String() != "Unknown(99)" {
		t.Error("CallState 99")
	}
	if AudioStateFromRaw(3) != AudioFailed {
		t.Error("AudioState 3")
	}
	if TransferStateFromRaw(5) != TransferFailed {
		t.Error("TransferState 5")
	}
}

// Rust: domain/error.rs::presentable_error_mapping
// Parity: CORE-066, CORE-067, CORE-557.
func TestPresentableErrorMapping(t *testing.T) {
	loc := i18n.Localizer{}
	e := PresentableErrorFromEngine(loc, NewEngineError(ErrOther, "boom"), i18n.ActionAnswer)
	if e.Title != "Answer failed" {
		t.Errorf("title %q", e.Title)
	}
	if e.Code != Some(ErrOther) {
		t.Errorf("code %v", e.Code)
	}
	e = PresentableErrorFromEngine(loc, EngineErrorFromStatus(1, "invalid destination"), i18n.ActionPlaceCall)
	if e.Detail != "The value was rejected. invalid destination" {
		t.Errorf("detail %q", e.Detail)
	}
	e = PresentableErrorFromEngine(loc, EngineErrorFromStatus(7, ""), i18n.ActionHold)
	if e.Detail != "Audio setup failed." {
		t.Errorf("detail %q", e.Detail)
	}
	if ErrorKindFromRaw(100) != ErrInternal {
		t.Error("100")
	}
	if ErrorKindFromRaw(-5) != ErrorKindUnknown(-5) {
		t.Error("-5")
	}
}

// Rust: domain/stored.rs::round_trip_keeps_everything_and_has_no_password_field
// Parity: CORE-074.
func TestRoundTripKeepsEverythingAndHasNoPasswordField(t *testing.T) {
	a := NewStoredAccount(UUIDFromUint64(5), "1003", "pbx.example:5060")
	a.DisplayName = Some("Home")
	a.AuthUsername = Some("auth")
	a.OutboundProxy = Some("sip:proxy")
	a.Transport = StoredTCP
	a.Srtp = StoredSrtpMandatory
	a.RegistrationExpirySeconds = 300
	a.SrtpAllowInsecureSignaling = true
	a.Enabled = false
	a.HasPassword = true
	a.SortOrder = 7
	saved := a.Saved()
	if saved.UUID != Some(a.ID) {
		t.Error("uuid")
	}
	if saved.Transport != TransportTCP || saved.Srtp != SrtpMandatory || saved.SortOrder != 7 || saved.Enabled {
		t.Errorf("saved %+v", saved)
	}
	if !saved.SrtpAllowInsecureSignaling {
		t.Error("insecure flag")
	}
	if got := StoredAccountFromSaved(saved, true); got != Some(a) {
		t.Errorf("round trip: %v", got)
	}
	if strings.Contains(strings.ToLower(fmt.Sprintf("%+v", saved)), "password") {
		t.Error("saved account mentions a password")
	}
}

// Rust: domain/stored.rs::unknown_values_fail_closed
// Parity: CORE-075.
func TestUnknownValuesFailClosed(t *testing.T) {
	s := NewSavedAccount("u", "d")
	s.UUID = Some(UUIDFromUint64(1))
	s.Srtp = SrtpModeFromRaw(9)
	s.Transport = TransportFromRaw(9)
	a := StoredAccountFromSaved(s, false).Unwrap()
	if a.Srtp != StoredSrtpMandatory {
		t.Error("an unknown SRTP mode is never shown as off")
	}
	if a.Transport != StoredUDP {
		t.Error("unknown transport falls back to UDP")
	}
	s.UUID = None[UUID]()
	if StoredAccountFromSaved(s, false).IsSome() {
		t.Error("a row without uuid is unusable")
	}
}

// Rust: domain/stored.rs::configuration_links_history_by_uuid_and_register_follows_enabled
// Parity: CORE-072, CORE-073.
func TestConfigurationLinksHistoryByUuidAndRegisterFollowsEnabled(t *testing.T) {
	a := NewStoredAccount(UUIDFromUint64(9), "u", "d")
	a.Transport = StoredTCP
	a.Srtp = StoredSrtpOptional
	a.SrtpAllowInsecureSignaling = true
	a.Enabled = false
	c := a.Configuration()
	if c.Transport != TransportTCP || c.Srtp != SrtpOptional || c.UUID != Some(UUIDFromUint64(9)) {
		t.Errorf("config %+v", c)
	}
	if !c.SrtpAllowInsecureSignaling || c.RegisterOnAdd {
		t.Error("flags")
	}
	if a.Title() != "u@d" {
		t.Error("title")
	}
	a.DisplayName = Some("")
	if a.Title() != "u@d" {
		t.Error("an empty display name is no name")
	}
	a.DisplayName = Some("Work")
	if a.Title() != "Work" {
		t.Error("named title")
	}
}

// new (no Rust test): CORE-052/CORE-055/CORE-056 raw values and defaults.
func TestRawValuesAndDefaults(t *testing.T) {
	if TransportUDP != 0 || TransportTCP != 1 || TransportTLS != 2 || SrtpMandatory != 2 {
		t.Error("transport/srtp raw")
	}
	if RegistrationRegistered != 2 || CallEnded != 6 || DirectionIncoming != 1 || MediaRemoteHold != 3 {
		t.Error("state raw")
	}
	if TransferProgressing != 3 || AudioWaitingForSession != 5 {
		t.Error("transfer/audio raw")
	}
	var a Availability
	if a != AvailabilityAvailable {
		t.Error("Availability default is Available")
	}
	var p PresenceState
	if p != PresenceUnknown {
		t.Error("PresenceState default is Unknown")
	}
	for raw, want := range map[int32]PresenceState{0: PresenceUnknown, 1: PresenceAvailable, 2: PresenceBusy, 3: PresenceAway, 4: PresenceOffline, 5: PresenceRinging, 6: PresenceInCall, 7: PresenceUnknown, 99: PresenceUnknown, -1: PresenceUnknown} {
		if got := PresenceStateFromRaw(raw); got != want {
			t.Errorf("PresenceStateFromRaw(%d)=%v", raw, got)
		}
	}
}

// new (no Rust test): CORE-057/CORE-058 UUID parse positions and Debug form.
func TestUuidParseRejectsMisplacedHyphensAndDebugForm(t *testing.T) {
	good := "00000000-0000-4000-8000-000000000001"
	if ParseUUID(good) != Some(UUIDFromRandomBytes([16]byte{15: 1})) {
		t.Error("good form")
	}
	if ParseUUID("0000000-00000-4000-8000-000000000001").IsSome() {
		t.Error("hyphen at 7 and 13 is rejected")
	}
	if fmt.Sprintf("%#v", UUIDFromUint64(0xA)) != "Uuid(00000000-0000-0000-0000-00000000000a)" {
		t.Errorf("debug %#v", UUIDFromUint64(0xA))
	}
}

// new (no Rust test): CORE-060 timestamp arithmetic and saturation.
func TestTimestampArithmetic(t *testing.T) {
	if TimestampFromSecs(3) != 3000 || TimestampFromSecs(3).Millis() != 3000 {
		t.Error("from_secs")
	}
	if TimestampFromSecs(1).PlusSecs(1.5) != 2500 || TimestampFromSecs(1).PlusSecs(0.0019) != 1001 {
		t.Error("plus_secs truncates to milliseconds")
	}
	if Timestamp(math.MaxInt64-1).PlusSecs(10) != math.MaxInt64 || Timestamp(math.MinInt64+1).PlusSecs(-10) != math.MinInt64 {
		t.Error("saturation")
	}
	if TimestampFromSecs(1).PlusSecs(math.NaN()) != TimestampFromSecs(1) || TimestampFromSecs(1).PlusSecs(math.Inf(1)) != math.MaxInt64 {
		t.Error("NaN and infinity")
	}
	if TimestampFromSecs(5).SecsSince(TimestampFromSecs(7)) != -2.0 {
		t.Error("secs_since")
	}
}

// new (no Rust test): CORE-044 call helpers.
func TestCallInfoDerivedValues(t *testing.T) {
	var c CallInfo
	if c.DurationSecs(100).IsSome() || c.WasConnected() || c.IsEnded() || c.IsLocallyHeld() {
		t.Error("fresh call")
	}
	c.StartTime = Some(TimestampFromSecs(10))
	if c.DurationSecs(TimestampFromSecs(15)) != Some(5.0) {
		t.Error("running duration")
	}
	if c.DurationSecs(TimestampFromSecs(5)) != Some(0.0) {
		t.Error("clamped at 0")
	}
	c.EndTime = Some(TimestampFromSecs(12))
	if c.DurationSecs(TimestampFromSecs(99)) != Some(2.0) {
		t.Error("frozen at end")
	}
	c.Media = MediaLocalHold
	if !c.IsLocallyHeld() {
		t.Error("local hold")
	}
	c.Media = MediaActive
	c.HoldRequested = true
	if !c.IsLocallyHeld() {
		t.Error("hold requested")
	}
}

// new (no Rust test): CORE-030 transfer phase mapping and ordering.
func TestTransferPhaseMappingAndOrder(t *testing.T) {
	cases := map[TransferState]Option[TransferPhase]{
		TransferRequested:        Some(PhaseRequested),
		TransferAccepted:         Some(PhaseAccepted),
		TransferProgressing:      Some(PhaseProgress),
		TransferSucceeded:        Some(PhaseSucceeded),
		TransferFailed:           Some(PhaseFailed),
		TransferNotATransfer:     None[TransferPhase](),
		TransferStateFromRaw(42): None[TransferPhase](),
	}
	for st, want := range cases {
		if got := TransferPhaseFromState(st); got != want {
			t.Errorf("%v: %v", st, got)
		}
	}
	if !(PhaseRequested < PhaseAccepted && PhaseAccepted < PhaseProgress && PhaseProgress < PhaseSucceeded && PhaseSucceeded < PhaseFailed && PhaseFailed < PhaseOutcomeUnknown) {
		t.Error("phase order")
	}
	if !NewTransferProgress(PhaseProgress).IsInProgress() || NewTransferProgress(PhaseSucceeded).IsInProgress() || NewTransferProgress(PhaseOutcomeUnknown).IsInProgress() {
		t.Error("is_in_progress")
	}
}

// new (no Rust test): CORE-061/CORE-062/CORE-063/CORE-064 defaults and status predicates.
func TestDefaultsAndStatuses(t *testing.T) {
	c := NewAccountConfiguration("u", "d")
	if c.Transport != TransportUDP || c.Srtp != SrtpDisabled || !c.RegisterOnAdd || c.SrtpAllowInsecureSignaling || c.UUID.IsSome() || c.RegistrationExpirySeconds != 0 {
		t.Errorf("config defaults %+v", c)
	}
	s := NewSavedAccount("u", "d")
	if !s.Enabled || s.SortOrder != 0 || s.UUID.IsSome() || s.CreatedAt.IsSome() || s.Transport != TransportUDP {
		t.Errorf("saved defaults %+v", s)
	}
	if PersistenceUnknown().IsEnabled() || PersistenceDisabled().IsEnabled() || PersistenceUnavailable("p", "r").IsEnabled() || !PersistenceEnabled("p").IsEnabled() {
		t.Error("persistence is_enabled")
	}
	if TLSUnknown().IsAvailable() || TLSUnavailable("x").IsAvailable() || !TLSAvailable().IsAvailable() {
		t.Error("tls is_available")
	}
}

// new (no Rust test): CORE-065/CORE-068 error display and engine_not_running.
func TestEngineErrorDisplayAndNotRunning(t *testing.T) {
	var err error = EngineErrorFromStatus(6, "boom")
	if err.Error() != "Sip(6): boom" {
		t.Errorf("display %q", err.Error())
	}
	var ee EngineError
	if !errors.As(err, &ee) || ee.Kind != ErrSip {
		t.Error("errors.As")
	}
	if NewEngineError(ErrOther, "x").Error() != "Other(0): x" || EngineErrorFromStatus(-5, "y").Error() != "Unknown(-5)(-5): y" {
		t.Error("other/unknown display")
	}
	p := EngineNotRunning(i18n.Localizer{}, i18n.ActionPlaceCall)
	if p.Title != "Place call failed" || p.Detail != "The phone engine is not running." || p.Code.IsSome() {
		t.Errorf("%+v", p)
	}
}

// new (no Rust test): CORE-069/CORE-070 stored transport and srtp labels and ids.
func TestStoredLabels(t *testing.T) {
	var labels []string
	for _, tr := range AllStoredTransports() {
		labels = append(labels, tr.Label())
	}
	if strings.Join(labels, ",") != "UDP,TCP,TLS" {
		t.Error(labels)
	}
	var ids, names []string
	for _, s := range AllStoredSrtp() {
		ids = append(ids, s.IDStr())
		names = append(names, s.Label(i18n.Localizer{}))
	}
	if strings.Join(ids, ",") != "off,optional,mandatory" || strings.Join(names, ",") != "Off,Optional,Mandatory" {
		t.Error(ids, names)
	}
}
