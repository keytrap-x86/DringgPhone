// Package domain holds the plain domain types shared by every layer of the desktop core. It is the Go port of
// `dringg-app-core/src/domain` (Rust, the specification). No logic beyond conversions and tiny helpers.
//
// # Conventions used by every package of the core port
//
// Optional values. Rust `Option<T>` is [Option]: a comparable value type with an explicit present flag, so "absent"
// and "present but zero" (None vs Some("")) stay different and an Option can be copied without aliasing.
//
// Raw enums. The core's integer enums ([Transport], [SrtpMode], [RegistrationState], [CallState], [CallDirection],
// [MediaState], [TransferState], [AudioState]) are int32 types whose named constants are the known raw values. Rust's
// `Unknown(n)` is any other value: it is kept unchanged, FromRaw/Raw are identity conversions, and String prints
// "Unknown(n)". The zero value is the enum's raw 0, never a "not set" marker; code that needs "not set" uses Option.
//
// Sum types with data. Two idioms are used, consistently:
//   - Open families with several payload shapes ([Event]) are an interface with an unexported marker method (sealed to
//     this package) and one concrete, comparable struct per variant (RegistrationEvent, CallStateEvent, ...). Variants
//     are always passed by value; switch on the dynamic type.
//   - Small closed enums that carry at most one payload ([PersistenceStatus], [TlsStatus], [AudioDeviceSelection])
//     are a struct with a Kind field plus the payload fields; the payload is only meaningful for the kinds that have
//     one and is the zero value otherwise. Constructors (PersistenceEnabled, DeviceSelection, ...) build them and
//     the structs stay comparable with ==.
//
// Errors. Rust `EngineResult<T>` is `(T, error)`. A failed engine operation is the value type [EngineError] returned
// as an `error` (extract it with errors.As). It is comparable, so tests can use ==.
//
// Ids. [AccountID], [CallID], [PresenceID] are int32 newtypes, [UUID] is a 16-byte array (Rust u128), [Timestamp] is
// milliseconds since the Unix epoch.
//
// Concurrency. Every type of this package is a plain value without hidden shared state, safe to copy and to read
// from several goroutines as long as nobody mutates a shared copy.
//
// Secrets. Account configurations carry no password by design; a password travels as a [Secret], an opaque holder
// that prints, encodes and logs as a placeholder, optionally wrapped in an Option (see SomeSecret, NoSecret,
// SecretOptionEqual). Only [Secret.Reveal] reads the text.
package domain
