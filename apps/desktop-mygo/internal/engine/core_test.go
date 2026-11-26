package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	appengine "dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/coretest"
	"dringgphone/desktop/internal/dgcore"
)

// Real-core tests of the adapter: null audio, every path under t.TempDir(), TLS switched off through the
// createWith hook (the default would read the operating system's trust store: Keychain on macOS), the only
// "server" is 127.0.0.1:1 (connection refused). One engine per process: the tests run one after the other.

func requireCore(t *testing.T) {
	t.Helper()
	coretest.Require(t, dgcore.DefaultPath, dgcore.Load)
}

// realHooks drives the real core without TLS (ENG-009 path) and with a virtual clock.
func realHooks(clock *time.Time) hooks {
	return hooks{
		now:    func() time.Time { return *clock },
		sleep:  func(d time.Duration) { *clock = clock.Add(d) },
		load:   func(string) error { return nil }, // requireCore loaded it
		config: func(c dgcore.Config) dgcore.Config { c.EnableTLS = false; return c },
	}
}

func realOptions(t *testing.T, base string) Options {
	o := NewOptions(devIdentity(), domain.Some(base))
	o.NullAudio = true
	o.UserAgent = "DringgPhone-gotest-engine/1"
	return o
}

type appSide struct {
	mu     sync.Mutex
	st     *state.AppState
	events []domain.Event
	resync int
	signal chan struct{}
}

func newAppSide() *appSide {
	return &appSide{st: state.NewAppState(), signal: make(chan struct{}, 1024)}
}

func (a *appSide) sink() Sink {
	return Sink{
		Event: func(e domain.Event) bool {
			a.mu.Lock()
			a.events = append(a.events, e)
			a.st = state.Reduce(a.st, e, domain.Timestamp(time.Now().UnixMilli()))
			a.mu.Unlock()
			select {
			case a.signal <- struct{}{}:
			default:
			}
			return true
		},
		Resync: func() { a.mu.Lock(); a.resync++; a.mu.Unlock() },
	}
}

func (a *appSide) wait(t *testing.T, what string, ok func(*state.AppState, []domain.Event) bool) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		a.mu.Lock()
		done := ok(a.st, a.events)
		ev := append([]domain.Event(nil), a.events...)
		a.mu.Unlock()
		if done {
			return
		}
		select {
		case <-a.signal:
		case <-time.After(20 * time.Millisecond):
		case <-deadline:
			t.Fatalf("timeout waiting for %s; events: %+v", what, ev)
		}
	}
}

func wantKind(t *testing.T, what string, err error, kind domain.ErrorKind) domain.EngineError {
	t.Helper()
	e, ok := domain.AsEngineError(err)
	if !ok || e.Kind != kind || e.Message == "" || e.Status != int32(kind) {
		t.Errorf("%s: %v, want kind %v with the core's text", what, err, kind)
	}
	return e
}

// Parity: ENG-009, ENG-020, ENG-022, ENG-027, ENG-028, ENG-046, ENG-047, ENG-050, ENG-051, ENG-052, ENG-053, ENG-054, ENG-055.
func TestCoreEngineEndToEndAddAccountEventsReducerRemoveShutdown(t *testing.T) {
	requireCore(t)
	const secret = "e2e-secret-PASSWORD-123"
	base := t.TempDir()
	var logMu sync.Mutex
	var logs []string
	opts := realOptions(t, base)
	opts.OnLog = func(_ dgcore.LogLevel, s string) { logMu.Lock(); logs = append(logs, s); logMu.Unlock() }
	opts.LogLevel = dgcore.LogDebug
	clock := time.Unix(5000, 0)
	created, err := createWith(opts, realHooks(&clock))
	if err != nil {
		t.Fatal(err)
	}
	client, pump := created.Client, created.Pump
	t.Cleanup(func() { client.Shutdown() })
	var _ appengine.EngineClient = client

	// Status decisions made at creation (ENG-009: TLS disabled in the configuration; ENG-020).
	if tls := client.TLSStatus(); !tls.IsUnavailable() || tls.Reason() == "" {
		t.Errorf("tls = %#v", tls)
	}
	dbPath := opts.DatabasePath().Unwrap()
	if p := client.PersistenceStatus(); !p.IsEnabled() || p.Path() != dbPath {
		t.Errorf("persistence = %#v", p)
	}
	if st, err := os.Stat(dbPath); err != nil {
		t.Errorf("database file: %v", err)
	} else if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("database mode %v, want 0600 (the core creates it)", st.Mode().Perm())
	}
	if st, err := os.Stat(filepath.Dir(dbPath)); err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o700) {
		t.Errorf("data folder: %v %v", st, err)
	}

	// Create first, start the pump later: nothing is lost in between.
	app := newAppSide()
	if !pump.Start(app.sink()) {
		t.Fatal("pump start")
	}

	// Add account -> registration events reach the app sink as domain values -> reducer: failed with 503.
	cfg := domain.NewAccountConfiguration("bob", "127.0.0.1:1")
	cfg.Transport = domain.TransportTCP
	id, err := client.AddAccount(cfg, domain.SomeSecret(secret))
	if err != nil || id <= 0 {
		t.Fatalf("AddAccount: %d %v", id, err)
	}
	app.wait(t, "account failed with 503", func(s *state.AppState, _ []domain.Event) bool {
		a, ok := s.Accounts[id]
		return ok && a.Registration == domain.RegistrationFailed && a.LastSipStatus == 503
	})
	app.mu.Lock()
	var regs []domain.RegistrationEvent
	for _, e := range app.events {
		if r, ok := e.(domain.RegistrationEvent); ok && r.Account == id {
			regs = append(regs, r)
		}
		if _, isPtr := e.(*domain.RegistrationEvent); isPtr {
			t.Error("events must be values")
		}
	}
	got := app.st.Accounts[id]
	app.mu.Unlock()
	if len(regs) < 2 || regs[0].State != domain.RegistrationInProgress || regs[len(regs)-1].State != domain.RegistrationFailed {
		t.Errorf("registration events: %+v", regs)
	}
	t.Logf("account state: %v %d %q", got.Registration, got.LastSipStatus, got.LastReason)
	if got.LastReason == "" {
		t.Error("the failure reason is missing")
	}

	// Operations on unknown ids: the core's NotFound with its detail text, mapped to domain errors.
	for name, err := range map[string]error{
		"answer": client.Answer(9999), "hangup": client.HangUp(9999), "decline": client.DeclineIncoming(9999),
		"hold": client.SetHold(9999, true), "mute": client.SetMute(9999, true), "dtmf": client.SendDtmf(9999, "1"),
		"transfer": client.Transfer(9999, "sip:x@y"), "attended": client.TransferAttended(9999, 9998),
		"unsubscribe": client.UnsubscribePresence(9999), "remove if idle": client.RemoveAccountIfIdle(9999),
		"remove": client.RemoveAccount(9999), "set registered": client.SetRegistered(9999, true),
	} {
		wantKind(t, name, err, domain.ErrNotFound)
	}
	_, err = client.Statistics(9999)
	wantKind(t, "statistics", err, domain.ErrNotFound)
	_, err = client.MakeCall(9999, "600")
	wantKind(t, "make call", err, domain.ErrNotFound)
	_, err = client.SubscribePresence(9999, "600")
	wantKind(t, "subscribe presence", err, domain.ErrNotFound)
	if e := wantKind(t, "answer", client.Answer(9999), domain.ErrNotFound); !strings.Contains(e.Message, "9999") {
		t.Errorf("message %q", e.Message)
	}
	for _, a := range []domain.Availability{domain.AvailabilityBusy, domain.AvailabilityAway, domain.AvailabilityDoNotDisturb, domain.AvailabilityAvailable} {
		if err := client.SetAvailability(a); err != nil {
			t.Errorf("SetAvailability(%v): %v", a, err)
		}
	}
	if e, ok := domain.AsEngineError(client.SetAvailability(domain.Availability(42))); !ok || e.Kind != domain.ErrInvalidArgument {
		t.Errorf("unknown availability: %v", e)
	}
	wantKind(t, "digits syntax", client.SendDtmf(1, "xyz"), domain.ErrInvalidArgument)

	// Persistence through the domain types.
	s := domain.NewSavedAccount("alice", "sip.example.com:5061")
	s.Transport, s.Srtp, s.RegistrationExpiry, s.SortOrder = domain.TransportTLS, domain.SrtpMandatory, 600, 4
	s.DisplayName = domain.Some("Alice")
	uuid, err := client.SaveAccount(s)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := client.SavedAccounts()
	if err != nil || len(saved) != 1 {
		t.Fatalf("saved: %v %v", saved, err)
	}
	row := saved[0]
	if u, _ := row.UUID.Get(); u != uuid || row.Username != "alice" || row.Transport != domain.TransportTLS || row.Srtp != domain.SrtpMandatory ||
		row.DisplayName != domain.Some("Alice") || row.AuthUsername.IsSome() || row.OutboundProxy.IsSome() || !row.CreatedAt.IsSome() || row.SortOrder != 4 || row.RegistrationExpiry != 600 {
		t.Errorf("saved row %+v", row)
	}
	if err := client.DeleteSavedAccount(uuid); err != nil {
		t.Fatal(err)
	}
	wantKind(t, "delete saved twice", client.DeleteSavedAccount(uuid), domain.ErrNotFound)
	if n, err := client.HistoryCount(); err != nil || n != 0 {
		t.Errorf("history count %d %v", n, err)
	}
	if rows, err := client.History(0, 50); err != nil || len(rows) != 0 {
		t.Errorf("history %v %v", rows, err)
	}
	wantKind(t, "delete history", client.DeleteHistoryEntry(3), domain.ErrNotFound)
	if err := client.ClearHistory(); err != nil {
		t.Errorf("clear history: %v", err)
	}

	// Audio (null audio: the real device list, nothing opened).
	devs, err := client.AudioDevices()
	if err != nil {
		t.Fatal(err)
	}
	capSel, playSel, err := client.SelectedAudioDevices()
	if err != nil || !capSel.IsSystemDefault() || !playSel.IsSystemDefault() {
		t.Errorf("selection %v %v %v", capSel, playSel, err)
	}
	if err := client.SetAudioDevices(domain.SystemDefaultSelection(), domain.SystemDefaultSelection()); err != nil {
		t.Error(err)
	}
	wantKind(t, "device beyond the list", client.SetAudioDevices(domain.DeviceSelection(int32(len(devs))+40), domain.SystemDefaultSelection()), domain.ErrNotFound)
	if err := client.RefreshAudioDevices(); err != nil {
		t.Error(err)
	}

	// A second engine in the same process: AlreadyExists is retried for 5 virtual seconds, then reported
	// as a presentable "start engine" error.
	t0 := clock
	_, err = createWith(realOptions(t, t.TempDir()), realHooks(&clock))
	var se *StartError
	if !errors.As(err, &se) || se.Engine.Kind != domain.ErrAlreadyExists || se.Presentable.Title == "" {
		t.Fatalf("second Create: %v", err)
	}
	if d := clock.Sub(t0); d < 5*time.Second || d > 5*time.Second+100*time.Millisecond {
		t.Errorf("retried for %v of virtual time", d)
	}
	if client.Core() == nil {
		t.Error("Core accessor")
	}

	// Remove the account, then shut down from several goroutines at once.
	if err := client.RemoveAccount(id); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); client.Shutdown() }()
	}
	wg.Wait()
	if !pump.Join(5 * time.Second) {
		t.Fatal("the pump goroutine did not end after the engine shut down")
	}
	if err := client.ShutdownError(); err != nil {
		t.Errorf("ShutdownError: %v", err)
	}
	client.Shutdown() // idempotent
	// Every call now fails like Rust's shut_down error.
	_, err = client.AddAccount(cfg, domain.NoSecret())
	if e := wantKind(t, "add account after shutdown", err, domain.ErrInvalidState); e.Message != ErrorShutDown {
		t.Errorf("message %q", e.Message)
	}
	_, err = client.AudioDevices()
	wantKind(t, "audio after shutdown", err, domain.ErrInvalidState)
	wantKind(t, "network change after shutdown", client.HandleNetworkChange(), domain.ErrInvalidState)

	// Nothing was lost, nothing needed a resync, the password reached no log line or event.
	if ps := pump.Stats(); ps.Dropped != 0 || ps.Resyncs != 0 || ps.Panics != 0 || ps.Mapped == 0 {
		t.Errorf("pump %+v", ps)
	}
	if d := client.Core().DroppedEvents(); d != 0 {
		t.Errorf("dgcore dropped %d events", d)
	}
	app.mu.Lock()
	dump := fmt.Sprintf("%+v %+v", app.events, app.st.Accounts)
	app.mu.Unlock()
	logMu.Lock()
	all := strings.Join(logs, "\n")
	n := len(logs)
	logMu.Unlock()
	if strings.Contains(dump, secret) || strings.Contains(all, secret) {
		t.Fatal("the password leaked into an event, the state or a log line")
	}
	t.Logf("log lines %d, events mapped %d", n, pump.Stats().Mapped)
}

// Parity: ENG-007.
func TestCoreStorageFailureFallsBackWithoutDatabaseAndLeavesTheFileAlone(t *testing.T) {
	requireCore(t)
	base := t.TempDir()
	opts := realOptions(t, base)
	dbPath := opts.DatabasePath().Unwrap()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		t.Fatal(err)
	}
	garbage := []byte("this is not an SQLite database, just text that must never be modified")
	if err := os.WriteFile(dbPath, garbage, 0o644); err != nil {
		t.Fatal(err)
	}
	clock := time.Unix(1, 0)
	created, err := createWith(opts, realHooks(&clock))
	if err != nil {
		t.Fatal(err)
	}
	client := created.Client
	t.Cleanup(client.Shutdown)
	p := client.PersistenceStatus()
	if !p.IsUnavailable() || p.Path() != dbPath || p.Reason() == "" {
		t.Fatalf("persistence = %#v", p)
	}
	t.Logf("persistence unavailable: %s", p.Reason())
	if b, _ := os.ReadFile(dbPath); string(b) != string(garbage) {
		t.Error("the foreign file was modified")
	}
	if st, _ := os.Stat(dbPath); runtime.GOOS != "windows" && st.Mode().Perm() != 0o644 {
		t.Errorf("the foreign file's permissions changed to %v", st.Mode().Perm())
	}
	// ENG-007: the engine works without persistence; saved accounts and history are InvalidState.
	_, err = client.SavedAccounts()
	wantKind(t, "saved accounts", err, domain.ErrInvalidState)
	_, err = client.HistoryCount()
	wantKind(t, "history count", err, domain.ErrInvalidState)
	if id, err := client.AddAccount(domain.NewAccountConfiguration("bob", "127.0.0.1:1"), domain.NoSecret()); err != nil || id <= 0 {
		t.Errorf("accounts still work: %d %v", id, err)
	}
}

func TestCoreShutdownFromTheSinkDoesNotDeadlock(t *testing.T) {
	requireCore(t)
	clock := time.Unix(1, 0)
	created, err := createWith(realOptions(t, t.TempDir()), realHooks(&clock))
	if err != nil {
		t.Fatal(err)
	}
	client, pump := created.Client, created.Pump
	t.Cleanup(client.Shutdown)
	done := make(chan struct{})
	var once sync.Once
	pump.Start(Sink{Resync: noResync, Event: func(e domain.Event) bool {
		once.Do(func() { client.Shutdown(); close(done) }) // on the pump goroutine
		return true
	}})
	cfg := domain.NewAccountConfiguration("bob", "127.0.0.1:1")
	cfg.Transport = domain.TransportTCP
	if _, err := client.AddAccount(cfg, domain.NoSecret()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("Shutdown called from the sink never returned")
	}
	if !pump.Join(10 * time.Second) {
		t.Fatal("pump did not end")
	}
	wantKind(t, "after shutdown", client.HandleNetworkChange(), domain.ErrInvalidState)
}

func TestCoreStuckSinkDoesNotBlockShutdownAndJoinIsBounded(t *testing.T) {
	requireCore(t)
	clock := time.Unix(1, 0)
	created, err := createWith(realOptions(t, t.TempDir()), realHooks(&clock))
	if err != nil {
		t.Fatal(err)
	}
	client, pump := created.Client, created.Pump
	t.Cleanup(client.Shutdown)
	gate := make(chan struct{})
	entered := make(chan struct{}, 1)
	pump.Start(Sink{Resync: noResync, Event: func(domain.Event) bool {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-gate
		return true
	}})
	cfg := domain.NewAccountConfiguration("bob", "127.0.0.1:1")
	cfg.Transport = domain.TransportTCP
	if _, err := client.AddAccount(cfg, domain.NoSecret()); err != nil {
		t.Fatal(err)
	}
	<-entered
	start := time.Now()
	client.Shutdown() // the sink is stuck: destroy must still complete
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("Shutdown took %v", d)
	}
	if pump.Join(100 * time.Millisecond) {
		t.Error("Join must time out while the sink is stuck")
	}
	close(gate)
	if !pump.Join(10 * time.Second) {
		t.Fatal("Join after the sink returned")
	}
}

func TestCoreCreateWithoutDatabaseAndWithoutBaseDirectory(t *testing.T) {
	requireCore(t)
	opts := realOptions(t, "")
	opts.DataBaseDir = domain.None[string]()
	clock := time.Unix(1, 0)
	created, err := createWith(opts, realHooks(&clock))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(created.Client.Shutdown)
	if p := created.Client.PersistenceStatus(); !p.IsDisabled() {
		t.Errorf("persistence = %#v", p)
	}
	_, err = created.Client.History(0, 5)
	wantKind(t, "history", err, domain.ErrInvalidState)
}
