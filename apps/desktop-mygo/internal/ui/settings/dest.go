// Package settings is the Settings destination of the main window: the panes General, Accounts (the list and the add/edit form)
// and Audio, in the layout the frame gives (the list of panes beside the pane in the medium and wide layouts; in the compact one
// the panes are a stack: the pane, then the account form, with a Back button).
//
// Everything that can block goes to the application core's named SLOW-lane intents through the Core interface below, which
// *app.Core satisfies as it is; the UI goroutine never calls anything else. Results come back through done callbacks on the UI
// goroutine. The destination keeps view state only (the selected pane, the form being typed, a pending confirmation, what the
// last audio read said); the application state comes from the Frame.
//
// The typed password lives in one string of the form, behind a pointer so that no print of a state struct reaches it; it is
// wrapped in a domain.Secret once, when Save is pressed, dropped from the form at that moment (and whenever the form is left, the
// pane changed or Settings left: the field then says it must be typed again), and never put in a text, a label, an error or a log.
package settings

import (
	"crypto/rand"
	"fmt"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"

	"github.com/egoist/mygo/ui"
)

// Core is what Settings uses of the application core: named intents of the SLOW lane (each returns at once; its done runs on the
// UI goroutine) and three cheap calls. *app.Core satisfies it as it is. It is narrower than shell.Core, which has none of the
// account and audio intents.
type Core interface {
	// SaveAccount adds or updates an account (an empty password keeps the saved one). It may wait for a system dialog of the
	// credential store.
	SaveAccount(settings domain.StoredAccount, password domain.Option[domain.Secret], done func(error))
	DeleteAccount(profile domain.UUID, done func(error))
	SetAccountEnabled(enabled bool, profile domain.UUID, done func(error))

	AudioRead(done func(app.AudioData))
	AudioSelectInput(key domain.Option[present.AudioDeviceKey], done func(app.AudioData))
	AudioSelectOutput(key domain.Option[present.AudioDeviceKey], done func(app.AudioData))
	AudioReload(refreshCore bool, done func(app.AudioData))

	RefreshOSStatus(done func(app.OSStatus))
	SetShowTrayItem(on bool, done func(app.TrayStatus))
	SetKeepRunningInTray(on bool, done func())
	SetAppearance(m present.AppearanceMode, done func())
	SetVoiceVisualizer(v present.VoiceVisualizer, done func())
	// SetKeyTones turns the tone of the dial keys on or off (Snapshot.KeyTones changes at once).
	SetKeyTones(on bool, done func())
	// SetAutoRecord turns automatic local call recording on or off.
	SetAutoRecord(on bool, done func())
	// SetRecordingFolder sets the custom directory for local call recordings (empty restores the default).
	SetRecordingFolder(dir string, done func())
	SetSettingsPane(p present.SettingsPane, done func())
	// ImportRingtone copies the audio file at path into the app's storage and makes it the ringtone; done gets the outcome (nothing
	// changed unless RingtoneOK). ResetRingtone goes back to the built-in ringtone.
	ImportRingtone(path string, done func(app.RingtoneResult))
	ResetRingtone(done func())
	SetAutostart(on bool, done func(app.OSStatus))
	RegisterCallLinkHandler(done func(app.OSStatus))

	// ParkSettings reads the "Move to device" settings of an account (cheap, in memory); SetParkSettings validates and saves them
	// (done gets domain.ParkOK or the problem).
	ParkSettings(profile domain.UUID) domain.ParkSettings
	SetParkSettings(profile domain.UUID, settings domain.ParkSettings, done func(domain.ParkProblem))
	// PickupCode reads the call pickup code of an account (cheap, in memory); SetPickupCode validates and saves it (done gets
	// domain.PickupOK or the problem).
	PickupCode(profile domain.UUID) string
	SetPickupCode(profile domain.UUID, code string, done func(domain.PickupProblem))
	// PickupAlone reads whether that code is dialled alone, without the extension (cheap, in memory); SetPickupAlone saves it.
	PickupAlone(profile domain.UUID) bool
	SetPickupAlone(profile domain.UUID, alone bool, done func())

	// CallLinkSettingsURI is the system settings page where the user confirms the default handler ("" when none). Cheap.
	CallLinkSettingsURI() string
	// LogLines are the newest lines of the app's journal, oldest first, with their revision; LogRevision moves with every line;
	// LogFile is the path of the journal's file ("" when it is kept in memory only). Cheap, never block.
	LogLines() ([]app.LogLine, uint64)
	LogRevision() uint64
	LogFile() string
	// SettingsPaneShown tells which pane is on screen (None: none). Cheap, never blocks.
	SettingsPaneShown(pane domain.Option[present.SettingsPane])
}

var _ Core = (*app.Core)(nil)

// Dest is the Settings destination.
type Dest struct {
	svc    shell.Services
	core   Core
	themes *theme.Manager
	ids    platform.IDGenerator
	// updates is the application's update flow; nil: the General pane has no Updates section.
	updates Updates

	// the selected pane (remembered through the core), and the compact stack: inPane shows the pane over the list of panes.
	pane    present.SettingsPane
	paneSet bool
	inPane  bool
	current bool
	loaded  bool
	// told is the pane the core was last told is on screen (edge-triggered).
	told    domain.Option[present.SettingsPane]
	toldSet bool

	// formSeq numbers the forms opened, so that each starts with fresh inputs.
	formSeq int
	// panes is the state of the list of panes.
	panes kit.RowListState

	gen  general
	acc  accounts
	aud  audio
	logs logs
	rt   ringtoneState
	// filePicker is the file chooser of the ringtone (the system's own dialog; a test injects a fake).
	filePicker Picker

	// ringSeen are the ringing calls already noticed (see noticeRinging).
	ringSeen map[domain.CallID]bool
	// handoffSeen are the ringing handoffs already noticed: an incoming handoff rings like a call.
	handoffSeen map[string]bool
}

// New builds the destination over the window's services, the application core, the theme manager (the appearance applies at once
// through it and is saved through the core) and the source of new account ids (nil: random).
func New(svc shell.Services, core Core, themes *theme.Manager, ids platform.IDGenerator) shell.Destination {
	if ids == nil {
		ids = randomIDs{}
	}
	return &Dest{svc: svc, core: core, themes: themes, ids: ids, pane: present.SettingsPaneGeneral, filePicker: nativePicker{svc: svc}}
}

// NewWithUpdates is New with the application's update flow, which adds the Updates section to the General pane.
func NewWithUpdates(svc shell.Services, core Core, themes *theme.Manager, ids platform.IDGenerator, updates Updates) shell.Destination {
	d := New(svc, core, themes, ids).(*Dest)
	d.updates = updates
	return d
}

type randomIDs struct{}

func (randomIDs) NewUUID() domain.UUID {
	var u domain.UUID
	if _, err := rand.Read(u[:]); err != nil {
		panic("settings: no randomness: " + err.Error())
	}
	u[6] = u[6]&0x0f | 0x40
	u[8] = u[8]&0x3f | 0x80
	return u
}

// Format keeps every print of the destination (and so of the form it holds) free of the typed text: it prints the shape only.
func (d Dest) Format(s fmt.State, verb rune) {
	_, _ = fmt.Fprintf(s, "settings.Dest{pane: %s, inPane: %t, form: %t}", d.pane.ID(), d.inPane, d.acc.form != nil)
}

// String and GoString are the same redacted text.
func (d Dest) String() string   { return fmt.Sprint(d) }
func (d Dest) GoString() string { return fmt.Sprint(d) }

// ID implements shell.Destination.
func (d *Dest) ID() shell.DestID { return shell.DestSettings }

// Title implements shell.Destination.
func (d *Dest) Title(loc i18n.Localizer) string { return loc.T(i18n.Settings) }

// Entered shows the remembered pane (in the compact layout too: its Back button leads to the list of panes) and takes the request
// that opened Settings. The remembered pane and the keep-running preference are the core's own published values
// (Snapshot.SettingsPane, Snapshot.KeepRunning): nothing is read on the SLOW lane for them. The saved appearance is not published
// by the core yet, so it is still read once on the SLOW lane.
func (d *Dest) Entered(f shell.Frame) {
	d.current = true
	d.inPane = true
	if !d.loaded {
		d.loaded = true
		if !d.paneSet {
			d.pane = f.Snap.SettingsPane
		}
		var look present.AppearanceMode
		var ok bool
		d.svc.SlowJob(func(e *app.Env) {
			if e.Prefs != nil {
				look, ok = e.Prefs.Appearance(), true
			}
		}, func() {
			if ok && !d.gen.appKnown { // a choice made meanwhile is newer than what was read
				d.gen.appearance, d.gen.appKnown = look, true
			}
		})
	}
	d.takeRequest(f)
	d.syncShown(f)
}

// Left tells the core that no settings pane is on screen any more and drops what is not worth keeping: a confirmation, a clean
// form, the password buffer. The window asks before it leaves a form with changes (CanLeave): a form that is still here when Left is called
// is kept for the user's return, without its password (a move that does not ask, a form being saved).
func (d *Dest) Left() {
	d.current = false
	d.rt.forget()
	d.acc.delOpen, d.acc.guardOpen, d.acc.pending = false, false, nil
	d.acc.delWas, d.acc.hasRefocus = false, false
	// a form that outlives the visit is kept for the user's return, without its password (that buffer is never kept: the form then asks for it
	// again, see clearPassword); a clean one is not
	d.leaveForm()
	if fm := d.acc.form; fm != nil && !fm.saving && !fm.dirty() {
		d.dropForm()
	}
	d.acc.refocus = opener{}
	d.told, d.toldSet = domain.None[present.SettingsPane](), false
	d.core.SettingsPaneShown(domain.None[present.SettingsPane]())
}

// Observe follows the application state: a request that arrived while Settings is current ("Edit…" of the status popover does
// not enter it again), the form of an account that is gone, the TLS availability, the audio devices that changed.
func (d *Dest) Observe(f shell.Frame) {
	d.noticeRinging(f)
	d.takeRequest(f)
	d.observeAccounts(f)
	d.observeAudio(f)
	d.syncShown(f)
}

// CanLeave implements shell.Leaver: an account form with unsaved changes is never dropped by a move of the window. The discard
// question is asked and the move goes on (proceed) only if the user discards. A form that is being saved holds the move until the
// core answers: a saved form lets it go, a failed one asks. The move is the pending request of the form (acc.pending), which every
// other way out of the question already clears.
func (d *Dest) CanLeave(proceed func()) bool {
	fm := d.acc.form
	if fm == nil || (!fm.saving && !fm.dirty()) {
		return true
	}
	d.acc.pending = func(shell.Frame) { proceed() } // the newer move replaces a request that waited
	if !fm.saving {
		d.acc.guardOpen = true
	}
	return false
}

// Hidden implements shell.Hider: the window closed (to the tray). The form stays for the user's return, without its password, which
// is dropped now like when the form is left, not kept in memory while nothing shows it. Reset told/toldSet so reopening re-arms
// audio hot-plug polling and live log streaming, and release any in-flight ringtone picker whose callback may be dropped.
func (d *Dest) Hidden() {
	d.leaveForm()
	d.told, d.toldSet = domain.None[present.SettingsPane](), false
	d.rt.forget()
	d.rt.picking = false
}

// WaitingOnSave implements shell.SaveWaiter: the move that was just refused waits for the save in flight.
func (d *Dest) WaitingOnSave() bool { return d.acc.form != nil && d.acc.form.saving }

// ForgetMove implements shell.MoveForgetter: the question closes unanswered and the move that waited for it, or for the save in
// flight, never runs. The form itself stays as it is.
func (d *Dest) ForgetMove() { d.acc.guardOpen, d.acc.pending = false, nil }

// ringing reports whether a call rings in the frame's state.
func ringing(f shell.Frame) bool {
	if len(vm.HandoffRinging(f.Snap.Handoff)) > 0 { // a handoff offered to this device rings like a call
		return true
	}
	for _, c := range f.Snap.State.LiveCalls() {
		if c.State == domain.CallIncoming {
			return true
		}
	}
	return false
}

// noticeRinging answers a call that has just started to ring: its card must never be hidden behind a question of this destination,
// so the questions close and take their safe answer (the account is kept, the changes are kept, a move that waited is forgotten).
// Edge triggered: a ringing call that was not ringing in the previous snapshot.
func (d *Dest) noticeRinging(f shell.Frame) {
	now := map[domain.CallID]bool{}
	fresh := false
	for _, c := range f.Snap.State.LiveCalls() {
		if c.State != domain.CallIncoming {
			continue
		}
		now[c.ID] = true
		fresh = fresh || !d.ringSeen[c.ID]
	}
	d.ringSeen = now
	seen := map[string]bool{}
	for _, id := range vm.HandoffRinging(f.Snap.Handoff) {
		seen[id] = true
		fresh = fresh || !d.handoffSeen[id]
	}
	d.handoffSeen = seen
	if fresh {
		d.acc.delOpen, d.acc.guardOpen, d.acc.pending = false, false, nil
		d.acc.delWas, d.acc.hasRefocus = false, false
	}
}

// ShowsDetail is the top of the compact stack.
func (d *Dest) ShowsDetail() bool { return d.inPane }

// Back pops the compact stack: the account form to the list (asking when it has unsaved changes), the pane to the panes.
func (d *Dest) Back() bool {
	if d.acc.form != nil && d.pane == present.SettingsPaneAccounts {
		d.closeForm(true)
		return true
	}
	if d.inPane {
		d.inPane = false
		return true
	}
	return false
}

// Escape closes the topmost layer: a confirmation, then the account form (UI-194). In the compact layout with nothing open it does
// nothing: the Back button is the way to the list of panes.
func (d *Dest) Escape() bool {
	switch {
	case d.acc.delOpen:
		d.acc.delOpen = false
		return true
	case d.acc.guardOpen:
		d.acc.guardOpen, d.acc.pending = false, nil
		return true
	case d.acc.form != nil && d.pane == present.SettingsPaneAccounts:
		d.closeForm(true)
		return true
	}
	return false
}

// Typed: a digit typed with no text control focused is a tone only in the one case the window decides (a call on the speaker in Tones
// mode), as on History. It is never a tone while a question of this screen is open (a confirmation must not leave for a live call).
func (d *Dest) Typed(shell.Frame, rune) bool { return d.acc.delOpen || d.acc.guardOpen }

// Shortcuts: Mod+, is the window's (it does nothing while Settings is open, UI-193); Escape is Escape above.
func (d *Dest) Shortcuts(kit.OS, i18n.Localizer) []shell.Shortcut { return nil }

// ---- requests ----

// takeRequest takes the pending request to open a pane, to add an account or to edit one, once. The request comes from the core's
// mailbox (PostNavigation): a post while Settings is current wakes the window with a new snapshot, and the Observe of that snapshot
// takes it, with no polling.
func (d *Dest) takeRequest(f shell.Frame) {
	req, ok := d.svc.TakeSettingsRequest()
	if !ok {
		return
	}
	switch req.Kind {
	case app.NavEditAccount:
		d.choosePane(present.SettingsPaneAccounts)
		d.requestForm(f, opener{kind: openedByEdit, profile: req.Profile})
	case app.NavAddAccount:
		// the EMPTY form, whether or not an account exists (a form with changes asks before it is replaced)
		d.choosePane(present.SettingsPaneAccounts)
		d.requestForm(f, opener{kind: openedByAdd})
	default:
		if p, ok := req.Pane.Get(); ok {
			d.choosePane(p)
			// a plain "open Accounts" request opens the empty form only when no account exists yet
			if p == present.SettingsPaneAccounts && len(f.Snap.State.Profiles) == 0 {
				d.requestForm(f, opener{kind: openedByAdd})
			}
		}
	}
	d.inPane = true
}

// choosePane selects a pane and remembers it (SLOW lane).
func (d *Dest) choosePane(p present.SettingsPane) {
	d.paneSet = true
	if d.pane == p {
		return
	}
	d.leaveForm() // the form of the Accounts pane stays, its password does not
	d.pane = p
	d.core.SetSettingsPane(p, nil)
}

// syncShown tells the core which pane is on screen, when that changed: the audio hardware poll runs only while Audio is shown,
// the General pane re-reads the system statuses.
func (d *Dest) syncShown(f shell.Frame) {
	if !d.current {
		return
	}
	var now domain.Option[present.SettingsPane]
	if f.Layout.Mode != kit.ModeCompact || d.inPane {
		now = domain.Some(d.pane)
	}
	if d.toldSet && d.told == now {
		return
	}
	d.told, d.toldSet = now, true
	d.core.SettingsPaneShown(now)
	if now == domain.Some(present.SettingsPaneAudio) {
		d.aud.invalidate()
	}
}

// ---- views ----

// List builds the list pane: the panes (in the compact layout the stack's root).
func (d *Dest) List(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	d.syncShown(f)
	d.paneList(c, env, loc, f)
	if f.Compact() {
		// the stack shows the list of panes alone: a question about a form kept behind it (the pane was changed, Back was pressed)
		// is still asked, here (the detail that builds the dialogs otherwise is not built)
		d.dialogs(c, env, loc, f)
	}
}

// Detail builds the selected pane, with its confirmations.
func (d *Dest) Detail(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	d.syncShown(f)
	switch d.pane {
	case present.SettingsPaneAccounts:
		d.accountsPane(c, env, loc, f)
	case present.SettingsPaneAudio:
		d.audioPane(c, env, loc, f)
	case present.SettingsPaneLogs:
		d.logsPane(c, env, loc, f)
	default:
		d.generalPane(c, env, loc, f)
	}
	d.dialogs(c, env, loc, f)
}

var (
	_ shell.Destination   = (*Dest)(nil)
	_ shell.Leaver        = (*Dest)(nil)
	_ shell.MoveForgetter = (*Dest)(nil)
	_ shell.Hider         = (*Dest)(nil)
	_ shell.SaveWaiter    = (*Dest)(nil)
)
