package app

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/platform/instance"
	"dringgphone/desktop/internal/platform/tray"
)

// A full life with the fake engine and fake integrations: start, a call through the queue, state published, quit; the
// order of every start and stop step is asserted against the recorded trace.
// UI-016, UI-023, UI-042: ordered fake-engine startup/shutdown and real store fan-out.
func TestStartPlaceCallQuitInOrder(t *testing.T) {
	base := goroutineBaseline()
	h := newHarness(t)
	c := h.up()

	var wakes atomic.Int32
	off := c.Subscribe(func() { wakes.Add(1) })
	defer off()
	h.waitRunning()

	id := h.saveAccount("alice")
	_ = id
	acc := c.Snapshot().State.Profiles[0].EngineID
	engineAcc, ok := acc.Get()
	if !ok {
		t.Fatal("the saved account has no engine id")
	}
	h.pump.emit(domain.NewRegistrationEvent(engineAcc, domain.RegistrationRegistered, 200, "OK"))
	waitFor(t, "a dialable account", 5*time.Second, func() bool { return len(c.Snapshot().State.DialableProfiles()) == 1 })

	// a call through the queue: the result comes back on the UI goroutine
	h.fe.SetEventsBeforeMakeCallReturns([]domain.Event{domain.NewCallStateEvent(10, engineAcc, domain.CallDialing, domain.DirectionOutgoing, "sip:100@127.0.0.1", 0, "")})
	type res struct {
		id   domain.CallID
		err  error
		onUI bool
	}
	got := make(chan res, 1)
	c.PlaceCall("100", domain.None[domain.UUID](), func(id domain.CallID, err error) { got <- res{id, err, h.ui.isUI()} })
	select {
	case r := <-got:
		if r.err != nil || r.id != 10 || !r.onUI {
			t.Fatalf("place call: %+v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no result")
	}
	waitFor(t, "the call in the published state", 5*time.Second, func() bool { _, ok := c.Snapshot().State.Calls[10]; return ok })
	waitFor(t, "a wake-up", 2*time.Second, func() bool { return wakes.Load() > 0 })
	waitFor(t, "the audio poll armed for the live call", 2*time.Second, h.os.hw.lastActive)

	// the tray follows the state, the notification worker ran
	waitFor(t, "the tray", 2*time.Second, func() bool { cr, _, _, _, _ := h.os.tray.Counts(); return cr == 1 })
	if st := c.AwaitTray(2 * time.Second); st.Availability != TrayShown {
		t.Fatalf("tray %+v", st)
	}
	if !c.KeepsRunningAfterClose() {
		t.Error("with a shown tray and the default preference the app keeps running after close")
	}

	if code := h.quit(); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	// The whole recorded sequence, not an order of selected steps: a missing or an extra step fails. First the core's own
	// log of start-up and shutdown, then what the FAKES saw (the engine, the pump, the sources, the tray, the instance
	// server, the realtime client); the tray is created on its own goroutine, so only its presence is checked there.
	wantSteps := []string{
		"identity", "language", "preferences", "engine-options", "deferred-engine", "trace", "credentials", "gateway", "store", "queue", "realtime", "os-backends",
		"start", "os: notifications", "os: ringtone, attention", "os: tray", "os: sources", "engine-created", "engine-installed", "pump-started", "store-started",
		"quit requested", "instance closed", "os sources stopped", "ringtone stopped", "tray removed", "realtime stopped", "call lane drained", "slow lane drained",
		"(again) os sources stopped", "(again) ringtone stopped", "(again) tray removed", "realtime withdrawn", "notifications withdrawn",
		"store shutdown", "pump joined", "controllers closed", "publisher stopped", "exit",
	}
	if got := c.Steps(); !slices.Equal(got, wantSteps) {
		t.Errorf("steps\n got %q\nwant %q", got, wantSteps)
	}
	wantFx := []string{
		"network: start", "wake: start", "audio-hw: start", "engine: create", "pump: start",
		"instance: close", "network: stop", "wake: stop", "audio-hw: stop", "tray: destroy", "realtime: stop",
		"network: stop", "wake: stop", "audio-hw: stop", "realtime: withdraw", "engine: shutdown", "pump: join",
	}
	gotFx := h.fx.list()
	if n := len(gotFx) - len(without(gotFx, "tray: create")); n != 1 {
		t.Errorf("the tray was created %d times", n)
	}
	if got := without(gotFx, "tray: create"); !slices.Equal(got, wantFx) {
		t.Errorf("side effects\n got %q\nwant %q", got, wantFx)
	}
	if h.fe.ShutdownCount() != 1 {
		t.Errorf("engine shutdown %d times, want 1 (the store's, not a second one)", h.fe.ShutdownCount())
	}
	if !h.pump.joined.Load() || h.rt.stops.Load() != 1 || h.rt.withdraws.Load() != 1 || !h.mgr.Server().Closed() {
		t.Errorf("pump joined %v, realtime stops %d withdraws %d, server closed %v", h.pump.joined.Load(), h.rt.stops.Load(), h.rt.withdraws.Load(), h.mgr.Server().Closed())
	}
	if _, _, _, _, destroys := h.os.tray.Counts(); destroys != 1 {
		t.Errorf("tray destroyed %d times", destroys)
	}
	if h.os.net.IsStarted() || h.os.wake.IsStarted() || h.os.hw.started {
		t.Error("an OS source is still started after the quit")
	}
	if n := c.UIViolations(); n != 0 || h.violations.Load() != 0 {
		t.Errorf("%d blocking calls on the UI goroutine", n)
	}
	// idempotent
	done := make(chan int, 1)
	c.RequestQuit(func(code int) { done <- code })
	if code := <-done; code != 0 {
		t.Errorf("second quit: %d", code)
	}
	h.ui.close()
	leakCheck(t, base)
}

// The engine options the core builds: null audio, the injected localizer, DNS servers discovered in the start job.
// UI-001: null-audio is passed to the deferred engine configuration.
func TestEngineOptions(t *testing.T) {
	h := newHarness(t)
	c := h.up("--null-audio")
	h.waitRunning()
	h.optsMu.Lock()
	o := h.opts[0]
	h.optsMu.Unlock()
	if !o.NullAudio || o.AssertOffUI == nil || len(o.DNSServers) != 1 || o.DNSServers[0] != "192.0.2.53" {
		t.Errorf("options: null=%v assert=%v dns=%v", o.NullAudio, o.AssertOffUI != nil, o.DNSServers)
	}
	if got, want := o.DatabasePath(), domain.Some(testID.DatabasePath(h.tmp)); got != want {
		t.Errorf("database %v, want %v", got, want)
	}
	h.quit()
	_ = c
}

// --null-audio also removes the ringtone (Rust).
// UI-001: null-audio also removes the OS ringtone player.
func TestNullAudioRemovesTheRingtone(t *testing.T) {
	h := newHarness(t)
	c := h.up("--null-audio")
	h.waitRunning()
	if c.OSStatus().CustomRingtone {
		t.Error("a ringtone with --null-audio")
	}
	h.quit()
	h2 := newHarness(t)
	c2 := h2.up()
	h2.waitRunning()
	if !c2.OSStatus().CustomRingtone {
		t.Error("no ringtone without --null-audio")
	}
	h2.quit()
}

// Start-up failures at each step leave no goroutine and shut down cleanly.
// UI-016: engine/pump failures publish failure and release acquired resources.
func TestStartupFailuresLeaveNothingBehind(t *testing.T) {
	t.Run("another instance: the launch is forwarded", func(t *testing.T) {
		base := goroutineBaseline()
		h := newHarness(t)
		h.mgr = instance.NewFakeManager(instance.RoleForwarded, nil)
		r := h.bootWith("sip:100@example.com")
		if !r.Exit || r.Code != 0 {
			t.Fatalf("%+v", r)
		}
		if got := h.mgr.Sent(); len(got) != 1 || len(got[0].Links) != 1 {
			t.Errorf("sent %v", got)
		}
		if !strings.Contains(h.stderr.String(), "launch forwarded") {
			t.Errorf("log: %s", h.stderr.String())
		}
		h.ui.close()
		leakCheck(t, base)
	})
	t.Run("the primary does not answer: error exit", func(t *testing.T) {
		h := newHarness(t)
		h.mgr = instance.NewFakeManager(0, instance.ErrPrimaryUnresponsive)
		r := h.bootWith()
		if !r.Exit || r.Code != ExitInstanceUnresponsive || !strings.Contains(h.stderr.String(), "did not answer") {
			t.Fatalf("%+v %s", r, h.stderr.String())
		}
		// the user is told even when nobody reads stderr: a message for a native message box
		if r.Fatal == nil || !strings.Contains(r.Fatal.Message, "does not answer") || r.Fatal.Title == "" {
			t.Errorf("no notice for the user: %+v", r.Fatal)
		}
	})
	t.Run("single instance setup failed: run on", func(t *testing.T) {
		h := newHarness(t)
		h.mgr = instance.NewFakeManager(0, instance.ErrSetupFailed)
		c := h.up()
		h.waitRunning()
		if !strings.Contains(h.stderr.String(), "single instance unavailable") {
			t.Errorf("log: %s", h.stderr.String())
		}
		h.quit()
		_ = c
	})
	t.Run("credential store cannot be created", func(t *testing.T) {
		base := goroutineBaseline()
		h := newHarness(t)
		h.deps.Secrets = func(platform.AppIdentity, func() bool, func(time.Duration)) (platform.SecretStore, func(), error) {
			return nil, nil, errTest
		}
		r := h.bootWith()
		_, err := r.Boot.Build()
		if err == nil {
			t.Fatal("no error")
		}
		if !h.mgr.Server().Closed() {
			t.Error("the instance server was not released")
		}
		h.ui.close()
		leakCheck(t, base)
	})
	t.Run("realtime cannot start: logged, the app runs", func(t *testing.T) {
		h := newHarness(t)
		h.deps.Realtime = func(cfgIgnored realtimeConfig) (RealtimeClient, error) { return nil, errTest }
		c := h.up()
		h.waitRunning()
		if !strings.Contains(h.stderr.String(), "realtime unavailable") {
			t.Errorf("log: %s", h.stderr.String())
		}
		h.quit()
		_ = c
	})
	t.Run("the engine cannot be created", func(t *testing.T) {
		base := goroutineBaseline()
		h := newHarness(t)
		h.createErr = errTest
		c := h.up()
		waitFor(t, "the failed status", 5*time.Second, func() bool { return c.Snapshot().State.Engine.Kind == state.EngineFailed })
		if code := h.quit(); code != 0 {
			t.Errorf("exit %d", code)
		}
		if h.fe.ShutdownCount() != 0 {
			t.Error("an engine that never existed was shut down")
		}
		h.ui.close()
		leakCheck(t, base)
	})
	t.Run("the pump refuses its sink: the engine is shut down directly", func(t *testing.T) {
		base := goroutineBaseline()
		h := newHarness(t)
		h.pump.refuse = true
		c := h.up()
		waitFor(t, "the failed status", 5*time.Second, func() bool { return c.Snapshot().State.Engine.Kind == state.EngineFailed })
		h.quit()
		if h.fe.ShutdownCount() != 1 {
			t.Errorf("engine shutdown %d times: a created engine that the store never ran must be shut down directly (the next engine of the process would fail with AlreadyExists)", h.fe.ShutdownCount())
		}
		assertOrder(t, c.Steps(), "pump-refused", "quit requested", "store shutdown", "engine shutdown", "exit")
		h.ui.close()
		leakCheck(t, base)
	})
	t.Run("a quit right after the start", func(t *testing.T) {
		base := goroutineBaseline()
		h := newHarness(t)
		c := h.up()
		if code := h.quit(); code != 0 {
			t.Errorf("exit %d", code)
		}
		if h.created.Load() > 1 {
			t.Error("engine created twice")
		}
		_ = c
		h.ui.close()
		leakCheck(t, base)
	})
}

// Link prefill never dials.
func TestLinksOnlyPrefillTheDialField(t *testing.T) {
	h := newHarness(t)
	c := h.up("sip:100@example.com")
	h.waitRunning()
	c.ApplyStartupLinks()
	if got := h.ui.prefills(); len(got) != 1 || got[0] != "sip:100@example.com" {
		t.Fatalf("prefill %v", got)
	}
	// a second launch hands another link to the running instance
	if !h.mgr.Server().Deliver(instance.Forwarded{Links: []string{"tel:+4915112345"}}) {
		t.Fatal("the server was not serving")
	}
	waitFor(t, "the forwarded prefill", 2*time.Second, func() bool { return len(h.ui.prefills()) == 2 })
	// hostile links change nothing
	for _, bad := range []string{"sip:a@b.c%0d%0aINVITE", "sip:a\r\n@b.c", "tel:12ab", "sip:", "http://evil"} {
		h.mgr.Server().Deliver(instance.Forwarded{Links: []string{bad}})
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(h.ui.prefills()); n != 2 {
		t.Errorf("a hostile link changed the dial field: %v", h.ui.prefills())
	}
	for _, call := range h.fe.Calls() {
		if strings.Contains(strings.ToLower(call), "makecall") {
			t.Errorf("a link dialled: %v", h.fe.Calls())
		}
	}
	if n := len(c.Snapshot().State.Calls); n != 0 {
		t.Errorf("%d calls after links", n)
	}
	h.quit()
}

// Under --no-os-integration there is no single instance, no tray, no notifications, no realtime and the links are not opened.
func TestNoOSIntegration(t *testing.T) {
	base := goroutineBaseline()
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	c.ApplyStartupLinks()
	if len(h.mgr.Sent()) != 0 {
		t.Error("the single-instance manager was used")
	}
	if cr, _, _, _, _ := h.os.tray.Counts(); cr != 0 || len(h.os.notify.Log()) != 0 || h.os.net.IsStarted() || h.os.hw.started {
		t.Error("an OS integration was started")
	}
	if c.OSStatus().Enabled || c.TrayStatus().Availability != TrayNotOffered || c.KeepsRunningAfterClose() {
		t.Errorf("%+v %+v", c.OSStatus(), c.TrayStatus())
	}
	if h.rt.stops.Load() != 0 {
		t.Error("realtime was started")
	}
	// the window closing always quits
	if a := c.WindowClosed(); a != QuitApp {
		t.Errorf("window closed: %v", a)
	}
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("no quit")
	}
	h.ui.close()
	leakCheck(t, base)
}

// The window-closed, start-hidden and quit rules, as tables.
func TestQuitRules(t *testing.T) {
	for _, c := range []struct {
		os, tray, pref, quitting bool
		want                     CloseAction
	}{
		{true, true, true, false, KeepRunning},
		{true, true, false, false, QuitApp},
		{true, false, true, false, QuitApp},
		{false, true, true, false, QuitApp},
		{false, false, false, false, QuitApp},
		{true, false, false, true, KeepRunning},
	} {
		if got := DecideWindowClosed(c.os, c.tray, c.pref, c.quitting); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
	for _, c := range []struct{ flag, keeps, want bool }{{true, true, true}, {true, false, false}, {false, true, false}, {false, false, false}} {
		if got := DecideStartHidden(c.flag, c.keeps); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
	idle := state.NewAppState()
	if d := DecideQuit(idle); d.Confirm {
		t.Error("an idle app asks")
	}
	busy := state.NewAppState()
	busy.Calls[1] = domain.CallInfo{ID: 1, State: domain.CallActive}
	busy.Calls[2] = domain.CallInfo{ID: 2, State: domain.CallEnded}
	if d := DecideQuit(busy); !d.Confirm || d.Live != 1 {
		t.Errorf("%+v", d)
	}
	if !present.QuitNeedsConfirmation(busy) {
		t.Error("present disagrees")
	}
}

// Tray quit asks while a call is live; the tray's end call hangs up through the queue; close-to-tray keeps running.
func TestTrayCommandsAndWindowClose(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	c.AwaitTray(2 * time.Second)
	h.saveAccount("alice")
	acc, _ := c.Snapshot().State.Profiles[0].EngineID.Get()
	h.pump.emit(domain.NewRegistrationEvent(acc, domain.RegistrationRegistered, 200, "OK"))
	h.fe.SetEventsBeforeMakeCallReturns([]domain.Event{domain.NewCallStateEvent(10, acc, domain.CallActive, domain.DirectionOutgoing, "sip:1@x", 200, "")})
	ch := make(chan error, 1)
	c.PlaceCall("1", domain.None[domain.UUID](), func(_ domain.CallID, err error) { ch <- err })
	<-ch
	waitFor(t, "live call", 2*time.Second, func() bool { return len(c.Snapshot().State.LiveCalls()) == 1 })

	// the tray Quit item with a live call: the main window comes forward and the screens are asked
	waitFor(t, "tray menu", 2*time.Second, func() bool { cr, _, _, _, _ := h.os.tray.Counts(); return cr == 1 })
	h.os.tray.Select(tray.IDQuit)
	waitFor(t, "the confirmation", 2*time.Second, func() bool { h.ui.mu.Lock(); defer h.ui.mu.Unlock(); return len(h.ui.confirms) == 1 })
	if c.Quitting() {
		t.Fatal("the app quit without the confirmation")
	}
	if a := c.WindowClosed(); a != KeepRunning || c.Quitting() {
		t.Fatalf("close-to-tray: %v quitting=%v", a, c.Quitting())
	}
	// end call hangs up
	h.os.tray.Select(tray.EndCallID(10))
	waitFor(t, "hang up", 2*time.Second, func() bool {
		for _, s := range h.fe.Calls() {
			if strings.HasPrefix(s, "hangUp") {
				return true
			}
		}
		return false
	})
	// settings and show
	h.os.tray.Select(tray.IDSettings)
	waitFor(t, "settings", 2*time.Second, func() bool { h.ui.mu.Lock(); defer h.ui.mu.Unlock(); return h.ui.settings == 1 })
	// the preference off: closing the window quits
	c.SetKeepRunningInTray(false, nil)
	// with the call still live the close never quits over it: the question is asked and the app stays
	if a := c.WindowClosed(); a != KeepRunning || c.Quitting() {
		t.Fatalf("with keep-running off and a live call: %v quitting=%v", a, c.Quitting())
	}
	c.ConfirmPendingQuit()
	<-c.Done()
}

// A resync marks every tracked call unverified, re-reads on the queue, and a NotFound on an unverified call ends it.
func TestResyncAndUnverifiedCalls(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	h.saveAccount("alice")
	acc, _ := c.Snapshot().State.Profiles[0].EngineID.Get()
	h.pump.emit(domain.NewCallStateEvent(7, acc, domain.CallActive, domain.DirectionOutgoing, "sip:x@y", 200, ""))
	h.pump.emit(domain.NewCallStateEvent(8, acc, domain.CallActive, domain.DirectionOutgoing, "sip:z@y", 200, ""))
	h.pump.resync()
	snap := c.Snapshot()
	if !snap.Unverified[7] || !snap.Unverified[8] || snap.Resyncs != 1 {
		t.Fatalf("unverified %v resyncs %d", snap.Unverified, snap.Resyncs)
	}
	waitFor(t, "the resync re-read", 5*time.Second, func() bool { return c.LastResync() != nil })
	if r := c.LastResync(); r.Err != "" {
		t.Errorf("resync error %q", r.Err)
	}
	found := false
	for _, s := range h.fe.Calls() {
		if s == "handleNetworkChange" {
			found = true
		}
	}
	if !found {
		t.Errorf("HandleNetworkChange was not called: %v", h.fe.Calls())
	}
	// media, DTMF and transfer events do NOT verify a call (they do not refresh its state) ...
	h.pump.emit(domain.CallMediaEvent{Call: 7})
	h.pump.emit(domain.DtmfEvent{Call: 7})
	if snap = c.Snapshot(); !snap.Unverified[7] || !snap.Unverified[8] {
		t.Errorf("a media or DTMF event verified a call: %v", snap.Unverified)
	}
	// ... a call-state event for call 7 verifies it
	h.pump.emit(domain.NewCallStateEvent(7, acc, domain.CallActive, domain.DirectionOutgoing, "sip:x@y", 200, ""))
	if snap = c.Snapshot(); snap.Unverified[7] || !snap.Unverified[8] {
		t.Errorf("verify: %v", snap.Unverified)
	}
	// the core no longer has call 8: a hang-up fails with NotFound and the call ends locally
	h.fe.FailOp("hangUp", domain.Some(domain.NewEngineError(domain.ErrNotFound, "no such call")))
	ch := make(chan error, 1)
	c.HangUp(8, func(err error) { ch <- err })
	<-ch
	waitFor(t, "the lost call to end", 2*time.Second, func() bool { ci := c.Snapshot().State.Calls[8]; return ci.IsEnded() })
	if c.Snapshot().Unverified[8] {
		t.Error("an ended call stays unverified")
	}
	// a NotFound on a VERIFIED call does not end it
	h.fe.FailOp("hangUp", domain.Some(domain.NewEngineError(domain.ErrNotFound, "no such call")))
	c.HangUp(7, func(err error) { ch <- err })
	<-ch
	if c.Snapshot().State.Calls[7].IsEnded() {
		t.Error("a verified call was ended by a NotFound")
	}
	h.quit()
}

// The pump marker also works through the pump contract: Resync is mandatory for the real pump, the core always gives one.
func TestSinkHasResync(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	s := c.sink()
	if s.Event == nil || s.Resync == nil {
		t.Fatal("the sink lacks Event or Resync (the real pump panics without Resync)")
	}
	h.quit()
}

// The publisher never runs a subscriber under the store's notification lock: a subscriber that reads the state and even
// calls a mutator must not deadlock, while other goroutines mutate concurrently.
func TestSubscribersNeverRunUnderTheStoreLock(t *testing.T) {
	base := goroutineBaseline()
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()

	var calls, mutatorCalls atomic.Int64
	var reentered atomic.Bool
	off := c.Subscribe(func() {
		calls.Add(1)
		snap := c.Snapshot() // reads the state and meta
		_ = snap.State.Network
		// a mutator from inside a wake-up: under the store's notify lock this would deadlock
		if reentered.CompareAndSwap(false, true) {
			c.Store().DismissError()
			mutatorCalls.Add(1)
		}
	})
	defer off()

	var wg sync.WaitGroup
	const workers, rounds = 8, 400
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < rounds; i++ {
				if (i+w)%2 == 0 {
					c.Store().SetNetwork(platform.NetworkOffline)
				} else {
					c.Store().SetNetwork(platform.NetworkOnline)
				}
			}
		}(w)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("deadlock: a mutation storm with a subscriber that re-enters the store")
	}
	c.Store().SetNetwork(platform.NetworkOnline)
	waitFor(t, "the last state to be published", 5*time.Second, func() bool { return c.Snapshot().State.Network == platform.NetworkOnline && calls.Load() > 0 })
	if mutatorCalls.Load() != 1 {
		t.Errorf("the re-entering subscriber ran %d times", mutatorCalls.Load())
	}
	if calls.Load() >= workers*rounds {
		t.Errorf("%d wake-ups for %d mutations: bursts are not coalesced", calls.Load(), workers*rounds)
	}
	h.quit()
	h.ui.close()
	leakCheck(t, base)
}

// No blocking call runs on the injected "UI goroutine": the whole intent surface is driven FROM it, and the guard also
// fires (proving it works) when the store is called directly from it.
func TestNoBlockingCallOnTheUIGoroutine(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	h.saveAccount("alice")
	acc, _ := c.Snapshot().State.Profiles[0].EngineID.Get()
	h.pump.emit(domain.NewRegistrationEvent(acc, domain.RegistrationRegistered, 200, "OK"))
	waitFor(t, "dialable", 5*time.Second, func() bool { return len(c.Snapshot().State.DialableProfiles()) == 1 })

	var wg sync.WaitGroup
	step := func(f func(done func())) {
		wg.Add(1)
		h.ui.run(func() { f(wg.Done) })
	}
	// every intent called from the UI goroutine, results delivered back to it
	step(func(done func()) { c.NetworkChange(func(error) { done() }) })
	step(func(done func()) { c.HistoryReload(func(HistoryData) { done() }) })
	step(func(done func()) { c.AudioRead(func(AudioData) { done() }) })
	step(func(done func()) { c.ContactsLoad(func(ContactsData, error) { done() }) })
	step(func(done func()) { c.ContactsSearch("", func([]contactsContact) { done() }) })
	step(func(done func()) { c.RefreshOSStatus(func(OSStatus) { done() }) })
	step(func(done func()) { c.HangUp(99, func(error) { done() }) })
	step(func(done func()) {
		c.PlaceCall("100", domain.None[domain.UUID](), func(domain.CallID, error) { done() })
	})
	wg.Wait()
	// reads are fine on the UI goroutine
	h.ui.run(func() { _ = c.Snapshot(); _ = c.Store().State(); _ = c.Store().Meta() })
	if n := c.UIViolations(); n != 0 || h.violations.Load() != 0 {
		t.Fatalf("%d blocking calls ran on the UI goroutine", n)
	}

	// the guard works: a direct blocking call from the UI goroutine is found (engine and credential store)
	h.ui.run(func() {
		_ = c.Store().HangUp(5)
		_, _ = c.secrets.Password(domain.UUIDFromUint64(1))
	})
	if n := h.violations.Load(); n != 2 {
		t.Errorf("the guard saw %d violations, want 2", n)
	}
	h.quit()
}

// The trace carries no secret: a distinctive password goes through AddAccount and appears in no line.
func TestTraceNeverPrintsASecret(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration", "--trace")
	h.waitRunning()
	const pw = "Zx9-distinctive-PASSWORD-77"
	id := domain.UUIDFromUint64(0x77)
	s := domain.NewStoredAccount(id, "alice", "127.0.0.1:1")
	ch := make(chan error, 1)
	c.SaveAccount(s, domain.Some(domain.NewSecret(pw)), func(err error) { ch <- err })
	if err := <-ch; err != nil {
		t.Fatal(err)
	}
	acc, _ := c.Snapshot().State.Profiles[0].EngineID.Get()
	h.pump.emit(domain.NewRegistrationEvent(acc, domain.RegistrationFailed, 503, "Connection refused\nforged: line"))
	h.pump.emit(domain.NewCallStateEvent(3, acc, domain.CallIncoming, domain.DirectionIncoming, "sip:evil\r\n[ 0.0s trace] forged@x", 0, ""))
	waitFor(t, "a trace line", 2*time.Second, func() bool { return strings.Contains(h.stderr.String(), "trace]") })
	h.quit()
	out := h.stderr.String()
	if strings.Contains(out, pw) {
		t.Fatalf("the password is in the trace:\n%s", out)
	}
	var events int
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "trace] event ") {
			events++
		}
		if strings.HasPrefix(l, "forged") {
			t.Errorf("a remote string forged a log line: %q", l)
		}
	}
	if events < 2 {
		t.Errorf("%d event lines:\n%s", events, out)
	}
	// the password did reach the engine (and only there)
	pws := h.fe.Passwords()
	if len(pws) != 1 || pws[0].UnwrapOr(domain.Secret{}).Reveal() != pw {
		t.Error("the password did not reach the engine")
	}
}

// The identity and the data folder are logged at start, never a secret.
func TestStartLogsIdentityAndFolder(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	out := h.stderr.String()
	if !strings.Contains(out, "app id "+testID.AppID()) || !strings.Contains(out, "data folder "+h.core.Locations().DataDirectory) || !strings.Contains(out, "language ") {
		t.Errorf("log:\n%s", out)
	}
	_ = c
	h.quit()
}

// The watchdog exits 3 through the injected exit and is stopped by a normal quit; exit-after quits normally.
// UI-006, UI-028, UI-263: injected watchdog expiry logs its bound and exits 3.
func TestWatchdogAndExitAfter(t *testing.T) {
	h := newHarness(t)
	fired := make(chan func(), 4)
	h.deps.AfterFunc = func(d time.Duration, f func()) Timer {
		fired <- f
		return stopFunc(func() bool { return true })
	}
	c := h.up("--no-os-integration", "--watchdog", "9", "--exit-after", "3")
	h.waitRunning()
	var wd, ea func()
	for i := 0; i < 2; i++ {
		select {
		case f := <-fired:
			if wd == nil {
				wd = f
			} else {
				ea = f
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timers were not armed")
		}
	}
	wd()
	if code := <-h.exits; code != ExitWatchdog || !strings.Contains(h.stderr.String(), "watchdog: 9 s elapsed, exiting") {
		t.Errorf("exit %d, log %s", code, h.stderr.String())
	}
	ea()
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("--exit-after did not quit")
	}
	if c.ExitCode() != 0 {
		t.Errorf("exit code %d", c.ExitCode())
	}
}

// Settings actions go to the registrars only when asked.
func TestSettingsActionsWriteOnlyOnRequest(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	if len(h.os.auto.Writes()) != 0 || h.os.handler.Registrations() != 0 {
		t.Fatal("a registrar was written at start-up")
	}
	got := make(chan OSStatus, 2)
	c.SetAutostart(true, func(s OSStatus) { got <- s })
	if s := <-got; len(h.os.auto.Writes()) != 1 || !s.Enabled {
		t.Errorf("%+v %v", s, h.os.auto.Writes())
	}
	c.RegisterCallLinkHandler(func(s OSStatus) { got <- s })
	<-got
	if h.os.handler.Registrations() != 1 {
		t.Error("handler not registered")
	}
	h.quit()
}

// A network path event and a wake event reach the coordinator through the queue (after the poll delay).
func TestNetworkAndWakeEvents(t *testing.T) {
	h := newHarness(t)
	var timers []func()
	var mu sync.Mutex
	h.deps.AfterFunc = func(d time.Duration, f func()) Timer {
		mu.Lock()
		timers = append(timers, f)
		mu.Unlock()
		return stopFunc(func() bool { return true })
	}
	clock := platform.NewManualClock(domain.TimestampFromSecs(1000))
	h.deps.Clock = clock
	c := h.up()
	h.waitRunning()
	h.os.net.Emit(platform.NewNetworkPathSnapshot(true))
	waitFor(t, "network online", 2*time.Second, func() bool { return c.Snapshot().State.Network == platform.NetworkOnline })
	snap := platform.NewNetworkPathSnapshot(true)
	snap.InterfaceNames = map[string]struct{}{"en7": {}}
	h.os.net.Emit(snap)
	h.os.wake.Fire()
	mu.Lock()
	n := len(timers)
	mu.Unlock()
	if n < 2 {
		t.Fatalf("%d poll timers armed", n)
	}
	// the events were queued: let the queue handle them (at the old time), then end the coalescing window (1 s)
	if _, err := Wait(c, 5*time.Second, func(e *Env) (struct{}, error) { return struct{}{}, nil }); err != nil {
		t.Fatal(err)
	}
	clock.AdvanceSecs(2)
	mu.Lock()
	run := append([]func(){}, timers...)
	mu.Unlock()
	for _, f := range run {
		f()
	}
	waitFor(t, "HandleNetworkChange", 3*time.Second, func() bool {
		for _, s := range h.fe.Calls() {
			if s == "handleNetworkChange" {
				return true
			}
		}
		return false
	})
	h.quit()
}

// Under --no-os-integration (and so --autopilot) the OS credential store is never created: the passwords live in memory.
// Otherwise the factory is called once and the store is closed at the end of the shutdown.
func TestCredentialStoreOnlyWithOSIntegration(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want int32
	}{{[]string{"--no-os-integration"}, 0}, {nil, 1}} {
		h := newHarness(t)
		var created, closed atomic.Int32
		h.deps.Secrets = func(platform.AppIdentity, func() bool, func(time.Duration)) (platform.SecretStore, func(), error) {
			created.Add(1)
			return platform.NewInMemorySecretStore(), func() { closed.Add(1) }, nil
		}
		c := h.up(tc.args...)
		h.waitRunning()
		h.quit()
		if created.Load() != tc.want || closed.Load() != tc.want {
			t.Errorf("%v: store created %d times, closed %d, want %d", tc.args, created.Load(), closed.Load(), tc.want)
		}
		_ = c
	}
	// --autopilot implies --no-os-integration
	h := newHarness(t)
	h.deps.AutopilotTiming = fastTiming
	env := h.deps.Env
	h.deps.Env = func(k string) (string, bool) {
		switch k {
		case EnvAutopilotServer:
			return "pbx.invalid", true
		case EnvAutopilotPassword:
			return "x", true
		}
		return env(k)
	}
	h.deps.Secrets = func(platform.AppIdentity, func() bool, func(time.Duration)) (platform.SecretStore, func(), error) {
		t.Error("the OS credential store was created for an autopilot run")
		return platform.NewInMemorySecretStore(), nil, nil
	}
	c := h.up("--autopilot", "100")
	<-c.Done()
}

// The watchdog stays armed through the whole shutdown (a hung quit still ends the process with 3) and is stopped only at
// its very end.
// UI-263: a stuck shutdown does not disarm the process watchdog.
func TestWatchdogStaysArmedThroughTheShutdown(t *testing.T) {
	h := newHarness(t)
	var stoppedAt []string
	var core atomic.Pointer[Core]
	h.deps.AfterFunc = func(d time.Duration, f func()) Timer {
		return stopFunc(func() bool {
			if c := core.Load(); c != nil {
				stoppedAt = c.Steps()
			}
			return true
		})
	}
	c := h.up("--watchdog", "60")
	core.Store(c)
	h.waitRunning()
	h.quit()
	if i := stepIndex(stoppedAt, "publisher stopped"); i < 0 || stepIndex(stoppedAt, "exit") >= 0 {
		t.Errorf("the watchdog was stopped at %v: it must be the last thing before the exit", stoppedAt)
	}
}

// The session-ending path shuts the engine down BEFORE the pieces that wait for the toolkit's main thread.
// UI-024: pin the Go engine-first session-end ordering; literal Rust order differs.
func TestSessionEndingShutsTheEngineDownFirst(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	c.AwaitTray(2 * time.Second)
	if !c.ShutdownSession(SessionShutdownBudget) {
		t.Fatal("no shutdown")
	}
	wantFx := []string{
		"network: start", "wake: start", "audio-hw: start", "engine: create", "pump: start",
		"instance: close", "realtime: stop", "engine: shutdown", "pump: join", // the engine is down before any OS piece
		"network: stop", "wake: stop", "audio-hw: stop", "tray: destroy", "realtime: withdraw",
	}
	if got := without(h.fx.list(), "tray: create"); !slices.Equal(got, wantFx) {
		t.Errorf("side effects\n got %q\nwant %q", got, wantFx)
	}
	wantTail := []string{"quit requested", "instance closed", "realtime stopped", "call lane abandoned", "slow lane abandoned", "store shutdown", "pump joined",
		"os sources stopped", "ringtone stopped", "tray removed", "realtime withdrawn", "notifications withdrawn", "controllers closed", "publisher stopped", "exit"}
	steps := c.Steps()
	if i := stepIndex(steps, "quit requested"); i < 0 || !slices.Equal(steps[i:], wantTail) {
		t.Errorf("shutdown steps %q, want %q", steps, wantTail)
	}
	if h.fe.ShutdownCount() != 1 {
		t.Errorf("engine shutdown %d times", h.fe.ShutdownCount())
	}
}

// The key tones: the core plays a dial key's tone through the injected player while the preference is on (the default), is silent
// at once when it is turned off, saves the choice, and has no player at all with --null-audio (the setting is then not offered).
func TestKeyTonesPlayFollowThePreferenceAndNullAudio(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	kt := h.os.keys
	if !c.OSStatus().KeyTones || !c.Snapshot().KeyTones {
		t.Fatalf("offered %v, on %v: want both by default", c.OSStatus().KeyTones, c.Snapshot().KeyTones)
	}
	if kt.Preloads() != 1 {
		t.Errorf("%d preloads at start, want 1", kt.Preloads())
	}
	c.PlayKeyTone('5')
	c.PlayKeyTone('+') // not a key
	c.PlayKeyTone('#')
	if got := kt.Played(); got != "5#" {
		t.Fatalf("played %q, want 5#", got)
	}
	done := make(chan struct{})
	c.SetKeyTones(false, func() { close(done) })
	if c.Snapshot().KeyTones {
		t.Fatal("the preference did not change at once")
	}
	c.PlayKeyTone('1')
	if got := kt.Played(); got != "5#" {
		t.Fatalf("played %q with the preference off", got)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("SetKeyTones did not answer")
	}
	if c.appPrefs.KeyTones() {
		t.Error("the preference was not saved")
	}
	h.quit()

	h2 := newHarness(t)
	c2 := h2.up("--null-audio")
	h2.waitRunning()
	if c2.OSStatus().KeyTones {
		t.Error("key tones offered with --null-audio")
	}
	c2.PlayKeyTone('5')
	if got := h2.os.keys.Played(); got != "" {
		t.Errorf("played %q with --null-audio", got)
	}
	h2.quit()
}
