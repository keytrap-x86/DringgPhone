package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
)

// This file is the client side of the call handoff (/v1/handoff/*, see the gateway README "Call handoff between devices
// of one account"): typed requests with strict parsing, the listing refreshed whenever the sync revision moves, and the
// raw device list of the last sync (the candidates of a handoff).
//
// Goroutine "dringg-handoff" runs every handoff request, one at a time, with its own HTTP client: never under the
// transport lock (the held sync owns it for about a second and a claim is a race), never on the worker (a slow request
// would lapse the 3 s lease). Callers only enqueue. Results and listings are delivered on that goroutine: the receivers
// must only enqueue. Stop cancels the request in flight and answers the queued ones with HandoffUnreachable.
//
// Privacy: the slot, the caller name and the caller number travel in request and response bodies only. Nothing in this
// package logs; the values that carry them print redacted (domain.HandoffRecord, domain.HandoffReply).

const (
	pathHandoffOffer = "/v1/handoff/offer"
	pathHandoffList  = "/v1/handoff/list"
	pathHandoffPeers = "/v1/handoff/peers"
	pathHandoffBase  = "/v1/handoff/"

	// HandoffRequestTimeout bounds one handoff request. A claim and its one retry (after a transport error) take at most
	// 6 s of the gateway's 12 s claim deadline (intents.HandoffGatewayClaimDeadline budgets the takeover call with the rest).
	HandoffRequestTimeout = intents.HandoffRequestTimeout
	// maxHandoffTargets is the gateway's limit of targets per offer.
	maxHandoffTargets = 7
	// maxListedHandoffs bounds a listing (the gateway keeps one live offer per account and source, plus finished
	// ones for 10 s).
	maxListedHandoffs = 64
	// handoffQueueSize bounds the queued requests; a request that does not fit is answered HandoffUnreachable at once.
	handoffQueueSize = 16
	// Background requests (list, peers) after a failure wait HandoffBackoffMin, doubled at each failure up to
	// HandoffBackoffMax, whatever the revisions do; a 429's Retry-After is honoured when longer.
	HandoffBackoffMin = 2 * time.Second
	HandoffBackoffMax = 60 * time.Second
	// HandoffUnsupportedPause: a 404 on /v1/handoff/list means a gateway without the routes: no handoff request at all for
	// this long, even if the sync says handoff_revision.
	HandoffUnsupportedPause = 15 * time.Minute
	// HandoffBackgroundPerMinute is the per-process budget of background handoff requests (list and peers) in any 60 s.
	// Actions (offer, claim, complete, release, decline, cancel) are counted but never held (their answers have deadlines):
	// the total stays at most this plus the actions of the handoffs of that minute (at most 6 per handoff), within the
	// gateway's 60/min handoff bucket and the 30/min the client is held to while fewer than two handoffs a minute run.
	HandoffBackgroundPerMinute = 20
)

// HandoffObservation is the handoff listing of this device, delivered after every successful /v1/handoff/list.
type HandoffObservation struct {
	// Revision is the sync revision the listing was fetched for (the listing is at least that recent).
	Revision uint64
	// Handoffs are the handoffs this device is the source or a target of. Their caller fields are personal data.
	Handoffs []domain.HandoffRecord
	// Dropped counts the records (listing and peers) that failed the strict checks and were left out (their content is not
	// kept).
	Dropped int
}

// HandoffOffer is the body of /v1/handoff/offer. Slot, CallerName and CallerNumber are personal data.
type HandoffOffer struct {
	AccountID    string
	Targets      []string
	Slot         string
	CallerName   string
	CallerNumber string
}

// Format redacts the offer (every verb).
func (o HandoffOffer) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, "HandoffOffer{"+o.AccountID+" targets:"+strings.Join(o.Targets, ",")+" "+domain.RedactedText+"}")
}

// handoffJob is one queued request.
type handoffJob struct {
	path string
	body []byte
	read func(o *object) domain.HandoffReply
	done func(domain.HandoffReply)
}

// handoffState is the client's handoff side, guarded by Client.hoMu.
type handoffState struct {
	// supported: the latest sync carried handoff_revision (a gateway with the handoff routes); seen is that value, listed the
	// value of the last successful listing.
	supported    bool
	seen, listed domain.Option[uint64]
	// failures, retryAt: the backoff of the background requests; pausedUntil: no request at all before it (a 404 on list).
	failures    int
	retryAt     time.Time
	pausedUntil time.Time
	// sent are the handoff requests of the last 60 s (the limiter).
	sent []time.Time
	// peers are the devices of each hosted account the Move panel asked for; peerReq the accounts waiting for a fetch and
	// peerDone their callers.
	peers    map[string]HandoffPeerSet
	peerReq  []string
	peerDone map[string][]func(bool)
	// busy: a background request runs; again: a refresh was asked for (HandoffRefresh).
	busy  bool
	again bool

	ctx    context.Context
	cancel context.CancelFunc
	kick   chan struct{}
	jobs   chan handoffJob
}

// HandoffPeerSet is the answer of /v1/handoff/peers for one account and when it arrived.
type HandoffPeerSet struct {
	Devices []Device
	At      time.Time
}

func (s *handoffState) init() {
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.kick = make(chan struct{}, 1)
	s.jobs = make(chan handoffJob, handoffQueueSize)
}

// observeHandoffs follows each sync (worker or renewal): whether the gateway supports handoff (handoff_revision present)
// and that revision. A listing is due when support is first seen and whenever the handoff revision changes, never for the
// global revision. Never blocks; costs no request by itself.
func (c *Client) observeHandoffs(o Observation, _ time.Time) {
	c.hoMu.Lock()
	rev, ok := o.HandoffRevision.Get()
	c.ho.supported = ok
	if ok {
		c.ho.seen = domain.Some(rev)
	}
	due := c.backgroundDueLocked()
	c.hoMu.Unlock()
	if due {
		c.kickHandoffs()
	}
}

func (c *Client) kickHandoffs() {
	select {
	case c.ho.kick <- struct{}{}:
	default:
	}
}

// supportedLocked: the gateway has the handoff routes and no 404 paused them.
func (c *Client) supportedLocked(now time.Time) bool {
	return c.ho.supported && !now.Before(c.ho.pausedUntil)
}

// limiterLocked forgets the stamps older than a minute and reports how many requests the last minute held.
func (c *Client) limiterLocked(now time.Time) int {
	c.ho.sent = slices.DeleteFunc(c.ho.sent, func(t time.Time) bool { return now.Sub(t) >= time.Minute })
	return len(c.ho.sent)
}

// backgroundDueLocked: a list or peers request may go now.
func (c *Client) backgroundDueLocked() bool {
	now := c.d.clock.Now()
	if c.ho.busy || !c.supportedLocked(now) || now.Before(c.ho.retryAt) || c.limiterLocked(now) >= HandoffBackgroundPerMinute {
		return false
	}
	return len(c.ho.peerReq) > 0 || c.ho.again || c.ho.listed != c.ho.seen
}

// HandoffSupported reports whether the gateway supports handoff (its latest sync said handoff_revision) and no 404 paused
// it. Cheap; safe from any goroutine.
func (c *Client) HandoffSupported() bool {
	c.hoMu.Lock()
	defer c.hoMu.Unlock()
	return c.supportedLocked(c.d.clock.Now())
}

// HandoffPeers are the devices of the accounts the Move panel asked for (HandoffFetchPeers), by hosted account id, with the
// time of the answer. Cheap; safe from any goroutine.
func (c *Client) HandoffPeers() map[string]HandoffPeerSet {
	c.hoMu.Lock()
	defer c.hoMu.Unlock()
	out := make(map[string]HandoffPeerSet, len(c.ho.peers))
	for id, p := range c.ho.peers {
		out[id] = HandoffPeerSet{Devices: slices.Clone(p.Devices), At: p.At}
	}
	return out
}

// HandoffFetchPeers asks for the devices of one hosted account (the Move panel opened or refreshes). done (optional) gets
// whether the answer arrived; it runs on the handoff goroutine, or at once when the gateway has no handoff support, and must
// only enqueue. Subject to the backoff and the limiter: the panel shows its loading state meanwhile.
func (c *Client) HandoffFetchPeers(account string, done func(ok bool)) {
	c.hoMu.Lock()
	if !c.supportedLocked(c.d.clock.Now()) || c.stopping.Load() {
		c.hoMu.Unlock()
		if done != nil {
			done(false)
		}
		return
	}
	if !slices.Contains(c.ho.peerReq, account) {
		c.ho.peerReq = append(c.ho.peerReq, account)
	}
	if done != nil {
		if c.ho.peerDone == nil {
			c.ho.peerDone = map[string][]func(bool){}
		}
		c.ho.peerDone[account] = append(c.ho.peerDone[account], done)
	}
	due := c.backgroundDueLocked()
	c.hoMu.Unlock()
	if due {
		c.kickHandoffs()
	}
}

// HandoffOffer posts an offer. done receives HandoffOK with the new handoff id, HandoffConflict (handoff_active),
// HandoffRejected or HandoffUnreachable. Never blocks; done runs on the handoff goroutine (or at once when the
// request cannot be queued) and must only enqueue.
func (c *Client) HandoffOffer(offer HandoffOffer, done func(domain.HandoffReply)) {
	if len(offer.Targets) == 0 || len(offer.Targets) > maxHandoffTargets || !domain.ValidHandoffSlot(offer.Slot) {
		done(domain.HandoffReply{Status: domain.HandoffRejected})
		return
	}
	body := newWriter().str("account_id", offer.AccountID).raw("targets", stringList(offer.Targets)).str("slot", offer.Slot).
		str("caller_name", boundedText(offer.CallerName, 128)).str("caller_number", boundedText(offer.CallerNumber, 64)).bytes()
	c.enqueueHandoff(handoffJob{path: pathHandoffOffer, body: body, done: done, read: func(o *object) domain.HandoffReply {
		id := o.str("handoff_id")
		_ = o.u64("expires_in")
		o.denyUnknown()
		if o.err() != nil || !opaque(id, "hof_") {
			return domain.HandoffReply{Status: domain.HandoffUnreachable}
		}
		return domain.HandoffReply{Status: domain.HandoffOK, HandoffID: id}
	}})
}

// HandoffAct posts claim, complete, release, decline or cancel for handoffID. A won claim answers HandoffOK with the slot;
// the others answer HandoffOK with the state the gateway reports. Same delivery rules as HandoffOffer.
func (c *Client) HandoffAct(action domain.HandoffAction, handoffID string, done func(domain.HandoffReply)) {
	if action < domain.HandoffClaim || action > domain.HandoffCancel || !opaque(handoffID, "hof_") {
		done(domain.HandoffReply{Status: domain.HandoffRejected})
		return
	}
	body := newWriter().str("handoff_id", handoffID).bytes()
	c.enqueueHandoff(handoffJob{path: pathHandoffBase + action.String(), body: body, done: done, read: func(o *object) domain.HandoffReply {
		r := domain.HandoffReply{Status: domain.HandoffOK, HandoffID: handoffID}
		if action == domain.HandoffClaim {
			r.Slot = o.str("slot")
			if !domain.ValidHandoffSlot(r.Slot) {
				o.fail()
			}
		} else if s, ok := domain.HandoffStateFromWire(o.str("state")); ok {
			r.State = domain.Some(s)
		} else {
			o.fail()
		}
		o.denyUnknown()
		if o.err() != nil {
			return domain.HandoffReply{Status: domain.HandoffUnreachable, HandoffID: handoffID}
		}
		return r
	}})
}

func (c *Client) enqueueHandoff(j handoffJob) {
	if c.stopping.Load() {
		j.done(domain.HandoffReply{Status: domain.HandoffUnreachable})
		return
	}
	select {
	case c.ho.jobs <- j:
	default:
		j.done(domain.HandoffReply{Status: domain.HandoffUnreachable})
	}
}

// runHandoffActions is the goroutine "dringg-handoff-actions": offers, claims, completes, releases, declines and cancels,
// one at a time, never behind a list or peers request or a backoff (their answers have deadlines).
func (c *Client) runHandoffActions(h *httpClient) {
	for {
		select {
		case <-c.ho.ctx.Done():
			for {
				select {
				case j := <-c.ho.jobs:
					j.done(domain.HandoffReply{Status: domain.HandoffUnreachable})
				default:
					return
				}
			}
		case j := <-c.ho.jobs:
			c.hoMu.Lock()
			now := c.d.clock.Now()
			c.limiterLocked(now)
			c.ho.sent = append(c.ho.sent, now) // counted, never held: the budget never refuses or delays an action
			c.hoMu.Unlock()
			r := c.handoffRequest(h, j)
			r.Started = domain.Timestamp(now.UnixMilli())
			j.done(r)
		}
	}
}

// runHandoffBackground is the goroutine "dringg-handoff-background": the listing and the peers, when due (observeHandoffs,
// HandoffFetchPeers, HandoffRefresh), one at a time.
func (c *Client) runHandoffBackground(h *httpClient) {
	for {
		select {
		case <-c.ho.ctx.Done():
			c.hoMu.Lock()
			pending := c.ho.peerDone
			c.ho.peerDone, c.ho.peerReq = nil, nil
			c.hoMu.Unlock()
			for _, list := range pending {
				for _, f := range list {
					f(false)
				}
			}
			return
		case <-c.ho.kick:
			for c.backgroundOnce(h) {
			}
		}
	}
}

// handoffBearer is the installation bearer the worker cached, if enrolment succeeded.
func (c *Client) handoffBearer() (domain.Secret, bool) {
	c.heartbeat.mu.Lock()
	defer c.heartbeat.mu.Unlock()
	id, ok := c.heartbeat.c.identity.Get()
	return id.bearer, ok
}

// post sends one handoff request: (status, body) on any HTTP answer, ok false on a transport error or without a bearer.
func (c *Client) handoffPost(h *httpClient, path string, body []byte) (reply, bool) {
	bearer, ok := c.handoffBearer()
	if !ok || c.stopping.Load() {
		return reply{}, false
	}
	r, err := h.exchangeCtx(c.ho.ctx, path, []header{{"Accept", "application/json"}}, domain.Some(bearer), body, HandoffRequestTimeout, func(int) bool { return true })
	return r, err == nil
}

func (c *Client) handoffRequest(h *httpClient, j handoffJob) domain.HandoffReply {
	r, ok := c.handoffPost(h, j.path, j.body)
	switch {
	case !ok:
		return domain.HandoffReply{Status: domain.HandoffUnreachable}
	case r.status == 429:
		return domain.HandoffReply{Status: domain.HandoffUnreachable, RetryAfter: retryAfter(r).Milliseconds()}
	case r.status == 409:
		return domain.HandoffReply{Status: domain.HandoffConflict}
	case r.status == 400 || r.status == 403 || r.status == 404:
		return domain.HandoffReply{Status: domain.HandoffRejected}
	case !isSuccess(r.status):
		return domain.HandoffReply{Status: domain.HandoffUnreachable}
	}
	o, err := parseObject(r.body, false)
	if err != nil {
		return domain.HandoffReply{Status: domain.HandoffUnreachable}
	}
	return j.read(o)
}

// backgroundOnce sends the one background request that is due (peers the panel waits for first, else the listing) and
// applies its outcome; false when nothing was due.
func (c *Client) backgroundOnce(h *httpClient) bool {
	c.hoMu.Lock()
	if !c.backgroundDueLocked() {
		c.hoMu.Unlock()
		return false
	}
	now := c.d.clock.Now()
	c.ho.busy = true
	c.ho.sent = append(c.ho.sent, now)
	account, peers := "", len(c.ho.peerReq) > 0
	if peers {
		account = c.ho.peerReq[0]
	} else {
		c.ho.again = false
	}
	rev := c.ho.seen
	c.hoMu.Unlock()

	var r reply
	var sent bool
	if peers {
		r, sent = c.handoffPost(h, pathHandoffPeers, newWriter().str("account_id", account).bytes())
	} else {
		r, sent = c.handoffPost(h, pathHandoffList, []byte("{}"))
	}
	var list []domain.HandoffRecord
	var devices []Device
	dropped := 0
	var err error = ErrFailure
	if sent && isSuccess(r.status) {
		if peers {
			devices, dropped, err = decodeHandoffPeersCounted(r.body)
		} else {
			list, dropped, err = decodeHandoffListCounted(r.body)
		}
	}
	now = c.d.clock.Now()
	c.hoMu.Lock()
	c.ho.busy = false
	var done []func(bool)
	if peers {
		c.ho.peerReq = slices.DeleteFunc(c.ho.peerReq, func(a string) bool { return a == account })
		done = c.ho.peerDone[account]
		delete(c.ho.peerDone, account)
	}
	switch {
	case err == nil:
		c.ho.failures, c.ho.retryAt = 0, time.Time{}
		if peers {
			if c.ho.peers == nil {
				c.ho.peers = map[string]HandoffPeerSet{}
			}
			c.ho.peers[account] = HandoffPeerSet{Devices: devices, At: now}
		} else {
			c.ho.listed = rev
		}
	case sent && r.status == 404 && !peers:
		// a gateway without the handoff routes (the old one answers 404 not_found): nothing for a while
		c.ho.pausedUntil = now.Add(HandoffUnsupportedPause)
	default:
		c.ho.failures++
		wait := min(HandoffBackoffMin<<min(c.ho.failures-1, 6), HandoffBackoffMax)
		if sent && r.status == 429 {
			wait = max(wait, retryAfter(r))
		}
		c.ho.retryAt = now.Add(wait)
		if !peers {
			c.ho.again = true // the listing is still owed
		}
	}
	c.hoMu.Unlock()
	for _, f := range done {
		f(err == nil)
	}
	if err == nil && !peers && c.handoffs != nil && !c.stopping.Load() {
		c.handoffs(HandoffObservation{Revision: rev.UnwrapOr(0), Handoffs: list, Dropped: dropped})
	}
	return true
}

// retryAfter is a 429's Retry-After in seconds (0 when absent or not a number; at most an hour).
func retryAfter(r reply) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(r.retryAfter))
	if err != nil || n <= 0 {
		return 0
	}
	return time.Duration(min(n, 3600)) * time.Second
}

// ---- strict decoding ----

// decodeHandoffPeers is decodeHandoffPeersCounted without the count.
func decodeHandoffPeers(body []byte) ([]Device, error) {
	out, _, err := decodeHandoffPeersCounted(body)
	return out, err
}

// decodeHandoffPeersCounted reads {"devices":[{installation_id,name,kind,online}]}. The envelope is strict (an unknown or
// duplicate key, a missing or non-array "devices", more than 7 entries, trailing data reject it); a device that fails the
// strict checks (or repeats an id) is dropped alone and counted, as a listing's record is.
func decodeHandoffPeersCounted(body []byte) ([]Device, int, error) {
	o, err := parseObject(body, false)
	if err != nil {
		return nil, 0, err
	}
	items := o.array("devices")
	o.denyUnknown()
	if o.err() != nil || len(items) > maxHandoffTargets {
		return nil, 0, errJSON
	}
	out := []Device{}
	dropped := 0
	for _, raw := range items {
		do, err := parseObject(raw, false)
		if err != nil {
			dropped++
			continue
		}
		d := Device{InstallationID: do.str("installation_id"), Name: do.str("name"), Kind: do.str("kind"), Online: do.boolean("online")}
		do.denyUnknown()
		if do.err() != nil || !validDevice(d.InstallationID, d.Name, d.Kind) ||
			slices.ContainsFunc(out, func(x Device) bool { return x.InstallationID == d.InstallationID }) {
			dropped++
			continue
		}
		out = append(out, d)
	}
	return out, dropped, nil
}

// decodeHandoffList is decodeHandoffListCounted without the count.
func decodeHandoffList(body []byte) ([]domain.HandoffRecord, error) {
	out, _, err := decodeHandoffListCounted(body)
	return out, err
}

// decodeHandoffListCounted reads {"handoffs":[...]}. The envelope is strict: an unknown or duplicate key, a missing or
// non-array "handoffs", more than maxListedHandoffs entries or trailing data reject the listing. A RECORD that fails the
// strict checks (unknown field, missing field, wrong type, invalid value, repeated id) is dropped alone and counted: one bad
// record (from another client) must not hide this device's other handoffs.
func decodeHandoffListCounted(body []byte) ([]domain.HandoffRecord, int, error) {
	o, err := parseObject(body, false)
	if err != nil {
		return nil, 0, err
	}
	items := o.array("handoffs")
	o.denyUnknown()
	if o.err() != nil || len(items) > maxListedHandoffs {
		return nil, 0, errJSON
	}
	out := make([]domain.HandoffRecord, 0, len(items))
	dropped := 0
	for _, raw := range items {
		rec, err := decodeHandoff(raw)
		if err != nil || slices.ContainsFunc(out, func(r domain.HandoffRecord) bool { return r.ID == rec.ID }) {
			dropped++
			continue
		}
		out = append(out, rec)
	}
	return out, dropped, nil
}

func decodeHandoffDevice(o *object) domain.HandoffDevice {
	d := domain.HandoffDevice{InstallationID: o.str("installation_id"), Name: o.str("name"), Kind: o.str("kind")}
	o.denyUnknown()
	if o.err() == nil && !validDevice(d.InstallationID, d.Name, d.Kind) {
		o.fail()
	}
	return d
}

func decodeHandoff(raw json.RawMessage) (domain.HandoffRecord, error) {
	o, err := parseObject(raw, false)
	if err != nil {
		return domain.HandoffRecord{}, err
	}
	r := domain.HandoffRecord{ID: o.str("handoff_id"), AccountID: o.str("account_id"),
		CallerName: o.str("caller_name"), CallerNumber: o.str("caller_number"), ExpiresIn: o.u64("expires_in")}
	switch o.str("role") {
	case "source":
		r.Role = domain.HandoffSourceRole
	case "target":
		r.Role = domain.HandoffTargetRole
	default:
		o.fail()
	}
	state, ok := domain.HandoffStateFromWire(o.str("state"))
	if !ok {
		o.fail()
	}
	r.State = state
	if from, ok := o.optObject("from", false); ok {
		r.From = decodeHandoffDevice(from)
		if from.err() != nil {
			o.fail()
		}
	} else {
		o.fail() // required, never null
	}
	if by, ok := o.optObject("claimed_by", false); ok {
		r.ClaimedBy = domain.Some(decodeHandoffDevice(by))
		if by.err() != nil {
			o.fail()
		}
	} else if _, present := o.fields["claimed_by"]; !present {
		o.fail() // required (null allowed)
	}
	o.denyUnknown()
	if o.err() != nil || !opaque(r.ID, "hof_") || !opaque(r.AccountID, "acc_") || r.ExpiresIn > 3600 ||
		!boundedPlain(r.CallerName, 128) || !boundedPlain(r.CallerNumber, 64) {
		return domain.HandoffRecord{}, errJSON
	}
	return r, nil
}

// boundedPlain: at most max characters, no control character (the gateway's rule).
func boundedPlain(s string, max int) bool {
	return utf8.RuneCountInString(s) <= max && !strings.ContainsFunc(s, unicode.IsControl)
}

// boundedText is the gateway's rule for caller texts: it drops the characters of the categories Cc, Cf, Zl and Zp and
// cuts to max characters, so an offer never fails on the caller's text (a refusal would come after the call is parked).
func boundedText(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return r
	}, s)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

// HandoffRefresh asks for the handoff listing again now (a lost reply, a refused claim), within the backoff and the limiter.
// Never blocks.
func (c *Client) HandoffRefresh() {
	c.hoMu.Lock()
	c.ho.again = true
	due := c.backgroundDueLocked()
	c.hoMu.Unlock()
	if due {
		c.kickHandoffs()
	}
}
