package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	appengine "dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/store"
	"dringgphone/desktop/internal/engine"
	"dringgphone/desktop/internal/platform/instance"
	"dringgphone/desktop/internal/platform/tray"
	"dringgphone/desktop/internal/platform/urlhandler"
	"dringgphone/desktop/internal/realtime"
)

// UI-003. DNS is deliberately still discovered: Rust EngineOptions::engine_config
// calls system_dns_servers independently of the no-os-integration branch as well.
func TestParityAppDisabledOSSkipsEveryIntegrationAndLaunchLink(t *testing.T) {
	h := newHarness(t)
	var external, dnsReads atomic.Int32
	h.deps.Instance = func(instance.Endpoint) instance.Manager { external.Add(1); return h.mgr }
	h.deps.WatchOpenURLs = func(func(instance.Forwarded)) func() { external.Add(1); return func() {} }
	h.deps.Integrations = func(IntegrationContext) Integrations { external.Add(1); return Integrations{} }
	h.deps.Realtime = func(realtime.Config) (RealtimeClient, error) { external.Add(1); return h.rt, nil }
	h.deps.Secrets = func(platform.AppIdentity, func() bool, func(time.Duration)) (platform.SecretStore, func(), error) {
		external.Add(1)
		return platform.NewInMemorySecretStore(), nil, nil
	}
	h.deps.DNS = func() []string { dnsReads.Add(1); return []string{"192.0.2.53"} }
	r := h.bootWith("--no-os-integration")
	r.Boot.opts.Links = []string{"sip:fixture@invalid.example"} // bypass CLI injection parsing to test the application gate
	c, err := r.Boot.Build()
	if err != nil {
		t.Fatal(err)
	}
	h.core = c
	c.SetUI(h.ui.hooks())
	c.Start()
	h.waitRunning()
	if _, err := Wait(c, time.Second, func(*Env) (struct{}, error) { return struct{}{}, nil }); err != nil {
		t.Fatal(err)
	}
	c.ApplyStartupLinks()
	if external.Load() != 0 || dnsReads.Load() != 1 {
		t.Fatalf("external factories=%d DNS reads=%d", external.Load(), dnsReads.Load())
	}
	if len(h.ui.prefills()) != 0 || len(h.os.notify.Log()) != 0 || h.os.ring.Active() || h.os.net.IsStarted() || h.os.wake.IsStarted() || h.os.hw.lastActive() {
		t.Fatal("disabled integration performed an effect")
	}
	if s := c.OSStatus(); s.Enabled || s.HasHandler || s.CustomRingtone || c.TrayStatus().Availability != TrayNotOffered {
		t.Fatalf("disabled status: %+v", s)
	}
	h.quit()
}

// UI-021. Real temporary files prove the identity-config path and reopen;
// the unavailable-config branch has independent in-memory state on restart.
func TestParityAppPreferencesChooseFileOrMemoryAndSurviveReopen(t *testing.T) {
	for _, persistent := range []bool{true, false} {
		t.Run(fmt.Sprint(persistent), func(t *testing.T) {
			h := newHarness(t)
			locations := *h.deps.Locations
			locations.HasConfig = persistent
			if !persistent {
				locations.ConfigDirectory = ""
				locations.PreferencesPath = ""
			}
			h.deps.Locations = &locations
			c := h.up("--no-os-integration")
			h.waitRunning()
			key, value := c.identity.PrefKey("parity-test"), "line one\nline=two\\end"
			if _, err := Wait(c, time.Second, func(e *Env) (struct{}, error) { e.Raw.SetString(key, value); return struct{}{}, nil }); err != nil {
				t.Fatal(err)
			}
			if persistent {
				if _, ok := c.prefs.(*store.FilePreferences); !ok {
					t.Fatal("config base did not select file preferences")
				}
				if locations.PreferencesPath != filepath.Join(locations.ConfigDirectory, "preferences.txt") {
					t.Fatal("wrong preference path")
				}
				if b, err := os.ReadFile(locations.PreferencesPath); err != nil || !strings.Contains(string(b), store.PreferencesHeader) {
					t.Fatal("preferences were not written in config directory")
				}
			} else if _, ok := c.prefs.(*platform.InMemoryPreferences); !ok {
				t.Fatal("missing config base did not select memory preferences")
			}
			h.quit()
			h2 := newHarness(t)
			h2.deps.Locations = &locations
			c2 := h2.up("--no-os-integration")
			h2.waitRunning()
			got := c2.prefs.GetString(key)
			if persistent && got != domain.Some(value) || !persistent && got.IsSome() {
				t.Fatalf("reopened preference=%v", got)
			}
			h2.quit()
		})
	}
}

// UI-036. Bursts coalesce to one UI wake, while every immutable state
// transition reaches system reactions in order and no callback runs inline.
func TestParityAppPublisherCoalescesBurstsWithoutDroppingTransitions(t *testing.T) {
	p := newPublisher()
	for i := 0; i < 12; i++ {
		old, next := state.NewAppState(), state.NewAppState()
		next.AudioDevicesRevision = uint64(i + 1)
		p.push(&change{old, next})
	}
	producer := goid()
	var order []uint64
	var after, wakes atomic.Int32
	done := make(chan uint64, 2)
	p.subscribe(func() { wakes.Add(1); done <- goid() })
	go p.run(func(_, next *state.AppState) { order = append(order, next.AudioDevicesRevision) }, func() { after.Add(1) })
	select {
	case worker := <-done:
		if worker == producer {
			t.Fatal("subscriber ran inline")
		}
	case <-time.After(time.Second):
		t.Fatal("publisher did not drain")
	}
	if !p.close(time.Second) {
		t.Fatal("publisher did not stop")
	}
	if after.Load() != 1 || wakes.Load() != 1 || len(order) != 12 {
		t.Fatalf("batches=%d wakes=%d transitions=%v", after.Load(), wakes.Load(), order)
	}
	for i, n := range order {
		if n != uint64(i+1) {
			t.Fatal("state transitions reordered")
		}
	}
	p.push(nil)
	if wakes.Load() != 1 {
		t.Fatal("wake after close")
	}
}

// UI-008, UI-035, UI-265. The pump's observer prints every supplied event
// once, in order, on stderr only under --trace; remote control characters are data.
func TestParityAppPumpEventsAreAppliedAndTracedExactlyOnce(t *testing.T) {
	for _, trace := range []bool{false, true} {
		t.Run(fmt.Sprint(trace), func(t *testing.T) {
			h := newHarness(t)
			args := []string{"--no-os-integration"}
			if trace {
				args = append(args, "--trace")
			}
			c := h.up(args...)
			h.waitRunning()
			acc := h.registered("trace-fixture")
			before := strings.Count(h.stderr.String(), "trace] event ")
			events := []domain.Event{
				domain.NewRegistrationEvent(acc, domain.RegistrationFailed, 503, "remote\ntext"),
				domain.NewCallStateEvent(71, acc, domain.CallIncoming, domain.DirectionIncoming, "sip:fixture\r\nforged@invalid.example", 0, ""),
				domain.NewCallMediaEvent(71, domain.MediaActive, true, "opus"),
				domain.NewCallTransferEvent(acc, 71, domain.TransferRequested, 100, "Trying"),
			}
			finished := make(chan struct{})
			go func() {
				for _, e := range events {
					h.pump.emit(e)
				}
				close(finished)
			}()
			<-finished
			waitFor(t, "pump state", time.Second, func() bool {
				ci, exists := c.Snapshot().State.Calls[71]
				return exists && ci.Media == domain.MediaActive && ci.Transfer.IsSome()
			})
			out := h.stderr.String()
			want := 0
			if trace {
				want = len(events)
			}
			if got := strings.Count(out, "trace] event ") - before; got != want {
				t.Fatalf("traced %d events, want%d", got, want)
			}
			if trace {
				var lines []string
				for _, line := range strings.Split(out, "\n") {
					if strings.Contains(line, "trace] event ") {
						lines = append(lines, line)
					}
				}
				for i, event := range events {
					if !strings.HasSuffix(lines[before+i], fmt.Sprintf("event %#v", event)) {
						t.Fatalf("trace event %d is missing, duplicated or out of order", i)
					}
				}
			}
			if strings.Contains(h.stdout.String(), "trace]") {
				t.Fatal("trace went to stdout")
			}
			for _, line := range strings.Split(out, "\n") {
				if strings.HasPrefix(line, "forged") || strings.HasPrefix(line, "text") {
					t.Fatal("remote text forged a line")
				}
			}
			h.quit()
		})
	}
}

// UI-045, UI-046, UI-048, UI-044. Calls from OS callback goroutines route
// to the right UI hook and the fast call lane even while slow work is blocked.
func TestParityAppTrayRoutesShowSettingsAndExactCallHangup(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	c.AwaitTray(time.Second)
	h.os.tray.Select(tray.IDShow)
	waitFor(t, "main show", time.Second, func() bool { h.ui.mu.Lock(); defer h.ui.mu.Unlock(); return h.ui.showMain == 1 && h.ui.showCalls == 0 })
	h.active(73, h.registered("tray-call"))
	h.os.tray.Select(tray.IDShow)
	waitFor(t, "calls show", time.Second, func() bool { h.ui.mu.Lock(); defer h.ui.mu.Unlock(); return h.ui.showCalls == 1 })
	h.os.tray.Select(tray.IDSettings)
	waitFor(t, "settings show", time.Second, func() bool { h.ui.mu.Lock(); defer h.ui.mu.Unlock(); return h.ui.settings == 1 })
	release := h.blockSlowLane()
	defer release()
	h.os.tray.Select(tray.EndCallID(73))
	waitFor(t, "exact call hangup", time.Second, func() bool { return slices.Contains(h.fe.Calls(), "hangUp:73") })
	release()
	if c.UIViolations() != 0 {
		t.Fatal("an OS callback blocked the UI")
	}
	h.quit()
}

// UI-049. Native tray creation/host outcomes are injected; no real system tray
// is created. Every availability shown by the application is exercised.
func TestParityAppTrayAvailabilityOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name string
		want TrayAvailability
	}{
		{"shown", TrayShown}, {"hidden", TrayHidden}, {"no-host", TrayNoHost}, {"failed", TrayFailed}, {"not-offered", TrayNotOffered},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			factory := h.deps.Integrations
			h.deps.Integrations = func(ic IntegrationContext) Integrations {
				ig := factory(ic)
				switch tc.name {
				case "no-host":
					ig.TrayHost = func() bool { return false }
				case "failed":
					h.os.tray.CreateErr = errTest
				case "not-offered":
					ig.TraySurface = nil
				}
				return ig
			}
			r := h.bootWith()
			c, err := r.Boot.Build()
			if err != nil {
				t.Fatal(err)
			}
			h.core = c
			c.SetUI(h.ui.hooks())
			if tc.name == "hidden" {
				c.appPrefs.SetShowTrayItem(false)
			}
			c.Start()
			h.waitRunning()
			if got := c.AwaitTray(time.Second); got.Availability != tc.want {
				t.Fatalf("availability=%+v want%d", got, tc.want)
			}
			created, _, _, _, _ := h.os.tray.Counts()
			if tc.want == TrayShown && created != 1 || tc.want != TrayShown && created != 0 {
				t.Fatalf("unexpected native creation count %d", created)
			}
			h.quit()
		})
	}
}

type parityTray struct {
	tray.FakeSurface
	mu      sync.Mutex
	tip     string
	entries []tray.Entry
}

func (p *parityTray) record(tip string, entries []tray.Entry) {
	p.mu.Lock()
	p.tip, p.entries = tip, slices.Clone(entries)
	p.mu.Unlock()
}
func (p *parityTray) view() (string, []tray.Entry) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tip, slices.Clone(p.entries)
}
func (p *parityTray) Create(icon []byte, template bool, tip string, entries []tray.Entry, selectID func(string)) (tray.Handle, error) {
	h, err := p.FakeSurface.Create(icon, template, tip, entries, selectID)
	if err != nil {
		return nil, err
	}
	p.record(tip, entries)
	return parityTrayHandle{Handle: h, p: p}, nil
}

type parityTrayHandle struct {
	tray.Handle
	p *parityTray
}

func (h parityTrayHandle) SetToolTip(tip string) {
	h.p.mu.Lock()
	h.p.tip = tip
	h.p.mu.Unlock()
	h.Handle.SetToolTip(tip)
}
func (h parityTrayHandle) SetMenu(entries []tray.Entry) {
	h.p.mu.Lock()
	h.p.entries = slices.Clone(entries)
	h.p.mu.Unlock()
	h.Handle.SetMenu(entries)
}

// UI-050, UI-042. Real store transitions fan out to the tray worker's
// user-visible tooltip, menu and icon, without calling a native tray backend.
func TestParityAppTrayMenuAndStateFollowStoreTransitions(t *testing.T) {
	h := newHarness(t)
	surface := &parityTray{}
	factory := h.deps.Integrations
	h.deps.Integrations = func(ic IntegrationContext) Integrations { ig := factory(ic); ig.TraySurface = surface; return ig }
	c := h.up("--lang", "en")
	h.waitRunning()
	c.AwaitTray(time.Second)
	containsID := func(entries []tray.Entry, id string) bool {
		return slices.ContainsFunc(entries, func(e tray.Entry) bool { return e.ID == id })
	}
	waitFor(t, "no-accounts tray", time.Second, func() bool {
		tip, entries := surface.view()
		return tip == "Dringg Phone: no accounts" && slices.ContainsFunc(entries, func(e tray.Entry) bool { return e.Label == "No accounts" }) && containsID(entries, tray.IDShow) && containsID(entries, tray.IDSettings) && containsID(entries, tray.IDQuit)
	})
	acc := h.registered("tray-menu")
	h.active(74, acc)
	waitFor(t, "live-call tray", time.Second, func() bool {
		tip, entries := surface.view()
		return tip == "Dringg Phone: in a call" && containsID(entries, "call:74:end")
	})
	h.pump.emit(domain.NewCallStateEvent(74, acc, domain.CallEnded, domain.DirectionOutgoing, "sip:bob@127.0.0.1", 200, ""))
	waitFor(t, "ended-call tray", time.Second, func() bool {
		tip, entries := surface.view()
		return tip != "Dringg Phone: in a call" && !containsID(entries, "call:74:end")
	})
	created, icons, tips, menus, _ := surface.Counts()
	if created != 1 || icons < 2 || tips < 2 || menus < 2 {
		t.Fatalf("tray updates create=%d icons=%d tips=%d menus=%d", created, icons, tips, menus)
	}
	h.quit()
}

// UI-051, UI-052. Both changes persist, but only Show tray creates/destroys
// the icon. Control disablement while hidden is tested by the Settings UI suite.
func TestParityAppTrayPreferencesHaveOnlyTheirSpecifiedEffects(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	c.AwaitTray(time.Second)
	status := make(chan TrayStatus, 1)
	c.SetShowTrayItem(false, func(s TrayStatus) { status <- s })
	if got := <-status; got.Availability != TrayHidden || c.appPrefs.ShowTrayItem() {
		t.Fatal("tray hide was not applied and saved")
	}
	_, _, _, _, destroyed := h.os.tray.Counts()
	if destroyed != 1 {
		t.Fatal("hide did not drop the tray")
	}
	changed := make(chan struct{}, 1)
	c.SetKeepRunningInTray(false, func() { changed <- struct{}{} })
	<-changed
	if c.appPrefs.KeepRunningInTray() || c.Snapshot().KeepRunning {
		t.Fatal("keep-running was not saved/published")
	}
	created, _, _, _, destroyed2 := h.os.tray.Counts()
	if created != 1 || destroyed2 != destroyed {
		t.Fatal("keep-running changed tray lifecycle")
	}
	c.SetShowTrayItem(true, func(s TrayStatus) { status <- s })
	<-status
	waitFor(t, "tray re-created", time.Second, func() bool { return c.TrayStatus().Availability == TrayShown })
	created, _, _, _, _ = h.os.tray.Counts()
	if created != 2 || !c.appPrefs.ShowTrayItem() {
		t.Fatal("show did not re-create/save tray")
	}
	h.quit()
}

// UI-054, UI-057, UI-058, UI-270, UI-044. The worker receives real store
// transitions; only fake notification delivery is used. Foreground is main OR call.
func TestParityAppNotificationLifecycleAndBothForegroundFlags(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	acc := h.registered("notifier")
	waitFor(t, "OS worker", time.Second, func() bool { return c.os.started.Load() })
	h.incoming(70, acc)
	waitFor(t, "incoming post", time.Second, func() bool { return slices.Contains(h.os.notify.Log(), "show:incoming.70") })
	if !h.os.notify.Click("incoming.70") {
		t.Fatal("notification click was not wired")
	}
	waitFor(t, "notification route", time.Second, func() bool { h.ui.mu.Lock(); defer h.ui.mu.Unlock(); return h.ui.showCalls == 1 })
	h.active(70, acc)
	waitFor(t, "active removes incoming", time.Second, func() bool { return slices.Contains(h.os.notify.Log(), "close:incoming.70") })
	h.pump.emit(domain.NewCallStateEvent(70, acc, domain.CallEnded, domain.DirectionIncoming, "sip:fixture@invalid.example", 200, ""))
	for i, flags := range [][2]bool{{false, false}, {true, false}, {false, true}, {true, true}} {
		c.SetMainForeground(flags[0])
		c.SetCallForeground(flags[1])
		if c.os.foreground() != (flags[0] || flags[1]) {
			t.Fatal("foreground flags were not ORed")
		}
		id := domain.CallID(80 + i)
		h.incoming(id, acc)
		h.pump.emit(domain.NewCallStateEvent(id, acc, domain.CallEnded, domain.DirectionIncoming, "sip:fixture@invalid.example", 487, "Cancelled"))
		missed := fmt.Sprintf("show:missed.%d", id)
		waitFor(t, "missed notification", time.Second, func() bool { return slices.Contains(h.os.notify.Log(), missed) })
		incoming := slices.Contains(h.os.notify.Log(), fmt.Sprintf("show:incoming.%d", id))
		if incoming == (flags[0] || flags[1]) {
			t.Fatalf("incoming suppression for %v: %v", flags, h.os.notify.Log())
		}
	}
	if slices.Contains(h.os.notify.Log(), "show:missed.70") {
		t.Fatal("answered call was treated as missed")
	}
	if c.UIViolations() != 0 {
		t.Fatal("notification action blocked UI")
	}
	h.quit()
}

// UI-042, UI-062. The application fan-out, not just the ringtone package,
// follows multiple incoming calls independently of focus and stays stopped on quit.
func TestParityAppRingtoneFollowsCallsIndependentOfFocusAndLateEvents(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	acc := h.registered("ringer")
	c.SetMainForeground(true)
	c.SetCallForeground(true)
	h.incoming(71, acc)
	waitFor(t, "ring start", time.Second, h.os.ring.Active)
	for i := 0; i < 8; i++ {
		h.incoming(71, acc)
	}
	h.incoming(72, acc)
	waitFor(t, "second incoming", time.Second, func() bool { return len(c.store.State().LiveCalls()) == 2 })
	if starts, _, overlaps := h.os.ring.Counts(); starts != 1 || overlaps != 0 {
		t.Fatal("refresh or second call restarted the loop")
	}
	h.pump.emit(domain.NewCallStateEvent(71, acc, domain.CallEnded, domain.DirectionIncoming, "sip:fixture@invalid.example", 487, "Cancelled"))
	if !h.os.ring.Active() {
		t.Fatal("ending one call stopped another ringing call")
	}
	done := make(chan error, 1)
	c.Answer(72, func(err error) { done <- err })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	waitFor(t, "user answer stops ring", time.Second, func() bool { return !h.os.ring.Active() })
	h.pump.emit(domain.NewCallStateEvent(72, acc, domain.CallActive, domain.DirectionIncoming, "sip:fixture@invalid.example", 200, ""))
	h.incoming(73, acc)
	waitFor(t, "remote call starts ring", time.Second, h.os.ring.Active)
	h.pump.emit(domain.NewCallStateEvent(73, acc, domain.CallEnded, domain.DirectionIncoming, "sip:fixture@invalid.example", 487, "Cancelled"))
	waitFor(t, "remote cancel stops ring", time.Second, func() bool { return !h.os.ring.Active() })
	h.incoming(74, acc)
	waitFor(t, "ring before quit", time.Second, h.os.ring.Active)
	h.quit()
	attempts := h.os.ring.Attempts()
	h.incoming(75, acc)
	if h.os.ring.Active() || h.os.ring.Attempts() != attempts {
		t.Fatal("late event restarted ringtone after shutdown")
	}
}

// UI-062: errors are observable without playing sound on a real audio device.
func TestParityAppRingtoneFailureIsReported(t *testing.T) {
	h := newHarness(t)
	h.os.ring.FailAlways = true
	c := h.up()
	h.waitRunning()
	h.incoming(76, h.registered("broken-ring"))
	waitFor(t, "ringtone failure log", time.Second, func() bool { return strings.Contains(h.stderr.String(), "ringtone unavailable") })
	if h.os.ring.Active() {
		t.Fatal("failed ringtone still active")
	}
	h.quit()
	_ = c
}

type parityHandler struct {
	mu            sync.Mutex
	status        urlhandler.Status
	reads, writes int
}

func (p *parityHandler) Status() urlhandler.Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reads++
	return p.status
}
func (p *parityHandler) Register() (urlhandler.Status, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.writes++
	p.status.Kind = urlhandler.Registered
	return p.status, nil
}
func (p *parityHandler) Unregister() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status.Kind = urlhandler.NotRegistered
	return nil
}
func (*parityHandler) SystemSettingsURI() string { return "" }
func (p *parityHandler) external(kind urlhandler.Kind) {
	p.mu.Lock()
	p.status.Kind = kind
	p.mu.Unlock()
}

// PLAT-058, UI-201. Entering/re-entering General and explicit refresh re-read external status;
// reading the pane never writes registration. Only its explicit action does.
func TestParityAppCallLinkRegistrationStatusIsReadAgainWithoutWrites(t *testing.T) {
	h := newHarness(t)
	reg := &parityHandler{status: urlhandler.Status{Kind: urlhandler.NotRegistered}}
	factory := h.deps.Integrations
	h.deps.Integrations = func(ic IntegrationContext) Integrations { ig := factory(ic); ig.URLHandler = reg; return ig }
	c := h.up()
	h.waitRunning()
	waitFor(t, "initial status", time.Second, func() bool { return c.OSStatus().HasHandler })
	reg.external(urlhandler.Registered)
	c.SettingsPaneShown(domain.Some(present.SettingsPaneGeneral))
	waitFor(t, "pane reread", time.Second, func() bool { return c.OSStatus().Handler.Kind == urlhandler.Registered })
	reg.external(urlhandler.NotRegistered)
	done := make(chan OSStatus, 1)
	c.RefreshOSStatus(func(s OSStatus) { done <- s })
	if s := <-done; s.Handler.Kind != urlhandler.NotRegistered {
		t.Fatal("refresh returned cached status")
	}
	reg.mu.Lock()
	reads, writes := reg.reads, reg.writes
	reg.mu.Unlock()
	if reads < 3 || writes != 0 {
		t.Fatalf("reads=%d writes=%d", reads, writes)
	}
	c.SettingsPaneShown(domain.Some(present.SettingsPaneAudio))
	reg.external(urlhandler.Registered)
	c.SettingsPaneShown(domain.Some(present.SettingsPaneGeneral))
	waitFor(t, "General reentry reread", time.Second, func() bool { return c.OSStatus().Handler.Kind == urlhandler.Registered })
	reg.mu.Lock()
	reenteredReads := reg.reads
	reg.mu.Unlock()
	if reenteredReads <= reads {
		t.Fatal("General reentry did not refresh system status")
	}
	c.RegisterCallLinkHandler(func(s OSStatus) { done <- s })
	<-done
	reg.mu.Lock()
	writes = reg.writes
	reg.mu.Unlock()
	if writes != 1 {
		t.Fatal("explicit Register did not write once")
	}
	h.quit()
}

// PLAT-164. Injected OS-language preferences are read once and passed through
// the actual boot localizer; native MyGo/OS language discovery is not executed.
func TestParityAppOSLanguageProviderOrderingAndOverride(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{{nil, "fr"}, {[]string{"--lang", "en"}, "en"}} {
		h := newHarness(t)
		var reads atomic.Int32
		h.deps.OSLanguages = func() []string { reads.Add(1); return []string{"unsupported-ZZ", "fr-CA", "en-US"} }
		c := h.up(append([]string{"--no-os-integration"}, tc.args...)...)
		h.waitRunning()
		if reads.Load() != 1 || c.Localizer().Language().Code != tc.want {
			t.Fatalf("provider reads=%d language=%s", reads.Load(), c.Localizer().Language().Code)
		}
		h.quit()
	}
}

// UI-268, PLAT-194. Windows-style DNS is an injected probe: changed paths
// re-read it, log one restart note, and never replace the live engine's servers.
func TestParityAppNetworkWakeDelayAndDNSRefreshNote(t *testing.T) {
	h := newHarness(t)
	h.deps.GOOS = "windows"
	ft := &fakeTimers{}
	h.deps.AfterFunc = ft.after
	clock := platform.NewManualClock(domain.TimestampFromSecs(1000))
	h.deps.Clock = clock
	var dns atomic.Int32
	dns.Store(1)
	var reads atomic.Int32
	h.deps.DNS = func() []string { reads.Add(1); return []string{fmt.Sprintf("192.0.2.%d", dns.Load())} }
	c := h.up()
	h.waitRunning()
	if _, err := Wait(c, time.Second, func(*Env) (struct{}, error) { return struct{}{}, nil }); err != nil {
		t.Fatal(err)
	}
	before := reads.Load()
	dns.Store(2)
	path := platform.NewNetworkPathSnapshot(true)
	path.InterfaceNames = map[string]struct{}{"fixture-ethernet": {}}
	h.os.net.Emit(path)
	h.os.wake.Fire()
	if _, err := Wait(c, time.Second, func(*Env) (struct{}, error) { return struct{}{}, nil }); err != nil {
		t.Fatal(err)
	}
	if reads.Load() <= before || !strings.Contains(h.stderr.String(), "DNS servers changed since start") {
		t.Fatal("network path did not re-read DNS")
	}
	if slices.Contains(h.fe.Calls(), "handleNetworkChange") {
		t.Fatal("network coordinator ran before the coalescing delay")
	}
	if len(ft.pending(1100*time.Millisecond)) < 2 {
		t.Fatal("network and wake did not arm 1.1s polls")
	}
	dns.Store(3)
	h.os.net.Emit(path)
	if _, err := Wait(c, time.Second, func(*Env) (struct{}, error) { return struct{}{}, nil }); err != nil {
		t.Fatal(err)
	}
	if strings.Count(h.stderr.String(), "DNS servers changed since start") != 1 {
		t.Fatal("DNS restart note repeated")
	}
	clock.AdvanceSecs(2)
	for _, timer := range ft.pending(1100 * time.Millisecond) {
		timer.f()
	}
	waitFor(t, "coalesced engine network change", time.Second, func() bool { return slices.Contains(h.fe.Calls(), "handleNetworkChange") })
	h.optsMu.Lock()
	servers := slices.Clone(h.opts[0].DNSServers)
	h.optsMu.Unlock()
	if !slices.Equal(servers, []string{"192.0.2.1"}) || h.created.Load() != 1 {
		t.Fatal("live engine DNS changed without restart")
	}
	h.quit()
}

// UI-007, UI-028: pin the intentional missing-render-count diagnostic while
// proving --exit-after itself initiates normal shutdown and preserves exit status.
func TestParityAppExitAfterAndAlwaysOnDiagnostics(t *testing.T) {
	h := newHarness(t)
	ft := &fakeTimers{}
	h.deps.AfterFunc = ft.after
	c := h.up("--no-os-integration", "--exit-after", "3")
	h.waitRunning()
	if c.ExitCode() != ExitOK {
		t.Fatal("default exit code is not zero")
	}
	for _, timer := range ft.pending(3 * time.Second) {
		timer.f()
	}
	select {
	case <-c.Done():
	case <-time.After(time.Second):
		t.Fatal("exit-after did not initiate shutdown")
	}
	if c.ExitCode() != ExitOK || h.fe.ShutdownCount() != 1 {
		t.Fatal("exit-after was not normal shutdown")
	}
	out := h.stderr.String()
	if !strings.Contains(out, "--exit-after: window visible=false; quitting") || strings.Contains(out, " renders,") {
		t.Fatal("exit-after divergence changed")
	}
	// UI-022 remains a divergence: these metadata/quit lines are present,
	// native first-render/main-window-open metric messages are absent.
	for _, want := range []string{"app id ", "language ", "data folder ", "quit: engine stopped, event thread joined=true; exit 0"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing log %q", want)
		}
	}
	if strings.Contains(out, "first render") || strings.Contains(out, "main window opened") {
		t.Fatal("window-metric logging divergence changed")
	}
}

// UI-262: defaults retain Rust's wait budgets; readiness-driven native input
// deliberately has no fixed 120ms frame pause, so the row remains a divergence.
func TestParityAppAutopilotWaitBudgets(t *testing.T) {
	want := AutopilotTiming{Engine: 5 * time.Second, Registered: 6 * time.Second, Active: 6 * time.Second, RTPSample: 1200 * time.Millisecond, Ended: 4 * time.Second, Deleted: 3 * time.Second, Poll: 40 * time.Millisecond, Step: 15 * time.Second}
	if DefaultAutopilotTiming != want {
		t.Fatalf("autopilot default wait budgets changed: %+v", DefaultAutopilotTiming)
	}
}

type paritySavedSecretUI struct {
	*scriptUI
	t        *testing.T
	secret   string
	observed bool
}

func (d *paritySavedSecretUI) Click(ctx context.Context, name string) error {
	if err := d.scriptUI.Click(ctx, name); err != nil {
		return err
	}
	if name == "form-save" {
		pw, err := d.h.core.secrets.Password(d.created)
		if err != nil || pw.UnwrapOr(domain.Secret{}).Reveal() != d.secret {
			d.t.Fatal("password did not reach the isolated secret store")
		}
		if strings.Contains(fmt.Sprintf("%#v", d.h.core.Snapshot()), d.secret) {
			d.t.Fatal("snapshot retained secret text")
		}
		if b, err := os.ReadFile(d.h.core.Locations().PreferencesPath); err == nil && strings.Contains(string(b), d.secret) {
			d.t.Fatal("preferences retained secret text")
		}
		d.observed = true
	}
	return nil
}

// UI-261, UI-264. Real app logger, fake widget driver, no trace flag, and an
// isolated memory secret store. Per-field values are omitted (intentional UI-261
// difference from Rust's explicit <redacted> suffix); no real credential store is read.
func TestParityAppAutopilotLogsAndSecretBoundary(t *testing.T) {
	h, d, s, timing := uiRunFixture(t)
	driver := &paritySavedSecretUI{scriptUI: d, t: t, secret: s.Password.Reveal()}
	if !RunUIAutopilotWith(h.core, s, driver, h.core.autopilotLog, timing) {
		t.Fatal("fake-peer UI scenario failed")
	}
	if !driver.observed {
		t.Fatal("secret store boundary was not observed")
	}
	pws := h.fe.Passwords()
	if len(pws) != 1 || pws[0].UnwrapOr(domain.Secret{}).Reveal() != s.Password.Reveal() {
		t.Fatal("password did not reach engine")
	}
	if pw, err := h.core.secrets.Password(d.created); err != nil || pw.IsSome() {
		t.Fatal("temporary credential survived cleanup")
	}
	out := h.stderr.String()
	if strings.Contains(out, s.Password.Reveal()) {
		t.Fatal("secret entered logs")
	}
	for _, step := range []string{"click add-account", "typed into field-username", "typed into field-domain", "typed into field-password", "click form-save", "click confirm-delete"} {
		found := false
		for _, line := range strings.Split(out, "\n") {
			if strings.Contains(line, "autopilot] "+step) {
				found = true
			}
		}
		if !found {
			t.Fatalf("step not printed with autopilot prefix: %s", step)
		}
	}
	if strings.Contains(out, "trace] event ") {
		t.Fatal("test unexpectedly enabled trace")
	}
}

// UI-039 pins the Go push-based equivalent; it intentionally does not claim
// Rust's 100ms polling cadence. The client is still stopped/withdrawn on quit.
type parityRealtime struct {
	*fakeRealtime
	mu      sync.Mutex
	view    realtime.View
	publish func(realtime.View)
}

func (r *parityRealtime) View() realtime.View {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.view.Clone()
}
func (r *parityRealtime) set(v realtime.View) { r.mu.Lock(); r.view = v; r.mu.Unlock(); r.publish(v) }
func TestParityAppRealtimePushPublicationAndShutdown(t *testing.T) {
	h := newHarness(t)
	rt := &parityRealtime{fakeRealtime: h.rt}
	h.deps.Realtime = func(cfg realtime.Config) (RealtimeClient, error) { rt.publish = cfg.Publish; return rt, nil }
	c := h.up()
	h.waitRunning()
	before := c.Snapshot().Revision
	rt.set(realtime.View{Connected: true, Enrolled: true})
	waitFor(t, "pushed realtime publication", time.Second, func() bool {
		s := c.Snapshot()
		return s.Revision > before && s.Realtime.Connected && s.Realtime.Enrolled
	})
	h.quit()
	if rt.stops.Load() != 1 || rt.withdraws.Load() != 1 {
		t.Fatal("realtime push model did not stop with app")
	}
}

type parityBlockedMakeCall struct {
	appengine.EngineClient
	entered, release chan struct{}
}

func (e parityBlockedMakeCall) MakeCall(a domain.AccountID, destination string) (domain.CallID, error) {
	close(e.entered)
	<-e.release
	return e.EngineClient.MakeCall(a, destination)
}

// UI-131, UI-132. A real queued Begin is held inside MakeCall while the
// originating fake toolkit window closes or its source ends. No native window/SIP.
func TestParityAppSupervisionOutlivesWindowAndCleansAnEndedSource(t *testing.T) {
	for _, sourceEnds := range []bool{false, true} {
		t.Run(fmt.Sprint(sourceEnds), func(t *testing.T) {
			h := newHarness(t)
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			h.deps.Engine = func(engine.Options) (EngineBundle, error) {
				return EngineBundle{Client: parityBlockedMakeCall{EngineClient: &fxEngine{h.fe, h.fx}, entered: entered, release: release}, Pump: h.pump}, nil
			}
			c := h.up()
			h.waitRunning()
			c.AwaitTray(time.Second)
			t.Cleanup(func() { once.Do(func() { close(release) }); h.quit() })
			main := NewMainUI(c, UIToolkit{Post: func(f func()) { h.ui.q <- f }, NewWindow: func() (UIWindow, error) { return &fakeWindow{ui: h.ui}, nil }})
			c.SetUI(main.Hooks())
			h.ui.run(main.Open)
			acc := h.registered("consult-source")
			h.active(80, acc)
			h.fe.SetEventsBeforeMakeCallReturns([]domain.Event{domain.NewCallStateEvent(10, acc, domain.CallDialing, domain.DirectionOutgoing, "sip:consult@invalid.example", 0, "")})
			done := make(chan error, 1)
			c.SupervisedBegin(80, "1002", func(_ domain.Option[intents.Consultation], err error) { done <- err })
			select {
			case <-entered:
			case <-time.After(time.Second):
				t.Fatal("Begin did not reach MakeCall")
			}
			if sourceEnds {
				h.pump.emit(domain.NewCallStateEvent(80, acc, domain.CallEnded, domain.DirectionOutgoing, "sip:source@invalid.example", 200, ""))
			} else {
				main.Window().(*fakeWindow).close()
				if c.Quitting() {
					t.Fatal("originating window close quit the app")
				}
			}
			once.Do(func() { close(release) })
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				t.Fatal("Begin callback lost with originating window")
			}
			if sourceEnds {
				waitFor(t, "consultation cleaned", time.Second, func() bool { return c.Snapshot().Consultation.IsNone() && slices.Contains(h.fe.Calls(), "hangUp:10") })
				if slices.Contains(h.fe.Calls(), "hangUp:80") {
					t.Fatal("already ended original was hung up instead of consultation")
				}
			} else {
				waitFor(t, "app-level consultation after window close", time.Second, func() bool { return c.Snapshot().Consultation.IsSome() })
				cs := c.Snapshot().Consultation.Unwrap()
				if cs.Source != 80 || cs.Call != 10 {
					t.Fatal("wrong consultation survived")
				}
			}
		})
	}
}
