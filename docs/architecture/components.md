# Components

Design document. Nothing here asserts that a module is implemented or tested. Sources of truth:
`core/include/dringg/dringg.h`, `overview.md`, `native-interop.md`, `threading-model.md`, ADRs 0001-0009.
Module names follow `overview.md`; where a module is only implied there (command queue, MediaController,
validation) its boundaries below are design intent, not a decided class layout.

## 1. Core (`dringg_core`, C++20, statically linked with PJSIP per ADR 0001)

| Module | Responsibility | Public surface | Owner thread | Depends on | Must not |
|---|---|---|---|---|---|
| **C ABI layer** | Translate `dg_*` calls into commands; catch every C++ exception and map to `dg_status`; set thread-local `dg_last_error_message`; copy-in borrowed strings; honour `struct_size` | `dringg.h` only | Caller thread (posts, then waits) | Engine, Validation | Expose PJSIP/C++ types; let an exception escape; retain caller pointers after return |
| **Engine** | Process-singleton lifecycle (ADR 0009); owns the `pj::Endpoint`, transports, engine thread; shutdown order per `threading-model.md` rule 5 | `dg_engine_create/destroy/handle_network_change` | Engine thread (created/destroyed on it) | Command queue, EventDispatcher, AccountManager, CallManager, MediaController, Storage, Log | Run a second engine; be destroyed from event/log callback; hold app callbacks while on the engine thread |
| **Command queue** | MPSC FIFO (mutex + condvar) of tasks from caller threads to the engine thread; returns each task's `dg_status` to the blocked caller; wakes the poll loop | internal | Producers: any caller thread; consumer: engine thread | Engine | Block the engine thread; execute commands on caller threads; accept tasks after shutdown began |
| **EventDispatcher** | Unbounded MPSC FIFO of `dg_event`; event thread invokes `on_event` serially in occurrence order; deep-copies strings into the event for callback lifetime | internal; delivers `dg_event` | Event thread (pops); engine thread (pushes) | Engine | Touch PJSIP; call `on_event` inline from the engine thread; reorder events; call back after destroy returns |
| **AccountManager** | Map `dg_account_config` to PJSUA2 `AccountConfig`; registration state machine and retry policy; id allocation; zero passwords on removal | `dg_account_add/remove/set_registered`; emits `DG_EVENT_REG_STATE` | Engine thread (no lock) | Engine, EventDispatcher, Validation, Storage (non-secret fields) | Write passwords to disk or logs; return PJSIP account ids; talk to OS keychains |
| **CallManager** | Call model and state machine (PJSIP invite state to `dg_call_state`); core-assigned never-reused call ids; hold, mute, DTMF, stats; later transfer and conference (planned surface) | `dg_call_make/answer/hangup/set_hold/set_mute/send_dtmf/get_stats`; emits `DG_EVENT_CALL_STATE/CALL_MEDIA/DTMF` | Engine thread | AccountManager, MediaController, EventDispatcher, Validation, Storage (history) | Reuse a call id; accept commands for an id after `DG_CALL_ENDED` (`DG_ERR_NOT_FOUND`); expose PJSIP call slots |
| **MediaController** | Audio device selection, conference-bridge wiring, codec priority, echo-cancel and SRTP media policy, level meters, null-audio mode; see `media-engine.md` | Today: `dg_engine_config.null_audio`, `dg_call_set_mute`. Planned: device enumeration/selection/hot-plug events, level meters, codec priority | Engine thread (polls levels on a timer) | Engine, CallManager | Run code in the audio callback; own OS audio-session activation (the app does, then tells the core) |
| **Storage (SQLite)** | Persist non-secret account settings, call history, preferences at an app-supplied path (ADR 0004); schema + migrations (`core/src/storage/`, `saved_accounts.*`, `call_history.*`) | `dg_saved_account_*`, `dg_history_*`, `DG_EVENT_HISTORY_CHANGED`; opt-in via `dg_engine_config.db_path` | Engine thread only (decided; queries are small, no storage thread; debug-asserted) | SQLite | Store passwords or tokens; open a path the app did not supply; run schema changes without a migration; touch SQLite from another thread |
| **Log + redaction** | Level filtering, single redaction point, delivery to `dg_log_cb`; PJSIP log bridged into the same sink | `dg_engine_config.on_log/log_level` | Any core thread; sink must be thread-safe | none | Emit passwords, `Authorization`/`Proxy-Authorization` values, digest responses, SRTP keys, push tokens; block on the sink |
| **URI / input validation** | Validate and normalise destinations, hosts, digits, display strings before they reach PJSIP or Storage; see `security.md` | internal | Caller thread (ABI layer) and engine thread | none | Rely on the UI for validation; silently truncate; log rejected raw input unredacted |

### Cross-cutting rules (from existing docs)

| Rule | Source |
|---|---|
| Model state is engine-thread-confined; no locks | `threading-model.md` rule 1 |
| Commands are synchronous to the caller, asynchronous to the network | rule 2 |
| Engine thread never blocks on app code | rule 4 |
| Exactly two queues exist (commands, events) | rule 6 |
| No core/app code runs in the audio callback | rule 7 |
| Additive ABI changes only without version bump | `native-interop.md` |

## 2. Bindings (`bindings/`, thin, no logic)

| Binding | Mechanism | Event marshalling | Owns | Must not |
|---|---|---|---|---|
| C# | `[LibraryImport]`, `[UnmanagedCallersOnly]` callback | `DispatcherQueue.TryEnqueue` | `GCHandle` for `user_data` | Throw from the callback; keep event pointers |
| Swift | Clang module map over `dringg.h` | `AsyncStream<Event>` consumed on `@MainActor` | `Unmanaged.passRetained` for `user_data` | Hold `dg_event` pointers; call destroy from the callback |
| Kotlin | Hand-written JNI shim (`bindings/kotlin/jni`) | `SharedFlow` on `Dispatchers.Main` | Global ref to listener; JVM attach of event thread | Let PJSIP threads call Java; leak local refs on the event thread |
| Qt | Header-only C++ RAII wrapper | `QMetaObject::invokeMethod(..., Qt::QueuedConnection)` | The engine handle (RAII) | Use blocking connections to the UI thread |

All bindings: copy event data into platform value types inside the callback; tolerate unknown enum values;
keep `user_data` alive until `dg_engine_destroy` returns.

## 3. Apps

| App | UI stack | App-owned responsibilities (never in core) |
|---|---|---|
| Windows | C#/.NET 10/WinUI 3 | Credential Locker, toast notifications, tray, audio route UI, network-change detection |
| macOS | Swift/SwiftUI | Keychain, notifications, menu bar, CoreAudio device UI |
| iOS | Swift/SwiftUI | Keychain, CallKit, PushKit, AVAudioSession |
| Android | Kotlin/Compose | Keystore-backed storage, Telecom, foreground service, FCM |
| Linux | C++/Qt 6 | libsecret, desktop notifications, tray, audio device UI |

Detail per platform: `platform-integrations.md`, `mobile-lifecycle.md`. Apps must not talk to PJSIP or
re-implement call logic (`overview.md`).

## Dependency direction

`App -> binding -> C ABI -> {Engine, AccountManager, CallManager, MediaController, Storage, Log, Validation} -> PJSIP/SQLite/OpenSSL`.
No upward references; the core reaches the app only through `on_event` and `on_log`.

## Command and event paths

| Path | Steps |
|---|---|
| Command | App thread -> binding -> `dg_*` -> Validation -> Command queue -> engine thread runs PJSUA2 call -> `dg_status` returned to the blocked caller |
| Network outcome | PJSIP callback (engine thread) -> model update in AccountManager/CallManager -> EventDispatcher push -> event thread -> `on_event` -> binding -> UI thread |
| Log | Any core thread or PJSIP log callback -> redaction -> `on_log` (thread-safe, fast) |
| Persistence | App call `dg_saved_account_put` / `dg_history_*` -> engine thread -> Storage; call history: `Engine::post_event` hands every call event to the recorder on the engine thread, which writes the row when the call ends and queues `DG_EVENT_HISTORY_CHANGED` |

## ABI surface to module map

| ABI function group | Module that executes it |
|---|---|
| `dg_abi_version`, `dg_version_string`, `dg_status_string`, `dg_last_error_message` | C ABI layer (no engine round-trip) |
| `dg_engine_create`, `dg_engine_destroy`, `dg_engine_handle_network_change` | Engine |
| `dg_account_add`, `dg_account_remove`, `dg_account_set_registered` | AccountManager |
| `dg_call_make`, `_answer`, `_hangup`, `_set_hold`, `_set_mute`, `_send_dtmf`, `_get_stats` | CallManager (`_set_mute` also touches MediaController) |

## Failure containment

| Failure | Contained by | Result |
|---|---|---|
| `pj::Error` | C ABI layer | `DG_ERR_SIP` or `DG_ERR_MEDIA`, logged |
| `std::bad_alloc`, other exceptions | C ABI layer | `DG_ERR_INTERNAL`, logged |
| Stale account/call id | Managers' id maps | `DG_ERR_NOT_FOUND` |
| Second engine | Engine | `DG_ERR_ALREADY_EXISTS` |
| Command during shutdown | Command queue | `DG_ERR_INVALID_STATE` (design intent) |

## Open questions

| ID | Question |
|---|---|
| C-1 | Resolved (CORE-020): all SQLite access runs on the engine thread; no storage thread, ADR 0003 unchanged. |
| C-2 | Is the command queue bounded, and what status does a caller receive on overflow? |
| C-3 | Where does redaction run relative to the PJSIP log callback (inside the core sink only, or also a pre-filter on PJSIP log level)? |
| C-4 | Resolved (CORE-022): an event subscriber, `CallHistoryRecorder`, fed from `Engine::post_event`; CallManager knows nothing about history. |
| C-5 | The ABI hook through which the app tells the core that the OS audio session is active (referenced as M9 in `threading-model.md`) is not yet defined. |
