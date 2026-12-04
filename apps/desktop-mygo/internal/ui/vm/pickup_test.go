package vm_test

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/ui/vm"
)

var pickupProfile = domain.UUID{0xB0, 1}

// pickupState is an account known to the engine as 7, registered, with no call.
func pickupState() *state.AppState {
	st := state.NewAppState()
	p := state.NewAccountProfile(domain.NewStoredAccount(pickupProfile, "alice", "sip.example.org"))
	p.EngineID = domain.Some(domain.AccountID(7))
	st.Profiles = append(st.Profiles, p)
	a := state.NewAccountState(7)
	a.Registration = domain.RegistrationRegistered
	st.Accounts[7] = a
	return st
}

// Every condition of the action, false in turn: the action is absent, never disabled.
func TestPickupActionOfEveryCondition(t *testing.T) {
	codes := map[domain.UUID]string{pickupProfile: "**"}
	sub := domain.Some(domain.AccountID(7))
	ok := vm.PickupActionOf(pickupState(), codes, nil, sub, domain.PresenceRinging, "sip:1001@pbx.example.org")
	if !ok.Shown || ok.Account != pickupProfile || ok.Extension != "1001" || ok.Dial != "**1001" {
		t.Fatalf("all conditions hold: %+v", ok)
	}
	cases := map[string]vm.PickupAction{}
	for _, p := range []domain.PresenceState{domain.PresenceUnknown, domain.PresenceAvailable, domain.PresenceBusy, domain.PresenceAway, domain.PresenceOffline, domain.PresenceInCall} {
		cases["presence "+p.String()] = vm.PickupActionOf(pickupState(), codes, nil, sub, p, "1001")
	}
	cases["no code"] = vm.PickupActionOf(pickupState(), map[domain.UUID]string{}, nil, sub, domain.PresenceRinging, "1001")
	cases["code of another account"] = vm.PickupActionOf(pickupState(), map[domain.UUID]string{{0xB0, 2}: "**"}, nil, sub, domain.PresenceRinging, "1001")
	cases["no subscription"] = vm.PickupActionOf(pickupState(), codes, nil, domain.None[domain.AccountID](), domain.PresenceRinging, "1001")
	cases["subscription of an unknown account"] = vm.PickupActionOf(pickupState(), codes, nil, domain.Some(domain.AccountID(9)), domain.PresenceRinging, "1001")
	unreg := pickupState()
	a := unreg.Accounts[7]
	a.Registration = domain.RegistrationFailed
	unreg.Accounts[7] = a
	cases["not registered"] = vm.PickupActionOf(unreg, codes, nil, sub, domain.PresenceRinging, "1001")
	for _, addr := range []string{"sip:alice@pbx.example.org", "alice", "", "sip:10 01@x", "sip:100%31@x"} {
		cases["address "+addr] = vm.PickupActionOf(pickupState(), codes, nil, sub, domain.PresenceRinging, addr)
	}
	full := pickupState()
	for id := domain.CallID(1); id <= 4; id++ {
		full.Calls[id] = domain.CallInfo{ID: id, State: domain.CallActive}
	}
	cases["no free line"] = vm.PickupActionOf(full, codes, nil, sub, domain.PresenceRinging, "1001")
	cases["nil state"] = vm.PickupActionOf(nil, codes, nil, sub, domain.PresenceRinging, "1001")
	for name, a := range cases {
		if a.Shown || a.Dial != "" {
			t.Errorf("%s: the action is shown: %+v", name, a)
		}
	}
	// a free line again with three live calls, and an ended call does not count
	three := pickupState()
	for id := domain.CallID(1); id <= 3; id++ {
		three.Calls[id] = domain.CallInfo{ID: id, State: domain.CallActive}
	}
	three.Calls[4] = domain.CallInfo{ID: 4, State: domain.CallEnded}
	if !vm.PickupActionOf(three, codes, nil, sub, domain.PresenceRinging, "1001").Shown {
		t.Error("an ended call takes no line")
	}
}

// The dial string is the code, then the extension; other codes and extensions.
func TestPickupDialString(t *testing.T) {
	st := pickupState()
	sub := domain.Some(domain.AccountID(7))
	for _, c := range []struct{ code, addr, want string }{{"**", "1001", "**1001"}, {"*8#", "sip:*55@x", "*8#*55"}, {"8", "tel:+33123", "8+33123"}} {
		a := vm.PickupActionOf(st, map[domain.UUID]string{pickupProfile: c.code}, nil, sub, domain.PresenceRinging, c.addr)
		if a.Dial != c.want {
			t.Errorf("%s + %s: %q, want %q", c.code, c.addr, a.Dial, c.want)
		}
	}
}

func TestPickupPartyShowsTheNameNotTheDialString(t *testing.T) {
	for loc, want := range map[string]string{"en": `"Picked up from Alice Martin" <tel:1001>`, "fr": `"Intercepté depuis Alice Martin" <tel:1001>`} {
		l := locEN
		if loc == "fr" {
			l = locFR
		}
		got := vm.PickupParty(l, "Alice Martin", "1001")
		if got != want || strings.Contains(got, "**") {
			t.Errorf("%s: %q", loc, got)
		}
	}
	if got := vm.PickupParty(locEN, `Al"ice <x>`, "1001"); got != `"Picked up from Alice x" <tel:1001>` {
		t.Errorf("syntax characters are removed: %q", got)
	}
}

// A call the app placed is announced before it exists (it can be in a snapshot before the placing intent reports its id) and bound
// to its id afterwards; the party is kept whatever identity the core reports later, and forgotten with the call.
func TestPartyMemoPickupCall(t *testing.T) {
	party := `"Picked up from Alice" <tel:1001>`
	call := func(id domain.CallID, uri string, dir domain.CallDirection) domain.CallInfo {
		return domain.CallInfo{ID: id, RemoteURI: uri, Direction: dir}
	}
	t.Run("the snapshot is first", func(t *testing.T) {
		var m vm.PartyMemo
		m.Expect("sip:**1001@pbx", party)
		st := state.NewAppState()
		st.Calls[5] = call(5, "sip:**1001@pbx", domain.DirectionOutgoing)
		st.Calls[6] = call(6, "sip:**1001@pbx", domain.DirectionIncoming) // not ours: incoming
		out := m.Apply(st, intents.HandoffSnapshot{})
		if out.Calls[5].RemoteURI != party || out.Calls[6].RemoteURI != "sip:**1001@pbx" {
			t.Fatalf("claimed: %+v", out.Calls)
		}
		if st.Calls[5].RemoteURI != "sip:**1001@pbx" {
			t.Fatal("the core's state is not modified")
		}
		// the core reports another connected identity: the override stays
		st2 := state.NewAppState()
		st2.Calls[5] = call(5, `"Bob" <sip:1002@pbx>`, domain.DirectionOutgoing)
		if got := m.Apply(st2, intents.HandoffSnapshot{}).Calls[5].RemoteURI; got != party {
			t.Fatalf("kept: %q", got)
		}
		// a second call to the same string is not ours: the announcement was used
		st3 := state.NewAppState()
		st3.Calls[8] = call(8, "sip:**1001@pbx", domain.DirectionOutgoing)
		if got := m.Apply(st3, intents.HandoffSnapshot{}).Calls[8].RemoteURI; got != "sip:**1001@pbx" {
			t.Fatalf("one announcement, one call: %q", got)
		}
	})
	t.Run("the id is first", func(t *testing.T) {
		var m vm.PartyMemo
		m.Expect("sip:**1001@pbx", party)
		m.Bind(5, "sip:**1001@pbx", party)
		empty := state.NewAppState()
		m.Apply(empty, intents.HandoffSnapshot{}) // a snapshot older than the call: the entry is not lost
		st := state.NewAppState()
		st.Calls[5] = call(5, "sip:**1001@pbx", domain.DirectionOutgoing)
		if got := m.Apply(st, intents.HandoffSnapshot{}).Calls[5].RemoteURI; got != party {
			t.Fatalf("bound: %q", got)
		}
		delete(st.Calls, 5)
		if out := m.Apply(st, intents.HandoffSnapshot{}); out != st {
			t.Fatal("forgotten with the call")
		}
	})
	t.Run("refused", func(t *testing.T) {
		var m vm.PartyMemo
		m.Expect("**1001", party)
		m.Unexpect("**1001")
		st := state.NewAppState()
		st.Calls[5] = call(5, "sip:**1001@pbx", domain.DirectionOutgoing)
		if out := m.Apply(st, intents.HandoffSnapshot{}); out != st {
			t.Fatal("nothing announced")
		}
	})
	t.Run("the dialled user is read from every shape", func(t *testing.T) {
		for _, uri := range []string{"sip:**1001@pbx", `"x" <sip:**1001@pbx;transport=tcp>`, "**1001", "sip:**1001"} {
			var m vm.PartyMemo
			m.Expect("**1001", party)
			st := state.NewAppState()
			st.Calls[1] = call(1, uri, domain.DirectionOutgoing)
			if m.Apply(st, intents.HandoffSnapshot{}).Calls[1].RemoteURI != party {
				t.Errorf("%q not claimed", uri)
			}
		}
		var m vm.PartyMemo
		m.Expect("*8#1001", party)
		st := state.NewAppState()
		st.Calls[1] = call(1, "sip:*8%231001@pbx", domain.DirectionOutgoing)
		if m.Apply(st, intents.HandoffSnapshot{}).Calls[1].RemoteURI != party {
			t.Error("a percent-escaped # is read")
		}
	})
}

// An account whose code is dialled alone (a group pickup code such as "*8") dials the code and nothing else, whatever the
// contact's extension; the action still names the contact's extension (the party shown), and other accounts are not affected.
func TestPickupDialStringCodeAlone(t *testing.T) {
	st := pickupState()
	sub := domain.Some(domain.AccountID(7))
	codes := map[domain.UUID]string{pickupProfile: "*8"}
	a := vm.PickupActionOf(st, codes, map[domain.UUID]bool{pickupProfile: true}, sub, domain.PresenceRinging, "sip:2027@centrex.example.org")
	if !a.Shown || a.Dial != "*8" || a.Extension != "2027" {
		t.Fatalf("alone: %+v", a)
	}
	other := vm.PickupActionOf(st, codes, map[domain.UUID]bool{{0xB0, 2}: true}, sub, domain.PresenceRinging, "2027")
	if other.Dial != "*82027" {
		t.Fatalf("the choice of another account applied: %q", other.Dial)
	}
}
