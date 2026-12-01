package vm_test

import (
	"errors"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/ui/vm"
)

var (
	locEN = i18n.NewLocalizer(i18n.LanguageFor("en"))
	locFR = i18n.NewLocalizer(i18n.LanguageFor("fr"))
)

func TestMoveActionOfEveryReason(t *testing.T) {
	st := state.NewAppState()
	hidden := []intents.HandoffRefusal{intents.RefuseNotConfigured, intents.RefuseNoAccount, intents.RefuseCallNotActive}
	for _, r := range hidden {
		if a := vm.MoveActionOf(locEN, intents.HandoffAvailability{Reason: r}, st); a.Shown {
			t.Errorf("%v: shown", r)
		}
	}
	disabled := []intents.HandoffRefusal{intents.RefuseTransferInProgress, intents.RefuseNotEnrolled, intents.RefuseNoDevice,
		intents.RefuseBusy, intents.RefusePeersUnknown, intents.RefuseNoLine}
	for _, r := range disabled {
		a := vm.MoveActionOf(locEN, intents.HandoffAvailability{Reason: r}, st)
		if !a.Shown || !a.Disabled || a.Reason == "" || a.Reason == locEN.H(i18n.MoveFailed) {
			t.Errorf("%v: %+v", r, a)
		}
	}
	if a := vm.MoveActionOf(locEN, intents.HandoffAvailability{Available: true}, st); !a.Shown || a.Disabled {
		t.Errorf("available: %+v", a)
	}
	// four live calls: no line for the retrieve call
	for id := domain.CallID(1); id <= 4; id++ {
		st.Calls[id] = domain.CallInfo{ID: id, State: domain.CallActive}
	}
	if a := vm.MoveActionOf(locEN, intents.HandoffAvailability{Available: true}, st); !a.Disabled || a.Reason != locEN.H(i18n.MoveReasonNoLine) {
		t.Errorf("no line: %+v", a)
	}
}

func TestRefusalTextsAreDistinct(t *testing.T) {
	for _, loc := range []i18n.Localizer{locEN, locFR} {
		seen := map[string]intents.HandoffRefusal{}
		for r := intents.RefuseCallNotActive; r <= intents.RefusePeersUnknown; r++ {
			s := vm.RefusalText(loc, r)
			if p, dup := seen[s]; dup || s == loc.H(i18n.MoveFailed) {
				t.Errorf("%v and %v share %q", p, r, s)
			}
			seen[s] = r
		}
		if got := vm.MoveErrorText(loc, errors.New("x")); got != loc.H(i18n.MoveFailed) {
			t.Errorf("a plain error: %q", got)
		}
		if got := vm.MoveErrorText(loc, intents.RefuseNoLine); got != loc.H(i18n.MoveReasonNoLine) {
			t.Errorf("a refusal: %q", got)
		}
	}
}

func peer(id, name, kind string, online bool) intents.HandoffPeer {
	return intents.HandoffPeer{Device: domain.HandoffDevice{InstallationID: id, Name: name, Kind: kind}, Online: online}
}

func TestMoveChoicesAndSelection(t *testing.T) {
	a := intents.HandoffAvailability{Candidates: []intents.HandoffPeer{peer("a", "Old PC", "desktop", false), peer("b", "Pixel", "mobile", true), peer("c", "Mac", "desktop", true)}}
	ch := vm.MoveChoices(locEN, a)
	if len(ch) != 3 || ch[0].ID != "b" || ch[1].ID != "c" || ch[2].ID != "a" || ch[2].Label != "Old PC (offline)" || ch[0].Icon != kit.IconPhone || ch[1].Kind != "Computer" {
		t.Fatalf("choices: %+v", ch)
	}
	if sel := vm.InitialSelection(ch); len(sel) != 0 {
		t.Fatal("two online: nothing preselected")
	}
	if sel := vm.InitialSelection(ch[1:]); !sel["c"] || len(sel) != 1 {
		t.Fatal("one online: preselected")
	}
	if got := vm.Targets(ch, map[string]bool{"a": true, "c": true}); len(got) != 1 || got[0] != "c" {
		t.Fatalf("an offline device is never a target: %v", got)
	}
}

func TestSourceNoticePerPhaseAndOutcome(t *testing.T) {
	in := intents.HandoffInputs{Peers: map[string][]intents.HandoffPeer{"acc": {peer("p", "Pixel", "mobile", true)}}}
	base := intents.SourceHandoff{Targets: []string{"p", "unknown"}}
	texts := map[string]bool{}
	note := func(s intents.SourceHandoff) vm.HandoffNotice {
		n := vm.SourceNotice(locEN, s, in)
		if n.Title == "" {
			t.Fatalf("no text for %+v", s)
		}
		texts[n.Title] = true
		return n
	}
	s := base
	s.Phase, s.CanCancel = intents.SourceOffering, true
	if n := note(s); n.Title != "Ringing Pixel, another device…" || !n.CanCancel || !n.Busy {
		t.Errorf("offering: %+v", n)
	}
	s.CanCancel = false
	if n := note(s); n.CanCancel {
		t.Error("cancel only while allowed")
	}
	for _, ph := range []intents.HandoffSourcePhase{intents.SourceParking, intents.SourceClaimed, intents.SourceTaken, intents.SourceRetrieving} {
		s := base
		s.Phase, s.ClaimedBy = ph, domain.Some(domain.HandoffDevice{Name: "Pixel"})
		note(s)
	}
	for r := intents.RetrieveDeclined; r <= intents.RetrieveParkUnknown; r++ {
		s := base
		s.Phase, s.Retrieve = intents.SourceRetrieved, r
		if n := note(s); n.Variant != kit.AlertWarning {
			t.Errorf("retrieved: %+v", n)
		}
	}
	for f := intents.FailureTransfer; f <= intents.FailureTakenOrEnded; f++ {
		s := base
		s.Phase, s.Failure = intents.SourceFailed, f
		n := note(s)
		if f == intents.FailureTakenOrEnded && n.Variant == kit.AlertError {
			t.Error("taken-or-ended is neutral, not an error")
		}
		if f == intents.FailureRemoteHungUp && n.Title != "The other party hung up." {
			t.Errorf("hung up: %q", n.Title)
		}
	}
	// Parking, Ringing, Answering, Taken, Retrieving; 6 retrieved texts (no answer and expired share one: 7 reasons, 6 texts);
	// 6 failures
	if len(texts) < 5+6+6 {
		t.Errorf("too few distinct texts: %d", len(texts))
	}
}

func TestTakeOverStates(t *testing.T) {
	h := intents.IncomingHandoff{ID: "hof_1", From: domain.HandoffDevice{Name: "Pixel"}, CallerName: "Zoé", CallerNumber: "0612", Phase: intents.TargetIncoming}
	v := vm.TakeOverOf(locFR, h)
	if !v.Ringing || v.Card.Label != "Reprendre l’appel de Pixel" || v.Card.Name != "Zoé" || v.Card.Address != "0612" || v.Card.AnswerLabel != "Reprendre l’appel" {
		t.Fatalf("ringing: %+v", v.Card)
	}
	for _, ph := range []intents.HandoffTargetPhase{intents.TargetClaiming, intents.TargetConnecting} {
		h.Phase = ph
		if v := vm.TakeOverOf(locEN, h); !v.Busy || v.Text != "Taking over the call…" {
			t.Errorf("busy: %+v", v)
		}
	}
	h.Phase = intents.TargetLost
	for lost, want := range map[intents.HandoffLostReason]string{intents.LostTakenElsewhere: "Taken on another device", intents.LostCancelled: "Cancelled",
		intents.LostExpired: "No longer available", intents.LostDeclined: "No longer available", intents.LostFailed: "The call could not be taken over"} {
		h.Lost = lost
		if v := vm.TakeOverOf(locEN, h); v.Outcome != want {
			t.Errorf("%v: %q", lost, v.Outcome)
		}
	}
	h.Phase = intents.TargetConnected
	if v := vm.TakeOverOf(locEN, h); v.Ringing || v.Busy || v.Outcome != "" {
		t.Error("connected: the call's card takes over")
	}
}

func TestPartyMemoKeepsTheOriginalParty(t *testing.T) {
	st := state.NewAppState()
	st.Calls[21] = domain.CallInfo{ID: 21, RemoteURI: "sip:705@pbx"}
	st.Calls[30] = domain.CallInfo{ID: 30, RemoteURI: "sip:706@pbx"}
	st.Calls[40] = domain.CallInfo{ID: 40, RemoteURI: "sip:bob@pbx"}
	h := intents.HandoffSnapshot{Source: domain.Some(intents.SourceHandoff{Party: `"Alice" <sip:602@pbx>`, RetrieveCall: domain.Some(domain.CallID(21))}),
		Incoming: []intents.IncomingHandoff{{ID: "x", CallerName: `Zo"é`, CallerNumber: "0612", Call: domain.Some(domain.CallID(30))}}}
	var m vm.PartyMemo
	out := m.Apply(st, h)
	if out.Calls[21].RemoteURI != `"Alice" <sip:602@pbx>` || out.Calls[30].RemoteURI != `"Zoé" <tel:0612>` || out.Calls[40].RemoteURI != "sip:bob@pbx" {
		t.Fatalf("applied: %+v", out.Calls)
	}
	if st.Calls[21].RemoteURI != "sip:705@pbx" {
		t.Fatal("the core's state is not modified")
	}
	out = m.Apply(st, intents.HandoffSnapshot{})
	if out.Calls[21].RemoteURI != `"Alice" <sip:602@pbx>` {
		t.Fatal("remembered after the handoff left the snapshot")
	}
	delete(st.Calls, 21)
	delete(st.Calls, 30)
	if out := m.Apply(st, intents.HandoffSnapshot{}); out != st {
		t.Fatal("nothing to substitute: the same state")
	}
	if uri, ok := vm.PartyURI(intents.HandoffSnapshot{Incoming: []intents.IncomingHandoff{{CallerNumber: "0612", Call: domain.Some(domain.CallID(1))}}}, 1); !ok || uri != "<tel:0612>" {
		t.Fatalf("number only: %q", uri)
	}
}

// A call the handoff announced (Expected) takes its party in the first state that holds it, before the handoff knows its id.
func TestPartyMemoUsesTheAnnouncement(t *testing.T) {
	st := state.NewAppState()
	st.Calls[10] = domain.CallInfo{ID: 10, Direction: domain.DirectionOutgoing, RemoteURI: "sip:705@pbx"}
	h := intents.HandoffSnapshot{Expected: []intents.HandoffExpectation{{Dial: "705", Name: "Zoé", Number: "0612"}}}
	var m vm.PartyMemo
	if got := m.Apply(st, h).Calls[10].RemoteURI; got != `"Zoé" <tel:0612>` {
		t.Fatalf("announced: %q", got)
	}
	if got := m.Apply(st, intents.HandoffSnapshot{}).Calls[10].RemoteURI; got != `"Zoé" <tel:0612>` {
		t.Fatalf("kept for the call's life: %q", got)
	}
}
