package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/realtime"
)

// ---- the generic way to run something blocking ----

// Run runs work on the serial command queue and delivers its result through UIHooks.Dispatch (the UI goroutine). done
// may be nil. If the queue is closed (the application is shutting down) done receives ErrQueueClosed. It returns at once;
// it is safe to call from the UI goroutine and never blocks. work may use every field of the Env and the store's
// blocking methods; it must not touch the UI.
func Run[T any](c *Core, work func(*Env) (T, error), done func(T, error)) {
	finish := func(v T, err error) {
		if done != nil {
			c.deliver(func() { done(v, err) })
		}
	}
	c.queue.SubmitOrCancel(func() {
		v, err := work(c.env)
		finish(v, err)
	}, func(err error) {
		var zero T
		finish(zero, err)
	})
}

// Submit runs work on the queue and delivers nothing back (the result reaches the screens through the state, e.g. hold or
// hang up). Reports false when the queue is closed.
func (c *Core) Submit(work func(*Env)) bool { return c.queue.Submit(func() { work(c.env) }) }

// Wait runs work on the queue and WAITS for the result, up to timeout (autopilot, tests, a quit confirmation). It must
// not be called from the UI goroutine nor from a job of the queue.
func Wait[T any](c *Core, timeout time.Duration, work func(*Env) (T, error)) (T, error) {
	c.assertOffUI("Wait")
	type result struct {
		v   T
		err error
	}
	ch := make(chan result, 1)
	c.queue.SubmitOrCancel(func() {
		v, err := work(c.env)
		ch <- result{v, err}
	}, func(err error) { ch <- result{err: err} })
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case r := <-ch:
		return r.v, r.err
	case <-t.C:
		var zero T
		return zero, context.DeadlineExceeded
	}
}

// ---- calls ----

// PlaceCall places a call with the dial rules (store.PlaceCall). The error is shown inline.
func (c *Core) PlaceCall(destination string, account domain.Option[domain.UUID], done func(domain.CallID, error)) {
	Run(c, func(e *Env) (domain.CallID, error) { return e.Store.PlaceCall(destination, account) }, done)
}

// callOp runs a store intent that returns only an error.
func (c *Core) callOp(op func(*intents.Store) error, done func(error)) {
	Run(c, func(e *Env) (struct{}, error) { return struct{}{}, op(e.Store) }, func(_ struct{}, err error) {
		if done != nil {
			done(err)
		}
	})
}

// Answer answers a ringing call.
func (c *Core) Answer(id domain.CallID, done func(error)) {
	c.callOp(func(s *intents.Store) error { return s.Answer(id) }, done)
}

// HangUp hangs up, or declines a ringing call.
func (c *Core) HangUp(id domain.CallID, done func(error)) {
	c.callOp(func(s *intents.Store) error { return s.HangUp(id) }, done)
}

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
	Run(c, func(e *Env) (domain.Option[domain.CallStatistics], error) { return e.Store.Statistics(call), nil },
		func(s domain.Option[domain.CallStatistics], _ error) {
			if done != nil {
				done(s)
			}
		})
}

// NetworkChange tells the core the network changed (best effort).
func (c *Core) NetworkChange(done func(error)) {
	c.callOp(func(s *intents.Store) error { return s.HandleNetworkChange() }, done)
}

// ---- accounts ----

// SaveAccount adds or updates an account (database, credential store, engine). An empty password keeps the saved one.
func (c *Core) SaveAccount(settings domain.StoredAccount, password domain.Option[domain.Secret], done func(error)) {
	c.callOp(func(s *intents.Store) error { return s.SaveAccount(settings, password) }, done)
}

// DeleteAccount removes an account (engine, database row and credential item).
func (c *Core) DeleteAccount(profile domain.UUID, done func(error)) {
	c.callOp(func(s *intents.Store) error { return s.DeleteAccount(profile) }, done)
}

// SetAccountEnabled enables or disables (unregisters) a saved account.
func (c *Core) SetAccountEnabled(enabled bool, profile domain.UUID, done func(error)) {
	c.callOp(func(s *intents.Store) error { return s.SetAccountEnabled(enabled, profile) }, done)
}

// ---- history ----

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

// HistoryCallBack calls the number of an entry back.
func (c *Core) HistoryCallBack(entry domain.HistoryEntry, done func(domain.Option[domain.CallID], HistoryData)) {
	Run(c, func(e *Env) (domain.Option[domain.CallID], error) { return e.History.CallBack(e.Store, entry), nil },
		func(id domain.Option[domain.CallID], _ error) {
			if done != nil {
				Run(c, func(e *Env) (HistoryData, error) { return historyData(e), nil }, func(d HistoryData, _ error) { done(id, d) })
			}
		})
}

// ---- audio ----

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
	c.audioOp(func(e *Env) { e.Audio.Reload(e.Store, refreshCore) }, done)
}

// ---- contacts ----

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
	c.callOp(func(*intents.Store) error {
		text, err := c.env.Contacts.ExportCSV()
		if err != nil {
			return err
		}
		var protected *string
		if r, ok := c.env.ContactsRepo.(interface{ Path() (string, error) }); ok {
			if p, err := r.Path(); err == nil {
				protected = &p
			}
		}
		return contacts.WriteCSV(path, text, protected)
	}, done)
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

// ---- supervised transfer ----

// SupervisedBegin starts a consultation call for a supervised transfer of `source` to `destination`.
func (c *Core) SupervisedBegin(source domain.CallID, destination string, done func(domain.Option[intents.Consultation], error)) {
	c.supervised(func(e *Env) error { return e.Supervised.Begin(e.Store, source, destination) }, done)
}

// SupervisedComplete completes the transfer.
func (c *Core) SupervisedComplete(source domain.CallID, done func(domain.Option[intents.Consultation], error)) {
	c.supervised(func(e *Env) error { return e.Supervised.Complete(e.Store, source) }, done)
}

// SupervisedCancel ends the consultation and resumes the source call.
func (c *Core) SupervisedCancel(source domain.CallID, done func(domain.Option[intents.Consultation], error)) {
	c.supervised(func(e *Env) error { return e.Supervised.Cancel(e.Store, source) }, done)
}

func (c *Core) supervised(op func(*Env) error, done func(domain.Option[intents.Consultation], error)) {
	type res struct {
		s domain.Option[intents.Consultation]
	}
	Run(c, func(e *Env) (res, error) { err := op(e); return res{e.Supervised.Snapshot(e.Store.State())}, err }, func(r res, err error) {
		if done != nil {
			done(r.s, err)
		}
	})
}

// ---- realtime ----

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

// applyRoutes is realtime.Apply: it runs the routing plan on THIS queue (the same one that serialises account edits and
// call intents) and waits up to 28 s for the result, as Rust does.
func (c *Core) applyRoutes(plan realtime.Plan) error {
	reserve := realtime.ReserveInPreferences(c.prefs, c.identity)
	_, err := Wait(c, 28*time.Second, func(e *Env) (struct{}, error) {
		return struct{}{}, realtime.ApplyPlan(e.Store, c.secrets, c.gateway, reserve, plan)
	})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrQueueClosed) {
			return errors.New("Native routing unavailable")
		}
		return err
	}
	return nil
}
