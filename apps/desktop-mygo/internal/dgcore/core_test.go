package dgcore

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"dringgphone/desktop/internal/coretest"
)

// These tests load the REAL core library (DRINGG_CORE_LIB, set by scripts/env.sh / make test).
// They skip when it is absent, unless DRINGG_REQUIRE_CORE=1 (make test/check), then they fail. Only one engine may exist per process (ADR 0009), so
// nothing here runs in parallel. Safety: null audio (no device opened), every path under
// t.TempDir(), no Keychain access (TLS is off, so no trust store is read), the only account
// points at 127.0.0.1:1 (connection refused at once, nothing leaves the machine).

func requireLib(t *testing.T) { t.Helper(); coretest.Require(t, DefaultPath, Load) }

type recorder struct {
	mu     sync.Mutex
	events []Event
	logs   []string
	notify chan struct{}
}

func newRecorder() *recorder { return &recorder{notify: make(chan struct{}, 1024)} }

func (r *recorder) onEvent(e Event) {
	r.mu.Lock()
	r.events = append(r.events, e)
	r.mu.Unlock()
	select {
	case r.notify <- struct{}{}:
	default:
	}
}
func (r *recorder) onLog(_ LogLevel, s string) {
	r.mu.Lock()
	r.logs = append(r.logs, s)
	r.mu.Unlock()
}
func (r *recorder) snapshot() ([]Event, []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Event(nil), r.events...), append([]string(nil), r.logs...)
}

func (r *recorder) waitFor(t *testing.T, what string, ok func([]Event) bool) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		ev, _ := r.snapshot()
		if ok(ev) {
			return
		}
		select {
		case <-r.notify:
		case <-time.After(20 * time.Millisecond):
		case <-deadline:
			t.Fatalf("timeout waiting for %s; events so far: %+v", what, ev)
		}
	}
}

func testConfig(t *testing.T, r *recorder) Config {
	return Config{UserAgent: "DringgPhone-gotest/1", LogLevel: LogDebug, NullAudio: true,
		DBPath: filepath.Join(t.TempDir(), "test.db"), OnEvent: r.onEvent, OnLog: r.onLog}
}

func TestLoadAndVersion(t *testing.T) {
	requireLib(t)
	if v := Version(); v == "" {
		t.Fatal("empty core version")
	} else {
		t.Logf("core version %q, abi %d", v, ABIVersion)
	}
	if got := api.abiVersion(); got != ABIVersion {
		t.Fatalf("dg_abi_version() = %d, binding expects %d", got, ABIVersion)
	}
	if err := Load("/nonexistent/other.dylib"); err == nil {
		t.Fatal("loading a second, different path must fail")
	}
}

func TestEngineEventsLogsAudioErrorsDestroy(t *testing.T) {
	requireLib(t)
	r := newRecorder()
	e, err := Create(testConfig(t, r))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Destroy() })

	// A second engine is refused by the core, with its detail text.
	if _, err := Create(testConfig(t, newRecorder())); err == nil {
		t.Fatal("second engine must fail")
	} else if ce, ok := err.(*Error); !ok || ce.Status != ErrAlreadyExists || ce.Message == "" {
		t.Fatalf("second engine error = %#v", err)
	} else {
		t.Logf("second create: %v", err)
	}

	// Audio device list (null audio: real list, nothing opened).
	devs, err := e.AudioDevices()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("audio devices: %d", len(devs))
	for _, d := range devs {
		t.Logf("  id=%d in=%d out=%d defIn=%v defOut=%v driver=%q name=%q", d.ID, d.InputChannels, d.OutputChannels,
			d.IsDefaultInput, d.IsDefaultOutput, d.Driver, d.Name)
		if d.Name == "" || d.Driver == "" {
			t.Errorf("device without name or driver: %+v", d)
		}
	}

	// Error path with the core's thread-local detail text.
	_, err = e.AccountAdd(AccountConfig{})
	ce, ok := err.(*Error)
	if !ok || ce.Status != ErrInvalidArg || ce.Message == "" {
		t.Fatalf("invalid account: %#v", err)
	}
	t.Logf("error path: %v", err)

	// Real events from the core thread: registration against a refused loopback port.
	id, err := e.AccountAdd(AccountConfig{Username: "bob", Domain: "127.0.0.1:1", Transport: TransportTCP, RegisterOnAdd: true})
	if err != nil || id <= 0 {
		t.Fatalf("AccountAdd: id=%d err=%v", id, err)
	}
	r.waitFor(t, "REG_STATE FAILED", func(ev []Event) bool {
		for _, x := range ev {
			if x.Type == EventRegState && x.AccountID == id && x.RegState == RegFailed {
				return true
			}
		}
		return false
	})
	ev, logs := r.snapshot()
	var states []RegState
	for _, x := range ev {
		if x.Type == EventRegState && x.AccountID == id {
			states = append(states, x.RegState)
			if x.RegState == RegFailed {
				t.Logf("REG_STATE FAILED sip_status=%d reason=%q", x.SIPStatus, x.Reason)
			}
		}
	}
	t.Logf("real events: %d, reg states for account %d: %v", len(ev), id, states)
	if len(states) < 2 || states[0] != RegInProgress {
		t.Errorf("reg states = %v, want IN_PROGRESS first then FAILED", states)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(logs) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		_, logs = r.snapshot()
	}
	if len(logs) == 0 {
		t.Fatal("no log line received")
	}
	t.Logf("log lines: %d, e.g. %q", len(logs), logs[0])
	for _, l := range logs {
		if strings.Contains(strings.ToLower(l), "password") && strings.Contains(l, "=") {
			t.Logf("note: log line mentions password: %q", l)
		}
	}
	if err := e.AccountRemove(id); err != nil {
		t.Fatal(err)
	}

	// The core's own struct_size on real events equals the Go mirror (96 bytes).
	if s := Stats(); s.EventsFromCore == 0 || s.EventSizeMismatches != 0 || s.LastEventStructSize != uint32(unsafe.Sizeof(cEvent{})) {
		t.Errorf("event struct_size: core reported %d (mirror %d), mismatches %d, events %d",
			s.LastEventStructSize, unsafe.Sizeof(cEvent{}), s.EventSizeMismatches, s.EventsFromCore)
	}

	// Destroy, then nothing reaches the consumer (events AND log lines), handlers are not
	// running, calls fail cleanly. After Destroy returns the delivery goroutines are joined,
	// so the recorded totals are final: they must not change at all.
	stats0 := Stats()
	if err := e.Destroy(); err != nil {
		t.Fatal(err)
	}
	statsD := Stats()
	before, beforeLogs := r.snapshot()
	time.Sleep(500 * time.Millisecond)
	after, afterLogs := r.snapshot()
	if len(after) != len(before) {
		t.Errorf("events after Destroy: %d -> %d", len(before), len(after))
	}
	if len(afterLogs) != len(beforeLogs) {
		t.Errorf("log lines after Destroy: %d -> %d", len(beforeLogs), len(afterLogs))
	}
	// Core side: counters are frozen after Destroy returned, and the stale-handle counter
	// stays 0 (the core fires nothing after dg_engine_destroy returns; see cbStale).
	s := Stats()
	if s.LiveEngines != 0 || s.EventsFromCore != statsD.EventsFromCore || s.LogsFromCore != statsD.LogsFromCore {
		t.Errorf("stats after destroy: %+v (right after Destroy %+v)", s, statsD)
	}
	if s.StaleCallbacks != stats0.StaleCallbacks {
		t.Errorf("stale callbacks %d -> %d, want unchanged (a conforming core fires none after destroy)", stats0.StaleCallbacks, s.StaleCallbacks)
	}
	if err := e.Destroy(); err != nil {
		t.Errorf("second Destroy: %v", err)
	}
	if _, err := e.AccountAdd(AccountConfig{Username: "x", Domain: "127.0.0.1:1"}); err != ErrDestroyed {
		t.Errorf("call after destroy: %v", err)
	}
	if e.DroppedEvents() != 0 || e.DroppedLogs() != 0 || e.HandlerPanics() != 0 {
		t.Errorf("unexpected loss: events %d logs %d panics %d", e.DroppedEvents(), e.DroppedLogs(), e.HandlerPanics())
	}
	t.Logf("events delivered %d, dropped %d, stale callbacks %d, last event struct_size %d",
		e.Delivered(), e.DroppedEvents(), s.StaleCallbacks, s.LastEventStructSize)
}

func TestDestroyFromHandlerIsRefused(t *testing.T) {
	requireLib(t)
	var e *Engine
	got := make(chan error, 1)
	var once sync.Once
	cfg := Config{NullAudio: true, DBPath: filepath.Join(t.TempDir(), "t.db"), OnEvent: func(Event) {
		once.Do(func() { got <- e.Destroy() })
	}}
	var err error
	e, err = Create(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Destroy()
	if _, err := e.AccountAdd(AccountConfig{Username: "bob", Domain: "127.0.0.1:1", Transport: TransportTCP, RegisterOnAdd: true}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-got:
		if err != ErrReentrantDestroy {
			t.Fatalf("Destroy from handler = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no event")
	}
}

// dg_last_error_message is thread-local: failing calls from many goroutines at once must each
// read their OWN detail text (LockOSThread around call + fetch).
func TestLastErrorIsPerThread(t *testing.T) {
	requireLib(t)
	r := newRecorder()
	e, err := Create(testConfig(t, r))
	if err != nil {
		t.Fatal(err)
	}
	defer e.Destroy()
	_, errA := e.AccountAdd(AccountConfig{})
	errB := e.AccountRemove(9999)
	a, ok1 := errA.(*Error)
	b, ok2 := errB.(*Error)
	if !ok1 || !ok2 || a.Message == "" || b.Message == "" || a.Message == b.Message {
		t.Fatalf("baselines: A=%#v B=%#v", errA, errB)
	}
	t.Logf("A: %v", errA)
	t.Logf("B: %v", errB)
	var wg sync.WaitGroup
	var bad sync.Map
	for g := 0; g < 32; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				if (g+i)%2 == 0 {
					_, err := e.AccountAdd(AccountConfig{})
					if x, ok := err.(*Error); !ok || x.Message != a.Message {
						bad.Store(fmt.Sprintf("A g%d i%d", g, i), err)
					}
				} else {
					err := e.AccountRemove(9999)
					if x, ok := err.(*Error); !ok || x.Message != b.Message {
						bad.Store(fmt.Sprintf("B g%d i%d", g, i), err)
					}
				}
			}
		}(g)
	}
	wg.Wait()
	n := 0
	bad.Range(func(k, v any) bool { n++; t.Errorf("%v: %v", k, v); return n < 5 })
}

func osThreads() int {
	switch runtime.GOOS {
	case "linux":
		b, err := os.ReadFile("/proc/self/status")
		if err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				if strings.HasPrefix(l, "Threads:") {
					n, _ := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(l, "Threads:")))
					return n
				}
			}
		}
	case "darwin":
		out, err := exec.Command("ps", "-M", "-p", strconv.Itoa(os.Getpid())).Output()
		if err == nil {
			return len(strings.Split(strings.TrimSpace(string(out)), "\n")) - 1
		}
	}
	return -1
}

func snapshotCounts() (goroutines, goThreadCreate, osThr int) {
	runtime.GC()
	time.Sleep(200 * time.Millisecond)
	return runtime.NumGoroutine(), pprof.Lookup("threadcreate").Count(), osThreads()
}

func TestCreateDestroy100Cycles(t *testing.T) {
	if testing.Short() {
		t.Skip("-short: skipping the ~105 s create/destroy cycle test (make test-short); make test/check run it")
	}
	requireLib(t)
	const cycles = 100
	g0, tc0, os0 := snapshotCounts()
	s0 := Stats()
	start := time.Now()
	var evs, logs int
	for i := 0; i < cycles; i++ {
		r := newRecorder()
		cfg := testConfig(t, r)
		if i%2 == 1 {
			cfg.DBPath = "" // both persistence on and off
		}
		e, err := Create(cfg)
		if err != nil {
			t.Fatalf("cycle %d: %v", i, err)
		}
		if i%10 == 0 { // some cycles produce real events
			id, err := e.AccountAdd(AccountConfig{Username: "bob", Domain: "127.0.0.1:1", Transport: TransportTCP, RegisterOnAdd: true})
			if err != nil {
				t.Fatal(err)
			}
			r.waitFor(t, "FAILED", func(ev []Event) bool {
				for _, x := range ev {
					if x.AccountID == id && x.RegState == RegFailed {
						return true
					}
				}
				return false
			})
		}
		if err := e.Destroy(); err != nil {
			t.Fatalf("cycle %d destroy: %v", i, err)
		}
		ev, lg := r.snapshot()
		evs += len(ev)
		logs += len(lg)
	}
	g1, tc1, os1 := snapshotCounts()
	s1 := Stats()
	t.Logf("%d cycles in %v: events %d, log lines %d, core callbacks events=%d logs=%d stale=%d",
		cycles, time.Since(start).Round(time.Millisecond), evs, logs,
		s1.EventsFromCore-s0.EventsFromCore, s1.LogsFromCore-s0.LogsFromCore, s1.StaleCallbacks-s0.StaleCallbacks)
	t.Logf("MEASURE goroutines %d -> %d | go threadcreate %d -> %d | OS threads %d -> %d | live engines %d",
		g0, g1, tc0, tc1, os0, os1, s1.LiveEngines)
	if g1 > g0 {
		t.Errorf("goroutines grew %d -> %d", g0, g1)
	}
	if s1.LiveEngines != 0 || s1.StaleCallbacks != s0.StaleCallbacks || s1.EventSizeMismatches != s0.EventSizeMismatches {
		t.Errorf("live=%d stale %d->%d size mismatches %d->%d", s1.LiveEngines, s0.StaleCallbacks, s1.StaleCallbacks,
			s0.EventSizeMismatches, s1.EventSizeMismatches)
	}
	if os0 >= 0 && os1 > os0+8 {
		t.Errorf("OS threads grew %d -> %d", os0, os1)
	}
	if tc1 > tc0+16 {
		t.Errorf("go thread creations grew %d -> %d", tc0, tc1)
	}
}
