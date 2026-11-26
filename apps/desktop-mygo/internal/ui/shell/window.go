package shell

import (
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	uistr "dringgphone/desktop/internal/ui"
)

// Deps is what the window is built from.
type Deps struct {
	Core   Core
	Themes *theme.Manager
	// OS picks the chrome and the modifier of the shortcuts (Cmd on macOS, Ctrl elsewhere); the zero value is the host.
	OS kit.OS
	// Now is the clock the call durations are read against (tests pass a fixed one).
	Now func() domain.Timestamp
	// Chrome is the native window the title bar's controls act on; nil makes them inert (tests).
	Chrome kit.Chrome
	// AppName is the name in the title bar.
	AppName string
}

// Window is the main window's state: it lives as long as the application, the toolkit windows come and go (Bind, Unbind).
// Everything below is read and written on the UI goroutine only, except the mailbox and the toolkit window (mu).
type Window struct {
	core   Core
	loc    i18n.Localizer
	themes *theme.Manager
	os     kit.OS
	now    func() domain.Timestamp
	chrome kit.Chrome
	name   string

	dests [numDests]Destination

	// snapshot and what follows from it
	snap    app.Snapshot
	hasSnap bool
	layout  kit.SplitLayout

	cur     DestID
	lastNav DestID
	navSel  int
	mode    kit.LayoutMode
	surface bool // the incoming card fills the content (no other call is live)

	// popovers and dialogs
	statusOpen    bool
	shortcutsOpen bool
	quitOpen      bool
	quitAsked     bool

	// failures
	localErr domain.Option[domain.PresentableError]
	attempts map[domain.CallID]uint64

	// supervised transfer, as the call lane last told
	consult      domain.Option[intents.Consultation]
	consultBusy  bool
	consultAgain bool

	padMode        intents.PadMode
	settingsReq    present.NavigationRequest
	hasSettingsReq bool

	// ended calls: when each was first seen over, and which are being dismissed
	endedSeen  map[domain.CallID]domain.Timestamp
	dismissing map[domain.CallID]bool
	// the open flags of the overflow menus of the call rows
	rowMenus map[domain.CallID]*bool

	// the toolkit window and the mailbox of the hooks (any goroutine)
	mu         sync.Mutex
	uw         app.UIWindow
	off        func()
	prefill    string
	hasPrefill bool
	showCalls  bool
	openSet    bool
}

// New builds the window state. Destinations are registered with Register; those not registered are placeholders.
func New(d Deps) *Window {
	w := &Window{
		core: d.Core, loc: d.Core.Localizer(), themes: d.Themes, os: d.OS, now: d.Now, chrome: d.Chrome, name: d.AppName,
		attempts: map[domain.CallID]uint64{}, endedSeen: map[domain.CallID]domain.Timestamp{}, dismissing: map[domain.CallID]bool{},
		rowMenus: map[domain.CallID]*bool{},
	}
	if w.os == "" {
		w.os = kit.CurrentOS()
	}
	if w.now == nil {
		w.now = func() domain.Timestamp { return domain.Timestamp(time.Now().UnixMilli()) }
	}
	if w.name == "" {
		w.name = "DringgPhone"
	}
	for _, id := range []DestID{DestDial, DestCalls, DestHistory, DestContacts, DestSettings} {
		w.dests[id] = newPlaceholder(id)
	}
	w.mode = kit.ModeUnset
	w.cur, w.lastNav = DestDial, DestDial
	return w
}

// SetChrome gives the title bar the native window its controls act on (a window opened later replaces the former).
func (w *Window) SetChrome(c kit.Chrome) { w.chrome = c }

// Register installs destinations, replacing the placeholders of their IDs. Call it before the first window opens.
func (w *Window) Register(ds ...Destination) {
	for _, d := range ds {
		if d != nil && d.ID() < numDests {
			w.dests[d.ID()] = d
		}
	}
}

// Dest returns the destination of an ID.
func (w *Window) Dest(id DestID) Destination { return w.dests[id] }

// Bind attaches a toolkit window: the core's wake-ups redraw it and the snapshot is read inside its update. Unbind (or the
// window's close) detaches it. Safe to call again for a new window.
func (w *Window) Bind(uw app.UIWindow) {
	// a request to the call lane whose answer was dropped while no window was bound must not block the next ones
	w.consultBusy, w.consultAgain = false, false
	w.mu.Lock()
	old := w.off
	w.uw = uw
	w.mu.Unlock()
	if old != nil {
		old()
	}
	off := w.core.Subscribe(func() { uw.Update(w.refresh) })
	w.mu.Lock()
	w.off = off
	w.mu.Unlock()
	uw.Update(w.refresh)
}

// Unbind detaches the toolkit window (idempotent).
func (w *Window) Unbind() {
	w.mu.Lock()
	off := w.off
	w.off, w.uw = nil, nil
	w.mu.Unlock()
	if off != nil {
		off()
	}
}

// Hooks completes the core's UI hooks (the ones MainUI provides: Dispatch and ShowMain) with the ones of the screens:
// ShowCalls, OpenSettings and PrefillDial. They may be called from any goroutine and before a window exists: they leave a
// note in a mailbox the next frame reads. ConfirmQuit is left nil on purpose, so that a quit request sets Snapshot.QuitPending
// and the confirmation is rendered from it.
func (w *Window) Hooks(base app.UIHooks) app.UIHooks {
	h := base
	show := func() {
		if base.ShowMain != nil {
			base.ShowMain()
		}
	}
	h.ShowCalls = func() {
		w.mu.Lock()
		w.showCalls = true
		w.mu.Unlock()
		w.wake()
		show()
	}
	h.OpenSettings = func() {
		w.mu.Lock()
		w.openSet = true
		w.mu.Unlock()
		w.wake()
		show()
	}
	h.PrefillDial = func(destination string) {
		w.mu.Lock()
		w.prefill, w.hasPrefill = destination, true
		w.mu.Unlock()
		w.wake()
	}
	return h
}

// wake redraws the window (from any goroutine) when there is one.
func (w *Window) wake() { w.Post(func() {}) }

// drain applies what the hooks left: a prefill (never dials), a request for Calls or Settings. UI goroutine.
func (w *Window) drain() {
	w.mu.Lock()
	prefill, hasPrefill := w.prefill, w.hasPrefill
	showCalls, openSet := w.showCalls, w.openSet
	w.prefill, w.hasPrefill, w.showCalls, w.openSet = "", false, false, false
	w.mu.Unlock()
	if showCalls {
		w.Go(DestCalls)
	}
	if openSet {
		w.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings})
	}
	if hasPrefill {
		w.Go(DestDial)
		if p, ok := w.dests[DestDial].(interface{ Prefill(string) }); ok {
			p.Prefill(prefill)
		}
		w.FocusDial()
	}
}

// refresh reads the core's snapshot (inside the window's update) and reacts to a new one.
func (w *Window) refresh() {
	s := w.core.Snapshot()
	if w.hasSnap && s.Revision == w.snap.Revision {
		return
	}
	old := w.snap
	first := !w.hasSnap
	w.snap, w.hasSnap = s, true
	w.observe(old, first)
}

// ensureSnap makes sure the first frame has a snapshot even when no update ran yet.
func (w *Window) ensureSnap() {
	if !w.hasSnap {
		w.refresh()
	}
}

// observe reacts to a new snapshot: forgets what belongs to calls that are gone, follows the quit request, keeps the
// supervised transfer in step, acknowledges missed calls while Calls or History is open, and tells the current destination.
func (w *Window) observe(old app.Snapshot, first bool) {
	s := w.snap
	for id := range w.attempts {
		if _, ok := s.State.Calls[id]; !ok {
			delete(w.attempts, id)
		}
	}
	for id := range w.rowMenus {
		if _, ok := s.State.Calls[id]; !ok {
			delete(w.rowMenus, id)
		}
	}
	for id := range w.endedSeen {
		if _, ok := s.State.Calls[id]; !ok {
			delete(w.endedSeen, id)
			delete(w.dismissing, id)
		}
	}
	if s.QuitPending != w.quitAsked {
		w.quitAsked = s.QuitPending
		w.quitOpen = s.QuitPending
	}
	if w.consult.IsSome() {
		w.refreshConsult()
	}
	w.acknowledgeMissed()
	w.dests[w.cur].Observe(w.frame())
}

func (w *Window) hasLiveCalls() bool { return len(w.snap.State.LiveCalls()) > 0 }

// acknowledgeMissed clears the missed-call badge while Calls or History is the current destination (UI-092).
func (w *Window) acknowledgeMissed() {
	if (w.cur == DestCalls || w.cur == DestHistory) && len(w.snap.State.MissedCalls) > 0 {
		w.core.SubmitCall(func(e *app.CallEnv) { e.Store.ClearMissedCalls() })
	}
}

// refreshConsult asks the call lane for the supervised transfer model's state (the model belongs to that lane); one request
// is in flight at a time, a request made meanwhile runs once more afterwards.
func (w *Window) refreshConsult() {
	if w.consultBusy {
		w.consultAgain = true
		return
	}
	w.consultBusy = true
	if !w.core.SubmitCall(func(e *app.CallEnv) {
		c := e.Supervised.Snapshot(e.Store.State())
		w.Post(func() { w.setConsult(c) })
	}) {
		w.consultBusy = false
	}
}

func (w *Window) setConsult(c domain.Option[intents.Consultation]) {
	w.consult = c
	w.consultBusy = false
	if w.consultAgain {
		w.consultAgain = false
		if w.consult.IsSome() {
			w.refreshConsult()
		}
	}
}

// Frame is the Frame of the current destination with the layout of the last frame.
func (w *Window) Frame() Frame { w.ensureSnap(); return w.frame() }

// frame is the Frame of the current destination with the layout of the last frame.
func (w *Window) frame() Frame {
	return Frame{Snap: &w.snap, Now: w.now(), Layout: w.layout, Width: w.layout.Width, Svc: w}
}

// ---- Services ----

// Loc is the language of the run.
func (w *Window) Loc() i18n.Localizer { return w.loc }

// OS is the chrome in use.
func (w *Window) OS() kit.OS { return w.os }

// Mod is the modifier of the platform's shortcuts: Cmd on macOS, Ctrl elsewhere.
func (w *Window) Mod() ui.Modifiers {
	if w.os == kit.Darwin {
		return ui.Super
	}
	return ui.Ctrl
}

// ModName is the name of that modifier as the sheet and the hints write it.
func (w *Window) ModName() string {
	if w.os == kit.Darwin {
		return "Cmd"
	}
	return "Ctrl"
}

// Hints are the shortcut texts of the call actions.
func (w *Window) Hints() (mute, hold, keypad, transfer string) {
	m := w.ModName() + "+" + uistr.T(w.loc, uistr.KeyCapShift) + "+"
	return m + "M", m + "H", m + "K", m + "T"
}

// Post runs fn on the UI goroutine later; before a window exists, or after it closed, it is dropped.
func (w *Window) Post(fn func()) {
	w.mu.Lock()
	uw := w.uw
	w.mu.Unlock()
	if uw != nil {
		uw.Update(fn)
	}
}

// SlowJob runs work on the SLOW lane, then apply on the UI goroutine.
func (w *Window) SlowJob(work func(*app.Env), apply func()) {
	w.core.Submit(func(e *app.Env) {
		work(e)
		w.Post(apply)
	})
}

// PlaceCall places a call (CALL lane). Failures are for the caller's inline line.
func (w *Window) PlaceCall(destination string, account domain.Option[domain.UUID], done func(domain.CallID, error)) {
	w.core.PlaceCall(destination, account, done)
}

func (w *Window) rearmOnFailure(id domain.CallID) func(error) {
	return func(err error) {
		if err != nil {
			w.attempts[id]++
		}
	}
}

// Answer answers a ringing call.
func (w *Window) Answer(id domain.CallID) {
	re := w.rearmOnFailure(id)
	w.core.Answer(id, func(err error) {
		re(err)
		if err == nil {
			w.Go(DestCalls) // the answered call's controls are the Calls destination's
		}
	})
}

// HangUp hangs up or declines a call; a call whose state may be stale (after an event loss) is dropped the safe way.
func (w *Window) HangUp(id domain.CallID) {
	if w.snap.Unverified[id] {
		w.core.DropUnverified(id, w.rearmOnFailure(id))
		return
	}
	w.core.HangUp(id, w.rearmOnFailure(id))
}

// ToggleHold holds or resumes a call.
func (w *Window) ToggleHold(id domain.CallID) { w.core.ToggleHold(id, w.rearmOnFailure(id)) }

// ToggleMute mutes or unmutes a call.
func (w *Window) ToggleMute(id domain.CallID) { w.core.ToggleMute(id, w.rearmOnFailure(id)) }

// SwitchTo gives a call the speaker.
func (w *Window) SwitchTo(id domain.CallID) { w.core.SwitchTo(id, w.rearmOnFailure(id)) }

// SendTones sends keypad tones to a call.
func (w *Window) SendTones(call domain.CallID, digits string) {
	w.core.SendDTMFTo(call, digits, func(error) {})
}

// Transfer starts a blind transfer; done receives the error to show inline.
func (w *Window) Transfer(call domain.CallID, destination string, done func(error)) {
	w.core.Transfer(call, destination, done)
}

// SupervisedBegin starts a consultation call; done receives the error to show inline.
func (w *Window) SupervisedBegin(source domain.CallID, destination string, done func(error)) {
	w.core.SupervisedBegin(source, destination, func(c domain.Option[intents.Consultation], err error) {
		w.setConsult(c)
		w.refreshConsultSoon()
		done(err)
	})
}

// SupervisedComplete completes the transfer; a failure is shown by the consultation panel (its phase turns Failed).
func (w *Window) SupervisedComplete(source domain.CallID) {
	w.core.SupervisedComplete(source, func(c domain.Option[intents.Consultation], err error) {
		w.setConsult(c)
		if err != nil {
			w.attempts[w.consultCall(source)]++
			w.ShowError(err)
		}
		w.refreshConsultSoon()
	})
}

// SupervisedCancel hangs up the consultation call and resumes the original.
func (w *Window) SupervisedCancel(source domain.CallID) {
	w.core.SupervisedCancel(source, func(c domain.Option[intents.Consultation], err error) {
		w.setConsult(c)
		if err != nil {
			w.ShowError(err)
		}
		w.refreshConsultSoon()
	})
}

func (w *Window) consultCall(source domain.CallID) domain.CallID {
	if c, ok := w.consult.Get(); ok && c.Source == source {
		return c.Call
	}
	return source
}

func (w *Window) refreshConsultSoon() {
	if w.consult.IsSome() {
		w.refreshConsult()
	}
}

// DismissCall removes an ended call from the list.
func (w *Window) DismissCall(id domain.CallID) {
	w.core.SubmitCall(func(e *app.CallEnv) { e.Store.DismissCall(id) })
}

// DismissTransferMessage dismisses the failure or unknown-outcome message of a call's transfer.
func (w *Window) DismissTransferMessage(id domain.CallID) {
	w.core.SubmitCall(func(e *app.CallEnv) { e.Store.DismissTransferMessage(id) })
}

// NewTransferSheet builds the model of the transfer sheet of a call.
func (w *Window) NewTransferSheet(call domain.CallID, remoteName string) *intents.TransferSheetModel {
	return intents.NewTransferSheetModel(w.core.Store(), call, remoteName)
}

// Consultation is the supervised transfer in progress.
func (w *Window) Consultation() domain.Option[intents.Consultation] { return w.consult }

// Rearm is the failure counter of a call.
func (w *Window) Rearm(id domain.CallID) uint64 { return w.attempts[id] }

// PadSendsTones: pad keys send tones now (a call is on the speaker and the user did not choose to dial a new number).
func (w *Window) PadSendsTones() bool {
	w.ensureSnap()
	return w.padMode == intents.PadTones && present.DTMFTarget(w.snap.State.AudioFocusCall()).IsSome()
}

// PadMode is what the pad keys do while a call is on the speaker.
func (w *Window) PadMode() intents.PadMode { return w.padMode }

// SetPadMode changes it.
func (w *Window) SetPadMode(m intents.PadMode) { w.padMode = m }

// Current is the current destination.
func (w *Window) Current() DestID { return w.cur }

// Go makes a destination current.
func (w *Window) Go(d DestID) {
	if d >= numDests {
		return
	}
	if d == w.cur {
		return
	}
	w.dests[w.cur].Left()
	w.cur = d
	for _, n := range NavDests {
		if n == d {
			w.lastNav = d
		}
	}
	w.ensureSnap()
	f := w.frame()
	w.dests[d].Entered(f)
	w.dests[d].Observe(f)
	w.acknowledgeMissed()
}

// FocusDial shows the Dial destination and asks its field to take the focus.
func (w *Window) FocusDial() {
	w.Go(DestDial)
	if f, ok := w.dests[DestDial].(interface{ FocusField() }); ok {
		f.FocusField()
	}
}

// OpenSettings shows Settings; the request (a pane, an account to edit) is kept for the Settings destination to take.
func (w *Window) OpenSettings(req present.NavigationRequest) {
	w.settingsReq, w.hasSettingsReq = req, true
	w.Go(DestSettings)
}

// TakeSettingsRequest returns the pending request once.
func (w *Window) TakeSettingsRequest() (present.NavigationRequest, bool) {
	r, ok := w.settingsReq, w.hasSettingsReq
	w.settingsReq, w.hasSettingsReq = present.NavigationRequest{}, false
	return r, ok
}

// ShowError keeps an error until the user dismisses it.
func (w *Window) ShowError(err error) {
	if err == nil {
		return
	}
	p, ok := intents.Presentable(err)
	if !ok {
		p = domain.NewPresentableError(uistr.T(w.loc, uistr.ErrorTitleFallback), err.Error())
	}
	w.localErr = domain.Some(p)
}

// dismissError closes the error band: the local error and the store's.
func (w *Window) dismissError() {
	w.localErr = domain.None[domain.PresentableError]()
	w.core.SubmitCall(func(e *app.CallEnv) { e.Store.DismissError() })
}

// Snapshot is the snapshot of the current frame (a copy).
func (w *Window) Snapshot() app.Snapshot { w.ensureSnap(); return w.snap }

// Layout is the layout of the last frame.
func (w *Window) Layout() kit.SplitLayout { return w.layout }

var _ Services = (*Window)(nil)
