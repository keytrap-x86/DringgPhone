package main

import (
	"testing"
	"time"

	"dringgphone/desktop/internal/app"
)

// Only the value exactly "1" of DRINGG_NULL_AUDIO sets null audio (UI-002); --help prints the Rust usage line on stdout and exits 0
// (UI-010); an unknown argument is reported on stderr and skipped (UI-011).
func TestParseCLIParity(t *testing.T) {
	env := func(m map[string]string) app.LookupEnv {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	for v, want := range map[string]bool{"1": true, "0": false, "true": false, "": false, "11": false} {
		if got := app.Parse(nil, env(map[string]string{"DRINGG_NULL_AUDIO": v})).Options.NullAudio; got != want {
			t.Errorf("DRINGG_NULL_AUDIO=%q: null audio %v, want %v", v, got, want)
		}
	}
	if app.Parse(nil, env(nil)).Options.NullAudio {
		t.Error("null audio is on by default")
	}
	const usage = "dringg-desktop [--null-audio] [--no-os-integration] [--start-in-tray] [--autopilot <destination>] [--watchdog <secs>] [--exit-after <secs>] [--trace] [--lang <code>] [sip:…|sips:…|tel:…]\n"
	for _, flag := range []string{"--help", "-h"} {
		r := app.Parse([]string{flag}, env(nil))
		if !r.Exit || r.ExitCode != 0 || r.Stdout != usage || len(r.Stderr) != 0 {
			t.Errorf("%s: %+v", flag, r)
		}
	}
	r := app.Parse([]string{"--bogus", "--trace"}, env(nil))
	if r.Exit || !r.Options.Trace || len(r.Stderr) != 1 || r.Stderr[0] != "[dringg] unknown argument ignored: --bogus" {
		t.Errorf("unknown argument: %+v", r)
	}
}

// The window close rule: the app keeps running only with OS integration, a tray that is really shown and the keep-running
// preference; otherwise closing the window quits (UI-030).
func TestWindowCloseDecision(t *testing.T) {
	for _, tc := range []struct {
		os, tray, pref bool
		want           app.CloseAction
	}{
		{true, true, true, app.KeepRunning},
		{false, true, true, app.QuitApp},
		{true, false, true, app.QuitApp},
		{true, true, false, app.QuitApp},
		{false, false, false, app.QuitApp},
	} {
		if got := app.DecideWindowClosed(tc.os, tc.tray, tc.pref, false); got != tc.want {
			t.Errorf("os %v tray %v pref %v: %v, want %v", tc.os, tc.tray, tc.pref, got, tc.want)
		}
	}
}

// --start-in-tray without a tray that keeps the app running (no tray, or keep-running off) opens the window normally: the flag has no
// effect (UI-004, UI-034).
func TestStartInTrayWithoutATrayOpensTheWindow(t *testing.T) {
	f := &fakeStart{keeps: false}
	g := newGate(f)
	done := make(chan struct{})
	g.Release(func() { openWindow(f, f, func(fn func()) { fn(); close(done) }, true) })
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("no tray decision")
	}
	if f.opened() != 1 || f.links != 1 {
		t.Fatalf("started in the tray without a tray: %d windows, %d link passes, want 1 and 1", f.opened(), f.links)
	}
}
