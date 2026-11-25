package app

import (
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	appengine "dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/store"
	"dringgphone/desktop/internal/core/wiring"
	"dringgphone/desktop/internal/engine"
	"dringgphone/desktop/internal/platform/instance"
	"dringgphone/desktop/internal/realtime"
)

// UIHooks are the calls the core makes towards the screens. Every one may be called from ANY goroutine (a worker, an OS
// callback, the publisher): the implementation marshals to the UI goroutine itself (window.Update). All are optional.
type UIHooks struct {
	// Dispatch runs fn on the UI goroutine (async.Updater). nil: results are delivered on the goroutine that produced
	// them (the queue worker).
	Dispatch func(fn func())
	// ShowMain brings the main window forward, or opens it again (after close-to-tray).
	ShowMain func()
	// ShowCalls brings the call window (or the Calls view) forward.
	ShowCalls func()
	// OpenSettings opens the settings window (the pane is the last selected one).
	OpenSettings func()
	// ConfirmQuit asks the user to confirm a quit while `live` calls are running (the screens then call RequestQuit).
	ConfirmQuit func(live int)
	// PrefillDial puts a destination into the dial field. NEVER dials: the user always presses Call.
	PrefillDial func(destination string)
}

// Core is the headless application: identity, storage, engine, store, the serial command queue, the event pump, the
// realtime client and the OS integrations, assembled and ordered. It owns no window. The screens read Snapshot (woken
// by Subscribe) and run every blocking intent through Run or the named intents of intents.go.
//
// Threading, in one place:
//   - the UI goroutine never calls a blocking method: the store's intents, the models and the engine run on the queue
//     worker (Queue); results come back through UIHooks.Dispatch;
//   - Snapshot, State and Meta are cheap reads (no engine, no queue) and safe from any goroutine;
//   - Subscribe's wake functions run on the publisher goroutine, outside every lock of the store, and only ever
//     need to enqueue a redraw.
type Core struct {
	deps Deps
	opts Options
	boot *Boot
	log  *logger

	identity platform.AppIdentity
	loc      store.Locations
	locz     i18n.Localizer
	lang     *i18n.Language

	prefs     platform.Preferences
	appPrefs  *present.AppPreferences
	settings  *present.SettingsModel
	secrets   platform.SecretStore
	closeSec  func()
	deferred  *engine.DeferredEngine
	gateway   *appengine.GatewayEngine
	guarded   *guardedEngine
	store     *intents.Store
	engineOpt engine.Options
	queue     *Queue
	env       *Env
	realtime  RealtimeClient
	os        *osState
	trace     *tracer
	steps     *stepLog

	// engine lifecycle
	engMu    sync.Mutex
	bundle   *EngineBundle
	pumpOn   bool
	quitting atomic.Bool

	pub *publisher

	uiMu sync.Mutex
	ui   UIHooks
	// pendingShow / pendingPrefill: what arrived before the screens attached (launch links).
	pendingShow    bool
	pendingPrefill string

	unv      unverifiedSet
	resyncs  atomic.Int64
	lastSync atomic.Pointer[ResyncInfo]

	exitCode atomic.Int32
	quitMu   sync.Mutex
	quitCBs  []func(int)
	quitDone chan struct{}
	exited   atomic.Bool

	uiViolations atomic.Int64
	timers       timerSet

	// held from Boot
	stopWatchers  func()
	server        instance.Server
	watchdog      Timer
	mainShown     atomic.Bool
	audioArmed    atomic.Bool
	sessionEnding atomic.Bool
	audioRev      atomic.Uint64
}

// Env is what a queued job may touch: the store and every model that is NOT safe for concurrent use. Only code running
// on the queue (Run, Submit, the named intents) may use it.
type Env struct {
	Core     *Core
	Store    *intents.Store
	Contacts *contacts.ContactsModel
	// ContactsRepo is the file of the address book (its Path is protected from CSV export).
	ContactsRepo contacts.ContactsRepository
	DialPad      *intents.DialPadModel
	History      *intents.HistoryModel
	Audio        *intents.AudioDeviceModel
	Presence     *intents.ContactsPresence
	Supervised   *intents.SupervisedTransferModel
	Network      *intents.NetworkCoordinator
	// Prefs are the typed app preferences (appearance, tray, settings pane).
	Prefs    *present.AppPreferences
	Settings *present.SettingsModel
	// Realtime is nil without OS integration.
	Realtime RealtimeClient
	// Raw are the raw preferences and the identity (audio preference, hosted routing reservations).
	Raw      platform.Preferences
	Identity platform.AppIdentity
}

// Build is phase 2: the Core. It chooses the language, opens the preferences, builds the engine options, the contacts
// repository, the deferred engine, the trace sink, the credential store, the gateway engine with the hosted-route
// reservations, the store, the realtime client and the OS backends, in Rust's order. Nothing blocks on the engine here
// (the engine is created by Start on the queue worker). A failure ends the process: the caller prints it and exits 1
// (Build has released what Boot held).
func (b *Boot) Build() (*Core, error) {
	b.mu.Lock()
	if b.built {
		b.mu.Unlock()
		return nil, fmt.Errorf("app: Build called twice, or after Abort")
	}
	b.built = true
	b.mu.Unlock()
	d, o := b.deps, b.opts
	c := &Core{deps: d, opts: o, boot: b, log: b.log, identity: b.identity, loc: b.loc, steps: &stepLog{}, quitDone: make(chan struct{})}
	c.steps.add("identity")
	fail := func(err error) (*Core, error) {
		c.teardownPartial()
		return nil, err
	}

	// language
	override := o.Lang
	if override == "" {
		override, _ = d.Env(EnvLang)
	}
	var osLangs []string
	if d.OSLanguages != nil {
		osLangs = d.OSLanguages()
	}
	c.lang = i18n.ChooseLanguage(override, osLangs)
	c.locz = i18n.NewLocalizer(c.lang)
	c.log.printf("language %s (OS: %v)", c.lang.Code, osLangs)
	c.steps.add("language")

	// preferences: a file in the identity's config folder, or in memory when there is no config base
	if c.loc.HasConfig {
		fp := store.OpenFilePreferences(c.loc.ConfigDirectory)
		fp.SetErrorSink(func(m string) { c.log.printf("preferences: %s", m) })
		c.prefs = fp
	} else {
		c.prefs = platform.NewInMemoryPreferences()
	}
	c.appPrefs = present.NewAppPreferences(c.prefs, c.identity)
	c.settings = present.NewSettingsModel(c.appPrefs)
	c.steps.add("preferences")

	// engine options, contacts repository, deferred engine, trace sink
	dataBase := domain.None[string]()
	if c.loc.HasData {
		dataBase = domain.Some(c.loc.DataBase)
	}
	c.engineOpt = engine.NewOptions(c.identity, dataBase)
	c.engineOpt.NullAudio = o.NullAudio
	c.engineOpt.Loc = c.locz
	c.engineOpt.LibraryPath = d.LibraryPath
	c.engineOpt.OnError = func(err error) { c.log.printf("engine: %v", err) }
	if d.IsUIGoroutine != nil {
		c.engineOpt.AssertOffUI = func() { c.assertOffUI("engine call") }
	}
	var repo contacts.ContactsRepository = contacts.NewFileContactsRepositoryForIdentity(c.identity, c.loc.DataBase, c.loc.HasData)
	c.steps.add("engine-options")
	c.deferred = engine.NewDeferredEngineWith(appengine.NoEngine{Loc: c.locz})
	c.steps.add("deferred-engine")
	if o.Trace {
		c.trace = &tracer{w: d.Trace, now: d.Now, started: d.Started}
	}
	c.steps.add("trace")

	// credential store
	// The OS credential store only with OS integration: under --no-os-integration (and so --autopilot, and the tests) the
	// passwords live in memory and die with the process.
	if d.Secrets != nil && !o.NoOSIntegration {
		raw, closer, err := d.Secrets(c.identity, c.isUIFunc(), func(el time.Duration) {
			c.log.printf("the credential store is slow (%s): a system dialog may be waiting", el.Round(time.Second))
		})
		if err != nil {
			return fail(fmt.Errorf("credential store: %w", err))
		}
		c.secrets, c.closeSec = raw, closer
	} else {
		c.secrets = platform.NewInMemorySecretStore()
	}
	c.secrets = guardedSecrets{in: c.secrets, off: c.assertOffUI}
	c.steps.add("credentials")

	// gateway engine (hosted-route reservations from the preferences, then the route validator), guard, store
	c.gateway = appengine.NewGatewayEngine(c.deferred, realtime.Reservations(c.prefs.GetString(c.identity.PrefKey(realtime.HostedProfileIDsPref))))
	realtime.InstallValidator(c.gateway)
	c.guarded = &guardedEngine{in: c.gateway, off: c.assertOffUI, onGone: c.callGone}
	c.steps.add("gateway")
	c.store = wiring.NewStore(wiring.Config{Engine: c.guarded, Clock: d.Clock, Secrets: c.secrets, Prefs: c.prefs, Identity: c.identity, Loc: c.locz})
	c.steps.add("store")

	// the queue, the models, the publication of state
	c.queue = NewQueue(func(r any) { c.log.printf("a queued job panicked: %v", r) })
	c.env = &Env{
		Core: c, Store: c.store, Contacts: contacts.NewContactsModel(repo, d.IDs), ContactsRepo: repo,
		DialPad: intents.NewDialPadModel(c.store), History: intents.NewHistoryModel(), Audio: wiring.NewAudioDeviceModel(c.store),
		Presence: &intents.ContactsPresence{}, Supervised: &intents.SupervisedTransferModel{}, Network: intents.NewNetworkCoordinator(1.0),
		Prefs: c.appPrefs, Settings: c.settings, Raw: c.prefs, Identity: c.identity,
	}
	c.env.Network.Start()
	c.pub = newPublisher()
	c.store.Subscribe(c.onStoreChange)
	c.store.SubscribeEvents(c.onStoreEvent)
	go c.pub.run(c.react)
	c.steps.add("queue")

	// realtime client (OS integration only, as Rust)
	if !o.NoOSIntegration {
		factory := d.Realtime
		if factory == nil {
			factory = RealRealtime
		}
		rt, err := factory(realtime.Config{
			Store: c.store, Secrets: c.secrets, Routing: c.applyRoutes,
			Publish: func(realtime.View) { c.signalUI() }, QuietAfterStop: true,
		})
		if err != nil {
			c.log.printf("realtime unavailable: %v", err)
		} else {
			c.realtime = rt
			c.env.Realtime = rt
		}
		c.steps.add("realtime")
	}

	// OS backends or their disabled stand-ins
	c.os = newOSState(c)
	c.steps.add("os-backends")

	// launches that arrived before the core existed (the macOS launch URL)
	b.mu.Lock()
	b.core = c
	pending := b.pending
	b.pending = nil
	b.mu.Unlock()
	c.stopWatchers = b.stopURLs
	c.server, c.watchdog = b.server, b.watchdog
	for _, f := range pending {
		c.HandleForwarded(f)
	}
	return c, nil
}

// teardownPartial releases what a failed Build created, in reverse order. Safe at any point of Build.
func (c *Core) teardownPartial() {
	if c.realtime != nil {
		c.realtime.Stop()
	}
	if c.pub != nil {
		c.pub.close()
	}
	if c.queue != nil {
		c.queue.Close(time.Second)
	}
	if c.closeSec != nil {
		c.closeSec()
	}
	c.boot.releaseEarly()
}

// Start makes the application run: the OS integrations are armed and the engine is created on the queue worker,
// installed into the deferred engine, its event pump started, and the store started (saved accounts restored). The
// screens may open before any of that finishes: they show "starting" until the state says Running or Failed.
// Start returns at once; it never blocks on the engine.
func (c *Core) Start() {
	c.steps.add("start")
	if c.os != nil {
		// on the queue worker, before the engine: the factory may run a bounded system command and creating the tray
		// waits for the toolkit; neither belongs on the caller's (the UI) goroutine
		c.queue.Submit(c.os.start)
	}
	c.queue.Submit(c.startEngine)
	if c.opts.Autopilot != nil {
		// The scripted run needs the engine: it waits for it. UI probes of the Rust autopilot (clicking widgets) belong to
		// the screens lot.
		go func() {
			timing := c.deps.AutopilotTiming
			if timing == (AutopilotTiming{}) {
				timing = DefaultAutopilotTiming
			}
			ok := RunAutopilotWith(c, *c.opts.Autopilot, c.autopilotLog, timing)
			if !ok {
				c.exitCode.Store(ExitFailed)
			} else {
				c.exitCode.Store(ExitOK)
			}
			c.log.printf("AUTOPILOT done ok=%t; quitting", ok)
			c.RequestQuit(nil)
		}()
	}
	if after, ok := c.opts.ExitAfter.Get(); ok {
		c.timers.add(c.deps.AfterFunc(after, func() {
			c.log.printf("--exit-after: window visible=%t; quitting", c.mainShown.Load())
			c.RequestQuit(nil)
		}))
	}
}

// startEngine is the start job on the queue (Rust startup.rs): create, install, pump, Store.Start.
func (c *Core) startEngine() {
	if c.quitting.Load() {
		return
	}
	opts := c.engineOpt
	if c.deps.DNS != nil {
		opts.DNSServers = c.deps.DNS() // blocks on Windows: here, never before the window
	}
	bundle, err := c.deps.Engine(opts)
	if err != nil {
		c.steps.add("engine-failed")
		c.store.FailStart(presentableStart(c.locz, err))
		c.log.printf("the engine could not start: %v", err)
		return
	}
	c.steps.add("engine-created")
	c.engMu.Lock()
	c.bundle = &bundle
	c.engMu.Unlock()
	if c.exited.Load() {
		bundle.Client.Shutdown() // the shutdown gave up waiting for this job and has passed: do not leak the engine
		return
	}
	if !c.deferred.Set(bundle.Client) {
		c.log.printf("the engine was installed twice")
	}
	c.steps.add("engine-installed")
	if !bundle.Pump.Start(c.sink()) {
		c.steps.add("pump-refused")
		c.store.FailStart(domain.NewPresentableError(domain.FailedTitle(c.locz, i18n.ActionStartEngine), "the event pump could not start"))
		return
	}
	c.engMu.Lock()
	c.pumpOn = true
	c.engMu.Unlock()
	c.steps.add("pump-started")
	if c.quitting.Load() {
		return // a quit began meanwhile: Shutdown shuts the engine down
	}
	c.store.Start()
	c.steps.add("store-started")
	c.armAudio()
}

func presentableStart(loc i18n.Localizer, err error) domain.PresentableError {
	var se *engine.StartError
	if asStartError(err, &se) {
		return se.Presentable
	}
	return domain.NewPresentableError(domain.FailedTitle(loc, i18n.ActionStartEngine), err.Error())
}

// ---- observation ----

// Store is the intents store. Its read methods (State, Meta, Localizer, Clock) are cheap and safe from any goroutine;
// its mutating and blocking methods must only be called on the queue (through Run or the named intents).
func (c *Core) Store() *intents.Store { return c.store }

// Identity is the identity the process runs as.
func (c *Core) Identity() platform.AppIdentity { return c.identity }

// Locations are the data folders.
func (c *Core) Locations() store.Locations { return c.loc }

// Options are the parsed command line.
func (c *Core) Options() Options { return c.opts }

// Localizer is the language of every message.
func (c *Core) Localizer() i18n.Localizer { return c.locz }

// Language is the chosen language.
func (c *Core) Language() *i18n.Language { return c.lang }

// Steps is the ordered record of the start-up and shutdown steps (tests assert the order).
func (c *Core) Steps() []string { return c.steps.list() }

// Snapshot is everything the screens render from, taken now.
type Snapshot struct {
	// Revision increases with every publication.
	Revision uint64
	State    *state.AppState
	Meta     intents.Meta
	// Realtime is the hosted-presence view (zero without OS integration).
	Realtime realtime.View
	// Unverified are the calls whose state may be stale after an event loss (see Resync): keep them hang-up-able.
	Unverified map[domain.CallID]bool
	Tray       TrayStatus
	OS         OSStatus
	Quitting   bool
	// Resyncs counts the event-loss resyncs of this run.
	Resyncs int64
}

// Snapshot reads the current state. Cheap; safe from any goroutine.
func (c *Core) Snapshot() Snapshot {
	s := Snapshot{
		Revision: c.pub.revision.Load(), State: c.store.State(), Meta: c.store.Meta(), Unverified: c.unv.copyFor(),
		Quitting: c.quitting.Load(), Resyncs: c.resyncs.Load(), Tray: c.TrayStatus(), OS: c.OSStatus(),
	}
	if c.realtime != nil {
		s.Realtime = c.realtime.View()
	}
	return s
}

// Subscribe registers a wake-up: it is called (on the publisher goroutine, never under a lock of the store) after the
// state, the realtime view, the unverified set or the tray status changed, coalescing bursts. wake must only enqueue a
// redraw; read the new state with Snapshot afterwards. off unregisters (idempotent).
func (c *Core) Subscribe(wake func()) (off func()) { return c.pub.subscribe(wake) }

// SetUI attaches the screens' hooks. What arrived before (a launch link) is delivered now.
func (c *Core) SetUI(h UIHooks) {
	c.uiMu.Lock()
	c.ui = h
	show, prefill := c.pendingShow, c.pendingPrefill
	c.pendingShow, c.pendingPrefill = false, ""
	c.uiMu.Unlock()
	if show && h.ShowMain != nil {
		h.ShowMain()
	}
	if prefill != "" && h.PrefillDial != nil {
		h.PrefillDial(prefill)
	}
}

func (c *Core) uiHooks() UIHooks {
	c.uiMu.Lock()
	defer c.uiMu.Unlock()
	return c.ui
}

// deliver runs fn on the UI goroutine through the dispatcher, or inline when none is attached.
func (c *Core) deliver(fn func()) {
	if d := c.uiHooks().Dispatch; d != nil {
		d(fn)
		return
	}
	fn()
}

// ---- UI-goroutine guard ----

func (c *Core) isUIFunc() func() bool {
	if c.deps.IsUIGoroutine == nil {
		return nil
	}
	return c.deps.IsUIGoroutine
}

// assertOffUI is called at the entry of every blocking call: a call on the UI goroutine is a bug, found the first time
// it happens (and counted, so a test can assert none happened).
func (c *Core) assertOffUI(what string) {
	if c.deps.IsUIGoroutine != nil && c.deps.IsUIGoroutine() {
		c.uiViolations.Add(1)
		if c.deps.OnUIViolation != nil {
			c.deps.OnUIViolation(what)
		} else {
			fmt.Fprintf(os.Stderr, "[dringg] BUG: %s ran on the UI goroutine\n", what)
		}
	}
}

// UIViolations is the number of blocking calls that ran on the UI goroutine so far (must stay 0).
func (c *Core) UIViolations() int64 { return c.uiViolations.Load() }

// ---- exit code ----

// ExitCode is the process exit code the quit ends with: 0, or what the autopilot decided.
func (c *Core) ExitCode() int { return int(c.exitCode.Load()) }

// SetExitCode sets the exit code of the quit.
func (c *Core) SetExitCode(code int) { c.exitCode.Store(int32(code)) }

// ---- timers ----

// timerSet remembers the timers of the core so a shutdown stops them all.
type timerSet struct {
	mu     sync.Mutex
	timers []Timer
	closed bool
}

func (t *timerSet) add(x Timer) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		x.Stop()
		return
	}
	t.timers = append(t.timers, x)
}

func (t *timerSet) stopAll() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	for _, x := range t.timers {
		x.Stop()
	}
	t.timers = nil
}

// stepLog records the start-up and shutdown steps in order.
type stepLog struct {
	mu sync.Mutex
	s  []string
}

func (l *stepLog) add(step string) {
	l.mu.Lock()
	l.s = append(l.s, step)
	l.mu.Unlock()
}

func (l *stepLog) list() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.s...)
}
