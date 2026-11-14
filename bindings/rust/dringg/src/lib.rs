//! Safe Rust binding for the DringgPhone core (C ABI v1, `core/include/dringg/dringg.h`).
//!
//! Complete API surface of the header: engine configuration (ports, TLS, STUN, DNS servers,
//! database, null audio, logging), accounts, calls (make, answer, hang up, hold, mute, DTMF,
//! statistics, blind transfer), audio devices, network change, saved accounts, call history
//! and a single [`Event`] stream. It mirrors the Swift binding (`bindings/swift`) and keeps
//! its safety properties. Depends only on `dringg-sys` and std. See `bindings/rust/README.md`
//! for building the core and for the rules app authors must follow.
//!
//! # Lifetime model
//! * All state the C callbacks touch lives in a heap `Callbacks` object shared through an
//!   `Arc`. The C side owns one strong count (its raw pointer is the `user_data` of both
//!   callbacks), released exactly once AFTER `dg_engine_destroy` has returned (no callback can
//!   fire afterwards), or right away when `dg_engine_create` fails.
//! * One engine per process: a second [`Engine`] while one is alive fails with
//!   `ErrorCode::AlreadyExists`.
//! * [`Engine::shutdown`] is the supported way to stop; it blocks until the core's threads are
//!   gone and is idempotent (a concurrent second call waits for the first). It takes the handle
//!   out under a write lock (waiting for in-flight calls) so no new `dg_*` call can start, then
//!   calls `dg_engine_destroy` WITHOUT holding the lock: an event handler that calls the engine
//!   while shutdown waits for the event thread gets `InvalidState` instead of deadlocking. After
//!   it, every call returns `InvalidState` and every channel receiver is disconnected.
//! * `shutdown` from inside the event or log handler (the core's own threads) returns
//!   `InvalidState` and does nothing: destroy joins those threads.
//! * Dropping the last `Engine` clone calls `shutdown` synchronously, so a new engine can be
//!   created right after `drop`; if that last drop happens on a core callback thread (a handler
//!   that owned a clone), the destroy is moved to a fresh thread instead and a new engine may
//!   briefly fail with `AlreadyExists`. This differs from the Swift binding, which always hops
//!   to a new thread; the Rust choice keeps teardown deterministic and is as safe, because the
//!   only thread on which destroy could deadlock is a core callback thread, which is detected
//!   through a thread-local flag set around every C callback.
//! * An event handler that needs the engine should capture a [`WeakEngine`]
//!   ([`Engine::downgrade`]); a strong clone inside the handler keeps the engine alive until an
//!   explicit `shutdown`.
//!
//! # Threads: why `Engine: Send + Sync` is sound
//! * The header declares every `dg_*` function thread-safe and callable from any thread
//!   (including the event callback), except `dg_engine_destroy`, which this crate calls only from
//!   `shutdown`, once, with no other call in flight (write lock) and never from a core thread.
//!   The core serialises everything on its engine thread, so concurrent calls are safe.
//! * The only Rust-side mutable state is (a) the handle slot, an `RwLock`: calls hold the read
//!   lock for the duration of ONE `dg_*` call, shutdown the write lock only to take the handle
//!   out; (b) the handler `Mutex<Option<FnMut + Send>>` and the subscriber `Mutex<Vec<Sender>>`,
//!   which make the handler callable from the event thread though it is only `Send`. Hence the
//!   `unsafe impl Send/Sync` for the raw handle and the C-side `Arc` pointer are the only unsafe
//!   marker impls; a compile-time assertion (`_assert_send_sync`) pins them.
//! * The event handler is `FnMut(Event) + Send`: moved to the core's event thread and called
//!   there serially. The log handler is `Fn + Send + Sync`: the core calls it from arbitrary
//!   threads, concurrently, and it cannot reach the engine (it only gets `level, &str`), so it
//!   cannot call a `dg_*` function, which the header forbids.
//! * Every string of an event is copied into an owned `String` inside the C callback; no pointer
//!   outlives it. Every field read of an event checks the event's own `struct_size` first (an
//!   older core passes a smaller struct, a newer one a larger one), through a single helper.
//! * A panic inside a handler is caught at the FFI boundary and that event dropped; it never
//!   unwinds into C++.
//! * The detail message of an error (`dg_last_error_message`) is thread-local: it is read
//!   immediately after the failing call, on the same thread, before anything else is called.
//!
//! # Events: delivery styles and ordering
//! The core delivers events on ONE dedicated event thread, one at a time, in the order they
//! occurred (never on a SIP/audio thread, never on your UI thread: marshal there). Events for a
//! new account/call id may arrive before the creating call returns. This crate offers, on the
//! same engine and at the same time:
//! * a std channel: [`Engine::with_channel`] / [`Engine::subscribe`] (`recv`, `try_recv`,
//!   `recv_timeout`; unbounded; disconnected after `shutdown`);
//! * a callback: [`Engine::new`] / [`Engine::set_event_handler`] (`FnMut(Event) + Send`, runs on
//!   the core's event thread; it may call any API method except `shutdown` and
//!   `set_event_handler`; keep it short, it delays later events, not SIP processing).
//!
//! Each event goes first to the channel subscribers, then to the callback, so all of them see the
//! same total order. Blocking calls ("returns when the core's engine thread has processed it")
//! never wait for network round-trips or the sound device; those outcomes arrive as events.

// ABI structs are built as `T::default()` (zeroed, `struct_size` set) and then filled field
// by field: the header's tail fields must keep their zero default when the struct grows.
#![allow(clippy::field_reassign_with_default)]

mod audio;
mod engine;
mod error;
mod event;
mod fixed;
mod storage;
mod types;

pub use audio::{AudioDevice, DeviceSelection};
pub use dringg_sys as sys;
pub use engine::{Engine, LogHandler, WeakEngine};
pub use error::{status_string, Error, ErrorCode, Result};
pub use event::{decode_event, Event};
pub use storage::{HistoryEntry, SavedAccount};
pub use types::*;

use error::owned;

/// `dg_version_string()` of the linked core.
pub fn version() -> String {
    // SAFETY: static storage.
    unsafe { owned(sys::dg_version_string()) }
}

/// `dg_abi_version()` of the linked core.
pub fn abi_version() -> u32 {
    // SAFETY: pure function.
    unsafe { sys::dg_abi_version() }
}
