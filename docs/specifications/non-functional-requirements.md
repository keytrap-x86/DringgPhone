# Non-functional requirements

Status: specification (DOC-002). **Every numeric budget below is "proposed, to be validated"**: no figure has been measured. A budget becomes binding only after M11 measurement on the reference hardware (NFR-090) and an explicit owner sign-off. Verification evidence is defined in [acceptance-criteria.md](acceptance-criteria.md).

## 1. Performance

Reference conditions (proposed): wired LAN to a local server, Opus 48 kHz or G.711, one call unless stated, release build, reference hardware per NFR-090.

| ID | Requirement | Proposed budget | Status | Measured by |
|---|---|---|---|---|
| NFR-001 | Core-added call setup latency (INVITE trigger to INVITE on wire, excluding network and server) | ≤ 20 ms p95 | proposed, to be validated | dringg-cli timestamped log vs packet capture |
| NFR-002 | Command round-trip through the ABI (`dg_*` call to return), excluding network | ≤ 5 ms p95, ≤ 15 ms p99 | proposed, to be validated | microbenchmark under load of 4 calls |
| NFR-003 | Event latency (PJSIP callback to `on_event` entry) | ≤ 5 ms p95 | proposed, to be validated | timestamped event harness |
| NFR-004 | Mouth-to-ear latency added by the softphone, G.711, wired LAN, excluding network | ≤ 60 ms p95 on desktop, ≤ 100 ms on mobile | proposed, to be validated | loopback measurement (audio loopback rig or in-band marker) |
| NFR-005 | Mouth-to-ear latency, Opus 20 ms frames, same conditions | ≤ 80 ms desktop, ≤ 120 ms mobile | proposed, to be validated | as NFR-004 |
| NFR-006 | Jitter buffer target depth under a 20 ms jitter profile | ≤ 60 ms mean added | proposed, to be validated | netem profile + call stats |
| NFR-007 | Idle CPU, registered, no call, UDP keep-alive 30 s, window visible | ≤ 1 % of one core | proposed, to be validated | 10-minute `perf`/`xctrace`/ETW/`simpleperf` sample |
| NFR-008 | CPU during one Opus call, desktop reference hardware | ≤ 8 % of one core | proposed, to be validated | as NFR-007 |
| NFR-009 | CPU during one Opus call, mobile reference hardware | ≤ 12 % of one core | proposed, to be validated | as NFR-007 |
| NFR-010 | Resident memory, idle, 1 registered account | ≤ 80 MB desktop, ≤ 60 MB mobile (core + UI) | proposed, to be validated | OS process counters, 10-minute plateau |
| NFR-011 | Resident memory growth over a 4-hour call | ≤ 5 MB | proposed, to be validated | soak test, sampled every minute |
| NFR-012 | Core shared-library size (stripped, release) | ≤ 8 MB per ABI/arch | proposed, to be validated | artefact size check in CI |
| NFR-013 | Installed app size | ≤ 60 MB desktop, ≤ 40 MB per mobile ABI | proposed, to be validated | packaging output |
| NFR-014 | Cold start to usable UI (registered state shown or failed) | ≤ 1.5 s desktop, ≤ 2.5 s mobile, excluding network | proposed, to be validated | scripted launch timer |
| NFR-015 | Registration with 8 accounts, all reachable | all REGISTERED ≤ 5 s | proposed, to be validated | integration test against local Asterisk |
| NFR-016 | Time from network-change call to re-registration (server reachable) | ≤ 5 s p95 | proposed, to be validated | netem link flap test |
| NFR-017 | UI frame time while a call is active with level meters running | ≤ 16.7 ms at 95th percentile on reference hardware | proposed, to be validated | platform profiler |
| NFR-018 | Battery drain of Android foreground-service registration (TCP/TLS, 30 s keep-alive), screen off | ≤ 2 % per hour | proposed, to be validated | Battery Historian on reference device |
| NFR-019 | Concurrent calls supported without audio dropouts | 4 calls (3 on mobile) | proposed, to be validated | multi-call soak, underrun counter zero |
| NFR-020 | Log volume at INFO during a one-hour call | ≤ 1 MB | proposed, to be validated | log size check |

## 2. Reliability

| ID | Requirement | Proposed target |
|---|---|---|
| NFR-021 | The core shall not crash or leak under 24 h of registration with simulated network flaps every 5 minutes. | zero crashes, RSS growth ≤ 5 MB (proposed, to be validated) |
| NFR-022 | A registration lost to a transport failure shall be recovered without user action. | within the backoff cap of FR-REG-006 |
| NFR-023 | Create → destroy → create of the engine shall succeed 1000 consecutive times (ADR 0009). | zero failures, no thread or handle leak |
| NFR-024 | `dg_engine_destroy` shall complete within 3 s with active calls and unreachable server. | ≤ 3 s (proposed, to be validated; ADR threading rule 5 uses a 2 s bounded unregister) |
| NFR-025 | The core shall pass ASan+UBSan and TSan CI presets with no findings in the unit and integration suites (ADR 0008). | zero findings |
| NFR-026 | A malformed or hostile SIP message shall never crash the core. | fuzz run per FR-SEC-011 |
| NFR-027 | Database corruption or a missing database shall not prevent startup; the core shall start empty and report `DG_ERR_STORAGE` for the affected feature. | tested with corrupted file |
| NFR-028 | An application crash during a call shall not leave a hanging server-side dialog beyond the server's session-timer expiry. | session timers per RFC 4028 where negotiated |

## 3. Security

| ID | Requirement |
|---|---|
| NFR-030 | Secure defaults: TLS verification on, TLS ≥ 1.2, SRTP optional on TLS accounts, no password persistence outside the platform secure store, history recording and logs redacted. |
| NFR-031 | The binaries shall be built with the platform's hardening: stack protectors, `_FORTIFY_SOURCE` where available, PIE/ASLR, RELRO/BIND_NOW (Linux/Android), CFG (Windows), hardened runtime (macOS), bitcode-independent equivalents on iOS. |
| NFR-032 | Dependencies shall be pinned by version and SHA-256 (ADR 0001) and scanned for known vulnerabilities on every CI run and weekly; a high/critical finding with a fix available blocks release. |
| NFR-033 | An SBOM (SPDX or CycloneDX) shall accompany every release artefact. |
| NFR-034 | No outbound connection shall be made other than to user-configured SIP, STUN, TURN and DNS endpoints (see NFR-045). |
| NFR-035 | A threat model (STRIDE) covering signalling, media, storage and IPC shall be reviewed before M11 closes. |
| NFR-036 | The C ABI boundary shall be validated in a negative-test suite (null pointers, oversize `struct_size`, invalid UTF-8, stale ids, wrong state). |

## 4. Accessibility

Target level (proposed): WCAG 2.2 AA principles applied to native UI, since WCAG is web-oriented; platform guidelines are the normative reference for each app.

| ID | Requirement | Platform evidence |
|---|---|---|
| NFR-050 | All controls shall expose an accessible name, role and state (call state, mute on/off, hold on/off, registration state). | Windows UI Automation (Accessibility Insights), macOS/iOS Accessibility Inspector, Android Accessibility Scanner and TalkBack, Linux Accerciser/Orca via AT-SPI |
| NFR-051 | Text contrast ≥ 4.5:1 and non-text UI/state indicators ≥ 3:1 in light and dark themes (values in the design system). | automated token check in CI |
| NFR-052 | State shall never be conveyed by colour alone; each state has an icon or text. | design review checklist |
| NFR-053 | Every function shall be operable by keyboard on desktop with a visible focus indicator and a logical tab order. | manual test script |
| NFR-054 | Screen readers shall announce incoming calls, call state changes, registration failures and DTMF key presses without requiring focus change. | VoiceOver, NVDA/Narrator, TalkBack, Orca scripted checks |
| NFR-055 | Touch targets ≥ 44×44 pt (iOS), ≥ 48×48 dp (Android); desktop pointer targets ≥ 24×24 px with ≥ 4 px spacing (WCAG 2.2 target size minimum). | layout inspection |
| NFR-056 | UI shall support text scaling to at least 200 % (desktop OS text size, iOS Dynamic Type, Android font scale) without loss of function or clipped controls. | scaled-screenshot test |
| NFR-057 | Animations shall respect the OS reduced-motion setting. | toggle test on each OS |
| NFR-058 | High-contrast / increased-contrast OS modes shall remain usable (Windows contrast themes, macOS Increase Contrast, Android high-contrast text). | manual test |
| NFR-059 | Incoming-call alerts shall have non-audio alternatives (visual banner, haptic on mobile). | manual test |

## 5. Localisation readiness

| ID | Requirement |
|---|---|
| NFR-040 | No user-visible string shall be hard-coded; each app uses its platform mechanism (RESW/`.resw`, String Catalog, `strings.xml`, Qt `.ts`). Core status texts are English diagnostics only and are not shown without app mapping of `dg_status`/SIP codes. |
| NFR-041 | Layouts shall tolerate +40 % string expansion and RTL mirroring. |
| NFR-042 | Dates, durations and numbers shall use locale formatting; phone numbers and SIP URIs are never reformatted for display beyond FR-UI-009. |
| NFR-043 | Display names and URIs shall handle full Unicode (UTF-8 in the core, IDNA for hostnames). |
| NFR-044 | Shipped locales: English only for first release; the infrastructure is verified with a pseudo-locale (open question OQ-N03). |

## 6. Privacy

| ID | Requirement |
|---|---|
| NFR-045 | No telemetry, analytics, crash upload or update check shall be enabled by default; any such feature shall be opt-in, documented and off in the shipped defaults. |
| NFR-046 | The app shall work with no DringgPhone-operated server and no account. |
| NFR-047 | Contacts, call history and credentials shall never leave the device except as SIP signalling initiated by the user; contacts may also be included in an explicit user-requested CSV export (FR-CONTACT-004). |
| NFR-048 | Exported logs shall be redacted of credentials and, by default, of full remote URIs (keeping the host). |
| NFR-049 | An uninstall or "reset" action shall remove the database, logs and stored secrets. |

## 7. Supported platforms (proposed; see Open questions)

| Platform | Proposed minimum | Architectures | Rationale / status |
|---|---|---|---|
| Windows | Windows 10 22H2 build 19045 | x64, arm64 | WinUI 3 / Windows App SDK floor is Windows 10 1809; 22H2 chosen as last Windows 10 release (OQ-N01) |
| macOS | macOS 13 Ventura | arm64, x86-64 | SwiftUI feature level (OQ-N01) |
| iOS | iOS 16 | arm64 | CallKit/PushKit stable, SwiftUI NavigationStack (OQ-N01) |
| Android | API 26 (Android 8.0) | arm64-v8a, armeabi-v7a, x86-64 | foreground-service and Telecom self-managed support (OQ-N01) |
| Linux | A distribution shipping Qt 6.5 LTS or newer, glibc ≥ 2.31, PipeWire or PulseAudio | x86-64, arm64 | OQ-N02: which distributions are tested |

A platform is "supported" only per the rule in acceptance-criteria.md §0.

## 8. Build reproducibility and maintainability

| ID | Requirement |
|---|---|
| NFR-080 | A release build shall be reproducible: same source commit, same pinned dependencies, same toolchain version produce bit-identical core binaries where the platform linker permits; deviations shall be listed. |
| NFR-081 | Toolchain versions (compiler, CMake, Qt, .NET SDK, Xcode, NDK, Gradle) shall be pinned in the repository. |
| NFR-082 | Build scripts shall not fetch unpinned or unverified inputs; every download is checked against a recorded SHA-256. |
| NFR-083 | Release artefacts shall be signed with platform-appropriate signing; signing keys are held outside the repository. |
| NFR-084 | The core shall compile with `-Wall -Wextra -Werror` (or MSVC `/W4 /WX`) and C++20 with no compiler extensions. |
| NFR-085 | Public ABI changes shall be checked mechanically (symbol list and struct layout diff) in CI. |
| NFR-086 | Licence compliance (GPL-3.0-or-later and dependency licences) shall be checked in CI against an allow-list; App Store licensing is unresolved (ADR 0005, R-01). |
| NFR-090 | Reference hardware (proposed, open question OQ-N04): desktop = 4-core x86-64 at ≥ 2.5 GHz with 8 GB RAM; mobile = a mid-range arm64 phone from each OS, at least 3 years old, named when measurements are made. |

## Open questions

| ID | Question |
|---|---|
| OQ-N01 | Confirm or change the minimum OS versions in §7 (owner decision; affects API availability and test matrix). |
| OQ-N02 | Which Linux distributions and versions are tested and officially supported? |
| OQ-N03 | Which locales ship in the first release, and is a translation workflow (Weblate, other) in scope? |
| OQ-N04 | Which concrete reference hardware is used for NFR budgets? |
| OQ-N05 | Are the proposed budgets in §1 acceptable, or does the owner set different targets? |
| OQ-N06 | Is bit-identical reproducibility (NFR-080) a requirement on all platforms, or best-effort where linkers embed timestamps (MSVC, Xcode)? |
| OQ-N07 | Is a vulnerability-disclosure policy and contact (SECURITY.md) owned by the project, and who triages reports? |
