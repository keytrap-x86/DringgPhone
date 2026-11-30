# ADR 0016 — Desktop shell in Go + MyGo: binding the C++ core without cgo
Status: **Draft** (2026-11-25; rewritten to describe the present state of `internal/dgcore` and `internal/engine`).
Supersedes ADR 0011 (removed with the Rust desktop app) for the choice of the desktop UI shell (Rust + GPUI) *if the owner accepts it*. **Per OS: macOS arm64 executed. Windows (amd64, arm64) and Linux (amd64, arm64): compiled, not executed.**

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
   as **experimental, API may break in any release**. It is purego underneath and offers no callback registration, so it
   cannot carry the event/log callbacks. Not used.

## Decision

Track 1. Two Go packages under `apps/desktop-mygo/internal`:

* `dgcore`: the binding (all 38 functions, callbacks, queues, marshalling). No dependency on the app.
* `engine`: the adapter, a port of the Rust crate `dringg-app-engine`: it implements the app's `EngineClient` over
  `dgcore`, creates the engine with the TLS/database fallback policy, runs the event pump, builds the Windows trust
  bundle. It is the only package that knows both `dgcore` and the app's domain types.

The shared library is built by the additive CMake option `DRINGG_BUILD_DESKTOP_SHARED` (default OFF; target
`dringg_desktop_shared`, whole-archive link of `dringg_core`, export list generated from the `DG_CALL dg_*(` declarations
of the header, which is a `CMAKE_CONFIGURE_DEPENDS`: 38 functions today; macOS `-exported_symbols_list`, Linux version
script, Windows `/DEF:` file because the static objects are compiled without `DRINGG_BUILD_SHARED`). No core source, no
ABI, no static target changed.

## The binding (`dgcore`)

### All 38 functions are bound, and tests keep it so

Every function the header declares is bound (`bindings()` is the registration table; purego resolves each name at load,
a missing symbol fails `Load`). Enforcement, all unit tests that need no library (`api_unit_test.go`, `engine_unit_test.go`):

* `TestEveryHeaderFunctionIsBound`: the set of `DG_CALL dg_*(` declarations parsed from the header equals the set in
  `bindings()` (a function added to the header and forgotten fails; so does a stale entry; a function registered twice or
  without a destination field fails). It also fails for any `dg_*` function declared **without** the `DG_CALL` macro
  (which the declaration regexp would not see): `declarationsWithoutCall`, itself tested on a synthetic header
  (`TestDeclarationScanFindsAFunctionWithoutDGCall`). The count (38) is only logged; bound == declared is the assertion.
* `TestHeaderContract`: every `dg_*` name used anywhere in the Go sources, op labels in error messages included, is
  declared in the header.
* `TestHeaderEnumsAndLimitsMatchTheGoConstants`, **bidirectional**: every enumerator (`DG_X = n`) and numeric `#define`
  of the header (status codes, log levels, transports, SRTP modes, registration/call/media/presence/transfer/audio states,
  event types, TLS trust modes, audio session modes, availability, limits, `DG_ABI_VERSION`, `DG_INVALID_ID`) must be
  mirrored in the test's table of Go constants, and every entry of the table must exist in the header with the same value.
  A new `DG_ERR_*`, event type or state fails the test until the Go side knows it. The integer fields of `Event` stay
  plain `int32` (a value from a newer core survives); `enums.go` holds their named constants for this comparison.
* Struct layout: the Go mirrors are pinned to the numbers of `core/tests/test_abi_layout.cpp` (`abi_test.go`); a real-core
  test checks that the `struct_size` the core reports on events equals the Go mirror (96); `dg_abi_version()` is checked
  at load against `ABIVersion`, and a test compares that with the header.

### Marshalling rules (`args.go`; ports of the Rust binding's `fixed.rs`)

* A string with an embedded NUL is **refused** (`InvalidArg`, before the core is called); C would silently cut it.
* A value that does not fit a fixed C array (names, uuids, ...) is **refused with the field name, never truncated**;
  multi-byte values are never cut; the unused rest of the array is zeroed.
* Required strings are passed as a non-NULL (possibly empty) C string so that the core reports its own "x is required".
* Text read back from the core is **repaired to valid UTF-8** (U+FFFD per invalid byte; Rust replaces a truncated sequence
  by one U+FFFD, so only the number of replacement characters of hostile input can differ). Strings are read up to 1 MiB.
* The byte **copy of a password is wiped** after the call (`secretStr`); the Go string the caller holds cannot be zeroed.
  `AccountConfig` redacts the password under every `fmt` verb (`String`, `GoString`, `Format`; tested), and so do the C mirrors.
* C strings are Go-heap byte slices kept alive until after the call; the core copies what it keeps (header: input
  pointers are borrowed for the duration of the call), so no Go pointer is retained by C.
* `dg_last_error_message` is thread-local: every status-returning call runs under `runtime.LockOSThread` together with
  the error fetch (32 goroutines x 100 failing calls: 0 mismatches).

### Callbacks and the delivery queue

**Two callbacks for the whole process**, created once at load (`purego.NewCallback` slots are never freed: 2000 on unix,
at least 1024 on Windows). Engines are told apart by an integer handle passed as `user_data` (never a Go pointer, never
reused; registered **before** `dg_engine_create` because events can arrive before it returns); an unknown handle is
dropped and counted. "Two callbacks per process" is a design constant; purego exposes no API to count slots, so nothing
asserts it at run time.

**Callback guarantee (exact).** A callback never waits for the consumer and never takes a lock that is held across
consumer code: a registry read lock, a copy of the event/line, a push into a queue whose mutex is held only for a few memory
operations (one allocation when the ring grows). It is **not** hard real time: it enters Go through the runtime
(`cgocallback` / purego trampoline), so a stop-the-world GC phase, scheduler latency or allocation can delay it. The
core's event thread is serial, so a delayed callback delays the next event and loses none. Measured on macOS arm64
(`TestQueuePushLatencyUnderAllocationPressure`, 100 000 real callback bodies): without pressure p50 83 ns, p99 1.25 us,
max 42 us; with four goroutines allocating 256 KiB blocks (565 GC cycles) p50 83 ns, p99 12 us, p99.9 164 us, max
408 us. No pass/fail threshold is asserted.

**Event queue: no silent loss.** A growable ring buffer with a safety cap of 100 000 queued events. Below the cap nothing
is dropped. At the cap the queue stops accepting (each rejected event counted in `EventQueueStats().Dropped`) and, in
order after the last accepted event, the consumer receives exactly **one** in-band `dgcore.EventOverflow` (-1; header
event types are positive) meaning "events were lost after the previous one; resync". After it was delivered the queue
accepts again; a second overflow gives a second marker. **Log lines** use a bounded queue (2048) that overwrites the
oldest and counts it (`LogQueueStats().Dropped`): a lost log line does not change state.

**Consumer panics.** A panic in `OnEvent`/`OnLog` is recovered on the delivery goroutine, counted (`HandlerPanics`),
reported as `*HandlerPanic` through the optional `Config.OnError` (without it: one line with value and stack on stderr),
and delivery continues with the next item; the item that panicked is not retried; a panic inside `OnError` is swallowed.

### Destroy

`Destroy()` = `DestroyWith(DestroyOptions{})`. Events emitted until `dg_engine_destroy` returns may still be delivered;
after it returns the handle is unregistered (no core callback can fire any more; the core's own guarantee, counted by
the stale-callback counter, 0 in every run). Idempotent; concurrent callers wait for the first. Called from a handler it
returns `ErrReentrantDestroy` (it would wait for itself; `Engine.InHandler()` lets a wrapper ask first). If
`dg_engine_destroy` fails, the error is returned and the engine stays registered and usable (retry possible; unit-tested
with a stub). Later calls return `ErrDestroyed`. Create/destroy costs about one second inside the core.

`DestroyWith` adds, **additively**:

* `Drain`: events still queued in dgcore when `dg_engine_destroy` returned (in order, the overflow marker included) get
  this long to reach `OnEvent`; the wait ends as soon as the queue is empty and the last handler call returned. At the
  deadline the rest is discarded (`DrainIncomplete()` reports that it happened; it can be pessimistic when only the
  handler call running at the deadline was left, which still completes). Log lines are never drained. `Drain == 0` is
  `Destroy`: leftovers are discarded.
* `AfterCore`: runs right after a *successful* `dg_engine_destroy`, before the drain (a wrapper starts its deadline there).
* `BeforeJoin`: runs after the drain and before the join of the delivery goroutines; it exists so that a consumer that
  waits for its own consumer can be released (see the pump). The join still waits for a handler that is running.

Tests: queued events delivered in order and the drain ending early with a responsive consumer; a stuck consumer
bounded by the deadline with `BeforeJoin` releasing it; zero drain discards; the real core with a consumer held until
`dg_engine_destroy` returned still receives the final `REG_STATE` NONE of a removed account through `DestroyWith`
(`drain_test.go`); the earlier real-core test that pins the discarding behaviour of plain `Destroy` is kept.

## The adapter (`engine`)

### Event delivery, end to end

```
core event thread --callback--> dgcore queue (growable ring, cap 100 000, overflow marker)
  --> dgcore delivery goroutine --Pump.put--> bounded hand-off channel (256) --> ONE pump goroutine
  --> MapEvent --> Sink.Event --> Sink.Observer
```

* **Core thread -> queue:** never waits (callback guarantee above).
* **Delivery goroutine -> channel (`Pump.put`):** the only producer. It **waits** while the channel is full (back-pressure):
  a slow sink makes events pile up in dgcore's queue, where the cap and the overflow marker live, instead of growing a second
  unbounded queue. It stops waiting only when the pump was released (shutdown) or the sink is gone.
* **Pump goroutine:** the only goroutine the adapter starts (Rust: "dringg-app-events"); the sink runs serially, in core
  order, on a goroutine that is neither the core's thread nor the UI goroutine (marshal to the UI yourself). Events that
  arrive before `Pump.Start` wait in the channel and in dgcore's queue.
* **Sink returns false** ("the consumer is gone"): the pump ends; later events are dropped and counted; a waiting producer
  is released.
* **Panic policy:** a panic in `Sink.Event`, `Sink.Observer` or `Sink.Resync` is recovered, counted (`PumpStats.Panics`),
  reported through `Options.OnError` (without it: one line on stderr, no event contents) and the pump goes on with the next
  event. (Rust: a panic ends the thread; the Go port prefers a live pump.)
* **`Pump.Start` requires `Sink.Resync`:** a sink without it **panics** with a message naming `Sink.Resync` and the
  overflow (it returns `bool`, which callers may ignore; a panic at start-up is found at once, an ignored error would lose
  overflow notifications silently). A sink without `Event` returns false; a second Start returns false.

### Resync and its limits

The pump never maps the overflow marker to a domain event (`domain.Event` is sealed; `Unknown(-1)` would hide it): it calls
`Sink.Resync` at that position of the stream. The ABI has **no query for live accounts or live calls**, so a resync cannot
be a full state read. The policy (documented in `engine/resync.go`):

* (a) the app re-reads what the core can list: saved accounts, call history, audio devices;
* (b) it calls `HandleNetworkChange()`, so the core reports the registration state of every live account again (and
  re-INVITEs live calls);
* (c) it treats **every tracked call as unverified**: a lost `Ended` leaves a call the core no longer has, a lost
  `Incoming`/`Dialing` leaves a call the app does not know. This part belongs to the wiring layer (the state reducer):
  keep such calls hang-up-able, drop them when an operation fails with NotFound, let the user clear them.

`engine.ResyncAfterLoss(src)` implements (b) and the reads of (a) and returns the fresh device list, the saved accounts
and the history count, running every step even when one fails and joining the errors. It is blocking (never on the UI
goroutine; the pump goroutine is fine). Tested with the real core: on a healthy engine it is harmless (network change
accepted twice in a row, lists read, engine keeps working, no resync callback fired); and with stubs for error handling.
Not testable without a live peer: that the core's re-reports after the network change repair a really lost registration event.

### Shutdown and what it guarantees

`CoreEngine.Shutdown()`: (1) `dg_engine_destroy`; (2) from its return, the events still queued in dgcore are forwarded to
the pump in order until the queue is empty or `ShutdownDrainDeadline` (500 ms, from the return of `dg_engine_destroy`)
passed; (3) producers stop waiting (`Pump.release`, run from `BeforeJoin`, after a destroy that **succeeded**; permanent),
dgcore's delivery goroutine is joined, the channel is closed (invariant: only after that join, so no send can race the
close); (4) the pump goroutine drains its buffer to the sink and Shutdown waits for that until the same deadline.

Guaranteed when `Shutdown` returns, called from any goroutine except the sink:

* with a responsive sink, every event the core emitted up to the return of `dg_engine_destroy` (the final registration
  NONE of a removed account, the `Ended` of a hung-up call) **has been delivered to the sink, in order** (unless dgcore's
  cap was reached: then `Sink.Resync` ran in that position); `ShutdownDrainIncomplete()` is false exactly then;
* `Shutdown` **never blocks longer than the destroy plus 500 ms plus scheduling**, whatever the sink does (a stuck sink
  makes `ShutdownDrainIncomplete()` true);
* it is idempotent and safe from any goroutine; a concurrent second call waits for the first.

**Not** guaranteed: that the sink is idle once `Shutdown` returned. With a stuck or slow sink the pump goroutine may still
be inside `Sink.Event` and may still receive the events buffered in the hand-off (at most 256 plus the one in flight).
**`Pump.Join(timeout)` returning true is the only point after which no sink call is running or will start**; `Join` is
bounded and returns false on timeout. Called from the sink itself (the pump goroutine) `Shutdown` skips the drain (it
would wait for itself) and `Join` must not be called from there.

`Shutdown` from a dgcore handler thread (the `OnLog` handler) fails with `ErrReentrantDestroy`: it then does **nothing** (it
neither touches the pump nor takes the lock of other Shutdowns, so it cannot deadlock the Shutdown that joins that very
goroutine), and the error is visible through `ShutdownError()` until a real shutdown has completed. This replaces an
earlier design (release before destroy, re-arm after a failed destroy) in which a failing Shutdown could re-arm the pump
behind another Shutdown's release, leaving the delivery goroutine waiting behind a stuck sink forever.
`TestConcurrentShutdownFromAHandlerDoesNotRearmBehindTheOthersRelease` plays that interleaving deterministically with a
stub source (the test was written against the new design; it was not run against the old code).

Tests: responsive sink receives 775 events (3x the channel plus 7) in order before `Shutdown` returns; a stuck sink: Shutdown
returns within 500 ms plus a margin, `Join` times out while stuck, and after the sink recovers `Join` returns true and
the sink never runs again (checked 100 ms later); Shutdown from the sink skips the drain; failed destroy leaves the pump
untouched and a retry works; real core: a slow sink still receives the final registration NONE of a removed account
when `Shutdown` returns (no `Join`), with `ShutdownDrainIncomplete()` false.

### Development guard

`Options.AssertOffUI func()` (nil by default) is called at the entry of every `EngineClient` method of the real adapter
that talks to the core, `Shutdown` included. `PersistenceStatus` and `TLSStatus` never call the core and are **exempt**
(the UI may read them); the exemption is an explicit list in the test. The app wiring sets it in development builds. The test walks
`appengine.EngineClient` by reflection, so a method added to the interface without the guard fails.

### Engine creation fallbacks (`create.go`, port of the Rust policy)

TLS on with the system trust (`tls_trust_mode` SYSTEM, `tls_insecure_skip_verify` never set; an optional extra CA file is
an addition, never a bypass). Database first: a `Storage` error => again without database (`PersistenceStatus`
unavailable with the reason). Within that, TLS: any error except `AlreadyExists`/`Storage` => again without TLS
(`TlsStatus` unavailable with the core's message; verification is never switched off). `AlreadyExists` (a previous engine
of this process still being destroyed) is retried every 50 ms for 5 s, then reported as a presentable "start engine" error.
The data directory is created with mode 0700 (not on Windows). Tests drive the real core with TLS off through a hook so that
no operating-system trust store is read.
`engine.Options.Trust` selects `TrustSystem` (default, the only production mode), `TrustFileOnly` (only the extra CA file) or `TrustOff` (TLS disabled, so the core loads no trust anchor; ignored by a release build), and `TLSStatus` reports unavailable for `TrustOff`.
No test of the module creates a real engine with the system trust or reads the operating-system trust store (the app's real-core test passes `TrustOff`; a guard test enforces it, the env-gated live test against a real server being the one deliberate exception).

### Windows specifics and their status

* **Trust store (`trust.go`, `trust_windows.go`).** The core has no Windows system trust (`dg_tls_trust` SYSTEM is
  unimplemented there), so `Create` reads the current user's ROOT store, writes the certificates plus the optional extra CA
  file as one PEM bundle `tls-windows-roots.pem` next to the database, and switches to `FILE_ONLY` trust on it. The filter
  mirrors `rustls-native-certs` (`windows.rs` with schannel's `valid_uses`), including the **CAPI enhanced key usage**:
  `CertGetEnhancedKeyUsage(ctx, 0, ...)` (two-call size pattern, flags 0; it merges the certificate's extension and the
  **EKU property** an administrator sets on the store entry to disable a root for server authentication). Decision
  (`serverAuthAllowed`, pure, table-tested on every OS): a zero-length answer with last error `CRYPT_E_NOT_FOUND`
  (0x80092004) = all uses allowed; an empty list otherwise = none allowed; a list = allowed iff it contains
  `1.3.6.1.5.5.7.3.1`; a failed query is excluded (Rust unwraps it and panics). Plus time validity (NotBefore <= now <=
  NotAfter). Further hardening: the thread is locked and the last error cleared before the second call (no stale
  error), the context held when the enumeration stops at the 4096 cap is freed (`CertFreeCertificateContext`), and the
  bundle is replaced with a **single rename** (`os.Rename` replaces an existing file on Windows; the temporary file is
  removed on failure; no window without a bundle). **Status: the decision logic, the bundle writer and the failure cleanup
  are executed on macOS; the syscall wrapper (`trust_windows.go`: `syscall.NewLazyDLL("crypt32.dll")`, the store
  enumeration) is compile-checked only (GOOS=windows amd64/arm64) and was never run against a real store.** Deviations
  that remain: a certificate Go's parser rejects is skipped (fewer roots, never more); if the bundle cannot be written
  the engine falls back to SYSTEM trust, which on Windows means the core cannot do TLS and the "no TLS" fallback applies.
* **DNS servers.** The core falls back to a blocking `getaddrinfo` on its engine thread without them (header). The discovery
  (Rust app: `GetAdaptersAddresses`, up to 4 servers, filtered) is provided by `internal/platform/dns`; **it is to be
  wired**: `engine.Options.DNSServers` is documented as "the Windows app wiring must fill it" and `NewOptions`/`SystemDNSServers`
  return none (this package does not import platform packages). An explicit list is read once and not refreshed on network change.
* **MSVC DLL.** The `/DEF:` + `/WHOLEARCHIVE` build (CMake `WHOLE_ARCHIVE` link feature) is written but **not yet built**.
* Foreign-thread callbacks through `syscall.NewCallback`: from reading the Go runtime and purego sources they enter Go
  through `cgocallback` with TLS set up for `needm` (the path for threads Go did not create); nothing was run on Windows.

## What was never exercised

* Success paths of **answer, hold, mute, DTMF, statistics and transfers** need a live peer: only their error paths (unknown
  ids, argument checks) ran against the core. No call has ever been placed to a real peer by the Go binding.
* **Live tests exist** (`engine/livetest`, gated by `DRINGG_IT_SERVER` and credentials) **and were not run**; the suite
  reports them as passing in 0.16 s because they skip.
* **System TLS trust on macOS** (Keychain) is not exercised: every real-core test disables TLS through a hook so that no
  Keychain read happens. The default `Create` path with `TLSTrustSystem` is therefore unrun here.
* A real MyGo window: `internal/spike` proves the hand-off pattern with a stand-in `async.Updater` and the headless
  `ui.Tester`; `Window.Update` on the main loop of an actual window is not exercised (no GUI is launched from this tooling).
* Overflow at the real cap (100 000 events) is exercised in the queue unit tests, and the marker's path through the pump
  with a stub; not end to end with the real core (it would need 100 000 core events).
* That the core's re-reports after `HandleNetworkChange` repair a really lost registration (needs a live peer).

## Evidence (macOS arm64, Go 1.27.4, MyGo 0.10.0, purego 0.11.1)

Core library (`apps/desktop-mygo/scripts/build-core.sh`): `libdringg.dylib` 7.5 MB, `nm -gU` lists exactly the 38 `dg_*`
functions, install name `@rpath/libdringg.dylib`, ad hoc signed.

Commands of the last run (from `apps/desktop-mygo`, through `./scripts/env.sh`):

* `go build ./internal/dgcore/... ./internal/engine/... ./internal/spike/...`: ok. `go vet` of the same and of `./...`: no output.
  `go build ./...` (whole module): ok. `gofmt -l internal/dgcore internal/engine`: empty.
* `DRINGG_REQUIRE_CORE=1 CGO_ENABLED=0 go test -count=1 -timeout 20m ./internal/dgcore/... ./internal/engine/... ./internal/spike/...`
  (full, with the 100 cycles):
  `ok dgcore 116.699s`, `ok engine 12.264s`, `ok engine/livetest 0.160s` (skipped: no `DRINGG_IT_SERVER`), `ok spike 1.419s`.
* `DRINGG_REQUIRE_CORE=1 go test -race -short -count=1 ...` (same packages): dgcore 14.1 s, engine 13.4 s, livetest 1.4 s,
  spike 2.4 s, all ok. The new stub tests (concurrent shutdown, drain, stuck sink, sink-called shutdown, AssertOffUI, start
  guard, destroy options) also passed `-race -count=20`. An earlier non-short `-race` run of dgcore ran the 100 cycles
  in 1 m 44 s.
* `GOOS=windows|linux GOARCH=amd64|arm64 CGO_ENABLED=0`: `go build`, `go vet` of the three package trees and `go test -c`
  of `dgcore` and `engine`: exit 0 for all four targets (compiled, **not executed**).
* Observations of the new tests (real core, null audio, temp DB, no TLS): a slow sink received 3 registration events, the last
  `Unregistered`, with `Shutdown` taking 1.12 s and `ShutdownDrainIncomplete() == false`; `ResyncAfterLoss` on a healthy engine
  read 2 audio devices, 1 saved account, 0 history rows; `DestroyWith(Drain: 3 s)` delivered the 3 events of
  add/remove after the consumer had been held until `dg_engine_destroy` returned.
* Earlier observations that still hold: real `REG_STATE` IN_PROGRESS then FAILED (`503 "Connection refused"`) from the
  core thread and NONE after removal; 59 to 121 log lines at DEBUG from foreign threads; 2 audio devices with null
  audio; `dg_account_add: invalid argument (1): username is required`; a second engine: `already exists (4)`; after
  `Destroy` no event or log line arrives (500 ms observation), stale callbacks 0; 100 create/destroy cycles: goroutines
  2 -> 2, live engines 0, events and log lines seen by the core equal those delivered, about 1 s per cycle.

## Windows checklist (to execute on a real machine before Windows is called verified)

1. MSVC build of `dringg_desktop_shared`; `dumpbin /exports dringg.dll` shows the 38 `dg_*` functions.
2. `dumpbin /dependents dringg.dll`: every runtime DLL it needs resolves on a clean machine (no dev tools installed).
3. `go test ./internal/dgcore ./internal/engine ./internal/spike` with `CGO_ENABLED=0`, `DRINGG_CORE_LIB` pointing at the DLL
   and `DRINGG_REQUIRE_CORE=1`.
4. The 100-cycle create/destroy test while watching the process handle and thread counts (Task Manager / Process Explorer
   or `Get-Process`), not only goroutines.
5. The same tests started from another working directory (the library is found by path / next to the executable).
6. A process that exits with, and without, `Destroy`/`Shutdown` having been called does not hang.
7. A real window with the same `Window.Update` flow as `internal/spike` (core event thread -> delivery goroutine ->
   `Update` -> redraw).
8. **Trust bundle from the store:** `Create` writes `tls-windows-roots.pem` (certificates present, `TlsStatus` available,
   `FILE_ONLY`), and a **TLS registration against a server with a public certificate** succeeds.
9. **A root disabled for server authentication in certmgr** ("Enable only the following purposes" without Server
   Authentication, on a root that is otherwise valid) is **absent** from the bundle, and a server chaining to it is refused.
10. **DNS servers discovered:** the wiring passes `internal/platform/dns`'s result in `Options.DNSServers` (1..4 literals).
11. **SRV lookup works** (a `_sip._tcp`/`_sips._tcp` domain resolves through the core with those servers; no blocking
    `getaddrinfo` fallback).

## Risks and open points

* **MSVC DLL build** unverified: export list via `.def`, CRT (`/MD` is already mandatory), OpenSSL/PJSIP linked statically
  into the DLL; two copies of OpenSSL in one process if the app also links another.
* **Foreign-thread callbacks on Windows** must be executed once on a Windows PC (engine create, registration failure
  event, log lines, 100 cycles) before this ADR is accepted for Windows.
* **Linux:** the `.so` target (version script) was not built (it needs PJSIP/OpenSSL/Opus archives built with `-fPIC`,
  unverified); `scripts/build-core.sh` refuses Linux for now.
* **Packaging:** the library must sit next to the executable (macOS: `Contents/MacOS` or `Frameworks` with `@rpath`) and be
  listed in the installer. **Signing/notarisation:** the dylib is only ad hoc signed locally; a distribution build must sign it
  with the same identity as the app (hardened runtime, library validation). Not done.
* `purego` is a third-party dependency on the critical path; pinned at v0.11.1.
* Go-side handlers must not block: a stuck `OnEvent`/`OnLog` blocks `Destroy`/`DestroyWith`'s join. The adapter's pump removes
  that for the sink (`BeforeJoin` releases the producer), not for a raw `dgcore` consumer.
