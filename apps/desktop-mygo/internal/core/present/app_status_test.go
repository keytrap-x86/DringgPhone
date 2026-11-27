package present

import (
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
)

// Rust: app_status.rs::engine_line_for_every_status
func TestEngineLineForEveryStatus(t *testing.T) {
	p := EngineStatusPresentation(en, state.EngineStartingStatus())
	eq(t, p.Text, "Engine starting…")
	eq(t, p.Icon, SpinnerIcon())
	eq(t, EngineStatusPresentation(en, state.EngineRunningStatus()).Text, "Engine ready")
	eq(t, EngineStatusPresentation(en, state.EngineStoppedStatus()).Text, "Engine stopped")
	f := EngineStatusPresentation(en, state.EngineFailedStatus(domain.NewPresentableError("x", "boo\u202Em")))
	eq(t, f.Text, "Engine failed")
	eq(t, optStr(f.Detail), "Some(boom)", "the detail is sanitised")
}

// new (no Rust test): CORE-173 an engine error shows "Not available" with the sanitised error, no notice.
func TestStatusEngineErrorPill(t *testing.T) {
	s := state.NewAppState()
	p := state.NewAccountProfile(domain.NewStoredAccount(domain.UUIDFromUint64(1), "u", "d"))
	p.EngineError = domain.Some("bo\u202Eom\n")
	s.ProfileUpserted(p)
	st := AccountStatuses(en, s)[0]
	eq(t, st.Pill.Text, "Not available")
	eq(t, optStr(st.Pill.Detail), "Some(boom)")
	eq(t, st.Pill.Color, ColorStateError)
	isTrue(t, st.Notice.IsNone())
}

// new (no Rust test): CORE-172 password required beats an engine error; CORE-175 fallback is an unregistered pill.
func TestStatusPasswordRequiredAndFallback(t *testing.T) {
	s := state.NewAppState()
	pw := state.NewAccountProfile(domain.NewStoredAccount(domain.UUIDFromUint64(1), "u", "d"))
	pw.PasswordRequired = true
	pw.EngineError = domain.Some("x")
	s.ProfileUpserted(pw)
	s.ProfileUpserted(state.NewAccountProfile(domain.NewStoredAccount(domain.UUIDFromUint64(2), "v", "d")))
	st := AccountStatuses(en, s)
	eq(t, st[0].Pill.Text, "Password required")
	eq(t, optStr(st[0].Pill.Detail), "Some(Edit the account and enter its password.)")
	eq(t, st[0].Profile, domain.UUIDFromUint64(1))
	eq(t, st[1].Pill.Text, "Not registered")
	isTrue(t, st[1].Notice.IsNone())
	s.SetNetwork(platform.NetworkOffline)
	eq(t, AccountStatuses(en, s)[1].Pill.Text, "Not registered", "Unregistered stays offline")
}

// new (no Rust test): CORE-183 a Connecting call with a start time needs the ticker; an ended call does not.
func TestNeedsDurationTickerConnectingAndEnded(t *testing.T) {
	s := state.NewAppState()
	s.Calls[1] = domain.CallInfo{ID: 1, State: domain.CallConnecting, StartTime: domain.Some(t0)}
	isTrue(t, NeedsDurationTicker(s))
	s.Calls[1] = domain.CallInfo{ID: 1, State: domain.CallConnecting}
	isTrue(t, !NeedsDurationTicker(s), "no start time")
	s.Calls[1] = domain.CallInfo{ID: 1, State: domain.CallEnded, StartTime: domain.Some(t0)}
	isTrue(t, !NeedsDurationTicker(s))
}

// new: an out-of-range engine status kind shows the neutral "stopped" line.
func TestOutOfRangeEngineStatusIsStopped(t *testing.T) {
	bad := EngineStatusPresentation(en, state.EngineStatus{Kind: 99})
	want := EngineStatusPresentation(en, state.EngineStoppedStatus())
	eq(t, bad.Text, want.Text)
	eq(t, bad.Color, want.Color)
	eq(t, bad.Text, "Engine stopped")
}
