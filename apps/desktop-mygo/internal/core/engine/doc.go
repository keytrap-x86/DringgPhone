// Package engine is what the app needs from the phone engine, as an interface (Go port of
// `dringg-app-core/src/engine`). The binding adapter (a separate package, implemented by a later lot) implements
// [EngineClient] over the C++ core binding; tests use [FakeEngine]. This package does not import the binding.
//
// Events are PUSHED: the adapter forwards every core event to the store (on any goroutine). All methods block briefly on
// the core thread, so a GUI calls intents off its UI goroutine.
//
// Conventions (optional values, sum types, errors): see the documentation of package domain. An operation that
// fails returns a domain.EngineError value as `error`.
//
// Rust trait default methods (set_availability, remove_account_if_idle, decline_incoming) have no Go equivalent; an
// implementation that does not override them embeds [DefaultOptionalOps]. ([NoEngine] overrides SetAvailability only.)
//
// Concurrency: EngineClient implementations must be safe for concurrent use (Rust `Send + Sync`).
// Localisation: Rust reads the process language; here [NoEngine] carries an i18n.Localizer (zero value: English).
//
// Secrets: passwords are domain.Secret values and only ever arguments of AddAccount; [FakeEngine] records them (so tests can assert they travel
// to the engine only) and [GatewayRoute] holds a route password; both redact themselves when formatted.
package engine
