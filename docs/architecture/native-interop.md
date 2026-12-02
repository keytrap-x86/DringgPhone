# Native interop — the C ABI

Authoritative definition: [`core/include/dringg/dringg.h`](../../core/include/dringg/dringg.h).
This document explains the rules; the header wins on any conflict.

## Remote contact presence (additive ABI)

`dg_presence_subscribe(engine, account, destination, out_id)` observes a destination through the user's configured
account, including its domain, route set, transport and authentication. It uses SIP `Event: presence`, PIDF NOTIFY,
and RPID activity when supplied by the server. `dg_presence_unsubscribe(engine, id)` stops monitoring. Subscription IDs
are positive, never reused per engine, and capped at 64 (below PJSIP's buddy limit). Duplicate account/URI pairs return
`ALREADY_EXISTS`. Unsubscribe retires the public ID and mutes callbacks immediately. Failed wire unsubscribe or
native deletion is retried privately on the engine poll loop; pending resources still count against the cap, but
retired destinations do not cause duplicate-subscription errors. Account removal retires all its watchers and returns
`DG_ERR_SIP` while cleanup is pending, keeping the underlying account alive for a later retry. The core lets PJSUA2
detach its private buddy userdata before checking whether native deletion succeeded. Shutdown detaches all callback
targets before unregistering/destroying accounts; `libDestroy` releases any remaining raw native slots.

`DG_EVENT_PRESENCE = 9` carries the account, completed `remote_uri`, SIP response code/reason, plus `presence_id`
(int32 at offset 88) and `presence_state` (int32 at offset 92), extending the previous 88-byte `dg_event` to 96 bytes on 64-bit targets
without changing prior offsets. Readers check `struct_size` for both appended fields. Values are Unknown=0,
Available=1, Busy=2, Away=3, Offline=4, Ringing=5, InCall=6 (5 and 6 appended later: bindings map values they do not
know to their unknown/unrecognized case). Unknown is initial/unavailable/denied/unsupported/terminated; Offline requires
a current remote PIDF closed status.

Ringing/InCall (for a directed pickup of a colleague's ringing call): PJSIP's RPID parser only knows `busy` and `away`,
so the core also reads the PIDF of each received NOTIFY itself (XML parse, never a text search) and refines an open
status when `<person><activities>` contains `<on-the-phone/>` (RFC 4480, any namespace prefix): Ringing when the note
is exactly `Ringing` (case-insensitive, trimmed), InCall for any other note. Asterisk (res_pjsip `presence_xml.c`,
verified on the Asterisk 20 test server) sends the same open + `on-the-phone` body for ringing, in a call, on hold and
dialling out; only the note differs (`Ringing`, `On the phone`, `On hold`), so the ringing text is the only free-text
match and is limited to that documented string. An extension in a call with a second call ringing (call waiting) is
reported `Ringing`. Idle is `Ready` without an activity (Available); an unregistered extension is closed with
`Unavailable` (Offline). Asterisk's older chan_sip nests a generic `<busy/>` under `<person><status><activities>`
(from its format strings; not captured live): busy gives Ringing / InCall only with exactly `Ringing` /
`On the phone` / `On hold`, otherwise the state is unchanged. Without the activity, with an unparseable or non-PIDF body, or a closed status, the mapping is
the one above; the note stays in `reason`. The NOTIFY facts are reset with every NOTIFY, subscription loss and network
change. RFC 4235 dialog-info (`Event: dialog`) is not used. Local registration never manufactures a remote presence state. Apps ignore late
events for released IDs and clear states when their account or contact subscription changes. Every reported network
change invalidates cached presence immediately, including changes between two online interfaces; only a fresh NOTIFY
can restore a known state. PJSIP manages protocol refresh/retry. The implementation does not assume a particular PBX
or a hosted presence service.

## Shape

- **One opaque handle** (`dg_engine*`). Accounts and calls are `int32_t` ids, not pointers, so a
  stale id is a `DG_ERR_NOT_FOUND`, never a use-after-free. Call ids are never reused within an
  engine lifetime; they are core-assigned and are *not* PJSIP call slots.
- **POD structs, size-prefixed.** Every struct begins with `struct_size`. The core reads
  `min(struct_size, sizeof(known))` and zero-fills the rest. New fields are appended only;
  existing fields are never reordered, resized or repurposed.
- **Struct evolution (REVIEW-002 S8).** Two further rules make "append only" safe in both
  directions:
  1. *A new field starts at or after the previous version's `sizeof`.* Otherwise it would land in
     bytes an older core already reported as covered by `struct_size` (an older core's 80-byte
     `dg_event` would "contain" a field it never set).
  2. *Structs never end with implicit padding.* If a version's last field leaves tail padding, an
     `int32_t reservedN` field is added in the same version to fill it (zero on output, ignored on
     input; `dg_saved_account.reserved0` is the pattern), so rule 1 can always be met.
  `core/tests/test_abi_layout.cpp` checks both at compile time: per struct, `sizeof` equals the end
  of its last named field, and the offset of every field and every `sizeof` is pinned as the
  "version 1" baseline (64-bit). Reordering, resizing or reusing padding fails to compile; an
  append updates the table (new `sizeof`, new field offset >= the old `sizeof`). Version 1
  sizes (LP64/LLP64): `dg_event` 80, `dg_engine_config` 112, `dg_account_config` 88,
  `dg_call_stats` 40, `dg_audio_device` 184, `dg_saved_account` 984, `dg_history_entry` 904; none
  has tail padding. History note: `dg_event.audio_state` (offset 76) was appended into the tail
  padding of the `transfer_state` version (sizeof 80 then as now) before this rule existed. No
  core of that layout was ever released (there is no release yet), so this is accepted as part of
  version 1 rather than fixed; from now on the core passes every `dg_event` with all padding and
  unused fields explicitly zeroed (`memset`), so a field read beyond what a core set is 0.

  Additive versions since the version 1 baseline (`DG_ABI_VERSION` stays 1; each row is a new block in
  `test_abi_layout.cpp`, old rows are never edited):

  | Change | Struct / symbol | Offset (64-bit) | Size | New sizeof | Older callers get |
  |---|---|---|---|---|---|
  | CORE-039 | `dg_engine_config.audio_session_mode` (`int32_t`, enum `dg_audio_session_mode`: `DG_AUDIO_SESSION_AUTOMATIC = 0`, `DG_AUDIO_SESSION_APP_CONTROLLED = 1`) | 112 | 4 | 120 | AUTOMATIC (`struct_size` 112 does not cover it) |
  | CORE-039 | `dg_engine_config.reserved0` (`int32_t`, fills the tail padding; always 0, ignored) | 116 | 4 | 120 | - |
  | CORE-039 | `dg_audio_state` value `DG_AUDIO_STATE_WAITING_FOR_SESSION = 5` | - | - | - | never sent unless APP_CONTROLLED is set |
  | CORE-039 | function `dg_status dg_audio_session_set_active(dg_engine*, int32_t active)` | - | - | - | - |
  | PUSH-002 | `dg_event.push_token` (`const char *`, lower-case UUID from the INVITE's `X-Dringg-Call-Token`, `DG_EVENT_CALL_STATE` of incoming calls only) | 80 | 8 | 88 | NULL / not read (`struct_size` 80 does not cover it) |
  | PUSH-002 | `dg_account_config.push_provider` (`const char *`, RFC 8599 `pn-provider`) | 88 | 8 | 112 | no push parameters (`struct_size` 88 does not cover them) |
  | PUSH-002 | `dg_account_config.push_param` (`const char *`, `pn-param`, optional) | 96 | 8 | 112 | - |
  | PUSH-002 | `dg_account_config.push_prid` (`const char *`, `pn-prid`) | 104 | 8 | 112 | - |

  Binding authors: a binding that declares `dg_engine_config` by hand (Rust `dringg-sys`, C#) keeps working with its
  112-byte struct (AUTOMATIC); to offer the iOS mode it appends the two `int32_t` fields and sets `struct_size` to 120.
  Swift (Clang module over the header) gets them automatically, zero-initialised.
  PUSH-002: a hand-declared `dg_event` (80 bytes) keeps working: the core passes its own 88-byte struct and
  `struct_size`, the older binding never reads the tail; a hand-declared 88-byte `dg_account_config` gets no push
  parameters. Both appended blocks are pointers, so neither struct has tail padding (no `reservedN` needed).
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
level meters, codec priority, ICE/TURN per-account config.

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

Implemented (CORE-039): app-controlled audio session for iOS CallKit - appended `dg_engine_config.audio_session_mode`
(+ `reserved0`), `dg_audio_session_set_active`, `DG_AUDIO_STATE_WAITING_FOR_SESSION`; see `media-engine.md` section 6b
and `mobile-lifecycle.md` section 1.1.

Implemented (PUSH-002): push gateway support (ADR 0014) - the appended `dg_account_config.push_provider/push_param/push_prid`
(RFC 8599 parameters added to the Contact URI of every REGISTER, strictly validated) and the appended
`dg_event.push_token` (the gateway's call token of an incoming INVITE). Why an event field and not a getter
(`dg_call_get_push_token(engine, call, buf, len)`): the token is needed at the very moment the app reports the
INCOMING call to CallKit, which happens inside the event callback; a field travels with that event, needs no blocking
engine round-trip from the event thread, cannot race with the call ending (a getter after ENDED would be
`DG_ERR_NOT_FOUND`), and costs one pointer that older bindings never read. Details: `sip-engine.md` sections 3 and 7,
`mobile-lifecycle.md` "Gateway contract for the app".

Implemented (CORE-030): blind transfer (transferor) - `dg_call_transfer`, `DG_EVENT_CALL_TRANSFER` and the appended `dg_event.transfer_state` (read it only when `struct_size` covers it); see `sip-engine.md` section 9.2.
