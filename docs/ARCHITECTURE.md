# Tauri desktop architecture

## Scope and source of truth

The Tauri application is an independent app at `apps/tauri`. The existing SwiftUI, GPUI, iOS and Android applications remain buildable. The macOS app plus shared Apple logic define functionality; `FEATURE_PARITY.md` records verification per behavior. Existing source was inspected before this architecture was selected.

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

The frontend uses Vite, strict TypeScript, Tailwind v4, Lucide and UI SDK. Reusable controls wrap UI SDK focus, keyboard, popup and state behaviors. Screen modules own ephemeral drafts and filters; native snapshots own persisted accounts, calls, history, contacts, audio choices and preferences. A single application service subscribes before requesting the initial snapshot and removes listeners on teardown. No account password is included in snapshots or frontend persistence.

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
