package app

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/platform/attention"
	"dringgphone/desktop/internal/platform/autostart"
	"dringgphone/desktop/internal/platform/micaccess"
	"dringgphone/desktop/internal/platform/notify"
	"dringgphone/desktop/internal/platform/ringtone"
	"dringgphone/desktop/internal/platform/tray"
	"dringgphone/desktop/internal/platform/urlhandler"
)

// networkPollDelay is how long after a network or wake event the coordinator is polled (Rust 1100 ms, after its 1 s
// coalescing window).
const networkPollDelay = 1100 * time.Millisecond

// TrayAvailability is what Settings > General shows for the tray (Rust `TrayAvailability`).
type TrayAvailability int

const (
	// TrayNotOffered: no tray in this run (no OS integration, or this OS offers none): no row.
	TrayNotOffered TrayAvailability = iota
	// TrayPending: the icon is being created (the tray waits for the toolkit to be ready).
	TrayPending
	// TrayShown: the icon exists.
	TrayShown
	// TrayHidden: the user turned it off.
	TrayHidden
	// TrayNoHost: the OS could show one but nothing hosts it (Linux without a StatusNotifierItem host).
	TrayNoHost
	// TrayFailed: creating it failed (Detail).
	TrayFailed
)

// TrayStatus is the availability of the tray and, for a failure, why.
type TrayStatus struct {
	Availability TrayAvailability
	Detail       string
}

// OSStatus is what Settings > General shows about the integrations. A run with `--no-os-integration` has Enabled false
// and the screens say "System integration is off".
type OSStatus struct {
	Enabled bool
	// Autostart is Unsupported when it is not offered (macOS, or no OS integration).
	Autostart autostart.State
	// Handler is the call-link registration; HasHandler false: not offered.
	Handler    urlhandler.Status
	HasHandler bool
	// Notifications is the authorisation the notification worker last read (AuthUnavailable without integration).
	Notifications platform.NotificationAuthorization
	// CustomRingtone: the app rings itself (so a notification never plays a sound).
	CustomRingtone bool
	// KeyTones: the app can play the tone of a dial key (absent with null audio); the setting is offered only then.
	KeyTones bool
	// LastErrorKind ("autostart" or "handler") and LastError are shown under the row that failed.
	LastErrorKind, LastError string
	// Microphone is the OS microphone privacy switch as the last probe read it (Windows: registry, read only; elsewhere
	// Unknown, as Rust). The Audio pane shows the notice and "Open microphone settings…" when Microphone.Denied(), opening
	// Microphone.SettingsURI with the OS-open intent. Re-probed at start, when the Audio pane is shown and when the audio
	// devices reload; never prompts. Unknown without OS integration.
	Microphone micaccess.Status
}

// disabledNotifier is the stand-in when notifications are not available (Rust UnavailableNotifier).
type disabledNotifier struct{}

func (disabledNotifier) Authorization() platform.NotificationAuthorization {
	return platform.AuthUnavailable
}
func (disabledNotifier) RequestAuthorization() platform.NotificationAuthorization {
	return platform.AuthUnavailable
}
func (disabledNotifier) Post(platform.NotificationContent) {}
func (disabledNotifier) Remove([]string)                   {}

// osState is the OS integration of the core (Rust `os::OsIntegration`). It exists only with OS integration. Every
// callback from the OS only enqueues (a queue job, a timer): nothing here blocks an OS thread or calls the engine.
type osState struct {
	c       *Core
	factory func(IntegrationContext) Integrations
	ig      Integrations

	started atomic.Bool

	notifier *notify.Notifier
	gated    *notify.Gated
	worker   *notify.Worker
	ring     *ringtone.Controller
	// ringLib is the ringtone backend's sound library (nil: no ringtone player, or one without a library). Slow lane only.
	ringLib ringtone.Library
	attn    *attention.Controller

	trayMu      sync.Mutex
	tray        *tray.Controller
	trayStat    TrayStatus
	trayDecided chan struct{}
	trayOnce    sync.Once

	fgMain, fgCall atomic.Bool
	audioPane      atomic.Bool
	anyLive        atomic.Bool

	statusMu     sync.Mutex
	autoState    autostart.State
	handlerState urlhandler.Status
	lastErrKind  string
	lastErr      string
	mic          micaccess.Status

	pollMu        sync.Mutex
	netPollTimer  Timer
	wakePollTimer Timer
	pollClosed    bool

	ctx    context.Context
	cancel context.CancelFunc
	// wg counts the notification primer; primeMu makes "closed, then wait" and "add" exclusive (a WaitGroup must not be
	// Added to concurrently with a Wait that may be at zero).
	wg          sync.WaitGroup
	primeMu     sync.Mutex
	primeClosed bool
	primeOnce   sync.Once

	dnsAtStart []string
	dnsLogged  atomic.Bool
}

func newOSState(c *Core) *osState {
	if c.opts.NoOSIntegration {
		return nil
	}
	o := &osState{c: c, factory: c.deps.Integrations, trayDecided: make(chan struct{}), trayStat: TrayStatus{Availability: TrayNotOffered}, autoState: autostart.Unsupported}
	o.ctx, o.cancel = context.WithCancel(context.Background())
	return o
}

// integrations is the backends for readers outside the queue: empty until start() published them (the atomic flag is the
// happens-before edge).
func (o *osState) integrations() Integrations {
	if !o.started.Load() {
		return Integrations{}
	}
	return o.ig
}

func (o *osState) foreground() bool { return o.fgMain.Load() || o.fgCall.Load() }

// start builds the backends and arms the sources. It runs on the queue worker (the factory may run a bounded system
// command, creating the tray waits for the toolkit), before the engine start job.
func (o *osState) start() {
	c := o.c
	if c.quitting.Load() {
		return // a quit began before this job ran: nothing is created
	}
	if o.factory != nil {
		o.ig = o.factory(IntegrationContext{Identity: c.identity, GOOS: c.deps.GOOS, Locations: c.loc, NullAudio: c.opts.NullAudio})
	}
	if c.opts.NullAudio {
		o.ig.Ringtone = nil // Rust: --null-audio removes the ringtone player
		o.ig.KeyTones = nil // and the app makes no sound of its own
	}
	loc := c.locz

	// notifications: surface -> notifier -> gated -> worker
	var base platform.Notifier = disabledNotifier{}
	if o.ig.NotifySurface != nil {
		n := notify.New(notify.Options{
			Surface: o.ig.NotifySurface, Sink: o.onNotificationAction, OS: o.ig.OS,
			OnError:    func(err error) { c.log.printf("notifications: %v", err) },
			PrimeTitle: loc.T(i18n.Notifications), PrimeBody: loc.T(i18n.NotificationsOn),
		})
		o.notifier, base = n, n
	}
	o.gated = notify.NewGated(base, o.foreground, o.ig.Ringtone != nil)
	o.worker = notify.StartWorker(loc, o.gated)
	c.steps.add("os: notifications")

	if o.ig.Ringtone != nil {
		o.ring = ringtone.NewController(o.ig.Ringtone, func(err error) { c.log.printf("ringtone unavailable: %v", err) })
		// Decode the sounds NOW (this job runs before the engine starts, so before any call can ring): a ringing call
		// then only starts a player of a sound that is already in memory.
		if lib, ok := o.ig.Ringtone.(ringtone.Library); ok {
			o.ringLib = lib
			c.loadRingtone(lib)
		}
	}
	if o.ig.AttentionWindow != nil {
		o.attn = attention.New(attention.Options{Window: o.ig.AttentionWindow, Policy: o.ig.AttentionPolicy})
	}
	if kt := o.ig.KeyTones; kt != nil {
		// decoded now, off the UI goroutine, so that the first key pressed is not late
		if err := kt.Preload(); err != nil {
			c.log.printf("key tones: a sound was not decoded: %v", err)
		}
		c.keyTonePlayer.Store(&kt)
	}
	c.steps.add("os: ringtone, attention")

	o.createTrayIfWanted()
	c.steps.add("os: tray")

	if o.ig.Network != nil {
		o.ig.Network.Start(o.onPath)
	}
	if o.ig.Wake != nil {
		o.ig.Wake.Start(o.onWake)
	}
	if o.ig.AudioHW != nil {
		o.ig.AudioHW.Start(o.onAudioHardware)
	}
	c.steps.add("os: sources")

	if c.deps.DNS != nil {
		o.dnsAtStart = c.deps.DNS()
	}
	o.refreshStatuses()
	o.refreshMic()
	o.started.Store(true)
	// The initial state: the tray shows it, the ringtone and notifications compare against an empty one.
	o.stateChanged(state.NewAppState(), c.store.State())
}

// ---- state-driven integrations ----

// stateChanged is called by the publisher goroutine for every change, in order.
func (o *osState) stateChanged(old, cur *state.AppState) {
	if !o.started.Load() {
		return
	}
	if o.ring != nil {
		o.ring.Set(present.ShouldRing(cur) || o.c.handoff.ring.Load()) // an incoming handoff rings too (handoff.go)
	}
	o.worker.StateChanged(old, cur)
	if o.attn != nil {
		o.attn.Update(old, cur)
	}
	o.trayMu.Lock()
	t := o.tray
	o.trayMu.Unlock()
	if t != nil {
		t.Update(tray.ViewOf(o.c.locz, cur))
	}
	live := false
	for _, call := range cur.Calls {
		if !call.IsEnded() {
			live = true
			break
		}
	}
	o.anyLive.Store(live)
	o.armAudioPoll()
	if o.notifier != nil && registeredAny(cur) {
		o.primeOnce.Do(func() {
			// The OS permission prompt appears now, at a calm moment, not on the first incoming call. It blocks while the
			// prompt is open: its own goroutine, bounded by the context (cancelled at shutdown).
			o.primeMu.Lock()
			if o.primeClosed {
				o.primeMu.Unlock()
				return
			}
			o.wg.Add(1)
			o.primeMu.Unlock()
			go func() {
				defer o.wg.Done()
				o.notifier.Prime(o.ctx, o.c.locz.T(i18n.Notifications), o.c.locz.T(i18n.NotificationsOn))
				o.worker.Refresh()
				o.c.signalUI() // the notification authorisation may have changed
			}()
		})
	}
}

func registeredAny(s *state.AppState) bool {
	for _, a := range s.Accounts {
		if a.Registration == domain.RegistrationRegistered {
			return true
		}
	}
	return false
}

func (o *osState) armAudioPoll() {
	if hw := o.integrations().AudioHW; hw != nil {
		hw.SetActive(o.anyLive.Load() || o.audioPane.Load())
	}
}

// ---- tray ----

func (o *osState) decideTray(s TrayStatus) {
	o.trayMu.Lock()
	o.trayStat = s
	o.trayMu.Unlock()
	if s.Availability != TrayPending {
		o.trayOnce.Do(func() { close(o.trayDecided) })
	}
	o.c.signalUI()
}

func (o *osState) createTrayIfWanted() {
	switch {
	case o.ig.TraySurface == nil:
		o.decideTray(TrayStatus{Availability: TrayNotOffered})
		return
	case !o.c.appPrefs.ShowTrayItem():
		o.decideTray(TrayStatus{Availability: TrayHidden})
		return
	}
	o.decideTray(TrayStatus{Availability: TrayPending})
	t := tray.New(tray.Options{
		Surface: o.ig.TraySurface, Sink: o.onTrayCommand, OS: o.ig.OS, Template: o.ig.TrayTemplate, HostAvailable: o.ig.TrayHost,
		OnAvailability: func(available bool, err error) {
			switch {
			case available:
				o.decideTray(TrayStatus{Availability: TrayShown})
			case err != nil:
				o.c.log.printf("tray unavailable: %v", err)
				o.decideTray(TrayStatus{Availability: TrayFailed, Detail: err.Error()})
			default:
				o.c.log.printf("tray unavailable: no tray host is running")
				o.decideTray(TrayStatus{Availability: TrayNoHost, Detail: "no tray host is running"})
			}
		},
	})
	o.trayMu.Lock()
	o.tray = t
	o.trayMu.Unlock()
	t.Update(tray.ViewOf(o.c.locz, o.c.store.State()))
}

func (o *osState) closeTray() {
	o.trayMu.Lock()
	t := o.tray
	o.tray = nil
	o.trayMu.Unlock()
	if t != nil {
		if err := t.Close(); err != nil {
			o.c.log.printf("tray: %v", err)
		}
	}
}

// onTrayCommand handles a tray click (its own goroutine).
func (o *osState) onTrayCommand(cmd tray.Command) {
	c := o.c
	switch cmd.Kind {
	case tray.CommandShowWindow:
		if len(c.store.State().LiveCalls()) == 0 {
			c.showMain()
		} else {
			c.showCalls()
		}
	case tray.CommandSettings:
		if h := c.uiHooks().OpenSettings; h != nil {
			h()
		}
	case tray.CommandQuit:
		c.quitFromOS()
	case tray.CommandEndCall:
		call := cmd.Call
		c.calls.Submit(func() { _ = c.store.HangUp(call) })
	}
}

// onNotificationAction handles a click on a notification (its own goroutine).
func (o *osState) onNotificationAction(a platform.NotificationAction) {
	c := o.c
	c.calls.Submit(func() {
		if c.store.HandleNotificationAction(a) == intents.RouteShowCalls {
			c.showCalls()
		}
	})
}

// ---- sources ----

func (o *osState) onPath(s platform.NetworkPathSnapshot) {
	c := o.c
	c.slow.Submit(func() {
		c.env.Network.ReceivePath(c.store, s, c.store.Clock().Now())
		o.checkDNS()
	})
	o.armPoll(&o.netPollTimer)
}

func (o *osState) onWake() {
	c := o.c
	c.slow.Submit(func() { c.env.Network.ReceiveWake(c.store.Clock().Now()) })
	o.armPoll(&o.wakePollTimer)
}

func (o *osState) armPoll(slot *Timer) {
	c := o.c
	o.pollMu.Lock()
	defer o.pollMu.Unlock()
	if o.pollClosed {
		return
	}
	if *slot != nil {
		(*slot).Stop()
	}
	*slot = c.deps.AfterFunc(networkPollDelay, func() {
		c.slow.Submit(func() { c.env.Network.PollAndRun(c.store, c.store.Clock().Now()) })
	})
}

func (o *osState) stopPoll() {
	o.pollMu.Lock()
	o.pollClosed = true
	tNet, tWake := o.netPollTimer, o.wakePollTimer
	o.netPollTimer, o.wakePollTimer = nil, nil
	o.pollMu.Unlock()
	if tNet != nil {
		tNet.Stop()
	}
	if tWake != nil {
		tWake.Stop()
	}
}

func (o *osState) onAudioHardware() {
	c := o.c
	c.slow.Submit(func() { c.reloadingAudio(c.env, func() { c.env.Audio.HardwareChanged(c.store) }) })
}

// checkDNS (Windows): the engine keeps the DNS servers it was created with (core limitation); say so once when they
// changed since start. Runs on the queue.
func (o *osState) checkDNS() {
	if o.c.deps.DNS == nil || o.dnsLogged.Load() {
		return
	}
	if now := o.c.deps.DNS(); !slices.Equal(now, o.dnsAtStart) {
		o.dnsLogged.Store(true)
		o.c.log.printf("the system's DNS servers changed since start; the engine keeps the previous ones until the app restarts (core limitation)")
	}
}

// ---- statuses (Settings > General) ----

// refreshStatuses re-reads the autostart and call-link registration from the system (files, registry: queue only).
func (o *osState) refreshStatuses() {
	var as autostart.State = autostart.Unsupported
	if o.ig.Autostart != nil {
		as = o.ig.Autostart.State()
	}
	var hs urlhandler.Status
	if o.ig.URLHandler != nil {
		hs = o.ig.URLHandler.Status()
	}
	o.statusMu.Lock()
	o.autoState, o.handlerState = as, hs
	o.statusMu.Unlock()
	if o.worker != nil {
		o.worker.Refresh()
	}
	o.c.signalUI()
}

// refreshMic runs the microphone probe (slow lane: it reads the registry) and publishes a change.
func (o *osState) refreshMic() {
	var st micaccess.Status
	if o.ig.Microphone != nil {
		st = o.ig.Microphone()
	}
	o.statusMu.Lock()
	changed := o.mic != st
	o.mic = st
	o.statusMu.Unlock()
	if changed {
		o.c.signalUI()
	}
}

func (o *osState) setErr(kind, msg string) {
	o.statusMu.Lock()
	o.lastErrKind, o.lastErr = kind, msg
	o.statusMu.Unlock()
	o.c.signalUI()
}

// ---- shutdown pieces ----

// stopSources stops the OS sources (Rust `os::shutdown`: network, wake, audio poll).
func (o *osState) stopSources() {
	if o == nil {
		return
	}
	o.stopPoll()
	ig := o.integrations()
	if ig.Network != nil {
		ig.Network.Stop()
	}
	if ig.Wake != nil {
		ig.Wake.Stop()
	}
	if ig.AudioHW != nil {
		ig.AudioHW.Stop()
	}
}

// ringtoneLibrary is the sound library of the ringtone backend, nil when there is none. Slow lane only.
func (o *osState) ringtoneLibrary() ringtone.Library {
	if o == nil {
		return nil
	}
	return o.ringLib
}

// stopRingtone ends the sound at once (the controller is closed later).
func (o *osState) stopRingtone() {
	if o != nil && o.ring != nil {
		o.ring.Stop()
	}
}

// withdrawNotifications removes the notifications of calls that are still ringing or were missed, then ends the worker.
func (o *osState) withdrawNotifications() {
	if o == nil || !o.started.Load() || o.worker == nil {
		return
	}
	var ids []string
	for id, call := range o.c.store.State().Calls {
		ids = append(ids, platform.IncomingID(id))
		if call.IsEnded() {
			ids = append(ids, platform.MissedID(id))
		}
	}
	for _, m := range o.c.store.State().MissedCalls {
		ids = append(ids, platform.MissedID(m.ID))
	}
	for _, in := range o.c.handoff.published().Incoming {
		ids = append(ids, HandoffNotificationID(in.ID))
	}
	if len(ids) > 0 {
		o.gated.Remove(ids)
	}
	if err := o.worker.Stop(); err != nil {
		o.c.log.printf("notifications: %v", err)
	}
	if o.notifier != nil {
		o.notifier.Flush()
		if err := o.notifier.Close(); err != nil {
			o.c.log.printf("notifications: %v", err)
		}
	}
}

// closeControllers ends the ringtone and attention workers and the prime goroutine.
func (o *osState) closeControllers() {
	if o == nil {
		return
	}
	o.stopPoll()
	o.cancel()
	if o.started.Load() {
		if o.ring != nil {
			if err := o.ring.Close(); err != nil {
				o.c.log.printf("ringtone: %v", err)
			}
		}
		if o.attn != nil {
			_ = o.attn.Close()
		}
	}
	o.primeMu.Lock()
	o.primeClosed = true // no primer can be added from now on: the Wait below cannot race an Add
	o.primeMu.Unlock()
	done := make(chan struct{})
	go func() { o.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		o.c.log.printf("the notification primer did not end in time; abandoned")
	}
}

// ---- Core API ----

// TrayStatus is the tray availability for Settings > General.
func (c *Core) TrayStatus() TrayStatus {
	if c.os == nil {
		return TrayStatus{Availability: TrayNotOffered}
	}
	c.os.trayMu.Lock()
	defer c.os.trayMu.Unlock()
	return c.os.trayStat
}

// AwaitTray waits (at most timeout) until the tray is created or known not to be, and returns its status. The decision
// "start without a window" (`--start-in-tray`) needs it: the tray appears once the toolkit is ready.
func (c *Core) AwaitTray(timeout time.Duration) TrayStatus {
	if c.os == nil {
		return TrayStatus{Availability: TrayNotOffered}
	}
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-c.os.trayDecided:
	case <-t.C:
	}
	return c.TrayStatus()
}

// OSStatus is what Settings > General shows. Cheap; reads a cache that RefreshOSStatus fills.
func (c *Core) OSStatus() OSStatus {
	o := c.os
	if o == nil {
		return OSStatus{Autostart: autostart.Unsupported, Notifications: platform.AuthUnavailable}
	}
	o.statusMu.Lock()
	defer o.statusMu.Unlock()
	ig := o.integrations()
	s := OSStatus{Enabled: true, Autostart: o.autoState, Handler: o.handlerState, HasHandler: ig.URLHandler != nil, CustomRingtone: ig.Ringtone != nil, KeyTones: ig.KeyTones != nil,
		LastErrorKind: o.lastErrKind, LastError: o.lastErr, Notifications: platform.AuthUnavailable, Microphone: o.mic}
	if o.started.Load() && o.worker != nil {
		s.Notifications = o.worker.Authorization()
	}
	return s
}

// KeepsRunningAfterClose is Rust `keeps_running_after_close`: the OS integration exists, a tray is actually shown and the
// keep-running preference is on. Without OS integration closing the window always quits.
func (c *Core) KeepsRunningAfterClose() bool {
	return c.os != nil && c.TrayStatus().Availability == TrayShown && c.keepRunning.Load()
}

// SetMainForeground and SetCallForeground record that the main / call window REALLY has the focus (wire them to the
// window's focus and blur events, and clear them when the window closes: WindowClosed does): an incoming-call
// notification is not posted while either does (Rust ORs them). A window that is merely open, or an app that sits in the
// tray, is not foreground.
func (c *Core) SetMainForeground(active bool) {
	if c.os != nil {
		c.os.fgMain.Store(active)
	}
}

// WindowOpened records that the main window exists (a window that is open is not necessarily focused).
func (c *Core) WindowOpened() {
	c.mainShown.Store(true)
	c.closeAsked.Store(false) // a yes given to an earlier close (one another handler then prevented) is not this window's
}

// SetCallForeground: see SetMainForeground.
func (c *Core) SetCallForeground(active bool) {
	if c.os != nil {
		c.os.fgCall.Store(active)
	}
}

// AppActivated is the app-activation hook (OnDidBecomeActive): the user may have enabled notifications in the system
// settings, so a remembered denial is forgotten. Never blocks.
func (c *Core) AppActivated() {
	if c.os != nil && c.os.started.Load() && c.os.worker != nil {
		c.os.worker.Recheck()
	}
}

// SettingsPaneShown tells the core which settings pane is open (None: the window closed). The audio-hardware source is armed
// only while a call is live or the Audio pane is open; the General pane re-reads the OS statuses.
func (c *Core) SettingsPaneShown(pane domain.Option[present.SettingsPane]) {
	c.logsPane.Store(pane == domain.Some(present.SettingsPaneLogs))
	if c.os == nil {
		return
	}
	p, ok := pane.Get()
	c.os.audioPane.Store(ok && p == present.SettingsPaneAudio)
	c.os.armAudioPoll()
	if ok && p == present.SettingsPaneGeneral {
		c.RefreshOSStatus(nil)
	}
	if ok && p == present.SettingsPaneAudio {
		c.refreshMicrophone()
	}
}

// refreshMicrophone re-probes the microphone privacy switch on the slow lane (read only; the result is Snapshot.OS.Microphone).
func (c *Core) refreshMicrophone() {
	if c.os == nil || !c.os.started.Load() {
		return
	}
	c.slow.Submit(func() { c.os.refreshMic() })
}

// MainWindowHidden is the main window's hide / close notification for the settings pane: it tells the core that no settings
// pane is on screen any more (SettingsPaneShown(None): the audio-hardware poll is disarmed unless a call is live). WindowClosed
// calls it; a screen whose window is hidden rather than closed calls it itself, and calls SettingsPaneShown with the pane again
// when the window comes back.
//
// It also drops a navigation request nobody took (see PostNavigation): a request outlives neither the window it was meant for
// nor the moment it was taken.
func (c *Core) MainWindowHidden() {
	c.nav.take()
	c.SettingsPaneShown(domain.None[present.SettingsPane]())
}

// RefreshOSStatus re-reads autostart, call-link registration and notification status from the system (on the queue).
func (c *Core) RefreshOSStatus(done func(OSStatus)) {
	if c.os == nil {
		if done != nil {
			c.deliver(func() { done(c.OSStatus()) })
		}
		return
	}
	Run(c, func(*Env) (OSStatus, error) {
		c.os.refreshStatuses()
		return c.OSStatus(), nil
	}, func(s OSStatus, _ error) {
		if done != nil {
			done(s)
		}
	})
}

// SetShowTrayItem turns the tray icon on or off (the preference is saved; the icon is created or removed).
func (c *Core) SetShowTrayItem(on bool, done func(TrayStatus)) {
	if c.os == nil {
		if done != nil {
			c.deliver(func() { done(TrayStatus{Availability: TrayNotOffered}) })
		}
		return
	}
	Run(c, func(*Env) (TrayStatus, error) {
		c.appPrefs.SetShowTrayItem(on)
		o := c.os
		if on {
			o.trayMu.Lock()
			has := o.tray != nil
			o.trayMu.Unlock()
			if !has {
				o.createTrayIfWanted() // trayDecided stays closed: only the first decision is awaited
			}
		} else {
			o.closeTray()
			o.decideTray(TrayStatus{Availability: TrayHidden})
		}
		return c.TrayStatus(), nil
	}, func(s TrayStatus, _ error) {
		if done != nil {
			done(s)
		}
	})
}

// SetAutostart switches start-at-login (the user's explicit action; never at start-up).
func (c *Core) SetAutostart(on bool, done func(OSStatus)) {
	if c.os == nil {
		if done != nil {
			c.deliver(func() { done(c.OSStatus()) })
		}
		return
	}
	Run(c, func(*Env) (OSStatus, error) {
		o := c.os
		if o.ig.Autostart == nil {
			return c.OSStatus(), nil
		}
		if err := o.ig.Autostart.SetEnabled(on); err != nil {
			o.setErr("autostart", err.Error())
		} else {
			o.setErr("", "")
		}
		o.refreshStatuses()
		return c.OSStatus(), nil
	}, func(s OSStatus, _ error) {
		if done != nil {
			done(s)
		}
	})
}

// RegisterCallLinkHandler makes the app the handler of sip:, sips: and tel: links (the user's explicit action).
func (c *Core) RegisterCallLinkHandler(done func(OSStatus)) {
	if c.os == nil {
		if done != nil {
			c.deliver(func() { done(c.OSStatus()) })
		}
		return
	}
	Run(c, func(*Env) (OSStatus, error) {
		o := c.os
		if o.ig.URLHandler == nil {
			return c.OSStatus(), nil
		}
		if _, err := o.ig.URLHandler.Register(); err != nil {
			o.setErr("handler", err.Error())
		} else {
			o.setErr("", "")
		}
		o.refreshStatuses()
		return c.OSStatus(), nil
	}, func(s OSStatus, _ error) {
		if done != nil {
			done(s)
		}
	})
}

// CallLinkSettingsURI is the system settings page where the user confirms the default handler ("" when none).
func (c *Core) CallLinkSettingsURI() string {
	if c.os == nil {
		return ""
	}
	if h := c.os.integrations().URLHandler; h != nil {
		return h.SystemSettingsURI()
	}
	return ""
}
