# Testing strategy

Per ADR 0008: doctest for unit tests; real Asterisk/FreeSWITCH containers for integration and interoperability; SIPp for scripted negative cases; sanitizer CMake presets. Nothing in this document is implemented unless the referenced task says so; status of each layer is in `.agent/*.json`.

## Layers

| # | Layer | Tooling | Scope | Runs where | Counts as |
|---|---|---|---|---|---|
| 1 | Unit | doctest (`core/tests`) | pure logic: URI/dial-string, retry policy, redaction, id lifecycle, validation, storage migrations (SQLite temp files), ABI struct handling with null sound device | dev host, CI Linux/macOS/Windows | logic correctness only |
| 2 | Native hardening | CMake presets `asan` (ASan+UBSan), `tsan`; repeated `dg_engine_create`/`destroy` (≥20 cycles, ≥50 in bindings); no callback after destroy; callback lifetime with events in flight; destroy-from-callback refused; ABI mismatch and second-create rejected | same unit binaries under sanitizers | dev host, CI | memory/thread safety evidence for the core |
| 3 | Integration | pytest (stdlib + pytest only) driving `tools/dringg-cli` against `infrastructure/sip-test-server` Asterisk container | register UDP/TCP/TLS, auth failure, calls with RTP counters via `dg_call_get_stats`, hold/mute/DTMF, TLS verify, SRTP, transfer, multi-call, network change | dev host (Docker), CI Linux service container | real-server feature evidence for the core |
| 4 | Interoperability | same suite parametrised by `--server`; matrix in `tests/interoperability` | Asterisk, FreeSWITCH; real providers/PBXs only with owner-supplied accounts | dev host; providers: owner-run or CI secrets | interop evidence per matrix cell |
| 5 | Negative / protocol | SIPp scenarios | malformed messages, unexpected responses, timeouts, forked 18x, BYE races, REFER failure | dev host (Docker) | robustness evidence |
| 6 | Fuzzing | libFuzzer targets (`core/fuzz`) with ASan+UBSan | URI/dial-string (CORE-010), ABI `struct_size` and field content (SEC-005), SIP parsing via SIPp malformed set (SEC-006) | dev host bounded runs; scheduled CI | robustness evidence, duration and exec count recorded |
| 7 | Binding tests | `swift test` (+TSan), `dotnet test`, Gradle instrumented tests, Qt Test | callback lifetime, repeated create/destroy with events in flight, unknown enum tolerance, thread marshalling | Swift/.NET on dev host (macOS dylib); Kotlin on emulator; Qt in Docker | binding correctness (not Windows load path unless run on Windows) |
| 8 | Per-platform app tests | macOS/iOS: XCTest + XCUITest; Windows: xUnit for platform-neutral logic + WinAppDriver or successor for UI; Android: JVM unit + instrumented/Compose UI tests; Linux: Qt Test offscreen | UI state from event stream, secrets stores, URL handlers, notification action mapping, network debounce, end-to-end add account → call 600 → hang up | per platform; limits below | app behaviour on that environment only |
| 9 | Manual checklists | files under each app plus the section below | audio devices, suspend/resume, network switching, notifications, packaging/install | real hardware only | hardware evidence when signed off with date, device, build id |
| 10 | Security & performance | SEC-003 TLS policy tests, SEC-004..006 fuzz, PERF-001/002 | see backlog | dev host / scheduled CI | per task |

### Asterisk test extensions (INFRA-001)

| Ext | Behaviour | Used to assert |
|---|---|---|
| 600 | echo | outgoing call, RTP tx/rx > 0, negotiated codec |
| 601 | playback | one-way audio received |
| 602 | server-side hangup | remote BYE → `DG_CALL_ENDED` reason |
| 603 | call-back | incoming call handling, answer, RTP both ways |
| 604 | busy | 486 mapping |
| 605 | no answer | cancel/timeout path |
| 606 | DTMF | DTMF received event; sent DTMF seen by server |

Accounts 1001–1003 (UDP/TCP/TLS, 1003 SRTP-mandatory). FreeSWITCH mirrors the same accounts/extensions on other ports (INFRA-002).

## What CI runs on each trigger (target state — no remote exists yet, so none of this is currently running)

| Trigger | Jobs | Notes |
|---|---|---|
| Pull request (path-filtered) | Linux: dev + asan/ubsan unit tests; macOS: dev + asan unit tests (core paths only); `actionlint`; binding tests whose paths changed; integration suite (Asterisk service container) when `core/**`, `tools/**`, `tests/**`, `infrastructure/**` change; Windows core compile only when `core/**`/`third_party/**` change | keep macOS/Windows minutes minimal (R-11) |
| Push to main | everything above unconditionally + Windows core build + Android/iOS native build jobs (when scripts exist) + app builds (compile only, per platform) | artifacts retained 14 days |
| Nightly schedule | tsan unit tests, bounded fuzz runs (≥10 min per target), SIPp negative suite, FreeSWITCH + Asterisk interop matrix, dependency scan (SEC-007) | failures open issues; no auto-fix |
| Tag `v*` | release workflow (REL-007): builds all artifacts, SBOM, notices, checksums; creates a **draft** release only | publishing requires owner approval (REL-010) |
| Manual dispatch | long soak (PERF-002), real-provider matrix (secrets-gated) | owner-triggered |

CI cannot execute: WinUI UI tests, physical-device features, Linux desktop audio, GPU/audio hardware. Those stay in the manual layer.

## Evidence required for claims

| Claim | Minimum evidence (all required) |
|---|---|
| "Core feature X works" | unit tests + asan clean + integration test against a real Asterisk container exercising X, results path recorded; features on the engine thread additionally tsan result reported |
| "Interoperates with server S" | matrix cells for S marked PASS with run logs (core commit, server image digest/version, transport, codec, SRTP) produced by real SIP signalling and RTP counters; mocks/stubs/recorded pcaps replayed into a fake do **not** count |
| "App supports platform P" | app built from a tagged commit **on P or its official emulator class**; automated UI test passes against a real server; manual checklist for audio devices, suspend/resume, network switching, notifications signed off on **real hardware for P**. If any item lacks hardware evidence the claim must read `built-unverified` / `simulator-only` / `emulator-only` |
| Windows support | evidence from a Windows machine/VM. CI compile alone never supports a claim (roadmap principle 14) |
| iOS background/incoming-call support | physical device + CallKit (+ PushKit gateway and Apple account for background). Simulator runs support only foreground in-simulator claims |
| Android Telecom/Doze behaviour | physical devices from at least two vendors; emulator shows lifecycle only |
| Linux desktop support | run on a real desktop (X11 and Wayland noted) with real PipeWire or PulseAudio; Docker offscreen runs are build/logic evidence |
| Security claim (e.g. "TLS verified by default") | SEC-003 test passing + review finding closure by tier 3 |
| Fuzz-clean | campaign report with duration and execution count; "no crashes found" is not "secure" |
| Performance budget met | PERF-001 numbers with hardware named |
| Packaging/signing | artifact signed with real credentials and verified on a clean machine (`spctl`, `signtool verify`, `apksigner verify`); unsigned dev builds are not distribution evidence |

### Rule: mocked SIP never counts as interoperability evidence
A fake SIP server, replayed trace, mocked `dg_*` layer or fake event source may be used for unit/UI logic tests (and must be labelled as such in the test name and task result), but never for rows of the interop matrix, platform support claims or release notes. Only a real SIP server (container or provider) exchanging real signalling and RTP counts.

## Manual test checklists (templates; recorded per release candidate with date, device, OS, build id, tester)

| Area | Checks |
|---|---|
| Audio devices | list matches OS; select input/output before and during a call; hot-unplug selected headset falls back with notice; Bluetooth connect/disconnect mid-call; mute truly silences (verify at far end/echo); speaker/earpiece route on mobile; level meters move |
| Suspend/resume | sleep/wake laptop with registration and with active call; re-registration time; no zombie calls; mobile app background/foreground; screen lock during call; Doze (Android) with foreground service on/off |
| Network switching | Wi-Fi → Ethernet/cellular; Wi-Fi off/on; VPN on/off; IP change mid-call (media recovers or ends with clear reason); captive/blocked network → clear registration error; no retry storm on 403 |
| Notifications | incoming call banner with Answer/Decline works; denied permission fallback; do-not-disturb behaviour; notification dismissed when call answered elsewhere/cancelled; lock-screen presentation (mobile); CallKit/Telecom UI hand-off |
| Packaging/install | clean-machine install/uninstall, upgrade over previous, signature/notarisation check, URL handler registration (`sip:`/`tel:`), licence notices present, no debug symbols/secrets, launch-at-login behaviour |
| Accessibility | per A11Y-001 checklist |

## Per-platform test notes

| Platform | Automated | Not automatable on dev host |
|---|---|---|
| macOS | XCTest, XCUITest vs Asterisk container on host (Xcode 27.2 via `DEVELOPER_DIR`) | real headset hot-plug, notarised install |
| iOS | XCTest/XCUITest in simulator | CallKit incoming UI/audio hand-off, PushKit, AVAudioSession interruptions, real network handover |
| Android | JVM tests, instrumented tests on emulator (host via 10.0.2.2) | Telecom/Doze/OEM battery behaviour, Bluetooth, FCM |
| Windows | xUnit on platform-neutral libs (runs on macOS), WinUI/WinAppDriver only on Windows | everything WinUI, toast, WASAPI, Credential Locker, MSIX install |
| Linux | Qt Test offscreen + libsecret/dbus mocks in Docker | tray, notification rendering, PipeWire/PulseAudio hardware, Flatpak/AppImage runtime |

## Test data and hygiene

- Test passwords are generated or taken from `infrastructure/sip-test-server` fixtures; never real credentials; never printed in CI logs (redaction tests enforce).
- Integration tests skip with a clear message when the server is down; skip ≠ pass in evidence tables.
- Flaky tests are quarantined only with a filed task and evidence; no retry-until-green in CI for signalling tests.
