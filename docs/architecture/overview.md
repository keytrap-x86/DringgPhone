# Architecture overview

DringgPhone is a universal SIP softphone: one shared native core, five native apps.

```
┌──────────┬──────────┬──────────┬───────────────┬──────────┐
│ Windows  │  macOS   │   iOS    │    Android    │  Linux   │
│ WinUI 3  │ SwiftUI  │ SwiftUI  │ Jetpack Comp. │  Qt 6    │   UI, OS integration,
│ C#/.NET10│  Swift   │  Swift   │    Kotlin     │   C++    │   secrets, lifecycle
├──────────┼──────────┴──────────┼───────────────┼──────────┤
│ P/Invoke │  Swift C interop    │  JNI shim     │ C++ RAII │   bindings/ (thin, no logic)
╞══════════╧═════════════════════╧═══════════════╧══════════╡
│              C ABI  — core/include/dringg/dringg.h        │   the only boundary
├───────────────────────────────────────────────────────────┤
│  dringg_core (C++20)                                      │
│   Engine · AccountManager · CallManager · EventDispatcher │   SIP/call/media policy,
│   Storage (SQLite) · Log redaction · URI validation       │   persistence of non-secrets
├───────────────────────────────────────────────────────────┤
│  PJSIP 2.17 (PJSUA2) · Opus · OpenSSL 3 · libsrtp · SQLite│
└───────────────────────────────────────────────────────────┘
```

## Responsibilities

| Layer | Owns | Must not |
|---|---|---|
| Core | SIP registration, call state machine, media sessions, codec/SRTP/ICE policy, retry/keep-alive policy, call history and settings persistence, input validation, log redaction | Know about any UI toolkit, OS notification API, keychain, or app lifecycle |
| Bindings | Mechanical translation of the C ABI into the platform language; marshalling events to a platform-idiomatic stream | Contain business logic or state beyond handle lifetime |
| Apps | UI, credential storage (Keychain / Credential Locker / Keystore / libsecret), notifications, CallKit / Telecom, audio session/route policy, network-change detection, push, packaging | Re-implement SIP/call logic or talk to PJSIP directly |

## Key decisions (see `decisions/`)

| ADR | Decision |
|---|---|
| 0001 | PJSIP 2.17 via PJSUA2, built from a pinned source tarball, statically linked into the core |
| 0002 | Stable C ABI: opaque engine handle, integer ids, size-prefixed POD structs, UTF-8 |
| 0003 | Single engine thread owns all PJSIP calls; separate event thread delivers callbacks |
| 0004 | Core persists non-secret data in SQLite; secrets live only in platform secure storage and core memory |
| 0005 | GPL-3.0-or-later; App Store distribution conflict is an open decision |
| 0006 | TLS/SRTP crypto: OpenSSL 3 on all platforms for the first release |
| 0007 | Mobile incoming calls: push gateway is optional and out of the core; limitations documented |
| 0008 | Tests: doctest for unit tests; real Asterisk/FreeSWITCH containers for integration |
| 0009 | One engine per process (PJSIP is a process singleton) |

## Data flow

Command: UI → binding → `dg_*` function → engine thread executes on PJSUA2 → returns `dg_status`.

Event: PJSIP callback (engine thread) → core updates its model → `dg_event` queued → event thread
invokes `on_event` → binding marshals to UI thread → UI state updates.

The UI never polls for call/registration state; it is a projection of the event stream. Snapshot
getters exist only for statistics (`dg_call_get_stats`).

## Repository layout

As proposed in the brief, with two additions: `third_party/` (dependency pins, PJSIP `config_site.h`;
build outputs are git-ignored) and `tools/` (the `dringg-cli` headless harness used by integration tests).
