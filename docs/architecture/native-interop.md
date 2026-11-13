# Native interop — the C ABI

Authoritative definition: [`core/include/dringg/dringg.h`](../../core/include/dringg/dringg.h).
This document explains the rules; the header wins on any conflict.

## Shape

- **One opaque handle** (`dg_engine*`). Accounts and calls are `int32_t` ids, not pointers, so a
  stale id is a `DG_ERR_NOT_FOUND`, never a use-after-free. Call ids are never reused within an
  engine lifetime; they are core-assigned and are *not* PJSIP call slots.
- **POD structs, size-prefixed.** Every struct begins with `struct_size`. The core reads
  `min(struct_size, sizeof(known))` and zero-fills the rest. New fields are appended only;
  existing fields are never reordered, resized or repurposed.
- **Enums are `int32_t`-sized**, values are never renumbered; unknown values from a newer core must
  be tolerated by bindings (treat as "unknown").
- **Strings**: UTF-8, NUL-terminated. Inputs are borrowed for the call. Event strings are valid only
  during the callback. Functions returning `const char*` return static or thread-local storage.
- **Errors**: every fallible function returns `dg_status`. Detail text is available through
  `dg_last_error_message()` (thread-local). C++ exceptions are caught at the boundary and mapped
  (`pj::Error` → `DG_ERR_SIP`/`DG_ERR_MEDIA`, `std::bad_alloc` and others → `DG_ERR_INTERNAL`) and logged.
- **Versioning**: `dg_engine_config.abi_version` must equal `DG_ABI_VERSION`, else
  `DG_ERR_ABI_MISMATCH`. Additive changes do not bump the version; breaking changes do and require an ADR.

## Ownership and lifetime

| Object | Created by | Destroyed by | Notes |
|---|---|---|---|
| `dg_engine` | `dg_engine_create` | `dg_engine_destroy` | One per process. Destroy joins all core threads; no callback fires after it returns. |
| Account | `dg_account_add` | `dg_account_remove` / engine destroy | Password copied into core memory, zeroed on removal. |
| Call | `dg_call_make` or incoming INVITE | Core, when `DG_CALL_ENDED` has been delivered | After the ENDED event every function returns `DG_ERR_NOT_FOUND` for that id. |
| `user_data` | App | App | Must outlive the engine. Bindings pin/retain it for the engine lifetime. |
| Event payload | Core | Core | Copy anything needed before returning from the callback. |

## Callback contract

- `on_event` runs on the core **event thread**, serially, in occurrence order.
- It may call any `dg_*` function except `dg_engine_destroy`.
- It must not block for long (it delays later events, not SIP processing).
- `on_log` may run on any thread, concurrently.

## Binding guidance

| Platform | Mechanism | Event marshalling | Callback lifetime |
|---|---|---|---|
| C# | `[LibraryImport]` source-generated P/Invoke, `[UnmanagedCallersOnly]` static callback | `DispatcherQueue.TryEnqueue` | `GCHandle` to the engine wrapper passed as `user_data`, freed after destroy returns |
| Swift | Clang module map over `dringg.h` | `AsyncStream<Event>` consumed on `@MainActor` | `Unmanaged.passRetained(self)` as `user_data`, released after destroy |
| Kotlin | Hand-written JNI shim (`bindings/kotlin/jni`) | `SharedFlow`, collected on `Dispatchers.Main` | Global ref to listener; event thread attached to the JVM once as daemon |
| Qt | Header-only C++ RAII wrapper | `QMetaObject::invokeMethod(..., Qt::QueuedConnection)` | Wrapper object owns the engine |

Bindings copy event data into platform value types inside the callback and never retain pointers.

## Planned additive surface (not yet in the header)

Added by backlog tasks as each is implemented and tested — never declared before it works:
attended transfer, conference bridge,
level meters, codec priority, ICE/TURN per-account config,
push-token registration hooks.

Implemented (CORE-034): audio devices - `dg_audio_device_count/get`, `dg_audio_set_devices/get_devices`,
`dg_audio_refresh_devices` and `DG_EVENT_AUDIO_DEVICES_CHANGED`. Ids are list indices, valid until the next
change event; the core remembers a selection by (name, driver). See `media-engine.md` section 6.

Implemented (CORE-020..022): persistence in SQLite (ADR 0004), opt-in through the appended
`dg_engine_config.db_path`. Saved account settings without secrets: `dg_saved_account` plus
`dg_saved_account_put/count/get/delete` (they never create live accounts; the app adds the account itself
with the password from the OS keystore and the optional appended `dg_account_config.uuid`). Call history:
the core records one row per ended call by itself; `dg_history_entry`, `dg_history_count/get/delete/clear`
(newest first, paged by offset) and `DG_EVENT_HISTORY_CHANGED` (= 7). Output structs are copied out like
`dg_audio_device_get`; a database that is corrupt or newer than the core fails `dg_engine_create` with
`DG_ERR_STORAGE`.

Implemented (CORE-030): blind transfer (transferor) - `dg_call_transfer`, `DG_EVENT_CALL_TRANSFER` and the appended `dg_event.transfer_state` (read it only when `struct_size` covers it); see `sip-engine.md` section 9.2.
