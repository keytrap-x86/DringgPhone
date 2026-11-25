# ADR 0016 — Desktop shell in Go + MyGo: binding the C++ core without cgo
Status: **Draft** (Phase 0 feasibility, 2026-11-25; revised after review). Supersedes ADR 0011 for the choice of the desktop UI shell
(Rust + GPUI) *if the owner accepts it*; 0011 itself is not edited. Evidence below was produced on macOS arm64 only.

## Context

The desktop softphone is to be rewritten in Go with the MyGo framework (`github.com/egoist/mygo` v0.10.0, native GPU UI,
no webview). The SIP core stays C++ behind the C ABI of `core/include/dringg/dringg.h` (ADR 0002): thread-safe blocking
`dg_*` calls, events on the core's own event thread (ADR 0003), log lines from arbitrary threads, one engine per process
(ADR 0009), `dg_last_error_message` per OS thread.

Hard constraint: on Windows the core is built with MSVC, and cgo needs a GCC/Clang toolchain that the Windows build
machines (and the sibling project, which builds `CGO_ENABLED=0` on Windows) do not have. Whatever binds the core must
therefore work **without cgo**.

## Tracks considered

1. **No-cgo shared library (chosen).** The core ships as a shared library exporting only `dg_*` (`libdringg.dylib`,
   `libdringg.so`, `dringg.dll`). Go loads it at run time with `github.com/ebitengine/purego` v0.11.1
   (`Dlopen` on macOS/Linux; `syscall.LoadLibrary` + `purego.RegisterLibFunc` on Windows, whose source uses
   `syscall.SyscallN` and `syscall.NewCallback`). C callbacks are Go functions turned into function pointers with
   `purego.NewCallback`.
2. **cgo + static archive** (`libDringgCore.a`, as the Rust binding does). Not prototyped: track 1 worked on macOS, which
   was the condition for trying it. It would need a C toolchain on every Windows build host (MSVC-built archive linked by
   cgo's GCC is not supported; a MinGW rebuild of PJSIP/OpenSSL/Opus would be a second port of the dependencies).
3. **MyGo `ffi` / native modules** (`github.com/egoist/mygo/ffi`, `docs/native-modules.md`). Documented in its own source
   as **experimental, API may break in any release**. It is purego underneath (functions bound from a struct of Go func
   fields; integers, floats, pointers, strings, some structs) and downloads/builds libraries named in `mygo-plugin.json`.
   It offers no callback registration, so it cannot carry the event/log callbacks. Not used; its library-loading idea
   (resources next to the executable) is compatible with track 1.

## Decision

Track 1. The Go package `apps/desktop-mygo/internal/dgcore` is the binding; the shared library is built by the new,
additive CMake option `DRINGG_BUILD_DESKTOP_SHARED` (default OFF; target `dringg_desktop_shared`, whole-archive link of
`dringg_core`, export list generated from the `DG_CALL dg_*(` declarations of the header (the header is a `CMAKE_CONFIGURE_DEPENDS`, so a new function re-runs configure; `dg_x (` with a space is accepted): 38 functions today; macOS
`-exported_symbols_list`, Linux version script, Windows `/DEF:` module-definition file because the static objects are
compiled without `DRINGG_BUILD_SHARED`, i.e. without `dllexport`). No core source, no ABI, no static target changed.

Design rules of `dgcore` (tested, except the callback-slot count, which cannot be observed):

* **Two callbacks for the whole process**, created once at load (`purego.NewCallback` slots are never freed: 2000 on
  unix, at least 1024 on Windows). Engines are told apart by an integer handle passed as `user_data` (never a Go
  pointer, never reused); an unknown handle is dropped.
* **Callback guarantee (exact).** A callback never waits for the consumer and never takes a lock that is held across
  consumer code: it does a registry read lock, copies the event/line and pushes it into a queue whose mutex is held only
  for a few memory operations (one allocation when the ring buffer grows); a Go goroutine delivers serially to
  `Config.OnEvent`. It is **not** hard real time: a callback enters Go through the runtime (`cgocallback` /
  purego trampoline), so it can be delayed by a stop-the-world GC phase, scheduler latency or allocation. The core's
  event thread is serial, so a delayed callback delays the following events; it loses none. Measured on macOS arm64
  (`TestQueuePushLatencyUnderAllocationPressure`, 100 000 calls of the real callback body, 4 goroutines allocating
  256 KiB blocks): see the Evidence section; no pass/fail threshold is asserted.
* **Event queue: no silent loss.** The event queue is a growable ring buffer with a safety cap of 100 000 queued events.
  Below the cap nothing is ever dropped (the old 4096 drop-oldest queue is gone). If the cap is reached the queue stops
  accepting (each rejected event is counted in `EventQueueStats().Dropped`), and, in order after the last accepted
  event, the consumer receives exactly **one** in-band event of type `dgcore.EventOverflow` (= -1; the header's
  `dg_event_type` values are positive, so it cannot collide with a core value). It means: events were lost after the
  previous one, state derived from events may be stale, resync from the core (re-read accounts, devices, calls). After the
  consumer has received it the queue accepts events again; a second overflow produces a second marker. Counters:
  `Dropped`, `Overflows`, `HighWater`. **Log lines** keep a bounded queue (2048) that drops the oldest line and counts it
  (`LogQueueStats().Dropped`): a lost log line does not change state. A drained queue larger than 4096 entries releases
  its buffer.
* **Consumer panics.** A panic in `OnEvent`/`OnLog` is recovered on the delivery goroutine, counted
  (`Engine.HandlerPanics`), reported as `*HandlerPanic` through the optional `Config.OnError` (without it: one line,
  panic value and stack, on stderr) and delivery continues with the next item; a panic inside `OnError` is swallowed.
* **Log level.** `Config.LogLevel == 0` is passed as `LogInfo` (the header says 0 means INFO; the Rust app chooses WARN
  explicitly and keeps doing so, this binding has no reason to guess).
* **Engine handle** is stored as an opaque `uintptr` (it is a C address, not Go memory; `go vet` stays clean).
* **Callback slots.** "Two callbacks per process" is a design constant. purego exposes no API to count or inspect the
  slots in use, so nothing asserts it at run time (the earlier tautological assertion was removed).
* **Handle registered before `dg_engine_create`** (events can arrive before it returns).
* **`dg_last_error_message` is thread-local:** every status-returning call runs under `runtime.LockOSThread` together
  with the error fetch.
* **Destroy contract:** events emitted until `dg_engine_destroy` returns may still be delivered; afterwards the queues
  are closed and emptied, the handle unregistered, and `Destroy` waits for the delivery goroutines, so after it returns
  no handler is running or will start. Idempotent; concurrent callers wait. Called from a handler it returns
  `ErrReentrantDestroy` (it would deadlock waiting for itself). Later calls return `ErrDestroyed`. If
  `dg_engine_destroy` returns an error (the header names `DG_ERR_INVALID_STATE` for a call from the core's event/log
  thread), `Destroy` returns it and leaves the engine registered and usable, so it can be retried; the decision logic is
  unit-tested with a stub (`destroyWith`). Whether a core can be half-destroyed after some other failure is not
  documented by the header.
* Library lookup: `$DRINGG_CORE_LIB`, else the library file next to the executable.
* ABI: `dg_abi_version()` is checked at load and compared with `DG_ABI_VERSION` parsed from the header by a test; Go
  struct mirrors are pinned by `abi_test.go` to the numbers in `core/tests/test_abi_layout.cpp`; a real-core test checks
  that the `struct_size` the core reports on events equals the Go mirror (96). `decodeEvent` copies at most
  `min(struct_size, sizeof)` and zeroes every field that does not lie entirely inside the reported size (no half-copied
  pointer). A test also checks that every `dg_*` name used in the Go sources (including op labels in error messages) is
  declared in the header.
* **Secrets:** `AccountConfig` redacts its password under every `fmt` verb (`String`, `GoString`, `Format`; tested).
* **Tests cannot pass by skipping:** `DRINGG_REQUIRE_CORE=1` (set by `make test`, `make check`, `make test-short`) turns
  a missing or unloadable library into a failure; without it the real-core tests skip (quick local runs). `make check`
  first fails with a message telling to run `make core` (it never builds the library silently).

## What is bound (prototype scope)

Only **13 of the 38** exported `dg_*` functions are bound in `dgcore`:
`dg_abi_version`, `dg_version_string`, `dg_status_string`, `dg_last_error_message`, `dg_engine_create`,
`dg_engine_destroy`, `dg_engine_handle_network_change`, `dg_account_add`, `dg_account_remove`,
`dg_account_set_registered`, `dg_audio_device_count`, `dg_audio_device_get`, `dg_audio_refresh_devices`.
**Not bound (25):** `dg_account_remove_if_idle`, `dg_presence_subscribe`, `dg_presence_unsubscribe`, `dg_call_make`,
`dg_call_answer`, `dg_call_hangup`, `dg_call_set_hold`, `dg_call_set_mute`, `dg_call_send_dtmf`, `dg_call_get_stats`,
`dg_call_transfer`, `dg_call_transfer_attended`, `dg_audio_device_get_full`, `dg_audio_set_devices`,
`dg_audio_get_devices`, `dg_audio_session_set_active`, `dg_saved_account_put`, `dg_saved_account_count`,
`dg_saved_account_get`, `dg_saved_account_delete`, `dg_history_count`, `dg_history_get`, `dg_history_delete`,
`dg_history_clear`, `dg_engine_set_availability`. No call has ever been placed through the Go binding; the Go mirrors of
`dg_call_stats`, `dg_saved_account` and `dg_history_entry` exist and are layout-tested but are not used.

## UI proof limitation

`internal/spike` proves the hand-off pattern, not a window. The test drains a stand-in `async.Updater` (a queue the
test empties on its own goroutine, playing the UI thread) and renders the model with MyGo's headless `ui.Tester`. A real
`mygo.Window.Update` running on the main loop of an actual window is **not exercised headless** (no window was opened;
by rule no GUI is launched from this tooling). Checklist item 7 below covers it.

## Evidence (macOS arm64, Go 1.27.4, MyGo 0.10.0, purego 0.11.1)

Core library (`apps/desktop-mygo/scripts/build-core.sh`, reuses `third_party/install/macos-arm64`, min macOS 14.0):
configure + build of `dringg_desktop_shared` took about 5 s of wall time (dependencies already built);
`libdringg.dylib` is 7.5 MB, `nm -gU` lists exactly the 38 `dg_*` functions, install name `@rpath/libdringg.dylib`, ad hoc signed;
it links CoreAudio, AudioToolbox, Foundation, AppKit, Security, CoreFoundation, libsqlite3, libresolv, libc++.

Commands (from `apps/desktop-mygo`; the last full run was after the review fixes):

* `make check` = `check-core` (fails with "run: make core" when the library is absent), `go build ./...`, `go vet ./...`,
  `go mod verify`, `go mod tidy -diff` (both work offline from the module cache), `DRINGG_REQUIRE_CORE=1 CGO_ENABLED=0 go test
  -count=1 -timeout 20m ./...`, then for `windows|linux x amd64|arm64` (`CGO_ENABLED=0`): `go build`, `go vet` and
  `go test -c` of every package -> exit 0 (async 0.07 s, dgcore 108.9 s, spike 1.3 s). `make test-short` skips only the
  100-cycle test. `DRINGG_CORE_LIB=/nonexistent make test` fails (every real-core test fails with the `make core` hint).
* `go test -race -short ./...` passes (`CGO_ENABLED=1`); the queue tests also ran with `-race -count=30`.
* Modules: builds use `-mod=readonly` (the old `GOFLAGS=-mod=mod` was removed); `make tidy` (the one online target) was run
  once and a second run changes nothing.
* Earlier runs (before the review fixes, so only indicative): `-count=3` of the real-core tests, 326.9 s, no failure;
  `-race` with `CGO_ENABLED=1` and `0` passed.
* Windows and Linux (`amd64`, `arm64`): build, vet and test-compile pass (not executed). Linux covers the whole module,
  because MyGo builds with `CGO_ENABLED=0` for Linux.

Callback latency (`CGO_ENABLED=0 go test -v -run Latency`, macOS arm64, 100 000 calls of the real `onEvent` body, queue
drained concurrently; no assertion on time): without pressure p50 83 ns, p99 1.25 us, p99.9 6.4 us, max 42 us (1 GC);
with 4 goroutines allocating 256 KiB blocks (565 GC cycles, 33 ms total GC pause) p50 83 ns, p99 12 us, p99.9 164 us,
max 408 us. Allocation pressure moves the tail, not the median; the max is the figure to keep in mind (see the callback
guarantee).

What the tests observed (real library, null audio, temp DB under `t.TempDir()`, no TLS so no Keychain/trust-store read):

* Real event from the core thread, no network: an account on TCP `127.0.0.1:1` (connection refused) gives
  `REG_STATE` IN_PROGRESS then FAILED (`sip_status=503 reason="Connection refused"`), and NONE after removal (3 events).
  The same event reaches a MyGo view through `Window.Update`-style hand-off in `internal/spike` (headless `ui.Tester`
  shows "Core events: 2" and "registration failed (Connection refused)"); a synthetic event test covers Detach.
* 59 log lines at DEBUG for one engine's life (first: `os_core_unix.c  pjlib 2.17 for POSIX initialized`), from foreign threads.
* Audio device list with null audio: 2 devices (CoreAudio speakers id 0 out=2 default, microphone id 1 in=1 default); nothing opened.
* Error path: `dg_account_add: invalid argument (1): username is required`; a second engine:
  `already exists (4): an engine already exists in this process`.
* Thread-local error: 32 goroutines x 100 failing calls of two kinds, each reads its own message (0 mismatches).
* After `Destroy`: no event or log line reaches the consumer (500 ms observation), core callback counters frozen,
  live engines 0, double destroy returns nil, calls return `ErrDestroyed`, `Destroy` from a handler returns `ErrReentrantDestroy`.
* 100 create/destroy cycles (half with a database, 30 real events, 9231 log lines), no deadlock (run after the fixes,
  `CGO_ENABLED=0 -v`): goroutines 2 -> 2; Go `threadcreate` profile 10 -> 12; OS threads (`ps -M`) 9 -> 10; live engines 0;
  stale callbacks 0; events/log lines seen by the core equal those delivered (30 / 9231). Duration 104.6 s, i.e. about 1 s
  per create+destroy inside the core. (Before the fixes, three runs showed threads flat or -1; the absolute numbers differ
  from run to run with the machine's other threads.)
* The event `struct_size` the core reports is 96, equal to the Go mirror, and `dg_abi_version()` equals the header's
  `DG_ABI_VERSION`; after `Destroy` the consumer receives no event and no log line (exact equality of the recorded totals
  after 500 ms), and the stale-callback counter does not move.


## Windows and Linux status

Status per OS: **macOS arm64: executed** (every test in this ADR ran there). **Windows (amd64, arm64) and Linux (amd64,
arm64): compiled, not executed** (`make cross` = build, `go vet` and `go test -c` of every package for the four targets).

* **Windows:** `GOOS=windows GOARCH=amd64|arm64 CGO_ENABLED=0` build, vet and test-compile pass (compiled, **not
  executed**). The MSVC DLL (`/DEF:` + `/WHOLEARCHIVE` through CMake's `WHOLE_ARCHIVE` link feature) is written but **not
  built**. Reading the Go runtime and purego sources: `syscall.NewCallback` callbacks enter Go through `cgocallback` with
  TLS set up for `needm` (`runtime/sys_windows_amd64.s`), which is the path for threads Go did not create; that is why
  foreign-thread callbacks are expected to work, but nothing was run. The callback signature is the same on every OS
  (pointer-sized arguments, one `uintptr` result), which `syscall.NewCallback` requires.
* **Linux:** `GOOS=linux GOARCH=amd64|arm64 CGO_ENABLED=0` build, vet and test-compile pass, including MyGo's `ui`
  and root packages (compiled, **not executed**). The `.so` target (version script) was **not built**: it needs PJSIP,
  OpenSSL and Opus archives built with `-fPIC`, which is unverified, and `scripts/build-core.sh` refuses Linux for now.

### Windows checklist (to execute on a real machine before Windows is called verified)

1. MSVC build of `dringg_desktop_shared`; `dumpbin /exports dringg.dll` shows the 38 `dg_*` functions.
2. `dumpbin /dependents dringg.dll`: every runtime DLL it needs resolves on a clean machine (no dev tools installed).
3. `go test ./internal/dgcore ./internal/spike` with `CGO_ENABLED=0`, `DRINGG_CORE_LIB` pointing at the DLL and
   `DRINGG_REQUIRE_CORE=1`.
4. The 100-cycle create/destroy test while watching the process handle and thread counts (Task Manager / Process Explorer
   or `Get-Process`), not only goroutines.
5. The same tests started from another working directory (the library is found by path / next to the executable, not by
   the current directory).
6. A process that exits with, and without, `Destroy` having been called does not hang.
7. A real window with the same `Window.Update` flow as `internal/spike` (core event thread -> delivery goroutine ->
   `Update` -> redraw).

## Risks and open points

* **MSVC DLL build** unverified: export list via `.def`, CRT (`/MD` is already mandatory), OpenSSL/PJSIP linked statically
  into the DLL; two copies of OpenSSL in one process if the app also links another.
* **Foreign-thread callbacks on Windows** through `syscall.NewCallback` must be executed once on the Windows PC
  (engine create, registration failure event, log lines, 100 create/destroy cycles) before this ADR is accepted for
  Windows. On unix they are exercised by the tests below under `CGO_ENABLED=0`.
* **Packaging:** the library must sit next to the executable (macOS: `Contents/MacOS` or `Frameworks` with `@rpath`;
  the dylib's install name is `@rpath/libdringg.dylib`), and be listed in the installer.
* **Code signing / notarisation:** the dylib is only ad hoc signed locally; a distribution build must sign it with the
  same identity as the app (hardened runtime, library validation: a differently signed dylib is refused). Not done here.
* **Create/destroy cost:** each core create+destroy takes about one second (core behaviour, not the binding).
* **Windows DNS:** the core falls back to a blocking `getaddrinfo` when no DNS servers are passed (see the header);
  the Windows app must pass them.
* `purego` is a third-party dependency on the critical path; pinned at v0.11.1.
* Go-side handlers must not block: a stuck handler blocks `Destroy`.
