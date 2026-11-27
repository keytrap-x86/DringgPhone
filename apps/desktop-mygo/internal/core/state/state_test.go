package state

import (
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

// new (no Rust test): CORE-048 defaults (also for the zero value) and Clone independence.
// Parity: CORE-002.
func TestDefaultStateAndCloneIndependence(t *testing.T) {
	for _, s := range []*AppState{NewAppState(), {}} {
		if len(s.Accounts) != 0 || len(s.Calls) != 0 || s.Engine != EngineStartingStatus() || s.LastError.IsSome() ||
			s.Network != platform.NetworkOnline || len(s.Profiles) != 0 || len(s.MissedCalls) != 0 || s.AudioFocus.IsSome() ||
			s.Audio != AudioIdleStatus() || s.AudioDevicesRevision != 0 || s.HistoryRevision != 0 || s.PresenceRevision != 0 {
			t.Errorf("default %+v", s)
		}
	}
	if !NewAppState().Equal(&AppState{}) {
		t.Error("zero value equals the default")
	}
	zero := &AppState{}
	zero.AccountAdded(1, AccountSummary{}) // the zero value is writable
	zero.AccountRemoved(2)
	orig := fold(timed{cs(domain.CallActive), 0})
	cp := orig.Clone()
	cp.Calls[call] = domain.CallInfo{ID: call, State: domain.CallEnded}
	cp.MissedCalls = append(cp.MissedCalls, MissedCall{})
	cp.AccountRemoved(5)
	if orig.Calls[call].State != domain.CallActive || len(orig.MissedCalls) != 0 || len(orig.removedAccounts) != 0 {
		t.Error("clone shares state with the original")
	}
	// Reduce never mutates its input.
	before := orig.Clone()
	_ = Reduce(orig, cs(domain.CallEnded), at(9))
	mustEqual(t, orig, before, "reduce mutated its input")
}

// new (no Rust test): CORE-049 summary title and CORE-045 identity change detection.
func TestAccountSummaryTitleAndIdentityChange(t *testing.T) {
	s := AccountSummaryFromConfig(domain.NewAccountConfiguration("u", "d"))
	if s.Title() != "u@d" {
		t.Error(s.Title())
	}
	s.DisplayName = domain.Some("")
	if s.Title() != "u@d" {
		t.Error("empty name")
	}
	s.DisplayName = domain.Some("Home")
	if s.Title() != "Home" {
		t.Error("named")
	}
	a := NewAppState()
	b := NewAppState()
	a.AccountAdded(1, s)
	b.AccountAdded(1, s)
	if a.NativeAccountIdentitiesChanged(b) {
		t.Error("same identities")
	}
	b = Reduce(b, reg(domain.RegistrationRegistered, 200, ""), t0)
	b.Accounts[1] = AccountState{ID: 1, Config: domain.Some(s), Registration: domain.RegistrationRegistered}
	if a.NativeAccountIdentitiesChanged(b) {
		t.Error("registration changes keep the identity")
	}
	s2 := s
	s2.Username = "other"
	b.AccountAdded(1, s2)
	if !a.NativeAccountIdentitiesChanged(b) {
		t.Error("config change")
	}
	b.AccountRemoved(1)
	b.AccountAdded(2, s)
	if !a.NativeAccountIdentitiesChanged(b) || !b.NativeAccountIdentitiesChanged(a) {
		t.Error("missing id")
	}
	b.AccountAdded(1, s)
	if !a.NativeAccountIdentitiesChanged(b) || !b.NativeAccountIdentitiesChanged(a) {
		t.Error("count differs")
	}
}

// new (no Rust test): CORE-046/CORE-047/CORE-583 profiles.
func TestProfilesUpsertRemoveAndDialable(t *testing.T) {
	s := NewAppState()
	p1 := NewAccountProfile(domain.NewStoredAccount(domain.UUIDFromUint64(1), "a", "d"))
	p2 := AccountProfileWithEngine(domain.NewStoredAccount(domain.UUIDFromUint64(2), "b", "d"), 5)
	p3 := AccountProfileWithEngine(domain.NewStoredAccount(domain.UUIDFromUint64(3), "c", "d"), 6)
	s.ProfileUpserted(p1)
	s.ProfileUpserted(p2)
	s.ProfileUpserted(p3)
	p1.PasswordRequired = true
	s.ProfileUpserted(p1)
	if len(s.Profiles) != 3 || s.Profiles[0].ID() != domain.UUIDFromUint64(1) || !s.Profiles[0].PasswordRequired {
		t.Error("upsert keeps the position")
	}
	if len(s.DialableProfiles()) != 0 {
		t.Error("no registrations yet")
	}
	s = Reduce(s, domain.RegistrationEvent{Account: 5, State: domain.RegistrationRegistered}, t0)
	s = Reduce(s, domain.RegistrationEvent{Account: 6, State: domain.RegistrationFailed}, t0)
	d := s.DialableProfiles()
	if len(d) != 1 || d[0].ID() != domain.UUIDFromUint64(2) {
		t.Errorf("dialable %v", d)
	}
	if s.RegistrationOf(p1).IsSome() || s.RegistrationOf(p2).Unwrap().ID != 5 {
		t.Error("registration_of")
	}
	s.ProfileRemoved(domain.UUIDFromUint64(2))
	if len(s.Profiles) != 2 || len(s.DialableProfiles()) != 0 {
		t.Error("remove")
	}
	if ids := s.AccountList(); len(ids) != 2 || ids[0].ID != 5 || ids[1].ID != 6 {
		t.Error("account list in id order")
	}
}

// new (no Rust test): CORE-041/CORE-042/CORE-043/CORE-039 audio focus helpers and the call limit.
// Parity: CORE-011.
func TestAudioFocusHelpersAndCallLimit(t *testing.T) {
	s := NewAppState()
	for i := domain.CallID(1); i <= 4; i++ {
		s = Reduce(s, csFull(i, domain.CallRinging, domain.DirectionOutgoing, "sip:x@y", 0, ""), t0)
	}
	if s.CanPlaceCall() || len(s.LiveCalls()) != 4 {
		t.Error("four live calls reach the limit")
	}
	s = Reduce(s, csFull(2, domain.CallEnded, domain.DirectionOutgoing, "", 0, ""), t0)
	if !s.CanPlaceCall() || len(s.LiveCalls()) != 3 || len(s.CallList()) != 4 {
		t.Error("an ended call frees a slot but stays listed")
	}
	s.SetAudioFocus(2)
	if s.AudioFocus.IsSome() {
		t.Error("no focus on an ended call")
	}
	s.SetAudioFocus(99)
	if s.AudioFocus.IsSome() {
		t.Error("no focus on an unknown call")
	}
	s.SetAudioFocus(3)
	if s.AudioFocus != domain.Some(domain.CallID(3)) || s.HasCallOnSpeaker() {
		t.Error("focus set but call not active")
	}
	s = Reduce(s, csFull(3, domain.CallActive, domain.DirectionOutgoing, "", 0, ""), t0)
	s = Reduce(s, domain.CallMediaEvent{Call: 3, State: domain.MediaActive}, t0)
	if !s.HasCallOnSpeaker() || !s.IsOnSpeaker(s.Calls[3]) || s.IsOnSpeaker(s.Calls[1]) || s.AudioFocusCall().Unwrap().ID != 3 {
		t.Error("on speaker")
	}
	s = Reduce(s, csFull(3, domain.CallEnded, domain.DirectionOutgoing, "", 0, ""), t0)
	if s.AudioFocus.IsSome() || s.AudioFocusCall().IsSome() {
		t.Error("the focus is cleared when its call ends")
	}
}

// new (no Rust test): CORE-050 flags apply to existing calls only; CORE-051 dismiss_transfer_message only for Failed/OutcomeUnknown.
// Parity: CORE-040.
func TestUserFlagsAndDismissTransferMessage(t *testing.T) {
	s := fold(timed{cs(domain.CallActive), 0})
	s.SetHoldRequested(call, true)
	s.SetMuteRequested(call, true)
	s.MarkUserHandled(call)
	c := s.Calls[call]
	if !c.HoldRequested || !c.MuteRequested || !c.UserHandled {
		t.Errorf("%+v", c)
	}
	s.SetHoldRequested(99, true) // unknown call: no entry is created
	s.SetMuteRequested(99, true)
	s.MarkUserHandled(99)
	s.DismissCall(99)
	if len(s.Calls) != 1 {
		t.Error("unknown id created an entry")
	}
	s.DismissCall(call)
	if len(s.Calls) != 1 {
		t.Error("a live call is not dismissed")
	}
	s = Reduce(s, tr(reqd, 0, ""), t0)
	s.DismissTransferMessage(call)
	if s.Calls[call].Transfer.Unwrap().MessageDismissed {
		t.Error("an in-progress transfer has no message to dismiss")
	}
	s.SetNetwork(platform.NetworkOffline)
	if s.Network != platform.NetworkOffline {
		t.Error("network")
	}
}
