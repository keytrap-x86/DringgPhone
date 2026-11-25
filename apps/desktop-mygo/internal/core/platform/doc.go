// Package platform is what the app needs from the operating system, as interfaces only, each with an in-memory fake
// (Go port of `dringg-app-core/src/platform`). The real implementations (Windows Credential Locker / libsecret, toasts /
// org.freedesktop.Notifications, WASAPI / ALSA hardware change sources, ...) live in later packages.
//
// Conventions (optional values, sum types, errors): see the documentation of package domain.
//
// Concurrency: every interface of this package mirrors Rust's `Send + Sync` bound, so implementations must be safe for
// concurrent use; callbacks handed to Start may be called from any goroutine. Each fake documents its own locking
// (all of them guard their state with a mutex or atomics, so they are safe for concurrent use). Like Rust, the
// fake sources call the registered callback WHILE HOLDING their lock, so a callback must not call Start, Stop, Fire,
// Emit or IsStarted of the same fake (it would deadlock; the same hazard exists in Rust).
//
// Secrets: SecretStore deals in passwords as domain.Secret values. InMemorySecretStore redacts everything it holds when formatted.
package platform
