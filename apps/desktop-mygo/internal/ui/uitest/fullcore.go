package uitest

import (
	"fmt"
	"path/filepath"
	"testing"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/wiring"
	"dringgphone/desktop/internal/platform/autostart"
	"dringgphone/desktop/internal/platform/urlhandler"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/shell"
)

// FullCore is the application core of the whole-window tests: the Fake (the real store over the recording engine, the two lanes and
// the UI goroutine as queues the test drains) with the settings intents added on top, so that it satisfies what the real *app.Core
// does: shell.Core and settings.Core. Everything is recorded; nothing reaches the system. The preferences are in memory.
type FullCore struct {
	*Fake

	// injected facts
	OS   app.OSStatus
	Tray app.TrayStatus
	TLS  domain.Option[domain.TlsStatus]
	URI  string
	// Logs and LogPath are the journal the Logs pane reads.
	Logs    []app.LogLine
	LogPath string

	// the models owned by the SLOW lane
	Audio    *intents.AudioDeviceModel
	Prefs    *present.AppPreferences
	Settings *present.SettingsModel

	// what the UI asked of the settings intents
	Log         []string
	Appearances []present.AppearanceMode
	SaveErr     error
	// Imported are the paths ImportRingtone was asked for, Resets the number of ResetRingtone calls, RingtoneAnswer what the next
	// import answers (the zero value is RingtoneOK).
	Imported       []string
	Resets         int
	RingtoneAnswer app.RingtoneResult

	// closeAsked: CloseRequested already had a yes from the quit asker for the close in progress (closemodel.go).
	closeAsked bool
}

var (
	_ shell.Core    = (*FullCore)(nil)
	_ settings.Core = (*FullCore)(nil)
)

// NewFullCore builds the core over a fake.
func NewFullCore(t testing.TB, f *Fake) *FullCore {
	t.Helper()
	c := &FullCore{Fake: f, OS: app.OSStatus{Enabled: true, Autostart: autostart.Disabled, HasHandler: true,
		Handler: urlhandler.Status{Kind: urlhandler.NotRegistered}, Notifications: platform.AuthAuthorized}, Tray: app.TrayStatus{Availability: app.TrayShown}}
	c.Audio = wiring.NewAudioDeviceModel(f.Rig.Store)
	c.Prefs = present.NewAppPreferences(platform.NewInMemoryPreferences(), platform.NewAppIdentity(domain.None[string]()))
	c.Settings = present.NewSettingsModel(c.Prefs)
	return c
}

func (c *FullCore) logf(format string, a ...any) { c.Log = append(c.Log, fmt.Sprintf(format, a...)) }

// Snapshot is the fake's with the OS and tray statuses and the TLS availability injected.
func (c *FullCore) Snapshot() app.Snapshot {
	s := c.Fake.Snapshot()
	s.OS, s.Tray = c.OS, c.Tray
	if t, ok := c.TLS.Get(); ok {
		s.Meta.TLS = t
	}
	return s
}

// Submit gives the slow lane's jobs the models Settings reads.
func (c *FullCore) Submit(work func(*app.Env)) bool {
	return c.Fake.Submit(func(e *app.Env) {
		e.Audio, e.Prefs, e.Settings = c.Audio, c.Prefs, c.Settings
		work(e)
	})
}

// slow runs op on the slow lane and delivers its result on the UI goroutine.
func (c *FullCore) slow(op func(e *app.Env) func()) {
	c.Fake.Submit(func(e *app.Env) {
		e.Audio, e.Prefs, e.Settings = c.Audio, c.Prefs, c.Settings
		if done := op(e); done != nil {
			c.Fake.Window().Update(done)
		}
	})
}

// SaveAccount saves an account in the store.
func (c *FullCore) SaveAccount(s domain.StoredAccount, pw domain.Option[domain.Secret], done func(error)) {
	c.logf("save %s@%s", s.Username, s.Domain)
	c.slow(func(e *app.Env) func() {
		err := c.SaveErr
		if err == nil {
			err = e.Store.SaveAccount(s, pw)
		}
		return func() { done(err) }
	})
}

// DeleteAccount deletes an account.
func (c *FullCore) DeleteAccount(id domain.UUID, done func(error)) {
	c.logf("delete")
	c.slow(func(e *app.Env) func() { err := e.Store.DeleteAccount(id); return func() { done(err) } })
}

// SetAccountEnabled enables or disables an account in the store.
func (c *FullCore) SetAccountEnabled(on bool, id domain.UUID, done func(error)) {
	c.logf("enabled %t", on)
	c.slow(func(e *app.Env) func() { err := e.Store.SetAccountEnabled(on, id); return func() { done(err) } })
}

func (c *FullCore) audioData() app.AudioData {
	m := c.Audio
	return app.AudioData{InputChoices: m.InputChoices(), OutputChoices: m.OutputChoices(), Preference: m.Preference(), Notices: append([]string(nil), m.Notices()...),
		Error: m.Error(), Devices: append([]domain.AudioDevice(nil), m.Devices()...)}
}

// AudioRead reads the audio devices.
func (c *FullCore) AudioRead(done func(app.AudioData)) {
	c.logf("audio-read")
	c.slow(func(*app.Env) func() { d := c.audioData(); return func() { done(d) } })
}

// AudioSelectInput chooses the microphone.
func (c *FullCore) AudioSelectInput(k domain.Option[present.AudioDeviceKey], done func(app.AudioData)) {
	c.logf("audio-input %v", k)
	c.slow(func(e *app.Env) func() {
		c.Audio.SelectInput(e.Store, k)
		d := c.audioData()
		return func() { done(d) }
	})
}

// AudioSelectOutput chooses the speaker.
func (c *FullCore) AudioSelectOutput(k domain.Option[present.AudioDeviceKey], done func(app.AudioData)) {
	c.logf("audio-output %v", k)
	c.slow(func(e *app.Env) func() {
		c.Audio.SelectOutput(e.Store, k)
		d := c.audioData()
		return func() { done(d) }
	})
}

// AudioReload reads the devices again.
func (c *FullCore) AudioReload(refresh bool, done func(app.AudioData)) {
	c.logf("audio-reload %t", refresh)
	c.slow(func(e *app.Env) func() {
		c.Audio.Reload(e.Store, refresh)
		d := c.audioData()
		return func() { done(d) }
	})
}

// RefreshOSStatus reads the OS integrations.
func (c *FullCore) RefreshOSStatus(done func(app.OSStatus)) {
	c.logf("refresh-os")
	if done != nil {
		c.slow(func(*app.Env) func() { s := c.OS; return func() { done(s) } })
	}
}

// SetShowTrayItem shows or hides the tray item.
func (c *FullCore) SetShowTrayItem(on bool, done func(app.TrayStatus)) {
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

// SetKeepRunningInTray saves the preference.
func (c *FullCore) SetKeepRunningInTray(on bool, done func()) {
	c.logf("keep-running %t", on)
	c.Fake.SetKeepRunning(on) // the core publishes the preference at once (Snapshot.KeepRunning)
	c.slow(func(e *app.Env) func() { e.Prefs.SetKeepRunningInTray(on); return done })
}

// SetKeyTones saves the key tones preference.
func (c *FullCore) SetKeyTones(on bool, done func()) {
	c.ask("key-tones %t", on)
	c.Fake.SetKeyTones(on) // the core publishes the preference at once (Snapshot.KeyTones)
	c.slow(func(e *app.Env) func() { e.Prefs.SetKeyTones(on); return done })
}

// SetAutoRecord saves the auto-record preference.
func (c *FullCore) SetAutoRecord(on bool, done func()) {
	c.logf("auto-record %t", on)
	c.Fake.SetAutoRecord(on)
	c.slow(func(e *app.Env) func() { e.Prefs.SetAutoRecord(on); return done })
}

// SetCompactMode saves the compact-mode preference.
func (c *FullCore) SetCompactMode(on bool, done func()) {
	c.logf("compact-mode %t", on)
	c.Fake.SetCompactMode(on)
	c.slow(func(e *app.Env) func() { e.Prefs.SetCompactMode(on); return done })
}

// SetRecordingFolder saves the custom recordings directory preference.
func (c *FullCore) SetRecordingFolder(dir string, done func()) {
	c.logf("recording-folder %s", dir)
	c.Fake.SetRecordingFolder(dir)
	c.slow(func(e *app.Env) func() { e.Prefs.SetRecordingFolder(dir); return done })
}

// SetVoiceVisualizer saves the voice visualizer preference.
func (c *FullCore) SetVoiceVisualizer(v present.VoiceVisualizer, done func()) {
	c.logf("voice-visualizer %s", v.ID())
	c.Fake.SetVoiceViz(v) // the core publishes the preference at once (Snapshot.VoiceViz)
	c.slow(func(e *app.Env) func() { e.Prefs.SetVoiceVisualizer(v); return done })
}

// ImportRingtone records the path and answers RingtoneAnswer; on RingtoneOK the custom ringtone is published, named by the base name.
func (c *FullCore) ImportRingtone(path string, done func(app.RingtoneResult)) {
	c.logf("ringtone-import %s", path)
	c.Imported = append(c.Imported, path)
	res := c.RingtoneAnswer
	c.slow(func(*app.Env) func() {
		if res == app.RingtoneOK {
			c.Fake.SetRingtone(app.RingtoneStatus{Custom: true, Name: filepath.Base(path)})
		}
		return func() {
			if done != nil {
				done(res)
			}
		}
	})
}

// ResetRingtone records the call and publishes the built-in ringtone.
func (c *FullCore) ResetRingtone(done func()) {
	c.logf("ringtone-reset")
	c.Resets++
	c.slow(func(*app.Env) func() {
		c.Fake.SetRingtone(app.RingtoneStatus{})
		return done
	})
}

// SetAppearance saves the appearance preference.
func (c *FullCore) SetAppearance(m present.AppearanceMode, done func()) {
	c.logf("appearance %s", m.ID())
	c.Appearances = append(c.Appearances, m)
	c.slow(func(e *app.Env) func() { e.Prefs.SetAppearance(m); return done })
}

// SetSettingsPane saves the remembered pane.
func (c *FullCore) SetSettingsPane(p present.SettingsPane, done func()) {
	c.logf("pane %s", p.ID())
	c.Fake.SetRememberedPane(p) // the core publishes the remembered pane at once (Snapshot.SettingsPane)
	c.slow(func(e *app.Env) func() { e.Prefs.SetSettingsPane(p); return done })
}

// SetAutostart sets start at login.
func (c *FullCore) SetAutostart(on bool, done func(app.OSStatus)) {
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

// RegisterCallLinkHandler registers the call-link handler.
func (c *FullCore) RegisterCallLinkHandler(done func(app.OSStatus)) {
	c.logf("register-handler")
	c.slow(func(*app.Env) func() { s := c.OS; return func() { done(s) } })
}

// CallLinkSettingsURI is the system settings page of the default handler.
func (c *FullCore) CallLinkSettingsURI() string { return c.URI }

// SettingsPaneShown records nothing.
func (c *FullCore) SettingsPaneShown(domain.Option[present.SettingsPane]) {}

// LogLines, LogRevision and LogFile are the journal a test injects (Logs, LogPath); the revision is the number of lines.
func (c *FullCore) LogLines() ([]app.LogLine, uint64) {
	return append([]app.LogLine(nil), c.Logs...), uint64(len(c.Logs))
}
func (c *FullCore) LogRevision() uint64 { return uint64(len(c.Logs)) }
func (c *FullCore) LogFile() string     { return c.LogPath }
