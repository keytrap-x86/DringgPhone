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
	"dringgphone/desktop/internal/platform/keytone"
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
//   - the UI goroutine never calls a blocking method: the store's intents, the models and the engine run on the two lane
//     workers (lanes.go: the call lane and the slow lane); results come back through UIHooks.Dispatch;
//   - Snapshot, State and Meta are cheap reads (no engine, no queue) and safe from any goroutine;
//   - Subscribe's wake functions run on the publisher goroutine, outside every lock of the store, and only ever
//     need to enqueue a redraw.
type Core struct {
	deps Deps
	opts Options
	boot *Boot
	log  *logger
	// logsPane: Settings shows the Logs pane, so a new line redraws the screens.
	logsPane atomic.Bool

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
	// slow and calls are the two lanes (lanes.go); env belongs to the slow lane, cenv to the call lane.
	slow           *Queue
	calls          *Queue
	env            *Env
	cenv           *CallEnv
	acct           accountOps
	realtime       RealtimeClient
	directRecovery directRecoveryState
	os             *osState
	trace          *tracer
	steps          *stepLog

	// engine lifecycle. engineDownStarted is the hand-off between the shutdown and a start job that is still creating the
	// engine: whichever of the two sees the other's mark under engMu shuts the new engine down (it is never leaked).
	engMu             sync.Mutex
	bundle            *EngineBundle
	pumpOn            bool
	engineDownStarted bool
	quitting          atomic.Bool
	// A native UI autopilot call may use only its own temporary profile. A
	// queued call captures this constraint before it can be cleared on exit.
	autopilotMu      sync.Mutex
	autopilotProfile domain.Option[domain.UUID]

	pub *publisher

	uiMu sync.Mutex
	ui   UIHooks
	// pendingShow / pendingPrefill: what arrived before the screens attached (launch links).
	pendingShow    bool
	pendingPrefill string

	// publication: Snapshot is one consistent publication (State, Meta, Unverified, Tray, OS, ...) with a revision.
	pubMu   sync.Mutex
	snap    *Snapshot
	snapGen uint64

	// the 1 Hz wake while a displayed call duration runs (present.NeedsDurationTicker)
	tickMu    sync.Mutex
	tickTimer Timer
	tickOn    bool
	tickDone  bool

	// quit confirmation without a screen hook: see QuitConfirming
	quitPending atomic.Bool

	// keepRunning is the keep-running preference, readable from the UI goroutine without touching the preferences.
	keepRunning atomic.Bool
	// supPending coalesces the supervised-transfer reconcile jobs.
	supPending atomic.Bool
	// consult is the supervised transfer as the CALL lane last read it (refreshConsult), published in Snapshot.Consultation.
	consultMu sync.Mutex
	consult   domain.Option[intents.Consultation]
	// handoff is the call handoff's glue (handoff.go): gateway, published snapshot, deadline timer.
	handoff handoffGlue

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

	// published signals (signals.go)
	slowCall     slowCallTracker
	settingsPane atomic.Int32
	// voiceViz is the voice visualizer preference (present.VoiceVisualizer), readable from the UI goroutine without touching the preferences.
	voiceViz atomic.Int32
	// keyTones is the key tones preference (Snapshot.KeyTones); keyTonePlayer is the player once the OS integrations are built (nil
	// before that, without them and with null audio). Both are read by PlayKeyTone on the UI goroutine.
	keyTones      atomic.Bool
	keyTonePlayer atomic.Pointer[keytone.Player]
	// autoRecord and recordingFolder are the local call recording preferences (Snapshot.AutoRecord / Snapshot.RecordingFolder).
	autoRecord      atomic.Bool
	// compactMode is the compact layout density preference (Snapshot.CompactMode).
	compactMode     atomic.Bool
	recMu           sync.Mutex
	recordingFolder string
	autoRecorded    map[domain.CallID]bool
	// ringtone is Snapshot.Ringtone (see ringtone.go); nil: the built-in ringtone.
	ringtone     atomic.Pointer[RingtoneStatus]
	audioReloads atomic.Uint64
	presenceRev  atomic.Uint64
	nav          navMailbox
	dialMu       sync.Mutex
	dialSelected domain.Option[domain.UUID]
	quitAskMu    sync.Mutex
	quitAsker    func(proceed func()) bool
	quitAskGen   uint64
	// closeAsked: CloseRequested already had a yes from the quit asker for the close in progress (WindowClosed must not ask again).
	closeAsked atomic.Bool
}

// Env is what a job of the SLOW lane may touch: the store and the models that are NOT safe for concurrent use and are owned
// by the slow lane (see lanes.go; the call lane has CallEnv). Only code running on that lane (Run, Submit, Wait, the named
// intents) may use it.
type Env struct {
	Core     *Core
	Store    *intents.Store
	Contacts *contacts.ContactsModel
	// ContactsRepo is the file of the address book (its Path is protected from CSV export).
	ContactsRepo contacts.ContactsRepository
	History      *intents.HistoryModel
	Audio        *intents.AudioDeviceModel
	Presence     *intents.ContactsPresence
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
	// The journal wakes the screens only while the Logs pane shows it.
	wake := func() {
		if c.logsPane.Load() && c.pub != nil {
			c.signalUI()
		}
	}
	c.log.j.wake.Store(&wake)
	if d.LogFile != "" {
		if err := c.log.j.openFile(d.LogFile); err != nil {
			c.log.printf("the log file is unavailable, the journal stays in memory: %v", err)
		}
	}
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
	if d.AppVersion != nil {
		c.engineOpt.UserAgent = engine.UserAgentFor(d.AppVersion())
	}
	c.engineOpt.NullAudio = o.NullAudio
	c.engineOpt.Loc = c.locz
	c.engineOpt.LibraryPath = d.LibraryPath
	c.engineOpt.Trust = d.Trust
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
	if (d.Secrets != nil || d.SecretsHooks != nil) && !o.NoOSIntegration {
		hooks := SecretsHooks{
			OnSlow: func(el time.Duration) {
				c.slowCall.begin(SlowCallCredentialStore, d.Now().Add(-el))
				c.log.printf("the credential store is slow (%s): a system dialog may be waiting", el.Round(time.Second))
				c.signalUI()
			},
			OnSlowEnd: func() {
				c.slowCall.end()
				c.signalUI()
			},
		}
		var raw platform.SecretStore
		var closer func()
		var err error
		if d.SecretsHooks != nil {
			raw, closer, err = d.SecretsHooks(c.identity, c.isUIFunc(), hooks)
		} else {
			// the legacy factory has no end notification: publishing a begin would leave SlowCall active for good, so it only logs
			raw, closer, err = d.Secrets(c.identity, c.isUIFunc(), func(el time.Duration) {
				c.log.printf("the credential store is slow (%s): a system dialog may be waiting", el.Round(time.Second))
			})
		}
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
	onPanic := func(r any) { c.log.printf("a queued job panicked: %v", r) }
	c.slow, c.calls = NewQueue(onPanic), NewQueue(onPanic)
	c.env = &Env{
		Core: c, Store: c.store, Contacts: contacts.NewContactsModel(repo, d.IDs), ContactsRepo: repo,
		History: intents.NewHistoryModel(), Audio: wiring.NewAudioDeviceModel(c.store),
		Presence: &intents.ContactsPresence{}, Network: intents.NewNetworkCoordinator(1.0),
		Prefs: c.appPrefs, Settings: c.settings, Raw: c.prefs, Identity: c.identity,
	}
	c.cenv = &CallEnv{Core: c, Store: c.store, DialPad: intents.NewDialPadModel(c.store), Supervised: &intents.SupervisedTransferModel{}, Handoff: &intents.HandoffModel{}}
	c.cenv.Handoff.OnAnnounce = c.announceHandoff
	c.keepRunning.Store(c.appPrefs.KeepRunningInTray())
	c.settingsPane.Store(int32(c.appPrefs.SettingsPane()))
	c.voiceViz.Store(int32(c.appPrefs.VoiceVisualizer()))
	c.keyTones.Store(c.appPrefs.KeyTones())
	c.autoRecord.Store(c.appPrefs.AutoRecord())
	c.compactMode.Store(c.appPrefs.CompactMode())
	c.recordingFolder = c.appPrefs.RecordingFolder()
	c.env.Network.Start()
	c.pub = newPublisher()
	c.store.Subscribe(c.onStoreChange)
	c.store.SubscribeEvents(c.onStoreEvent)
	go c.pub.run(c.react, c.afterBatch)
	c.steps.add("queue")

	// realtime client (OS integration only, as Rust)
	if !o.NoOSIntegration {
		factory := d.Realtime
		if factory == nil {
			factory = RealRealtime
		}
		// The views arrive serialised. The error of a view is one of the fixed messages of the realtime package: the log says
		// when it changes, so a link that stays on "Reconnecting…" can be explained (the screens only show the chip).
		lastRealtimeError := ""
		rt, err := factory(realtime.Config{
			Store: c.store, Secrets: c.secrets, Routing: c.applyRoutes,
			Publish: func(v realtime.View) {
				if e := v.Error.UnwrapOr(""); e != lastRealtimeError {
					if lastRealtimeError = e; e == "" {
						c.log.printf("realtime: recovered")
					} else {
						c.log.printf("realtime: %s", e)
					}
				}
				c.signalUI()
			}, QuietAfterStop: true,
			DirectRecovery: c.observeDirectRecovery,
			Handoffs:       c.observeHandoffs,
			Diagnostics:    func(line string) { c.log.printf("realtime %s", line) },
		})
		if err != nil {
			c.log.printf("realtime unavailable: %v", err)
		} else {
			c.realtime = rt
			c.env.Realtime = rt
			c.handoff.gw, _ = rt.(HandoffGateway)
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
	defer c.log.j.closeFile(time.Second)
	if c.realtime != nil {
		c.realtime.Stop()
	}
	if c.pub != nil {
		c.pub.close(time.Second)
	}
	if c.calls != nil {
		c.calls.Close(time.Second)
	}
	if c.slow != nil {
		c.slow.Close(time.Second)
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
		c.slow.Submit(c.os.start)
	}
	c.slow.Submit(c.startEngine)
	if c.opts.Autopilot != nil {
		// The native scripted run drives the same painted widgets as the user.
		// It waits for the engine/window off the UI goroutine and requires its driver.
		go func() {
			timing := c.deps.AutopilotTiming
			if timing == (AutopilotTiming{}) {
				timing = DefaultAutopilotTiming
			}
			ok := RunUIAutopilotWith(c, *c.opts.Autopilot, c.deps.AutopilotUI, c.autopilotLog, timing)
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
	if c.engineDownStarted || c.exited.Load() {
		// the shutdown gave up waiting for this job (or was told not to wait) and is past the engine: it will not shut this
		// engine down, so this job does (the mark is read under engMu: exactly one side does it)
		c.engMu.Unlock()
		c.steps.add("engine-created after the shutdown: shut down")
		bundle.Client.Shutdown()
		return
	}
	c.bundle = &bundle
	c.engMu.Unlock()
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
	c.signalUI() // Start sets the TLS and persistence facts of the meta without a state change: publish them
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

// Snapshot is everything the screens render from: ONE publication, built in one step, with a revision. Its fields are
// shared with later readers of the same revision: treat the maps and the state as read-only.
type Snapshot struct {
	// Revision increases with every publication.
	Revision uint64
	State    *state.AppState
	Meta     intents.Meta
	// Realtime is the hosted-presence view (zero without OS integration).
	Realtime realtime.View
	// Unverified are the live calls whose state may be stale after an event loss (see Resync). A call is verified only by
	// an event that refreshes its state (a call-state event), never by media or DTMF events. Keep every unverified call
	// hang-up-able: the user may drop it with HangUp / DropUnverified, which tries the engine first (never only a local end).
	Unverified map[domain.CallID]bool
	Tray       TrayStatus
	OS         OSStatus
	Quitting   bool
	// QuitPending: a quit was asked for from the tray or the menu while calls are live and no ConfirmQuit hook is installed.
	// The screens ask "End N calls and quit?" and answer with ConfirmPendingQuit or CancelQuit (a second tray / menu quit
	// request also confirms). QuitLive is the number of live calls at publication.
	QuitPending bool
	QuitLive    int
	// Ticking: a live call shows a running duration; the core wakes the subscribers once a second while it is true
	// (present.NeedsDurationTicker), so the views redraw the duration without a timer of their own.
	Ticking bool
	// Resyncs counts the event-loss resyncs of this run.
	Resyncs int64
	// Now is the store's clock at the publication: the value the call durations of this snapshot are read against, so a
	// view never reads a second clock. While a duration is displayed the core publishes once a second (Ticking).
	Now domain.Timestamp
	// Consultation is the supervised transfer in progress (a consultation call made while the source call is held), a copy
	// owned by the snapshot. Its model belongs to the CALL lane: that lane re-reads it after every state change that
	// involves a call and after every supervised step, and publishes when it changed, so the value is at most one lane job
	// behind State (the phase is derived from the state the job read). None without a transfer.
	Consultation domain.Option[intents.Consultation]
	// Handoff is the call handoff of this device (source and incoming), as the CALL lane last read it; HandoffInputs what
	// the realtime client and the preferences know now. Use Core.HandoffAvailability for a call.
	Handoff       intents.HandoffSnapshot
	HandoffInputs intents.HandoffInputs
	// PickupCodes are the call pickup codes of the accounts that have one ("Pick up" on a ringing contact), by account.
	PickupCodes map[domain.UUID]string
	// PickupAlone holds the accounts whose pickup code is dialled alone, without the extension (a group pickup code).
	PickupAlone map[domain.UUID]bool

	// SlowCall is the credential-store call that has been unanswered for a few seconds (a system dialog may be waiting), set
	// and cleared by the core; the Settings hint follows it. Never holds a secret or an account name.
	SlowCall SlowCallStatus
	// AudioReloads changes whenever a reload of the audio-device model changed what it shows (the engine started, the devices
	// changed, a hot-plug poll found a change, or a screen's own AudioReload did; an identical reload does not). A screen
	// that shows the device lists re-reads them (AudioRead, which never changes it) when it moves. See signals.go.
	AudioReloads uint64
	// SettingsPane is the remembered settings pane and KeepRunning the keep-running-in-tray preference, as the core last
	// knows them (the values the preferences hold, updated at once by SetSettingsPane and SetKeepRunningInTray).
	SettingsPane present.SettingsPane
	KeepRunning  bool
	// VoiceViz is the voice visualizer preference as the core last knows it (updated at once by SetVoiceVisualizer).
	VoiceViz present.VoiceVisualizer
	// KeyTones is the key tones preference as the core last knows it (updated at once by SetKeyTones).
	KeyTones bool
	// AutoRecord is the auto-record calls preference (updated at once by SetAutoRecord).
	AutoRecord bool
	// CompactMode is the compact spacing preference (updated at once by SetCompactMode).
	CompactMode bool
	// RecordingFolder is the custom recordings directory (empty = DefaultRecordingsDir).
	RecordingFolder string
	// DefaultRecordingFolder is the default app-private recordings directory.
	DefaultRecordingFolder string
	// Ringtone is which incoming-call ringtone is in use (the built-in one, or the user's file).
	Ringtone RingtoneStatus
	// PresenceRevision changes whenever a presence event was applied to the contacts' presence model (a contact's availability
	// changed): the Contacts view re-reads PresenceSnapshot when it moves.
	PresenceRevision uint64
	// DialSelected is the account the Dial view says is selected (SetDialAccount; None until the view says), DialEffective the
	// account a call would use now: the selected one when it is dialable, else the first dialable one (None with none).
	DialSelected, DialEffective domain.Option[domain.UUID]
	// NavSeq counts the navigation requests posted with PostNavigation; a screen takes the pending one with TakeNavigation.
	NavSeq uint64
}

// Snapshot reads the current publication. Cheap when nothing changed; safe from any goroutine. If something changed since the
// last publication (a store change, a tray or OS status change, ...) a new one is built first, so a caller that just saw an
// effect (a step, a done callback) never reads an older state.
func (c *Core) Snapshot() Snapshot { return *c.publication() }

// publication returns the current publication, building a new one when the publisher's generation moved. The generation is
// read BEFORE the sources, so a change racing with the build is seen as newer by the next call.
func (c *Core) publication() *Snapshot {
	c.pubMu.Lock()
	defer c.pubMu.Unlock()
	gen := c.pub.gen.Load()
	if c.snap != nil && c.snapGen == gen {
		return c.snap
	}
	st := c.store.State()
	c.unv.prune(st)
	s := &Snapshot{
		Revision: c.pub.revision.Add(1), State: st, Meta: c.store.Meta(), Unverified: c.unv.copyFor(),
		Quitting: c.quitting.Load(), Resyncs: c.resyncs.Load(), Tray: c.TrayStatus(), OS: c.OSStatus(),
		Ticking: present.NeedsDurationTicker(st), Now: c.store.Clock().Now(),
		SlowCall: c.slowCall.status(), AudioReloads: c.audioReloads.Load(), SettingsPane: present.SettingsPane(c.settingsPane.Load()),
		KeepRunning: c.keepRunning.Load(), VoiceViz: present.VoiceVisualizer(c.voiceViz.Load()), KeyTones: c.keyTones.Load(), AutoRecord: c.autoRecord.Load(), CompactMode: c.compactMode.Load(), RecordingFolder: c.EffectiveRecordingsDir(), DefaultRecordingFolder: c.DefaultRecordingsDir(), Ringtone: c.ringtoneStatus(), PresenceRevision: c.presenceRev.Load(), NavSeq: c.nav.seq(),
	}
	s.DialSelected, s.DialEffective = c.dialAccounts(st)
	c.consultMu.Lock()
	s.Consultation = c.consult
	c.consultMu.Unlock()
	s.Handoff, s.HandoffInputs = c.handoff.published(), c.handoffInputs(st)
	s.PickupCodes = c.pickupCodes(st)
	s.PickupAlone = c.pickupAlone(st)
	if c.quitPending.Load() {
		s.QuitPending, s.QuitLive = true, DecideQuitWith(st, c.handoffLive()).Live
	}
	if c.realtime != nil {
		s.Realtime = c.realtime.View()
	}
	c.snap, c.snapGen = s, gen
	return s
}

// afterBatch runs on the publisher goroutine after every batch of changes, before the wake-ups: it publishes, arms or stops
// the 1 Hz tick, and drops a pending quit whose calls are gone.
func (c *Core) afterBatch() {
	s := c.publication()
	c.kickDirectRecovery()
	if s.QuitPending && s.QuitLive == 0 {
		if c.quitPending.CompareAndSwap(true, false) {
			c.signalUI()
		}
	}
	c.updateTick(s.Ticking && !c.quitting.Load())
}

// updateTick arms the single tick timer when a displayed duration runs and stops it when none does. The timer is replaced,
// never accumulated.
func (c *Core) updateTick(need bool) {
	c.tickMu.Lock()
	defer c.tickMu.Unlock()
	if c.tickDone {
		return
	}
	if !need {
		if c.tickTimer != nil {
			c.tickTimer.Stop()
			c.tickTimer = nil
		}
		c.tickOn = false
		return
	}
	if c.tickOn {
		return
	}
	c.tickOn = true
	c.tickTimer = c.deps.AfterFunc(time.Second, func() {
		c.tickMu.Lock()
		c.tickOn, c.tickTimer = false, nil
		done := c.tickDone
		c.tickMu.Unlock()
		if !done {
			c.pub.push(nil) // a wake-up: afterBatch publishes again and re-arms the tick while it is still needed
		}
	})
}

// stopTick ends the tick for good (shutdown).
func (c *Core) stopTick() {
	c.tickMu.Lock()
	defer c.tickMu.Unlock()
	c.tickDone = true
	if c.tickTimer != nil {
		c.tickTimer.Stop()
		c.tickTimer = nil
	}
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
	if c.quitting.Load() {
		return
	}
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

// deliver runs fn on the UI goroutine through the dispatcher; headless (no dispatcher attached) it runs on the goroutine
// that produced the result (a lane worker). main.go always installs a dispatcher that posts to the toolkit's main thread.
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
