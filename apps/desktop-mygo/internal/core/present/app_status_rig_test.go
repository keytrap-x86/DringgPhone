package present_test

// The tests of this file run against the real store through package wiring (wiring.NewRig: engine running, accounts
// restored, saved accounts with a password, as in Rust `intents::testkit::Rig`). They live in the external test package
// because wiring imports present.

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	. "dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/wiring"
)

var (
	en   = i18n.Localizer{}
	t0   = domain.TimestampFromSecs(1_000)
	accT = domain.AccountID(1)
)

func eq[T comparable](t *testing.T, got, want T, msg ...any) {
	t.Helper()
	if got != want {
		t.Errorf("got %#v, want %#v %v", got, want, msg)
	}
}

func isTrue(t *testing.T, cond bool, msg ...any) {
	t.Helper()
	if !cond {
		t.Errorf("assertion failed %v", msg)
	}
}

func optStr(o domain.Option[string]) string {
	if v, ok := o.Get(); ok {
		return "Some(" + v + ")"
	}
	return "None"
}

func hasAnyRune(s string, pred func(rune) bool) bool { return strings.IndexFunc(s, pred) >= 0 }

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

// saveAccount is `store.save_account(&a, Some("pw"))`: the engine account 1 is added, the profile is linked to it and
// the saved settings carry a password.
func saveAccount(t *testing.T, r *intents.Rig, a domain.StoredAccount) {
	t.Helper()
	if err := r.Store.SaveAccount(a, domain.SomeSecret("pw")); err != nil {
		t.Fatal(err)
	}
}

func incomingEv(call domain.CallID, uri string) domain.Event {
	return domain.CallStateEvent{Call: call, Account: accT, State: domain.CallIncoming, Direction: domain.DirectionIncoming, RemoteURI: uri}
}

func endedEv(call domain.CallID) domain.Event {
	return domain.CallStateEvent{Call: call, Account: accT, State: domain.CallEnded, Direction: domain.DirectionIncoming, RemoteURI: "sip:a@x", SipStatus: 487}
}

// new: the rig is the started Rust Rig (engine Running) whose saved account has a password.
func TestRigMatchesTheRustRig(t *testing.T) {
	r := wiring.NewRig()
	eq(t, r.Store.State().Engine, state.EngineRunningStatus())
	saveAccount(t, r, domain.NewStoredAccount(domain.UUIDFromUint64(7), "1003", "pbx"))
	saveAccount(t, r, domain.NewStoredAccount(domain.UUIDFromUint64(8), "1004", "pbx"))
	p := r.Store.State().Profiles
	isTrue(t, len(p) == 2 && p[0].Settings.HasPassword && p[1].Settings.HasPassword, "has_password")
	eq(t, p[0].Settings.SortOrder, int32(0))
	eq(t, p[1].Settings.SortOrder, int32(1))
	isTrue(t, p[0].EngineID.IsSome() && p[1].EngineID.IsSome())
}

// Rust: app_status.rs::statuses_follow_registration_and_show_notice_actions
// CORE-174 CORE-175 CORE-176
func TestStatusesFollowRegistrationAndShowNoticeActions(t *testing.T) {
	r := wiring.NewRig()
	eq(t, len(AccountStatuses(en, r.Store.State())), 0)
	a := domain.NewStoredAccount(domain.UUIDFromUint64(7), "1003", "pbx")
	saveAccount(t, r, a)
	st := AccountStatuses(en, r.Store.State())
	eq(t, st[0].Title, "1003@pbx")
	eq(t, st[0].Pill.Text, "Not registered")
	r.Send(domain.RegistrationEvent{Account: accT, State: domain.RegistrationInProgress, SipStatus: 0, Reason: ""})
	eq(t, AccountStatuses(en, r.Store.State())[0].Pill.Text, "Registering…")
	r.Send(domain.RegistrationEvent{Account: accT, State: domain.RegistrationFailed, SipStatus: 403, Reason: "Forbidden"})
	st = AccountStatuses(en, r.Store.State())
	eq(t, st[0].Pill.Text, "Sign-in failed")
	eq(t, optStr(st[0].Pill.TechnicalDetail), "Some(SIP 403 Forbidden)")
	eq(t, st[0].Notice.Unwrap().Text, "Sign-in rejected — check the username and password")
	r.Send(domain.RegistrationEvent{Account: accT, State: domain.RegistrationRegistered, SipStatus: 200, Reason: "OK"})
	st = AccountStatuses(en, r.Store.State())
	eq(t, st[0].Pill.Text, "Registered")
	isTrue(t, st[0].Notice.IsNone() && st[0].Enabled)
}

// Rust: app_status.rs::incoming_attention_raises_per_new_ringing_call_and_releases_when_none_rings
// CORE-178
func TestIncomingAttentionRaisesPerNewRingingCallAndReleasesWhenNoneRings(t *testing.T) {
	r := wiring.NewRig()
	s0 := r.Store.State()
	eq(t, IncomingAttentionBetween(s0, s0), AttentionUnchanged)
	r.Send(incomingEv(1, "sip:a@x"))
	s1 := r.Store.State()
	eq(t, IncomingAttentionBetween(s0, s1), AttentionRaise)
	eq(t, IncomingAttentionBetween(s1, s1), AttentionUnchanged, "still ringing: no repeated raise")
	r.Send(incomingEv(2, "sip:b@x"))
	s2 := r.Store.State()
	eq(t, IncomingAttentionBetween(s1, s2), AttentionRaise, "a second ringing call raises again")
	r.Send(endedEv(1))
	s3 := r.Store.State()
	eq(t, IncomingAttentionBetween(s2, s3), AttentionUnchanged, "one still rings")
	r.Send(endedEv(2))
	s4 := r.Store.State()
	eq(t, IncomingAttentionBetween(s3, s4), AttentionRelease)
	eq(t, IncomingAttentionBetween(s4, s4), AttentionUnchanged)
}

// Rust: app_status.rs::account_title_is_sanitised
// CORE-171
func TestAccountTitleIsSanitised(t *testing.T) {
	r := wiring.NewRig()
	a := domain.NewStoredAccount(domain.UUIDFromUint64(8), "10\u202E03", "pbx")
	a.DisplayName = domain.Some("Of\x07fice")
	saveAccount(t, r, a)
	title := AccountStatuses(en, r.Store.State())[0].Title
	isTrue(t, !hasAnyRune(title, func(c rune) bool { return c == '\u202E' || c == '\x07' }), title)
}

// Rust: app_status.rs::calls_tab_title_banner_and_ticker
// CORE-177 CORE-179 CORE-180 CORE-183
func TestCallsTabTitleBannerAndTicker(t *testing.T) {
	r := wiring.NewRig()
	eq(t, CallsTabTitle(en, r.Store.State()), "Calls")
	isTrue(t, IncomingBanner(en, r.Store.State(), testAccountTitleIn).IsNone())
	isTrue(t, !NeedsDurationTicker(r.Store.State()))
	r.Send(incomingEv(3, "\"Bob\" <sip:200@pbx>"))
	eq(t, CallsTabTitle(en, r.Store.State()), "Calls (1)")
	b := IncomingBanner(en, r.Store.State(), testAccountTitleIn).Unwrap()
	eq(t, b.Call, domain.CallID(3))
	eq(t, b.Announcement, "Incoming call from Bob")
	eq(t, b.Caller, "Bob")
	eq(t, b.URI, "200@pbx")
	isTrue(t, !NeedsDurationTicker(r.Store.State()), "a ringing call has no running duration")
	r.Send(domain.CallStateEvent{Call: 4, Account: accT, State: domain.CallActive, Direction: domain.DirectionOutgoing, RemoteURI: "sip:600@pbx"})
	eq(t, CallsTabTitle(en, r.Store.State()), "Calls (2)")
	eq(t, IncomingBanner(en, r.Store.State(), testAccountTitleIn).Unwrap().Call, domain.CallID(3), "the ringing call, not the active one")
	isTrue(t, NeedsDurationTicker(r.Store.State()), "an active call with a start time ticks")
	isTrue(t, CallDurationText(r.Store.State().Calls[4], t0).IsSome())
	eq(t, optStr(CallDurationText(r.Store.State().Calls[3], t0)), "None")
}

// Rust: app_status.rs::banner_text_is_sanitised
// CORE-181
func TestBannerTextIsSanitised(t *testing.T) {
	r := wiring.NewRig()
	r.Send(incomingEv(5, "\"Ev\u202Eil\x07\" <sip:200@pbx>"))
	b := IncomingBanner(en, r.Store.State(), testAccountTitleIn).Unwrap()
	eq(t, b.Caller, "Evil")
	isTrue(t, !strings.ContainsRune(b.URI, '\u202E') && !strings.ContainsRune(b.Announcement, '\x07'))
}

// new (no Rust test): CORE-180 the banner names the account (sanitised) when the seam knows it; a nil seam means none.
func TestIncomingBannerAccountTitle(t *testing.T) {
	r := wiring.NewRig()
	a := domain.NewStoredAccount(domain.UUIDFromUint64(7), "1003", "pbx")
	a.DisplayName = domain.Some("Wo\u202Erk")
	saveAccount(t, r, a)
	r.Send(incomingEv(3, "sip:200@pbx"))
	eq(t, optStr(IncomingBanner(en, r.Store.State(), testAccountTitleIn).Unwrap().Account), "Some(Work)")
	eq(t, optStr(IncomingBanner(en, r.Store.State(), nil).Unwrap().Account), "None")
}

// new (no Rust test): CORE-179 an outgoing ringing call is not a banner; RowsBelowIncomingBanner and IncomingBanner
// pick the same call.
func TestIncomingBannerIgnoresOutgoingRinging(t *testing.T) {
	r := wiring.NewRig()
	r.Send(domain.CallStateEvent{Call: 1, Account: accT, State: domain.CallRinging, Direction: domain.DirectionOutgoing, RemoteURI: "sip:a@x"})
	isTrue(t, IncomingBanner(en, r.Store.State(), nil).IsNone())
	r.Send(incomingEv(2, "sip:b@x"))
	eq(t, IncomingBanner(en, r.Store.State(), nil).Unwrap().Call, IncomingBannerCall(r.Store.State()).Unwrap())
}
