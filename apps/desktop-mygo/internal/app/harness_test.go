package app

import (
	"bytes"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	appengine "dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/store"
	"dringgphone/desktop/internal/engine"
	"dringgphone/desktop/internal/platform/attention"
	"dringgphone/desktop/internal/platform/autostart"
	"dringgphone/desktop/internal/platform/instance"
	"dringgphone/desktop/internal/platform/notify"
	"dringgphone/desktop/internal/platform/ringtone"
	"dringgphone/desktop/internal/platform/tray"
	"dringgphone/desktop/internal/platform/urlhandler"
	"dringgphone/desktop/internal/realtime"
)

// ---- helpers ----

// testID is the identity of every test: a development id that is neither production, nor the Rust development id, nor
// under the production id (the storage guard refuses those).
var testID = platform.NewAppIdentity(domain.Some("org.dringg.phone.mygo.test"))

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// goid is the id of the calling goroutine (the test's "UI goroutine" predicate compares it).
func goid() uint64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	s := strings.TrimPrefix(string(buf[:n]), "goroutine ")
	s, _, _ = strings.Cut(s, " ")
	id, _ := strconv.ParseUint(s, 10, 64)
	return id
}

// waitFor polls cond until it holds or the timeout expires.
func waitFor(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// goroutineBaseline is the number of goroutines now; leakCheck fails the test when, after the shutdown, more than the
// baseline remain for longer than the grace period (with the stacks of the extra ones).
func goroutineBaseline() int {
	runtime.GC()
	time.Sleep(20 * time.Millisecond)
	return runtime.NumGoroutine()
}

func leakCheck(t *testing.T, base int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > base {
		if time.Now().After(deadline) {
			buf := make([]byte, 1<<20)
			n := runtime.Stack(buf, true)
			t.Fatalf("goroutine leak: %d goroutines, %d before\n%s", runtime.NumGoroutine(), base, buf[:n])
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ---- the fake UI goroutine ----

// fakeUI is a stand-in UI loop: one goroutine that runs what is dispatched to it. isUI is the injected predicate.
type fakeUI struct {
	q     chan func()
	id    atomic.Uint64
	ready chan struct{}
	done  chan struct{}
	once  sync.Once

	mu        sync.Mutex
	prefilled []string
	showMain  int
	showCalls int
	settings  int
	confirms  []int
}

func newFakeUI() *fakeUI {
	u := &fakeUI{q: make(chan func(), 256), ready: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(u.done)
		u.id.Store(goid())
		close(u.ready)
		for f := range u.q {
			f()
		}
	}()
	<-u.ready
	return u
}

func (u *fakeUI) isUI() bool { return goid() == u.id.Load() }

// run executes fn on the UI goroutine and waits for it.
func (u *fakeUI) run(fn func()) {
	d := make(chan struct{})
	u.q <- func() { fn(); close(d) }
	<-d
}

func (u *fakeUI) close() { u.once.Do(func() { close(u.q) }); <-u.done }

func (u *fakeUI) hooks() UIHooks {
	return UIHooks{
		Dispatch:     func(fn func()) { u.q <- fn },
		ShowMain:     func() { u.mu.Lock(); u.showMain++; u.mu.Unlock() },
		ShowCalls:    func() { u.mu.Lock(); u.showCalls++; u.mu.Unlock() },
		OpenSettings: func() { u.mu.Lock(); u.settings++; u.mu.Unlock() },
		ConfirmQuit:  func(n int) { u.mu.Lock(); u.confirms = append(u.confirms, n); u.mu.Unlock() },
		PrefillDial:  func(s string) { u.mu.Lock(); u.prefilled = append(u.prefilled, s); u.mu.Unlock() },
	}
}

func (u *fakeUI) prefills() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.prefilled...)
}

// ---- fakes of the engine side ----

// fakePump is the pump of the fake engine: the test delivers events through it (the "pump goroutine" is the caller).
type fakePump struct {
	mu     sync.Mutex
	sink   engine.Sink
	on     bool
	refuse bool
	joined atomic.Bool
}

func (p *fakePump) Start(s engine.Sink) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.refuse {
		return false
	}
	p.sink, p.on = s, true
	return true
}
func (p *fakePump) Join(time.Duration) bool { p.joined.Store(true); return true }
func (p *fakePump) started() bool           { p.mu.Lock(); defer p.mu.Unlock(); return p.on }
func (p *fakePump) emit(e domain.Event) {
	p.mu.Lock()
	s := p.sink
	p.mu.Unlock()
	s.Event(e)
	if s.Observer != nil {
		s.Observer(e)
	}
}
func (p *fakePump) resync() {
	p.mu.Lock()
	s := p.sink
	p.mu.Unlock()
	s.Resync()
}

type fakeHW struct {
	mu      sync.Mutex
	cb      func()
	started bool
	active  []bool
}

func (f *fakeHW) Start(cb func()) { f.mu.Lock(); f.cb, f.started = cb, true; f.mu.Unlock() }
func (f *fakeHW) Stop()           { f.mu.Lock(); f.cb, f.started = nil, false; f.mu.Unlock() }
func (f *fakeHW) SetActive(a bool) {
	f.mu.Lock()
	f.active = append(f.active, a)
	f.mu.Unlock()
}
func (f *fakeHW) lastActive() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.active) > 0 && f.active[len(f.active)-1]
}

// fakeRealtime counts what the shutdown does to the realtime client.
type fakeRealtime struct {
	stops, withdraws atomic.Int32
	done             chan struct{}
	once             sync.Once
}

func (f *fakeRealtime) Stop()               { f.stops.Add(1) }
func (f *fakeRealtime) StopAndWithdraw()    { f.withdraws.Add(1); f.once.Do(func() { close(f.done) }) }
func (f *fakeRealtime) View() realtime.View { return realtime.View{} }
func (f *fakeRealtime) Select(domain.UUID, realtime.SelectionMode) (realtime.View, error) {
	return realtime.View{}, nil
}
func (f *fakeRealtime) Refresh()              {}
func (f *fakeRealtime) Done() <-chan struct{} { return f.done }

type fakeOS struct {
	notify  *notify.FakeSurface
	tray    *tray.FakeSurface
	ring    *ringtone.FakeBackend
	net     *platform.FakeNetworkPathSource
	wake    *platform.FakeWakeSource
	hw      *fakeHW
	auto    *autostart.Fake
	handler *urlhandler.Fake
	win     *attention.FakeWindow
}

func newFakeOS() *fakeOS {
	return &fakeOS{notify: &notify.FakeSurface{}, tray: &tray.FakeSurface{}, ring: &ringtone.FakeBackend{}, net: platform.NewFakeNetworkPathSource(),
		wake: platform.NewFakeWakeSource(), hw: &fakeHW{}, auto: autostart.NewFake(autostart.Disabled), handler: urlhandler.NewFake(urlhandler.Status{Kind: urlhandler.NotRegistered}),
		win: &attention.FakeWindow{Focusable: true}}
}

func (f *fakeOS) integrations(IntegrationContext) Integrations {
	return Integrations{
		NotifySurface: f.notify, OS: "linux", TraySurface: f.tray, TrayHost: func() bool { return true }, Ringtone: f.ring,
		AttentionWindow: func() attention.Window { return f.win }, Network: f.net, Wake: f.wake, AudioHW: f.hw,
		Autostart: f.auto, URLHandler: f.handler,
	}
}

// ---- the harness ----

type harness struct {
	t      *testing.T
	tmp    string
	fe     *appengine.FakeEngine
	pump   *fakePump
	ui     *fakeUI
	stderr *syncBuf
	stdout *syncBuf
	os     *fakeOS
	rt     *fakeRealtime
	mgr    *instance.FakeManager
	exits  chan int
	// createErr fails the engine factory; created counts its calls; opts keeps what it was asked for.
	createErr error
	created   atomic.Int32
	optsMu    sync.Mutex
	opts      []engine.Options

	violations atomic.Int32
	deps       Deps
	boot       *Boot
	core       *Core
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, tmp: t.TempDir(), fe: appengine.NewFakeEngine(), pump: &fakePump{}, ui: newFakeUI(), stderr: &syncBuf{}, stdout: &syncBuf{},
		os: newFakeOS(), rt: &fakeRealtime{done: make(chan struct{})}, mgr: instance.NewFakeManager(instance.RolePrimary, nil), exits: make(chan int, 4)}
	t.Cleanup(h.ui.close)
	h.fe.SetEventSink(func(e domain.Event) { h.pump.emit(e) })
	// XDG_RUNTIME_DIR: a short existing folder, so that the (fake) single-instance endpoint fits a socket path
	env := map[string]string{DataDirEnv: h.tmp, "HOME": h.tmp, "XDG_RUNTIME_DIR": "/tmp"}
	loc := store.ResolveLocations(testID, "linux", func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	id := testID
	h.deps = Deps{
		Args: nil, Env: func(k string) (string, bool) { v, ok := env[k]; return v, ok }, GOOS: "linux", Stdout: h.stdout, Stderr: h.stderr,
		Exit: func(code int) { h.exits <- code }, Identity: &id, Locations: &loc,
		IsUIGoroutine: h.ui.isUI, OnUIViolation: func(string) { h.violations.Add(1) },
		Instance: func(instance.Endpoint) instance.Manager { return h.mgr },
		Engine: func(o engine.Options) (EngineBundle, error) {
			h.created.Add(1)
			h.optsMu.Lock()
			h.opts = append(h.opts, o)
			h.optsMu.Unlock()
			if h.createErr != nil {
				return EngineBundle{}, h.createErr
			}
			return EngineBundle{Client: h.fe, Pump: h.pump}, nil
		},
		DNS:          func() []string { return []string{"192.0.2.53"} },
		Realtime:     func(realtime.Config) (RealtimeClient, error) { return h.rt, nil },
		Integrations: h.os.integrations,
	}
	return h
}

// bootWith parses args and runs phase 1.
func (h *harness) bootWith(args ...string) BootResult {
	h.t.Helper()
	p := Parse(args, h.deps.Env)
	if p.Exit {
		h.t.Fatalf("Parse asked to exit: %+v", p)
	}
	h.deps.Args = args
	return NewBoot(h.deps, p.Options)
}

// up boots, builds, attaches the UI and starts.
func (h *harness) up(args ...string) *Core {
	h.t.Helper()
	r := h.bootWith(args...)
	if r.Exit {
		h.t.Fatalf("boot ended: %d", r.Code)
	}
	h.boot = r.Boot
	c, err := r.Boot.Build()
	if err != nil {
		h.t.Fatal(err)
	}
	h.core = c
	c.SetUI(h.ui.hooks())
	c.Start()
	return c
}

func (h *harness) waitRunning() {
	h.t.Helper()
	waitFor(h.t, "the engine to run", 5*time.Second, func() bool { return h.core.Snapshot().State.Engine == state.EngineRunningStatus() })
}

// quit shuts down and waits (bounded), returning the exit code.
func (h *harness) quit() int {
	h.t.Helper()
	done := make(chan int, 1)
	h.core.RequestQuit(func(c int) { done <- c })
	select {
	case c := <-done:
		return c
	case <-time.After(20 * time.Second):
		h.t.Fatal("the shutdown did not finish")
		return -1
	}
}

// stepIndex is the position of the first step with this text, -1 when absent.
func stepIndex(steps []string, s string) int {
	for i, x := range steps {
		if x == s {
			return i
		}
	}
	return -1
}

// assertOrder fails unless every named step is present and in this order.
func assertOrder(t *testing.T, steps []string, want ...string) {
	t.Helper()
	last := -1
	for _, w := range want {
		i := stepIndex(steps, w)
		if i < 0 {
			t.Errorf("step %q is missing in %v", w, steps)
			return
		}
		if i < last {
			t.Errorf("step %q is out of order in %v", w, steps)
			return
		}
		last = i
	}
}

var errTest = errors.New("injected failure")

func (h *harness) saveAccount(user string) domain.UUID {
	h.t.Helper()
	id := domain.UUIDFromUint64(uint64(len(user)) + 0x1000)
	s := domain.NewStoredAccount(id, user, "127.0.0.1:1")
	ch := make(chan error, 1)
	h.core.SaveAccount(s, domain.Some(domain.NewSecret("pw")), func(err error) { ch <- err })
	if err := <-ch; err != nil {
		h.t.Fatalf("save account: %v", err)
	}
	return id
}

var _ = fmt.Sprintf

type (
	realtimeConfig  = realtime.Config
	contactsContact = contacts.Contact
)

// stopFunc is a Timer made of a function.
type stopFunc func() bool

func (f stopFunc) Stop() bool { return f() }

type snap2 = intents.PresenceSnapshot
