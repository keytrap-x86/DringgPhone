package app

import (
	"io"
	"time"

	"dringgphone/desktop/internal/core/domain"
	appengine "dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/store"
	"dringgphone/desktop/internal/engine"
	"dringgphone/desktop/internal/platform/attention"
	"dringgphone/desktop/internal/platform/autostart"
	"dringgphone/desktop/internal/platform/instance"
	"dringgphone/desktop/internal/platform/keytone"
	"dringgphone/desktop/internal/platform/micaccess"
	"dringgphone/desktop/internal/platform/notify"
	"dringgphone/desktop/internal/platform/ringtone"
	"dringgphone/desktop/internal/platform/tray"
	"dringgphone/desktop/internal/platform/urlhandler"
	"dringgphone/desktop/internal/realtime"
)

// EnginePump is the part of engine.Pump the core uses (the real pump, or a test pump that lets the test deliver
// events and trigger Resync).
type EnginePump interface {
	// Start attaches the sink; false when it was refused (the engine is then shut down by the core).
	Start(sink engine.Sink) bool
	// Join waits for the pump goroutine after the engine was shut down; false on timeout.
	Join(timeout time.Duration) bool
}

// EngineBundle is a created engine and its event pump.
type EngineBundle struct {
	Client appengine.EngineClient
	Pump   EnginePump
}

// EngineFactory creates the engine. BLOCKING (about a second with the real core): the core calls it on the queue worker,
// never on the UI goroutine. A failure should be an *engine.StartError (its Presentable is shown by the views).
type EngineFactory func(opts engine.Options) (EngineBundle, error)

// RealEngine is the production EngineFactory: engine.Create.
func RealEngine(opts engine.Options) (EngineBundle, error) {
	c, err := engine.Create(opts)
	if err != nil {
		return EngineBundle{}, err
	}
	return EngineBundle{Client: c.Client, Pump: c.Pump}, nil
}

// RealtimeClient is the part of *realtime.Client the core uses.
type RealtimeClient interface {
	Stop()
	StopAndWithdraw()
	View() realtime.View
	Select(localID domain.UUID, mode realtime.SelectionMode) (realtime.View, error)
	Refresh()
	Done() <-chan struct{}
}

// RealtimeFactory starts the realtime client (production: realtime.StartChecked).
type RealtimeFactory func(realtime.Config) (RealtimeClient, error)

// RealRealtime is the production RealtimeFactory.
func RealRealtime(cfg realtime.Config) (RealtimeClient, error) {
	c, err := realtime.StartChecked(cfg)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// AudioPoller is the audio-hardware source that is armed only while needed (a live call or the Audio pane).
type AudioPoller interface {
	platform.AudioHardwareSource
	SetActive(active bool)
}

// Integrations is what the OS-facing part of the application is made of. The zero value is "nothing": every field is an
// interface or a function, so tests pass fakes and `--no-os-integration` passes nothing at all (the core does not even
// call the factory then). The production value is built by SystemIntegrations (system.go).
type Integrations struct {
	// NotifySurface shows system notifications; nil: none (the notification worker still runs over an "unavailable"
	// notifier, as Rust's UnavailableNotifier).
	NotifySurface notify.Surface
	// OS is the GOOS name deciding the notification authorisation model and the tray icon size ("" = the host's).
	OS string
	// TraySurface creates the tray icon; nil: no tray offered.
	TraySurface  tray.Surface
	TrayTemplate bool
	TrayHost     func() bool
	// Ringtone plays the custom ringtone; nil: none (the notification then plays its own sound).
	Ringtone ringtone.Backend
	// KeyTones plays the tone of a dial key while a number is dialled; nil: none (the setting is then not offered).
	KeyTones keytone.Player
	// AttentionWindow returns the main window for the incoming-call attention policy; nil: attention is a no-op.
	AttentionWindow func() attention.Window
	AttentionPolicy attention.Policy
	// Network, Wake and AudioHW are the OS sources; nil: not present.
	Network platform.NetworkPathSource
	Wake    platform.WakeSource
	AudioHW AudioPoller
	// Autostart and URLHandler are the registrars of the settings pane; nil: not offered. They are written ONLY on an
	// explicit user action (never at start-up).
	Autostart  autostart.Autostart
	URLHandler urlhandler.Registrar
	// Microphone probes the OS microphone privacy switches (read only, never a prompt); nil: Unknown. The core runs it on
	// the SLOW lane (at start, when the Audio pane is shown and when the audio devices reload).
	Microphone micaccess.Probe
}

// IntegrationContext is what an Integrations factory may need.
type IntegrationContext struct {
	Identity  platform.AppIdentity
	GOOS      string
	Locations store.Locations
	NullAudio bool
}

// SecretsHooks are the two notifications of a slow credential-store call (see Deps.SecretsHooks).
type SecretsHooks struct {
	OnSlow    func(elapsed time.Duration)
	OnSlowEnd func()
}

// Timer is a stoppable one-shot timer (time.AfterFunc).
type Timer interface{ Stop() bool }

// Deps is everything the application core takes from outside. Production fills it with SystemDeps (system.go); tests
// with fakes. Every field has a usable default for the pure parts (see withDefaults) except Engine, which a core
// cannot do without.
type Deps struct {
	// Process.
	Args    []string
	Env     LookupEnv
	GOOS    string
	Release bool
	Stdout  io.Writer
	Stderr  io.Writer
	// LogFile is where the journal is also written (see journal.go); "": in memory only. Production: dringg.log in the log
	// folder of the identity. The file is opened by Build, so only by the instance that runs.
	LogFile string
	// Started is the process start (the "[ 0.123s dringg]" stamps); Now the wall clock.
	Started time.Time
	Now     func() time.Time
	// Exit ends the process at once (watchdog). Production: os.Exit.
	Exit func(code int)
	// AfterFunc starts a stoppable timer (watchdog, exit-after, network coalescing poll). Default time.AfterFunc.
	AfterFunc func(d time.Duration, f func()) Timer
	// Clock is the application clock (default platform.SystemClock).
	Clock platform.Clock
	// IDs generates ids for contacts (default: random).
	IDs platform.IDGenerator

	// Identity and Locations override what the environment would give (tests: a development id and t.TempDir()).
	Identity  *platform.AppIdentity
	Locations *store.Locations

	// IsUIGoroutine reports whether the caller is the UI goroutine. It is the ONE injected predicate: it becomes
	// engine.Options.AssertOffUI, the credential store's OnUIGoroutine and the guard of every blocking call the core
	// makes. nil: never.
	IsUIGoroutine func() bool
	// OnUIViolation is told what blocking call ran on the UI goroutine (default: one line on stderr).
	OnUIViolation func(what string)

	// OSLanguages are the languages the OS prefers, most preferred first (production: mygo.App.PreferredLanguages, which
	// needs the running app; so the core is built inside App.WhenReady). nil: English unless overridden.
	OSLanguages func() []string

	// Instance creates the single-instance manager of an endpoint (default instance.NewManager).
	Instance func(ep instance.Endpoint) instance.Manager
	// Secrets creates the credential store; the core adds the UI guard around it. isUI is the injected predicate (the real
	// store also uses it as OnUIGoroutine); onSlow is told when a system dialog may be waiting. closer ends the store
	// (nil: nothing to close). nil factory: an in-memory store. This legacy form has no end notification: a slow call is only
	// logged and never published in Snapshot.SlowCall (use SecretsHooks for that).
	Secrets func(id platform.AppIdentity, isUI func() bool, onSlow func(time.Duration)) (platform.SecretStore, func(), error)
	// SecretsHooks is Secrets with both slow-call hooks; when it is set it is used instead of Secrets. OnSlow is told after
	// a few seconds that a call is still unanswered (a system dialog may be waiting), OnSlowEnd when that call returns.
	// The core publishes the pair as Snapshot.SlowCall. Neither carries a secret.
	SecretsHooks func(id platform.AppIdentity, isUI func() bool, h SecretsHooks) (platform.SecretStore, func(), error)
	// DNS discovers the system DNS servers (Windows; empty elsewhere). It blocks, so the core calls it inside the engine
	// start job, never before the window. Like Rust's EngineOptions::new it is used with and without OS integration (an
	// autopilot run on Windows needs SRV resolution as much as the app).
	DNS func() []string
	// Engine creates the engine (required).
	Engine EngineFactory
	// AppVersion returns the app's version (mygo.App.Version: mygo.json's version, linked into the build) for the SIP
	// User-Agent; nil or "": the engine's default.
	AppVersion func() string
	// LibraryPath is engine.Options.LibraryPath ("" = default).
	LibraryPath string
	// Trust is engine.Options.Trust: the TLS trust mode (zero: the system trust, the only production mode). Tests that
	// create the REAL core pass engine.TrustOff, so that the core never reads the operating system's trust store; a
	// release build ignores TrustOff.
	Trust engine.TrustMode
	// Realtime starts the realtime client; nil: realtime.StartChecked.
	Realtime RealtimeFactory
	// WatchOpenURLs feeds macOS Apple Event links (MyGo OnOpenURL) into sink and returns the function that stops it. It is
	// called in phase 1 (before the toolkit runs: MyGo only delivers the launch URL to a listener registered before Run)
	// and only with OS integration. nil: none.
	WatchOpenURLs func(sink func(instance.Forwarded)) (stop func())
	// Integrations builds the OS backends; nil: none. Not called under --no-os-integration.
	Integrations func(IntegrationContext) Integrations

	// AutopilotTiming overrides the waits of the scripted run (tests; zero: DefaultAutopilotTiming).
	AutopilotTiming AutopilotTiming
	// AutopilotUI is the native widget driver used by --autopilot. It must be
	// installed before Start; nil fails the run, with no API-only fallback.
	AutopilotUI AutopilotUI

	// Trace is where --trace lines go (default Stderr).
	Trace io.Writer
}

// withDefaults fills what can be defaulted without a decision.
func (d Deps) withDefaults() Deps {
	if d.Env == nil {
		d.Env = func(string) (string, bool) { return "", false }
	}
	if d.Stdout == nil {
		d.Stdout = io.Discard
	}
	if d.Stderr == nil {
		d.Stderr = io.Discard
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Started.IsZero() {
		d.Started = d.Now()
	}
	if d.AfterFunc == nil {
		d.AfterFunc = func(dur time.Duration, f func()) Timer { return time.AfterFunc(dur, f) }
	}
	if d.Clock == nil {
		d.Clock = platform.SystemClock{}
	}
	if d.IDs == nil {
		d.IDs = randomIDs{}
	}
	if d.Instance == nil {
		d.Instance = instance.NewManager
	}
	if d.Trace == nil {
		d.Trace = d.Stderr
	}
	if d.Exit == nil {
		d.Exit = func(int) {}
	}
	return d
}
