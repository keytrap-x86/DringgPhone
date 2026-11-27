package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/store"
	"dringgphone/desktop/internal/coretest"
	"dringgphone/desktop/internal/dgcore"
	"dringgphone/desktop/internal/engine"
)

// The real core: null audio, no OS integration, every path under t.TempDir(), a test development identity, the only
// "server" 127.0.0.1:1 (connection refused). One engine per process: the two lives below run one after the other (the
// second proves that a quit leaves nothing behind: the engine of the first is gone, so no AlreadyExists, and the saved
// account and preferences of the first life are read back).
//
// TLS: the engine is created with engine.TrustOff (Deps.Trust), i.e. with TLS DISABLED: the core then loads no trust
// anchor, so it never reads the operating system's trust store (on macOS the root certificates and the user's trust
// settings). The test asserts the engine reports "TLS unavailable". The credential store of this test is in memory.
// The test is skipped under -short (it creates and destroys the real engine twice, about a second each).
func TestRealCoreLifecycle(t *testing.T) {
	if testing.Short() {
		t.Skip("short: the real core is created and destroyed twice")
	}
	if platform.ReleaseBuild {
		t.Skip("a release build ignores engine.TrustOff: this test would read the system trust store")
	}
	coretest.Require(t, dgcore.DefaultPath, dgcore.Load)
	base := goroutineBaseline()
	tmp := t.TempDir()
	env := map[string]string{DataDirEnv: tmp, "HOME": tmp}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	loc := store.ResolveLocations(testID, runtime.GOOS, lookup)
	id := testID
	ui := newFakeUI()
	t.Cleanup(ui.close)
	var violations int
	var stderr syncBuf

	life := func(t *testing.T, first bool) {
		deps := Deps{Env: lookup, GOOS: runtime.GOOS, Stdout: &syncBuf{}, Stderr: &stderr, Identity: &id, Locations: &loc, Engine: RealEngine, Trust: engine.TrustOff,
			IsUIGoroutine: ui.isUI, OnUIViolation: func(string) { violations++ }}
		p := Parse([]string{"--null-audio", "--no-os-integration"}, lookup)
		r := NewBoot(deps, p.Options)
		if r.Exit {
			t.Fatalf("boot ended: %d", r.Code)
		}
		c, err := r.Boot.Build()
		if err != nil {
			t.Fatal(err)
		}
		c.SetUI(ui.hooks())
		started := time.Now()
		c.Start()
		waitFor(t, "the real engine", 30*time.Second, func() bool { return c.Snapshot().State.Engine.Kind != state.EngineStarting })
		// Running is set at the start of Store.Start; the saved accounts are restored by the end of it ("store-started")
		waitFor(t, "the store to be started", 30*time.Second, func() bool { return stepIndex(c.Steps(), "store-started") >= 0 })
		snap := c.Snapshot()
		if snap.State.Engine != state.EngineRunningStatus() {
			t.Fatalf("engine status %+v", snap.State.Engine)
		}
		t.Logf("engine running after %s", time.Since(started).Round(time.Millisecond))
		if !snap.Meta.TLS.IsUnavailable() {
			t.Errorf("TLS must be disabled in this test (no trust store may be read): %#v", snap.Meta.TLS)
		}
		if want := testID.DatabasePath(tmp); !snap.Meta.Persistence.IsEnabled() || snap.Meta.Persistence.Path() != want {
			t.Errorf("persistence %+v, want enabled at %s", snap.Meta.Persistence, want)
		}
		if _, err := os.Stat(filepath.Join(loc.DataDirectory, "dringg.sqlite")); err != nil {
			t.Errorf("no database in the identity's folder: %v", err)
		}

		accID := domain.UUIDFromUint64(0xA11CE)
		if first {
			s := domain.NewStoredAccount(accID, "alice", "127.0.0.1:1")
			s.Transport = domain.StoredTCP
			errc := make(chan error, 1)
			c.SaveAccount(s, domain.Some(domain.NewSecret("pw-real-test")), func(err error) { errc <- err })
			if err := <-errc; err != nil {
				t.Fatalf("save account: %v", err)
			}
			// registration fails with 503 (connection refused): observed in the PUBLISHED state
			waitFor(t, "registration failed 503", 20*time.Second, func() bool {
				for _, a := range c.Snapshot().State.Accounts {
					if a.Registration == domain.RegistrationFailed && a.LastSipStatus == 503 {
						return true
					}
				}
				return false
			})
			// the intents of the queue work against the real core
			hist := make(chan HistoryData, 1)
			c.HistoryReload(func(d HistoryData) { hist <- d })
			if d := <-hist; !d.Loaded || d.Total != 0 {
				t.Errorf("history %+v", d)
			}
			aud := make(chan AudioData, 1)
			c.AudioRead(func(d AudioData) { aud <- d })
			if d := <-aud; len(d.Devices) == 0 {
				t.Errorf("no audio devices with null audio: %+v", d)
			}
		} else {
			// the second life: the saved account and the password hint come back from the database and the preferences file
			if len(snap.State.Profiles) != 1 || snap.State.Profiles[0].ID() != accID || !snap.State.Profiles[0].PasswordRequired {
				t.Errorf("profiles after the restart: %+v", snap.State.Profiles)
			}
			errc := make(chan error, 1)
			c.DeleteAccount(accID, func(err error) { errc <- err })
			if err := <-errc; err != nil {
				t.Errorf("delete: %v", err)
			}
		}

		quitStart := time.Now()
		done := make(chan int, 1)
		c.RequestQuit(func(code int) { done <- code })
		select {
		case code := <-done:
			if code != 0 {
				t.Errorf("exit code %d", code)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("the shutdown of the real engine did not finish")
		}
		t.Logf("shutdown took %s", time.Since(quitStart).Round(time.Millisecond))
		assertOrder(t, c.Steps(), "engine-created", "pump-started", "store-started", "quit requested", "call lane drained", "slow lane drained", "store shutdown", "pump joined", "publisher stopped", "exit")
		if c.UIViolations() != 0 {
			t.Errorf("%d blocking calls on the UI goroutine", c.UIViolations())
		}
	}
	t.Run("first life", func(t *testing.T) { life(t, true) })
	t.Run("second life", func(t *testing.T) { life(t, false) })
	if violations != 0 {
		t.Errorf("%d UI violations", violations)
	}
	ui.close()
	leakCheck(t, base)
}
