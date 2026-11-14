# Task backlog — M0–M4 (core, infrastructure, vertical slice)

Platform, interop, hardening and release tasks (M5–M12): `task-backlog-platforms.md`.
Live status is in `.agent/*.json`; this file is the specification of each task.

Conventions: `agent_tier` 1 = low-cost (haiku/sonnet), 2 = strong reasoning (opus), 3 = independent
verification. Every task implicitly forbids: files outside `allowed_paths`, new dependencies,
unrelated refactoring, editing `core/include/dringg/dringg.h` unless listed. Every core task's
validation implicitly includes `cmake --preset dev && cmake --build --preset dev && ctest --preset dev`
and the same for `asan`.

```yaml
- id: BUILD-001
  title: Pinned PJSIP host build script
  milestone: M0
  priority: high
  dependencies: []
  scope: [Download pinned tarball with sha256 check, apply config_site.h, build with OpenSSL+Opus, install to third_party/install/<triple>]
  allowed_paths: [scripts/build-pjsip.sh, third_party/**]
  acceptance_criteria: [Script exits 0 on macOS arm64, libpjproject.pc present, OpenSSL and Opus detected by configure]
  validation: [./scripts/build-pjsip.sh]
  agent_tier: 0
  estimated_complexity: low

- id: BUILD-002
  title: Release build configuration of PJSIP (assertions)
  milestone: M11
  priority: high
  dependencies: [BUILD-001]
  scope: [PJSIP is built without NDEBUG so pj_assert aborts the process on any reachable assertion, Decide assertions on or off for release builds and document it in an ADR, Run the full suites against the chosen configuration]
  allowed_paths: [scripts/build-pjsip.sh, third_party/config_site.h, docs/architecture/decisions/0012-pjsip-release-build.md]
  acceptance_criteria: [ADR records the decision and its risk trade-off, dev and release configurations both pass unit and integration suites]
  validation: [scripts/test-core.sh, tests/integration/run.sh]
  agent_tier: 2
  estimated_complexity: medium

- id: INFRA-001
  title: Asterisk SIP test server container
  milestone: M0
  priority: high
  dependencies: []
  scope: [Asterisk with endpoints 1001-1003, UDP/TCP/TLS, SRTP endpoint, test dialplan 600-606, up/down/smoke scripts]
  allowed_paths: [infrastructure/sip-test-server/**]
  acceptance_criteria: [SIPp register succeeds, wrong password rejected, call to 600 answered and cleared]
  validation: [infrastructure/sip-test-server/up.sh, infrastructure/sip-test-server/smoke-test.sh]
  agent_tier: 1
  estimated_complexity: medium

- id: CORE-001
  title: Engine foundation (threads, queues, endpoint lifecycle, logging, redaction)
  milestone: M1
  priority: high
  dependencies: [BUILD-001]
  scope: [CMake + presets, engine thread and command queue, event thread, PJSUA2 endpoint init/shutdown, log routing with credential redaction, dg_engine_* and library functions]
  allowed_paths: [CMakeLists.txt, CMakePresets.json, core/CMakeLists.txt, core/src/**, core/tests/**]
  acceptance_criteria: [Create/destroy x20 clean, second create rejected, ABI mismatch rejected, no callback after destroy, redaction unit tests, ASan/UBSan clean, TSan result reported]
  validation: [dev, asan and tsan presets]
  agent_tier: 2
  estimated_complexity: high

- id: CORE-002
  title: Account management and registration
  milestone: M2
  priority: high
  dependencies: [CORE-001]
  scope: [dg_account_add/remove/set_registered, AccountConfig mapping (transport, auth, proxy, SRTP mode, TLS verify), DG_EVENT_REG_STATE emission, password zeroisation, input validation]
  allowed_paths: [core/src/account_manager.*, core/src/c_api_account.cpp, core/tests/account_*.cpp, core/CMakeLists.txt]
  acceptance_criteria: [Unit tests for validation and id lifecycle, registration to unreachable server yields REG_FAILED event, password never appears in captured logs at TRACE]
  validation: [presets, plus manual register vs Asterisk if INFRA-001 is up]
  agent_tier: 1
  estimated_complexity: medium

- id: CORE-003
  title: Call management and media wiring
  milestone: M3
  priority: high
  dependencies: [CORE-002]
  scope: [dg_call_make/answer/hangup/set_hold/set_mute/send_dtmf/get_stats, incoming call handling, call state mapping, conference-bridge wiring to sound device or null device, DG_EVENT_CALL_STATE/CALL_MEDIA/DTMF, stable non-reused call ids]
  allowed_paths: [core/src/call_manager.*, core/src/c_api_call.cpp, core/tests/call_*.cpp, core/CMakeLists.txt]
  acceptance_criteria: [Unit tests for id lifecycle and argument validation, call to unreachable destination ends with ENDED event, operations on dead ids return NOT_FOUND, DTMF digit validation]
  validation: [presets]
  agent_tier: 2
  estimated_complexity: high

- id: TOOL-001
  title: dringg-cli headless harness
  milestone: M3
  priority: high
  dependencies: [CORE-003]
  scope: [Line-oriented CLI over the C ABI only, reads commands from stdin, prints one JSON object per event/result to stdout, password via env var only]
  allowed_paths: [tools/dringg-cli/**, CMakeLists.txt]
  acceptance_criteria: [Scriptable register/call/answer/hangup/hold/mute/dtmf/stats/quit, exits 0 on quit, non-zero on engine error, never echoes the password]
  validation: [presets, manual session vs Asterisk]
  agent_tier: 1
  estimated_complexity: low

- id: IT-001
  title: Registration integration tests vs Asterisk
  milestone: M2
  priority: high
  dependencies: [TOOL-001, INFRA-001]
  scope: [pytest (stdlib + pytest only) driving dringg-cli, register OK over UDP and TCP, wrong password -> REG_FAILED 401/403, unregister, re-register]
  allowed_paths: [tests/integration/**]
  acceptance_criteria: [All tests pass against the running container, tests skip with a clear message if the server is down, server-side verification via asterisk -rx where applicable]
  validation: [python3 -m pytest tests/integration -k registration]
  agent_tier: 1
  estimated_complexity: medium

- id: IT-002
  title: Call and RTP integration tests vs Asterisk
  milestone: M3
  priority: high
  dependencies: [IT-001]
  scope: [Outgoing call to echo 600 with rx/tx packet counts > 0, server-side hangup 602, busy 604, cancel on 605, incoming call via callback 603 answered with RTP both ways]
  allowed_paths: [tests/integration/**]
  acceptance_criteria: [All scenarios pass, RTP asserted via dg_call_get_stats, codec asserted]
  validation: [python3 -m pytest tests/integration -k call]
  agent_tier: 1
  estimated_complexity: medium

- id: IT-003
  title: TLS and SRTP integration tests
  milestone: M3
  priority: high
  dependencies: [IT-002]
  scope: [Register over TLS with CA bundle verification on, verification failure with wrong CA, SRTP-mandatory call on endpoint 1003 reports srtp_active, SRTP-mandatory to RTP-only endpoint fails cleanly]
  allowed_paths: [tests/integration/**]
  acceptance_criteria: [All pass, negative cases assert the failure reason]
  validation: [python3 -m pytest tests/integration -k "tls or srtp"]
  agent_tier: 1
  estimated_complexity: medium

- id: IT-004
  title: Hold, mute and DTMF integration tests
  milestone: M3
  priority: medium
  dependencies: [IT-002]
  scope: [Hold stops tx and reports LOCAL_HOLD, resume restores RTP, DTMF received from 606, DTMF sent is seen by Asterisk]
  allowed_paths: [tests/integration/**, infrastructure/sip-test-server/** (dialplan additions only)]
  acceptance_criteria: [All pass]
  validation: [python3 -m pytest tests/integration -k "hold or mute or dtmf"]
  agent_tier: 1
  estimated_complexity: medium

- id: CI-001
  title: GitHub Actions for core build and unit tests
  milestone: M0
  priority: medium
  dependencies: [CORE-001]
  scope: [macOS and Linux jobs, cache third_party/install keyed on pin + config_site.h, dev and asan presets, pinned action SHAs, least-privilege permissions]
  allowed_paths: [.github/workflows/core.yml, scripts/ci-*.sh]
  acceptance_criteria: [Workflow passes actionlint if available, runs green once a remote exists (cannot be claimed before)]
  validation: [actionlint, local dry run of the scripts]
  agent_tier: 1
  estimated_complexity: low

- id: CI-002
  title: Integration test workflow with Asterisk service
  milestone: M3
  priority: medium
  dependencies: [IT-002, CI-001]
  scope: [Linux job starting the test server via compose and running pytest]
  allowed_paths: [.github/workflows/integration.yml]
  acceptance_criteria: [Same as CI-001]
  validation: [actionlint]
  agent_tier: 1
  estimated_complexity: low

- id: CORE-010
  title: URI and dial-string validation/normalisation
  milestone: M2
  priority: medium
  dependencies: [CORE-002]
  scope: [Pure functions, reject control chars/CRLF injection, complete bare numbers with account domain, tel-URI handling, length limits, libFuzzer target]
  allowed_paths: [core/src/uri.*, core/tests/uri_tests.cpp, core/fuzz/uri_fuzz.cpp, core/CMakeLists.txt]
  acceptance_criteria: [Table-driven tests incl. hostile inputs, fuzz target builds and runs 60 s clean]
  validation: [presets, fuzz run]
  agent_tier: 1
  estimated_complexity: low

- id: CORE-011
  title: Registration retry/back-off and keep-alive policy
  milestone: M2
  priority: medium
  dependencies: [CORE-002]
  scope: [Exponential back-off with jitter and cap, no retry storm on 403, UDP/TCP keep-alive intervals, policy documented in sip-engine.md]
  allowed_paths: [core/src/account_manager.*, core/src/retry_policy.*, core/tests/retry_policy_tests.cpp, docs/architecture/sip-engine.md]
  acceptance_criteria: [Policy is a pure, unit-tested function, IT shows recovery after server restart]
  validation: [presets, tests/integration -k recovery]
  agent_tier: 1
  estimated_complexity: medium

- id: CORE-012
  title: Per-account NAT options (STUN, ICE, TURN, outbound proxy, rport)
  milestone: M2
  priority: medium
  dependencies: [CORE-002]
  scope: [Additive ABI struct fields, mapping to AccountNatConfig, TURN credentials treated as secrets]
  allowed_paths: [core/include/dringg/dringg.h, core/src/account_manager.*, core/tests/account_*.cpp, docs/architecture/native-interop.md]
  acceptance_criteria: [ABI change is append-only, old struct_size still accepted (test), ICE call vs Asterisk passes]
  validation: [presets, integration]
  agent_tier: 2
  estimated_complexity: medium

- id: CORE-013
  title: Platform trust-store loading for TLS verification
  milestone: M2
  priority: high
  dependencies: [CORE-002]
  scope: [Decide per ADR 0006 how trust anchors are obtained per platform, Linux system bundle discovery, Apple and Windows and Android export-to-PEM or native verifier, update the tls_ca_file contract in dringg.h]
  allowed_paths: [core/include/dringg/dringg.h, core/src/trust_store.*, core/tests/trust_store_tests.cpp, docs/architecture/decisions/0006-crypto-backend.md]
  acceptance_criteria: [TLS registration to a publicly trusted server verifies without a manually supplied bundle on macOS and Linux, wrong-host certificate is rejected in an integration test]
  validation: [presets, integration]
  agent_tier: 2
  estimated_complexity: medium

- id: CORE-014
  title: Asynchronous DNS resolution (REVIEW-001 R7)
  milestone: M2
  priority: high
  dependencies: [CORE-002]
  scope: [Append dns_servers to dg_engine_config, configure the PJSIP async resolver so SRV and A/AAAA lookups never block the engine thread, document how each platform obtains its DNS servers]
  allowed_paths: [core/include/dringg/dringg.h, core/src/engine.*, core/src/api_engine.cpp, core/tests/test_engine.cpp, docs/architecture/sip-engine.md]
  acceptance_criteria: [With a blackholed resolver dg_account_add returns within 50 ms and other commands still complete, SRV-based registration works against a test DNS server]
  validation: [presets, integration]
  agent_tier: 2
  estimated_complexity: medium

- id: CORE-020
  title: SQLite storage layer and migrations
  milestone: M2
  priority: medium
  dependencies: [CORE-001]
  scope: [Open/close at app-supplied path, schema versioning via user_version, prepared statements only, WAL, engine-thread confinement]
  allowed_paths: [core/src/storage/**, core/tests/storage_*.cpp, core/CMakeLists.txt]
  acceptance_criteria: [Migration from empty and from v1 fixtures, corrupt file reported as DG_ERR_STORAGE not a crash]
  validation: [presets]
  agent_tier: 1
  estimated_complexity: medium

- id: CORE-021
  title: Account persistence (no secrets)
  milestone: M2
  priority: medium
  dependencies: [CORE-020, CORE-002]
  scope: [Persist and enumerate account settings through new ABI functions, password column must not exist]
  allowed_paths: [core/include/dringg/dringg.h, core/src/storage/**, core/src/account_manager.*, core/tests/**]
  acceptance_criteria: [Round-trip tests, schema test asserting no secret columns, DB file grep for test password is empty]
  validation: [presets]
  agent_tier: 1
  estimated_complexity: medium

- id: CORE-022
  title: Call history
  milestone: M4
  priority: medium
  dependencies: [CORE-020, CORE-003]
  scope: [Record direction, peer, account, start, duration, end reason; paged query and delete ABI]
  allowed_paths: [core/include/dringg/dringg.h, core/src/storage/**, core/src/call_history.*, core/tests/**]
  acceptance_criteria: [Unit tests, IT asserts a row after a real call]
  validation: [presets, integration]
  agent_tier: 1
  estimated_complexity: medium

- id: CORE-030
  title: Blind transfer (REFER)
  milestone: M4
  priority: medium
  dependencies: [CORE-003]
  scope: [dg_call_transfer, transfer progress events from NOTIFY]
  allowed_paths: [core/include/dringg/dringg.h, core/src/call_transfer.*, core/tests/**, tests/integration/**]
  acceptance_criteria: [IT - A calls 1002 via Asterisk, transfers to 600, transferee reaches echo]
  validation: [presets, integration]
  agent_tier: 2
  estimated_complexity: medium

- id: CORE-031
  title: Attended transfer (REFER with Replaces)
  milestone: M4
  priority: medium
  dependencies: [CORE-030, CORE-032]
  scope: [dg_call_transfer_attended between two of our calls]
  allowed_paths: [core/include/dringg/dringg.h, core/src/call_transfer.*, core/tests/**, tests/integration/**]
  acceptance_criteria: [IT with three parties passes]
  validation: [presets, integration]
  agent_tier: 2
  estimated_complexity: high

- id: CORE-032
  title: Multiple calls and call-waiting policy
  milestone: M4
  priority: medium
  dependencies: [CORE-003]
  scope: [Auto-hold active call when another becomes active, limit handling (DG_ERR_LIMIT, 486 when full), audio focus rules]
  allowed_paths: [core/src/call_manager.*, core/tests/**, tests/integration/**]
  acceptance_criteria: [IT - second incoming call while active is presented, answering holds the first]
  validation: [presets, integration]
  agent_tier: 2
  estimated_complexity: medium

- id: CORE-033
  title: Local conference
  milestone: M4
  priority: low
  dependencies: [CORE-032]
  scope: [Bridge N calls through the PJSIP conference bridge, ABI to add/remove calls]
  allowed_paths: [core/include/dringg/dringg.h, core/src/conference.*, core/tests/**, tests/integration/**]
  acceptance_criteria: [IT - three-way audio verified by RTP counters on all legs]
  validation: [presets, integration]
  agent_tier: 2
  estimated_complexity: medium

- id: CORE-034
  title: Audio device enumeration, selection, hot-plug
  milestone: M4
  priority: medium
  dependencies: [CORE-003]
  scope: [Copy-out device list ABI, set capture/playback device, device-change event, refresh on hot-plug]
  allowed_paths: [core/include/dringg/dringg.h, core/src/audio_devices.*, core/tests/**]
  acceptance_criteria: [Unit tests with null device, manual test on macOS hardware recorded in the task result]
  validation: [presets, manual]
  agent_tier: 1
  estimated_complexity: medium

- id: CORE-035
  title: Level meters and gain controls
  milestone: M4
  priority: low
  dependencies: [CORE-034]
  scope: [Polled tx/rx levels as a rate-limited event, mic/speaker gain setters]
  allowed_paths: [core/include/dringg/dringg.h, core/src/audio_levels.*, core/tests/**]
  acceptance_criteria: [Event rate bounded (<= 15 Hz), levels non-zero during echo call in IT]
  validation: [presets, integration]
  agent_tier: 1
  estimated_complexity: low

- id: CORE-036
  title: Network change recovery
  milestone: M4
  priority: medium
  dependencies: [CORE-002]
  scope: [handleIpChange behaviour with active calls, re-registration, re-INVITE for media address update]
  allowed_paths: [core/src/engine*.cpp, core/src/account_manager.*, tests/integration/**]
  acceptance_criteria: [IT - registration recovers after simulated network change, active call survives or ends with a clear reason]
  validation: [presets, integration]
  agent_tier: 2
  estimated_complexity: high

- id: CORE-037
  title: Codec priority API
  milestone: M4
  priority: low
  dependencies: [CORE-003]
  scope: [Enumerate codecs and set priorities, defaults Opus > G.722 > PCMA > PCMU]
  allowed_paths: [core/include/dringg/dringg.h, core/src/codecs.*, core/tests/**]
  acceptance_criteria: [IT asserts negotiated codec follows priority]
  validation: [presets, integration]
  agent_tier: 1
  estimated_complexity: low

- id: CORE-038
  title: Sound device opening must not stall the engine thread
  milestone: M4
  priority: high
  dependencies: [CORE-034]
  scope: [With a real sound device dg_call_make blocks the engine thread while the OS shows a microphone permission prompt, Open the sound device without stalling SIP processing or fail fast with a clear media error, Document that apps request microphone permission before the first call]
  allowed_paths: [core/src/call_manager.*, core/src/audio_devices.*, core/src/engine.*, core/tests/**, docs/architecture/media-engine.md]
  acceptance_criteria: [A test with a slow or blocking device open shows other commands and SIP timers still progress, Behaviour documented per platform]
  validation: [presets, manual on macOS with microphone permission reset]
  agent_tier: 2
  estimated_complexity: medium

- id: INFRA-002
  title: FreeSWITCH test server container
  milestone: M4
  priority: medium
  dependencies: [INFRA-001]
  scope: [Same accounts and test extensions as Asterisk on different ports]
  allowed_paths: [infrastructure/sip-test-server/freeswitch/**]
  acceptance_criteria: [SIPp smoke test passes]
  validation: [up + smoke scripts]
  agent_tier: 1
  estimated_complexity: medium

- id: IT-013
  title: FreeSWITCH interoperability run
  milestone: M4
  priority: medium
  dependencies: [INFRA-002, IT-004]
  scope: [Parametrise the integration suite by server, record results in sip-interoperability.md]
  allowed_paths: [tests/integration/**, tests/interoperability/**, docs/specifications/sip-interoperability.md]
  acceptance_criteria: [Suite passes on both servers or each failure is filed as a task with evidence]
  validation: [pytest with --server=freeswitch]
  agent_tier: 1
  estimated_complexity: medium

- id: REVIEW-001
  title: Independent review of the core vertical slice
  milestone: M3
  priority: high
  dependencies: [CORE-003]
  scope: [Concurrency, lifetime, exception containment at the ABI, credential handling, conformance to threading-model.md]
  allowed_paths: []
  acceptance_criteria: [Findings list with file and line and failure scenario, each confirmed finding becomes a corrective task]
  validation: [n/a (read-only)]
  agent_tier: 3
  estimated_complexity: medium
```
