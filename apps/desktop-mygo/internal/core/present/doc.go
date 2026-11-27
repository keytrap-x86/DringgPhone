// Package present holds pure functions from state to display models and strings (Go port of
// `dringg-app-core/src/presentation`, lots "presentation A" and "presentation B"). Views render these and never decide anything themselves.
// Every remote-controlled string passes through [Sanitize] before it can reach a screen or a notification.
//
// Conventions (optional values, sum types): see the documentation of package domain. Rust's process-wide language is
// replaced by an explicit i18n.Localizer: every function that produces text takes one as its first argument. Time and
// the clock are inputs ([TimeContext]); nothing here reads the system clock, the locale or the environment.
//
// Concurrency: every function is pure and safe for concurrent use, except the stateful types [CallWindowPolicy],
// [CallNotifier], [Navigation], [SettingsModel] and [AppPreferences]'s writers, which are not safe for concurrent use
// (one observer or UI goroutine each).
//
// Secrets: the only value here that holds a password is [AccountForm] (form input while editing, as in Rust); it
// prints it redacted under every fmt verb. Nothing else here sees a password.
package present
