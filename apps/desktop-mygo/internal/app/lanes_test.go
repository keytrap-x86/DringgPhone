package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
)

// Answer and Hang up must not wait behind a slow job (a credential prompt, a CSV import, a routing call): they run on the
// call lane. The time they take is MEASURED while the slow lane is blocked.
func TestAnswerAndHangUpCompleteWhileASlowJobIsBlocked(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	acc := h.registered("alice")
	h.incoming(31, acc)
	h.incoming(32, acc)

	release := h.blockSlowLane()
	defer release()
	// more slow work piles up behind the blocked job: none of it may delay a call operation
	for i := 0; i < 5; i++ {
		c.HistoryReload(nil)
	}
	start := time.Now()
	done := make(chan error, 2)
	c.Answer(31, func(err error) { done <- err })
	c.HangUp(32, func(err error) { done <- err })
	for i := 0; i < 2; i++ {
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("call operation: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("a call operation waited behind a slow job")
		}
	}
	took := time.Since(start)
	t.Logf("Answer + Hang up completed in %s while the slow lane was blocked (%d jobs waiting there)", took.Round(time.Millisecond), c.slow.Pending())
	if took > time.Second {
		t.Errorf("took %s", took)
	}
	if c.slow.Pending() < 5 {
		t.Errorf("the slow jobs did not pile up: %d", c.slow.Pending())
	}
	calls := h.fe.Calls()
	if !slices.Contains(calls, "answer:31") || !slices.Contains(calls, "hangUp:32") {
		t.Errorf("engine calls %v", calls)
	}
	release()
	h.quit()
}

// Each lane is strictly FIFO with one worker, and the two run concurrently (a job of one lane never runs on the other's
// goroutine).
// UI-040: pin Go FIFO per lane; unlike Rust there is no cross-lane global FIFO.
func TestLanesAreFIFOAndSeparate(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	var mu sync.Mutex
	var slow, call []int
	gids := map[string]map[uint64]bool{"slow": {}, "call": {}}
	for i := 0; i < 100; i++ {
		i := i
		c.Submit(func(*Env) { mu.Lock(); slow = append(slow, i); gids["slow"][goid()] = true; mu.Unlock() })
		c.SubmitCall(func(*CallEnv) { mu.Lock(); call = append(call, i); gids["call"][goid()] = true; mu.Unlock() })
	}
	waitFor(t, "both lanes to drain", 5*time.Second, func() bool { return c.slow.Idle() && c.calls.Idle() })
	mu.Lock()
	defer mu.Unlock()
	for name, got := range map[string][]int{"slow": slow, "call": call} {
		if len(got) != 100 {
			t.Fatalf("%s lane ran %d jobs", name, len(got))
		}
		for i, v := range got {
			if v != i {
				t.Fatalf("%s lane out of order at %d: %d", name, i, v)
			}
		}
		if len(gids[name]) != 1 {
			t.Errorf("%s lane used %d goroutines", name, len(gids[name]))
		}
	}
	for g := range gids["slow"] {
		if gids["call"][g] {
			t.Error("a goroutine served both lanes")
		}
	}
	h.quit()
}

// Operations on the same call keep their order (they share the call lane).
func TestOperationsOnTheSameCallKeepTheirOrder(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	acc := h.registered("alice")
	h.active(41, acc)
	release := h.blockSlowLane() // a blocked slow lane must not reorder anything
	defer release()
	c.ToggleMute(41, nil)
	c.SendDTMFTo(41, "5", nil)
	c.ToggleHold(41, nil)
	c.HangUp(41, nil)
	waitFor(t, "the hang up", 5*time.Second, func() bool { return slices.Contains(h.fe.Calls(), "hangUp:41") })
	var got []string
	for _, s := range h.fe.Calls() {
		if strings.HasSuffix(s, ":41") || strings.Contains(s, ":41:") {
			got = append(got, s)
		}
	}
	want := []string{"mute:41:true", "hold:41:true", "hangUp:41"}
	// DTMF only goes to the audio-focus call with active media: it may be refused, the order of the others is the point
	got = slices.DeleteFunc(got, func(s string) bool { return strings.HasPrefix(s, "dtmf") })
	if !slices.Equal(got, want) {
		t.Errorf("engine calls for call 41: %v, want %v", got, want)
	}
	release()
	h.quit()
}

// A call is refused, with a clear localised reason, while an account mutation for the chosen account is in flight on the
// slow lane; it works again when the mutation has finished.
func TestPlaceCallIsRefusedWhileAnAccountMutationIsInFlight(t *testing.T) {
	for _, lang := range []struct{ code, want string }{{"en", "An account change is in progress"}, {"fr", "Une modification de compte est en cours"}} {
		t.Run(lang.code, func(t *testing.T) {
			h := newHarness(t)
			c := h.up("--lang", lang.code)
			h.waitRunning()
			h.registered("alice")
			var profile domain.UUID
			for _, p := range c.Snapshot().State.Profiles {
				profile = p.ID()
			}
			release := h.fx.block("engine: SaveAccount")
			defer release()
			saved := make(chan error, 1)
			s := domain.NewStoredAccount(profile, "alice", "127.0.0.1:1")
			c.SaveAccount(s, domain.None[domain.Secret](), func(err error) { saved <- err })
			waitFor(t, "the mutation to be in flight", 5*time.Second, func() bool { return c.acct.busy(profile) })

			type res struct {
				id  domain.CallID
				err error
			}
			got := make(chan res, 1)
			c.PlaceCall("100", domain.Some(profile), func(id domain.CallID, err error) { got <- res{id, err} })
			select {
			case r := <-got:
				if !errors.Is(r.err, ErrAccountBusy) {
					t.Fatalf("PlaceCall during a mutation: %v", r.err)
				}
				p, ok := intents.Presentable(r.err)
				if !ok || !strings.Contains(p.Detail, lang.want) {
					t.Errorf("reason %+v, want %q", p, lang.want)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("the refusal waited behind the slow job")
			}
			// the unselected form (the first dialable account) is refused too
			c.PlaceCall("100", domain.None[domain.UUID](), func(id domain.CallID, err error) { got <- res{id, err} })
			if r := <-got; !errors.Is(r.err, ErrAccountBusy) {
				t.Errorf("PlaceCall without a selection: %v", r.err)
			}
			if calls := h.fe.Calls(); slices.ContainsFunc(calls, func(s string) bool { return strings.HasPrefix(s, "makeCall") }) {
				t.Errorf("a call reached the engine: %v", calls)
			}
			release()
			if err := <-saved; err != nil {
				t.Errorf("save: %v", err)
			}
			waitFor(t, "the mutation to end", 5*time.Second, func() bool { return !c.acct.busy(profile) })
			// the save re-added the account in the engine (a new engine id): register it again
			for _, p := range c.Snapshot().State.Profiles {
				if a, ok := p.EngineID.Get(); ok {
					h.pump.emit(domain.NewRegistrationEvent(a, domain.RegistrationRegistered, 200, "OK"))
				}
			}
			waitFor(t, "a dialable account again", 5*time.Second, func() bool { return len(c.Snapshot().State.DialableProfiles()) > 0 })
			c.PlaceCall("100", domain.Some(profile), func(id domain.CallID, err error) { got <- res{id, err} })
			if r := <-got; r.err != nil {
				t.Errorf("PlaceCall after the mutation: %v", r.err)
			}
			h.quit()
		})
	}
}

// The in-flight mark is set at SUBMIT and cleared even when the job is cancelled or panics.
func TestAccountMutationMarkIsClearedWhenTheJobIsCancelled(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	release := h.blockSlowLane()
	id := domain.UUIDFromUint64(0x77)
	c.DeleteAccount(id, nil)
	if !c.acct.busy(id) {
		t.Fatal("not marked at submit")
	}
	c.SetAccountEnabled(false, id, nil)
	release()
	waitFor(t, "the marks to clear", 5*time.Second, func() bool { return !c.acct.busy(id) })
	// cancelled by a closed queue: Abandon cancels what waits
	r2 := h.blockSlowLane()
	defer r2()
	c.DeleteAccount(id, nil)
	c.slow.Abandon()
	waitFor(t, "the cancelled job's mark to clear", 5*time.Second, func() bool { return !c.acct.busy(id) })
	r2()
	h.quit()
}

// Shutdown with a stuck slow job still shuts the engine down; a stuck CALL job too.
func TestShutdownWithAStuckLaneStillShutsTheEngineDown(t *testing.T) {
	for _, lane := range []string{"slow", "call"} {
		t.Run(lane, func(t *testing.T) {
			h := newHarness(t)
			c := h.up()
			h.waitRunning()
			stuck, started := make(chan struct{}), make(chan struct{})
			if lane == "slow" {
				c.Submit(func(*Env) { close(started); <-stuck })
			} else {
				c.SubmitCall(func(*CallEnv) { close(started); <-stuck })
			}
			<-started
			defer close(stuck)
			start := time.Now()
			if code := h.quit(); code != 0 {
				t.Errorf("exit %d", code)
			}
			t.Logf("quit with a stuck %s job took %s", lane, time.Since(start).Round(time.Millisecond))
			steps := c.Steps()
			if stepIndex(steps, lane+" lane drain (timed out)") < 0 {
				t.Errorf("no timed-out drain of the %s lane in %v", lane, steps)
			}
			if h.fe.ShutdownCount() != 1 || !h.pump.joined.Load() {
				t.Errorf("engine shutdown %d, pump joined %v", h.fe.ShutdownCount(), h.pump.joined.Load())
			}
			if time.Since(start) > 7*time.Second {
				t.Errorf("took %s", time.Since(start))
			}
		})
	}
}

// At the OS session end nothing is drained: a stuck job is abandoned, never waited for, and the engine is shut down FIRST,
// inside the documented budget.
func TestSessionEndWithAStuckJobShutsTheEngineDownImmediately(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	h.registered("alice")
	stuck, started := make(chan struct{}), make(chan struct{})
	c.Submit(func(*Env) { close(started); <-stuck }) // a stuck credential prompt
	<-started
	c.HistoryReload(nil) // waits behind it: cancelled
	defer close(stuck)
	start := time.Now()
	if !c.ShutdownSession(SessionShutdownBudget) {
		t.Fatal("the session shutdown did not finish in its budget")
	}
	took := time.Since(start)
	t.Logf("session end with a stuck slow job: %s (budget %s)", took.Round(time.Millisecond), SessionShutdownBudget)
	if took > 3*time.Second {
		t.Errorf("took %s: a stuck job was waited for", took)
	}
	steps := c.Steps()
	if i, j := stepIndex(steps, "slow lane abandoned"), stepIndex(steps, "store shutdown"); i < 0 || j < i || stepIndex(steps, "slow lane drain (timed out)") >= 0 {
		t.Errorf("steps %v", steps)
	}
	if h.fe.ShutdownCount() != 1 {
		t.Errorf("engine shutdown %d times", h.fe.ShutdownCount())
	}
}

// A start job that is still creating the engine when the session ends: the shutdown does not wait for it, and the engine it
// creates afterwards is shut down by the job itself (never leaked).
func TestEngineCreatedAfterTheShutdownIsNotLeaked(t *testing.T) {
	h := newHarness(t)
	release := h.fx.block("engine: create")
	defer release()
	c := h.up()
	waitFor(t, "the start job to reach the engine creation", 5*time.Second, func() bool { return h.created.Load() == 1 })
	start := time.Now()
	if !c.ShutdownSession(SessionShutdownBudget) {
		t.Fatal("no shutdown")
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("the shutdown waited for the engine creation: %s", time.Since(start))
	}
	if h.fe.ShutdownCount() != 0 {
		t.Fatalf("shutdown count %d before the engine existed", h.fe.ShutdownCount())
	}
	release()
	waitFor(t, "the late engine to be shut down", 5*time.Second, func() bool { return h.fe.ShutdownCount() == 1 })
	if stepIndex(c.Steps(), "engine-created after the shutdown: shut down") < 0 {
		t.Errorf("steps %v", c.Steps())
	}
}

// A stuck sink must not hold the shutdown: a wake-up subscriber that never returns, an instance server that never closes.
func TestShutdownWithStuckSinks(t *testing.T) {
	t.Run("a subscriber that never returns", func(t *testing.T) {
		h := newHarness(t)
		c := h.up()
		h.waitRunning()
		stuck := make(chan struct{})
		defer close(stuck)
		entered := make(chan struct{}, 1)
		c.Subscribe(func() {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-stuck
		})
		h.registered("alice") // wakes the subscriber
		<-entered
		start := time.Now()
		if code := h.quit(); code != 0 {
			t.Errorf("exit %d", code)
		}
		t.Logf("quit with a stuck subscriber: %s", time.Since(start).Round(time.Millisecond))
		if stepIndex(c.Steps(), "publisher stopped (timed out)") < 0 {
			t.Errorf("steps %v", c.Steps())
		}
		if h.fe.ShutdownCount() != 1 {
			t.Errorf("engine shutdown %d", h.fe.ShutdownCount())
		}
	})
	t.Run("an instance server that never closes, at the session end", func(t *testing.T) {
		h := newHarness(t)
		release := h.fx.block("instance: close")
		defer release()
		c := h.up()
		h.waitRunning()
		start := time.Now()
		if !c.ShutdownSession(SessionShutdownBudget) {
			t.Fatal("no shutdown")
		}
		t.Logf("session end with a stuck instance close: %s", time.Since(start).Round(time.Millisecond))
		if stepIndex(c.Steps(), "instance closed (timed out)") < 0 || h.fe.ShutdownCount() != 1 {
			t.Errorf("steps %v, engine shutdowns %d", c.Steps(), h.fe.ShutdownCount())
		}
		if time.Since(start) > 3*time.Second {
			t.Errorf("took %s", time.Since(start))
		}
	})
	t.Run("an engine shutdown that never returns", func(t *testing.T) {
		h := newHarness(t)
		release := h.fx.block("engine: shutdown")
		defer release()
		c := h.up("--no-os-integration")
		h.waitRunning()
		start := time.Now()
		if !c.ShutdownSession(SessionShutdownBudget) {
			t.Fatal("the shutdown did not end inside its budget")
		}
		if d := time.Since(start); d > SessionShutdownBudget {
			t.Errorf("took %s", d)
		}
		if stepIndex(c.Steps(), "store shutdown (timed out)") < 0 {
			t.Errorf("steps %v", c.Steps())
		}
	})
}

// The watchdog (exit code 3) shuts a created engine down first, bounded, and never hangs.
func TestWatchdogShutsTheEngineDownBeforeExiting(t *testing.T) {
	fire := func(t *testing.T, h *harness) (wd func()) {
		fired := make(chan func(), 4)
		h.deps.AfterFunc = func(d time.Duration, f func()) Timer {
			fired <- f
			return stopFunc(func() bool { return true })
		}
		h.up("--no-os-integration", "--watchdog", "9")
		select {
		case wd = <-fired:
		case <-time.After(2 * time.Second):
			t.Fatal("the watchdog was not armed")
		}
		return wd
	}
	t.Run("engine created: shut down before the exit", func(t *testing.T) {
		h := newHarness(t)
		wd := fire(t, h)
		h.waitRunning()
		wd()
		if code := <-h.exits; code != ExitWatchdog {
			t.Fatalf("exit %d", code)
		}
		if h.fe.ShutdownCount() != 1 {
			t.Errorf("engine shutdown %d times before the exit", h.fe.ShutdownCount())
		}
		if h.fx.list()[len(h.fx.list())-1] != "engine: shutdown" {
			t.Errorf("effects %v", h.fx.list())
		}
		h.quit() // the normal shutdown after it shuts nothing down twice
		if h.fe.ShutdownCount() != 1 {
			t.Errorf("engine shutdown %d times", h.fe.ShutdownCount())
		}
	})
	t.Run("engine stuck: the exit still comes", func(t *testing.T) {
		h := newHarness(t)
		release := h.fx.block("engine: shutdown")
		defer release()
		wd := fire(t, h)
		h.waitRunning()
		start := time.Now()
		go wd()
		select {
		case code := <-h.exits:
			if code != ExitWatchdog {
				t.Fatalf("exit %d", code)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the watchdog hung on the engine")
		}
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("the watchdog took %s", d)
		}
		release()
		h.quit()
	})
	t.Run("engine never created: nothing to shut down", func(t *testing.T) {
		h := newHarness(t)
		release := h.fx.block("engine: create")
		defer release()
		wd := fire(t, h)
		waitFor(t, "the creation to start", 5*time.Second, func() bool { return h.created.Load() == 1 })
		wd()
		if code := <-h.exits; code != ExitWatchdog {
			t.Fatalf("exit %d", code)
		}
		if h.fe.ShutdownCount() != 0 {
			t.Errorf("engine shutdown %d", h.fe.ShutdownCount())
		}
		release() // the late engine is shut down by the start job
		waitFor(t, "the late engine", 5*time.Second, func() bool { return h.fe.ShutdownCount() == 1 })
		h.quit()
	})
}

// A panic in the work of a job still calls done, with an error; Wait on the UI goroutine returns at once.
func TestPanicsAndWaitOnTheUIGoroutine(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	got := make(chan error, 1)
	Run(c, func(*Env) (int, error) { panic("boom") }, func(_ int, err error) { got <- err })
	if err := <-got; !errors.Is(err, ErrJobPanicked) {
		t.Errorf("Run panic: %v", err)
	}
	RunCall(c, func(*CallEnv) (int, error) { panic("boom") }, func(_ int, err error) { got <- err })
	if err := <-got; !errors.Is(err, ErrJobPanicked) {
		t.Errorf("RunCall panic: %v", err)
	}
	if _, err := Wait(c, 2*time.Second, func(*Env) (int, error) { panic("boom") }); !errors.Is(err, ErrJobPanicked) {
		t.Errorf("Wait panic: %v", err)
	}
	// the lane survives
	if v, err := Wait(c, 2*time.Second, func(*Env) (int, error) { return 7, nil }); err != nil || v != 7 {
		t.Errorf("after a panic: %v %v", v, err)
	}
	// Wait on the UI goroutine: an error at once, the work never runs
	ran := make(chan struct{}, 1)
	var werr error
	var took time.Duration
	h.ui.run(func() {
		start := time.Now()
		_, werr = Wait(c, 10*time.Second, func(*Env) (int, error) { ran <- struct{}{}; return 0, nil })
		took = time.Since(start)
		if _, err := WaitCall(c, 10*time.Second, func(*CallEnv) (int, error) { ran <- struct{}{}; return 0, nil }); !errors.Is(err, ErrWaitOnUI) {
			t.Errorf("WaitCall on the UI: %v", err)
		}
	})
	if !errors.Is(werr, ErrWaitOnUI) || took > time.Second || len(ran) != 0 {
		t.Errorf("Wait on the UI goroutine: %v after %s (ran %d)", werr, took, len(ran))
	}
	if c.UIViolations() == 0 {
		t.Error("the Wait on the UI goroutine was not counted as a violation")
	}
	h.violations.Store(0)
	h.quit()
	_ = fmt.Sprint
}
