// Package secrets is the operating-system credential store of the desktop app. It reads and writes the SAME items as
// the Rust (GPUI) app, so passwords saved by the old app are readable without re-entry.
//
// Layering:
//
//   - Store implements core/platform.SecretStore (account UUID -> Secret) on top of a Backend (url, username -> bytes).
//     Store owns naming (`<app_id>.sip/<uuid>`), UTF-8 validation, the serial request queue, the timeouts and the
//     mapping of backend failures to platform.SecretStoreError. It mirrors secret_store.rs (CredentialSecretStore).
//   - One Backend per operating system, each bound to the exact item layout of the old toolkit (gpui-pre 0.3.12):
//     macOS Keychain internet password (purego, no cgo), Windows Credential Manager generic credential, Linux
//     Secret Service (NOT implemented: see unavailable.go and system_linux.go). MemoryBackend is the in-memory fake.
//   - System(identity) picks the backend of the running OS and refuses a production identity in a development build.
//
// Blocking: every Store method may block for up to the timeout because the Keychain or the Secret Service can show
// a user prompt. NEVER call a Store method on the UI goroutine; use Options.OnUIGoroutine (MainThreadPredicate is a
// ready-made one) to make a call from there fail fast like the Rust bridge does ("called on the UI thread").
//
// Timeouts, late completions, Close and overflow (see Store for the full text):
//
//   - 20 s (Options.Timeout) for an item already used successfully, 120 s (Options.FirstUseTimeout) until this Store
//     has read (found) or written that item: the first access of an item created by another binary makes macOS ask
//     for the login password. A timeout is IsTimeout(err), retryable: the OS request keeps running, a late write still
//     takes effect in order, a late read is discarded and wiped. Options.OnSlowCall tells the UI after 3 s that a
//     system dialog may be waiting; Store.Warm surfaces keychain-level prompts early (it cannot pre-authorise items).
//   - More than MaxQueued (64) waiting calls: the next fails at once with IsBusy (Rust's queue is unbounded).
//   - Close fails every waiting call at once, does not execute queued requests, waits at most CloseWait for the
//     in-flight backend call and never leaks the worker.
//
// Safety guard: the real macOS and Windows bindings refuse to run inside a Go test binary ("real credential store
// disabled under go test") unless DRINGG_REAL_CREDENTIAL_TEST=1 is set. That variable is for the human-run
// compatibility test below ONLY and is never set by any script, Makefile or CI job of this repository.
//
// Manual compatibility test (human, per OS, THROWAWAY identity, never the production or the developer's own app
// identity): write a throwaway test file next to this package (never committed) that builds
// System(platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.dev.credtest"))) with Options{OnSlowCall: ...},
// calls Warm, then SetPassword / Password / SetPassword (overwrite) / DeletePassword / DeletePassword of a random
// account, and run it with `DRINGG_REAL_CREDENTIAL_TEST=1 ./scripts/env.sh go test -count=1 -run YourTest`.
//
//	macOS    EXPECTED (not yet observed on a real Keychain): no prompt for items this very test binary creates; a
//	         login-password dialog if an item of that identity was created by another binary (e.g. the old Rust app
//	         built with the same identity): answer "Always Allow", the call should succeed within 120 s and OnSlowCall
//	         should have fired once. Record what actually appears.
//	         Check in Keychain Access: class "internet password", server "<id>.sip/<uuid>", account "<uuid>".
//	Windows  EXPECTED: no prompt. Check with `cmdkey /list`: target "zed:url=<id>.sip/<uuid>", user "<uuid>", persistence
//	         local machine. A value over 2560 bytes must fail with the size message.
//	Linux    not implemented (every call fails "unavailable").
//
// Delete the throwaway items afterwards.
//
// Secrets: a secret value only exists as []byte inside Backend calls and as domain.Secret outside. No error, log line
// or formatted value of any type in this package contains it.
package secrets
