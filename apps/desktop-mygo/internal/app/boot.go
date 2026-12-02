package app

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/store"
	"dringgphone/desktop/internal/platform/instance"
)

// logger writes the always-on stderr lines of Rust `main`: `[ 0.123s dringg] ...`.
type logger struct {
	mu      sync.Mutex
	w       io.Writer
	now     func() time.Time
	started time.Time
	tag     string
	// j keeps every line for the Logs pane and the log file (nil: stderr only).
	j *journal
}

func (l *logger) printf(format string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now, msg := l.now(), cleanLogLine(fmt.Sprintf(format, a...))
	fmt.Fprintf(l.w, "[%6.3fs %s] %s\n", now.Sub(l.started).Seconds(), l.tag, msg)
	if l.j != nil {
		l.j.add(now, msg)
	}
}

// randomIDs is the production platform.IDGenerator (random UUIDs).
type randomIDs struct{}

func (randomIDs) NewUUID() domain.UUID {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("app: no randomness: " + err.Error()) // crypto/rand does not fail on supported systems
	}
	return domain.UUIDFromRandomBytes(b)
}

// Boot is the first phase of the start-up, everything that must happen before the UI toolkit runs and without needing
// it: identity, folders, the single-instance hand-off, the watchdog. A second launch ends here (BootResult.Exit).
// The second phase, Build, makes the Core; it needs the OS language, which MyGo only answers once it runs.
//
// Order (Rust `main`): arguments (Parse, by the caller) -> identity -> single instance -> watchdog; the language,
// preferences, engine options, contacts, deferred engine, trace, credential store, store, realtime, OS backends, engine
// start are Build and Start. DEVIATION: Rust chose the language first (it costs nothing there); here it needs the
// running toolkit, so it is chosen in Build, before anything that shows a string.
type Boot struct {
	deps     Deps
	opts     Options
	identity platform.AppIdentity
	loc      store.Locations
	log      *logger
	server   instance.Server
	stopURLs func()
	watchdog Timer

	mu      sync.Mutex
	core    *Core
	pending []instance.Forwarded
	built   bool
}

// BootResult is the outcome of NewBoot: a Boot to go on with, or the exit the process must make now.
type BootResult struct {
	Boot *Boot
	Exit bool
	Code int
	// Fatal is set when the process ends because of a failure the user must be told about even if nobody reads stderr (the
	// app was started from the Dock, the Start menu or a launcher): main.go shows it in a native message box when the
	// toolkit offers one without a window (mygo.Dialog.Error), after printing it on stderr. Code is ExitInstanceUnresponsive.
	Fatal *FatalNotice
}

// FatalNotice is a message for the user at the end of a failed start. English: the language is chosen later, in Build.
type FatalNotice struct{ Title, Message string }

// NewBoot runs phase 1 for the parsed options. It prints the always-on log lines and, for an unresponsive primary
// instance, an error. Safe to call from the main goroutine before the UI toolkit runs.
func NewBoot(d Deps, o Options) BootResult {
	d = d.withDefaults()
	b := &Boot{deps: d, opts: o, log: &logger{w: d.Stderr, now: d.Now, started: d.Started, tag: "dringg", j: &journal{}}}
	env := NormalizeEnv(d.Env)
	d.Env = env
	b.deps.Env = env
	if d.Identity != nil {
		b.identity = *d.Identity
	} else {
		b.identity = ResolveIdentity(env, d.Release)
	}
	if d.Locations != nil {
		b.loc = *d.Locations
	} else {
		b.loc = Locations(b.identity, d.GOOS, env)
	}
	b.log.printf("app id %s (null audio: %t, OS integration: %t)", b.identity.AppID(), o.NullAudio, !o.NoOSIntegration)
	if b.loc.HasData {
		b.log.printf("data folder %s", b.loc.DataDirectory)
	} else {
		b.log.printf("no data folder: the engine runs without a database")
	}

	// Single instance (before any window): a second launch hands its call links to the running one and exits.
	if !o.NoOSIntegration {
		switch r, err := b.acquireInstance(); {
		case err != nil && errors.Is(err, instance.ErrPrimaryUnresponsive):
			fmt.Fprintf(d.Stderr, "[dringg] %v\n", err)
			return BootResult{Exit: true, Code: ExitInstanceUnresponsive, Fatal: &FatalNotice{
				Title:   "DringgPhone is already running",
				Message: "Another DringgPhone is running but does not answer, so this launch was not started. Quit the other DringgPhone (or end its process) and open the app again.",
			}}
		case err != nil:
			b.log.printf("single instance unavailable: %v", err)
		case r.Role == instance.RoleForwarded:
			b.log.printf("another instance is running: launch forwarded to it; exiting")
			return BootResult{Exit: true, Code: ExitOK}
		case r.Role == instance.RolePrimary && r.Server != nil:
			b.server = r.Server
			b.server.Serve(b.deliver)
		}
		if d.WatchOpenURLs != nil {
			b.stopURLs = d.WatchOpenURLs(b.deliver)
		}
	}

	// Watchdog: end the process after N seconds whatever happens (exit code 3).
	if w, ok := o.Watchdog.Get(); ok {
		b.watchdog = d.AfterFunc(w, func() {
			fmt.Fprintf(d.Stderr, "watchdog: %d s elapsed, exiting\n", int64(w/time.Second))
			b.watchdogExit()
		})
	}
	return BootResult{Boot: b}
}

func (b *Boot) acquireInstance() (instance.Result, error) {
	dataDir := b.loc.DataDirectory
	if !b.loc.HasData {
		dataDir = b.identity.DataDirectory(os.TempDir())
	}
	ep, err := instance.EndpointFor(instance.EnvFromProcess(b.deps.GOOS, b.identity, dataDir, func(k string) (string, bool) { return b.deps.Env(k) }))
	if err != nil {
		return instance.Result{}, fmt.Errorf("%w: %v", instance.ErrSetupFailed, err)
	}
	return b.deps.Instance(ep).Acquire(instance.Forwarded{Links: b.opts.Links})
}

// deliver is the sink of the instance server and of the macOS open-URL watcher: it can run before the Core exists
// (the launch URL), so launches wait here until Build hands them over.
func (b *Boot) deliver(f instance.Forwarded) {
	b.mu.Lock()
	c := b.core
	if c == nil {
		b.pending = append(b.pending, f)
		if len(b.pending) > instance.MaxLinks {
			b.pending = b.pending[len(b.pending)-instance.MaxLinks:]
		}
	}
	b.mu.Unlock()
	if c != nil {
		c.HandleForwarded(f)
	}
}

// Identity is the identity the process runs as.
func (b *Boot) Identity() platform.AppIdentity { return b.identity }

// Options are the parsed options.
func (b *Boot) Options() Options { return b.opts }

// Locations are the data folders of the identity.
func (b *Boot) Locations() store.Locations { return b.loc }

// Abort releases what Boot holds when the process ends before a Core was built (the instance server, the URL watcher,
// the watchdog). Idempotent; Build hands these to the Core, after which Abort does nothing.
func (b *Boot) Abort() {
	b.mu.Lock()
	if b.built {
		b.mu.Unlock()
		return
	}
	b.built = true
	b.mu.Unlock()
	b.releaseEarly()
}

func (b *Boot) releaseEarly() {
	if b.watchdog != nil {
		b.watchdog.Stop()
	}
	if b.stopURLs != nil {
		b.stopURLs()
	}
	if b.server != nil {
		_ = b.server.Close()
	}
}

// watchdogExit is the end of the watchdog: when the engine was created it is shut down first (bounded to
// watchdogEngineBound, so the core is not killed in the middle of a database write), never when it was not created. The
// whole attempt is bounded by a second timer, whatever the engine or the lock does: the process always ends.
func (b *Boot) watchdogExit() {
	done := make(chan struct{})
	go func() {
		defer close(done)
		b.mu.Lock()
		c := b.core
		b.mu.Unlock()
		if c != nil {
			c.emergencyEngineShutdown(watchdogEngineBound)
		}
	}()
	t := time.NewTimer(watchdogEngineBound + 500*time.Millisecond)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
		fmt.Fprintln(b.deps.Stderr, "watchdog: the engine shutdown did not end in time; exiting anyway")
	}
	b.deps.Exit(ExitWatchdog)
}
