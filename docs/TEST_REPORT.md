# Tauri validation report

## MyGo/main integration checkpoint (2026-11-27)

Production Mac and standalone Windows workflows coexist. Merged release wiring pins `org.dringg.phone.mygo`, ignores `DRINGG_APP_ID`, uses canonical `MyGoProduction*` helpers and retains `MyGoRelease*` aliases. Main's Windows core refresh, offline Cargo and atomic archive/timestamp staging behavior are preserved.

Merged-tree validation passed with readonly module flags: `make build vet modcheck check-no-web test-short`, covering root/bridge build+vet, module verification/tidy-diff, four-target dependency/no-web guards, native bridge default/no-inspector tests and all root-module headless **short** suites. [Go check log](../build/merge-backups/20261127T104827Z/main-go-checks.log). Full-app cross-build, all-package vet and nested bridge build also passed for Windows amd64 and arm64; these are compile-only checks. The additional Windows amd64 static dgcore compile check passed too.

Default/release targeted checks across six packages plus root identity/profile tests passed; Node staging tests passed 7/7 after resolving `scripts/run.mjs`, and all seven PowerShell files parsed, including main's Windows core-build script. Parity/gap reconciliation passed for 1,314 rows, 207 mentioned IDs and 171 flagged IDs; 24 proposals and all row states/counts remain unchanged.

The dated Mac 14-fixture and Windows eight-test artifact evidence below retains its original pre-merge source pins; the binaries were not rebuilt from this merged tree. No new application GUI, native Windows execution, provider or hardware result is claimed. Artifact hashes and pending field gates are unchanged.

Whitespace checks passed for manually resolved files and the staged code/docs scope. Intentional trailing empty-column TSV delimiters, the CRLF fixture and generated-table blank EOF were preserved as semantic data; this is not a claim that an unrestricted cached whitespace check is clean.

## Production Go/MyGo macOS builds (2026-11-27)

Current production ZIPs, both macOS 14+: [ARM64](../build/desktop-mygo/dist/production-0.1.0-20261127/dringgphone-mygo-0.1.0-macos-arm64-release.zip), **13,221,030 bytes**, SHA256 `bf7f275d626376c94a1dd31abf8d2eb2c7ef8be6a2904df98085c740c54d9a11`; [Intel x86_64](../build/desktop-mygo/dist/production-0.1.0-20261127/dringgphone-mygo-0.1.0-macos-x86_64-release.zip), **13,941,976 bytes**, SHA256 `aa0967c34ff06b136ec67cc2d079a2fa4d0690d5e30b647ee634683580dbe72c`. Developer ID signature, accepted notarization/stapled ticket, strict codesign and Gatekeeper assessment pass for the canonical and extracted apps; extracted bytes/modes match. [Production release report](../build/desktop-mygo/dist/production-0.1.0-20261127/RELEASE-REPORT.json).

Seven mandatory headless tests per CPU passed with the exact production cores: **14 total, no skips**. These harness executables were built **without the release tag**, using null audio, TLS disabled, temporary persistence/in-memory credentials and refused loopback only; Intel ran under Rosetta on Apple Silicon. They do not execute the production app, normal production trust, real stores, GUI or physical Intel hardware. [ARM64 core fixture receipt](../build/desktop-mygo/dist/production-0.1.0-20261127/headless-validation-arm64/PACKAGED-CORE-VALIDATION.json), [Intel core fixture receipt](../build/desktop-mygo/dist/production-0.1.0-20261127/headless-validation-amd64/PACKAGED-CORE-VALIDATION.json).

Executed package times were ARM64 dgcore/engine/app 4.820/3.593/2.510 s and Intel Rosetta 5.052/3.942/3.027 s. [ARM64 final validation](../build/desktop-mygo/dist/production-0.1.0-20261127/RELEASE-VALIDATION-arm64.json), [Intel final validation](../build/desktop-mygo/dist/production-0.1.0-20261127/RELEASE-VALIDATION-amd64.json), [ARM64 independent static check](../build/desktop-mygo/dist/production-0.1.0-20261127/INDEPENDENT-STATIC-VERIFY-arm64.json), [Intel independent static check](../build/desktop-mygo/dist/production-0.1.0-20261127/INDEPENDENT-STATIC-VERIFY-amd64.json). Native fixture evidence is separate from the release-tag fake/pure identity suite and actual production SDK-section proof. No linker flags were recovered from BuildInfo, and no successful provider or OS-window execution is inferred.

Go/MyGo **production 0.1.0** now uses `org.dringg.phone.mygo`, `Dringg Phone.app` and the production `release` tag. It is separate from Dev `org.dringg.phone.mygo.dev`, native `org.dringg.phone` and Rust `org.dringg.phone.desktop`. Release builds ignore `DRINGG_APP_ID`; data/cache/log folders use `DringgPhoneDesktop.org.dringg.phone.mygo` and credentials use `org.dringg.phone.mygo.sip`. There is no automatic import or read of Dev/legacy data.

The tracked `mygo.release.json` and production locales feed a frozen private staging project through `make package-macos-release` / `make finalize-macos-release`; the Dev configuration is preserved. Builds use `release,mygo_nodownload,mygo_noinspector`, CGO off, normal TLS and production SDK metadata. Independent relinking matches all 13 file-backed sections for each CPU; BuildInfo confirms tags/CGO, without claiming extracted linker flags. Identity/storage/default and release fake suites, targeted race, release vet and no-web checks passed. See [identity validation](../apps/desktop-mygo/.local/mygo-production-identity-validation.json).

No graphical app, real credential store, production data, physical Intel Mac or provider recovery was exercised. The current Android production 0.1.7 and deployed backend/HTTPS scope below are unchanged; public gateway SIP 5061 verification remains incomplete. No parity state/count is promoted; earlier signed Mac Dev archives remain historical.

## Production Android field build (2026-11-27)

The current Android field artifact is production 0.1.7/code 8, `org.dringg.phone`. Its certificate SHA256 `c7ccb01fdd71959a3a1d5c88ad3554b0d0af4613315dba4166508a9150d90e2a` matches the preserved production baseline; the earlier `.dev` APK has a separate identity/certificate.

Production [universal release APK](../build/releases/android-direct-recovery-0.1.7-20261127/DringgPhone-0.1.7-direct-recovery-universal-release.apk): **26,767,758 bytes**, SHA256 `a905feddbe4b08f3ee602a5b7e554fb29c2fd01ab5892050166f10d7743b3802`; Android 8/API 26+, target 37, ARM64 + x86_64. R8/resource shrinking, non-debug/non-demo configuration, native SIP, FCM, real audio, production signature continuity and 16-KiB native/ZIP checks pass. The independent R8 audit verifies the recovery/header/strict epoch parsing and guarded native registration chain in the actual APK. [Build receipt](../build/releases/android-direct-recovery-0.1.7-20261127/BUILD-RECEIPT.json), [independent audit](../build/releases/android-direct-recovery-0.1.7-20261127/INDEPENDENT-APK-VALIDATION.json).

JVM evidence is **447 passing results: 224 tests rerun (27 binding + 197 app), 223 core results reused unchanged**; binding/app used the available DebugUnitTest tasks; no release-JVM-variant execution is claimed. Release lint has zero errors and two known ChromeOsAbiSupport warnings. No APK installation, device launch, real provider recovery/call, push delivery or physical audio was executed. The [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) and [aggregate receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) now select the production APK. Signed Mac artifacts, deployed backend/HTTPS status, incomplete public gateway SIP 5061 verification and parity totals below are unchanged; earlier Android Dev checkpoints are historical.

## Fully static MyGo Windows release (2026-11-27)

The user explicitly required one fully static production release EXE with no runtime extraction. The delivered artifact is
`releases/DringgPhone-MyGo-0.1.0-windows-x64.exe`, 29,423,104 bytes (28.1 MiB), SHA256
`188ca14bb178a88ee1ba19a4afe0453a9ff14613b15ba4932bf76ee81c8e74a6`.
This supersedes the earlier DLL-bearing Dev ZIP for delivery.

Executed on Windows x64 with MSVC 14.44.35207, Go 1.27.4 and checksum-verified portable LLVM 21.1.8:

- `pnpm release:desktop:mygo`: passed, including the nested native automation module and mandatory headless static-core
  gate before EXE promotion. Separate `/MT` OpenSSL, Opus, SQLite, PJSIP and native core archives leave `/MD` inputs intact.
  The first Opus static attempt correctly failed its CRT check; explicitly enabling upstream `OPUS_STATIC_RUNTIME`
  resolved its override of `CMAKE_MSVC_RUNTIME_LIBRARY`. Explicit GUI subsystem/C startup linker options resolved
  Clang's MSVC target ignoring Go's `-mwindows` switch.
- PE inspection: x64 GUI EXE, 38/38 bound native exports, production VERSIONINFO `Dringg Phone`/0.1.0 and tags
  `release,mygo_static,mygo_noinspector,mygo_nodownload`. Imports are only `advapi32`, `crypt32`, `kernel32`,
  `ole32`, `user32`, `winmm` and `ws2_32`; no application, MSVC or UCRT DLL imports. Native functions resolve from
  the process image, with no native library extraction/loading. Icon, fonts and ringtone are already embedded.
- Eight linked-core tests passed with zero skips: the three `TestStatic*` tests, `TestLoadAndVersion`,
  `TestEngineEventsLogsAudioErrorsDestroy`, `TestDestroyFromHandlerIsRefused`,
  `TestCoreSavedAccountsRoundTripAndEmptyHistory`, and `TestCoreWithoutDatabaseRefusesPersistenceCalls`.
  An explicit verbose run completed in 9.351 seconds; the final release's mandatory gate passed in 9.372 seconds.
  These exercised all bindings, ABI, C++ initialization, engine creation/destruction, native callbacks/error text,
  temporary SQLite persistence and rejected foreign-image/environment overrides. Null audio and TLS disabled;
  the only socket destination was refused loopback `127.0.0.1:1`. No GUI, microphone, provider or real credentials.
- Focused identity/profile/storage/branding/credential/tray guards: 11/11 passed with no skips under default tags,
  and 11/11 under `release,mygo_noinspector`. Full pure Windows registry-model suite: 10/10 passed, zero skipped.
  Public labels remain plain while distinct registry owner names preserve the existing applications' registrations.
- `node --test scripts/stage-releases.test.mjs`: 7/7 passed, including refusing missing/mismatched production receipts,
  modified hashes, extraction/shared-DLL/development profiles and fallback to Dev ZIPs.
- `pnpm release:collect --kind desktop-mygo-release --platform windows/amd64`: passed; the final EXE hash matches its
  verification receipt. At that recorded Windows build, production Go sources matched its staged release project;
  this does not assert equality with the later merged tree. Tracked development `mygo.json` remained unchanged.
  Go formatting, Node syntax, PowerShell parsing and normal `git diff --check` passed.

Evidence: `build/mygo-static-release.log`, `build/mygo-static-headless.log`,
`build/desktop-mygo/RELEASE-BUILD-RECEIPT.json` and the adjacent distribution verification JSON.

A broader `internal/platform/desktopfile` run also failed five unrelated Windows-incompatible Unix/XDG/filesystem
assertions: `TestAtomicWriteReplacesAndLeavesNoTempFile`, `TestXDGFolderRules`,
`TestRegisterWritesNothingWhenMimeappsIsUnreadable`, `TestMimeappsKeepsModeAndLineEnds`, and
`TestMimeappsSymlinks`. Relevant pure branding/entry/ownership tests passed; the full application suite is not claimed green.

The EXE is not Authenticode signed. No application GUI was launched and no production store or credential backend
was opened. Headless native-core execution is separate from GUI/provider/media/platform parity or release readiness;
existing acceptance gates remain open. No publishing, deployment or other-OS release build was performed.

## MyGo pnpm build and Windows package (2026-11-27)

Host: Windows x64, Visual Studio 2022/MSVC 14.44.35207, pinned Go 1.27.4/MyGo 0.10.0.
Executed build tooling only; no app binary, live SIP/provider flow, GUI or production data/credentials were opened.

- `pnpm build:desktop:mygo`: passed with the default offline module policy after populating the pinned app/bridge
  module cache through `scripts/env.ps1` with an explicit online bootstrap. The command built the nested automation
  bridge, the native GUI-subsystem x64 app and the separate CMake `dringg_desktop_shared` target.
- PE checks passed: x64 GUI executable (20,442,112 bytes), x64 `dringg.dll` (8,671,232 bytes), all 38 C ABI
  symbols bound by `internal/dgcore`, and the recursive import dependency closure. The package includes
  `MSVCP140.dll`, `VCRUNTIME140.dll`, `VCRUNTIME140_1.dll`, icon and sound resources.
- `pnpm release:collect --kind desktop-mygo --platform windows/amd64`: passed. Root ZIP:
  `releases/DringgPhone-MyGo-0.1.0-windows-x64.zip`, 14,458,318 bytes, SHA256
  `6c380a11d14598cf927eb2a85d4deb2a6d90af834cda7201f069ffac56456ca5`. All 10 ZIP file streams matched
  SHA256 of their validated layout sources; the release manifest matched the archive hash.
- `node --test scripts/stage-releases.test.mjs`: 5/5 passed, covering complete-package selection, exact version/architecture,
  isolated output selection, excluding historical builds, and invalid platform/path input.
- An invalid caller-supplied core DLL was rejected before replacing outputs; the staged ZIP hash remained unchanged.
  A Windows PowerShell 5.1 regression check preserved all three inherited empty environment entries across MSVC import.
- Node syntax, all changed PowerShell parsing, Bash syntax for `release-macos.sh`, CLI help/unsupported-target rejection,
  and `git diff --check` passed. Build log: `build/desktop-mygo-build.log`; negative-case log: `build/mygo-invalid-core.log`.

The Windows package is unsigned and requires keeping its files together. This proves native build/package structure,
not DLL loading, GUI behavior, calls, audio, credentials or platform parity. The new macOS signing/notarization wrapper
and existing Linux/other cross targets were not executed on this host. Existing release gates and parity totals remain unchanged.

## Signed MyGo macOS field builds (2026-11-27)

Historical signed **Dev** packages: the [production Go/MyGo profile](#production-gomygo-macos-builds-2026-11-27) above now defines the current MyGo release identity; these Dev artifacts remain preserved separately.

The following signed/notarized packages are the current macOS field artifacts. They retain the direct-registration recovery and startup/Dock/incoming fixes. Earlier ad hoc artifacts below remain preserved historical evidence.

Current archives: [Intel x86_64](../build/desktop-mygo/dist/direct-recovery-window-intel-developerid-20261126T2322Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2322Z-macos-intel-notarized.zip), **13,942,112 bytes**, SHA256 `729d06b56fe32b16fcb192b58d4a9753de66c36c79ff13791691bcfd4e6aa169`; [Apple Silicon arm64](../build/desktop-mygo/dist/direct-recovery-window-arm64-developerid-20261126T2322Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2322Z-macos-arm64-notarized.zip), **13,221,155 bytes**, SHA256 `0d7a2c39ccab4c9ff1ac66d0e0656dcdca3b2d43b3379a331b02497a777748f0`. Both require macOS 14+ and keep `org.dringg.phone.mygo.dev`.

Both packages have Developer ID signatures (team `5547MCNU8G`), hardened runtime, secure timestamps, main-app audio-input entitlement only, accepted notarization and stapled tickets. Strict signature, ticket and Gatekeeper assessment pass on the build Mac, including the extracted archives. Seven tests using the exact signed Intel core passed under Rosetta with no skips; ARM64 reuses prior lifecycle evidence with unchanged Mach-O sections/payload after signing. No app GUI, physical Intel Mac, microphone or provider recovery was executed. [Intel receipt](../build/desktop-mygo/dist/direct-recovery-window-intel-developerid-20261126T2322Z/BUILD-REPORT.json), [ARM64 receipt](../build/desktop-mygo/dist/direct-recovery-window-arm64-developerid-20261126T2322Z/BUILD-REPORT.json) and [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) record exact scope. Android and deployed backend/HTTPS status below are unchanged; public gateway SIP 5061 verification remains incomplete. Parity totals and the 24 remaining proposals are unchanged.

Intel was cross-built on Apple Silicon; its app/core are x86_64 with macOS 14+ bundle/core requirements, 38 bound core exports and checked system-only dependencies. Seven headless tests load the **exact signed packaged core** `b6e964ea9569ef8024fe33148701b424a5a47332e27b2b206cb1fff59415c443` under Rosetta: dgcore 5.124 s, engine 3.944 s, app 2.998 s, no skips. Fixtures use null audio, TLS disabled, temporary persistence/in-memory credentials and refused loopback only. [Intel signed-core validation](../build/desktop-mygo/dist/direct-recovery-window-intel-developerid-20261126T2322Z/headless-validation/PACKAGED-CORE-VALIDATION.json) records commands and test names. This is not physical Intel or hardened GUI execution.

The ARM64 signed core is `a6ea8166423b7982fd463452083653d20c77fbda1aacd58619ea66ebeb38f069`. File-backed Mach-O sections, stable load commands, unsigned payload and resources match the previously tested ARM64 build; its earlier seven core lifecycle tests are reused evidence, not a post-signing rerun. [ARM64 signing comparison](../build/desktop-mygo/dist/direct-recovery-window-arm64-developerid-20261126T2322Z/SIGNING-RECEIPT.json) retains that distinction. Both final ZIPs preserve extracted bytes and modes and pass strict codesign, stapler validation and Gatekeeper assessment; [Intel archive validation](../build/desktop-mygo/dist/direct-recovery-window-intel-developerid-20261126T2322Z/ARCHIVE-VALIDATION.json), [ARM64 archive validation](../build/desktop-mygo/dist/direct-recovery-window-arm64-developerid-20261126T2322Z/ARCHIVE-VALIDATION.json). Notarization accepted Intel `a6ac56ad-2c0f-44eb-a576-9ad40867f1f9` and ARM64 `923e3578-a247-41d7-b136-e045dfedbc9b`, both without reported issues.

## Startup, reopen and incoming field build (2026-11-27)

Historical ad hoc package checkpoint: its Mac ZIP is superseded by the [signed Intel/ARM64 packages](#signed-mygo-macos-field-builds-2026-11-27). Its source tests and backend/Android scope remain applicable as recorded.

The Mac Dev package below supersedes the earlier ZIP while retaining the direct-recovery implementation. It adds explicit first-window Show, restore-before-show, the previously missing Dock/Finder `OnActivate` handler, and once-per-new-ringing-call presentation. The cold-launch OS symptom was not independently reproduced: SDK auto-show already existed. Actual OS focus and live-provider behavior remain unverified.

Current [Mac arm64 Dev ZIP](../build/desktop-mygo/dist/direct-recovery-window-20261126T2306Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2306Z-macos-arm64.zip): **13,208,913 bytes**, SHA256 `3f49e0bf253848b0c9b4b234ff06baf5d95caa37734d87706d614001488643fa`; [build receipt](../build/desktop-mygo/dist/direct-recovery-window-20261126T2306Z/BUILD-REPORT.json). Android's universal Dev APK is unchanged: SHA256 `ed88836c977e551e936eeabc204ac1e23fb4b98ca1150eb5754012c1c98ad7f5`; [Android receipt](../build/field-tests/2026-11-26-direct-recovery/Android/20261126T221809Z/BUILD-RECEIPT.json). The [aggregate receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) and [updated field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) identify the current packages and safe Dev installation.

The affected short run passed root 61.401 s, app 20.003 s, attention 0.506 s, shell 17.192 s, Calls 19.314 s and uitest 48.698 s before the final narrow activation binder. Final activation/gate tests repeated three times passed root 0.427 s/app 0.861 s; targeted race passed 1.337 s/2.032 s; vet and four-platform no-web checks passed. Independent final Dock-binder repetition passed 0.155 s. Six new test functions cover first Show/restore, never-opened/closed/hidden/minimized incoming presentation, reentrant focus, no repeat-publication activation, second incoming call, stale/quit deferral and explicit reopen versus start-in-tray. Exact commands/results: [source/test receipt](../apps/desktop-mygo/.local/startup-incoming-results.json).

Static package/signature/extracted-tree checks pass. All 806 build-scope source/resource hashes match before/after compilation. Two documented warnings remain: core compilation paths and documentation-only build-stamp drift. The SIP core hash `25d9c562198a8381862a912e6ad293d945bd8966cffb9ec06f11d45892cc1c65` is unchanged from the [seven executed packaged-core lifecycle tests](../build/desktop-mygo/dist/direct-recovery-20261126T2220Z/PACKAGED-CORE-VALIDATION.json); those tests are reused evidence, not newly executed. Local ad hoc signing is not notarized distribution. No app GUI, actual Dock/Finder event, physical incoming call/audio or provider recovery was executed.

Current parity is **1,101 tested, 90 ported, 75 gaps, 48 n/a, 0 todo**, including 48 unaccepted divergences and **24 proposals**. UI-061 remains a plain gap pending actual native foreground execution; A13 accepts only the user-requested policy. Older 25-proposal checkpoints below retain their dated scope.

Backend deployment **succeeded**: schema 9 is active with service/timer running, image `sha256:28db36d9b43784647676813ee8cd197a34701f5cd484c9e5b4a49bdb67c0deb2`; see the [deployment receipt](../build/releases/direct-recovery-gateway-20261127.json) and [actual cutover record](../build/field-tests/2026-11-26-direct-recovery/Backend/remote-20261127/cutover.json). Public HTTPS coordination is healthy (health 200, protected accounts 401), and hostname-verified Tailscale TLS 1.2 passed. Public gateway SIP port 5061 refused connections from Mac/server; a possible shared-LAN hairpin remains unproven, so full public SIP verification is incomplete. The fixture smoke was explicitly skipped without writes. The direct WeAccess field test uses the provider's own SIP route plus HTTPS coordination and may proceed; actual provider recovery, GUI/device behavior and audio remain unverified.

Remote candidate tests discovered 233 cases: **232 passed, one Docker-CLI-only probe skipped**, in 43.534 s; local tests previously passed all 233 without skips. Stage checked runtime hashes, schema8→9 migration copies, row/integrity/foreign-key preservation, schema9→8 downgrade and legacy-image reopen before successful cutover. [Candidate summary](../build/field-tests/2026-11-26-direct-recovery/Backend/remote-20261127/candidate-tests-summary.json), [stage](../build/field-tests/2026-11-26-direct-recovery/Backend/remote-20261127/stage.json), [incomplete public verifier](../build/field-tests/2026-11-26-direct-recovery/Backend/remote-20261127/verify.json), [skipped fixture smoke](../build/field-tests/2026-11-26-direct-recovery/Backend/remote-20261127/smoke.json) and [Mac GET/TLS checks](../build/field-tests/2026-11-26-direct-recovery/Backend/remote-20261127/mac-public-verification.json) retain exact scope. `verify.ok=false` is not a full verification pass; `smoke.ok=true` records an intentional skip, not a successful live scenario.

## Local direct-recovery build checkpoint (2026-11-26)

The Android Dev APK in this historical checkpoint is superseded for delivery by the [production Android build](#production-android-field-build-2026-11-27); its earlier test scope remains recorded below.

Historical checkpoint: its Mac ZIP is superseded by the [2026-11-27 field build](#startup-reopen-and-incoming-field-build-2026-11-27); Android is unchanged. Backend status below describes that earlier checkpoint.

These local Dev artifacts are ready for the authorized field test; historical production release tables below are preserved. Both artifact hashes were independently rechecked from the staged files.

| Artifact | Bytes | SHA256 |
| --- | ---: | --- |
| [Go/MyGo macOS arm64 Dev ZIP](../build/desktop-mygo/dist/direct-recovery-20261126T2220Z/dringgphone-mygo-dev-0.1.0-direct-recovery-20261126T2220Z-macos-arm64.zip) | 13,206,633 | `1b207089f107a2d77cfe03560aba0ba2445511d3b89aa8a6f8aea9e6bada9e13` |
| [Android ARM64/x86_64 Dev APK](../build/field-tests/2026-11-26-direct-recovery/Android/20261126T221809Z/DringgPhone-0.1.6-dev-direct-recovery-universal.apk) | 39,548,029 | `ed88836c977e551e936eeabc204ac1e23fb4b98ca1150eb5754012c1c98ad7f5` |

Mac `org.dringg.phone.mygo.dev` requires Apple Silicon/macOS 14+. The ad hoc signature, extracted ZIP/bundle identity, arm64 executable/core, all 38 exports and loader dependencies pass; one documented compile-time path warning remains. Seven top-level headless tests load the exact packaged core, including events/logs, destroy/drain, account/reducer/remove/shutdown and application lifecycle. They use temporary storage, null audio, TLS disabled and a refused loopback destination, with no skips. The app itself was not launched. See [Mac build receipt](../build/desktop-mygo/dist/direct-recovery-20261126T2220Z/BUILD-REPORT.json) and [packaged-core receipt/log](../build/desktop-mygo/dist/direct-recovery-20261126T2220Z/PACKAGED-CORE-VALIDATION.json).

Android `org.dringg.phone.dev` is 0.1.6-dev/code 7, Android 8/API 26+, with both freshly rebuilt native SIP/JNI ABIs. The actual APK's DEX contains recovery/header code and confirms native/FCM true, demo/null-audio false and HTTPS backend configuration. Signature v2, ZIP/ELF 16-KiB alignment, native exports/dependencies and absence of the test-only JSON runtime pass. Build/lint succeeded: zero errors and the existing ChromeOsAbiSupport warning once per module despite both ABIs being packaged. The local debug certificate matches the preserved previous Dev APK. See [Android build receipt and exact commands](../build/field-tests/2026-11-26-direct-recovery/Android/20261126T221809Z/BUILD-RECEIPT.json).

Backend status at this checkpoint: **not deployed**. The v2 bundle was uploaded through Termius to the verified root session on `srv-dev100.100.200.2`; preflight stopped on 15 inherited AppleDouble metadata entries missing from the manifest. Actual runtime files match, and read-only schema8 integrity/foreign-key checks pass; a strict manifest correction is being prepared. No service cutover or successful direct-provider recovery is claimed. Earlier dated deployment and release records below remain historical.

No app installation/GUI startup, real WeAccess recovery, push delivery or physical-audio result is claimed. Local development signing does not establish distribution/Gatekeeper acceptance. Follow the [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) after deployment is explicitly confirmed; the [aggregate field receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) records exact package paths and preservation limits.

## Native macOS distribution signing (2026-11-25)

Audit of "the native app does not run on macOS 26 Intel". The user reported the Apple verification dialog on that Mac, which is Gatekeeper refusing a quarantined, ad hoc signed app. `bundle.sh` gained Developer ID signing, hardened runtime and notarization (see `apps/macos/README.md`).

| Check (executed on an Apple silicon host, macOS 27.2.1) | Result |
| --- | --- |
| `spctl -a -vv -t exec releases/DringgPhone.app` | `rejected` (ad hoc signature). |
| `releases/DringgPhone-native-macos-universal.zip` and `releases/DringgPhone.zip` | Same executable (identical SHA-256), fat x86_64 + arm64, `minos 14.0`; `codesign --verify --strict --architecture x86_64` valid. |
| x86_64 imports (`dyld_info -imports`) | Only two weak imports newer than macOS 14 (`Date.>=`, `__availability_version_check`); all three `Date.>=` call sites sit behind an OS-version check in the disassembly. Not compared against a macOS 26 SDK (none installed). |
| Keychain identities | One `Apple Development` identity; no `Developer ID Application` certificate; no notarytool profile. |
| Dev bundle `org.dringg.phone.dev`, `DRINGG_HARDENED_RUNTIME=1`, Apple Development identity, built into a scratch folder | Exit 0. `flags=0x10000(runtime)`, entitlement `com.apple.security.device.audio-input` embedded, strict deep verification passes, fat x86_64 + arm64. |
| That bundle launched with `arch -arm64` and `arch -x86_64` (Rosetta) | Both processes still running after 8 s, then stopped. No UI inspected, no microphone prompt or call exercised. |
| `DRINGG_NOTARY_PROFILE` set without a Developer ID identity | Exit 1 with the explanatory message, before any compilation. |
| Default run (no signing variables) | Unchanged: Apple Development identity, no hardened runtime. |
| Signing control flow with stand-in `security`, `codesign`, `notarytool`, `stapler` and `spctl` on `PATH` (no real signing or upload) | 7 cases, all as intended. Developer ID is never auto-picked (falls back to the development identity, else ad hoc). A Developer ID given by lowercase SHA-1 or by name gets `--options runtime --entitlements … --timestamp`. An `Accepted` verdict runs staple, validate and `spctl`; an `Invalid` verdict exits 1 and prints the `notarytool log` command. Developer ID without a profile warns that the app is not notarized. |

| Production bundle, `DRINGG_SIGN_IDENTITY="Developer ID Application: … (5547MCNU8G)" DRINGG_NOTARY_PROFILE=dringg-notary pnpm build:macos` (run by the user; the build log was not captured here) | Inspected afterwards: `build/macos-app/DringgPhone.app` and `releases/DringgPhone.app` have `flags=0x10000(runtime)`, a secure timestamp (25 Nov 2026 16:06:17), the microphone entitlement and `Notarization Ticket=stapled`; strict deep verification passes; `stapler validate` succeeds; `spctl -a -vv -t exec` reports `accepted`, `source=Notarized Developer ID`. Fat x86_64 + arm64. |
| `releases/DringgPhone-native-macos-universal.zip` regenerated with `ditto` from that bundle and staged through `stageFiles` | 11,663,362 bytes, SHA-256 `82efd8261b20279628e630ba210fbdd2b7888aececcaa47bd1280431824dfd25` (matches `SHA256SUMS.txt`). The unzipped tree is identical to the bundle (`diff -r`), its ticket validates and `spctl` accepts it. The previous zip (SHA-256 `6710…2de4`, ad hoc) was replaced. |

Not verified: the notarized app was not launched here and has not been opened on another Mac, so the Gatekeeper result on a quarantined copy is inferred from `spctl` on the build Mac. Microphone capture under the hardened runtime was not exercised. `releases/DringgPhone.zip` (unlisted, ad hoc, 2026-11-19) was not regenerated. Nothing was run on a physical Intel Mac or on macOS 26; the Tauri and GPUI macOS artifacts remain arm64-only and cannot run on Intel.

## Native macOS universal build (2026-11-19)

The native Swift macOS app now builds as a universal binary (arm64 + x86_64) for Intel Macs as well as Apple silicon, minimum macOS 14.0 on both slices. `scripts/build-core-apple.sh` adds a `macos-x86_64` slice: OpenSSL 3.6.5, Opus 1.6.1 and PJSIP 2.17 built from the pinned sources, plus the core. It merges the two macOS archives with `lipo` into the xcframework identifier `macos-arm64_x86_64`. `apps/macos/Scripts/bundle.sh` builds each architecture (default `DRINGG_MACOS_ARCHS="arm64 x86_64"`) and merges the executables.

| Check (executed on an Apple M5 Pro host) | Result |
| --- | --- |
| Core xcframework | `macos-arm64_x86_64` (fat: x86_64 arm64), `ios-arm64` and `ios-arm64-simulator` written. Each dependency archive is checked with `lipo -verify_arch`. |
| Dev bundle `org.dringg.phone.dev`, ad hoc signature | Executable is fat x86_64 + arm64, `minos 14.0` on both slices. Strict deep signature verifies. 0 "built for newer macOS" linker warnings. No non-system dylibs. |
| x86_64 app slice under Rosetta | Launched with `arch -x86_64`. The process was `X86-64 (translated)` and still running after 8 s, then stopped. No UI was inspected. |
| DringgKit x86_64 under Rosetta (`arch -x86_64 xcrun xctest`) | 54 XCTest executed, 0 failures, 4 live tests skipped (no `DRINGG_IT_SERVER`). |
| DringgKit arm64 (`swift test`) | 54 XCTest executed, 0 failures, 4 live tests skipped. |
| Production bundle `org.dringg.phone` (`DRINGG_SIGN_IDENTITY=- pnpm build:macos`) | Exit 0. Executable is fat x86_64 + arm64, `minos 14.0` on both slices. Local ad hoc signature verifies strict/deep. 0 "built for newer macOS" warnings. Staged as `releases/DringgPhone.app`, byte-identical executable to `build/macos-app`. |
| `releases/DringgPhone-native-macos-universal.zip` (`ditto`) | 11,648,298 bytes, SHA-256 `6710063285bd2d617e8c8f616a3795875ca6e59edd638ef89439dc7dc4c32de4`, listed in `SHA256SUMS.txt`. The unzipped tree matches the bundle with `diff -r`, and its signature verifies. |

Not verified: no run on a physical Intel Mac. Rosetta translation of x86_64 code is not identical to native Intel hardware: CPU feature paths (SSE/AVX in Opus and OpenSSL) and CoreAudio devices can differ. No x86_64 call, audio or provider test was done. The production bundle was built and staged but not launched (its data was not touched). The older `DringgPhone-native-macos-arm64.zip` (2026-11-18) was moved to the Trash, both the `releases/` copy and its `build/releases/` source, and dropped from `manifest.json`, `SHA256SUMS.txt` and `README.md`. `releases/verification.json` still describes the 2026-11-18 rebuild. The macOS GPUI/Tauri artifacts remain arm64-only.

## Full release rebuild (2026-11-18)

Every existing application target has a fresh successful build and root collection from unchanged source, without version bumps. Frozen C++ core archives and dependency caches were reused. The table below separates newly executed build/payload checks from earlier functional tests. Gateway source `fa3fec41c261eb4fac227c9b40c1c8adeac2f2c8ef3025a877ecc3b59d8873aa` remains the deployed no-daily-quota service; no server deployment or new production gateway check was part of this rebuild.

| Platform | Fresh executed evidence and practical scope |
| --- | --- |
| Native Apple | Scoped clean native macOS and iOS device/simulator Release builds passed, with actual compilation/linking and two build jobs maximum. Native app and three ZIP payloads match; macOS local ad hoc signature verifies, iOS archives remain unsigned. Five frozen C++ archives reused. No newly rebuilt Apple app was launched for production UI/provider verification. |
| Android ARM64 | Production 0.1.6/code 7; 98 actionable/98 executed Gradle tasks with rerun/no cache/max four workers. Fresh Kotlin/Java/R8/package and release lint; existing production certificate, FCM/native true, debug/demo/null audio false, exact 38 C exports/JNI idle guard and four ELF/ZIP 16-KiB checks. Zero lint errors/one known ChromeOS warning and two existing unused-expression compiler warnings. All ZIP entry contents match the prior APK. Existing C++ core reused; JNI/CMake tasks rerun. No installation or new runtime test. |
| Windows x64 | Fresh optimized GPUI/Tauri and NSIS installer builds passed. Static native core/CRT, system-only imports, no application-directory DLLs, 16 GPUI shaders and three Tauri assets verified. Installer application payload exactly matches the portable EXE. Unsigned; Windows execution was not performed. Tauri requires WebView2. |
| macOS GPUI / Tauri | Fresh optimized application builds and local ad hoc signature checks passed. Tauri raw/bundled Mach-O UUID and 39 file-backed sections match; ZIP tree and production assets pass. New isolated GPUI first-render/clean engine shutdown exited 0 in 3.476 seconds with event thread joined, empty storage, null audio/no OS integration and no visible main window. Initial sandbox attempt was denied NSPasteboard access; normal-host smoke succeeded. No new Tauri production UI launch. |
| Linux ARM64 | Fresh locked/offline GPUI/Tauri Release commands exited 0. All 398 current source pins match the frozen snapshot; two generated non-Linux schemas excluded. AArch64 ELF, resolved dependencies, GLIBC 2.39, 38 core exports and three Tauri assets verified. Final staged GPUI passed non-root headless first-render/clean shutdown; Tauri only survived eight seconds then intentional timeout 124, with no rendered-UI/engine-ready/clean-shutdown claim. Own build container stopped and checked. Linux x86_64 was not built. |
| Tauri frontend | Fresh `pnpm --dir apps/tauri build` exited 0; all three production asset names/hashes match the embedded platform outputs. Functional frontend/browser suites were not rerun. |

Reused functional evidence, not new executions: source-pinned Rust/GPUI/Tauri unit/browser checks and the native-main recovery checkpoint; Apple shared 371 XCTest (seven live skips) plus 39 Swift Testing functions / 63 executions, macOS 33 plus eight functions / ten executions, iOS 90 passes/one package-host WAV skip; Android 185 app tests per FCM variant, core 223/binding 27/native 295 and startup/Exit/device evidence. Native cases include their documented skips. There is no new physical-device/provider ringing, media or production push result.

Receipts: [Apple](../build/releases/rebuild-apple-20261118.json), [Android](../build/releases/rebuild-android-20261118.json), [Windows](../build/releases/rebuild-windows-20261118.json), [macOS Rust](../build/releases/rebuild-macos-rust-20261118.json), [Linux](../build/releases/rebuild-linux-20261118.json) and [final aggregate](../build/releases/rebuild-final-20261118.json); [frontend build](../build/releases/rebuild-tauri-frontend-20261118.json). Prior dated receipts remain preserved.

### Current root artifacts

These 14 current artifacts come from the final [root manifest](../releases/manifest.json) and match all five platform receipts. Six historical Android APKs and the aggregate receipt are excluded from this table. `.app` hashes cover the whole bundle tree including symlinks and executable modes; file checksums are in [SHA256SUMS.txt](../releases/SHA256SUMS.txt). Collected aggregate: [verification.json](../releases/verification.json). Earlier artifact tables below are historical.

| Current root release | Bytes | SHA256 |
| --- | ---: | --- |
| `DringgPhone-0.1.6-arm64-v8a-release.apk` | 14,189,676 | `e5f48cfa66d149006f424f1db17b1bc8d82700873512391ffc71c26941a0e6a1` |
| `DringgPhone-GPUI-0.1.0-linux-arm64.tar.gz` | 21,026,719 | `493998f019b8cd60fbb3772f20a4e358e6c67834be7cce3f24012b0b07a4095e` |
| `DringgPhone-GPUI-0.1.0-macos-arm64` | 40,751,584 | `2367c5ddb6f27dbb23ce2cc1813c18b99d4250b0572964362809997cdaf1a02e` |
| `DringgPhone-GPUI-0.1.0-windows-x64.exe` | 42,558,464 | `0edb471dbcb81fe860b2fb04170bdf22f6b6b3b9ee5407951cd71ff05438b468` |
| `DringgPhone-native-ios-arm64-unsigned.zip` | 6,584,255 | `ac0a968542b8bf4c47c48a974c29bd24f5c67515f114060c088e21338e413bad` |
| `DringgPhone-native-ios-simulator-arm64.zip` | 6,832,563 | `8d7cc8c4621fc4fb367c1497a94d442c7f649382e7863e1feeef2bf45bf88d3e` |
| `DringgPhone-native-macos-arm64.zip` | 6,033,722 | `8bc6746aec1162073929b3cc48cf5971d0326ae632c20257c3a74fdd99365242` |
| `DringgPhone-Tauri-0.1.0-linux-arm64.tar.gz` | 9,730,460 | `3f33b753548884c0d5b2343c0622c18ef9cff59fa7a8d4d9879a48483154c796` |
| `DringgPhone-Tauri-0.1.0-macos-arm64` | 28,826,048 | `c5b8e78120a19183858fc7d8d861a60fb6185f5091257c1884c992cb0ac21b0d` |
| `DringgPhone-Tauri-0.1.0-windows-x64-setup.exe` | 8,247,986 | `2801228fd800482f427205a040c95bb215da1c7abcb145cba6dd419bfd96118f` |
| `DringgPhone-Tauri-0.1.0-windows-x64.exe` | 26,486,784 | `a3f18771e8511c11f69ea0f8a2329369525c78261e6c48693440643bd32d9680` |
| `DringgPhone-Tauri-macos-arm64.zip` | 11,110,965 | `dbbfa08ee084913ff241642410e8d4fd6a2a7718b3383cd1067970db31b7fa72` |
| `DringgPhone-Tauri.app` | 28,851,370 | `25816ab874eac8ab5c71902178c105e0d0157ea38314a786eb3e916d04d101a0` |
| `DringgPhone.app` | 16,439,258 | `478f74a058b40f19071369747f14b590e765321ee75bc561510b6f58222ad989` |

## Main-screen master observation (2026-11-17)

The native main-screen observation defect is fixed and verified in both mounted RootView regression and the actual rebuilt root app. Snapshot access now precedes ignored claim-generation guards in `freshAccount()`; network/generation validation and true three-second authority expiry remain unchanged. Current gateway-model SHA256: `3de0ba55cdb940d0127f68da068d2f3d0ebe2bd1175195d78ce0dd47080717a5`.

| Executed evidence | Result and scope |
| --- | --- |
| Before: actual native app | Main retained Reconnexion with one SIP-200 profile and zero calls; opening Settings → Accounts immediately showed `macbook.local (cet appareil)`. The earlier Accounts proof did not establish main-screen updates. |
| Mounted actual RootView | Old ordering reproduced three render-assertion failures. Fixed ordering passed initial unknown → this Mac → other device → expired unknown → recovered other device, without Settings navigation or native events. Ten before/after native rendered fixtures support Vision OCR text assertions on the same mounted RootView. This isolates Observation dependency registration and preserves genuine expiry. |
| Shared Apple suite | 371 XCTest completed including seven live skips; 39 Swift Testing functions / 63 executions, zero failures. |
| macOS / iOS suites | macOS 33 XCTest plus eight Swift Testing functions / ten executions; iOS 91 total, 90 passed and one existing package-host WAV skip. |
| Release products | Native macOS and both arm64 iOS Release products rebuilt and staged. macOS local ad hoc; iOS unsigned. Current hashes are below. |
| After: actual native Main | Exact rebuilt root bundle cold-launched after the old phone process exited. Initial asynchronous restoration showed zero profiles; the main window subsequently showed one existing SIP-200 profile, zero calls, `Appels sur ce Mac` and visible routing options. Settings was never opened; only the Main-window Raise action was used. |
| Scope | No real account edit/delete/availability switch or call performed; unrelated remote-control processes unchanged. No elapsed recovery time, continuous stability, physical-device handoff, provider call/media or production push result is claimed. |

Evidence: [before proof](../build/releases/master-observation-before-20261117.json), [Apple build/test receipt](../build/releases/master-observation-apple-20261117.json), [live main-screen proof](../build/releases/master-observation-live-20261117.json) and [final aggregate](../build/releases/master-observation-final-20261117.json). The schema-7 Apple receipt records 30 current source hashes, all matching the workspace. The live proof is 1,611 bytes, SHA256 `c294ca6308def68f441acef3e2c9073e6c78940488da2420d42ce0566c78fe5e`. The no-daily-quota gateway source `fa3fec41c261eb4fac227c9b40c1c8adeac2f2c8ef3025a877ecc3b59d8873aa` and non-Apple client source/artifacts are unchanged; their earlier checks are reused at the recorded scope.

### Current root artifacts

These 14 current entries come from the [root manifest](../releases/manifest.json) after the Apple rebuilds. Six historical Android APKs and the aggregate receipt are excluded. `.app` hashes cover the whole bundle tree, including symlinks and executable modes. File checksums are in [SHA256SUMS.txt](../releases/SHA256SUMS.txt); the collected aggregate is [verification.json](../releases/verification.json).

| Current root release | Bytes | SHA256 |
| --- | ---: | --- |
| `DringgPhone-0.1.6-arm64-v8a-release.apk` | 14,189,676 | `0a1b6090b27140e846ed94404c272e14a2758b95342777201c9f58423686e3f4` |
| `DringgPhone-GPUI-0.1.0-linux-arm64.tar.gz` | 21,026,294 | `6014eb879997f979ad74bc290e005ca7fef1f202e7e2378918fa451b153b60fc` |
| `DringgPhone-GPUI-0.1.0-macos-arm64` | 40,750,464 | `8d73deb70f38826d0acf48368e3c102f1bff580f487acc9afbc8794b56796806` |
| `DringgPhone-GPUI-0.1.0-windows-x64.exe` | 42,558,464 | `f1f591c73c2a02e8e39cdb7ad99b8f3884be75b5f1d1172c445b6dd8f8bc7cbb` |
| `DringgPhone-native-ios-arm64-unsigned.zip` | 6,584,255 | `0f9f27078b1c9d819cbe01c7bec893373fa8d753fedcaff66ca425c4bd9649d0` |
| `DringgPhone-native-ios-simulator-arm64.zip` | 6,832,563 | `f36b038eb3af52ed3b763bebc56d1af76b194aff0416af7e1ff116b8798fbcfa` |
| `DringgPhone-native-macos-arm64.zip` | 6,033,722 | `1674cdbcb4ecccd630f72465284e9dc6954d3d05edd72515413f04962526aa9a` |
| `DringgPhone-Tauri-0.1.0-linux-arm64.tar.gz` | 9,731,278 | `6c29695c7c991481ab8dcac1dae7fa21b3b7ced69fcb07589a2025c4fcaf6c94` |
| `DringgPhone-Tauri-0.1.0-macos-arm64` | 28,826,048 | `c5b8e78120a19183858fc7d8d861a60fb6185f5091257c1884c992cb0ac21b0d` |
| `DringgPhone-Tauri-0.1.0-windows-x64-setup.exe` | 8,266,312 | `c6f30d7d3ff23d02dd0fe052ffa3db4bbfd72e10eb094f3e4e86ac26ec431402` |
| `DringgPhone-Tauri-0.1.0-windows-x64.exe` | 26,486,784 | `467d56acf15298ce2322255b7159dd3a2d992c4fdcec2f61136ea043cd17b9d3` |
| `DringgPhone-Tauri-macos-arm64.zip` | 11,110,965 | `42537a71e1fb0eebb0264dab0ce4a1a6fdfd15477f0616076a2652fc9c929747` |
| `DringgPhone-Tauri.app` | 28,851,370 | `25816ab874eac8ab5c71902178c105e0d0157ea38314a786eb3e916d04d101a0` |
| `DringgPhone.app` | 16,439,258 | `478f74a058b40f19071369747f14b590e765321ee75bc561510b6f58222ad989` |

## Daily enrollment quota removal (2026-11-17)

Verified deployed source: `fa3fec41c261eb4fac227c9b40c1c8adeac2f2c8ef3025a877ecc3b59d8873aa` (62 files). Authoritative image: `sha256:229fe3d7fe47dd40e2bc1be86e5784cb0191b244c3e7304dfd6445e8c907cac9`, programmatically extracted from identical stage/cutover/final values in the [authoritative gateway receipt](../build/releases/quota-removal-gateway-20261117.json). Both daily enrollment quotas and the obsolete environment setting are removed. All five phases report success, with runtime `daily_creation_quotas_removed=true`, both daily flags false and actual three-second readiness.

| Executed check | Result and scope |
| --- | --- |
| Local server suite | 220 discovered, 220 passed, zero skips in 10.234 seconds; real loopback HTTP/P-256 tests, no production enrollment fixtures. See the [local test receipt](../build/releases/quota-removal-local-tests-20261117.json). |
| Isolated candidate | 220 discovered, 219 passed, one Docker-CLI-only skip. Runtime source hashes match; schema-8 migration integrity/foreign-key checks pass. |
| Live functional checks | 23/23 passed; abrupt silent-master expiry after last renewal measured 3.066 seconds. Existing authentication/proof/request/pending limits and resource caps retained. |
| Live load | Six added held streams plus two reserved live-client slots, five rounds; not eight fixture streams. Health 36 ms, peak 81/96 tasks and 124,026,880 bytes under 384 MiB; no new PID-limit events. |
| Data / isolation | All original records and enrollment keys preserved; three still-unexpired rate counters checked and preserved monotonically. Five tenants/five installations unchanged; zero hosted provider accounts/devices/tokens/calls. All 26 other containers, runtime isolation, service/timer, HTTPS 200, protected anonymous 401 and trusted SIP TLS preserved/verified. Eight own runner files archived and removed. |
| Client artifacts / UI | No client source change: all 14 binaries, hashes and prior checks are reused unchanged. The earlier actual native master/selection proof retains its original scope; no post-cutover native UI check is inferred. |

The downloaded gateway receipt is 93,904 bytes, SHA256 `130bc71184067739569566ccfbc62e76836c499918b2368991152ba69d2179fa`. Final aggregate: [final aggregate](../build/releases/quota-removal-final-20261117.json); root collection remains [releases/](../releases/) with its [manifest](../releases/manifest.json) and [checksums](../releases/SHA256SUMS.txt). Prior daily-cap source/image checkpoints below are historical for quota policy. No new physical/provider ringing, media or production push success is claimed.

## Native hosted enrollment recovery (2026-11-17)

This is the current runtime checkpoint. The gateway rate-policy candidate is deployed and healthy, and affected Apple tests/builds passed. Final deployment checks and recovery of the actual native macOS client are verified below. Prior compact UI, three-second routing and unchanged Rust/Android evidence retain their stated scope.

| Executed observation | Result and practical scope |
| --- | --- |
| Initial actual native macOS app | SIP registration 200; enrollment begin 201 then completion 429 in roughly 10 ms. “Gateway unreachable” was misleading: the reachable API rejected capacity. |
| Sanitized production diagnosis | Fourth new identity behind one IP exceeded the former three-per-IP/day creation cap; global creations were five of ten. At diagnosis, two pending new-key challenges had zero proof attempts and no existing enrolled key. Older unattributed attempts are excluded as evidence of current CryptoKit failure. |
| Contract / crypto | Runtime origin, domain, final-LF signing payload and frozen source match. Native CryptoKit-to-OpenSSL interoperability passed offline; this does not establish production enrollment completion. |
| Gateway candidate / cutover | 219 tests discovered, one Docker-CLI-only skip. Reviewed source `20d8460febe1699f9b9ada7eab754c407a3da766c94316a8d7454ced78f61f55`, image `sha256:29346672a3105b7e364d21889b5d4eaf6f6b97562fd2ad466d741d90736b01fc`, is deployed and healthy. Original records, 26 other containers and security/resource caps are preserved. Final verification passed all 23 live functional checks; silent-disconnect handoff measured 3.084 seconds. |
| Shared Apple | 371 XCTest completed including seven live skips, plus 38 Swift Testing functions / 62 executions; zero failures. Includes actual in-process URLSession 429, 12 retry-header cases, persisted cooldown/relaunch/wake, independent healthy heartbeat during route 429, honest three-second expiry during sync 429, blocked Keychain cancellation, near-expiry idempotent begin and post-expiry lost-completion recovery. |
| Native macOS / iOS | macOS 33 XCTest plus seven Swift Testing functions / nine executions; iOS 90 passed and one existing package-host WAV skip. Three Release products rebuilt and staged, current French resources and exact three-second/gateway-ready headers included. macOS signature is local ad hoc; iOS builds are unsigned. |
| Final live load / isolation | Six added held streams plus two reserved live-client slots, five rounds; not eight fixture streams. Health 100 ms, peak 84/96 tasks, 126,468,096 bytes under 384 MiB, no new PID-limit events. Authentication/security/runtime caps and 26 other containers preserved; zero channels and protected anonymous 401 verified. Eight own runner files archived and removed. |
| Actual native macOS recovery | Rebuilt `releases/DringgPhone.app` restored one existing profile and registered SIP 200; the actual account displayed `macbook.local (cet appareil)` as master. Ordinary row selection enabled Edit/Remove, with white legible text on blue. This is real native UI/SIP-registration/presence evidence, not a provider ringing/media test. |
| Data handling | No diagnostic read/log/upload of a real SIP password; the app restored its profile through its native stores. No counter reset, manual key grant, real Save/Delete/availability switch or call was performed. |

Backend policy now defaults to ten new identities per IP per day, with bounded 1–10 override, unchanged global ten-per-day cap and unchanged authentication/proof/begin/pending limits. Retry-After is precise for a limiting fixed window or pending expiry and preserves the JSON body. Native Apple accepts 1–86,400-second delay with 60-second fallback, keeps maintenance/realtime cooldowns separate, and retains stable key/bearer plus exact pre-expiry signed proof. Only the challenge nonce changes when an expired proof is abandoned. Generation/cancellation guards cover Keychain waits; near-expiry proof waits until expiry plus one second before another same-identity begin. A retained-completed-challenge fixture also covers compatibility; the current backend excludes completed rows from pending-begin reuse.

Build/test evidence: schema-6 [Apple rate-recovery build receipt](../build/releases/apple-rate-limit-recovery-20261117.json), [initial HTTP diagnostics](../build/releases/macos-hosted-runtime-http-diagnostics-20261117.json), [offline interoperability](../build/releases/macos-hosted-offline-crypto-interop-20261117.json). Apple enrollment source SHA256: `91691e9c944c88b9a0efc7a8fc5adc72068d245df84a586c4da8b13fa82c93c2`; gateway model: `e0723674e47eec8258cd82a05ef1e5da6ae0b61c6eba60c8f030ec3c1a40a506`. No extra public synthetic new identities were consumed for this rate-policy check. Live proof and closure: [live macOS recovery](../build/releases/macos-enrollment-live-recovery-20261117.json), [gateway verification](../build/releases/enrollment-gateway-20261117.json) and [final aggregate](../build/releases/enrollment-recovery-final-20261117.json). No physical ringing/media or production push success is claimed.

### Current root artifacts

The following 14 current artifact hashes come from the collected root [manifest](../releases/manifest.json) after the Apple rebuilds. Six historical Android APKs and the aggregate verification receipt are excluded. `.app` hashes cover the bundle tree including symlinks and executable modes. This table records collected build identity for the verified gateway/native recovery checkpoint; file checksums are in [SHA256SUMS.txt](../releases/SHA256SUMS.txt) and aggregate evidence is in [releases/verification.json](../releases/verification.json).

| Current root release | Bytes | SHA256 |
| --- | ---: | --- |
| `DringgPhone-0.1.6-arm64-v8a-release.apk` | 14,189,676 | `0a1b6090b27140e846ed94404c272e14a2758b95342777201c9f58423686e3f4` |
| `DringgPhone-GPUI-0.1.0-linux-arm64.tar.gz` | 21,026,294 | `6014eb879997f979ad74bc290e005ca7fef1f202e7e2378918fa451b153b60fc` |
| `DringgPhone-GPUI-0.1.0-macos-arm64` | 40,750,464 | `8d73deb70f38826d0acf48368e3c102f1bff580f487acc9afbc8794b56796806` |
| `DringgPhone-GPUI-0.1.0-windows-x64.exe` | 42,558,464 | `f1f591c73c2a02e8e39cdb7ad99b8f3884be75b5f1d1172c445b6dd8f8bc7cbb` |
| `DringgPhone-native-ios-arm64-unsigned.zip` | 6,584,058 | `edbcb73beb4509942913cce0cd2080a78c00444d6624913eca2f8e3bd51ace7a` |
| `DringgPhone-native-ios-simulator-arm64.zip` | 6,832,532 | `2824b077c887c295795ecd3d4ad873fff942b98da855d607ec546aa17d756cc0` |
| `DringgPhone-native-macos-arm64.zip` | 6,033,874 | `5df62fc0c8c0677315d856588e751b06a5d25df986a6e9589a1571337ca0cbf3` |
| `DringgPhone-Tauri-0.1.0-linux-arm64.tar.gz` | 9,731,278 | `6c29695c7c991481ab8dcac1dae7fa21b3b7ced69fcb07589a2025c4fcaf6c94` |
| `DringgPhone-Tauri-0.1.0-macos-arm64` | 28,826,048 | `c5b8e78120a19183858fc7d8d861a60fb6185f5091257c1884c992cb0ac21b0d` |
| `DringgPhone-Tauri-0.1.0-windows-x64-setup.exe` | 8,266,312 | `c6f30d7d3ff23d02dd0fe052ffa3db4bbfd72e10eb094f3e4e86ac26ec431402` |
| `DringgPhone-Tauri-0.1.0-windows-x64.exe` | 26,486,784 | `467d56acf15298ce2322255b7159dd3a2d992c4fdcec2f61136ea043cd17b9d3` |
| `DringgPhone-Tauri-macos-arm64.zip` | 11,110,965 | `42537a71e1fb0eebb0264dab0ce4a1a6fdfd15477f0616076a2652fc9c929747` |
| `DringgPhone-Tauri.app` | 28,851,370 | `25816ab874eac8ab5c71902178c105e0d0157ea38314a786eb3e916d04d101a0` |
| `DringgPhone.app` | 16,439,258 | `50f898dc50c8ce1e675a101e6c96ae94a073df83e42337acefd1a03c74e56645` |

## Compact master notices and three-second failover (2026-11-17)

This checkpoint supersedes all earlier card-layout, fifteen-second and artifact tables below. It distinguishes fresh executed checks from retained unchanged-source evidence and from field behavior. Native macOS Accounts interaction is verified through real pointer actions in the bundled fixture. The final native macOS rebuild and complete root recollection are finished; the current artifact table below comes from that manifest.

### Compact UI and client validation

| Area | Executed evidence and scope |
| --- | --- |
| Shared Rust / GPUI | 455 reported passing checks including subprocess fixture runs, one ignored; GPUI UI 67 and localization 10 passed. Clippy passed with warnings denied. Compact tests cover 320/344-px French long names, full accessible names, row at most 32 px, 28-px controls, menu role, current-master/pending/unknown states and Automatic reset without local registration. Final isolated macOS GPUI smoke: first render 0.948 s, clean exit 4.064 s, event thread joined. |
| Tauri | Frontend 44/44, strict Svelte zero errors/warnings; full browser 53/53 plus final focused 12/12, including compact menus, narrow widths and accessibility. Native 36/36 is retained from the unchanged three-second native source. The final narrow preview measured a 46-px row and no unknown-state action stack. |
| Apple shared | Retained unchanged-source evidence: 371 XCTest completed including seven live skips, plus 29 Swift Testing functions / 41 executions. This includes independent renewal, request-age expiry, exact gateway binding, native identity and stale-response/intent guards. |
| Native macOS / iOS compact UI | Final macOS 33 XCTest plus seven Swift Testing functions / nine executions; iOS 90 passed and one existing package-host WAV resource skip. Eighteen native rendered fixtures were inspected, including RootView Contacts at 344 × 560 and compact 40–44-pt rows. Actual application ringtone assets are bundled. Bundled native Accounts pointer checks passed separately below. |
| Android 0.1.6 | Fresh app tests: 185/185 for FCM and 185/185 for no-FCM. Release/no-FCM lint: zero errors, one known ChromeOS missing-x86_64 warning. Eight instrumentation cases passed in 28.736 s; 48 screenshots cover 320/360-dp states, both themes and large French text. Healthy notice: 48-dp content plus 8-dp spacing, with 48-dp targets, full-name semantics, pending non-optimism and accessible Automatic actions. |
| Android minified smoke | Two isolated real-native cold starts; activity TotalTime 1828/1988 ms includes launch/navigation and is not native-engine-only startup timing. Complete Exit took 1.156 s; notification entry was blocked and explicit launcher reopening worked. The production package was not installed. |
| Android retained lower layers | Core logic 223, Kotlin binding 27 and native 295 evidence is reused from unchanged 0.1.5 sources; those suites were not reexecuted for the UI-only 0.1.6 change. The controller source is byte-identical to the verified three-second 0.1.5 controller. The native 295 exit-zero cases include explicit network/platform skips and are not 295 provider-call successes. |

The oversized card and duplicate Apple master summary are replaced by a neutral status row. Only a locally eligible device that is not the current master offers Receive here; Automatic is secondary and remains available with fresh authority even when local calling is unavailable. Unknown is distinct from an observed null master. Long names ellipsize visually while preserving full accessible text. Pending requests retain the authoritative destination. No realtime/controller behavior was changed by this compact UI pass.

### Deployed three-second gateway

Production source: 09e1a870f5703a57ca616ebb798fedd34afe40e37994e70a22fa0d643e7b654c, image sha256:10bebfd1aaf4b895f6ae234ea83994d31d75b9fa908145cfdaa3911ff58cbe49, 61 source files and unchanged schema 8. Actual readiness expires after three seconds; legacy wire 15 is parser compatibility metadata. Independent renewals and monotonic request-start deadlines prevent slow maintenance or delayed responses from extending stale authority. Native identity replacement and exact applied gateway-mode guards are covered by the client/server tests.

Gateway local suite: 212 passed. Production candidate: 212 discovered with one Docker-CLI-only skip; host Compose/isolation checks ran separately. All 23 live synthetic HTTP checks passed, including silent-disconnect failover measured at 3.088 seconds, master selection/reset, direct/gateway handoff, stale cached-direct rejection before gateway readiness and account isolation. These use synthetic HTTP/native-ready declarations; they do not send provider calls or production push notifications.

Live load added seven synthetic held streams while reserving capacity for one existing live client; it is not an eight-added-stream claim. Sampled peaks were 87/96 tasks and 123,060,224 bytes memory, with no new PID-limit events and 209-ms health response. CPU counters are retained without claiming an absence of throttling. Original records, all 26 other containers, isolation, firewall and TLS renewal were preserved. Fixtures were removed, private rollback material retained and eight temporary runners archived/removed. Keys and database contents remained on the French server. Independent HTTPS health was 200; five protected anonymous endpoint probes were 401; SIP TLS hostname/trust verification passed.

### Linux and release packaging

Linux ARM64 source manifest: 0a703f729aafe5660ce20a2626dc9b238e991be382c54caf084d104787b677a2. All 398 checked files match the frozen snapshot and current source; two non-Linux generated schemas are explicitly excluded. Both ELF binaries have resolved dependency reports, Ubuntu 24.04 / GLIBC 2.39 requirements and the current 38-export core including atomic idle removal. Tauri was rebuilt with tauri/custom-protocol; all three current frontend asset filenames are embedded in the executable. The isolated build container is stopped.

Linux GPUI: isolated first render and clean shutdown, exit 0 after 3.039 s with joined event thread. Linux Tauri: eight-second Xvfb process-survival check only, intentionally terminated with timeout status 124. There is no rendered-UI, engine-ready or clean-shutdown assertion for Linux Tauri. No Linux x86_64 build or physical desktop/audio integration is claimed.

Android production APK: version 0.1.6/code 7, 14,189,676 bytes, SHA256 0a1b6090b27140e846ed94404c272e14a2758b95342777201c9f58423686e3f4. Independent signature verification confirms the existing production certificate. Package, SDK values, non-debuggable arm64 mode, ZIP/all four ELF 16-KB alignment and native core packaging checks pass. The root copy, source APK, manifest and checksum entry match. Both Windows x64 applications and installer have static native/CRT and system-import checks; the NSIS application payload matches the portable Tauri EXE. Windows execution was not performed. macOS signatures are local ad hoc, not distribution signing or notarization. iOS archives are unsigned.

### Native macOS Accounts interaction

Real pointer actions in a bundled native fake-account app verified: clicking disabled Alice selected/highlighted her row and enabled Edit/Minus; Edit opened Alice with registration Off; Cancel retained selection. Minus opened Alice’s confirmation and Cancel retained both accounts. Alice’s physical switch toggled only Alice without opening an editor, while Bob stayed enabled. Clicking Bob selected Bob; the native context menu exposed Edit/Remove, context Remove opened Bob’s confirmation, and native double-click opened Bob’s editor. Every dialog was cancelled; no Save or Delete was committed, and no real user account or password was read. Selected foreground text was white and legible on the active blue highlight.

The product now explicitly selects noninteractive row text and uses native list primary/context actions instead of a row-wide double-tap gesture, with context removal sharing the existing confirmation. The original bundled baseline also worked, so the reported selection defect and a double-gesture root cause were not reproduced. Ignored NSWindow events under an unbundled SwiftPM runner are excluded as product evidence. Automated native table/keyboard selection and accessibility-switch tests validate their narrower selection/model scope; the bundled real-pointer check establishes the broader interaction result.

### Current root artifacts

All 14 current platform artifacts are collected in the Git-ignored root [releases/](../releases/) folder. The six historical Android APKs are retained separately in the same manifest; they and the aggregate verification receipt are excluded from this current table. File SHA256 values cover file contents; `.app` values cover the whole bundle tree, including symlinks and executable modes. The collector records source paths in [manifest.json](../releases/manifest.json) and file checksums in [SHA256SUMS.txt](../releases/SHA256SUMS.txt).

| Current root release | Bytes | SHA256 |
| --- | ---: | --- |
| `DringgPhone-0.1.6-arm64-v8a-release.apk` | 14,189,676 | `0a1b6090b27140e846ed94404c272e14a2758b95342777201c9f58423686e3f4` |
| `DringgPhone-GPUI-0.1.0-linux-arm64.tar.gz` | 21,026,294 | `6014eb879997f979ad74bc290e005ca7fef1f202e7e2378918fa451b153b60fc` |
| `DringgPhone-GPUI-0.1.0-macos-arm64` | 40,750,464 | `8d73deb70f38826d0acf48368e3c102f1bff580f487acc9afbc8794b56796806` |
| `DringgPhone-GPUI-0.1.0-windows-x64.exe` | 42,558,464 | `f1f591c73c2a02e8e39cdb7ad99b8f3884be75b5f1d1172c445b6dd8f8bc7cbb` |
| `DringgPhone-native-ios-arm64-unsigned.zip` | 6,564,144 | `78b2e686cfff3dc2dec133c8eec6636adb0652de81a9c9ad34b115e5d17f3668` |
| `DringgPhone-native-ios-simulator-arm64.zip` | 6,810,164 | `6ffe06ba44316280982a1882827c88ef7892eb2173d6cca8740c55db2bc87e38` |
| `DringgPhone-native-macos-arm64.zip` | 6,010,450 | `8bd523dc3caa9ac3290cd3f8ab0a2f3204d5ddb310c07c718b39934ef719a9e8` |
| `DringgPhone-Tauri-0.1.0-linux-arm64.tar.gz` | 9,731,278 | `6c29695c7c991481ab8dcac1dae7fa21b3b7ced69fcb07589a2025c4fcaf6c94` |
| `DringgPhone-Tauri-0.1.0-macos-arm64` | 28,826,048 | `c5b8e78120a19183858fc7d8d861a60fb6185f5091257c1884c992cb0ac21b0d` |
| `DringgPhone-Tauri-0.1.0-windows-x64-setup.exe` | 8,266,312 | `c6f30d7d3ff23d02dd0fe052ffa3db4bbfd72e10eb094f3e4e86ac26ec431402` |
| `DringgPhone-Tauri-0.1.0-windows-x64.exe` | 26,486,784 | `467d56acf15298ce2322255b7159dd3a2d992c4fdcec2f61136ea043cd17b9d3` |
| `DringgPhone-Tauri-macos-arm64.zip` | 11,110,965 | `42537a71e1fb0eebb0264dab0ce4a1a6fdfd15477f0616076a2652fc9c929747` |
| `DringgPhone-Tauri.app` | 28,851,370 | `25816ab874eac8ab5c71902178c105e0d0157ea38314a786eb3e916d04d101a0` |
| `DringgPhone.app` | 16,362,912 | `efd784c381d96b1650262668ff23ac68aa2203fa5a2c50b3b6256af87ad884a0` |

Evidence: [root aggregate](../releases/verification.json) and [archival aggregate](../build/releases/compact-master-three-second-final-20261117.json), [Android verification](../build/releases/DringgPhone-0.1.6-verification.json), [Apple compact receipt](../build/releases/apple-compact-master-20261117.json), [native Accounts click report](../build/releases/macos-accounts-selection-cua-20261117.json), [Linux verification](../build/releases/linux-arm64/verification.json), [deployed gateway receipt](../build/releases/three-second-gateway-20261117.json), [independent HTTPS checks](../build/releases/three-second-independent-https-20261117.json). The final aggregate will be [compact-master-three-second-final-20261117.json](../build/releases/compact-master-three-second-final-20261117.json), staged as [root verification.json](../releases/verification.json); downloads and hashes are in [releases/README.md](../releases/README.md) and [manifest.json](../releases/manifest.json).

Remaining field limits: no physical multi-device/provider ringing, live provider media or production push ringing was executed. Windows runtime, Linux x86_64 and physical Linux desktop/audio integration remain unverified. Isolated fixtures and build checks must not be presented as those field tests.

## Compact receiving-call notice (2026-11-17)

In progress after the main-window UI review: replace the framed master panels with a neutral compact destination row, remove duplicate Apple header text, keep one eligible Receive here action, and move Automatic into an accessible options menu. Unknown authority shows a quiet reconnecting row without disabled action stacks. Native Apple and web renders are being checked at narrow widths in French/light/dark; final platform rebuilds and artifact collection will supersede the three-second checkpoint below. No gateway or realtime-policy change is part of this UI correction.

## Three-second disconnect failover (2026-11-17)

This checkpoint supersedes earlier fifteen-second and artifact checkpoints below. The French production gateway is deployed from source `09e1a870f5703a57ca616ebb798fedd34afe40e37994e70a22fa0d643e7b654c` (61 files, unchanged schema 8), image `sha256:10bebfd1aaf4b895f6ae234ea83994d31d75b9fa908145cfdaa3911ff58cbe49`. Actual authoritative presence is three seconds; legacy wire 15 is parser compatibility only. Live silent-device handoff measured **3.088 seconds** and all **23 functional checks passed**, including direct/gateway handoff, stale cached-direct rejection before native gateway readiness, manual selection, automatic reset, account isolation and preservation of existing records. These are synthetic HTTP/native-ready declarations, not real provider calls or push sends.

Gateway local suite: 212 passed. Production candidate: 212 discovered with one Docker-CLI-only skip. Local deterministic eligibility covers 2.999/3.000-second boundaries, delayed replies and a blocked configuration ACK. Local loopback HTTP silence measured 3.024 seconds; eight synthetic healthy clients completed 40 one-second polls without false expiry. Live load deliberately added seven synthetic held streams and reserved one existing live client; it did not claim eight added streams. Load passed with no new PID-limit events, sampled peak 87/96 tasks, 123,060,224 bytes memory, and 209 ms health response. All original records and 26 other containers were preserved, zero channels remained, test fixtures were removed, private rollback backup retained and eight temporary runners archived/removed. Source/runtime hashes, isolation, firewall and renewal timer were verified. Independent HTTPS health returned 200; all five anonymous protected endpoint probes returned 401; SIP TLS hostname and trust verification passed.

Desktop workspace reports 454 passing checks including subprocesses and one ignored, including same-native-ID password replacement, exact gateway binding, delayed request-age/legacy expiry, partial maintenance projection and renewal during work longer than the lease. Frontend 43/43, native Tauri 36/36, browser 49/49, Svelte zero errors/warnings and strict Clippy pass. Final macOS GPUI isolated null-audio smoke rendered at 0.534 s, exited cleanly at 3.593 s, and joined its event thread. Windows portable PE dependency checks passed; final NSIS payload exactly matches the portable executable and has no adjacent DLLs. Windows runtime was not executed.

Apple final suites: 371 XCTest with seven live skips, 29 Swift Testing functions/41 executions; macOS 33 XCTest plus six Swift Testing executions; iOS 90 passed/one existing package-WAV skip. All three Apple Release builds, macOS ad hoc signature, archive integrity and both short-lease request headers are verified. iOS archives are unsigned. Android signed packaging and final Linux frontend-embedding checks are in progress.

Sanitized production receipt: `build/releases/three-second-gateway-20261117.json`, 92,599 bytes, SHA256 `b3a3859e173707a3db4206fb5c84254fa3947faf5b0f9dd89007472118f14cf2`. Direct source bundle: 189,627 bytes, SHA256 `87e646d452d2d1f37e8b48c26344d7796d9a76b108897e09e1756552eafe0917`. No new SSH identity/access, private database transfer or intermediate-host source transfer occurred. Server transport files were recoverably archived after the downloaded receipt hash was crosschecked at both ends.

Physical provider calls/media, production push ringing, Windows runtime and Linux x86_64 remain unverified; macOS signing is local ad hoc without notarization. Final artifact hashes will be recorded after the remaining package checks.


## Manual master selection and faster real time (2026-11-17)

Main-screen master notices, receive-here/automatic actions, faster presence, safe existing-route adoption, stale-response/intent fences and graceful quit withdrawal are implemented on all clients. Results below distinguish executed checks from field behavior.

| Area | Executed evidence |
| --- | --- |
| Shared Rust / desktop | Final workspace: 448 reported passing checks, one ignored (includes subprocess fixture runs); shared realtime 12 tests and GPUI UI 66 tests. Clippy for realtime/UI with all targets and warnings denied passed. New coverage exercises non-optimistic queuing, returning held-sync races, expiry gates, bounded serialized withdrawal and disabled stale main-screen controls. |
| Tauri | Native 36/36, frontend 42/42, strict Svelte check zero errors/warnings. Full browser suite 49/49; final focused hosted suite 8/8 after the accessibility-region adjustment, including WCAG A/AA checks in both languages/themes at 320 px. |
| Android | Both FCM/no-FCM flavors: 165 app tests and lint with zero errors; core logic 223, Kotlin binding 27. Four isolated emulator instrumentation cases passed (English/French 2× long-name/pending layout, adopted-route metadata/legacy default, JNI atomic idle guard). Final minified smoke: two native/TLS-configured cold starts, complete Exit in 1.563 s, notification entry blocked and launcher reopening allowed. Production package was not installed. |
| Apple shared | 371 XCTest completed with seven live skips; 23 Swift Testing functions / 34 executions passed. Tests include manual authority, pending/failure/reset, preserved calls, held-response fences, queued edit/delete/disable intent, and bounded actual-shutdown withdrawal. |
| Native macOS / iOS | macOS: 33 XCTest plus five Swift Testing functions / six executions passed. iOS: 91 total, 90 passed and one existing package-host WAV resource skip; actual app WAVs are bundled. French macOS 344-pt current/other/unknown and iOS 320-pt long-name renders were inspected. |
| Gateway | 204 local tests passed. Candidate ran 204 tests, OK with one unavailable Docker-CLI skip; host Compose/isolation checks were executed separately. Copied schema-7 database migrated to 8 with integrity/foreign-key checks; stopped-writer private schema-7 backup retained before production migration. Twenty live functional checks passed, including selection/reset/fallback/reconnect/self-only authority and no provider/native-call mutation. |

Latency evidence: local actual GatewayServer peer polls woke within 90.4 ms maximum across four samples per event; this is Mac loopback evidence, not WAN timing. Healthy client held requests are now one second, with native input signals interrupting recovery. Android native-ready wake took 603 ms during an injected 600-ms held request. Apple readiness fixtures complete within one simulated hold; changed authority triggers hosted discovery in approximately 2.05 seconds including its two-second coalescing cooldown. GPUI projects native changes every 100 ms without idle repaints. Rust recovery is capped at eight seconds, Android at eight and Apple at three. Abrupt loss retains the 15-second lease grace period; clean application quit explicitly withdraws readiness with a bounded native request and does not wait for lease expiry.

Production: image `sha256:fde8304fa1b23afe856a237bd8b418f136ab1d5e1b937423300c522601b2fb27`, frozen 59-file source `dfea07d3be9717baec77bd8fcc26768d38e102fd9a682d9022bbdb3d204c5ebe`, source archive `3404cf6c7a65fdc0a14b9febbe1b721ab07e4adf76c14f6561e0a653521f4e6e`. Schema 8, HTTPS health 200, anonymous accounts/claims/route/realtime/master 401, and trusted SIP hostname TLS 5061 were independently checked from the Mac. All 26 other containers and original records were preserved. Backup: `/docker_services/dringgphone/releases/master-dfea07d3be97/registry-before-schema8-1794938993.sqlite`, private on-server only.

The live load helper reserved capacity for an existing online device and added seven streams, completing 35 one-second polls. This is not an eight-synthetic-stream assertion. Peak samples: 81/96 tasks, 122,466,304/402,653,184 memory bytes; no new PID-limit events; relay health 218 ms. CPU usage/throttling counters are retained in the receipt, not represented as an absence of CPU pressure. Fixtures were removed without touching live accounts/presence; unrelated realtime changes were permitted. An initial fixture guard correctly stopped before mutation when the historical one-installation baseline was no longer current; its failed receipt is preserved alongside the corrected live-safe checks.

Transport used the existing direct Termius SFTP connection after automatic approval review rejected source egress through the retired server. The direct bundle and downloaded sanitized receipt hashes were verified. Eight own temporary runner files were archived then removed; the incoming upload folder was archived privately under the release. Keys and database contents never left the French server. No new SSH access was created. Sanitized evidence: `build/releases/manual-master-gateway-20261117.json`, `manual-master-independent-https-20261117.json`, `manual-master-latency-20261117.json`, Android release/UI receipts and `apple-master-controls-20261117.json`.

Release checks: Android 0.1.4/code 5 preserves the production certificate, package/SDK values, 16KB ZIP/ELF alignment, native 38-export core and atomic JNI guard. Both Windows x64 executables link static native/CRT code with system DLL imports; GPUI contains 16 verified FXC shader blobs. The NSIS payload is byte-identical to the portable Tauri EXE and contains no application DLLs. Windows runtime was not executed. Native/Tauri macOS use verified ad hoc signatures; macOS GPUI final isolated launch rendered and shut down cleanly (exit 0, event thread joined). iOS archives are unsigned. Linux ARM64 binaries have resolved dependency reports and Ubuntu 24.04 / GLIBC 2.39 requirements; GPUI passed isolated first-render/clean-shutdown, Tauri only survived its bounded eight-second Xvfb run (expected timeout 124). No Linux x86_64 build, physical desktop/audio integration, live provider call/media or production FCM ringing is claimed. The final audit caught nested Docker-copy output in staging; it was flattened and both archives were regenerated from the actual final container binaries, whose stripped hashes and current compiler logs were cross-checked.

Final distributable files, app-tree hashes and collection paths are in the root ignored `releases/manifest.json`; checksums are in `releases/SHA256SUMS.txt`. Prior APKs remain preserved.
Aggregate receipt: `releases/verification.json` (archival copy: `build/releases/manual-master-final-20261117.json`). The root folder is ignored by Git. File hashes below are SHA256; `.app` hashes cover the entire bundle tree, including symlinks and executable modes.

| Current root release | Bytes | SHA256 |
| --- | ---: | --- |
| `DringgPhone-0.1.4-arm64-v8a-release.apk` | 14,173,224 | `da3964181e17a0fe8362ae736c2c7a07791e3f5a391aff5277ca5d4c473a5a18` |
| `DringgPhone-GPUI-0.1.0-linux-arm64.tar.gz` | 20,957,986 | `a9733806e465b5861ce8f5437f3a28ef639106794aa8a46b2a785590c852b901` |
| `DringgPhone-GPUI-0.1.0-macos-arm64` | 40,464,304 | `e309faaf3264613e88a578c256538964f87970b8ad814fa4c0455f54de830803` |
| `DringgPhone-GPUI-0.1.0-windows-x64.exe` | 42,298,880 | `b71708a0c53fc3f732a19c215e7e29c2bd4a4220c7f4efc884953e25e48d384b` |
| `DringgPhone-native-ios-arm64-unsigned.zip` | 6,546,618 | `f13ea699235d57d373988c5cdaae7220bcb598bf1473d74ebb23c06b45e925aa` |
| `DringgPhone-native-ios-simulator-arm64.zip` | 6,791,627 | `a07432fe822b254f65b7e40431bc1c85a2359b4a63eb6dc83f9ea44bd790deb1` |
| `DringgPhone-native-macos-arm64.zip` | 5,981,189 | `4ff70f967ca7f3702d1eb7eccaafd4bd7f6832955e16354a5b3c8a47e6879ca7` |
| `DringgPhone-Tauri-0.1.0-linux-arm64.tar.gz` | 9,556,889 | `3d7e66447f1a20f49b802e1668cecaaecbf145628e37135717964fcfa5baba54` |
| `DringgPhone-Tauri-0.1.0-macos-arm64` | 28,764,336 | `d2ab3ba4f57e2affce1725d92518c98b409a7c3b5ab587ad11b2f3aa3fa17c40` |
| `DringgPhone-Tauri-0.1.0-windows-x64-setup.exe` | 8,229,122 | `9b5e28b89b8a856b07d00c025779ad1d8087ccab89d8f22e4d7dc5d819099b5e` |
| `DringgPhone-Tauri-0.1.0-windows-x64.exe` | 26,451,456 | `26c30fc6d7d7de41db71934ab15074f28390f65db74b802473ec0e8373cd0af2` |
| `DringgPhone-Tauri-macos-arm64.zip` | 11,088,597 | `4882e56d5984822478791762696fc2b70266ef20595ff5bcf3ee3156fc6fc22e` |
| `DringgPhone-Tauri.app` | 28,790,042 | `40e231aa72ef66d8c30f0ae7971d1bee4d37cab86ab4dc5abd933779ffd2a4be` |
| `DringgPhone.app` | 16,218,298 | `35bd44e90010994560da4fb3d947f07960a2ff8b8810fabcd2d965db8dacadca` |

## Root release-folder validation (2026-11-17)

Added root `/releases/` to `.gitignore` and collected the current distributables in one flat directory, including
the actual native/Tauri macOS `.app` bundles. `pnpm release:collect` and scoped Android/macOS/GPUI/Tauri staging
completed successfully. Copied file and bundle-tree hashes match their sources; both copied macOS signatures
pass `codesign --verify --deep --strict`. `git check-ignore` confirms exclusion and `git ls-files releases` is empty.
Node syntax checks, Python helper compilation and `git diff --check` pass. Root release build tasks and Windows
verification helpers now stage through the shared collector. Existing build/runtime verification receipts retain
their original build paths; this packaging change does not add platform-runtime evidence.

## Current automatic-device release validation (2026-11-17)

This checkpoint supersedes application association-code flows in earlier historical sections.

| Executed check | Result / practical scope |
|---|---|
| Final gateway unit/API/worker suite |190/190 passed. Includes per-account cross-tenant proof isolation, duplicate aliases, retries, generated desktop routes, paused state, native-contact verified upstream refresh and schema 6→7 migration.|
| Actual candidate image |190 discovered;189 passed,1 skipped for Docker CLI absence. Read-only/network-none UID100 under unchanged PID 96/384MiB/0.75CPU limits; host Compose validation separately passed. Installed runtime hashes match frozen source.|
| Deployment and private migration |Schema7 image `bf6c3442ada442fb0ccca44c956679721ecd7c42a4093045873a5dfd57850316`; stopped-writer schema 6 backup, integrity/FKs, original1 tenant/1 installation/0 accounts/devices/tokens/calls and 26 other containers preserved. Environment, mounts, network and security unchanged.|
| Live automatic routing |15/15 passed with exact cleanup: independent installations, matching credentials, wrong-password isolation, account-scoped peers, duplicate aliases/removal, direct-registration exclusion for hosted providers, own gateway route reuse, PC priority/phone push suppression, lease expiry fallback and phone opt-out. Synthetic provider never activated; no native REGISTER/INVITE/FCM/media sent.|
| Live relay/resource check |Eight authenticated held polls and concurrent health passed. Health389ms; highest sampled tasks75/96 and memory109,441,024/402,653,184bytes. This excludes simultaneous maximum native-call load.|
| Public checks and cleanup |HTTPS200; anonymous accounts/realtime/claims/route401; trusted hostname SIP TLS 5061; IPv4 remains82.66.253.245. Gateway/firewall/renewal timer active, zero channels. Eight own French runner files and the temporary old-host source relay removed. Keys and private backups stayed in France.|
| Native C core |Final current-source offline CTest298/298 passed with local network permissions. The atomic idle-only handoff case passed 11 assertions. Android has its separately recorded native results/skips.|
| Rust desktop workspace |445 tests passed,1 ignored; includes283 core,11 adapter,10 shared realtime,54 platform,16 UI-library and65 headless UI tests plus integration fixtures. Live-provider tests remain environment gated. Shared route failure/retry, credential edit, paused route, stale-reply epoch, full-queue quit and UTF8/IPv6 proof regressions pass.|
| Rust/Tauri native |36 unit tests passed; native check/clippy passed. Shared realtime/UI clippy passed with warnings denied.|
| Tauri frontend/browser |40 component tests and45 Chrome mocked-IPC browser checks passed; strict Svelte check and production Vite build pass. Includes automatic controls/master disconnect, compact EN/FR layouts and Quit recovery.|
| Windows releases |Both x64 PE applications built with current 38-export SIP core and static native/application CRTs; system-DLL import verification passes. GPUI genuine FXC shader provenance verified. Tauri installer extraction matches the portable executable byte for byte. Unsigned; Windows execution is unverified.|
| Apple releases |Three native Release products rebuilt, native macOS adhoc signature checked. Shared371 XCTest (7 live skips) plus14 SwiftTesting functions/23 executions pass; native macOS 33 XCTest plus4 SwiftTesting/5 executions; isolated iOS 89 tests (88 pass,1 app-host WAV skip). Both iOS app bundles contain the production ringtone. Device/simulator products unsigned.|
| Android production release |0.1.3/code 4, native SIP+FCM+real audio, same production certificate,149 JVM tests in each FCM/noFCM flavor, lint and both instrumentation Kotlin builds pass. APK/ELF16 KB alignment and current 38-export core are verified. Final minified smoke evidence is linked by the APK receipt. No production-device installation or APK publication.|

Receipts: `build/releases/gateway-automatic-devices-20261117.json`, `apple-automatic-devices-20261117.json`,
`DringgPhone-0.1.3-arm64-v8a-release.json`, Windows verification JSONs and the consolidated release index.
Physical provider calls/ringing, answered media, physical Android background/FCM-after-exit, iOS hosted APNs,
Windows runtime and maximum combined call/API load remain unexecuted. Linux GPUI arm64 release built offline in isolated Ubuntu 24.04 with Rust 1.100; non-root headless/null-audio startup
passed with first render and clean exit 0/event-thread join. Dynamic dependencies resolved; GLIBC symbol maximum 2.39.
Tauri Linux ARM64 also built offline; its non-root/empty-profile/private-DBus/Xvfb/null-audio process survived eight seconds,
then timeout 124 terminated it. This proves bounded survival only, with no native-ready/UI/clean-shutdown claim.
Both portable bundles resolve all dynamic dependencies and require GLIBC 2.39; physical desktop/audio and x86_64 remain unverified. Earlier results below are historical checkpoints.

## Authorized gateway deployment and Android release (2026-11-17)

| Executed check | Result | Scope |
|---|---|---|
| Final local gateway suite |168/168 passed|Includes new concurrency-budget and populated schema5→6/key-failure/idempotency regressions.|
| Actual candidate image suite |168 discovered;167 passed,1 skipped|Read-only/network-none UID100 helper under PID 96/384 MiB/0.75 CPU. Docker Compose expansion alone skips because the validation image has no Docker CLI; actual host Compose validation separately passed. Runtime source hashes match the tested source manifest.|
| Private migration rehearsal |Passed|Consistent live schema5 copy→6 with the existing server-local key; integrity/FK checks pass. Key/DB contents never leave France.|
| Actual deployment |Passed|Image `23be4d303541367bda15ecb1967635262972341ff3ff5ac28a0555be58fed244`, schema6, active gateway/renewal timer, zero channels. Existing 1 tenant/1 installation and 0 accounts/devices/tokens/calls preserved, along with enrollment/revocation records. All 26 other containers and runtime/network/security configuration preserved. Environment ordering changed, values did not.|
| Independent public readiness |Passed|Mac and server verify HTTPS health 200, anonymous accounts 401/realtime 401 and trusted hostname-TLS 5061; public IPv4 remains82.66.253.245.|
| Live authenticated realtime smoke |10 checks passed; cleanup passed|Ephemeral synthetic tenant, distinct per-device credentials, private-bearer enrollment retry, held HTTP observation, shared desktop master, actual 15 s lease expiry→sleeping-phone fallback, local phone opt-out, credential-free response, provider never activated. No native REGISTER/INVITE/media/FCM send is performed. Original counts/rows and FK/integrity restored after cleanup.|
| Live eight-stream relay/resource smoke |Passed;cleanup passed|Eight authenticated4s polls through port8081, health 216 ms while held; durations 4592–4900 ms under CPU throttling. Highest sampled tasks 75/96; memory 106,110,976/402,653,184bytes; CPU quota remains 0.75. All-table baseline restored. This does not verify maximum calls plus maximum API load together.|
| Production Android release |Passed|0.1.2/code 3, `org.dringg.phone`, minSdk 26/target 37, non-debuggable, arm64-only, native SIP+Firebase/real audio, no demo/null audio. Same production certificate as 0.1.1, valid APK signature, ZIP16 KB and all four ELF LOAD alignments verified; packaged core matches prebuilt.|
| Android release validation |Passed|Release assembly/lint with `-Pdringg.native=true -Pdringg.fcm=true -Pdringg.localRelease=false -Pdringg.releaseSmoke=false`; lint 0 errors/known ChromeOS ABI warning. 145 debug-variant JVM tests pass; this project exposes no release-unit-test task.|
| Isolated minified device smoke |Passed|Read-only API 37 arm64/16 KB emulator with only `.smoke` package: two cold starts reached native engine/TLS ready and zero accounts; Exit killed process in 1.121 s, notification-style launch stayed blocked, no foreground service remained, MAIN+LAUNCHER reopened UI. Production package not installed; emulator stopped afterward.|
| Cleanup and retained recovery |Passed|No new SSH credential. Temporary Mac/old-host file listeners, relay source uploads and French runner temp files removed. Old image and private mode0600 stopped-writer schema5 backup retained on French host.|

Production APK: `build/releases/DringgPhone-0.1.2-arm64-v8a-release.apk`, 14,154,540 bytes, SHA256
`6ab4b6e916a4114a67f4ea374e85a15ffcaad1312afef67bb9973e4cc20459d1`.
Certificate SHA256 matches the prior release:
`c7ccb01fdd71959a3a1d5c88ad3554b0d0af4613315dba4166508a9150d90e2a`.
Matching release JSON/SHA256/R8 mapping and isolated smoke JSON accompany the APK. Consolidated sanitized gateway
receipt: `build/releases/gateway-realtime-20261117.json`.

The source snapshot is `91fcfc39fd5b0a43942aa10606404b7c862520584a1b95f101bea9011f92181f` (57 explicit files;
archive SHA256 `024e2c5d150434998954affca24a0704a43ed166f884c9c87da94a678f82c09d`). The first candidate harness
used tmpfs for tests expecting persistent disk; disk-backed isolated scratch resolved those environment failures.
The installed runtime retained the exact preceding native/dependency image. A consistent private backup is at
`/docker_services/dringgphone/releases/realtime-91fcfc39fd5b/registry-before-schema6-1794912598.sqlite`.
Do not restore it blindly after new account/Offline/revocation writes; the old image rejects schema6.

Remaining unverified: real-provider incoming/outgoing/media on the new APK, physical paired-device ringing/handoff,
real FCM wake/manual-exit delivery, maximum calls plus maximum realtime traffic together, reboot/forced certificate
renewal, Windows/Linux runtime and hosted iOS APNs wake. No APK publication or user-device installation is claimed.

## Settings exit action (2026-11-17 source)

- Tauri `pnpm --dir apps/tauri check`: zero errors/warnings. `pnpm --dir apps/tauri test`: 20 tests pass,
  including UI SDK agent discovery of Settings quit and dispatch through the existing guarded application flow.
  `pnpm --dir apps/tauri build`: production frontend build passes.
- Tauri `playwright test tests/browser/quit.spec.ts`: two Chrome checks pass at 320×560 and 1080×560 with mocked
  native IPC. The settings button is visible, Cancel restores focus without quitting, and confirmation requests the
  native quit action. This does not claim native process termination was executed.
- Native macOS GeneralPane/localization compile and selected tests: nine pass. Log:
  `/private/tmp/dringg-settings-quit-macos-tests.log`. The button reuses the existing app-delegate quit/shutdown path;
  no live call or actual application quit was driven by this test.

- Android ordinary/noFcm and Firebase-enabled variants: `JAVA_HOME='/Applications/Android Studio.app/Contents/jbr/Contents/Home' ./gradlew :app:testDebugUnitTest :app:lintDebug --offline` in `apps/android`: 145 tests pass in each variant, zero failures/errors/skips; the Firebase run adds `-Pdringg.fcm=true` to the same command. Both variants compile and lint passes with the existing ChromeOS ABI warning only. Tests cover persistence failure, launcher-only reopening, an exit/startup race, real blocked cleanup/source callbacks against the independent deadline, credential preservation and own-device-only gateway release.

Source review also checks the final queued-answer guard after microphone preparation and immediately before the
native answer call. No physical-device self-termination, OEM restart behavior or push-after-exit delivery is inferred
from compilation/unit tests.

Android platform references: [own-process APIs](https://developer.android.com/reference/android/os/Process) and
[system stopped-package semantics](https://developer.android.com/about/versions/15/behavior-changes-all#stopped-state).
The implemented manual-exit flag does not claim to set Android's privileged system stopped-package flag.

## Hosted master-device coordination (2026-11-17 source)

These results cover the new local source, independently of historical deployment and signed artifacts below.

| Executed check | Result | Evidence and limits |
|---|---|---|
| Hosted gateway Python suite | 166 passed | Existing Python 3.13 venv; synthetic SQLite, API/loopback HTTP, pairing/adoption, private-bearer retry after response loss/expiry, tenant validation, desktop activation, deterministic election, 15-second expiry/restart, opt-out vs suspension, single-master push/Dial and takeover during wake. No live Asterisk/provider/FCM delivery claim. |
| Shared Rust domain | 274 passed | `cargo test --manifest-path apps/desktop/Cargo.toml -p dringg-app-core --offline`; includes fail-closed hosted routes, forced TLS/SRTP/outbound gateway proxy, original provider configuration and generated-password selection. |
| Tauri native tests | 35 passed | `cargo test --manifest-path apps/tauri/src-tauri/Cargo.toml --offline --locked`; includes unique account adoption, safe stale observations, private pending enrollment, fallible route-marker persistence and existing regressions. |
| Tauri native lint/check | Passed | `cargo check` and `cargo clippy --offline --locked --all-targets -- -D warnings` on macOS; no Windows/Linux runtime claim. |
| Tauri frontend checks/build | Passed | `pnpm --dir apps/tauri check` zero errors/warnings; production Vite build succeeds. |
| Tauri frontend integration | 19 passed | `pnpm --dir apps/tauri test`; includes UI SDK agent discovery, secret code redaction, native pairing command wiring and master disappearance on disconnect. |
| Full Chrome regression suite | 37 passed | `pnpm --dir apps/tauri exec playwright test`; includes four new mocked-IPC hosted checks at 320×560, English/French, light/dark, plus all existing dialer/modal/availability/accessibility and simulated Windows-chrome regressions. No actual Windows runtime claim. Local loopback browser test permissions were granted automatically. |
| Android debug JVM/compile/lint | 134 tests passed; lint passed | Android Studio JBR: `./gradlew :app:testDebugUnitTest :app:lintDebug --offline` in `apps/android`. No failures/errors/skips; one existing ChromeOS ABI warning. Includes desktop-master readiness/stale expiry, token-gated join, provider-secret preservation, per-device intent, and protected lost-response pairing retry. No instrumented device or live ringing claim. |
| Shared Apple logic | 353 tests, 7 skipped; zero failures | Pure DringgAppCore suite, including six hosted tests; skips are existing live prerequisites. Two separately executed native database tests also pass with local transport/audio permissions. Proxy routing, provider-secret preservation, Off/deletion reconciliation, malformed/stale snapshots, TLS rejection and Keychain pairing recovery covered. |
| Native macOS package | 12 selected tests passed | Account and localization tests; app/UI targets compile. Real Keychain prompts, notifications, physical call audio and sleep/wake are unverified. |
| iOS app compilation | Passed | Unsigned arm64 iOS Simulator build. The prebuilt SIP core does not supply the generic x86 simulator slice. No physical-device or hosted APNs/background ringing claim. |


Apple commands used `DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer`,
`CLANG_MODULE_CACHE_PATH=/private/tmp/dringg-hosted-swift-cache` and
`SWIFTPM_MODULECACHE_OVERRIDE=/private/tmp/dringg-hosted-swift-cache`:

- `swift test --disable-sandbox --package-path apps/apple-shared --filter DringgAppCoreTests --skip RealCoreDatabaseTests`:
  `/private/tmp/dringg-hosted-apple-tests-pure.log`.
- `swift test --disable-sandbox --package-path apps/apple-shared --filter RealCoreDatabaseTests`:
  `/private/tmp/dringg-hosted-apple-native-tests.log`. The permitted rerun passed after sandbox-only native UDP/audio initialization failures.
- `swift test --disable-sandbox --package-path apps/macos --filter 'LocalizationTests|Account'`:
  `/private/tmp/dringg-hosted-macos-tests.log`.
- `xcodebuild -project apps/ios/DringgPhone.xcodeproj -scheme DringgPhone -sdk iphonesimulator -destination 'generic/platform=iOS Simulator' -derivedDataPath /private/tmp/dringg-hosted-ios-build -packageCachePath /private/tmp/dringg-hosted-ios-packages CODE_SIGNING_ALLOWED=NO ARCHS=arm64 ONLY_ACTIVE_ARCH=YES build`:
  `/private/tmp/dringg-hosted-ios-build.log`. Local Xcode package-cache/Simulator service access was permitted automatically.


Initial browser execution was blocked by sandbox loopback binding; the permitted rerun passed. Initial Rust lint
reported a complex startup closure type; it was replaced with a named type alias and the final strict run passed.
No secrets were collected in snapshots/logs or web storage. No gateway rollout, push/deploy/publish, production key
access or distribution signing was performed. Real paired-device incoming/outgoing calls, audio/media, operating
system sleep/background transitions, hosted iOS APNs delivery and Windows/Linux runtime remain unverified.

## User-requested Android 0.1.1 update (2026-11-17)

Android `versionName` is 0.1.1 and `versionCode` is 2. The existing production signing identity was used for the
user's requested in-place phone update. No functional source changed in this version-only follow-up.

- `:app:assembleRelease :app:lintRelease -Pdringg.native=true -Pdringg.fcm=true -Pdringg.localRelease=false
  -Pdringg.releaseSmoke=false`: exit 0. Log: `/private/tmp/dringg-android-0.1.1-release.log`. Lint retains the known
  ARM64-only ChromeOS ABI warning and has zero errors.
- Binary metadata verifies `org.dringg.phone`, 0.1.1/code 2, minSdk 26/target 37 and ARM64; the previous production
  APK has the same package and code 1. `apksigner verify --verbose --print-certs` succeeds for both APKs, and the
  certificate SHA256 matches exactly: `c7ccb01fdd71959a3a1d5c88ad3554b0d0af4613315dba4166508a9150d90e2a`.
- `zipalign -c -P 16 4` exits 0. Staged artifact:
  `build/releases/DringgPhone-0.1.1-arm64-v8a-release.apk`, 14,134,460 bytes, SHA256
  `18f6cda8d0ea60ce8796b06399187f0166bce489802efb1277ff7bbf9993b503`. Matching `.json` and `.apk.sha256`
  evidence files accompany it. Native SIP/Firebase and normal audio remain enabled; demo/null audio are disabled.

These checks establish APK update compatibility with the repository's previous production APK. Actual installation
on the user's phone was not performed; earlier functional/emulator evidence below keeps its stated scope. No push,
upload, publication or other application's version change was performed.

## Android startup and responsive dialer correction (2026-11-17)

The November 16 production APK reproduced “Engine failed” on the local Android 17/API 37 arm64 emulator with
16 KB pages. A locally debug-signed minified reproducer exposed `java.lang.VerifyError` in `NativeEngine.addAccount`:
ART found a monitor-held instruction without a catch-all handler. Release mapping traced the monitor to R8's
inlining of `PresenceRoutePolicy.recorded`. The successful core startup logs preceded class verification, explaining
the ready-core/failed-app contradiction. Concurrent set membership removes those monitor handlers while retaining
thread safety. No SIP core, TLS verification or audio policy changed.

Executed checks (successful commands exit 0):

- FCM and ordinary variants: `:core-logic:test :dringg:testDebugUnitTest :app:testDebugUnitTest` pass **222 + 26 + 124**
  JVM tests per variant, zero failures/skips. Four added JVM cases cover safe failure diagnostics and preparation
  failure before engine creation. Logs: `/private/tmp/dringg-android-final-validation.log` and
  `/private/tmp/dringg-android-no-fcm-regression.log`.
- Native debug/app-test APK assembly and app/binding lint pass. Release R8 assembly/lint uses only local debug signing
  with `-Pdringg.localRelease=true -Pdringg.releaseSmoke=true -Pdringg.native=true -Pdringg.fcm=true`; distribution
  keystore properties are not read. Lint has zero errors and the existing `ChromeOsAbiSupport` warning for ARM64-only
  packaging. No distribution-signed update is implied.
- `NativeStartupTest` passes against real JNI: system trust export, TLS/persistence capability, paused loopback account
  add/remove without credentials or registration, mapped NotFound, shutdown and a second creation, with scratch
  storage and serial native IO. Log: `/private/tmp/dringg-native-startup-final.log`. No provider/media call is involved.
- Eight `KeypadLayoutTest` cases exercise English/French at 320×480 and 360×640 with normal text, 320×480 with 200%
  text, and 640×360 landscape with 200% text. Every key, Add Account, backspace, disabled Call/reason and all five
  navigation actions remain reachable; tests check text and control bounds, including whitespace-only label wrapping.
  Combined device log: `/private/tmp/dringg-android-layout-startup-final.log`; final caption refinement passed all eight
  layout cases again in `/private/tmp/dringg-keypad-captions-final.log`. Logs/screenshots use synthetic fixtures
  without real account data.
- The independent `scripts/test-android-release-startup.py` black-box check passes two cold launches of the actual
  minified `.smoke` APK: engine ready, certificate-verified TLS, zero accounts. The final source was cold-started twice
  in French after earlier English checks passed. It injects no instrumentation keep
  rules and prints no diagnostics report. Result: `/private/tmp/dringg-android-release-startup.json`.

An initial layout-test compile failed from an invalid extension import and was corrected. The first device run's
text-bound checks caught a paragraph/node coordinate mismatch in centered navigation labels; explicit full-width
labels fixed it without weakening clipping checks. Screenshot review then led to a two-line label limit with
accessible icon-only navigation when larger text cannot fit. French navigation uses the shorter Récents/Réglages
captions while screen titles remain unchanged. Small portrait layouts scroll the entire dialer,
including the complete empty-account notice, instead of clipping the notice above a fixed keypad.

Only the local API 37 emulator was exercised. Android 11/API 30 physical-device startup and other Android versions,
real provider registration/calls, microphone/media, physical keyboard/IME, TalkBack and OEM lifecycle behavior remain
unverified by this follow-up. The optional Firebase module was included in the minified test, but the disposable
`.smoke` identity is not registered with Firebase; this is not push-delivery evidence. Existing production/debug
data was not cleared and no server, account enrollment, push send or distribution identity was used.

Local handoff APK: `build/releases/android-local/DringgPhone-0.1.0-local-arm64-v8a.apk` (14,134,464 bytes),
`org.dringg.phone.dev`, version `0.1.0-local`/code 1, minSdk 26/target 37, ARM64 only, real native SIP/Firebase,
demo/null audio disabled. `apksigner verify --verbose --print-certs` and `zipalign -c -P 16 4` exit 0; signer is the
local Android debug certificate. SHA256: `0236e4784ad87a7f3bfd06022a684a4266bf5da773db682faa44ab30ad301c4b`.
`verification.json` and `SHA256SUMS.txt` sit beside it. Build log: `/private/tmp/dringg-android-development-apk.log`.
The minified black-box runtime check uses the otherwise equivalent disposable `.smoke` identity to preserve existing
development data; the handoff APK is not a production-signed upgrade.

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

## Dedicated call window and full call controls — Tauri phase (2026-11-17)

All successful commands below exited 0. These results supersede earlier Tauri test counts for this call-controls
checkpoint and preserve historical checks above at their original scope.

| Executed check | Result | Scope |
|---|---|---|
| `pnpm --dir apps/tauri check` | 0 errors/warnings | Svelte 5 and strict TypeScript. |
| `pnpm --dir apps/tauri test` | 40/40 passed | Includes call controls, UI SDK agent actions, stale/error/duplicate transfer guards, keypad targeting, shared remote-hold/audio status, supervised phases, window-route isolation, safe close and native focus/visibility gating for missed indicators, plus existing regressions. |
| `pnpm --dir apps/tauri build` | Passed | Production frontend bundle; no native package or distribution-signing claim. |
| `pnpm --dir apps/tauri exec playwright test tests/browser/calls.spec.ts tests/browser/call-window-shell.spec.ts` | 6/6 passed | Mocked native IPC in Chrome: 320×480 light/dark call shell and controls, French incoming actions, contact/typed transfer, keyboard mute/keypad, hold/resume, audio selection, supervised complete/cancel. Tested transfer-dialog axe scan: zero violations. |
| `pnpm --dir apps/tauri exec playwright test` | 45/45 passed | Full mocked-IPC Chrome regression suite, including the six new call checks and existing compact dialer, modal, availability, hosted pairing, quit and simulated Windows-chrome coverage. This does not verify real Windows runtime. |
| `pnpm test:tauri:native` → `cargo test --locked` in `apps/tauri/src-tauri` | 41/41 passed | Native call-window transition policy and supervised consultation orchestration/recovery, existing IPC/persistence/migration/hosted regressions. Tests do not create an observed OS popup. |
| `pnpm test:tauri:native` → `cargo clippy --locked --all-targets -- -D warnings` | Passed | macOS native/shared linked code; repository wrapper selects Xcode/Rust and configured core archive. No other-OS runtime evidence. |
| `pnpm build:tauri --debug --bundles app` | Passed | Final normal arm64 development app at `build/tauri/debug/bundle/macos/Dringg Phone.app`, identifier `org.dringg.phone.tauri.dev`, name Dringg Phone; no QA environment. `codesign --verify --deep --strict` exits 0, Signature=adhoc with no TeamIdentifier. No distribution identity used. |
| `cargo test -p dringg-app-core --lib --quiet` in `apps/desktop` | 276/276 passed | Explicit-call DTMF focus/media checks and attended same-account/distinct-call validation alongside shared regressions. |
| `build/dev/core/tests/dringg_core_tests --test-case='sipp attended transfer:*' --no-skip` | Success/failure branches passed, 48 assertions | Actual loopback SIP REFER with escaped consultation Call-ID/tags and Require=replaces, NOTIFY outcome and call preservation; synthetic endpoints, no real provider or microphone media. |
| `ctest --test-dir build/dev -R transfer -E live -j 4 --output-on-failure` | 35/35 passed | Existing blind success/failure, authenticated/stale NOTIFY, attended wire fixture and cross-account API rejection. Core tests rebuilt with `cmake --build build/dev --target dringg_core_tests -j 6`; Homebrew SIPp is on PATH. |
| `cargo test -p dringg-sys --quiet` in `bindings/rust` | 6/6 passed | Additive C ABI checked against rebuilt `build/desktop/core-macos-aarch64` archive selected through `DRINGG_CORE_LIB_DIR`. |
| `cargo test -p dringg --test engine --quiet` in `bindings/rust` | 27/27 passed | Safe Rust engine binding and existing callback/lifecycle regressions against the same rebuilt archive. Expected panic-containment fixture output is not a suite failure. |
| `cargo clippy -p dringg-app-core -p dringg-app-engine --all-targets -- -D warnings` in `apps/desktop` | Passed | Strict lint of shared domain and native engine adapter. |

Browser screenshots are `apps/tauri/test-results/call-window*.png`. The root App's virtual CSS import is mocked only
in the shell unit harness because Vitest otherwise resolves it as raw Svelte; browser tests exercise actual styles.
The six focused browser checks also passed again after native-focus gating and shared call-status changes;
the final incoming/shortcut capability guards passed the 40-test frontend suite.
The initial browser server bind and native socket fixtures needed local sandbox escalation; their permitted reruns
passed. No secrets or real user fixtures were logged or stored in web storage.

An isolated macOS QA bundle with an alternate identity and local ad hoc signing compiled successfully. Native UI
automation stalled during application discovery and was interrupted before any account/call/SIPp workflow began.
It provided no popup/focus/close evidence and is a tooling limitation, not an observed application failure.
The temporary QA bundle/configuration were removed; the normal development package was rebuilt and signature-verified
as recorded above. No QA process, SIPp resource or account was left running.

Still unverified: actual native window popping/focus/hide/reopen, packaged provider transfer/replacement and media,
physical microphone/speaker behavior, full VoiceOver coverage and Windows/Linux runtime. Existing macOS/iOS/Android
applications were not changed during this initial Tauri phase; the SIP-core attended API is additive. No push, deployment,
publication or distribution signing was performed.


## Native macOS and GPUI desktop extension (2026-11-17)

The follow-up request adds the same call surface and transfer controls to native macOS and GPUI and rebuilds all
three desktop applications. Successful checks below exited 0; they have the fixture/platform scope stated here.

| Executed check | Result | Scope |
|---|---|---|
| `scripts/build-core-apple.sh` | macOS, iOS device and iOS Simulator slices rebuilt | Refreshed XCFramework header/static API; this is core compilation, not iOS UI or runtime verification. |
| `env -u DRINGG_IT_PASSWORD_1002 DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer swift test --filter 'testAttendedTransferRejectsUnknownAndIdenticalCalls'` in `bindings/swift` | 1/1 passed | Unknown/identical call-ID validation through the new Swift API, null audio and no provider credentials. |
| `env -u DRINGG_IT_PASSWORD_1002 DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer swift test` in `apps/apple-shared` | 377 scheduled: 370 passed, 7 live checks skipped | 365 core and 12 Apple-services cases. Ten new supervised cases cover account/answer/duplicate/recovery/dismissal/source-end/typed/contact/stale-DTMF behavior; fake counters prove core calls off main. Ephemeral test Keychain namespace was cleaned; no user credentials were read. |
| Native macOS `swift test` | 33 XCTest cases and 4 Swift Testing functions passed (5 parameterized case executions) | Includes real AppKit singleton creation/reuse, visible window, close hides without fake-engine hangup, reopen, pure new-call policy, navigation, localization and modifier-safe tone handling. Final run has no actor warnings. |
| `DRINGG_SIGN_IDENTITY=- pnpm build:macos` | Passed, release arm64 | `build/macos-app/DringgPhone.app`, identifier `org.dringg.phone`; attended C symbol confirmed in executable. |
| Native macOS `codesign --verify --deep --strict` | Passed | Signature is ad hoc, no TeamIdentifier; no distribution identity used. |
| `pnpm --dir apps/tauri test` | 40/40 passed | Existing call/agent/window/hosted/general UI regressions. |
| `pnpm --dir apps/tauri check` and `pnpm --dir apps/tauri build` | Passed, 0 type errors/warnings | Current production frontend. |
| `pnpm --dir apps/tauri exec playwright test` | 45/45 passed | Full mocked-IPC Chrome suite, including six call-window checks; not native Windows runtime. |
| `pnpm test:tauri:native` | 41/41 passed; strict all-target Clippy passed | Recompiled against the additive shared Rust supervision/window-policy changes. |
| `APPLE_SIGNING_IDENTITY=- pnpm build:tauri --bundles app` | Passed, release arm64 | `build/tauri/release/bundle/macos/Dringg Phone.app`, 27.46 MiB, identifier `org.dringg.phone.tauri.dev`; executable is 28,602,912 bytes. |
| Tauri release `codesign --verify --deep --strict` | Passed | Ad hoc signature, no TeamIdentifier, no normal application launch. |
| `cargo test -p dringg-app-core --lib --quiet` in `apps/desktop` | 282/282 passed | GPUI supervision and call-window policy additions plus existing shared regressions. |
| `cargo test -p dringg-app-ui --test ui --quiet` in `apps/desktop` | 65/65 passed | Test-platform call-window close/reopen/main-context, full call controls, contact/typed transfer, original-source ending during dial and pending-operation guards. This is not a real Windows/Linux desktop. |
| `cargo clippy -p dringg-app-core -p dringg-app-ui --all-targets -- -D warnings` in `apps/desktop` | Passed | GPUI and GUI-independent Rust sources, warnings denied. |
| `cargo test -p dringg-app-ui --test ui dedicated_call_controls_keep_tones_and_audio_in_the_call_window --quiet` in `apps/desktop` | 1/1 passed on final source | Synthetic shifted-`#` KeyDownEvent dispatch after the full suite; strict Clippy passed again. |
| `pnpm build:desktop` | Passed, optimized release arm64 | `build/desktop/release/dringg-desktop`, 36,567,088 bytes. macOS development executable, not a Windows/Linux build. |
| GPUI `codesign --verify --strict` | Passed | Linker ad hoc signature, no TeamIdentifier. |
| Final independent `file`, signature checks and `nm -gU` | Passed for all three executables | Each is Mach-O arm64, its local signature verifies (deep strict for `.app` bundles), and `_dg_call_transfer_attended` is linked. Symbol presence is not a live-call result. |

Native synthetic SwiftUI screenshots are `build/macos-call-window-tests/incoming.png` and `active.png`; the native
owner inspected them. They use fake calls, not production accounts. AppKit window fixture results demonstrate
construction/reuse/hide/reopen, not a bundled real-provider incoming-call/focus/media workflow.

All three current release artifacts are built: native SwiftUI `build/macos-app/DringgPhone.app`, GPUI
`build/desktop/release/dringg-desktop`, and Tauri `build/tauri/release/bundle/macos/Dringg Phone.app`. The normal
applications were not launched. GPUI shared behavior stayed unchanged after its 282-case checkpoint; only formatting
and UI code changed before the final executable. Its local Unix-socket test fixture needed permitted sandbox
escalation and used no real account.

The shared Swift suite ran serially. An earlier parallel attempt collided through baseline fixed UserDefaults test
suites; the final serial run is the recorded gate. Locale-helper discovery and stale-DTMF fixture expectations were
corrected before that run. No live-provider calls, normal application launches, private saved-account reads, push,
deployment, publication or distribution signing were performed for these checks. Current Windows/Linux GPUI runtime,
physical microphone/speaker behavior and full assistive-technology coverage remain unverified.

## Windows x64 release build follow-up (2026-11-17)

These are current-source cross-build/package checks from macOS. Successful commands below exited 0; they do not
execute either Windows application. Historical native-Windows and macOS receipts above retain their original scope.

| Executed check | Result | Scope |
|---|---|---|
| `python3 scripts/build-core-windows-cross.py` with static CRT inputs | Passed | Current `build/windows-cross/native-static/DringgCore.lib`: 1,747 AMD64 COFF members, all 37 public C ABI functions including `dg_call_transfer_attended`, `/MT` static CRT and a successful genuine PE smoke link. Archive SHA256 `71b112e04744fa7de53baf5f86bd155b878bfcc597c13e9e1aa88afcfb96a9b2`. |
| Microsoft FXC shader compilation and `validate_shaders` | 16/16 passed | Eight vertex/fragment pairs, Shader Model 4.1, 59,072 DXBC bytes from the pinned GPUI HLSL sources. Upstream `/T`, `/E`, `/Fh`, `/Vn` and `/O3` options match. This is shader-build evidence, not Windows GUI execution. |
| `python3 scripts/build-gpui-windows-shaders.py` | Passed, full reproduction | Rebuilt the pinned Ubuntu/Wine compiler image and regenerated all 16 FXC outputs. Binding SHA256 remained `92711a3bc73ae9d9e75f8218c70e0736f12acdfd3afca8d8b984f2117f8ad52f`; 59,072 shader bytes. Disposable FXC containers were removed. |
| `python3 scripts/build-gpui-windows-shaders.py --verify-only` | Passed | Revalidates cached source/compiler hashes, all sixteen DXBC/header/stage/profile inputs and exact generated binding checksum without downloading or launching the phone application. |
| `pnpm --dir apps/tauri check` and `pnpm --dir apps/tauri build` | Passed, 0 type errors/warnings | Current production frontend and embedded call-window assets. |
| `cargo-xwin check --locked --all-targets --target x86_64-pc-windows-msvc` in `apps/tauri/src-tauri` | Passed | Windows-specific Rust sources and test targets type-check; no Windows test execution. |
| `cargo-xwin clippy --locked --all-targets --target x86_64-pc-windows-msvc -- -D warnings` in `apps/tauri/src-tauri` | Passed | Strict Windows-target lint. |
| `pnpm --dir apps/tauri tauri build --runner cargo-xwin --target x86_64-pc-windows-msvc --config src-tauri/tauri.windows.conf.json --no-bundle` | Passed, optimized release | AMD64 Windows GUI executable; the static native archive and `+crt-static` are selected explicitly. Missing Microsoft CRT PDB references produced LNK4099 debug-information warnings, not unresolved symbols or a link failure. |
| `python3 scripts/verify-windows-standalone.py` | Passed | Only Windows system DLL imports; native SIP/media/storage and CRT are static. Portable file staged after validation. |
| `pnpm --dir apps/tauri tauri bundle --target x86_64-pc-windows-msvc --config src-tauri/tauri.windows.conf.json --ci --no-sign --no-binary-patching` | Passed | Standard NSIS installer; its 32-bit launcher carries the audited x64 application. NSIS/Tauri utility package hash validation completed. |
| `7zz` extraction and SHA256 comparison | Passed | Installer application is byte-identical to the portable EXE, with no application DLL payloads. Temporary extraction was removed. |
| `osslsigncode verify` inspection | No signature on either artifact, as expected | Both releases are unsigned; this is not an Authenticode verification pass. |
| `python3 scripts/build-gpui-windows-cross.py` | Passed, optimized release | Current-source private snapshot and checksum-pinned `gpui-pre-windows` 0.3.12 build-script-only override. The repository lockfile and installed Cargo cache are unchanged; the private lockfile changes only that crate's path/source record, with no dependency version changes. |
| GPUI final PE/import/shader audit | Passed | AMD64 GUI executable, 30 Windows system DLL imports, no application/VC/UCRT DLLs; all 16 exact FXC bytecode blobs found in the final EXE. Report records offsets and hashes. This is a link/package check, not Windows-target test execution. |

The commands use the existing README environment: `build/windows-tools/venv/bin` (`cargo-xwin` 0.23.1), Homebrew
LLVM/LLD and Rust on PATH, `XWIN_CACHE_DIR=build/windows-tools/xwin`, `XWIN_ARCH=x86_64`, an absolute
`DRINGG_CORE_LIB_DIR=build/windows-cross/native-static`, and `RUSTFLAGS='-C target-feature=+crt-static'`. The initial
installer attempt could not update the normal NSIS cache inside the sandbox; the permitted standard-bundler rerun
succeeded. No product source change was needed for Tauri. GPUI's release link likewise emitted nonfatal missing
Microsoft CRT PDB debug-information warnings; successful release compilation is not described as zero-warning.
The native compile-only layout receipt is `build/windows-cross/native-static/header-layout-verification.json` for
seven public structs; it is not a Windows-executed ABI probe.

| Staged artifact | Bytes | SHA256 |
|---|---:|---|
| `build/releases/windows-x64/DringgPhone-0.1.0.exe` | 26,334,720 | `e4ddbb2e66619f0fefa41139288736e2b5ea39d8d9cb2953f5b75bcea3151a3d` |
| `build/releases/windows-x64/DringgPhone-Tauri-0.1.0-x64-setup.exe` | 8,192,962 | `ddf74ddb541326f7de0d44f94a8ae9c187783b8f110461c2040a45106bd55335` |
| `build/releases/windows-x64/gpui/DringgPhone-GPUI-0.1.0-x64.exe` | 38,641,152 | `d1eb83b2127ac8379168678fea53ed3ff79ec6ba34d11b8bfba389d8762ab0bf` |

`verification.json`, `tauri-installer-verification.json` and `SHA256SUMS.txt` accompany the Tauri artifacts. WebView2
is an OS runtime requirement; the installer obtains its bootstrapper when absent. GPUI's `verification.json`,
`SHA256SUMS.txt` and `pe-inspection.txt` are in its `gpui/` subdirectory, and the source inventory/private-patch/lockfile
receipt is `build/windows-cross/gpui/build-inputs.json`. GPUI imports OS ICU (`icuuc.dll`), GDI+ and UI Automation,
not bundled application DLLs. [Microsoft documents ICU as an OS component since Windows 10 Creators Update 1703](https://learn.microsoft.com/en-us/windows/win32/intl/international-components-for-unicode--icu-),
with [GDI+](https://learn.microsoft.com/en-us/windows/win32/api/gdiplusinit/nf-gdiplusinit-gdiplusstartup) and
[UI Automation](https://learn.microsoft.com/en-us/windows/win32/winauto/uiauto-uiautomationoverview) also supplied by
Windows. This dependency information is not a tested minimum-Windows-version or GPU compatibility claim.

The genuine shader compiler is Microsoft FXC from `Microsoft.Windows.SDK.CPP` 10.0.26100.7175, with compiler/package
hashes recorded in `build/windows-tools/fxc/provenance.json`. It ran with its native Microsoft
`d3dcompiler_47.dll` under Wine 9 in an official Ubuntu 24.04 container with no network, read-only source/compiler
and root filesystem, and an ephemeral private Wine prefix. The generated binding SHA256 is
`92711a3bc73ae9d9e75f8218c70e0736f12acdfd3afca8d8b984f2117f8ad52f`; source/profile/blob receipts are in
`build/windows-cross/gpui-shaders/manifest.json`. Root independently matched both original HLSL hashes and all
sixteen stage/profile/container checks. No fabricated shader or installed Cargo-source modification is used.

Neither Windows phone executable nor the installer was executed. Real-provider calls, microphone/speaker,
popup/focus, accessibility, publication and distribution signing were not exercised or performed. The native
SwiftUI application is macOS-only.

## Transfer contact picker with number choice — native macOS and GPUI (2026-11-25)

All commands ran on macOS arm64 with `DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer`. Baseline runs of the
same suites before the change were green.

| Command | Result | Scope |
|---|---|---|
| `swift build` in `apps/apple-shared` | Passed | Shared Apple package. |
| `swift test` in `apps/apple-shared` | 370 XCTest in `DringgAppCoreTests` (7 live checks skipped), 12 in `DringgAppleServicesTests`, 38 Swift Testing: all passed | Includes the 11 new `TransferContactTests`: same-name grouping, search across fields, 64-person cap, single-number pick, number choice required in blind and supervised mode, mode switch keeping the target, supervised cancel/complete from a picked contact, typing after a pick, on-demand load, unreadable address book. Fake engine; no SIP traffic. Catalog completeness tests included. |
| `swift build` in `apps/macos` | Passed | Native app sources including the sheet. |
| `swift test` in `apps/macos` | 33 XCTest and 8 Swift Testing tests: all passed | Includes the macOS String Catalog key/translation checks and a runtime French lookup of the two-argument "N numbers" row (this caught a wrongly written catalog key, fixed before the final run). No test renders the transfer sheet. |
| `DRINGG_BUNDLE_ID=org.dringg.phone.dev apps/macos/Scripts/bundle.sh build/macos-app-dev` (`DRINGG_SIGN_IDENTITY` and `DRINGG_NOTARY_PROFILE` unset) | Passed | Universal `build/macos-app-dev/DringgPhone.app`, identifier `org.dringg.phone.dev`, Apple Development signature, `codesign --verify --strict` by the script. Not launched. |
| `cargo test --offline` in `apps/desktop` | Passed: core 287, engine 11 + 2, platform 54 (1 ignored) + 4, realtime 18, UI lib 16, headless GPUI 68 | 4 new core tests (grouping with a people limit, single-number pick, number choice for blind and supervised, typing after a pick) and 1 new headless UI test (`transfer_contact_with_several_numbers_asks_which_one_for_blind_and_supervised`). Test platform; no window, no SIP traffic. |
| `cargo clippy --offline --all-targets -- -D warnings` in `apps/desktop` | Passed | |

**Not executed / not verified:** launching either app; the transfer sheet's layout, the Contact and Number menus
(macOS) and the contact rows and number radio group (GPUI) on screen, in light/dark or French; VoiceOver; a real blind
or supervised transfer against a SIP provider; iOS (shares the model, has no transfer picker UI); Windows and Linux
builds of the GPUI change. The production bundle `build/macos-app` and `releases/` were not rebuilt or modified.

### Release of the transfer changes (2026-11-25, authorized by the user in the session)

| Step | Result |
|---|---|
| `cargo build --offline --release` in `apps/desktop`, then `node scripts/stage-releases.mjs --kind desktop` | `releases/DringgPhone-GPUI-0.1.0-macos-arm64`: 41,026,160 bytes, SHA-256 `aa924842afbd9d3e9f52648f8c95d87a0fc2d3072b345b87439354b565001694`, identical to `build/desktop/release/dringg-desktop`; Mach-O arm64, local signature verifies. Replaces the 2026-11-18 artifact of the same name. |
| `DRINGG_SIGN_IDENTITY=<Developer ID Application SHA-1> DRINGG_NOTARY_PROFILE=dringg-notary node scripts/run.mjs build:macos` | Exit 0. Notary submission `55527e83-b419-4f5c-b3a5-c8cef2c7340e`: `Accepted`; ticket stapled. `build/macos-app/DringgPhone.app` and `releases/DringgPhone.app` are identical (`diff -r`): `org.dringg.phone`, fat x86_64 + arm64, hardened runtime, secure timestamp 25 Nov 2026 16:47:24, strict deep verification passes, `stapler validate` succeeds, `spctl -a -vv -t exec` reports `accepted`, `source=Notarized Developer ID`. Replaces the notarized build of 16:06 the same day. |
| `releases/DringgPhone-native-macos-universal.zip` regenerated with `ditto` and staged through `stageFiles` | 11,703,878 bytes, SHA-256 `d023a68444c7bf14c257d0092f63bc1469a0555fd69c65daf8b72e60b94e9d21` (matches `SHA256SUMS.txt`). Unzipped tree identical to the bundle; its ticket validates and `spctl` accepts it. |

Not done: neither released app was launched, so the transfer sheet layout and live blind/supervised transfers remain
unverified in the released builds too. Windows and Linux GPUI artifacts, the Tauri, iOS and Android artifacts and
`releases/verification.json` were not rebuilt and predate this change. Nothing was published, pushed or committed.

## MyGo continuation validation (2026-11-26)

All executed checks below ran on macOS arm64. No GUI executable, real SIP provider, hosted gateway or production credential store was used. Source changes are local and reviewed; no distribution signing, packaging or publication was performed.

| Command / check | Executed result and scope |
|---|---|
| From `apps/desktop-mygo`: `env -u DRINGG_IT_SERVER GOCACHE="$PWD/.local/go-build" make check` | **Passed, exit 0.** Build, vet, module verification/tidy diff, no-web guards, non-short tests, then build/vet/test-binary compilation for windows/amd64, windows/arm64, linux/amd64, linux/arm64. Log: `../apps/desktop-mygo/.local/resume-check.log`. Windows/Linux code was not executed. |
| Full non-short test stage | Passed, including `internal/app` 20.436 s, `internal/dgcore` 116.526 s (100 create/destroy cycles), `internal/engine` 12.195 s, `internal/ui/shell` 11.972 s, `internal/ui/uitest` 28.545 s. Environment-gated live tests were skipped; the live-server environment variable was explicitly removed. |
| Isolated real-engine and application lifecycle | Passed outside the filesystem sandbox: engine end-to-end 1.267 s; two application lifetimes 2.389 s. Null audio, TLS disabled, temporary data, local `127.0.0.1:1` connection refusal only. Inside the sandbox, PJSIP initialization failed with `PJMEDIA_EAUD_INIT`; the same tests passed outside it. |
| `go test -count=3 ./internal/platform/attention` through the environment wrapper | Passed, 1.093 s, including the two formerly questioned tests. Fake windows; no real focus/attention claim. |
| Final tests-only hardening | `TestMainWindowCreationFailureShutsDown` passed independently (0.124 s) after strengthening it to observe Quitting/OnExit without requesting shutdown. The TLS source guard skips only module `.local` artifacts; actual source and dgcore TLS checks remain intact. These tests-only edits followed the full test stage; production source was unchanged. |
| Headless PNG inspection | Root and reviewer viewed popup EN/light and FR/dark at 380x148; root viewed compact audio FR 320x480 and four calls FR 360x700. Reviewer also viewed medium/dark and wide audio. Regenerated FR/EN, light/dark snapshots cover 320/360/480/760/1040. Representative paths: `../apps/desktop-mygo/.local/snapshots/incoming-panel-fr-dark-true.png`, `calls-audio-fr-320x480.png`, `four-calls-compact-audio-360x700.png`. Below-fold speaker controls scroll; hang-up stays pinned. |
| Parity traceability | Regenerated by `python3 scripts/parity-merge.py --check-gaps`; all 1,314 rows and every flagged row reconcile. Final `--check` and whitespace check recorded at handoff. |

Additional race checks: `CGO_ENABLED=1 go test -race -short -count=1 -timeout 8m ./internal/app ./internal/ui/shell ./internal/ui/calls ./internal/ui/uitest ./internal/kit` passed app (19.883 s), shell (175.456 s), calls (171.994 s) and uitest (385.252 s). The full kit suite **timed out after 8 minutes**, during existing `TestFocusIndicatorIsKeyboardOnly`; no data-race warning was emitted before termination. Full kit under `-race` is therefore not verified. Its complete ordinary suite passed in `make check` (57.534 s).

The changed kit components were then checked directly with `-race -short -count=1 -timeout 3m -run '^(TestIncomingPopupShortcutsAreGuardedAndShareTheCardLatch|TestCallBarCanOmitMuteForAHeldCall)$' ./internal/kit`: **passed, 1.345 s**. The final strengthened shutdown/TLS-guard tests also passed together under `-race` (1.309 s). Logs: `../apps/desktop-mygo/.local/resume-race.log` and `resume-race-kit-targeted.log`. No source change was made to bypass the kit timeout.

Unverified: real-window popup/focus/close and assistive technology; Windows/Linux runtime integrations; physical microphone/speaker/ringtone; real-provider registration/calls/transfers. The implementation limits from this earlier checkpoint are resolved in the later shared-placement/transfer/native-autopilot checkpoint. UI-017 intentionally redacts the native diagnostic detail and awaits acceptance of that difference. See `../apps/desktop-mygo/docs/parity-gaps.md` for owner decisions.

## Shared placement, transfer and native autopilot validation (2026-11-26)

This checkpoint supersedes the earlier UI-085/UI-136 partial and UI-257/UI-260 missing-implementation notes. All executions were on macOS arm64. The native widget proofs use actual MyGo windowHost/surface.Conn dispatch over a drawing surface in memory and a fake SIP engine; no OS window, live provider, hosted service or real credential store was used.

| Executed command/check | Result and scope |
|---|---|
| `env -u DRINGG_IT_SERVER GOCACHE="$PWD/.local/go-build" make check` in `apps/desktop-mygo` | **Passed, exit 0.** Root and nested bridge build/vet/module checks, no-web checks, bridge default/`mygo_noinspector` tests, all non-short root tests, Windows/Linux amd64/arm64 build/vet/test-binary compilation. Log `.local/native-autopilot-check.log`. Real-core tests required execution outside the filesystem sandbox for audio initialization, as established above. |
| Full non-short test stage | Root 37.307 s, app 21.057 s, automation 0.400 s, intents 0.089 s, dgcore 116.631 s (100 cycles), engine 12.403 s, kit 63.254 s, Calls 14.361 s, Settings 25.182 s, shell 14.136 s, uitest 32.772 s: passed. Live SIP tests were environment-gated/skipped. |
| Focused production native-host integration | `go test -count=1 -v -run '^TestNativeAutopilotDrivesTheFiveMountedScreens$' .`: passed 0.391 s. EN/one existing account and FR/four exercise segmented/dropdown selection and scroll reveal; baseline rows unchanged, own account selected, actual fields/SRTP/password delivered, call ended and own account deleted through widgets. Reviewer repeated both flows three times (0.526 s). |
| Shared/transfer independent suites | Shared guard: Dial/Contacts/History/shell/uitest passed. Transfer: Calls 7.860 s, shell 8.367 s, uitest 23.397 s, kit 49.630 s; final transfer rerun 3.193 s. Logs `.local/dial-guard-validation.log`, `.local/transfer-independent-review.log`. |
| Focus PNG inspection | Root/reviewer viewed `.local/snapshots/transfer-dialog-compact-en.png` and `transfer-dialog-wide-fr-dark.png`. Destination focus visible, controls readable, no layout regression. Role/focus tests cover Cancel/Escape/success, keyboard/row/microphone openers, disabled/ended/dismissed fallback, incoming priority, layout change and teardown. |
| Targeted `-race -short -count=1` checks | Passed: root/native scenarios 2.709 s, automation 1.466 s, app 2.872 s, shell 2.971 s, Calls 69.363 s, uitest 29.811 s, kit native probes 1.310 s. Regex selected the new native/runner/shared/transfer paths; the intents package had no matching tests in this invocation. Log `.local/native-autopilot-race.log`. |
| Strict-profile and bridge race checks | Separate strict-profile test passed under `-race` (1.076 s); `make bridge-race` passed (1.238 s). The strict test proves normal fallback remains available while constrained requests never use another registered account. |
| Final no-web guard-only delta | Package-wide internal-surface awareness added after the initial guard stage. Complete `internal/noweb` suite passed 24.190 s; `scripts/check-no-web.sh` passed all dependency/source scans. Logs `.local/native-guard-validation.log`, `.local/native-guard-script.log`. This closes cross-file/OS bypasses and keeps external test packages independent. No app/runtime source changed after its stable signal. |
| Stripped build | `go build -tags mygo_noinspector ./...` passed; bridge tests verify explicit unavailable failure in that mode, with no API-only fallback. |

The SDK cache was not edited; the bridge is a locally authored compatibility module pinned to the existing checksummed MyGo v0.10.0 dependency documented in ADR 0017. Main-window replacement, wrong-focus secret refusal, disabled/clipped/zoom targets, canceled queued input and closed-target revocation are covered. Startup restoration and delayed-save cleanup are fenced; strict call ownership remains captured after run exit/profile removal/registration loss. Passwords, driver error text and field values do not enter diagnostics/probes.

Final parity: **995 tested, 196 ported, 75 gaps, 48 n/a, 0 todo**. UI-259 remains a documented own-resource cleanup divergence. This evidence does not verify real desktop focus/compositor/accessibility, hardware audio, live-provider calls or Windows/Linux execution. The prior full-kit `-race` timeout remains historical; this checkpoint ran the changed paths under race detection and the complete kit without instrumentation. No distribution signing, publishing, deployment or packaging was performed.

## Remaining MyGo ported-row headless audit (2026-11-26)

All **196** prior ported rows were reviewed against the Rust source, Go implementation and executed tests. **106** gained complete-row evidence. Generated inventory: **1,101 tested, 90 ported, 75 gaps, 48 n/a, 0 todo**. The 90 ported rows include **48 unaccepted divergences** (26 retained, 22 pre-existing differences newly made explicit), leaving **42 ordinary partial/unverified rows**. The gap total still includes 25 proposals. These subsets are not added to totals. No proposal/divergence was accepted.

| Executed check | Result and limits |
|---|---|
| `env -u DRINGG_IT_SERVER GOCACHE="$PWD/.local/go-build" make check` from `apps/desktop-mygo` | **Passed, exit 0**, `.local/parity-remaining-check.log`: root/nested-module build, vet, offline module checks, no-web guards, bridge default/stripped tests, all non-short tests and Windows/Linux amd64/arm64 compilation. This checkpoint precedes the separate direct-SIP recovery change. |
| Non-short package tests | Passed, including root/native production mount 37.771 s, app 21.641 s, intents 0.178 s, core/store 1.479 s, dgcore 116.511 s (100 cycles), engine 12.203 s, kit 61.987 s, Calls 15.850 s, Settings 26.703 s, shell 14.321 s and uitest 33.321 s. Live provider tests remained gated and skipped. Null-audio core tests ran outside the filesystem sandbox as established above. |
| Core/platform/engine/realtime batch | Targeted new tests repeated three times, complete affected short suites and vet passed. Engine 12.129 s (final helper follow-up 12.113 s), instance 13.740 s, realtime 0.361 s. `.local/parity-core-platform-validation.log`. Only loopback TLS service doubles; no hosted/provider access. |
| Application/preferences/contacts batch | Full affected short suites passed: app 19.141 s, store 1.032 s, contacts 0.354 s; final targeted app 0.738 s and race 2.269 s. Root native widget scenario 0.446 s. `.local/parity-app-validation.log`. |
| Screen/kit/theme batch | Full affected suites passed: Calls 11.094 s, Contacts 7.507 s, Dial 1.593 s, History 6.428 s, Settings 20.029 s, shell 10.293 s, uitest 27.067 s, kit 65.131 s, theme 0.111 s, i18n 0.106 s. `.local/parity-screens-validation.log`. Actual disabled-select pixels and EN/FR compact master PNGs inspected. |
| Final semantic/assertion follow-up | Presence/nonpresence pump filter, scoped speaker/empty Status roles, queued-transfer and post-End assertions passed. Full app 19.022 s, Calls 9.195 s, uitest 21.826 s; focused app/contacts race 1.270/1.588 s. `.local/parity-screens-followup.log` and `parity-screens-followup-race.log`. The toolkit has no Form role; UI-224 remains an explicit difference. |
| Targeted screen race | Passed Calls 7.561 s, Contacts 1.666 s, Settings 5.188 s, kit 1.417 s in `.local/parity-screens-race.log`. Full-kit race remains unverified after the historical timeout; no bypass was added. |
| Independent review | Separate authors reviewed application/store/contacts, engine/network/core/platform and transfer changes. Trace identity/order and blocked-test cleanup were strengthened; generic kit Cancel naming compatibility was retained via optional CancelAccessLabel. Final selected tests passed in `.local/parity-app-independent-review.log`, `parity-engine-independent-review.log` and `parity-realtime-independent-review.log`. |
| Traceability | Every baseline row appears in the audit artifacts; every new tested row cites a full ID in executed test source and all referenced test functions resolve to their packages. `python3 scripts/parity-merge.py` followed by `--check --check-gaps` passed for all 1,314 rows and every flagged ID. |

New tests exercise suppression retirement, never-started shutdown, a source changing during Hold/MakeCall, injected-clock blocking intents, context-specific icon ownership, exact command method/arguments/status/error/acknowledgement, enrollment identity failure, maintenance flags and both realtime loops, authorization-first notification FIFO, menu data and clock-jump replacement, Linux file mapping/error/minimum metric, app startup/preferences/tray/notification/ringtone/DNS wiring, and screen state/actions/keyboard/accessibility. Feasible live-harness gate/password-failure/wait-timeout helpers run without starting an engine; they do not execute a live scenario.

Three Rust inventory descriptions were corrected after reading the actual source: DNS remains independent of the no-OS gate (UI-003), reconciliation hangs up the consultation rather than an already-ended source (UI-132), and URL-handler status is cached/refreshed on General entry or explicit refresh (PLAT-058).

Remaining obligations are listed individually in `../apps/desktop-mygo/docs/parity-remaining.md`. Fake adapter forwarding does not establish native call limits/focus/media/REFER/network timers, and fixtures do not verify Linux kernel or Windows integrations. Real GUI/accessibility, physical audio, live SIP/provider workflows, real credential stores and Windows/Linux execution remain unverified. Existing apps and unrelated local edits were preserved; no publishing, deployment or distribution signing was performed.

## Direct SIP peer-withdrawal recovery validation (2026-11-26)

This is a separate local source continuation after the 196-row audit. The user confirmed direct SIP on `centrex.weaccess.pro`, the new Go/MyGo PC app and Android/phone; toggling the remaining PC account off/on restored incoming calls. No provider exchange was captured or executed. Source inspection established that master changes only rediscovered routes and that unchanged-master peer withdrawal had no recovery signal. ADR 0018 describes the negotiated account-scoped extension and its rollout limits.

| Executed command/check | Result and scope |
|---|---|
| Final `env -u DRINGG_IT_SERVER GOCACHE="$PWD/.local/go-build" make check` from `apps/desktop-mygo` | **Passed, exit 0**, `.local/direct-recovery-final-check.log`. All root/nested build/vet/module/no-web/default+stripped tests, non-short suites and Windows/Linux amd64/arm64 build/vet/test-binary compilation. This includes the final scoped Calls roles and recovery coordinator. Windows/Linux remain compile-only. |
| Final non-short Go results | Passed root/native mount 33.648 s, app 21.695 s, dgcore 116.769 s (100 cycles), engine 12.318 s, realtime 0.495 s, kit 57.906 s, Calls 13.398 s, Settings 22.059 s, shell 12.034 s, uitest 29.105 s. Live SIP/provider cases remained gated/skipped. |
| Go recovery focused/full affected/race | Targeted tests repeated three times; full affected short app 19.345 s and realtime 0.338 s passed; focused `-race` app 1.935 s and realtime 1.141 s passed. `.local/direct-recovery-go-validation.log`. |
| Independent Go recovery review/execution | Source/lock/ownership/routing review passed after stale-owner cancellation and current route-generation fences were added. Independent repeated tests passed app 0.853 s and realtime 0.112 s; race passed app 2.032 s and realtime 1.236 s. `.local/direct-recovery-go-independent-review.log` and `direct-recovery-go-independent-race.log`. |
| Server `/private/tmp/dringg-direct-recovery-tests/bin/python -m unittest discover -v` | **233 tests passed**, final 9.344 s, including 13 new direct-recovery model/loopback HTTP tests. `.local/direct-recovery-server-validation.log`. Repository-pinned cryptography installed only in an isolated temporary interpreter; no dependency manifest/runtime image changed. |
| Independent server regression rerun | `python -m unittest -v tests.test_direct_registration_recovery`: **13 passed**, 0.233 s, `.local/direct-recovery-server-review.log`. Uses temporary encrypted DB/key fixtures and HTTP on 127.0.0.1 only. Wrong-key schema8 opening leaves both marker and epoch-table absence unchanged; valid-key schema9 migration/persistence succeeds. |
| Android focused tests | **12 passed**: 8 controller regressions (9.461 s) and 4 actual HTTP/parser tests (0.066 s) over an in-memory HttpsURLConnection. The public constructor retains origin/default-TLS validation, deadlines and response/request bounds. `.local/android-direct-recovery-targeted.log`. |
| Android JVM suites | **447 passed**: core 223, binding 27 and app 197. App tests executed after the legacy master-request regression fix; core/binding test tasks were explicitly rerun rather than represented as fresh execution from cached reports. Exact Gradle commands and environment are in `.local/android-direct-recovery-commands.log`; outputs in `android-direct-recovery-validation.log` and `android-direct-recovery-forced-core-binding.log`. No emulator/device/native SIP library was executed. |
| Android lint/compilation after catalog pin | **Passed**, final 29 s, 0 errors and one pre-existing ChromeOsAbiSupport warning for the existing ARM64-only configuration. `.local/android-direct-recovery-final-lint.log`. The new test-only JSON dependency uses the existing version catalogue; its initial new catalog warning was removed. Production Kotlin compiled; cached compile dependencies are distinguished from the explicitly executed JVM tests. |

The new server regressions cover both withdrawal directions with unchanged or changed master, one account's isolation from another, repeated withdrawal/ready-only/lease/master suppression, old-client payload compatibility, strict header/body authorization, held sync, concurrent withdrawals, migration and integer exhaustion. Only explicit enabled direct withdrawal/removal/revocation advances the epoch; hosted/native SIP routing is not changed by the server.

Client tests establish a baseline even for an initial nonzero epoch, allow one exact-account renewal on a later epoch, and reject unknown/malformed epochs. New epochs require successful current route/group reconciliation and a fresh self-master observation before queued dispatch. They cover disabled/edited/deleted/hosted/reserved/native-replaced accounts, recycled IDs and rapid disable/re-enable, offline/disconnected/expired authority, lost ownership, live-call/busy deferral, failed route reconciliation and synchronous registration callbacks without loops. Recovery never uses remove/re-add, SaveAccount, Enabled mutation or global NetworkChange/re-INVITE. Store identity listeners only record metadata/wake work; native calls run on the existing serial queue. Independent server/Go/Android source reviews found no remaining blocker.

The JSON JVM dependency is test-only; production Android still uses platform JSON. No production credential store, GUI executable, physical device, SIP provider or deployed hosted API was used. No successful live WeAccess recovery, provider Contact semantics or UNREGISTER/REGISTER packet ordering is established. Backend schema9 and updated Go/MyGo/Android clients remain local; deployment/client rollout is required. Existing Swift/Rust/Tauri clients retain their original payload and are not claimed to implement this recovery. No push, deployment, publishing or distribution signing was performed.

Parity remains **1,101 tested, 90 ported (48 unaccepted divergences), 75 gaps (25 proposals), 48 n/a, 0 todo**. RT-025 documents the requested wire extension and cites its strictness tests; the 106 promotions from the 196-row baseline are unchanged. `parity-merge.py --check --check-gaps` reconciles all 1,314 rows and every flagged ID.

## MyGo self-update flow (2026-11-30)

Requested: an auto updater in the Go/MyGo app on MyGo's updater with the app's own native interface (no update window of the
toolkit). Source: `apps/desktop-mygo/internal/platform/selfupdate`, `updates.go`, `internal/ui/settings/updates.go`.

| Command (from `apps/desktop-mygo`, macOS arm64) | Result |
| --- | --- |
| `make check` | First run: everything passed up to `test`, where the new string table failed `TestEveryKeyHasBothLanguages` (one label identical in both languages); `cross` did not run. Log `.local/check-updates.log`. The label was fixed. |
| `./scripts/env.sh env DRINGG_REQUIRE_CORE=1 CGO_ENABLED=0 go test -count=1 ./internal/ui/settings . ./internal/platform/selfupdate` after the fix | **Passed** (the three packages the fix and the feature touch). |
| `./scripts/env.sh go test -count=20 -race ./internal/platform/selfupdate` | **Passed**. |
| `make cross` after the fix | **Passed, exit 0**, `.local/cross-updates.log`: Windows/Linux amd64/arm64 build, vet and test binaries, compile-only. |
| Final `env -u DRINGG_IT_SERVER make check`, re-run on the finished code (restart arguments, notes as lines, width/appearance tests) | **Passed, exit 0**, `.local/check-updates-final.log`: root/nested build, vet, offline module checks, no-web guards, bridge tests, all non-short tests and the Windows/Linux compile-only checks. |

`TestUpdatesSectionAtEveryWidthAndAppearance` rendered five phases at 360, 760 and 1040 DIPs, light and dark, English and French (20 PNGs in `.local/snapshots/updates/`); four were looked at (available en/1040 light, available fr/360 light, installed en/360 dark, failed fr/760 dark): no overflow or clipped control. The other sixteen were asserted by geometry only.

`scripts/parity-merge.py --check` reports `docs/parity.md` out of date with the status TSVs; neither was changed here (the feature has no parity row), so that state predates this change and was left alone.

Not executed: any real update check, download, signature verification, bundle swap or
relaunch; the packaged app; Windows and Linux. No release configuration, key, signing, publishing or deployment was touched.

## MyGo self-update release files (2026-11-30)

The owner chose GitHub releases. `gh repo view keytrap-x86/DringgPhone --json visibility` reports `PRIVATE`: its releases cannot be the feed of installed copies, so no feed was configured and `mygo.release.json` is unchanged. Added: `internal/updatefiles`, `cmd/updatefiles`, `scripts/update-files-macos-release.sh`, `scripts/check-update-files.sh`; changed: `package-macos-release.sh` (the signing key never reaches `mygo build`), `verify-production-metadata.py` (feed and key in the relink proof).

| Command (from `apps/desktop-mygo`, macOS arm64) | Result |
| --- | --- |
| `./scripts/env.sh go test -count=1 ./internal/updatefiles` | **Passed**: archive layout, modes, links, manifest, signature, refusals (wrong key, unsafe links, existing files, invalid profile), no key in errors. Throwaway keys generated in the test. |
| `make check-update-files` | **Passed**: an unchanged copy of MyGo v0.10.0's `internal/update` source decoded the manifest, verified the signature and extracted the archive of a fake bundle with identical contents, modes and links. A first attempt through `go test -overlay` was refused by Go (no overlay inside the module cache); the copy is compared with the cache byte for byte before the test. |
| `env -u DRINGG_IT_SERVER make check` | **Passed, exit 0**, `.local/check-updatefiles.log`, including the new `check-update-files` step. Windows/Linux compile-only. |
| Dry run in the session scratch folder: the first steps of `package-macos-release.sh` by hand with the release profile plus `updates` (a throwaway public key, `example-owner/example-releases`), `mygo build -sign -` without the signing key | **Passed**: built; `mygo build` warned "Not signing an update" and wrote no archive, manifest or delta. |
| Same dry run: core library added, ad hoc signature, `verify-production-metadata.py` | **Passed** (13 sections identical) with `packageUpdateFeed` = `https://github.com/example-owner/example-releases/releases/latest/download/update-darwin-arm64.json` and the key in the relink, so the feed computed by the script is the one MyGo links. It first failed for a reason unrelated to this change: the script relinks with `GOSUMDB=off`, and the machine's Go is 1.26.4, so the switch to the cached 1.27.4 toolchain was refused ("checksum database disabled"). It passed with the cached 1.27.4 toolchain's `bin` first on `PATH`. The script was not changed for this; a real finalize on this machine will meet the same refusal. |
| Same dry run: `go run ./cmd/updatefiles` on the assembled bundle with the throwaway key, `-verify`, `tar -xzpf`, tree comparison, `codesign --verify --deep --strict` on the extracted copy | **Passed**: 13,567,917-byte archive, manifest URL `.../releases/download/v0.1.0/dringgphone-mygo-0.1.0-darwin-arm64.tar.gz`, 19 entries identical, ad hoc signature valid after extraction. |

Not executed: `update-files-macos-release.sh` itself (it requires a finalized Developer ID build with `updates` in its frozen profile; only its parts ran in the dry run, without stapler and Gatekeeper); an amd64 dry run; any real key; any upload, release, tag or repository change; an update of an installed copy. The throwaway private key was deleted after the run. No Developer ID signing or notarization was performed.

After the owner's explicit instruction, `gh repo edit keytrap-x86/DringgPhone --visibility public --accept-visibility-change-consequences` was run on 2026-11-30; `gh repo view --json visibility` then reported `PUBLIC`. Before it, a pattern scan of all 190 commits (key and certificate file types, private-key blocks, GitHub/AWS/Google/Slack/Stripe token shapes) found only a test TLS anchor and dummy strings in a Swift test; no dedicated secret scanner was available, so the scan is not exhaustive. Nothing was pushed, tagged or released, and the release profile is still unchanged (no public update key yet).

After the owner ran `go tool mygo keygen` (2026-11-30), only `mygo-update.pub` was read and `updates` (public key, `keytrap-x86/DringgPhone`) was added to `mygo.release.json`; the secret key file was not read. Executed: `update_metadata` of `verify-production-metadata.py` on the real profile gives `https://github.com/keytrap-x86/DringgPhone/releases/latest/download/update-darwin-{arm64,amd64}.json`; `go test -count=1 . ./internal/updatefiles ./internal/app` passed (the root package pins the release profile); the new `release-windows.ps1` snippet, run alone with PowerShell 7 on macOS, wrote a profile equal to the original minus `updates`, same key order, no BOM, and the whole script parses. Not executed: `make check` as a whole after this change, `release-windows.ps1` on Windows, a production build with the configured profile, and `update-files-macos-release.sh`.

## Go/MyGo 0.2.0 production macOS build with update files (2026-11-30)

Requested: the first updatable macOS release and a Windows release. Version set to 0.2.0 (owner's choice) in `mygo.json`, `mygo.release.json` and the pinning test. Output: `build/desktop-mygo/dist/production-0.2.0-20261130/`. Signing and notarization used the standing authorization (`Developer ID Application: Eugene BALL (5547MCNU8G)`, keychain profile `dringg-notary`). Nothing was uploaded, tagged or published; no app was launched or installed.

| Step (from `apps/desktop-mygo`) | Result |
| --- | --- |
| `env -u DRINGG_IT_SERVER make check` on the 0.2.0 source | **Passed, exit 0**, `.local/check-0.2.0.log`. |
| `scripts/package-macos-release.sh arm64` and `amd64` (Intel core from `core-macos-x86_64-direct-recovery-20261126T2322Z`) | **Passed**: built, Developer ID signed with hardened runtime and timestamp, submitted (`c6350cf2-24c9-485d-b295-b2ef7658d399`, `3cf76f75-6966-4d9c-acea-e61a1e10779a`). `mygo build` wrote no update files. |
| `scripts/finalize-macos-release.sh arm64` and `amd64` | First poll: pending (exit 75). Second: **Accepted**; stapled, `stapler validate`, strict `codesign`, Gatekeeper ("accepted, source=Notarized Developer ID") on the bundle and on the copy extracted from the ZIP, identical bytes and modes. Metadata proof: 13 sections identical with `packageVersion` 0.2.0, feed `https://github.com/keytrap-x86/DringgPhone/releases/latest/download/update-darwin-<arch>.json` and the profile's public key. Run with the cached Go 1.27.4 toolchain first on `PATH` (the relink is refused otherwise on this Mac, see the earlier entry). |
| ZIPs | `dringgphone-mygo-0.2.0-macos-arm64-release.zip`, 13,326,603 bytes, SHA256 `0a7c5592756e6ff7e056accd0c30584fd6b0d175d40a7020c3573ea4cbf8389b`; `dringgphone-mygo-0.2.0-macos-x86_64-release.zip`, 14,063,591 bytes, SHA256 `21f69195c30169669adb721228d3b02de57a1f569e43b2d6da26a4eeae408922`. |
| `scripts/update-files-macos-release.sh arm64` and `amd64` with `DRINGG_UPDATE_KEY_FILE` (first complete runs of this script) | **Passed**: `updates-arm64/dringgphone-mygo-0.2.0-darwin-arm64.tar.gz` (13,579,211 bytes, SHA256 `3fca87ffb6e0a3110b4273875779c51acd00f9ffe3e39f55da32ba079d1e5508`) and `updates-amd64/dringgphone-mygo-0.2.0-darwin-amd64.tar.gz` (14,220,607 bytes, SHA256 `e4b28ed14567af7d436bd9221f08e834727baa18ac8a313a7215ec682540cd3c`), each with its `update-darwin-<arch>.json`. Signature verified with the public key alone; extracted bundle identical to the delivered one; `codesign`, `stapler validate` and Gatekeeper pass on the extracted copy (`UPDATE-VALIDATION-<arch>.json`). Manifest URLs point at the `v0.2.0` release. |
| Secret key hygiene | The signing tool read the key from its file; 130 logs and receipts of the release folder were scanned by a script for the key's text: none contains it. |

Not executed: the packaged-core headless fixtures and the independent archive validation that accompanied 0.1.0; any launch, install or real update check of 0.2.0; Intel hardware. **Windows release: not built.** `release-windows.ps1` needs a Windows host with MSVC; this session runs on macOS and has no connection to one. The 0.2.0 source it needs is not committed or pushed yet.

On the owner's explicit instruction the release `v0.2.0` was published on 2026-11-30 (https://github.com/keytrap-x86/DringgPhone/releases/tag/v0.2.0, target `945d897`, latest, not a prerelease): created as a draft with the two ZIPs, the two update archives and the two manifests, then published in one step. Verified afterwards without credentials: `releases/latest/download/update-darwin-{arm64,amd64}.json` are identical to the local manifests; the archives downloaded from the manifests' URLs have the local SHA-256 digests; `cmd/updatefiles -verify` accepts the downloaded arm64 pair with the profile's public key. Not executed: an update check from an installed 0.2.0 (owner-operated). No Windows file is in the release.

## MyGo Windows updater: installer and update files (2026-12-01)

Requested: the updater in the Windows release. Owner decisions: MyGo's per-user installer as the updatable form; update files signed on the Windows PC. Changed: `scripts/release-windows.ps1` (key required, installer on, `urlSchemes` left out of the Windows profile, update files verified and copied), `updates.go` (`installedCopy`: on Windows only the installed copy updates).

| Command (macOS arm64, from `apps/desktop-mygo`) | Result |
| --- | --- |
| `go test -run 'TestInstalledCopy|TestFinishExit|TestRestart|TestRelaunch' .` | **Passed**. |
| `GOOS=windows` (amd64, arm64) and `GOOS=linux` `go build .` | **Passed**, compile-only. |
| Cross dry run in the scratch folder: the release profile without `urlSchemes`, a throwaway key pair, `mygo build -platform windows/amd64 -skip-dmg -skip-notarize -skip-installer` (cgo off, not the static release link) | **Passed**: `DringgPhone.exe`, `.mygo-files` (`DringgPhone.exe`, `icon.png`, `sounds`), `dringgphone-mygo-0.2.0-windows-amd64.tar.gz` (10,600,861 bytes), `update-windows-amd64.json` with URL `.../releases/download/v0.2.0/dringgphone-mygo-0.2.0-windows-amd64.tar.gz`; "No delta updates: no version is published yet". |
| `go run ./cmd/updatefiles -verify -target windows-amd64` on those files | **Passed**: the repository's verifier accepts MyGo's own Windows archive and manifest. |
| The script's archive-check block, run alone with PowerShell 7 against that stage (stand-ins for `Get-Sha256`) | **Passed**; a changed file and an extra file are refused. |
| The script's profile snippet with PowerShell 7 | **Passed**: only `urlSchemes` removed, `updates` kept. Whole script: 0 parse errors. |
| The same dry run WITH the installer | **Failed locally**: Homebrew `makensis` 3.12 aborts with `std::bad_alloc`. The installer step has therefore never been executed anywhere. |

Not executed: `release-windows.ps1` on Windows (the static link, NSIS, the installer, the copies and receipts); an install, an uninstall or an update on Windows. The throwaway key was deleted. Nothing was built for delivery, signed, uploaded or published.

## MyGo Windows 0.2.0 release with installer and update files (2026-12-01)

Requested: run the Windows release build on the owner's PC over SSH. The update key pair had been copied there on the owner's instruction (`%APPDATA%\mygo\update-keys`, outside the checkout, secret key readable by the user only; digests identical to the Mac's). Build: `pnpm release:desktop:mygo` at `91a90f1` on Windows 11, `DRINGG_UPDATE_KEY_FILE` set, `DRINGG_DIST_SUBDIR=updater-0.2.0-20261201` (the earlier 0.2.0 EXE in the default folder was left alone), installed `makensis` v3.11. Log: `apps/desktop-mygo/.local/windows-release-0.2.0.log`.

| Step | Result |
| --- | --- |
| `release-windows.ps1`, first run of the reworked script | **Passed, exit 0**: static dependencies up to date, static core, `mygo build` with the installer ("Created dringgphone-mygo-setup-0.2.0-amd64.exe") and the update files ("No delta updates: no version is published yet"), headless linked-core tests (`internal/dgcore` ok), the script's manifest, signature (`cmd/updatefiles -verify`: "verified") and archive checks, copies and receipts. |
| Files, copied to the Mac (`build/desktop-mygo/dist/windows-updater-0.2.0-20261201/`) | `dringgphone-0.2.0-windows-amd64.exe` 29,696,000 bytes, SHA256 `d66f47de05f1d48f8495b30abaa2e4f146630c2565ca8a35168d99f9803d59a2`; `dringgphone-mygo-setup-0.2.0-amd64.exe` 10,205,531 bytes, SHA256 `2b3e6dcce91c904ecefdb7888f89d6a7f31613e8f47361e6fb5bf1109dda4815`; `dringgphone-mygo-0.2.0-windows-amd64.tar.gz` 14,673,091 bytes, SHA256 `75a339eea36f0ae469924a0dad1631b9b628116d02f225545294b754ec01079c`; `update-windows-amd64.json`. |
| Independent checks on the Mac | **Passed**: `cmd/updatefiles -verify -target windows-amd64` with the repository's profile; the archive holds `.mygo-files`, `DringgPhone.exe`, `icon.png`, `sounds`, and its executable has the portable EXE's digest; the receipt's digests match the copied files; the manifest URL is the `v0.2.0` release's; neither the receipts nor the build log contain the secret key. |

Not executed: the installer, an install, an uninstall, the app, or an update on Windows (the receipt records `installerExecuted: false`, `windowsRuntimeExecuted: false`); Authenticode signing (none). Nothing was uploaded: the Windows files are not in the `v0.2.0` release.

On the owner's explicit instruction the Windows files were added to the published release `v0.2.0` on 2026-12-01: the installer, the portable EXE and the update archive first; the archive was then downloaded from the manifest's URL and found identical; `update-windows-amd64.json` was uploaded last. Verified afterwards without credentials: `releases/latest/download/update-windows-amd64.json` is identical to the built manifest, `cmd/updatefiles -verify` accepts the downloaded pair with the profile's public key, the installer download is identical, and both macOS manifests are still served. The release notes now describe the Windows files (not code-signed). Not executed: the installer, an install or an update check on Windows.
