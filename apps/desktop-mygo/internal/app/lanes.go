package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/realtime"
)

// # The two lanes
//
// Blocking work runs on two strictly FIFO queues, one worker goroutine each:
//
//	CALL lane  everything the user does to a call, which must never wait behind a slow job: answer, decline, hang up (also
//	           the tray's End call, a notification's Answer / Decline, DropUnverified), hold / resume, mute, DTMF, blind and
//	           attended transfer, switch-to, statistics, the supervised transfer steps and its reconcile, place call
//	           (including a history call-back). Every job is a few engine round trips (milliseconds).
//	SLOW lane  everything that can block for seconds or minutes: accounts and secrets (the OS credential store may show a
//	           prompt for 20 to 120 s), history, contacts (CSV import), audio device enumeration and selection, presence,
//	           the realtime apply / select / refresh (a routing plan may wait 28 s), OS status refresh and settings writes,
//	           the preferences, network change handling, the resync read job and the engine start.
//
// Per lane the order of submission is the order of execution. Operations on the same call are all on the call lane, so
// they keep their order. The two lanes run concurrently; what they share is thread safe: intents.Store (every part has its
// own mutex and no engine or secret store call runs under one), the guarded engine (the real engine adapter is documented
// safe for concurrent use; the fake engine has one mutex), the unverified set, the publisher. Every model that is NOT
// safe for concurrent use is owned by exactly one lane, and the type system enforces it: a job gets the Env of its lane.
//
//	Env (slow lane)      Contacts, ContactsRepo, History, Audio, Presence, Network, Prefs, Settings, Realtime, Raw, Identity
//	CallEnv (call lane)  DialPad, Supervised
//
// Both carry Core and Store. The history call-back is split: the model's call-back would place a call from the slow lane,
// so the call lane places it (Core.HistoryCallBack) and only the history re-read runs on the slow lane.
//
// A call is refused (ErrAccountBusy, a localised reason) while an account mutation that could change the chosen account is
// queued or running on the slow lane: a Save, Enable/Disable, Delete of that account, or a realtime routing plan (which
// re-adds engine accounts, so it counts for every account). Shutdown drains the call lane first, then the slow lane, each
// bounded (quit.go).

// ErrAccountBusy is the (errors.Is) reason of a call that is refused because an account mutation is in flight.
var ErrAccountBusy = errors.New("an account change is in progress")

// ErrJobPanicked is the error delivered to done when the work of a queued job panicked.
var ErrJobPanicked = errors.New("the operation failed unexpectedly")

// ErrWaitOnUI is returned by Wait and WaitCall when they are called on the UI goroutine (they would block it).
var ErrWaitOnUI = errors.New("Wait must not be called on the UI goroutine")

// busyError is the presentable refusal; errors.As finds the intents.Error inside, errors.Is the sentinel.
type busyError struct{ err intents.Error }

func (b busyError) Error() string { return b.err.Error() }
func (busyError) Is(t error) bool { return t == ErrAccountBusy }
func (b busyError) Unwrap() error { return b.err }

// The text is the app layer's own (internal/core/i18n has no message for it: gap, reported). en and fr.
func (c *Core) busyError() error {
	text := "An account change is in progress. Try again in a moment."
	if c.lang != nil && strings.HasPrefix(c.lang.Code, "fr") {
		text = "Une modification de compte est en cours. Réessayez dans un instant."
	}
	return busyError{err: intents.Error{PresentableError: domain.NewPresentableError(domain.FailedTitle(c.locz, i18n.ActionPlaceCall), text)}}
}

// CallEnv is what a job of the call lane may touch.
type CallEnv struct {
	Core  *Core
	Store *intents.Store
	// DialPad and Supervised are owned by the call lane.
	DialPad    *intents.DialPadModel
	Supervised *intents.SupervisedTransferModel
	// Handoff is the call handoff (handoff.go), owned by the call lane too.
	Handoff *intents.HandoffModel
}

// accountOps counts the account mutations in flight (submitted, not finished), per account and for "every account".
type accountOps struct {
	mu  sync.Mutex
	per map[domain.UUID]int
	all int
}

// begin marks a mutation of id (nil: every account) and returns the idempotent function that ends it.
func (a *accountOps) begin(id *domain.UUID) func() {
	a.mu.Lock()
	if id == nil {
		a.all++
	} else {
		if a.per == nil {
			a.per = map[domain.UUID]int{}
		}
		a.per[*id]++
	}
	a.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			if id == nil {
				a.all--
				return
			}
			if a.per[*id]--; a.per[*id] <= 0 {
				delete(a.per, *id)
			}
		})
	}
}

func (a *accountOps) busy(id domain.UUID) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.all > 0 || a.per[id] > 0
}

func (a *accountOps) any() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.all > 0 || len(a.per) > 0
}

// ---- the generic way to run something blocking ----

func (c *Core) onUI() bool { return c.deps.IsUIGoroutine != nil && c.deps.IsUIGoroutine() }

// safeWork runs work; a panic is logged and becomes ErrJobPanicked (so done is always called).
func safeWork[T, E any](c *Core, env E, work func(E) (T, error)) (v T, err error) {
	defer func() {
		if r := recover(); r != nil {
			c.log.printf("a queued job panicked: %v", r)
			var zero T
			v, err = zero, fmt.Errorf("%w: %v", ErrJobPanicked, r)
		}
	}()
	return work(env)
}

// runOn submits work to q. cleanup (optional) runs when the job ends, panicked or not, or when it is cancelled.
func runOn[T, E any](c *Core, q *Queue, env E, work func(E) (T, error), done func(T, error), cleanup func()) {
	finish := func(v T, err error) {
		if done != nil {
			c.deliver(func() { done(v, err) })
		}
	}
	q.SubmitOrCancel(func() {
		v, err := safeWork(c, env, work)
		if cleanup != nil {
			cleanup()
		}
		finish(v, err)
	}, func(err error) {
		if cleanup != nil {
			cleanup()
		}
		var zero T
		finish(zero, err)
	})
}

func waitOn[T, E any](c *Core, q *Queue, env E, timeout time.Duration, work func(E) (T, error), cleanup func()) (T, error) {
	var zero T
	if c.onUI() {
		c.assertOffUI("Wait")
		if cleanup != nil {
			cleanup()
		}
		return zero, ErrWaitOnUI
	}
	type result struct {
		v   T
		err error
	}
	ch := make(chan result, 1)
	q.SubmitOrCancel(func() {
		v, err := safeWork(c, env, work)
		if cleanup != nil {
			cleanup()
		}
		ch <- result{v, err}
	}, func(err error) {
		if cleanup != nil {
			cleanup()
		}
		ch <- result{err: err}
	})
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case r := <-ch:
		return r.v, r.err
	case <-t.C:
		return zero, context.DeadlineExceeded
	}
}

// Run runs work on the SLOW lane and delivers its result through UIHooks.Dispatch (the UI goroutine). done may be nil. If the
// queue is closed (the application is shutting down) done receives ErrQueueClosed; a panic of work reaches done as
// ErrJobPanicked. It returns at once and is safe to call from the UI goroutine. work may use every field of the Env and
// the store's blocking methods; it must not touch the UI. Without Dispatch (headless) done runs on the lane's worker.
func Run[T any](c *Core, work func(*Env) (T, error), done func(T, error)) {
	runOn(c, c.slow, c.env, work, done, nil)
}

// RunCall is Run on the CALL lane (work gets the CallEnv). Only for work that is a few engine round trips.
func RunCall[T any](c *Core, work func(*CallEnv) (T, error), done func(T, error)) {
	runOn(c, c.calls, c.cenv, work, done, nil)
}

// Submit runs work on the slow lane and delivers nothing back. Reports false when the queue is closed.
func (c *Core) Submit(work func(*Env)) bool { return c.slow.Submit(func() { work(c.env) }) }

// SubmitCall runs work on the call lane and delivers nothing back. Reports false when the queue is closed.
func (c *Core) SubmitCall(work func(*CallEnv)) bool { return c.calls.Submit(func() { work(c.cenv) }) }

// Wait runs work on the slow lane and WAITS for the result, up to timeout (autopilot, tests). It returns ErrWaitOnUI at
// once on the UI goroutine, and must not be called from a job of the lane it waits on.
func Wait[T any](c *Core, timeout time.Duration, work func(*Env) (T, error)) (T, error) {
	return waitOn(c, c.slow, c.env, timeout, work, nil)
}

// WaitCall is Wait on the call lane.
func WaitCall[T any](c *Core, timeout time.Duration, work func(*CallEnv) (T, error)) (T, error) {
	return waitOn(c, c.calls, c.cenv, timeout, work, nil)
}

// ---- calls (CALL lane) ----

// chosenProfile is the profile Store.PlaceCall would pick: the selected one when dialable, else the first dialable one.
func (c *Core) chosenProfile(selected domain.Option[domain.UUID]) (domain.UUID, bool) {
	dialable := c.store.State().DialableProfiles()
	for _, p := range dialable {
		if selected == domain.Some(p.ID()) {
			return p.ID(), true
		}
	}
	if len(dialable) > 0 {
		return dialable[0].ID(), true
	}
	return domain.UUID{}, false
}

func (c *Core) placeCall(e *CallEnv, destination string, account domain.Option[domain.UUID]) (domain.CallID, error) {
	// No account named (a call from Contacts, or any "call this number" entry outside Dial): the account the Dial view has selected
	// when it is dialable, else the first dialable one (Rust `DialView::call_destination` -> `store.place_call(destination,
	// selected_profile)`; Snapshot.DialEffective is the same rule). History's call-back names its own account and never gets here
	// with None. Resolved before the busy checks, so they look at the account the call will really use.
	if !account.IsSome() {
		_, account = c.dialAccounts(c.store.State())
	}
	// The chosen account is busy; so is the selected one even while it is not dialable (a save removes it from the engine
	// before it re-adds it); and with no dialable account at all an account change in flight is the likely reason.
	if sel, ok := account.Get(); ok && c.acct.busy(sel) {
		return 0, c.busyError()
	}
	id, ok := c.chosenProfile(account)
	if (ok && c.acct.busy(id)) || (!ok && c.acct.any()) {
		return 0, c.busyError()
	}
	return e.Store.PlaceCall(destination, account)
}

// PlaceCall places a call with the dial rules (store.PlaceCall). The error is shown inline. It is refused with
// ErrAccountBusy while an account mutation for the chosen account is in flight on the slow lane.
func (c *Core) PlaceCall(destination string, account domain.Option[domain.UUID], done func(domain.CallID, error)) {
	expected := c.autopilotCallProfile()
	if expected.IsSome() && account.IsNone() {
		// Pin the UI's resolved account at submission, before another
		// registration can change its ordinary fallback while this job waits.
		_, account = c.dialAccounts(c.store.State())
	}
	RunCall(c, func(e *CallEnv) (domain.CallID, error) {
		if profile, constrained := expected.Get(); constrained {
			return c.placeAutopilotCall(e, destination, account, profile)
		}
		return c.placeCall(e, destination, account)
	}, done)
}

// callOp runs a store intent that returns only an error, on the call lane.
func (c *Core) callOp(op func(*intents.Store) error, done func(error)) {
	RunCall(c, func(e *CallEnv) (struct{}, error) { return struct{}{}, op(e.Store) }, func(_ struct{}, err error) {
		if done != nil {
			done(err)
		}
	})
}

// slowOp is callOp on the slow lane.
func (c *Core) slowOp(op func(*intents.Store) error, done func(error), cleanup func()) {
	runOn(c, c.slow, c.env, func(e *Env) (struct{}, error) { return struct{}{}, op(e.Store) }, func(_ struct{}, err error) {
		if done != nil {
			done(err)
		}
	}, cleanup)
}

// Answer answers a ringing call.
func (c *Core) Answer(id domain.CallID, done func(error)) {
	c.callOp(func(s *intents.Store) error { return s.Answer(id) }, done)
}

// HangUp hangs up, or declines a ringing call.
func (c *Core) HangUp(id domain.CallID, done func(error)) {
	c.callOp(func(s *intents.Store) error { return s.HangUp(id) }, done)
}

// DropUnverified is the user's way out of a call whose state may be stale after an event loss (Snapshot.Unverified): it is
// HangUp. The engine's HangUp is tried first, so a call that is still alive really ends; when the engine no longer knows
// the call (NotFound) the call ends locally (the guard's unverified rule). Never a purely local end.
func (c *Core) DropUnverified(id domain.CallID, done func(error)) { c.HangUp(id, done) }

// ToggleHold holds a call that is not held, resumes one that is.
func (c *Core) ToggleHold(id domain.CallID, done func(error)) {
	c.callOp(func(s *intents.Store) error { return s.ToggleHold(id) }, done)
}

// ToggleMute mutes or unmutes a call.
func (c *Core) ToggleMute(id domain.CallID, done func(error)) {
	c.callOp(func(s *intents.Store) error { return s.ToggleMute(id) }, done)
}

// SwitchTo makes a call the focused one (resumes it).
func (c *Core) SwitchTo(id domain.CallID, done func(error)) {
	c.callOp(func(s *intents.Store) error { return s.SwitchTo(id) }, done)
}

// SendDTMF sends keypad tones to the audio-focus call.
func (c *Core) SendDTMF(digits string, done func(error)) {
	c.callOp(func(s *intents.Store) error { return s.SendDTMF(digits) }, done)
}

// SendDTMFTo sends keypad tones to an explicit call.
func (c *Core) SendDTMFTo(call domain.CallID, digits string, done func(error)) {
	c.callOp(func(s *intents.Store) error { return s.SendDTMFTo(call, digits) }, done)
}

// Transfer starts a blind transfer.
func (c *Core) Transfer(call domain.CallID, destination string, done func(error)) {
	c.callOp(func(s *intents.Store) error { return s.Transfer(call, destination) }, done)
}

// TransferAttended completes an attended transfer to the consultation call.
func (c *Core) TransferAttended(call, consultation domain.CallID, done func(error)) {
	c.callOp(func(s *intents.Store) error { return s.TransferAttended(call, consultation) }, done)
}

// Statistics reads the RTP counters of a live call.
func (c *Core) Statistics(call domain.CallID, done func(domain.Option[domain.CallStatistics])) {
	RunCall(c, func(e *CallEnv) (domain.Option[domain.CallStatistics], error) { return e.Store.Statistics(call), nil },
		func(s domain.Option[domain.CallStatistics], _ error) {
			if done != nil {
				done(s)
			}
		})
}

// DismissCall removes an ended call from the list (a live call is kept). CALL lane, so it keeps its order with the call's
// other operations; it does not touch the engine (a state change only). Reports false when the lane is closed.
func (c *Core) DismissCall(id domain.CallID) bool {
	return c.SubmitCall(func(e *CallEnv) { e.Store.DismissCall(id) })
}

// DismissTransferMessage dismisses the failure or unknown-outcome message of the call's transfer. CALL lane; state only.
func (c *Core) DismissTransferMessage(id domain.CallID) bool {
	return c.SubmitCall(func(e *CallEnv) { e.Store.DismissTransferMessage(id) })
}

// DismissError clears the global error banner. CALL lane; state only.
func (c *Core) DismissError() bool {
	return c.SubmitCall(func(e *CallEnv) { e.Store.DismissError() })
}

// ClearMissedCalls acknowledges the missed calls (the badge clears): the Calls or History view was shown. CALL lane; state only.
func (c *Core) ClearMissedCalls() bool {
	return c.SubmitCall(func(e *CallEnv) { e.Store.ClearMissedCalls() })
}

// NetworkChange tells the core the network changed (best effort). SLOW lane (the coordinator model is owned there).
func (c *Core) NetworkChange(done func(error)) {
	c.slowOp(func(s *intents.Store) error { return s.HandleNetworkChange() }, done, nil)
}

// ---- accounts (SLOW lane) ----

// SaveAccount adds or updates an account (database, credential store, engine). An empty password keeps the saved one.
func (c *Core) SaveAccount(settings domain.StoredAccount, password domain.Option[domain.Secret], done func(error)) {
	id := settings.ID
	c.slowOp(func(s *intents.Store) error { return s.SaveAccount(settings, password) }, done, c.acct.begin(&id))
}

// DeleteAccount removes an account (engine, database row and credential item).
func (c *Core) DeleteAccount(profile domain.UUID, done func(error)) {
	c.slowOp(func(s *intents.Store) error {
		err := s.DeleteAccount(profile)
		if err == nil {
			c.parkPrefs().Clear(profile) // the handoff settings of the account go with it
			c.pickupPrefs().ClearAll(profile)
		}
		return err
	}, done, c.acct.begin(&profile))
}

// SetAccountEnabled enables or disables (unregisters) a saved account.
func (c *Core) SetAccountEnabled(enabled bool, profile domain.UUID, done func(error)) {
	c.slowOp(func(s *intents.Store) error { return s.SetAccountEnabled(enabled, profile) }, done, c.acct.begin(&profile))
}

// RetryRegistration is the "Try again" of an account notice: it asks the engine to register the account again, exactly as
// the Rust application's notice does (`set_registered(true, engine id)`): the saved Enabled flag and the database are NOT
// touched (SetAccountEnabled would rewrite them), and an unknown account or one the engine does not have is a silent no-op.
// A failure comes back in done and is also shown in the global error banner (the store does that). A call placed meanwhile is NOT
// refused with ErrAccountBusy (unlike SaveAccount, DeleteAccount and SetAccountEnabled, the retry removes and re-adds no engine
// account; a call on a not yet registered account is the engine's to refuse). SLOW lane (a registration
// may wait on the network stack and it must stay ordered with the account edits).
func (c *Core) RetryRegistration(profile domain.UUID, done func(error)) {
	c.slowOp(func(s *intents.Store) error {
		for _, p := range s.State().Profiles {
			if p.ID() == profile {
				if eid, ok := p.EngineID.Get(); ok {
					return s.SetRegistered(true, eid)
				}
				break
			}
		}
		return nil
	}, done, nil)
}

// ---- history (SLOW lane, except the call-back) ----

// HistoryData is a copy of the history model for the Calls/History view.
type HistoryData struct {
	Entries     []domain.HistoryEntry
	Total       int
	CanLoadMore bool
	Loaded      bool
	Error       domain.Option[domain.PresentableError]
	// Unavailable is set when no database is open: calls are not recorded.
	Unavailable domain.Option[string]
}

func historyData(e *Env) HistoryData {
	return HistoryData{Entries: slices.Clone(e.History.Entries()), Total: e.History.Total(), CanLoadMore: e.History.CanLoadMore(),
		Loaded: e.History.Loaded(), Error: e.History.Error(), Unavailable: intents.HistoryUnavailableReason(e.Store)}
}

func (c *Core) historyOp(op func(*Env), done func(HistoryData)) {
	Run(c, func(e *Env) (HistoryData, error) { op(e); return historyData(e), nil }, func(d HistoryData, _ error) {
		if done != nil {
			done(d)
		}
	})
}

// HistoryReload reads the first page again.
func (c *Core) HistoryReload(done func(HistoryData)) {
	c.historyOp(func(e *Env) { e.History.Reload(e.Store) }, done)
}

// HistoryLoadMore reads the next page.
func (c *Core) HistoryLoadMore(done func(HistoryData)) {
	c.historyOp(func(e *Env) { e.History.LoadMore(e.Store) }, done)
}

// HistoryLoadMoreIfNeeded reads the next page when the row `after` is near the end.
func (c *Core) HistoryLoadMoreIfNeeded(after int64, done func(HistoryData)) {
	c.historyOp(func(e *Env) { e.History.LoadMoreIfNeeded(e.Store, after) }, done)
}

// HistoryDelete deletes one entry.
func (c *Core) HistoryDelete(id int64, done func(HistoryData)) {
	c.historyOp(func(e *Env) { e.History.Delete(e.Store, id) }, done)
}

// HistoryClear deletes every entry.
func (c *Core) HistoryClear(done func(HistoryData)) {
	c.historyOp(func(e *Env) { e.History.Clear(e.Store) }, done)
}

// HistoryCallBack calls the number of an entry back, with the same rules as the History model's CallBack. The call is
// placed on the CALL lane (it must not wait behind a slow job); the history data comes from the slow lane, with the
// call-back's error in Error.
func (c *Core) HistoryCallBack(entry domain.HistoryEntry, done func(domain.Option[domain.CallID], HistoryData)) {
	type placed struct {
		id  domain.Option[domain.CallID]
		err domain.Option[domain.PresentableError]
	}
	RunCall(c, func(e *CallEnv) (placed, error) {
		loc := c.locz
		fail := func(err error) placed {
			p, ok := intents.Presentable(err)
			if !ok {
				p = domain.NewPresentableError(domain.FailedTitle(loc, i18n.ActionCallBack), err.Error())
			}
			return placed{err: domain.Some(p)}
		}
		// a zero model has callingBack false: the same rules as the Dial view's Call button
		var rules intents.HistoryModel
		if reason, ok := rules.CallBackDisabledReason(e.Store, entry).Get(); ok {
			return placed{err: domain.Some(domain.NewPresentableError(domain.FailedTitle(loc, i18n.ActionCallBack), reason))}, nil
		}
		s := e.Store.State()
		profile, err := intents.AccountForCallBack(loc, e.Store.Rules(), entry.AccountUUID, s.Profiles, s.DialableProfiles())
		if err != nil {
			return fail(err), nil
		}
		if c.acct.busy(profile.ID()) {
			return fail(c.busyError()), nil
		}
		account, ok := profile.EngineID.Get()
		if !ok {
			return placed{}, nil
		}
		id, perr := e.Store.PlaceCallOn(account, e.Store.Rules().Destination(entry.RemoteURI))
		if perr != nil {
			return fail(perr), nil
		}
		return placed{id: domain.Some(id)}, nil
	}, func(p placed, _ error) {
		if done == nil {
			return
		}
		Run(c, func(e *Env) (HistoryData, error) { return historyData(e), nil }, func(d HistoryData, _ error) {
			if p.err.IsSome() {
				d.Error = p.err
			}
			done(p.id, d)
		})
	})
}

// ---- audio (SLOW lane) ----

// AudioData is a copy of the audio-device model for the Audio pane.
type AudioData struct {
	InputChoices  []present.AudioChoice
	OutputChoices []present.AudioChoice
	Preference    present.AudioPreference
	Notices       []string
	Error         domain.Option[domain.PresentableError]
	Devices       []domain.AudioDevice
}

func audioData(e *Env) AudioData {
	return AudioData{InputChoices: e.Audio.InputChoices(), OutputChoices: e.Audio.OutputChoices(), Preference: e.Audio.Preference(),
		Notices: slices.Clone(e.Audio.Notices()), Error: e.Audio.Error(), Devices: slices.Clone(e.Audio.Devices())}
}

func (c *Core) audioOp(op func(*Env), done func(AudioData)) {
	Run(c, func(e *Env) (AudioData, error) { op(e); return audioData(e), nil }, func(d AudioData, _ error) {
		if done != nil {
			done(d)
		}
	})
}

// AudioRead reads the model as it is.
func (c *Core) AudioRead(done func(AudioData)) { c.audioOp(func(*Env) {}, done) }

// AudioSelectInput selects the microphone (None: the system default) and saves the preference.
func (c *Core) AudioSelectInput(key domain.Option[present.AudioDeviceKey], done func(AudioData)) {
	c.audioOp(func(e *Env) { e.Audio.SelectInput(e.Store, key) }, done)
}

// AudioSelectOutput selects the speaker (None: the system default) and saves the preference.
func (c *Core) AudioSelectOutput(key domain.Option[present.AudioDeviceKey], done func(AudioData)) {
	c.audioOp(func(e *Env) { e.Audio.SelectOutput(e.Store, key) }, done)
}

// AudioReload re-reads the devices (refreshCore: ask the core to enumerate again).
func (c *Core) AudioReload(refreshCore bool, done func(AudioData)) {
	c.audioOp(func(e *Env) { c.reloadingAudio(e, func() { e.Audio.Reload(e.Store, refreshCore) }) }, done)
}

// ---- contacts (SLOW lane) ----

// ContactsData is a copy of the address book.
type ContactsData struct {
	Contacts []contacts.Contact
	Loaded   bool
}

func contactsData(e *Env) ContactsData {
	return ContactsData{Contacts: e.Contacts.Contacts(), Loaded: e.Contacts.Loaded()}
}

func (c *Core) contactsOp(op func(*Env) error, done func(ContactsData, error)) {
	Run(c, func(e *Env) (ContactsData, error) { err := op(e); return contactsData(e), err }, func(d ContactsData, err error) {
		if done != nil {
			done(d, err)
		}
	})
}

// ContactsLoad reads the address book from its file.
func (c *Core) ContactsLoad(done func(ContactsData, error)) {
	c.contactsOp(func(e *Env) error { return e.Contacts.Load() }, done)
}

// ContactsSearch returns the contacts matching query (all of them for an empty query).
func (c *Core) ContactsSearch(query string, done func([]contacts.Contact)) {
	Run(c, func(e *Env) ([]contacts.Contact, error) { return e.Contacts.Search(query), nil }, func(l []contacts.Contact, _ error) {
		if done != nil {
			done(l)
		}
	})
}

// ContactCreate adds a contact.
func (c *Core) ContactCreate(d contacts.ContactDraft, done func(ContactsData, error)) {
	c.contactsOp(func(e *Env) error { _, err := e.Contacts.Create(d); return err }, done)
}

// ContactUpdate replaces the fields of a contact.
func (c *Core) ContactUpdate(id contacts.Uuid, d contacts.ContactDraft, done func(ContactsData, error)) {
	c.contactsOp(func(e *Env) error { _, err := e.Contacts.Update(id, d); return err }, done)
}

// ContactDelete removes a contact.
func (c *Core) ContactDelete(id contacts.Uuid, done func(ContactsData, error)) {
	c.contactsOp(func(e *Env) error { return e.Contacts.Delete(id) }, done)
}

// ContactsImport imports a CSV file chosen by the user (validated entirely before anything changes).
func (c *Core) ContactsImport(path string, done func(contacts.ImportSummary, ContactsData, error)) {
	type res struct {
		sum contacts.ImportSummary
		d   ContactsData
	}
	Run(c, func(e *Env) (res, error) {
		text, err := contacts.ReadCSV(path)
		if err != nil {
			return res{d: contactsData(e)}, err
		}
		sum, err := e.Contacts.ImportCSV(text)
		return res{sum, contactsData(e)}, err
	}, func(r res, err error) {
		if done != nil {
			done(r.sum, r.d, err)
		}
	})
}

// ContactsExport writes the address book as CSV to a file chosen by the user; the app's own data file is refused.
func (c *Core) ContactsExport(path string, done func(error)) {
	Run(c, func(e *Env) (struct{}, error) {
		text, err := e.Contacts.ExportCSV()
		if err != nil {
			return struct{}{}, err
		}
		var protected *string
		if r, ok := e.ContactsRepo.(interface{ Path() (string, error) }); ok {
			if p, err := r.Path(); err == nil {
				protected = &p
			}
		}
		return struct{}{}, contacts.WriteCSV(path, text, protected)
	}, func(_ struct{}, err error) {
		if done != nil {
			done(err)
		}
	})
}

// PresenceReconcile makes the presence watches match the first contacts of the list (only while active).
func (c *Core) PresenceReconcile(list []contacts.Contact, selected domain.Option[domain.UUID], active bool, done func(intents.PresenceSnapshot)) {
	Run(c, func(e *Env) (intents.PresenceSnapshot, error) {
		e.Presence.Reconcile(e.Store, list, selected, active)
		return e.Presence.Snapshot(), nil
	}, func(s intents.PresenceSnapshot, _ error) {
		if done != nil {
			done(s)
		}
	})
}

// PresenceSnapshot reads the presence of the watched contacts.
func (c *Core) PresenceSnapshot(done func(intents.PresenceSnapshot)) {
	Run(c, func(e *Env) (intents.PresenceSnapshot, error) { return e.Presence.Snapshot(), nil }, func(s intents.PresenceSnapshot, _ error) {
		if done != nil {
			done(s)
		}
	})
}

// PresenceClear drops every presence watch (the Contacts view was left).
func (c *Core) PresenceClear() {
	c.Submit(func(e *Env) { e.Presence.Clear(e.Store) })
}

// ---- supervised transfer (CALL lane) ----

// SupervisedBegin starts a consultation call for a supervised transfer of `source` to `destination`.
func (c *Core) SupervisedBegin(source domain.CallID, destination string, done func(domain.Option[intents.Consultation], error)) {
	c.supervised(func(e *CallEnv) error { return e.Supervised.Begin(e.Store, source, destination) }, done)
}

// SupervisedComplete completes the transfer.
func (c *Core) SupervisedComplete(source domain.CallID, done func(domain.Option[intents.Consultation], error)) {
	c.supervised(func(e *CallEnv) error { return e.Supervised.Complete(e.Store, source) }, done)
}

// SupervisedCancel ends the consultation and resumes the source call.
func (c *Core) SupervisedCancel(source domain.CallID, done func(domain.Option[intents.Consultation], error)) {
	c.supervised(func(e *CallEnv) error { return e.Supervised.Cancel(e.Store, source) }, done)
}

func (c *Core) supervised(op func(*CallEnv) error, done func(domain.Option[intents.Consultation], error)) {
	type res struct {
		s domain.Option[intents.Consultation]
	}
	RunCall(c, func(e *CallEnv) (res, error) {
		err := op(e)
		c.refreshConsult(e)
		return res{e.Supervised.Snapshot(e.Store.State())}, err
	}, func(r res, err error) {
		if done != nil {
			done(r.s, err)
		}
	})
}

// ---- realtime (SLOW lane) ----

// RealtimeSelect chooses where the calls of a local account ring ("this device" or "automatic"). The result arrives in
// later views; the immediate one has the selection pending.
func (c *Core) RealtimeSelect(local domain.UUID, mode realtime.SelectionMode, done func(realtime.View, error)) {
	if c.realtime == nil {
		if done != nil {
			c.deliver(func() { done(realtime.View{}, errors.New("real time is not available in this run")) })
		}
		return
	}
	Run(c, func(e *Env) (realtime.View, error) { return e.Realtime.Select(local, mode) }, done)
}

// RealtimeRefresh asks the realtime worker to re-post the account list.
func (c *Core) RealtimeRefresh() {
	if c.realtime != nil {
		c.Submit(func(e *Env) { e.Realtime.Refresh() })
	}
}

// ---- preferences (SLOW lane: never file I/O on the UI goroutine) ----

// SetKeepRunningInTray saves the keep-running preference. The value the close hook reads is updated at once (the user's
// next window close follows the switch); the file is written on the slow lane, done is called afterwards.
func (c *Core) SetKeepRunningInTray(on bool, done func()) {
	c.keepRunning.Store(on)
	c.signalUI() // Snapshot.KeepRunning
	Run(c, func(e *Env) (struct{}, error) { e.Prefs.SetKeepRunningInTray(on); return struct{}{}, nil },
		func(struct{}, error) {
			if done != nil {
				done()
			}
		})
}

// SetVoiceVisualizer saves the voice visualizer preference. The value the screens read (Snapshot.VoiceViz) changes at once, so a
// live call follows the choice without a restart; the file is written on the slow lane, done is called afterwards.
func (c *Core) SetVoiceVisualizer(v present.VoiceVisualizer, done func()) {
	if c.voiceViz.Swap(int32(v)) != int32(v) {
		c.signalUI() // Snapshot.VoiceViz
	}
	Run(c, func(e *Env) (struct{}, error) { e.Prefs.SetVoiceVisualizer(v); return struct{}{}, nil },
		func(struct{}, error) {
			if done != nil {
				done()
			}
		})
}

// SetKeyTones saves the key tones preference (a short tone for each key while a number is dialled). It applies at once
// (Snapshot.KeyTones, PlayKeyTone); the file is written on the slow lane, done is called afterwards.
func (c *Core) SetKeyTones(on bool, done func()) {
	if c.keyTones.Swap(on) != on {
		c.signalUI() // Snapshot.KeyTones
	}
	Run(c, func(e *Env) (struct{}, error) { e.Prefs.SetKeyTones(on); return struct{}{}, nil },
		func(struct{}, error) {
			if done != nil {
				done()
			}
		})
}

// SetCompactMode saves the compact spacing preference. It applies at once (Snapshot.CompactMode);
// the file is written on the slow lane, done is called afterwards.
func (c *Core) SetCompactMode(on bool, done func()) {
	if c.compactMode.Swap(on) != on {
		c.signalUI() // Snapshot.CompactMode
	}
	Run(c, func(e *Env) (struct{}, error) { e.Prefs.SetCompactMode(on); return struct{}{}, nil },
		func(struct{}, error) {
			if done != nil {
				done()
			}
		})
}

// PlayKeyTone plays the tone of a dial key (0-9, "*", "#") on the system default output, when the preference is on and
// the app has a player (none with null audio, without the OS integrations or before they are built). It is feedback for
// the user only and sends nothing to a call. Cheap and never blocks: safe on the UI goroutine.
func (c *Core) PlayKeyTone(key rune) {
	if !c.keyTones.Load() || c.quitting.Load() {
		return
	}
	if p := c.keyTonePlayer.Load(); p != nil {
		(*p).Play(key)
	}
}

// VoiceLevel is the linear 0..1 level of what the remote party of a call sends now (the voice visualizer's poller). It BLOCKS on
// the engine thread: call it from a goroutine of the poller, never from the UI goroutine, and not through a lane (it must not
// queue in front of a hang up). ok is false when the engine cannot say; nothing is shown and nothing ends the call.
func (c *Core) VoiceLevel(call domain.CallID) (level float32, ok bool) {
	c.assertOffUI("voice level")
	return c.store.AudioLevel(call)
}

// SetAppearance saves the appearance preference.
func (c *Core) SetAppearance(m present.AppearanceMode, done func()) {
	Run(c, func(e *Env) (struct{}, error) { e.Prefs.SetAppearance(m); return struct{}{}, nil }, func(struct{}, error) {
		if done != nil {
			done()
		}
	})
}

// SetSettingsPane saves the last selected settings pane.
func (c *Core) SetSettingsPane(p present.SettingsPane, done func()) {
	if c.settingsPane.Swap(int32(p)) != int32(p) {
		c.signalUI() // Snapshot.SettingsPane
	}
	Run(c, func(e *Env) (struct{}, error) { e.Prefs.SetSettingsPane(p); return struct{}{}, nil }, func(struct{}, error) {
		if done != nil {
			done()
		}
	})
}

// applyRoutes is realtime.Apply: it runs the routing plan on the SLOW lane (which serialises account edits) and waits up
// to 28 s for the result, as Rust does. It is called from the realtime worker goroutine, never from a lane. While it is
// queued or running no call can be placed on any account (ErrAccountBusy): the plan re-adds engine accounts.
func (c *Core) applyRoutes(plan realtime.Plan) error {
	reserve := realtime.ReserveInPreferences(c.prefs, c.identity)
	_, err := waitOn(c, c.slow, c.env, 28*time.Second, func(e *Env) (struct{}, error) {
		return struct{}{}, realtime.ApplyPlan(e.Store, c.secrets, c.gateway, reserve, plan)
	}, c.acct.begin(nil))
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrQueueClosed) {
			return errors.New("Native routing unavailable")
		}
		return err
	}
	return nil
}
