# Tauri migration implementation plan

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

Completed the requested production-signed Android 0.1.7/code 8 universal release, release shrinking, static checks and independent final-APK audit. The production identity/certificate match the preserved baseline. Installation, physical device behavior and live WeAccess recovery remain field checks.

Production [universal release APK](../build/releases/android-direct-recovery-0.1.7-20261127/DringgPhone-0.1.7-direct-recovery-universal-release.apk): **26,767,758 bytes**, SHA256 `a905feddbe4b08f3ee602a5b7e554fb29c2fd01ab5892050166f10d7743b3802`; Android 8/API 26+, target 37, ARM64 + x86_64. R8/resource shrinking, non-debug/non-demo configuration, native SIP, FCM, real audio, production signature continuity and 16-KiB native/ZIP checks pass. The independent R8 audit verifies the recovery/header/strict epoch parsing and guarded native registration chain in the actual APK. [Build receipt](../build/releases/android-direct-recovery-0.1.7-20261127/BUILD-RECEIPT.json), [independent audit](../build/releases/android-direct-recovery-0.1.7-20261127/INDEPENDENT-APK-VALIDATION.json).

JVM evidence is **447 passing results: 224 tests rerun (27 binding + 197 app), 223 core results reused unchanged**; binding/app used the available DebugUnitTest tasks; no release-JVM-variant execution is claimed. Release lint has zero errors and two known ChromeOsAbiSupport warnings. No APK installation, device launch, real provider recovery/call, push delivery or physical audio was executed. The [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) and [aggregate receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) now select the production APK. Signed Mac artifacts, deployed backend/HTTPS status, incomplete public gateway SIP 5061 verification and parity totals below are unchanged; earlier Android Dev checkpoints are historical.

## MyGo root build integration (2026-11-27)

The requested Windows release delivery is one fully static EXE with no runtime extraction, built through
`pnpm release:desktop:mygo`. Use the separate `org.dringg.phone.mygo` release profile, stripped optimized build,
`release,mygo_static,mygo_noinspector,mygo_nodownload` tags, and isolated `/MT` dependency/core archives.
Accept the artifact only after verifying all 38 core exports, Windows system-only imports, release identity/metadata,
matching staging receipt/hash, and headless linked-core/callback/lifetime checks. The unsigned standalone EXE is
`releases/DringgPhone-MyGo-<version>-windows-x64.exe`; GUI/provider/hardware release gates remain separate.
No build success or platform verification is inferred from this plan; executed evidence belongs in `TEST_REPORT.md`.

Add the explicit `pnpm build:desktop:mygo` task while preserving GPUI/Tauri commands. Native Windows x64 packaging
builds the shared core, validates exports/runtime dependencies and collects a complete ZIP in `releases/`.
That Dev ZIP remains supported but is superseded for the requested release delivery.
Acceptance includes the actual root command, complete-package/hash inspection, release collection and clear failure
for unsupported targets or missing requested packages. macOS uses standing authorized signing/notarization; Linux
and Windows cross-builds retain supplied-core prerequisites. Record executed checks in `TEST_REPORT.md`; GUI/provider,
hardware and other-platform validation remain separate gates.

## Signed MyGo macOS field builds (2026-11-27)

Historical signed **Dev** packages: the [production Go/MyGo profile](#production-gomygo-macos-builds-2026-11-27) above now defines the current MyGo release identity; these Dev artifacts remain preserved separately.

Completed the authorized Intel build plus Developer ID signing, notarization and stapling of both macOS architecture packages. Startup/reopen/incoming fixes and direct recovery are included. Physical Intel execution, GUI behavior, microphone/TCC and real WeAccess recovery remain field gates.

Current archives: [Intel x86_64](../build/desktop-mygo/dist/direct-recovery-window-intel-developerid-20261126T2322Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2322Z-macos-intel-notarized.zip), **13,942,112 bytes**, SHA256 `729d06b56fe32b16fcb192b58d4a9753de66c36c79ff13791691bcfd4e6aa169`; [Apple Silicon arm64](../build/desktop-mygo/dist/direct-recovery-window-arm64-developerid-20261126T2322Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2322Z-macos-arm64-notarized.zip), **13,221,155 bytes**, SHA256 `0d7a2c39ccab4c9ff1ac66d0e0656dcdca3b2d43b3379a331b02497a777748f0`. Both require macOS 14+ and keep `org.dringg.phone.mygo.dev`.

Both packages have Developer ID signatures (team `5547MCNU8G`), hardened runtime, secure timestamps, main-app audio-input entitlement only, accepted notarization and stapled tickets. Strict signature, ticket and Gatekeeper assessment pass on the build Mac, including the extracted archives. Seven tests using the exact signed Intel core passed under Rosetta with no skips; ARM64 reuses prior lifecycle evidence with unchanged Mach-O sections/payload after signing. No app GUI, physical Intel Mac, microphone or provider recovery was executed. [Intel receipt](../build/desktop-mygo/dist/direct-recovery-window-intel-developerid-20261126T2322Z/BUILD-REPORT.json), [ARM64 receipt](../build/desktop-mygo/dist/direct-recovery-window-arm64-developerid-20261126T2322Z/BUILD-REPORT.json) and [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) record exact scope. Android and deployed backend/HTTPS status below are unchanged; public gateway SIP 5061 verification remains incomplete. Parity totals and the 24 remaining proposals are unchanged.

## Startup, reopen and incoming field build (2026-11-27)

Historical ad hoc package checkpoint: its Mac ZIP is superseded by the [signed Intel/ARM64 packages](#signed-mygo-macos-field-builds-2026-11-27). Its source tests and backend/Android scope remain applicable as recorded.

Completed and independently reviewed the missing explicit Dock/Finder reopen handler, first-window show/minimized restoration, and once-per-new-ringing-call presentation with stale/shutdown guards. The current destination/drafts survive. Real-window startup/reopen/incoming foreground, permissions, physical audio and live WeAccess recovery remain field gates.

Current [Mac arm64 Dev ZIP](../build/desktop-mygo/dist/direct-recovery-window-20261126T2306Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2306Z-macos-arm64.zip): **13,208,913 bytes**, SHA256 `3f49e0bf253848b0c9b4b234ff06baf5d95caa37734d87706d614001488643fa`; [build receipt](../build/desktop-mygo/dist/direct-recovery-window-20261126T2306Z/BUILD-REPORT.json). Android's universal Dev APK is unchanged: SHA256 `ed88836c977e551e936eeabc204ac1e23fb4b98ca1150eb5754012c1c98ad7f5`; [Android receipt](../build/field-tests/2026-11-26-direct-recovery/Android/20261126T221809Z/BUILD-RECEIPT.json). The [aggregate receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) and [updated field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) identify the current packages and safe Dev installation.

Affected headless suites passed; the final reopen delta passed three repetitions, targeted race, vet and no-web checks, with independent review. Mac signature/extracted-tree checks pass, and the packaged core matches the exact library already covered by seven lifecycle tests. No GUI/device/provider execution is inferred. Current parity remains **1,101 tested, 90 ported, 75 gaps, 48 n/a, 0 todo**, including 48 unaccepted divergences and **24 proposals**.

Backend deployment **succeeded**: schema 9 is active with service/timer running, image `sha256:28db36d9b43784647676813ee8cd197a34701f5cd484c9e5b4a49bdb67c0deb2`; see the [deployment receipt](../build/releases/direct-recovery-gateway-20261127.json) and [actual cutover record](../build/field-tests/2026-11-26-direct-recovery/Backend/remote-20261127/cutover.json). Public HTTPS coordination is healthy (health 200, protected accounts 401), and hostname-verified Tailscale TLS 1.2 passed. Public gateway SIP port 5061 refused connections from Mac/server; a possible shared-LAN hairpin remains unproven, so full public SIP verification is incomplete. The fixture smoke was explicitly skipped without writes. The direct WeAccess field test uses the provider's own SIP route plus HTTPS coordination and may proceed; actual provider recovery, GUI/device behavior and audio remain unverified.

## Local direct-recovery build checkpoint (2026-11-26)

The Android Dev APK in this historical checkpoint is superseded for delivery by the [production Android build](#production-android-field-build-2026-11-27); its earlier test scope remains recorded below.

Historical checkpoint: its Mac ZIP is superseded by the [2026-11-27 field build](#startup-reopen-and-incoming-field-build-2026-11-27); Android is unchanged. Backend status below describes that earlier checkpoint.

Complete locally: Go/MyGo macOS arm64 Dev ZIP packaging/signature verification plus seven headless tests against its packaged SIP core; Android universal ARM64/x86_64 Dev APK with freshly rebuilt native SIP, real audio, FCM and compiled recovery checks. Open gates are backend deployment and reciprocal WeAccess field execution, including GUI startup, permissions and physical audio. Confirm deployment before interpreting field-test recovery results.

Artifact SHA256 identities are Mac `1b207089f107a2d77cfe03560aba0ba2445511d3b89aa8a6f8aea9e6bada9e13` and Android `ed88836c977e551e936eeabc204ac1e23fb4b98ca1150eb5754012c1c98ad7f5`. Receipts: [Mac build](../build/desktop-mygo/dist/direct-recovery-20261126T2220Z/BUILD-REPORT.json), [packaged-core lifecycle](../build/desktop-mygo/dist/direct-recovery-20261126T2220Z/PACKAGED-CORE-VALIDATION.json), [Android build](../build/field-tests/2026-11-26-direct-recovery/Android/20261126T221809Z/BUILD-RECEIPT.json). The [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) and [aggregate receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) preserve identities, installation cautions and exact paths.

Backend status at this checkpoint: **not deployed**. The v2 bundle was uploaded through Termius to the verified root session on `srv-dev100.100.200.2`; preflight stopped on 15 inherited AppleDouble metadata entries missing from the manifest. Actual runtime files match, and read-only schema8 integrity/foreign-key checks pass; a strict manifest correction is being prepared. No service cutover or successful direct-provider recovery is claimed. Earlier dated deployment and release records below remain historical.

## Full release rebuild (2026-11-18)

Completed fresh application builds for every existing target: native macOS plus iOS device/simulator, production signed Android ARM64, GPUI/Tauri macOS, Windows x64 and Linux ARM64. Source and versions remain unchanged. Frozen C++ archives and cached dependencies were reused; actual application compilation and fresh signature/native/archive checks are recorded separately from reused functional tests.

Root collection is complete with 14 current artifacts and six preserved historical APKs. Windows installer payload matches the portable executable; Android production certificate/38-export/16-KiB checks, Apple signing/ZIP trees, macOS Mach-O/assets and Linux source/ELF/assets checks pass. New runtime checks are bounded isolated GPUI render/clean shutdown on macOS/Linux and Linux Tauri eight-second survival only. No Apple/Android/Windows production runtime or provider ringing/media/push test was added.

Current hashes and verification limits are in [TEST_REPORT.md](TEST_REPORT.md). Closure evidence: [Apple](../build/releases/rebuild-apple-20261118.json), [Android](../build/releases/rebuild-android-20261118.json), [Windows](../build/releases/rebuild-windows-20261118.json), [macOS Rust](../build/releases/rebuild-macos-rust-20261118.json), [Linux](../build/releases/rebuild-linux-20261118.json) and [final aggregate](../build/releases/rebuild-final-20261118.json). Historical source-pinned functional suites and main-screen recovery remain reused evidence. The deployed no-daily-quota gateway is unchanged; no server cutover, source change or version bump was part of this work.

## Main-screen master observation (2026-11-17)

Completed: unconditional observable snapshot read before `freshAccount()` guards, retaining network, claim-generation and three-second authority validation. Shared 371 XCTest including seven live skips plus 39 Swift Testing functions / 63 executions; macOS 33 XCTest plus eight functions / ten executions; iOS 90 passed and one existing package-host skip. The mounted actual RootView regression reproduces three old-order failures and passes all five update/expiry/recovery states without Settings/native events. Three Apple Release products are rebuilt and staged.

Live verification is complete in the rebuilt root macOS app: cold launch, asynchronous restoration of one existing profile, SIP 200 and main notice `Appels sur ce Mac` with routing options, without opening Settings. No real edit/delete/switch/call was performed. Current artifact hashes are in [TEST_REPORT.md](TEST_REPORT.md); closure evidence is [before proof](../build/releases/master-observation-before-20261117.json), [Apple build/test receipt](../build/releases/master-observation-apple-20261117.json), [live main-screen proof](../build/releases/master-observation-live-20261117.json) and [final aggregate](../build/releases/master-observation-final-20261117.json). The no-daily-quota gateway and non-Apple source/artifacts are unchanged and retain their earlier evidence. No startup timing, continuous stability or physical ringing/media/push result is inferred.

## Daily enrollment quota removal (2026-11-17)

Completed server change: both per-IP/global daily enrollment quotas and the obsolete environment setting are removed. Frozen source `fa3fec41c261eb4fac227c9b40c1c8adeac2f2c8ef3025a877ecc3b59d8873aa` (62 files) is deployed as `sha256:229fe3d7fe47dd40e2bc1be86e5784cb0191b244c3e7304dfd6445e8c907cac9`, taken from the [authoritative gateway receipt](../build/releases/quota-removal-gateway-20261117.json). Existing identities/keys and authentication/proof/request/pending/resource bounds remain.

Validation is complete: local 220/220 in 10.234 seconds; candidate 219 passed/one Docker-CLI-only skip; runtime hashes and schema-8 integrity/foreign keys; all five deployment phases and 23 live checks. Silent-disconnect handoff measured 3.066 seconds. Six added held streams plus two reserved live-client slots passed five load rounds without PID-limit events. Original records, three unexpired monotonic rate counters, 26 other containers, isolation and service/TLS checks were preserved; eight runners were archived and removed.

No client source/build change was needed: the 14 current binaries and their hashes/evidence are reused, with earlier native UI proof at its original scope. Closure: [final aggregate](../build/releases/quota-removal-final-20261117.json) and [local test receipt](../build/releases/quota-removal-local-tests-20261117.json). Prior daily-cap deployments below are historical; no new physical/provider ringing, media or push test is claimed.

## Native hosted enrollment recovery (2026-11-17)

Confirmed live cause: native macOS enrollment begin 201 then completion 429, alongside SIP registration 200. A fourth new identity behind one IP exceeded the former daily per-IP cap of three; global creations were five of ten. Current proof attempts were zero, and offline native CryptoKit-to-OpenSSL interoperability passed.

Completed implementation/build work:

- Backend rate policy: per-IP default ten per day, bounded 1–10 override, unchanged global ten-per-day cap and authentication/proof/begin/pending restrictions; precise 429 Retry-After with the existing JSON body. Source `20d8460febe1699f9b9ada7eab754c407a3da766c94316a8d7454ced78f61f55`, image `sha256:29346672a3105b7e364d21889b5d4eaf6f6b97562fd2ad466d741d90736b01fc`, is deployed and healthy. Original records, 26 other containers and security/resource caps are preserved; candidate validation discovered 219 tests with one Docker-CLI-only skip.
- Apple rate handling: explicit localized error, bounded independent cooldowns, stable key/bearer, persisted pending nonce/challenge/DER proof, exact pre-expiry reuse and nonce-only renewal after expiry. Cancellation/Keychain and near-expiry idempotency regressions are covered.
- Shared Apple 371 XCTest including seven live skips plus 38 Swift Testing functions / 62 executions; native macOS 33 XCTest plus seven functions / nine executions; iOS 90 passed and one existing package-host skip. All three Release products rebuilt and staged. See the schema-6 [Apple rate-recovery build receipt](../build/releases/apple-rate-limit-recovery-20261117.json).

Final verification completed: all 23 live gateway functional checks passed, silent-disconnect handoff measured 3.084 seconds, and a six-added-stream load check reserved two live-client slots without PID-limit events. The actual rebuilt root macOS app restored one existing profile, registered SIP with 200, showed this Mac as master and enabled Edit/Remove on ordinary row selection with legible selected text. No real Save/Delete/switch or call was performed. Current source/artifact hashes are recorded in [TEST_REPORT.md](TEST_REPORT.md); closure evidence is [live macOS recovery](../build/releases/macos-enrollment-live-recovery-20261117.json), [gateway verification](../build/releases/enrollment-gateway-20261117.json) and [final aggregate](../build/releases/enrollment-recovery-final-20261117.json). Counters and existing identities are preserved, with no manual key grant or diagnostic SIP credential read/log/upload. Prior Rust/Android outputs remain valid for unchanged source. Physical ringing/media, production push and Windows execution retain their unverified scope; earlier checkpoints below are historical.

## Compact master notices and three-second failover (2026-11-17)

This checkpoint supersedes the prior card layout, fifteen-second timing and release checklist below.

Completed implementation and executed checks:

- Compact neutral call-reception rows on native Apple, Android, GPUI and Tauri; duplicate Apple master summary removed; eligible inline Receive and secondary Automatic controls preserve account scope and accessibility.
- Actual three-second server readiness, one-second held polls, exact native gateway-mode declarations, independent maintenance/renewal and request-start expiry with legacy metadata compatibility.
- Native-instance, password-only same-ID replacement, stale binding and applied gateway-group guards; bounded graceful withdrawal and separate mobile background push intent.
- Production gateway cutover and 23 synthetic live HTTP checks, including a measured 3.088-second silent-device handoff; resource/isolation, original-record preservation, cleanup, HTTPS authorization and trusted SIP TLS checks.
- Desktop 455 reported Rust checks including subprocesses, one ignored; GPUI UI 67 and localization 10; Clippy passed. Tauri frontend 44, strict Svelte zero errors/warnings, full browser 53 plus final focused 12. Native Tauri's 36 tests are retained from the unchanged three-second native source.
- Android 0.1.6/code 7 production-signed APK, fresh 185 app tests in each FCM flavor, eight device cases, final minified cold-start/Exit checks and compact UI review. Core-logic 223, binding 27 and native 295 evidence is explicitly reused from unchanged 0.1.5 sources.
- Linux ARM64 releases rebuilt from 398 matching source files with two non-Linux generated schemas excluded; Tauri production assets are embedded. GPUI clean-shutdown smoke and Tauri bounded-survival scope are recorded separately.
- Native macOS Accounts interaction verified through real pointer actions in a bundled fake-account fixture: selection, correct-account Edit/Remove confirmations, independent switches, native context menu, double-click and selected-text contrast. The final native suite passed 33 XCTest plus seven Swift Testing functions / nine executions; its direct table/keyboard tests have narrower event scope than the bundled click check.

Release builds and root recollection are complete, including the final native macOS interaction source. The 14 current artifact sizes/hashes are recorded in [TEST_REPORT.md](TEST_REPORT.md) from the collected manifest, with the aggregate receipt at [releases/verification.json](../releases/verification.json) and archival [compact-master-three-second-final-20261117.json](../build/releases/compact-master-three-second-final-20261117.json). The original bundled baseline also worked, so no reproduced gesture root cause is claimed; ignored unbundled SwiftPM events are excluded as product evidence. Windows runtime and real provider/media/push field checks remain unexecuted, rather than blocking these authorized builds.

## Compact receiving-call notice (2026-11-17)

In progress after the main-window UI review: replace the framed master panels with a neutral compact destination row, remove duplicate Apple header text, keep one eligible Receive here action, and move Automatic into an accessible options menu. Unknown authority shows a quiet reconnecting row without disabled action stacks. Native Apple and web renders are being checked at narrow widths in French/light/dark; final platform rebuilds and artifact collection will supersede the three-second checkpoint below. No gateway or realtime-policy change is part of this UI correction.

## Three-second disconnect failover (2026-11-17)

Completed: three-second server eligibility, backward-compatible metadata negotiation, exact native gateway readiness guard, independent heartbeat/maintenance scheduling, monotonic client deadlines and native identity/generation fences. The production cutover passed 23 live functional checks with a 3.088-second silent-disconnect handoff. Synthetic load, original-record preservation, cleanup, HTTPS protection and trusted SIP TLS checks passed.

Desktop validation reports 454 passing Rust checks including subprocesses (one ignored), 43 frontend tests, 36 native Tauri tests, 49 browser checks, strict Svelte and Clippy. Gateway local suite: 212 passed; production candidate: 212 discovered, one Docker-CLI-only skip. Apple builds and tests are complete. Remaining release work: finish Android signed packaging, prove Linux Tauri frontend embedding, collect final artifacts, and audit the root manifest/checksums.


## Manual master selection and faster real time (2026-11-17)

Completed: authoritative manual selection and automatic reset; prominent main-screen controls on every client; faster readiness publication/recovery; safe existing-hosted-route adoption; stale-response and concurrent-intent fences; bounded graceful shutdown withdrawal; Android signed release, Windows standalone applications/installer, native/Tauri macOS, unsigned iOS device/simulator and Linux ARM64 rebuilds.

Gateway schema 8 is deployed: 204 local tests, candidate tests/migration, 20 live functional checks, live polling/resource verification, public HTTPS/auth/TLS verification and scoped cleanup. Final artifacts and hashes are in the root git-ignored `releases/` folder. Field verification of physical incoming calls/media and Windows execution remains outstanding; it is not implied by successful builds. See `TEST_REPORT.md` for evidence.

## Root release folder (2026-11-17)

Distributable artifacts are collected directly in the root `releases/` directory, ignored by `/releases/`.
This includes standalone executables, production APKs, macOS `.app` bundles and platform archives. Standard
release build commands stage their outputs there; `pnpm release:collect` collects existing builds.
See `releases/README.md` and `releases/manifest.json` for downloads, source paths and hashes.

## Current automatic coordination completion (2026-11-17)

Implemented automatic per-installation P256 enrollment and account-scoped credential matching across devices, removed
application code association, and retained original provider settings and explicit mobile hosted-upload consent.
Desktop gateway adoption uses protected per-device credentials and atomic idle-only native reconfiguration. Actual
gateway registration controls readiness; a verified-contact upstream refresh covers single-contact providers.
Credential changes invalidate stale replies; paused routes remain protected; quitting survives a full refresh queue.

Deployed the schema 7 server after a private schema 6 migration rehearsal and stopped-writer backup. Candidate/runtime
hashes, existing records, all 26 other containers, public health/auth/TLS, 15 live functional checks, eight held relay
polls and temporary-runner cleanup passed. The earlier schema 6 image and both private migration backups remain on
France; do not restore an old database over newer writes.

Rebuilt the signed release APK, both Windows desktop applications and installer, native/Tauri macOS plus GPUI, and
unsigned iOS device/simulator products. Both Linux ARM64 releases built offline; GPUI passed headless startup and Tauri survived its bounded Xvfb check. Review exact signatures,
hashes and checks in `TEST_REPORT.md` and the artifact receipts. Remaining acceptance is user installation and actual
provider/device ringing, media, FCM under physical Doze/after exit, iOS APNs, Windows runtime, full call-plus-API load
and renewal/reboot checks. Earlier plans below are historical checkpoints.

## Authorized build/deploy completion (2026-11-17)

Completed the requested server build/deployment and Android release build. Gateway schema5→6 migration was tested on
a private copy, then applied after a consistent stopped-writer backup. The prior image and schema5 backup remain on
the French host. Public readiness/auth/TLS, original-record/runtime isolation preservation, live ephemeral realtime
handoff/cleanup and eight-held-connection checks pass. Temporary transfer listeners/uploads and remote runner files
were removed, with no new SSH credentials. Do not restore schema5 after new writes without reconciling newer state.

Android 0.1.2/code 3 is signed with the existing production key and staged under `build/releases`; its earlier APK
remains intact. Unit/lint/signature/alignment and isolated minified native startup/Exit/reopen checks pass. Remaining
acceptance: user installation, real hosted incoming/outgoing calls/media, physical multi-device handoff, FCM under
screen-off/Doze and after manual exit, full concurrent-call-plus-API load, renewal/reboot, Windows/Linux runtime and
hosted iOS APNs wake. The rollout does not imply those unexecuted gates are complete.

## Explicit Settings exit (2026-11-17)

Implement a durable Android manual-exit policy, gate all headless/call entry points, stop sources, run bounded local
and own-device gateway cleanup, and terminate tasks/process without deleting saved configuration or globally pausing
paired devices. Confirm active-call loss and preserve launcher-only reopen semantics. Expose full quit from General
settings on Tauri and native macOS through their established quit pathways. Record unit, compile and browser checks
in `TEST_REPORT.md`. Physical-device exit, delayed FCM receipt and subsequent explicit reopen remain acceptance gates
unless separately executed; no distribution signing or release upload is part of this change.

## Hosted realtime/master work package (2026-11-17)

Source implementation adds tenant-owned pairing/account adoption, protected idempotent enrollment retries, bounded
live device leases, deterministic computer priority, mobile push fallback and per-device master labels. The gateway
checks one winner before push/Dial and during wake; explicit local opt-out is distinct from OS suspension. Tauri,
Android and native Apple clients preserve existing provider accounts and fail closed when hosted secrets are missing.

Acceptance completed in source: backend election/security/expiry/race tests; Tauri shared/native/UI checks and compact
browser coverage; platform-specific Android/Swift evidence listed in `TEST_REPORT.md`. No push, deployment, publishing
or distribution signing was performed for this work package. Release acceptance still needs a separately authorized
gateway rollout with private database backup/schema migration and rollback review, upgraded paired device builds,
real incoming/outgoing/media calls, computer disconnect/sleep/network-loss transitions, Android FCM wake and local
opt-out verification. Hosted iOS APNs wake is additional implementation work; foreground realtime is not proof of
background incoming-call delivery. Windows/Linux runtime remains unverified.

The native macOS apps remain the functional reference. This plan records work packages against the current repository and evidence. Implementation and compile success are not the same as release verification. User production data, physical hardware, OS permission flows, and untested platforms remain explicit release gates.

## Work packages and status

User-requested Android update: version 0.1.1/code 2 uses the existing production package and signing identity so it
can replace 0.1.0/code 1 in place. Gate handoff on APK package/version/certificate comparison and alignment checks;
actual installation on the user's phone remains their next step. No new functional test scope is claimed from a
version-only change.

Android startup/responsiveness follow-up (2026-11-17): replace the synchronized presence membership cache that
caused invalid minified monitor handlers; preserve IO startup and expose safe preparation/factory failure evidence.
Use whole-screen dialer scrolling and adaptive navigation for compact/large-text layouts. Validate the real JNI
container and the final minified APK independently, since instrumentation can change R8 optimization. Executed
results are in `TEST_REPORT.md`; repeat physical Android 11/other-version startup and provider/audio/keyboard/TalkBack
checks before claiming those field gates. Only local development signing is used for this follow-up.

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

## Dedicated call window and full controls — Tauri phase (2026-11-17)

- Complete: hidden singleton call webview, pop-on-new-call transition, safe close/hide and bounded reopen commands;
  preserve main navigation and keep one native worker authoritative across both windows.
- Complete: answer/decline/hangup, mute, hold/resume/switch, call-ID keypad, audio selection and metadata/copy.
- Complete: blind transfer to contact/typed destination; supervised consultation with hold, answer-gated completion,
  cancellation/return, native recovery and genuine same-account REFER/Replaces through the additive core API.
- Executed: 40 frontend tests, 45 browser tests (six call-specific), 41 native Tauri tests, 276 shared tests and local SIPp
  attended success/failure plus existing blind-transfer/NOTIFY regressions. Typecheck/build and strict native
  Clippy pass. Exact commands and transfer counts are in `TEST_REPORT.md`.
- Complete for local build scope: final normal arm64 macOS development app rebuilt with the isolated Tauri dev
  identity and verified ad hoc signature; temporary QA bundle/configuration removed. Native UI discovery stalled
  before an observed call, so this package does not close the OS popup or provider-media gates.
- Open: observe real OS popup/focus/close/reopen, exercise provider-supported replacement and media through the
  packaged UI, and verify physical audio and Windows/Linux runtime. No push, deployment, publication or distribution
  signing was part of this Tauri phase. Native interfaces remained unchanged until the desktop extension below.


## Native macOS and GPUI desktop extension (2026-11-17)

- Implemented: native macOS singleton AppKit call window and GPUI call window, new-live-call policy, safe close,
  Calls reopening and main-workspace preservation.
- Implemented: in-window keypad, answer/decline/hangup, mute, hold/resume/switch and audio selection, with native
  state/capability rules and explicit call-ID tone validation.
- Implemented: contact/typed blind and supervised transfer, original-call hold, answer-gated attended completion,
  cancellation/return and failure/unknown-outcome recovery through shared SIP-core APIs.
- Built: native macOS release `.app`, optimized GPUI executable and Tauri release `.app`; arm64 artifacts and local
  ad hoc signatures verified. Exact paths are in `TEST_REPORT.md`.
- Validation: see the executed Swift, GPUI, Tauri and packaging receipts in `TEST_REPORT.md`. Build and test success
  remain distinct from a real-provider transfer/media workflow and Windows/Linux desktop execution.
- Remaining field gates: incoming-call popup/focus in the full packaged applications, provider-supported
  replacement/media, physical audio and complete assistive-technology coverage. No push, deployment, publication
  or distribution signing is included.

## Windows x64 release follow-up (2026-11-17)

- Complete: rebuild/audit the static Windows native core from current source, including the attended-transfer ABI.
- Complete: Tauri Windows all-target check and strict Clippy, production frontend check/build, portable release
  link and system-only DLL-import verification.
- Complete: unsigned Tauri NSIS installer, extracted application payload matching the audited portable executable;
  staged artifacts, SHA256 checksums and verification JSON are in `build/releases/windows-x64`.
- Complete: GPUI Windows optimized executable using sixteen genuine FXC-compiled HLSL shaders and the current
  static native core; final x64 GUI/import/hash audit verifies all bytecode blobs embedded. The cross-build uses
  a private source snapshot/build-script override and preserves the repository lockfile and installed crate cache.
- Open: execute the Windows applications and verify popup/focus/close, transfer/provider/media, hardware and
  accessibility behavior. The native SwiftUI app has no Windows target. No distribution signing or publication
  is authorized by this local build request.

## MyGo continuation checkpoint (2026-11-26)

Completed the requested sequence: shared Dial/Contacts placement guard; transfer Dialog semantics and focus restoration; native widget autopilot. Each lot received independent review. Native input uses a locally authored compatibility module pinned to MyGo v0.10.0, with bounded app-local events and hidden-frame preparation. `Core.Start` requires this driver; the legacy core-only regression helper is not a user-facing fallback.

The full account/call/cleanup scenario passes on the production five-screen mount through actual native windowHost dispatch with a memory OS surface and fake SIP engine. Existing accounts are preserved. Read-only startup/cleanup queue fences and a captured strict profile constraint prevent late work from targeting another account. The successful path deletes its account through widgets; emergency cleanup touches only tracked IDs.

`make check` and targeted race checks passed; root/nested-module validation and four cross-compilation targets are included. There are no inventory rows left `todo`. Remaining work is evidence for ported rows, owner decisions and field validation: real-window focus/accessibility, physical audio, live provider workflows and Windows/Linux execution. Distribution identity, Linux credential-store dependency, ringtone licence, inherited defects and core build paths remain owner gates. See ADR 0017 and `TEST_REPORT.md`.

## Remaining-row evidence checkpoint (2026-11-26)

Completed the headless audit of all 196 prior ported rows. 106 now have whole-row executed evidence; 90 remain ported (42 ordinary partial/unverified obligations, 48 unaccepted divergences). The merge and flagged-row checks reconcile all 1,314 rows. Review of command adapters preserves the distinction between a tested native-call boundary and unexecuted SIP/media effects. Further parity work is listed row by row in `../apps/desktop-mygo/docs/parity-remaining.md`; runtime and owner gates remain unchanged.

## Direct-account recovery follow-up (2026-11-26)

Implemented the additional reported peer-disable recovery in local server, Go/MyGo and Android source. Negotiated per-account epochs avoid global-revision registration loops and cover an unchanged master. Review hardened stale ownership, native-incarnation and routing-generation fences. Existing serial queues deliver only `SetRegistered(true)` on the current enabled direct account. Final local checks are recorded in `TEST_REPORT.md`; no deployment/release or live-provider validation is included. A backend and updated client rollout is required to exercise the new protocol in installed applications.
