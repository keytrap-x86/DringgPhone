package realtime

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
)

// Rollout review of the handoff fetches (independent review of 2026-12-01), rewritten for the rules that replaced the old
// cadence: the listing follows a per-installation handoff_revision (absent: no handoff request at all), peers only on demand,
// background failures back off in time (2, 4, 8 ... 60 s, Retry-After honoured, a 404 pauses 15 minutes), and a per-process
// budget of HandoffBackgroundPerMinute background requests a minute. Handoff requests have their own gateway bucket; sync must
// never wait for them.

type rolloutEnv struct {
	*env
	rev     atomic.Uint64
	hrev    atomic.Uint64
	support atomic.Bool
	bumpAll atomic.Bool // move the global revision on every sync answer (a busy shared gateway)
	bumpH   atomic.Bool // move the handoff revision on every sync answer
	mu      sync.Mutex
}

func newRolloutEnv(t *testing.T, supported bool, handoff func(w http.ResponseWriter, r recorded)) (*rolloutEnv, *Client) {
	t.Helper()
	h := &rolloutEnv{env: newEnv(t)}
	h.serveHappy()
	h.rev.Store(7)
	h.support.Store(supported)
	h.svc.on(pathSync, func(w http.ResponseWriter, _ recorded) {
		rev := h.rev.Load()
		if h.bumpAll.Load() {
			rev = h.rev.Add(1)
		}
		o := Observation{Revision: rev, LeaseSeconds: 3, Devices: []Device{{InstallationID: insID('1'), Name: "Test Mac", Kind: "desktop", Online: true}}}
		if h.support.Load() {
			hr := h.hrev.Load()
			if h.bumpH.Load() {
				hr = h.hrev.Add(1)
			}
			o.HandoffRevision = domain.Some(hr)
		}
		writeJSON(w, string(observationJSON(o)))
	})
	h.svc.on(pathHandoffList, handoff)
	h.svc.on(pathHandoffPeers, handoff)
	h.addAccount(1, "alice", "pw1")
	h.addAccount(2, "bob", "pw2")
	c := start(h.config(), h.d)
	t.Cleanup(func() { h.halt(c) })
	waitFor(t, "enrolled and syncing", func() bool { return len(h.svc.mainSyncs()) >= 1 })
	h.idle(t, c)
	return h, c
}

func (h *rolloutEnv) idle(t *testing.T, c *Client) {
	t.Helper()
	waitFor(t, "handoff lane idle", func() bool {
		c.hoMu.Lock()
		defer c.hoMu.Unlock()
		return !c.ho.busy && len(c.ho.kick) == 0
	})
}

// step advances the fake clock by d and waits for the worker pass it fires and the handoff work it caused.
func (h *rolloutEnv) step(t *testing.T, c *Client, d time.Duration) {
	t.Helper()
	before := len(h.svc.mainSyncs())
	h.parked(t)
	h.clock.Advance(d)
	waitFor(t, "a sync pass", func() bool { return len(h.svc.mainSyncs()) > before })
	h.idle(t, c)
}

func (h *rolloutEnv) handoffRequests() int {
	n := 0
	for _, r := range h.svc.all() {
		if strings.HasPrefix(r.path, "/v1/handoff/") {
			n++
		}
	}
	return n
}

func (h *rolloutEnv) syncErrors() int {
	h.env.mu.Lock()
	defer h.env.mu.Unlock()
	n := 0
	for _, v := range h.views {
		if v.Error.IsSome() {
			n++
		}
	}
	return n
}

// The deployed gateway (no handoff_revision): zero handoff requests, however busy the global revision is.
func TestOldGatewayGetsNoHandoffRequest(t *testing.T) {
	h, c := newRolloutEnv(t, false, func(w http.ResponseWriter, _ recorded) { w.WriteHeader(404) })
	h.bumpAll.Store(true)
	for range 60 {
		h.step(t, c, time.Second)
	}
	if n := h.handoffRequests(); n != 0 || h.syncErrors() != 0 {
		t.Fatalf("%d handoff requests, %d sync errors", n, h.syncErrors())
	}
}

// Failures back off in time whatever the revisions do: 404, 429 (Retry-After) and 500 cost a few requests a minute, never one
// per sync, and never show in the realtime view.
func TestHandoffRetryIsPerTimeNotPerRevision(t *testing.T) {
	for name, status := range map[string]int{"404 not_found": 404, "429 rate_limited": 429, "500": 500} {
		t.Run(name, func(t *testing.T) {
			h, c := newRolloutEnv(t, true, func(w http.ResponseWriter, _ recorded) {
				if status == 429 {
					w.Header().Set("Retry-After", "60")
				}
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"error":"x"}`))
			})
			h.bumpAll.Store(true)
			h.bumpH.Store(true)
			for range 120 {
				h.step(t, c, time.Second)
			}
			n := h.handoffRequests()
			// 404: one, then paused 15 min; 429 Retry-After 60: 1 + one a minute; 500: 1 + 2, 4, 8, 16, 32, 60 s ...
			limit := map[int]int{404: 1, 429: 3, 500: 8}[status]
			if n > limit {
				t.Fatalf("%d handoff requests in 2 minutes, want at most %d", n, limit)
			}
			if h.syncErrors() != 0 {
				t.Fatal("handoff failures leak into the realtime view")
			}
		})
	}
}

// A handoff request that hangs does not hold the sync: its own goroutine, its own HTTP client, no transport lock.
func TestHandoffFetchDoesNotBlockSync(t *testing.T) {
	release := make(chan struct{})
	var entered atomic.Int32
	h, c := newRolloutEnv(t, true, func(w http.ResponseWriter, r recorded) {
		if r.path == pathHandoffList && entered.Add(1) == 2 {
			select {
			case <-release:
			case <-time.After(2 * time.Second):
			}
		}
		writeJSON(w, `{"handoffs":[]}`)
	})
	t.Cleanup(func() { close(release) })
	h.hrev.Add(1)
	before := len(h.svc.mainSyncs())
	h.parked(t)
	h.clock.Advance(50 * time.Millisecond)
	waitFor(t, "a listing held", func() bool { return entered.Load() == 2 })
	for range 5 {
		n := len(h.svc.mainSyncs())
		h.parked(t)
		h.clock.Advance(50 * time.Millisecond)
		waitFor(t, "sync continues while a handoff request hangs", func() bool { return len(h.svc.mainSyncs()) > n })
	}
	if len(h.svc.mainSyncs()) < before+5 || h.syncErrors() != 0 {
		t.Fatal("sync stalled or erred")
	}
	_ = c
}

// One hour of syncs (one a second) with the handoff revision changing on every one: the background requests stay within
// HandoffBackgroundPerMinute in every minute, and every second has its sync (none delayed).
func TestOneHourOfMovingHandoffRevisionStaysInBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("one simulated hour")
	}
	h, c := newRolloutEnv(t, true, func(w http.ResponseWriter, _ recorded) { writeJSON(w, `{"handoffs":[]}`) })
	waitFor(t, "the first listing (support first seen)", func() bool { return len(h.svc.to(pathHandoffList)) == 1 })
	h.idle(t, c)
	idleStart := h.handoffRequests()
	for range 60 { // control: a still handoff revision
		h.step(t, c, time.Second)
	}
	idle := h.handoffRequests() - idleStart
	h.bumpH.Store(true)
	h.bumpAll.Store(true)
	syncs0 := len(h.svc.mainSyncs())
	var perMinute []int
	last := h.handoffRequests()
	for minute := 0; minute < 60; minute++ {
		for range 60 {
			h.step(t, c, time.Second)
		}
		n := h.handoffRequests()
		perMinute = append(perMinute, n-last)
		last = n
	}
	syncs := len(h.svc.mainSyncs()) - syncs0
	worst := 0
	for _, n := range perMinute {
		worst = max(worst, n)
	}
	t.Logf("idle: %d handoff requests a minute; moving revision: worst minute %d, total %d in an hour; %d syncs", idle, worst, last-idleStart-idle, syncs)
	if idle != 0 {
		t.Fatalf("%d requests a minute with a still handoff revision", idle)
	}
	if worst > HandoffBackgroundPerMinute {
		t.Fatalf("a minute with %d background requests", worst)
	}
	if syncs < 3600 || h.syncErrors() != 0 {
		t.Fatalf("%d syncs in 3600 s, %d errors: sync was delayed", syncs, h.syncErrors())
	}
}
