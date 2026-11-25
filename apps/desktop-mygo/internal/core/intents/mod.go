// Package intents is the Go port of `dringg-app-core/src/intents` (Rust, the specification): the user actions
// (intents) that turn into engine calls and state changes, and the models of the views that run them.
//
// # Design (mirrors the Rust module)
//
// The [Store] holds the state.AppState behind a mutex, folds core events into it ([Store.ApplyEvent]) and runs the
// intents (methods of the Store in calls.go, accounts.go and store.go). Intents are plain BLOCKING methods: they call
// the engine on the goroutine that calls them. The GUI calls them from a worker goroutine and re-renders from a
// subscriber. This package starts NO goroutines, owns NO timers and never reads the clock by itself: time is injected
// (platform.Clock) and timed behaviour (network coalescing, collapse of ended calls) is a pure decision the caller
// polls ([NetworkCoordinator.Poll]).
//
// The models ([DialPadModel], [TransferSheetModel], [SupervisedTransferModel], [HistoryModel], [AudioDeviceModel],
// [ContactsPresence], [NetworkCoordinator]) are plain structs without any lock, like Rust's `&mut self` models: the
// caller serialises every call on one value (one worker goroutine or a mutex). The Store IS safe for concurrent use.
//
// # Errors
//
// Rust's `Result<_, PresentableError>` is `error` here. Every non-nil error returned by an intent is an [Error]
// (a domain.PresentableError that implements error); [Presentable] recovers the presentable form. Rust's
// `Option<PresentableError>` (account save/enable/delete) is the same `error`, nil meaning `None`.
//
// # Seams to packages that are not imported
//
// The presentation rules (package present) and the account storage layer (package store) are consumer-owned
// interfaces of THIS package: see seams.go. The wiring layer adapts the real packages to them.
//
// # Secrets
//
// A password is a domain.Secret (an opaque holder that never prints, encodes or logs its text) and only ever passes
// through an argument of Store.AddAccount / Store.SaveAccount to the engine and the secret store. An empty secret is
// treated as absent by SaveAccount (as Rust filters empty passwords). It is never stored in the state or in the meta, never put in an error, never logged.
package intents

import (
	"errors"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
)

// Error is a domain.PresentableError that is also a Go error, so intents can return `error`. It is a comparable value
// type. Never contains a secret (the detail comes from the core or the secret store, which never echo passwords).
type Error struct{ domain.PresentableError }

// Error is "<title>: <detail>".
func (e Error) Error() string { return e.Title + ": " + e.Detail }

// Presentable recovers the presentable form of an error returned by an intent (false for nil or a foreign error).
func Presentable(err error) (domain.PresentableError, bool) {
	var e Error
	if errors.As(err, &e) {
		return e.PresentableError, true
	}
	return domain.PresentableError{}, false
}

func fail(p domain.PresentableError) error { return Error{p} }

// failure is `PresentableError::new(failed_title(action), detail)`.
func failure(loc i18n.Localizer, action i18n.Msg, detail string) error {
	return fail(domain.NewPresentableError(domain.FailedTitle(loc, action), detail))
}

// Rig is a ready-made store over fakes, for this package's tests and for the tests of later packages (Rust
// `intents::testkit::Rig`). The engine's event sink is wired to the store, so events scripted on the fake reach it.
type Rig struct {
	Store   *Store
	Engine  *engine.FakeEngine
	Secrets *platform.InMemorySecretStore
	Prefs   *platform.InMemoryPreferences
	Clock   *platform.ManualClock
}

// RigSeams are the seams a Rig needs (the Rust Rig reaches the real presentation and storage functions directly).
type RigSeams struct {
	Rules   Rules
	Storage AccountStorage
	// Loc is the language of the store (the zero value is English).
	Loc i18n.Localizer
}

// NewUnstartedRig is a store over fakes that is NOT started (engine status Starting). The identity is
// `org.dringg.phone.desktop.test`, the clock starts at 1000 s, the language is English.
func NewUnstartedRig(seams RigSeams) *Rig {
	eng := engine.NewFakeEngine()
	secrets := platform.NewInMemorySecretStore()
	prefs := platform.NewInMemoryPreferences()
	clock := platform.NewManualClock(domain.TimestampFromSecs(1_000))
	store := NewStore(StoreConfig{
		Engine:   eng,
		Clock:    clock,
		Secrets:  secrets,
		Prefs:    prefs,
		Identity: platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.test")),
		Loc:      seams.Loc,
		Rules:    seams.Rules,
		Storage:  seams.Storage,
	})
	eng.SetEventSink(func(e domain.Event) { store.ApplyEvent(e) })
	return &Rig{Store: store, Engine: eng, Secrets: secrets, Prefs: prefs, Clock: clock}
}

// NewRig is a started store: engine running, saved accounts restored.
func NewRig(seams RigSeams) *Rig {
	r := NewUnstartedRig(seams)
	r.Store.Start()
	return r
}

// Send folds an event into the store (as the engine adapter would).
func (r *Rig) Send(e domain.Event) { r.Store.ApplyEvent(e) }
