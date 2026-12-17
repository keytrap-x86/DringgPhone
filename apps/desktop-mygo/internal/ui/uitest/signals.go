package uitest

import (
	"sync"
	"time"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

// signals are the small published values of the real core that screens read instead of polling (internal/app/signals.go): the slow
// credential-store call, the audio reload counter, the presence revision, the remembered pane and the keep-running preference, the
// Dial account the view selected, and the navigation mailbox, plus the quit asker. The fake keeps the same contract (one slot for a
// navigation request, newest wins, NavSeq grows with every post, a post wakes the subscribers) so that a screen tested here sees
// what it will see over *app.Core.
type signals struct {
	mu sync.Mutex

	slow         app.SlowCallStatus
	audioReloads uint64
	presenceRev  uint64
	pane         present.SettingsPane
	keepRunning  bool
	// keyTones is Snapshot.KeyTones; keyTonesPlayed are the tones PlayKeyTone was asked for while it was on.
	keyTones       bool
	keyTonesPlayed string
	voiceViz       present.VoiceVisualizer
	ringtone       app.RingtoneStatus
	autoRecord     bool
	compactMode    bool
	recFolder      string
	defaultRecDir  string

	dialSelected domain.Option[domain.UUID]
	dialCalls    []domain.Option[domain.UUID]

	navN       uint64
	navPending app.NavigationRequest
	navHas     bool

	askQuit    func(proceed func()) bool
	askGen     uint64
	quitting   bool
	hidden     int
	registered int
}

// fill adds the signals to a snapshot under construction (Fake.Snapshot).
func (g *signals) fill(s *app.Snapshot, st *state.AppState) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s.SlowCall, s.AudioReloads, s.PresenceRevision = g.slow, g.audioReloads, g.presenceRev
	s.SettingsPane, s.KeepRunning, s.NavSeq = g.pane, g.keepRunning, g.navN
	s.VoiceViz = g.voiceViz
	s.KeyTones = g.keyTones
	s.Ringtone = g.ringtone
	s.AutoRecord = g.autoRecord
	s.CompactMode = g.compactMode
	s.RecordingFolder = g.recFolder
	s.DefaultRecordingFolder = g.defaultRecDir
	if s.DefaultRecordingFolder == "" {
		s.DefaultRecordingFolder = "/tmp/DringgPhone/Recordings"
	}
	s.DialSelected = g.dialSelected
	s.DialEffective = g.dialSelected
	d := st.DialableProfiles()
	s.DialEffective = domain.None[domain.UUID]()
	for _, p := range d {
		if g.dialSelected == domain.Some(p.ID()) {
			s.DialEffective = g.dialSelected
		}
	}
	if s.DialEffective.IsNone() && len(d) > 0 {
		s.DialEffective = domain.Some(d[0].ID())
	}
}

// ---- slow call, audio reloads, presence, pane, keep-running ----

// SetSlowCall publishes (or ends) a slow credential-store call.
func (f *Fake) SetSlowCall(active bool) {
	f.signals.mu.Lock()
	f.signals.slow = app.SlowCallStatus{}
	if active {
		f.signals.slow = app.SlowCallStatus{Active: true, Kind: app.SlowCallCredentialStore, Since: time.Unix(0, 0)}
	}
	f.signals.mu.Unlock()
	f.Publish()
}

// BumpAudioReloads is what the core does when a reload changed the audio model: Snapshot.AudioReloads grows and the screens wake.
func (f *Fake) BumpAudioReloads() {
	f.signals.mu.Lock()
	f.signals.audioReloads++
	f.signals.mu.Unlock()
	f.Publish()
}

// BumpPresence is a presence event applied to the contacts' presence model (Snapshot.PresenceRevision).
func (f *Fake) BumpPresence() {
	f.signals.mu.Lock()
	f.signals.presenceRev++
	f.signals.mu.Unlock()
	f.Publish()
}

// SetRememberedPane sets Snapshot.SettingsPane (what the core last knows of the remembered pane).
func (f *Fake) SetRememberedPane(p present.SettingsPane) {
	f.signals.mu.Lock()
	f.signals.pane = p
	f.signals.mu.Unlock()
	f.Publish()
}

// SetKeepRunning sets Snapshot.KeepRunning.
func (f *Fake) SetKeepRunning(on bool) {
	f.signals.mu.Lock()
	f.signals.keepRunning = on
	f.signals.mu.Unlock()
	f.Publish()
}

// SetKeyTones sets Snapshot.KeyTones (the key tones preference the core publishes at once).
func (f *Fake) SetKeyTones(on bool) {
	f.signals.mu.Lock()
	f.signals.keyTones = on
	f.signals.mu.Unlock()
	f.Publish()
}

// SetVoiceViz sets Snapshot.VoiceViz (the voice visualizer preference the core publishes at once).
func (f *Fake) SetVoiceViz(v present.VoiceVisualizer) {
	f.signals.mu.Lock()
	f.signals.voiceViz = v
	f.signals.mu.Unlock()
	f.Publish()
}

// SetRingtone sets Snapshot.Ringtone (which incoming-call ringtone the core says is in use).
func (f *Fake) SetRingtone(r app.RingtoneStatus) {
	f.signals.mu.Lock()
	f.signals.ringtone = r
	f.signals.mu.Unlock()
	f.Publish()
}

// SetAutoRecord sets Snapshot.AutoRecord.
func (f *Fake) SetAutoRecord(on bool) {
	f.signals.mu.Lock()
	f.signals.autoRecord = on
	f.signals.mu.Unlock()
	f.Publish()
}

// SetCompactMode sets Snapshot.CompactMode.
func (f *Fake) SetCompactMode(on bool) {
	f.signals.mu.Lock()
	f.signals.compactMode = on
	f.signals.mu.Unlock()
	f.Publish()
}

// SetRecordingFolder sets Snapshot.RecordingFolder.
func (f *Fake) SetRecordingFolder(dir string) {
	f.signals.mu.Lock()
	f.signals.recFolder = dir
	f.signals.mu.Unlock()
	f.Publish()
}

// VoiceLevel reads the level through the real store over the engine fake, as the core does (no lane, no log entry; the fake's
// UI guard does not see it: it is not on the UI goroutine).
func (f *Fake) VoiceLevel(call domain.CallID) (float32, bool) { return f.Rig.Store.AudioLevel(call) }

// ---- Dial account ----

// SetDialAccount records the Dial view's selection and publishes it, as the core does (only when it changed).
func (f *Fake) SetDialAccount(id domain.Option[domain.UUID]) {
	f.signals.mu.Lock()
	f.signals.dialCalls = append(f.signals.dialCalls, id)
	changed := f.signals.dialSelected != id
	f.signals.dialSelected = id
	f.signals.mu.Unlock()
	if changed {
		f.Publish()
	}
}

// DialAccountCalls is every value the screen passed to SetDialAccount, in order.
func (f *Fake) DialAccountCalls() []domain.Option[domain.UUID] {
	f.signals.mu.Lock()
	defer f.signals.mu.Unlock()
	return append([]domain.Option[domain.UUID](nil), f.signals.dialCalls...)
}

// ---- navigation mailbox ----

// PostNavigation keeps one request (the newest wins), grows NavSeq and wakes the subscribers: also when Settings is current.
func (f *Fake) PostNavigation(r app.NavigationRequest) {
	f.signals.mu.Lock()
	f.signals.navPending, f.signals.navHas = r, true
	f.signals.navN++
	f.signals.mu.Unlock()
	f.Publish()
}

// TakeNavigation returns the pending request once.
func (f *Fake) TakeNavigation() (app.NavigationRequest, bool) {
	f.signals.mu.Lock()
	defer f.signals.mu.Unlock()
	r, ok := f.signals.navPending, f.signals.navHas
	f.signals.navPending, f.signals.navHas = app.NavigationRequest{}, false
	return r, ok
}

// MainWindowHidden drops a request nobody took and counts the notification.
func (f *Fake) MainWindowHidden() {
	f.signals.mu.Lock()
	f.signals.navPending, f.signals.navHas = app.NavigationRequest{}, false
	f.signals.hidden++
	f.signals.mu.Unlock()
}

// HiddenCount is how many times MainWindowHidden was called.
func (f *Fake) HiddenCount() int {
	f.signals.mu.Lock()
	defer f.signals.mu.Unlock()
	return f.signals.hidden
}

// ---- quit asker ----

// SetQuitAsker registers (nil removes) the screens' "may I quit?" question; like the core's, every registration and every ask
// invalidates the proceed of the question that is showing.
func (f *Fake) SetQuitAsker(ask func(proceed func()) bool) {
	f.signals.mu.Lock()
	f.signals.askQuit = ask
	f.signals.askGen++
	f.signals.registered++
	f.signals.mu.Unlock()
}

// QuitAskerRegistrations counts SetQuitAsker calls (a screen registers once, not per render).
func (f *Fake) QuitAskerRegistrations() int {
	f.signals.mu.Lock()
	defer f.signals.mu.Unlock()
	return f.signals.registered
}

// HasQuitAsker reports whether an asker is registered.
func (f *Fake) HasQuitAsker() bool {
	f.signals.mu.Lock()
	defer f.signals.mu.Unlock()
	return f.signals.askQuit != nil
}

// askQuitAsker is the core's askQuitAsker: true when the quit may go on; on a refusal the main window is brought forward.
func (f *Fake) askQuitAsker(again func()) bool {
	f.signals.mu.Lock()
	ask := f.signals.askQuit
	f.signals.askGen++
	gen := f.signals.askGen
	f.signals.mu.Unlock()
	if ask == nil {
		return true
	}
	var once sync.Once
	proceed := func() {
		once.Do(func() {
			f.signals.mu.Lock()
			stale := gen != f.signals.askGen || f.signals.quitting
			f.signals.mu.Unlock()
			if !stale {
				again()
			}
		})
	}
	if ask(proceed) {
		return true
	}
	f.window.Shown++ // showMain
	return false
}

// NativeQuit is the OS quit (menu, Cmd+Q, signal; core.OnNativeQuit): with a live call the confirmation is asked in the window and
// the asker is not consulted; otherwise the asker may refuse, and when it does not the quit starts (Quit.Started).
func (f *Fake) NativeQuit() {
	f.signals.mu.Lock()
	quitting := f.signals.quitting
	f.signals.mu.Unlock()
	if quitting {
		return
	}
	if present.LiveCallCount(f.Rig.Store.State()) > 0 {
		f.Quit.Asked++
		f.quitPending = true
		f.Publish()
		return
	}
	if !f.askQuitAsker(f.NativeQuit) {
		return
	}
	f.startQuit()
}

// TrayQuit is the tray's Quit: QuitConfirming with the asker consulted where the app would quit at once.
func (f *Fake) TrayQuit() {
	f.Quit.Asked++
	if present.LiveCallCount(f.Rig.Store.State()) > 0 {
		f.quitPending = true
		f.Publish()
		return
	}
	if !f.askQuitAsker(f.TrayQuit) {
		return
	}
	f.startQuit()
}

func (f *Fake) startQuit() {
	f.signals.mu.Lock()
	f.signals.quitting = true
	f.signals.mu.Unlock()
	f.Quit.Started++
}
