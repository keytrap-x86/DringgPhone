# Acceptance criteria

Status: specification (DOC-002). Nothing below is claimed as done. Each milestone closes only when every checkbox is ticked **with the stated evidence attached** (path recorded in the milestone's evidence index, `docs/evidence/M<n>/` proposed, see OQ-A01). Requirement ids refer to [functional-requirements.md](functional-requirements.md) (FR) and [non-functional-requirements.md](non-functional-requirements.md) (NFR). Interop claims refer to [sip-interoperability.md](sip-interoperability.md).

## 0. Global rules

| # | Rule |
|---|---|
| G1 | **No platform is "supported" until it is built and tested.** "Built" = the documented build command succeeds from a clean checkout in CI on that OS/architecture. "Tested" = the milestone's automated suite and manual checklist pass on that OS version, with logs attached. Until then docs, release notes and the UI must say "not yet supported". |
| G2 | **No interoperability is claimed without a real or containerized server test** (ADR 0008). A cell in the interop matrix changes from `not yet validated` only with a recorded run against that server (version, scenario id, log or pcap, commit hash). Mocks, loopback-only and unit tests are not interop evidence. |
| G3 | A requirement is "met" only when a named automated test, or for UI/OS behaviour a signed-off manual test case, exists and passed on the milestone's commit. |
| G4 | Any numeric NFR budget marked "proposed" needs a measurement report on the reference hardware (NFR-090) before it is called met; failing a budget requires an explicit owner waiver recorded in the evidence index. |
| G5 | Every milestone requires: CI green (build, unit tests, sanitizer presets per ADR 0008), no new compiler warnings, no credentials in logs (grep test), and updated docs. |
| G6 | A feature that depends on an unresolved open question is not implemented until the owner resolves it; the criterion is then "documented as unsupported". |
| G7 | Evidence is produced by commands, not by assertion: the criterion text names the command or artifact; reviewers re-run it. |

## M0 Architecture and development environment

| # | Criterion | Evidence |
|---|---|---|
| M0.1 | Architecture overview, native-interop, threading model and ADR 0001-0009 exist and are internally consistent with `dringg.h`. | Review sign-off recorded; doc link check passes |
| M0.2 | Requirements, NFRs, interop matrix, design system and these criteria are reviewed by the owner and all `OQ-*` open questions have an owner and a due milestone. | Owner review record; open-question register |
| M0.3 | A new developer can run the documented bootstrap on macOS and Linux and build the core and unit tests (Windows, Android, iOS bootstrap noted as pending). | Fresh-machine run log of bootstrap + `ctest` |
| M0.4 | Dependency pins (PJSIP version + SHA-256) exist and a build verifies the checksum (NFR-082). | Build log showing checksum verification; tampered-file negative test |
| M0.5 | CI runs on at least Linux and macOS (build + unit tests). | CI run link |
| M0.6 | Licence decision state (ADR 0005) and risk R-01 are recorded in the risk register. | Risk register entry |

## M1 Core foundation

| # | Criterion | Requirements | Evidence |
|---|---|---|---|
| M1.1 | `dringg.h` compiles as C and C++ with `-Wall -Wextra -Werror` and exports only `dg_*` symbols. | NFR-084, NFR-085 | CI compile job; `nm`/`dumpbin` symbol listing |
| M1.2 | Engine create/destroy x1000 succeeds, second concurrent create returns `DG_ERR_ALREADY_EXISTS`. | NFR-023 | doctest `engine_lifecycle`; soak log |
| M1.3 | ABI negative tests: null pointers, `struct_size` too small/large, invalid UTF-8, stale ids, wrong state, abi mismatch. | NFR-036, FR-SEC-008, FR-SEC-009 | doctest `abi_negative` output |
| M1.4 | No C++ exception crosses the boundary (injected exception test). | threading/native-interop | doctest with fault injection |
| M1.5 | Event ordering and thread contract: callbacks only on the event thread, serial, in order; `dg_engine_destroy` from a callback returns `DG_ERR_INVALID_STATE`. | threading-model rules | doctest + TSan run clean |
| M1.6 | Log redaction: no password or Authorization value in any log level. | FR-SEC-004 | grep test over trace-level logs of a registration against a test server |
| M1.7 | ASan+UBSan and TSan presets pass on the whole suite. | NFR-025 | CI artefacts |
| M1.8 | `dringg-cli` can create an engine with `null_audio` and print events. | FR-DEV-007 | CLI transcript |

## M2 Registration and accounts

| # | Criterion | Requirements | Evidence |
|---|---|---|---|
| M2.1 | Register/deregister over UDP, TCP and TLS against Asterisk and FreeSWITCH containers (S01-S03). | FR-REG-001, 002, FR-NET-001 | integration test logs per server |
| M2.2 | Digest challenge handled; wrong password yields `DG_REG_FAILED` and no retry loop (S28). | FR-REG-003, 006 | integration test; packet capture showing a single retry |
| M2.3 | Refresh before expiry and retry/backoff after server loss (S25). | FR-REG-004, 006, 007 | container stop/start test with timestamps |
| M2.4 | SRV discovery and failover (S05) against a test DNS zone. | FR-NET-002, 003 | test zone + log; NAPTR status stated (OQ-I10) |
| M2.5 | Keep-alive and NAT binding behaviour (UDP and TCP/TLS CRLF). | FR-NET-012, 013, FR-REG-008 | 10-minute idle test with pcap |
| M2.6 | Outbound proxy routing verified by packet capture. | FR-NET-005 | pcap |
| M2.7 | TLS: valid chain registers; wrong name and untrusted CA refused; opt-out requires explicit flag (S04). | FR-SEC-001, 002, 003 | integration tests with three certificate fixtures |
| M2.8 | Account persistence without passwords; password zeroed on removal. | FR-ACC-004, 006, FR-SEC-004 | database inspection test; memory-wipe unit test |
| M2.9 | Account CRUD limits and validation. | FR-ACC-001, 002, 003, 009 | doctest |
| M2.10 | Secrets live only in the platform store (verified in the first app built, M5/M6/M7 re-check). | FR-ACC-005, 007, 008 | store-inspection check per platform |
| M2.11 | Registration pill reflects events within 250 ms. | FR-REG-010, FR-UI-002 | timestamped UI test |

## M3 Basic calls

| # | Criterion | Requirements | Evidence |
|---|---|---|---|
| M3.1 | Outgoing and incoming call between two endpoints through each of Asterisk and FreeSWITCH containers with audible two-way audio (verified by tone detection in `dringg-cli`), PCMU/PCMA (S08, S09). | FR-CALL-001, 003, 004, 005, 015, FR-MEDIA-001 | CLI-based integration test; RTP stats from `dg_call_get_stats` |
| M3.2 | G.722 and Opus calls negotiate and carry audio (S10). | FR-MEDIA-002, 003, 004 | integration test, negotiated codec in event |
| M3.3 | URI validation negative tests. | FR-CALL-002, 010 | doctest corpus |
| M3.4 | DTMF delivered to an Asterisk IVR test application and detected (S12). | FR-CALL-010 | server log with detected digits |
| M3.5 | Mute verified (silence in RTP or server-side level). | FR-CALL-009 | integration test |
| M3.6 | SRTP optional and mandatory over TLS; mandatory refused against plain-RTP peer (S18, S19). | FR-MEDIA-006, 007, FR-SEC-005, 006 | integration tests; pcap shows SRTP |
| M3.7 | STUN public-address discovery; configurable RTP port range. | FR-NET-007, 014 | test with STUN container |
| M3.8 | AEC, jitter buffer, PLC enabled in the build; statistics returned under a netem profile with loss and jitter. | FR-MEDIA-008, 009, 010, FR-CALL-014 | netem test report |
| M3.9 | Unsupported offer answered with 488 (SIPp scenario). | FR-CALL-016 | SIPp log |
| M3.10 | UI call card shows state, codec and lock per the state table, driven only by events. | FR-UI-003, 006, 008, 009 | UI test per platform built so far; screenshot set |

## M4 Advanced calls

| # | Criterion | Requirements | Evidence |
|---|---|---|---|
| M4.1 | 4 simultaneous calls; fifth returns `DG_ERR_LIMIT`; call waiting alert. | FR-CALL-006, 012, 013 | integration test |
| M4.2 | Local hold/resume and remote hold detection for `sendonly`, `inactive`, `c=0.0.0.0` (S13). | FR-CALL-007, 008, FR-MEDIA-013 | SIPp scenarios + server test |
| M4.3 | Blind transfer with NOTIFY progress (S14); attended transfer with Replaces (S15); incoming REFER and Replaces. | FR-XFER-001 to 007 | integration logs on Asterisk and FreeSWITCH |
| M4.4 | Conference of 3 parties passes a smoke test (audio from each heard by others, not echoed); control hidden if the test fails. | FR-CONF-001 to 005 | integration test; build-flag evidence |
| M4.5 | Audio device enumeration, selection, mid-call switch, hot-plug fallback. | FR-DEV-001 to 004 | per-platform manual script plus `null_audio` unit tests; hot-plug recording |
| M4.6 | Level values at ≥ 10 Hz for mic and speaker. | FR-DEV-005, 006 | test with generated tone, timestamp analysis |
| M4.7 | Codec ordering per account; media inactivity detection. | FR-MEDIA-005, 011 | integration tests |
| M4.8 | History persisted, queried, filtered, deleted; disabled option respected; no credentials in the file. | FR-HIST-001 to 006 | doctest + database grep |
| M4.9 | Do Not Disturb (if adopted, OQ-F10). | FR-CALL-020 | integration test or "not adopted" note |

## M5 Windows app

| # | Criterion | Requirements | Evidence |
|---|---|---|---|
| M5.1 | Clean-machine build of the WinUI 3 app and core (x64, arm64 if offered) from the documented command. | G1, NFR-081 | CI artefact and log |
| M5.2 | Secrets in Credential Locker (or the resolved alternative, OQ-F07); none in app files or logs. | FR-WIN-001, FR-SEC-004 | file/registry inspection |
| M5.3 | Toast with Answer/Decline works while minimised and at Focus Assist defaults. | FR-WIN-002 | manual test script with recording |
| M5.4 | WASAPI device list, hot-plug and default follow. | FR-WIN-003, FR-DEV-* | manual test script |
| M5.5 | Network change triggers re-registration. | FR-WIN-004, FR-NET-010 | Wi-Fi toggle test log |
| M5.6 | Binding uses `LibraryImport` and non-throwing callback; no managed exceptions in a fault-injection run. | FR-WIN-007 | code check + test |
| M5.7 | Screens U-01..U-14 present; theme follows OS with override. | FR-UI-001, 004, 007 | screenshot set, light and dark |
| M5.8 | Tested on the minimum and latest supported Windows versions (OQ-N01). | NFR §7 | test run logs per version |
| M5.9 | Start-on-login/tray options (if adopted). | FR-WIN-005, 006 | manual test or "not adopted" |

## M6 macOS app

| # | Criterion | Requirements | Evidence |
|---|---|---|---|
| M6.1 | Clean build of the SwiftUI app + core (arm64, x86-64 if offered). | G1 | CI artefact |
| M6.2 | Keychain storage; access group limited. | FR-MAC-001 | `security` command inspection |
| M6.3 | Notifications with actions; microphone permission flow incl. denial. | FR-MAC-002, 004 | manual test script |
| M6.4 | Core Audio devices and default following. | FR-MAC-003 | manual test script |
| M6.5 | `NWPathMonitor` network change recovers registration. | FR-MAC-005 | link-flap test |
| M6.6 | `AsyncStream` binding delivers events on `@MainActor` in order. | FR-MAC-007 | XCTest |
| M6.7 | Hardened runtime enabled; notarisation dry-run state recorded (final in M12). | NFR-031 | `codesign -dv` output |
| M6.8 | Tested on minimum and latest macOS (OQ-N01). | NFR §7 | logs |

## M7 Linux app

| # | Criterion | Requirements | Evidence |
|---|---|---|---|
| M7.1 | Clean build of the Qt 6 app on the declared distributions (OQ-N02). | G1 | CI container logs |
| M7.2 | libsecret storage; refusal without Secret Service. | FR-LNX-001 | test in session with and without a keyring daemon |
| M7.3 | Notifications with actions where supported; graceful degradation otherwise. | FR-LNX-002 | test on GNOME and KDE |
| M7.4 | Audio via PipeWire and PulseAudio. | FR-LNX-003 | test on both servers |
| M7.5 | Network change recovers registration. | FR-LNX-004 | `nmcli` link toggle test |
| M7.6 | Runs on Wayland and X11 sessions. | FR-LNX-005 | session test |
| M7.7 | RAII wrapper leak-free (ASan/LeakSanitizer). | FR-LNX-006 | sanitizer run |

## M8 Android app

| # | Criterion | Requirements | Evidence |
|---|---|---|---|
| M8.1 | Gradle build of the app and NDK core for declared ABIs. | G1 | CI artefact |
| M8.2 | Telecom self-managed call lifecycle (incoming, outgoing, audio route). | FR-AND-001, 006 | instrumented tests + device recording |
| M8.3 | Foreground service holds registration only when enabled; behaviour under Doze documented from measurement. | FR-AND-002, NFR-018 | Battery Historian report |
| M8.4 | Permission denial paths degrade gracefully. | FR-AND-003, 004 | instrumented tests |
| M8.5 | Keystore storage. | FR-AND-005 | inspection with `run-as` on a debug build |
| M8.6 | Network callback recovers registration (Wi-Fi to cellular). | FR-AND-007 | manual test log |
| M8.7 | JNI shim: thread attach once, no payload pointer retained. | FR-AND-008 | code check + `CheckJNI` run |
| M8.8 | Earpiece/speaker/Bluetooth routing. | FR-DEV-009 | device test matrix |
| M8.9 | Tested on minimum API and latest API on physical devices (not only emulator). | NFR §7 | device list and logs |

## M9 iOS app

| # | Criterion | Requirements | Evidence |
|---|---|---|---|
| M9.1 | Build for device and simulator. | G1 | CI artefact |
| M9.2 | CallKit integration: incoming and outgoing calls visible in system UI; audio session activated only from CallKit callbacks. | FR-IOS-001, 002 | device test script, screen recording |
| M9.3 | PushKit token acquisition and CallKit report on every push; RFC 8599 Contact parameters present in REGISTER. | FR-IOS-003, 004 | pcap + device log (requires push-capable PBX, OQ-I03) |
| M9.4 | Foreground-only limitation shown when no push server is configured. | FR-IOS-005 | UI screenshot |
| M9.5 | Keychain storage with the specified accessibility class. | FR-IOS-006 | code check + test |
| M9.6 | Route changes and interruptions handled. | FR-IOS-007, 008 | device test script |
| M9.7 | App Store distribution decision recorded (R-01); build is not declared distributable until it is. | ADR 0005 | decision record |

## M10 Interoperability

| # | Criterion | Requirements | Evidence |
|---|---|---|---|
| M10.1 | Scenarios S01-S28 executed against Asterisk and FreeSWITCH containers; results recorded cell by cell; failures listed as known issues. | interop §2 | evidence log per cell with version and commit |
| M10.2 | FreePBX, 3CX and at least one generic provider run for the scenarios the owner designates; cells not run remain `not yet validated`. | interop §2 | per-cell logs |
| M10.3 | IPv6, ICE/TURN with coturn, network change mid-call, session timers, glare. | FR-NET-004, 008, 009, 011, FR-CALL-018 | tests S06, S21, S22, S23, S24 |
| M10.4 | Early media and 100rel handling. | FR-CALL-017 | S11 logs |
| M10.5 | Pitfall checklist P01-P35 each marked tested, not applicable (reason) or known limitation. | interop §3 | completed checklist |
| M10.6 | Documented support statements per RFC row reflect test outcomes (including "not supported" where tests fail). | interop §1 | updated matrix |
| M10.7 | DTLS-SRTP and SIP INFO DTMF either validated or documented as unsupported. | FR-SEC-007, FR-CALL-011 | decision record + tests |
| M10.8 | Transport/ICE settings exposed in UI. | FR-NET-015, FR-MEDIA-012 | UI test |

## M11 Security, performance, accessibility

| # | Criterion | Requirements | Evidence |
|---|---|---|---|
| M11.1 | SBOM generated per artefact; vulnerability scan on pins with no unaddressed high/critical issue. | FR-SEC-010, NFR-032, 033 | SBOM files, scanner report |
| M11.2 | Fuzzing of SDP/URI/message entry points for the agreed duration with no crashes; corpus stored. | FR-SEC-011, NFR-026 | fuzzer logs |
| M11.3 | Threat model reviewed; out-of-dialog policy and rate limits implemented per owner decision (OQ-F01). | FR-SEC-012, 014, NFR-035 | threat-model doc; SIPp flood test |
| M11.4 | All proposed budgets NFR-001..020 measured on reference hardware; each marked met, waived or failed. | NFR-001..020, G4 | measurement report with raw data |
| M11.5 | Soak: 24 h registration with flaps; 4 h call; memory and thread counts flat. | NFR-011, 021, 022 | soak logs and graphs |
| M11.6 | Low-latency audio target confirmed or deviations listed. | FR-DEV-008, NFR-004, 005 | loopback measurement |
| M11.7 | Accessibility audit on every built platform with the listed tools; contrast CI check passes. | NFR-050..059, FR-UI-005 | tool reports, CI log |
| M11.8 | Keyboard-only walkthrough of every desktop screen. | FR-UI-005, NFR-053 | recorded test script |
| M11.9 | Redacted log export verified; no secrets in exports or crash artefacts. | FR-UI-010, NFR-048 | grep test |
| M11.10 | Privacy check: network trace shows no connection except configured SIP/STUN/TURN/DNS. | NFR-034, 045 | packet-capture report |
| M11.11 | Crypto backend decision for Apple platforms recorded (ADR 0006 revisit). | ADR 0006 | ADR update |

## M12 Packaging and release

| # | Criterion | Requirements | Evidence |
|---|---|---|---|
| M12.1 | Installable artefacts for each platform declared supported (G1): MSIX/installer, notarised dmg, AppImage/Flatpak/deb (per OQ), APK/AAB, IPA. | G1 | artefacts and install tests on clean machines |
| M12.2 | Artefacts signed with the project's signing identities; verification commands pass. | NFR-083 | `signtool`, `codesign`, `apksigner`, `gpg --verify` outputs |
| M12.3 | Reproducibility check: two clean builds compared; differences listed. | NFR-080 | diff report |
| M12.4 | Licence compliance report and third-party notices bundled. | NFR-086 | CI report, notices file |
| M12.5 | Release notes list exactly what was validated (platforms, servers, scenarios) and what was not. | G1, G2 | release notes review |
| M12.6 | Upgrade and uninstall/reset tests remove data on request. | NFR-049 | test log |
| M12.7 | Store-specific blocks resolved or recorded (iOS App Store licensing R-01; Microsoft Store and Google Play policy checks). | ADR 0005 | decision record |
| M12.8 | Security-disclosure policy and update channel documented (no silent update checks). | NFR-045, OQ-N07 | SECURITY.md, docs |

## Open questions

| ID | Question |
|---|---|
| OQ-A01 | Where is milestone evidence stored (`docs/evidence/M<n>/` proposed) and who signs milestone closure? |
| OQ-A02 | Which CI provider and runners (macOS, Windows, Linux arm64, device farm for Android/iOS) are available for G1 builds? |
| OQ-A03 | Who owns manual device testing for iOS/Android given physical-device requirements? |
| OQ-A04 | What fuzzing duration counts as sufficient for M11.2? |
| OQ-A05 | Which Linux package formats are in scope for M12 (AppImage, Flatpak, deb/rpm)? |
