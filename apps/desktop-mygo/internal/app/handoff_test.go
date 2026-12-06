package app

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/realtime"
)

// The call handoff through the core: the lanes, the realtime seam (a fake gateway here; the HTTP side is tested in
// package realtime against a loopback service), the published snapshot and the logs.

const (
	hoTestSelf   = "ins_11111111111111111111111111111111"
	hoTestPeer   = "ins_22222222222222222222222222222222"
	hoTestHosted = "acc_33333333333333333333333333333333"
	hoTestID     = "hof_55555555555555555555555555555555"
	hoTestID2    = "hof_66666666666666666666666666666666"
	// Personal data that must never reach a log: the slots (7 digits and a '*#' slot, so that no log timestamp can look
	// like them), the callers.
	hoTestSlot      = "7051234"
	hoTestWonSlot   = "*706#"
	hoTestName      = "Alice Martin"
	hoTestNumber    = "0612345678"
	hoTestName2     = "Bob Target"
	hoTestNumber2   = "0698765432"
	hoTestRemoteURI = `"Alice Martin" <sip:0612345678@127.0.0.1>`
)

// handoffRealtime is the fake realtime client with the handoff seam. Replies are asynchronous, as the real client's.
type handoffRealtime struct {
	*fakeRealtime
	mu      sync.Mutex
	view    realtime.View
	peers   map[string][]realtime.Device
	offers  []realtime.HandoffOffer
	sent    []string
	replies map[string]domain.HandoffReply
}

func (f *handoffRealtime) View() realtime.View {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.view.Clone()
}

func (f *handoffRealtime) HandoffPeers() map[string]realtime.HandoffPeerSet {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]realtime.HandoffPeerSet{}
	for k, v := range f.peers {
		out[k] = realtime.HandoffPeerSet{Devices: slices.Clone(v), At: time.Now()}
	}
	return out
}

func (f *handoffRealtime) HandoffFetchPeers(account string, done func(bool)) {
	f.mu.Lock()
	f.sent = append(f.sent, "peers:"+account)
	f.mu.Unlock()
	if done != nil {
		go done(true)
	}
}

func (f *handoffRealtime) HandoffSupported() bool { return true }

func (f *handoffRealtime) HandoffRefresh() {
	f.mu.Lock()
	f.sent = append(f.sent, "refresh")
	f.mu.Unlock()
}

func (f *handoffRealtime) HandoffOffer(o realtime.HandoffOffer, done func(domain.HandoffReply)) {
	f.mu.Lock()
	f.offers = append(f.offers, o)
	f.sent = append(f.sent, "offer")
	r := f.replies["offer"]
	f.mu.Unlock()
	go done(r)
}

func (f *handoffRealtime) HandoffAct(a domain.HandoffAction, id string, done func(domain.HandoffReply)) {
	f.mu.Lock()
	f.sent = append(f.sent, a.String()+":"+id)
	r := f.replies[a.String()]
	f.mu.Unlock()
	go done(r)
}

func (f *handoffRealtime) has(s string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.sent, s)
}

func TestHandoffThroughTheCoreKeepsPersonalDataOutOfTheLogs(t *testing.T) {
	h := newHarness(t)
	rt := &handoffRealtime{fakeRealtime: h.rt, replies: map[string]domain.HandoffReply{
		"offer": {Status: domain.HandoffOK, HandoffID: hoTestID},
		"claim": {Status: domain.HandoffOK, Slot: hoTestWonSlot},
	}}
	var observe func(realtime.HandoffObservation)
	h.deps.Realtime = func(cfg realtime.Config) (RealtimeClient, error) { observe = cfg.Handoffs; return rt, nil }
	c := h.up()
	h.waitRunning()
	acc := h.registered("alice")
	var profile domain.UUID
	for _, p := range c.Snapshot().State.Profiles {
		if p.EngineID == domain.Some(acc) {
			profile = p.ID()
		}
	}
	if observe == nil {
		t.Fatal("the listing seam was not wired")
	}
	rt.mu.Lock()
	rt.view = realtime.View{Enrolled: true, InstallationID: domain.Some(hoTestSelf),
		Links: []realtime.Link{{ID: hoTestHosted, ClientAccountID: profile.String(), Label: "Line", Mode: "direct"}}}
	rt.peers = map[string][]realtime.Device{hoTestHosted: {{InstallationID: hoTestPeer, Name: "Phone", Kind: "mobile", Online: true}}}
	rt.mu.Unlock()

	h.pump.emit(domain.NewCallStateEvent(1, acc, domain.CallActive, domain.DirectionIncoming, hoTestRemoteURI, 200, ""))
	waitFor(t, "the call", 5*time.Second, func() bool { _, ok := c.Snapshot().State.Calls[1]; return ok })
	if av := c.HandoffAvailability(c.Snapshot(), 1); av.Available || av.Reason != intents.RefuseNotConfigured {
		t.Fatalf("without park settings: %+v", av)
	}
	problems := make(chan domain.ParkProblem, 2)
	c.SetParkSettings(profile, domain.ParkSettings{Template: "8{slot}", Slots: "x"}, func(p domain.ParkProblem) { problems <- p })
	if p := <-problems; p != domain.ParkSlotsInvalid {
		t.Fatalf("invalid range saved: %v", p)
	}
	c.SetParkSettings(profile, domain.ParkSettings{Template: "8{slot}", Slots: hoTestSlot + "-" + hoTestSlot}, func(p domain.ParkProblem) { problems <- p })
	if p := <-problems; p != domain.ParkOK || c.ParkSettings(profile).Template != "8{slot}" {
		t.Fatalf("settings not saved: %v", p)
	}
	av := c.HandoffAvailability(c.Snapshot(), 1)
	if !av.Available || len(av.Candidates) != 1 || av.Candidates[0].Device.InstallationID != hoTestPeer {
		t.Fatalf("availability: %+v", av)
	}

	// SOURCE: park, offer, declined, retrieve refused by the engine (a failure path).
	errs := make(chan error, 4)
	c.BeginHandoff(1, []string{hoTestPeer}, "", func(err error) { errs <- err })
	if err := <-errs; err != nil {
		t.Fatalf("begin: %v", err)
	}
	waitFor(t, "the park transfer", 5*time.Second, func() bool { return slices.Contains(h.fe.Calls(), "transfer:1:8"+hoTestSlot) })
	if av := c.HandoffAvailability(c.Snapshot(), 1); av.Available || av.Reason != intents.RefuseTransferInProgress && av.Reason != intents.RefuseBusy {
		t.Fatalf("a second handoff must be refused: %+v", av)
	}
	h.pump.emit(domain.CallTransferEvent{Call: 1, Account: acc, State: domain.TransferSucceeded, SipStatus: 200})
	h.pump.emit(domain.NewCallStateEvent(1, acc, domain.CallEnded, domain.DirectionIncoming, hoTestRemoteURI, 200, ""))
	waitFor(t, "the offer accepted", 5*time.Second, func() bool {
		s, ok := c.Snapshot().Handoff.Source.Get()
		return ok && s.HandoffID == hoTestID && s.Phase == intents.SourceOffering
	})
	rt.mu.Lock()
	offer := rt.offers[0]
	rt.mu.Unlock()
	if offer.Slot != hoTestSlot || offer.CallerName != hoTestName || offer.CallerNumber != hoTestNumber || offer.AccountID != hoTestHosted ||
		!slices.Equal(offer.Targets, []string{hoTestPeer}) {
		t.Fatalf("offer: %+v / %s %s %s", offer, offer.Slot, offer.CallerName, offer.CallerNumber)
	}
	h.fe.FailNext("makeCall", domain.NewEngineError(domain.ErrInvalidState, "refused"), 1)
	observe(realtime.HandoffObservation{Revision: 2, Handoffs: []domain.HandoffRecord{{ID: hoTestID, AccountID: hoTestHosted,
		Role: domain.HandoffSourceRole, State: domain.HandoffDeclined, From: domain.HandoffDevice{InstallationID: hoTestSelf, Name: "Test Mac", Kind: "desktop"},
		CallerName: hoTestName, CallerNumber: hoTestNumber, ExpiresIn: 10}}})
	waitFor(t, "the retrieve failure", 5*time.Second, func() bool {
		s, ok := c.Snapshot().Handoff.Source.Get()
		return ok && s.Phase == intents.SourceFailed && s.Failure == intents.FailureRetrieve && s.Retrieve == intents.RetrieveDeclined
	})

	// TARGET: an incoming handoff, accepted, won, connected, completed.
	observe(realtime.HandoffObservation{Revision: 3, Handoffs: []domain.HandoffRecord{{ID: hoTestID2, AccountID: hoTestHosted,
		Role: domain.HandoffTargetRole, State: domain.HandoffOffered, From: domain.HandoffDevice{InstallationID: hoTestPeer, Name: "Phone", Kind: "mobile"},
		CallerName: hoTestName2, CallerNumber: hoTestNumber2, ExpiresIn: 30}}})
	waitFor(t, "the incoming handoff", 5*time.Second, func() bool {
		in := c.Snapshot().Handoff.Incoming
		return len(in) == 1 && in[0].Phase == intents.TargetIncoming && in[0].CallerName == hoTestName2
	})
	c.AcceptHandoff(hoTestID2, func(err error) { errs <- err })
	if err := <-errs; err != nil {
		t.Fatalf("accept: %v", err)
	}
	var takeover domain.CallID
	waitFor(t, "the takeover call", 5*time.Second, func() bool {
		in := c.Snapshot().Handoff.Incoming
		if len(in) == 1 && in[0].Phase == intents.TargetConnecting {
			takeover = in[0].Call.Unwrap()
			return true
		}
		return false
	})
	if !rt.has("claim:"+hoTestID2) || !slices.ContainsFunc(h.fe.Calls(), func(s string) bool { return strings.HasSuffix(s, ":"+hoTestWonSlot) }) {
		t.Fatalf("claim and call: %v %v", rt.sent, h.fe.Calls())
	}
	h.pump.emit(domain.NewCallStateEvent(takeover, acc, domain.CallActive, domain.DirectionOutgoing, "sip:"+hoTestWonSlot+"@127.0.0.1", 200, ""))
	waitFor(t, "complete posted", 5*time.Second, func() bool { return rt.has("complete:" + hoTestID2) })
	waitFor(t, "connected", 5*time.Second, func() bool {
		in := c.Snapshot().Handoff.Incoming
		return len(in) == 1 && in[0].Phase == intents.TargetConnected
	})
	// A refusal comes back as a typed reason.
	c.DeclineHandoff(hoTestID2, func(err error) { errs <- err })
	if err := <-errs; !errors.Is(err, intents.RefuseUnknownHandoff) {
		t.Fatalf("decline of a connected handoff: %v", err)
	}
	if code := h.quit(); code != 0 {
		t.Fatalf("exit %d", code)
	}

	logs := h.stderr.String() + h.stdout.String()
	if !strings.Contains(logs, "handoff: ") {
		t.Fatalf("the flow logged nothing: the check below would prove nothing\n%s", logs)
	}
	for _, secret := range []string{hoTestSlot, hoTestWonSlot, hoTestName, hoTestNumber, hoTestName2, hoTestNumber2} {
		if strings.Contains(logs, secret) {
			t.Errorf("the log shows %q:\n%s", secret, logs)
		}
	}
	if h.violations.Load() != 0 {
		t.Fatalf("%d blocking calls on the UI goroutine", h.violations.Load())
	}
}

func TestHandoffUnavailableWithoutTheRealtimeSeam(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	acc := h.registered("bob")
	h.active(1, acc)
	if av := c.HandoffAvailability(c.Snapshot(), 1); av.Available {
		t.Fatalf("available without realtime: %+v", av)
	}
	errs := make(chan error, 1)
	c.BeginHandoff(1, []string{hoTestPeer}, "", func(err error) { errs <- err })
	var refusal intents.HandoffRefusal
	if err := <-errs; !errors.As(err, &refusal) {
		t.Fatalf("begin: %v", err)
	}
	h.quit()
}

// An incoming handoff rings through the app's ringtone controller (no platform code of its own): exactly while it is offered here,
// and it stops on any transition (declined, taken elsewhere).
func TestIncomingHandoffRings(t *testing.T) {
	h := newHarness(t)
	rt := &handoffRealtime{fakeRealtime: h.rt, replies: map[string]domain.HandoffReply{"decline": {Status: domain.HandoffOK}}}
	var observe func(realtime.HandoffObservation)
	h.deps.Realtime = func(cfg realtime.Config) (RealtimeClient, error) { observe = cfg.Handoffs; return rt, nil }
	c := h.up()
	h.waitRunning()
	acc := h.registered("alice")
	var profile domain.UUID
	for _, p := range c.Snapshot().State.Profiles {
		if p.EngineID == domain.Some(acc) {
			profile = p.ID()
		}
	}
	rt.mu.Lock()
	rt.view = realtime.View{Enrolled: true, InstallationID: domain.Some(hoTestSelf),
		Links: []realtime.Link{{ID: hoTestHosted, ClientAccountID: profile.String(), Label: "Line", Mode: "direct"}}}
	rt.mu.Unlock()
	offered := func(id string, st domain.HandoffState) realtime.HandoffObservation {
		return realtime.HandoffObservation{Handoffs: []domain.HandoffRecord{{ID: id, AccountID: hoTestHosted, Role: domain.HandoffTargetRole, State: st,
			From: domain.HandoffDevice{InstallationID: hoTestPeer, Name: "Phone", Kind: "mobile"}, CallerName: hoTestName, CallerNumber: hoTestNumber, ExpiresIn: 30}}}
	}
	if h.os.ring.Active() {
		t.Fatal("ringing before anything")
	}
	observe(offered(hoTestID, domain.HandoffOffered))
	waitFor(t, "the ringtone", 5*time.Second, h.os.ring.Active)
	c.DeclineHandoff(hoTestID, nil)
	waitFor(t, "silence after decline", 5*time.Second, func() bool { return !h.os.ring.Active() })
	observe(offered(hoTestID2, domain.HandoffOffered))
	waitFor(t, "the ringtone again", 5*time.Second, h.os.ring.Active)
	observe(offered(hoTestID2, domain.HandoffClaimed))
	waitFor(t, "silence once taken elsewhere", 5*time.Second, func() bool { return !h.os.ring.Active() })
	if code := h.quit(); code != 0 {
		t.Fatalf("exit %d", code)
	}
}

// A handoff offered here gets the incoming call's system notification through the same gated notifier: shown while the window
// is in the background (title the caller, body "Take over call from <device>"), taken away on any transition out of Incoming,
// not shown while the main window has the focus.
func TestIncomingHandoffNotification(t *testing.T) {
	h := newHarness(t)
	rt := &handoffRealtime{fakeRealtime: h.rt, replies: map[string]domain.HandoffReply{}}
	var observe func(realtime.HandoffObservation)
	h.deps.Realtime = func(cfg realtime.Config) (RealtimeClient, error) { observe = cfg.Handoffs; return rt, nil }
	c := h.up()
	h.waitRunning()
	acc := h.registered("alice")
	waitFor(t, "OS worker", time.Second, func() bool { return c.os.started.Load() })
	var profile domain.UUID
	for _, p := range c.Snapshot().State.Profiles {
		if p.EngineID == domain.Some(acc) {
			profile = p.ID()
		}
	}
	rt.mu.Lock()
	rt.view = realtime.View{Enrolled: true, InstallationID: domain.Some(hoTestSelf),
		Links: []realtime.Link{{ID: hoTestHosted, ClientAccountID: profile.String(), Label: "Line", Mode: "direct"}}}
	rt.mu.Unlock()
	listing := func(id string, st domain.HandoffState) realtime.HandoffObservation {
		return realtime.HandoffObservation{Handoffs: []domain.HandoffRecord{{ID: id, AccountID: hoTestHosted, Role: domain.HandoffTargetRole, State: st,
			From: domain.HandoffDevice{InstallationID: hoTestPeer, Name: "Phone", Kind: "mobile"}, CallerName: hoTestName, CallerNumber: hoTestNumber, ExpiresIn: 30}}}
	}
	for _, exit := range []domain.HandoffState{domain.HandoffClaimed, domain.HandoffCancelled, domain.HandoffExpired} {
		id := map[domain.HandoffState]string{domain.HandoffClaimed: hoTestID, domain.HandoffCancelled: hoTestID2, domain.HandoffExpired: "hof_77777777777777777777777777777777"}[exit]
		observe(listing(id, domain.HandoffOffered))
		show := "show:" + HandoffNotificationID(id)
		waitFor(t, "the notification", 5*time.Second, func() bool { return slices.Contains(h.os.notify.Log(), show) })
		var shown bool
		for _, r := range h.os.notify.Shown() {
			if r.ID == HandoffNotificationID(id) {
				shown = r.Title == hoTestName && r.Body == c.Localizer().H(i18n.TakeOverFrom, i18n.A("device", "Phone"))
			}
		}
		if !shown {
			t.Fatalf("title/body: %+v", h.os.notify.Shown())
		}
		observe(listing(id, exit))
		waitFor(t, "removed on "+exit.String(), 5*time.Second, func() bool { return slices.Contains(h.os.notify.Log(), "close:"+HandoffNotificationID(id)) })
		if n := len(slices.DeleteFunc(h.os.notify.Log(), func(s string) bool { return s != show })); n != 1 {
			t.Fatalf("posted %d times", n)
		}
	}
	// the main window has the focus: the in-window card is enough, no banner (as for a call)
	c.SetMainForeground(true)
	observe(listing("hof_88888888888888888888888888888888", domain.HandoffOffered))
	waitFor(t, "the ringtone (the handoff was seen)", 5*time.Second, h.os.ring.Active)
	if slices.Contains(h.os.notify.Log(), "show:"+HandoffNotificationID("hof_88888888888888888888888888888888")) {
		t.Fatal("a notification over the focused window")
	}
	if code := h.quit(); code != 0 {
		t.Fatalf("exit %d", code)
	}
}

// The incoming panel opens for a handoff offered while the main window is in the background, once, and closes on the
// transition out of Incoming; a ringing SIP call keeps the panel (it shows the call first).
func TestIncomingPanelForAHandoff(t *testing.T) {
	src := &incomingSource{snap: Snapshot{State: &state.AppState{Calls: map[domain.CallID]domain.CallInfo{}}}}
	panel := &incomingPanel{}
	presented := 0
	u := NewIncomingUI(src, IncomingToolkit{Post: func(f func()) { f() }, Foreground: func() bool { return false },
		NewWindow: func() IncomingWindow { return panel }, Present: func() { presented++ }})
	u.Start()
	in := intents.IncomingHandoff{ID: hoTestID, Phase: intents.TargetIncoming}
	src.snap.Handoff = intents.HandoffSnapshot{Incoming: []intents.IncomingHandoff{in}}
	u.Refresh()
	u.Refresh()
	if panel.shows != 1 || presented != 1 {
		t.Fatalf("shows %d presented %d", panel.shows, presented)
	}
	for _, ph := range []intents.HandoffTargetPhase{intents.TargetClaiming, intents.TargetLost} {
		panel.shows, panel.closes = 0, 0
		src.snap.Handoff.Incoming[0].Phase = intents.TargetIncoming
		u.Refresh()
		src.snap.Handoff.Incoming[0].Phase = ph
		u.Refresh()
		if panel.closes != 1 {
			t.Fatalf("%v: the panel stays: closes %d", ph, panel.closes)
		}
	}
	// a SIP call and a handoff: one panel; the handoff leaving keeps it for the call
	src.snap.Handoff.Incoming[0].Phase = intents.TargetIncoming
	src.snap.State.Calls[10] = domain.CallInfo{ID: 10, State: domain.CallIncoming}
	panel.closes = 0
	u.Refresh()
	src.snap.Handoff = intents.HandoffSnapshot{}
	u.Refresh()
	if panel.closes != 0 {
		t.Fatal("the panel must stay for the ringing call")
	}
	u.Stop()
}

// A live source handoff counts as a live call for the quit (the call is parked at the provider; only this device would
// retrieve it), and the retrieve call's party is known in the first state that holds the call (announced before placing).
func TestHandoffLiveBlocksTheQuitAndAnnouncesTheRetrieve(t *testing.T) {
	h := newHarness(t)
	rt := &handoffRealtime{fakeRealtime: h.rt, replies: map[string]domain.HandoffReply{"offer": {Status: domain.HandoffOK, HandoffID: hoTestID}}}
	var observe func(realtime.HandoffObservation)
	h.deps.Realtime = func(cfg realtime.Config) (RealtimeClient, error) { observe = cfg.Handoffs; return rt, nil }
	c := h.up()
	h.waitRunning()
	acc := h.registered("alice")
	var profile domain.UUID
	for _, p := range c.Snapshot().State.Profiles {
		if p.EngineID == domain.Some(acc) {
			profile = p.ID()
		}
	}
	rt.mu.Lock()
	rt.view = realtime.View{Enrolled: true, InstallationID: domain.Some(hoTestSelf),
		Links: []realtime.Link{{ID: hoTestHosted, ClientAccountID: profile.String(), Label: "Line", Mode: "direct"}}}
	rt.peers = map[string][]realtime.Device{hoTestHosted: {{InstallationID: hoTestPeer, Name: "Phone", Kind: "mobile", Online: true}}}
	rt.mu.Unlock()
	done := make(chan domain.ParkProblem, 1)
	c.SetParkSettings(profile, domain.ParkSettings{Template: "8{slot}", Slots: hoTestSlot + "-" + hoTestSlot}, func(p domain.ParkProblem) { done <- p })
	<-done
	h.pump.emit(domain.NewCallStateEvent(1, acc, domain.CallActive, domain.DirectionIncoming, hoTestRemoteURI, 200, ""))
	waitFor(t, "the call", 5*time.Second, func() bool { _, ok := c.Snapshot().State.Calls[1]; return ok })
	errs := make(chan error, 1)
	c.BeginHandoff(1, []string{hoTestPeer}, "", func(err error) { errs <- err })
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	h.pump.emit(domain.CallTransferEvent{Call: 1, Account: acc, State: domain.TransferSucceeded, SipStatus: 200})
	h.pump.emit(domain.NewCallStateEvent(1, acc, domain.CallEnded, domain.DirectionIncoming, hoTestRemoteURI, 200, ""))
	waitFor(t, "offered", 5*time.Second, func() bool {
		s, ok := c.Snapshot().Handoff.Source.Get()
		return ok && s.Phase == intents.SourceOffering && s.HandoffID == hoTestID
	})
	if DecideQuit(c.store.State()).Confirm {
		t.Fatal("no live call: the plain rule does not ask")
	}
	if d := c.decideQuit(); !d.Confirm || d.Live != 1 {
		t.Fatalf("a live handoff must ask as a live call: %+v", d)
	}
	// the retrieve call: whatever snapshot first holds it can already name its party
	var (
		firstMu   sync.Mutex
		first     *intents.HandoffSnapshot
		firstCall domain.CallID
	)
	c.store.Subscribe(func(old, cur *state.AppState) {
		firstMu.Lock()
		defer firstMu.Unlock()
		if first != nil {
			return
		}
		for id, call := range cur.Calls {
			if _, had := old.Calls[id]; !had && call.Direction == domain.DirectionOutgoing {
				hs := c.handoff.published()
				first, firstCall = &hs, id
			}
		}
	})
	h.fe.SetEventsBeforeMakeCallReturns([]domain.Event{domain.NewCallStateEvent(10, acc, domain.CallDialing, domain.DirectionOutgoing, "sip:"+hoTestSlot+"@127.0.0.1", 0, "")})
	observe(realtime.HandoffObservation{Revision: 2, Handoffs: []domain.HandoffRecord{{ID: hoTestID, AccountID: hoTestHosted, Role: domain.HandoffSourceRole,
		State: domain.HandoffDeclined, From: domain.HandoffDevice{InstallationID: hoTestSelf, Name: "Test Mac", Kind: "desktop"}, ExpiresIn: 10}}})
	waitFor(t, "the retrieve call", 5*time.Second, func() bool {
		firstMu.Lock()
		defer firstMu.Unlock()
		return first != nil
	})
	firstMu.Lock()
	gotFirst, gotCall := first, firstCall
	firstMu.Unlock()
	_, byID := gotFirst.PartyFor(gotCall)
	announced := len(gotFirst.Expected) == 1 && gotFirst.Expected[0].Dial == hoTestSlot && gotFirst.Expected[0].URI == hoTestRemoteURI
	// the engine reported the call before MakeCall returned: only the announcement can name it then
	if byID || !announced {
		t.Fatalf("the first state with the retrieve call must carry the announcement: byID %t announced %t", byID, announced)
	}
	if code := h.quit(); code != 0 {
		t.Fatalf("exit %d", code)
	}
}
