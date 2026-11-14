# Rust binding for the DringgPhone core

The complete binding the Windows/Linux desktop app (Rust + GPUI, ADR 0011) sits on. It covers the whole C ABI of
[`core/include/dringg/dringg.h`](../../core/include/dringg/dringg.h) (version 1) and mirrors the Swift binding
(`bindings/swift`): same API surface, same safety properties. **Standard library only**: no third-party crate, not
even as a dev-dependency (no bindgen, no libclang).

| Crate | What |
|---|---|
| `dringg-sys` | Raw FFI: every struct, constant and function of the header. C enums are `i32` aliases plus constants (a value of a newer core is representable, never UB). `build.rs` scans the header and compiles a C probe; the tests compare **every struct, member, constant and function** with the header, so a header change makes `cargo test` fail. |
| `dringg` | Safe API: `Engine` (`Send + Sync`, cheap to clone), `Event`, `Error`, config/value types, saved accounts, history, audio devices. `examples/cli.rs` is a tiny registrar/caller. |

## API overview

```rust
use dringg::*;

let config = EngineConfig { null_audio: true, db_path: Some("dringg.sqlite3".into()), ..Default::default() };
let (engine, events) = Engine::with_channel(&config)?;          // or Engine::new(&config, |event| {...}, log)
let mut acct = AccountConfig::new("1002", "sip.example.com");
acct.password = Some(password_from_the_os_secret_store);
let account = engine.add_account(&acct)?;
let call = engine.make_call(account, "600")?;
while let Ok(event) = events.recv() { println!("{event:?}") }
engine.shutdown()?;
```

| Area | API |
|---|---|
| Engine | `Engine::new(&EngineConfig, on_event, on_log)`, `with_channel`, `with_channel_and_log`, `shutdown`, `is_alive`, `downgrade` (`WeakEngine`), `handle_network_change`, `version()`, `abi_version()` |
| `EngineConfig` | `user_agent`, `udp_port`/`tcp_port`/`tls_port`, `enable_tls`, `tls_ca_file`, `tls_trust_mode` (`System`/`FileOnly`), `tls_insecure_skip_verify` (**disables certificate verification for all TLS connections; debugging only**), `stun_server`, `dns_servers`, `db_path`, `null_audio`, `audio_session_mode` (`AudioSessionMode::{Automatic, AppControlled}`), `log_level` |
| Accounts | `add_account(&AccountConfig)` (display name, auth user, password, proxy, transport, `srtp`, `srtp_allow_insecure_signaling`, expiry, `register_on_add`, `uuid`), `remove_account`, `set_registered` |
| Calls | `make_call`, `answer`, `hang_up(call, sip_status)`, `set_hold`, `set_mute`, `send_dtmf`, `statistics`, `transfer`; `MAX_CALLS` (4) |
| Audio | `audio_devices()`, `set_audio_devices(DeviceSelection, DeviceSelection)`, `selected_audio_devices()`, `refresh_audio_devices()` (short aliases `devices`, `set_devices`, `selected_devices`, `refresh_devices`); `DeviceSelection::{SystemDefault, Device(id)}`; `set_audio_session_active(bool)` (iOS: engine created with `AppControlled`, `true` only from CallKit `didActivate`, `false` from `didDeactivate`; `InvalidState` in `Automatic` mode; `AudioState::WaitingForSession` while a call waits for it) |
| Persistence | `save_account`, `saved_accounts`, `delete_saved_account(uuid)`; `history_count`, `history(offset, limit)` (newest first), `delete_history_entry(id)`, `clear_history` |
| Events | `Event`: `Registration`, `CallState`, `CallMedia`, `Dtmf`, `AudioDevicesChanged`, `CallTransfer`, `HistoryChanged`, `AudioState`, `Unknown { type_code }` (`#[non_exhaustive]`); every C enum decodes tolerantly (`Unknown(i32)` variants) |
| Errors | one `Error { code: ErrorCode, raw_status, message }`; `message` is `dg_last_error_message()` read on the calling thread right after the failing call; `ErrorCode::Unknown(i32)` for statuses of a newer core |

Every method that talks to the core **returns when the core's engine thread has processed the request**; none of
them waits for a network round trip or for the sound device (those outcomes arrive as events).

## Rules for app authors

**Lifetime**

* One engine per process. A second `Engine` while one is alive fails with `ErrorCode::AlreadyExists`.
* Call `shutdown()` when you need deterministic teardown. It blocks until the core's threads are gone, is idempotent
  (a concurrent second call waits for the first) and may be called from any thread **except the event/log handler**,
  where it returns `InvalidState` and does nothing. Afterwards every call fails with `InvalidState` and all channel
  receivers are disconnected.
* `Drop` of the last `Engine` clone shuts down synchronously. If that drop happens on the core's own callback
  thread (a handler that owned the last clone), the destroy moves to a fresh thread and a new engine may briefly
  fail with `AlreadyExists`. (The Swift binding always hops threads; the Rust one hops only where it must.)
* An event handler that needs the engine should capture `engine.downgrade()` (a `WeakEngine`), not a clone:
  the engine owns the handler, so a clone inside it keeps the engine alive until `shutdown()`.

**Threads and events**

* The core delivers events on ONE dedicated event thread, one at a time, in occurrence order. Marshal to your UI thread
  (GPUI: forward into a channel/`async` stream and drain it on the main thread). Keep handlers short: they delay later
  events, not SIP processing. A panic in a handler is caught; that event is lost.
* Two styles, usable together on the same engine: a std channel (`with_channel`, `subscribe()`: `recv`, `try_recv`,
  `recv_timeout`; unbounded; disconnected after `shutdown`) and a callback (`Engine::new`, `set_event_handler`,
  `FnMut(Event) + Send`). Each event goes first to the channel subscribers, then to the callback: one total order.
* From the event handler you MAY call the API (hang up, answer, read history, ...), but not `shutdown` or
  `set_event_handler`. The log handler gets no engine at all (the header forbids `dg_*` there).
* Events for a new account/call id can arrive before `add_account`/`make_call` returns. Media can precede `Active`.
  After `CallState::Ended` the id is dead.
* All blocking calls are safe from any number of threads at once.

**Data**

* Passwords: copied for the duration of `add_account`, zeroed afterwards, redacted in `Debug`. Keeping them is the
  app's job (OS secret store). Saved accounts deliberately have no password and never create live accounts: at launch
  read them, fetch each password, call `add_account` with `AccountConfig::uuid` = the saved uuid.
* Strings for fixed-size ABI fields (saved accounts) that do not fit (display name/username/auth user <= 127 bytes,
  domain/proxy <= 255), or that contain NUL, are rejected with `InvalidArgument`: never truncated.
* Text from remote peers (history, events) is data: render it, never interpret it.
* Audio device ids are indices, valid until the next `AudioDevicesChanged`; call `refresh_audio_devices()` from the OS
  device-change notification. Apps should obtain the microphone permission before the first call. With
  `null_audio` no sound device is ever opened.
* Audio focus: at most one call is connected to the sound device; a new/answered/resumed call takes it and holds the
  others automatically (`CallMedia { LocalHold }`). Ending the focused call resumes nothing.
* Blind transfer outcome can be UNKNOWN: if the call ends after `Accepted`/`Progress`, no further transfer event
  follows (see `Engine::transfer`).

## Build and test

The core is linked statically from ONE archive containing dringg_core and PJSIP (and the codecs/crypto PJSIP was built
with): `libDringgCore.a` (`DringgCore.lib` for MSVC). `dringg-sys/build.rs` looks in, first hit wins:

1. `$DRINGG_CORE_LIB_DIR`
2. `$DRINGG_CORE_LIB_ROOT/core-<os>-<arch>/` (the desktop app's `.cargo/config.toml` sets the root to `build/desktop`)
3. `build/rust-binding/core-<os>-<arch>/`
4. `build/rust-spike/core-<os>-<arch>/` (location used by the trial)

`<os>-<arch>` is the Rust target's (`macos-aarch64`, `linux-x86_64`, `linux-aarch64`), except Windows x64:
`windows-x64`, as everywhere else in the Windows build.

| Variable | Effect |
|---|---|
| `DRINGG_CORE_LIB_DIR` | directory with the core archive |
| `DRINGG_CORE_LIB_ROOT` | directory holding one `core-<os>-<arch>/` per target (used when `DRINGG_CORE_LIB_DIR` is unset) |
| `DRINGG_CORE_EXTRA_LIBS` | extra link libraries, space separated (`name` or `kind=name`) |
| `DRINGG_CORE_EXTRA_LIB_DIRS` | extra link search directories (path list) |
| `DRINGG_CORE_INCLUDE_DIR` | header directory (default `core/include`) used for the layout check |
| `DRINGG_SYS_NO_LINK=1` | emit no link directives (compile-only; tests cannot run) |
| `DRINGG_SYS_ALLOW_NO_LAYOUT=1` | accept that no C compiler is available (the sizeof/offsetof test is then skipped explicitly; without it that test FAILS) |
| `CC` | C compiler for the layout probe (default `cc`; MSVC: `cl` from PATH, else located with vswhere and run inside `VsDevCmd.bat`) |
| `CARGO_TARGET_DIR` | build output; default `build/rust-binding/target` (git-ignored) via `.cargo/config.toml` |

Always build offline: `cargo build --offline`.

**macOS** (system libraries: libc++, sqlite3, resolv, Foundation/CoreAudio/AudioUnit/CoreServices/AppKit/AudioToolbox/Security/CoreFoundation, as `bindings/swift/Package.swift`):

```sh
scripts/build-core-apple.sh   # assembles build/apple/stage-macos-arm64/libDringgCore.a
mkdir -p build/rust-binding/core-macos-aarch64
cp build/apple/stage-macos-arm64/libDringgCore.a build/rust-binding/core-macos-aarch64/
cd bindings/rust && PATH=/opt/homebrew/opt/rustup/bin:$PATH cargo test --offline
```

**Linux** (verified by the trial in a container, not re-run for this version; needs `libssl-dev libopus-dev libasound2-dev uuid-dev libsqlite3-dev`): build `dringg_core` in Release, merge it
with `third_party/install/linux-<arch>/lib/*.a` into `libDringgCore.a` with `ar -M`
(script in ADR 0011), put it in `build/rust-binding/core-linux-<arch>/`, then `cargo test --offline`.
Linked system libraries: ssl, crypto, opus, asound, uuid, sqlite3, stdc++, m, pthread.

**Windows (MSVC x64)**: VERIFIED (BUILD-020, Windows 11, VS 2022 17.14 / MSVC 14.44, Rust 1.100), see "Windows" below:

```bat
pnpm build:core:windows        & rem or: node scripts\run.mjs build:core:windows  (deps + core + DringgCore.lib)
pnpm test:rust                 & rem cargo test in bindings\rust inside the MSVC environment
```

**Live tests** (register 1002, echo/busy/DTMF/transfer/audio focus/history against the shared Asterisk on
127.0.0.1:5060; without `DRINGG_IT_SERVER` they return early and report `ok`: a skip, not a pass):

```sh
set -a; . infrastructure/sip-test-server/test-accounts.env; set +a
DRINGG_IT_SERVER=127.0.0.1:5060 lockf <shared lock file> cargo test --offline -p dringg --test live -- --nocapture
```

Every engine in these tests uses `null_audio`: no sound device and no microphone is ever opened.

**Smoke test client**: `DRINGG_USER=1002 DRINGG_PASSWORD=... DRINGG_DOMAIN=127.0.0.1:5060 cargo run --offline --example cli -- call 600`
prints every event, quits on Enter (or EOF on stdin). See the header of `dringg/examples/cli.rs`.

Test layout: `dringg-sys` unit tests (header consistency), `dringg` unit tests (event decoding at old/current/future
struct sizes, fixed-array helpers), `tests/engine.rs` (lifecycle, config errors, accounts, audio, delivery styles,
threads), `tests/storage.rs` (saved accounts, history), `tests/live.rs` (server-gated).

## When `dringg.h` changes

The layout test is the safety net: a new struct member (also one that hides in tail padding, e.g. an appended
`reserved` field), a renamed/reordered member, a new constant/enumerator, struct or function makes
`cargo test -p dringg-sys` fail with "the header changed: update ...". Then:

1. **`dringg-sys/src/lib.rs`**: add the member to the `#[repr(C)]` struct at the position the header has it (appended
   fields go last); add new constants (`pub const DG_...`), new functions (`extern "C"` block, `pub fn name(`) and new
   structs (plus `pod_default!`).
2. **Same file, `tests`**: add the member to `layout_table!` (struct + `"c_name"`), new constants to `rust_consts()`.
   Run `cargo test -p dringg-sys`: it must pass again (members vs header text, sizeof/offsetof vs the C compiler,
   constant values, function names). Signatures are only checked by name: compare parameter types with the header by eye.
3. **`dringg/src`**: new enum values: add them to the matching `tolerant_enum!` in `types.rs`; a new event type:
   a variant in `event.rs` (`Event`, `decode_event`; read appended `dg_event` fields ONLY through `f!`, which checks
   `struct_size`) plus a test in the `event` tests at the old struct size (the field must read as absent). Appended
   fields of input structs are filled through `Default` (`struct_size` = Rust size), no code change needed unless the
   API should expose them. New functions: a method on `Engine` (`engine.rs`/`audio.rs`/`storage.rs`) that checks the
   status immediately after the call. A purely additive `reserved` field needs only steps 1 and 2.
4. Update this README's API table and `Event` docs, and `docs/architecture/native-interop.md` is the core's to update.

Never hard-code a struct size or offset in Rust: use `size_of`/`offset_of!`; the C compiler's numbers come from the real
header at build time.

## Windows

VERIFIED on Windows 11 x64 (BUILD-020): `cargo test --locked` in `bindings/rust` passes (dringg-sys header/layout
tests with MSVC's numbers, the `dringg` unit, engine and storage tests with null audio; the live tests return early
without `DRINGG_IT_SERVER`, a skip).

* The archive: `scripts/build-core-windows.ps1` (`pnpm build:core:windows`) writes ONE static
  `build/desktop/core-windows-x64/DringgCore.lib` (and a copy in `build/rust-binding/core-windows-x64/`) with
  dringg_core, PJSIP, OpenSSL, Opus and the SQLite amalgamation, all `/MD` (Rust's default msvc CRT; no
  `+crt-static`), no separate PDBs, no auto-link directives for OpenSSL/Opus (see ADR 0001). About 47 MB.
* `build.rs` links the Win32 import libraries the archive's imports resolve to (measured with dumpbin, not guessed):
  `ws2_32 winmm ole32 crypt32 advapi32 user32 kernel32 uuid`. The C/C++ runtimes come from the archive's own
  `/DEFAULTLIB` directives (MSVCRT, msvcprt).
* The layout probe compiles with `cl.exe`: from PATH in a developer prompt (or `CC`), otherwise build.rs finds Visual
  Studio with vswhere and runs `cl` inside `VsDevCmd.bat`. (MSVC's stdout is text mode: the probe output is read with
  CRLF normalised.)
* `__cdecl` (`DG_CALL`) equals Rust's `extern "C"` on x86_64 Windows; `DG_API` is empty for the static library.
* **TLS: no OS trust store on Windows (by design for now):** `enable_tls` with `TlsTrustMode::System` fails with
  `InvalidState`; use `TlsTrustMode::FileOnly` + `tls_ca_file`. An unusable `tls_ca_file` is `InvalidArg` on every
  platform.
* **No DNS server discovery on Windows (by design):** pass `EngineConfig::dns_servers` (the desktop app takes them from
  the adapter configuration) or PJSIP falls back to a blocking `getaddrinfo()` and does not use SRV records.
* Storage: no mode bits on Windows: the database inherits its directory's ACL (keep it under `%LOCALAPPDATA%`); one
  engine per database file is enforced with `LockFileEx`.
* Audio: PJSIP's WMME backend (2.17's WASAPI backend is UWP-only). UNVERIFIED at run time on Windows: device names /
  `driver` strings, opening a real device, `handle_network_change` against real adapter changes, the live tests.

## Differences from the trial binding (defects fixed)

* A panic in the handler used to poison the handler mutex, silencing every later event; now it is contained per event.
* A log callback nested inside an event callback cleared the "inside a core callback" flag early (drop-in-callback
  could then destroy on the event thread); the flag is now restored, not cleared.
* A second concurrent `shutdown()` returned before the first finished destroying; it now waits.
* `ErrorCode::Unknown` is now `Unknown(i32)`; `Event::Unknown { event_type }` is now `Unknown { type_code }`.
* `Transport` gained `Unknown(i32)` (saved accounts decode tolerantly).

## Push gateway (PUSH-002)
`AccountConfig::push: Option<PushParams>` (`provider`, optional `param`, `prid`) maps to `dg_account_config.push_*`: RFC 8599
parameters in the Contact of every REGISTER, validated by the core (`InvalidArgument` with the core's message).
`Event::CallState` has `push_token: Option<String>`: the push gateway's `X-Dringg-Call-Token` of an incoming call
(lower-case UUID), read only when the event's `struct_size` covers `dg_event.push_token` and only if it is a canonical UUID.
Construct `Event::CallState` with `push_token: None` and match it with `..`.
