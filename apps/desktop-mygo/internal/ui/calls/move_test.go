package calls_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// "Move to device" on the screens: the card action, the panel, the status notice, the takeover card, the original party on the
// retrieve and takeover calls. The core side (the model, the gateway) is tested in intents, realtime and app.

const (
	mvHosted = "acc_33333333333333333333333333333333"
	mvSelf   = "ins_11111111111111111111111111111111"
	mvPixel  = "ins_22222222222222222222222222222222"
	mvTablet = "ins_44444444444444444444444444444444"
	mvOldPC  = "ins_55555555555555555555555555555555"
	mvHID    = "hof_66666666666666666666666666666666"
)

type moveRig struct {
	*uitest.Harness
	acc     domain.AccountID
	profile domain.UUID
	in      intents.HandoffInputs
	loc     i18n.Localizer
}

// newMoveRig is Alice connected (call 20) on an account with parking settings and three other devices: Pixel 8 and Tablet online,
// Old PC offline (unless peers says otherwise).
func newMoveRig(t *testing.T, lang string, w, hgt int, dark bool) *moveRig {
	t.Helper()
	h := uitest.New(t, uitest.Options{Lang: lang, W: w, H: hgt, Dark: dark})
	acc, profile := h.Fake.AddAccount("Office", "alice", "sip.example.org")
	h.Fake.Register(acc)
	h.Settle()
	r := &moveRig{Harness: h, acc: acc, profile: profile, loc: h.Fake.Localizer()}
	r.in = intents.HandoffInputs{Enrolled: true, InstallationID: mvSelf, Supported: true, PeersFresh: map[string]bool{mvHosted: true},
		Links: map[domain.UUID]string{profile: mvHosted},
		Park:  map[domain.UUID]domain.ParkSettings{profile: {Template: "8{slot}", Slots: "701-720"}},
		Peers: map[string][]intents.HandoffPeer{mvHosted: {
			{Device: domain.HandoffDevice{InstallationID: mvOldPC, Name: "Old PC", Kind: "desktop"}, Online: false},
			{Device: domain.HandoffDevice{InstallationID: mvPixel, Name: "Pixel 8", Kind: "mobile"}, Online: true},
			{Device: domain.HandoffDevice{InstallationID: mvTablet, Name: "Tablet", Kind: "mobile"}, Online: true},
		}}}
	h.Fake.SetHandoff(intents.HandoffSnapshot{}, r.in)
	h.Fake.Connect(20, acc, uitest.Alice, domain.DirectionOutgoing)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	return r
}

func (r *moveRig) publish(h intents.HandoffSnapshot) {
	r.Fake.SetHandoff(h, r.in)
	r.Settle()
}

func (r *moveRig) actionName() string {
	return r.loc.H(i18n.MoveToDeviceCallWith, i18n.A("name", "Alice Martin"))
}

func (r *moveRig) action() (ui.AccessInfo, bool) {
	for _, a := range r.TT.AccessAll() {
		if a.Name == r.actionName() && a.Role == ui.RoleButton {
			return a, true
		}
	}
	return ui.AccessInfo{}, false
}

func askedMove(r *moveRig, prefix string) []string {
	var out []string
	for _, a := range r.Fake.Asked() {
		if strings.HasPrefix(a, prefix) {
			out = append(out, a)
		}
	}
	return out
}

func TestMoveActionVisibility(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, w := range []int{360, 1040} {
			t.Run(fmt.Sprintf("%s-%d", lang, w), func(t *testing.T) {
				r := newMoveRig(t, lang, w, 760, false)
				a, ok := r.action()
				if !ok || a.Disabled {
					t.Fatalf("the action is missing or disabled: %v", r.TT.Texts())
				}
				// the devices do not decide it (the panel fetches them): none fetched, none online: still enabled
				in := r.in
				in.Peers = map[string][]intents.HandoffPeer{}
				r.Fake.SetHandoff(intents.HandoffSnapshot{}, in)
				r.Settle()
				if a, ok := r.action(); !ok || a.Disabled {
					t.Fatal("the action must not depend on the devices")
				}
				// a gateway without handoff: hidden, nothing asked
				in = r.in
				in.Supported = false
				r.Fake.SetHandoff(intents.HandoffSnapshot{}, in)
				r.Settle()
				if _, ok := r.action(); ok {
					t.Fatal("without gateway support the action must be hidden")
				}
				if len(askedMove(r, "handoff-peers")) != 0 {
					t.Fatal("devices asked for without the panel")
				}
				// four calls: no line for the retrieve: disabled with the reason
				r.Fake.SetHandoff(intents.HandoffSnapshot{}, r.in)
				for id := domain.CallID(21); id <= 23; id++ {
					r.Fake.Connect(id, r.acc, uitest.Bob, domain.DirectionOutgoing)
				}
				r.Calls.Cycle(0)
				r.Settle()
				if a, ok := r.action(); ok && !a.Disabled {
					t.Fatal("four calls: disabled")
				}
				for id := domain.CallID(21); id <= 23; id++ {
					r.Fake.End(id, r.acc, uitest.Bob, domain.DirectionOutgoing, 200, "")
					r.Fake.DismissCall(id)
				}
				r.Settle()
				// no parking settings: hidden
				in = r.in
				in.Park = nil
				r.Fake.SetHandoff(intents.HandoffSnapshot{}, in)
				r.Settle()
				if _, ok := r.action(); ok {
					t.Fatal("without parking settings the action must be hidden")
				}
				// the word "Transfer" is never the feature's
				if strings.Contains(strings.ToLower(r.actionName()), "transf") {
					t.Fatal("the feature is called a transfer")
				}
			})
		}
	}
}

func TestMovePanelChoosesAndRings(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			r := newMoveRig(t, lang, 1040, 760, false)
			// loading first: the panel asks for the devices of the call's account when it opens
			devices := r.in.Peers
			in := r.in
			in.Peers = map[string][]intents.HandoffPeer{}
			r.Fake.SetHandoff(intents.HandoffSnapshot{}, in)
			r.Settle()
			r.Click(r.actionName())
			loc := r.loc
			if !r.Has(loc.H(i18n.MovePanelTitle, i18n.A("name", "Alice Martin"))) || !r.Has(loc.H(i18n.MoveReasonPeersUnknown)) {
				t.Fatalf("the panel did not open loading: %v", r.TT.Texts())
			}
			if got := askedMove(r, "handoff-peers"); len(got) != 1 || got[0] != "handoff-peers 20" {
				t.Fatalf("peers asked: %v", got)
			}
			r.Elapse(5100) // refreshed every 5 s while open
			if got := askedMove(r, "handoff-peers"); len(got) != 2 {
				t.Fatalf("peers refreshed: %v", got)
			}
			in.Peers = devices
			r.Fake.SetHandoff(intents.HandoffSnapshot{}, in)
			r.Settle()
			pixel := "Pixel 8, " + loc.H(i18n.MoveKindPhone)
			old := loc.H(i18n.MoveDeviceOffline, i18n.A("name", "Old PC")) + ", " + loc.H(i18n.MoveKindComputer)
			var order []string
			for _, a := range r.TT.AccessAll() {
				if a.Role == ui.RoleCheckBox {
					order = append(order, a.Name)
					if a.Name == old && !a.Disabled {
						t.Error("an offline device must be disabled")
					}
					if a.Checked {
						t.Errorf("two online devices: nothing is preselected (%s)", a.Name)
					}
				}
			}
			if len(order) != 3 || order[2] != old {
				t.Fatalf("online devices first, offline last: %v", order)
			}
			if !r.Has(loc.H(i18n.MoveReasonChooseDevice)) {
				t.Fatal("Ring must say why it is disabled")
			}
			// one panel at a time: Transfer does not open over it (the card is replaced by the panel; the shortcut is ignored)
			r.Calls.OpenTransfer(20)
			r.Settle()
			if r.Has(loc.T(i18n.TransferDestination)) {
				t.Fatal("a transfer panel opened over the move panel")
			}
			r.Click(pixel)
			r.Click(loc.H(i18n.MoveRing))
			if got := askedMove(r, "handoff-begin"); len(got) != 1 || got[0] != "handoff-begin 20 ["+mvPixel+"]" {
				t.Fatalf("asked: %v", got)
			}
			r.Settle()
			if r.Has(loc.H(i18n.MovePanelHint)) {
				t.Fatal("the panel stays open after the core accepted")
			}
		})
	}
}

func TestMovePanelPreselectsTheOnlyOnlineDeviceAndShowsARefusal(t *testing.T) {
	r := newMoveRig(t, "en", 360, 760, false)
	r.in.Peers[mvHosted][2].Online = false // Tablet offline: Pixel 8 is the only one
	r.Fake.SetHandoff(intents.HandoffSnapshot{}, r.in)
	r.Settle()
	r.Click(r.actionName())
	checked := 0
	for _, a := range r.TT.AccessAll() {
		if a.Role == ui.RoleCheckBox && a.Checked {
			checked++
		}
	}
	if checked != 1 {
		t.Fatalf("the only online device is preselected: %d", checked)
	}
	r.Fake.HandoffErr = intents.RefusePeersStale
	before := len(askedMove(r, "handoff-peers"))
	r.Click(r.loc.H(i18n.MoveRing))
	r.Settle()
	if !r.Has(r.loc.H(i18n.MoveReasonPeersStale)) || len(askedMove(r, "handoff-peers")) != before+1 {
		t.Fatalf("stale devices: the panel says so and fetches them again: %v", r.TT.Texts())
	}
	// fetched, nobody online: said in the panel, Ring disabled
	off := r.in
	off.Peers = map[string][]intents.HandoffPeer{mvHosted: {{Device: domain.HandoffDevice{InstallationID: mvPixel, Name: "Pixel 8", Kind: "mobile"}}}}
	r.Fake.SetHandoff(intents.HandoffSnapshot{}, off)
	r.Settle()
	if !r.Has(r.loc.H(i18n.MoveReasonNoDevice)) {
		t.Fatalf("no other device online: %v", r.TT.Texts())
	}
	r.Fake.SetHandoff(intents.HandoffSnapshot{}, r.in)
	r.Settle()
	r.Fake.HandoffErr = intents.RefuseNoLine
	r.Click(r.loc.H(i18n.MoveRing))
	r.Settle()
	if !r.Has(r.loc.H(i18n.MoveReasonNoLine)) {
		t.Fatalf("the refusal is shown in the panel: %v", r.TT.Texts())
	}
	r.Key(0, ui.KeyEscape)
	r.Settle()
	if r.Has(r.loc.H(i18n.MovePanelHint)) {
		t.Fatal("Escape closes the panel")
	}
}

func sourceAt(phase intents.HandoffSourcePhase) intents.SourceHandoff {
	return intents.SourceHandoff{Call: 20, Party: uitest.Alice, Targets: []string{mvPixel, mvTablet}, Phase: phase, HandoffID: mvHID}
}

func TestMoveStatusNoticeOutlivesTheCard(t *testing.T) {
	r := newMoveRig(t, "en", 1040, 760, false)
	loc := r.loc
	r.Fake.End(20, r.acc, uitest.Alice, domain.DirectionOutgoing, 200, "")
	r.Fake.DismissCall(20)
	s := sourceAt(intents.SourceOffering)
	s.CanCancel = true
	r.publish(intents.HandoffSnapshot{Source: domain.Some(s)})
	if !r.Has(loc.H(i18n.MoveStatusRinging, i18n.A("devices", "Pixel 8, Tablet"))) {
		t.Fatalf("ringing: %v", r.TT.Texts())
	}
	r.Click(loc.H(i18n.MoveStatusCancelAccess))
	if got := askedMove(r, "handoff-cancel"); len(got) != 1 {
		t.Fatalf("cancel: %v", r.Fake.Asked())
	}
	s.CanCancel = false
	r.publish(intents.HandoffSnapshot{Source: domain.Some(s)})
	if r.Has(loc.H(i18n.MoveStatusCancelAccess)) {
		t.Fatal("Cancel only while the offer can be withdrawn")
	}
	s.Phase, s.ClaimedBy = intents.SourceTaken, domain.Some(domain.HandoffDevice{InstallationID: mvPixel, Name: "Pixel 8", Kind: "mobile"})
	r.publish(intents.HandoffSnapshot{Source: domain.Some(s)})
	if !r.Has(loc.H(i18n.MoveStatusTaken, i18n.A("device", "Pixel 8"))) {
		t.Fatalf("taken: %v", r.TT.Texts())
	}
	r.publish(intents.HandoffSnapshot{})
	if r.Has(loc.H(i18n.MoveStatusTaken, i18n.A("device", "Pixel 8"))) {
		t.Fatal("the outcome goes with the model's linger")
	}
}

func TestMoveRetrieveCallShowsTheOriginalParty(t *testing.T) {
	r := newMoveRig(t, "en", 1040, 760, false)
	r.Fake.End(20, r.acc, uitest.Alice, domain.DirectionOutgoing, 200, "")
	r.Fake.DismissCall(20)
	r.Fake.Connect(21, r.acc, "<sip:705@sip.example.org>", domain.DirectionOutgoing)
	s := sourceAt(intents.SourceRetrieving)
	s.RetrieveCall = domain.Some(domain.CallID(21))
	r.publish(intents.HandoffSnapshot{Source: domain.Some(s)})
	if !r.Has("Alice Martin") || r.Has("705") {
		t.Fatalf("the retrieve call must show Alice, not the slot: %v", r.TT.Texts())
	}
	r.publish(intents.HandoffSnapshot{}) // the handoff left the snapshot; the call stays Alice's
	if !r.Has("Alice Martin") || r.Has("705") {
		t.Fatalf("after the linger: %v", r.TT.Texts())
	}
}

func incomingAt(phase intents.HandoffTargetPhase) intents.IncomingHandoff {
	return intents.IncomingHandoff{ID: mvHID, AccountID: mvHosted, From: domain.HandoffDevice{InstallationID: mvPixel, Name: "Pixel 8", Kind: "mobile"},
		CallerName: "Zoé Leroy", CallerNumber: "0612345678", Phase: phase}
}

func TestTakeOverCard(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			r := newMoveRig(t, lang, 1040, 760, false)
			loc := r.loc
			r.publish(intents.HandoffSnapshot{Incoming: []intents.IncomingHandoff{incomingAt(intents.TargetIncoming)}})
			if !r.Has(loc.H(i18n.TakeOverFrom, i18n.A("device", "Pixel 8"))) || !r.Has("Zoé Leroy") {
				t.Fatalf("the takeover card: %v", r.TT.Texts())
			}
			r.Elapse(700) // the card's guard
			r.Click(loc.H(i18n.TakeOverCallFrom, i18n.A("name", "Zoé Leroy"), i18n.A("device", "Pixel 8")))
			if got := askedMove(r, "handoff-accept"); len(got) != 1 || got[0] != "handoff-accept "+mvHID {
				t.Fatalf("accept: %v", r.Fake.Asked())
			}
			r.publish(intents.HandoffSnapshot{Incoming: []intents.IncomingHandoff{incomingAt(intents.TargetClaiming)}})
			if !r.Has(loc.H(i18n.TakingOver)) {
				t.Fatal("busy while claiming")
			}
			lost := incomingAt(intents.TargetLost)
			lost.Lost = intents.LostTakenElsewhere
			r.publish(intents.HandoffSnapshot{Incoming: []intents.IncomingHandoff{lost}})
			if !r.Has(loc.H(i18n.TakeOverLostTaken)) {
				t.Fatal("lost: taken on another device")
			}
			// connected: the normal card shows the caller, not the slot
			conn := incomingAt(intents.TargetConnected)
			conn.Call = domain.Some(domain.CallID(30))
			r.Fake.Connect(30, r.acc, "<sip:705@sip.example.org>", domain.DirectionOutgoing)
			r.publish(intents.HandoffSnapshot{Incoming: []intents.IncomingHandoff{conn}})
			if !r.Has("Zoé Leroy") || slices.Contains(r.TT.Texts(), "705") {
				t.Fatalf("the takeover call shows the caller: %v", r.TT.Texts())
			}
		})
	}
}

func TestTakeOverDecline(t *testing.T) {
	r := newMoveRig(t, "en", 360, 760, false)
	r.publish(intents.HandoffSnapshot{Incoming: []intents.IncomingHandoff{incomingAt(intents.TargetIncoming)}})
	r.Elapse(700)
	r.Click(r.loc.Tr(i18n.DeclineCallFrom, i18n.A("name", "Zoé Leroy")))
	if got := askedMove(r, "handoff-decline"); len(got) != 1 {
		t.Fatalf("decline: %v", r.Fake.Asked())
	}
}

// TestMoveSnapshots draws the states for the owner to look at (DRINGGPHONE_SNAPSHOTS); they assert only that every control is
// named.
func TestMoveSnapshots(t *testing.T) {
	type shot struct {
		name  string
		setup func(r *moveRig)
	}
	shots := []shot{
		{"move-card-action", func(r *moveRig) {}},
		{"move-panel", func(r *moveRig) { r.Click(r.actionName()) }},
		{"move-panel-loading", func(r *moveRig) {
			in := r.in
			in.Peers = map[string][]intents.HandoffPeer{}
			r.Fake.SetHandoff(intents.HandoffSnapshot{}, in)
			r.Settle()
			r.Click(r.actionName())
		}},
		{"move-progress", func(r *moveRig) {
			r.Fake.End(20, r.acc, uitest.Alice, domain.DirectionOutgoing, 200, "")
			r.Fake.DismissCall(20)
			s := sourceAt(intents.SourceOffering)
			s.CanCancel = true
			r.publish(intents.HandoffSnapshot{Source: domain.Some(s)})
		}},
		{"move-outcome", func(r *moveRig) {
			r.Fake.Connect(21, r.acc, "<sip:705@sip.example.org>", domain.DirectionOutgoing)
			s := sourceAt(intents.SourceRetrieved)
			s.Retrieve, s.RetrieveCall = intents.RetrieveDeclined, domain.Some(domain.CallID(21))
			r.Fake.End(20, r.acc, uitest.Alice, domain.DirectionOutgoing, 200, "")
			r.Fake.DismissCall(20)
			r.publish(intents.HandoffSnapshot{Source: domain.Some(s)})
		}},
		{"move-takeover", func(r *moveRig) {
			r.publish(intents.HandoffSnapshot{Incoming: []intents.IncomingHandoff{incomingAt(intents.TargetIncoming)}})
		}},
	}
	for _, s := range shots {
		for _, lang := range []string{"en", "fr"} {
			for _, dark := range []bool{false, true} {
				for _, w := range []int{360, 1040} {
					theme := "light"
					if dark {
						theme = "dark"
					}
					name := fmt.Sprintf("%s-%s-%s-%d", s.name, theme, lang, w)
					t.Run(name, func(t *testing.T) {
						r := newMoveRig(t, lang, w, 760, dark)
						s.setup(r)
						r.Settle()
						kittest.Snapshot(t, r.TT, name)
						kittest.AssertAllNamed(t, r.TT)
					})
				}
			}
		}
	}
}
