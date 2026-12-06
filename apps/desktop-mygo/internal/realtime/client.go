// Package realtime keeps this desktop present at the hosted service: it enrols the device (an ECDSA P-256 key and a
// bearer kept in the secret store), holds a short-lease realtime session, tells the service which accounts are
// enabled and ready, applies the hosted gateway routes to the native engine, and lets the user choose which device
// receives the calls of an account. It is a faithful port of the Rust crate dringg-app-realtime.
//
// File map (lib.rs is split by topic): wire.go (wire types, validation, View, lease arithmetic), proof.go
// (account_proof), jsonx.go (strict decoder, serde-exact writer), transport.go (struct Http), session.go (session
// document, enrolment, claims, device name), client.go (Client, the worker goroutine, selection, withdrawal),
// heartbeat.go (heartbeat.rs), routing.go (routing.rs), clock.go (injectable time).
//
// Goroutines (the Rust threads): "dringg-realtime" runs Client.run, the worker that polls /v1/realtime/sync;
// "dringg-renewal" runs the renewal loop that keeps the lease alive while the worker is not holding a sync. Callers
// never block on the network: View, Refresh and Select only take short mutexes or enqueue; StopAndWithdraw blocks
// (up to 2 s) and belongs on a background goroutine at application quit.
package realtime

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
)

// Store is the part of *intents.Store the client uses.
type Store interface {
	State() *state.AppState
	Subscribe(intents.Subscriber)
	SetIncomingAdmission(intents.IncomingAdmission)
}

// Config is everything Start needs from the application.
type Config struct {
	Store   Store
	Secrets platform.SecretStore
	// Routing applies a hosted routing plan on the application's account queue (see Apply).
	Routing Apply
	// Publish receives every view the client publishes (the Rust app passes a no-op and polls View). It is called on
	// the goroutine that produced the view, serialised, with no client lock held other than the publication mutex: it
	// may call View and Select but must not mutate the store (that re-enters publication). It must not block.
	Publish func(View)
	// DirectRecovery observes fresh negotiated recovery epochs and native-state
	// invalidations. It must only enqueue; no blocking work or Store mutations.
	DirectRecovery func(DirectRecoveryObservation)
	// Handoffs receives every successful handoff listing (see handoff.go). It is called on the handoff goroutine and must
	// only enqueue. Optional.
	Handoffs func(HandoffObservation)
	// Diagnostics receives one line when a request to the service starts failing, fails differently or works again
	// ("/v1/realtime/sync: timeout"). The line holds no secret and no identifier. It must not block. Optional.
	Diagnostics func(string)
	// QuietAfterStop is an opt-in of this port (default false = the Rust behaviour). In Rust the subscriber can still
	// receive views after Stop: the worker's own publication is gated by the stop latch (publish_current_at,
	// lib.rs:794), but native_changed publishes through Client::publish (lib.rs:770-774), which has no gate, so a
	// native state change after Stop still publishes a disconnected view. With QuietAfterStop true, Stop makes every
	// later publication a no-op for the subscriber (the stored view, returned by View, is still updated). A view
	// whose publication had already begun when Stop was called can still be delivered: Stop does not wait for it (it
	// must not, the callback may call Stop).
	QuietAfterStop bool
}

// validate rejects a configuration the worker could only fail on later, with a panic inside a goroutine or a request
// that would go to the wrong place.
func (cfg Config) validate() error {
	switch {
	case cfg.Store == nil:
		return errors.New("realtime: Config.Store is nil")
	case cfg.Secrets == nil:
		return errors.New("realtime: Config.Secrets is nil")
	case cfg.Routing == nil:
		return errors.New("realtime: Config.Routing is nil (the worker applies every hosted routing plan through it)")
	}
	return nil
}

// deps are the seams of the package: production values by default, replaced by tests.
type deps struct {
	clock     Clock
	rt        http.RoundTripper
	base      string
	random    io.Reader
	lookupEnv func(string) (string, bool)
	hostname  func() (string, error)
	total     time.Duration
	realtime  time.Duration
	diag      *diagnostics
}

func productionDeps() *deps {
	return &deps{clock: SystemClock{}, rt: newProductionTransport(), base: Origin, random: rand.Reader,
		lookupEnv: os.LookupEnv, hostname: os.Hostname, total: totalTimeout, realtime: realtimeTimeout}
}

func (d *deps) newHTTP() *httpClient {
	h := newHTTPClient(d.rt, d.base)
	h.total, h.realtime, h.diag = d.total, d.realtime, d.diag
	return h
}

type requestKind int

const (
	reqRefresh requestKind = iota
	reqSelect
	reqStop
)

type request struct {
	kind    requestKind
	localID domain.UUID
	mode    SelectionMode
	epoch   uint64
}

// queueSize is the bounded request queue (sync_channel(4)).
const queueSize = 4

// Client is the realtime presence of this device.
type Client struct {
	d                     *deps
	store                 Store
	secrets               platform.SecretStore
	routing               Apply
	publish               func(View)
	directRecovery        func(DirectRecoveryObservation)
	directEpochs          map[string]uint64 // publication mutex
	directRouteGeneration atomic.Uint64
	directRoutingReady    atomic.Uint64
	quiet                 bool

	// viewMu guards view and viewAt (Rust Mutex<(View, Instant)>).
	viewMu sync.Mutex
	view   View
	viewAt time.Time
	// publishMu serialises publications (view store + callback) so that callbacks arrive in the order the views were
	// stored. Rust runs the callback under the view mutex; here the view mutex is released first so the callback can
	// call View.
	publishMu sync.Mutex

	requests chan request
	// epoch counts invalidations of the account state; stopping is the stop latch.
	epoch    atomic.Uint64
	stopping atomic.Bool
	// acceptedRevision is the presence revision of the last accepted view; the incoming admission only trusts the view
	// while the store is still at that revision.
	acceptedRevision    atomic.Uint64
	observationRevision atomic.Uint64
	// transport serialises every realtime post: the held sync, the selection post, the final sync; the renewal
	// goroutine only TryLocks it; the withdrawal waits for it.
	transport sync.Mutex
	// withdrawal is the identity the withdrawal and nothing else uses; absent until enrolment succeeded.
	withdrawalMu sync.Mutex
	withdrawal   domain.Option[withdrawalIdentity]
	heartbeat    heartbeat
	// maintenanceActive: the worker is not in a held sync, so the renewal goroutine may renew.
	maintenanceActive atomic.Bool
	renewUrgent       atomic.Bool
	renewWake         chan struct{}
	lastSyncMu        sync.Mutex
	lastSync          time.Time

	// the call handoff (handoff.go)
	handoffs func(HandoffObservation)
	hoMu     sync.Mutex
	ho       handoffState

	done chan struct{}
	wg   sync.WaitGroup
}

type withdrawalIdentity struct {
	bearer domain.Secret
	name   string
}

func newClient(d *deps, cfg Config) *Client {
	c := &Client{
		d: d, store: cfg.Store, secrets: cfg.Secrets, routing: cfg.Routing, publish: cfg.Publish, directRecovery: cfg.DirectRecovery, quiet: cfg.QuietAfterStop,
		handoffs: cfg.Handoffs,
		requests: make(chan request, queueSize), done: make(chan struct{}),
		renewWake: make(chan struct{}, 1),
		lastSync:  d.clock.Now(),
	}
	c.ho.init()
	c.acceptedRevision.Store(^uint64(0))
	c.directRouteGeneration.Store(1)
	c.maintenanceActive.Store(true)
	c.heartbeat.c.accounts = map[domain.UUID]cacheEntry{}
	c.viewAt = d.clock.Now()
	if c.publish == nil {
		c.publish = func(View) {}
	}
	return c
}

// Start builds the client, hooks it to the store and starts its two goroutines. It panics with a clear message when
// the configuration is invalid (nil Store, Secrets or Routing); use StartChecked to get an error instead.
func Start(cfg Config) *Client {
	c, err := StartChecked(cfg)
	if err != nil {
		panic(err.Error())
	}
	return c
}

// StartChecked is Start that reports an invalid configuration (nil Store, Secrets or Routing) as an error, before
// anything is started.
func StartChecked(cfg Config) (*Client, error) { return startChecked(cfg, productionDeps()) }

func start(cfg Config, d *deps) *Client {
	c, err := startChecked(cfg, d)
	if err != nil {
		panic(err.Error())
	}
	return c
}

func startChecked(cfg Config, d *deps) (*Client, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if d.rt == nil {
		return nil, errNilTransport
	}
	if cfg.Diagnostics != nil {
		d.diag = newDiagnostics(cfg.Diagnostics)
	}
	c := newClient(d, cfg)
	cfg.Store.SetIncomingAdmission(c.admit)
	cfg.Store.Subscribe(func(old, now *state.AppState) { c.nativeChanged(old, now) })
	c.wg.Add(2)
	go func() { defer c.wg.Done(); c.renewDuringMaintenance(d.newHTTP()) }()
	go func() {
		defer c.wg.Done()
		c.run(d.newHTTP())
		c.ho.cancel() // the handoff goroutine ends with the worker, whatever ended it
	}()
	c.wg.Add(2)
	go func() { defer c.wg.Done(); c.runHandoffActions(d.newHTTP()) }()
	go func() { defer c.wg.Done(); c.runHandoffBackground(d.newHTTP()) }()
	go func() { c.wg.Wait(); close(c.done) }()
	return c, nil
}

// admit is the incoming-call admission installed in the store (RT-055): a new incoming call of a local account is
// admitted unless the view that is current for the store's present state says another device is the master of its
// hosted account. While the store has moved on from the last accepted view (account edit, engine or network change) the
// view is not trusted and the call is admitted. (Rust also admits when its weak store reference is gone; here the
// closure keeps the store alive.)
func (c *Client) admit(id domain.UUID) bool {
	if c.store.State().PresenceRevision != c.acceptedRevision.Load() {
		return true
	}
	return !c.View().OtherMaster(id)
}

// Done is closed when both goroutines have ended (after Stop or StopAndWithdraw).
func (c *Client) Done() <-chan struct{} { return c.done }

// nativeChanged is native_changed (RT-040): any change of profiles, network, engine, dialable profiles or native
// account identities invalidates the current view and the in-flight work, and schedules an immediate renewal and
// pass. It runs inside the store's notification, so it never blocks.
func (c *Client) nativeChanged(old, now *state.AppState) {
	if slices.Equal(old.Profiles, now.Profiles) && old.Network == now.Network && old.Engine == now.Engine &&
		slices.Equal(old.DialableProfiles(), now.DialableProfiles()) && !old.NativeAccountIdentitiesChanged(now) {
		return
	}
	c.epoch.Add(1)
	c.directRouteGeneration.Add(1)
	c.directRoutingReady.Store(0)
	c.heartbeat.mu.Lock()
	c.heartbeat.c.invalidateChanged(old, now)
	c.heartbeat.mu.Unlock()
	c.renewUrgent.Store(true)
	c.wakeRenew()
	v := c.View()
	v.Connected = false
	v.Observation = domain.None[Observation]()
	c.publishUnconditional(v)
	c.Refresh()
}

// View is the current snapshot, aged: past its lease it is disconnected and has no observation.
func (c *Client) View() View {
	c.viewMu.Lock()
	v, at := c.view.Clone(), c.viewAt
	c.viewMu.Unlock()
	return freshView(v, at, c.d.clock.Now())
}

// Refresh asks the worker to re-post the account list. Dropped when the queue is full.
func (c *Client) Refresh() {
	select {
	case c.requests <- request{kind: reqRefresh}:
	default:
	}
}

// Select queues the choice of where the calls of the local account ring ("this device" or "automatic"). It only
// enqueues: the HTTPS work and the route reconciliation stay on the worker. It returns the view with the selection
// pending, without any optimistic change of the master; the result arrives in later views.
func (c *Client) Select(localID domain.UUID, mode SelectionMode) (View, error) {
	c.viewMu.Lock()
	defer c.viewMu.Unlock()
	now := c.d.clock.Now()
	id := localID.String()
	if c.stopping.Load() || !c.view.Connected || !freshView(c.view.Clone(), c.viewAt, now).Connected ||
		!slices.ContainsFunc(c.view.Links, func(l Link) bool { return l.ClientAccountID == id }) {
		return View{}, Error(MsgReconnectFirst)
	}
	if s, ok := c.view.Selection.Get(); ok && s.Pending {
		return View{}, Error(MsgSelectionInProgress)
	}
	select {
	case c.requests <- request{kind: reqSelect, localID: localID, mode: mode, epoch: c.epoch.Load()}:
	default:
		return View{}, Error(MsgBusy)
	}
	c.view.Selection = domain.Some(Selection{LocalAccountID: id, Pending: true, Mode: mode})
	return freshView(c.view.Clone(), c.viewAt, now), nil
}

// Stop sets the stop latch and tries to queue a Stop request. The latch is what stops the work: the worker publishes
// no view after it and leaves at its next check. A Stop request dropped from a full queue is not retried (RT-031).
//
// What Stop really guarantees (identical to Rust, lib.rs:712-715 and the loop of Client::run, lib.rs:830-1136):
//   - It does not abort anything in flight. A Stop during enrolment lets the enrolment finish (enroll, lib.rs:861), then
//     the accounts post, the route lookup and one Routing call (lib.rs:880-936); the first stop check after those is
//     lib.rs:937, which ends the pass with "Real time stopped", so no held sync is started. A held sync that is already
//     on the wire is not aborted either: it returns (up to 2.2 s, REALTIME_TIMEOUT lib.rs:36), its result is not
//     published, and the loop ends at lib.rs:995.
//   - Whenever the session exists, the worker then sends the final empty sync ("ready_accounts":[], wait_seconds 0,
//     lib.rs:1134), best effort, after taking the transport lock (it waits for a held sync to return).
//   - StopAndWithdraw waits only 2 s for the transport lock (lib.rs:722), which is shorter than the 2.2 s sync timeout:
//     with a stuck held sync it gives up and sends nothing (the worker's own final sync still follows when the held
//     sync returns, as above).
//   - Views may still reach the subscriber after Stop unless Config.QuietAfterStop is set (see there).
func (c *Client) Stop() {
	c.stopping.Store(true)
	c.wakeRenew()
	c.ho.cancel() // the handoff request in flight ends now; the queued ones are answered HandoffUnreachable
	select {
	case c.requests <- request{kind: reqStop}:
	default:
	}
}

// StopAndWithdraw is for an actual application quit only (never for suspension): it stops, then tells the service
// within 2 s that this device offers no account any more. Blocking: call it on a background goroutine. The 2 s bound
// is shorter than the 2.2 s sync timeout, so while a held sync is stuck it gives up without sending anything (see Stop;
// Rust lib.rs:717-732).
func (c *Client) StopAndWithdraw() {
	c.Stop()
	h := c.d.newHTTP()
	c.withdrawWith(2*time.Second, func(bearer domain.Secret, name string, remaining time.Duration) (bool, error) {
		body := newWriter().str("kind", "desktop").str("name", name).raw("ready_accounts", stringList(nil)).
			raw("enabled_accounts", stringList(nil)).u64("wait_seconds", 0).bytes()
		headers := []header{{"Accept", "*/*"}, {"X-Dringg-Realtime-Lease", "3"}, {"X-Dringg-Realtime-Gateway-Ready", ""}}
		r, err := h.exchange(pathSync, headers, domain.Some(bearer), body, remaining, nil)
		switch {
		case err != nil:
			return false, err
		case isSuccess(r.status):
			return true, nil
		case r.status == 429 || r.status == 503:
			return false, nil
		}
		return false, ErrFailure
	})
}

// withdrawWith is withdraw_with (RT-030): wait (polling every 10 ms) until no sync is in flight, then send the empty
// sync, retrying up to 5 times 25 ms apart while the service answers "busy" (send returns false, nil). send returns
// (true, nil) when done, (false, err) when it must give up.
func (c *Client) withdrawWith(timeout time.Duration, send func(bearer domain.Secret, name string, remaining time.Duration) (bool, error)) {
	c.Stop()
	c.withdrawalMu.Lock()
	w, ok := c.withdrawal.Get()
	c.withdrawalMu.Unlock()
	if !ok {
		return
	}
	clock := c.d.clock
	deadline := clock.Now().Add(timeout)
	remaining := func() time.Duration { return max(deadline.Sub(clock.Now()), 0) }
	for clock.Now().Before(deadline) {
		if c.transport.TryLock() {
			defer c.transport.Unlock()
			for range 5 {
				r := remaining()
				if r <= 0 {
					return
				}
				done, err := send(w.bearer, w.name, r)
				if done || err != nil {
					return
				}
				sleep(clock, min(25*time.Millisecond, r))
			}
			return
		}
		sleep(clock, min(10*time.Millisecond, remaining()))
	}
}

// publishUnconditional is Client::publish (RT-042): store and publish with no guard (native_changed only).
func (c *Client) publishUnconditional(v View) {
	c.publishMu.Lock()
	defer c.publishMu.Unlock()
	c.viewMu.Lock()
	c.view, c.viewAt = v.Clone(), c.d.clock.Now()
	c.viewMu.Unlock()
	if c.quiet && c.stopping.Load() {
		return
	}
	if c.directRecovery != nil {
		c.directRecovery(DirectRecoveryObservation{View: v.Clone(), NativeRevision: ^uint64(0)})
	}
	c.publish(v.Clone())
}

// publishCurrentAt is publish_current_at (RT-041): nothing is published once stopping or when the epoch moved; a
// observation older than the newest published one is dropped; the selection status of the current view is kept; the
// view ages from started (the request start).
func (c *Client) publishCurrentAt(v View, epoch, revision uint64, started time.Time) bool {
	c.publishMu.Lock()
	defer c.publishMu.Unlock()
	c.viewMu.Lock()
	if c.stopping.Load() || c.epoch.Load() != epoch {
		c.viewMu.Unlock()
		return false
	}
	if o, ok := v.Observation.Get(); ok {
		if o.Revision < c.observationRevision.Load() {
			c.viewMu.Unlock()
			return false
		}
		c.observationRevision.Store(o.Revision)
	}
	// A user can enqueue while a held sync is returning; retain that request's status.
	v.Selection = c.view.Selection
	c.acceptedRevision.Store(revision)
	v = freshView(v, started, c.d.clock.Now())
	c.view, c.viewAt = v.Clone(), started
	c.viewMu.Unlock()
	c.observeDirectEpochs(v)
	if c.directRecovery != nil {
		c.directRecovery(DirectRecoveryObservation{View: v.Clone(), NativeRevision: revision, RoutingReady: c.directRoutingReady.Load() == c.directRouteGeneration.Load()})
	}
	c.publish(v.Clone())
	return true
}

func (c *Client) finishSelection(err domain.Option[string]) {
	c.viewMu.Lock()
	defer c.viewMu.Unlock()
	if s, ok := c.view.Selection.Get(); ok {
		s.Pending = false
		s.Error = err
		c.view.Selection = domain.Some(s)
	}
}

// Format redacts the whole client (%v %+v %#v %s %q ...): its sub-structures hold the bearer, the session proofs and the
// gateway passwords (as domain.Secret, but a redacting method is the belt to that braces).
func (*Client) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "realtime.Client{<redacted>}") }

// MarshalJSON redacts.
func (*Client) MarshalJSON() ([]byte, error) { return []byte(`"` + domain.RedactedText + `"`), nil }

// MarshalText redacts.
func (*Client) MarshalText() ([]byte, error) { return []byte(domain.RedactedText), nil }

// ---- the worker ----

// worker is the state `run` keeps between passes.
type worker struct {
	c          *Client
	h          *httpClient
	session    *session
	lastClaims []accountClaim
	haveClaims bool
	links      []Link
	revision   domain.Option[uint64]
	claimsAt   time.Time
}

// Format redacts the worker (it holds the session and the account claims, whose proofs are password-equivalent).
func (worker) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "worker{<redacted>}") }

// MarshalJSON redacts.
func (worker) MarshalJSON() ([]byte, error) { return []byte(`"` + domain.RedactedText + `"`), nil }

// MarshalText redacts.
func (worker) MarshalText() ([]byte, error) { return []byte(domain.RedactedText), nil }

type selectionRequest struct {
	localID domain.UUID
	mode    SelectionMode
	epoch   uint64
}

// recv is rx.recv_timeout(delay): a queued request is returned first, even for a zero delay; otherwise wait for a
// request or the timeout. timedOut is true when nothing arrived.
func (c *Client) recv(delay time.Duration) (r request, timedOut bool) {
	select {
	case r = <-c.requests:
		return r, false
	default:
	}
	if delay <= 0 {
		return request{}, true
	}
	t := c.d.clock.NewTimer(delay)
	defer t.Stop()
	select {
	case r = <-c.requests:
		return r, false
	case <-t.C():
		return request{}, true
	}
}

// run is Client::run (RT-045): the loop of the worker goroutine.
//
// Each iteration waits `delay` for a request, runs one pass (claims, routes, the held sync, a queued selection),
// publishes the result and sets the next delay: 50 ms after a success, 1, 2, 4, 8, 8... s after consecutive failures,
// 0 after an account change. The stop latch is checked at the top and after each pass.
func (c *Client) run(h *httpClient) {
	w := &worker{c: c, h: h, claimsAt: c.d.clock.Now()}
	var delay time.Duration
	var failures uint32
	for {
		if c.stopping.Load() {
			break
		}
		var selection *selectionRequest
		r, timedOut := c.recv(delay)
		if !timedOut {
			switch r.kind {
			case reqStop:
				w.finish()
				return
			case reqRefresh:
				w.haveClaims, w.lastClaims = false, nil
			case reqSelect:
				selection = &selectionRequest{localID: r.localID, mode: r.mode, epoch: r.epoch}
			}
		}
		epoch := c.epoch.Load()
		nativeRevision := c.store.State().PresenceRevision
		c.maintenanceActive.Store(true)
		c.wakeRenew()
		observedAt := c.d.clock.Now()
		attempted := false
		o, err := w.pass(selection != nil, epoch, nativeRevision, &observedAt, &attempted)
		if c.stopping.Load() {
			break
		}
		if c.epoch.Load() != epoch || c.store.State().PresenceRevision != nativeRevision {
			if selection != nil {
				c.finishSelection(domain.Some(MsgAccountStateRetry))
			}
			delay = 0
			continue
		}
		if selection != nil {
			if err == nil {
				if next, serr := w.selectMaster(selection, epoch, nativeRevision); serr == nil {
					c.finishSelection(domain.None[string]())
					o = next
				} else {
					c.finishSelection(domain.Some(errText(serr)))
				}
			} else {
				c.finishSelection(domain.Some(MsgChooseFailed))
			}
		}
		view := View{Links: slices.Clone(w.links), Selection: c.View().Selection}
		if w.session != nil && w.session.installationID.IsSome() {
			view.Enrolled = true
			view.InstallationID = w.session.installationID
		}
		if err == nil {
			w.onSuccess(&view, o)
			failures = 0
			delay = 50 * time.Millisecond
		} else {
			w.revision = domain.None[uint64]()
			c.viewMu.Lock()
			cached, stamp := c.view.Clone(), c.viewAt
			c.viewMu.Unlock()
			cached = freshView(cached, stamp, c.d.clock.Now())
			if !attempted && cached.Connected {
				view = cached
				observedAt = stamp
			} else {
				view.Error = domain.Some(errText(err))
			}
			c.maintenanceActive.Store(true)
		c.wakeRenew()
			if failures < ^uint32(0) {
				failures++
			}
			delay = time.Duration(uint64(1)<<min(failures-1, 3)) * time.Second
		}
		c.publishCurrentAt(view, epoch, nativeRevision, observedAt)
	}
	w.finish()
}

// finish is the last sync of the worker (RT-072): best effort, under the transport lock, result ignored.
func (w *worker) finish() {
	s := w.session
	if s == nil {
		return
	}
	w.c.transport.Lock()
	defer w.c.transport.Unlock()
	body := newWriter().str("kind", "desktop").str("name", s.name).raw("ready_accounts", stringList(nil)).
		raw("enabled_accounts", stringList(nil)).u64("wait_seconds", 0).bytes()
	_, _ = w.h.post(pathSync, domain.Some(s.bearer), body)
}

// onSuccess is the Ok arm of the result handling (RT-043).
func (w *worker) onSuccess(view *View, o Observation) {
	c := w.c
	c.viewMu.Lock()
	if s, ok := c.view.Selection.Get(); ok && !s.Pending && s.Mode == ThisDevice && w.session != nil {
		if own, ok := w.session.installationID.Get(); ok {
			i := slices.IndexFunc(w.links, func(l Link) bool { return l.ClientAccountID == s.LocalAccountID })
			if i >= 0 {
				j := slices.IndexFunc(o.Accounts, func(a Account) bool { return a.AccountID == w.links[i].ID })
				if j >= 0 {
					if m, ok := o.Accounts[j].Master.Get(); ok && m.InstallationID == own {
						s.Error = domain.None[string]()
						c.view.Selection = domain.Some(s)
					}
				}
			}
		}
	}
	c.viewMu.Unlock()
	// A hosted account enabled elsewhere can withdraw a direct desktop's authority. Discover its generated route on
	// that transition, rather than waiting for the periodic account reconciliation.
	previous := c.View()
	for _, account := range o.Accounts {
		direct := slices.ContainsFunc(w.links, func(l Link) bool { return l.ID == account.AccountID && l.Mode == "direct" })
		if !direct || (w.session != nil && slices.ContainsFunc(w.session.routes, func(r Route) bool { return r.RemoteID == account.AccountID })) {
			continue
		}
		po, ok := previous.Observation.Get()
		if !ok {
			continue
		}
		k := slices.IndexFunc(po.Accounts, func(a Account) bool { return a.AccountID == account.AccountID })
		if k < 0 {
			continue
		}
		if masterID(po.Accounts[k]) != masterID(account) {
			w.haveClaims, w.lastClaims = false, nil
			break
		}
	}
	w.revision = domain.Some(o.Revision)
	view.Connected = true
	view.Observation = domain.Some(o)
}

func masterID(a Account) domain.Option[string] {
	if m, ok := a.Master.Get(); ok {
		return domain.Some(m.InstallationID)
	}
	return domain.None[string]()
}

// pass is the closure of `run`: one reconciliation and one held sync. attempted is set once the sync is about to be
// sent; observedAt is the time that request starts.
func (w *worker) pass(hasSelection bool, epoch, nativeRevision uint64, observedAt *time.Time, attempted *bool) (Observation, error) {
	c := w.c
	routeGeneration := c.directRouteGeneration.Load()
	clock := c.d.clock
	st := c.store.State()
	if w.session == nil {
		if len(st.Profiles) == 0 {
			return Observation{}, Error(MsgAddAccount)
		}
		s, err := loadOrCreate(c.d, c.secrets)
		if err != nil {
			return Observation{}, err
		}
		w.session = s
	}
	s := w.session
	if err := enroll(c.d, w.h, c.secrets, s); err != nil {
		return Observation{}, err
	}
	c.withdrawalMu.Lock()
	c.withdrawal = domain.Some(withdrawalIdentity{bearer: s.bearer, name: s.name})
	c.withdrawalMu.Unlock()
	installation, ok := s.installationID.Get()
	if !ok {
		return Observation{}, ErrFailure
	}
	c.heartbeat.mu.Lock()
	c.heartbeat.c.identity = domain.Some(identity{bearer: s.bearer, name: s.name, installationID: installation})
	c.heartbeat.mu.Unlock()
	next, err := claims(st, c.secrets)
	if err != nil {
		return Observation{}, err
	}
	if !w.haveClaims || !claimsEqual(w.lastClaims, next) || clock.Now().Sub(w.claimsAt) > 10*time.Second {
		if err := w.reconcileAccounts(s, next, epoch, nativeRevision); err != nil {
			return Observation{}, err
		}
	}
	plan := Plan{Routes: slices.Clone(s.routes)}
	for _, cl := range w.lastClaims {
		plan.Claims = append(plan.Claims, Claim{LocalID: cl.ClientAccountID, Proof: cl.Proof})
	}
	pendingRoute := c.routing(plan) != nil
	if !pendingRoute && c.epoch.Load() == epoch && c.store.State().PresenceRevision == nativeRevision && c.directRouteGeneration.Load() == routeGeneration {
		c.directRoutingReady.Store(routeGeneration)
	} else {
		c.directRoutingReady.Store(0)
	}
	if c.stopping.Load() {
		return Observation{}, Error(MsgStopped)
	}
	if c.epoch.Load() != epoch || c.store.State().PresenceRevision != nativeRevision {
		return Observation{}, Error(MsgAccountState)
	}
	c.transport.Lock()
	defer c.transport.Unlock()
	if c.stopping.Load() || c.epoch.Load() != epoch || c.store.State().PresenceRevision != nativeRevision {
		return Observation{}, Error(MsgStopped)
	}
	c.heartbeat.mu.Lock()
	st = c.store.State()
	if c.epoch.Load() != epoch || st.PresenceRevision != nativeRevision {
		c.heartbeat.mu.Unlock()
		return Observation{}, Error(MsgAccountState)
	}
	if !pendingRoute {
		accounts := map[domain.UUID]cacheEntry{}
		for _, p := range st.Profiles {
			if !slices.ContainsFunc(w.links, func(l Link) bool { return l.ClientAccountID == p.ID().String() }) {
				continue
			}
			e := cacheEntry{profile: p}
			for _, r := range s.routes {
				if r.LocalID == p.ID().String() {
					e.gateway = domain.Some(r.RemoteID)
					break
				}
			}
			accounts[p.ID()] = e
		}
		c.heartbeat.c.accounts = accounts
	}
	ready, enabled, gateway := c.heartbeat.c.inputs(st)
	c.heartbeat.mu.Unlock()
	c.maintenanceActive.Store(false)
	c.renewUrgent.Store(false)
	*observedAt = clock.Now()
	*attempted = true
	c.lastSyncMu.Lock()
	c.lastSync = *observedAt
	c.lastSyncMu.Unlock()
	wait := syncWaitSeconds
	if hasSelection {
		wait = 0
	}
	body := newWriter().str("kind", "desktop").str("name", s.name).raw("ready_accounts", stringList(ready)).
		raw("enabled_accounts", stringList(enabled))
	if rev, ok := w.revision.Get(); ok {
		body.u64("after_revision", rev)
	} else {
		body.null("after_revision")
	}
	body.u64("wait_seconds", wait)
	raw, err := w.h.postBearer(pathSync, domain.Some(s.bearer), gateway, body.bytes())
	if err != nil {
		return Observation{}, err
	}
	o, derr := decodeObservation(raw)
	if derr != nil {
		return Observation{}, ErrFailure
	}
	if err := validateObservation(o, w.links); err != nil {
		return Observation{}, err
	}
	c.observeHandoffs(o, *observedAt)
	return o, nil
}

// reconcileAccounts is the claims block of the pass (RT-013, RT-034, RT-035): post the claims, validate the links,
// look up the route of every distinct hosted account and store the resulting routes.
func (w *worker) reconcileAccounts(s *session, next []accountClaim, epoch, nativeRevision uint64) error {
	c := w.c
	raw, err := w.h.post(pathAccounts, domain.Some(s.bearer), claimsBody(next))
	if err != nil {
		return err
	}
	list, derr := decodeLinkList(raw)
	if derr != nil {
		return ErrFailure
	}
	if err := validLinks(list, next); err != nil {
		return err
	}
	c.heartbeat.mu.Lock()
	if c.epoch.Load() != epoch || c.store.State().PresenceRevision != nativeRevision {
		c.heartbeat.mu.Unlock()
		return Error(MsgAccountState)
	}
	c.heartbeat.c.links = slices.Clone(list)
	c.heartbeat.mu.Unlock()
	w.links = list
	w.revision = domain.None[uint64]()
	routes := []Route{}
	responses := map[string]remoteRoute{}
	for _, link := range w.links {
		i := slices.IndexFunc(next, func(cl accountClaim) bool { return cl.ClientAccountID == link.ClientAccountID })
		if i < 0 {
			return ErrFailure
		}
		if _, seen := responses[link.ID]; !seen {
			resp, err := w.h.route(s.bearer, link.ID)
			if err != nil {
				return err
			}
			responses[link.ID] = resp
		}
		route, err := resolveRoute(responses[link.ID], link, next[i].Proof, s.routes)
		if err != nil {
			return err
		}
		if r, ok := route.Get(); ok {
			routes = append(routes, r)
		}
	}
	if !routesEqual(s.routes, routes) {
		s.routes = routes
		if err := save(c.secrets, s); err != nil {
			return err
		}
	}
	w.lastClaims, w.haveClaims = next, true
	w.claimsAt = c.d.clock.Now()
	return nil
}

// selectMaster posts the queued selection (RT-057) under the transport lock and returns the new observation.
func (w *worker) selectMaster(sel *selectionRequest, epoch, nativeRevision uint64) (Observation, error) {
	c := w.c
	c.transport.Lock()
	defer c.transport.Unlock()
	if c.stopping.Load() || sel.epoch != epoch || c.epoch.Load() != epoch || c.store.State().PresenceRevision != nativeRevision {
		return Observation{}, Error(MsgAccountStateRetry)
	}
	id := sel.localID.String()
	i := slices.IndexFunc(w.links, func(l Link) bool { return l.ClientAccountID == id })
	if i < 0 {
		return Observation{}, Error(MsgAccountUnavailable)
	}
	if w.session == nil {
		return Observation{}, ErrFailure
	}
	body := newWriter().str("account_id", w.links[i].ID).str("mode", sel.mode.String()).bytes()
	raw, err := w.h.post(pathMaster, domain.Some(w.session.bearer), body)
	if err != nil {
		return Observation{}, err
	}
	next, derr := decodeObservation(raw)
	if derr != nil {
		return Observation{}, ErrFailure
	}
	if err := validateObservation(next, w.links); err != nil {
		return Observation{}, err
	}
	if c.epoch.Load() != epoch || c.store.State().PresenceRevision != nativeRevision {
		return Observation{}, Error(MsgAccountStateRetry)
	}
	return next, nil
}
