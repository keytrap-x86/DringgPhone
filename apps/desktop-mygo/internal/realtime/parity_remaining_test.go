package realtime

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
)

// RT-021: a successful HTTP reply without an installation id is FAILURE and
// never publishes a heartbeat identity. An identity-less renewal sends nothing.
func TestMissingEnrollmentInstallationNeverEnablesHeartbeat(t *testing.T) {
	e := newEnv(t)
	e.serveHappy()
	e.addAccount(1, "alice", "fake")
	e.svc.reply(pathEnrollComplete, 200, `{"tenant_id":"`+tenID('2')+`"}`)
	c := e.start()
	waitFor(t, "missing installation failure", func() bool { return e.lastView().Error == domain.Some(MsgFailure) })
	e.halt(c)
	c.heartbeat.mu.Lock()
	absent := c.heartbeat.c.identity.IsNone()
	c.heartbeat.mu.Unlock()
	if !absent {
		t.Fatal("failed enrollment installed a heartbeat identity")
	}
	probe := isolatedClient(View{}, NewFakeClock(time.Time{}))
	probe.maintenanceActive.Store(true)
	probe.renewUrgent.Store(true)
	sent := 0
	probe.renewOnce(func() *state.AppState { return e.rig.Store.State() }, func(identity, []string, []string, []string) (Observation, error) { sent++; return Observation{}, nil })
	if sent != 0 {
		t.Fatal("renewal without an identity sent a request")
	}
}

// RT-046: inspect the atomic handoff while real worker HTTP requests are held
// at deterministic gates. No timing guess can confuse maintenance with sync.
func TestMaintenanceFlagsBracketHeldSyncAndRecoverOnError(t *testing.T) {
	e := newEnv(t)
	h := e.serveHappy()
	e.addAccount(1, "alice", "fake")
	accounts, syncGate := newGate(), newGate()
	defer accounts.hold.Do(func() { close(accounts.release) })
	defer syncGate.hold.Do(func() { close(syncGate.release) })
	e.svc.mu.Lock()
	original := e.svc.handlers[pathAccounts]
	e.svc.mu.Unlock()
	e.svc.on(pathAccounts, func(w http.ResponseWriter, r recorded) { accounts.wait(); original(w, r) })
	e.svc.on(pathSync, func(w http.ResponseWriter, r recorded) {
		if strings.Contains(r.body, `"after_revision"`) {
			syncGate.wait()
		}
		writeJSON(w, h.observation())
	})
	c := e.start()
	select {
	case <-accounts.entered:
	case <-time.After(time.Second):
		t.Fatal("maintenance did not begin")
	}
	if !c.maintenanceActive.Load() {
		t.Fatal("maintenance flag absent during account reconciliation")
	}
	c.renewUrgent.Store(true)
	accounts.hold.Do(func() { close(accounts.release) })
	select {
	case <-syncGate.entered:
	case <-time.After(time.Second):
		t.Fatal("held sync did not begin")
	}
	if c.maintenanceActive.Load() || c.renewUrgent.Load() {
		t.Fatal("held sync failed to clear maintenance/urgent flags")
	}
	syncGate.hold.Do(func() { close(syncGate.release) })
	waitFor(t, "connected", func() bool { return c.View().Connected })
	e.parked(t)
	e.svc.reply(pathAccounts, 500, `{}`)
	before := len(e.svc.to(pathAccounts))
	c.Refresh()
	waitFor(t, "failed maintenance pass", func() bool { return len(e.svc.to(pathAccounts)) > before && c.maintenanceActive.Load() })
	e.halt(c)
}

// RT-070: the startup path produces worker HTTP and, independently, renewal
// HTTP. Two parked fake-clock timers and Done confirm both loops are started
// and are joined, rather than merely constructing an isolated client.
func TestClientStartRunsBothWorkerAndRenewalLoops(t *testing.T) {
	e := newEnv(t)
	e.serveHappy()
	e.addAccount(1, "alice", "fake")
	e.svc.reply(pathSync, 500, `{}`)
	c := e.start()
	waitFor(t, "first worker pass", func() bool { return len(e.svc.mainSyncs()) > 0 })
	e.parked(t)
	for i := 0; i < 30; i++ {
		e.clock.Advance(100 * time.Millisecond)
		time.Sleep(time.Millisecond)
		found := false
		for _, r := range e.svc.to(pathSync) {
			if !strings.Contains(r.body, `"after_revision"`) {
				found = true
			}
		}
		if found {
			e.halt(c)
			select {
			case <-c.Done():
				return
			default:
				t.Fatal("Done closed before both loops joined")
			}
		}
	}
	e.halt(c)
	t.Fatal("startup did not run its independent renewal loop")
}
