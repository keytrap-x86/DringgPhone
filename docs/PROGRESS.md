# Tauri migration progress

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

Built and independently audited the production Android 0.1.7/code 8 universal APK using the existing production identity and certificate. The earlier Dev APK remains preserved historically; the production release is now the Android field artifact.

Production [universal release APK](../build/releases/android-direct-recovery-0.1.7-20261127/DringgPhone-0.1.7-direct-recovery-universal-release.apk): **26,767,758 bytes**, SHA256 `a905feddbe4b08f3ee602a5b7e554fb29c2fd01ab5892050166f10d7743b3802`; Android 8/API 26+, target 37, ARM64 + x86_64. R8/resource shrinking, non-debug/non-demo configuration, native SIP, FCM, real audio, production signature continuity and 16-KiB native/ZIP checks pass. The independent R8 audit verifies the recovery/header/strict epoch parsing and guarded native registration chain in the actual APK. [Build receipt](../build/releases/android-direct-recovery-0.1.7-20261127/BUILD-RECEIPT.json), [independent audit](../build/releases/android-direct-recovery-0.1.7-20261127/INDEPENDENT-APK-VALIDATION.json).

JVM evidence is **447 passing results: 224 tests rerun (27 binding + 197 app), 223 core results reused unchanged**; binding/app used the available DebugUnitTest tasks; no release-JVM-variant execution is claimed. Release lint has zero errors and two known ChromeOsAbiSupport warnings. No APK installation, device launch, real provider recovery/call, push delivery or physical audio was executed. The [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) and [aggregate receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) now select the production APK. Signed Mac artifacts, deployed backend/HTTPS status, incomplete public gateway SIP 5061 verification and parity totals below are unchanged; earlier Android Dev checkpoints are historical.

## Fully static MyGo Windows release (2026-11-27)

The requested delivery is now one production-profile EXE, with no runtime extraction or bundled DLLs:
`pnpm release:desktop:mygo` produces `releases/DringgPhone-MyGo-0.1.0-windows-x64.exe`.
The executable is 29,423,104 bytes (28.1 MiB), SHA256
`188ca14bb178a88ee1ba19a4afe0453a9ff14613b15ba4932bf76ee81c8e74a6`.

The core, PJSIP, OpenSSL, Opus, SQLite and C/C++ runtimes link statically through an isolated `/MT` build.
The process binds its own 38 C ABI exports and imports only seven Windows system libraries. Release identity
`org.dringg.phone.mygo`, plain product branding and release/no-inspector/no-download tags are verified; development
and existing apps retain their configuration/data/credential/registration namespaces.

The actual root release command and collection passed. Eight headless linked-core/lifetime/callback tests passed
and are mandatory before promotion. Focused identity/profile/branding tests passed 11/11 under both development
and release tags; 10 registry-model tests and seven staging tests passed. Exact evidence and the unrelated broader
desktopfile suite's Windows limitations are in `TEST_REPORT.md`. The EXE is unsigned; GUI, provider and physical
media behavior were not exercised. The earlier Dev ZIP remains available for development and is superseded as delivery.

## MyGo root build command (2026-11-27)

Added `pnpm build:desktop:mygo` with explicit platform selection and complete-package release collection.
The native Windows x64 path now builds the shared SIP DLL and pinned MyGo app without WSL or launching a GUI,
validates the C ABI and runtime dependency closure, and packages required runtime files/resources together.
Fixed Windows PowerShell 5.1's MSVC import dropping inherited empty environment entries, which broke Go's Git metadata.

The offline Windows build and `pnpm release:collect --kind desktop-mygo --platform windows/amd64` passed.
Artifact: `releases/DringgPhone-MyGo-0.1.0-windows-x64.zip`, 14,458,318 bytes, SHA256
`6c380a11d14598cf927eb2a85d4deb2a6d90af834cda7201f069ffac56456ca5`.
All 10 archived files match the validated package layout; five focused staging tests passed, and a rejected invalid
core preserved the prior release. macOS delivery signing and Linux/cross packaging are wired but not executed here.
No GUI, provider, hardware or new feature-parity verification is claimed; see `TEST_REPORT.md` for exact scope.

## Signed MyGo macOS field builds (2026-11-27)

Historical signed **Dev** packages: the [production Go/MyGo profile](#production-gomygo-macos-builds-2026-11-27) above now defines the current MyGo release identity; these Dev artifacts remain preserved separately.

Built the current Intel core/app and completed explicitly authorized Developer ID signing/notarization for Intel and Apple Silicon packages. Both final ZIPs were extracted and checked. Earlier ad hoc artifacts remain preserved as historical builds.

Current archives: [Intel x86_64](../build/desktop-mygo/dist/direct-recovery-window-intel-developerid-20261126T2322Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2322Z-macos-intel-notarized.zip), **13,942,112 bytes**, SHA256 `729d06b56fe32b16fcb192b58d4a9753de66c36c79ff13791691bcfd4e6aa169`; [Apple Silicon arm64](../build/desktop-mygo/dist/direct-recovery-window-arm64-developerid-20261126T2322Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2322Z-macos-arm64-notarized.zip), **13,221,155 bytes**, SHA256 `0d7a2c39ccab4c9ff1ac66d0e0656dcdca3b2d43b3379a331b02497a777748f0`. Both require macOS 14+ and keep `org.dringg.phone.mygo.dev`.

Both packages have Developer ID signatures (team `5547MCNU8G`), hardened runtime, secure timestamps, main-app audio-input entitlement only, accepted notarization and stapled tickets. Strict signature, ticket and Gatekeeper assessment pass on the build Mac, including the extracted archives. Seven tests using the exact signed Intel core passed under Rosetta with no skips; ARM64 reuses prior lifecycle evidence with unchanged Mach-O sections/payload after signing. No app GUI, physical Intel Mac, microphone or provider recovery was executed. [Intel receipt](../build/desktop-mygo/dist/direct-recovery-window-intel-developerid-20261126T2322Z/BUILD-REPORT.json), [ARM64 receipt](../build/desktop-mygo/dist/direct-recovery-window-arm64-developerid-20261126T2322Z/BUILD-REPORT.json) and [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) record exact scope. Android and deployed backend/HTTPS status below are unchanged; public gateway SIP 5061 verification remains incomplete. Parity totals and the 24 remaining proposals are unchanged.

## Startup, reopen and incoming field build (2026-11-27)

Historical ad hoc package checkpoint: its Mac ZIP is superseded by the [signed Intel/ARM64 packages](#signed-mygo-macos-field-builds-2026-11-27). Its source tests and backend/Android scope remain applicable as recorded.

Fixed the confirmed missing Dock/Finder reopen registration and incoming foreground policy; also made first-window Show and minimized restoration explicit. SDK auto-show already existed, so the reported initial cold-launch symptom was not independently reproduced. New ringing IDs present the main once, preserving drafts and rejecting obsolete deferred requests; ordinary state updates never repeat the activation.

Current [Mac arm64 Dev ZIP](../build/desktop-mygo/dist/direct-recovery-window-20261126T2306Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2306Z-macos-arm64.zip): **13,208,913 bytes**, SHA256 `3f49e0bf253848b0c9b4b234ff06baf5d95caa37734d87706d614001488643fa`; [build receipt](../build/desktop-mygo/dist/direct-recovery-window-20261126T2306Z/BUILD-REPORT.json). Android's universal Dev APK is unchanged: SHA256 `ed88836c977e551e936eeabc204ac1e23fb4b98ca1150eb5754012c1c98ad7f5`; [Android receipt](../build/field-tests/2026-11-26-direct-recovery/Android/20261126T221809Z/BUILD-RECEIPT.json). The [aggregate receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) and [updated field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) identify the current packages and safe Dev installation.

Affected headless suites passed; the final reopen delta passed three repetitions, targeted race, vet and no-web checks, with independent review. Mac signature/extracted-tree checks pass, and the packaged core matches the exact library already covered by seven lifecycle tests. No GUI/device/provider execution is inferred. Current parity remains **1,101 tested, 90 ported, 75 gaps, 48 n/a, 0 todo**, including 48 unaccepted divergences and **24 proposals**.

Backend deployment **succeeded**: schema 9 is active with service/timer running, image `sha256:28db36d9b43784647676813ee8cd197a34701f5cd484c9e5b4a49bdb67c0deb2`; see the [deployment receipt](../build/releases/direct-recovery-gateway-20261127.json) and [actual cutover record](../build/field-tests/2026-11-26-direct-recovery/Backend/remote-20261127/cutover.json). Public HTTPS coordination is healthy (health 200, protected accounts 401), and hostname-verified Tailscale TLS 1.2 passed. Public gateway SIP port 5061 refused connections from Mac/server; a possible shared-LAN hairpin remains unproven, so full public SIP verification is incomplete. The fixture smoke was explicitly skipped without writes. The direct WeAccess field test uses the provider's own SIP route plus HTTPS coordination and may proceed; actual provider recovery, GUI/device behavior and audio remain unverified.

## Local direct-recovery build checkpoint (2026-11-26)

The Android Dev APK in this historical checkpoint is superseded for delivery by the [production Android build](#production-android-field-build-2026-11-27); its earlier test scope remains recorded below.

Historical checkpoint: its Mac ZIP is superseded by the [2026-11-27 field build](#startup-reopen-and-incoming-field-build-2026-11-27); Android is unchanged. Backend status below describes that earlier checkpoint.

Prepared the field-test clients: Go/MyGo macOS arm64 Dev ZIP and Android ARM64/x86_64 Dev APK. Local Mac packaging/signature and seven packaged-core headless lifecycle tests passed. Android native SIP/JNI, real audio, FCM, recovery DEX and signature/alignment checks passed. Neither app was installed or graphically launched for this checkpoint.

Artifact SHA256 identities are Mac `1b207089f107a2d77cfe03560aba0ba2445511d3b89aa8a6f8aea9e6bada9e13` and Android `ed88836c977e551e936eeabc204ac1e23fb4b98ca1150eb5754012c1c98ad7f5`. Receipts: [Mac build](../build/desktop-mygo/dist/direct-recovery-20261126T2220Z/BUILD-REPORT.json), [packaged-core lifecycle](../build/desktop-mygo/dist/direct-recovery-20261126T2220Z/PACKAGED-CORE-VALIDATION.json), [Android build](../build/field-tests/2026-11-26-direct-recovery/Android/20261126T221809Z/BUILD-RECEIPT.json). The [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) and [aggregate receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) preserve identities, installation cautions and exact paths.

Backend status at this checkpoint: **not deployed**. The v2 bundle was uploaded through Termius to the verified root session on `srv-dev100.100.200.2`; preflight stopped on 15 inherited AppleDouble metadata entries missing from the manifest. Actual runtime files match, and read-only schema8 integrity/foreign-key checks pass; a strict manifest correction is being prepared. No service cutover or successful direct-provider recovery is claimed. Earlier dated deployment and release records below remain historical.

## Native macOS distribution signing (2026-11-25)

The native app was blocked on an Intel Mac running macOS 26 by Gatekeeper (reported by the user: the Apple verification dialog), because the staged bundle is only ad hoc signed and not notarized. The reported block is Gatekeeper; how the app behaves on that Mac once it opens is untested. `apps/macos/Scripts/bundle.sh` can now sign with a Developer ID identity (hardened runtime, timestamp, microphone entitlement in `apps/macos/Resources/DringgPhone.entitlements`) and notarize and staple through `DRINGG_NOTARY_PROFILE`. The production bundle was then built with the Developer ID identity (team `5547MCNU8G`) and notarized; `build/macos-app/DringgPhone.app`, `releases/DringgPhone.app` and a regenerated `releases/DringgPhone-native-macos-universal.zip` are accepted by Gatekeeper on the build Mac as "Notarized Developer ID". The app is still unverified on Intel hardware and macOS 26, and microphone capture under the hardened runtime has not been exercised. `releases/DringgPhone.zip` is an older ad hoc copy and was left untouched. Details: [TEST_REPORT.md](TEST_REPORT.md).

## Native macOS universal build (2026-11-19)

The native macOS app builds universal (arm64 + x86_64, macOS 14+), so it can run on Intel Macs. The core xcframework's macOS library is now `macos-arm64_x86_64`, and `bundle.sh` merges per-architecture executables. The x86_64 slice ran under Rosetta and DringgKit passed 54 tests (4 live skips) on both architectures. The universal production bundle is staged as `releases/DringgPhone.app` and `releases/DringgPhone-native-macos-universal.zip` (ad hoc signed, not launched). Nothing has been verified on a physical Intel Mac yet. Details: [TEST_REPORT.md](TEST_REPORT.md).

## Full release rebuild (2026-11-18)

All requested application targets are rebuilt and collected in root [releases/](../releases/): native macOS/iOS, production Android ARM64, GPUI/Tauri macOS, Windows x64 and Linux ARM64. Source and versions are unchanged. Actual fresh compilation/package checks passed while frozen C++ core archives and dependency caches were reused. All 14 current entries match their platform receipts; six older APK versions remain preserved.

Android executed 98/98 Gradle tasks and passes production signing/FCM/native/38-export/16-KiB checks; ZIP payload contents match the prior APK. Apple clean builds/signatures/ZIP trees, Windows static/system-import/shader/installer payload checks, macOS Mach-O/assets/signatures and Linux 398-source/ELF/dependency/assets checks pass. macOS GPUI isolated render/clean shutdown exited 0 in 3.476 seconds; Linux GPUI headless clean shutdown passed; Linux Tauri only passed eight-second process survival (timeout 124). The Linux builder is stopped.

Prior functional, browser, rendered, device and production native-main proofs are explicitly reused at their recorded source pins. No new Apple/Android/Windows production runtime, physical/provider ringing/media or push verification is claimed. Current artifact table: [TEST_REPORT.md](TEST_REPORT.md). Receipts: [Apple](../build/releases/rebuild-apple-20261118.json), [Android](../build/releases/rebuild-android-20261118.json), [Windows](../build/releases/rebuild-windows-20261118.json), [macOS Rust](../build/releases/rebuild-macos-rust-20261118.json), [Linux](../build/releases/rebuild-linux-20261118.json) and [final aggregate](../build/releases/rebuild-final-20261118.json). Gateway source `fa3fec41c261eb4fac227c9b40c1c8adeac2f2c8ef3025a877ecc3b59d8873aa` remains deployed with no daily quotas; no new server deployment occurred.

## Main-screen master observation (2026-11-17)

The reproduced main-screen Reconnexion defect is fixed: `freshAccount()` now observes the snapshot before ignored claim-generation guards can return. The original live app had SIP 200 and zero calls while Main stayed unknown; Accounts navigation immediately showed the local master. The change preserves genuine unknown state, generation checks and three-second expiry.

Shared 371 XCTest (seven live skips) plus 39 Swift Testing functions / 63 executions passed; macOS 33 XCTest plus eight functions / ten executions; iOS 90 passes/one existing package-host skip. Actual mounted RootView tests reproduced three old-order assertion failures and then passed five states from initial unknown through self/other/expiry/recovery, without Settings or native events. All three Apple Release products were rebuilt and staged.

Actual rebuilt root-app verification passed after cold launch: one existing profile restored, SIP 200, `Appels sur ce Mac` and routing options visible on Main, with Settings never opened. No real edit/delete/switch/call occurred. There is no elapsed recovery or continuous-stability claim. Evidence: [before proof](../build/releases/master-observation-before-20261117.json), [Apple build/test receipt](../build/releases/master-observation-apple-20261117.json), [live main-screen proof](../build/releases/master-observation-live-20261117.json) and [final aggregate](../build/releases/master-observation-final-20261117.json). The leading [TEST_REPORT.md](TEST_REPORT.md) table has all 14 current artifact hashes; the no-daily-quota gateway and non-Apple sources/artifacts remain unchanged.

## Daily enrollment quota removal (2026-11-17)

Daily enrollment quotas are removed and deployed: source `fa3fec41c261eb4fac227c9b40c1c8adeac2f2c8ef3025a877ecc3b59d8873aa` (62 files), image `sha256:229fe3d7fe47dd40e2bc1be86e5784cb0191b244c3e7304dfd6445e8c907cac9` read from the [authoritative gateway receipt](../build/releases/quota-removal-gateway-20261117.json). Both per-IP/global daily policy flags are false; the obsolete environment setting is removed. Authentication/proof, request-rate, pending-challenge and resource caps, existing identities and keys remain.

All five phases passed. Local 220/220 tests completed in 10.234 seconds; candidate 219 passed with one Docker-CLI-only skip. All 23 live functional checks passed; silent-disconnect handoff measured 3.066 seconds. Load added six streams and reserved two live-client slots, five rounds, 36-ms health, peak 81/96 tasks and 124,026,880 bytes under 384 MiB, with no PID-limit events. Original records, three unexpired rate counters, 26 other containers, isolation/services/timer, HTTPS 200, protected anonymous 401 and SIP TLS were preserved/verified. Eight own runner files were archived and removed.

All 14 client binaries and hashes remain unchanged and reused; the preceding native UI recovery proof retains its original scope. Final evidence: [final aggregate](../build/releases/quota-removal-final-20261117.json). Previous daily-cap source/image checkpoints below are historical for this policy. This server-only check adds no physical/provider ringing, media or production push claim.

## Native hosted enrollment recovery (2026-11-17)

The collected native macOS app exposed an actual bootstrap failure: SIP registered 200, enrollment begin returned 201 and completion returned 429. Sanitized production counts confirmed the fourth new identity behind one IP exceeded the former per-IP daily creation cap of three; global creations were five of ten. At diagnosis, pending challenges had zero proof attempts. Older unattributed rows do not establish a current signing failure. Native CryptoKit-to-OpenSSL interoperability passed offline.

The reviewed gateway candidate is deployed and healthy at source `20d8460febe1699f9b9ada7eab754c407a3da766c94316a8d7454ced78f61f55`, image `sha256:29346672a3105b7e364d21889b5d4eaf6f6b97562fd2ad466d741d90736b01fc`. Candidate validation discovered 219 tests with one Docker-CLI-only skip. Default per-IP daily capacity is ten with bounded 1–10 operator override; the global ten-per-day cap, other enrollment/authentication limits and existing counters are retained. Precise 429 Retry-After is additive to the unchanged JSON contract. Original records, 26 other containers and security/resource caps are preserved. Final verification passed all 23 live functional checks, with silent-disconnect handoff at 3.084 seconds. Load added six held streams and reserved two live-client slots; five rounds measured 100-ms health, peak 84/96 tasks and 126,468,096 bytes under the 384-MiB cap, with no PID-limit events. Security/authentication and runtime caps, 26 other containers, zero channels and anonymous protected 401 were verified. Eight own runner files were archived and removed.

Native Apple rate handling is complete and rebuilt. Shared 371 XCTest (seven live skips), 38 Swift Testing functions / 62 executions; macOS 33 XCTest plus seven functions / nine executions; iOS 90 passes/one existing package-host skip. The schema-6 [Apple rate-recovery build receipt](../build/releases/apple-rate-limit-recovery-20261117.json) covers explicit localized rate feedback, bounded independent cooldowns, stable identity/proof persistence, expiry-safe nonce renewal and cancellation guards. It does not claim production recovery. No counter reset, manual key grant or diagnostic user SIP credential read/log/upload occurred.

Actual native macOS recovery is verified in the rebuilt root app: one existing profile restored, SIP registration 200 and `macbook.local (cet appareil)` displayed as master. Selecting the actual account row enabled Edit/Remove with white text on blue. No real Save, Delete, availability switch or call was performed. Existing Rust/GPUI/Tauri and Android evidence remains valid for unchanged code. All affected Apple Release products are staged; [TEST_REPORT.md](TEST_REPORT.md) records their current hashes. Closure evidence: [live macOS recovery](../build/releases/macos-enrollment-live-recovery-20261117.json), [gateway verification](../build/releases/enrollment-gateway-20261117.json) and [final aggregate](../build/releases/enrollment-recovery-final-20261117.json). Earlier compact hashes are historical for the four changed Apple entries. Physical ringing/media and production push remain unverified.

## Compact master notices and three-second failover (2026-11-17)

This checkpoint supersedes the earlier master-card, fifteen-second and artifact entries. The notice is now a compact neutral row with one receiving destination, one eligible Receive action and an Automatic menu. The duplicate native Apple summary is removed, including in the Contacts root layout. Unknown state has no large disabled controls; long device names retain complete accessible names while ellipsizing visually.

The French gateway already runs the three-second policy: source 09e1a870f5703a57ca616ebb798fedd34afe40e37994e70a22fa0d643e7b654c, image sha256:10bebfd1aaf4b895f6ae234ea83994d31d75b9fa908145cfdaa3911ff58cbe49, unchanged schema 8. All 23 live synthetic HTTP checks passed, with a 3.088-second silent-device handoff. Load added seven held streams while reserving one existing live client; sampled peaks were 87/96 tasks and 123,060,224 bytes, with no new PID-limit events and a 209-ms health response. Original records, 26 other containers, isolation, firewall and TLS renewal were preserved; fixtures and temporary runners were cleaned up and private rollback/evidence retained on-server.

Desktop validation passed: 455 reported Rust checks including subprocesses and one ignored, GPUI UI 67, localization 10, Clippy, frontend 44, strict Svelte zero errors/warnings, full browser 53 and final focused 12. Native Tauri's 36 tests are retained from unchanged three-second native code. Android 0.1.6/code 7 is signed with the existing production certificate and audited at SHA256 0a1b6090b27140e846ed94404c272e14a2758b95342777201c9f58423686e3f4 (14,189,676 bytes). Both FCM flavors passed 185 fresh app tests and lint; eight device checks and 48 compact-state screenshots passed. Two isolated minified native cold starts and complete Exit in 1.156 seconds are recorded. Core/binding/native lower-layer evidence is reused explicitly from unchanged 0.1.5 source.

Both Linux ARM64 artifacts and their root copies are audited, with production frontend embedding verified for Tauri. GPUI rendered and shut down cleanly; Tauri's evidence remains eight-second process survival only. Native Apple compact rendering and rebuilt iOS outputs are verified. Native macOS Accounts now explicitly selects noninteractive row text, delegates editing to the list’s native primary action, exposes confirmed context-menu removal and uses legible selected foregrounds. Real pointer checks in a bundled fake-account fixture passed for selection, Edit/Remove confirmation and cancellation, switch independence, context menu and double-click. The final native suite passed 33 XCTest plus seven Swift Testing functions / nine executions. The original bundled baseline also worked; ignored NSWindow events in an unbundled harness are excluded as a product repro, and no gesture root cause is claimed.

All requested platform builds and root recollection are finished, including the final native macOS interaction build. Current artifact sizes/hashes are recorded in [TEST_REPORT.md](TEST_REPORT.md), [the release manifest](../releases/manifest.json) and [the root verification receipt](../releases/verification.json), with archival [aggregate evidence](../build/releases/compact-master-three-second-final-20261117.json). Windows execution, physical provider/media/push ringing, distribution signing/notarization and Linux x86_64 are not claimed.

## Compact receiving-call notice (2026-11-17)

In progress after the main-window UI review: replace the framed master panels with a neutral compact destination row, remove duplicate Apple header text, keep one eligible Receive here action, and move Automatic into an accessible options menu. Unknown authority shows a quiet reconnecting row without disabled action stacks. Native Apple and web renders are being checked at narrow widths in French/light/dark; final platform rebuilds and artifact collection will supersede the three-second checkpoint below. No gateway or realtime-policy change is part of this UI correction.

## Three-second disconnect failover (2026-11-17)

The fifteen-second presence grace is replaced by an actual three-second lease. Production deployment completed through the existing authenticated Termius/SFTP connection, with frozen source hash `09e1a870f5703a57ca616ebb798fedd34afe40e37994e70a22fa0d643e7b654c` and image `sha256:10bebfd1aaf4b895f6ae234ea83994d31d75b9fa908145cfdaa3911ff58cbe49`. All 23 live checks passed; silent-device handoff measured 3.088 seconds. Seven added held streams plus one reserved existing client stayed within the existing resource limits (87/96 sampled tasks, 123,060,224 bytes peak memory, no new PID-limit events). Existing records, 26 other containers, schema 8, isolation, firewall and TLS renewal were preserved. Synthetic fixtures were removed, private rollback backup retained, and transport evidence archived privately on the French server.

Desktop source checks pass: 454 reported Rust checks including subprocesses (one ignored), 43 frontend tests, 36 native Tauri tests, 49 browser checks, strict Svelte and Clippy. Apple releases are rebuilt and verified; final Android signed packaging and Linux frontend-embedding checks are in progress. Root `releases/` remains gitignored and will contain the refreshed complete collection and verification receipt.


## Manual master selection and faster real time (2026-11-17)

Manual incoming-call destination controls and faster coordination are implemented on every client. Users can choose “Recevoir les appels ici” for a SIP account or return to automatic PC priority. The server confirms selection, preserves preference through reconnects and falls back while the chosen device is ineligible. Existing calls survive route changes and preference switches.

The schema-8 French gateway is deployed and independently verified. Twenty live functional checks pass; the production load check completed 35 one-second polls across seven added streams while reserving capacity for an existing device. Peak samples were 81/96 tasks and 122,466,304/402,653,184 memory bytes; no new PID-limit events, health 218 ms. Original records and 26 other containers were preserved. Private backups and runner evidence remain on-server; temporary runners were removed and the direct-upload folder was privately archived. Source transport used the existing direct Termius SFTP connection after automatic approval review rejected the retired-host relay destination.

Signed Android 0.1.4/code 5, both Windows x64 applications/installer, native/Tauri macOS and GPUI, unsigned iOS arm64 device/simulator, and both Linux ARM64 releases are rebuilt. The final manifest/checksums are collected in root `releases/`. `TEST_REPORT.md` distinguishes executed tests, build checks, isolated startup checks and field limitations. This checkpoint supersedes the automatic-only UI below.

## Root release folder (2026-11-17)

Distributable artifacts are collected directly in the root `releases/` directory, ignored by `/releases/`.
This includes standalone executables, production APKs, macOS `.app` bundles and platform archives. Standard
release build commands stage their outputs there; `pnpm release:collect` collects existing builds.
See `releases/README.md` and `releases/manifest.json` for downloads, source paths and hashes.

## Current automatic devices release (2026-11-17)

Devices now connect automatically using saved SIP account credentials. Application pairing/code association is
removed. Every client projects the server's current master; a registered desktop has priority, with expiry-based
phone fallback. Desktop hosted routing preserves provider settings/passwords and uses an atomic native idle guard,
so a newly arrived call cannot be ended by route replacement. Credentials stay in native protected storage.

The schema 7 French server is deployed and independently verified: 190 local tests, candidate validation, 15 live
functional checks, eight held relay polls, HTTPS health 200/auth 401 and trusted SIP TLS 5061. Highest sampled load was
75/96 tasks and 109,441,024/402,653,184 memory bytes; health 389 ms while polls were held. Existing records and all
26 other containers were preserved; own temporary transfer/runner files are removed and private recovery material
remains on the server.

Signed Android 0.1.3/code 4, both Windows x64 applications/installer, native/Tauri macOS and GPUI, and unsigned iOS
arm64 device/simulator releases are rebuilt. Both Linux ARM64 releases are also built, with bounded isolated smoke evidence. See `TEST_REPORT.md` and
`build/releases/README.md` for executed checks, artifact hashes and field-test limitations. Earlier entries below
are retained historical checkpoints.

## Gateway deployed; Android 0.1.2 built (2026-11-17)

At the user's explicit request, schema6 gateway image `23be4d30…58fed244` is deployed and healthy on
`phone.dringg.com` in France. Public HTTPS 200, anonymous accounts/realtime 401 and trusted SIP TLS 5061 pass.
Live synthetic pairing/master/expiry/phone-opt-out checks and eight held relay connections pass, with exact fixture
cleanup. Original tenant/installation state and all 26 other containers are preserved; private rollback material
remains on the server. Temporary upload/listener/runner cleanup is complete and no SSH credentials were created.

The production APK is `build/releases/DringgPhone-0.1.2-arm64-v8a-release.apk` (14,154,540 bytes), version 0.1.2/code 3,
same production signing certificate as 0.1.1. SHA256:
`6ab4b6e916a4114a67f4ea374e85a15ffcaad1312afef67bb9973e4cc20459d1`.
Release lint, 145 JVM tests and 16 KB APK/ELF alignment pass. An isolated minified smoke package passed two native/TLS
cold starts plus Exit, blocked notification-style reopen and explicit launcher reopen. The production package was
not installed or uploaded. Detailed results and retained field gates are in `TEST_REPORT.md`.

## Settings exit action (2026-11-17)

Added full quit to desktop General settings; Tauri no longer limits its settings quit action to compact windows.
Android's exit work adds a durable stopped-calling state and complete local cleanup/termination, with active-call
confirmation and explicit launcher reopening. Saved account credentials and the background opt-in are preserved.
Android ordinary and Firebase builds each pass 145 unit tests/lint; desktop Settings quit passes its compile/unit/browser checks.
Executed checks and the limits of device verification are recorded in `TEST_REPORT.md`; no release artifacts or
hosted deployment are replaced by this follow-up.

## Hosted realtime and master-device source (2026-11-17)

Added gateway-owned device election and live master status across participating Android, Apple and Tauri clients.
Explicit pairing shares the existing hosted SIP account; an online registered computer receives new calls before a
phone. A suspended opted-in Android phone remains the push fallback after the computer's 15-second lease expires.
Held requests return election changes immediately, with a four-second maximum heartbeat interval. Switching an
account off locally removes that device's candidacy; existing calls are preserved.

Pairing capabilities and pre-generated retry bearers are stored in native protected storage. Generated SIP routes
remain native, preserve original provider settings/passwords and cannot silently fall back to direct registration.
Device names/master observations are safe projections and are cleared when stale. The gateway backend suite passes
166 tests; Tauri passes 274 shared-domain tests, 35 native tests, 19 frontend tests and 37 Chrome regressions (including four hosted checks).
Android passes 134 JVM tests/lint; Apple passes its logic/macOS checks and unsigned arm64 Simulator build. Final Android/Apple commands and boundaries are recorded in `TEST_REPORT.md`.

This is source work only. The deployed gateway and prior release artifacts were not replaced. Real multi-device
calls, physical background wake, production schema migration and Windows/Linux runtime are still unverified. iOS
foreground coordination is implemented; hosted APNs wake remains unavailable and the private APNs trial stays intact.

Updated 2026-11-17. This is the resumption checkpoint. Feature detail is in [`FEATURE_PARITY.md`](FEATURE_PARITY.md); release gates and ownership are in [`IMPLEMENTATION_PLAN.md`](IMPLEMENTATION_PLAN.md). The final executed checks and platform boundaries are recorded in [`TEST_REPORT.md`](TEST_REPORT.md).

## Android 0.1.1 phone update (2026-11-17)

At the user's request, Android is now **0.1.1/code 2**. The production update is
`build/releases/DringgPhone-0.1.1-arm64-v8a-release.apk` (14,134,460 bytes), with the startup/layout fixes,
native SIP, Firebase and normal audio. Package `org.dringg.phone` and signing certificate match the prior
0.1.0/code 1 production APK; release assembly/lint, signature and 16 KB alignment checks pass. SHA256:
`18f6cda8d0ea60ce8796b06399187f0166bce489802efb1277ff7bbf9993b503`. This APK is intended for in-place
installation over the existing production app. Phone installation and Android 11 field confirmation were not
executed here. The earlier `.dev` artifact below remains a separate development build.

## Android startup and responsiveness correction (2026-11-17)

The November 16 production APK below is historical and has a reproduced startup defect. On API 37, ART rejected
the minified native wrapper's account-add method for invalid monitor exception handlers, after the SIP core logged
successful startup. The presence membership cache now uses concurrent set operations; the corrected minified APK
passes two cold starts with engine ready and verified TLS. Safe startup diagnostics now retain stage/class/status
and bounded code identifiers without exception messages or source paths.

The Compose dialer scrolls as one portrait surface when space is tight, sizes keys to the available width/text,
and adapts navigation labels without clipping or losing accessible names. JVM tests pass in both Firebase and
ordinary variants; real JNI startup/account lifecycle/recreation and compact layout evidence are in `TEST_REPORT.md`.
The `localRelease`/`releaseSmoke` switches support release shrinking with local debug signing and isolated data.
The initial correction used development signing; the later user-requested 0.1.1 update above uses the existing
production signing identity. Physical Android 11/multiple-version confirmation,
provider calls, audio, keyboard and TalkBack remain field checks.

Installable local artifact: `build/releases/android-local/DringgPhone-0.1.0-local-arm64-v8a.apk`, 14,134,464 bytes,
package `org.dringg.phone.dev`, local Android debug signature, native SIP/Firebase and normal audio. SHA256:
`0236e4784ad87a7f3bfd06022a684a4266bf5da773db682faa44ab30ad301c4b`. Signature and 16 KB ZIP alignment pass.
It installs alongside the production app and uses development data. Verification metadata/checksum accompany it.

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

## Dedicated call window and transfer completion — Tauri phase (2026-11-17)

Implemented a separate Tauri call window that appears once for each new incoming/outgoing call. Closing hides it
without stopping calls; Calls navigation reopens it, and the main workspace selection is preserved. Cards now keep
the keypad and audio selection in the call surface alongside mute, hold/resume/switch, answer/decline/hangup,
metadata and address copy.

Blind and supervised transfer accept contacts or typed numbers/SIP addresses. Supervised transfer holds the
original, dials a same-account consultation, enables completion only after answer and sends genuine REFER/Replaces.
Cancel returns to the original; native tests cover dialing failure, stale/duplicate actions, unsuccessful REFER
and unknown outcomes. The shared core addition is additive; native interfaces remained unchanged in this initial
Tauri phase, before the desktop extension below.

Validation passed: frontend 40/40, full mocked-IPC Chrome 45/45 (six call-specific), Tauri native 41/41, shared Rust 276/276,
typecheck/build and strict native Clippy. Local SIPp attended success/failure and existing transfer/NOTIFY regressions
also pass; exact receipts are in `TEST_REPORT.md`. Browser screenshot/layout/accessibility evidence does not verify
native popup focus/close or real-provider replacement/media. Those checks, physical audio and Windows/Linux runtime
remain pending. No push/deploy/publish or distribution signing was performed for this work.

The final normal arm64 development app is rebuilt at `build/tauri/debug/bundle/macos/Dringg Phone.app` with
`org.dringg.phone.tauri.dev` and a verified local ad hoc signature. Temporary alternate-identity QA output was removed;
native UI discovery stalled before an actual call workflow, so OS popup/focus/close remains unverified.


## Native macOS and GPUI call-window extension (2026-11-17)

The same call-window/control workflow is now implemented in native macOS and GPUI. Each owns a separate call
surface that appears for a new live call, reopens from Calls, and closes without ending the conversation. Their
main workspaces remain independent. The keypad and audio controls stay with calls; transfer accepts a contact
or typed number/SIP address in both blind and supervised modes.

Native Apple and Rust supervision models handle hold, consultation, answer-gated REFER/Replaces completion,
return to caller and recoverable failure/unknown outcomes off the UI event thread. The original caller's controls
stay reachable while the consultation is focused. Source guards also preserve native missed-call and notification
behavior. Existing account/data identities and application workflows remain in place.

Executed test/build counts and artifact paths are recorded in the later desktop-extension section of
`TEST_REPORT.md`; earlier Tauri-only evidence above retains its historical scope. No real-provider call, physical
media, Windows/Linux runtime or full bundled popup/focus result is inferred from compilation/model tests.


All three current arm64 release builds passed and signatures were verified locally: native macOS at
`build/macos-app/DringgPhone.app`, GPUI at `build/desktop/release/dringg-desktop` (36,567,088 bytes), and Tauri at
`build/tauri/release/bundle/macos/Dringg Phone.app` (27.46 MiB). Native tests passed 33 XCTest cases plus four Swift
Testing functions/five executions; shared Apple passed 370 with seven live checks skipped. Rust shared tests passed
282/282, GPUI headless UI 65/65 plus the final shifted-key regression, and strict Clippy passed. Tauri revalidation
passed 40 frontend, 41 native and 45 browser checks plus typecheck/build. AppKit fake-window and synthetic render
fixtures were exercised; normal bundles, production accounts and live-provider media were not.

## Windows x64 release follow-up (2026-11-17)

The current GPUI and Tauri Windows portable releases, plus the Tauri NSIS installer, are built. Tauri Windows
all-target checking and strict Clippy pass; frontend typecheck/build pass. The rebuilt native archive contains all
37 public C ABI functions including attended transfer, and both applications link native SIP/media/storage plus
CRT statically. Their imports are Windows system DLLs only. GPUI embeds all sixteen genuine FXC shaders; Tauri
installer extraction matches its portable payload exactly.

Artifacts are `build/releases/windows-x64/DringgPhone-0.1.0.exe` and
`DringgPhone-Tauri-0.1.0-x64-setup.exe` in the same directory, with checksums and verification reports. The unsigned
installer obtains WebView2 when needed; the Tauri portable requires an installed WebView2 runtime. GPUI is
`build/releases/windows-x64/gpui/DringgPhone-GPUI-0.1.0-x64.exe` (38,641,152 bytes), with separate hash/import/shader
verification records. No Windows UI/provider/media execution or distribution signing is claimed; earlier macOS
and historical Windows checks retain their scope.

## Transfer to a contact with a number choice — native macOS and GPUI (2026-11-25)

Blind/supervised mode choice, the supervised hold/consult/complete/return flow and a basic contact-fills-the-field
picker already existed in both apps (uncommitted earlier work, kept). This step adds what was missing:

- **Shared rule.** `TransferContact` groups address-book entries that share a name (ignoring case and surrounding
  spaces) into one person; a person with several entries needs an explicit number choice before Transfer or Call to
  consult is enabled ("Choose which number to use."). Implemented in `DringgAppCore` (`TransferSheetModel.swift`) and,
  identically, in `dringg-app-core` (`intents/dial_pad.rs`).
- **Native macOS.** Contact search/selection state moved from the SwiftUI sheet into `TransferSheetModel`; the sheet
  gained a Number menu and loads the address book on demand. Five strings added to the String Catalogs (en + fr).
- **GPUI.** The sheet's contact rows are people, with a `transfer-number` radio group for the number; three messages
  added (en + fr). Tauri was deliberately not extended.
- **Limitation.** The address book still stores one number per entry on every platform (shared CSV contract); a true
  multi-number contact record is a separate cross-platform change.

Executed: Swift builds and tests in `apps/apple-shared` and `apps/macos`, the desktop cargo tests and strict Clippy,
and a development bundle (`org.dringg.phone.dev`, `build/macos-app-dev`, Apple Development identity). Not executed:
any app launch, any on-screen check, any call. Nothing committed.
The two macOS/Apple String Catalogs were rewritten by script in the committed key order and `" : "` separator style
(the uncommitted macOS copy had used `": "`), with the new keys inserted; their content is otherwise unchanged.
No command wrote to `build/macos-app` (its timestamp is unchanged) or `releases/`. Details in `TEST_REPORT.md`.

**Release (2026-11-25, on the user's instruction).** The GPUI macOS arm64 executable and the native macOS app were
rebuilt with the transfer changes and staged in `releases/`. The native app is Developer ID signed and notarized
(accepted, stapled); its universal zip was regenerated. Windows/Linux GPUI, Tauri, iOS and Android artifacts were not
rebuilt. The released apps were not launched. See `TEST_REPORT.md` for hashes and checks.

## Desktop rewrite with MyGo native (`apps/desktop-mygo`) — started 2026-11-25

Branch `desktop-mygo`. Driven by `docs/planning/MYGO_DESKTOP_REWRITE_PROMPT.md`. Resume from
`apps/desktop-mygo/docs/parity.md` (1,314 behaviour rows; current generated states in the continuation checkpoint below) and this section.

- **Phase 0 (core binding): go on macOS arm64.** The core is built as a desktop shared library (new CMake option
  `DRINGG_BUILD_DESKTOP_SHARED`, off by default) and loaded from Go without cgo (purego). `make check` in
  `apps/desktop-mygo` was executed on macOS arm64: real engine with null audio, events and logs from core threads,
  100 create/destroy cycles, race tests. Windows and Linux: compiled (build, vet, test binaries), **not executed**.
  Decision and the seven-point Windows checklist: ADR 0016 (draft). An independent review found no blocker; its two
  major findings (tests skipped silently without the library; events dropped on queue overflow) are fixed.
- **Phase 1 (parity inventory): done** from code and tests. Parts in `apps/desktop-mygo/docs/parity-parts/`,
  formats in `docs/notes/data-formats.md`, MyGo v0.10.0 facts in `docs/notes/mygo-digest.md`. Inventories were
  spot-checked, not fully re-read.
- **Screen specification:** draft in `apps/desktop-mygo/docs/ui-spec.md`; product decisions pending with the owner.
- **Phase 2 (foundations): done and reviewed.** Tokens, theme, kit, kittest, language mechanism, fonts, `mygo.json`
  (identifier `org.dringg.phone.mygo.dev`), no-webview guard (`internal/noweb` + script), data/cache/log folders pinned
  to the development identity (`paths.go`).
- **Phase 3 (logic core): ported, reviewed and integrated** in `internal/core/*` (domain, state, platform, engine,
  contacts, i18n, store, present, intents, wiring, textutil). Reviews compared Go against the compiled Rust on
  generated inputs (contacts CSV, preferences file, directory rules, presentation, intents): no divergence left open.
  Deliberate deviations from Rust: stricter app-identity folder rules (no trailing-dot aliasing), export protection
  on case-insensitive volumes, opaque `Secret` type. Four defects of the Rust app are reproduced as is and pinned by
  tests (account storage mode after a failed read; state changed before the database write; `restore_old` on a
  profile without engine id; hosted-route refresh without rollback): owner decision pending.
- **Engine adapter:** all 38 `dg_*` functions bound (`internal/dgcore`), adapter in `internal/engine`; executed on
  macOS arm64 with null audio; review in progress. Live-server tests exist and were never run.
- **Realtime client** (`internal/realtime`): ported, reviewed (request bodies byte-identical to the Rust serialiser;
  session document read and written compatibly; the hosted gateway was never contacted), fixes applied.
- **Phase 4 (OS integrations, `internal/platform/*`): ported, reviewed, fixes applied.** Single instance elected by
  a kernel file lock; call links only pre-fill; autostart, URL handler, desktop file, notifications, tray, ringtone,
  network, wake, audio hot-plug, Windows DNS, attention; credential stores for macOS (Keychain internet password)
  and Windows (Credential Manager) matching the Rust app's items — never executed against a real store; Linux
  credential store is a stub pending a D-Bus dependency decision. Everything OS-specific for Windows and Linux is
  compiled only.
- **Phase 5, kit:** lot 1 (title bar, call buttons, keypad, status chip, nav bar, avatar…) and lot 2 (dial field,
  call card/row/bar, incoming call card, split view, transfer panels, row list…) built, reviewed and fixed;
  headless PNG galleries in `apps/desktop-mygo/.local/snapshots/`.
- **Application core** (`internal/app`, `main.go`): assembled and reviewed. **Executed by the owner on macOS arm64
  (2026-11-25, twice)** with `--no-os-integration --trace --exit-after 20`: native window opened, real engine
  started and stopped cleanly, exit 0, development identity and isolated data folder, system language detected.
  No microphone prompt (no call was placed).
- **Earlier batch (2026-11-26):** fixes of the application core review (two command lanes so call control is never
  starved, shutdown budgets, idempotent window, TLS trust mode for tests, autopilot isolation, identity guard);
  per-call guard on every answer/decline/hang-up control of the kit.
- **Next:** remaining ported-row evidence, owner decisions and runtime platform checks before packaging; the requested native autopilot/focus/guard work is complete in the checkpoint below. Parity states remain strict.
- **Owner decisions pending:** identity of the release build (reuse `org.dringg.phone.desktop` and its data, or a
  new one — the release build cannot start until decided); four inherited Rust defects (fix or keep);
  `github.com/godbus/dbus/v5` for the Linux credential store; ringtone licence; product choices listed in
  `apps/desktop-mygo/docs/ui-spec.md` section 13; access to the Windows machine (ADR 0016 checklist).
- **Not verified:** anything on Windows or Linux; any real window (`Window.Update` on the main loop); real SIP.
- This section and the other tracking documents are not committed: these files carry earlier uncommitted edits.

## MyGo continuation results (2026-11-26)

Shared Dial/Contacts placement is now one shell-owned request, with localized callback refusal, retry and generation guards. History remains independent. Transfer is a named nonmodal Dialog, focuses its destination and restores the actual prior focus through MyGo's public overlay lifecycle; bounded opener handles cover rebuilt/disabled controls, incoming priority and native-window teardown. Both lots passed separate review and FR/EN compact/wide headless checks.

The user-facing autopilot now drives account creation/fields/SRTP/save, account choice/dial/hang-up and deletion through actual native widget events. A locally authored pinned MyGo surface bridge provides app-local dispatch and hidden-frame preparation. Normal runs create no driver; stripped `mygo_noinspector` builds fail explicitly. Probes contain geometry/IDs only. Exact focus checks protect text input, canceled posts and replaced windows are revoked, and no retained Context, listener or installed SDK patch is used.

The actual native windowHost scenario passed EN/one and FR/four pre-existing accounts with a memory surface, fake SIP and the production mount/core. Baseline restoration is fenced before ownership tracking; queued calls capture a strict owned profile and cannot fall back to a foreign account even after run exit. Only tracked IDs are used in failure cleanup. Independent review found no remaining blocker.

`make check` passed, including the real core's 100 create/destroy cycles and Windows/Linux amd64/arm64 build/vet/test-binary compilation. The final guard-only tightening additionally passed its complete source suite/script. Targeted `-race` checks passed for new native, shared-guard, transfer and strict-profile paths; see `TEST_REPORT.md` for executed scopes. Real desktop/provider/hardware checks remain unexecuted.

Generated parity after the remaining-row audit: **1,101 tested, 90 ported, 75 gaps, 48 n/a, 0 todo** (1,314 total; 48 divergences within ported, 25 proposals within gaps). UI-259 retains the deliberate own-resource cleanup difference; other pending recommendations and owner gates remain in `../apps/desktop-mygo/docs/parity-gaps.md`. No distribution or publication was performed.

## Remaining MyGo ported-row audit (2026-11-26)

All 196 prior ported rows received an exhaustive source/test audit. Added deterministic core races, command-boundary success/failure/argument checks, realtime lifecycle/flags, notification ordering, file-format fixtures, application wiring and screen/keyboard/accessibility regressions. Existing tests were strengthened and cited only when their complete row passed. 106 rows are newly tested; 42 ordinary rows remain partial/unverified. The 26 earlier divergences remain pending and 22 pre-existing differences are now explicitly flagged, for 48 total. No proposal was accepted.

Private engine binding and network fixture constructors preserve production defaults. The test audit fixed submitting transfer Cancel/close semantics and two scoped Calls Status roles. Three inaccurate Rust inventory descriptions were corrected from source. All row/test references resolve, and generated parity/gap checks pass. The complete non-short `make check` passed; the final small screen follow-up and targeted race checks passed separately. Executed details are in `TEST_REPORT.md`; every remaining obligation is in `../apps/desktop-mygo/docs/parity-remaining.md`.

## Direct SIP peer-disable recovery (2026-11-26)

The user confirmed direct SIP on `centrex.weaccess.pro`, using the new Go/MyGo PC app with Android/phone; toggling the remaining PC account restored calls. Source inspection found no targeted REGISTER after a peer withdrawal, and master-only changes cannot identify every case. Local schema9 now emits a negotiated account-scoped epoch for explicit enabled direct withdrawal/removal/revocation. Updated Go/MyGo and Android consumers baseline it, reconcile current routing and queue one fresh eligible self-master registration. Stale ownership/native lifetime, disabled/hosted accounts and synchronous callback loops are guarded; active calls defer it. Legacy clients retain the original payload.

Server model/loopback tests, client fake-service/engine tests and independent review are recorded in the final `TEST_REPORT.md` checkpoint. This does not establish provider Contact behavior, UNREGISTER/REGISTER wire ordering, physical-device behavior or deployment. ADR 0018 describes the extension; no service/provider or production data was accessed.

## MyGo self-update flow (2026-11-30)

Requested: an auto updater in the Go/MyGo app, on MyGo's signed updater with the app's own native interface (no web view, no update window of the toolkit). The app side is implemented: a background and on-request check, a user-started download and install with progress, and a restart that goes through the core's shutdown and is refused during a call, shown in Settings > General > Updates in English and French. Headless tests and the complete `make check` pass on macOS arm64 (`TEST_REPORT.md`).

No build can update yet. The production profile has no `updates` section (the signing key pair and the feed location are owner decisions), and the production macOS scripts sign, notarize and staple after `mygo build`, so the update files `mygo build` writes would not describe the delivered bundle. Both are described in `../apps/desktop-mygo/docs/packaging.md` ("Self-update releases") and `docs/parity-gaps.md` G8. No real check, download, install or relaunch was executed; nothing was signed, published or deployed.

The owner then chose GitHub releases as the feed. The macOS release pipeline now has a step that writes the signed update archive and manifest from the finalized, stapled bundle, and the metadata proof covers the feed and key linked into the executable; both were exercised in a dry run with a throwaway key and ad hoc signing. Still open, both owner inputs: the update key pair (`mygo keygen`) and a public releases repository, since this repository is private and installed copies fetch without credentials. The release profile is unchanged until then.

On 2026-11-30 the owner made `keytrap-x86/DringgPhone` public so that its releases can be the update feed. One owner input remains: the public key of `mygo keygen`. The owner chose plain `v<version>` tags: the repository's latest release must therefore always be a Go/MyGo desktop release.

The owner then generated the update key pair; `mygo.release.json` now carries the public key and the feed (`keytrap-x86/DringgPhone`, plain `v` tags). The Windows release script leaves the section out of its build until Windows update files exist. The next production macOS build is the first that can update; it has not been built.

## Go/MyGo 0.2.0 (2026-11-30)

Production macOS 0.2.0 is built for arm64 and Intel in `build/desktop-mygo/dist/production-0.2.0-20261130/`: Developer ID signed, notarized, stapled, with the signed update archive and manifest of each architecture. It is the first build that reads the update feed. It is not published: the GitHub release `v0.2.0` (both archives, then both manifests) needs the owner's authorization. The Windows 0.2.0 release is not built: it needs the Windows PC. Evidence in `TEST_REPORT.md`.

The owner then had `v0.2.0` published as the repository's latest GitHub release (macOS ZIPs, update archives and manifests; verified from the public URLs). The Windows 0.2.0 build is still to be made on the Windows PC.

Windows updater (2026-12-01): the Windows release script now produces MyGo's per-user installer and signed update files next to the portable EXE, and the app lets only the installed Windows copy update. Decisions by the owner: installer as the updatable form, signing on the Windows PC. Nothing of it has run on Windows yet; the build needs the Windows PC and a copy of the update key there.

The Windows 0.2.0 release was then built on the owner's PC (portable EXE, per-user installer, signed update archive and manifest; first run of the reworked script, exit 0) and verified again on the Mac. It is not uploaded to `v0.2.0` yet, and neither the installer nor an update has been run on Windows.

The Windows files are now in the published `v0.2.0` release (installer, portable EXE, update archive, manifest). From here every latest release must carry three manifests: `darwin-arm64`, `darwin-amd64` and `windows-amd64`. Open: a first install and update check on Windows, by the owner.
