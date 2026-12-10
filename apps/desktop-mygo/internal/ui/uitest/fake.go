// Package uitest is the test double of the application core for the screens: a scriptable Fake that satisfies shell.Core on a
// REAL intents.Store (the real reducer, the real presentations and texts) over the core's recording FakeEngine, with the two
// lanes and the UI goroutine as explicit queues the test drains.
//
// Nothing a view does reaches the engine until the test runs the lanes: an intent is recorded when the UI asks for it
// (Fake.Asked) and executed by RunLanes (and then visible in Fake.Engine.Calls()). That is how a test proves that no blocking
// call happens on the UI goroutine: the engine's log does not move while the UI is pumped. A result comes back through the UI
// queue (PumpUI), as the core delivers it through UIHooks.Dispatch.
package uitest

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/wiring"
	"dringgphone/desktop/internal/realtime"
)

// What the fake does NOT reproduce of *app.Core (so a green test here is not a proof about the real core): the lanes are explicit
// queues the test drains, not goroutines (no real concurrency, no ordering between the CALL lane and the SLOW lane, no timeouts or
// bounded queues, no "a job that never returns"); every intent succeeds unless the engine fake refuses (the real core also refuses
// while an account change is in flight, after a quit began, or with a full queue); the quit rules are the plain ones (the real core
// confirms on a second request and drops the pending quit when the last call ends); RetryRegistration, SetAccountEnabled and
// RealtimeSelect only record the request; Snapshot.Ticking is computed but nothing ticks by itself (Advance does it); there is no
// publisher goroutine (Publish is synchronous and wakes subscribers inline, the real one wakes them after the store's lock is
// released, coalesced); the OS integrations, the tray, the single-instance server and the shutdown do not exist.
//
// UI-goroutine guard: OnUI runs a piece of UI work (a frame, a click, a key, typing) and fails the test when it reached the engine,
// changed the store's state or meta (a mutator called through Store() directly instead of through a lane), or ran a lane job. The
// harness wraps every input with it.
//
// Fake is the scriptable application core. The zero value is not usable: build it with NewFake.
type Fake struct {
	t   testing.TB
	Rig *intents.Rig
	loc i18n.Localizer

	mu     sync.Mutex
	rev    uint64
	next   int
	subs   map[int]func()
	callQ  []func()
	slowQ  []func()
	uiQ    []func()
	sup    *intents.SupervisedTransferModel
	book   *contacts.ContactsModel
	hist   *intents.HistoryModel
	asked  []string
	window *Window

	// Realtime and Unverified are published with the snapshot.
	Realtime   realtime.View
	Unverified map[domain.CallID]bool
	// Busy makes PlaceCall fail with the account-busy refusal.
	Busy bool
	// HandoffErr is what the handoff intents answer (handoff.go); handoff and handoffIn are published (SetHandoff); park are the
	// per-account parking settings.
	HandoffErr error
	handoff    intents.HandoffSnapshot
	handoffIn  intents.HandoffInputs
	park       map[domain.UUID]domain.ParkSettings
	// pickup are the per-account call pickup codes (pickup.go).
	pickup map[domain.UUID]string
	// pickupAlone are the accounts whose code is dialled alone.
	pickupAlone map[domain.UUID]bool

	quitPending bool
	// signals are the small published signals of the core (slow call, audio reloads, presence, navigation, Dial account, quit asker).
	signals signals
	// uiDepth > 0 while UI work runs (OnUI); lane jobs fail the test then.
	uiDepth int
	// Quit counts what the quit confirmation led to.
	Quit struct{ Asked, Confirmed, Cancelled, Started int }
}

// NewFake builds the fake over a started store in the given language ("en" or "fr").
func NewFake(t testing.TB, lang string) *Fake {
	t.Helper()
	loc := i18n.NewLocalizer(i18n.LanguageFor(lang))
	f := &Fake{t: t, loc: loc, subs: map[int]func(){}, Unverified: map[domain.CallID]bool{}, sup: &intents.SupervisedTransferModel{}}
	f.Rig = wiring.NewRigIn(loc)
	f.book = contacts.NewContactsModel(&contacts.MemoryContactsRepository{}, &platform.SequentialIDs{})
	f.hist = intents.NewHistoryModel()
	f.window = &Window{f: f}
	f.signals.keepRunning = true
	f.signals.keyTones = true
	_ = f.book.Load()
	return f
}

// OnUI runs f as work of the UI goroutine and fails the test when f blocks the way the core forbids: it called the engine, changed
// the store (state or meta) or ran a lane job. Nested calls are one phase.
func (f *Fake) OnUI(what string, fn func()) {
	f.t.Helper()
	f.mu.Lock()
	outer := f.uiDepth == 0
	f.uiDepth++
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.uiDepth--
		f.mu.Unlock()
	}()
	if !outer {
		fn()
		return
	}
	engine := len(f.EngineCalls())
	state, meta := f.Rig.Store.State(), f.Rig.Store.Meta()
	fn()
	if after := f.EngineCalls(); len(after) != engine {
		f.t.Fatalf("%s reached the engine on the UI goroutine: %v", what, after[engine:])
	}
	if !state.Equal(f.Rig.Store.State()) || !reflect.DeepEqual(meta, f.Rig.Store.Meta()) {
		f.t.Fatalf("%s changed the store on the UI goroutine (a mutator reached through Store() instead of a lane)", what)
	}
}

// inUI reports whether UI work is running.
func (f *Fake) inUI() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.uiDepth > 0
}

// EngineCalls is the log of what reached the engine, in order.
func (f *Fake) EngineCalls() []string { return f.Rig.Engine.Calls() }

// Asked is the log of the intents the UI submitted, in order ("answer 10", "place sip:602@x"): recorded at submission, before
// the lane runs them.
func (f *Fake) Asked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked)
}

func (f *Fake) ask(format string, a ...any) {
	f.mu.Lock()
	f.asked = append(f.asked, fmt.Sprintf(format, a...))
	f.mu.Unlock()
}

// Window is the toolkit window the shell binds to: its Update goes to the UI queue.
func (f *Fake) Window() *Window { return f.window }

// SetContacts replaces the address book.
func (f *Fake) SetContacts(list ...contacts.ContactDraft) {
	f.t.Helper()
	for _, d := range list {
		if _, err := f.book.Create(d); err != nil {
			f.t.Fatal(err)
		}
	}
}

// ---- the queues ----

// RunLanes runs every queued job of the CALL lane, then of the SLOW lane, until both are empty. Their results are queued for
// the UI goroutine (PumpUI).
func (f *Fake) RunLanes() {
	for {
		f.mu.Lock()
		var job func()
		switch {
		case len(f.callQ) > 0:
			job, f.callQ = f.callQ[0], f.callQ[1:]
		case len(f.slowQ) > 0:
			job, f.slowQ = f.slowQ[0], f.slowQ[1:]
		}
		f.mu.Unlock()
		if job == nil {
			return
		}
		if f.inUI() {
			f.t.Fatal("a lane job ran on the UI goroutine")
		}
		before := f.Rig.Store.State()
		job()
		if !before.Equal(f.Rig.Store.State()) {
			f.Publish() // the store changed: the core publishes a new snapshot and wakes the screens
		}
	}
}

// PumpUI runs the closures posted to the UI goroutine (Window.Update, done callbacks), including those they post.
func (f *Fake) PumpUI() int {
	n := 0
	for {
		f.mu.Lock()
		var fn func()
		if len(f.uiQ) > 0 {
			fn, f.uiQ = f.uiQ[0], f.uiQ[1:]
		}
		f.mu.Unlock()
		if fn == nil {
			return n
		}
		n++
		fn()
	}
}

// Settle runs the lanes and the UI queue until nothing is left.
func (f *Fake) Settle() {
	for i := 0; i < 50; i++ {
		f.RunLanes()
		if f.PumpUI() == 0 {
			f.mu.Lock()
			idle := len(f.callQ) == 0 && len(f.slowQ) == 0 && len(f.uiQ) == 0
			f.mu.Unlock()
			if idle {
				return
			}
		}
	}
	f.t.Fatal("uitest: the queues never went quiet")
}

// Pending is the number of jobs waiting on the lanes.
func (f *Fake) Pending() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.callQ) + len(f.slowQ)
}

func (f *Fake) post(fn func()) {
	f.mu.Lock()
	f.uiQ = append(f.uiQ, fn)
	f.mu.Unlock()
}

// ---- events ----

// Send folds core events into the real store (the real reducer), publishes a new snapshot and wakes the subscribers.
func (f *Fake) Send(events ...domain.Event) {
	for _, e := range events {
		f.Rig.Send(e)
	}
	f.Publish()
}

// Publish makes a new snapshot revision and wakes the subscribers.
func (f *Fake) Publish() {
	f.mu.Lock()
	f.rev++
	subs := make([]func(), 0, len(f.subs))
	for _, s := range f.subs {
		subs = append(subs, s)
	}
	f.mu.Unlock()
	for _, s := range subs {
		s()
	}
}

// Advance moves the clock of the store (and so the durations) by secs seconds and publishes, as the core's one-second tick does.
func (f *Fake) Advance(secs int64) {
	f.Rig.Clock.AdvanceSecs(secs)
	f.Publish()
}

// Now is the store's clock.
func (f *Fake) Now() domain.Timestamp { return f.Rig.Clock.Now() }

// ---- shell.Core ----

// Snapshot is one publication built from the real store.
func (f *Fake) Snapshot() app.Snapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.Rig.Store.State()
	s := app.Snapshot{Revision: f.rev, State: st, Meta: f.Rig.Store.Meta(), Realtime: f.Realtime, Unverified: maps(f.Unverified),
		Ticking: present.NeedsDurationTicker(st), Now: f.Rig.Clock.Now(), Consultation: f.sup.Snapshot(st),
		Handoff: f.handoff, HandoffInputs: f.handoffIn, PickupCodes: maps2(f.pickup), PickupAlone: maps3(f.pickupAlone)}
	f.signals.fill(&s, st)
	if f.quitPending {
		s.QuitPending, s.QuitLive = true, present.LiveCallCount(st)
	}
	return s
}

func maps(m map[domain.CallID]bool) map[domain.CallID]bool {
	out := make(map[domain.CallID]bool, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// Subscribe registers a wake-up.
func (f *Fake) Subscribe(wake func()) (off func()) {
	f.mu.Lock()
	id := f.next
	f.next++
	f.subs[id] = wake
	f.mu.Unlock()
	return func() {
		f.mu.Lock()
		delete(f.subs, id)
		f.mu.Unlock()
	}
}

// Localizer is the language of the run.
func (f *Fake) Localizer() i18n.Localizer { return f.loc }

// Store is the real store (for reads and for building the transfer sheet model).
func (f *Fake) Store() *intents.Store { return f.Rig.Store }

func (f *Fake) callEnv() *app.CallEnv {
	return &app.CallEnv{Store: f.Rig.Store, Supervised: f.sup, DialPad: intents.NewDialPadModel(f.Rig.Store)}
}

func (f *Fake) slowEnv() *app.Env {
	return &app.Env{Store: f.Rig.Store, Contacts: f.book, History: f.hist}
}

func (f *Fake) onCall(job func()) {
	f.mu.Lock()
	f.callQ = append(f.callQ, job)
	f.mu.Unlock()
}

func (f *Fake) onSlow(job func()) {
	f.mu.Lock()
	f.slowQ = append(f.slowQ, job)
	f.mu.Unlock()
}

// callOp runs op on the CALL lane and delivers its error.
func (f *Fake) callOp(done func(error), op func(*intents.Store) error) {
	f.onCall(func() {
		err := op(f.Rig.Store)
		if done != nil {
			f.post(func() { done(err) })
		}
	})
}

// busyError is the refusal of a call while an account change is in flight, as the core presents it.
type busyError struct{ err intents.Error }

func (b busyError) Error() string { return b.err.Error() }
func (busyError) Is(t error) bool { return t == app.ErrAccountBusy }
func (b busyError) Unwrap() error { return b.err }

// PlaceCall places a call on the CALL lane.
func (f *Fake) PlaceCall(destination string, account domain.Option[domain.UUID], done func(domain.CallID, error)) {
	f.ask("place %s", destination)
	f.onCall(func() {
		var id domain.CallID
		var err error
		if f.Busy {
			err = busyError{intents.Error{PresentableError: domain.NewPresentableError(domain.FailedTitle(f.loc, i18n.ActionPlaceCall), "An account change is in progress. Try again in a moment.")}}
		} else {
			if !account.IsSome() {
				// the core's rule (app.Core.placeCall): no account named = the Dial view's selection when dialable, else the first one
				account = f.Snapshot().DialEffective
			}
			id, err = f.Rig.Store.PlaceCall(destination, account)
		}
		f.post(func() { done(id, err) })
	})
}

// Answer answers a call.
func (f *Fake) Answer(id domain.CallID, done func(error)) {
	f.ask("answer %d", id)
	f.callOp(done, func(s *intents.Store) error { return s.Answer(id) })
}

// HangUp hangs up or declines a call.
func (f *Fake) HangUp(id domain.CallID, done func(error)) {
	f.ask("hangup %d", id)
	f.callOp(done, func(s *intents.Store) error { return s.HangUp(id) })
}

// DropUnverified is HangUp for a call whose state may be stale.
func (f *Fake) DropUnverified(id domain.CallID, done func(error)) {
	f.ask("drop %d", id)
	f.callOp(done, func(s *intents.Store) error { return s.HangUp(id) })
}

// ToggleHold holds or resumes.
func (f *Fake) ToggleHold(id domain.CallID, done func(error)) {
	f.ask("hold %d", id)
	f.callOp(done, func(s *intents.Store) error { return s.ToggleHold(id) })
}

// ToggleMute mutes or unmutes.
func (f *Fake) ToggleMute(id domain.CallID, done func(error)) {
	f.ask("mute %d", id)
	f.callOp(done, func(s *intents.Store) error { return s.ToggleMute(id) })
}

// ToggleRecording starts or stops local WAV recording on the CALL lane.
func (f *Fake) ToggleRecording(id domain.CallID, done func(error)) {
	f.ask("record %d", id)
	f.callOp(done, func(s *intents.Store) error {
		c, ok := s.State().Calls[id]
		if ok && c.IsRecording() {
			return s.StopRecording(id)
		}
		path := fmt.Sprintf("/tmp/dringg-test-rec-%d.wav", id)
		return s.StartRecording(id, path)
	})
}

// SwitchTo resumes a call.
func (f *Fake) SwitchTo(id domain.CallID, done func(error)) {
	f.ask("switch %d", id)
	f.callOp(done, func(s *intents.Store) error { return s.SwitchTo(id) })
}

// SendDTMFTo sends tones.
func (f *Fake) SendDTMFTo(call domain.CallID, digits string, done func(error)) {
	f.ask("dtmf %d %s", call, digits)
	f.callOp(done, func(s *intents.Store) error { return s.SendDTMFTo(call, digits) })
}

// PlayKeyTone records the key tone asked for, when the preference (Snapshot.KeyTones) is on, as the core does.
func (f *Fake) PlayKeyTone(key rune) {
	f.signals.mu.Lock()
	defer f.signals.mu.Unlock()
	if f.signals.keyTones {
		f.signals.keyTonesPlayed += string(key)
	}
}

// KeyTonesPlayed are the key tones played so far, in order.
func (f *Fake) KeyTonesPlayed() string {
	f.signals.mu.Lock()
	defer f.signals.mu.Unlock()
	return f.signals.keyTonesPlayed
}

// Transfer starts a blind transfer.
func (f *Fake) Transfer(call domain.CallID, destination string, done func(error)) {
	f.ask("transfer %d %s", call, destination)
	f.callOp(done, func(s *intents.Store) error { return s.Transfer(call, destination) })
}

func (f *Fake) supervised(op func() error, done func(domain.Option[intents.Consultation], error)) {
	f.onCall(func() {
		err := op()
		c := f.sup.Snapshot(f.Rig.Store.State())
		f.Publish() // the core publishes Snapshot.Consultation after every supervised step
		if done != nil {
			f.post(func() { done(c, err) })
		}
	})
}

// SupervisedBegin starts a consultation call.
func (f *Fake) SupervisedBegin(source domain.CallID, destination string, done func(domain.Option[intents.Consultation], error)) {
	f.ask("consult-begin %d %s", source, destination)
	f.supervised(func() error { return f.sup.Begin(f.Rig.Store, source, destination) }, done)
}

// SupervisedComplete completes the transfer.
func (f *Fake) SupervisedComplete(source domain.CallID, done func(domain.Option[intents.Consultation], error)) {
	f.ask("consult-complete %d", source)
	f.supervised(func() error { return f.sup.Complete(f.Rig.Store, source) }, done)
}

// SupervisedCancel returns to the original call.
func (f *Fake) SupervisedCancel(source domain.CallID, done func(domain.Option[intents.Consultation], error)) {
	f.ask("consult-cancel %d", source)
	f.supervised(func() error { return f.sup.Cancel(f.Rig.Store, source) }, done)
}

// SubmitCall runs work on the CALL lane.
func (f *Fake) SubmitCall(work func(*app.CallEnv)) bool {
	f.onCall(func() { work(f.callEnv()) })
	return true
}

// Submit runs work on the SLOW lane.
func (f *Fake) Submit(work func(*app.Env)) bool {
	f.onSlow(func() { work(f.slowEnv()) })
	return true
}

// DismissCall removes an ended call from the list.
func (f *Fake) DismissCall(id domain.CallID) bool {
	f.ask("dismiss %d", id)
	return f.SubmitCall(func(e *app.CallEnv) { e.Store.DismissCall(id) })
}

// DismissTransferMessage dismisses the transfer message of a call.
func (f *Fake) DismissTransferMessage(id domain.CallID) bool {
	f.ask("dismiss-transfer %d", id)
	return f.SubmitCall(func(e *app.CallEnv) { e.Store.DismissTransferMessage(id) })
}

// DismissError clears the error banner.
func (f *Fake) DismissError() bool {
	f.ask("dismiss-error")
	return f.SubmitCall(func(e *app.CallEnv) { e.Store.DismissError() })
}

// ClearMissedCalls acknowledges the missed calls.
func (f *Fake) ClearMissedCalls() bool {
	return f.SubmitCall(func(e *app.CallEnv) { e.Store.ClearMissedCalls() })
}

// RetryRegistration is the "Try again" of an account notice.
func (f *Fake) RetryRegistration(profile domain.UUID, done func(error)) {
	f.ask("retry-registration")
	f.onSlow(func() {
		if done != nil {
			f.post(func() { done(nil) })
		}
	})
}

// SetAccountEnabled is the registration retry.
func (f *Fake) SetAccountEnabled(enabled bool, profile domain.UUID, done func(error)) {
	f.ask("enable %t", enabled)
	f.onSlow(func() {
		if done != nil {
			f.post(func() { done(nil) })
		}
	})
}

// RealtimeSelect chooses where the calls ring.
func (f *Fake) RealtimeSelect(local domain.UUID, mode realtime.SelectionMode, done func(realtime.View, error)) {
	f.ask("realtime %s", mode)
	f.onSlow(func() { f.post(func() { done(f.Realtime, nil) }) })
}

// ContactsSearch searches the address book on the SLOW lane.
func (f *Fake) ContactsSearch(query string, done func([]contacts.Contact)) {
	f.onSlow(func() {
		l := f.book.Search(query)
		f.post(func() { done(l) })
	})
}

// HistoryReload reads the first page of the history on the SLOW lane.
func (f *Fake) HistoryReload(done func(app.HistoryData)) {
	f.onSlow(func() {
		f.hist.Reload(f.Rig.Store)
		d := app.HistoryData{Entries: slices.Clone(f.hist.Entries()), Total: f.hist.Total(), Loaded: f.hist.Loaded()}
		f.post(func() { done(d) })
	})
}

// QuitConfirming is the quit of the menu and the shortcut: asks while a call is live.
func (f *Fake) QuitConfirming() {
	f.Quit.Asked++
	if present.LiveCallCount(f.Rig.Store.State()) == 0 {
		f.Quit.Confirmed++
		return
	}
	f.quitPending = true
	f.Publish()
}

// ConfirmPendingQuit answers "quit".
func (f *Fake) ConfirmPendingQuit() {
	f.quitPending = false
	f.Quit.Confirmed++
	f.Publish()
}

// CancelQuit answers "stay".
func (f *Fake) CancelQuit() {
	if f.quitPending {
		f.quitPending = false
		f.Quit.Cancelled++
		f.Publish()
	}
}

// ErrBusy is true for the refusal of a call while an account change is in flight.
func ErrBusy(err error) bool { return errors.Is(err, app.ErrAccountBusy) }

// Window is the fake toolkit window (app.UIWindow).
type Window struct {
	f       *Fake
	Shown   int
	Focused bool
	closed  []func()
}

// Show counts a Show call.
func (w *Window) Show() { w.Shown++ }

// IsFocused reports the focus.
func (w *Window) IsFocused() bool { return w.Focused }

// OnFocus registers nothing.
func (w *Window) OnFocus(func()) func() { return func() {} }

// OnBlur registers nothing.
func (w *Window) OnBlur(func()) func() { return func() {} }

// OnClosed remembers the callback.
func (w *Window) OnClosed(fn func()) func() { w.closed = append(w.closed, fn); return func() {} }

// Update posts fn to the UI queue.
func (w *Window) Update(fn func()) { w.f.post(fn) }

var _ app.UIWindow = (*Window)(nil)
