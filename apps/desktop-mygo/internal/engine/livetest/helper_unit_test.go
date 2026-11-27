package livetest

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
)

const fatalHelperCase = "DRINGG_PARITY_LIVE_FATAL_CASE"

// TestParityLiveFatalHelper is entered only by the child process below. Both
// cases stop before any engine load, account, socket or trust-store operation.
func TestParityLiveFatalHelper(t *testing.T) {
	switch os.Getenv(fatalHelperCase) {
	case "password":
		start(t) // absent password is fatal before coretest.Require
	case "timeout":
		e := &env{t: t, st: state.NewAppState(), signal: make(chan struct{}, 1)}
		e.wait("headless-timeout", 0, func(*state.AppState) bool { return false })
	default:
		t.Skip("child-only fatal branch helper")
	}
}

// ENG-078, ENG-080: fatal password gate and bounded wait diagnostics can be
// checked in a child test binary without running either live SIP scenario.
func TestLiveHelpersReportMissingPasswordAndWaitTimeout(t *testing.T) {
	for _, tc := range []struct{ name, want string }{{"password", "EXT1003_PASSWORD (source test-accounts.env)"}, {"timeout", "[live] headless-timeout: timed out; calls ="}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestParityLiveFatalHelper$", "-test.count=1")
			for _, v := range os.Environ() {
				if !strings.HasPrefix(v, fatalHelperCase+"=") && !strings.HasPrefix(v, "DRINGG_IT_SERVER=") && !strings.HasPrefix(v, "EXT1003_PASSWORD=") {
					cmd.Env = append(cmd.Env, v)
				}
			}
			cmd.Env = append(cmd.Env, fatalHelperCase+"="+tc.name, "DRINGG_IT_SERVER=unused.invalid", "EXT1003_PASSWORD=")
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), tc.want) {
				t.Fatalf("fatal branch did not fail with its expected diagnostic: %s", out)
			}
		})
	}
}

// ENG-078 (gate only): an unset server skips before loading the engine or
// looking up a password. This is deliberately not execution of a live test.
func TestLiveGateSkipsBeforeEngineWithoutExplicitServer(t *testing.T) {
	skipped, returned := false, false
	t.Run("unset-server", func(t *testing.T) {
		t.Setenv("DRINGG_IT_SERVER", "")
		defer func() { skipped = t.Skipped() }()
		start(t)
		returned = true
	})
	if !skipped || returned {
		t.Fatal("unset live server reached engine startup")
	}
}

// ENG-080 (helper only): the live helper accepts an already-satisfied
// predicate and observes a later state event. No native engine/server is used.
func TestLiveWaitHelperObservesStateAndEventWake(t *testing.T) {
	e := &env{t: t, st: state.NewAppState(), signal: make(chan struct{}, 1)}
	e.wait("initial", 1, func(s *state.AppState) bool { return len(s.Calls) == 0 })
	updated := make(chan struct{})
	go func() {
		time.Sleep(time.Millisecond)
		e.mu.Lock()
		e.st = state.Reduce(e.st, domain.CallStateEvent{Call: 7, Account: 1, State: domain.CallActive}, 1000)
		e.mu.Unlock()
		e.signal <- struct{}{}
		close(updated)
	}()
	e.wait("event", 1, func(s *state.AppState) bool { return s.Calls[7].State == domain.CallActive })
	<-updated
}
