package settings_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/wiring"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/platform/autostart"
	"dringgphone/desktop/internal/platform/urlhandler"
	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"

	"github.com/egoist/mygo/ui"
)

// core is the application core of the Settings tests: uitest's Fake (the real store over the recording engine, the two lanes and
// the UI goroutine as queues the test drains) with the settings intents added on top. Everything is recorded; nothing reaches the
// system.
type core struct {
	*uitest.Fake
	t testing.TB

	// injected facts
	OS   app.OSStatus
	Tray app.TrayStatus
	TLS  domain.Option[domain.TlsStatus]
	URI  string
	// Logs and LogPath are the journal the Logs pane reads.
	Logs    []app.LogLine
	LogPath string
	// Meta edits the session facts of the snapshot.
	Meta func(*intents.Meta)

	// the models owned by the SLOW lane
	audio    *intents.AudioDeviceModel
	prefs    *present.AppPreferences
	settings *present.SettingsModel

	// what the UI asked
	Log         []string
	Shown       []domain.Option[present.SettingsPane]
	Appearances []present.AppearanceMode
	Visualizers []present.VoiceVisualizer
	Panes       []present.SettingsPane
	SaveErr     error
	// Imported are the paths ImportRingtone was asked for, Resets the ResetRingtone calls, RingtoneAnswer what the next import answers.
	Imported       []string
	Resets         int
	RingtoneAnswer app.RingtoneResult
	LastSettings   domain.StoredAccount
	LastSecret     domain.Option[domain.Secret]
}

// defaultOS is a run with system integration, a tray, start at login, the call-link handler and notifications.
func defaultOS() app.OSStatus {
	return app.OSStatus{Enabled: true, Autostart: autostart.Disabled, HasHandler: true,
		Handler: urlhandler.Status{Kind: urlhandler.NotRegistered}, Notifications: platform.AuthAuthorized}
}

func newCore(t testing.TB, f *uitest.Fake) *core {
	t.Helper()
	c := &core{Fake: f, t: t, OS: defaultOS(), Tray: app.TrayStatus{Availability: app.TrayShown}}
	c.audio = wiring.NewAudioDeviceModel(f.Rig.Store)
	raw := platform.NewInMemoryPreferences()
	c.prefs = present.NewAppPreferences(raw, platform.NewAppIdentity(domain.None[string]()))
	c.settings = present.NewSettingsModel(c.prefs)
	return c
}

func (c *core) logf(format string, a ...any) { c.Log = append(c.Log, fmt.Sprintf(format, a...)) }

// Snapshot is the fake's with the OS and tray statuses and the TLS availability injected.
func (c *core) Snapshot() app.Snapshot {
	s := c.Fake.Snapshot()
	s.OS, s.Tray = c.OS, c.Tray
	if t, ok := c.TLS.Get(); ok {
		s.Meta.TLS = t
	}
	if c.Meta != nil {
		c.Meta(&s.Meta)
	}
	return s
}

// Submit gives the slow lane's jobs the models Settings reads.
func (c *core) Submit(work func(*app.Env)) bool {
	return c.Fake.Submit(func(e *app.Env) {
		e.Audio, e.Prefs, e.Settings = c.audio, c.prefs, c.settings
		work(e)
	})
}

// slow runs op on the slow lane and delivers done on the UI goroutine.
func (c *core) slow(op func(e *app.Env) func()) {
	c.Fake.Submit(func(e *app.Env) {
		e.Audio, e.Prefs, e.Settings = c.audio, c.prefs, c.settings
		done := op(e)
		if done != nil {
			c.Fake.Window().Update(done)
		}
	})
}

func (c *core) SaveAccount(s domain.StoredAccount, pw domain.Option[domain.Secret], done func(error)) {
	c.logf("save %s@%s", s.Username, s.Domain)
	c.LastSettings, c.LastSecret = s, pw
	c.slow(func(e *app.Env) func() {
		err := c.SaveErr
		if err == nil {
			err = e.Store.SaveAccount(s, pw)
		}
		return func() { done(err) }
	})
}

func (c *core) DeleteAccount(id domain.UUID, done func(error)) {
	c.logf("delete")
	c.slow(func(e *app.Env) func() { err := e.Store.DeleteAccount(id); return func() { done(err) } })
}

func (c *core) SetAccountEnabled(on bool, id domain.UUID, done func(error)) {
	c.logf("enabled %t", on)
	c.slow(func(e *app.Env) func() { err := e.Store.SetAccountEnabled(on, id); return func() { done(err) } })
}

func (c *core) audioData() app.AudioData {
	m := c.audio
	return app.AudioData{InputChoices: m.InputChoices(), OutputChoices: m.OutputChoices(), Preference: m.Preference(), Notices: append([]string(nil), m.Notices()...),
		Error: m.Error(), Devices: append([]domain.AudioDevice(nil), m.Devices()...)}
}

func (c *core) AudioRead(done func(app.AudioData)) {
	c.logf("audio-read")
	c.slow(func(e *app.Env) func() { d := c.audioData(); return func() { done(d) } })
}

func (c *core) AudioSelectInput(k domain.Option[present.AudioDeviceKey], done func(app.AudioData)) {
	c.logf("audio-input %v", k)
	c.slow(func(e *app.Env) func() {
		c.audio.SelectInput(e.Store, k)
		d := c.audioData()
		return func() { done(d) }
	})
}

func (c *core) AudioSelectOutput(k domain.Option[present.AudioDeviceKey], done func(app.AudioData)) {
	c.logf("audio-output %v", k)
	c.slow(func(e *app.Env) func() {
		c.audio.SelectOutput(e.Store, k)
		d := c.audioData()
		return func() { done(d) }
	})
}

func (c *core) AudioReload(refresh bool, done func(app.AudioData)) {
	c.logf("audio-reload %t", refresh)
	c.slow(func(e *app.Env) func() {
		c.audio.Reload(e.Store, refresh)
		d := c.audioData()
		return func() { done(d) }
	})
}

func (c *core) RefreshOSStatus(done func(app.OSStatus)) {
	c.logf("refresh-os")
	if done != nil {
		c.slow(func(*app.Env) func() { s := c.OS; return func() { done(s) } })
	}
}

func (c *core) SetShowTrayItem(on bool, done func(app.TrayStatus)) {
	c.logf("tray %t", on)
	c.slow(func(*app.Env) func() {
		c.Tray.Availability = app.TrayHidden
		if on {
			c.Tray.Availability = app.TrayShown
		}
		c.Fake.Publish()
		s := c.Tray
		return func() { done(s) }
	})
}

func (c *core) SetKeepRunningInTray(on bool, done func()) {
	c.logf("keep-running %t", on)
	c.Fake.SetKeepRunning(on) // the core publishes the preference at once (Snapshot.KeepRunning)
	c.slow(func(e *app.Env) func() { e.Prefs.SetKeepRunningInTray(on); return done })
}

func (c *core) SetKeyTones(on bool, done func()) {
	c.logf("key-tones %t", on)
	c.Fake.SetKeyTones(on) // the core publishes the preference at once (Snapshot.KeyTones)
	c.slow(func(e *app.Env) func() { e.Prefs.SetKeyTones(on); return done })
}

func (c *core) SetAutoRecord(on bool, done func()) {
	c.logf("auto-record %t", on)
	c.Fake.SetAutoRecord(on)
	c.slow(func(e *app.Env) func() { e.Prefs.SetAutoRecord(on); return done })
}

func (c *core) SetCompactMode(on bool, done func()) {
	c.logf("compact-mode %t", on)
	c.Fake.SetCompactMode(on)
	c.slow(func(e *app.Env) func() { e.Prefs.SetCompactMode(on); return done })
}

func (c *core) SetRecordingFolder(dir string, done func()) {
	c.logf("recording-folder %s", dir)
	c.Fake.SetRecordingFolder(dir)
	c.slow(func(e *app.Env) func() { e.Prefs.SetRecordingFolder(dir); return done })
}

func (c *core) SetAppearance(m present.AppearanceMode, done func()) {
	c.logf("appearance %s", m.ID())
	c.Appearances = append(c.Appearances, m)
	c.slow(func(e *app.Env) func() { e.Prefs.SetAppearance(m); return done })
}

func (c *core) SetVoiceVisualizer(v present.VoiceVisualizer, done func()) {
	c.logf("voice-visualizer %s", v.ID())
	c.Fake.SetVoiceViz(v) // the core publishes the preference at once (Snapshot.VoiceViz)
	c.Visualizers = append(c.Visualizers, v)
	c.slow(func(e *app.Env) func() { e.Prefs.SetVoiceVisualizer(v); return done })
}

func (c *core) ImportRingtone(path string, done func(app.RingtoneResult)) {
	c.logf("ringtone-import %s", path)
	c.Imported = append(c.Imported, path)
	res := c.RingtoneAnswer
	c.slow(func(*app.Env) func() {
		if res == app.RingtoneOK {
			c.Fake.SetRingtone(app.RingtoneStatus{Custom: true, Name: filepath.Base(path)}) // the core publishes it at once
		}
		return func() { done(res) }
	})
}

func (c *core) ResetRingtone(done func()) {
	c.logf("ringtone-reset")
	c.Resets++
	c.slow(func(*app.Env) func() {
		c.Fake.SetRingtone(app.RingtoneStatus{})
		return done
	})
}

func (c *core) SetSettingsPane(p present.SettingsPane, done func()) {
	c.logf("pane %s", p.ID())
	c.Fake.SetRememberedPane(p) // the core publishes the remembered pane at once (Snapshot.SettingsPane)
	c.Panes = append(c.Panes, p)
	c.slow(func(e *app.Env) func() { e.Prefs.SetSettingsPane(p); return done })
}

func (c *core) SetAutostart(on bool, done func(app.OSStatus)) {
	c.logf("autostart %t", on)
	c.slow(func(*app.Env) func() {
		c.OS.Autostart = autostart.Disabled
		if on {
			c.OS.Autostart = autostart.Enabled
		}
		c.Fake.Publish()
		s := c.OS
		return func() { done(s) }
	})
}

func (c *core) RegisterCallLinkHandler(done func(app.OSStatus)) {
	c.logf("register-handler")
	c.slow(func(*app.Env) func() { s := c.OS; return func() { done(s) } })
}

func (c *core) CallLinkSettingsURI() string { return c.URI }

func (c *core) SettingsPaneShown(p domain.Option[present.SettingsPane]) {
	c.Shown = append(c.Shown, p)
}

func (c *core) LogLines() ([]app.LogLine, uint64) {
	return append([]app.LogLine(nil), c.Logs...), uint64(len(c.Logs))
}
func (c *core) LogRevision() uint64 { return uint64(len(c.Logs)) }
func (c *core) LogFile() string     { return c.LogPath }

var _ shell.Core = (*core)(nil)
var _ settings.Core = (*core)(nil)

// harness is the main window with the Settings destination registered, drawn headlessly over the core above.
type harness struct {
	*uitest.Harness
	Core   *core
	Themes *theme.Manager
}

func newHarness(t testing.TB, o uitest.Options) *harness {
	t.Helper()
	return newHarnessThemes(t, o, theme.NewManager(&prefs.Memory{}, "", nil))
}

// newHarnessThemes is newHarness over this theme manager.
func newHarnessThemes(t testing.TB, o uitest.Options, themes *theme.Manager) *harness {
	t.Helper()
	if o.Lang == "" {
		o.Lang = "en"
	}
	if o.W == 0 {
		o.W = 480
	}
	if o.H == 0 {
		o.H = 800
	}
	if o.OS == "" {
		o.OS = kit.Darwin
	}
	f := uitest.NewFake(t, o.Lang)
	c := newCore(t, f)
	h := &harness{Harness: &uitest.Harness{T: t, Fake: f}, Core: c, Themes: themes}
	h.Win = shell.New(shell.Deps{Core: c, Themes: themes, OS: o.OS, Now: func() domain.Timestamp { return f.Now() }})
	h.Win.Register(settings.New(h.Win, c, themes, &platform.SequentialIDs{}))
	h.Win.Bind(f.Window())
	h.TT = kittest.New(t, h.Win.View, kittest.Options{W: o.W, H: o.H, Dark: o.Dark, ReduceMotion: o.ReduceMotion, Locale: o.Lang})
	h.TT.SetTitleBar(ui.TitleBar{Height: 32, Left: 70})
	h.Step()
	return h
}

// open shows Settings, as the gear does.
func (h *harness) open() {
	h.T.Helper()
	h.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings})
	h.Settle()
}

// openOn shows Settings with a request.
func (h *harness) openOn(req present.NavigationRequest) {
	h.T.Helper()
	h.Win.OpenSettings(req)
	h.Settle()
}

// tab presses Tab and draws.
func (h *harness) tab() {
	h.T.Helper()
	h.Key(0, ui.KeyTab)
}

// office saves a registered account and returns its profile id.
func (h *harness) office() domain.UUID {
	h.T.Helper()
	a, id := h.Fake.AddAccount("Office", "alice", "sip.example.org")
	h.Fake.Register(a)
	h.Settle()
	return id
}

// asked is what the UI asked of the settings intents.
func (h *harness) asked() []string { return append([]string(nil), h.Core.Log...) }

// field is the text field with this name.
func (h *harness) field(name string) ui.AccessInfo {
	h.T.Helper()
	a, ok := h.TT.AccessByRole(ui.RoleTextField, name)
	if !ok { // a required field announces "required" after its name
		a, ok = h.TT.AccessByRole(ui.RoleTextField, settings.RequiredName(h.Fake.Localizer(), name))
	}
	if !ok {
		h.T.Fatalf("no text field %q in %v", name, h.TT.Texts())
	}
	return a
}

// focus puts the focus in the text field with this name by clicking it.
func (h *harness) focus(name string) {
	h.T.Helper()
	b := h.field(name).Bounds
	h.TT.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	h.Step()
}

// value is the text of the field with this name.
func (h *harness) value(name string) string { h.T.Helper(); return h.field(name).Value }

// has reports whether a control or text with exactly this name exists.
func (h *harness) named(name string) (ui.AccessInfo, bool) { return h.TT.Access(name) }

// texts joins what is on screen.
func (h *harness) screen() string { return strings.Join(h.TT.Texts(), " | ") }

// press clicks the focusable control with this exact name (a label with the same words is not it).
func (h *harness) press(name string) {
	h.T.Helper()
	for _, a := range h.TT.AccessAll() {
		if a.Name == name && a.Focusable && !a.Disabled {
			h.noEngineClick(a.Bounds)
			return
		}
	}
	h.T.Fatalf("no enabled control %q in %s", name, h.screen())
}

func (h *harness) noEngineClick(b ui.Rect) {
	h.T.Helper()
	before := len(h.Fake.EngineCalls())
	h.TT.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	h.Step()
	if after := h.Fake.EngineCalls(); len(after) != before {
		h.T.Fatalf("a click reached the engine on the UI goroutine: %v", after[before:])
	}
}

// control is the focusable control with this exact name.
func (h *harness) control(name string) (ui.AccessInfo, bool) {
	for _, a := range h.TT.AccessAll() {
		if a.Name == name && a.Role != ui.RoleText {
			return a, true
		}
	}
	return ui.AccessInfo{}, false
}

// pressButton clicks the button (and nothing else: not a radio or a switch) with this exact name.
func (h *harness) pressButton(name string) {
	h.T.Helper()
	for _, a := range h.TT.AccessAll() {
		if a.Name == name && a.Role == ui.RoleButton && !a.Disabled {
			h.noEngineClick(a.Bounds)
			return
		}
	}
	h.T.Fatalf("no button %q in %s", name, h.screen())
}

// alertNamed is the alert element with exactly this text: it fails the test when there is none.
func (h *harness) alertNamed(text string) ui.AccessInfo {
	h.T.Helper()
	for _, a := range h.TT.AccessAll() {
		if a.Role == ui.RoleAlert && a.Name == text {
			return a
		}
	}
	h.T.Fatalf("no alert %q in %s", text, h.screen())
	return ui.AccessInfo{}
}

// leaveUnasked is Settings being left and shown again with no question asked: what the destination does with a form that outlives
// the visit (its password goes, the rest stays). The window never leaves a form with changes without asking (shell.Leaver, see
// leave_test.go), so this is the destination's own rule, kept as a defence for the moves that do not ask.
func (h *harness) leaveUnasked() {
	h.T.Helper()
	d := h.Win.Dest(shell.DestSettings)
	d.Left()
	d.Entered(h.Win.Frame())
	h.Settle()
}
