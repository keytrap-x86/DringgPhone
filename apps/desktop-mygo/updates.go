package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/platform/selfupdate"
	"dringgphone/desktop/internal/prefs"
)

// The application's updates: MyGo's signed self-updater (mygo.Updater, the feed and public key that `mygo build` puts in a
// build whose configuration has `updates`) behind internal/platform/selfupdate, shown by the app's own Settings section. No
// update window of the toolkit is used (its plugin is a web surface, refused by internal/noweb).

// mygoUpdater adapts mygo.Updater to selfupdate.Backend.
type mygoUpdater struct{}

// Enabled is MyGo's answer, and on Windows also "this is the installed copy": see installedCopy.
// The installed-copy rule comes first: MyGo's own check creates (and removes) a probe folder beside the executable, which a
// portable Windows copy must not do in whatever folder the user keeps it.
func (mygoUpdater) Enabled() bool {
	exe, err := os.Executable()
	if err != nil || !installedCopy(runtime.GOOS, exe, os.ReadFile) {
		return false
	}
	return mygo.Updater.Enabled()
}

// installedFileList is the list MyGo's installer and updater keep beside an installed app: the names of what the version
// installed, one a line (MyGo internal/update.FileList).
const installedFileList = ".mygo-files"

// installedCopy reports whether the executable at exe may update itself where it is. Only Windows is restricted: MyGo's
// Windows updater replaces the files of the executable's folder and restarts the same file name, which is right for the
// per-user install of the installer (the folder is the app's, its file list names the executable) and wrong for the single
// portable executable, which runs from any folder under any name: an update would put a second executable beside it, write
// its file list into the user's folder and keep restarting the old file. So on Windows the executable's own name must be in
// the file list beside it. Elsewhere MyGo's own rule (Enabled) decides. read is os.ReadFile.
func installedCopy(goos, exe string, read func(string) ([]byte, error)) bool {
	if goos != "windows" {
		return true
	}
	// The path is this process's own, in the separator of goos (a test passes Windows paths on any host).
	cut := strings.LastIndexAny(exe, `\/`)
	if cut < 0 || cut == len(exe)-1 {
		return false
	}
	dir, name := exe[:cut+1], exe[cut+1:]
	data, err := read(dir + installedFileList)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.EqualFold(strings.TrimRight(line, "\r"), name) {
			return true
		}
	}
	return false
}

func (mygoUpdater) Check(ctx context.Context) (selfupdate.Release, error) {
	up, err := mygo.Updater.Check(ctx)
	if err != nil || up == nil {
		return nil, err
	}
	return mygoRelease{up}, nil
}

type mygoRelease struct{ up *mygo.Update }

func (r mygoRelease) Version() string { return r.up.Version }
func (r mygoRelease) Notes() string   { return r.up.Notes }
func (r mygoRelease) Install(ctx context.Context, progress func(downloaded, total int64)) error {
	return r.up.Install(ctx, progress)
}

// updatePrefsFile is the file of the two update preferences, in this build's own user-data folder (configureStorage ran first).
const updatePrefsFile = "updates.json"

// newUpdates builds the update service of this process. Nothing runs until Start.
func newUpdates(post func(func())) *selfupdate.Service {
	var store selfupdate.KV
	if dir, err := mygo.App.Path(mygo.PathUserData); err == nil && dir != "" {
		store = prefs.NewStore(filepath.Join(dir, updatePrefsFile)) // touches no file until the service reads it, off the UI goroutine
	}
	return selfupdate.New(selfupdate.Options{Backend: mygoUpdater{}, Current: mygo.App.Version(), Store: store, KeyPrefix: "updates.", Post: post})
}

// restartCore is what a restart needs of the application core.
type restartCore interface {
	Quitting() bool
	Snapshot() app.Snapshot
	RequestQuit(onDone func(exit int))
}

// relaunchWait bounds the toolkit's relaunch quit: should a window or a listener hold it, the process still ends (the installed
// update then runs at the next launch).
const relaunchWait = 10 * time.Second

// appUpdates is the update flow as Settings sees it (settings.Updates): the service, and the restart into the installed version.
type appUpdates struct {
	*selfupdate.Service
	core restartCore
	// relaunch is set once a restart began; the exit of main.go then relaunches instead of only exiting.
	relaunch *atomic.Bool
}

// Restart quits through the core's normal shutdown (accounts unregistered, engine stopped) and starts the app again, which is
// then the installed version. UI goroutine. It does nothing while a call is live or a quit already runs: a restart never ends a
// call, and it never turns somebody else's quit into a relaunch.
func (u appUpdates) Restart() {
	if u.core.Quitting() || u.Status().Phase != selfupdate.Ready {
		return
	}
	if s := u.core.Snapshot(); app.DecideQuitWith(s.State, s.Handoff.Source.IsSome() && !s.Handoff.Source.Unwrap().Phase.IsFinal()).Confirm {
		return
	}
	u.relaunch.Store(true)
	u.core.RequestQuit(nil)
}

// relaunchArgs are the arguments of the instance a restart starts, from those of this launch: the choices that describe the
// run (--null-audio, --trace, --lang) are kept; how this launch was opened is not (--start-in-tray, the login item's own
// argument, a call link, --exit-after, --watchdog): the user pressed Restart in a window and gets a window. Never empty (the
// toolkit replays this launch's arguments when it is given none): app.RelaunchedFlag comes first.
func relaunchArgs(args []string) []string {
	out := []string{app.RelaunchedFlag}
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--null-audio", "--trace":
			out = append(out, a)
		case "--lang":
			if i+1 < len(args) {
				out = append(out, a, args[i+1])
				i++
			}
		case "--autopilot", "--watchdog", "--exit-after":
			i++ // dropped with its value
		}
	}
	return out
}

// startupRelaunchArgs are the arguments of the instance that the launch itself starts after it installed an update before its
// engine: the launch goes on in the new version exactly as it was opened (in the tray, with its call link, with its choices),
// so every argument is kept. app.RelaunchedFlag comes first (once): the new instance never restarts by itself again.
func startupRelaunchArgs(args []string) []string {
	out := []string{app.RelaunchedFlag}
	for _, a := range args {
		if a != app.RelaunchedFlag {
			out = append(out, a)
		}
	}
	return out
}

// The bounds of what a launch waits for the update flow before it starts the engine and opens its window. A feed that does not
// answer (no network yet, a network without Internet access) costs the launch startCheckHold at most; a download that crawls,
// startInstallHold. Past them the app starts, and the flow goes on behind it: the update it installs then applies at the next
// start, or when the user restarts from Settings.
const (
	startCheckHold   = 5 * time.Second
	startInstallHold = 30 * time.Second
)

// startUpdates is what holdStart needs of the update flow.
type startUpdates interface {
	Status() selfupdate.Status
	Subscribe(fn func(selfupdate.Status)) (off func())
}

// startHold is the launch as holdStart drives it. Everything runs on the UI goroutine.
type startHold struct {
	// Relaunched: this instance was started after an update (it never waits and never restarts by itself: no loop).
	Relaunched bool
	// After runs f on the UI goroutine after d and returns what cancels it.
	After func(d time.Duration, f func()) (stop func())
	// Proceed starts the app (engine, window); Restart quits and starts the installed version. Exactly one is called, once.
	Proceed, Restart func()
	// CheckHold and InstallHold bound the wait: before a download began, and from its beginning.
	CheckHold, InstallHold time.Duration
}

// holdStart keeps the launch back until the update flow has answered (selfupdate.Status.StartupStep): the update found at start
// is installed BEFORE the engine exists, so the restart into it costs no registration and can end no call. It calls Proceed when
// there is nothing to wait for or the wait ran out, Restart when the update is installed. UI goroutine; the subscription must
// deliver on it too (the service's Post). Call it before the service's Start.
func holdStart(u startUpdates, h startHold) {
	if h.Relaunched {
		h.Proceed()
		return
	}
	done, downloading := false, false
	var off, stop func()
	finish := func(restart bool) {
		if done {
			return
		}
		done = true
		if stop != nil {
			stop()
		}
		if off != nil {
			off()
		}
		if restart {
			h.Restart()
		} else {
			h.Proceed()
		}
	}
	arm := func(d time.Duration) {
		if stop != nil {
			stop()
		}
		stop = h.After(d, func() { finish(false) })
	}
	on := func(st selfupdate.Status) {
		if done {
			return
		}
		switch st.StartupStep() {
		case selfupdate.StartupProceed:
			finish(false)
		case selfupdate.StartupRestart:
			finish(true)
		default:
			if st.Phase == selfupdate.Downloading && !downloading {
				downloading = true
				arm(h.InstallHold)
			}
		}
	}
	arm(h.CheckHold)
	off = u.Subscribe(on)
	on(u.Status())
}

// launchCore is what the launch needs of the application core.
type launchCore interface {
	Quitting() bool
	Start()
	RequestQuit(onDone func(exit int))
}

// launch is the start of this process once the screens are attached (main.go): the engine starts when the update flow let it
// (holdStart calls Start or Restart), and the first window opens once BOTH the engine was started and the saved appearance is
// applied. Nothing starts and nothing opens after a quit began, and a quit that somebody else began never becomes a relaunch.
// UI goroutine only.
type launch struct {
	core launchCore
	// open opens the first window (or starts in the tray); called once at most.
	open func()
	// relaunch and startRelaunch are set when Restart began the quit: the exit then relaunches, with the launch's own arguments.
	relaunch, startRelaunch *atomic.Bool

	appearanceReady, started, opened bool
}

// AppearanceReady: the saved appearance is applied (or its wait ran out).
func (l *launch) AppearanceReady() {
	l.appearanceReady = true
	l.tryOpen()
}

// Start starts the engine and lets the window open (holdStart's Proceed).
func (l *launch) Start() {
	if l.started {
		return
	}
	l.started = true
	if l.core.Quitting() {
		return
	}
	l.core.Start() // returns at once: the engine is created on the queue worker
	l.tryOpen()
}

// Restart quits through the core and has the exit start the installed version (holdStart's Restart). The engine never
// started: there is no call to end and nothing registered.
func (l *launch) Restart() {
	if l.started || l.core.Quitting() {
		return
	}
	l.started = true // nothing starts or opens any more
	l.startRelaunch.Store(true)
	l.relaunch.Store(true)
	l.core.RequestQuit(nil)
}

func (l *launch) tryOpen() {
	if !l.appearanceReady || !l.started || l.opened || l.core.Quitting() {
		return
	}
	l.opened = true
	l.open()
}

// finishExit ends the process once the core's shutdown has finished (UI goroutine): a restart asked by the update flow that
// shut down cleanly goes through the toolkit's Relaunch (its quit sequence finds the shutdown done and is not prevented; on
// macOS the staged bundle replaces the app once the process is gone and is opened again), anything else exits with the code.
func finishExit(code int, relaunch bool, tk exitToolkit) {
	if !relaunch || code != app.ExitOK {
		tk.Exit(code)
		return
	}
	tk.AfterFunc(relaunchWait, func() { tk.Exit(code) })
	tk.Relaunch()
}

// exitToolkit is what finishExit takes from the toolkit.
type exitToolkit struct {
	Exit      func(code int)
	Relaunch  func()
	AfterFunc func(d time.Duration, f func())
}

// updateLogLine is what the journal says when the update flow changes phase: the phase and the version, and the updater's own
// failure text (sanitised and bounded). Download progress is not logged.
func updateLogLine(st selfupdate.Status) string {
	version := present.Sanitize(st.Version, 40)
	switch st.Phase {
	case selfupdate.Idle:
		if !st.Supported {
			return "this copy does not update itself"
		}
		return "idle, running version " + present.Sanitize(st.Current, 40)
	case selfupdate.Checking:
		return "checking"
	case selfupdate.UpToDate:
		return "up to date"
	case selfupdate.Available:
		return "version " + version + " is available"
	case selfupdate.Downloading:
		return "downloading version " + version
	case selfupdate.Ready:
		return "version " + version + " is installed; it runs after a restart"
	case selfupdate.Failed:
		return "failed: " + present.Sanitize(st.Err, 200)
	}
	return "unknown phase"
}
