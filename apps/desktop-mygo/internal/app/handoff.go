package app

import (
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/store"
	"dringgphone/desktop/internal/realtime"
)

// The call handoff's glue (the flow is documented on intents.HandoffModel). The model lives on the CALL lane
// (CallEnv.Handoff); its gateway requests run on the realtime client's handoff goroutine and their replies come back to
// the call lane; the gateway listings arrive the same way. A state change with calls re-runs Reconcile (publish.go, in
// the supervised transfer's coalesced job) and one replaceable timer runs it at the model's next deadline. Nothing here
// blocks the UI goroutine.
//
// Logs carry the handoff id, the action, the status and the phases only: never the slot, the caller name or number.

// HandoffGateway is the handoff part of *realtime.Client. A realtime client without it (or no realtime client at all)
// makes the feature unavailable.
type HandoffGateway interface {
	HandoffOffer(offer realtime.HandoffOffer, done func(domain.HandoffReply))
	HandoffAct(action domain.HandoffAction, handoffID string, done func(domain.HandoffReply))
	HandoffPeers() map[string]realtime.HandoffPeerSet
	HandoffFetchPeers(account string, done func(ok bool))
	HandoffSupported() bool
	HandoffRefresh()
}

var _ HandoffGateway = (*realtime.Client)(nil) // a signature change must not silently turn the feature off

type handoffGlue struct {
	gw HandoffGateway

	mu    sync.Mutex
	snap  intents.HandoffSnapshot
	timer Timer
	// posted are the incoming handoffs whose system notification is shown (CALL lane only).
	posted map[string]bool
	// ring: an incoming handoff rings (phase Incoming): the ringtone plays and the window asks for attention, as for a call.
	ring atomic.Bool
}

func (h *handoffGlue) published() intents.HandoffSnapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.snap
}

func (c *Core) parkPrefs() store.ParkPrefs {
	return store.ParkPrefs{Prefs: c.prefs, Identity: c.identity}
}

// ParkSettings reads the handoff settings of a saved account (an in-memory read of the preferences).
func (c *Core) ParkSettings(profile domain.UUID) domain.ParkSettings {
	return c.parkPrefs().Get(profile)
}

// SetParkSettings validates and saves the handoff settings of a saved account on the slow lane (both empty turns the
// feature off for it). done gets domain.ParkOK, or the problem when nothing was saved.
func (c *Core) SetParkSettings(profile domain.UUID, settings domain.ParkSettings, done func(domain.ParkProblem)) {
	Run(c, func(e *Env) (domain.ParkProblem, error) { return c.parkPrefs().Set(profile, settings), nil },
		func(p domain.ParkProblem, err error) {
			c.signalUI() // Snapshot.HandoffInputs
			if done != nil {
				if err != nil {
					p = domain.ParkNotConfigured
				}
				done(p)
			}
		})
}

// handoffInputs reads what the realtime client and the preferences know now. Cheap (short mutexes, map reads); safe
// from any goroutine.
func (c *Core) handoffInputs(st *state.AppState) intents.HandoffInputs {
	in := intents.HandoffInputs{Links: map[domain.UUID]string{}, Park: map[domain.UUID]domain.ParkSettings{}}
	prefs := c.parkPrefs()
	for _, p := range st.Profiles {
		in.Park[p.ID()] = prefs.Get(p.ID())
	}
	if c.realtime == nil || c.handoff.gw == nil {
		return in
	}
	v := c.realtime.View()
	in.Enrolled = v.Enrolled
	in.InstallationID = v.InstallationID.UnwrapOr("")
	for _, l := range v.Links {
		if id, ok := domain.ParseUUID(l.ClientAccountID).Get(); ok {
			in.Links[id] = l.ID
		}
	}
	in.Supported = c.handoff.gw.HandoffSupported()
	in.Peers, in.PeersFresh = map[string][]intents.HandoffPeer{}, map[string]bool{}
	now := c.deps.Now()
	for account, set := range c.handoff.gw.HandoffPeers() {
		in.PeersFresh[account] = now.Sub(set.At) < intents.HandoffPeersFresh
		list := []intents.HandoffPeer{}
		for _, d := range set.Devices {
			list = append(list, intents.HandoffPeer{Device: domain.HandoffDevice{InstallationID: d.InstallationID, Name: d.Name, Kind: d.Kind}, Online: d.Online})
		}
		in.Peers[account] = list
	}
	return in
}

// HandoffAvailability says whether `call` of snapshot s can be moved to another device, and the candidate devices (for
// the UI's device picker). Pure; cheap; any goroutine.
func (c *Core) HandoffAvailability(s Snapshot, call domain.CallID) intents.HandoffAvailability {
	a := intents.HandoffAvailabilityFor(s.State, c.store.Rules(), call, s.HandoffInputs)
	if src, ok := s.Handoff.Source.Get(); ok && !src.Phase.IsFinal() && a.Available {
		a.Available, a.Reason = false, intents.RefuseBusy
	}
	if inConsultation(s.Consultation, call) && a.Available {
		// ui-spec 4.3: no transfer while a consultation exists; parking either call would end the supervised transfer.
		a.Available, a.Reason = false, intents.RefuseTransferInProgress
	}
	return a
}

func inConsultation(c domain.Option[intents.Consultation], call domain.CallID) bool {
	s, ok := c.Get()
	return ok && (s.Source == call || s.Call == call)
}

// BeginHandoff parks `call` and offers it to `targets` (installation ids of online candidates). done gets the refusal
// (intents.HandoffRefusal) or the park transfer's error; the progress is in Snapshot.Handoff.Source.
//
// party is the remote URI the screens show for the call (their override for a call the app placed itself: a retrieve,
// takeover or pickup call dials a slot or a code); empty: the model's record, else the core's.
func (c *Core) BeginHandoff(call domain.CallID, targets []string, party string, done func(error)) {
	c.handoffOp(func(e *CallEnv) ([]intents.HandoffRequest, error) {
		if inConsultation(e.Supervised.Snapshot(e.Store.State()), call) {
			return nil, intents.RefuseTransferInProgress
		}
		in := c.handoffInputs(e.Store.State())
		in.Party = party
		err := e.Handoff.Begin(e.Store, call, targets, in)
		if err == nil {
			c.log.printf("handoff: call %d parking", call)
		}
		return nil, err
	}, done)
}

// CancelHandoff withdraws this device's offer (only while it is offered); the call is then retrieved here.
func (c *Core) CancelHandoff(done func(error)) {
	c.handoffOp(func(e *CallEnv) ([]intents.HandoffRequest, error) { return e.Handoff.Cancel(e.Store) }, done)
}

// AcceptHandoff claims an incoming handoff; the takeover call follows when this device wins.
func (c *Core) AcceptHandoff(handoffID string, done func(error)) {
	c.handoffOp(func(e *CallEnv) ([]intents.HandoffRequest, error) {
		return e.Handoff.Accept(e.Store, handoffID, c.handoffInputs(e.Store.State()))
	}, done)
}

// DeclineHandoff declines an incoming handoff (it leaves Snapshot.Handoff at once).
func (c *Core) DeclineHandoff(handoffID string, done func(error)) {
	c.handoffOp(func(e *CallEnv) ([]intents.HandoffRequest, error) { return e.Handoff.Decline(e.Store, handoffID) }, done)
}

func (c *Core) handoffOp(op func(*CallEnv) ([]intents.HandoffRequest, error), done func(error)) {
	RunCall(c, func(e *CallEnv) (struct{}, error) {
		reqs, err := op(e)
		c.afterHandoff(e, reqs)
		return struct{}{}, err
	}, func(_ struct{}, err error) {
		if done != nil {
			done(err)
		}
	})
}

// observeHandoffs is realtime.Config.Handoffs: it runs on the realtime client's goroutine and only enqueues.
func (c *Core) observeHandoffs(o realtime.HandoffObservation) {
	if c.quitting.Load() {
		return
	}
	if o.Dropped > 0 {
		c.log.printf("handoff: %d invalid record(s) left out of the listing", o.Dropped) // the count only, never the content
	}
	c.SubmitCall(func(e *CallEnv) {
		view := c.realtime.View()
		resolve := func(hosted string) domain.Option[domain.UUID] {
			for _, l := range view.Links {
				if l.ID == hosted {
					return domain.ParseUUID(l.ClientAccountID)
				}
			}
			return domain.None[domain.UUID]()
		}
		c.afterHandoff(e, e.Handoff.Observe(e.Store, o.Handoffs, view.InstallationID.UnwrapOr(""), resolve))
	})
}

// reconcileHandoff follows the calls and the clock (CALL lane).
func (c *Core) reconcileHandoff(e *CallEnv) { c.afterHandoff(e, e.Handoff.Reconcile(e.Store)) }

// afterHandoff runs the model's gateway requests, publishes its snapshot when it changed, logs the phase changes and
// re-arms the deadline timer (CALL lane).
func (c *Core) afterHandoff(e *CallEnv, reqs []intents.HandoffRequest) {
	for _, r := range reqs {
		c.sendHandoff(r)
	}
	cur := e.Handoff.Snapshot()
	h := &c.handoff
	h.mu.Lock()
	old := h.snap
	changed := !reflect.DeepEqual(old, cur)
	h.snap = cur
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	if d, ok := e.Handoff.NextDeadline().Get(); ok && !c.quitting.Load() {
		wait := max(time.Duration(d.Millis()-e.Store.Clock().Now().Millis())*time.Millisecond, 0) + 10*time.Millisecond
		h.timer = c.deps.AfterFunc(wait, func() { c.SubmitCall(c.reconcileHandoff) })
	}
	h.mu.Unlock()
	rings := false
	for _, in := range cur.Incoming {
		rings = rings || in.Phase == intents.TargetIncoming
	}
	// before the publication: the incoming panel and the main window's presentation read it when they wake
	if h.ring.Swap(rings) != rings && c.os != nil {
		c.os.handoffRing(rings)
	}
	if c.os != nil {
		c.os.handoffNotifications(cur)
	}
	if changed {
		logHandoffChange(c, old, cur)
		c.signalUI()
	}
}

// handoffNotifications posts the system notification of an incoming handoff once, and takes it away on the transition out
// of Incoming, through the SAME notifier as an incoming call (the Gated notifier: not shown while the main window has the
// focus, silent when the app's own ringtone plays, nothing while notifications are denied). The title is the caller as an
// incoming call's is (there is no setting that hides it); the body says from which device. CALL lane only (posted is the
// lane's).
func (o *osState) handoffNotifications(h intents.HandoffSnapshot) {
	if !o.started.Load() || o.gated == nil {
		return
	}
	g := &o.c.handoff
	now := map[string]bool{}
	for _, in := range h.Incoming {
		if in.Phase != intents.TargetIncoming {
			continue
		}
		now[in.ID] = true
		if g.posted[in.ID] {
			continue
		}
		if g.posted == nil {
			g.posted = map[string]bool{}
		}
		g.posted[in.ID] = true
		auth := platform.AuthAuthorized
		if o.worker != nil {
			if auth = o.worker.Authorization(); auth == platform.AuthNotDetermined {
				auth = o.gated.Authorization() // as CallNotifier.Execute: an undetermined status is read again
			}
		}
		if auth != platform.AuthAuthorized {
			continue // as CallNotifier.Execute: nothing is posted unless authorized
		}
		o.gated.Post(platform.NotificationContent{Identifier: HandoffNotificationID(in.ID), Title: handoffCaller(o.c.locz, in),
			Body: o.c.locz.H(i18n.TakeOverFrom, i18n.A("device", present.SanitizeDefault(in.From.Name))), Kind: platform.NotificationIncomingCall,
			Level: platform.LevelActive, PlaysSound: true})
	}
	var gone []string
	for id := range g.posted {
		if !now[id] {
			delete(g.posted, id)
			gone = append(gone, HandoffNotificationID(id))
		}
	}
	if len(gone) > 0 {
		slices.Sort(gone)
		o.gated.Remove(gone)
	}
}

// HandoffNotificationID is the notification identifier of an incoming handoff: "handoff.<handoff id>".
func HandoffNotificationID(id string) string { return "handoff." + id }

// handoffCaller is the caller as the notification names it: the name, else the number, else "Unknown caller".
func handoffCaller(loc i18n.Localizer, in intents.IncomingHandoff) string {
	for _, s := range []string{in.CallerName, in.CallerNumber} {
		if t := present.SanitizeDefault(s); t != "" {
			return t
		}
	}
	return loc.T(i18n.UnknownCaller)
}

// handoffRing starts or stops the ringtone and the window's attention for an incoming handoff, through the same controllers as
// a ringing call (no platform code of its own): the ringtone plays while a call or a handoff rings; the attention is raised and
// released only while no call rings (a ringing call owns it). Never blocks.
func (o *osState) handoffRing(rings bool) {
	if !o.started.Load() {
		return
	}
	call := present.ShouldRing(o.c.store.State())
	if o.ring != nil {
		o.ring.Set(call || rings)
	}
	if o.attn != nil && !call {
		if rings {
			o.attn.Raise(true)
		} else {
			o.attn.Release()
		}
	}
}

// sendHandoff hands one request to the gateway; the reply comes back to the model on the call lane.
func (c *Core) sendHandoff(r intents.HandoffRequest) {
	if r.Refresh {
		if c.handoff.gw != nil {
			c.handoff.gw.HandoffRefresh()
		}
		return
	}
	seq, action, id := r.Seq, r.Action, r.HandoffID
	reply := func(rep domain.HandoffReply) {
		what := "offer"
		if !r.IsOffer() {
			what = action.String()
		}
		c.log.printf("handoff: %s %s: %s", what, id, rep.Status)
		c.SubmitCall(func(e *CallEnv) {
			c.afterHandoff(e, e.Handoff.Result(e.Store, intents.HandoffResult{Seq: seq, Reply: rep}))
		})
	}
	if c.handoff.gw == nil {
		reply(domain.HandoffReply{Status: domain.HandoffUnreachable})
		return
	}
	if r.IsOffer() {
		c.handoff.gw.HandoffOffer(realtime.HandoffOffer{AccountID: r.AccountID, Targets: r.Targets, Slot: r.Slot,
			CallerName: r.OfferName, CallerNumber: r.OfferNumber}, func(rep domain.HandoffReply) {
			id = rep.HandoffID
			reply(rep)
		})
		return
	}
	c.handoff.gw.HandoffAct(action, id, reply)
}

// logHandoffChange logs phase changes with ids and enums only.
func logHandoffChange(c *Core, old, cur intents.HandoffSnapshot) {
	o, hadOld := old.Source.Get()
	if s, ok := cur.Source.Get(); ok && (!hadOld || o.Phase != s.Phase || o.HandoffID != s.HandoffID) {
		c.log.printf("handoff: source call %d phase %d id %s retrieve %d failure %d", s.Call, s.Phase, s.HandoffID, s.Retrieve, s.Failure)
	}
	for _, t := range cur.Incoming {
		before := -1
		for _, x := range old.Incoming {
			if x.ID == t.ID {
				before = int(x.Phase)
			}
		}
		if before != int(t.Phase) {
			c.log.printf("handoff: incoming %s phase %d lost %d", t.ID, t.Phase, t.Lost)
		}
	}
}

// announceHandoff is HandoffModel.OnAnnounce: it publishes the model's snapshot (with the call about to be placed) before the
// engine is asked to place it, so the first snapshot that holds the call already names its party (CALL lane).
func (c *Core) announceHandoff(s intents.HandoffSnapshot) {
	c.handoff.mu.Lock()
	c.handoff.snap = s
	c.handoff.mu.Unlock()
	c.signalUI()
}

// handoffLive reports a source handoff in progress (Parking, Offering, Claimed, Retrieving): quitting then would leave the
// call parked at the provider, so the quit asks as for a live call.
func (c *Core) handoffLive() bool {
	src, ok := c.handoff.published().Source.Get()
	return ok && !src.Phase.IsFinal()
}

// decideQuit is DecideQuit over the store's state and the handoff.
func (c *Core) decideQuit() QuitDecision { return DecideQuitWith(c.store.State(), c.handoffLive()) }

// HandoffFetchPeers asks for the devices of the account of `call` (the Move panel opened, or refreshes); the answer arrives in
// Snapshot.HandoffInputs.Peers. Never blocks; nothing without the realtime client or the gateway's support.
func (c *Core) HandoffFetchPeers(call domain.CallID) {
	if c.handoff.gw == nil {
		return
	}
	in := c.handoffInputs(c.store.State())
	a := intents.HandoffAvailabilityFor(c.store.State(), c.store.Rules(), call, in)
	profile, ok := a.Profile.Get()
	if !ok || in.Links[profile] == "" {
		return
	}
	c.handoff.gw.HandoffFetchPeers(in.Links[profile], func(bool) { c.signalUI() })
}
