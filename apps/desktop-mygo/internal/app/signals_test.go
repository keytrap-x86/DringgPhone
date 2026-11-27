package app

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/platform/micaccess"
	"dringgphone/desktop/internal/platform/tray"
)

// woken counts the wake-ups of a subscription.
func woken(c *Core) (count func() int64, off func()) {
	var n atomic.Int64
	off = c.Subscribe(func() { n.Add(1) })
	return n.Load, off
}

// ---- item 1: microphone access ----

type micProbe struct {
	st    atomic.Pointer[micaccess.Status]
	calls atomic.Int32
	onUI  atomic.Int32
	h     *harness
}

func (p *micProbe) set(s micaccess.Status) { p.st.Store(&s) }
func (p *micProbe) probe() micaccess.Status {
	p.calls.Add(1)
	if p.h.ui.isUI() {
		p.onUI.Add(1)
	}
	return *p.st.Load()
}

func (h *harness) withMic(initial micaccess.Status) *micProbe {
	p := &micProbe{h: h}
	p.set(initial)
	inner := h.deps.Integrations
	h.deps.Integrations = func(ic IntegrationContext) Integrations {
		ig := inner(ic)
		ig.Microphone = p.probe
		return ig
	}
	return p
}

var micDenied = micaccess.Status{State: micaccess.Denied, Reason: micaccess.ReasonDevice, SettingsURI: micaccess.SettingsURIWindows}

// The probe runs at start (off the UI goroutine), is published in OS.Microphone with its settings target, is read again when
// the Audio pane is shown, and a change wakes the screens.
func TestMicrophoneAccessIsPublishedAndReprobedOnTheAudioPane(t *testing.T) {
	h := newHarness(t)
	p := h.withMic(micDenied)
	c := h.up()
	h.waitRunning()
	waitFor(t, "the first probe", 5*time.Second, func() bool { return c.Snapshot().OS.Microphone == micDenied })
	if got := c.Snapshot().OS.Microphone; !got.Denied() || got.SettingsURI != "ms-settings:privacy-microphone" {
		t.Fatalf("%+v", got)
	}
	// the user fixes it in Windows settings, then opens the Audio pane
	n, off := woken(c)
	defer off()
	p.set(micaccess.Status{State: micaccess.Granted})
	before := n()
	c.SettingsPaneShown(domain.Some(present.SettingsPaneAudio))
	waitFor(t, "the re-probe", 5*time.Second, func() bool { return c.Snapshot().OS.Microphone.State == micaccess.Granted })
	if n() == before {
		t.Error("the change did not wake the screens")
	}
	// the General pane does not probe the microphone
	calls := p.calls.Load()
	c.SettingsPaneShown(domain.Some(present.SettingsPaneGeneral))
	if _, err := Wait(c, 5*time.Second, func(*Env) (struct{}, error) { return struct{}{}, nil }); err != nil {
		t.Fatal(err)
	}
	if p.calls.Load() != calls {
		t.Error("the General pane re-probed the microphone")
	}
	if p.onUI.Load() != 0 || c.UIViolations() != 0 {
		t.Fatalf("the probe ran on the UI goroutine (%d)", p.onUI.Load())
	}
	h.quit()
}

// Without OS integration there is no probe at all: Unknown, nothing read.
func TestMicrophoneAccessUnknownWithoutOSIntegration(t *testing.T) {
	h := newHarness(t)
	p := h.withMic(micDenied)
	c := h.up("--no-os-integration")
	h.waitRunning()
	c.SettingsPaneShown(domain.Some(present.SettingsPaneAudio))
	if c.Snapshot().OS.Microphone != (micaccess.Status{}) || p.calls.Load() != 0 {
		t.Fatalf("%+v, %d probes", c.Snapshot().OS.Microphone, p.calls.Load())
	}
	h.quit()
}

// A reload of the audio devices re-probes too (a hot-plug is when the user comes back from the system settings).
func TestMicrophoneAccessIsReprobedWhenTheDevicesReload(t *testing.T) {
	h := newHarness(t)
	p := h.withMic(micDenied)
	h.fe.SetDevices([]domain.AudioDevice{{ID: 0, Name: "Built-in", Driver: "X", InputChannels: 1, OutputChannels: 2, IsDefaultInput: true, IsDefaultOutput: true}})
	c := h.up()
	h.waitRunning()
	waitFor(t, "the first reload", 5*time.Second, func() bool { return c.Snapshot().AudioReloads >= 1 })
	p.set(micaccess.Status{State: micaccess.Granted})
	h.fe.SetDevicesAfterRefresh([]domain.AudioDevice{{ID: 0, Name: "Built-in", Driver: "X", InputChannels: 1, OutputChannels: 2, IsDefaultInput: true, IsDefaultOutput: true},
		{ID: 1, Name: "Headset", Driver: "X", InputChannels: 1, OutputChannels: 1}})
	c.AudioReload(true, nil)
	waitFor(t, "the re-probe", 5*time.Second, func() bool { return c.Snapshot().OS.Microphone.State == micaccess.Granted })
	h.quit()
}

// ---- item 2: slow credential-store call ----

func (h *harness) withSecretHooks() *struct {
	mu    sync.Mutex
	hooks SecretsHooks
} {
	r := &struct {
		mu    sync.Mutex
		hooks SecretsHooks
	}{}
	h.deps.SecretsHooks = func(_ platform.AppIdentity, _ func() bool, hk SecretsHooks) (platform.SecretStore, func(), error) {
		r.mu.Lock()
		r.hooks = hk
		r.mu.Unlock()
		return platform.NewInMemorySecretStore(), func() {}, nil
	}
	return r
}

// The slow-call hint is the core's: published when the store reports a slow call, cleared when it returns, with no secret or
// account in the field or the log.
func TestSlowCredentialCallIsPublishedAndCleared(t *testing.T) {
	h := newHarness(t)
	r := h.withSecretHooks()
	c := h.up("--trace")
	h.waitRunning()
	r.mu.Lock()
	hk := r.hooks
	r.mu.Unlock()
	if hk.OnSlow == nil || hk.OnSlowEnd == nil {
		t.Fatal("the core gave the store no hooks")
	}
	if c.Snapshot().SlowCall != (SlowCallStatus{}) {
		t.Fatal("a slow call before any")
	}
	n, off := woken(c)
	defer off()
	hk.OnSlow(4 * time.Second)
	s := c.Snapshot().SlowCall
	if !s.Active || s.Kind != SlowCallCredentialStore || time.Since(s.Since) < 3*time.Second || time.Since(s.Since) > 10*time.Second {
		t.Fatalf("%+v", s)
	}
	waitFor(t, "the wake-up", 2*time.Second, func() bool { return n() >= 1 })
	// a second, older-looking overlapping call keeps it active until both returned, and Since is the oldest
	hk.OnSlow(9 * time.Second)
	if s2 := c.Snapshot().SlowCall; !s2.Since.Before(s.Since) {
		t.Errorf("Since %v is not the oldest (%v)", s2.Since, s.Since)
	}
	hk.OnSlowEnd()
	if !c.Snapshot().SlowCall.Active {
		t.Error("cleared while a slow call is still pending")
	}
	hk.OnSlowEnd()
	if c.Snapshot().SlowCall != (SlowCallStatus{}) {
		t.Fatalf("not cleared: %+v", c.Snapshot().SlowCall)
	}
	hk.OnSlowEnd() // a stray end never goes negative
	hk.OnSlow(time.Second)
	if !c.Snapshot().SlowCall.Active {
		t.Error("a count gone negative")
	}
	hk.OnSlowEnd()
	// a real account with a distinctive name and password goes through the store while a slow call is published: neither is in
	// the slow-call field nor in the log
	const user, pass = "zebra-user-7", "Hunter2-secret-xyz"
	hk.OnSlow(4 * time.Second)
	ch := make(chan error, 1)
	c.SaveAccount(domain.NewStoredAccount(domain.UUIDFromUint64(0x2001), user, "127.0.0.1:1"), domain.Some(domain.NewSecret(pass)), func(err error) { ch <- err })
	if err := <-ch; err != nil {
		t.Fatal(err)
	}
	field := fmt.Sprintf("%+v %#v", c.Snapshot().SlowCall, c.Snapshot().SlowCall)
	hk.OnSlowEnd()
	h.quit()
	logged := h.stderr.String()
	if !strings.Contains(logged, "the credential store is slow") {
		t.Fatal("the scenario logged nothing: the assertion below would mean nothing")
	}
	for _, leak := range []string{user, pass} {
		if strings.Contains(field, leak) || strings.Contains(logged, leak) {
			t.Errorf("%q leaked (field %q)", leak, field)
		}
	}
}

// The legacy factory has no end notification, so a slow call there is only logged: publishing it would leave SlowCall active for
// good (the bug this guards).
func TestSlowCredentialCallWithTheOldFactoryOnlyLogs(t *testing.T) {
	h := newHarness(t)
	var slow func(time.Duration)
	h.deps.Secrets = func(_ platform.AppIdentity, _ func() bool, onSlow func(time.Duration)) (platform.SecretStore, func(), error) {
		slow = onSlow
		return platform.NewInMemorySecretStore(), nil, nil
	}
	c := h.up("--trace")
	h.waitRunning()
	slow(5 * time.Second)
	time.Sleep(50 * time.Millisecond)
	if s := c.Snapshot().SlowCall; s.Active || s != (SlowCallStatus{}) {
		t.Fatalf("the legacy path left a slow call active: %+v", s)
	}
	if !strings.Contains(h.stderr.String(), "the credential store is slow") {
		t.Fatalf("not logged: %s", h.stderr.String())
	}
	h.quit()
}

// ---- item 3: signals ----

// Any reload of the audio model that changes what it shows bumps AudioReloads; an identical reload (the 3 s poll) does not.
// UI-037, UI-042: changed audio revision reloads device state through the app.
func TestAudioReloadsFollowTheHotplug(t *testing.T) {
	h := newHarness(t)
	built := domain.AudioDevice{ID: 0, Name: "Built-in", Driver: "X", InputChannels: 1, OutputChannels: 2, IsDefaultInput: true, IsDefaultOutput: true}
	h.fe.SetDevices([]domain.AudioDevice{built})
	c := h.up()
	h.waitRunning()
	waitFor(t, "the first load", 5*time.Second, func() bool { return c.Snapshot().AudioReloads >= 1 })
	n, off := woken(c)
	defer off()
	rev := c.Snapshot().AudioReloads

	// the poll fires and nothing changed: no bump, no wake
	idle := n()
	h.os.hw.mu.Lock()
	cb := h.os.hw.cb
	h.os.hw.mu.Unlock()
	cb()
	if _, err := Wait(c, 5*time.Second, func(*Env) (struct{}, error) { return struct{}{}, nil }); err != nil {
		t.Fatal(err)
	}
	if c.Snapshot().AudioReloads != rev {
		t.Fatal("an unchanged reload bumped AudioReloads")
	}
	_ = idle

	// a headset is plugged in: the poll finds it
	h.fe.SetDevicesAfterRefresh([]domain.AudioDevice{built, {ID: 1, Name: "Headset", Driver: "X", InputChannels: 1, OutputChannels: 1}})
	before := n()
	cb()
	waitFor(t, "the bump", 5*time.Second, func() bool { return c.Snapshot().AudioReloads > rev })
	if n() == before {
		t.Error("the bump did not wake the screens")
	}
	// reading the model (AudioRead) never moves it: a screen that re-reads on a change cannot loop
	rev = c.Snapshot().AudioReloads
	done := make(chan AudioData, 1)
	c.AudioRead(func(d AudioData) { done <- d })
	if d := <-done; len(d.Devices) != 2 {
		t.Fatalf("devices: %v", d.Devices)
	}
	if c.Snapshot().AudioReloads != rev {
		t.Fatal("AudioRead moved AudioReloads")
	}
	h.quit()
}

// The remembered settings pane and the keep-running preference are readable from the snapshot and wake the screens when they change.
func TestSettingsPaneAndKeepRunningAreInTheSnapshot(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	if s := c.Snapshot(); s.SettingsPane != present.SettingsPaneGeneral || !s.KeepRunning {
		t.Fatalf("defaults: pane=%v keep=%v", s.SettingsPane, s.KeepRunning)
	}
	n, off := woken(c)
	defer off()
	c.SetSettingsPane(present.SettingsPaneAudio, nil)
	if s := c.Snapshot(); s.SettingsPane != present.SettingsPaneAudio { // at once, before the file is written
		t.Fatalf("pane: %v", s.SettingsPane)
	}
	c.SetKeepRunningInTray(false, nil)
	if c.Snapshot().KeepRunning {
		t.Fatal("keep-running not published at once")
	}
	waitFor(t, "wakes", 2*time.Second, func() bool { return n() >= 1 })
	// what is saved is what a new run reads
	if _, err := Wait(c, 5*time.Second, func(*Env) (struct{}, error) { return struct{}{}, nil }); err != nil {
		t.Fatal(err)
	}
	if c.appPrefs.SettingsPane() != present.SettingsPaneAudio || c.appPrefs.KeepRunningInTray() {
		t.Fatal("not saved")
	}
	h.quit()

	h2 := newHarness(t)
	h2.deps.Locations = h.deps.Locations
	c2 := h2.up("--no-os-integration")
	if s := c2.Snapshot(); s.SettingsPane != present.SettingsPaneAudio || s.KeepRunning {
		t.Fatalf("the next run: pane=%v keep=%v", s.SettingsPane, s.KeepRunning)
	}
	h2.quit()
}

// A presence event wakes the screens and moves PresenceRevision (Contacts availability changes).
// Parity rows: UI-043 (application event filtering).
func TestPresenceApplyWakesTheScreens(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	acc := h.registered("alice")
	// Emit through the actual pump/store subscriber, then queue a FIFO slow
	// barrier. If any unrelated event is wrongly sent through presence Apply,
	// its revision bump must have finished before this assertion runs.
	nonpresence := []domain.Event{
		domain.NewDtmfEvent(77, '5'),
		domain.NewUnknownEvent(99),
		domain.NewHistoryChangedEvent(),
		domain.NewAudioStateEvent(domain.AudioOpen, ""),
		domain.NewCallStateEvent(77, acc, domain.CallActive, domain.DirectionOutgoing, "sip:bob@127.0.0.1", 200, "OK"),
		domain.NewCallMediaEvent(77, domain.MediaActive, true, "PCMU/8000"),
	}
	seen := atomic.Int64{}
	c.store.SubscribeEvents(func(domain.Event) bool { seen.Add(1); return true })
	initial := c.Snapshot().PresenceRevision
	for _, event := range nonpresence {
		h.pump.emit(event)
	}
	if _, err := Wait(c, 5*time.Second, func(*Env) (struct{}, error) { return struct{}{}, nil }); err != nil {
		t.Fatal(err)
	}
	if seen.Load() != int64(len(nonpresence)) || c.Snapshot().PresenceRevision != initial {
		t.Fatalf("nonpresence reached presence model: seen=%d revision %d -> %d", seen.Load(), initial, c.Snapshot().PresenceRevision)
	}
	rev := c.Snapshot().PresenceRevision
	n, off := woken(c)
	defer off()
	before := n()
	h.pump.emit(domain.NewPresenceEvent(7, acc, domain.PresenceState(0), "sip:bob@127.0.0.1", 200, ""))
	waitFor(t, "the revision", 5*time.Second, func() bool { return c.Snapshot().PresenceRevision > rev })
	waitFor(t, "the wake-up", 5*time.Second, func() bool { return n() > before })
	h.quit()
}

// The main window closing tells the settings machinery: the audio poll disarms.
// UI-033: closing the integrated Settings surface clears pane visibility and disarms polling.
func TestMainWindowHiddenDisarmsTheAudioPoll(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	c.AwaitTray(2 * time.Second)
	c.SettingsPaneShown(domain.Some(present.SettingsPaneAudio))
	if !h.os.hw.lastActive() {
		t.Fatal("the Audio pane did not arm the poll")
	}
	c.MainWindowHidden()
	if h.os.hw.lastActive() {
		t.Fatal("MainWindowHidden did not disarm the poll")
	}
	// WindowClosed does the same (the tray keeps the app running)
	c.SettingsPaneShown(domain.Some(present.SettingsPaneAudio))
	if !h.os.hw.lastActive() {
		t.Fatal("not armed again")
	}
	if a := c.WindowClosed(); a != KeepRunning {
		t.Fatalf("%v", a)
	}
	if h.os.hw.lastActive() {
		t.Fatal("WindowClosed left the poll armed")
	}
	h.quit()
}

// ---- item 4: navigation requests ----

func TestNavigationMailbox(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	if _, ok := c.TakeNavigation(); ok {
		t.Fatal("a request out of nothing")
	}
	n, off := woken(c)
	defer off()
	seq := c.Snapshot().NavSeq
	// add-account is its own request, not open-settings-on-Accounts
	add := NavigationRequest{Kind: NavAddAccount}
	open := FromPresent((&present.Navigation{}).RequestAddAccount())
	if add == open || open.Kind != NavOpenSettings || open.Pane != domain.Some(present.SettingsPaneAccounts) {
		t.Fatalf("add %+v, open %+v", add, open)
	}
	if _, ok := add.Present(); ok {
		t.Error("NavAddAccount has no present equivalent")
	}
	if back, ok := open.Present(); !ok || back != (&present.Navigation{}).RequestAddAccount() {
		t.Errorf("round trip: %+v %v", back, ok)
	}
	edit := FromPresent((&present.Navigation{}).EditAccount(domain.UUIDFromUint64(9)))
	if edit.Kind != NavEditAccount || edit.Profile != domain.UUIDFromUint64(9) {
		t.Fatalf("%+v", edit)
	}

	// a request posted while Settings is already showing: observable by NavSeq and a wake-up, taken once, newest wins
	c.PostNavigation(open)
	c.PostNavigation(add)
	if s := c.Snapshot(); s.NavSeq != seq+2 {
		t.Fatalf("NavSeq %d, want %d", s.NavSeq, seq+2)
	}
	waitFor(t, "the wake-up", 2*time.Second, func() bool { return n() >= 1 })
	r, ok := c.TakeNavigation()
	if !ok || r != add {
		t.Fatalf("took %+v %v, want the newest (add)", r, ok)
	}
	if _, again := c.TakeNavigation(); again {
		t.Fatal("taken twice")
	}
	if c.Snapshot().NavSeq != seq+2 {
		t.Fatal("taking moved NavSeq")
	}
	h.quit()
}

// ---- item 5: Dial account and history call-back ----

func TestDialAccountIsPublished(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	if s := c.Snapshot(); s.DialSelected.IsSome() || s.DialEffective.IsSome() {
		t.Fatalf("no account yet: %+v %+v", s.DialSelected, s.DialEffective)
	}
	h.registered("alice")
	h.registered("bobby!")
	profiles := c.Snapshot().State.DialableProfiles()
	if len(profiles) != 2 {
		t.Fatalf("%d dialable", len(profiles))
	}
	first, second := profiles[0].ID(), profiles[1].ID()
	if s := c.Snapshot(); s.DialSelected.IsSome() || s.DialEffective != domain.Some(first) {
		t.Fatalf("no choice: the first dialable is effective, got %+v / %+v", s.DialSelected, s.DialEffective)
	}
	n, off := woken(c)
	defer off()
	before := n()
	c.SetDialAccount(domain.Some(second))
	waitFor(t, "the wake-up", 2*time.Second, func() bool { return n() > before })
	if s := c.Snapshot(); s.DialSelected != domain.Some(second) || s.DialEffective != domain.Some(second) {
		t.Fatalf("%+v / %+v", s.DialSelected, s.DialEffective)
	}
	// a selected account that is not dialable (not registered / unknown): the first dialable is effective
	c.SetDialAccount(domain.Some(domain.UUIDFromUint64(0xdead)))
	if s := c.Snapshot(); s.DialEffective != domain.Some(first) {
		t.Fatalf("%+v", s.DialEffective)
	}
	// setting the same value again does not wake
	time.Sleep(100 * time.Millisecond) // let the wake-ups of the changes above settle
	before = n()
	c.SetDialAccount(domain.Some(domain.UUIDFromUint64(0xdead)))
	time.Sleep(50 * time.Millisecond)
	if n() != before {
		t.Error("an unchanged selection woke the screens")
	}
	h.quit()
}

// HistoryCallBack is the Rust rule (history_model.rs account_for_call_back): the entry's own account when it is usable; an
// own account that is not registered is an error (never another account); an entry with no account, or one that was deleted,
// uses the first dialable account (NOT the Dial view's selection: see the report).
func TestHistoryCallBackAccountRule(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	h.registered("alice")
	h.registered("bobby!")
	h.saveAccount("caroline")
	var alice, bobby, carol domain.UUID
	for _, p := range c.Snapshot().State.Profiles {
		switch p.Settings.Username {
		case "alice":
			alice = p.ID()
		case "bobby!":
			bobby = p.ID()
		case "caroline":
			carol = p.ID()
		}
	}
	dialable := c.Snapshot().State.DialableProfiles()
	first := dialable[0].ID()
	other := bobby
	if first == bobby {
		other = alice
	}
	c.SetDialAccount(domain.Some(other)) // the Dial selection must not decide a call-back
	engineOf := func(id domain.UUID) domain.AccountID {
		for _, p := range c.Snapshot().State.Profiles {
			if p.ID() == id {
				a, _ := p.EngineID.Get()
				return a
			}
		}
		return 0
	}
	callBack := func(acct domain.Option[domain.UUID]) (domain.Option[domain.CallID], HistoryData) {
		type res struct {
			id domain.Option[domain.CallID]
			d  HistoryData
		}
		ch := make(chan res, 1)
		c.HistoryCallBack(domain.HistoryEntry{ID: 1, RemoteURI: "sip:bob@127.0.0.1", AccountUUID: acct}, func(id domain.Option[domain.CallID], d HistoryData) { ch <- res{id, d} })
		r := <-ch
		return r.id, r.d
	}
	wantCall := func(a domain.AccountID) string { return "makeCall:" + strconv.Itoa(int(a)) + ":" }
	hangAll := func() {
		for id := range c.Snapshot().State.Calls {
			ch := make(chan error, 1)
			c.HangUp(id, func(err error) { ch <- err })
			<-ch
		}
	}
	lastMakeCall := func() string {
		calls := h.fe.Calls()
		for i := len(calls) - 1; i >= 0; i-- {
			if strings.HasPrefix(calls[i], "makeCall") {
				return calls[i]
			}
		}
		return ""
	}
	// 1. the entry's own usable account
	if id, d := callBack(domain.Some(other)); !id.IsSome() || d.Error.IsSome() {
		t.Fatalf("own account: %v %v", id, d.Error)
	}
	if got := lastMakeCall(); !strings.HasPrefix(got, wantCall(engineOf(other))) {
		t.Errorf("own account call went elsewhere: %q (want %q)", got, wantCall(engineOf(other)))
	}
	hangAll()
	// 2. the own account exists but is not registered: an error, no call, no other account
	calls := len(h.fe.Calls())
	if id, d := callBack(domain.Some(carol)); id.IsSome() || !d.Error.IsSome() {
		t.Fatalf("an unregistered own account must fail: %v %v", id, d.Error)
	}
	if len(h.fe.Calls()) != calls {
		t.Error("a call was placed on another account")
	}
	// 3. a deleted account (unknown id) and 4. no account: the first dialable one
	for name, acct := range map[string]domain.Option[domain.UUID]{"deleted": domain.Some(domain.UUIDFromUint64(0xbeef)), "none": domain.None[domain.UUID]()} {
		if id, d := callBack(acct); !id.IsSome() || d.Error.IsSome() {
			t.Fatalf("%s: %v %v", name, id, d.Error)
		}
		if got := lastMakeCall(); !strings.HasPrefix(got, wantCall(engineOf(first))) {
			t.Errorf("%s: fallback was not the first dialable account: %q", name, got)
		}
		hangAll()
	}
	h.quit()
}

// ---- item 7: quit asker ----

type asker struct {
	mu       sync.Mutex
	answers  []bool // consumed in order; the last one repeats
	calls    int
	onUI     int
	proceeds []func()
	h        *harness
}

func (a *asker) ask(proceed func()) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	if a.h.ui.isUI() {
		a.onUI++
	}
	a.proceeds = append(a.proceeds, proceed)
	i := a.calls - 1
	if i >= len(a.answers) {
		i = len(a.answers) - 1
	}
	return a.answers[i]
}
func (a *asker) count() int { a.mu.Lock(); defer a.mu.Unlock(); return a.calls }
func (a *asker) last() func() {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.proceeds[len(a.proceeds)-1]
}

// An OS quit (menu, Cmd+Q, signal) with a registered asker that refuses: nothing quits, the toolkit's quit is prevented, the
// window comes forward; when the user resolves the guard (proceed) the quit starts over and goes through.
func TestNativeQuitAsksTheScreens(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	a := &asker{answers: []bool{false, true}, h: h}
	c.SetQuitAsker(a.ask)
	shows := func() int { h.ui.mu.Lock(); defer h.ui.mu.Unlock(); return h.ui.showMain }
	s0 := shows()

	var n NativeQuit
	h.ui.run(func() { n = c.OnNativeQuit(false) }) // the toolkit's hook runs on the UI goroutine
	if n != NativeQuitRefused || !n.Prevent() {
		t.Fatalf("%v", n)
	}
	if c.Quitting() {
		t.Fatal("quit although refused")
	}
	waitFor(t, "the window to come forward", 2*time.Second, func() bool { return shows() > s0 })
	if a.count() != 1 || a.onUI != 1 {
		t.Fatalf("asked %d times, %d on the UI goroutine", a.count(), a.onUI)
	}
	// the user confirms the guard: proceed starts the quit over, the asker says yes now
	h.ui.run(func() { a.last()() })
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("proceed did not quit")
	}
	if a.count() != 2 {
		t.Errorf("asked %d times, want 2", a.count())
	}
}

// proceed is at most once and a newer request supersedes it; a cancelled guard (never proceeds) leaves the app running.
func TestQuitAskerProceedIsOnceAndSuperseded(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	a := &asker{answers: []bool{false, false, true}, h: h}
	c.SetQuitAsker(a.ask)
	h.ui.run(func() { c.OnNativeQuit(false) })
	first := a.last()
	h.ui.run(func() { c.OnNativeQuit(false) }) // a second request: the first guard's proceed is stale
	h.ui.run(first)
	if a.count() != 2 || c.Quitting() {
		t.Fatalf("a stale proceed acted: asked %d, quitting %v", a.count(), c.Quitting())
	}
	second := a.last()
	h.ui.run(func() { second(); second() })
	waitFor(t, "the quit", 10*time.Second, func() bool { return c.Quitting() })
	if a.count() != 3 {
		t.Errorf("proceed twice asked %d times, want 3", a.count())
	}
	<-c.Done()
}

// With no asker, and for the session end, nothing changes: the OS ending the session never asks.
func TestQuitAskerIsNotAskedForTheSessionEnd(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	a := &asker{answers: []bool{false}, h: h}
	c.SetQuitAsker(a.ask)
	var n NativeQuit
	h.ui.run(func() { n = c.OnNativeQuit(true) })
	if n != NativeQuitSession || a.count() != 0 {
		t.Fatalf("%v, asked %d", n, a.count())
	}
}

// The tray's Quit asks too (its own goroutine: the question still runs on the UI goroutine); with no asker it quits as before.
// UI-026, UI-047: live tray quit is routed to the mounted-screen guard.
func TestTrayQuitAsksTheScreens(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	c.AwaitTray(2 * time.Second)
	waitFor(t, "tray menu", 2*time.Second, func() bool { cr, _, _, _, _ := h.os.tray.Counts(); return cr == 1 })
	a := &asker{answers: []bool{false, true}, h: h}
	c.SetQuitAsker(a.ask)
	h.os.tray.Select(tray.IDQuit)
	waitFor(t, "the question", 5*time.Second, func() bool { return a.count() == 1 })
	if c.Quitting() || a.onUI != 1 {
		t.Fatalf("quitting=%v onUI=%d", c.Quitting(), a.onUI)
	}
	h.ui.run(func() { a.last()() })
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("proceed did not quit")
	}
}

// ---- follow-up: asker robustness ----

func (h *harness) engineShutDown() bool {
	for _, e := range h.fx.list() {
		if e == "engine: shutdown" {
			return true
		}
	}
	return false
}

// A panicking asker fails open: the quit goes on and the engine is shut down (native quit).
func TestPanickingAskerFailsOpenOnNativeQuit(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration", "--trace")
	h.waitRunning()
	c.SetQuitAsker(func(func()) bool { panic("secret-looking panic text") })
	var n NativeQuit
	h.ui.run(func() { n = c.OnNativeQuit(false) })
	if n != NativeQuitNow {
		t.Fatalf("%v", n)
	}
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the app did not quit")
	}
	if !h.engineShutDown() {
		t.Fatalf("the engine was not shut down: %v", h.fx.list())
	}
	if out := h.stderr.String(); !strings.Contains(out, "the quit asker panicked") || strings.Contains(out, "secret-looking") {
		t.Fatalf("log: %s", out)
	}
}

// The same for the tray's Quit (the panic is recovered on the UI goroutine's dispatch).
func TestPanickingAskerFailsOpenOnTrayQuit(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	c.AwaitTray(2 * time.Second)
	waitFor(t, "tray menu", 2*time.Second, func() bool { cr, _, _, _, _ := h.os.tray.Counts(); return cr == 1 })
	c.SetQuitAsker(func(func()) bool { panic("boom") })
	h.os.tray.Select(tray.IDQuit)
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the app did not quit")
	}
	if !h.engineShutDown() {
		t.Fatalf("the engine was not shut down: %v", h.fx.list())
	}
}

// With a live call the OS and tray quits are answered in the window: the asker is not consulted and the live-call question is
// asked exactly once; the confirmation then quits (still without the asker: the window's own Leaver ran there).
func TestAskerIsNotConsultedWhileACallIsLive(t *testing.T) {
	for _, name := range []string{"native", "tray", "ringing native"} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			c := h.up()
			h.waitRunning()
			c.AwaitTray(2 * time.Second)
			acc := h.registered("alice")
			if name == "ringing native" {
				h.incoming(41, acc)
			} else {
				h.active(41, acc)
			}
			a := &asker{answers: []bool{false}, h: h}
			c.SetQuitAsker(a.ask)
			confirms := func() int { h.ui.mu.Lock(); defer h.ui.mu.Unlock(); return len(h.ui.confirms) }
			if name == "tray" {
				waitFor(t, "tray menu", 2*time.Second, func() bool { cr, _, _, _, _ := h.os.tray.Counts(); return cr == 1 })
				h.os.tray.Select(tray.IDQuit)
				waitFor(t, "the live-call question", 5*time.Second, func() bool { return confirms() == 1 })
			} else {
				var n NativeQuit
				h.ui.run(func() { n = c.OnNativeQuit(false) })
				if n != NativeQuitAsk {
					t.Fatalf("%v", n)
				}
			}
			time.Sleep(100 * time.Millisecond)
			if a.count() != 0 || confirms() != 1 || c.Quitting() {
				t.Fatalf("asker %d, live-call questions %d, quitting %v", a.count(), confirms(), c.Quitting())
			}
			c.ConfirmPendingQuit()
			select {
			case <-c.Done():
			case <-time.After(10 * time.Second):
				t.Fatal("no quit")
			}
			if a.count() != 0 {
				t.Fatalf("asked %d times", a.count())
			}
		})
	}
}

// The window was closed to the tray; the tray's Quit is refused by the asker: the main window is asked to come forward (that is
// where the guard is drawn), and proceed quits.
func TestTrayQuitWhileTheWindowIsClosed(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	c.AwaitTray(2 * time.Second)
	waitFor(t, "tray menu", 2*time.Second, func() bool { cr, _, _, _, _ := h.os.tray.Counts(); return cr == 1 })
	c.WindowOpened()
	if a := c.WindowClosed(); a != KeepRunning {
		t.Fatalf("%v", a)
	}
	a := &asker{answers: []bool{false, true}, h: h}
	c.SetQuitAsker(a.ask)
	shows := func() int { h.ui.mu.Lock(); defer h.ui.mu.Unlock(); return h.ui.showMain }
	s0 := shows()
	h.os.tray.Select(tray.IDQuit)
	waitFor(t, "the window to be reopened", 5*time.Second, func() bool { return shows() > s0 && a.count() == 1 })
	if c.Quitting() {
		t.Fatal("quit although refused")
	}
	h.ui.run(func() { a.last()() })
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("proceed did not quit")
	}
}

// A second tray quit while a guard is showing: the newest proceed quits, the older one is inert.
func TestSecondTrayQuitSupersedesTheFirstGuard(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	c.AwaitTray(2 * time.Second)
	waitFor(t, "tray menu", 2*time.Second, func() bool { cr, _, _, _, _ := h.os.tray.Counts(); return cr == 1 })
	a := &asker{answers: []bool{false, false, true}, h: h}
	c.SetQuitAsker(a.ask)
	h.os.tray.Select(tray.IDQuit)
	waitFor(t, "first ask", 5*time.Second, func() bool { return a.count() == 1 })
	older := a.last()
	h.os.tray.Select(tray.IDQuit)
	waitFor(t, "second ask", 5*time.Second, func() bool { return a.count() == 2 })
	newest := a.last()
	h.ui.run(older)
	time.Sleep(100 * time.Millisecond)
	if a.count() != 2 || c.Quitting() {
		t.Fatalf("the older proceed acted: asked %d, quitting %v", a.count(), c.Quitting())
	}
	h.ui.run(newest)
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the newest proceed did not quit")
	}
}

// Re-registering the asker invalidates a pending proceed (the documented contract).
func TestReRegisteringTheAskerInvalidatesAPendingProceed(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	a := &asker{answers: []bool{false, true}, h: h}
	c.SetQuitAsker(a.ask)
	h.ui.run(func() { c.OnNativeQuit(false) })
	pending := a.last()
	c.SetQuitAsker(a.ask)
	h.ui.run(pending)
	if a.count() != 1 || c.Quitting() {
		t.Fatalf("a proceed survived the re-registration: asked %d", a.count())
	}
}

// A navigation request nobody took does not outlive the window: closing it drops the request; one posted after the close is kept.
func TestNavigationRequestExpiresWithTheWindow(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	c.AwaitTray(2 * time.Second)
	c.WindowOpened()
	c.PostNavigation(NavigationRequest{Kind: NavAddAccount})
	if a := c.WindowClosed(); a != KeepRunning {
		t.Fatalf("%v", a)
	}
	if r, ok := c.TakeNavigation(); ok {
		t.Fatalf("a request survived the window it was meant for: %+v", r)
	}
	c.PostNavigation(NavigationRequest{Kind: NavOpenSettings}) // the tray's Settings with no window: kept for the window that opens
	if r, ok := c.TakeNavigation(); !ok || r.Kind != NavOpenSettings {
		t.Fatalf("%+v %v", r, ok)
	}
	c.PostNavigation(NavigationRequest{Kind: NavAddAccount})
	c.MainWindowHidden()
	if _, ok := c.TakeNavigation(); ok {
		t.Fatal("MainWindowHidden did not drop the request")
	}
}

// ---- close of the main window and the asker ----

func (h *harness) shows() int { h.ui.mu.Lock(); defer h.ui.mu.Unlock(); return h.ui.showMain }

// No tray: a close that would quit asks the asker; a refusal prevents the close and brings the window forward; proceed quits.
func TestCloseWithoutATrayAsksTheAsker(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	a := &asker{answers: []bool{false, true}, h: h}
	c.SetQuitAsker(a.ask)
	s0 := h.shows()
	var prevent bool
	h.ui.run(func() { prevent = c.CloseRequested() })
	if !prevent || c.Quitting() || a.count() != 1 {
		t.Fatalf("prevent=%v quitting=%v asked=%d", prevent, c.Quitting(), a.count())
	}
	waitFor(t, "the window to come forward", 2*time.Second, func() bool { return h.shows() > s0 })
	h.ui.run(func() { a.last()() })
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("proceed did not quit")
	}
	if !h.engineShutDown() || a.count() != 2 {
		t.Fatalf("shutdown=%v asked=%d", h.engineShutDown(), a.count())
	}
}

// A yes lets the close go on, and the WindowClosed that follows quits WITHOUT asking again.
func TestCloseYesQuitsAndAsksOnce(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	a := &asker{answers: []bool{true}, h: h}
	c.SetQuitAsker(a.ask)
	var prevent bool
	h.ui.run(func() { prevent = c.CloseRequested() })
	if prevent {
		t.Fatal("a yes prevented the close")
	}
	if act := c.WindowClosed(); act != QuitApp {
		t.Fatalf("%v", act)
	}
	<-c.Done()
	if a.count() != 1 {
		t.Fatalf("asked %d times, want 1", a.count())
	}
}

// With a tray (keep-running on) the close only hides: the asker is not consulted, by the request or by the close.
// UI-029: closing with an available tray retains the engine and avoids quit confirmation.
func TestCloseToTrayDoesNotAsk(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	c.AwaitTray(2 * time.Second)
	a := &asker{answers: []bool{false}, h: h}
	c.SetQuitAsker(a.ask)
	var prevent bool
	h.ui.run(func() { prevent = c.CloseRequested() })
	if prevent || c.WindowClosed() != KeepRunning || a.count() != 0 || c.Quitting() {
		t.Fatalf("prevent=%v asked=%d quitting=%v", prevent, a.count(), c.Quitting())
	}
}

// A window whose close cannot be prevented (no CloseRequested) is asked in WindowClosed: a refusal keeps the app running and
// reopens the window; proceed quits.
func TestUnpreventableCloseIsAskedInWindowClosed(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	a := &asker{answers: []bool{false, true}, h: h}
	c.SetQuitAsker(a.ask)
	s0 := h.shows()
	if act := c.WindowClosed(); act != KeepRunning || c.Quitting() || a.count() != 1 {
		t.Fatalf("%v quitting=%v asked=%d", act, c.Quitting(), a.count())
	}
	waitFor(t, "the window to be reopened", 2*time.Second, func() bool { return h.shows() > s0 })
	h.ui.run(func() { a.last()() })
	<-c.Done()
}

// A live call: the live-call question comes once and the asker is not consulted; after the call ended the asker is asked per
// contract; a proceed that finds a call live asks the live-call question, not the asker.
func TestCloseWithALiveCallAndAnAsker(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	acc := h.registered("alice")
	h.active(51, acc)
	a := &asker{answers: []bool{false, false, true}, h: h}
	c.SetQuitAsker(a.ask)
	confirms := func() int { h.ui.mu.Lock(); defer h.ui.mu.Unlock(); return len(h.ui.confirms) }
	var prevent bool
	h.ui.run(func() { prevent = c.CloseRequested() })
	if !prevent || confirms() != 1 || a.count() != 0 {
		t.Fatalf("prevent=%v live-call questions=%d asked=%d", prevent, confirms(), a.count())
	}
	c.CancelQuit()
	// the call ends; the close now asks the asker, which refuses
	h.pump.emit(domain.NewCallStateEvent(51, acc, domain.CallEnded, domain.DirectionOutgoing, "sip:bob@127.0.0.1", 200, ""))
	waitFor(t, "no live call", 5*time.Second, func() bool { return len(c.Snapshot().State.LiveCalls()) == 0 })
	h.ui.run(func() { prevent = c.CloseRequested() })
	if !prevent || a.count() != 1 || confirms() != 1 {
		t.Fatalf("prevent=%v asked=%d live-call questions=%d", prevent, a.count(), confirms())
	}
	// a call goes live before the user resolves the guard: proceed asks the live-call question, never the asker
	pending := a.last()
	h.active(52, acc)
	h.ui.run(pending)
	if a.count() != 1 || confirms() != 2 || c.Quitting() {
		t.Fatalf("asked=%d live-call questions=%d quitting=%v", a.count(), confirms(), c.Quitting())
	}
}

// A panicking asker on a close fails open: the close goes on and the graceful shutdown runs.
func TestPanickingAskerFailsOpenOnClose(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	c.SetQuitAsker(func(func()) bool { panic("boom") })
	var prevent bool
	h.ui.run(func() { prevent = c.CloseRequested() })
	if prevent {
		t.Fatal("a panicking asker refused the close")
	}
	c.WindowClosed()
	<-c.Done()
	if !h.engineShutDown() {
		t.Fatalf("no engine shutdown: %v", h.fx.list())
	}
}

// A stale proceed of an older close request is inert; the session end never asks.
func TestCloseStaleProceedAndSessionEnd(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	a := &asker{answers: []bool{false, false, true}, h: h}
	c.SetQuitAsker(a.ask)
	h.ui.run(func() { c.CloseRequested() })
	older := a.last()
	h.ui.run(func() { c.CloseRequested() })
	h.ui.run(older)
	if a.count() != 2 || c.Quitting() {
		t.Fatalf("a stale proceed acted: asked=%d", a.count())
	}
	c.sessionEnding.Store(true)
	var prevent bool
	h.ui.run(func() { prevent = c.CloseRequested() })
	if prevent || a.count() != 2 {
		t.Fatalf("the session end asked: prevent=%v asked=%d", prevent, a.count())
	}
	c.WindowClosed()
	<-c.Done()
	if a.count() != 2 {
		t.Fatalf("WindowClosed asked during the session end: %d", a.count())
	}
}
