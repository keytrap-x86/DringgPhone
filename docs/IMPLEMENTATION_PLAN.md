# Tauri migration implementation plan

The native macOS apps remain the functional reference. This plan records work packages against the current repository and evidence. Implementation and compile success are not the same as release verification. User production data, physical hardware, OS permission flows, and untested platforms remain explicit release gates.

## Work packages and status

| ID | Work / ownership | Status and evidence | Remaining acceptance gate |
|---|---|---|---|
| DISC-1 / DISC-2 | Feature and native-platform audit — discovery owners | Complete; source behavior recorded in `FEATURE_PARITY.md`; native audit informed platform boundary and unimplemented macOS adapters | None for discovery; keep the matrix current as behavior changes. |
| ARCH-1 | Isolated Tauri app architecture, Rust command/event boundary and identity — root/backend | Implemented. Svelte/Vite app is separate; native apps remain intact; dev identity is `org.dringg.phone.tauri.dev`; serial `CoreEngine` worker and typed IPC bridge exist. | Final review of commands/capabilities and exact bundled identity before release. No Windows/Linux validation. |
| UI-1 / UI-2 | UI SDK foundation and Svelte screens — frontend | Implemented. Svelte 5, strict TypeScript, Tailwind v4, Lucide and UI SDK; all phone/settings screens, themes/locales, custom chrome, scrolling forms and availability. Zero diagnostics, 17 unit/integration and 29 mocked-IPC Chrome tests pass. | Broader populated/failure native smoke, full French/VoiceOver and hostile SIP-field review. |
| QA-UI | Browser/accessibility verification — frontend/QA | Complete for stated scope: 17/17 frontend tests, 29/29 Chrome E2E, applicable light/dark axe checks with zero violations; both languages and 320×480/560 covered. Browser tests use mocked IPC. | Does not prove every native bridge or screen-reader behavior; gates remain under UI-2/release. |
| QA-CORE | Shared Rust behavior and real SIP adapter — core/backend | Complete for stated scope: 271 domain tests, 11 adapter unit tests, 2 live Asterisk tests passed; live cases cover registration, SRTP echo, hold/resume, DTMF, RTP stats, failed transfer and persisted history. Null audio. | Actual audio, incoming calls and packaged native end-to-end remain pending. |
| NATIVE-1 | Native Tauri worker, keyring, preferences, file/audio services, tray and lifecycle — native/backend | Implemented. Serial CoreEngine worker, native services and persisted availability. Strict Clippy and the 23.96 MiB release bundle pass; 29 native tests pass, including 10 migration fixtures. | Real Keychain permission/access and physical/OS behavior listed in release gates below. |
| NATIVE-APPLE | Apple bridge: notifications, CoreAudio, NWPath/wake, Dock badge, NSSound, AVFoundation — native Apple | Implemented and compiled. Strict optimized Swift builds for arm64 and Intel; native C harness verified initial NWPath snapshot/stop cleanup and three CoreAudio listeners, 300 ms burst debounce, off-main callback, cancellation and clean listener removal. Pending-notification add/shutdown harness passed. | Real notification permission/action/retraction, audible transitions, physical devices/hotplug, sleep/wake and production bundle permission behavior. |
| MIGRATION | Explicit SQLite/credentials/preferences/contacts copy with rollback — migration owner | Implemented with SQLite Online Backup for live WAL source, credential/preferences/contact import and rollback; 10 fixture tests pass. Separate long-URI fidelity and clipboard-boundary regressions also passed. | Never test against a user's production data without an explicit isolated/authorized procedure. Verify production Keychain access separately. Legacy JSON-only case directs user to upgrade in native app then retry; preserve source. |
| QA-DESKTOP | Real Tauri bundle and desktop interaction — root/native | A 23.92MiB release bundle passed. CUA observed French readiness/registration/TLS, actual MacBook audio choices, fullscreen enter/restore, minimize/launch restore, and Quit confirmation/shutdown inventory. Original Swift app remained running. | Close/action did not establish hidden-window intermediate state because CUA auto-reactivates it. Repeat packaged notification, incoming call, tray, close-to-background, and multi-call tests with reliable observation. |
| QA-PLATFORMS | Windows and Linux portability — platform owners | Windows x64 optimized Tauri EXE now builds with static native/CRT libraries; GUI PE and system-only imports verified. Four Windows chrome browser cases pass with mocked IPC. Linux was not run. | Execute on real Windows/WebView2 and verify OS/media/provider behavior; build/runtime test Linux. Compilation and browser fixtures do not establish native runtime parity. |
| RELEASE | Final evidence and release readiness — root/QA | Implementation and evidence reconciliation complete; interactive/hardware/distribution gates remain open and are recorded in `TEST_REPORT.md`. | Reconcile fresh test totals and URI fix, packaged runtime gates, localization/VoiceOver, permissions, hardware, platform scope, and distribution requirements. No signing/publishing is implied. |

## Release gates

1. **Preserve the executed baseline.** 29 native tests, 17 frontend tests, 29 browser E2E, strict Clippy and the optimized bundle pass; keep evidence separate from the remaining runtime release gates.
2. **Exercise real incoming notification behavior** in a bundled app: authorization allow/deny, Answer/Decline, click routing, stale-notice retraction and shutdown races.
3. **Exercise real audio and call paths:** audible ringtone foreground/background/hidden, microphone permission allow/deny, physical calls, CoreAudio unplug/replug and fallback/return, and sleep/wake plus network changes.
4. **Treat data as user data:** verify Keychain service/item compatibility and the explicit import/rollback against isolated copies only; preserve source database and legacy files. Legacy JSON-only migration requires native-app upgrade then retry.
5. **Complete accessibility/localization:** full French catalog review, VoiceOver, populated/hostile SIP values, multi-monitor and HiDPI/fullscreen.
6. **Do not claim other-platform support** until Windows build/type-check/runtime and Linux build/runtime pass. Windows is currently blocked at compile tooling; Linux is unrun.

The source-app features that do not exist in the macOS reference—global shortcuts, call URL schemes, updater, and auto-start—are not baseline parity requirements. Optional added behavior must remain clearly identified as an extension.

Windows GPUI build maintenance (2026-11-27): refresh the default core through `build:core:windows` before `build:desktop` invokes offline Cargo. Preserve unchanged archive timestamps to avoid redundant relinking. Acceptance is a successful release build after the stale-core failure and a repeat build with no native rebuild/archive rewrite; record executed evidence in `TEST_REPORT.md`. Explicit custom core paths remain caller-managed, and existing runtime release gates retain their scope.



## COMPACT-UI acceptance

Root owns native380×680/min320×480 bounds and bottom-nav integration; the design agent owns compact reflow and browser regressions. Acceptance: both dimensions in light/dark have no horizontal overflow, keypad/Call/navigation remain in the viewport, settings/selects/contact/account dialogs remain reachable, and native packaging retains valid local signature. No automatic widening during navigation.

## Native Android background calling follow-up (2026-11-16)

Implemented: opt-in service/notifications, bounded FCM wake, separate `dringgphone` Firebase client, saved-account
hosted enrollment, server-acknowledged token readiness before provider upload, encrypted storage, preserved original
settings, fail-closed routing/UI cleanup and active-call guards. Startup account replacement, network baseline/wake
handling and native unanswered-call reset cleanup are hardened and tested.

The authorized hosted service is deployed at `phone.dringg.com`, preserving the existing host app via
loopback API 8091. Real zero-account FCM v3 proved public HTTPS enrollment/token acknowledgement and server push →
cold Android process/service without an Activity, followed by 30.1-second expiry and complete fixture cleanup.
The bounded native endpoint-readiness image is deployed. Final synthetic SIPv8 passed AGI → FCM → cold Android →
TLS re-registration → incoming native SIP/180, one leg with no recovery until its first Ended event, caller
cancellation/retraction, lease expiry and exact cleanup. The tested debug APK is ready; an explicitly approved
single-use 24-hour invitation was issued for manual enrollment on the visible emulator. No automatic enrollment
or provider-credential upload was performed by that handoff.
Remaining field gates: external-provider registration/INVITE, physical audio/media, notification denial,
screen lock and Doze/OEM behavior. Telecom remains separate. Force stop /
Stop requires reopening. No Tauri package is completed by Android evidence. See
[Android behavior and validation](ANDROID_BACKGROUND_CALLS.md).

## Screenshot follow-ups: compact size, forms and availability

- Keep default 320×560 and minimum 320×480; retain compact typography and full-width audio-device selectors.
- Bound modal height to the viewport, scroll the body and keep header/actions visible; cover account, contact, transfer and import forms.
- Add persisted own availability and localized contact presence. Apply DND before account restoration; reject new incoming calls in the core before app notifications/ringing.
- Validate SIP behavior, preference compatibility and small-window keyboard/accessibility behavior; build the release executable separately and package it after clean app shutdown.

Complete for the local macOS scope: 17 frontend tests, 29 browser tests, 29 native tests/strict Clippy, 272 domain tests, six sanitized SIP cases and live media/outgoing coverage pass. The 23.96 MiB signed bundle was rebuilt without replacing the running app, then packaged after clean shutdown and reopened. Native 320×560 layout, account footer and availability choices were observed. Existing OS/provider/hardware release gates above remain unchanged.

## Windows release follow-up complete for build scope

The user's single-EXE requirement supersedes the initial installer containing app-local runtime DLLs. The delivered Windows x64 portable executable is 21.98 MiB, with no non-system DLL imports; all 1,747 native archive members are AMD64 COFF and all 36 C ABI functions are present. The final artifact and checksum are under `build/releases/windows-x64`. No GPUI or Apple release was rebuilt for this Windows task. Windows execution and distribution signing remain open validation gates.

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

Implementation is complete in source: collapsed Hosted calling and Call permissions under Calling; secondary help and connection observations behind disclosures; compact provider status in the account card; About/diagnostics disclosure; shorter English/French copy and localized demo labels. Consent, error/pending state and availability/routing behavior are retained.

The combined Settings/status source passed all 120 app JVM tests, native FCM debug/app-test assembly, zero-warning/error lint and the expanded all-resource locale regression. Final APK `82035297…414c37` passed all four EN/FR × font-scale 1/1.5 synthetic Settings-content cases, with 20 screenshots and representative visual inspection. Disposable-emulator cleanup completed. Its in-place install on emulator-5554 preserved UID/account data and launched MainActivity. The Settings/status handoff is complete within that scope; physical-phone and real-provider gates are separate.

The follow-up correctness work is implemented: unsupported hosted presence stays Unknown; safe provider status refreshes only while Settings is STARTED, expires after 60 seconds and cannot block Off or apply a late response to another intent/session. A blocked-GET regression verifies local Off and remote pause commit before the stale observation returns.

Four actual isolated Asterisk outbound cases passed; generic MD5 authentication, From identity and cancellation are established for the synthetic provider. Arbitrary contact domains and SHA-256-only provider authentication remain limitations. The user confirmed that WeAccess blocks non-French source IPs and the previous gateway was in Amsterdam. Independent same-DNS Mac/cloud probes differ and the controlled current registration retry produced only a no-response diagnostic; those probes do not identify the exact filter. The user selected their own French server for the gateway and authorized migration. The prepared support note remains unsent. Earlier release/deployment gates remain as recorded above.

## French gateway migration handoff (2026-11-16)

Completed: private-network portability and public-DNS correction (141/141 source tests), verified derived image,
consistent encrypted schema5 transfer with full vault/enrollment/revocation preservation, managed phone-domain TLS
bootstrap without an ACME account key, scoped firewall/units,36 exact NAT mappings, public health/hostname-TLS and
real provider registration. The user’s `phone.dringg.com` CNAME to `keytrap.ddns.net` is preserved. The old gateway/timer
are disabled and old phone proxy is retired with a private backup; all existing containers/other routes are preserved.
Temporary migration keys, authorized access and exchange plaintext duplicates are removed. No stale database restore
or old private backup deletion was performed.

French image `b02518e1…151761` is active at `82.66.253.245`; provider generation 46/applied 46 is Registered with 0 channels.
The initial bridge-DNS failure is resolved by the exact public resolver pair, without a firewall relaxation or image
rebuild. Completion evidence: `/private/tmp/dringg-france-migration/migration-completion-evidence.json`.

Remaining field checks are post-migration incoming/outgoing calls, FCM wake, answered media and reboot recovery.
The real-account emulator was unavailable; no private UI/log/data operations were performed. Historical Android
and Tauri validation remains unchanged, and no new physical-device result is claimed.


## Hosted caller-name encoding correction (2026-11-16)

Complete in source: narrowly conditional raw-From legacy display recovery before the forwarded phone leg, with privacy/mismatch/length/protocol guards. The full backend suite passed 150/150 tests. Four isolated network-none Asterisk 20.6 cases under the 96-PID/384 MiB/0.75-CPU limits reproduced the pre-fix loss and verified repaired Latin-1/CP1252 smart quotes plus unchanged valid UTF-8 on the actual TLS phone From header; cancellation left zero channels. Android/JNI/notification code and APK `82035297…414c37`/native core `f0777527…8053c` are unchanged. Binary/source provenance confirms the existing native legacy fallback and byte-array UTF-8 bridge; no Android rebuild is needed. The worker-only French image `10dad1631db620ac10adfbcf4d9de714fde0362da961edca43871ca51aedc430` is deployed. Remote 4/4 image validation passed under the same limits; public health 200, anonymous-account 401 and hostname-trusted SIP TLS 5061 passed. Provider registration is Registered with zero channels, and the gateway/renewal timer are active. Database/secret mounts, runtime isolation, DNS/network and all 26 other containers were preserved. Real-provider repeat calls, Android notification display after this fix and answered media remain separate field checks.
