package realtime

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
)

// The handoff side of the client against the loopback service double: strict parsing, the listing fetched when the
// sync revision moves (and only then), the raw device list and the status mapping of the requests.

func handoffJSON(fields map[string]string) string {
	base := map[string]string{
		"handoff_id": `"hof_` + hex32('5') + `"`, "account_id": `"` + accID('3') + `"`, "role": `"target"`, "state": `"offered"`,
		"from":        `{"installation_id":"` + insID('2') + `","name":"Phone","kind":"mobile"}`,
		"caller_name": `"Alice Martin"`, "caller_number": `"0612345678"`, "claimed_by": `null`, "expires_in": `30`,
	}
	for k, v := range fields {
		if v == "" {
			delete(base, k)
		} else {
			base[k] = v
		}
	}
	var parts []string
	for _, k := range []string{"handoff_id", "account_id", "role", "state", "from", "caller_name", "caller_number", "claimed_by", "expires_in", "extra"} {
		if v, ok := base[k]; ok {
			parts = append(parts, `"`+k+`":`+v)
		}
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func TestDecodeHandoffListIsStrict(t *testing.T) {
	good := `{"handoffs":[` + handoffJSON(nil) + `]}`
	list, err := decodeHandoffList([]byte(good))
	if err != nil || len(list) != 1 {
		t.Fatalf("valid listing: %v %v", list, err)
	}
	h := list[0]
	if h.Role != domain.HandoffTargetRole || h.State != domain.HandoffOffered || h.From.Name != "Phone" || h.CallerName != "Alice Martin" ||
		h.CallerNumber != "0612345678" || h.ClaimedBy.IsSome() || h.ExpiresIn != 30 {
		t.Fatalf("decoded: %+v", h)
	}
	claimed, err := decodeHandoffList([]byte(`{"handoffs":[` + handoffJSON(map[string]string{"state": `"claimed"`,
		"claimed_by": `{"installation_id":"` + insID('4') + `","name":"Old PC","kind":"desktop"}`}) + `]}`))
	if err != nil || claimed[0].ClaimedBy.Unwrap().InstallationID != insID('4') {
		t.Fatalf("claimed: %v", err)
	}
	if l, err := decodeHandoffList([]byte(`{"handoffs":[]}`)); err != nil || len(l) != 0 {
		t.Fatalf("empty listing: %v", err)
	}
	bad := map[string]string{
		"unknown top-level field":  `{"handoffs":[],"x":1}`,
		"unknown handoff field":    `{"handoffs":[` + handoffJSON(map[string]string{"extra": `1`}) + `]}`,
		"unknown device field":     `{"handoffs":[` + handoffJSON(map[string]string{"from": `{"installation_id":"` + insID('2') + `","name":"P","kind":"mobile","x":1}`}) + `]}`,
		"missing claimed_by":       `{"handoffs":[` + handoffJSON(map[string]string{"claimed_by": ""}) + `]}`,
		"missing caller":           `{"handoffs":[` + handoffJSON(map[string]string{"caller_number": ""}) + `]}`,
		"null from":                `{"handoffs":[` + handoffJSON(map[string]string{"from": `null`}) + `]}`,
		"unknown state":            `{"handoffs":[` + handoffJSON(map[string]string{"state": `"parked"`}) + `]}`,
		"unknown role":             `{"handoffs":[` + handoffJSON(map[string]string{"role": `"both"`}) + `]}`,
		"bad handoff id":           `{"handoffs":[` + handoffJSON(map[string]string{"handoff_id": `"hof_x"`}) + `]}`,
		"bad account id":           `{"handoffs":[` + handoffJSON(map[string]string{"account_id": `"acc_1"`}) + `]}`,
		"bad device kind":          `{"handoffs":[` + handoffJSON(map[string]string{"from": `{"installation_id":"` + insID('2') + `","name":"P","kind":"tablet"}`}) + `]}`,
		"control in name":          `{"handoffs":[` + handoffJSON(map[string]string{"caller_name": `"a\u0007b"`}) + `]}`,
		"name too long":            `{"handoffs":[` + handoffJSON(map[string]string{"caller_name": `"` + strings.Repeat("é", 129) + `"`}) + `]}`,
		"number too long":          `{"handoffs":[` + handoffJSON(map[string]string{"caller_number": `"` + strings.Repeat("1", 65) + `"`}) + `]}`,
		"string expires_in":        `{"handoffs":[` + handoffJSON(map[string]string{"expires_in": `"30"`}) + `]}`,
		"negative expires_in":      `{"handoffs":[` + handoffJSON(map[string]string{"expires_in": `-1`}) + `]}`,
		"duplicate key":            `{"handoffs":[],"handoffs":[]}`,
		"duplicate handoff":        `{"handoffs":[` + handoffJSON(nil) + `,` + handoffJSON(nil) + `]}`,
		"not an array":             `{"handoffs":{}}`,
		"null list":                `{"handoffs":null}`,
		"trailing data":            good + `x`,
		"slot leaked into listing": `{"handoffs":[` + handoffJSON(map[string]string{"extra": `"705"`}) + `]}`,
	}
	envelope := map[string]bool{"unknown top-level field": true, "duplicate key": true, "not an array": true, "null list": true, "trailing data": true}
	for what, body := range bad {
		recs, dropped, err := decodeHandoffListCounted([]byte(body))
		switch {
		case envelope[what] && err == nil:
			t.Errorf("%s: a structurally invalid listing was accepted", what)
		case !envelope[what] && (err != nil || dropped != 1 || (what != "duplicate handoff" && len(recs) != 0) || (what == "duplicate handoff" && len(recs) != 1)):
			// a bad record is dropped alone (the first of two with the same id is kept), the listing stays
			t.Errorf("%s: records %d dropped %d err %v", what, len(recs), dropped, err)
		}
	}
	// one bad record among good ones: the good ones are kept
	mixed := `{"handoffs":[` + handoffJSON(map[string]string{"handoff_id": `"hof_` + hex32('7') + `"`}) + `,` + handoffJSON(map[string]string{"state": `"parked"`}) + `]}`
	if recs, dropped, err := decodeHandoffListCounted([]byte(mixed)); err != nil || len(recs) != 1 || dropped != 1 {
		t.Fatalf("mixed: %d %d %v", len(recs), dropped, err)
	}
}

// The offer's caller texts follow the gateway's rule (no Cc, Cf, Zl, Zp; at most 128 / 64 characters): an offer never fails on
// the caller's display name.
func TestHandoffOfferSanitisesTheCallerText(t *testing.T) {
	if got := boundedText("Al\u0085i\u200Dce\nM\u2029", 128); got != "AliceM" {
		t.Fatalf("got %q", got)
	}
	if got := boundedText(strings.Repeat("é", 200), 128); len([]rune(got)) != 128 {
		t.Fatalf("cut: %d", len([]rune(got)))
	}
}

// HandoffRefresh fetches the listing now, without a revision change.
func TestHandoffRefreshFetchesNow(t *testing.T) {
	h, c := newHandoffEnv(t)
	c.HandoffRefresh()
	waitFor(t, "a refreshed listing", func() bool { return h.lists.Load() == 2 && h.observations() == 2 })
}

// handoffEnv is an enrolled client whose sync revision, handoff revision and handoff support the test controls.
type handoffEnv struct {
	*env
	rev     atomic.Uint64
	hrev    atomic.Uint64
	support atomic.Bool
	lists   atomic.Int32
	mu      sync.Mutex
	got     []HandoffObservation
	list    string
	peers   atomic.Int32
}

func newHandoffEnvWith(t *testing.T, supported bool) (*handoffEnv, *Client) {
	t.Helper()
	h := &handoffEnv{env: newEnv(t), list: `{"handoffs":[` + handoffJSON(nil) + `]}`}
	h.serveHappy()
	h.rev.Store(7)
	h.hrev.Store(3)
	h.support.Store(supported)
	h.svc.on(pathSync, func(w http.ResponseWriter, r recorded) {
		o := Observation{Revision: h.rev.Load(), LeaseSeconds: 3, Devices: []Device{
			{InstallationID: insID('1'), Name: "Test Mac", Kind: "desktop", Online: true}}}
		if r.header.Get("X-Dringg-Realtime-Handoff") != "1" {
			t.Errorf("sync without the handoff header")
		}
		if h.support.Load() {
			o.HandoffRevision = domain.Some(h.hrev.Load())
		}
		writeJSON(w, string(observationJSON(o)))
	})
	h.svc.on(pathHandoffList, func(w http.ResponseWriter, r recorded) {
		h.lists.Add(1)
		if r.body != `{}` || r.header.Get("Authorization") == "" {
			t.Errorf("list request: %q", r.body)
		}
		h.mu.Lock()
		body := h.list
		h.mu.Unlock()
		writeJSON(w, body)
	})
	h.svc.on(pathHandoffPeers, func(w http.ResponseWriter, r recorded) {
		h.peers.Add(1)
		switch r.body {
		case `{"account_id":"` + accID('3') + `"}`:
			writeJSON(w, `{"devices":[{"installation_id":"`+insID('2')+`","name":"Phone","kind":"mobile","online":true}]}`)
		default:
			writeJSON(w, `{"devices":[]}`)
		}
	})
	h.addAccount(1, "alice", "pw1")
	h.addAccount(2, "bob", "pw2")
	cfg := h.config()
	cfg.Handoffs = func(o HandoffObservation) {
		h.mu.Lock()
		h.got = append(h.got, o)
		h.mu.Unlock()
	}
	c := start(cfg, h.d)
	t.Cleanup(func() { h.halt(c) })
	if supported {
		waitFor(t, "first listing", func() bool { return h.lists.Load() == 1 && h.observations() == 1 })
	} else {
		waitFor(t, "first sync", func() bool { return len(h.svc.mainSyncs()) >= 1 })
	}
	return h, c
}

func newHandoffEnv(t *testing.T) (*handoffEnv, *Client) { return newHandoffEnvWith(t, true) }

func (h *handoffEnv) observations() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.got)
}

// passes runs n more worker passes (and the renewals that come due).
func (h *handoffEnv) passes(t *testing.T, n int) {
	t.Helper()
	for range n {
		before := len(h.svc.mainSyncs())
		h.parked(t)
		h.clock.Advance(50 * time.Millisecond)
		waitFor(t, "a pass", func() bool { return len(h.svc.mainSyncs()) > before })
	}
}

// idle waits until the background lane has nothing running or queued.
func (h *handoffEnv) idle(t *testing.T, c *Client) {
	t.Helper()
	waitFor(t, "handoff lane idle", func() bool {
		c.hoMu.Lock()
		defer c.hoMu.Unlock()
		return !c.ho.busy && len(c.ho.kick) == 0
	})
}

func (h *handoffEnv) handoffRequests() int {
	n := 0
	for _, r := range h.svc.all() {
		if strings.HasPrefix(r.path, "/v1/handoff/") {
			n++
		}
	}
	return n
}

// Rule 2: the listing follows the handoff revision only, never the global revision; no peers in the background.
func TestHandoffListFollowsTheHandoffRevisionOnly(t *testing.T) {
	h, c := newHandoffEnv(t)
	h.mu.Lock()
	first := h.got[0]
	h.mu.Unlock()
	if len(first.Handoffs) != 1 || first.Handoffs[0].CallerName != "Alice Martin" {
		t.Fatalf("first observation: %+v", first)
	}
	for range 8 {
		h.rev.Add(1) // a busy shared gateway: the global revision moves on every sync
		h.passes(t, 1)
	}
	h.idle(t, c)
	if n, p := h.lists.Load(), h.peers.Load(); n != 1 || p != 0 {
		t.Fatalf("listing %d, peers %d: the global revision must not fetch, peers only on demand", n, p)
	}
	h.hrev.Add(1)
	h.passes(t, 1)
	waitFor(t, "listing for the new handoff revision", func() bool { return h.lists.Load() == 2 && h.observations() == 2 })
	h.passes(t, 3)
	h.idle(t, c)
	if n := h.lists.Load(); n != 2 {
		t.Fatalf("fetched %d times", n)
	}
	// an invalid listing is never delivered
	h.svc.reply(pathHandoffList, 200, `{"handoffs":[],"x":1}`)
	h.hrev.Add(1)
	h.passes(t, 2)
	h.idle(t, c)
	if h.observations() != 2 {
		t.Fatal("an invalid listing was delivered")
	}
}

// Rule 1: a gateway whose sync has no handoff_revision gets no /v1/handoff/* request at all; support is seen on a later
// sync for free.
func TestNoHandoffRequestWithoutGatewaySupport(t *testing.T) {
	h, c := newHandoffEnvWith(t, false)
	for range 6 {
		h.rev.Add(1)
		h.passes(t, 1)
	}
	asked := make(chan bool, 1)
	c.HandoffFetchPeers(accID('3'), func(ok bool) { asked <- ok })
	if ok := <-asked; ok {
		t.Fatal("peers without support")
	}
	h.idle(t, c)
	if n := h.handoffRequests(); n != 0 || c.HandoffSupported() {
		t.Fatalf("%d handoff requests to a gateway without handoff", n)
	}
	h.support.Store(true)
	h.passes(t, 1)
	waitFor(t, "the first listing once supported", func() bool { return h.lists.Load() == 1 })
	if !c.HandoffSupported() {
		t.Fatal("support not seen")
	}
}

// Rule 3: peers are fetched only when asked (the Move panel), for that account only.
func TestHandoffPeersOnDemand(t *testing.T) {
	h, c := newHandoffEnv(t)
	h.passes(t, 3)
	if h.peers.Load() != 0 {
		t.Fatal("peers fetched in the background")
	}
	done := make(chan bool, 1)
	c.HandoffFetchPeers(accID('3'), func(ok bool) { done <- ok })
	if !<-done {
		t.Fatal("peers failed")
	}
	p := c.HandoffPeers()
	if len(p) != 1 || len(p[accID('3')].Devices) != 1 || p[accID('3')].Devices[0].InstallationID != insID('2') || p[accID('3')].At.IsZero() {
		t.Fatalf("peers: %+v", p)
	}
	if h.peers.Load() != 1 {
		t.Fatalf("%d peers requests", h.peers.Load())
	}
}

// Rule 4: backoff 2, 4, 8 ... s whatever the revisions do; Retry-After honoured; a 404 on the listing pauses every handoff
// request for 15 minutes even with handoff_revision present.
func TestHandoffBackoffRetryAfterAndPause(t *testing.T) {
	h, c := newHandoffEnv(t)
	h.svc.reply(pathHandoffList, 500, `{}`)
	h.hrev.Add(1)
	h.passes(t, 1)
	waitFor(t, "failed listing", func() bool { return len(h.svc.to(pathHandoffList)) == 2 })
	for range 4 {
		h.hrev.Add(1) // revisions do not shorten the backoff
		h.passes(t, 1)
	}
	h.idle(t, c)
	if n := len(h.svc.to(pathHandoffList)); n != 2 {
		t.Fatalf("retried within the backoff: %d", n)
	}
	h.clock.Advance(HandoffBackoffMin)
	h.passes(t, 1)
	waitFor(t, "retry after 2 s", func() bool { return len(h.svc.to(pathHandoffList)) == 3 })
	h.idle(t, c)
	h.clock.Advance(3 * time.Second) // the second backoff is 4 s
	h.passes(t, 1)
	h.idle(t, c)
	if n := len(h.svc.to(pathHandoffList)); n != 3 {
		t.Fatalf("the backoff did not double: %d", n)
	}
	// 429 with Retry-After: 30
	h.svc.on(pathHandoffList, func(w http.ResponseWriter, _ recorded) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(429)
	})
	h.clock.Advance(2 * time.Second)
	h.passes(t, 1)
	waitFor(t, "the 429", func() bool { return len(h.svc.to(pathHandoffList)) == 4 })
	h.idle(t, c)
	h.clock.Advance(20 * time.Second)
	h.passes(t, 1)
	h.idle(t, c)
	if n := len(h.svc.to(pathHandoffList)); n != 4 {
		t.Fatalf("Retry-After ignored: %d", n)
	}
	// 404: paused for 15 minutes, peers included
	h.svc.reply(pathHandoffList, 404, `{"error":"not_found"}`)
	h.clock.Advance(15 * time.Second)
	h.passes(t, 1)
	waitFor(t, "the 404", func() bool { return len(h.svc.to(pathHandoffList)) == 5 })
	h.idle(t, c)
	before := h.handoffRequests()
	c.HandoffFetchPeers(accID('3'), nil)
	for range 3 {
		h.hrev.Add(1)
		h.clock.Advance(time.Minute)
		h.passes(t, 1)
	}
	h.idle(t, c)
	if n := h.handoffRequests(); n != before || c.HandoffSupported() {
		t.Fatalf("requests during the pause: %d", n-before)
	}
	h.svc.on(pathHandoffList, func(w http.ResponseWriter, _ recorded) { writeJSON(w, `{"handoffs":[]}`) })
	h.clock.Advance(HandoffUnsupportedPause)
	h.passes(t, 1)
	waitFor(t, "resumed after the pause", func() bool { return len(h.svc.to(pathHandoffList)) == 6 })
}

// Rule 5: an action never waits behind a background request.
func TestHandoffActionsNeverWaitBehindTheBackground(t *testing.T) {
	h, c := newHandoffEnv(t)
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	h.svc.on(pathHandoffPeers, func(w http.ResponseWriter, _ recorded) {
		entered <- struct{}{}
		select {
		case <-release:
		case <-time.After(3 * time.Second):
		}
		writeJSON(w, `{"devices":[]}`)
	})
	defer close(release)
	c.HandoffFetchPeers(accID('3'), nil)
	<-entered
	hid := "hof_" + hex32('5')
	h.svc.reply(pathHandoffBase+"claim", 200, `{"slot":"705"}`)
	got := make(chan domain.HandoffReply, 1)
	start := time.Now()
	c.HandoffAct(domain.HandoffClaim, hid, func(r domain.HandoffReply) { got <- r })
	select {
	case r := <-got:
		if r.Status != domain.HandoffOK || time.Since(start) > time.Second {
			t.Fatalf("claim: %v after %s", r, time.Since(start))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the claim waited behind the peers request")
	}
}

func TestDecodeHandoffPeersIsStrict(t *testing.T) {
	dev := func(extra string) string {
		return `{"installation_id":"` + insID('2') + `","name":"Phone","kind":"mobile","online":true` + extra + `}`
	}
	if d, err := decodeHandoffPeers([]byte(`{"devices":[` + dev("") + `]}`)); err != nil || len(d) != 1 || !d[0].Online {
		t.Fatalf("valid: %v %v", d, err)
	}
	for what, body := range map[string]string{
		"unknown field":    `{"devices":[` + dev(`,"x":1`) + `]}`,
		"unknown top":      `{"devices":[],"x":1}`,
		"missing online":   `{"devices":[{"installation_id":"` + insID('2') + `","name":"Phone","kind":"mobile"}]}`,
		"string online":    `{"devices":[` + strings.Replace(dev(""), "true", `"true"`, 1) + `]}`,
		"bad id":           `{"devices":[` + strings.Replace(dev(""), insID('2'), "ins_1", 1) + `]}`,
		"bad kind":         `{"devices":[` + strings.Replace(dev(""), "mobile", "watch", 1) + `]}`,
		"duplicate device": `{"devices":[` + dev("") + `,` + dev("") + `]}`,
		"duplicate key":    `{"devices":[],"devices":[]}`,
		"null":             `{"devices":null}`,
		"more than 7":      `{"devices":[` + strings.Repeat(dev("")+",", 7) + dev("") + `]}`,
	} {
		envelope := what == "unknown top" || what == "duplicate key" || what == "null" || what == "more than 7"
		d, dropped, err := decodeHandoffPeersCounted([]byte(body))
		switch {
		case envelope && err == nil:
			t.Errorf("%s: a malformed envelope was accepted", what)
		case !envelope && (err != nil || dropped != 1 || (what == "duplicate device") != (len(d) == 1)):
			// a bad device is dropped alone (the first of two with the same id is kept)
			t.Errorf("%s: devices %d dropped %d err %v", what, len(d), dropped, err)
		}
	}
	// one bad device among good ones: the good one is kept
	other := strings.Replace(dev(""), insID('2'), insID('3'), 1)
	if d, dropped, err := decodeHandoffPeersCounted([]byte(`{"devices":[` + other + `,` + dev(`,"x":1`) + `]}`)); err != nil || len(d) != 1 || dropped != 1 {
		t.Fatalf("mixed: %v %d %v", d, dropped, err)
	}
}

func TestARevisionSeenByTheRenewalAsksForAListing(t *testing.T) {
	// The renewal publishes a projected view; the handoff side still sees its handoff revision.
	st, cache := heartbeatFixture()
	c := isolatedClient(View{}, NewFakeClock(time.Time{}))
	c.heartbeat.c = *cache
	c.renewUrgent.Store(true)
	own := cache.identity.Unwrap().installationID
	send := func(identity, []string, []string, []string) (Observation, error) {
		return Observation{Revision: 41, LeaseSeconds: 3, Accounts: []Account{}, HandoffRevision: domain.Some(uint64(5)), Devices: []Device{
			{InstallationID: own, Name: "Test Mac", Kind: "desktop", Online: true},
			{InstallationID: insID('9'), Name: "Phone", Kind: "mobile", Online: true}}}, nil
	}
	if quit := c.renewOnce(func() *state.AppState { return st }, send); quit {
		t.Fatal("quit")
	}
	if o, ok := c.View().Observation.Get(); !ok || len(o.Devices) != 1 {
		t.Fatalf("the published view is projected: %+v", c.View())
	}
	select {
	case <-c.ho.kick:
	default:
		t.Fatal("a new revision seen by the renewal must ask for a listing")
	}
}

func TestHandoffRequests(t *testing.T) {
	h, c := newHandoffEnv(t)
	call := func(f func(done func(domain.HandoffReply))) domain.HandoffReply {
		ch := make(chan domain.HandoffReply, 1)
		f(func(r domain.HandoffReply) { ch <- r })
		select {
		case r := <-ch:
			return r
		case <-time.After(5 * time.Second):
			t.Fatal("no reply")
		}
		return domain.HandoffReply{}
	}
	hid := "hof_" + hex32('5')
	h.svc.reply(pathHandoffOffer, 201, `{"handoff_id":"`+hid+`","expires_in":30}`)
	r := call(func(d func(domain.HandoffReply)) {
		c.HandoffOffer(HandoffOffer{AccountID: accID('3'), Targets: []string{insID('2')}, Slot: "705", CallerName: "Alice\nMartin", CallerNumber: "0612345678"}, d)
	})
	if r.Status != domain.HandoffOK || r.HandoffID != hid {
		t.Fatalf("offer: %v", r)
	}
	offer := h.svc.to(pathHandoffOffer)[0]
	want := `{"account_id":"` + accID('3') + `","targets":["` + insID('2') + `"],"slot":"705","caller_name":"AliceMartin","caller_number":"0612345678"}`
	if offer.body != want || !strings.HasPrefix(offer.header.Get("Authorization"), "Bearer ") {
		t.Fatalf("offer body %s", offer.body)
	}
	h.svc.reply(pathHandoffOffer, 409, `{"error":"handoff_active"}`)
	if r := call(func(d func(domain.HandoffReply)) {
		c.HandoffOffer(HandoffOffer{AccountID: accID('3'), Targets: []string{insID('2')}, Slot: "705"}, d)
	}); r.Status != domain.HandoffConflict {
		t.Fatalf("offer 409: %v", r)
	}
	if r := call(func(d func(domain.HandoffReply)) {
		c.HandoffOffer(HandoffOffer{AccountID: accID('3'), Targets: []string{insID('2')}, Slot: "70 5"}, d)
	}); r.Status != domain.HandoffRejected {
		t.Fatalf("invalid slot not refused locally: %v", r)
	}
	cases := []struct {
		action domain.HandoffAction
		status int
		body   string
		want   domain.HandoffStatus
		slot   string
	}{
		{domain.HandoffClaim, 200, `{"slot":"705"}`, domain.HandoffOK, "705"},
		{domain.HandoffClaim, 409, `{"error":"handoff_unavailable"}`, domain.HandoffConflict, ""},
		{domain.HandoffClaim, 403, `{"error":"forbidden"}`, domain.HandoffRejected, ""},
		{domain.HandoffClaim, 404, `{"error":"not_found"}`, domain.HandoffRejected, ""},
		{domain.HandoffClaim, 500, `{}`, domain.HandoffUnreachable, ""},
		{domain.HandoffClaim, 429, `{}`, domain.HandoffUnreachable, ""},
		{domain.HandoffClaim, 200, `{"slot":"705","x":1}`, domain.HandoffUnreachable, ""},
		{domain.HandoffClaim, 200, `{"slot":"7a5"}`, domain.HandoffUnreachable, ""},
		{domain.HandoffComplete, 200, `{"state":"completed"}`, domain.HandoffOK, ""},
		{domain.HandoffRelease, 200, `{"state":"failed"}`, domain.HandoffOK, ""},
		{domain.HandoffDecline, 200, `{"state":"offered"}`, domain.HandoffOK, ""},
		{domain.HandoffCancel, 200, `{"state":"cancelled"}`, domain.HandoffOK, ""},
		{domain.HandoffCancel, 409, `{"error":"handoff_unavailable"}`, domain.HandoffConflict, ""},
		{domain.HandoffCancel, 200, `{"state":"gone"}`, domain.HandoffUnreachable, ""},
	}
	for _, k := range cases {
		path := "/v1/handoff/" + k.action.String()
		h.svc.reply(path, k.status, k.body)
		before := len(h.svc.to(path))
		r := call(func(d func(domain.HandoffReply)) { c.HandoffAct(k.action, hid, d) })
		if r.Status != k.want || r.Slot != k.slot {
			t.Errorf("%s %d %s: got %v slot %q", k.action, k.status, k.body, r.Status, r.Slot)
		}
		reqs := h.svc.to(path)
		if len(reqs) != before+1 || reqs[len(reqs)-1].body != `{"handoff_id":"`+hid+`"}` {
			t.Errorf("%s: request %v", k.action, reqs)
		}
	}
	if r := call(func(d func(domain.HandoffReply)) { c.HandoffAct(domain.HandoffClaim, "hof_nope", d) }); r.Status != domain.HandoffRejected {
		t.Fatalf("malformed id not refused locally: %v", r)
	}
	// After Stop, requests are answered at once and nothing is sent.
	c.Stop()
	before := len(h.svc.all())
	if r := call(func(d func(domain.HandoffReply)) { c.HandoffAct(domain.HandoffClaim, hid, d) }); r.Status != domain.HandoffUnreachable {
		t.Fatalf("after stop: %v", r)
	}
	for _, r := range h.svc.all()[before:] {
		if strings.HasPrefix(r.path, "/v1/handoff/") {
			t.Fatalf("sent after stop: %s", r.path)
		}
	}
}

// Finishing actions (cancel, complete, release, decline) are never refused or delayed by the budget: with the minute's budget
// used up many times over, each goes out at once; its reply carries the start of its exchange.
func TestHandoffActionsIgnoreTheBudget(t *testing.T) {
	h, c := newHandoffEnv(t)
	c.hoMu.Lock()
	for range 500 {
		c.ho.sent = append(c.ho.sent, h.clock.Now())
	}
	c.hoMu.Unlock()
	hid := "hof_" + hex32('5')
	for _, a := range []domain.HandoffAction{domain.HandoffCancel, domain.HandoffComplete, domain.HandoffRelease, domain.HandoffDecline} {
		h.svc.reply(pathHandoffBase+a.String(), 200, `{"state":"failed"}`)
		got := make(chan domain.HandoffReply, 1)
		c.HandoffAct(a, hid, func(r domain.HandoffReply) { got <- r })
		select {
		case r := <-got:
			if r.Status != domain.HandoffOK || r.Started == 0 {
				t.Fatalf("%s: %+v", a, r)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s was held by the budget", a)
		}
	}
	// a 429 on an action reports its Retry-After
	h.svc.on(pathHandoffBase+"cancel", func(w http.ResponseWriter, _ recorded) { w.Header().Set("Retry-After", "7"); w.WriteHeader(429) })
	got := make(chan domain.HandoffReply, 1)
	c.HandoffAct(domain.HandoffCancel, hid, func(r domain.HandoffReply) { got <- r })
	if r := <-got; r.Status != domain.HandoffUnreachable || r.RetryAfter != 7000 {
		t.Fatalf("429: %+v", r)
	}
}
