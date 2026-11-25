package engine

import (
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
)

// Real core: the final registration event of a removed account reaches the sink through Shutdown's bounded
// drain even though the sink is slow, and it is there when Shutdown returns (no Join needed).
func TestCoreShutdownDrainDeliversTheFinalRegistrationEventToASlowSink(t *testing.T) {
	requireCore(t)
	clock := time.Unix(1, 0)
	created, err := createWith(realOptions(t, t.TempDir()), realHooks(&clock))
	if err != nil {
		t.Fatal(err)
	}
	client, pump := created.Client, created.Pump
	t.Cleanup(client.Shutdown)
	var mu sync.Mutex
	var regs []domain.RegistrationEvent
	first := true
	pump.Start(Sink{Resync: noResync, Event: func(e domain.Event) bool {
		if first { // slow: the later events are still queued in dgcore / the hand-off when Shutdown starts
			first = false
			time.Sleep(300 * time.Millisecond)
		}
		if r, ok := e.(domain.RegistrationEvent); ok {
			mu.Lock()
			regs = append(regs, r)
			mu.Unlock()
		}
		return true
	}})
	cfg := domain.NewAccountConfiguration("bob", "127.0.0.1:1")
	cfg.Transport = domain.TransportTCP
	cfg.RegisterOnAdd = true
	id, err := client.AddAccount(cfg, domain.None[string]())
	if err != nil {
		t.Fatal(err)
	}
	if err := client.RemoveAccount(id); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	client.Shutdown()
	t.Logf("Shutdown took %v, drain incomplete: %v", time.Since(start), client.ShutdownDrainIncomplete())
	mu.Lock()
	defer mu.Unlock()
	var last domain.RegistrationEvent
	for _, r := range regs {
		if r.Account == id {
			last = r
		}
	}
	t.Logf("%d registration events, last state %v", len(regs), last.State)
	if last.Account != id || last.State != domain.RegistrationUnregistered {
		t.Errorf("the final Registration None did not reach the sink: %+v (all %+v)", last, regs)
	}
	if client.ShutdownDrainIncomplete() {
		t.Error("a responsive-enough sink must complete the drain")
	}
	if !pump.Join(5 * time.Second) {
		t.Fatal("join")
	}
}

// ResyncAfterLoss on a healthy real engine is harmless: the network-change request is accepted, the lists are
// read, the engine keeps working and no spurious state change is produced beyond the core's re-reports.
func TestCoreResyncAfterLossOnAHealthyEngineIsHarmless(t *testing.T) {
	requireCore(t)
	clock := time.Unix(1, 0)
	created, err := createWith(realOptions(t, t.TempDir()), realHooks(&clock))
	if err != nil {
		t.Fatal(err)
	}
	client, pump := created.Client, created.Pump
	t.Cleanup(client.Shutdown)
	app := newAppSide()
	pump.Start(app.sink())
	uuid, err := client.SaveAccount(domain.NewSavedAccount("alice", "127.0.0.1:1"))
	if err != nil {
		t.Fatal(err)
	}
	rep, err := ResyncAfterLoss(client)
	if err != nil {
		t.Fatalf("ResyncAfterLoss: %v", err)
	}
	if len(rep.SavedAccounts) != 1 || rep.SavedAccounts[0].UUID != domain.Some(uuid) {
		t.Errorf("saved accounts %+v", rep.SavedAccounts)
	}
	if rep.HistoryCount != 0 {
		t.Errorf("history %d", rep.HistoryCount)
	}
	t.Logf("resync report: %d audio devices, %d saved accounts, %d history rows", len(rep.AudioDevices), len(rep.SavedAccounts), rep.HistoryCount)
	if err := client.HandleNetworkChange(); err != nil { // and again, with the recovery of the first still pending
		t.Errorf("second network change: %v", err)
	}
	if _, err := client.SavedAccounts(); err != nil {
		t.Errorf("engine unusable after resync: %v", err)
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	if app.resync != 0 {
		t.Errorf("resync callbacks %d", app.resync)
	}
}

type failingResync struct{ ResyncSource }

func (failingResync) HandleNetworkChange() error {
	return domain.NewEngineError(domain.ErrInvalidState, "gone")
}

func TestResyncAfterLossRunsEveryStepAndJoinsTheErrors(t *testing.T) {
	rep, err := ResyncAfterLoss(failingResync{ResyncSource: emptySource{}})
	if err == nil {
		t.Fatal("the network-change failure must be reported")
	}
	if rep.HistoryCount != 7 || len(rep.AudioDevices) != 1 || len(rep.SavedAccounts) != 0 {
		t.Errorf("the later steps must still run: %+v", rep)
	}
}

type emptySource struct{}

func (emptySource) HandleNetworkChange() error { return nil }
func (emptySource) AudioDevices() ([]domain.AudioDevice, error) {
	return []domain.AudioDevice{{}}, nil
}
func (emptySource) SavedAccounts() ([]domain.SavedAccount, error) { return nil, nil }
func (emptySource) HistoryCount() (int, error)                    { return 7, nil }
