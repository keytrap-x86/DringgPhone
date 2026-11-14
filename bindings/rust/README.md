# Rust binding (SPIKE-001)

Status: **spike**, written for the desktop UI evaluation in
[ADR 0011](../../docs/architecture/decisions/0011-desktop-ui-native-shell-evaluation.md). Not a product
binding yet: it wraps the engine, accounts and calls only.

| Crate | What |
|---|---|
| `dringg-sys` | Raw FFI for the subset of `core/include/dringg/dringg.h` the binding uses. Hand-written (no bindgen, no libclang). `build.rs` compiles a tiny C program against the real header and the crate's test compares every mirrored struct's `sizeof`/`offsetof` with the Rust layout. C enums are `i32` aliases, so unknown values from a newer core are representable. No dependencies. |
| `dringg` | Safe wrapper: `Engine::new(config, on_event, on_log)` / `Engine::with_channel`, `shutdown`, `add_account`, `remove_account`, `set_registered`, `make_call`, `answer`, `hang_up`, `set_hold`, `set_mute`, `send_dtmf`, `transfer`, `call_stats`, `handle_network_change`. Depends only on `dringg-sys` and std. |

Not wrapped yet: saved accounts, history, audio devices, TLS options (TLS is created disabled).

## Rules the wrapper enforces (see the crate docs in `dringg/src/lib.rs`)

- Every event string is copied into an owned `String` inside the C callback; no pointer outlives it.
- Every event field is read only when the event's own `struct_size` covers it (an older core's smaller
  struct: the appended `transfer_state` reads as `TransferState::None`). Tested with truncated structs.
- `user_data` is a heap box freed exactly once, after `dg_engine_destroy` returned (or at once if create failed).
- `shutdown()` is idempotent; it takes the handle out under a write lock, then destroys **without** the lock,
  so a handler that calls the engine during shutdown gets `InvalidState` instead of deadlocking.
- `shutdown()` from inside a core callback returns `InvalidState` and does nothing (destroy joins that
  thread); dropping the last `Engine` inside a callback defers destroy to a new thread; dropping it anywhere
  else destroys synchronously, so a new engine can be created right after.
- The log handler gets `(LogLevel, &str)` only and cannot reach the engine, so it cannot call `dg_*`.
- Panics in handlers are caught at the FFI boundary.
- `Engine: Send + Sync` (the ABI is thread-safe; the handle slot is an `RwLock`), event handler
  `FnMut(Event) + Send` (one core thread, serial), log handler `Fn + Send + Sync` (any core thread, concurrently).
- Passwords: copied to a C string for the duration of `add_account`, zeroed afterwards; `AccountConfig`'s
  `Debug` redacts them. Storing them is the app's job (OS secret store), never the binding's.

## Build and test

The core is linked statically from ONE archive, `libDringgCore.a` (dringg_core + PJSIP), found in
`build/rust-spike/core-<os>-<arch>/` (git-ignored) or `$DRINGG_CORE_LIB_DIR`. System libraries are added by
`dringg-sys/build.rs` per OS (macOS: libc++, sqlite3 and the frameworks `bindings/swift/Package.swift` links;
Linux: ssl, crypto, opus, asound, uuid, sqlite3, stdc++). Cargo output goes to `build/rust-spike/target`
(`.cargo/config.toml`), never into the source tree.

macOS (reuses the archive `scripts/build-core-apple.sh` assembles; standard cargo from rustup, no network):

```sh
mkdir -p build/rust-spike/core-macos-aarch64
cp build/apple/stage-macos-arm64/libDringgCore.a build/rust-spike/core-macos-aarch64/
cd bindings/rust && cargo test --offline
```

Linux (inside a container with the core's build image plus Rust): build `dringg_core` in Release into
`build/rust-spike/linux-core`, merge it with `third_party/install/linux-<arch>/lib/*.a` into
`build/rust-spike/core-linux-<arch>/libDringgCore.a` (`ar -M`), then `CARGO_TARGET_DIR=build/rust-spike/target-linux cargo test`.
The exact script used for the trial is reproduced in ADR 0011.

Live test (registers 1002, calls the echo extension 600, checks RTP counters, hangs up):

```sh
set -a; . infrastructure/sip-test-server/test-accounts.env; set +a
DRINGG_IT_SERVER=127.0.0.1:5060 lockf <shared lock file> cargo test --offline -p dringg --test engine live_ -- --nocapture
```

Without `DRINGG_IT_SERVER` the live test returns early and reports `ok` (it is a skip, not a pass).

Every engine in these tests is created with `null_audio = true`: no sound device and no microphone is ever opened.

## Windows

Not built. `build.rs` lists the Win32 system libraries PJSIP usually needs, unverified. What a Windows build
needs is listed in ADR 0011.
