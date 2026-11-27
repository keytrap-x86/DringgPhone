# DringgPhone design system

## MyGo/main integration checkpoint (2026-11-27)

Production Mac and standalone Windows workflows coexist. Merged release wiring pins `org.dringg.phone.mygo`, ignores `DRINGG_APP_ID`, uses canonical `MyGoProduction*` helpers and retains `MyGoRelease*` aliases. Main's Windows core refresh, offline Cargo and atomic archive/timestamp staging behavior are preserved.

Merged-tree validation passed with readonly module flags: `make build vet modcheck check-no-web test-short`, covering root/bridge build+vet, module verification/tidy-diff, four-target dependency/no-web guards, native bridge default/no-inspector tests and all root-module headless **short** suites. [Go check log](../build/merge-backups/20261127T104827Z/main-go-checks.log). Full-app cross-build, all-package vet and nested bridge build also passed for Windows amd64 and arm64; these are compile-only checks. The additional Windows amd64 static dgcore compile check passed too.

Default/release targeted checks across six packages plus root identity/profile tests passed; Node staging tests passed 7/7 after resolving `scripts/run.mjs`, and all seven PowerShell files parsed, including main's Windows core-build script. Parity/gap reconciliation passed for 1,314 rows, 207 mentioned IDs and 171 flagged IDs; 24 proposals and all row states/counts remain unchanged.

The dated Mac 14-fixture and Windows eight-test artifact evidence below retains its original pre-merge source pins; the binaries were not rebuilt from this merged tree. No new application GUI, native Windows execution, provider or hardware result is claimed. Artifact hashes and pending field gates are unchanged.

## Production Go/MyGo macOS builds (2026-11-27)

Current production ZIPs, both macOS 14+: [ARM64](../build/desktop-mygo/dist/production-0.1.0-20261127/dringgphone-mygo-0.1.0-macos-arm64-release.zip), **13,221,030 bytes**, SHA256 `bf7f275d626376c94a1dd31abf8d2eb2c7ef8be6a2904df98085c740c54d9a11`; [Intel x86_64](../build/desktop-mygo/dist/production-0.1.0-20261127/dringgphone-mygo-0.1.0-macos-x86_64-release.zip), **13,941,976 bytes**, SHA256 `aa0967c34ff06b136ec67cc2d079a2fa4d0690d5e30b647ee634683580dbe72c`. Developer ID signature, accepted notarization/stapled ticket, strict codesign and Gatekeeper assessment pass for the canonical and extracted apps; extracted bytes/modes match. [Production release report](../build/desktop-mygo/dist/production-0.1.0-20261127/RELEASE-REPORT.json).

Seven mandatory headless tests per CPU passed with the exact production cores: **14 total, no skips**. These harness executables were built **without the release tag**, using null audio, TLS disabled, temporary persistence/in-memory credentials and refused loopback only; Intel ran under Rosetta on Apple Silicon. They do not execute the production app, normal production trust, real stores, GUI or physical Intel hardware. [ARM64 core fixture receipt](../build/desktop-mygo/dist/production-0.1.0-20261127/headless-validation-arm64/PACKAGED-CORE-VALIDATION.json), [Intel core fixture receipt](../build/desktop-mygo/dist/production-0.1.0-20261127/headless-validation-amd64/PACKAGED-CORE-VALIDATION.json).

Go/MyGo **production 0.1.0** now uses `org.dringg.phone.mygo`, `Dringg Phone.app` and the production `release` tag. It is separate from Dev `org.dringg.phone.mygo.dev`, native `org.dringg.phone` and Rust `org.dringg.phone.desktop`. Release builds ignore `DRINGG_APP_ID`; data/cache/log folders use `DringgPhoneDesktop.org.dringg.phone.mygo` and credentials use `org.dringg.phone.mygo.sip`. There is no automatic import or read of Dev/legacy data.

The tracked `mygo.release.json` and production locales feed a frozen private staging project through `make package-macos-release` / `make finalize-macos-release`; the Dev configuration is preserved. Builds use `release,mygo_nodownload,mygo_noinspector`, CGO off, normal TLS and production SDK metadata. Independent relinking matches all 13 file-backed sections for each CPU; BuildInfo confirms tags/CGO, without claiming extracted linker flags. Identity/storage/default and release fake suites, targeted race, release vet and no-web checks passed. See [identity validation](../apps/desktop-mygo/.local/mygo-production-identity-validation.json).

No graphical app, real credential store, production data, physical Intel Mac or provider recovery was exercised. The current Android production 0.1.7 and deployed backend/HTTPS scope below are unchanged; public gateway SIP 5061 verification remains incomplete. No parity state/count is promoted; earlier signed Mac Dev archives remain historical.

## Production Android field build (2026-11-27)

The production Android 0.1.7/code 8 package keeps the existing UI and direct-account behavior. It uses `org.dringg.phone` and the established production certificate, preserving the production update identity; the earlier `.dev` artifact is a separate historical build. No new visual, accessibility, device or audio execution is inferred.

Production [universal release APK](../build/releases/android-direct-recovery-0.1.7-20261127/DringgPhone-0.1.7-direct-recovery-universal-release.apk): **26,767,758 bytes**, SHA256 `a905feddbe4b08f3ee602a5b7e554fb29c2fd01ab5892050166f10d7743b3802`; Android 8/API 26+, target 37, ARM64 + x86_64. R8/resource shrinking, non-debug/non-demo configuration, native SIP, FCM, real audio, production signature continuity and 16-KiB native/ZIP checks pass. The independent R8 audit verifies the recovery/header/strict epoch parsing and guarded native registration chain in the actual APK. [Build receipt](../build/releases/android-direct-recovery-0.1.7-20261127/BUILD-RECEIPT.json), [independent audit](../build/releases/android-direct-recovery-0.1.7-20261127/INDEPENDENT-APK-VALIDATION.json).

JVM evidence is **447 passing results: 224 tests rerun (27 binding + 197 app), 223 core results reused unchanged**; binding/app used the available DebugUnitTest tasks; no release-JVM-variant execution is claimed. Release lint has zero errors and two known ChromeOsAbiSupport warnings. No APK installation, device launch, real provider recovery/call, push delivery or physical audio was executed. The [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) and [aggregate receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) now select the production APK. Signed Mac artifacts, deployed backend/HTTPS status, incomplete public gateway SIP 5061 verification and parity totals below are unchanged; earlier Android Dev checkpoints are historical.

MyGo release/build integration (2026-11-27): `mygo.release.json` supplies the `Dringg Phone` release display name and
`org.dringg.phone.mygo` identity, while `mygo.json` retains Dev branding. `pnpm release:desktop:mygo` embeds the same
visual resources in the fully static Windows EXE; the Dev ZIP workflow remains available. Controls, tokens, strings
and interaction behavior are unchanged; build/package checks add no visual or accessibility evidence.

## Signed MyGo macOS field builds (2026-11-27)

Historical signed **Dev** packages: the [production Go/MyGo profile](#production-gomygo-macos-builds-2026-11-27) above now defines the current MyGo release identity; these Dev artifacts remain preserved separately.

Intel and Apple Silicon field packages retain the existing UI, incoming card and draft-preserving foreground behavior. Both use the same Dev identity and visual resources. Signing/notarization changes package trust; it adds no rendered, accessibility, focus or hardware-audio validation.

Current archives: [Intel x86_64](../build/desktop-mygo/dist/direct-recovery-window-intel-developerid-20261126T2322Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2322Z-macos-intel-notarized.zip), **13,942,112 bytes**, SHA256 `729d06b56fe32b16fcb192b58d4a9753de66c36c79ff13791691bcfd4e6aa169`; [Apple Silicon arm64](../build/desktop-mygo/dist/direct-recovery-window-arm64-developerid-20261126T2322Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2322Z-macos-arm64-notarized.zip), **13,221,155 bytes**, SHA256 `0d7a2c39ccab4c9ff1ac66d0e0656dcdca3b2d43b3379a331b02497a777748f0`. Both require macOS 14+ and keep `org.dringg.phone.mygo.dev`.

Both packages have Developer ID signatures (team `5547MCNU8G`), hardened runtime, secure timestamps, main-app audio-input entitlement only, accepted notarization and stapled tickets. Strict signature, ticket and Gatekeeper assessment pass on the build Mac, including the extracted archives. Seven tests using the exact signed Intel core passed under Rosetta with no skips; ARM64 reuses prior lifecycle evidence with unchanged Mach-O sections/payload after signing. No app GUI, physical Intel Mac, microphone or provider recovery was executed. [Intel receipt](../build/desktop-mygo/dist/direct-recovery-window-intel-developerid-20261126T2322Z/BUILD-REPORT.json), [ARM64 receipt](../build/desktop-mygo/dist/direct-recovery-window-arm64-developerid-20261126T2322Z/BUILD-REPORT.json) and [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) record exact scope. Android and deployed backend/HTTPS status below are unchanged; public gateway SIP 5061 verification remains incomplete. Parity totals and the 24 remaining proposals are unchanged.

## Startup, reopen and incoming field build (2026-11-27)

Historical ad hoc package checkpoint: its Mac ZIP is superseded by the [signed Intel/ARM64 packages](#signed-mygo-macos-field-builds-2026-11-27). Its source tests and backend/Android scope remain applicable as recorded.

The requested incoming-foreground correction preserves existing incoming cards, control styles and form drafts. Ordinary launch and explicit Dock/Finder reopen show/restore the main surface; each new ringing ID presents it once. Subsequent registration/presence updates and user blur do not reclaim focus. The inactive popup remains a fallback when the main lacks focus. A13 supersedes PDN-4's former flash-only recommendation, without accepting other differences.

Current [Mac arm64 Dev ZIP](../build/desktop-mygo/dist/direct-recovery-window-20261126T2306Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2306Z-macos-arm64.zip): **13,208,913 bytes**, SHA256 `3f49e0bf253848b0c9b4b234ff06baf5d95caa37734d87706d614001488643fa`; [build receipt](../build/desktop-mygo/dist/direct-recovery-window-20261126T2306Z/BUILD-REPORT.json). Android's universal Dev APK is unchanged: SHA256 `ed88836c977e551e936eeabc204ac1e23fb4b98ca1150eb5754012c1c98ad7f5`; [Android receipt](../build/field-tests/2026-11-26-direct-recovery/Android/20261126T221809Z/BUILD-RECEIPT.json). The [aggregate receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) and [updated field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) identify the current packages and safe Dev installation.

Affected headless suites passed; the final reopen delta passed three repetitions, targeted race, vet and no-web checks, with independent review. Mac signature/extracted-tree checks pass, and the packaged core matches the exact library already covered by seven lifecycle tests. No GUI/device/provider execution is inferred. Current parity remains **1,101 tested, 90 ported, 75 gaps, 48 n/a, 0 todo**, including 48 unaccepted divergences and **24 proposals**.

Backend deployment **succeeded**: schema 9 is active with service/timer running, image `sha256:28db36d9b43784647676813ee8cd197a34701f5cd484c9e5b4a49bdb67c0deb2`; see the [deployment receipt](../build/releases/direct-recovery-gateway-20261127.json) and [actual cutover record](../build/field-tests/2026-11-26-direct-recovery/Backend/remote-20261127/cutover.json). Public HTTPS coordination is healthy (health 200, protected accounts 401), and hostname-verified Tailscale TLS 1.2 passed. Public gateway SIP port 5061 refused connections from Mac/server; a possible shared-LAN hairpin remains unproven, so full public SIP verification is incomplete. The fixture smoke was explicitly skipped without writes. The direct WeAccess field test uses the provider's own SIP route plus HTTPS coordination and may proceed; actual provider recovery, GUI/device behavior and audio remain unverified.

## Local direct-recovery build checkpoint (2026-11-26)

The Android Dev APK in this historical checkpoint is superseded for delivery by the [production Android build](#production-android-field-build-2026-11-27); its earlier test scope remains recorded below.

Historical checkpoint: its Mac ZIP is superseded by the [2026-11-27 field build](#startup-reopen-and-incoming-field-build-2026-11-27); Android is unchanged. Backend status below describes that earlier checkpoint.

The field packages reuse the existing UI and direct-account controls. Recovery adds no consent, account-enable change or hosted-routing requirement. The field guide below distinguishes the Dev identities from production and preserves existing compatible Dev data. Direct recovery does not require FCM/provider-upload consent. Packaging and seven headless Mac packaged-core lifecycle tests add no physical-device, OS-window, accessibility or audio verification.

Artifact SHA256 identities are Mac `1b207089f107a2d77cfe03560aba0ba2445511d3b89aa8a6f8aea9e6bada9e13` and Android `ed88836c977e551e936eeabc204ac1e23fb4b98ca1150eb5754012c1c98ad7f5`. Receipts: [Mac build](../build/desktop-mygo/dist/direct-recovery-20261126T2220Z/BUILD-REPORT.json), [packaged-core lifecycle](../build/desktop-mygo/dist/direct-recovery-20261126T2220Z/PACKAGED-CORE-VALIDATION.json), [Android build](../build/field-tests/2026-11-26-direct-recovery/Android/20261126T221809Z/BUILD-RECEIPT.json). The [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) and [aggregate receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) preserve identities, installation cautions and exact paths.

Backend status at this checkpoint: **not deployed**. The v2 bundle was uploaded through Termius to the verified root session on `srv-dev100.100.200.2`; preflight stopped on 15 inherited AppleDouble metadata entries missing from the manifest. Actual runtime files match, and read-only schema8 integrity/foreign-key checks pass; a strict manifest correction is being prepared. No service cutover or successful direct-provider recovery is claimed. Earlier dated deployment and release records below remain historical.

## Full release rebuild (2026-11-18)

All existing application targets have been rebuilt without UI, source or version changes. Compact notices, accessibility, rendered states and main-screen observation checks below retain their original source-pinned scope; they were not reexecuted as new UI tests during this rebuild.

Fresh evidence covers application compilation, packaging/signatures and asset identity. New runtime checks are isolated macOS GPUI and headless Linux GPUI render/clean shutdown, plus Linux Tauri eight-second process survival only. No new Apple, Android or Windows production UI verification is claimed. Current artifacts and execution scope are recorded in [TEST_REPORT.md](TEST_REPORT.md); receipts: [Apple](../build/releases/rebuild-apple-20261118.json), [Android](../build/releases/rebuild-android-20261118.json), [Windows](../build/releases/rebuild-windows-20261118.json), [macOS Rust](../build/releases/rebuild-macos-rust-20261118.json), [Linux](../build/releases/rebuild-linux-20261118.json) and [final aggregate](../build/releases/rebuild-final-20261118.json). The deployed gateway and its no-daily-quota policy are unchanged.

## Main-screen master observation (2026-11-17)

The native main notice now updates from authority publication without requiring navigation. The old main view retained Reconnexion while Accounts immediately showed this Mac as master. Reading the observable snapshot before private-state guards fixes dependency registration while preserving unknown, claim-generation rejection and honest three-second expiry. The compact layout is unchanged.

The actual mounted RootView regression passes unknown → this Mac → other device → expired unknown → recovered other device without Settings/native events; the old ordering reproduced three assertion failures. Separately, the rebuilt root app cold-launched, restored its existing SIP-200 profile and showed `Appels sur ce Mac` plus routing options on Main with no Settings visit. No real edit/delete/switch/call or continuous/elapsed recovery claim is made. Evidence: [before proof](../build/releases/master-observation-before-20261117.json), [Apple build/test receipt](../build/releases/master-observation-apple-20261117.json), [live main-screen proof](../build/releases/master-observation-live-20261117.json) and [final aggregate](../build/releases/master-observation-final-20261117.json). All affected Apple Release products are rebuilt; other client UI and the gateway remain unchanged.

## Daily enrollment quota removal (2026-11-17)

The deployed gateway now removes daily device-creation quotas for both an IP and the service globally, with the obsolete environment setting removed. There is no client UI change: remaining request throttling uses the existing localized automatic-retry feedback, and master authority still requires a fresh observation.

Local validation passed 220/220; candidate validation passed 219 with one Docker-CLI-only skip. All five deployment phases and 23 live functional checks passed, with both daily-policy flags false and three-second readiness retained. See the [authoritative gateway receipt](../build/releases/quota-removal-gateway-20261117.json). Existing client binaries, compact UI evidence and prior native recovery proof are reused unchanged at their recorded scope. The daily-cap checkpoint below is historical for quota policy; this server change adds no physical ringing/media or push claim.

## Native hosted enrollment recovery (2026-11-17)

The native app’s earlier “gateway could not be reached” detail was misleading: SIP registered, enrollment begin returned 201 and completion returned 429 because the former per-IP daily creation budget was exhausted. The gateway rate policy is deployed and verified. The rebuilt native macOS app restored its existing SIP profile, registered with 200 and now shows this Mac as master.

Native Apple now has a distinct localized rate-limit state that explains automatic retry. Retry-After is bounded to 1–86,400 seconds, with a 60-second fallback. The compact destination stays unknown until a fresh authoritative observation arrives; pending enrollment or a retry does not select a master optimistically. Maintenance and realtime cooldowns resist event-driven request bursts, healthy heartbeats continue during maintenance throttling, and throttled sync never extends the original three-second authority deadline. Keychain retry state is private and never becomes UI or diagnostic content.

The rate message and French resources are included in all three rebuilt Apple Release products. Shared 371 XCTest (seven live skips) plus 38 Swift Testing functions / 62 executions, macOS 33 XCTest plus seven functions / nine executions and iOS 90 passes/one existing package-host skip are recorded in the schema-6 [Apple rate-recovery build receipt](../build/releases/apple-rate-limit-recovery-20261117.json). Live recovery was verified separately in the actual root macOS app: its master label showed `macbook.local (cet appareil)`, and selecting the actual account row enabled Edit/Remove with white, legible text on the active blue highlight. No Save, Delete, switch or call was performed. See [the live native proof](../build/releases/macos-enrollment-live-recovery-20261117.json). The neutral compact row, eligible Receive action, Automatic menu and verified Accounts interaction below remain the design reference. No physical ringing/media or production push verification is inferred.

## Compact master notices and three-second failover (2026-11-17)

This checkpoint replaces the oversized framed master cards and duplicate Apple header summary shown in earlier checkpoints. Call reception is secondary status beside the account context: a small glyph, one concise destination and compact actions. Native Contacts and the dialer no longer receive a large blue master panel. A long device name ellipsizes on one line while its full name remains available to assistive technology.

Receive here is shown only when the current account is ready, this device is not the current master and no conflicting request is pending. Automatic selection moves into a secondary menu and remains usable on the current master or when local registration is unavailable but authority is fresh. Unknown/unvalidated state shows Reconnecting without disabled action stacks or stale error/help paragraphs. An observed null master remains a separate no-device state. Pending feedback keeps the authoritative destination; a failure can expand quietly below the row.

GPUI's row is at most 32 px in the executed 320/344-px tests, with 28-px desktop controls and complete accessible control/device names. Tauri's final compact row measured 46 px in the reviewed narrow preview and has no actions in unknown state; the UI SDK menu and buttons preserve keyboard/focus behavior. Android's healthy row is 48 dp of content plus 8 dp spacing, with 48-dp touch targets, short inline Receive text and the original full accessible action name. Large-text layouts can grow naturally. Apple rendered 18 fixtures, including the real RootView Contacts hierarchy at 344 × 560 and compact 40–44-pt rows.

A fresh native authority window lasts at most the remaining three seconds from request start. Expiry changes the existing status row; it does not add a warning banner, animate routine state or move the dialer. Role/status announcements, focus recovery and per-account action scope remain part of the controls. Native macOS Accounts now has an explicit text-selection target, native list primary/context actions and legible selected foregrounds. A bundled native fixture verified real selection, toolbar/context actions, switch independence and double-click editing; rendered fixtures alone are not used as click evidence. The original baseline also accepted selection, so the change is documented as an interaction improvement without a proven gesture root cause. Exact executed evidence and remaining runtime limits are in [TEST_REPORT.md](TEST_REPORT.md).

## Compact receiving-call notice (2026-11-17)

In progress after the main-window UI review: replace the framed master panels with a neutral compact destination row, remove duplicate Apple header text, keep one eligible Receive here action, and move Automatic into an accessible options menu. Unknown authority shows a quiet reconnecting row without disabled action stacks. Native Apple and web renders are being checked at narrow widths in French/light/dark; final platform rebuilds and artifact collection will supersede the three-second checkpoint below. No gateway or realtime-policy change is part of this UI correction.

## Three-second disconnect failover (2026-11-17)

The master notice expires stale authority after at most the remaining three-second native lease, independently of later events. A delayed network response consumes its validity window. Pending account maintenance can show only validated account destinations and cannot bind another account’s peer to an edited local profile. Existing master, “Recevoir les appels ici” and Automatic controls retain their layout and accessibility behavior. The request-age expiry case, all 43 frontend tests and all 49 browser checks pass. The production gateway uses the three-second policy; physical multi-device ringing remains outside the executed UI checks.


## Manual master selection and faster real time (2026-11-17)

Main dial/keypad screens show “Les appels sonnent ici” or the named receiving device, plus “Recevoir les appels ici” and “Sélection automatique”. Pending, failure and disconnected states remain explicit; a click never declares success before authority confirms it. Controls are account-specific and stale/unready takeover actions are unavailable. A later fresh own-master observation clears an unconfirmed takeover error while automatic-reset failures stay explicit.

Tauri uses installed UI SDK Buttons inside a named region, with wrapping actions at 320 px. Final focused browser checks include WCAG A/AA checks for the notice in English/French and light/dark. Android long names and French 2× text were rendered and inspected; native macOS French 344-pt current/remote/unknown states and iOS 320-pt long-name controls were rendered and inspected. All notices use existing platform styles. Full evidence and runtime limits are in `TEST_REPORT.md`.

## Root release folder (2026-11-17)

Distributable artifacts are collected directly in the root `releases/` directory, ignored by `/releases/`.
This includes standalone executables, production APKs, macOS `.app` bundles and platform archives. Standard
release build commands stage their outputs there; `pnpm release:collect` collects existing builds.
See `releases/README.md` and `releases/manifest.json` for downloads, source paths and hashes.

## Current automatic connected-device experience (2026-11-17)

Connected devices shows the authoritative current master for each saved SIP account, identifies this device, and
shows an unknown master when the observation expires or connectivity is lost. Devices connect automatically after
saving the same SIP account. Code fields, invitations, association dialogs and resume-association controls are removed
from Android, Apple and Tauri. GPUI Accounts also shows the master and real-time connection status. Reconnect remains
an ordinary retry action. Native device names identify the computer or phone.

Provider account editors keep normal local editing. Hosted route credentials never appear in UI or web storage;
credential edits immediately invalidate old master authority. Desktop routing waits for existing calls to finish.
Android Settings retains Exit app, with launcher-only reopening after complete process/service/notification shutdown;
desktop Settings retains guarded Quit. Saved accounts/preferences remain intact.

Tauri's 40 component tests and 45 real-browser mocked-IPC checks passed, including automatic connection controls,
master disappearance on disconnect, compact English/French layouts and Quit focus recovery. Native and Android build,
logic and isolated startup evidence is recorded in `TEST_REPORT.md`. Physical device accessibility, ringing/media and
background wake remain explicit field checks. Earlier release descriptions below are historical checkpoints.

## Release 0.1.2 verification checkpoint (2026-11-17)

The production-signed Android 0.1.2/code 3 APK includes the master-device labels, pairing controls and explicit Exit
settings action. An isolated minified smoke build on Android17/API37 arm64 with 16 KB pages reached native/TLS ready
twice; Exit terminated its process in 1.121 seconds, notification-style reopen remained blocked, and launcher reopen
returned to the UI. This validates that isolated identity only. Physical-phone layout, accessibility and real FCM
wake/exit behavior retain their existing field gates. The gateway's live synthetic tests now verify the master names
shown by client projections; no screenshot or log contains pairing capabilities or protected SIP credentials.

## Exit in Settings (2026-11-17)

Android Settings exposes “Exit app” with English/French labels and an explanation that calling stays stopped until
the user opens the app again. Confirm when active calls will end; show exit progress and avoid repeat requests.
Desktop General settings exposes “Quit Dringg Phone” at compact and full window sizes and reuses the normal guarded
quit behavior. Cancel returns focus to the quit button. Exit preserves saved accounts and user calling preferences.
An Android manual exit prevents background call restoration; it is distinct from the ordinary back/home actions.

## Master-device status and pairing (2026-11-17 source)

Show the gateway-selected master by its device name for each hosted account. A text label identifies the current
device when appropriate; computer/phone icons supplement that label. Connection failure or an expired observation
replaces the name with an explicit unknown/reconnecting state. “No available device” is reserved for a fresh server
snapshot with no master. Provider registration and contact availability keep their existing independent meanings.

Pairing starts from the hosted phone's device settings. Invitations expire after five minutes and grant account
access, so code entry uses a secret field and native protected pending storage; codes, bearers and generated SIP
passwords never enter web storage or routing snapshots. Interrupted pairing exposes a Resume action without revealing
the saved code. Tauri account settings explain computer priority, and its dialer shows the selected account's master.
Linked provider editing remains on the originating device. English/French labels use existing platform controls and
UI SDK Input/Field/Button behavior in Tauri. Four Chrome checks cover the new 320×560 light/dark English/French
settings/master/pairing layout; native screen readers and physical device interaction remain unverified.

The Tauri interface uses UI SDK's Svelte components for behavior, Svelte 5 runes for state, strict TypeScript, Tailwind v4 and Lucide icons. Installed component documentation is the implementation reference. Components are imported from their individual package entries.

The 2026-11-27 Windows `build:desktop` repair concerns native archive freshness and offline Cargo execution. It adds no UI or design-system changes; visual and accessibility evidence below retains its stated scope.

The primary desktop window uses the user-selected compact size: 320 × 560 by default, with a 320 × 480 minimum. At widths up to 640px it uses a 30px titlebar, a 46px bottom navigation bar and a 20px status strip. The dialer is a single column, with the dialpad and call action directly reachable; other views scroll vertically. Settings, contact/account forms, history metadata and call actions reflow to the narrow width. At larger user-resized widths the 190px sidebar and wider workspace remain available. The compact profile uses the operating system font at 12px, 11–12px primary control labels and 16px page titles (13px body and 21px titles in the wider layout). Compact buttons and inputs are 28px high, page headers 44–46px, settings rows use 9px vertical padding, and form/section gaps are 10–12px. Dial keys are 44–46px high and the call action is 30px high. Wider-layout controls are 30–32px high, corners typically 6px, and borders 1px. There are no decorative image dependencies.

Typography, spacing, radii, shadows, motion duration and focus indicators use centralized tokens. Porcelain light and warm charcoal dark themes use semantic CSS variables in `apps/tauri/src/app.css`. Explicit `data-theme="light"` or `"dark"` on the document root overrides system preference. Teal identifies primary actions, selected navigation and active settings; red identifies destructive actions and errors. Status always includes readable text alongside color. Reduced-motion preference suppresses animation and transitions.

Reusable wrappers live under `apps/tauri/src/lib/ui`: Button (primary, secondary, ghost, danger; small and icon), TextField (UI SDK Input with FieldLabel), SelectField (Select), SwitchField (Switch) and Modal (Dialog). Controls retain UI SDK state attributes, accessible names, keyboard behavior and focus handling. Global styling targets component parts and semantic classes. Password consumers must set `data-agent-secret` and must never persist secrets in web storage.

`Showcase.svelte` demonstrates actual interactive buttons, input, select, switch, checkbox, tabs, menu, context menu, tooltip, modal and toast primitives. Preview actions are local and do not alter SIP settings. The showcase is a verification surface rather than a claim of native SIP parity.

`WindowChrome.svelte` guards native calls with `isTauri()`. macOS uses compact traffic-light controls on the left; other platforms use controls on the right. Native commands handle minimize, close, maximize/fullscreen and the drag region. Focus listeners are disposed on unmount and asynchronous failures produce a visible status message. Actual window behavior requires native platform validation.

Validation evidence (2026-11-16): `pnpm check` passed with zero errors/warnings; `pnpm test` passed fourteen integration tests covering UI SDK agent discovery and changes, preference keyboard wiring, contact form submission/cancellation and dialog focus return. Twelve Playwright tests passed in Chrome on the macOS host with a test-only Tauri mock. Axe WCAG 2 A/AA and 2.1 AA scans reported zero violations on the dial and general settings screens in light and dark themes. The 380 × 680 default and 320 × 480 minimum layouts passed light/dark browser regression checks: no horizontal or document-level vertical overflow, all dial keys and the call action fully visible, five navigation controls reachable, settings popup fitting, and contact/account dialogs fitting. Compact settings axe scans also reported zero violations. The 760 × 540 resized layout retains its passing regression. Browser screenshots were inspected for the compact dial and dark settings. These checks validate frontend behavior with mocked IPC; the native app was additionally opened on macOS and exercised for startup, audio enumeration, fullscreen/restore and clean quit. Screen-reader operation, physical audio and other operating systems remain unverified. Shared SIP adapter tests separately passed against Asterisk with null audio.


## Native Android background calling (2026-11-16)

English/French native settings offer permanent background calling (off by default), battery settings, and optional
Hosted incoming calls. Notification permission is requested at explicit enable/enrollment. Hosted
invites use an unsaved secure native input; Compose state excludes credentials. Separate per-account consent discloses
provider credential upload/encrypted storage, gateway routing, preserved local data and linked-device removal effects.
The UI shows Registering this phone for push calls and disables upload until the current token is server-acknowledged;
rotation clears readiness. Current calls disable changes and confirmations. Unknown hosted state protects original
account edits/deletion. Gateway registration is distinguished from verified provider/call delivery; Force stop / Stop
still requires reopening. Android service, real Firebase registration and live zero-account cold-process FCM wake
passed; no call notice appeared from that push alone. Final synthetic SIPv8 produced a real incoming native SIP
notice after ordinary process death, then retracted it on caller cancellation and expired the wake lease. The
single-call lifetime had no transport recovery. Hosted visual/TalkBack and physical audio remain
unverified. Tauri controls are unchanged. See
[Android behavior and validation](ANDROID_BACKGROUND_CALLS.md).

The bounded hosted service is deployed. UI readiness labels continue to reflect client/server token acknowledgement
and gateway registration; the real FCM wake proof alone does not establish provider reachability or audible ringing.


## Audio device layout

Audio settings use vertically stacked, full-width device selectors with visible labels. Device names wrap instead of being forced into the 145px side-by-side preference column. The device panel has 12px padding and separation; the system-settings action sits outside the panel with a 12px gap. The denser compact profile retains the 320 × 560 default and 320 × 480 minimum window bounds. The refined profile passed14 frontend tests and12 browser tests, including audio label visibility, selection, action spacing and accessibility at both compact sizes/themes. The rebuilt native app was visually checked with the real MacBook microphone and speakers; complete French device names are visible.

### Bounded modal surfaces (2026-11-16)

`Modal.svelte` accepts an optional `footer` snippet. Its header and footer remain outside `.modal-body`, whose `min-height: 0` and vertical scrolling keep long forms within the viewport. The dialog uses a 12px viewport inset and a maximum height of the viewport minus 24px. Footer submit controls associate with the body form using the native `form` attribute, preserving form validation and submission. Account editing, call transfer and macOS import use the dedicated footer. Existing UI SDK focus management, Escape handling and busy dismissal guards remain in place.

Eight executed Chrome tests cover account dialogs at 320 × 480/560 in both languages and themes. The French 320 × 560 screenshot was inspected with the complete header and footer visible; native verification of this correction is pending. No window enlargement or additional typography reduction was needed.

## Availability and contact presence

The compact footer exposes a 24px availability selector with a separate SIP connection label. Its selected Available/Busy/Away/Do Not Disturb value is persistent; a neutral dot while disconnected avoids implying reachability. The menu uses UI SDK Select behavior, keyboard navigation, focus return and a pending state. Contact rows show localized text alongside dots so presence is understandable without color. Unknown remains distinct from offline. The footer fits the 320×480 minimum without hiding dial actions or navigation.

## Windows chrome verification

The release uses the Windows GUI subsystem, so launching it does not create a console window. Four Chrome checks with a Win32 navigator and mocked Tauri IPC cover 320×480 and 320×560 in both themes: all three Windows chrome controls, dial keys, Call, navigation and availability footer fit without document overflow. Minimize/maximize issue the expected native commands and no Mac traffic lights appear. This is browser evidence; native Windows/WebView2 rendering, scaling and window-manager behavior remain unverified.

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

## Native Android Settings hierarchy and copy (2026-11-16)

Accounts remain first, with one compact provider-status summary in each hosted account card. Calling follows with initially collapsed Hosted calling and Call permissions cards. Account-specific Connection details, About hosted calling and How background calls work keep secondary text available on demand. About discloses version information and diagnostics. Appearance remains a direct control.

Disclosure headers use a minimum 64dp height, a chevron, button semantics and localized Expanded/Collapsed state descriptions; action rows use a minimum 56dp height. Expansion survives Compose state restoration. The page remains vertically scrollable. English and French wording is shorter, including demo diagnostics, without removing upload/password-storage consent, preserved local settings, linked-device effects or pending remote-change explanations. On/Off and Direct/Hosted remain separate concepts.

The combined Settings/status source passed all 120 app JVM tests, native FCM debug/app-test assembly, zero-warning/error lint and all-bundle translation parity. The final APK passed four synthetic English/French × font-scale 1/1.5 Settings-content cases, producing 20 screenshots. Representative main/details/large-text consent views were inspected without clipping or localization issues. The tests render Settings content with safe-drawing padding, not production bottom tabs; font scaling is local to the Compose fixture. The same APK was installed in place on the real-account emulator without resetting data. Earlier incoming-screen and desktop visual evidence retains its original scope.

Hosted contact availability uses Unknown because the gateway does not relay presence. Phone Connected describes only the phone-to-gateway leg. The provider label uses a separate safe observation, refreshes every 15 seconds while Settings is STARTED and becomes Unknown when its observation is older than 60 seconds. Pending Off remains visible independently of observation expiry. A failed upstream registration is reported as failure; Asterisk's “Rejected” enum must not be presented as proof that a password was rejected. The user-confirmed WeAccess restriction on non-French source IPs blocks the previous Amsterdam gateway. The user selected their own French server; the completed French cutover is recorded below. See [the Android record](ANDROID_BACKGROUND_CALLS.md).

The French migration is complete for server configuration/data/public readiness. Native and stored provider
registration are now Registered at generation 46/applied 46, so the provider observation can report that result
independently of the phone leg. No phone TLS contacts were present at verification; no call-screen or media success
is inferred. The initial DNS bootstrap failure is resolved, temporary migration access is removed and the user’s
DDNS alias is preserved. Source 141/141 and deployment proofs are in
[the deployment record](../infrastructure/hosted-push-gateway/DEPLOYMENT.md). This migration adds no layout,
physical-device or Tauri verification; earlier Android 120/four Settings cases retain their scope.

## Hosted caller-name encoding correction (2026-11-16)

Caller text remains the SIP-authoritative identity. The backend correction preserves accents without a display-layer substitution for U+FFFD; valid Unicode and withheld/anonymous identities remain unchanged. The caller number, presentation, layouts and Android ringtone ownership are unchanged. The full backend suite passed 150/150 tests. Four isolated network-none Asterisk 20.6 cases under the 96-PID/384 MiB/0.75-CPU limits reproduced the pre-fix loss and verified repaired Latin-1/CP1252 smart quotes plus unchanged valid UTF-8 on the actual TLS phone From header; cancellation left zero channels. The worker-only French image `10dad1631db620ac10adfbcf4d9de714fde0362da961edca43871ca51aedc430` is deployed. Remote 4/4 image validation passed under the same limits; public health 200, anonymous-account 401 and hostname-trusted SIP TLS 5061 passed. Provider registration is Registered with zero channels, and the gateway/renewal timer are active. Database/secret mounts, runtime isolation, DNS/network and all 26 other containers were preserved. Real-provider repeat calls, Android notification display after this fix and answered media remain separate field checks. Earlier Android visual/accessibility and Tauri evidence retains its scope.

## Native Android responsive dialer (2026-11-17)

These corrections are included in the user-requested Android 0.1.1/code 2 update; that version bump introduces no
additional visual changes or hardware-verification claim.

Portrait uses one scrollable dialer column with a minimum viewport height and bottom alignment when content fits. Short screens and large text scroll the account notices, Add account action, number field, keys and Call action together; the account card no longer depends on a shrinking scroll region above fixed controls. Landscape retains two independently scrollable columns.

Key widths and gaps use the available dialer-column width. Scaled letter widths and text heights set key minimums, allowing keys to grow vertically for accessibility text. The Call action uses the remaining row width beside its 48dp backspace target. Bottom-navigation labels remain inside their native Material item and wrap only at whitespace, up to two lines; single words stay on one line. If measured labels cannot meet those limits, the bar uses icons with full accessible names. French navigation uses the shorter Récents/Réglages captions while screen titles remain Historique/Paramètres. Normal-text English/French captions remain visible on compact phones. Tight layouts can require scrolling to reach Call; they do not suppress notices or reduce the system font scale.

Eight Compose instrumentation cases passed on the Android 17/API37 arm64 emulator after the caption correction: English/French, 320×480 and 360×640 portrait fixtures, 640×360 landscape and normal/200% text. They verify reachable unclipped controls, text layout, all five normal-text navigation labels and whitespace-only wrapping within the two-line limit. Final French compact, phone-size, large-text and landscape screenshots were inspected; all five normal-text captions fit on one line at both portrait widths. These use synthetic account/engine state and local density/font scaling; physical-device, keyboard and TalkBack behavior remain unverified. These native Android changes do not alter Tauri layout or its verification.

## Dedicated call surface and controls — Tauri phase (2026-11-17)

The call window uses the same UI SDK controls, custom chrome, semantic tokens, English/French copy and theme as
the main phone. It defaults to 380×660 with a 320×480 minimum and omits workspace navigation/status chrome.
Call cards scroll within the window; the original workspace stays available. New call reveals the main dialer.
Closing this window keeps the conversation running, and Calls navigation reopens it. Missed indicators clear only
when the call window is visible and natively focused. Call status retains shared held/remote-held/audio notices.

Mute and keypad use named UI SDK toggles; call status and transfer progress remain readable text. The keypad stays
with its call, supports digits/star/hash by pointer or keyboard and never captures typing in fields/dialogs.
An inline Audio devices panel exposes microphone/output choices without navigating away. Unavailable actions follow native
capabilities rather than optimistic local call state.

Transfer uses a bounded UI SDK modal with fixed actions, blind/supervised radio choices, a contact selector and an
editable number/SIP field. Supervised mode exposes consultation progress, Complete transfer after answer and
Return to caller to end consultation and resume the original. Submission guards prevent duplicate or stale actions; failures remain
visible. Browser checks pass for minimum-size light/dark layouts, French incoming controls, keyboard mute/keypad,
audio selection and transfer actions; the tested transfer-dialog axe scan has zero violations. Actual native
popup interaction, VoiceOver and physical audio remain separate checks.


## Native macOS and GPUI call surfaces (2026-11-17)

The native extensions share the Tauri call surface's behavior while retaining SwiftUI/AppKit and GPUI controls,
tokens, typography and platform window conventions. Both start at 380×660 with a 320×480 minimum; content can
scroll rather than forcing the main phone wider. New calls reveal their dedicated surface, and New call returns
to the existing main dialer. Closing the call surface does not hang up.

The caller, shared state text, duration, account, codec and encryption status remain visible with applicable
answer/decline/hangup, mute, hold/resume and switch controls. The keypad sends explicit-call tones without taking
text entry from transfer fields. Audio devices stay in the call surface. Blind/supervised choices share one editable
number/SIP destination and a local-contact picker/search. The original caller's supervision panel remains reachable
when the consultation is focused; completion is disabled before answer and Return to caller ends consultation and
resumes the original. Pending work disables conflicting actions and recoverable errors remain readable.

English/French resources cover the additions. Existing native ended-card timing is retained: ordinary completed
cards can collapse after three seconds; failures, missed calls and unread transfer outcomes remain available.
Visual/model checks are recorded in `TEST_REPORT.md`; they do not imply full VoiceOver, physical-audio or
Windows/Linux desktop validation.

## Windows release packaging checkpoint (2026-11-17)

The Windows release packages reuse the existing dedicated call surface, controls, English/French copy and
semantic design tokens. No visual redesign or reduced call-control set is introduced for packaging.
The current GPUI/Tauri Windows executables and Tauri installer are verified as packages. GPUI embeds the sixteen
genuine FXC-compiled renderer shaders; packaging does not substitute placeholder drawing. Actual Windows window
focus, scaling, text metrics, assistive technology and physical audio remain runtime checks. Package receipts are
in `TEST_REPORT.md` and are not inferred from successful macOS renders or shader compilation alone.

## MyGo call surfaces (2026-11-26)

The MyGo app uses existing kit components and generated tokens. Inline microphone/speaker choices remain available on the Calls surface; compact hang-up stays pinned outside scrolling content, and hold removes unavailable mute/keypad controls. Transfer exposes a localized nonmodal Dialog and starts at the destination. Cancel, Escape and success return focus to the actual prior control; disabled/missing controls have a bounded Calls fallback. Incoming and later user focus take priority, and unbinding a window cancels pending requests. While a transfer is submitting, its footer Cancel and equivalent close control are disabled and carry the localized CancelTransfer accessible name. Escape retains the reference host's direct-close behavior.

Headless PNGs in English compact and French dark wide views were inspected after the focus/role change. Native autopilot probes leave ordinary UI uninstrumented and capture only control geometry/IDs during explicit test runs. The scenario uses the same inputs/options/buttons and focus rules as the app; the password remains a password field and diagnostic text contains no typed values. No new palette or layout system is introduced.

The incoming panel retains its shared latch, localized controls and guarded shortcuts. Token replacement remains the existing A3 design-system gap, not verified GPUI token parity. Native OS focus, assistive technology and physical-audio validation remain separate from the headless/native-memory proofs in `TEST_REPORT.md`.

The headless parity audit added named Status semantics specifically to the Calls speaker hint and Calls empty state, retaining the empty-state action's keyboard focus. Generic EmptyState consumers keep their existing roles. Exact glyph, layout, label and warning-role differences remain flagged in `../apps/desktop-mygo/docs/parity-gaps.md` C4; the toolkit has no public Form role, so account-form role parity remains open.

Direct-account peer recovery adds no user-facing control or account-setting change. A remaining eligible selected device renews the existing registration automatically after an account-specific peer withdrawal. The local Enabled flag, current calls and form drafts are preserved. Older clients keep their existing protocol; no automatic recovery is claimed for them. Local validation and rollout limits are recorded in `TEST_REPORT.md` and ADR 0018.
