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
	s := selfupdate.New(selfupdate.Options{Backend: readyBackend{}, Current: "1.0.0", FirstDelay: time.Hour})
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
