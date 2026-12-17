package shell

import (
	"strings"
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
	"dringgphone/desktop/internal/tokens"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/vm"
)

// Deps is what the window is built from.
type Deps struct {
	Core   Core
	Themes *theme.Manager
	// OS picks the chrome and the modifier of the shortcuts (Cmd on macOS, Ctrl elsewhere); the zero value is the host.
	OS kit.OS
	// Now overrides the clock the call durations are read against; nil uses Snapshot.Now (the store's clock at the publication).
	Now func() domain.Timestamp
	// Chrome is the native window the title bar's controls act on; nil makes them inert (tests).
	Chrome kit.Chrome
	// AppName is the name in the title bar.
	AppName string
	// AppVersion is the subtle version shown in the title bar (empty omits it).
	AppVersion string
}

// flight names an intent in flight: a call and what was asked of it.
type flight struct {
	id   domain.CallID
	kind uint8
}

const (
	flightAnswer uint8 = iota
	flightHangUp
)

// Window is the main window's state: it lives as long as the application, the toolkit windows come and go (Bind, Unbind).
// Everything below is read and written on the UI goroutine only, except the mailbox and the toolkit window (mu).
type Window struct {
	probes *kit.Probes
	core   Core
	loc    i18n.Localizer
	themes *theme.Manager
	os     kit.OS
	now    func() domain.Timestamp
	chrome  kit.Chrome
	name    string
	version string

	dests [numDests]Destination

	// snapshot and what follows from it; parties shows the retrieve and takeover calls of "Move to device" as their original
	// party (applied to every snapshot taken, so no screen ever shows the park slot)
	parties vm.PartyMemo
	snap    app.Snapshot
	hasSnap bool
	layout  kit.SplitLayout

	cur     DestID
	lastNav DestID
	// callsWanted is when Calls was asked for while there was no call to show (zero: no such request waits); see wantCalls.
	callsWanted time.Time
	callsFrom   DestID // where the user was when that request was made; it is followed only while they are still there
	navSel      int
	mode        kit.LayoutMode
	surface     bool // the incoming card fills the content (no other call is live)

	// popovers and dialogs
	statusOpen      bool
	statusNoRestore bool
	techOpen        map[domain.UUID]bool
	chipEl        ui.Element // the status chip of this frame: the anchor of the status popover (valid for the frame only)
	shortcutsOpen bool
	quitOpen      bool
	quitAsked     bool
	// ring tracks the ringing calls and handoffs already noticed: a new one closes the overlays that would cover its card.
	ring vm.RingTracker
	// surfNeed: the height of the full incoming card, measured (surfaceView decides the short form from it)
	surfNeed surfaceNeed

	// geometry: the window's height and the content area's (measured the frame before), for Frame.Height
	winH, contentH float32
	// textFocus: a control that takes text had the focus when the frame was built
	textFocus bool
	// navigation guard: the generation of the latest request to leave a destination (optional.go: leave)
	leaveGen uint64
	// answering: the move being asked is the one that follows the answer of a call (leave does not drop it for the call that rings).
	answering bool
	// pend is the move the current destination refused and may still allow (a save in flight): the line that says so reads it.
	pend pendingMove
	// noticeHeld: the notice that a move was not made because a call rings is showing (since noticeAt, zero until drawn).
	noticeHeld bool
	noticeAt   time.Time
	// DTMF confirmation line (typed digits sent while the focus is on a control that takes no text)
	tone   string
	toneAt time.Time
	// afterEnd: a hang up or decline succeeded for this call; once it is over the focus goes to a defined place (observe)
	afterEnd map[domain.CallID]bool

	// inflight are the Answer and Hang up (also Decline) intents sent and not yet over, by call: every host of these controls (the
	// surface card, the pinned bar, the docked bar, the card in the quit dialog) has a latch of its own, so the window is the one place
	// that knows an intent is on its way; a second request for the same call and kind is ignored until the intent failed (re-arm) or
	// the call left the state.
	inflight map[flight]bool
	// latch is the kit's shared report latch: every call control of the window (banner, surface, short form, hosted card, call bar,
	// pinned bar, call card, rows, consultation panel) gets it, and it keeps only the calls presented (observe).
	latch kit.CallLatch

	// failures
	localErr domain.Option[domain.PresentableError]
	attempts map[domain.CallID]uint64
	// handoffAttempts re-arm the takeover card of an incoming handoff after a refused request (handoff.go).
	handoffAttempts map[string]uint64

	padMode intents.PadMode
	// Dial and Contacts share Rust's DialView placing flag. It survives toolkit-window changes: core intent completions use the
	// application's UI dispatcher (with its no-window fallback), not Post, so a close-to-tray never drops the completion.
	dialPlacing         bool
	dialPlaceGeneration uint64
	// chords are the shortcuts the last frame registered (Registered).
	chords []Chord
	// cardBuilds counts the incoming cards built in the frame being built, and cardBuildsLast in the last frame that ended (a test hook:
	// the card of a ringing call must exist once, behind a dialog too, or its buttons would be there twice).
	cardBuilds, cardBuildsLast int
	// quitGen numbers the quit questions asked through the registered asker: only the newest proceed counts.
	quitGen uint64

	// ended calls: when each was first seen over, and which are being dismissed
	endedSeen  map[domain.CallID]domain.Timestamp
	dismissing map[domain.CallID]bool
	// retrying tracks in-flight registration retries per account UUID so the popover button disables and shows a spinner.
	retrying map[domain.UUID]bool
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

// SetProbes enables the explicit development-only widget recorder. Nil keeps normal windows uninstrumented.
func (w *Window) SetProbes(p *kit.Probes) { w.probes = p }

// New builds the window state. Destinations are registered with Register; those not registered are placeholders.
func New(d Deps) *Window {
	w := &Window{
		core: d.Core, loc: d.Core.Localizer(), themes: d.Themes, os: d.OS, now: d.Now, chrome: d.Chrome, name: d.AppName,
		version: formatTitleBarVersion(d.AppVersion),
		attempts: map[domain.CallID]uint64{}, endedSeen: map[domain.CallID]domain.Timestamp{}, dismissing: map[domain.CallID]bool{},
		retrying: map[domain.UUID]bool{},
		inflight: map[flight]bool{}, rowMenus: map[domain.CallID]*bool{}, afterEnd: map[domain.CallID]bool{},
	}
	if w.os == "" {
		w.os = kit.CurrentOS()
	}
	if w.name == "" {
		w.name = kit.DefaultAppName
	}
	for _, id := range []DestID{DestDial, DestCalls, DestHistory, DestContacts, DestSettings} {
		w.dests[id] = newPlaceholder(id)
	}
	w.mode = kit.ModeUnset
	w.cur, w.lastNav = DestDial, DestDial
	// Registered ONCE, here, never per render or per window (every registration invalidates the proceed of the question that is
	// showing). While no toolkit window is bound the asker answers true: a refusal nobody can answer would leave the tray's Quit
	// doing nothing (app.Core.SetQuitAsker).
	w.core.SetQuitAsker(w.askQuit)
	return w
}

// clock is the time the call durations are read against: the override of Deps.Now, else the clock of the snapshot (the store's),
// else the wall clock before the first snapshot.
func (w *Window) clock() domain.Timestamp {
	if w.now != nil {
		return w.now()
	}
	if w.snap.Now != 0 {
		return w.snap.Now
	}
	return domain.Timestamp(time.Now().UnixMilli())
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
	off, had := w.off, w.uw != nil
	w.off, w.uw = nil, nil
	w.mu.Unlock()
	if off != nil {
		off()
	}
	if had {
		// the window is gone: what a destination must not keep while nothing shows it goes now (Hider), on the UI goroutine this is
		// called from (the toolkit window's closed event)
		for _, d := range w.dests {
			if h, ok := d.(Hider); ok {
				h.Hidden()
			}
		}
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
		if w.callsShowable() {
			w.Go(DestCalls)
		} else {
			w.Go(DestDial) // the OS asked for the calls and there is none: the phone item shows the dialler
		}
	}
	if openSet {
		w.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings})
	}
	if hasPrefill {
		// the draft is put in the field only when the move to Dial happened: a destination with unsaved work may refuse the leave
		w.goThen(DestDial, func() {
			if p, ok := w.dests[DestDial].(interface{ Prefill(string) }); ok {
				p.Prefill(prefill)
			}
			w.FocusDial()
		})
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
	s.State = w.parties.Apply(s.State, s.Handoff)
	w.snap, w.hasSnap = s, true
	w.observe(old, first)
}

// ensureSnap makes sure the first frame has a snapshot even when no update ran yet.
func (w *Window) ensureSnap() {
	if !w.hasSnap {
		w.refresh()
	}
}

// pruneCallMaps drops tracking state for calls and handoffs that have left the snapshot.
// Safe to call from both observe (main window) and PopupView (tray popup) without acknowledging missed calls.
func (w *Window) pruneCallMaps(s app.Snapshot) {
	for id := range w.attempts {
		if _, ok := s.State.Calls[id]; !ok {
			delete(w.attempts, id)
		}
	}
	live := make([]any, 0, len(s.State.Calls)+len(s.Handoff.Incoming))
	for id := range s.State.Calls {
		live = append(live, id)
	}
	liveHandoffs := make(map[string]struct{}, len(s.Handoff.Incoming))
	for _, in := range s.Handoff.Incoming {
		live = append(live, "handoff:"+in.ID)
		liveHandoffs[in.ID] = struct{}{}
	}
	w.latch.Retain(live...)
	for id := range w.handoffAttempts {
		if _, ok := liveHandoffs[id]; !ok {
			delete(w.handoffAttempts, id)
		}
	}
	for k := range w.inflight {
		if _, ok := s.State.Calls[k.id]; !ok {
			delete(w.inflight, k)
		}
	}
}

// observe reacts to a new snapshot: forgets what belongs to calls that are gone, follows the quit request, keeps the
// supervised transfer in step, acknowledges missed calls while History is open, and tells the current destination.
func (w *Window) observe(old app.Snapshot, first bool) {
	s := w.snap
	w.pruneCallMaps(s)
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
	w.noticeRinging()
	w.noticeEnded()
	w.leaveEmptyCalls()
	w.followCalls()
	w.acknowledgeMissed()
	w.dests[w.cur].Observe(w.frame())
}

func (w *Window) hasLiveCalls() bool { return len(w.snap.State.LiveCalls()) > 0 }

// acknowledgeMissed clears the missed-call badge only while History is the current destination.
func (w *Window) acknowledgeMissed() {
	if w.cur == DestHistory && len(w.snap.State.MissedCalls) > 0 {
		w.core.ClearMissedCalls()
	}
}

// IncomingCardBuilds is how many incoming cards (the surface, the banner, the short form, the one a dialog hosts) the last frame built.
// It is 1 while a call rings, wherever the card is, and 0 otherwise.
func (w *Window) IncomingCardBuilds() int { return w.cardBuildsLast }

// Frame is the Frame of the current destination with the layout of the last frame.
func (w *Window) Frame() Frame { w.ensureSnap(); return w.frame() }

// frame is the Frame of the current destination with the layout of the last frame.
func (w *Window) frame() Frame {
	return Frame{Snap: &w.snap, Now: w.clock(), Layout: w.layout, Width: w.layout.Width, Height: w.paneHeight(w.layout), Svc: w}
}

// paneHeight is the height a pane of the layout has: the content area measured in the previous frame (the window's less what is
// above it, before the first measure), less the bottom bar in the compact layout. It lets a destination decide by height (a
// 320 x 480 window has no room for what a 360 x 800 one has).
func (w *Window) paneHeight(l kit.SplitLayout) float32 {
	h := w.contentH
	if h <= 0 {
		h = w.winH - tokens.TitlebarHeight
	}
	if l.Mode == kit.ModeCompact {
		if w.snap.CompactMode {
			h -= tokens.CompactNavBottomHeight
		} else {
			h -= tokens.NavBottomHeight
		}
	}
	return max(h, 0)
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

// ModName is the key cap of that modifier as the sheet and the hints write it ("Cmd", "Ctrl"), from the table.
func (w *Window) ModName() string {
	if w.os == kit.Darwin {
		return uistr.T(w.loc, uistr.KeyCapCmd)
	}
	return uistr.T(w.loc, uistr.KeyCapCtrl)
}

// Caps joins key caps the way a shortcut hint writes them ("Cmd+Shift+M").
func (w *Window) Caps(caps ...string) string {
	return strings.Join(caps, uistr.T(w.loc, uistr.KeyCapJoin))
}

// Hints are the shortcut texts of the call actions.
func (w *Window) Hints() (mute, hold, keypad, transfer string) {
	m, sh := w.ModName(), uistr.T(w.loc, uistr.KeyCapShift)
	return w.Caps(m, sh, "M"), w.Caps(m, sh, "H"), w.Caps(m, sh, "K"), w.Caps(m, sh, "T")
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
	k := flight{id, flightAnswer}
	if w.inflight[k] {
		return
	}
	w.inflight[k] = true
	re := w.rearmOnFailure(id)
	w.core.Answer(id, func(err error) {
		re(err)
		if err != nil {
			delete(w.inflight, k) // failed: the control is armed again
		}
		if err == nil {
			// the answered call's controls are the Calls destination's (a destination with unsaved work is asked first). The call
			// can still ring in the snapshot (its event is on the way): this move is the user's answer, not a move asked over the
			// card, so it is not dropped for the ringing call (leave).
			w.answering = true
			w.Go(DestCalls)
			w.answering = false
		}
	})
}

// HangUp hangs up or declines a call; a call whose state may be stale (after an event loss) is dropped the safe way.
func (w *Window) HangUp(id domain.CallID) {
	k := flight{id, flightHangUp}
	if w.inflight[k] {
		return
	}
	w.inflight[k] = true
	re := w.rearmOnFailure(id)
	done := func(err error) {
		re(err)
		if err != nil {
			delete(w.inflight, k)
		}
		if err == nil {
			w.afterEnd[id] = true
			w.noticeEnded() // the call may already be over in the snapshot the UI has
		}
	}
	if w.snap.Unverified[id] {
		w.core.DropUnverified(id, done)
		return
	}
	w.core.HangUp(id, done)
}

// ToggleHold holds or resumes a call.
func (w *Window) ToggleHold(id domain.CallID) { w.core.ToggleHold(id, w.rearmOnFailure(id)) }

// ToggleMute mutes or unmutes a call.
func (w *Window) ToggleMute(id domain.CallID) { w.core.ToggleMute(id, w.rearmOnFailure(id)) }

// ToggleRecording starts or stops local WAV recording for a call.
func (w *Window) ToggleRecording(id domain.CallID) {
	w.core.ToggleRecording(id, w.rearmOnFailure(id))
}

// SwitchTo gives a call the speaker.
func (w *Window) SwitchTo(id domain.CallID) { w.core.SwitchTo(id, w.rearmOnFailure(id)) }

// VoiceLevel reads the remote level of a call for the voice visualizer's poller (blocking: not on the UI goroutine).
func (w *Window) VoiceLevel(call domain.CallID) (float32, bool) { return w.core.VoiceLevel(call) }

// SendTones sends keypad tones to a call.
func (w *Window) SendTones(call domain.CallID, digits string) {
	w.core.SendDTMFTo(call, digits, func(error) {})
}

// KeyTone plays the sound of a dial key (Services).
func (w *Window) KeyTone(key rune) { w.core.PlayKeyTone(key) }

// Transfer starts a blind transfer; done receives the error to show inline.
func (w *Window) Transfer(call domain.CallID, destination string, done func(error)) {
	w.core.Transfer(call, destination, done)
}

// SupervisedBegin starts a consultation call; done receives the error to show inline.
func (w *Window) SupervisedBegin(source domain.CallID, destination string, done func(error)) {
	w.core.SupervisedBegin(source, destination, func(_ domain.Option[intents.Consultation], err error) {
		done(err)
	})
}

// SupervisedComplete completes the transfer; a failure is shown by the consultation panel (its phase turns Failed).
func (w *Window) SupervisedComplete(source domain.CallID) {
	w.core.SupervisedComplete(source, func(c domain.Option[intents.Consultation], err error) {
		if err != nil {
			w.attempts[w.consultCall(source, c)]++
			w.ShowError(err)
		}
	})
}

// SupervisedCancel hangs up the consultation call and resumes the original.
func (w *Window) SupervisedCancel(source domain.CallID) {
	w.core.SupervisedCancel(source, func(_ domain.Option[intents.Consultation], err error) {
		if err != nil {
			w.ShowError(err)
		}
	})
}

// consultCall is the call whose controls failed when the transfer of source could not be completed: the consultation call
// (from the result the core gave, which is the model's state after the step), else the source.
func (w *Window) consultCall(source domain.CallID, after domain.Option[intents.Consultation]) domain.CallID {
	if c, ok := after.Get(); ok && c.Source == source {
		return c.Call
	}
	if c, ok := w.snap.Consultation.Get(); ok && c.Source == source {
		return c.Call
	}
	return source
}

// DismissCall removes an ended call from the list.
func (w *Window) DismissCall(id domain.CallID) {
	w.core.DismissCall(id)
}

// DismissTransferMessage dismisses the failure or unknown-outcome message of a call's transfer.
func (w *Window) DismissTransferMessage(id domain.CallID) {
	w.core.DismissTransferMessage(id)
}

// NewTransferSheet builds the model of the transfer sheet of a call.
func (w *Window) NewTransferSheet(call domain.CallID, remoteName string) *intents.TransferSheetModel {
	return intents.NewTransferSheetModel(w.core.Store(), call, remoteName)
}

// Consultation is the supervised transfer in progress.
func (w *Window) Consultation() domain.Option[intents.Consultation] { return w.snap.Consultation }

// Latch is the window's shared call-control latch.
func (w *Window) Latch() *kit.CallLatch { return &w.latch }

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

// Go makes a destination current, after the current one agreed to be left (see Leaver: a destination with unsaved work shows its
// own guard and the move happens when the user confirms).
func (w *Window) Go(d DestID) { w.goThen(d, nil) }

// goThen is Go with what follows the move (a prefill, the focus of a field): it runs only when the move happened, or at once when
// the destination is already the current one.
func (w *Window) goThen(d DestID, then func()) {
	if d >= numDests {
		return
	}
	w.callsWanted = time.Time{} // every navigation request replaces the one that was waiting for a call
	if d == DestCalls && !w.callsShowable() {
		// Calls with no call would only say "No calls": the user stays where they are (the dialler when they were on Calls). What was to
		// follow belonged to the calls screen (a panel of a call), so it is dropped. The request is kept for a moment (wantCalls): a call just placed is not in
		// the state yet when its callback asks for Calls.
		if w.cur == DestCalls {
			w.goThen(DestDial, w.wantCalls)
		} else {
			w.wantCalls() // from History or Contacts the user stays there until the call shows, not through the dialler
		}
		return
	}
	if d == w.cur {
		if then != nil {
			then()
		}
		return
	}
	w.leave(w.dests[d].Title(w.loc), func() {
		w.goNow(d)
		if then != nil {
			then()
		}
	})
}

// goNow makes a destination current without asking.
func (w *Window) goNow(d DestID) {
	if d == DestCalls && !w.callsShowable() {
		d = DestDial
	}
	if d >= numDests || d == w.cur {
		return
	}
	w.dests[w.cur].Left()
	w.cur = d
	if _, ok := NavIndex(d); ok {
		w.lastNav = d
	}
	w.ensureSnap()
	f := w.frame()
	w.dests[d].Entered(f)
	w.dests[d].Observe(f)
	w.acknowledgeMissed()
}

// callsShowable reports that the Calls destination has something to show: a call in the list, live or ended and not yet dismissed
// (exactly when it does not draw its empty state). It reads the core's latest snapshot, not the one the last frame drew: the move to
// Calls is asked in the callback of a placed or answered call, which can come before the frame that shows the call (see ringingNow).
func (w *Window) callsShowable() bool { return len(w.core.Snapshot().State.CallList()) > 0 }

// phoneDest is where the phone item of the navigation (and Mod+1) leads: the calls when there is one to show and the user is not
// already looking at them, else the dialler. So the item toggles between the two while a call is there.
func (w *Window) phoneDest() DestID {
	if w.cur != DestCalls && w.callsShowable() {
		return DestCalls
	}
	return DestDial
}

// callsWantedFor is how long a request for Calls that found no call waits for one. The call of a placement that succeeded enters the
// state with the engine's next event, a moment after the callback that asks for Calls; anything later is not that call.
const callsWantedFor = 5 * time.Second

// wantCalls keeps a request for Calls that was sent to the dialler because no call was there yet, and follows it at once if the
// call arrived meanwhile.
func (w *Window) wantCalls() {
	w.callsWanted, w.callsFrom = time.Now(), w.cur
	w.followCalls()
}

// followCalls honours the waiting request for Calls once there is a call to show, if the user is still where they asked from. Any
// navigation request in between dropped it (goThen).
func (w *Window) followCalls() {
	if w.callsWanted.IsZero() {
		return
	}
	if w.cur != w.callsFrom || time.Since(w.callsWanted) > callsWantedFor {
		w.callsWanted = time.Time{}
		return
	}
	if w.callsShowable() {
		w.Go(DestCalls)
	}
}

// leaveEmptyCalls shows the dialler when the calls screen has nothing left to show (the last call was dismissed): the phone item
// never shows "No calls". A call that ended as a failure stays in the list until the user dismisses it, and so does the screen.
func (w *Window) leaveEmptyCalls() {
	if w.cur == DestCalls && len(w.snap.State.CallList()) == 0 {
		w.FocusDial()
	}
}

// FocusDial shows the Dial destination and asks its field to take the focus.
func (w *Window) FocusDial() {
	w.goThen(DestDial, func() {
		if f, ok := w.dests[DestDial].(interface{ FocusField() }); ok {
			f.FocusField()
		}
	})
}

// OpenSettings shows Settings; the request (a pane, an account to edit) goes through the core's mailbox for the Settings
// destination to take.
func (w *Window) OpenSettings(req present.NavigationRequest) {
	w.OpenSettingsRequest(app.FromPresent(req))
}

// OpenSettingsRequest is OpenSettings with the core's own request. The request is posted to the core (PostNavigation: one slot, the
// newest wins, the post wakes the window), and only when the move can happen: Settings already current takes it in its next Observe
// (which asks its own question before it replaces a form with changes); another destination is asked first (Leaver) and Settings
// takes the request when it is entered.
func (w *Window) OpenSettingsRequest(req app.NavigationRequest) {
	if w.cur == DestSettings {
		w.core.PostNavigation(req)
		return
	}
	w.leave(w.dests[DestSettings].Title(w.loc), func() {
		w.core.PostNavigation(req)
		w.goNow(DestSettings)
	})
}

// TakeSettingsRequest returns the core's pending navigation request once.
func (w *Window) TakeSettingsRequest() (app.NavigationRequest, bool) { return w.core.TakeNavigation() }

// SetDialAccount tells the core which account the Dial view selected.
func (w *Window) SetDialAccount(id domain.Option[domain.UUID]) { w.core.SetDialAccount(id) }

// bound reports whether a toolkit window is attached.
func (w *Window) bound() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.uw != nil
}

// askQuit is the quit asker registered with the core (app.Core.SetQuitAsker): it bridges to the current destination's Leaver. It
// answers true when nothing is dirty (proceed is then NOT called) and when no window is bound (closed to the tray: there is no guard
// to draw, and the tray's Quit must never be held). On a refusal the destination shows its discard question and, if the user
// discards, calls the proceed given here, which starts the quit over. Every ask replaces what it stored: only the newest proceed
// quits, an older one (the user quit again meanwhile) does nothing, and so does a navigation question that was waiting.
func (w *Window) askQuit(proceed func()) bool {
	if !w.bound() {
		return true
	}
	w.quitGen++
	gen := w.quitGen
	w.leaveGen++
	l, ok := w.dests[w.cur].(Leaver)
	if !ok {
		return true
	}
	if l.CanLeave(func() {
		if gen == w.quitGen {
			proceed()
		}
	}) {
		return true
	}
	w.wake() // draw the question now
	return false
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
	w.core.DismissError()
}

// Snapshot is the snapshot of the current frame (a copy).
func (w *Window) Snapshot() app.Snapshot { w.ensureSnap(); return w.snap }

// Layout is the layout of the last frame.
func (w *Window) Layout() kit.SplitLayout { return w.layout }

var _ Services = (*Window)(nil)

// MoveAvailability is the core's availability of "Move to device" for a call of the current snapshot.
func (w *Window) MoveAvailability(call domain.CallID) intents.HandoffAvailability {
	w.ensureSnap()
	return w.core.HandoffAvailability(w.snap, call)
}

// BeginHandoff parks a call and rings the chosen devices; done gets the refusal or error to show inline.
func (w *Window) BeginHandoff(call domain.CallID, targets []string, done func(error)) {
	// the party the screens show (vm.PartyMemo applied to the snapshot): never the slot or code a call of the app dialled
	party := ""
	if c, ok := w.snap.State.Calls[call]; ok {
		party = c.RemoteURI
	}
	w.core.BeginHandoff(call, targets, party, done)
}

// CancelHandoff withdraws this device's offer; a refusal (too late: another device is answering) goes to the error band.
func (w *Window) CancelHandoff() {
	w.core.CancelHandoff(func(err error) {
		if err != nil {
			w.localErr = domain.Some(domain.NewPresentableError(w.loc.H(i18n.MoveToDevice), vm.MoveErrorText(w.loc, err)))
		}
	})
}

// MovePeers reports whether the devices of the call's account were fetched, and recently enough to ring them.
func (w *Window) MovePeers(call domain.CallID) (fetched, fresh bool) {
	w.ensureSnap()
	a := w.core.HandoffAvailability(w.snap, call)
	profile, ok := a.Profile.Get()
	if !ok {
		return false, false
	}
	hosted := w.snap.HandoffInputs.Links[profile]
	_, fetched = w.snap.HandoffInputs.Peers[hosted]
	return fetched, fetched && w.snap.HandoffInputs.PeersFresh[hosted]
}

// MoveFetchPeers asks the core for the devices of the call's account.
func (w *Window) MoveFetchPeers(call domain.CallID) { w.core.HandoffFetchPeers(call) }
