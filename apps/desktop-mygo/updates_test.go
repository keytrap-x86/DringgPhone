package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/platform/selfupdate"
	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/ui/uitest"
)

// A restart exits through the toolkit's Relaunch only when the update flow asked for it and the shutdown was clean; every other
// exit keeps its code and relaunches nothing.
func TestFinishExitRelaunchesOnlyACleanRestart(t *testing.T) {
	for _, tc := range []struct {
		name     string
		code     int
		relaunch bool
		want     string
	}{
		{"plain quit", app.ExitOK, false, "exit 0"},
		{"failed quit", app.ExitFailed, false, "exit 1"},
		{"restart", app.ExitOK, true, "arm 10s,relaunch"},
		{"restart whose shutdown failed", app.ExitFailed, true, "exit 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var log []string
			var fallback func()
			finishExit(tc.code, tc.relaunch, exitToolkit{
				Exit:     func(code int) { log = append(log, "exit "+string(rune('0'+code))) },
				Relaunch: func() { log = append(log, "relaunch") },
				AfterFunc: func(d time.Duration, f func()) {
					log = append(log, "arm "+d.String())
					fallback = f
				},
			})
			got := ""
			for i, l := range log {
				if i > 0 {
					got += ","
				}
				got += l
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if tc.relaunch && tc.code == app.ExitOK {
				// a relaunch quit that something holds still ends the process, with the code
				fallback()
				if log[len(log)-1] != "exit 0" {
					t.Fatalf("the fallback did not exit: %v", log)
				}
			}
		})
	}
}

// restartFake is the core of a restart: uitest's fake state with the quit recorded.
type restartFake struct {
	*uitest.Fake
	quitting bool
	quits    int
}

func (f *restartFake) Quitting() bool         { return f.quitting }
func (f *restartFake) RequestQuit(func(int))  { f.quits++; f.quitting = true }
func (f *restartFake) Snapshot() app.Snapshot { return f.Fake.Snapshot() }

type readyRelease struct{}

func (readyRelease) Version() string                                   { return "9.9.9" }
func (readyRelease) Notes() string                                     { return "" }
func (readyRelease) Install(context.Context, func(int64, int64)) error { return nil }

type readyBackend struct{ fail bool }

func (readyBackend) Enabled() bool { return true }
func (b readyBackend) Check(context.Context) (selfupdate.Release, error) {
	if b.fail {
		return nil, errors.New("offline")
	}
	return readyRelease{}, nil
}

// serviceIn drives a real service (fake backend, no store, no network) to the phase wanted.
func serviceIn(t *testing.T, want selfupdate.Phase) *selfupdate.Service {
	t.Helper()
	ch := make(chan selfupdate.Status, 64)
	// automatic updates off: the service checks and installs only what the test asks
	kv := &prefs.Memory{}
	_ = kv.Set("automatic", "false")
	s := selfupdate.New(selfupdate.Options{Backend: readyBackend{}, Current: "1.0.0", Store: kv, FirstDelay: time.Hour})
	t.Cleanup(s.Close)
	s.Subscribe(func(st selfupdate.Status) { ch <- st })
	wait := func(ok func(selfupdate.Status) bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case st := <-ch:
				if ok(st) {
					return
				}
			case <-deadline:
				t.Fatalf("timed out; status %+v", s.Status())
			}
		}
	}
	s.Start()
	wait(func(st selfupdate.Status) bool { return st.Known })
	s.Check()
	wait(func(st selfupdate.Status) bool { return st.Phase == selfupdate.Available })
	if want == selfupdate.Ready {
		s.Install()
		wait(func(st selfupdate.Status) bool { return st.Phase == selfupdate.Ready })
	}
	return s
}

// Restart begins the core's quit and marks the relaunch only once an update is installed, with no live call and no quit running.
func TestRestartNeverEndsACallAndNeedsAnInstalledUpdate(t *testing.T) {
	t.Run("installed, idle", func(t *testing.T) {
		core := &restartFake{Fake: uitest.NewFake(t, "en")}
		var relaunch atomic.Bool
		appUpdates{Service: serviceIn(t, selfupdate.Ready), core: core, relaunch: &relaunch}.Restart()
		if core.quits != 1 || !relaunch.Load() {
			t.Fatalf("quits %d, relaunch %t", core.quits, relaunch.Load())
		}
	})
	t.Run("not installed", func(t *testing.T) {
		core := &restartFake{Fake: uitest.NewFake(t, "en")}
		var relaunch atomic.Bool
		appUpdates{Service: serviceIn(t, selfupdate.Available), core: core, relaunch: &relaunch}.Restart()
		if core.quits != 0 || relaunch.Load() {
			t.Fatalf("quits %d, relaunch %t", core.quits, relaunch.Load())
		}
	})
	t.Run("live call", func(t *testing.T) {
		f := uitest.NewFake(t, "en")
		a, _ := f.AddAccount("Office", "alice", "sip.example.org")
		f.Register(a)
		f.Outgoing(20, a, uitest.Alice, domain.CallRinging)
		core := &restartFake{Fake: f}
		var relaunch atomic.Bool
		appUpdates{Service: serviceIn(t, selfupdate.Ready), core: core, relaunch: &relaunch}.Restart()
		if core.quits != 0 || relaunch.Load() {
			t.Fatalf("a restart over a live call: quits %d, relaunch %t", core.quits, relaunch.Load())
		}
	})
	t.Run("quit already running", func(t *testing.T) {
		core := &restartFake{Fake: uitest.NewFake(t, "en"), quitting: true}
		var relaunch atomic.Bool
		appUpdates{Service: serviceIn(t, selfupdate.Ready), core: core, relaunch: &relaunch}.Restart()
		if core.quits != 0 || relaunch.Load() {
			t.Fatalf("somebody else's quit became a relaunch: quits %d, relaunch %t", core.quits, relaunch.Load())
		}
	})
}

// The restarted instance keeps the choices of the run and never how this launch was opened; the list is never empty.
func TestRelaunchArgsDropHowTheLaunchWasOpened(t *testing.T) {
	for _, tc := range []struct{ in, want []string }{
		{nil, []string{"--relaunched"}},
		{[]string{"--start-in-tray"}, []string{"--relaunched"}},
		{[]string{"sip:602@sip.example.org"}, []string{"--relaunched"}},
		{[]string{"--mygo-opened-at-login", "--exit-after", "5", "--watchdog", "9", "tel:+33123456789"}, []string{"--relaunched"}},
		{[]string{"--trace", "--start-in-tray", "--lang", "fr", "--null-audio"}, []string{"--relaunched", "--trace", "--lang", "fr", "--null-audio"}},
		{[]string{"--lang"}, []string{"--relaunched"}},
		{[]string{"--autopilot", "--trace"}, []string{"--relaunched"}},
	} {
		got := relaunchArgs(tc.in)
		if len(got) != len(tc.want) {
			t.Fatalf("relaunchArgs(%v) = %v, want %v", tc.in, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("relaunchArgs(%v) = %v, want %v", tc.in, got, tc.want)
			}
		}
		// what it produces parses without a warning and never asks for the tray or a link
		p := app.Parse(got, func(string) (string, bool) { return "", false })
		if len(p.Stderr) != 0 || p.Exit || p.Options.StartInTray {
			t.Fatalf("Parse(%v): stderr %v, exit %t, tray %t", got, p.Stderr, p.Exit, p.Options.StartInTray)
		}
	}
}

// On Windows only the installed copy updates itself: the executable's own name is in the file list beside it. A portable
// executable in any folder, under any name, does not; other systems are not restricted.
func TestInstalledCopyGatesWindowsUpdates(t *testing.T) {
	files := map[string]string{
		`C:\Users\u\AppData\Local\Programs\DringgPhone\.mygo-files`: "DringgPhone.exe\r\n",
		`C:\Users\u\Downloads\.mygo-files`:                          "DringgPhone.exe\n", // left by something else
		`D:\Tools\.mygo-files`:                                      "other.exe\nlib\n",
	}
	read := func(p string) ([]byte, error) {
		if s, ok := files[p]; ok {
			return []byte(s), nil
		}
		return nil, errors.New("not found")
	}
	for _, tc := range []struct {
		goos, exe string
		want      bool
	}{
		{"windows", `C:\Users\u\AppData\Local\Programs\DringgPhone\DringgPhone.exe`, true},
		{"windows", `C:\Users\u\AppData\Local\Programs\DringgPhone\dringgphone.EXE`, true}, // Windows names ignore case
		{"windows", `C:\Users\u\Downloads\dringgphone-0.2.0-windows-amd64.exe`, false},     // portable, a list of another app's
		{"windows", `C:\Users\u\Desktop\DringgPhone.exe`, false},                           // no list beside it
		{"windows", `D:\Tools\DringgPhone.exe`, false},
		{"windows", `DringgPhone.exe`, false},
		{"windows", `C:\Users\u\Downloads\`, false},
		{"darwin", "/Applications/Dringg Phone.app/Contents/MacOS/DringgPhone", true},
		{"linux", "/home/u/.local/dringgphone.app/dringgphone", true},
	} {
		if got := installedCopy(tc.goos, tc.exe, read); got != tc.want {
			t.Errorf("installedCopy(%s, %s) = %t, want %t", tc.goos, tc.exe, got, tc.want)
		}
	}
}

// holdFake is the update flow and the clock of a launch: the test publishes statuses and fires the timer.
type holdFake struct {
	st    selfupdate.Status
	sub   func(selfupdate.Status)
	offs  int
	armed []time.Duration
	timer func()
	log   []string
	hold  startHold
	stops int
}

func (f *holdFake) Status() selfupdate.Status { return f.st }
func (f *holdFake) Subscribe(fn func(selfupdate.Status)) func() {
	f.sub = fn
	return func() { f.offs++; f.sub = nil }
}
func (f *holdFake) publish(st selfupdate.Status) {
	f.st = st
	if f.sub != nil {
		f.sub(st)
	}
}

// fire runs the pending timer as the clock would (a stopped timer does not run).
func (f *holdFake) fire() {
	if t := f.timer; t != nil {
		f.timer = nil
		t()
	}
}

func newHold(relaunched bool) *holdFake {
	f := &holdFake{}
	f.hold = startHold{
		Relaunched: relaunched,
		After: func(d time.Duration, fn func()) func() {
			f.armed = append(f.armed, d)
			f.timer = fn
			return func() { f.stops++; f.timer = nil }
		},
		Proceed:   func() { f.log = append(f.log, "proceed") },
		Restart:   func() { f.log = append(f.log, "restart") },
		CheckHold: 5 * time.Second, InstallHold: 30 * time.Second,
	}
	return f
}

func (f *holdFake) is(t *testing.T, want ...string) {
	t.Helper()
	if len(f.log) != len(want) {
		t.Fatalf("got %v, want %v", f.log, want)
	}
	for i := range want {
		if f.log[i] != want[i] {
			t.Fatalf("got %v, want %v", f.log, want)
		}
	}
}

// The launch waits for the update flow before its engine: it restarts once the update found is installed, goes on when there is
// nothing to install, and never waits longer than its bounds. Exactly one of the two happens, once, whatever follows.
func TestHoldStart(t *testing.T) {
	auto := selfupdate.Status{Known: true, Supported: true, Automatic: true}
	in := func(p selfupdate.Phase) selfupdate.Status { st := auto; st.Phase = p; return st }

	t.Run("update found: installed, then restart", func(t *testing.T) {
		f := newHold(false)
		holdStart(f, f.hold)
		f.is(t)
		f.publish(in(selfupdate.Checking))
		f.publish(in(selfupdate.Downloading))
		f.publish(in(selfupdate.Downloading)) // progress
		f.is(t)
		if len(f.armed) != 2 || f.armed[0] != 5*time.Second || f.armed[1] != 30*time.Second {
			t.Fatalf("armed %v", f.armed)
		}
		f.publish(in(selfupdate.Ready))
		f.is(t, "restart")
		if f.offs != 1 || f.timer != nil {
			t.Fatalf("subscription removed %d times, timer pending %t", f.offs, f.timer != nil)
		}
		f.fire()
		f.is(t, "restart")
	})
	t.Run("up to date: proceed", func(t *testing.T) {
		f := newHold(false)
		holdStart(f, f.hold)
		f.publish(in(selfupdate.Checking))
		f.is(t)
		f.publish(in(selfupdate.UpToDate))
		f.is(t, "proceed")
	})
	t.Run("no network: proceed at the failure", func(t *testing.T) {
		f := newHold(false)
		holdStart(f, f.hold)
		f.publish(in(selfupdate.Checking))
		f.publish(in(selfupdate.Failed))
		f.is(t, "proceed")
		// the flow tries again behind the running app: what it installs then never restarts the app by itself
		if f.sub != nil {
			t.Fatal("still subscribed after the launch went on")
		}
	})
	t.Run("the feed does not answer: proceed after the check bound", func(t *testing.T) {
		f := newHold(false)
		holdStart(f, f.hold)
		f.publish(in(selfupdate.Checking))
		f.is(t)
		f.fire()
		f.is(t, "proceed")
		if f.offs != 1 {
			t.Fatalf("subscription removed %d times", f.offs)
		}
	})
	t.Run("the download crawls: proceed after the install bound", func(t *testing.T) {
		f := newHold(false)
		holdStart(f, f.hold)
		f.publish(in(selfupdate.Downloading))
		f.fire()
		f.is(t, "proceed")
	})
	t.Run("automatic updates off: proceed at once", func(t *testing.T) {
		f := newHold(false)
		f.st = selfupdate.Status{Known: true, Supported: true}
		holdStart(f, f.hold)
		f.is(t, "proceed")
		if f.timer != nil || f.offs != 1 {
			t.Fatalf("timer pending %t, subscription removed %d times", f.timer != nil, f.offs)
		}
	})
	t.Run("a copy that cannot update itself: proceed once probed", func(t *testing.T) {
		f := newHold(false)
		holdStart(f, f.hold)
		f.is(t)
		f.publish(selfupdate.Status{Known: true})
		f.is(t, "proceed")
	})
	t.Run("started after an update: never waits, never restarts", func(t *testing.T) {
		f := newHold(true)
		f.st = in(selfupdate.Ready)
		holdStart(f, f.hold)
		f.is(t, "proceed")
		if f.sub != nil || len(f.armed) != 0 {
			t.Fatalf("subscribed %t, armed %v", f.sub != nil, f.armed)
		}
	})
}

// The whole launch over the real service and a fake feed: the update is installed and the launch restarts; with a feed that
// fails the launch goes on.
func TestHoldStartOverTheService(t *testing.T) {
	for _, tc := range []struct {
		name string
		fail bool
		want string
	}{{"update", false, "restart"}, {"offline", true, "proceed"}} {
		t.Run(tc.name, func(t *testing.T) {
			// Post is a queue the test drains: the subscriber runs on the test's goroutine, as on the UI goroutine.
			posts := make(chan func(), 64)
			s := selfupdate.New(selfupdate.Options{Backend: readyBackend{fail: tc.fail}, Current: "1.0.0", Post: func(f func()) { posts <- f },
				RetryDelay: time.Hour})
			t.Cleanup(s.Close)
			got := make(chan string, 2)
			holdStart(s, startHold{
				After:   func(time.Duration, func()) func() { return func() {} },
				Proceed: func() { got <- "proceed" }, Restart: func() { got <- "restart" },
				CheckHold: time.Hour, InstallHold: time.Hour,
			})
			s.Start()
			deadline := time.After(5 * time.Second)
			for {
				select {
				case f := <-posts:
					f()
				case g := <-got:
					if g != tc.want {
						t.Fatalf("got %s, want %s", g, tc.want)
					}
					return
				case <-deadline:
					t.Fatalf("timed out; status %+v", s.Status())
				}
			}
		})
	}
}

// The instance a launch starts after its own update is opened exactly as the launch was, and is marked so that it does not
// restart by itself again.
func TestStartupRelaunchArgsKeepHowTheLaunchWasOpened(t *testing.T) {
	for _, tc := range []struct{ in, want []string }{
		{nil, []string{"--relaunched"}},
		{[]string{"--start-in-tray"}, []string{"--relaunched", "--start-in-tray"}},
		{[]string{"--lang", "fr", "sip:602@sip.example.org"}, []string{"--relaunched", "--lang", "fr", "sip:602@sip.example.org"}},
		{[]string{"--relaunched", "--trace", "--relaunched"}, []string{"--relaunched", "--trace"}},
	} {
		got := startupRelaunchArgs(tc.in)
		if len(got) != len(tc.want) {
			t.Fatalf("startupRelaunchArgs(%v) = %v, want %v", tc.in, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("startupRelaunchArgs(%v) = %v, want %v", tc.in, got, tc.want)
			}
		}
		p := app.Parse(got, func(string) (string, bool) { return "", false })
		q := app.Parse(tc.in, func(string) (string, bool) { return "", false })
		if len(p.Stderr) != 0 || p.Exit || !p.Options.Relaunched || p.Options.StartInTray != q.Options.StartInTray || len(p.Options.Links) != len(q.Options.Links) {
			t.Fatalf("Parse(%v): %+v", got, p)
		}
	}
	// the user's Restart marks its instance too
	if p := app.Parse(relaunchArgs(nil), func(string) (string, bool) { return "", false }); !p.Options.Relaunched {
		t.Fatal("the restarted instance is not marked")
	}
}

// launchFake is the core of a launch, with what happened in order.
type launchFake struct {
	quitting bool
	log      []string
}

func (f *launchFake) Quitting() bool        { return f.quitting }
func (f *launchFake) Start()                { f.log = append(f.log, "start") }
func (f *launchFake) RequestQuit(func(int)) { f.log = append(f.log, "quit"); f.quitting = true }

func newLaunch() (*launch, *launchFake, *atomic.Bool, *atomic.Bool) {
	f := &launchFake{}
	var relaunch, startRelaunch atomic.Bool
	l := &launch{core: f, relaunch: &relaunch, startRelaunch: &startRelaunch, open: func() { f.log = append(f.log, "open") }}
	return l, f, &relaunch, &startRelaunch
}

// The engine starts when the update flow lets it, the window opens once the engine was started AND the appearance is applied,
// each once; a launch that restarts starts nothing, opens nothing and marks its own relaunch; nothing happens once a quit began.
func TestLaunchOrder(t *testing.T) {
	is := func(t *testing.T, f *launchFake, want ...string) {
		t.Helper()
		if len(f.log) != len(want) {
			t.Fatalf("got %v, want %v", f.log, want)
		}
		for i := range want {
			if f.log[i] != want[i] {
				t.Fatalf("got %v, want %v", f.log, want)
			}
		}
	}
	t.Run("appearance first", func(t *testing.T) {
		l, f, relaunch, _ := newLaunch()
		l.AppearanceReady()
		is(t, f)
		l.Start()
		l.Start()
		l.AppearanceReady()
		l.Restart() // too late: the app runs
		is(t, f, "start", "open")
		if relaunch.Load() {
			t.Fatal("a running app was marked for a relaunch")
		}
	})
	t.Run("start first", func(t *testing.T) {
		l, f, _, _ := newLaunch()
		l.Start()
		is(t, f, "start")
		l.AppearanceReady()
		is(t, f, "start", "open")
	})
	t.Run("restart into the installed update", func(t *testing.T) {
		l, f, relaunch, startRelaunch := newLaunch()
		l.AppearanceReady()
		l.Restart()
		is(t, f, "quit")
		if !relaunch.Load() || !startRelaunch.Load() {
			t.Fatalf("relaunch %t, the launch's own %t", relaunch.Load(), startRelaunch.Load())
		}
		l.Start()
		l.AppearanceReady()
		is(t, f, "quit")
	})
	t.Run("quit during the wait", func(t *testing.T) {
		l, f, relaunch, startRelaunch := newLaunch()
		l.AppearanceReady()
		f.quitting = true // the user quit while the feed was asked
		l.Restart()       // the update got installed meanwhile: the quit stays a quit
		l.Start()         // or the wait ran out
		l.AppearanceReady()
		is(t, f)
		if relaunch.Load() || startRelaunch.Load() {
			t.Fatal("somebody else's quit became a relaunch")
		}
	})
	t.Run("quit between the start and the appearance", func(t *testing.T) {
		l, f, _, _ := newLaunch()
		l.Start()
		f.quitting = true
		l.AppearanceReady()
		is(t, f, "start")
	})
}
