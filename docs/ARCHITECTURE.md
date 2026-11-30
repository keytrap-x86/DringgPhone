# Tauri desktop architecture

## MyGo/main integration checkpoint (2026-11-27)

Production Mac and standalone Windows workflows coexist. Merged release wiring pins `org.dringg.phone.mygo`, ignores `DRINGG_APP_ID`, uses canonical `MyGoProduction*` helpers and retains `MyGoRelease*` aliases. Main's Windows core refresh, offline Cargo and atomic archive/timestamp staging behavior are preserved.

Merged-tree validation passed with readonly module flags: `make build vet modcheck check-no-web test-short`, covering root/bridge build+vet, module verification/tidy-diff, four-target dependency/no-web guards, native bridge default/no-inspector tests and all root-module headless **short** suites. [Go check log](../build/merge-backups/20261127T104827Z/main-go-checks.log). Full-app cross-build, all-package vet and nested bridge build also passed for Windows amd64 and arm64; these are compile-only checks. The additional Windows amd64 static dgcore compile check passed too.

Default/release targeted checks across six packages plus root identity/profile tests passed; Node staging tests passed 7/7 after resolving `scripts/run.mjs`, and all seven PowerShell files parsed, including main's Windows core-build script. Parity/gap reconciliation passed for 1,314 rows, 207 mentioned IDs and 171 flagged IDs; 24 proposals and all row states/counts remain unchanged.

The dated Mac 14-fixture and Windows eight-test artifact evidence below retains its original pre-merge source pins; the binaries were not rebuilt from this merged tree. No new application GUI, native Windows execution, provider or hardware result is claimed. Artifact hashes and pending field gates are unchanged.

## Go/MyGo self-update (2026-11-30)

The Go/MyGo app updates through MyGo's signed updater (`mygo.Updater`) behind its own flow and native interface: `apps/desktop-mygo/internal/platform/selfupdate` (background and requested checks, user-started install, no toolkit import), `updates.go` (adapter, restart through the core's shutdown then `App.Relaunch`) and Settings > General > Updates. No web view and no toolkit update window. Release side: `cmd/updatefiles` and `scripts/update-files-macos-release.sh` write the signed archive and manifest from the finalized, stapled bundle; the signing key never reaches `mygo build` or the repository. The feed is the GitHub releases of `keytrap-x86/DringgPhone` (public since 2026-11-30); it is configured in `mygo.release.json` with the owner's public update key; macOS 0.2.0 is published with it. On Windows only the copy installed by MyGo's per-user installer updates (the portable EXE never does); the Windows release script makes the installer and the update files but has not been run since. Details and limits: `apps/desktop-mygo/docs/conventions.md` ("Updates") and `docs/packaging.md` ("Self-update releases").

## Production Go/MyGo macOS builds (2026-11-27)

Current production ZIPs, both macOS 14+: [ARM64](../build/desktop-mygo/dist/production-0.1.0-20261127/dringgphone-mygo-0.1.0-macos-arm64-release.zip), **13,221,030 bytes**, SHA256 `bf7f275d626376c94a1dd31abf8d2eb2c7ef8be6a2904df98085c740c54d9a11`; [Intel x86_64](../build/desktop-mygo/dist/production-0.1.0-20261127/dringgphone-mygo-0.1.0-macos-x86_64-release.zip), **13,941,976 bytes**, SHA256 `aa0967c34ff06b136ec67cc2d079a2fa4d0690d5e30b647ee634683580dbe72c`. Developer ID signature, accepted notarization/stapled ticket, strict codesign and Gatekeeper assessment pass for the canonical and extracted apps; extracted bytes/modes match. [Production release report](../build/desktop-mygo/dist/production-0.1.0-20261127/RELEASE-REPORT.json).

Seven mandatory headless tests per CPU passed with the exact production cores: **14 total, no skips**. These harness executables were built **without the release tag**, using null audio, TLS disabled, temporary persistence/in-memory credentials and refused loopback only; Intel ran under Rosetta on Apple Silicon. They do not execute the production app, normal production trust, real stores, GUI or physical Intel hardware. [ARM64 core fixture receipt](../build/desktop-mygo/dist/production-0.1.0-20261127/headless-validation-arm64/PACKAGED-CORE-VALIDATION.json), [Intel core fixture receipt](../build/desktop-mygo/dist/production-0.1.0-20261127/headless-validation-amd64/PACKAGED-CORE-VALIDATION.json).

Go/MyGo **production 0.1.0** now uses `org.dringg.phone.mygo`, `Dringg Phone.app` and the production `release` tag. It is separate from Dev `org.dringg.phone.mygo.dev`, native `org.dringg.phone` and Rust `org.dringg.phone.desktop`. Release builds ignore `DRINGG_APP_ID`; data/cache/log folders use `DringgPhoneDesktop.org.dringg.phone.mygo` and credentials use `org.dringg.phone.mygo.sip`. There is no automatic import or read of Dev/legacy data.

The tracked `mygo.release.json` and production locales feed a frozen private staging project through `make package-macos-release` / `make finalize-macos-release`; the Dev configuration is preserved. Builds use `release,mygo_nodownload,mygo_noinspector`, CGO off, normal TLS and production SDK metadata. Independent relinking matches all 13 file-backed sections for each CPU; BuildInfo confirms tags/CGO, without claiming extracted linker flags. Identity/storage/default and release fake suites, targeted race, release vet and no-web checks passed. See [identity validation](../apps/desktop-mygo/.local/mygo-production-identity-validation.json).

No graphical app, real credential store, production data, physical Intel Mac or provider recovery was exercised. The current Android production 0.1.7 and deployed backend/HTTPS scope below are unchanged; public gateway SIP 5061 verification remains incomplete. No parity state/count is promoted; earlier signed Mac Dev archives remain historical.

## Production Android field build (2026-11-27)

Android production 0.1.7/code 8 retains `org.dringg.phone`, its production signing certificate and normal HTTPS coordination. The R8 release includes both native SIP ABIs, real audio, FCM and the guarded direct-registration recovery path through the serialized JNI registration queue.

Production [universal release APK](../build/releases/android-direct-recovery-0.1.7-20261127/DringgPhone-0.1.7-direct-recovery-universal-release.apk): **26,767,758 bytes**, SHA256 `a905feddbe4b08f3ee602a5b7e554fb29c2fd01ab5892050166f10d7743b3802`; Android 8/API 26+, target 37, ARM64 + x86_64. R8/resource shrinking, non-debug/non-demo configuration, native SIP, FCM, real audio, production signature continuity and 16-KiB native/ZIP checks pass. The independent R8 audit verifies the recovery/header/strict epoch parsing and guarded native registration chain in the actual APK. [Build receipt](../build/releases/android-direct-recovery-0.1.7-20261127/BUILD-RECEIPT.json), [independent audit](../build/releases/android-direct-recovery-0.1.7-20261127/INDEPENDENT-APK-VALIDATION.json).

JVM evidence is **447 passing results: 224 tests rerun (27 binding + 197 app), 223 core results reused unchanged**; binding/app used the available DebugUnitTest tasks; no release-JVM-variant execution is claimed. Release lint has zero errors and two known ChromeOsAbiSupport warnings. No APK installation, device launch, real provider recovery/call, push delivery or physical audio was executed. The [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) and [aggregate receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) now select the production APK. Signed Mac artifacts, deployed backend/HTTPS status, incomplete public gateway SIP 5061 verification and parity totals below are unchanged; earlier Android Dev checkpoints are historical.

## MyGo root build entrypoint (2026-11-27)

`pnpm release:desktop:mygo` builds the Windows x64 MyGo release as one executable. The separate
`mygo.release.json` profile uses `org.dringg.phone.mygo` and release branding in a generated project, preserving
the Dev config and all legacy data namespaces. Native dependencies and the core compile with `/MT` into isolated
`windows-x64-static`/`build-windows-static` trees. Go's external linker uses portable pinned LLVM 21.1.8 with the
MSVC ABI to include those archives and C/C++ runtimes in the stripped GUI EXE.

The `mygo_static` dgcore variant resolves the existing 38-function purego table from the process image through
`GetModuleHandleEx`; it never searches for or extracts a core DLL. The `release` tag disables core-path overrides,
and `mygo_noinspector,mygo_nodownload` remove development inspection/downloading paths. Resources are embedded.
Merged application wiring pins the release identity to `org.dringg.phone.mygo`, ignoring `DRINGG_APP_ID`;
`MyGoProductionAppID`/`MyGoProductionIdentity` are canonical and `MyGoRelease*` are compatibility aliases.
The release gate requires all bound exports, Windows system-library imports only and a matching SHA256 receipt
before staging `releases/DringgPhone-MyGo-<version>-windows-x64.exe`. It remains unsigned; headless/native, GUI,
provider and hardware evidence are recorded separately in `TEST_REPORT.md`.

`pnpm build:desktop:mygo [--platform os/arch]` builds the separate Go/MyGo app; `build:desktop` continues to target GPUI.
Native Windows x64 uses PowerShell with pinned Go 1.27.4/offline modules, builds the nested automation module and
the shared C ABI core in a separate MyGo CMake directory, then validates exports and packages the transitive runtime
DLL closure. macOS delivery wraps existing packaging with the standing Developer ID/notarization configuration;
Linux and Windows cross-packages retain matching core-library inputs. Complete versioned ZIP/tar packages are
collected in `releases/` with SHA256 metadata. This Dev workflow remains available; its DLL-bearing ZIP is superseded
by the standalone EXE for the requested Windows release delivery. A missing requested package fails rather than
substituting a different build.
Execution evidence and platform limits remain in `TEST_REPORT.md`.

## Signed MyGo macOS field builds (2026-11-27)

Historical signed **Dev** packages: the [production Go/MyGo profile](#production-gomygo-macos-builds-2026-11-27) above now defines the current MyGo release identity; these Dev artifacts remain preserved separately.

The same Go/MyGo source and native SIP boundary now ship as separate Intel and Apple Silicon Dev packages, retaining system TLS and the recovery/window fixes. The Intel core was built separately from current C++ sources and pinned x86_64 dependencies; the ordinary build-core wrapper remains ARM64-only.

Current archives: [Intel x86_64](../build/desktop-mygo/dist/direct-recovery-window-intel-developerid-20261126T2322Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2322Z-macos-intel-notarized.zip), **13,942,112 bytes**, SHA256 `729d06b56fe32b16fcb192b58d4a9753de66c36c79ff13791691bcfd4e6aa169`; [Apple Silicon arm64](../build/desktop-mygo/dist/direct-recovery-window-arm64-developerid-20261126T2322Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2322Z-macos-arm64-notarized.zip), **13,221,155 bytes**, SHA256 `0d7a2c39ccab4c9ff1ac66d0e0656dcdca3b2d43b3379a331b02497a777748f0`. Both require macOS 14+ and keep `org.dringg.phone.mygo.dev`.

Both packages have Developer ID signatures (team `5547MCNU8G`), hardened runtime, secure timestamps, main-app audio-input entitlement only, accepted notarization and stapled tickets. Strict signature, ticket and Gatekeeper assessment pass on the build Mac, including the extracted archives. Seven tests using the exact signed Intel core passed under Rosetta with no skips; ARM64 reuses prior lifecycle evidence with unchanged Mach-O sections/payload after signing. No app GUI, physical Intel Mac, microphone or provider recovery was executed. [Intel receipt](../build/desktop-mygo/dist/direct-recovery-window-intel-developerid-20261126T2322Z/BUILD-REPORT.json), [ARM64 receipt](../build/desktop-mygo/dist/direct-recovery-window-arm64-developerid-20261126T2322Z/BUILD-REPORT.json) and [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) record exact scope. Android and deployed backend/HTTPS status below are unchanged; public gateway SIP 5061 verification remains incomplete. Parity totals and the 24 remaining proposals are unchanged.

## Startup, reopen and incoming field build (2026-11-27)

Historical ad hoc package checkpoint: its Mac ZIP is superseded by the [signed Intel/ARM64 packages](#signed-mygo-macos-field-builds-2026-11-27). Its source tests and backend/Android scope remain applicable as recorded.

Explicit SDK `OnActivate` now routes Dock/Finder reopen through the appearance/shutdown gate; passive `OnDidBecomeActive` continues only notification-permission refresh. MainUI explicitly restores/shows both new and existing windows. IncomingUI marks new ringing IDs before reentrant callbacks and revalidates current ringing/quitting after startup deferral. It preserves the current destination and editor drafts.

Current [Mac arm64 Dev ZIP](../build/desktop-mygo/dist/direct-recovery-window-20261126T2306Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2306Z-macos-arm64.zip): **13,208,913 bytes**, SHA256 `3f49e0bf253848b0c9b4b234ff06baf5d95caa37734d87706d614001488643fa`; [build receipt](../build/desktop-mygo/dist/direct-recovery-window-20261126T2306Z/BUILD-REPORT.json). Android's universal Dev APK is unchanged: SHA256 `ed88836c977e551e936eeabc204ac1e23fb4b98ca1150eb5754012c1c98ad7f5`; [Android receipt](../build/field-tests/2026-11-26-direct-recovery/Android/20261126T221809Z/BUILD-RECEIPT.json). The [aggregate receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) and [updated field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) identify the current packages and safe Dev installation.

Affected headless suites passed; the final reopen delta passed three repetitions, targeted race, vet and no-web checks, with independent review. Mac signature/extracted-tree checks pass, and the packaged core matches the exact library already covered by seven lifecycle tests. No GUI/device/provider execution is inferred. Current parity remains **1,101 tested, 90 ported, 75 gaps, 48 n/a, 0 todo**, including 48 unaccepted divergences and **24 proposals**.

Backend deployment **succeeded**: schema 9 is active with service/timer running, image `sha256:28db36d9b43784647676813ee8cd197a34701f5cd484c9e5b4a49bdb67c0deb2`; see the [deployment receipt](../build/releases/direct-recovery-gateway-20261127.json) and [actual cutover record](../build/field-tests/2026-11-26-direct-recovery/Backend/remote-20261127/cutover.json). Public HTTPS coordination is healthy (health 200, protected accounts 401), and hostname-verified Tailscale TLS 1.2 passed. Public gateway SIP port 5061 refused connections from Mac/server; a possible shared-LAN hairpin remains unproven, so full public SIP verification is incomplete. The fixture smoke was explicitly skipped without writes. The direct WeAccess field test uses the provider's own SIP route plus HTTPS coordination and may proceed; actual provider recovery, GUI/device behavior and audio remain unverified.

## Local direct-recovery build checkpoint (2026-11-26)

The Android Dev APK in this historical checkpoint is superseded for delivery by the [production Android build](#production-android-field-build-2026-11-27); its earlier test scope remains recorded below.

Historical checkpoint: its Mac ZIP is superseded by the [2026-11-27 field build](#startup-reopen-and-incoming-field-build-2026-11-27); Android is unchanged. Backend status below describes that earlier checkpoint.

The local Go/MyGo macOS arm64 Dev package retains production TLS/system dependencies and the native SIP core. Android's universal Dev APK includes freshly rebuilt ARM64/x86_64 core/JNI libraries, real audio and optional FCM; recovery classes/header and non-demo/native flags were checked in the actual APK. Seven headless lifecycle tests load the exact Mac packaged library with temporary storage, null audio and TLS disabled; they do not establish normal GUI/provider startup.

Artifact SHA256 identities are Mac `1b207089f107a2d77cfe03560aba0ba2445511d3b89aa8a6f8aea9e6bada9e13` and Android `ed88836c977e551e936eeabc204ac1e23fb4b98ca1150eb5754012c1c98ad7f5`. Receipts: [Mac build](../build/desktop-mygo/dist/direct-recovery-20261126T2220Z/BUILD-REPORT.json), [packaged-core lifecycle](../build/desktop-mygo/dist/direct-recovery-20261126T2220Z/PACKAGED-CORE-VALIDATION.json), [Android build](../build/field-tests/2026-11-26-direct-recovery/Android/20261126T221809Z/BUILD-RECEIPT.json). The [field guide](../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) and [aggregate receipt](../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) preserve identities, installation cautions and exact paths.

Backend status at this checkpoint: **not deployed**. The v2 bundle was uploaded through Termius to the verified root session on `srv-dev100.100.200.2`; preflight stopped on 15 inherited AppleDouble metadata entries missing from the manifest. Actual runtime files match, and read-only schema8 integrity/foreign-key checks pass; a strict manifest correction is being prepared. No service cutover or successful direct-provider recovery is claimed. Earlier dated deployment and release records below remain historical.

## Full release rebuild (2026-11-18)

All existing application targets were freshly compiled and packaged from unchanged source and versions, with frozen native C++ archives and cached dependencies retained. Native Apple used scoped clean builds; Android reran all 98 Gradle tasks without the build cache; GPUI/Tauri application compilation and packaging ran for macOS, Windows x64 and Linux ARM64. The production frontend was rebuilt once and its three asset identities verified in Tauri outputs.

Fresh checks confirm native 38-export/header compatibility, Android FCM/native production flags and 16-KiB ZIP/ELF alignment, Apple ZIP trees/signatures, 39 matching file-backed Mach-O sections for Tauri bundle/raw executable, Windows system-only imports/static native CRT and exact installer payload, and Linux AArch64 ELF dependencies/assets. Linux used 398 current matching source pins, with two generated non-Linux schemas excluded; its own build container is stopped.

Runtime scope is explicit: macOS GPUI first-render/clean shutdown exited 0 after 3.476 seconds in empty isolated storage with null audio/no OS integration; Linux GPUI headless render/clean exit passed; Linux Tauri survived eight seconds before intentional timeout 124. Functional suites and previous native UI/live checks are reused, not rerun. Receipts: [Apple](../build/releases/rebuild-apple-20261118.json), [Android](../build/releases/rebuild-android-20261118.json), [Windows](../build/releases/rebuild-windows-20261118.json), [macOS Rust](../build/releases/rebuild-macos-rust-20261118.json), [Linux](../build/releases/rebuild-linux-20261118.json) and [final aggregate](../build/releases/rebuild-final-20261118.json). The source-`fa3fec41c261eb4fac227c9b40c1c8adeac2f2c8ef3025a877ecc3b59d8873aa` no-daily-quota gateway and protocols remain unchanged; this rebuild did not deploy the server.

## Main-screen master observation (2026-11-17)

Native main-screen freshness now registers the observable snapshot dependency before early private-state guards. The old `freshAccount()` could return on ignored claim-generation state before reading `snapshot`, leaving the initial RootView unsubscribed; opening Accounts built a new dependency and exposed the current master. The corrected source is `3de0ba55cdb940d0127f68da068d2f3d0ebe2bd1175195d78ce0dd47080717a5`. This is a presentation-observation correction: network, claim-generation and three-second request-start authority checks remain unchanged.

A mounted actual RootView test reproduced three old-order assertion failures, then passed initial unknown, this Mac, other device, expired unknown and recovered other-device states without Settings navigation or native events. Shared 371 XCTest (seven live skips) plus 39 Swift Testing functions / 63 executions; macOS 33 XCTest plus eight functions / ten executions; iOS 90 passes/one existing package-host skip all completed. macOS/iOS Release outputs were rebuilt.

Actual root-app cold launch restored the existing profile, registered SIP 200 and showed `Appels sur ce Mac` with routing options on the main screen, without opening Settings or editing/deleting/switching/calling. No startup-duration or continuous-stability claim follows. See [before proof](../build/releases/master-observation-before-20261117.json), [Apple build/test receipt](../build/releases/master-observation-apple-20261117.json), [live main-screen proof](../build/releases/master-observation-live-20261117.json) and [final aggregate](../build/releases/master-observation-final-20261117.json). The no-daily-quota gateway at `fa3fec41c261eb4fac227c9b40c1c8adeac2f2c8ef3025a877ecc3b59d8873aa` and non-Apple source/artifacts remain unchanged.

## Daily enrollment quota removal (2026-11-17)

Gateway source `fa3fec41c261eb4fac227c9b40c1c8adeac2f2c8ef3025a877ecc3b59d8873aa` (62 files) is deployed as `sha256:229fe3d7fe47dd40e2bc1be86e5784cb0191b244c3e7304dfd6445e8c907cac9`. The image is read from matching stage/cutover/final values in the [authoritative gateway receipt](../build/releases/quota-removal-gateway-20261117.json). Per-IP and global daily creation quotas and the obsolete environment override are removed; runtime `daily_per_peer=false` / `daily_global=false` is verified. Existing identities and keys remain intact. Key-possession authentication/proof, request-rate, pending-challenge and resource bounds are retained.

All 220 local tests passed in 10.234 seconds; candidate validation passed 219 with one Docker-CLI-only skip. All five deployment phases and 23 live functional checks passed. Actual readiness remains three seconds, with silent-disconnect handoff measured at 3.066 seconds. Runtime hashes, schema-8 integrity/foreign keys, original records and three unexpired monotonic rate counters are preserved. Counts remain five tenants/five installations and zero hosted provider accounts/devices/tokens/calls.

Live load added six streams with two live-client slots reserved, five rounds, 36-ms health, 81/96 peak tasks and 124,026,880 bytes under 384 MiB, without PID-limit events. Isolation, services/timer, HTTPS 200, protected anonymous 401, SIP TLS and all 26 other containers passed checks; eight own runners were archived and removed. Client wire contracts and source are unchanged, so the 14 artifacts and earlier native UI proof retain their original scope. Prior daily-cap source/image statements below are historical. See [final aggregate](../build/releases/quota-removal-final-20261117.json).

## Native hosted enrollment recovery (2026-11-17)

Live native macOS enrollment reached production: begin 201, completion 429, while SIP registration remained 200. Its fourth new identity behind one IP exceeded the former daily per-IP creation budget of three; global creations were five of ten. At diagnosis, challenge proof attempts were zero. Frozen origin/domain/final-LF payload match, and native CryptoKit-to-OpenSSL interoperability passed offline; no current cryptographic failure is established.

The reviewed rate-policy candidate is now deployed and healthy: source `20d8460febe1699f9b9ada7eab754c407a3da766c94316a8d7454ced78f61f55`, image `sha256:29346672a3105b7e364d21889b5d4eaf6f6b97562fd2ad466d741d90736b01fc`. Default per-IP creation capacity is ten per day, with operator override bounded to 1–10. The global ten-per-day cap, authentication, signature, proof-attempt, begin and pending-challenge limits are unchanged, and counters were preserved. A 429 supplies Retry-After for its fixed window or pending-challenge expiry without changing the JSON body. Candidate validation discovered 219 tests with one Docker-CLI-only skip. All 23 live functional checks passed; silent-disconnect handoff measured 3.084 seconds, retaining the actual three-second lease.

Native Apple now distinguishes rate limiting from network failure. Retry delay is 1–86,400 seconds with a 60-second fallback; separate monotonic maintenance/realtime deadlines prevent state-change wakes from bypassing cooldowns while healthy unchanged heartbeats continue during maintenance throttling. Existing request-start authority expiry remains three seconds. The version-1 Keychain identity accepts old records with optional nonce/pending-proof/cooldown fields absent. Key and bearer remain stable; nonce and exact DER proof are persisted before completion and reused before expiry. An expired proof rotates only its challenge nonce. Near-expiry pending proof waits cancellably until expiry plus one second before another begin, avoiding the server’s idempotent-begin quota loop. Cancellation/generation fences prevent a completed Keychain write from publishing a stopped enrollment or starting its next RPC.

Shared 371 XCTest (seven live skips) plus 38 Swift Testing functions / 62 executions passed; macOS/iOS were rebuilt. See the schema-6 [Apple rate-recovery build receipt](../build/releases/apple-rate-limit-recovery-20261117.json). Original records, 26 other containers and security/resource caps survived cutover. No diagnostic SIP credential read/log/upload, counter reset or manual key grant was part of the workflow. The rebuilt root macOS app restored its one existing profile, registered SIP with 200 and displayed this Mac as master; ordinary account-row selection enabled Edit/Remove with legible selected text. No user Save/Delete/switch or call was performed. Live load added six held streams plus two reserved live-client slots, with five rounds, 100-ms health, 84/96 peak tasks, 126,468,096 bytes under the 384-MiB cap and no PID-limit events. Zero channels, protected anonymous 401, unchanged security limits and cleanup of eight own runners were verified. See [live macOS recovery](../build/releases/macos-enrollment-live-recovery-20261117.json), [gateway verification](../build/releases/enrollment-gateway-20261117.json) and [final aggregate](../build/releases/enrollment-recovery-final-20261117.json). The prior architecture and unchanged-client evidence below retain their stated scope; physical ringing/media and production push are not established.

## Compact master notices and three-second failover (2026-11-17)

This checkpoint supersedes the older fifteen-second timing and master-card presentation below. Schema 8 and the account-scoped observation JSON remain unchanged. Authenticated sync renews actual readiness for three seconds; held sync requests are capped at one second. New clients send X-Dringg-Realtime-Lease: 3. Legacy lease_seconds: 15 is compatibility metadata and never extends server eligibility beyond three seconds.

X-Dringg-Realtime-Gateway-Ready declares a bounded subset of actually registered gateway accounts. The server transaction admits readiness only when the declared native route mode matches account membership. Clients bind that declaration to the exact applied native gateway group and generated username. A direct alias cannot vouch for an unregistered gateway alias. Original provider settings and credentials remain in their native stores; neither passwords nor account proofs enter UI snapshots or web storage.

Renewal runs independently of credential reads, account claims and configuration acknowledgements. Only accepted, unchanged native identities and bindings can project authority during maintenance. Native account removal/replacement invalidates the accepted identity even when the same numeric account ID and settings are reused for a password edit. A pending binding for another account cannot become the current local profile's master. Monotonic authority deadlines start at request dispatch, consume response latency and remain capped at three seconds even for a legacy wire echo. Tauri receives native remaining validity; notices can expire without a subsequent network event.

Rust and Apple serialize their realtime sync, control and withdrawal paths. Android serializes its own sync renewals; a master RPC can run concurrently with a heartbeat and is fenced by revision, native input identity and request age. A master acknowledgement does not renew readiness or extend authority beyond the current heartbeat deadline. Known disconnect and actual application quit attempt a bounded withdrawal off the UI thread. Mobile background suspension retains enabled intent and push eligibility separately from live native readiness.

Manual preference remains per SIP account: Receive here selects only the authenticated installation, automatic mode clears the preference, and unavailable devices fall back while preserving the preference for an eligible reconnect. New incoming calls use the new master; existing calls are untouched. Attaching an existing hosted group persists generated credentials before native replacement and waits for an atomic idle guard and actual gateway registration before advertising gateway readiness.

The presentation layer renders one neutral status row, with per-account unknown distinct from an observed absent master. It exposes one eligible takeover action and an Automatic menu, without duplicating the Apple header summary or connection/help paragraphs. Native macOS Accounts makes noninteractive row text select explicitly and uses the list’s native context-menu primary action for editing, with Remove sharing the existing confirmation. Availability switches remain independent, and selected foreground colors follow the native highlight. Bundled real-pointer checks passed. The original baseline also worked; ignored events under an unbundled SwiftPM harness do not establish a gesture defect or its cause.

The French service runs source 09e1a870f5703a57ca616ebb798fedd34afe40e37994e70a22fa0d643e7b654c, image sha256:10bebfd1aaf4b895f6ae234ea83994d31d75b9fa908145cfdaa3911ff58cbe49. Peer budget is 1024/minute; installation 120 and route 30 are unchanged. Runtime isolation, HTTP/held-poll/relay limits and schema 8 are preserved. Distributables are collected in the gitignored root releases folder. Linux Tauri explicitly enables tauri/custom-protocol and embeds the production frontend. [TEST_REPORT.md](TEST_REPORT.md) separates build, synthetic, isolated-runtime and field evidence.

## Compact receiving-call notice (2026-11-17)

In progress after the main-window UI review: replace the framed master panels with a neutral compact destination row, remove duplicate Apple header text, keep one eligible Receive here action, and move Automatic into an accessible options menu. Unknown authority shows a quiet reconnecting row without disabled action stacks. Native Apple and web renders are being checked at narrow widths in French/light/dark; final platform rebuilds and artifact collection will supersede the three-second checkpoint below. No gateway or realtime-policy change is part of this UI correction.

## Three-second disconnect failover (2026-11-17)

The gateway expires presence after three seconds and caps held sync requests at one second. New clients send `X-Dringg-Realtime-Lease: 3`; legacy body `lease_seconds: 15` is compatibility metadata only, while server eligibility still expires after three seconds. Fast sync sends `X-Dringg-Realtime-Gateway-Ready`, a bounded subset of actually registered gateway account IDs. In one transaction the server admits readiness only when the declared native route mode matches membership mode, closing the direct-to-gateway ACK race. Request/response JSON shape and schema 8 stay unchanged.

Clients renew accepted unchanged native accounts independently of credential/configuration work and serialize their own renewal requests. Rust and Apple also serialize realtime control/withdrawal operations; Android permits a master RPC alongside sync and fences replies by accepted revision. Authority requires the current native identity, accepted binding and exact applied gateway route. Native identity replacement, including password edits reusing an account ID, invalidates cached proof. Partial maintenance cannot project an unrelated pending binding onto another local account. Monotonic authority deadlines start with the request and are capped at three seconds even for legacy wire 15. Tauri receives native remaining validity; native notices expire without waiting for another network event. Known disconnect/quit withdraws immediately when transport is usable; mobile background push intent remains distinct from live presence. The French production gateway now runs this policy, verified by an actual 3.088-second silent-disconnect handoff.


## Manual master selection and faster real time (2026-11-17)

Authenticated `POST /v1/realtime/master {account_id, mode: this_device|automatic}` returns the unchanged authoritative Observation. Schema 8 adds account-scoped preferred-installation storage. Only the authenticated installation can select itself, with membership, enabled/readiness and hosted-route eligibility enforced. An eligible preference outranks desktop priority; unavailable devices fall back through the existing election and regain priority on eligible reconnect. Automatic mode clears the preference. Selection never invokes native call-control operations.

Clients serialize their own readiness synchronization and selection, reject replies captured before account/native/network changes, and publish no optimistic master. Existing hosted groups supply generated per-device credentials without provider reupload; secure persistence and atomic native idle checks precede route replacement. Android tracks adopted routes so local On/Off does not PATCH global provider availability. Apple account mutations are gated and automatic refreshes re-read the latest intent after acquiring the gate.

Healthy held polls use one-second waits and peer revision changes wake immediately. GPUI samples native observations every 100 ms and notifies only when they change. Native input changes interrupt recovery waits; Rust retries at 1/2/4/8 seconds, Android at 2/4/8 seconds, Apple at three seconds. Route changes trigger discovery rather than waiting only for maintenance. Actual application shutdown makes a bounded empty-ready/enabled withdrawal off the UI thread; iOS background suspension retains push eligibility. Abrupt loss still uses the unchanged 15-second lease grace period.

The deployed peer API budget is 1024/minute; installation 120 and route 30 remain unchanged. HTTP/held-poll/relay limits and container isolation are preserved. Deployment source, recovery backup and verification receipts are described in `TEST_REPORT.md`.

## Root release folder (2026-11-17)

Distributable artifacts are collected directly in the root `releases/` directory, ignored by `/releases/`.
This includes standalone executables, production APKs, macOS `.app` bundles and platform archives. Standard
release build commands stage their outputs there; `pnpm release:collect` collects existing builds.
See `releases/README.md` and `releases/manifest.json` for downloads, source paths and hashes.

## Current automatic device architecture (2026-11-17)

Saved SIP accounts enroll each installation automatically with P256 key possession and native protected storage.
`POST /v1/presence/accounts` replaces only that installation's account aliases. Its SHA256 proof is bound to canonical
registrar host, SIP username, effective auth username and original password; the database stores a server-key HMAC.
Membership is account scoped across tenants. Matching never exposes unrelated accounts or merges tenants. IPv6 uses
RFC5952 and supported IDNA transitional cases have shared cross-language vectors. Application code entry is removed.

The authoritative 15-second lease elects a fresh registered desktop before a mobile. Direct-only groups preserve
native SIP routing. A desktop matching an enabled hosted provider automatically obtains only its own generated
TLS/SRTP device route. It preserves the original provider configuration/password, saves its protected route and
non-secret reservation, then reconfigures on the serial native queue with `dg_account_remove_if_idle`. The engine
refuses the operation atomically if a new call has arrived. Readiness follows the new gateway REGISTER. A trusted
worker verifies the actual generated TLS contact before re-registering the upstream provider once after desktop
handoff, covering single-contact registrars. Paused protected routes are retained.

Tauri and GPUI reuse `dringg-app-realtime`; Apple uses shared native logic and Android supports both FCM and noFCM
presence. Fresh master state suppresses competing new incoming forks with SIP486. Profile changes invalidate old
observations, and epoch/native-state revision guards discard stale replies. Existing calls continue. Credentials,
proofs and generated routes stay outside web storage and routing snapshots. Windows exports native OS trust anchors
to the SIP core's PEM input without disabling verification; runtime validation remains a Windows field gate.

The French gateway now runs schema 7 image `bf6c3442ada442fb0ccca44c956679721ecd7c42a4093045873a5dfd57850316`.
Its source manifest is `e3ae0a4e903fe9400c1202fa179d168695aac0649e6f8a0408a2c9871709e5a8`. A stopped-writer schema 6
backup remains private on the server. Existing records, network/security limits and 26 other containers are preserved.
See the current checkpoint in `TEST_REPORT.md`; earlier sections below are retained historical checkpoints.

## Deployed realtime gateway and Android release (2026-11-17)

The authorized French rollout now runs schema6 image `23be4d303541367bda15ecb1967635262972341ff3ff5ac28a0555be58fed244`
for `phone.dringg.com`. Its runtime Python files match the staged source manifest
`91fcfc39fd5b0a43942aa10606404b7c862520584a1b95f101bea9011f92181f`; the derived image preserves the prior native
Asterisk/dependency base. HTTP concurrency is bounded to 12 handlers and eight held realtime requests, leaving four
short-request slots within the existing PID 96/384 MiB/0.75 CPU container budget and 16-child relay bound.

A consistent private schema5 SQLite backup was taken after stopping the old writer. Candidate migration and final
schema6 integrity/FK checks passed; original tenant/installation records and all 26 other containers were preserved.
Keys, database backups and protected runtime configuration stayed on the French host. No new SSH access was created.
Live authenticated synthetic HTTP checks proved pairing/adoption, computer election, cross-device observation,
lease expiry, mobile opt-out and cleanup. Eight held relay connections also passed resource/health checks. This is
control-plane evidence; real paired-device SIP calls, answered media and FCM delivery remain separate field gates.

Android release 0.1.2/code 3 is built with the existing production certificate, native SIP, Firebase and normal audio.
The minified isolated smoke identity passed native/TLS startup and Exit/reopen checks on an API37 arm64 emulator;
the production package was not installed on a user device. Detailed receipts are in `TEST_REPORT.md`.

## Explicit application exit (2026-11-17)

Settings provides a full application exit action. Tauri and native macOS reuse their existing guarded quit paths:
active-call confirmation, native engine shutdown and process termination, independently of keep-running-in-tray.
Android persists a separate manual-exit intent before cleanup. Its entry points must refuse push, service,
notification/incoming-call and network-driven engine starts while that flag is set; only an explicit launcher open
clears it. Saved accounts, protected credentials and background-calling opt-in remain intact.

Android stops local sources immediately, then runs native shutdown and own-installation gateway release as bounded
best-effort cleanup. An independent termination deadline prevents a blocked native/HTTPS call from trapping exit.
It removes app tasks/notifications/services and terminates its own process. This is an app-managed exit; it does not
invoke Android's privileged package Force stop API. The exit flag suppresses calling if Firebase subsequently
creates a transient process. Gateway cleanup never performs a tenant-wide provider pause. Offline exit cannot prove
remote cleanup; local calling remains disabled until reopening. No programmatic iOS exit control is introduced.

## Hosted device coordination (2026-11-17 source)

The hosted gateway now owns a per-SIP-account master decision. Devices join the same tenant with a five-minute,
single-use pairing invitation; independently configuring identical provider credentials does not establish pairing.
Account adoption creates separate gateway SIP credentials for each installation and reuses one upstream registration.
Optional client-generated installation bearers, persisted in native protected storage before enrollment, make exact
pairing retries idempotent after response loss. The gateway retains hashes, never plaintext bearer/invitation receipts.

`POST /v1/realtime/sync` authenticates the installation and renews a 15-second readiness lease. Bounded HTTP long
polling holds a request for at most four seconds and observes cross-process SQLite changes every 100 ms. The safe
response contains revision, lease, device names/classes, online state and each account's master; it contains no SIP
passwords, installation bearers, invitations or push tokens. `enabled_accounts` persists local intent separately
from `ready_accounts`, which contains only locally enabled, native-registered accounts while the engine and network
are running/online. The existing Android account Off flow retains its explicitly confirmed global provider pause;
per-device readiness and desktop local switches are separate from that account-wide action. Revocation, expiry and service
restart invalidate readiness. Online, ready computers precede phones; stable installation IDs break ties. A suspended
phone with an enrolled push token remains the fallback unless locally opted out. A desktop needs a live readiness
lease, and native TLS contact evidence can activate its account without an FCM token.

The AGI worker sends a push and starts a SIP leg only for the selected master. It recomputes selection while waiting
for wake and immediately before push/Dial. A computer connecting during wake therefore suppresses a later phone leg.
Already-started native Dial legs and established calls are not interrupted by subsequent master changes. This is a
new-call routing decision, separate from provider/contact SIP presence and from upstream registration status.

Android runs cancellable sync work on IO and uses FCM for suspension. Apple clients use bounded async URLSession
requests and Keychain storage; iOS stops its foreground loop on suspension. Tauri uses a separate native HTTP worker,
fixed HTTPS origin, verified TLS, bounded response bodies and system credential storage. Its webview receives only
safe observations; the shared GUI-independent Rust `GatewayEngine` overrides runtime SIP credentials, TLS/SRTP and
outbound proxy while preserving saved provider settings/passwords. Missing protected routes remain reserved and fail
closed instead of registering directly. The nonsecret route reservation uses a fallible atomic preference write.
All clients clear stale master information on failure/expiry and display unknown until a fresh observation arrives.

Current hosted push is FCM-only. The existing private iOS APNs trial remains intact; pairing does not provision hosted
APNs wake or bypass iOS certificate trust. Production deployment, real multi-device calls/media/wake and Windows/Linux
runtime remain separate unexecuted gates. See `TEST_REPORT.md` and the gateway README for executed evidence and bounds.

## Scope and source of truth

The Tauri application is an independent app at `apps/tauri`. The existing SwiftUI, GPUI, iOS and Android applications remain buildable. The macOS app plus shared Apple logic define functionality; `FEATURE_PARITY.md` records verification per behavior. Existing source was inspected before this architecture was selected.

## Native Android startup correction (2026-11-17)

The subsequent user-requested phone update is Android 0.1.1/code 2. It keeps `org.dringg.phone`, the existing production
signing identity, data paths and credential aliases; no storage schema or other application's version changes.

Android retains its Kotlin/JNI/Compose stack. TLS trust export, network snapshot and engine creation run on IO;
preparation and factory exceptions now share the startup-failure boundary. Diagnostics records a bounded stage,
exception class, native status when available and code frame identifiers, excluding exception messages, causes and
source paths. The store reports Running only through the existing serial intent queue after the engine is installed.

`PresenceRoutePolicy` uses a concurrent membership set. This preserves the prior per-account thread safety without
monitor handlers: R8 inlined the former synchronized update into `NativeEngine.addAccount` and ART rejected the
wrapper class because a monitor-held instruction lacked a catch-all handler. The SIP core had already started.
No native core, transport, certificate-verification or credential policy changed.

`dringg.localRelease=true` skips distribution-key configuration and uses the development identity/debug signing
with normal release shrinking. `dringg.releaseSmoke=true` requires it and selects the disposable `.smoke` identity.
The black-box startup script exercises the final minified APK through Diagnostics without injecting test keep rules,
reading production data or printing its report. Optional Firebase inclusion does not verify push for the unregistered
smoke identity.

## Layers

```
Svelte 5 feature views → typed IPC DTOs → serial Rust worker
                                         ↓
                 dringg-app-core Store / reducer / intents / models
                                         ↓
                        dringg-app-engine CoreEngine / EventPump
                                         ↓
                          safe Rust binding → C ABI → PJSIP core
```

The frontend uses Vite, strict TypeScript, Tailwind v4, Lucide and UI SDK. Reusable controls wrap UI SDK focus, keyboard, popup and state behaviors. Screen modules own ephemeral drafts and filters; native snapshots own persisted accounts, calls, history, contacts, audio choices and preferences. Each webview's application service subscribes before requesting the initial snapshot and removes listeners on teardown; both use the same native worker. No account password is included in snapshots or frontend persistence.

The Rust app is a separate Cargo workspace. The original platform crate exposes optional `native-tray` backends: GPUI enables them, while Tauri disables them and owns its own tray. This avoids linking two `tray-icon` versions that register duplicate Objective-C classes. Pure tray icons and models remain available without those OS backends. Path dependencies reuse the existing GUI-independent core, engine and platform crates without bringing GPUI into the webview. Domain crates retain no Tauri or Serde dependency. Explicit DTOs in `dto.rs` map to `src/lib/types.ts`; commands are `snapshot`, `dispatch`, `contacts_export`, `contacts_export_file`, plus fixed system settings/data-folder actions.

## Concurrency and ownership

All synchronous SIP, database, credential and contact operations execute on one native intent worker. Tauri commands enqueue typed messages and await a bounded response off the event thread. The existing event pump applies engine events in order. Store subscribers signal work; they must never synchronously mutate Store. The worker publishes `dringg://state` snapshots and navigation events, updates tray presentation and drives notification/ringtone transitions. Shutdown stops resources before engine teardown.

## Persistence and migration

The core SQLite database remains authoritative for nonsecret accounts and call records. The OS credential store owns passwords; preferences and the local address book use atomic app-private files. Stable UUIDs bind credentials, saved accounts and history. Audio choices use stable name/driver keys.

Development identity `org.dringg.phone.tauri.dev` isolates data and credentials from Swift `org.dringg.phone` and GPUI `org.dringg.phone.desktop`. This is an intentional safeguard while parity is being verified. Existing Swift Keychain generic password items use uppercase UUIDs and cannot be assumed compatible with GPUI internet password entries. Explicit import stages a SQLite Online Backup snapshot, validates the actual schema and address book, maps allowlisted UserDefaults and UUID credential keys, then destroys the engine before installing into an empty target. It rolls back files and newly copied credentials if commit fails and restarts. The source remains untouched. Ten migration tests cover WAL snapshots, no overwrite, private files, identity, preferences and credential/file rollback; real production Keychain access remains unverified. Legacy JSON-only stores must first be upgraded by the native app.

## Native boundaries

Tauri owns window creation, tray menus, single-instance restoration, close/quit handling, fixed OS dialogs and autostart. Copy-address uses the official native clipboard plugin through a bounded write-only command; no clipboard read permission is exposed to the frontend. Existing-data migration and its rusqlite dependency compile only on macOS, avoiding a second SQLite link requirement on Windows/Linux. OS plugins are used where sufficient. Platform-specific adapters are necessary for macOS notification actions/retraction, microphone authorization, wake/network monitoring, ringtone and Dock state; portable fallbacks must be recorded with their limits.

The primary window uses the user-selected320×560 default, minimum320×480. Below640px the shell uses compact bottom navigation and one-column content; navigating to Settings never expands the window. Larger user-resized windows can use the sidebar.

The custom Svelte titlebar invokes explicit Tauri window permissions. Windows uses right-aligned controls, macOS custom traffic lights and fullscreen behavior. Dragging uses the supported native drag region. Resize/shadow/display scaling remain native responsibilities. No global shortcuts, updater or URL handler is added merely because a plugin exists: the Swift app does not implement them.

## Security

- Local frontend assets and restrictive CSP; no remote frontend and no frontend SIP credentials sent over HTTP.
- Explicit window capability scope, no general shell or filesystem plugin exposed to JavaScript.
- Native validation at account/destination/UUID/CSV/preference boundaries; reuse `AccountForm` and domain models.
- Password input DTOs do not implement Debug/Serialize. No passwords in snapshots, history, logs, web storage or fixtures based on user data.
- TLS system trust stays enabled; a failed TLS bootstrap surfaces a capability error and never disables certificate verification.
- CSV import has a 5 MiB limit, transactional model validation, duplicate checks and protected native export destination.
- Settings and path operations select fixed OS targets; no webview-controlled executable, URL or arbitrary read path.

## Build and validation

`pnpm --dir apps/tauri check`, `test`, `build` validate the frontend. `desktop:build` embeds the Vite output into the native application. Rust check/test/clippy run from `apps/tauri/src-tauri` with the combined core archive selected by `.cargo/config.toml`. The original core build scripts remain the source of dependency pins. macOS uses WebKit, Windows WebView2 and Linux WebKitGTK; UI tests in Chromium exercise frontend wiring but do not verify WebKit/native integration. Real SIP tests use the repository Asterisk server and dedicated test identities, never user accounts.

The QA report separates executed host checks, fixture-driven browser tests, linked native tests and physical audio/notification/platform checks. A successful build alone is insufficient evidence of parity.

The retained GPUI app's root `pnpm build:desktop` task runs `cargo build --offline --release`. On Windows it first runs the existing incremental `build:core:windows` task so changes to the C ABI cannot leave the default archive stale. CMake and dependency stamps control rebuilding; unchanged input libraries and packaging recipe preserve both archive timestamps. Explicit `DRINGG_CORE_LIB_DIR`/`DRINGG_CORE_LIB_ROOT` overrides still select caller-managed archives.


## Native Android background calling (2026-11-16)

Android shares one `AppContainer` between the activity and a non-exported `specialUse` service: permanent opt-in
registration or a bounded 30-second high-priority FCM wake. Actual SIP events alone control ringtone/call notices.
Optional FCM uses the separate `dringgphone` project. Hosted enrollment preserves original local provider settings,
requires current-token HTTP 204 acknowledgement before provider credential upload, and encrypts bearers/generated
SIP credentials with an independent Keystore key. Native routing waits up to five seconds on IO for metadata and
fails closed on read errors; original-account edits/deletion are also blocked while hosted metadata is unknown.
Remote cleanup precedes local route removal; current calls prevent mutations and defer native reconfiguration.
Cold restoration waits for cached route/push configuration; a private applied-push ledger and revision/native-ID
checks prevent redundant account replacement. Complete network baselines, setup-call wake guards and terminal
cleanup before a native transport reset prevent an unanswered old leg from remaining live. The v5 trace proved
a mid-incoming reset/orphan; its exact path-versus-wake origin was not captured.

The hosted gateway runs at `phone.dringg.com`; loopback API port 8091 preserves the existing port-8080 app.
Caddy terminates HTTPS and the gateway serves SIP TLS on 5061. Its UID-100 container has bounded memory/CPU/PIDs,
read-only root, dropped capabilities and source-specific forwarding/host-input guards. Its Firebase sender key was
generated on the server. Live zero-account FCM proved cold-process wake without an Activity and bounded service
expiry. Final synthetic SIPv8 passed one actual incoming leg/180 after process death, caller cancellation/retraction,
lease expiry and exact cleanup, with no recovery through its first Ended event. A later wake-only recovery was
recorded separately. The deployed bounded native endpoint-readiness
ACK closes the first-REGISTER race before credential-bearing API responses. External provider/media behavior
is not established by the synthetic fixture. One explicitly approved single-use 24-hour invitation was issued for
manual emulator enrollment, stored only in private files outside the repository; no automatic enrollment occurred.
Force stop / Stop requires reopening. This Android work does not alter Tauri. See
[Android behavior and validation](ANDROID_BACKGROUND_CALLS.md).

Local macOS packaging sets `signingIdentity: "-"` to seal the complete bundle ad hoc. Hardened Runtime receives only `com.apple.security.device.audio-input` for physical call input. This is a local build identity; distribution signing/notarization is separate.

## Own availability

The Tauri preferences snapshot carries a validated `ownAvailability` enum. A separate `availability` action updates the native engine before persisting the selection; general settings cannot overwrite it from a stale snapshot. Startup applies the saved policy before `Store.start()` restores accounts, including Do Not Disturb. The shared core API is opt-in so the existing native applications retain their current presence behavior.

The compact footer shows the selected availability separately from SIP connection status. Contact presence remains advisory and comes from the existing bounded foreground SUBSCRIBE/NOTIFY policy; unknown is distinct from offline. SIP PUBLISH acknowledgement is asynchronous and depends on provider support; the selected value is not a publication receipt.

## Windows static release boundary

The portable Windows release uses MSVC-ABI AMD64 COFF throughout. Isolated cross-build helpers verify the pinned OpenSSL, Opus, SQLite and PJSIP archives, compile with static CRT and merge the native engine into `build/windows-cross/native-static/DringgCore.lib`. The static parent project reuses `core/CMakeLists.txt`; existing native, GPUI and Apple artifacts are preserved. Windows WMME Unicode names, adapter enumeration, SRTP, TLS, Opus SIMD/runtime dispatch and WebRTC AEC remain included.

Tauri's Windows configuration and target rustflags enable `+crt-static` and disable runtime-DLL bundling. Its build script bypasses the optional `static_vcruntime` helper when full static CRT is selected because that helper deliberately switches UCRT back to a DLL and conflicts with cargo-xwin's static UCRT flags. The final executable is a GUI PE, with ASLR/DEP and embedded frontend assets. `scripts/verify-windows-standalone.py` gates staging on x64 GUI headers and a system-only import table. Windows' WebView2 runtime is external by Tauri's design; application/native/CRT DLLs are not shipped.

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

## Native Android Settings presentation (2026-11-16)

`SettingsLayout.kt` supplies Compose cards, action rows and saveable disclosure expansion state. Calling contains separate Hosted calling and Call permissions disclosures; About contains version information and the diagnostics action. The compact account status uses the existing provider observation, while Connection details exposes the separate phone connection and observation time. Expanding a section changes presentation state only; routing, availability, permission requests and hosted consent continue through their existing controllers and explicit actions.

English/French resources cover the layout and demo diagnostics. The locale regression now reads every XML text bundle in each supported values directory and checks duplicate keys, translated keys, resource kinds and format arguments, alongside locale declarations and filters. The combined Settings/status source passed all 120 app JVM tests, native FCM debug/app-test assembly and zero-warning/error lint. Final APK `82035297…414c37` passed four synthetic EN/FR × font-scale 1/1.5 Settings-content cases with 20 screenshots; representative views were inspected. Its in-place real-account emulator install preserved UID/data and launched MainActivity.

`PresenceRoutePolicy` records capability per native account lifetime. Hosted accounts fail before native SUBSCRIBE, leaving contact availability Unknown without a direct-provider fallback. Direct accounts retain their real presence subscriptions.

Settings acquires a STARTED-lifecycle observation lease. The controller reads safe provider status every 15 seconds, expires observations after 60 seconds, and retains pending desired-Off independently. Automatic GETs run outside the mutation mutex. Before accepting either success or failure, it reacquires the mutex and checks route metadata, the private session tuple and visible generation. A delayed observation cannot delay Off or overwrite a newer availability intent, replacement route or disconnected session. This does not add a permanent background poll.

The hosted outbound dialplan authenticates the phone over TLS and sends a bounded target user through its generated provider trunk. Actual isolated MD5 registration/INVITE and cancellation passed; it does not preserve an arbitrary contact domain. The packaged Asterisk 20.6 outbound digest implementation supports MD5, unlike the newer client core's broader capability. Neither limitation establishes the cause of the live provider timeout. The user confirmed WeAccess excludes non-French source IPs, blocking the previous Amsterdam gateway, and chose their own French server. French staging is recorded below.

## Portable network and completed French migration (2026-11-16)

Compose and both gateway/firewall units share managed `.env` values. `DG_GATEWAY_LOCAL_NET` and
`DG_GATEWAY_DOCKER_ADDRESS` keep original defaults `172.31.84.0/24` / `.2`; France uses non-overlapping
`172.30.84.0/24` / `.2`. Entry-point validation applies only canonical RFC1918 IPv4 subnets to all four transports.
Before locks/iptables, firewall validation also excludes mismatched, network, broadcast and Docker-gateway addresses.
Ordered private-egress/host-isolation rules are unchanged. Explicit public DNS fixes the confirmed French bridge
bootstrap dependency without weakening isolation. The derived image replaces only the entrypoint and preserves all 12
verified base layers; the final source suite passed 141/141.

The French server now owns the consistent encrypted schema5 registry and sender/storage/TLS secrets; every vault
record and preserved enrollment/revocation data validated. One authority remains: the old gateway/timer are disabled
and its phone proxy site is removed, with other routes unchanged. Managed TLS bootstrap copied only the phone
certificate/key/public metadata, excluding the old ACME account key. Caddy’s local managed Let's Encrypt issuer and
existing validated TLS-copy hook remain responsible for renewal; a no-change hook run passed, not a forced renewal.

The user’s DDNS CNAME is preserved and normal public requests reach `82.66.253.245`. Native and stored provider
registration are Registered at generation 46/applied 46; current phone TLS contacts were 0, so this is not phone-call
proof. Read-only root, UID 100, dropped capabilities, no-new-privileges,96-task/384 MiB/0.75 CPU limits, private volumes,
scoped firewall, explicit DNS and no Docker auto-restart were verified. Temporary migration access/exchanges were
removed. See [deployment evidence](../infrastructure/hosted-push-gateway/DEPLOYMENT.md). Post-migration calls/media,
FCM wake and reboot remain unverified; Android/Tauri runtime architecture is otherwise unchanged.


## Hosted caller-name encoding correction (2026-11-16)

Asterisk 20.6 itself replaces a legacy display byte before AGI and the forwarded phone leg, while the raw From header still retains it. The worker reads that fixed local header as bytes and conditionally restores only the matching public display before Dial. The hosted worker now repairs only a public caller name that already contains U+FFFD, when the raw SIP From display is malformed UTF-8 and its bounded lossy form exactly matches Asterisk’s current name. It uses a whole-display Windows-1252 fallback before a literal AGI caller-name update. Valid Unicode, restricted/anonymous identities, mismatches, oversized and escaped/unsupported headers are left unchanged; number and presentation are preserved. The JNI boundary remains raw bytes, with standard UTF-8 decoding in Kotlin; a replacement already introduced upstream cannot safely be guessed by the app. The full backend suite passed 150/150 tests. Four isolated network-none Asterisk 20.6 cases under the 96-PID/384 MiB/0.75-CPU limits reproduced the pre-fix loss and verified repaired Latin-1/CP1252 smart quotes plus unchanged valid UTF-8 on the actual TLS phone From header; cancellation left zero channels. The worker-only French image `10dad1631db620ac10adfbcf4d9de714fde0362da961edca43871ca51aedc430` is deployed. Remote 4/4 image validation passed under the same limits; public health 200, anonymous-account 401 and hostname-trusted SIP TLS 5061 passed. Provider registration is Registered with zero channels, and the gateway/renewal timer are active. Database/secret mounts, runtime isolation, DNS/network and all 26 other containers were preserved. Real-provider repeat calls, Android notification display after this fix and answered media remain separate field checks.

## Dedicated call window and supervised transfer — Tauri phase (2026-11-17)

Tauri declares a hidden singleton `call` webview at `index.html?window=call`, separate from `main`. The serial worker
compares call identities and shows/focuses it only for a new live call. Closing `call` hides it independently of the
main-window keep-running preference; dismissing the final card also hides it. Bounded `show_call_window` and
allowlisted `show_main_window` commands reopen windows. Navigation events target `main`.

Both webviews subscribe to safe state snapshots. The call shell does not issue global workspace-view/presence
commands, load hosted pairing state or change the main workspace on call activation. Native focus/visibility reads
and events gate missed-call/Dock acknowledgement; the hidden startup webview cannot clear missed calls.
Its controls use native capabilities and shared call-card status from each call projection. Explicit call-ID DTMF revalidates current audio focus/media in shared intents,
so a stale keypad cannot send tones to another call. No SIP or credential operations run on the webview thread.

The native worker owns one supervised consultation session: validate/hold the source, dial on its account, wait
for answer, then complete or cancel. Completion passes two call IDs through shared Store/Engine, Rust binding and
an additive C ABI to the SIP core. The core constructs REFER with the consultation dialog's escaped Replaces
Call-ID/to-tag/from-tag and `Require=replaces`, reusing authenticated NOTIFY matching and terminal outcome handling.
It requires distinct confirmed calls on the same account. Failed completion preserves both legs for recovery;
cancellation ends the consultation and explicitly resumes the original. Unknown outcomes are not reported as success.
Incoming REFER/Replaces handling remains intentionally declined: this workflow makes Dringg the transferor; the
remote PBX/target handles replacement. Existing native application workflows are preserved.

Native/shared and local SIPp evidence are recorded in `TEST_REPORT.md`; no provider-media or other-OS runtime
verification follows from these tests. Actual native popup/focus/hide observation remains pending.


## Native macOS and GPUI call-window extension (2026-11-17)

The follow-up request extends the dedicated call surface to both existing native desktop interfaces. It does not
replace their account, storage, identity or platform-service integrations.

On macOS, `WindowPresenter` lazily owns one AppKit call window hosting `CallWindowContent` with the existing
store, contacts and audio models. `AppServices` compares live call identities and reveals it for each new
incoming/outgoing call without changing the main workspace. Closing orders out that window; Go/Calls and
notification routing can reveal it again. Visible native focus gates missed-call acknowledgement. The call surface
keeps the keypad, audio choices, incoming controls, expanded cards and other-call rows together.

Shared Apple `AppStore` owns the supervised session and reserves work before suspension. It holds the original,
dials the consultation on its account, gates completion on answer, and returns to the original on cancellation.
The macOS `RealEngineClient` and Swift binding forward attended transfer to the additive C API. Blocking core work
continues through the store's off-main executor. Consultation controls appear on original rows as well as expanded
cards, so focusing the consultation cannot hide Complete transfer or Return to caller.

GPUI owns a separate `CallWindow` handle and preserves its main workspace. Pure `CallWindowPolicy` compares live
identities; `SupervisedTransferModel` in the GUI-independent Rust crate owns the consultation rules. The existing
serial intent queue performs engine and contact operations; views consume copied state rather than blocking the
UI thread on the model mutex. The call window contains its keypad, transfer sheet and audio panel. OS incoming
attention and foreground suppression account for the call window. Both native implementations reject stale
call-ID tones and preserve transfer failure/unknown-outcome semantics.

All three desktop frontends use the same SIP transferor core: REFER/Replaces is constructed from the established
consultation dialog. Receiving unsolicited REFER/Replaces remains declined; the remote PBX/target must support
replacement. Tests and builds have separate evidence from real-provider replacement/media and other-OS runtime.

## Windows x64 release build follow-up (2026-11-17)

The Windows cross-build uses the cached `cargo-xwin` SDK/CRT, clang-cl/LLVM and LLD.
`scripts/build-core-windows-cross.py` rebuilds `build/windows-cross/native-static/DringgCore.lib` from the current
core and checksum-pinned dependencies, separately from Apple artifacts and the existing native MSVC `/MD` route.
The `/MT` archive audit finds 1,747 AMD64 COFF members and all 37 public C ABI functions, including
`dg_call_transfer_attended`; a genuine PE smoke link validates its static CRT contract.

Tauri compiles for `x86_64-pc-windows-msvc` with `+crt-static` and the existing Windows build-script override,
then `scripts/verify-windows-standalone.py` rejects non-system DLL imports and stages the portable executable.
The standard Tauri/NSIS bundler runs separately with binary patching disabled; extracting its installer confirms
the embedded application is byte-identical to the audited portable file. The installer requires WebView2 and
downloads its bootstrapper if absent. No Authenticode identity, publishing or application execution is involved.

GPUI uses `scripts/build-gpui-windows-shaders.py` for sixteen genuine Microsoft FXC Shader Model 4.1 blobs, then
`scripts/build-gpui-windows-cross.py` snapshots current app/binding/header sources and uses an isolated build-script
override for the checksum-pinned `gpui-pre-windows` 0.3.12 crate. Runtime crate code, the installed Cargo source cache
and repository lockfile are preserved; no dependency version changes. The release verifier checks x64 GUI headers,
system-only DLL imports, static CRT and the exact presence of all sixteen bytecode blobs in the final executable.
Source, compiler, shader and build-input provenance remain under `build/windows-cross`; staged GPUI/Tauri reports
are in `build/releases/windows-x64`. Cross-compilation does not execute Windows platform adapters or prove provider/media behavior.

## MyGo desktop continuation (2026-11-26)

`apps/desktop-mygo` remains a separate native Go/MyGo app over the shared SIP C ABI. Its inventory/decisions are `apps/desktop-mygo/docs/parity.md` and `parity-gaps.md`; existing Apple, GPUI and Tauri apps are preserved. The app core owns independent slow/call lanes; shell state and native input run on the UI thread. A private synchronous binding interface permits headless command-adapter tests; production still resolves to the original `dgcore.Engine` pointer, with unchanged lifetime and off-UI guards. Private network-source constructors accept fixture paths/OS selection in tests; public defaults keep the same kernel paths, probes and intervals.

The shell owns one Dial/Contacts placing flag/request generation; results release it through core UI dispatch even when a toolkit window is closed. History keeps its own call route. Transfer uses a public nonmodal overlay lifecycle to preserve the pre-open focus identity and a bounded handle fallback for controls rebuilt or disabled; window teardown cancels restoration.

Native autopilot architecture is recorded in ADR 0017. A repository-owned local Go module, pinned to MyGo v0.10.0, uses the same internal native surface connection as the SDK's automation tool. The app installs its hook only for explicit autopilot and binds the main window. It dispatches native pointer/text events with bounded cancellation-checked posts and supports hidden frames. It exposes no listener or page/capture API; the no-web guard scans the bridge and applies package-wide internal-surface restrictions. Build/vet/module/test/cross targets include the nested module explicitly.

Per-frame probes retain geometry, IDs and disabled/clip state, with no Context or field values. Typing compares current native focus with the exact painted target before input. Startup and cleanup read fences account for delayed work. Normal scenario mutations use widgets; core APIs supply state/statistics and emergency cleanup of tracked IDs. Queued autopilot calls capture their expected profile and use a strict single-snapshot selector, preserving normal fallback outside that constraint.

`app.IncomingUI` retains its coalesced inactive-panel policy and shared action latch; inline audio remains on the slow lane with stale-generation rejection. Native desktop focus, hardware audio, provider workflows and Windows/Linux execution are separate validation gates.

The remaining-row audit executes the synchronous adapter boundary through a private recorder and the actual Linux-format file reader over temporary fixtures. Native core lifetime and public platform defaults remain unchanged. Realtime-start/maintenance tests use loopback TLS doubles and fake clocks, distinct from provider execution. See `TEST_REPORT.md` and `../apps/desktop-mygo/docs/parity-remaining.md` for scope and remaining obligations.

## Direct SIP peer-withdrawal recovery (2026-11-26)

ADR 0018 records the local schema9/Go/MyGo/Android extension. A negotiated per-account withdrawal epoch supplies the signal missing when another direct device disables its account but the realtime master stays unchanged. Legacy response shapes and older-server behavior are preserved. Each updated client baselines tokens and authorizes one exact-account REGISTER through its existing serial worker, only with current enabled/provider identity, fresh self-master authority and successful current route reconciliation. Account deletion/edit/lifetime changes, foreign ownership and hosted/reserved routes invalidate work; calls and transient unavailability defer it. Registration callbacks do not form a new trigger. Server/protocol and client guards have headless evidence; deployment and live-provider ordering remain separate, unexecuted gates.
