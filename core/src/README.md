# core/src — internal layout

Implements `core/include/dringg/dringg.h` over PJSUA2. Threading rules: `docs/architecture/threading-model.md`.

| File | Role |
|---|---|
| `api.hpp` | Boundary helpers: `guard()` (no exception crosses the ABI), `engine_call()`, `read_sized()` / `sized_covers()` (whole-field struct_size handling), `abi_enum_value()` |
| `api_account.cpp` | `dg_account_add/remove/set_registered` |
| `api_call.cpp` | `dg_call_make/answer/hangup/set_hold/set_mute/send_dtmf/get_stats/get_audio_level/transfer` |
| `call_manager.hpp/.cpp` | `CallManager` (engine-thread call model, destination/DTMF validation incl. no URI headers, `SipCall` with state/media/DTMF events, REFER and INVITE/Replaces declined with 603, hold skip derived from negotiated media, single audio focus with automatic hold of the other calls (`focus_on` / `on_confirmed`, `SipCall::sync_device`; test hooks `focused()` / `device_link()`), deferred `pj::Call` deletion via `reap()` with the PJSUA slot sweep (inside PJSUA's incoming-call callback only `collect_graveyard()`, REVIEW-002 S10; test hook `transfer_ticks_in_callback()`), media-thread DTMF path replacing PJSUA's `on_dtmf_event` with a per-slot queue cap and per-call `DtmfLimiter`) |
| `call_transfer.hpp/.cpp` | `CallTransfers` (CORE-030 blind transfer, transferor role): own REFER subscription per call in the call's dialog (`pjsip_xfer_create_uac`, not PJSUA's slot-bound xfer), `DG_EVENT_CALL_TRANSFER` progress from the REFER response and `NOTIFY` sipfrag, bounded `parse_sipfrag_status()`, timeout / hangup-after-success / cleanup in `tick()` (run by `CallManager::reap()`); FIX-004: 401/407 to the REFER left to PJSIP's credential retry, NOTIFY binding module (Event id = REFER CSeq, stale NOTIFYs 481), PROGRESS only on change and capped, no FAILED after an accepted REFER when the call ends |
| `account_manager.hpp/.cpp` | `AccountManager` (engine-thread account model, validation, `SipAccount` with reg-state events, incoming-call hook with the INVITE's push call token, `gateway_call_token()` (PUSH-002); pn-* params via `regConfig.contactUriParams`); CORE-041: `AccountBinding` (IPv4/IPv6 family per account, TCP/TLS always bound to a listener), pure `addrsel::` family rules, re-bind via `pjsua_acc_modify` (outside PJSUA callbacks), one family fallback per attempt for failures without SIP response, specific failure reasons, `PJSIP_EBUSY` retry (250 ms) without FAILED |
| `retry_policy.hpp/.cpp` | Pure registration retry policy (CORE-011): failure classification (401/407/403 no retry), exponential back-off 5 s x2 cap 300 s +/-20 % with injected RNG, Retry-After floor; test hook `set_params_for_testing` |
| `audio_devices.hpp/.cpp` | `AudioDevices` (engine-thread device list cache, selection by (name, driver, ordinal), refresh + `DG_EVENT_AUDIO_DEVICES_CHANGED`, deferred while a device open runs; owns the `SoundDevice`) and the pure helpers in `audio::` (UTF-8 sanitising/truncation, key resolution, default fallback) |
| `audio_open.hpp/.cpp` | `SoundDevice` (CORE-038): opens the real sound device with plain PJMEDIA on its own worker thread (PJSUA only ever has the null device), swaps it onto conference port 0 on the engine thread, `DG_EVENT_AUDIO_STATE` (opening/open/failed/closed/waiting_for_session), idle close, bounded shutdown wait (test hooks `set_shutdown_wait_for_testing`, `abandoned_workers`); CORE-039 app-controlled session gate (`set_session_active`: no open while inactive, detach on deactivation) |
| `api_audio.cpp` | `dg_audio_device_count/get`, `dg_audio_set_devices/get_devices`, `dg_audio_refresh_devices`, `dg_audio_session_set_active` (CORE-039) |
| `storage/database.hpp/.cpp`, `storage/schema.hpp/.cpp`, `storage/persistence.hpp/.cpp` | SQLite (CORE-020, ADR 0004): RAII `Database`/`Statement`/`Transaction` (prepared statements only, WAL, secure_delete, 0600 files tightened only after the checks, owner-thread assertion, `BusyError` / `BusyTimeout`, `ProcessLock`: one engine per database file), `user_version` migration list, and `Persistence` (the engine-owned bundle of database + saved accounts + history + recorder) |
| `saved_accounts.hpp/.cpp` | `SavedAccounts` (CORE-021): non-secret account settings table, validated with `validate.hpp` |
| `call_history.hpp/.cpp` | `HistoryStore` (table, 5000-row retention, paging) and `CallHistoryRecorder` (CORE-022): one row per call derived from the event stream, fed by `Engine::drain_history` outside PJSIP callbacks; rows that find the database locked wait in a bounded in-order queue (100) and are retried by the engine loop (REVIEW-002 S9) |
| `api_storage.cpp` | `dg_saved_account_*`, `dg_history_*` |
| `validate.hpp` | Input validators, incl. the account-settings validators shared by `dg_account_add` and `dg_saved_account_put`, uuid normalisation, `sanitize_text` for peer text (valid UTF-8 kept, otherwise decoded as Windows-1252, control characters stripped, code-point truncation; used by the call events and the history), and PUSH-002 `validate_push_fields` / `push_contact_uri_params` (RFC 8599 REGISTER Contact parameters) / `parse_call_token` (`X-Dringg-Call-Token`) |
| `secure_zero.hpp` | `secure_zero()` / `secure_clear()` for credential hygiene |
| `api_library.cpp` | `dg_abi_version`, `dg_version_string`, `dg_status_string`, `dg_last_error_message` |
| `api_engine.cpp` | `dg_engine_create/destroy/handle_network_change`, one-engine-per-process slot |
| `engine.hpp/.cpp` | `dringg::Engine`: engine thread, `pj::Endpoint`, `run_on_engine`, `post_task` (fire-and-forget, any thread), shutdown order (calls -> accounts -> sound worker -> `libDestroy`, which is skipped if a blocked device open had to be abandoned), PJSUA null device at start, `DG_ASSERT_ENGINE_THREAD`, DNS resolver setup (system resolver on Apple, CORE-041), IPv4 + IPv6 transports per protocol (`create_transports`, missing family tolerated; `transport_id(proto, v6)`, `network_families()`; test hooks `set_transport_families_for_testing` / `set_network_families_for_testing`), `handle_events` (libHandleEvents + resolver results), transport-state hook (TLS 0.0.0.0 guard, TCP/TLS disconnect -> accounts), TCP/TLS keep-alive, network-change recovery (`request_network_change`: debounce, `handleIpChange`, call re-INVITEs retried while another offer/answer is pending, media guard on RTP or RTCP (REVIEW-002 S4/S5); test hook `set_recovery_timings_for_testing`), call-history event queue drained outside PJSIP callbacks (`drain_history`, S9), restore of PJSIP globals at shutdown |
| `trust_store.hpp`, `trust_store_posix.cpp`, `trust_store_apple.cpp` | TLS trust anchors (CORE-013, ADR 0006): PEM normalisation through OpenSSL, Linux bundle discovery, macOS Keychain export with trust settings (`evaluate_ssl_trust_settings`: application-scoped, host-, key-usage- or allowed-error-constrained grants are not anchors, S7), iOS: unsupported (no API to enumerate roots; FILE_ONLY); built into one `CaBuf` bundle by `api_engine.cpp` (S6: an older struct_size with tls_ca_file means FILE_ONLY) |
| `dns_config.hpp/.cpp` | DNS (CORE-014): `dns_servers` parser, system resolver discovery (Apple: libresolv `res_getservers` -> `servers_from_sockaddrs`, CORE-039; Linux: `/etc/resolv.conf`), `/etc/hosts` reader; the engine installs them in PJSIP's async resolver (`Engine::install_dns/install_hosts/refresh_dns`) |
| `system_resolver.hpp/.cpp` | CORE-041: `sysdns::SipResolver`, PJSIP's external resolver on Apple platforms without `dns_servers` (and with a test backend everywhere): SRV via DNS-SD and addresses via `getaddrinfo(AI_ADDRCONFIG)` on helper threads (mDNSResponder: NAT64, VPN/split DNS, no Local Network privacy), bounded to 10 s, specific failure texts, `select_addresses()` (family filter and order, pure); test seam `Engine::set_system_resolver_for_testing` |
| `source_addr.hpp/.cpp` | CORE-041 (VPN field report): module before PJSIP's printer replacing a Via sent-by / Contact host equal to the transport's published address (`pj_gethostip`, possibly a VPN address) with the route source towards the message's destination (`route_source`: UDP connect + getsockname); INFO log of each REGISTER sent (destination, transport, source) and each REGISTER answer; test hook `set_route_lookup_for_testing` |
| `poll_waker.hpp/.cpp` | Loopback socket in PJSIP's ioqueue so a posted command interrupts `libHandleEvents` |
| `event_dispatcher.hpp/.cpp` | Event thread; `dringg::Event` (owned strings) -> `dg_event` (all padding and unused fields zero, S8) |
| `blocking_queue.hpp` | The MPSC queue used for commands and events |
| `error.hpp/.cpp` | Thread-local last error, `fail()`, exception -> `dg_status` mapping |
| `log.hpp/.cpp` | `on_log` sink for core and PJSIP logs, `redact()`, `log::safe::*` (non-allocating composition for noexcept code and catch handlers, R20) |

## Adding an API function (e.g. CORE-002 `dg_account_add`)

1. Put the engine-thread model in its own file (`account_manager.hpp/.cpp`) and the C entry points in
   `api_account.cpp`; add both `.cpp` files to `DRINGG_CORE_SOURCES` in `core/CMakeLists.txt`.
2. Implement each entry point with `engine_call`:
   ```cpp
   DG_API dg_status DG_CALL dg_account_add(dg_engine* e, const dg_account_config* cfg, dg_account_id* out) {
       return engine_call(e, [&](Engine& eng) -> dg_status {
           if (!cfg || !out) return fail(DG_ERR_INVALID_ARG, "config/out_id is NULL");
           const dg_account_config c = read_sized(cfg);   // copy borrowed strings here
           ...                                             // runs on the engine thread
           return DG_OK;
       });
   }
   ```
3. Engine-thread code may throw `pj::Error`; it is mapped to `DG_ERR_SIP`/`DG_ERR_MEDIA` and the
   detail lands in the caller's `dg_last_error_message()`. Use `fail(status, "detail")` for
   expected failures. Start engine-confined functions with `DG_ASSERT_ENGINE_THREAD()`.
4. Report asynchronous outcomes with `eng.post_event(dringg::Event{...})` — never call app code
   from the engine thread. Log with `dringg::log::info(...)`; messages are redacted, but never
   format a password into a log line in the first place.
5. Shutdown work (unregister accounts, bounded wait) goes into `Engine::shutdown_endpoint()`
   before `libDestroy`. Manager objects holding PJSUA2 objects must be destroyed there too.
6. Read ABI enums with `abi_enum_value()` before range-checking them.
