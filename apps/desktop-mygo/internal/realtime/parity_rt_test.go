package realtime

// Small, faithful tests added by the parity traceability pass for rows that had no test of their own. Like every test
// of this package they talk to the loopback https double only (see helpers_test.go).

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
)

// RT-053: the advertisement rule. A link is enabled when its profile exists, matches the client account id and is
// enabled; it is ready when, in addition, the engine runs, the network is online and the profile is registered; both
// lists are de-duplicated by link id.
func TestAdvertisementRule(t *testing.T) {
	link := Link{ID: accID('3'), ClientAccountID: uid(1).String(), Label: "l", Mode: "direct"}
	cases := []struct {
		name           string
		mutate         func(*state.AppState)
		links          []Link
		ready, enabled int
	}{
		{"enabled, running, online, registered", func(*state.AppState) {}, []Link{link}, 1, 1},
		{"the same link twice is listed once", func(*state.AppState) {}, []Link{link, link}, 1, 1},
		{"profile disabled", func(s *state.AppState) { s.Profiles[0].Settings.Enabled = false }, []Link{link}, 0, 0},
		{"no such profile", func(*state.AppState) {}, []Link{{ID: accID('4'), ClientAccountID: uid(9).String(), Mode: "direct"}}, 0, 0},
		{"engine not running", func(s *state.AppState) { s.Engine = state.EngineStoppedStatus() }, []Link{link}, 0, 1},
		{"network offline", func(s *state.AppState) { s.Network = platform.NetworkOffline }, []Link{link}, 0, 1},
		{"not registered", func(s *state.AppState) {
			a := s.Accounts[1]
			a.Registration = domain.RegistrationUnregistered
			s.Accounts[1] = a
		}, []Link{link}, 0, 1},
	}
	for _, tc := range cases {
		st, _ := profileFixture()
		tc.mutate(st)
		ready, enabled := advertised(tc.links, st)
		if len(ready) != tc.ready || len(enabled) != tc.enabled {
			t.Errorf("%s: ready %v enabled %v, want %d and %d", tc.name, ready, enabled, tc.ready, tc.enabled)
		}
	}
}

// RT-032: the request queue is bounded (4): refresh, select and stop never block, a full queue drops a refresh and a
// stop, and refuses a selection with the "busy" text.
func TestRequestQueueIsBoundedAndNeverBlocks(t *testing.T) {
	clock := NewFakeClock(time.Time{})
	id := uid(1)
	c := isolatedClient(View{Connected: true, Observation: domain.Some(emptyObservation()),
		Links: []Link{{ID: accID('3'), ClientAccountID: id.String(), Label: "l", Mode: "direct"}}}, clock)
	if cap(c.requests) != 4 || queueSize != 4 {
		t.Fatalf("queue capacity %d", cap(c.requests))
	}
	for range 6 { // two more than fit: returns at once, the extra ones are dropped
		c.Refresh()
	}
	if len(c.requests) != 4 {
		t.Fatalf("queue length %d, want 4", len(c.requests))
	}
	if _, err := c.Select(id, ThisDevice); err == nil || err.Error() != MsgBusy {
		t.Fatalf("select on a full queue: %v", err)
	}
	c.Stop()
	if len(c.requests) != 4 || !c.stopping.Load() {
		t.Fatalf("stop on a full queue: length %d, latch %v", len(c.requests), c.stopping.Load())
	}
}

// RT-038: the renewal takes the transport lock with try-lock and skips the round while a held sync, a selection post or
// the withdrawal owns it (it does not wait, and the urgent flag stays for the next round).
func TestRenewalSkipsWhileTheTransportIsBusy(t *testing.T) {
	st, cache := heartbeatFixture()
	c := isolatedClient(View{}, NewFakeClock(time.Time{}))
	c.heartbeat.c = *cache
	c.renewUrgent.Store(true)
	sent := 0
	send := func(identity, []string, []string, []string) (Observation, error) {
		sent++
		return Observation{Revision: 1, LeaseSeconds: 3, Accounts: []Account{}, Devices: []Device{}}, nil
	}
	native := func() *state.AppState { return st }
	c.transport.Lock()
	if quit := c.renewOnce(native, send); quit || sent != 0 || !c.renewUrgent.Load() {
		t.Fatalf("busy transport: quit %v sent %d urgent %v", quit, sent, c.renewUrgent.Load())
	}
	c.transport.Unlock()
	if quit := c.renewOnce(native, send); quit || sent != 1 || c.renewUrgent.Load() {
		t.Fatalf("free transport: quit %v sent %d urgent %v", quit, sent, c.renewUrgent.Load())
	}
	if !c.transport.TryLock() {
		t.Fatal("the renewal must release the transport lock")
	}
}

// RT-029: the withdrawal identity (bearer and name) is copied from the session only after enrolment succeeded; before
// that a withdrawal does nothing.
func TestWithdrawalIdentityIsSetOnlyAfterEnrolment(t *testing.T) {
	e := newEnv(t)
	e.serveHappy()
	e.svc.reply(pathEnrollBegin, 500, `{}`)
	e.addAccount(1, "alice", "pw1")
	c := e.start()
	waitFor(t, "enrolment failure shown", func() bool { return e.lastView().Error.IsSome() })
	e.halt(c)
	c.withdrawalMu.Lock()
	none := c.withdrawal.IsNone()
	c.withdrawalMu.Unlock()
	c.heartbeat.mu.Lock()
	noIdentity := c.heartbeat.c.identity.IsNone()
	c.heartbeat.mu.Unlock()
	if !none || !noIdentity {
		t.Fatalf("before enrolment: withdrawal none=%v, heartbeat identity none=%v", none, noIdentity)
	}
	sent := false
	c.withdrawWith(time.Second, func(domain.Secret, string, time.Duration) (bool, error) { sent = true; return true, nil })
	if sent {
		t.Fatal("a withdrawal before enrolment must send nothing")
	}

	e2 := newEnv(t)
	e2.serveHappy()
	e2.addAccount(1, "alice", "pw1")
	c2 := e2.start()
	waitFor(t, "connected", func() bool { return c2.View().Connected })
	e2.halt(c2)
	var gotBearer, gotName string
	c2.withdrawWith(time.Second, func(b domain.Secret, name string, _ time.Duration) (bool, error) {
		gotBearer, gotName = b.Reveal(), name
		return true, nil
	})
	if gotBearer != seedBearer || gotName != "Test Mac" {
		t.Fatalf("withdrawal identity after enrolment: %q %q", gotBearer, gotName)
	}
}

// RT-044: a pass that fails before any sync was attempted (here: the account list is refused) keeps the cached view while
// that view is still connected, instead of showing the error.
func TestFailureBeforeTheSyncKeepsTheConnectedView(t *testing.T) {
	e := newEnv(t)
	e.serveHappy()
	e.addAccount(1, "alice", "pw1")
	c := e.start()
	waitFor(t, "connected", func() bool { return c.View().Connected })
	e.parked(t)
	e.mu.Lock()
	before := len(e.views)
	e.mu.Unlock()
	e.svc.reply(pathAccounts, 500, `{}`)
	c.Refresh() // clears the claims: the next pass posts the account list again, and fails
	waitFor(t, "accounts post and publication", func() bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		return len(e.svc.to(pathAccounts)) >= 2 && len(e.views) > before
	})
	if v := e.lastView(); !v.Connected || v.Error.IsSome() {
		t.Fatalf("the cached connected view must be kept: %+v", v)
	}
	e.halt(c)
}

// RT-039: a change of the account state during a pass that carries a selection ends the selection with "Account state
// changed. Try again." and the next pass starts at once.
func TestAccountChangeDuringASelectionPass(t *testing.T) {
	e := newEnv(t)
	h := e.serveHappy()
	id := e.addAccount(1, "alice", "pw1")
	var armed atomic.Bool
	g := newGate()
	e.svc.on(pathSync, func(w http.ResponseWriter, r recorded) {
		if armed.Load() && strings.Contains(r.body, "after_revision") {
			g.wait()
		}
		writeJSON(w, h.observation())
	})
	c := e.start()
	waitFor(t, "connected", func() bool { return c.View().Connected })
	e.parked(t)
	armed.Store(true)
	if _, err := c.Select(id, ThisDevice); err != nil {
		t.Fatal(err)
	}
	<-g.entered
	e.rig.Store.SetNetwork(platform.NetworkOffline)
	close(g.release)
	waitFor(t, "selection ended", func() bool { s, ok := c.View().Selection.Get(); return ok && !s.Pending })
	if s, _ := c.View().Selection.Get(); s.Error != domain.Some(MsgAccountStateRetry) {
		t.Fatalf("selection error %v, want %q", s.Error, MsgAccountStateRetry)
	}
	if len(e.svc.to(pathMaster)) != 0 {
		t.Fatal("no master request after the state changed")
	}
	e.halt(c)
}

// RT-043, RT-060: a selection error stays visible across later observations until an observation shows this device as
// the master of the account.
func TestSelectionErrorStaysUntilThisDeviceIsMaster(t *testing.T) {
	e := newEnv(t)
	h := e.serveHappy()
	id := e.addAccount(1, "alice", "pw1")
	c := e.start()
	waitFor(t, "connected", func() bool { return c.View().Connected })
	link := accID('3')
	e.svc.reply(pathMaster, 500, `{}`)
	e.parked(t)
	if _, err := c.Select(id, ThisDevice); err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(50 * time.Millisecond)
	waitFor(t, "selection failed", func() bool { s, ok := c.View().Selection.Get(); return ok && !s.Pending })
	if s, _ := c.View().Selection.Get(); s.Error != domain.Some(MsgMasterFailed) {
		t.Fatalf("selection error %v", s.Error)
	}
	// later successful observations without this device as master keep the error
	n := len(e.svc.mainSyncs())
	e.parked(t)
	e.clock.Advance(50 * time.Millisecond)
	waitFor(t, "next pass", func() bool { return len(e.svc.mainSyncs()) > n })
	e.parked(t)
	if s, _ := c.View().Selection.Get(); s.Error.IsNone() {
		t.Fatal("the error must stay while this device is not the master")
	}
	// this device becomes the master: the next observation clears the error
	h.mu.Lock()
	h.masters[link] = domain.Some(Master{InstallationID: insID('1'), Name: "Test Mac", Kind: "desktop"})
	h.mu.Unlock()
	e.clock.Advance(50 * time.Millisecond)
	waitFor(t, "error cleared", func() bool {
		if s, _ := c.View().Selection.Get(); s.Error.IsNone() {
			return true
		}
		e.clock.Advance(50 * time.Millisecond)
		return false
	})
	e.halt(c)
}
