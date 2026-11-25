package present

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
)

// testAccountTitleIn is Rust `intents::account_title_in` (the seam of IncomingBanner), re-implemented for the tests:
// the title of the saved profile linked to the call's account, else the engine account's.
func testAccountTitleIn(s *state.AppState, c domain.CallInfo) domain.Option[string] {
	aid, ok := c.Account.Get()
	if !ok {
		return domain.None[string]()
	}
	for _, p := range s.Profiles {
		if p.EngineID == domain.Some(aid) {
			return domain.Some(p.Settings.Title())
		}
	}
	if a, ok := s.Accounts[aid]; ok {
		if cfg, ok := a.Config.Get(); ok {
			return domain.Some(cfg.Title())
		}
	}
	return domain.None[string]()
}

// rig is the fixture standing for Rust `intents::testkit::Rig`: a state folded with the reducer (the intents package
// is not imported here).
type rig struct{ s *state.AppState }

func newRig() *rig { return &rig{s: state.NewAppState()} }

func (r *rig) send(e domain.Event) { r.s = state.Reduce(r.s, e, t0) }

// save is `store.save_account(a, Some("pw"))`: the profile linked to the engine account 1, which the engine knows.
func (r *rig) save(a domain.StoredAccount) {
	r.s.ProfileUpserted(state.AccountProfileWithEngine(a, accT))
	r.s.AccountAdded(accT, state.AccountSummaryFromConfig(a.Configuration()))
}

func (r *rig) reg(st domain.RegistrationState, sip int32, reason string) {
	r.send(domain.RegistrationEvent{Account: accT, State: st, SipStatus: sip, Reason: reason})
}

func incomingEv(call domain.CallID, uri string) domain.Event {
	return domain.CallStateEvent{Call: call, Account: accT, State: domain.CallIncoming, Direction: domain.DirectionIncoming, RemoteURI: uri}
}

func endedEv(call domain.CallID) domain.Event {
	return domain.CallStateEvent{Call: call, Account: accT, State: domain.CallEnded, Direction: domain.DirectionIncoming, RemoteURI: "sip:a@x", SipStatus: 487}
}

// Rust: app_status.rs::statuses_follow_registration_and_show_notice_actions
func TestStatusesFollowRegistrationAndShowNoticeActions(t *testing.T) {
	r := newRig()
	eq(t, len(AccountStatuses(en, r.s)), 0)
	a := domain.NewStoredAccount(domain.UUIDFromUint64(7), "1003", "pbx")
	r.save(a)
	st := AccountStatuses(en, r.s)
	eq(t, st[0].Title, "1003@pbx")
	eq(t, st[0].Pill.Text, "Not registered")
	r.reg(domain.RegistrationInProgress, 0, "")
	eq(t, AccountStatuses(en, r.s)[0].Pill.Text, "Registering…")
	r.reg(domain.RegistrationFailed, 403, "Forbidden")
	st = AccountStatuses(en, r.s)
	eq(t, st[0].Pill.Text, "Failed: 403")
	eq(t, st[0].Notice.Unwrap().Text, "Sign-in rejected — check the username and password")
	r.reg(domain.RegistrationRegistered, 200, "OK")
	st = AccountStatuses(en, r.s)
	eq(t, st[0].Pill.Text, "Registered")
	isTrue(t, st[0].Notice.IsNone() && st[0].Enabled)
}

// Rust: app_status.rs::incoming_attention_raises_per_new_ringing_call_and_releases_when_none_rings
func TestIncomingAttentionRaisesPerNewRingingCallAndReleasesWhenNoneRings(t *testing.T) {
	r := newRig()
	s0 := r.s
	eq(t, IncomingAttentionBetween(s0, s0), AttentionUnchanged)
	r.send(incomingEv(1, "sip:a@x"))
	s1 := r.s
	eq(t, IncomingAttentionBetween(s0, s1), AttentionRaise)
	eq(t, IncomingAttentionBetween(s1, s1), AttentionUnchanged, "still ringing: no repeated raise")
	r.send(incomingEv(2, "sip:b@x"))
	s2 := r.s
	eq(t, IncomingAttentionBetween(s1, s2), AttentionRaise, "a second ringing call raises again")
	r.send(endedEv(1))
	s3 := r.s
	eq(t, IncomingAttentionBetween(s2, s3), AttentionUnchanged, "one still rings")
	r.send(endedEv(2))
	s4 := r.s
	eq(t, IncomingAttentionBetween(s3, s4), AttentionRelease)
	eq(t, IncomingAttentionBetween(s4, s4), AttentionUnchanged)
}

// Rust: app_status.rs::account_title_is_sanitised
func TestAccountTitleIsSanitised(t *testing.T) {
	r := newRig()
	a := domain.NewStoredAccount(domain.UUIDFromUint64(8), "10‮03", "pbx")
	a.DisplayName = domain.Some("Of\x07fice")
	r.save(a)
	title := AccountStatuses(en, r.s)[0].Title
	isTrue(t, !hasAnyRune(title, func(c rune) bool { return c == '‮' || c == '\x07' }), title)
}

// Rust: app_status.rs::engine_line_for_every_status
func TestEngineLineForEveryStatus(t *testing.T) {
	p := EngineStatusPresentation(en, state.EngineStartingStatus())
	eq(t, p.Text, "Engine starting…")
	eq(t, p.Icon, SpinnerIcon())
	eq(t, EngineStatusPresentation(en, state.EngineRunningStatus()).Text, "Engine ready")
	eq(t, EngineStatusPresentation(en, state.EngineStoppedStatus()).Text, "Engine stopped")
	f := EngineStatusPresentation(en, state.EngineFailedStatus(domain.NewPresentableError("x", "boo‮m")))
	eq(t, f.Text, "Engine failed")
	eq(t, optStr(f.Detail), "Some(boom)", "the detail is sanitised")
}

// Rust: app_status.rs::calls_tab_title_banner_and_ticker
func TestCallsTabTitleBannerAndTicker(t *testing.T) {
	r := newRig()
	eq(t, CallsTabTitle(en, r.s), "Calls")
	isTrue(t, IncomingBanner(en, r.s, testAccountTitleIn).IsNone())
	isTrue(t, !NeedsDurationTicker(r.s))
	r.send(incomingEv(3, "\"Bob\" <sip:200@pbx>"))
	eq(t, CallsTabTitle(en, r.s), "Calls (1)")
	b := IncomingBanner(en, r.s, testAccountTitleIn).Unwrap()
	eq(t, b.Call, domain.CallID(3))
	eq(t, b.Announcement, "Incoming call from Bob")
	eq(t, b.Caller, "Bob")
	eq(t, b.URI, "200@pbx")
	isTrue(t, !NeedsDurationTicker(r.s), "a ringing call has no running duration")
	r.send(domain.CallStateEvent{Call: 4, Account: accT, State: domain.CallActive, Direction: domain.DirectionOutgoing, RemoteURI: "sip:600@pbx"})
	eq(t, CallsTabTitle(en, r.s), "Calls (2)")
	eq(t, IncomingBanner(en, r.s, testAccountTitleIn).Unwrap().Call, domain.CallID(3), "the ringing call, not the active one")
	isTrue(t, NeedsDurationTicker(r.s), "an active call with a start time ticks")
	isTrue(t, CallDurationText(r.s.Calls[4], t0).IsSome())
	eq(t, optStr(CallDurationText(r.s.Calls[3], t0)), "None")
}

// Rust: app_status.rs::banner_text_is_sanitised
func TestBannerTextIsSanitised(t *testing.T) {
	r := newRig()
	r.send(incomingEv(5, "\"Ev‮il\x07\" <sip:200@pbx>"))
	b := IncomingBanner(en, r.s, testAccountTitleIn).Unwrap()
	eq(t, b.Caller, "Evil")
	isTrue(t, !strings.ContainsRune(b.URI, '‮') && !strings.ContainsRune(b.Announcement, '\x07'))
}

// new (no Rust test): CORE-173 an engine error shows "Not available" with the sanitised error, no notice.
func TestStatusEngineErrorPill(t *testing.T) {
	s := state.NewAppState()
	p := state.NewAccountProfile(domain.NewStoredAccount(domain.UUIDFromUint64(1), "u", "d"))
	p.EngineError = domain.Some("bo‮om\n")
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

// new (no Rust test): CORE-180 the banner names the account (sanitised) when the seam knows it; a nil seam means none.
func TestIncomingBannerAccountTitle(t *testing.T) {
	r := newRig()
	a := domain.NewStoredAccount(domain.UUIDFromUint64(7), "1003", "pbx")
	a.DisplayName = domain.Some("Wo‮rk")
	r.save(a)
	r.send(incomingEv(3, "sip:200@pbx"))
	eq(t, optStr(IncomingBanner(en, r.s, testAccountTitleIn).Unwrap().Account), "Some(Work)")
	eq(t, optStr(IncomingBanner(en, r.s, nil).Unwrap().Account), "None")
}

// new (no Rust test): CORE-179 an outgoing ringing call is not a banner; RowsBelowIncomingBanner and IncomingBanner
// pick the same call.
func TestIncomingBannerIgnoresOutgoingRinging(t *testing.T) {
	r := newRig()
	r.send(domain.CallStateEvent{Call: 1, Account: accT, State: domain.CallRinging, Direction: domain.DirectionOutgoing, RemoteURI: "sip:a@x"})
	isTrue(t, IncomingBanner(en, r.s, nil).IsNone())
	r.send(incomingEv(2, "sip:b@x"))
	eq(t, IncomingBanner(en, r.s, nil).Unwrap().Call, incomingBannerCall(r.s).Unwrap())
}
