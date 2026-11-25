// Package secrets is the operating-system credential store of the desktop app. It reads and writes the SAME items as
// the Rust (GPUI) app, so passwords saved by the old app are readable without re-entry.
//
// Layering:
//
//   - Store implements core/platform.SecretStore (account UUID -> Secret) on top of a Backend (url, username -> bytes).
//     Store owns naming (`<app_id>.sip/<uuid>`), UTF-8 validation, the serial request queue, the 20 s timeout and the
//     mapping of backend failures to platform.SecretStoreError. It mirrors secret_store.rs (CredentialSecretStore).
//   - One Backend per operating system, each bound to the exact item layout of the old toolkit (gpui-pre 0.3.12):
//     macOS Keychain internet password (purego, no cgo), Windows Credential Manager generic credential, Linux
//     Secret Service (NOT implemented: see unavailable.go and system_linux.go). MemoryBackend is the in-memory fake.
//   - System(identity) picks the backend of the running OS and refuses a production identity in a development build.
//
// Blocking: every Store method may block for up to the timeout (20 s) because the Keychain or the Secret Service can
// show a user prompt. NEVER call a Store method on the UI goroutine; use Options.OnUIGoroutine to make a call from
// there fail fast like the Rust bridge does ("called on the UI thread").
//
// Secrets: a secret value only exists as []byte inside Backend calls and as domain.Secret outside. No error, log line
// or formatted value of any type in this package contains it.
package secrets
