# Feature parity matrix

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

The current Android field artifact is the production release 0.1.7/code 8, with the same `org.dringg.phone` identity and production certificate as the preserved release baseline. It includes the direct-registration recovery fix. This package update adds no device/provider or parity-row verification.

Production [universal release APK](../build/releases/android-direct-recovery-0.1.7-20261127/DringgPhone-0.1.7-direct-recovery-universal-release.apk): **26,767,758 bytes**, SHA256 `a905feddbe4b08f3ee602a5b7e554fb29c2fd01ab5892050166f10d7743b3802`; Android 8/API 26+, target 37, ARM64 + x86_64. R8/resource shrinking, non-debug/non-demo configuration, native SIP, FCM, real audio, production signature continuity and 16-KiB native/ZIP checks pass. The independent R8 audit verifies the recovery/header/strict epoch parsing and guarded native registration chain in the actual APK. [Build receipt](../build/releases/android-direct-recovery-0.1.7-20261127/BUILD-RECEIPT.json), [independent audit](../build/releases/android-direct-recovery-0.1.7-20261127/INDEPENDENT-APK-VALIDATION.json).

JVM evidence is **447 passing results: 224 tests rerun (27 binding + 197 app), 223 core results reused unchanged**; binding/app used the available DebugUnitTest tasks; no release-JVM-variant execution is claimed. Release lint has zero errors and two known ChromeOsAbiSupport warnings. No APK installation, device launch, real provider recovery/call, push delivery or physical audio was executed. The [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) and [aggregate receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) now select the production APK. Signed Mac artifacts, deployed backend/HTTPS status, incomplete public gateway SIP 5061 verification and parity totals below are unchanged; earlier Android Dev checkpoints are historical.

MyGo release/build integration (2026-11-27): `pnpm release:desktop:mygo` selects the isolated `org.dringg.phone.mygo`
release profile and builds one static Windows x64 EXE with core/runtimes/resources linked or embedded, with no
runtime extraction. Export/import/hash checks gate collection as `releases/DringgPhone-MyGo-<version>-windows-x64.exe`.
The shared-core Dev ZIP remains available through `pnpm build:desktop:mygo`; GPUI remains separate.
No parity row, Windows runtime or hardware behavior is promoted by this build orchestration change; executed results
are recorded in `TEST_REPORT.md`.

## Signed MyGo macOS field builds (2026-11-27)

Historical signed **Dev** packages: the [production Go/MyGo profile](#production-gomygo-macos-builds-2026-11-27) above now defines the current MyGo release identity; these Dev artifacts remain preserved separately.

Intel and Apple Silicon Go/MyGo field packages now include the same direct-registration recovery, explicit startup/reopen and once-per-new-incoming-call behavior. Signing/notarization adds package-trust evidence; no feature or parity row is promoted.

Current archives: [Intel x86_64](../build/desktop-mygo/dist/direct-recovery-window-intel-developerid-20261126T2322Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2322Z-macos-intel-notarized.zip), **13,942,112 bytes**, SHA256 `729d06b56fe32b16fcb192b58d4a9753de66c36c79ff13791691bcfd4e6aa169`; [Apple Silicon arm64](../build/desktop-mygo/dist/direct-recovery-window-arm64-developerid-20261126T2322Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2322Z-macos-arm64-notarized.zip), **13,221,155 bytes**, SHA256 `0d7a2c39ccab4c9ff1ac66d0e0656dcdca3b2d43b3379a331b02497a777748f0`. Both require macOS 14+ and keep `org.dringg.phone.mygo.dev`.

Both packages have Developer ID signatures (team `5547MCNU8G`), hardened runtime, secure timestamps, main-app audio-input entitlement only, accepted notarization and stapled tickets. Strict signature, ticket and Gatekeeper assessment pass on the build Mac, including the extracted archives. Seven tests using the exact signed Intel core passed under Rosetta with no skips; ARM64 reuses prior lifecycle evidence with unchanged Mach-O sections/payload after signing. No app GUI, physical Intel Mac, microphone or provider recovery was executed. [Intel receipt](../build/desktop-mygo/dist/direct-recovery-window-intel-developerid-20261126T2322Z/BUILD-REPORT.json), [ARM64 receipt](../build/desktop-mygo/dist/direct-recovery-window-arm64-developerid-20261126T2322Z/BUILD-REPORT.json) and [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) record exact scope. Android and deployed backend/HTTPS status below are unchanged; public gateway SIP 5061 verification remains incomplete. Parity totals and the 24 remaining proposals are unchanged.

## Startup, reopen and incoming field build (2026-11-27)

Historical ad hoc package checkpoint: its Mac ZIP is superseded by the [signed Intel/ARM64 packages](#signed-mygo-macos-field-builds-2026-11-27). Its source tests and backend/Android scope remain applicable as recorded.

The user-requested foreground behavior is implemented: ordinary launch explicitly shows the main window, Dock/Finder reopen restores it, and each new ringing call presents it once even when closed/hidden/minimized. Repeated registration/presence publications do not reclaim focus. UI-061 remains a gap for actual OS execution; A13 records only the explicit foreground-policy decision.

Current [Mac arm64 Dev ZIP](../build/desktop-mygo/dist/direct-recovery-window-20261126T2306Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2306Z-macos-arm64.zip): **13,208,913 bytes**, SHA256 `3f49e0bf253848b0c9b4b234ff06baf5d95caa37734d87706d614001488643fa`; [build receipt](../build/desktop-mygo/dist/direct-recovery-window-20261126T2306Z/BUILD-REPORT.json). Android's universal Dev APK is unchanged: SHA256 `ed88836c977e551e936eeabc204ac1e23fb4b98ca1150eb5754012c1c98ad7f5`; [Android receipt](../build/field-tests/2026-11-26-direct-recovery/Android/20261126T221809Z/BUILD-RECEIPT.json). The [aggregate receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) and [updated field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) identify the current packages and safe Dev installation.

Affected headless suites passed; the final reopen delta passed three repetitions, targeted race, vet and no-web checks, with independent review. Mac signature/extracted-tree checks pass, and the packaged core matches the exact library already covered by seven lifecycle tests. No GUI/device/provider execution is inferred. Current parity remains **1,101 tested, 90 ported, 75 gaps, 48 n/a, 0 todo**, including 48 unaccepted divergences and **24 proposals**.

Backend deployment **succeeded**: schema 9 is active with service/timer running, image `sha256:28db36d9b43784647676813ee8cd197a34701f5cd484c9e5b4a49bdb67c0deb2`; see the [deployment receipt](../build/releases/direct-recovery-gateway-20261127.json) and [actual cutover record](../build/field-tests/2026-11-26-direct-recovery/Backend/remote-20261127/cutover.json). Public HTTPS coordination is healthy (health 200, protected accounts 401), and hostname-verified Tailscale TLS 1.2 passed. Public gateway SIP port 5061 refused connections from Mac/server; a possible shared-LAN hairpin remains unproven, so full public SIP verification is incomplete. The fixture smoke was explicitly skipped without writes. The direct WeAccess field test uses the provider's own SIP route plus HTTPS coordination and may proceed; actual provider recovery, GUI/device behavior and audio remain unverified.

## Local direct-recovery build checkpoint (2026-11-26)

The Android Dev APK in this historical checkpoint is superseded for delivery by the [production Android build](#production-android-field-build-2026-11-27); its earlier test scope remains recorded below.

Historical checkpoint: its Mac ZIP is superseded by the [2026-11-27 field build](#startup-reopen-and-incoming-field-build-2026-11-27); Android is unchanged. Backend status below describes that earlier checkpoint.

The updated Go/MyGo macOS arm64 Dev ZIP and Android ARM64/x86_64 Dev APK are built and verified locally. Mac packaging/signature checks and seven headless lifecycle tests against the exact packaged SIP core passed; Android contains the current native SIP/JNI libraries, real-audio configuration, FCM and negotiated recovery implementation. These checks add no live WeAccess, device, OS-window or parity-row acceptance.

Artifact SHA256 identities are Mac `1b207089f107a2d77cfe03560aba0ba2445511d3b89aa8a6f8aea9e6bada9e13` and Android `ed88836c977e551e936eeabc204ac1e23fb4b98ca1150eb5754012c1c98ad7f5`. Receipts: [Mac build](../build/desktop-mygo/dist/direct-recovery-20261126T2220Z/BUILD-REPORT.json), [packaged-core lifecycle](../build/desktop-mygo/dist/direct-recovery-20261126T2220Z/PACKAGED-CORE-VALIDATION.json), [Android build](../build/field-tests/2026-11-26-direct-recovery/Android/20261126T221809Z/BUILD-RECEIPT.json). The [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) and [aggregate receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) preserve identities, installation cautions and exact paths.

Backend status at this checkpoint: **not deployed**. The v2 bundle was uploaded through Termius to the verified root session on `srv-dev100.100.200.2`; preflight stopped on 15 inherited AppleDouble metadata entries missing from the manifest. Actual runtime files match, and read-only schema8 integrity/foreign-key checks pass; a strict manifest correction is being prepared. No service cutover or successful direct-provider recovery is claimed. Earlier dated deployment and release records below remain historical.

## Full release rebuild (2026-11-18)

Every existing application target has a fresh successful build and is collected in the Git-ignored root [releases/](../releases/) folder: native macOS/iOS, signed Android ARM64, GPUI/Tauri macOS, Windows x64 and Linux ARM64. Product source and versions are unchanged; frozen C++ core archives and dependency caches were reused. The 14 current artifact identities supersede older tables below.

Fresh checks cover actual application compilation, signatures and APK/native/Mach-O/PE/ELF/archive payloads. Android retains its production certificate and FCM/native flags; macOS signatures are local ad hoc, iOS archives and Windows outputs are unsigned. Windows portable/installer payloads match. New runtime evidence is limited to isolated macOS GPUI render/clean shutdown, Linux GPUI headless render/clean shutdown and Linux Tauri eight-second process survival.

Earlier functional/UI/device tests and native main-screen recovery are reused at their recorded source pins; no new Apple/Android/Windows production runtime, provider ringing/media or push result is claimed. Receipts: [Apple](../build/releases/rebuild-apple-20261118.json), [Android](../build/releases/rebuild-android-20261118.json), [Windows](../build/releases/rebuild-windows-20261118.json), [macOS Rust](../build/releases/rebuild-macos-rust-20261118.json), [Linux](../build/releases/rebuild-linux-20261118.json) and [final aggregate](../build/releases/rebuild-final-20261118.json). The no-daily-quota gateway remains deployed at source `fa3fec41c261eb4fac227c9b40c1c8adeac2f2c8ef3025a877ecc3b59d8873aa`; no server deployment occurred for this rebuild.

## Main-screen master observation (2026-11-17)

The persistent native main-screen Reconnexion defect is fixed. The reproduced old main view stayed unknown with one SIP-200 profile and zero calls until Settings → Accounts opened. `freshAccount()` now reads its observable snapshot before guards on ignored claim-generation state, so the first main render subscribes to later authority updates. Network, claim-generation and actual three-second expiry checks remain.

Shared Apple validation completed 371 XCTest including seven live skips plus 39 Swift Testing functions / 63 executions; native macOS 33 XCTest plus eight functions / ten executions; iOS 90 passed and one existing package-host WAV skip. The actual mounted RootView regression reproduced three old-order assertion failures and passed unknown → this Mac → another device → expired unknown → recovered other-device states after the fix, without Settings or native events. Three Apple Release products were rebuilt and staged.

The actual rebuilt root macOS app then restored one existing profile, registered SIP 200 and displayed `Appels sur ce Mac` plus routing options on the main screen after cold launch. Settings was never opened. No real edit/delete/switch/call was performed; no elapsed recovery time or continuous stability is claimed. Evidence: [before proof](../build/releases/master-observation-before-20261117.json), [Apple build/test receipt](../build/releases/master-observation-apple-20261117.json), [live main-screen proof](../build/releases/master-observation-live-20261117.json) and [final aggregate](../build/releases/master-observation-final-20261117.json). Gateway source `fa3fec41c261eb4fac227c9b40c1c8adeac2f2c8ef3025a877ecc3b59d8873aa` and all non-Apple clients are unchanged; the current 14-artifact table is in [TEST_REPORT.md](TEST_REPORT.md).

## Daily enrollment quota removal (2026-11-17)

Both per-IP and global daily new-device enrollment quotas are removed, together with the obsolete environment setting. The deployed source is `fa3fec41c261eb4fac227c9b40c1c8adeac2f2c8ef3025a877ecc3b59d8873aa` (62 files), image `sha256:229fe3d7fe47dd40e2bc1be86e5784cb0191b244c3e7304dfd6445e8c907cac9`, extracted from the [authoritative gateway receipt](../build/releases/quota-removal-gateway-20261117.json). All five deployment/verification phases passed; runtime policy confirms both daily flags false and the actual three-second lease.

Local tests passed 220/220 in 10.234 seconds; candidate tests passed 219 with one Docker-CLI-only skip. All 23 live functional checks passed, with silent-disconnect handoff at 3.066 seconds. Load added six held streams and reserved two live-client slots, with no PID-limit events. Existing identities/keys, authentication/proof/request/pending/resource bounds, 26 other containers and three unexpired rate counters were preserved.

No client source changed: all 14 existing binaries, hashes and executed evidence are reused, including the earlier native UI recovery proof at its original scope. Previous daily-cap source/image sections below are historical for this policy. See [final aggregate](../build/releases/quota-removal-final-20261117.json); this server check adds no physical/provider ringing, media or production push verification.

## Native hosted enrollment recovery (2026-11-17)

The live native macOS failure is diagnosed: SIP registered with 200, while automatic hosted enrollment returned begin 201 then completion 429. This was the fourth new identity behind the same public IP that day, exceeding the former three-per-IP creation budget; the global bucket was five of ten and not exhausted. At diagnosis, pending challenges had zero proof attempts. Older unattributed attempts do not establish a current signing failure; offline native CryptoKit-to-OpenSSL interoperability passed.

| Capability | Current result and remaining verification |
| --- | --- |
| Backend rate policy | Deployed and healthy at source `20d8460febe1699f9b9ada7eab754c407a3da766c94316a8d7454ced78f61f55`, image `sha256:29346672a3105b7e364d21889b5d4eaf6f6b97562fd2ad466d741d90736b01fc`. Default daily per-IP creation capacity is ten with a bounded 1–10 override; the global ten-per-day cap and all authentication/proof/begin/pending limits remain. Precise 429 Retry-After is additive to the unchanged JSON body. All 23 live functional checks passed; silent-disconnect handoff measured 3.084 seconds. Actual native macOS recovery is verified separately below. |
| Native Apple rate handling | Implemented and rebuilt: explicit localized rate-limit state; 1–86,400-second retry delay with 60-second fallback; separate maintenance/realtime cooldowns; stable private key/bearer and exact pending-proof reuse before expiry. Only the challenge nonce rotates when an expired proof is abandoned. |
| Apple executed checks | Shared 371 XCTest including seven live skips, plus 38 Swift Testing functions / 62 executions; native macOS 33 XCTest plus seven functions / nine executions; iOS 90 passed and one existing package-host WAV skip. Three Release products built and staged; macOS local ad hoc, iOS unsigned. |
| Actual native macOS recovery | The rebuilt root app restored one existing profile, registered SIP with 200 and showed `macbook.local (cet appareil)` as master. Selecting the actual account row enabled Edit/Remove with legible white text on blue. No Save, Delete, availability switch or call was performed. |
| Unchanged clients | Existing Rust/GPUI/Tauri and Android source/artifact verification remains applicable; their JSON contract and three-second readiness behavior are unchanged. |

Candidate gateway validation discovered 219 tests with one Docker-CLI-only skip. Cutover preserved original records, 26 other containers and existing security/resource caps. No enrollment counters were reset, no key was manually granted, and no diagnostic read/log/upload of a real SIP credential occurred. The final load check added six held streams while reserving two live-client slots; it does not claim eight fixture streams. See [live macOS recovery](../build/releases/macos-enrollment-live-recovery-20261117.json), [gateway verification](../build/releases/enrollment-gateway-20261117.json) and [final aggregate](../build/releases/enrollment-recovery-final-20261117.json). The [Apple rate-recovery build receipt](../build/releases/apple-rate-limit-recovery-20261117.json) retains its build/test scope. Physical ringing/media and production push remain unverified. Earlier compact artifact hashes below are historical for the four changed Apple entries; current build hashes are in the leading [TEST_REPORT.md](TEST_REPORT.md) section.

## Compact master notices and three-second failover (2026-11-17)

This checkpoint supersedes earlier notice layouts, fifteen-second presence descriptions and artifact checkpoints below. The main screen now uses a compact, neutral call-reception row on native macOS/iOS, Android, GPUI and Tauri. The duplicate native Apple master summary is removed. Device names can truncate visually while retaining their complete accessible name. Unknown state stays quiet; it does not show a stack of disabled controls.

| Capability | Current result and evidence |
| --- | --- |
| Account-scoped call destination | A fresh authenticated observation names the receiving device or identifies this device. An omitted/unvalidated account is unknown; an observed null master means no device is available. |
| Receive here / automatic reset | One compact Receive action appears only when this device is locally eligible and is not the current master. Automatic selection remains available through the secondary menu when authority is fresh, including on the current master or an unregistered local account. Pending actions preserve the server-selected destination. |
| Three-second failover | Deployed server eligibility expires after three seconds. The live synthetic silent-disconnect handoff measured 3.088 seconds; 23 live HTTP checks passed. Independent renewal keeps unchanged accounts fresh during slow maintenance. |
| Route and identity safety | Reused native IDs, password-only edits, stale claims and mismatched applied gateway groups are fenced. Route replacement uses an atomic native idle guard; a master switch does not interrupt existing calls. |
| Compact UI verification | GPUI has 67 passing UI tests, Tauri 53 browser checks plus 12 final focused checks, Android eight instrumentation cases and 48 screenshots, and Apple 18 rendered fixtures including Contacts at 344 × 560. |
| Native macOS Accounts interaction | Bundled native fixture checks passed for ordinary selection, Edit/Remove confirmations, independent availability switches, context-menu actions and double-click editing, with legible selected text. Noninteractive row text explicitly selects; the list owns its primary action. The original baseline also worked, so no reproduced gesture root cause is claimed. |
| Release collection | Android 0.1.6/code 7, desktop/Tauri, unsigned iOS and Linux ARM64 outputs are rebuilt and audited. The final native macOS interaction build and complete root recollection are finished. The 14 current artifacts and six retained historical APKs are listed in the manifest; the aggregate verification receipt is separate. |

Windows execution, physical multi-device/provider calls, production push ringing and Linux x86_64 remain unverified. macOS uses local ad hoc signing; iOS archives are unsigned. See [the validation report](TEST_REPORT.md) and [the root release manifest](../releases/manifest.json) for exact scope. Older entries below are historical.

## Compact receiving-call notice (2026-11-17)

In progress after the main-window UI review: replace the framed master panels with a neutral compact destination row, remove duplicate Apple header text, keep one eligible Receive here action, and move Automatic into an accessible options menu. Unknown authority shows a quiet reconnecting row without disabled action stacks. Native Apple and web renders are being checked at narrow widths in French/light/dark; final platform rebuilds and artifact collection will supersede the three-second checkpoint below. No gateway or realtime-policy change is part of this UI correction.

## Three-second disconnect failover (2026-11-17)

Disconnect failover now uses an actual three-second presence lease, with immediate known-disconnect/quit withdrawal where the network is usable. Independent renewals preserve unchanged accounts during slow account/proof/route maintenance. Client authority expires from monotonic request start, including delayed replies and legacy wire metadata. Native identity reuse, stale claim binding and exact gateway route-mode races are guarded on desktop, Android and Apple clients.

The French production gateway is deployed and verified: all 23 live functional checks passed and silent-device handoff measured 3.088 seconds. Synthetic load added seven held streams while reserving one existing live client; it produced no new PID-limit events and preserved all original records. Apple and desktop releases are rebuilt; final Android signed packaging and Linux frontend-embedding checks are in progress. See TEST_REPORT.md for executed platform evidence and runtime limits.


## Manual master selection and faster real time (2026-11-17)

Implemented on Android, native macOS/iOS, GPUI and Tauri: a prominent main-screen incoming-call destination, “Recevoir les appels ici” and automatic selection. Selection is per SIP account, confirmed by the authenticated server, and applies to new calls. A chosen eligible device overrides desktop priority; automatic fallback and reconnect restoration retain the preference. Existing calls are preserved, including an atomic idle guard when attaching an existing hosted route. Android adopted-device availability stays local and cannot pause the shared provider.

The schema-8 gateway is deployed and verified. All release targets are rebuilt; final collection/checksums are recorded in `releases/manifest.json`. Windows execution, physical-device provider ringing/media and Linux x86_64 remain unverified. See `TEST_REPORT.md` for exact executed scope; older entries below are historical.

## Root release folder (2026-11-17)

Distributable artifacts are collected directly in the root `releases/` directory, ignored by `/releases/`.
This includes standalone executables, production APKs, macOS `.app` bundles and platform archives. Standard
release build commands stage their outputs there; `pnpm release:collect` collects existing builds.
See `releases/README.md` and `releases/manifest.json` for downloads, source paths and hashes.

## Current automatic coordination and rebuild checkpoint (2026-11-17)

| Capability | Current evidence |
|---|---|
| Same-account automatic enrollment/matching | Android (FCM/noFCM), Apple, Tauri and GPUI source implemented; cross-language IPv6/UTF8 proof vectors tested. Application association/code entry removed. |
| Desktop-first current master | Account-scoped server election, gateway route adoption, registration readiness, stale/expiry fallback and unrelated-account isolation tested. Fifteen live HTTP checks passed with exact cleanup. |
| Reliable hosted desktop delivery | Generated per-desktop TLS/SRTP routes, atomic idle-only native handoff and verified-contact upstream re-registration implemented/tested. Real provider ringing/media still needs field execution. |
| Android complete exit | Production-signed 0.1.3/code 4 built; isolated minified startup/Exit/reopen smoke is recorded with the artifact. Production device installation was not performed. |
| Current release builds | Signed Android APK; both Windows x64 applications plus Tauri installer; native and Tauri macOS arm64; GPUI macOS executable; unsigned iOS arm64 device/simulator. Both Linux ARM64 releases also built; GPUI headless startup passed and Tauri completed an eight-second process-survival check. |
| French hosted server | Schema7 deployed, 190 local tests, 189 candidate passes/one Docker-CLI skip; 15 live automatic-routing checks and eight held relay polls. HTTPS/auth/TLS, original records, 26 other containers and security limits verified. |

Windows runtime, physical devices, answered media, iOS hosted APNs wake and simultaneous maximum calls/API load remain
unverified. Current evidence is in `TEST_REPORT.md` and `build/releases`; earlier checkpoints below are historical.

## Authorized rollout/release checkpoint (2026-11-17)

Hosted realtime schema6 is deployed on the French gateway. Public HTTPS/authentication and hostname-verified SIP TLS
pass; authenticated synthetic HTTP pairing, account adoption, computer priority, shared master observation, desktop
lease expiry, phone fallback/opt-out and complete fixture cleanup pass. Eight held realtime requests through the
actual relay preserve short-request responsiveness and stay within configured resource bounds. Native SIP ringing
on physical paired devices, answered media and FCM delivery were not exercised by these control-plane fixtures.

Production-signed Android 0.1.2/code 3 is staged locally, preserving the original package/certificate for updates.
Release lint, 145 JVM tests, APK/native 16 KB alignment and isolated minified startup/TLS/Exit/reopen smoke pass.
The prior APK is unchanged; no user device install or APK publication occurred. See `TEST_REPORT.md` for evidence.

## Explicit application exit extension (2026-11-17)

Android Settings gains an app-managed full exit: stop native calling, background service, realtime and notifications,
remove app tasks, kill the app process and keep calling suppressed until an explicit launcher reopen. This preserves
accounts/passwords and the saved background preference. Active calls require confirmation before ending. Desktop
Tauri and native macOS Settings expose the existing full quit path. iOS keeps its platform-managed lifecycle.
Compilation/unit/browser evidence is in `TEST_REPORT.md`; no physical-device self-termination or push-after-exit
behavior is claimed without executed device evidence.

## Hosted master-device extension (2026-11-17 source)

This user-requested extension adds authoritative gateway realtime coordination beyond the prior Android push beta.
Paired accounts elect one master: an online native-registered computer first, otherwise an available phone, with
push fallback for a suspended opted-in Android phone. All connected participating clients show the selected device.
Changes affect new calls; existing calls and already-started native Dial legs remain on their current device.

Implemented source spans the gateway, Android, shared Apple/macOS/iOS and the Tauri desktop. Tauri's shared Rust
engine routing keeps provider settings/passwords intact and uses separate generated gateway credentials. Source and
synthetic tests are evidence for election, pairing/recovery and routing policy, not deployment or live-provider calls.
macOS and arm64 iOS Simulator compilation are recorded separately in `TEST_REPORT.md`; Windows/Linux runtime,
physical multi-device ringing/media, suspend/resume and hosted iOS APNs wake are unverified. The GPUI prototype is
preserved and does not gain a hosted pairing UI in this change. Independently enrolled devices must pair explicitly;
matching provider usernames alone cannot securely join tenants.

Reference: `apps/macos/Sources/DringgPhoneUI` and `apps/apple-shared/Sources`. Tauri implementation: `apps/tauri/src` and `apps/tauri/src-tauri/src`. The existing native workflows and identities are preserved while the call-window extension below is added. Authentication remains standard SIP registration through the original engine; no replacement backend, proprietary session service or cloud login is introduced. This matrix records current implementation and evidence; **implemented does not mean release verified**. “Browser” means frontend tests/E2E with mocked Tauri IPC; it does not prove a real native adapter. No full feature-parity or Windows/Linux support claim is made.

| Feature | macOS Implementation | Tauri Strategy | Target Platforms | Status and evidence |
|---|---|---|---|---|
| Navigation and commands | Dial, Calls, History, Contacts, Settings; Cmd+1…4, Cmd+L, Cmd+comma; local call shortcuts | Svelte screens, platform-modifier shortcuts, settings integrated in workspace | macOS / Windows / Linux | **Implemented.** 14 frontend tests and 12 Chrome E2E tests pass with mock IPC; full native shortcut audit pending. |
| Account list and editing | Account status, add/edit/delete, register enable, retry/edit recovery | Shared Rust Store, Svelte account form, native snapshot/actions | macOS / Windows / Linux | **Implemented.** Shared domain and account-form/browser coverage pass; packaged account round trip pending. |
| Account fields and validation | Optional display/auth names, proxy/password; username/domain required; UDP/TCP/TLS, SRTP, expiry, enabled; byte limits and SRTP/TLS constraints | Rust `AccountForm` at command boundary and frontend gating | macOS / Windows / Linux | **Implemented.** 271 shared-domain tests include form validation; browser security gating passes. Real provider account workflow remains a release check. |
| Credentials | macOS Keychain generic password service; blank edit password retains old one; missing/unreadable secret is visible | Native keyring adapter; password is excluded from serializable/debuggable DTO and snapshots | macOS / Windows / Linux | **Implemented.** Native linked tests cover exclusion and browser tests cover clearing. Production Keychain access/permission and user items remain unverified. |
| Persistence and existing-data import | Core SQLite account/history storage; legacy `accounts.json` is retained/renamed on migration; database-unavailable behavior is read-only fallback | Isolated Tauri identity; explicit import stages SQLite Online Backup and carries credentials/preferences/contacts with rollback; source remains untouched | All; existing macOS import on macOS | **Implemented, user-data release gate pending.** Migration has 10 fixture tests; actual user's Keychain/data and failure recovery are not verified. Legacy JSON-only case directs the user to upgrade the native app, then retry. |
| Dialing and paste | Account selection, keypad, long-press 0 adds `+`, numeric paste cleanup, engine/account/call-limit validation, inline errors | Shared dial intent/model and Svelte keypad; native worker dispatch | macOS / Windows / Linux | **Implemented.** Domain tests and browser no-account/paste flows pass; real packaged dialing is pending. |
| DTMF | Send to focused active-media call; allow dialing a new call instead; don't steal text-field input | In-call 12-key pad and keyboard input, explicit call-ID intent with native focus/media validation | macOS / Windows / Linux | **Implemented.** Shared live Asterisk evidence and new mocked-IPC keypad/keyboard regressions pass; native keyboard end-to-end remains pending. |
| Call lifecycle and controls | Four-call limit; answer/decline/hang up, mute, hold/resume/switch, dismiss; answering/resuming holds other calls; never auto-resume | Serial `CoreEngine` worker/EventPump, shared reducer/intents and live Svelte cards | macOS / Windows / Linux | **Implemented.** Shared domain + adapter tests and real Asterisk registration/SRTP echo/hold/resume pass. Incoming and packaged multi-call scenarios remain pending. |
| Microphone access | AVFoundation prompt before first answer/call; coalesced prompt; denial still allows call and shows notice; revalidate after prompt | Native permission gate with bounded wait/abort and core revalidation | macOS native; Windows/Linux platform adapters | **Implemented.** Native bridge compiled; allow/deny with real hardware/dialog remains pending. |
| Blind transfer | Contact or typed destination, REFER progress/success/failure; if call ends before final event, outcome unknown | Shared transfer intent/presentation; type a destination or select a local contact | macOS / Windows / Linux | **Implemented.** Existing live Asterisk failure path and new local SIPp success/failure/NOTIFY regressions pass. Packaged provider transfer remains pending. |
| Dedicated call window (requested extension) | Singleton AppKit call window; new-call reveal, safe close/hide and Calls reopening | Singleton Tauri call window pops on each new incoming/outgoing call; close hides; Calls navigation reopens | macOS / Windows / Linux | **Implemented; runtime popup pending.** Native transition tests and 320×480 light/dark mocked-IPC shell checks pass; actual OS focus/hide behavior is unverified. |
| Supervised transfer (requested extension) | Hold/consult/complete/return through shared Apple store and Swift attended binding; contact or typed destination | Hold original, consult on the same account, complete with real REFER/Replaces; cancel ends consultation and returns to original | macOS / Windows / Linux | **Implemented.** Shared/native lifecycle tests and local SIPp attended-transfer wire success/failure pass. Provider replacement/media and packaged native workflow remain unverified. |
| History and callback | Newest-first, 50-row pages, incoming/outgoing/missed/not-answered, delete/clear/copy; callback respects account rule | Shared HistoryModel and SQLite; Svelte history actions | macOS / Windows / Linux | **Implemented.** Shared domain and live persisted history pass; browser suite covers confirmed clear/callback. Full native history UI smoke pending. |
| Contacts and CSV | Local search/CRUD/call/copy/import/export/reload; shared field validation and duplicate/size limits | Shared contacts model, file repository, native dialogs and protected save destination | macOS / Windows / Linux | **Implemented.** Domain CSV tests and browser create/edit/cancel pass; real file-dialog import/export round trip pending. |
| Contact presence | Advisory only; first 64 filtered contacts while screen active; unsubscribe/clear on hide, background or offline | Shared presence policy and native event forwarding; localized status text and dots, including Unknown | macOS / Windows / Linux | **Implemented.** Domain, loopback PIDF/RPID and compact UI tests pass; production-provider subscription remains pending. |
| Own availability (user-requested extension) | No own-status selector in the reference | Persist Available/Busy/Away/Do Not Disturb; apply before restoring accounts; engine publishes SIP presence and rejects new incoming calls with 486 in DND | macOS / Windows / Linux | **Implemented; macOS verified.** Six sanitized wire tests, live active-media/outgoing test, ABI/binding tests and native selector smoke pass. Local SIP acceptance and provider publication are separate; provider support is required for remote visibility. Windows/Linux runtime unverified. |
| Appearance/language/accessibility | System/light/dark; English/French catalogs; accessible labels and announcements | Svelte semantic tokens and theme/language support | macOS / Windows / Linux | **Implemented.** Light/dark axe checks show zero violations on tested Dial/Settings; full French review and VoiceOver remain pending. |
| Audio devices/hotplug | CoreAudio listener with 300 ms debounce; persist by device name+driver; absent saved device falls back and is restored when present | Native CoreAudio listeners with 300 ms debounce; selected device persisted; fallback on absence | macOS native; Windows/Linux platform adapters | **Implemented.** Native C harness exercised 3 listeners, debounce (one callback after burst), off-main delivery, stop cancellation and zero listener-removal errors. Physical device hotplug/fallback/return remains pending. |
| Notifications | macOS UN incoming actions Answer/Decline; suppress only when focused window; silent incoming/missed; retract stale notice | Native UN adapter with actions, retraction and cached permission state | macOS native; Windows/Linux platform adapters | **Implemented.** Bundled/pending-authorization harness passed; real OS allow/deny, delivery, action clicks and retraction remain unverified. |
| Ringtone and missed-call indicator | One bundled looping `NSSound`; stop at accepted answer/decline/shutdown; Dock missed badge clears when Calls is viewed | Native NSSound lifecycle and Dock badge integration | macOS native; Windows/Linux platform adapters | **Implemented.** Native bridge compiles and bundle was observed; audible transitions and real badge interaction remain pending. |
| Custom window titlebar | Native macOS window conventions | Svelte custom chrome and explicit Tauri drag/minimize/fullscreen/maximize/close permissions; native resize/shadow/DPI | macOS / Windows / Linux | **Implemented.** macOS fullscreen/restore and startup checked in real bundle; Windows/Linux and multiple monitors unverified. |
| Native clipboard | Copy complete SIP/contact/history address to pasteboard | Official native clipboard plugin through bounded write-only command; display label separate from raw URI | macOS / Windows / Linux | **Implemented.** Native UTF-8/NUL bounds and complete long-URI frontend command regressions pass; no clipboard read permission. |
| Tray and application lifecycle | Dynamic account/call menu; close behavior obeys keep-running preference; Quit confirms live calls and awaits shutdown | Tauri-owned dynamic tray, close/minimize/fullscreen/restore, single-instance activation and guarded quit | macOS / Windows / Linux | **Implemented.** Real bundle was observed; fullscreen enter/restore, minimize/launch restore, quit confirmation and shutdown inventory passed. CUA reactivates the app after close/action, so the intermediate hidden state could not be asserted. |
| Network and wake | NWPathMonitor baseline/change and NSWorkspace wake; coalesce for 1 s off UI thread | Native path/wake bridge and shared network coordinator | macOS native; Windows/Linux platform adapters | **Implemented.** Harness verified initial path snapshot and stop prevents later path events; actual sleep/wake and network transition recovery remain pending. |
| Errors, storage and TLS status | Explicit engine/database/audio/registration failures; TLS availability is reported, never inferred | Typed native errors/status and shared fallback rules | macOS / Windows / Linux | **Implemented.** Shared fallback tests and native bundle status observed. Fault injection against packaged app remains pending. |
| Bundle identity/data isolation | Existing production bundle/data remains owned by native app | Tauri dev identity `org.dringg.phone.tauri.dev`, separate storage/Keychain namespace | macOS / Windows / Linux | **Implemented.** Identity isolation is configured. Do not claim access/migration of production data; explicit copy flow and production Keychain use remain a user-data release gate. |
| Global shortcuts, call URL schemes, updater, autostart | Not implemented in audited macOS source | No global shortcut, URL-scheme, or updater parity feature. Optional autostart is an added extension, not inherited behavior. | macOS / Windows / Linux | **Outside baseline.** Keep any optional added feature clearly separate from parity claims. |

## Verification boundaries

The user-requested Android 0.1.1/code 2 update carries the startup/layout corrections below under the existing
production package/signing identity. Artifact compatibility checks are recorded in `TEST_REPORT.md`; the version
bump alone adds no device, provider or other-platform runtime evidence.

Native Android follow-up, 2026-11-17: the previous production APK's startup failure was reproduced on API 37.
The corrected minified development APK passes two real cold starts with engine ready and certificate-verified TLS;
the JNI container test also passes startup, paused loopback account add/remove, mapped errors and recreation.
The dialer now scrolls as one portrait surface, adapts key sizing to width/text and keeps navigation names accessible
when large text requires icon-only items. Compact/landscape English/French layout evidence is recorded in
`TEST_REPORT.md`. Android 11 physical-device confirmation, provider registration/calls, audio, keyboard and TalkBack
remain separate checks. This Android correction does not promote Tauri or another OS to verified.

The following early Tauri migration snapshot is historical. Later dated call-window and Windows-release sections
supersede its build/test counts and compile-tool limitations, while its unexecuted runtime gates stay open.

- Frontend: Svelte/strict TypeScript has zero diagnostics; 14 frontend tests, 12 Chrome E2E tests (mock IPC), and tested light/dark axe checks pass.
- Shared Rust: 271 domain tests, 11 adapter unit tests, and 2 live Asterisk scenarios pass. Live scenarios use null audio.
- Native macOS: 26 native tests including 10 migration fixtures have passed; a recent URI fix may add one test. Strict Clippy and a real 23.18 MiB release bundle passed. The final test/report refresh is in progress; see `docs/TEST_REPORT.md` for its final reconciliation.
- Runtime observation: French “Prêt / En ligne / TLS”, real MacBook audio choices, fullscreen/restore, minimize/launch restore, and quit flow were observed in the app. Close behavior did not prove the hidden intermediate state because CUA auto-reactivates the window.
- Not verified: actual incoming notification permission/actions/retraction, audible ringtone, physical calls/audio/hotplug/wake, production Keychain access or real-user migration, full French review, VoiceOver, Windows build/runtime, and Linux runtime. Windows compile-only check was blocked by missing `llvm-rc`; it is not a successful type-check.

No row should be promoted to release verified from mock IPC, shared-core tests, compilation, or bundle creation alone. Keep each OS and hardware-dependent result explicit.

Windows GPUI build maintenance (2026-11-27): `pnpm build:desktop` now refreshes the default native core incrementally before the offline Rust release build, addressing stale archives missing `dg_engine_set_availability`. This changes build orchestration only; executed results belong in `TEST_REPORT.md` and do not establish Tauri or Windows runtime parity.


## Native Android background calling (2026-11-16)

Implemented: permanent registration/notifications, bounded FCM wake, optional Firebase client and saved-account
hosted enrollment/routing with explicit upload, current-token acknowledgement, encrypted credentials and fail-closed
startup/cleanup. Behavior checks passed 221 core, 26 binding and 75 app JVM tests; both app variants passed 75/75.
Android 17 arm64 evidence includes 9 native lifecycle/callback tests and two actual TCP reset cases with 87 assertions;
earlier 2 service and 1 real-GMS token checks also passed. Gateway source tests and isolated Asterisk 20.6.0 aarch64
configuration/TLS/activation/reload/AGI-filter checks passed.

The hosted gateway is deployed at `phone.dringg.com`; public HTTPS/SIP TLS and its isolated network rules
were checked. Real zero-account FCM v3 passed: HTTPS enrollment/token acknowledgement, ordinary process death,
server HTTP v1 send, new Android process/service without an Activity, no phantom call and 30.1-second expiry,
followed by precise fixture cleanup. The native endpoint-readiness image is deployed and the corrected proxy APKs
are built. Final synthetic SIPv8 passed actual AGI/FCM → cold Android → TLS re-registration → incoming native SIP/180,
one phone leg, no recovery through the first Ended event, caller cancellation, notice retraction, lease expiry and
precise fixture cleanup. A later wake-only recovery was outside the call lifetime. External-provider INVITEs,
media, audible ringing and physical Doze/OEM behavior remain unverified. Local build/lint/R8 checks passed.
After explicit approval, a single-use 24-hour invitation was issued for manual emulator enrollment. The debug APK is
ready; issuing an invitation does not verify a real provider call or physical-device behavior.
Android Force stop / Stop intentionally requires reopening; Telecom remains separate.
This native Android work does not alter Tauri parity. See
[Android behavior and validation](ANDROID_BACKGROUND_CALLS.md).

Known platform limit: the official Windows notification adapter cannot retract already delivered notices; Windows/Linux permission queries reflect plugin permission rather than OS notification settings. Linux retraction also depends on the notification server/listener. The macOS UN adapter supplies native authorization and retraction; window/tray actions are the cross-platform fallback.

## Windows single-file release evidence (2026-11-16)

The Tauri app now cross-builds as a Windows x64 GUI executable with all native libraries and C/C++ runtimes linked statically. `build/releases/windows-x64/DringgPhone-0.1.0.exe` is 23,044,096 bytes; import inspection finds no non-system DLL dependencies. Windows-specific browser chrome/layout checks pass in both compact sizes/themes with mocked IPC. This establishes a build and artifact result, not native Windows feature parity: Windows/WebView2 execution, media, notifications, credentials and lifecycle still require real Windows testing. The installed WebView2 runtime remains a platform prerequisite.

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

The native Settings source now groups Calling into initially collapsed Hosted calling and Call permissions cards. Secondary explanations and connection observations use disclosures; the account card keeps the compact provider status. About contains the diagnostics entry. English and French copy is shorter, including the two demo-only diagnostic labels, while upload/removal/Offline consent, pending work and error notices remain available. Direct/Hosted routing and On/Off retain the behavior documented above.

The combined Settings/status source passed all 120 app JVM tests, native FCM debug/app-test assembly and zero-warning/error lint. All-bundle locale checks found no missing French keys, resource-kind or numbered-argument mismatches. The final APK `82035297…414c37` passed all four synthetic English/French × font-scale 1/1.5 Settings-content cases, producing 20 screenshots; representative final views were inspected without clipping/localization issues. The same APK was installed with `-r` on the real-account emulator with unchanged UID and preserved data, then MainActivity launched. Earlier executed evidence retains its recorded scope. See [the Android record](ANDROID_BACKGROUND_CALLS.md).

Hosted contact presence is unsupported and now stays Unknown rather than reporting Offline from a rejected subscription. Settings refreshes credential-free provider observations every 15 seconds only while STARTED; observations older than 60 seconds become Unknown. Automatic HTTP reads run outside the mutation mutex and accept results only for the same route, session and visible lease, preserving an explicit Off while a read is blocked.

Four isolated actual Asterisk outbound cases passed MD5 registration/INVITE authentication, caller identity, target-user forwarding and cancellation cleanup. This verifies the generated route with a synthetic provider; foreign contact domains are replaced by the configured provider address, and the deployed Asterisk 20.6 digest adapter lacks SHA-256. The user confirmed that WeAccess blocks non-French source IPs and the hosted server was then in Amsterdam, and selected their own French server for the gateway. French staging is recorded below. Independent probes support the source-dependent reachability difference, but did not identify the exact filter. Native “Rejected” includes timeout failures and is not proof of wrong credentials. At the diagnostic checkpoint Amsterdam-hosted WeAccess calling was blocked; no successful real-provider call, physical-device or Tauri parity is added by these checks.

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

The hosted worker now repairs only a public caller name that already contains U+FFFD, when the raw SIP From display is malformed UTF-8 and its bounded lossy form exactly matches Asterisk’s current name. It uses a whole-display Windows-1252 fallback before a literal AGI caller-name update. Valid Unicode, restricted/anonymous identities, mismatches, oversized and escaped/unsupported headers are left unchanged; number and presentation are preserved. The full backend suite passed 150/150 tests. Four isolated network-none Asterisk 20.6 cases under the 96-PID/384 MiB/0.75-CPU limits reproduced the pre-fix loss and verified repaired Latin-1/CP1252 smart quotes plus unchanged valid UTF-8 on the actual TLS phone From header; cancellation left zero channels. Android/JNI/notification code and APK `82035297…414c37`/native core `f0777527…8053c` are unchanged. Binary/source provenance confirms the existing native legacy fallback and byte-array UTF-8 bridge; no Android rebuild is needed. The worker-only French image `10dad1631db620ac10adfbcf4d9de714fde0362da961edca43871ca51aedc430` is deployed. Remote 4/4 image validation passed under the same limits; public health 200, anonymous-account 401 and hostname-trusted SIP TLS 5061 passed. Provider registration is Registered with zero channels, and the gateway/renewal timer are active. Database/secret mounts, runtime isolation, DNS/network and all 26 other containers were preserved. Real-provider repeat calls, Android notification display after this fix and answered media remain separate field checks. No physical-device or Tauri verification is added.

## Dedicated call window and call controls — Tauri phase (2026-11-17)

Tauri now has a separate call window, 380×660 by default and 320×480 minimum. Each new incoming or outgoing call
reveals it once; periodic snapshots do not steal focus. Closing hides the window without ending calls or quitting,
and Calls navigation/tray actions reopen it. Ended cards remain until dismissed; the window hides when none remain.
The main workspace selection is preserved. Missed-call/Dock acknowledgement occurs only when the call window is
visible and natively focused, without changing the main presence-subscription view.

Call cards include answer/decline/hangup, mute, hold/resume/switch, an in-call keypad, audio device selection,
caller/account/codec/security/duration information and address copy. Blind and supervised transfer both accept a
contact or typed number/SIP address. Supervised transfer holds the original, calls the consultation on its account,
and uses genuine REFER/Replaces after answer; cancellation returns to the original. Failure preserves recoverable
calls, and an unknown REFER outcome does not invent success. During this initial Tauri phase the native macOS and
GPUI interfaces were unchanged. The later desktop extension below supersedes that scope. Conferencing remains
outside the audited reference.

Current evidence: 40 frontend tests, 45 mocked-IPC Chrome checks (six call-specific), 41 Tauri native tests and 276 shared
Rust tests pass. Local native/SIPp transfer regressions verify attended wire success/failure separately from UI
fixtures. See `TEST_REPORT.md` for commands and scope. Actual OS popup/focus/close behavior, real-provider replacement
and media, physical audio and Windows/Linux runtime remain unverified.


## Native macOS and GPUI desktop extension (2026-11-17)

The follow-up scope now includes the native SwiftUI macOS app and the GPUI desktop app, in addition to Tauri.
Both native interfaces implement a dedicated call window that appears for each new incoming/outgoing call,
reopens from Calls navigation, and closes without ending calls. Main navigation stays independent.

All three expose incoming answer/decline, hangup/cancel, mute, hold/resume, switching, a call-specific keypad,
audio-device choices and call/security metadata. Blind and supervised transfer accept a saved local contact or
a typed number/SIP address. Supervised transfer holds the original, consults on the same account, and completes
with real REFER/Replaces only after answer; Return to caller cancels consultation and restores the original.
Conflicting and stale actions are guarded, and failed/unknown outcomes preserve recoverable calls.

Native macOS and GPUI test/build receipts appear in `TEST_REPORT.md` alongside the Tauri revalidation. AppKit
singleton/open/hide/reopen is exercised with synthetic models, separately from a real bundled incoming-call
workflow. GPUI builds on this macOS development host do not verify Windows/Linux runtime, and no live-provider
replacement, microphone/speaker or full accessibility claim follows from the model and local SIP fixtures.


All three current arm64 desktop builds pass: native macOS and Tauri release `.app` bundles and the GPUI macOS
development executable. Local ad hoc signatures verify. Native/shared Swift, 282 shared Rust, 65 GPUI headless UI,
40 Tauri frontend, 41 Tauri native and 45 browser checks pass at the scopes recorded in `TEST_REPORT.md`.

## Transfer contact picker with number choice — native macOS and GPUI (2026-11-25)

| Capability | Native macOS | GPUI desktop | Tauri | Status |
|---|---|---|---|---|
| Blind / supervised choice in one transfer UI | Segmented control in the sheet (already present) | Radio group in the sheet (already present) | Unchanged | **Implemented**, model and headless tests only. |
| Pick a saved contact as transfer target | Search field and Contact menu bound to `TransferSheetModel`; the app's `ContactsModel`, loaded on demand | Search field and contact rows from `DringgApp::contacts` | Unchanged (not extended; scheduled for removal) | **Implemented**, model and headless tests only. |
| Choose among several numbers of a contact | Entries sharing a name are one person; Number menu; submit disabled until chosen | Same rule (`TransferContact` in `dringg-app-core`); `transfer-number` radio group | Not implemented | **Implemented** as a grouping of same-name entries. The address book still stores one number per entry on every platform. |
| Typed number or SIP address | Unchanged; editing after a pick returns to a typed destination | Unchanged; same rule | Unchanged | **Implemented.** |

Unverified on both: on-screen layout, the pickers themselves, and real blind/supervised transfers with a provider.
iOS and Android transfer UIs were not changed.

## Windows x64 release build follow-up (2026-11-17)

The current call-window/control source is now compiled into Windows x64 GPUI and Tauri portable executables, plus
a Tauri NSIS installer. Both applications embed the native SIP/media/storage libraries and C/C++ runtimes; their
PE import tables contain only Windows system DLLs. All sixteen genuine FXC shader blobs are embedded in GPUI.
The Tauri installer contains its exact audited portable payload and obtains WebView2 when missing. All are unsigned.

This is cross-build and package evidence from macOS, not Windows call-window, transfer, audio or accessibility
runtime verification. GPUI's OS dependencies include modern Windows ICU, graphics and UI Automation components;
Tauri requires WebView2. See `TEST_REPORT.md` for artifact paths, hashes and exact evidence. The native SwiftUI
application remains macOS-only.

## MyGo continuation checkpoint (2026-11-26)

The separate Go/MyGo inventory contains 1,314 rows: **1,101 tested, 90 ported, 75 gaps, 48 n/a, 0 todo**. The ported total includes **48 divergences**; the gap total includes **25 proposals**. These subsets are not added to the total. Per-row evidence and decisions: `../apps/desktop-mygo/docs/parity.md` and `parity-gaps.md`.

| Capability | Current evidence/state |
|---|---|
| Shared Dial/Contacts placing guard | UI-085 tested: both cross-view orderings, localized refusal, failure retry, stale completion and close/reopen. History keeps its independent routing. |
| Transfer role and focus | UI-136 tested: named Dialog, destination autofocus, singleton, exact prior keyboard/opener focus, bounded disabled/absent fallback, incoming priority and teardown. FR/EN compact/wide PNGs inspected. |
| Native widget probes | UI-257 tested: opt-in, painted geometry/IDs/disabled state only, stale pruning and no retained Context/field values. |
| Native autopilot | UI-258/UI-260 tested over actual MyGo windowHost input and the production mount: EN with one existing account, FR with four; account form/SRTP/save/dial/hang-up/delete via native widget events. OS surface and SIP engine are memory fakes. |
| Autopilot outcome/cleanup | UI-259 implemented and tested, retained as a divergence: failure cleans only tracked own IDs instead of all saved accounts. Startup/queued-call ownership races covered; normal fallback unchanged. |
| Incoming panel and call audio | Previous headless evidence retained; UI-272 is the accepted PDN-2 structural gap, UI-061 raise policy remains proposed, UI-273 controls tested. |

`make check` passed on macOS arm64, including real-core tests and Windows/Linux amd64/arm64 build/vet/test-binary compilation. Real OS windows, physical audio, real SIP providers and Windows/Linux execution remain unverified. Pending owner decisions are retained in `parity-gaps.md`; no recommendation was silently accepted.

The remaining-row audit reviewed all 196 prior ported rows and promoted 106 from executed evidence. The remaining 90 comprise 42 partial/unverified rows and 48 unaccepted divergences. Detailed obligations: `../apps/desktop-mygo/docs/parity-remaining.md`. Calls speaker/empty states now have scoped Status semantics; submitting transfer Cancel/close are disabled with the localized accessible name. No pending redesign decision was accepted.

## Direct SIP recovery continuation (2026-11-26)

The user-reported direct-account peer-disable case now has a local coordinated server/Go/MyGo/Android implementation: an account-specific negotiated withdrawal token drives one eligible remaining master's REGISTER, including unchanged-master cases. It preserves Enabled/native identity and defers active calls; stale identity/ownership/routes cannot authorize queued work. Old-server absence and old-client payload compatibility are covered. This is a requested recovery extension beyond the Rust inventory (RT-025 wire note), not acceptance of earlier parity proposals. Backend/client rollout and a live `centrex.weaccess.pro` check remain unverified. See ADR 0018 and the final test-report checkpoint.
