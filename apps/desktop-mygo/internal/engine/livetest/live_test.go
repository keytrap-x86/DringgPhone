// Package livetest holds the LIVE tests of the engine adapter (port of dringg-app-engine/tests/live.rs). They need
// a real SIP server (the shared Asterisk, account 1003, SRTP mandatory over UDP with the explicit
// insecure-signalling opt-in) and are gated: without DRINGG_IT_SERVER every test SKIPs (a skip, not a pass).
// They are kept in their own package so that churn in the app layers cannot break the adapter's own test
// binary. Differences from the Rust originals: they drive the adapter and the reducer directly (the Store, the
// transfer presentation and the History model of the app layers are not used), and the saved account is
// written through the engine client instead of the Store's save intent.
//
// Null audio (no sound device, no microphone, no permission prompt), a temporary data folder, the dev app id,
// nothing reaches the OS credential store (the password lives in the test process only). The tests are
// compiled by the verification commands and NEVER run by them.
package livetest

import (
	"os"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	appengine "dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/coretest"
	"dringgphone/desktop/internal/dgcore"
	"dringgphone/desktop/internal/engine"
)

// oneAtATime: both live tests register account 1003.
var oneAtATime sync.Mutex

type env struct {
	t       *testing.T
	server  string
	pw      string
	client  appengine.EngineClient
	core    *engine.CoreEngine
	pump    *engine.Pump
	mu      sync.Mutex
	st      *state.AppState
	signal  chan struct{}
	account domain.AccountID
	uuid    domain.UUID
}

func start(t *testing.T) *env {
	server := os.Getenv("DRINGG_IT_SERVER")
	if server == "" {
		t.Skip("SKIP: DRINGG_IT_SERVER not set (live test not run)")
	}
	pw := os.Getenv("EXT1003_PASSWORD")
	if pw == "" {
		t.Fatal("EXT1003_PASSWORD (source test-accounts.env)")
	}
	coretest.Require(t, dgcore.DefaultPath, dgcore.Load)
	oneAtATime.Lock()
	t.Cleanup(oneAtATime.Unlock)
	identity := platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.dev"))
	opts := engine.NewOptions(identity, domain.Some(t.TempDir()))
	opts.NullAudio = true
	created, err := engine.Create(opts)
	if err != nil {
		t.Fatalf("engine: %v", err)
	}
	t.Cleanup(created.Client.Shutdown) // a failed assertion must not leak the engine into the next test
	e := &env{t: t, server: server, pw: pw, client: created.Client, core: created.Client, pump: created.Pump,
		st: state.NewAppState(), signal: make(chan struct{}, 1024)}
	if !e.client.TLSStatus().IsAvailable() {
		t.Errorf("TLS with the system trust store is available on macOS: %#v", e.client.TLSStatus())
	}
	e.pump.Start(engine.Sink{Resync: func() { t.Errorf("unexpected resync: dgcore's queue overflowed") }, Event: func(ev domain.Event) bool {
		e.mu.Lock()
		e.st = state.Reduce(e.st, ev, domain.Timestamp(time.Now().UnixMilli()))
		e.mu.Unlock()
		select {
		case e.signal <- struct{}{}:
		default:
		}
		return true
	}})
	if !e.client.PersistenceStatus().IsEnabled() {
		t.Fatal("persistence must be enabled")
	}
	return e
}

func (e *env) wait(what string, secs int, pred func(*state.AppState) bool) {
	e.t.Helper()
	deadline := time.After(time.Duration(secs) * time.Second)
	for {
		e.mu.Lock()
		ok := pred(e.st)
		calls := e.st.Calls
		e.mu.Unlock()
		if ok {
			e.t.Logf("[live] %s: ok", what)
			return
		}
		select {
		case <-e.signal:
		case <-time.After(50 * time.Millisecond):
		case <-deadline:
			e.t.Fatalf("[live] %s: timed out; calls = %+v", what, calls)
		}
	}
}

// addRegisteredAccount saves account 1003 in the core database and adds the live account linked to it.
func (e *env) addRegisteredAccount() {
	e.t.Helper()
	saved := domain.NewSavedAccount("1003", e.server)
	saved.Srtp, saved.SrtpAllowInsecureSignaling = domain.SrtpMandatory, true
	uuid, err := e.client.SaveAccount(saved)
	if err != nil {
		e.t.Fatal(err)
	}
	e.uuid = uuid
	cfg := domain.NewAccountConfiguration("1003", e.server)
	cfg.Srtp, cfg.SrtpAllowInsecureSignaling, cfg.UUID = domain.SrtpMandatory, true, domain.Some(uuid)
	id, err := e.client.AddAccount(cfg, domain.SomeSecret(e.pw))
	if err != nil {
		e.t.Fatal(err)
	}
	e.account = id
	e.wait("registered", 10, func(s *state.AppState) bool { return s.Accounts[id].Registration == domain.RegistrationRegistered })
}

func (e *env) call(c domain.CallID) (domain.CallInfo, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ci, ok := e.st.Calls[c]
	return ci, ok
}

// finish deletes the account, shuts the engine down and joins the pump (the temporary folder is removed by
// the test framework). Dropped from the Rust originals (the app-layer Store, present and History model are not
// buildable in isolation today: StoreConfig needs the Rules and AccountStorage seams that the wiring layer has not
// provided yet): the transfer message text, dismiss and retry assertions, the History model row, the password in
// the secret store, StoredAccount from saved.
func (e *env) finish() {
	e.t.Helper()
	if err := e.client.RemoveAccount(e.account); err != nil {
		e.t.Error(err)
	}
	if err := e.client.DeleteSavedAccount(e.uuid); err != nil {
		e.t.Error(err)
	}
	if l, err := e.client.SavedAccounts(); err != nil || len(l) != 0 {
		e.t.Errorf("saved accounts after delete: %v %v", l, err)
	}
	e.client.Shutdown()
	if !e.pump.Join(5 * time.Second) {
		e.t.Error("event pump did not end after shutdown")
	}
	e.t.Log("[live] clean shutdown")
}

// Rust: live.rs::live_blind_transfer_failure_keeps_the_call_then_history_shows_the_row
func TestLiveBlindTransferFailureKeepsTheCallThenHistoryShowsTheRow(t *testing.T) {
	e := start(t)
	e.addRegisteredAccount()
	call, err := e.client.MakeCall(e.account, "600")
	if err != nil {
		t.Fatal(err)
	}
	e.wait("active + media active", 10, func(s *state.AppState) bool {
		c, ok := s.Calls[call]
		return ok && c.State == domain.CallActive && c.Media == domain.MediaActive
	})
	// Asterisk's echo application has no second party: the REFER to 602 is refused.
	if err := e.client.Transfer(call, "602"); err != nil {
		t.Fatalf("the core accepts the request: %v", err)
	}
	e.wait("transfer failed", 10, func(s *state.AppState) bool {
		tr, ok := s.Calls[call].Transfer.Get()
		return ok && tr.Phase == domain.PhaseFailed
	})
	c, _ := e.call(call)
	tr := c.Transfer.Unwrap()
	t.Logf("[live] transfer failed: status %d reason %q", tr.SipStatus, tr.Reason)
	if c.State != domain.CallActive {
		t.Errorf("a failed transfer leaves the call active, got %v", c.State)
	}
	e.mu.Lock()
	rev := e.st.HistoryRevision
	e.mu.Unlock()
	if err := e.client.HangUp(call); err != nil {
		t.Fatal(err)
	}
	e.wait("ended", 5, func(s *state.AppState) bool { c, ok := s.Calls[call]; return !ok || c.IsEnded() })
	e.wait("history changed", 5, func(s *state.AppState) bool { return s.HistoryRevision > rev })
	rows, err := e.client.History(0, 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rows {
		if contains(r.RemoteURI, "600") && r.Answered && r.Srtp && r.DurationSecs >= 0 {
			found = true
		}
	}
	if !found {
		t.Errorf("history has no row for the call: %+v", rows)
	}
	e.finish()
}

// Rust: live.rs::live_account_call_srtp_hold_dtmf_history_shutdown
func TestLiveAccountCallSrtpHoldDtmfHistoryShutdown(t *testing.T) {
	e := start(t)
	e.addRegisteredAccount()
	call, err := e.client.MakeCall(e.account, "600")
	if err != nil {
		t.Fatal(err)
	}
	e.wait("active + media active + srtp", 10, func(s *state.AppState) bool {
		c, ok := s.Calls[call]
		return ok && c.State == domain.CallActive && c.Media == domain.MediaActive && c.SrtpActive
	})
	if err := e.client.SetHold(call, true); err != nil {
		t.Fatal(err)
	}
	e.wait("local hold", 5, func(s *state.AppState) bool { return s.Calls[call].Media == domain.MediaLocalHold })
	if err := e.client.SetHold(call, false); err != nil {
		t.Fatal(err)
	}
	e.wait("resumed", 5, func(s *state.AppState) bool { return s.Calls[call].Media == domain.MediaActive })
	if err := e.client.SendDtmf(call, "1"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1200 * time.Millisecond)
	stats, err := e.client.Statistics(call)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("[live] rtp rx=%d tx=%d", stats.RxPackets, stats.TxPackets)
	if stats.TxPackets == 0 {
		t.Error("no RTP was sent")
	}
	e.mu.Lock()
	rev := e.st.HistoryRevision
	e.mu.Unlock()
	if err := e.client.HangUp(call); err != nil {
		t.Fatal(err)
	}
	e.wait("ended", 5, func(s *state.AppState) bool { c, ok := s.Calls[call]; return !ok || c.IsEnded() })
	e.wait("history changed", 5, func(s *state.AppState) bool { return s.HistoryRevision > rev })
	rows, err := e.client.History(0, 10)
	if err != nil {
		t.Fatal(err)
	}
	ok := false
	for _, r := range rows {
		ok = ok || (contains(r.RemoteURI, "600") && r.Answered && r.Srtp)
	}
	if !ok {
		t.Errorf("history has the call: %+v", rows)
	}
	// The saved account round-trips through the core database.
	saved, err := e.client.SavedAccounts()
	if err != nil {
		t.Fatal(err)
	}
	var row *domain.SavedAccount
	for i := range saved {
		if u, ok := saved[i].UUID.Get(); ok && u == e.uuid {
			row = &saved[i]
		}
	}
	if row == nil || row.Username != "1003" || row.Srtp != domain.SrtpMandatory || !row.SrtpAllowInsecureSignaling || row.Transport != domain.TransportUDP {
		t.Errorf("saved row: %+v", row)
	}
	e.finish()
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
