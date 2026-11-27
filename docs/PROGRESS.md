# Tauri migration progress

Updated 2026-11-16. This is the resumption checkpoint. Feature detail is in [`FEATURE_PARITY.md`](FEATURE_PARITY.md); release gates and ownership are in [`IMPLEMENTATION_PLAN.md`](IMPLEMENTATION_PLAN.md). The final executed checks and platform boundaries are recorded in [`TEST_REPORT.md`](TEST_REPORT.md).

## Windows desktop build repair (2026-11-27)

Fixed `pnpm build:desktop` failing with unresolved `dg_engine_set_availability`: the existing Windows core archive
predated the current C ABI. The task now refreshes the default core through the incremental Windows build before
offline Cargo. Packaging preserves unchanged archive timestamps and validates a temporary archive before replacing
the previous one. The release build passed on Windows x64/MSVC; the 38,957,056-byte executable is at
`build/desktop/release/dringg-desktop.exe`. A second build passed with Ninja reporting no work and both archives
and the executable retaining their lengths and modification times. Syntax/whitespace checks passed. This is GPUI
build evidence only; no application runtime, hardware, Tauri or other-platform verification was added.


## Android release artifact (2026-11-16)

The signed production APK is built at `build/releases/DringgPhone-0.1.0-arm64-v8a-release.apk` with
native SIP, Firebase hosted calling and normal audio. Version 0.1.0/code 1; 14,118,044 bytes;
SHA256 `ca1aa4d35eaece5ffbdee9a4b8989df40cf16690fcbcbb6897b5be0694ee39c0`.
App ABI filtering now matches the binding's `dringg.abis` setting, preventing dependency libraries from
advertising unsupported architectures. Release/R8 assembly, signature verification and 16 KB ZIP/native
alignment passed. Lint has zero errors and one ARM64-only ChromeOS ABI warning. No installation,
publication or new runtime call evidence; exact checks are in `TEST_REPORT.md`.

## Compact window requirement (2026-11-16)

The user requested the same small footprint as GPUI. Tauri now defaults to380×680, minimum320×480, centered; the old1120×760 default is removed. At narrow widths the sidebar is replaced by five-item bottom navigation, the dialer has no aside/card framing, and settings/editors/lists reflow with vertical scrolling. Wide layout is available only when the user explicitly enlarges the window. The optimized bundle is about24MiB (current GPUI executable33.22MiB). Compact browser coverage includes both sizes and both themes; final signed native package verification passed:actual380×680 logical window, real engine ready/TLS and all bottom navigation visible.

## Implemented work

- **Discovery/architecture:** audited native behavior and existing Rust crates. Tauri is a separate app using the GUI-independent core and has isolated dev identity `org.dringg.phone.tauri.dev`; existing macOS apps remain intact.
- **Frontend:** UI SDK-based Svelte 5 screens for Dial, Calls, History, Contacts, Accounts and General/Audio Settings; keyboard commands, themes, English/French surface, custom chrome. Strict TypeScript/Svelte check reports zero diagnostics. 14 frontend tests and 12 Chrome E2E tests pass with mocked IPC; tested light/dark axe checks report zero violations.
- **Shared SIP behavior:** 271 domain tests, 11 adapter unit tests and 2 live Asterisk scenarios pass. Live scenarios use null audio and cover registration, SRTP echo, hold/resume, DTMF, RTP stats, failed transfer and history.
- **Native Tauri/macOS:** serial `CoreEngine` worker, keyring adapter, preferences, contacts/file dialogs, native notifications, network/wake and audio bridges, Dock badge, ringtone, microphone gate, dynamic tray and lifecycle are implemented. 28 native tests including 10 migration fixtures, long-URI fidelity and clipboard boundary regressions passed. Strict Clippy and the optimized release bundle passed. Native clipboard is write-only; migration and rusqlite compile only on macOS.
- **Apple bridge evidence:** strict optimized Swift builds succeeded for arm64 and Intel. C harness exercised actual initial NWPath snapshot and stop cleanup; three CoreAudio listeners, 300 ms burst debounce, off-main delivery, cancellation and zero listener-removal errors. Pending-notification add/shutdown harness passed.
- **Desktop observation:** French readiness/registration/TLS status and real MacBook audio choices observed; fullscreen enter/restore, minimize/launch restore, Quit confirmation and shutdown inventory observed. Original Swift app remained running. CUA reactivates after close/action, so intermediate hidden-window behavior was not asserted.

## Current owners and open gates

| Work | Status | Remaining evidence |
|---|---|---|
| Final native test/report reconciliation — root/native | Complete:28 native tests,14 frontend tests,12 browser E2E, strict Clippy, optimized bundle | Remaining release gates are physical/interactive/platform checks below, not missing implementation. |
| Packaged OS permission flows — native Apple | Implementation/bridge compiled; runtime gate open | Real notification allow/deny, Answer/Decline/click/retraction; Keychain access; microphone allow/deny; shutdown races. |
| Physical media/provider behaviors — native/QA | Code present, not verified on hardware/provider | Audible ringtone, physical calls/audio, hotplug/fallback/return, actual network transition and sleep/wake. |
| Existing-user data — migration/root | Copy/rollback implemented and fixture-tested; user-data gate open | Test only isolated source copies; verify access to existing production Keychain items and actual migration permission/backup. Legacy JSON-only case requires native-app upgrade then retry. |
| Localization/accessibility — frontend/QA | Tested subset only | Full French review, VoiceOver and populated hostile SIP text/layouts. |
| Windows/Linux — platform owners | Not verified | Windows compile-only was blocked by missing `llvm-rc`; it is not a successful type-check. Linux was not run. Complete build and runtime checks for each before claiming support. |

## Reproducible commands and artifacts

Commands already used for the frontend scope:

```sh
pnpm --dir apps/tauri check
pnpm --dir apps/tauri test
pnpm --dir apps/tauri exec playwright test
pnpm --dir apps/tauri build
```

Native Tauri check/build entry points:

```sh
pnpm test:tauri:native
pnpm build:tauri
```

Shared live SIP command (requires the local test server and test-only account environment described in `TEST_REPORT.md`):

```sh
cargo test --manifest-path apps/desktop/Cargo.toml --offline -p dringg-app-core -p dringg-app-engine -- --nocapture
```

Observed browser artifacts are generated/ignored screenshots: `apps/tauri/test-results/settings-light.png`, `apps/tauri/test-results/settings-dark.png`, and `apps/tauri/test-results/dial-compact.png`. The generated release bundle is `build/tauri/release/bundle/macos/Dringg Phone.app` (23.92MiB with native clipboard support); it is git-ignored. The combined native core archive is `build/desktop/core-macos-aarch64`.

## Limits

No full parity, release readiness, or Windows/Linux support claim. Real incoming permission/actions, audible/hardware call behavior, sleep/wake, production credentials and migration, VoiceOver/full French, and Windows/Linux runtimes remain unverified. Global shortcuts, call URL schemes and updater are absent in the macOS reference. Optional auto-start is an extension, not source-app parity.


## Native Android incoming-call repair (2026-11-16)

The report concerns Android Force stop / Stop, which requires reopening. Ordinary closure now has permanent opt-in
registration and a bounded FCM wake path. The separate `dringgphone` Firebase project and production/debug clients
were created; configuration stays ignored. Hosted enrollment/routing includes invitation/per-account consent,
current-token HTTP 204 readiness before provider credential upload, encrypted local records, preserved original
provider settings, fail-closed metadata/UI cleanup and protected live calls. Gateway source targets `phone.dringg.com`.

Executed behavior checks: 221 core/26 binding tests and 75/75 app tests in each default/FCM variant, native debug
builds, debug/release Kotlin compilation, zero-warning lint and R8 release code/minification pass. Android 17 arm64 passed 9 native
lifecycle/callback and two actual native TCP cases with 87 assertions; earlier 2 service and 1 real-GMS token checks passed.
Gateway source and isolated Asterisk 20.6.0 aarch64 configuration/TLS/activation/reload/AGI-filter checks passed;
the gateway/fixture suite passes 134/134. No signed release
APK was built or published.

The authorized gateway is deployed at `phone.dringg.com`; HTTPS/SIP TLS, source-specific network isolation, resource
bounds and certificate renewal checks passed. Host API 8091 preserves the other app's 8080. Real zero-account FCM v3
passed HTTPS enrollment/token 204, ordinary process death, server HTTP v1 send, new process/service without Activity,
no phantom call, 30.1-second lease expiry and precise server/app/invitation cleanup. The native endpoint-readiness
image is deployed. Final synthetic SIPv8 passed actual AGI/FCM → cold Android → TLS re-registration → native incoming
SIP/180, exactly one phone leg, zero recovery through the first Ended event, caller cancellation/retraction, lease
expiry and all module/server/app cleanup. A wake-only recovery after Ended was recorded separately. The earlier
mid-call reset/orphan was reproduced natively and fixed; v5 did not identify the reset's exact trigger origin.
The tested debug APK and an explicitly approved single-use 24-hour invitation are ready for manual emulator
enrollment. The invitation is stored only in private files outside the repository; no automatic enrollment or
provider-credential upload was performed by this handoff. Physical beta validation still requires an Android tester.
External-provider INVITEs, audible ringing/media and physical Doze/OEM behavior remain unverified.
Tauri progress is unchanged. See
[Android implementation and validation](ANDROID_BACKGROUND_CALLS.md).


## Density and audio view refinement (2026-11-16)

User requested both a denser whole interface and a correction to truncated audio labels/spacing. The compact profile now uses12px body text,16px page titles,28px controls,30px titlebar and46px bottom navigation. Audio selectors are full width with complete wrapping device names; the system-settings action is separated by12px. Redundant audio tagline removed and Refresh names its actual action. Window remains380×680/min320×480. Svelte diagnostics0,14 unit tests and12 browser tests pass; browser coverage now exercises actual-length audio choices, selection, nonclipping, footer gap and audio accessibility at both compact sizes/themes. Signed native rebuild and real-device visual check are the remaining handoff steps for this refinement.

Density/audio refinement complete: signed macOS rebuild and strict bundle signature verification pass. The final native app is open on Audio Settings; real MacBook microphone/speaker names are fully visible, controls are denser and the system-settings action has a clear gap. Window remains380×680.

## User-selected window size (2026-11-16)

The latest screenshot establishes320×560 logical pixels as the default. Minimum remains320×480; typography/control density is unchanged. Browser regressions cover320×560,320×480 and380×680 in light/dark:12/12 pass. Signed rebuild/default-size native verification follows.

The running app has an open native file dialog. Preserve it:compile with`--no-bundle`, then package a separate target directory instead of replacing the in-use bundle. The new default is source-configured320×560; no further density change.

### Compact modal layout correction (2026-11-16)

The shared UI SDK modal now keeps its header and optional action footer outside a bounded, independently scrolling body. The account editor uses this footer for Save/Cancel; call transfer and macOS import confirmation also use the footer. Transfer submissions reject duplicate attempts and prevent cancellation while dispatch is pending. The 320 × 560 default and 320 × 480 minimum window sizes are unchanged.

Executed evidence: Svelte check reported zero errors/warnings; all 14 integration tests passed. Eight browser account-modal cases passed across 320 × 480/560, English/French and light/dark, checking initially visible actions, advanced-field scrolling, dropdown use, required-field Save, Cancel/Escape focus return and absence of document overflow. The French 320 × 560 account screenshot was visually inspected: the entire dialog and footer remain visible. These checks use test-only mocked IPC; native validation of this modal correction is pending.

## Compact forms and availability completed (2026-11-16)

The app defaults to 320×560, minimum 320×480. The account dialog now has a fixed header and Save/Cancel footer with a scrolling body. Contact, transfer and import forms use the same footer structure. Own availability is persistent and backed by real SIP presence; DND rejects new incoming calls before app events while allowing ongoing media and outgoing calls. Contact presence has localized text and dots, with Unknown distinct from Offline. SIP connection is shown separately from the selected availability.

Validation passes: 17 frontend tests, 29 Chrome browser cases, zero Svelte/format diagnostics, 29 native tests and strict Clippy, 272 domain tests, six ASan/UBSan SIP cases, six ABI tests, one Rust availability test, one live Asterisk media/outgoing case and 43 existing presence/account regressions. Review caught and resolved unregister-pending refresh and deferred-rejection slot reuse. Only the macOS core was rebuilt; all three existing XCFramework slices were retained and iOS archives verified unchanged.

The release executable was built with `--no-bundle` while the prior app ran. Once the app was idle with no draft, it was quit through its confirmation flow, officially bundled and ad hoc signed, and reopened at the same canonical path. Deep strict signature verification passes; bundle size is 23.96 MiB. Native screenshot was 640×1120 physical pixels on the 2× display, confirming 320×560 logical pixels. All dial controls/navigation fit; all four French availability choices were observed. The repaired empty account form is left open, with Save/Cancel visible inside the window. No account or credential was entered during verification. Other platform/provider/hardware release gates remain as recorded above.

## Requested desktop release rebuild (2026-11-16)

Both release targets rebuilt successfully: `pnpm build:desktop` produced the arm64 GPUI executable at `build/desktop/release/dringg-desktop` (36,251,744 bytes); `pnpm build:tauri --no-bundle` followed by official `tauri bundle --bundles app` produced the canonical 23.96 MiB macOS app. The user closed the running app before packaging. Deep strict Tauri signature verification passes. No implementation changes or additional runtime claims accompany this build.

## Windows Tauri single-file release (2026-11-16)

Created the requested Windows x64 Tauri release from macOS. A complete real Windows SIP toolchain was provisioned and checksum-pinned native dependencies cross-compiled. The user then required one executable with no loose DLLs; all native libraries were rebuilt with `/MT`, Rust with `+crt-static`, and UCRT was kept static by bypassing Tauri's hybrid-runtime helper. The earlier runtime-DLL installer is superseded and archived outside the release folder.

Final artifact: `build/releases/windows-x64/DringgPhone-0.1.0.exe`, 23,044,096 bytes (21.98 MiB), SHA-256 `e640134abc7ad51c04b5d262f3eabccc028d8d434d645c5ae1f3851663ce53cf`. Verified x64 GUI subsystem and only Windows system DLL imports: no MSVCP, VCRUNTIME, UCRT or third-party DLLs. All frontend assets and native libraries are embedded; Windows' installed WebView2 runtime remains required. It is unsigned and has not been executed on Windows.

Actual compilation exposed and fixed the macOS-only autostart builder call and the missing Windows GUI subsystem attribute. Four Windows chrome/layout tests pass in Chrome with mocked IPC; host-native 29 tests and strict Clippy pass after the autostart correction. The final native archive contains 1,747 verified AMD64 COFF members and all 36 public C ABI definitions. No existing Apple/GPUI release artifacts were modified.

## Native Android incoming screen and sound update (2026-11-16)

Implemented CallStyle Answer/Decline, a non-exported secure call-only Activity, optional full-screen-access settings, and a visible microphone foreground-service handoff shared with the existing in-app Answer controls. Android owns the service’s actual incoming ringtone on a versioned channel; the process MediaPlayer is suppressed before posting and uses subscriber-ordered state when ownership is released. Foreground operation without the service keeps its single player. Fake/null-audio alerts remain silent, channel/user sound choices are respected, and no volume/DND override is introduced. Stale sessions/calls are rejected and failed native Answer restores a still-ringing call’s alert state.

Executed validation passed 7 ringtone ownership tests, 3 incoming-session policy tests and 66 core Store tests; native FCM debug/app-test assembly and lint passed with zero warnings/errors. A separate disposable Android 17/API37 arm64 AVD passed all 9 focused instrumented checks: 6 incoming-screen cases, 2 CallStyle/service lifecycle cases and 1 visible Answer with notification permission denied. These cover real OS permission-grant continuation, stale sessions, queued caller cancellation, long caller layout, microphone-type promotion, call-owned lifetime and ending cleanup using a silent fake engine. Foreground Answer remains available without notification permission; background waiting/push still requires it. Earlier SIPv8 validates cold SIP/notification lifecycle. Audible playback, automatic locked-screen delivery, secure-PIN permission flow, actual microphone/media and physical hardware remain unverified for this update. The user’s real-account AVD is preserved; injected tests run only on a separate disposable AVD. No Tauri verification changes. See [the Android record](ANDROID_BACKGROUND_CALLS.md).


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

## Native Android Settings simplification (2026-11-16)

The source now presents compact Accounts, Calling and Appearance sections, with Hosted calling, Call permissions and About collapsed initially. Detailed help and connection observations are available on demand; the account card retains the provider-status summary. English/French copy and demo labels are localized and shorter. Consent dialogs, pending operations, errors and existing On/Off/Direct/Hosted behavior remain intact.

The combined Settings/status build passed 120/120 app JVM tests, native FCM debug/app-test assembly and zero-warning/error lint, including all-resource locale parity. The final `82035297…414c37` APK passed all four synthetic English/French × font-scale 1/1.5 Settings-content cases, with 20 screenshots and representative visual inspection. Disposable fixture cleanup completed. The same APK was installed with `-r` on emulator-5554, preserving UID/data, then MainActivity launched; no private UI/log reads or synthetic tests ran there.

Hosted presence now stays Unknown because it is unsupported. Provider status refreshes only while Settings is STARTED, expires after 60 seconds and uses off-lock HTTP reads with route/session/visibility checks before accepting results. Local Off remains responsive while a status read is blocked.

Four isolated actual Asterisk outbound cases passed digest authentication, From/target-user forwarding and cancellation cleanup. The user then confirmed that WeAccess blocks non-French source IPs and the hosted server was then in Amsterdam. Independent same-DNS Mac/cloud probes support the reachability difference: only the Mac received a SIP response, while the gateway and controlled current-registration retry recorded no response. They did not identify the exact filter. “Rejected” is a general Asterisk failure enum, not evidence of rejected credentials. The user selected their own French server and authorized migration. The support note remains unsent. At the diagnostic checkpoint Amsterdam-hosted WeAccess calls were blocked; successful real-provider calling and new Tauri verification are not claimed.

## French gateway migration complete (2026-11-16)

The gateway is live on the user’s French server at public IPv4 `82.66.253.245`, image
`b02518e12817f911c9bf880335fcc428e764f341f67b82662a6280e048151761`. The user’s DNS-only
`phone.dringg.com` → `keytrap.ddns.net` CNAME was preserved; normal public DNS/HTTPS requests reach France.
The coordinator did not edit that record. The real provider registration is now Registered: generation 46/applied 46,
zero channels at verification. This closes the Amsterdam source-IP restriction for registration; calls are a separate gate.

The consistent encrypted schema5 transfer preserved one account/device/installation/token/tenant, enrollment and
revocation records, with zero calls and every vault record validated. The old gateway and renewal timer are disabled;
its container exited 0. Only its five-line phone proxy site was retired after a private backup, preserving every other
byte and all four remaining hostname/route/upstream semantics; Caddy reloaded with the same PID. The old private
registry/secret backup remains intact. All 26 existing French and 7 other old-host containers were preserved.

Source validation passed 141/141 tests. The initial bridge-DNS bootstrap failure was resolved by explicit
`1.1.1.1`/`1.0.0.1` resolvers without relaxing private-egress rules or rebuilding the image. Public health 200,
anonymous-account 401 and hostname-trusted TLS 443/5061/5081 passed; TCP 5080 and all36 intended NAT mappings were
verified. Temporary migration access, keypairs and exchange plaintext duplicates were removed, with other authorized
keys preserved. Final evidence: `/private/tmp/dringg-france-migration/migration-completion-evidence.json`.

Post-migration real calls, answered media, FCM wake and reboot recovery were not exercised. The real-account emulator
was unavailable for these server checks; its private UI/logs/data were not read or reset. Earlier Android 120-test,
four-case Settings and historical SIPv8 evidence retain their original scopes. No new physical-device or Tauri
verification is claimed.


## Hosted caller-name encoding correction (2026-11-16)

The accent loss was reproduced in Asterisk before the Android event path. The hosted worker now repairs only a public caller name that already contains U+FFFD, when the raw SIP From display is malformed UTF-8 and its bounded lossy form exactly matches Asterisk’s current name. It uses a whole-display Windows-1252 fallback before a literal AGI caller-name update. Valid Unicode, restricted/anonymous identities, mismatches, oversized and escaped/unsupported headers are left unchanged; number and presentation are preserved. The full backend suite passed 150/150 tests. Four isolated network-none Asterisk 20.6 cases under the 96-PID/384 MiB/0.75-CPU limits reproduced the pre-fix loss and verified repaired Latin-1/CP1252 smart quotes plus unchanged valid UTF-8 on the actual TLS phone From header; cancellation left zero channels. Android/JNI/notification code and APK `82035297…414c37`/native core `f0777527…8053c` are unchanged. Binary/source provenance confirms the existing native legacy fallback and byte-array UTF-8 bridge; no Android rebuild is needed. The worker-only French image `10dad1631db620ac10adfbcf4d9de714fde0362da961edca43871ca51aedc430` is deployed. Remote 4/4 image validation passed under the same limits; public health 200, anonymous-account 401 and hostname-trusted SIP TLS 5061 passed. Provider registration is Registered with zero channels, and the gateway/renewal timer are active. Database/secret mounts, runtime isolation, DNS/network and all 26 other containers were preserved. Real-provider repeat calls, Android notification display after this fix and answered media remain separate field checks.
