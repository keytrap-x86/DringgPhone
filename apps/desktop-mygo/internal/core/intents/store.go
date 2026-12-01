package intents

import (
	"errors"
	"slices"
	"sync"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/store"
)

// Subscriber is called after every change with the previous and the new state (notifications, tray, badge,
// rendering). It runs on the goroutine that caused the change, serialised, with no state lock held: it may read the
// store but must NOT call a mutating method of the store synchronously (hand off to a queue instead; the change
// notification lock is held, so it would deadlock, as in Rust). The two states are shared with the other subscribers:
// read only.
type Subscriber func(old, new *state.AppState)

// EventSubscriber enqueues transient events for a model. It must not block or call back into the Store. Returning
// false removes a closed consumer.
type EventSubscriber func(e domain.Event) bool

// IncomingAdmission decides whether a NEW incoming call of the profile with this uuid may ring (false: the call is
// declined on this branch only).
type IncomingAdmission func(profile domain.UUID) bool

// StoreConfig is everything the store needs from outside. Every field except Loc is required (NewStore panics on a
// missing one: that is a wiring bug, not a runtime condition).
type StoreConfig struct {
	Engine   engine.EngineClient
	Clock    platform.Clock
	Secrets  platform.SecretStore
	Prefs    platform.Preferences
	Identity platform.AppIdentity
	// Loc translates every message the store produces (Rust reads a process-wide language). The zero value is English.
	Loc i18n.Localizer
	// Rules and Storage are the seams of seams.go; they must use the same Localizer.
	Rules   Rules
	Storage AccountStorage
}

// Meta is the session facts that are not part of the AppState (the views read them through accessors).
type Meta struct {
	Persistence        domain.PersistenceStatus
	AccountStorageMode store.AccountStorageMode
	StorageIssues      []store.AccountStorageIssue
	TLS                domain.TlsStatus
}

// TLSUnavailableReason is why TLS cannot be selected, absent when it can.
func (m Meta) TLSUnavailableReason(loc i18n.Localizer) domain.Option[string] {
	switch {
	case m.TLS.IsUnavailable():
		return domain.Some(m.TLS.Reason())
	case m.TLS.IsUnknown():
		return domain.Some(loc.T(i18n.TlsEngineNotStarted))
	}
	return domain.None[string]()
}

// Store is the single source of truth for the UI. It owns the engine client, folds core events into the AppState and
// exposes the user intents. No SIP logic. Passwords live only in the SecretStore and are passed through to the engine;
// they are never retained in the state.
//
// Concurrency: safe for concurrent use. Each part has its own mutex, like the Rust store; the notification mutex is
// held while subscribers run (so subscribers see the changes in order) and the event-subscriber mutex while event
// subscribers run. Engine calls are made with no store lock held (the engine may deliver events from inside a call).
type Store struct {
	cfg StoreConfig

	eventSubsMu sync.Mutex
	eventSubs   []EventSubscriber

	stateMu sync.Mutex
	st      *state.AppState

	metaMu sync.Mutex
	meta   Meta

	subsMu sync.Mutex
	subs   []Subscriber

	// notify serialises change notifications so subscribers see changes in order.
	notify sync.Mutex

	answeringMu sync.Mutex
	answering   map[domain.CallID]struct{}

	admissionMu sync.Mutex
	admission   IncomingAdmission

	suppressedMu sync.Mutex
	suppressed   map[domain.CallID]struct{}
}

// NewStore builds a store: engine status Starting, persistence Unknown, storage mode SessionOnly, TLS Unknown.
func NewStore(cfg StoreConfig) *Store {
	if cfg.Engine == nil || cfg.Clock == nil || cfg.Secrets == nil || cfg.Prefs == nil || cfg.Rules == nil || cfg.Storage == nil {
		panic("intents.NewStore: StoreConfig is missing a required field")
	}
	return &Store{
		cfg: cfg,
		st:  state.NewAppState(),
		meta: Meta{
			Persistence:        domain.PersistenceUnknown(),
			AccountStorageMode: store.StorageSessionOnly,
			TLS:                domain.TLSUnknown(),
		},
		answering:  map[domain.CallID]struct{}{},
		suppressed: map[domain.CallID]struct{}{},
	}
}

// ---- observation ----

// State is a copy of the current state. Never blocks on the engine.
func (s *Store) State() *state.AppState {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.st.Clone()
}

// Meta is a copy of the session facts.
func (s *Store) Meta() Meta {
	s.metaMu.Lock()
	defer s.metaMu.Unlock()
	m := s.meta
	m.StorageIssues = slices.Clone(m.StorageIssues)
	return m
}

// Subscribe adds a change subscriber (never removed, as in Rust).
func (s *Store) Subscribe(f Subscriber) {
	s.subsMu.Lock()
	s.subs = append(s.subs, f)
	s.subsMu.Unlock()
}

// SubscribeEvents adds a transient-event subscriber; it is removed when it returns false.
func (s *Store) SubscribeEvents(f EventSubscriber) {
	s.eventSubsMu.Lock()
	s.eventSubs = append(s.eventSubs, f)
	s.eventSubsMu.Unlock()
}

// SetIncomingAdmission installs (replaces) the admission policy for new incoming calls.
func (s *Store) SetIncomingAdmission(f IncomingAdmission) {
	s.admissionMu.Lock()
	s.admission = f
	s.admissionMu.Unlock()
}

// Clock is the injected clock.
func (s *Store) Clock() platform.Clock { return s.cfg.Clock }

// Identity is the app identity.
func (s *Store) Identity() platform.AppIdentity { return s.cfg.Identity }

// Localizer is the language of every message the store produces.
func (s *Store) Localizer() i18n.Localizer { return s.cfg.Loc }

// Rules are the presentation rules the store was configured with.
func (s *Store) Rules() Rules { return s.cfg.Rules }

// subscribePresence is `Store::subscribe_presence` (pub(crate)): a direct engine call, no Running check.
func (s *Store) subscribePresence(account domain.AccountID, destination string) (domain.PresenceID, error) {
	return s.cfg.Engine.SubscribePresence(account, destination)
}

func (s *Store) unsubscribePresence(id domain.PresenceID) error {
	return s.cfg.Engine.UnsubscribePresence(id)
}

// update applies f to the state and notifies subscribers when it changed something. Subscribers run with the
// notification mutex held and the state mutex released (Rust holds `notify` the same way; deferred unlocks play the
// part of Rust's mutex-poison tolerance).
func (s *Store) update(f func(*state.AppState)) {
	s.notify.Lock()
	defer s.notify.Unlock()
	var old, cur *state.AppState
	func() {
		s.stateMu.Lock()
		defer s.stateMu.Unlock()
		old = s.st.Clone()
		f(s.st)
		g := s.st
		if old.Engine != g.Engine || old.Network != g.Network || !slices.Equal(old.Profiles, g.Profiles) ||
			!slices.Equal(old.DialableProfiles(), g.DialableProfiles()) || old.NativeAccountIdentitiesChanged(g) {
			g.PresenceRevision = old.PresenceRevision + 1 // wraps like Rust's wrapping_add
		}
		cur = g.Clone()
	}()
	if !old.Equal(cur) {
		s.subsMu.Lock()
		subs := slices.Clone(s.subs)
		s.subsMu.Unlock()
		for _, sub := range subs {
			sub(old, cur)
		}
	}
}

func isKnownCallState(c domain.CallState) bool { return c >= domain.CallIdle && c <= domain.CallEnded }

// ApplyEvent folds one core event into the state. Call it from the adapter's event goroutine, in order. It may call
// the engine (declining a suppressed incoming call): the engine call blocks briefly.
func (s *Store) ApplyEvent(event domain.Event) {
	if cs, ok := event.(domain.CallStateEvent); ok && cs.Direction == domain.DirectionIncoming {
		alive := false
		if c, found := s.State().Calls[cs.Call]; found {
			alive = c.State != domain.CallIdle && c.State != domain.CallEnded && isKnownCallState(c.State)
		}
		var profile domain.Option[domain.UUID]
		for _, p := range s.State().Profiles {
			if p.EngineID == domain.Some(cs.Account) {
				profile = domain.Some(p.ID())
				break
			}
		}
		s.admissionMu.Lock()
		admission := s.admission
		s.admissionMu.Unlock()
		if id, ok := profile.Get(); !alive && (cs.State == domain.CallIncoming || cs.State == domain.CallRinging) && ok && admission != nil && !admission(id) {
			s.suppressedMu.Lock()
			s.suppressed[cs.Call] = struct{}{}
			s.suppressedMu.Unlock()
			_ = s.cfg.Engine.DeclineIncoming(cs.Call)
		}
	}
	var call domain.Option[domain.CallID]
	switch e := event.(type) {
	case domain.CallStateEvent:
		call = domain.Some(e.Call)
	case domain.CallMediaEvent:
		call = domain.Some(e.Call)
	case domain.DtmfEvent:
		call = domain.Some(e.Call)
	case domain.CallTransferEvent:
		call = domain.Some(e.Call)
	}
	if id, ok := call.Get(); ok {
		s.suppressedMu.Lock()
		_, isSuppressed := s.suppressed[id]
		if isSuppressed {
			if cs, ended := event.(domain.CallStateEvent); ended && cs.State == domain.CallEnded {
				delete(s.suppressed, cs.Call)
			}
		}
		s.suppressedMu.Unlock()
		if isSuppressed {
			return
		}
	}
	now := s.cfg.Clock.Now()
	s.update(func(st *state.AppState) { *st = *state.Reduce(st, event, now) })
	s.eventSubsMu.Lock()
	defer s.eventSubsMu.Unlock()
	s.eventSubs = slices.DeleteFunc(s.eventSubs, func(f EventSubscriber) bool { return !f(event) })
}

// ---- lifecycle ----

// Start marks the engine running (from Starting or Failed), reads its capabilities and restores the saved accounts.
// Idempotent. Blocks on the engine and the secret store: never call it on the UI goroutine.
func (s *Store) Start() {
	first := false
	s.update(func(st *state.AppState) {
		if st.Engine.Kind == state.EngineStarting || st.Engine.Kind == state.EngineFailed {
			st.Engine = state.EngineRunningStatus()
			first = true
		}
	})
	if !first {
		return
	}
	// Deliberate deviation from Rust (which holds the meta lock across both engine calls): read both first and take the
	// lock only to assign, so no engine call ever runs under metaMu (no lock-order hazard with an engine that calls
	// back). The result is the same.
	tls := s.cfg.Engine.TLSStatus()
	persistence := s.cfg.Engine.PersistenceStatus()
	func() {
		s.metaMu.Lock()
		defer s.metaMu.Unlock()
		s.meta.TLS = tls
		s.meta.Persistence = persistence
	}()
	s.restoreAccounts()
}

// FailStart records that the engine could not be created (the error is shown by the views).
func (s *Store) FailStart(err domain.PresentableError) {
	s.update(func(st *state.AppState) { st.Engine = state.EngineFailedStatus(err) })
}

// Shutdown stops the engine (blocks about a second: never on the UI goroutine). The engine is shut down only if it
// was running; a second call does nothing.
func (s *Store) Shutdown() {
	wasRunning := false
	s.update(func(st *state.AppState) {
		wasRunning = st.Engine == state.EngineRunningStatus()
		st.Engine = state.EngineStoppedStatus()
	})
	if wasRunning {
		s.cfg.Engine.Shutdown()
	}
}

// ---- plumbing for intents ----

func asEngineError(err error) domain.EngineError {
	var ee domain.EngineError
	if errors.As(err, &ee) {
		return ee
	}
	// Go-only fallback (Rust's error type is closed): no raw text; the generic localised message shows.
	return domain.NewEngineError(domain.ErrOther, "")
}

// performResult runs an engine call and returns its error in presentable form (no global error). No store lock is
// held during the call.
func (s *Store) performResult(action i18n.Msg, f func(engine.EngineClient) error) error {
	s.stateMu.Lock()
	running := s.st.Engine == state.EngineRunningStatus()
	s.stateMu.Unlock()
	if !running {
		return fail(domain.EngineNotRunning(s.cfg.Loc, action))
	}
	if err := f(s.cfg.Engine); err != nil {
		return fail(domain.PresentableErrorFromEngine(s.cfg.Loc, asEngineError(err), action))
	}
	return nil
}

// perform is performResult that also surfaces failures as AppState.LastError (the global banner).
func (s *Store) perform(action i18n.Msg, f func(engine.EngineClient) error) error {
	err := s.performResult(action, f)
	if err != nil {
		p, _ := Presentable(err)
		s.update(func(st *state.AppState) { st.LastError = domain.Some(p) })
	}
	return err
}

// DismissError clears the global error banner.
func (s *Store) DismissError() {
	s.update(func(st *state.AppState) { st.LastError = domain.None[domain.PresentableError]() })
}

// SetNetwork records the network status (from the path source); views and the tray react to it.
func (s *Store) SetNetwork(status platform.NetworkStatus) {
	s.update(func(st *state.AppState) {
		if st.Network != status {
			st.SetNetwork(status)
		}
	})
}

// ClearMissedCalls: the Calls view was shown: missed calls are acknowledged (badge clears).
func (s *Store) ClearMissedCalls() { s.update(func(st *state.AppState) { st.ClearMissedCalls() }) }

// DismissCall removes an ended call from the list (a live call is kept).
func (s *Store) DismissCall(id domain.CallID) {
	s.update(func(st *state.AppState) { st.DismissCall(id) })
}

// DismissTransferMessage dismisses the failure / outcome-unknown message of the call's transfer.
func (s *Store) DismissTransferMessage(id domain.CallID) {
	s.update(func(st *state.AppState) { st.DismissTransferMessage(id) })
}

// AccountTitle is the name of the account a call belongs to, for the call card.
func (s *Store) AccountTitle(call domain.CallInfo) domain.Option[string] {
	return AccountTitleIn(s.State(), call)
}

// HandleNetworkChange tells the core the network changed (or the machine woke up). Best effort: a failure is
// returned, not shown; the core keeps its own retry policy. Blocks on the engine.
func (s *Store) HandleNetworkChange() error {
	return s.performResult(i18n.ActionHandleNetworkChange, func(e engine.EngineClient) error { return e.HandleNetworkChange() })
}

// Statistics are the RTP counters of a live call, absent when unavailable. Blocks on the engine.
func (s *Store) Statistics(call domain.CallID) domain.Option[domain.CallStatistics] {
	var stats domain.CallStatistics
	err := s.performResult(i18n.ActionReadStatistics, func(e engine.EngineClient) (err error) {
		stats, err = e.Statistics(call)
		return err
	})
	if err != nil {
		return domain.None[domain.CallStatistics]()
	}
	return domain.Some(stats)
}

// AudioLevel is the linear 0..1 level of what the remote party of a call sends now, for the voice visualizer. ok is false when
// the engine is not running, does not offer the read, or does not know the call; a failure is never shown (no banner, no
// presentable error: it is polled about 25 times a second) and never ends the call. Blocks on the engine (its thread):
// the caller is a poller goroutine, never the UI goroutine.
func (s *Store) AudioLevel(call domain.CallID) (remote float32, ok bool) {
	s.stateMu.Lock()
	running := s.st.Engine == state.EngineRunningStatus()
	s.stateMu.Unlock()
	if !running {
		return 0, false
	}
	remote, _, err := engine.ReadAudioLevel(s.cfg.Engine, call)
	if err != nil {
		return 0, false
	}
	return min(max(remote, 0), 1), true
}

// AccountTitleIn is the name of the account a call belongs to (the saved profile's title, else the engine account's).
func AccountTitleIn(st *state.AppState, call domain.CallInfo) domain.Option[string] {
	aid, ok := call.Account.Get()
	if !ok {
		return domain.None[string]()
	}
	for _, p := range st.Profiles {
		if p.EngineID == domain.Some(aid) {
			return domain.Some(p.Settings.Title())
		}
	}
	if a, ok := st.Accounts[aid]; ok {
		if c, ok := a.Config.Get(); ok {
			return domain.Some(c.Title())
		}
	}
	return domain.None[string]()
}
