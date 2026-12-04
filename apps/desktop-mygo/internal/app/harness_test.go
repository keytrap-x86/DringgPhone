package app

import (
	"bytes"
	"errors"
	"fmt"
	"runtime"
	"slices"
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
	"dringgphone/desktop/internal/platform/keytone"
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

// ---- the side-effect log ----

// effects records what the FAKES saw (not what the core says about itself): the engine's creation and shutdown, the pump's
// start and join, the instance server's close, the sources' start and stop, the tray's creation and destruction, the
// realtime client's stop and withdrawal. Tests compare it with a literal list.
type effects struct {
	mu    sync.Mutex
	l     []string
	gates map[string]chan struct{}
	// goneCalls are the calls the fake engine no longer knows (Statistics answers NotFound for them).
	goneCalls map[domain.CallID]bool
}

func (e *effects) forget(c domain.CallID) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.goneCalls == nil {
		e.goneCalls = map[domain.CallID]bool{}
	}
	e.goneCalls[c] = true
}

// block makes the next arrivals at the named fake wait until the returned release function is called (a stuck job, a stuck
// sink). The name is the fake's side-effect name ("engine: shutdown", "engine: SaveAccount", "instance: close", ...).
func (e *effects) block(name string) (release func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.gates == nil {
		e.gates = map[string]chan struct{}{}
	}
	ch := make(chan struct{})
	e.gates[name] = ch
	var once sync.Once
	return func() { once.Do(func() { close(ch) }) }
}

// gate waits while name is blocked.
func (e *effects) gate(name string) {
	if e == nil {
		return
	}
	e.mu.Lock()
	ch := e.gates[name]
	e.mu.Unlock()
	if ch != nil {
		<-ch
	}
}

func (e *effects) add(s string) {
	if e == nil {
		return
	}
	e.mu.Lock()
	e.l = append(e.l, s)
	e.mu.Unlock()
}

func (e *effects) list() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.l...)
}

// without returns the list minus the given entries (the tray is created on its own goroutine: its position is not fixed).
func without(l []string, drop ...string) []string {
	var out []string
	for _, x := range l {
		if !slices.Contains(drop, x) {
			out = append(out, x)
		}
	}
	return out
}

// fxEngine records the engine's shutdown (the fake engine itself has a counter only).
type fxEngine struct {
	appengine.EngineClient
	fx *effects
}

func (e *fxEngine) Shutdown() {
	e.fx.add("engine: shutdown")
	e.fx.gate("engine: shutdown")
	e.EngineClient.Shutdown()
}

// AudioLevel forwards the optional level read of the engine behind (the embedded interface would hide it, as a wrapper that
// forgets it would in production).
func (e *fxEngine) AudioLevel(c domain.CallID) (float32, float32, error) {
	return appengine.ReadAudioLevel(e.EngineClient, c)
}

func (e *fxEngine) Statistics(c domain.CallID) (domain.CallStatistics, error) {
	if e.fx != nil {
		e.fx.mu.Lock()
		gone := e.fx.goneCalls[c]
		e.fx.mu.Unlock()
		if gone {
			return domain.CallStatistics{}, domain.NewEngineError(domain.ErrNotFound, "no such call")
		}
	}
	return e.EngineClient.Statistics(c)
}

func (e *fxEngine) SaveAccount(a domain.SavedAccount) (domain.UUID, error) {
	e.fx.gate("engine: SaveAccount")
	return e.EngineClient.SaveAccount(a)
}

type fxServer struct {
	instance.Server
	fx *effects
}

func (s fxServer) Close() error {
	s.fx.add("instance: close")
	s.fx.gate("instance: close")
	return s.Server.Close()
}

type fxManager struct {
	h  *harness
	fx *effects
}

func (m fxManager) Acquire(msg instance.Forwarded) (instance.Result, error) {
	r, err := m.h.mgr.Acquire(msg)
	if r.Server != nil {
		r.Server = fxServer{r.Server, m.fx}
	}
	return r, err
}

type fxHandle struct {
	tray.Handle
	fx *effects
}

func (h fxHandle) Destroy() { h.fx.add("tray: destroy"); h.Handle.Destroy() }

type fxTray struct {
	tray.Surface
	fx *effects
}

func (t fxTray) Create(icon []byte, template bool, tip string, e []tray.Entry, sel func(string)) (tray.Handle, error) {
	h, err := t.Surface.Create(icon, template, tip, e, sel)
	if err == nil {
		t.fx.add("tray: create")
		h = fxHandle{h, t.fx}
	}
	return h, err
}

type fxNet struct {
	platform.NetworkPathSource
	fx *effects
}

func (n fxNet) Start(cb func(platform.NetworkPathSnapshot)) {
	n.fx.add("network: start")
	n.NetworkPathSource.Start(cb)
}
func (n fxNet) Stop() { n.fx.add("network: stop"); n.NetworkPathSource.Stop() }

type fxWake struct {
	platform.WakeSource
	fx *effects
}

func (n fxWake) Start(cb func()) { n.fx.add("wake: start"); n.WakeSource.Start(cb) }
func (n fxWake) Stop()           { n.fx.add("wake: stop"); n.WakeSource.Stop() }

type fxRing struct {
	ringtone.Backend
	fx *effects
}

func (r fxRing) Stop() { r.fx.add("ringtone: stop"); r.Backend.Stop() }

// The wrapper keeps the sound library of the backend it wraps (the core finds it by a type assertion).
func (r fxRing) Preload() error                { return r.Backend.(ringtone.Library).Preload() }
func (r fxRing) SetCustom(d *ringtone.Decoded) { r.Backend.(ringtone.Library).SetCustom(d) }

// ---- fakes of the engine side ----

// fakePump is the pump of the fake engine: the test delivers events through it (the "pump goroutine" is the caller).
type fakePump struct {
	fx     *effects
	mu     sync.Mutex
	sink   engine.Sink
	on     bool
	refuse bool
	joined atomic.Bool
}

func (p *fakePump) Start(s engine.Sink) bool {
	p.fx.add("pump: start")
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.refuse {
		return false
	}
	p.sink, p.on = s, true
	return true
}
func (p *fakePump) Join(time.Duration) bool {
	p.fx.add("pump: join")
	p.joined.Store(true)
	return true
}
func (p *fakePump) started() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.on }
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
	fx      *effects
	mu      sync.Mutex
	cb      func()
	started bool
	active  []bool
}

func (f *fakeHW) Start(cb func()) {
	f.fx.add("audio-hw: start")
	f.mu.Lock()
	f.cb, f.started = cb, true
	f.mu.Unlock()
}
func (f *fakeHW) Stop() {
	f.fx.add("audio-hw: stop")
	f.mu.Lock()
	f.cb, f.started = nil, false
	f.mu.Unlock()
}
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
	fx               *effects
	stops, withdraws atomic.Int32
	done             chan struct{}
	once             sync.Once
}

func (f *fakeRealtime) Stop() { f.fx.add("realtime: stop"); f.stops.Add(1) }
func (f *fakeRealtime) StopAndWithdraw() {
	f.fx.add("realtime: withdraw")
	f.withdraws.Add(1)
	f.once.Do(func() { close(f.done) })
}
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
	keys    *keytone.Fake
	net     *platform.FakeNetworkPathSource
	wake    *platform.FakeWakeSource
	hw      *fakeHW
	auto    *autostart.Fake
	handler *urlhandler.Fake
	win     *attention.FakeWindow
}

func newFakeOS() *fakeOS {
	return &fakeOS{notify: &notify.FakeSurface{}, tray: &tray.FakeSurface{}, ring: &ringtone.FakeBackend{}, keys: &keytone.Fake{}, net: platform.NewFakeNetworkPathSource(),
		wake: platform.NewFakeWakeSource(), hw: &fakeHW{}, auto: autostart.NewFake(autostart.Disabled), handler: urlhandler.NewFake(urlhandler.Status{Kind: urlhandler.NotRegistered}),
		win: &attention.FakeWindow{Focusable: true}}
}

func (f *fakeOS) integrations(IntegrationContext) Integrations {
	return Integrations{
		NotifySurface: f.notify, OS: "linux", TraySurface: f.tray, TrayHost: func() bool { return true }, Ringtone: f.ring, KeyTones: f.keys,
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
	fx     *effects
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
	fx := &effects{}
	h := &harness{t: t, tmp: t.TempDir(), fe: appengine.NewFakeEngine(), pump: &fakePump{fx: fx}, ui: newFakeUI(), stderr: &syncBuf{}, stdout: &syncBuf{},
		os: newFakeOS(), rt: &fakeRealtime{fx: fx, done: make(chan struct{})}, mgr: instance.NewFakeManager(instance.RolePrimary, nil), exits: make(chan int, 4), fx: fx}
	h.os.hw.fx = fx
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
		Instance: func(instance.Endpoint) instance.Manager { return fxManager{h, fx} },
		Engine: func(o engine.Options) (EngineBundle, error) {
			h.created.Add(1)
			fx.add("engine: create")
			fx.gate("engine: create")
			h.optsMu.Lock()
			h.opts = append(h.opts, o)
			h.optsMu.Unlock()
			if h.createErr != nil {
				return EngineBundle{}, h.createErr
			}
			return EngineBundle{Client: &fxEngine{h.fe, fx}, Pump: h.pump}, nil
		},
		DNS:      func() []string { return []string{"192.0.2.53"} },
		Realtime: func(realtime.Config) (RealtimeClient, error) { return h.rt, nil },
		Integrations: func(ic IntegrationContext) Integrations {
			ig := h.os.integrations(ic)
			ig.TraySurface, ig.Network, ig.Wake, ig.Ringtone = fxTray{ig.TraySurface, fx}, fxNet{ig.Network, fx}, fxWake{ig.Wake, fx}, fxRing{ig.Ringtone, fx}
			return ig
		},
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

// registered saves an account, registers it and returns its engine id.
func (h *harness) registered(user string) domain.AccountID {
	h.t.Helper()
	h.saveAccount(user)
	var acc domain.AccountID
	for _, p := range h.core.Snapshot().State.Profiles {
		if p.Settings.Username == user {
			acc, _ = p.EngineID.Get()
		}
	}
	h.pump.emit(domain.NewRegistrationEvent(acc, domain.RegistrationRegistered, 200, "OK"))
	waitFor(h.t, "a dialable account", 5*time.Second, func() bool { return len(h.core.Snapshot().State.DialableProfiles()) > 0 })
	return acc
}

// incoming makes a ringing call appear.
func (h *harness) incoming(id domain.CallID, acc domain.AccountID) {
	h.pump.emit(domain.NewCallStateEvent(id, acc, domain.CallIncoming, domain.DirectionIncoming, "sip:bob@127.0.0.1", 0, ""))
	waitFor(h.t, "the call in the state", 5*time.Second, func() bool { _, ok := h.core.Snapshot().State.Calls[id]; return ok })
}

// active makes an active call appear.
func (h *harness) active(id domain.CallID, acc domain.AccountID) {
	h.pump.emit(domain.NewCallStateEvent(id, acc, domain.CallActive, domain.DirectionOutgoing, "sip:bob@127.0.0.1", 200, ""))
	waitFor(h.t, "the call in the state", 5*time.Second, func() bool { _, ok := h.core.Snapshot().State.Calls[id]; return ok })
}

// blockSlowLane occupies the slow lane with a job that waits for release.
func (h *harness) blockSlowLane() (release func()) {
	h.t.Helper()
	started, rel := make(chan struct{}), make(chan struct{})
	h.core.Submit(func(*Env) { close(started); <-rel })
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		h.t.Fatal("the slow lane did not start the blocking job")
	}
	var once sync.Once
	return func() { once.Do(func() { close(rel) }) }
}
