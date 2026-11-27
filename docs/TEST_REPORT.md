# Tauri validation report

Date:2026-11-16. Host:macOS arm64. The application is implemented and builds as an optimized native app. Full feature parity and untested operating systems are not declared verified.

## Windows GPUI desktop build repair (2026-11-27)

Host: Windows x64, Visual Studio 2022/MSVC 14.44.35207. Reproduction through
`node scripts/run.mjs build:desktop` failed with LNK2019/LNK1120 for `dg_engine_set_availability`:
the 2026-11-16 default core archive was older than the current header and implementation.

- `pnpm build:desktop`: exit 0 after adding the incremental core refresh before offline Cargo; rebuilt PJSIP,
  the native core and merged archive, then linked the optimized GPUI executable. Artifact:
  `build/desktop/release/dringg-desktop.exe`, 38,957,056 bytes.
- Repeat `pnpm build:desktop`: exit 0; dependencies and merged archive reported up to date, Ninja reported
  `no work to do`, Cargo finished in 0.56 seconds. Executed before/after comparisons confirmed unchanged lengths
  and modification times for both desktop/binding core archives and the executable. Log:
  `build/desktop-build-repeat.log`; native configure/build log: `build/core-windows-release.log`.
- `node --check scripts/run.mjs`, PowerShell parser validation of `scripts/build-core-windows.ps1`, and
  `git diff --check`: passed. The successful builds also executed the packaging script with Windows PowerShell 5.1.

The sandbox initially blocked Corepack registry access and stalled MSBuild worker communication; the affected
build process tree was stopped and the successful builds ran with normal host process/network access.
No GUI runtime, SIP call, hardware, distribution signing, Tauri build or other operating-system checks were run
for this repair. Existing feature-parity and release gates remain unchanged.

## Android release APK (2026-11-16)

Built the owner's signed production APK with `pnpm build:core:android arm64-v8a`, then
`pnpm release:android -Pdringg.fcm=true -Pdringg.demo=false -Pdringg.nullAudio=false`.
The app now mirrors the binding's `dringg.abis` filter so transitive AndroidX libraries cannot advertise
architectures without a SIP engine. The final APK contains only ARM64 libraries.

- Artifact: `build/releases/DringgPhone-0.1.0-arm64-v8a-release.apk`, 14,118,044 bytes; package
  `org.dringg.phone`, version 0.1.0/code 1, min SDK 26, target SDK 37.
- SHA256: `ca1aa4d35eaece5ffbdee9a4b8989df40cf16690fcbcbb6897b5be0694ee39c0`.
- Release assembly, R8/resource shrinking and lint passed. Lint has zero errors and one
  `ChromeOsAbiSupport` warning because this ARM64 build does not include x86_64.
- `apksigner verify --verbose` passed with APK Signature Scheme v2; `zipalign -c -P 16 4` passed.
  All four packaged native libraries have 16 KB LOAD alignment, and the SIP core exactly matches the rebuilt core.
- Artifact inspection confirms the production ID, FCM messaging service, incoming call Activity and bundled ringtone.
  Generated release flags confirm native/FCM enabled and debug/demo/null audio disabled.

The existing owner key was used; no credentials were printed. This build was not installed or published,
and does not add runtime call, audible ringing or physical-device evidence. Machine-readable build evidence is
`build/releases/DringgPhone-0.1.0-arm64-v8a-release.json`; generated artifacts remain ignored.

## Executed checks

| Check | Result | Scope and limits |
|---|---|---|
| `pnpm --dir apps/tauri check` |Pass, zero errors/warnings|Strict TypeScript and Svelte diagnostics|
| `pnpm --dir apps/tauri test` |17/17 pass|Agent settings and availability discovery/actions, rejected status rollback, distinct unknown/offline labels, keyboard switches, forms/focus, password clearing, dial/DTMF/transfer/history, exact URI copy, safe labels and import/search regressions|
| `pnpm --dir apps/tauri exec playwright test` |29/29 pass|Chrome with test-only mocked IPC; compact 320×480/560 and 380×680, larger layout, both themes/languages, account/contact footers, status selection, connection truth, keyboard/focus and earlier phone/settings regressions|
| Axe WCAG2A/AA/2.1AA |Zero violations on tested views|Light/dark dial and general Settings; not VoiceOver or all populated screens|
| `pnpm --dir apps/tauri build` |Pass|Vite production assets: 421kB entry JS, 36kB lazy chunk and 38kB CSS before compression|
| Native Cargo tests |29/29 pass|DTO and availability/preference compatibility, no password snapshots, file adapters, Apple callback lifetime/path/audio mapping, 10 migration fixtures and URI/clipboard regressions|
| Native strict clippy |Pass|`cargo clippy --locked --all-targets -- -D warnings`|
| Native formatting |Pass|`cargo fmt --check`|
| macOS bundle integrity |Pass|Deep strict code-signature verification; local ad hoc resource seal and microphone entitlement; system-only dynamic library dependencies|
| Tauri native build |Debug and optimized release `.app` pass|Real static SIP core and native Swift bridge; ad hoc development identity; no distribution signature/notarization claim|
| Shared Rust domain |272/272 pass|Reused Store/intents/reducer/forms/history/contacts/presence/audio policies; successful startup retry restores accounts exactly once|
| Shared Rust adapter unit tests |11/11 pass|Typed mapping, TLS/persistence fallback, event ordering and deferred startup|
| Shared live SIP adapter |2/2 pass|Real local Asterisk:registration, SRTP echo, hold/resume, DTMF, RTP stats, failed transfer preserving call, persisted history, cleanup. Null audio|
| Original GPUI app `cargo check --offline -p dringg-app-ui` |Pass|Confirms optional native-tray separation preserves original desktop build|
| Original platform tests |54 unit+4 integration pass;1 ignored|Local socket access needed; initial4 socket tests were sandbox-blocked and passed on authorized rerun. Ignored real-OS test not counted as pass|
| Frontend peer dependencies / task runner syntax / diff whitespace |Pass|No peer conflicts; `node --check scripts/run.mjs`; `git diff --check`|

## Executed native runtime evidence

The bundled debug app was opened through the native desktop UI, with no mock IPC or user accounts imported. The visible app reported the real engine ready, network online and TLS available, using French system localization. Audio Settings listed the actual MacBook microphone/speakers. Custom fullscreen enter/restore and minimize/relaunch controls completed without a chrome error. Close followed by UI automation reactivation restored the app; the automation itself reactivates hidden apps, so the intermediate hidden interval is not asserted. The Quit dialog was confirmed and the application inventory then reported `org.dringg.phone.tauri.dev` stopped while the original `org.dringg.phone` app remained running.

This initial check exposed long audio-device labels. The later compact refinement uses full-width wrapping values; complete real MacBook device labels were verified natively, and the final browser suite checks their fit.

Separate native harnesses exercised production bridge code:

- Actual NWPathMonitor initial snapshot and no events after stop.
- Three actual CoreAudio listeners installed; a five-event injected burst produced one off-main callback after300ms; stop canceled pending delivery, listener removal errors were zero. Physical hotplug was not performed.
- An isolated bundled UN adapter posted then immediately stopped while the completion was pending; exactly one shutdown acknowledgement arrived, with no invalid callbacks. This did not request permission or prove authorized notification delivery/actions.
- Swift6 strict concurrency, optimized static bridge compilation passed for arm64 and x86_64. This is not an Intel app runtime test.

The final bundle links only system frameworks/libraries and the system Swift runtime; no Homebrew dependency paths were found. Packaging QA detected an executable-only resource signature, corrected by explicit Tauri ad hoc bundle signing. Hardened Runtime has exactly the microphone-input entitlement; `codesign --verify --deep --strict` passed after the correction; Info.plist, CodeResources and the audio-input entitlement were verified.

Native review found and resolved a history-callback microphone-gate bypass, notification shutdown/retraction race, duplicated Objective-C tray classes from two tray-icon versions, incorrect Settings permission destination and truncated copied SIP URI risk. Final code uses one Tauri tray backend, explicit native notification shutdown, exact raw URI copy, and separate sanitized display labels.

## Migration evidence

Ten linked fixture tests use the actual core schema, never production files. Tests cover a live-WAL online snapshot; unchanged source DB/WAL/contact bytes; account/history/contact UUID preservation; theme/tray/audio mapping; foreign/newer/orphan-WAL rejection; path separation;700/600 private permissions; no overwrite; credential read errors, partial write rollback and target file restoration.

Import is explicit and restricted to an empty Tauri store. Source credentials are read from the native generic-password service with uppercase UUIDs and copied to the isolated target service. Missing secrets remain visible for re-entry; no password is serialized in staging files or snapshots. Legacy `accounts.json`-only stores must first be upgraded by opening the original app. Real signing-protected user Keychain access, production migration and power loss across multiple-file commit remain unverified.

## Platform and release boundaries

Known notification limits: the official desktop plugin cannot retract delivered Windows notifications; its Windows/Linux permission query reports plugin permission as granted rather than reading the OS notification setting. Linux retraction depends on a live notification listener/server. macOS uses the separate UN adapter for accurate authorization and retraction. In-window and tray call actions remain the fallback.

An earlier Windows compile-only attempt was blocked by missing `llvm-rc`. That build blocker is now resolved: the Windows x64 Tauri release and real native archive cross-build successfully, as recorded below. Native Windows execution and Linux build/runtime remain unverified.

Remaining release gates:

- Signed/installed native incoming notification delivery, permission allow/deny, Answer/Decline/click/retraction.
- Audible ringtone in foreground/background/hidden states, physical microphone/speaker calls, permission allow/deny and actual hardware hotplug.
- Real sleep/wake and network transitions, Dock badge display, second-instance/native tray interactions and quit while calls are active.
- Production Keychain migration, full French catalog and VoiceOver review; multi-monitor/HiDPI checks beyond the host fullscreen smoke.
- Native Windows/WebView2 runtime tests; Linux/WebKitGTK application builds and runtime tests.
- Release identity, distribution signing/notarization and distribution-package validation.

## Reproduction and artifacts

Run `pnpm check:tauri`, `pnpm test:tauri`, `pnpm test:tauri:native`, `pnpm test:tauri:e2e`, then `pnpm build:tauri --bundles app` from the repository root after installing frontend dependencies and building the existing combined core archive. The root task runner prepares Homebrew Rust/Xcode or Windows MSVC. See `apps/tauri/README.md` for host prerequisites.

For live tests start `pnpm server:up`, source the git-ignored test-account environment with export enabled, set `DRINGG_IT_SERVER=127.0.0.1:5060`, then run `cargo test --manifest-path apps/desktop/Cargo.toml --offline -p dringg-app-core -p dringg-app-engine -- --nocapture`. Only one suite should use extension1003 at a time; never print credentials. These tests use temporary databases and in-memory secrets.

Release bundle:`build/tauri/release/bundle/macos/Dringg Phone.app` (23.92MiB). Debug:`build/tauri/debug/bundle/macos/Dringg Phone.app`. Generated test screenshots:`apps/tauri/test-results/settings-light.png`, `settings-dark.png`, `dial-compact.png`. Local ephemeral logs are `/private/tmp/dringg-*.log`; generated outputs are git-ignored.


## Native Android background calling (2026-11-16)

Earlier background-call baseline on macOS arm64/JBR: **75/75 JVM tests in both default and FCM variants**; the earlier full native run also
passed 221 core-logic and 26 binding tests. Native debug assembly, debug/release Kotlin compilation and lint passed with zero warnings/errors. The arm64
core was rebuilt. `minifyReleaseWithR8` passed; no signed release APK was built or published. The final diagnostic-only
build additionally passed 13 focused network tests, FCM debug/lint and release Kotlin compilation.

| Executed check | Result and scope |
|---|---|
| Native Android `EngineLifecycleTest` | 9/9 rerun against the fixed core, real JNI/native callback compatibility |
| Actual native TCP reset regression | Two cases/87 assertions passed on Darwin and Android: unanswered old-leg termination before reset, replacement-leg CANCEL cleanup |
| Android `BackgroundCallingServiceTest` | 2/2 with silent injected engine: stopped/destroyed activity, notices/Decline/cancellation/opt-out, automatic 30-second wake expiry and no phantom call |
| Android `FirebaseSetupTest` | Earlier 1/1 real GMS token for `dringgphone`; encrypted-vault round-trip/no AppState leak; no provider enrollment, incoming push, SIP startup or audio in this test |
| Hosted gateway source | Latest suite 134/134, including endpoint-readiness, asynchronous originate monitoring and strict numeric/startup fixture gates; isolated HTTP/SQLite/crypto/mocked FCM. Corrected image deployed, live HTTPS health 200; actual native parser proved against seven generated phones and seven trunks |
| Actual Asterisk harness | 20.6.0 aarch64 credential/URI/TLS/activation/reload/AGI-filter checks; evidence `/private/tmp/dringg-hosted-asterisk-source-evidence.json` |
| Live deployed gateway | Public HTTPS and SIP TLS, source-specific forwarding/host-input isolation, resource bounds, certificate renewal no-op and served leaf checks passed; existing app preserved on port 8080 |
| Real zero-account FCM v3 | Public HTTPS enrollment/token 204; ordinary `am kill`, stopped=false and no PID; actual server HTTP v1 send; new Android process/foreground service without Activity; no phantom call; lease expired in 30.1s; exact server installation, owned debug APKs and consumed host invitation cleaned up. Evidence `/private/tmp/dringg-real-fcm-wake-evidence-v3.json` |
| Actual synthetic SIPv2–v4 | Incoming leg observed: real AGI/FCM after ordinary process death/contact expiry, new process, TLS re-registration and actual native incoming SIP notice. v4 also proved received180, but overall fixture failed cancellation: active Android notice/lease remained after server call/Local/PJSIP channels ended. v3 inspection found Store ID1 Incoming +ID2 Ended with listener failures0. All v3/v4 fixture cleanup complete. No external provider/audio/media proof. Latest evidence `/private/tmp/dringg-real-sip-wake-evidence-v4.json` |
| SIPv5 diagnosis | Failed contact-verification gate; Incoming1 at693ms → network recovery1 at1520ms → Incoming2 at2310ms, both native-live. Exact trigger origin was not captured; full call flow did not pass. Follow-up cleanup succeeded |
| Final synthetic SIPv8 | PASS: live HTTPS/token acknowledgement, ordinary process death/contact expiry, real AGI/FCM → new Android process → TLS registration → actual incoming SIP/180, exactly one phone leg, no recovery through FIRST Store Ended, caller cancellation/retraction, lease expiry and exact module/revoke/debug-app cleanup. Later wake-only recovery after Ended was informational. Evidence `/private/tmp/dringg-real-sip-wake-evidence-v8.json` |
| Broader Darwin native suite | 323 CTest entries: 322 passed, zero failed, one CLI-live skip. Twenty additional internal environment/opt-in gates did not execute external-provider/public-trust cases. Actual local SIPp active/held/RTP/RTCP recovery and local TLS checks passed |

Firebase has both Android client registrations; the least-privilege sender's private RSA key was generated on the
server and never copied into Android. The endpoint-readiness image is deployed and corrected proxy APKs installed;
the complete synthetic incoming/cancellation/lease path passed. A single-use 24-hour invitation was issued after
explicit approval for manual emulator enrollment; issuance did not enroll the app or validate a provider call.
External-provider registration/INVITE forwarding, media, audible
ringing, screen lock and physical Doze/OEM behavior remain unverified. Explicit Force stop /
Stop still requires reopening. Android evidence does not change Tauri verification. Reproduction and exact limits:
[Android behavior and validation](ANDROID_BACKGROUND_CALLS.md).

## Compact window verification

User steering requested GPUI-sized UI. Native bounds are380×680 default,320×480 minimum. Ten browser tests now include both compact sizes in light/dark: every dial key/Call/bottom-nav button fits, no horizontal/document vertical overflow, settings selectors and contact/account editors fit, and compact axe scans have zero violations. Screenshots are `phone-380-light-dial.png`, `phone-380-dark-dial.png`, `phone-320-light-dial.png`, `phone-320-dark-dial.png` and matching settings shots under the ignored test-results folder. The window never expands merely to show Settings.

The final signed release was launched after the compact rebuild. Native screenshot was760×1360 physical pixels on the2× display, matching380×680 logical pixels. It showed the real engine ready, network online, TLS, all dial controls and five bottom-navigation items. The final bundle passed deep strict code-signature verification again.

## Audio/density refinement

14 frontend tests and12 browser tests pass after the screenshot feedback. Browser fixtures now provide realistic full audio-device labels. The compact suite checks that labels fit/wrap without clipping, the system-settings action is separated from the device panel, microphone selection persists through IPC, audio axe reports zero violations, and Mac window controls remain circular. Refresh and the microphone-settings native destination are checked. Screenshots `phone-{320,380}-{light,dark}-audio.png` were visually inspected. Native backend source did not change.

Final density/audio native verification: optimized bundle rebuilt through `pnpm build:tauri --bundles app`, strict deep code-signature verification exited 0, and the app was reopened. Native Audio Settings visually displayed complete French MacBook microphone/speaker labels, narrower controls/typography and separated system-settings action at the unchanged380×680 logical window. Real device settings were not changed during visual QA.

Window-size follow-up:320×560 added to existing380×680 and320×480 layout cases, both themes. All12 browser tests pass, including visible keypad/Call/navigation, no document overflow, audio values/accessibility and contact/account editor fit. Compact screenshots now include dimensions, e.g. `phone-320x560-light-dial.png`, to avoid filename collisions.

### Compact modal correction verification (2026-11-16)

- `cd apps/tauri && pnpm check`: exit 0, zero errors/warnings.
- `cd apps/tauri && pnpm test`: exit 0, 14 tests passed, including the existing import busy-state coverage.
- `cd apps/tauri && pnpm exec playwright test tests/browser/modal.spec.ts`: exit 0, eight cases passed in Chrome using test-only mocked IPC. Both 320 × 480 and 320 × 560 were exercised in English/French and light/dark. Assertions cover fully visible footer actions before and after advanced-field scrolling, dropdown placement, required-field saving, cancellation/Escape and focus return, and no document overflow.
- Inspected screenshot: `apps/tauri/test-results/account-modal-320x560-fr-light.png`; title, fields and Save/Cancel fit within the viewport. Native modal verification remains pending. The transfer and import footer conversions subsequently passed typecheck and the 14-test integration suite; the root integration pass will cover all modal consumers together.

### Availability UI integration (2026-11-16)

The consolidated Chrome suite passes 29/29 cases after the modal and footer changes. It includes eight account-form viewport cases, eight availability/contact cases, one connection-state case and the twelve earlier phone/settings cases. English/French, light/dark, 320×480 and 320×560 are covered; earlier 380×680 and larger layout checks remain. Keyboard selection/cancellation, focus return, fully visible actions, contact labels, no document overflow and applicable axe scans pass. All 17 frontend unit/integration tests pass, including agent discovery/action and rejected availability selection rollback. Svelte diagnostics and formatting report zero issues. Screenshots are in `apps/tauri/test-results/`.

The shared domain suite passes 272 tests, including restoration exactly once after a failed engine startup. Tauri native `cargo check --locked --offline` passes. Final native tests and rebuilt-bundle verification completed as below.

### Native availability and final bundle verification

- `pnpm test:tauri:native`: exit 0, 29 tests passed; strict Clippy passed. Old preference files default to Available, all four values round-trip and invalid status actions are rejected. Log: `/private/tmp/dringg-availability-native.log`.
- Six real SIP cases pass under ASan/UBSan with 229 assertions: PIDF/RPID PUBLISH and NOTIFY, opt-in/future accounts, rollback, incoming 486 without app events, CANCEL/slot reuse and unregister-pending behavior. Invalid enum arguments are tested through Rust FFI rather than manufacturing invalid C++ enum values. Logs: `/tmp/dringg-availability-tests.log`, `/tmp/dringg-availability-asan.log`.
- One live Asterisk1001 case passes with 40 assertions: Opus RTP continues through all status changes and a new outgoing echo call works in DND. Null audio; this is not physical-device evidence. Log: `/tmp/dringg-availability-live.log`.
- Six ABI/header/layout tests and one Rust availability/invalid-input/shutdown case pass. Logs: `/tmp/dringg-availability-sys-tests.log`, `/tmp/dringg-availability-rust-test.log`.
- Existing dev core selection `--test-case='*presence*,*account*' --no-colors=true`: exit 0, 43 cases and 2,171 assertions pass. This uses loopback fixtures without external account credentials. Log: `/tmp/dringg-own-regression.log`.
- Release executable: `pnpm build:tauri --no-bundle`, exit 0. Official `tauri bundle --bundles app`, exit 0 after the prior app was cleanly quit. `codesign --verify --deep --strict --verbose=2` passes. Canonical bundle: `build/tauri/release/bundle/macos/Dringg Phone.app`, 23.96 MiB. Logs: `/private/tmp/dringg-availability-release.log`, `/private/tmp/dringg-availability-bundle.log`.
- CUA reopened the final native bundle. The screenshot is 640×1120 physical pixels at 2×, matching the 320×560 default. Dial controls/navigation fit, the availability menu exposes all four French choices and Escape restores focus. The account form shows its title, fields and complete Save/Cancel footer within the window. No real account/credential was entered or availability preference changed during this smoke check.

PUBLISH acceptance is asynchronous and requires provider support; selected availability is not an acknowledgement from a production provider. DND enforcement is local. Windows/Linux availability runtime and the existing release gates above remain unverified.

### Requested desktop release rebuild (2026-11-16)

- `pnpm build:desktop`: exit 0; optimized arm64 GPUI binary, 36,251,744 bytes. Log: `/private/tmp/dringg-desktop-release.log`.
- `pnpm build:tauri --no-bundle`: exit 0; optimized arm64 executable. Log: `/private/tmp/dringg-desktop-tauri-release.log`.
- Official `tauri bundle --bundles app`: exit 0; canonical 23.96 MiB app bundle, local ad hoc signature. Log: `/private/tmp/dringg-desktop-release-bundle.log`.
- `codesign --verify --deep --strict --verbose=2`: exit 0; bundle valid on disk and satisfies its designated requirement. This build-only follow-up did not change implementation or repeat the prior test suites.

### Windows x64 single-executable release

All commands below completed with exit 0 unless a limitation is explicitly stated. This task built only Tauri, using a real Windows-native SIP core; no GPUI or Apple release build was run.

- `DRINGG_WINDOWS_CRT=static python3 scripts/build-openssl-windows-cross.py`: checksum-pinned OpenSSL 3.6.5, AMD64 MSVC ABI/static CRT. OpenSSL uses portable C (`no-asm`) and static libraries, with modules/DSO loading disabled. Log: `/private/tmp/dringg-windows-openssl-static.log`.
- `DRINGG_WINDOWS_CRT=static python3 scripts/build-media-windows-cross.py`: checksum-pinned Opus 1.6.1 and SQLite 3.54.1, static CRT; Opus SIMD and CPU dispatch preserved. Log: `/private/tmp/dringg-windows-media-static.log`.
- `DRINGG_WINDOWS_CRT=static python3 scripts/build-core-windows-cross.py`: PJSIP 2.17 and current core, 1,747/1,747 AMD64 COFF members, all 36 C ABI definitions, LIBCMT directives and no dynamic CRT directives. Link-smoke PE imports only Windows system libraries. Archive SHA-256: `ccdb411ad9b8e494d9b5b5131ad7460daff5308f84eaa4f6980ea9d37f496ccc`. Log: `/private/tmp/dringg-windows-core-static.log`.
- Tauri release build: `tauri build --runner cargo-xwin --target x86_64-pc-windows-msvc --config src-tauri/tauri.windows.conf.json --no-bundle`, with the static core prefix and `RUSTFLAGS=-C target-feature=+crt-static`. The autostart macOS-only method is now correctly platform-gated; the EXE uses the GUI subsystem. Log: `/private/tmp/dringg-tauri-windows-static-release.log`. Cross-SDK missing-debug-PDB linker warnings affect debug information, not the optimized executable.
- `python3 scripts/verify-windows-standalone.py`: verifies x64 GUI headers and rejects all non-system DLL imports, then stages `build/releases/windows-x64/DringgPhone-0.1.0.exe`, 23,044,096 bytes. SHA-256: `e640134abc7ad51c04b5d262f3eabccc028d8d434d645c5ae1f3851663ce53cf`. The release folder also contains `SHA256SUMS.txt` and `verification.json`; neither is an application dependency.
- `pnpm exec playwright test tests/browser/windows.spec.ts --workers=1`: four cases pass, Win32 navigator with mocked IPC, both compact sizes and themes; visible Windows controls and complete phone layout, expected minimize/maximize commands, no page errors/overflow. Log: `/private/tmp/dringg-windows-ui-smoke.log`.
- Host regression `pnpm test:tauri:native`: 29 tests and strict Clippy pass after the platform-gating correction. Formatting, Python syntax compilation and diff whitespace checks pass. No Windows runtime was executed.

The earlier 7.43 MiB installer with 12 app-local Microsoft runtime DLLs was superseded by the user's single-file requirement and moved to `build/windows-cross/superseded-dynamic-installer`. It is not the delivered release. The final EXE has no Visual C++ runtime, UCRT or third-party DLL imports. Windows system DLLs and the installed WebView2 runtime remain platform prerequisites. The executable is unsigned; native Windows/WebView2, hardware, permissions, credentials and SIP-provider tests remain open.

## Native Android incoming screen and sound update (2026-11-16)

Implemented CallStyle Answer/Decline, a non-exported secure call-only Activity, optional full-screen-access settings, and a visible microphone foreground-service handoff shared with the existing in-app Answer controls. Android owns the service’s actual incoming ringtone on a versioned channel; the process MediaPlayer is suppressed before posting and uses subscriber-ordered state when ownership is released. Foreground operation without the service keeps its single player. Fake/null-audio alerts remain silent, channel/user sound choices are respected, and no volume/DND override is introduced. Stale sessions/calls are rejected and failed native Answer restores a still-ringing call’s alert state.

Executed validation passed 7 ringtone ownership tests, 3 incoming-session policy tests and 66 core Store tests; native FCM debug/app-test assembly and lint passed with zero warnings/errors. A separate disposable Android 17/API37 arm64 AVD passed all 9 focused instrumented checks: 6 incoming-screen cases, 2 CallStyle/service lifecycle cases and 1 visible Answer with notification permission denied. These cover real OS permission-grant continuation, stale sessions, queued caller cancellation, long caller layout, microphone-type promotion, call-owned lifetime and ending cleanup using a silent fake engine. Foreground Answer remains available without notification permission; background waiting/push still requires it. Earlier SIPv8 validates cold SIP/notification lifecycle. Audible playback, automatic locked-screen delivery, secure-PIN permission flow, actual microphone/media and physical hardware remain unverified for this update. The user’s real-account AVD is preserved; injected tests run only on a separate disposable AVD. No Tauri verification changes. See [the Android record](ANDROID_BACKGROUND_CALLS.md).

Incoming-screen evidence: `/private/tmp/dringg-incoming-call-ui-validation.json`; native FCM debug APK SHA256 `5efb328d71e4fb628fdf16f27753062ee6773db34ed962199a2e2ab3a5b36496`. No distribution release was signed or published.

Synthetic visual QA also passed on the disposable AVD at 1080×2400/default font: a long caller stays within two ellipsized lines and both 64dp call actions plus Open app remain visible without overlap. Artifact: `/private/tmp/dringg-incoming-call-synthetic-layout.png`. This is fake fixture content; the test temporarily cleared and then restored `FLAG_SECURE`. No real-user screenshot was captured.


### Manual emulator handoff, 2026-11-16

The tested incoming-call build (`5efb328d71e4fb628fdf16f27753062ee6773db34ed962199a2e2ab3a5b36496`) was installed with `adb install -r` on the existing real-account emulator `emulator-5554`; the app UID was unchanged and no app data was cleared. Its AVD audio input/output were enabled. DringgPhone was removed from Recents normally, with Android stopped=false, and the display was put to sleep for the user's next real call. The manifest full-screen permission is granted; automatic full-screen presentation and audible output still await that call. Release Kotlin compilation and R8 also passed without release packaging, signing or publication. Evidence: `/private/tmp/dringg-incoming-call-ui-validation.json`.


### User-reported emulator confirmation, 2026-11-16

After the incoming-call UI update, the existing real-account emulator was closed normally from Recents with its display asleep and audio enabled. The user then reported that it works. This is user-reported confirmation of incoming ringing/call-screen behavior on that emulator; it is not independent evidence of physical-device behavior, answered microphone/media, secure-PIN handling, or hosted FCM delivery for that real SIP account. That historical build used an operator invitation; the newer saved-account setup revision below removes invitation entry from the user flow.

## Native Android saved-account setup and Offline update (2026-11-16)

Current source removes invitation entry and extra signup from the user flow: explicit consent for an existing saved SIP account establishes installation-key-bound access automatically, acknowledges the current FCM token, then uploads only that account’s provider credentials. A bounded/cancellable in-memory request handles asynchronous tokens and rejects changed account settings; no secret enters UI state.

Direct/Hosted routing is independent of On/Off. Hosted Off persists an encrypted desired intent, unregisters/persists locally before requesting the cloud pause, and retains its route with pending/unknown remote state on failure. Cold restoration and native binding forwarding prevent paused re-registration. Resume restores current push parameters. Use direct SIP instead preserves On/Off; Disconnect hosted calling and go offline disables affected profiles before confirmed remote cleanup. Separate phone/gateway and timestamped provider status replace the ambiguous bare Registered badge.

Final native FCM Android validation passed all 113 app JVM tests across 18 suites with zero failures/errors/skips, debug assembly and zero-warning/error lint. The final upload-race regressions also verify pending-setup edit/delete/availability guards and rejection of stale returned credentials without auto-deleting remote accounts. This includes automatic enrollment, pending-token consent continuation/cancellation, Offline/retry/status handling, native paused forwarding and late-Incoming terminal cleanup. Actual Android Keystore enrollment instrumentation passed 1/1 on disposable emulator-5556, with four frozen-Python and four independent Java P256 proof verifications, lost-reply recovery, key/bearer reconstruction and revoke→fresh-bearer enrollment using the same key. Two fixture revocations and cleanup completed; it used zero SIP accounts. The schema5 gateway image is deployed; all 9 public HTTPS automatic-enrollment smoke checks passed with exact ephemeral cleanup and no SIP accounts. The final debug APK was installed with -r on the real-account emulator with unchanged UID, no cleared data and no private-value reads. At that rollout checkpoint the gateway had zero provider accounts; it did not verify real-provider hosted routing/media. Backend source passed 134 tests and actual isolated Asterisk REGISTER→Expires:0/200→registration-object removal→Disabled→resume proof; this is synthetic evidence. Earlier incoming-screen release Kotlin/R8 passed without release packaging/signing. Real external-provider/new-client deployment, actual media and physical-device gates remain separate. Tauri verification is unchanged. See [the Android record](ANDROID_BACKGROUND_CALLS.md).

The new incoming-availability guard rejects late/new Incoming events for Off or retired accounts before ringtone/notification projection and queues native rejection off the event thread. Existing calls are preserved. Real terminal events still retire any preceding media-only placeholder so rejected calls cannot leave a ghost live call. This closes the asynchronous unregister/pending-network window without claiming the external PBX has already acknowledged a pause.

Saved-account/Offline checkpoint: **113/113 app JVM tests**, zero-warning/error lint and debug build passed. Native FCM debug APK
SHA256 `aa6db40e8dc7b7a19e9a81b14436fbcd25d21fbd64555a722cab01e322ebc313`; backend image
`3839918f94165a9e543169a0409a4dff3b99864e8ab0b5570db3fd9404dbf07a` is deployed. Nine public automatic-enrollment/
revocation smoke checks passed with exact cleanup. The final APK was installed with `-r` on emulator-5554 with
unchanged UID and preserved data, then launched. Real-provider hosted routing/media and physical-hardware behavior
were not verified by that checkpoint; credential upload requires explicit account consent.

## Native Android Settings simplification checkpoint (2026-11-16)

The new source uses collapsed Hosted calling/Call permissions/About cards, secondary details and concise English/French copy. The locale regression has been expanded from `strings.xml` to every XML text bundle, including hosted, incoming-call, background and Settings resources.

| Check | Current evidence |
|---|---|
| Final combined app JVM tests, native FCM debug/app-test assembly and lint | 120/120 tests passed, zero failures/errors/skips; assembly passed in 16 seconds; lint zero warnings/errors |
| All-resource English/French key, kind and format-argument parity | Passed: no missing French/translatable keys, resource-kind or numbered-argument mismatches |
| Collapsed/expanded Settings, account actions and consent | 4/4 passed on final APK `82035297…414c37`, no fake API mutations or credential text in semantics |
| English/French and large-font layout on disposable emulator-5556 | EN/FR × font-scale 1/1.5 passed; 20 new synthetic screenshots; representative final main/details/large-text consent views inspected without clipping/localization issues |
| In-place update on real-account emulator-5554 | `install -r` passed; UID/data preserved; MainActivity launched; no uninstall/reset/private UI or log reads, or injected tests |

The additional status/presence cases cover unsupported hosted presence staying Unknown, visible-reader leases and refresh shutdown, stale observations expiring, pending Off retention and Off committing while a blocked GET's later response is discarded. Automatic status GETs run outside the mutation mutex. The 113-test saved-account/Offline build and deployed schema5 image above remain historical checkpoints. No new physical-device, microphone/media or Tauri verification is claimed.

Earlier layout build evidence: `/private/tmp/dringg-settings-layout-build-evidence.json`; log: `/private/tmp/dringg-settings-layout-build.log`.
The earlier layout APK SHA256 was `125095faaa8617d140b98983aa44a472390ffe60caca2c0e051c126b216481c7`.
Final combined build evidence is `/private/tmp/dringg-hosted-status-fix-build-evidence.json`;
app APK SHA256 `82035297eed6a587d3ce800eff73b8c7cdaa41d4275e2e8f0c8ad19918414c37`,
app-test APK SHA256 `88bbe3f07251346676bf9a60f48d0dace4acaea04ddc2f7667db90427e641441`.

Final UI evidence is `/private/tmp/dringg-settings-layout-validation-final.json`; preserving-install evidence is
`/private/tmp/dringg-settings-preserved-emulator-evidence.json`. The UI harness renders Settings content with
safe-drawing padding, without production bottom tabs. It uses actual target/test app locales and test-local
Compose Density/Configuration font scale rather than changing system font settings. Text assertions reject
ellipsis and line/height overflow with a one-physical-pixel rounding tolerance. No native SIP, Firebase or live
gateway was used by these cases. Owned debug/test apps and locale overrides were cleaned, and emulator-5556 stopped.
Synthetic screenshots are under `/private/tmp/dringg-settings-layout-qa-1794860869` (English) and
`/private/tmp/dringg-settings-layout-qa-1794860920` (French); no real-user screenshot was captured.

### Hosted outgoing and provider reachability

`tests/integration_outgoing.py` passed all four actual Asterisk cases in a network-none, UID 100, read-only container with ephemeral registry/key/certificates and a loopback synthetic provider. The cases used a numeric target, configured provider username, provider-domain URI and different-domain URI. They verified TLS phone challenge/authentication, provider REGISTER and INVITE MD5 challenge/authentication with distinct auth/AoR usernames, exact expected caller identity and target user, 180 Ringing, matching CANCEL/200/487/ACK and zero remaining channels. A semicolon/backslash/internal-space password authenticated successfully. Native/SIP bodies and credentials were not emitted. Evidence: `/private/tmp/dringg-hosted-outgoing-native-evidence.json`. This is protocol/route evidence, not external-provider acceptance or answered media.

The test confirms that foreign URI hosts are replaced by the configured provider address; arbitrary-domain calling is not established. Exact Asterisk 20.6 source supports only MD5 outbound digest; SHA-256-only authentication is a known capability limit, not a diagnosed cause for this provider.

Credential-free live metadata showed current native configuration acknowledgement and failed upstream registration; “Rejected” merges timeouts and explicit SIP failures. One controlled current-registration retry yielded only a fixed no-response flag. Separate synthetic probes resolved the same IPv4: Mac OPTIONS received SIP404 in approximately 16 ms; gateway OPTIONS timed out after 4 seconds. TCP was refused from the Mac and timed out after 3 seconds from the gateway. The scoped UDP allow counter increased by 1 and observed drop counters stayed 0. These observations support a source-dependent reachability difference; they do not locate the exact filtering point or prove a password error.

The user confirmed that WeAccess (`centrex.weaccess.pro`) blocks non-French source IPs and the hosted server was then in Amsterdam. Current hosted WeAccess delivery therefore requires French egress or a provider exception. The user selected their own French server and authorized migration; staging evidence follows. A support note is prepared at `/private/tmp/dringg-weaccess-connectivity-note.txt` and has not been sent. No real provider credentials or private account identities are recorded here.

## French migration staging evidence (2026-11-16)

| Check | Executed result and limit |
|---|---|
| French preflight | x86_64,4 CPUs, approximately 8 GiB RAM / 4 GiB available and 799 GiB free;21 running/26 total containers; native Caddy owns 80/443; gateway's SIP/API/RTP listener ports free. Free host ports do not prove Freebox WAN forwarding. |
| Docker network | Existing `172.31.0.0/16` overlaps the original gateway subnet; `172.30.84.0/24` / `172.30.84.2` selected without overlap. |
| Portable bootstrap/firewall source | 7 focused tests passed, including defaults, custom configuration and invalid/public/reserved/mismatched/injection values rejected before runtime files or firewall work. Bash syntax and actual Compose JSON default/custom checks passed. |
| Frozen full backend suite | 140/140 passed in 4.965 seconds; isolated fixture tests, no real provider credentials or migration activation. |
| Derived French image | `sha256:b02518e12817f911c9bf880335fcc428e764f341f67b82662a6280e048151761`; all 12 base RootFS layers preserved plus one entrypoint copy; actual image default/custom configuration and entrypoint hash verified in a network-none container. No native/public listener started. |
| Existing services | All 26 preflight container IDs/states unchanged after staging/build/smoke. |
| TLS metadata | French Caddy 2.10.2/CertMagic 0.24.0. Old phone certificate hostname matches and has 89 days remaining; sidecar contains only SAN/issuer metadata and no private-key/password/token material. Only the phone resource is planned for bootstrap, excluding the old ACME account key. Renewal has not been forced or verified on the new host. |
| Live migration gates | Final encrypted-data transfer, activation, NAT/public-port readiness and DNS cutover **not yet performed/verified** at this checkpoint. |

The original runtime image `3839918f…` imported into Docker 28 as
`fbf889e1f91a1f4f262f0d6b4281020316a6c301b5bad5264eef62f52c870729`; all 12 RootFS diffIDs and effective
runtime configuration were verified despite normalized legacy image metadata. The derived image uses that exact
French image ID as its base and labels the original source image.

Evidence: `/private/tmp/dringg-france-preflight-network.json`, `/private/tmp/dringg-france-caddy-preflight.json`,
`/private/tmp/dringg-france-migration/image-transfer-evidence.json`, `network-image-evidence.json`,
`network-source-stage-manifest.json` and `backend-network-full-tests.log` in the same migration directory.
These are staged-source/resource checks; they do not establish real WeAccess registration, calls, media or physical Android behavior.

### Initial activation probe: failed, subsequently resolved by public DNS

The coordinator subsequently installed the cached phone certificate/key/JSON with private Caddy ownership and
added a managed Let's Encrypt-only phone site through a validated import/reload. The Caddy PID and all previous
hostnames were preserved. A private empty probe registry and gateway secret files were prepared; only the five
scoped gateway units and dedicated firewall were installed/activated. Public DNS remained unchanged.

The new gateway failed bootstrap with the fixed unavailable diagnostic, HTTPS 502 and SIP TLS EOF. This is a
failed readiness gate at that checkpoint; the public-DNS correction and final cutover below resolved it. Final encrypted production-data transfer, healthy service
readiness, public-port/NAT verification and DNS cutover were incomplete at that checkpoint and are closed by the final cutover below. No raw logs, provider credentials or private account identities are recorded here.

### Public DNS correction and user DDNS update

The controlled bridge probe confirmed a DNS dependency: with the default resolver, native PJSIP startup was not
ready within 15 seconds; changing only the service resolvers to `1.1.1.1`/`1.0.0.1` allowed native boot and queries to
complete with a clean exit under the same bridge/user/resource limits. Compose now specifies those two public
resolvers, preserving all private-egress blocks and image `b02518e1…151761`. The revised source passed 141/141
backend tests, including actual Compose JSON assertions for both original/French network profiles. The French
probe used the equivalent scoped deployment override; no image rebuild was needed.

During migration the coordinator observed the user's concurrent Cloudflare change: DNS-only
`phone.dringg.com` CNAME `keytrap.ddns.net`, resolving to `82.66.253.245`, with no AAAA record. The coordinator
preserves that DDNS alias and does not claim to have edited the record. This supersedes the earlier unchanged-DNS
checkpoint. Final encrypted production-data transfer and production readiness/call verification remain pending;
a clean empty-registry probe does not establish a completed migration.

DNS source evidence: `/private/tmp/dringg-france-migration/public-dns-source-validation.json` and
`/private/tmp/dringg-france-migration/backend-public-dns-full-tests.log` (141/141, zero failures/errors/skips,
4.862 seconds). Compose SHA256 is `27e93ffa31c2b39a72a4d205c1b7b88413701afe6168d2cf66eee817adbe4d34`;
entrypoint, firewall and derived image are unchanged from the verified portable-network build.

## Final French cutover verified (2026-11-16)

The completed French gateway runs image `b02518e12817f911c9bf880335fcc428e764f341f67b82662a6280e048151761`
at public IPv4 `82.66.253.245`, using private bridge `172.30.84.0/24` / `.2`. The canonical Compose DNS fix is
promoted; the equivalent override was removed with byte-equivalent effective JSON and no restart. Source validation
passed 141/141 tests with zero failures/errors/skips. The initial bridge-default-DNS failure is resolved by explicit
public resolvers; the private-egress policy and image are unchanged.

| Final gate | Executed evidence |
|---|---|
| Encrypted final data | Five encrypted transfer files (four secrets plus consistent schema5 DB); one account/device/installation/token/tenant, zero calls; enrollment/revocation records preserved and all vault records validated. Final registry directory UID 100/mode 0700 and files mode 0600. |
| Provider state | Actual native and stored registration Registered 1, generation 46/applied 46, zero channels. Phone TLS contacts 0 at verification; no phone call is inferred. |
| Public endpoint | Normal DNS/system-trusted HTTPS health 200 and anonymous accounts 401 reach `82.66.253.245`; trusted hostname-TLS 443/5061/5081 and reachable TCP 5080 pass from the old host. SIP served leaf matches staged certificate. |
| DNS ownership | User’s DNS-only `phone.dringg.com` CNAME `keytrap.ddns.net` preserved, resolving to France without AAAA; coordinator did not edit the record. |
| Network and runtime | All 36 intended NAT mappings exact; scoped firewall verified; UID 100/read-only/cap-dropALL/no-new-privileges/pids 96/memory 384 MiB/cpu 0.75/no Docker auto-restart and exactly two public DNS servers preserved. |
| Service lifecycle | French gateway/firewall/renewal timer enabled/active; renewal oneshot exit 0. Old gateway/container stopped cleanly (exit 0); old main and timer inactive/disabled. Expected Compose stop-status 130 was separately cleared, without restarting old native code. |
| Existing applications | All 26 pre-existing French container IDs/states and 7 other old-host containers preserved. |
| Old proxy retirement | Only the uniquely identified five-line phone site removed after a root-private mode 0600 backup; every other byte and four remaining hostname/full-route/upstream semantics preserved. Validation used existing process environment privately; same-PID Caddy reload passed. |
| Temporary access/transfer cleanup | Approved temporary authorized-key line removed with all other lines preserved; local keypair, recipient private key and initial/final exchange plaintext duplicates removed. Old private DB/secret backup retained. No French temporary access remains. |

The consolidated record is `/private/tmp/dringg-france-migration/migration-completion-evidence.json`. Phase evidence
in that directory is `final-encrypted-stage-evidence.json`, `public-final-readiness-evidence.json`,
`freebox-final-readback-20261116.json`, `bootstrap-dns-diagnosis-evidence.json`, `public-dns-source-validation.json`,
`french-final-server-evidence.json`, `old-final-server-evidence.json`, `final-registration-status-evidence.json`,
`temporary-access-cleanup-evidence.json` and `old-proxy-retirement-evidence.json`.
The old proxy backup remains only on that host at
`/root/dringgphone-migration-backups/caddy-retirement-20261116T211937Z/Caddyfile.original`.

The server migration/cleanup gates are complete. Real incoming/outgoing calls, FCM wake, answered media, forced
ACME renewal and reboot after migration were not exercised. The real-account emulator was unavailable/ADB not
connected; no private UI/log reads, resets or injected tests occurred there during migration. Earlier Android 120,
four Settings cases and SIPv8 retain their original scopes. Retain the old private backup without re-enabling a stale
writer; any rollback after new traffic must preserve newer Offline/revocation state.


## Hosted caller-name encoding correction (2026-11-16)

| Gate | Executed evidence |
|---|---|
| Backend source | 150/150 tests passed, including 9 new recovery/privacy/protocol regressions. Frozen `call_worker.py` SHA256 `daeb45702cea03793b8c0d13305420b6a44db28909b2517164db31a5ed716c2d`, mode 0755. |
| Actual native fixture | 4/4 network-none Asterisk 20.6 cases at 96 PIDs/384 MiB/0.75 CPU: raw UDP-provider → raw From/AGI → production worker → TLS-phone cases. Baseline loss reproduced; Latin-1 and CP1252 quotes repaired; valid UTF-8 not rewritten; number/presentation preserved; cancellation ended with zero channels. |
| Android provenance | Existing installed APK/native artifact contains the incoming sanitizer; stripped executable code/constants match the linked binary. JNI uses byte arrays and standard UTF-8, not modified UTF-8. No Android rebuild or device mutation. |

The worker-only French image `10dad1631db620ac10adfbcf4d9de714fde0362da961edca43871ca51aedc430` is deployed. Remote 4/4 image validation passed under the same limits; public health 200, anonymous-account 401 and hostname-trusted SIP TLS 5061 passed. Provider registration is Registered with zero channels, and the gateway/renewal timer are active. Database/secret mounts, runtime isolation, DNS/network and all 26 other containers were preserved. Real-provider repeat calls, Android notification display after this fix and answered media remain separate field checks.

Evidence: `/private/tmp/dringg-caller-encoding-build-evidence.json`, `/private/tmp/dringg-caller-encoding-native-evidence.json` and `/private/tmp/dringgphone-caller-native-provenance.json`. No real provider, FCM or user data was used by these local fixtures.

The first packaged native fixture failed at its readiness gate before caller cases. A fixture-only change uses 250ms polling and a bounded 45-second startup budget; the unchanged production worker then passed all four cases under the exact resource limits. This is test-harness timing evidence, not a proven CPU-starvation cause or a production readiness/policy change. Limited-run evidence: `/private/tmp/dringg-caller-encoding-limited-native-evidence.json`.

Rollout evidence: `/private/tmp/dringgphone-caller-release/build-result-1fb3076dcf8f.json`, `activate-result-1fb3076dcf8f.json`, `post-status-1fb3076dcf8f.json` and `public-final-evidence.json`. The last three filenames are in the same private release directory. No Android rebuild, install or data change was made.

Temporary private upload/archive/SFTP proof copies were removed; private release/proof records were retained, no new SSH credential was created, and final status remains Registered/zero channels with gateway/renewal timer active. Consolidated evidence: `/private/tmp/dringgphone-caller-release/caller-encoding-completion-evidence.json` (mode 0600).
