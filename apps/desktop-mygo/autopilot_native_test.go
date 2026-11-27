//go:build !mygo_noinspector

package main

import (
	"bytes"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/dringg-native-automation/testhost"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/automation"
	"dringgphone/desktop/internal/core/domain"
	appengine "dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/store"
	"dringgphone/desktop/internal/engine"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

type nativeScenarioLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *nativeScenarioLog) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}
func (b *nativeScenarioLog) String() string { b.mu.Lock(); defer b.mu.Unlock(); return b.b.String() }

// nativeScenarioPump delivers fake SIP events on its own goroutine, as the real core's pump does. It creates no SIP socket.
type nativeScenarioPump struct {
	mu      sync.Mutex
	events  chan domain.Event
	done    chan struct{}
	started bool
	closed  bool
}

func (p *nativeScenarioPump) Start(s engine.Sink) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.started {
		return false
	}
	p.started = true
	go func() {
		defer close(p.done)
		for ev := range p.events {
			s.Event(ev)
			if s.Observer != nil {
				s.Observer(ev)
			}
		}
	}()
	return true
}
func (p *nativeScenarioPump) emit(ev domain.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.events <- ev
	}
}
func (p *nativeScenarioPump) Join(budget time.Duration) bool {
	p.mu.Lock()
	if !p.started {
		p.mu.Unlock()
		return true
	}
	if !p.closed {
		p.closed = true
		close(p.events)
	}
	p.mu.Unlock()
	select {
	case <-p.done:
		return true
	case <-time.After(budget):
		return false
	}
}

type nativeScenarioCall struct {
	id      domain.CallID
	account domain.AccountID
}

type nativeScenarioEngine struct {
	*appengine.FakeEngine
	pump       *nativeScenarioPump
	isUI       func() bool
	violations atomic.Int32
	mu         sync.Mutex
	placed     []nativeScenarioCall
}

func (e *nativeScenarioEngine) checkUI() {
	if e.isUI() {
		e.violations.Add(1)
	}
}
func (e *nativeScenarioEngine) AddAccount(c domain.AccountConfiguration, p domain.Option[domain.Secret]) (domain.AccountID, error) {
	e.checkUI()
	return e.FakeEngine.AddAccount(c, p)
}
func (e *nativeScenarioEngine) SaveAccount(a domain.SavedAccount) (domain.UUID, error) {
	e.checkUI()
	return e.FakeEngine.SaveAccount(a)
}
func (e *nativeScenarioEngine) DeleteSavedAccount(id domain.UUID) error {
	e.checkUI()
	return e.FakeEngine.DeleteSavedAccount(id)
}
func (e *nativeScenarioEngine) MakeCall(account domain.AccountID, destination string) (domain.CallID, error) {
	e.checkUI()
	id, err := e.FakeEngine.MakeCall(account, destination)
	if err == nil {
		e.mu.Lock()
		e.placed = append(e.placed, nativeScenarioCall{id, account})
		e.mu.Unlock()
		e.pump.emit(domain.NewCallStateEvent(id, account, domain.CallActive, domain.DirectionOutgoing, "sip:100@pbx.invalid", 200, "OK"))
		e.pump.emit(domain.NewCallMediaEvent(id, domain.MediaActive, true, "PCMU/8000"))
	}
	return id, err
}
func (e *nativeScenarioEngine) HangUp(id domain.CallID) error {
	e.checkUI()
	if err := e.FakeEngine.HangUp(id); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, call := range e.placed {
		if call.id == id {
			e.pump.emit(domain.NewCallStateEvent(id, call.account, domain.CallEnded, domain.DirectionOutgoing, "sip:100@pbx.invalid", 200, "OK"))
		}
	}
	return nil
}
func (e *nativeScenarioEngine) Statistics(id domain.CallID) (domain.CallStatistics, error) {
	e.checkUI()
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, call := range e.placed {
		if call.id == id {
			return domain.CallStatistics{RxPackets: 120, TxPackets: 118}, nil
		}
	}
	return domain.CallStatistics{}, domain.NewEngineError(domain.ErrNotFound, "no such test call")
}

func nativeScenarioGoroutine() uint64 {
	var b [64]byte
	n := runtime.Stack(b[:], false)
	id, _, _ := strings.Cut(strings.TrimPrefix(string(b[:n]), "goroutine "), " ")
	v, _ := strconv.ParseUint(id, 10, 64)
	return v
}

// UI-257, UI-258, UI-259, UI-260: this runs the complete production widget scenario over the actual native windowHost and
// surface.Conn event path, with the same five-screen mount as main. Only the OS surface and SIP engine are memory fakes;
// there is no real platform window, network service, system credential access, production data or ui.Tester in this proof.
func TestNativeAutopilotDrivesTheFiveMountedScreens(t *testing.T) {
	for _, tc := range []struct {
		lang     string
		accounts int
	}{{"en", 1}, {"fr", 4}} {
		t.Run(fmt.Sprintf("%s-existing-%d", tc.lang, tc.accounts), func(t *testing.T) {
			runNativeAutopilotScreens(t, tc.lang, tc.accounts)
		})
	}
}

func runNativeAutopilotScreens(t *testing.T, lang string, existing int) {
	if err := tokens.RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	uiID := nativeScenarioGoroutine()
	id := platform.NewAppIdentity(domain.Some("org.dringg.phone.mygo.native-autopilot.test"))
	tmp := t.TempDir()
	env := func(key string) (string, bool) {
		if key == app.DataDirEnv || key == "HOME" {
			return tmp, true
		}
		return "", false
	}
	loc := store.ResolveLocations(id, runtime.GOOS, env)
	loc.HasConfig = false // preferences and credential state stay in memory
	var baseline []domain.SavedAccount
	for i := 0; i < existing; i++ {
		base := domain.NewSavedAccount(fmt.Sprintf("existing-%d", i), "existing.invalid")
		base.UUID = domain.Some(domain.UUIDFromUint64(uint64(0xE11 + i)))
		base.DisplayName = domain.Some(fmt.Sprintf("Existing account %d", i))
		baseline = append(baseline, base)
	}
	fe := appengine.NewFakeEngine()
	fe.SetPersistence(domain.PersistenceEnabled(loc.DatabasePath))
	fe.SeedSaved(baseline)
	pump := &nativeScenarioPump{events: make(chan domain.Event, 64), done: make(chan struct{})}
	fake := &nativeScenarioEngine{FakeEngine: fe, pump: pump, isUI: func() bool { return nativeScenarioGoroutine() == uiID }}
	var diagnostics nativeScenarioLog
	parsed := app.Parse([]string{"--null-audio", "--no-os-integration", "--lang", lang}, env)
	boot := app.NewBoot(app.Deps{Env: env, GOOS: runtime.GOOS, Identity: &id, Locations: &loc, Stderr: &diagnostics, Stdout: &diagnostics,
		Trust: engine.TrustOff, IsUIGoroutine: fake.isUI, DNS: func() []string { return nil },
		Engine: func(engine.Options) (app.EngineBundle, error) { return app.EngineBundle{Client: fake, Pump: pump}, nil }}, parsed.Options)
	if boot.Exit {
		t.Fatalf("test boot exited %d", boot.Code)
	}
	c, err := boot.Boot.Build()
	if err != nil {
		t.Fatal(err)
	}
	themes := theme.NewManager(&prefs.Memory{}, "", nil)
	root := mount(c, themes, kit.Darwin)
	var host *testhost.Host
	driver, err := automation.New(automation.Options{Post: func(fn func()) { host.Post(fn) }, WindowID: func() int {
		if host == nil {
			return 0
		}
		return host.Window().ID()
	}})
	if err != nil {
		t.Fatal(err)
	}
	root.SetProbes(driver.Probes())
	host = testhost.New(901, 1040, 800, root.View)
	root.Bind(host.Window())
	c.SetUI(root.Hooks(app.UIHooks{Dispatch: host.Post}))
	c.Start()
	registered := map[domain.AccountID]bool{}
	pumpUI := func() {
		for _, p := range c.Store().State().Profiles {
			if eid, known := p.EngineID.Get(); known && !registered[eid] {
				registered[eid] = true
				pump.emit(domain.NewRegistrationEvent(eid, domain.RegistrationRegistered, 200, "OK"))
			}
		}
		host.Pump()
	}
	t.Cleanup(func() {
		root.Unbind()
		c.RequestQuit(nil)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			host.Pump()
			select {
			case <-c.Done():
				driver.Close()
				host.Close()
				return
			default:
				time.Sleep(time.Millisecond)
			}
		}
		driver.Close()
		host.Close()
		t.Error("native scenario core did not shut down")
	})
	deadline := time.Now().Add(3 * time.Second)
	for len(c.Store().State().DialableProfiles()) != existing && time.Now().Before(deadline) {
		pumpUI()
		time.Sleep(time.Millisecond)
	}
	if len(c.Store().State().DialableProfiles()) != existing {
		t.Fatal("baseline saved account did not restore/register")
	}
	host.SetHidden(true) // all drawing/input remains the native host's out-of-sight path
	script := app.AutopilotScript{User: "1003", Server: "pbx.invalid", Destination: "100", Password: domain.NewSecret("native-password-distinct-824")}
	timing := app.AutopilotTiming{Engine: time.Second, Registered: time.Second, Active: time.Second, RTPSample: 5 * time.Millisecond,
		Ended: time.Second, Deleted: time.Second, Poll: 2 * time.Millisecond, Step: 2 * time.Second}
	result := make(chan bool, 1)
	go func() {
		result <- app.RunUIAutopilotWith(c, script, driver, func(f string, a ...any) { fmt.Fprintf(&diagnostics, f+"\n", a...) }, timing)
	}()
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		pumpUI()
		select {
		case ok := <-result:
			if !ok {
				t.Fatalf("native widget run failed: %s", diagnostics.String())
			}
			st := c.Store().State()
			if len(st.Profiles) != existing {
				t.Fatal("scenario deleted or kept the wrong account")
			}
			if saved := fe.Saved(); len(saved) != existing || !slices.Equal(saved, baseline) {
				t.Fatal("pre-existing saved account was changed")
			}
			configs := fe.AddedConfigs()
			if len(configs) != existing+1 || configs[existing].Username != script.User || configs[existing].Srtp != domain.SrtpMandatory || !configs[existing].SrtpAllowInsecureSignaling {
				t.Fatal("native fields/options did not reach the engine")
			}
			passwords := fe.Passwords()
			if len(passwords) != existing+1 || !domain.SecretOptionEqual(passwords[existing], domain.Some(script.Password)) {
				t.Fatal("native password input did not reach the engine")
			}
			if !slices.Contains(fe.Calls(), fmt.Sprintf("makeCall:%d:100", existing+1)) || !slices.Contains(fe.Calls(), "hangUp:10") {
				t.Fatalf("own-account call lifecycle missing: %v", fe.Calls())
			}
			if len(st.LiveCalls()) != 0 {
				t.Fatal("scenario left a live call")
			}
			if fake.violations.Load() != 0 || c.UIViolations() != 0 {
				t.Fatal("native widget handler blocked on core work")
			}
			if host.Window().IsFocused() {
				t.Fatal("native content input activated a hidden OS window")
			}
			if strings.Contains(diagnostics.String(), script.Password.Reveal()) || strings.Contains(fmt.Sprint(driver.Probes()), script.Password.Reveal()) {
				t.Fatal("native scenario diagnostics exposed the test credential")
			}
			return
		default:
			time.Sleep(time.Millisecond)
		}
	}
	t.Fatalf("native widget run exceeded its budget: %s", diagnostics.String())
}
