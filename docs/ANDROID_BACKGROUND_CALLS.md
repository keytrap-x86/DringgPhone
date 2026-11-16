# Android incoming calls and hosted push

Updated 2026-11-16. This record covers the native Android app and hosted gateway. The cold-process synthetic SIP/FCM call path passed; external-provider and physical-phone validation remains separate. Tauri verification is unchanged.

## Reported behavior and implementation

The reported closure was clarified as Android **Force stop / Stop**. Android intentionally terminates the app and its services; users must reopen Dringg Phone. Neither the foreground service nor Firebase bypasses an explicit Force stop.

Ordinary activity closure now has two implemented paths. **Settings > Calling > Call permissions > Keep the app connected** is off by default and keeps the shared SIP engine registered through an ongoing foreground service. **Calling > Hosted calling** contains saved-account hosted routing. Optional FCM builds can accept a fresh high-priority gateway wake and run a bounded registration lease. Neither path fabricates a call from push caller text: only an actual SIP INVITE produces the incoming-call notification and call alert.

Incoming notifications use Android CallStyle with direct Activity Answer/open actions and a Decline receiver. They open a restricted call-only screen that can appear over the keyguard. Answer requests microphone permission from the visible screen, acknowledges microphone foreground-service capability, then revalidates the process session and current incoming call on serial IO before answering. Decline is an explicit immutable, process-session-scoped PendingIntent dispatched through the serial engine queue. Call notices follow the oldest unhandled incoming call and retract on answer, decline, cancellation, connection or engine shutdown.

## Android lifecycle and Firebase

The non-exported `specialUse` service promotes itself before asynchronous engine startup, shares the process's `AppContainer`, uses `stopWithTask=false`, and requests sticky recovery for permanent background calling. A push-only wake has a 30-second lease that continues while an actual SIP call is live, then stops without ending an activity-owned call. There is no push-only caller notification or ringtone. Partial wake locks have bounded acquisitions and are released when no longer needed. Full-screen access is optional and exposed in Settings; when unavailable or when the device is in use, Android can show a call banner instead. Telecom remains separate work.

A separate Firebase project, `dringgphone`, now has production and debug Android app registrations (`org.dringg.phone` and `org.dringg.phone.dev`). The client configuration is in ignored `apps/android/app/google-services.json`; it is not a server send credential. Default builds contain no Firebase runtime. `-Pdringg.fcm=true` selects the optional Firebase Messaging 26.0.2 sources, manifest and generated client resources. The runtime checks its configured project against those resources.

FCM auto-init starts only after explicit hosted-calling opt-in and notification permission. Registration tokens use a separate Android Keystore key and encrypted app-private no-backup file, never preferences, UI state, snapshots or logs. Token rotation waits for calls to end before native account reconfiguration. Push parameters are advertised only to the explicitly configured TLS gateway. The data-only wake contract requires a UUID `call_token`, Unix `ts`, `caller_name` and `caller_number`; it rejects normal-priority, malformed, stale, over-future and bounded replayed messages. Caller strings are discarded. The gateway must send data-only FCM messages because the SDK handles notification payloads before the app's background data handler.

## Hosted gateway and saved-account setup

The initial administrator-invitation beta was authorized and deployed at `phone.dringg.com`. Public HTTPS and SIP TLS were verified. Source is in `infrastructure/hosted-push-gateway`; the existing APNs trial and other host applications remain intact. The final synthetic call fixture passed real FCM wake, native SIP incoming, caller cancellation, notice retraction and bounded service expiry after ordinary process death.

The current source uses the saved SIP account directly: the user chooses hosted calling and explicitly consents to uploading that account’s provider settings, username and saved password. Secure installation enrollment is then automatic; no extra person account, email, password or invitation input is required. A non-exportable P256 installation key signs a short-lived server challenge bound to the configured HTTPS origin and a pre-persisted private bearer hash. This proves installation-key possession, not app attestation or SIP-account ownership. Legacy operator invitations remain supported internally. Original provider settings/passwords remain local; no bearer, provider password, generated SIP password or FCM token is held in Compose state or logs. Combined client/API validation and rollout of this new setup path are recorded below.

Provider credentials cannot be read or uploaded until the current FCM token receives the gateway's HTTP 204 registration acknowledgement. The safe `pushRegistered` flag clears on token rotation, disable or a new session. The UI automatically leaves “Registering this phone for push calls…” when registration completes. A fresh token is asynchronous: the same explicit account consent can continue automatically after acknowledgement. The request lives only in memory for at most two minutes, can be cancelled, and revalidates settings/native account identity on serial IO before reading the saved password. A changed account requires fresh consent; process restart does not resume credential upload.

Hosted API calls use a fixed HTTPS origin, platform certificate verification, no redirects, five-second connect/read timeouts, a 12-second disconnect deadline, and 32 KiB request/64 KiB response limits. API errors become fixed safe problem enums; raw response/error bodies never reach UI or logs. Device bearers and generated SIP credentials are encrypted in atomic no-backup records with an independent Keystore key. The native adapter preserves the original account UUID but uses generated TLS/SRTP gateway credentials and passes the bare gateway proxy host to the core, which constructs its SIP/TLS loose-route URI.

Local routing metadata must finish loading before the native IO path resolves a saved account, with a maximum five-second wait. Read errors fail closed rather than silently registering directly. Editing/deleting the original provider settings is blocked while hosted metadata is unknown or a route needs cleanup. The normal account On/Off control coordinates local and hosted availability without removing its route. A remote removal must succeed before local routing/credentials are cleared; offline failures retain the route for retry. Idempotent account creation uses the original UUID, and backend revocation tombstones allow retry after a lost response or local cleanup failure. Linked-device effects are disclosed before account removal.

Remote account changes are blocked while calls are already live, including a previously opened consent dialog. If a call starts while an HTTPS operation is already in flight, native reconfiguration waits until it ends. Choosing hosted routing for an Off account preserves Off and requests a paused upstream account; it does not silently register it. Unsupported server/proxy syntax, unsupported ports, security downgrades, expiry values and password edge spaces are refused rather than silently altered. The beta supports public SIP providers on ports 5060/5061, not every provider/network configuration.

The gateway keeps invitations one-use, hashes installation bearers, scopes accounts/tokens to their tenant and installation, encrypts stored provider/device/token secrets, and generates private Asterisk configuration. Activation requires an authorized phone endpoint with a registered FCM token. The UI now separates this phone’s gateway connection from a credential-free, timestamped provider-registration observation. Disabled at the gateway reports local gateway shutdown; it does not claim a remote PBX acknowledgement when that PBX is unreachable. The deployed image now requires a bounded native-endpoint readiness acknowledgement before credential-bearing API responses, avoiding an initial REGISTER/unknown-endpoint race. The actual Asterisk parser was checked against seven generated phone and seven trunk endpoints. The native adapter passes a bare proxy host, leaving SIP/TLS URI construction to the shared core.

Cold restoration waits for encrypted route and cached push configuration with bounded local barriers. Initial route loading refreshes only native account IDs that predate the controller, and serial work rechecks pending revisions. A private bounded native ledger compares actual applied push values, so reading an unchanged cached token does not replace a correct SIP account. Real rotation/disable remains deferred while calls are live. Failed refreshes retain their unapplied generation and get at most four attempts with 1/2/4-second backoff; own account-state emissions cannot restart an exhausted budget. A new configuration generation or process restart permits another bounded attempt.

The network monitor waits for both capabilities and link properties before emitting a satisfied default-network baseline. Wake-only recovery does not interrupt call setup; actual path changes and active-call recovery remain supported. A cold foreground-service start does not request recovery of freshly created sockets. Before an explicit native transport reset, unanswered incoming calls receive a terminal 503 event so a replacement leg cannot leave an orphan ringing. These harden independent startup/wake hazards; the exact origin of the earlier v5 recovery was not captured.

## Live deployment and real Firebase wake

The DNS-only A record points `phone.dringg.com` to the owned gateway host; no AAAA record was added. Caddy forwards this hostname to `127.0.0.1:8091`, preserving the other app's port 8080. Public HTTPS and SIP 5061 certificate verification passed. The isolated service has a read-only root filesystem, UID 100 private mounts, 384 MiB memory/96-task/0.75 CPU limits, at most eight Asterisk channels and a narrowed UDP RTP/RTCP publication range of 20000–20031. These are beta bounds, not measured concurrent-call capacity.

Source-container forwarding and host-INPUT checks blocked private/metadata/other-container destinations while Google HTTPS succeeded. Firewall ordering/body/idempotence checks passed; the enabled service unit requires the firewall before Compose, and Docker cannot auto-restart it ahead of that policy. Existing host services were preserved. Reboot recovery has not been exercised.

The final read-only check after SIPv8 cleanup passed public HTTPS 200, anonymous account API 401, trusted hostname-verified SIP 5061 TLS, active gateway/systemd, unchanged deployed image and all five other Dringg containers running. Installation/account/token/call counts were zero; the temporary originate module and markers were absent. Evidence: `/private/tmp/dringg-final-live-health-evidence.json`.

The dedicated Firebase sender has only project-scoped `cloudmessaging.messages.create`. Its RSA private key was generated on the server; only the public certificate left it for Google registration. Secret files and directory are private UID 100 storage with separate root-only backups. No server credential was copied into Android or logs. A TLS renewal timer is enabled; its no-change run and served SIP leaf checks passed. Isolated native restart/certificate rotation was tested, but a live shared-host rotation during a real provider call was not forced.

**Real FCM wake v3 passed.** A fresh disposable Android debug installation enrolled over public HTTPS and registered its real token with HTTP 204. `am kill` left the process absent and package stopped flag false. A server FCM HTTP v1 send was accepted; a new app process and foreground status appeared without an Activity launch. There was no incoming-call notice because the fixture had zero provider accounts. The wake lease expired after 30.1 seconds. Its exact server installation was revoked, the owned debug/test APKs uninstalled and the consumed host invitation removed. Evidence: `/private/tmp/dringg-real-fcm-wake-evidence-v3.json`.

That proof establishes live server-to-Firebase-to-cold-Android wake. It does not establish SIP ringing, audible playback, answered media, Doze or physical-phone behavior.

## Executed validation

Behavior validation passed **221 core-logic, 26 binding and 75 app JVM tests**, with all 75 app tests also passing in the FCM variant, debug app/test assembly and zero-warning/error lint. Release Kotlin compilation and `minifyReleaseWithR8` passed. The final diagnostic-only build additionally passed 13 focused network tests, FCM debug assembly/lint and release Kotlin compilation. The fixed arm64 native core was rebuilt and its installed APK/library hashes verified; no distribution-signed release APK was built or published. Evidence: `/private/tmp/dringg-android-cold-push-wake-final-validation.json` and `/private/tmp/dringg-android-v8-network-origin-build.json`.

On Android 17 / API 37 arm64 with 16 KiB pages:

- Native `EngineLifecycleTest`: **9/9 passed again against the fixed core**, including JNI/native callback compatibility.
- Two actual Android native TCP network-reset cases passed **87 assertions**, covering terminal cleanup of the old unanswered leg and cancellation of its replacement.
- `BackgroundCallingServiceTest`: **2/2 passed** with an injected silent engine. Real service/notification behavior covered stopped and destroyed activity, multi-call cancellation/Decline, opt-out preserving the shared engine, automatic 30-second wake expiry and no phantom incoming call.
- `FirebaseSetupTest`: **1/1 passed and was rerun successfully after the final source checks** against real Google Play Services/Firebase. It checked the `dringgphone` project, obtained a real registration token, verified encrypted no-backup storage/round-trip, and verified the token never entered AppState. It did not enroll a provider account, send an incoming push, start SIP, or play audio.

The latest complete gateway/fixture Python suite passed **105/105 tests**, including asynchronous originate monitoring, strict numeric evidence export and the zero-recovery/single-attempt startup gate. These source tests use isolated HTTP/SQLite/crypto fixtures and mocked FCM. An isolated actual **Asterisk 20.6.0 aarch64** harness passed credential/URI/TLS/activation/reload/AGI-filter checks; evidence is `/private/tmp/dringg-hosted-asterisk-source-evidence.json`. The live host uses Asterisk 20.6.0 amd64. Neither the isolated harness nor the zero-account live wake establishes provider-to-phone SIP/media.

The separate `HostedSipWakeSetupTest` and `test-android-hosted-sip-wake.sh` were executed live with one strictly synthetic account at the gateway's own public IP/UDP 5060. They saved encrypted routing before the first native add, killed the app without Force stop, waited for its short-lived contact to expire, then originated only its opaque Local context through the real AGI/FCM path. **SIPv2 proved actual call-worker creation, a new Android process without an Activity, TLS re-registration and the native incoming SIP notification.** Evidence: `/private/tmp/dringg-real-sip-wake-evidence-v2.json`.

Earlier SIPv2–v4 trials failed: after caller cancellation the call row was cancelled and exact server Local/PJSIP channels cleared, while Android's active incoming notification and foreground lease remained. Read-only inspection of SIPv3 found native listener failures zero but Store call ID 1 Incoming and ID 2 Ended; the earlier persisted history row belonged to an ended call and did not prove the live notice was stale. That retained fixture was precisely revoked/uninstalled after diagnosis. **SIPv4 reproduced the cancellation failure after the startup-churn guards**, while also proving received native 180 Ringing; its module, installation and debug APK cleanup all succeeded. Evidence: `/private/tmp/dringg-real-sip-wake-evidence-v4.json`. Safe diagnostics use only booleans/fixed states and scope all cleanup to the fresh synthetic account. No outside provider credentials or firewall weakening were used. Audible ringtone is not claimed from emulator notification metadata.

**SIPv5 localized the failure with numeric evidence, not a passing call test.** Relative to the first native registration event: Registered at 636 ms, Incoming ID 1 at 693 ms, network-trigger count 1 and re-registration at 1,520 ms, Registered at 2,150 ms, and Incoming ID 2 at 2,310 ms. Both IDs returned native `INVALID_STATE` rather than `NOT_FOUND` from the read-only media-statistics probe, confirming they still existed without media. The run failed its phone-contact verification during this churn. Follow-up exact module/revocation/debug-app cleanup completed. Evidence: `/private/tmp/dringg-real-sip-wake-evidence-v5.json` and `/private/tmp/dringg-real-sip-wake-v5-cleanup.json`. The initial attempt monitor ended when the asynchronous CLI returned and was corrected before v6; its v5 count is not evidence of the number of phone legs.

An independent actual native TCP regression reproduced the same orphaned first Incoming call after network reset, followed by a replacement call that ended on CANCEL. The native fix passed both cases and all 87 assertions on Darwin and Android. The broader Darwin run passed 322 of 323 CTest entries with zero failures and one explicit CLI-live skip; 20 additional internal gates did not execute external-provider/public-trust scenarios without their required environment/opt-in. Actual local SIPp active/held/RTP/RTCP recovery and local TLS protocol/trust checks ran successfully. Evidence: `/private/tmp/dringg-native-incoming-network-change-evidence.json`.

**Final SIPv8 passed.** A fresh disposable debug installation enrolled over live HTTPS, acknowledged its real FCM token, and registered to the TLS gateway. After ordinary `am kill`, the process was absent with Android's stopped flag false and its old contact expired. The actual AGI/FCM path started a new Android process without a test Activity launch, re-registered TLS and delivered one native incoming call with received 180 Ringing. Exactly one PJSIP phone attempt was observed. There was no network recovery from the first Store Incoming through its first Ended event. Caller cancellation retracted the incoming notice; the push-only service lease expired; the temporary module, exact remote installation and owned debug APKs were all cleaned up. The consumed local invitation was removed. Evidence: `/private/tmp/dringg-real-sip-wake-evidence-v8.json`.

The v6/v7 functional call gates also passed, but their original global-zero-recovery assertion rejected a later recovery after the call had already ended. V8 scopes the stability gate to the incoming call lifetime, including its first terminal event; repeated ended projections are excluded. Its later recovery was wake-only (cause 1, path-change mask 0), occurred after Ended and is informational. It does not retrospectively identify the source of the v5 mid-call recovery. Fixture evidence contains bounded numeric fields only, resets per PID, is off by default, and has a no-op release implementation.

Reproducible Android build/test entry points, from `apps/android` with Android Studio's JBR:

```sh
./gradlew --offline :core-logic:test :dringg:testDebugUnitTest :app:testDebugUnitTest :app:assembleDebug :app:lintDebug -Pdringg.native=true
./gradlew --offline :core-logic:test :dringg:testDebugUnitTest :app:testDebugUnitTest :app:assembleDebug :app:lintDebug -Pdringg.native=true -Pdringg.fcm=true
./gradlew --offline :dringg:connectedDebugAndroidTest -Pdringg.native=true -Pandroid.testInstrumentationRunnerArguments.class=org.dringg.binding.EngineLifecycleTest
./gradlew --offline :app:connectedDebugAndroidTest -Pdringg.native=true -Pdringg.fcm=true -Pandroid.testInstrumentationRunnerArguments.class=org.dringg.phone.telecom.BackgroundCallingServiceTest,org.dringg.phone.push.FirebaseSetupTest
```

Firebase config and native libraries must exist locally; connected tests need the GMS emulator. Source test setup and deployment prerequisites are documented in the hosted gateway README and DEPLOYMENT.md.

## Remaining gates

Public DNS, sender authorization, beta deployment, endpoint readiness and the complete synthetic cold-process call/cancellation/lease path have executed evidence above. After explicit approval for the visible emulator, one single-use 24-hour invitation was issued and copied only to private mode-0600 server/local files outside the repository. It expires on 2026-11-17 at 17:51:09 UTC (18:51:09 Europe/Paris). No automatic enrollment, provider-credential upload, emulator-UI inspection or Firebase sender-credential change was performed by this handoff. Issuance alone adds no real-provider or physical-device validation. The tested debug APK is ready; no distribution-signed Android release was produced or published.

External-provider registration/incoming INVITE, audible ringtone/volume/silent/DND, microphone/media, screen lock, physical devices, Doze/OEM restrictions, Telecom and release distribution remain unverified for this feature. Ordinary service-only operation consumes more battery and is still subject to system networking restrictions; its settings link to battery optimization controls without silently changing them. It has no boot receiver; reopening restores that permanent registration mode after reboot. The FCM reboot/unlock path has not been executed.

The implementation and synthetic cold-process call path are verified within those limits. Synthetic notification/provisional-SIP evidence does not establish audible ringing or an external-provider production call. Explicit Android Force stop still requires reopening.

## Incoming screen and sound ownership update (2026-11-16)

The service delegates the real incoming ringtone to Android’s versioned `incoming-calls-v2` notification channel using the bundled clip and an insistent CallStyle notification. It suppresses the process MediaPlayer before posting, cancels the system alert on answer/decline/end, and releases ownership using subscriber-ordered current state so an old Incoming snapshot cannot restart a cancelled ringtone. Without the service, the foreground process keeps its single MediaPlayer. Demo/injected/null-audio notifications remain silent. Existing observable channel blocking/custom sound choices are preserved; the app does not raise ring volume or bypass silent/DND settings.

This division also avoids relying on background app playback for Android 17: a background-started FCM service does not automatically receive the while-in-use capability required for target-37 audio. [Android background audio rules](https://developer.android.com/about/versions/17/changes/bg-audio).

The non-exported secure IncomingCallActivity exposes only the current call’s Answer/Decline/Hang up and an explicit unlock-before-opening-app action. No caller, credential or token is put in its Intent. Stale process sessions, absent/ended calls and caller cancellation during a queued Answer are rejected. Both this screen and existing in-app Answer controls share the visible microphone handoff. A call-owned microphone service can outlive the visible screen without enabling permanent background calling; its prepared lease is bounded until the answer connects and is released when the call ends. Failed native Answer restores a still-Incoming call’s alert/Decline state. MainActivity is not globally shown over keyguard.

Focused JVM validation passed 7 ringtone ownership tests, 3 incoming-session policy tests and 66 core Store tests, including failed Answer restoration. Native FCM debug/app-test assembly and lint passed with zero warnings/errors. A separate disposable Android 17/API37 arm64/16KB AVD passed all 9 focused instrumentation cases: 6 IncomingCallActivity tests, 2 CallStyle/service lifecycle tests and 1 Answer with POST_NOTIFICATIONS denied. They exercised real OS microphone-grant continuation, denial, stale sessions, queued cancellation, long caller controls, acknowledged microphone-type promotion, call-owned service persistence and end cleanup with a silent fake engine. No injected tests ran on the real-account AVD. Earlier SIPv8 evidence does not establish audible sound, automatic locked-screen delivery, actual microphone/media or a physical-device result for these new changes. The secure-PIN microphone flow was reviewed against current Android source but not executed on a PIN-protected device. The real-account emulator is preserved; injected tests run only on a separate disposable AVD.

Notification permission remains required for background waiting and FCM wake. A valid explicit visible Answer can obtain a call-owned microphone foreground service without POST_NOTIFICATIONS, as Android permits; its notification is then represented by the system’s foreground-service task controls rather than a drawer alert. The service does not claim system ringtone ownership when call notifications are blocked. [Android notification permission behavior](https://developer.android.com/develop/ui/views/notifications/notification-permission).

Current incoming-screen validation evidence: `/private/tmp/dringg-incoming-call-ui-validation.json`. The tested native FCM/null-audio-disabled debug APK has SHA256 `5efb328d71e4fb628fdf16f27753062ee6773db34ed962199a2e2ab3a5b36496`. This is a development artifact, not a distribution-signed release.

Synthetic visual QA also passed on the disposable AVD at 1080×2400/default font: a long caller stays within two ellipsized lines and both 64dp call actions plus Open app remain visible without overlap. Artifact: `/private/tmp/dringg-incoming-call-synthetic-layout.png`. This is fake fixture content; the test temporarily cleared and then restored `FLAG_SECURE`. No real-user screenshot was captured.


### Manual emulator handoff, 2026-11-16

The tested incoming-call build (`5efb328d71e4fb628fdf16f27753062ee6773db34ed962199a2e2ab3a5b36496`) was installed with `adb install -r` on the existing real-account emulator `emulator-5554`; the app UID was unchanged and no app data was cleared. Its AVD audio input/output were enabled. DringgPhone was removed from Recents normally, with Android stopped=false, and the display was put to sleep for the user's next real call. The manifest full-screen permission is granted; automatic full-screen presentation and audible output still await that call. Release Kotlin compilation and R8 also passed without release packaging, signing or publication. Evidence: `/private/tmp/dringg-incoming-call-ui-validation.json`.


### User-reported emulator confirmation, 2026-11-16

After the incoming-call UI update, the existing real-account emulator was closed normally from Recents with its display asleep and audio enabled. The user then reported that it works. This is user-reported confirmation of incoming ringing/call-screen behavior on that emulator; it is not independent evidence of physical-device behavior, answered microphone/media, secure-PIN handling, or hosted FCM delivery for that real SIP account. That historical build used an operator invitation; the newer saved-account setup revision below removes invitation entry from the user flow.

## Saved SIP setup and independent Offline control (2026-11-16)

Routing (Direct/Hosted) and availability (On/Off) are independent in the new source. Hosted Off first records an encrypted desired-Off intent, then unregisters/persists the local profile, then PATCHes the gateway’s desired availability. Failure retains the hosted route and a visible pending remote change; it never falls back to online direct SIP. Cold restoration honors the encrypted intent and waits behind serial profile restoration before retrying a pending pause. Native binding forwarding clamps `registerOnAdd` to the route’s desired availability, and paused accounts do not require an FCM tuple. Resume rebuilds the account with current push parameters before enabling upstream registration.

Use direct SIP instead is an explicit routing change preserving On/Off. Disconnect hosted calling and go offline disables affected local hosted profiles before remote revocation, then clears device identity/routing only after confirmation. Saved provider credentials remain local. Last-route token removal has persisted retry state. Shared-account effects are disclosed before pause/removal.

The provider status API contains only ID, revision, desired availability, a fixed status enum, observation time and configuration readiness; status polling never downloads gateway passwords. Older observations cannot replace a newer revision. A stale phone Registered event cannot make a deliberately Off account appear On. Pending/unknown remote state is shown honestly.

Final native FCM Android validation passed all 113 app JVM tests across 18 suites, with zero failures/errors/skips, debug assembly and zero-warning/error lint. Final upload-race cases cover actual ViewModel edit/delete/availability/open-form guards during setup and atomic post-response validation/attachment against consented settings/native ID. A stale response is not attached or automatically deleted remotely. It covers the final incoming terminal guard, automatic enrollment/consent continuation and independent availability.

Actual Android Keystore instrumentation passed 1/1 on disposable emulator-5556: four frozen-Python and four independent Java P256 proof verifications, committed lost-reply recovery, stable key/private-bearer reconstruction and confirmed revoke followed by same-key/new-bearer enrollment. Two fixture revocations completed, with zero SIP accounts; private proof files, app/forward and temporary local registry were cleaned. It did not access emulator-5554, upload provider credentials or exercise the live public API.

The schema5 gateway image is deployed; all 9 public HTTPS automatic-enrollment smoke checks passed with exact ephemeral cleanup and no SIP accounts. The final debug APK was installed with -r on the real-account emulator with unchanged UID, no cleared data and no private-value reads. At that rollout checkpoint the gateway had zero provider accounts; it did not verify real-provider hosted routing/media.

Backend source validation passed 134 tests plus an isolated actual Asterisk proof of REGISTER 200 → Expires:0/200 → registration-object removal → Disabled → resume. This is synthetic provider evidence, not a real external-provider or deployed-client result. Earlier incoming-screen Kotlin/R8 compilation passed without release packaging/signing; that evidence does not by itself verify the newer setup/Offline patch. Existing real-account emulator data remains preserved.

Late/new Incoming events for a desired-Off, disabled direct or retired account are suppressed before ringtone/notification projection; rejection is queued off the event thread. Existing calls remain intact. Real Ended events still retire any media-only placeholder, preventing a rejected call from leaving ghost live state. The guard addresses the asynchronous-unregister window while a remote pause is pending; it is not evidence of an external PBX acknowledgement.

The automatic-setup/Offline checkpoint evidence is `/private/tmp/dringg-automatic-hosted-android-final-evidence.json`.
At that checkpoint the native FCM debug artifact `/private/tmp/DringgPhone-Firebase-debug.apk` had SHA256
`aa6db40e8dc7b7a19e9a81b14436fbcd25d21fbd64555a722cab01e322ebc313`; native core is unchanged. No distribution signing or publication was performed.

Actual Keystore interoperability evidence: `/private/tmp/dringg-keystore-enrollment-evidence.json`.

The final backend image `3839918f94165a9e543169a0409a4dff3b99864e8ab0b5570db3fd9404dbf07a` is live. A private consistent
schema4 backup was retained on the server before schema5 migration. The legacy installation/token and zero provider
accounts were preserved; all five other container IDs were unchanged. Gateway/firewall health and trusted SIP TLS
hostname checks passed. Nine public HTTPS smoke checks passed begin/complete HTTP 201, metadata-only response, same-owner
retry, authenticated empty accounts, revoke HTTP 204 and revoked-bearer HTTP 401, with exact ephemeral cleanup. This smoke did
not upload provider credentials or send FCM/SIP calls. Evidence: `/private/tmp/dringg-hosted-v5-live-rollout-evidence.json`,
`/private/tmp/dringg-no-signup-live-evidence.json` and `/private/tmp/dringg-no-signup-sip-health.json`.

The preserving emulator install/launch is recorded in `/private/tmp/dringg-automatic-hosted-preserved-emulator-evidence.json`.
Keystore interoperability ran on the earlier `ff2be06e…` debug build; its production enrollment helper is unchanged.
Later changes harden UI/controller upload races and compile the instrument test’s optional-fixture precondition;
the proof body was not rerun against a different source hash. New hosted provider delivery/media remains a user
opt-in field gate. No release package was signed or published.

## Simpler Settings and shorter English/French copy (2026-11-16)

The current source keeps Accounts at the top, with a compact provider-status summary for each hosted account. Calling contains initially collapsed Hosted calling and Call permissions cards. Connection details separates this phone’s gateway connection from the provider observation and its timestamp. Additional hosted/background explanations and About/diagnostics are disclosures. In French these primary sections are Appels, Appels hébergés and Autorisations d’appel.

The shorter copy retains explicit credential-upload consent, encrypted server storage, original local settings, effects on linked devices and pending remote changes. The existing routing, On/Off, retry and consent paths remain intact. Disclosure state has localized accessibility descriptions, and the demo-only diagnostic labels are translated. The locale regression now covers every XML text bundle, resource kind and format arguments rather than only the original `strings.xml`.

The combined Settings/status source passed all 120 app JVM tests, native FCM debug/app-test assembly in 16 seconds and zero-warning/error lint. Expanded locale checks found no missing French/translatable keys, resource-kind or numbered-argument mismatches. Final APK `82035297eed6a587d3ce800eff73b8c7cdaa41d4275e2e8f0c8ad19918414c37` passed all four synthetic English/French × font-scale 1/1.5 Settings-content cases, producing 20 screenshots; representative main/details/large-text consent views were inspected without clipping/localization issues. The tests use actual app locales and local Compose font scaling; they render Settings content with safe-drawing padding, without production bottom tabs, native SIP, Firebase or a live gateway. Fixture apps/locales were cleaned and emulator-5556 stopped. Evidence: `/private/tmp/dringg-hosted-status-fix-build-evidence.json` and `/private/tmp/dringg-settings-layout-validation-final.json`.

The same final APK was installed with `-r` on the existing real-account emulator-5554, with unchanged UID and no data reset, uninstall, injected tests or private UI/log reads; MainActivity launched. Evidence: `/private/tmp/dringg-settings-preserved-emulator-evidence.json`. Earlier call, Keystore, deployment and user-reported evidence retains its original scope. This Settings/status handoff adds no physical-phone or successful real-provider media result.

## Hosted presence, provider observations and outgoing scope

The hosted gateway does not relay provider SUBSCRIBE/NOTIFY. The Android adapter now rejects hosted presence before native subscription so contacts remain Unknown; Direct SIP retains real presence. This is an honest unsupported state, not evidence that a contact is Offline.

While Settings is STARTED, a reference-counted visible lease refreshes the safe provider-status DTO every 15 seconds. Observations older than 60 seconds become Unknown; desired-Off/pending pause remains separate. Automatic GETs hold no mutation mutex. The response is accepted only after rechecking route metadata, private installation/session and visible generation, for both success and error. A regression proves Off commits while a GET is blocked and a late higher-revision On observation cannot overwrite the new Disabled state. Leaving Settings stops the recurring poll; no permanent background observer is added.

Four actual isolated Asterisk outbound cases passed in a network-none container with only ephemeral synthetic data. A real TLS phone used generated credentials and the generated outbound context; a loopback UDP provider challenged REGISTER/INVITE using MD5 and distinct auth/AoR usernames. The combo semicolon/backslash/internal-space password, From/client identity, target user, 180 Ringing, caller CANCEL/200/487/ACK and channel cleanup passed. Evidence: `/private/tmp/dringg-hosted-outgoing-native-evidence.json`. No Android contact-mapping, external-provider acceptance or answered audio/media is established by that fixture.

The route replaces a full contact URI's domain with its configured provider address; arbitrary foreign-domain SIP calling is not supported by this proof. The packaged [Asterisk 20.6 outbound authenticator](https://raw.githubusercontent.com/asterisk/asterisk/20.6.0/res/res_pjsip_outbound_authenticator_digest.c) supports MD5 and skips other challenge algorithms, so SHA-256-only providers need a newer compatible stack. This known limit has not been established as the cause of the WeAccess failure. The [Asterisk registration state implementation](https://raw.githubusercontent.com/asterisk/asterisk/20.6.0/res/res_pjsip_outbound_registration.c) also maps no-response/timeouts to “Rejected”; that label does not prove rejected credentials.

## WeAccess source-IP restriction

The user confirmed that WeAccess (`centrex.weaccess.pro`) blocks non-French source IPs and the previous hosted server was in Amsterdam. Current hosted WeAccess calls therefore require French egress or a provider exception. The user selected their own French server and authorized migration; its staged checkpoint follows. Direct SIP remains an explicit alternative in the app.

Independent non-credential probes support the source-dependent reachability difference. Both locations resolved the same IPv4. One synthetic Mac OPTIONS received SIP404 in approximately 16 ms; the gateway probe timed out after 4 seconds. TCP was refused from the Mac and timed out after 3 seconds from the gateway. The scoped UDP allow counter increased by 1 with observed drop counters 0, and one controlled current-registration retry recorded only a fixed no-response flag. These probes do not identify the exact filter or prove an authentication error. No raw SIP, credentials or private account identifiers were emitted.

The prepared support note `/private/tmp/dringg-weaccess-connectivity-note.txt` has not been sent. Existing deployment and historical synthetic-call evidence remain intact, and Amsterdam-hosted WeAccess calls were blocked at that checkpoint. Successful live hosted WeAccess calling and media are not verified.

## French-server migration complete

The user-authorized migration is complete on their French server, public IPv4 `82.66.253.245`, image
`b02518e12817f911c9bf880335fcc428e764f341f67b82662a6280e048151761`. Their DNS-only
`phone.dringg.com` CNAME to `keytrap.ddns.net` remains intact; normal public DNS/HTTPS requests now reach France.
The coordinator preserved the user’s change rather than editing it.

The consistent encrypted schema5 transfer preserved one account/device/installation/token/tenant, zero calls,
enrollment and revocation records; all vault records validated. Native and stored provider registration are now
Registered at generation 46/applied 46 with 0 channels. No phone TLS contacts were present during this server check.
The Amsterdam restriction is therefore resolved for registration, while post-migration call delivery remains a field gate.

The portable bridge uses `172.30.84.0/24` / `.2`, avoiding an existing French Docker subnet. The initial bridge
bootstrap failure was caused by DNS unavailable under the private-egress policy; the same limits/bridge booted with
explicit `1.1.1.1`/`1.0.0.1` resolvers. Source 141/141 and actual Compose expansion passed, with no private-block
relaxation or image rebuild. The derived image retains all 12 verified base layers. Phone-domain certificate/key/public
metadata were bootstrapped into managed Caddy storage, without the old ACME account key. Public health 200, anonymous
accounts 401, trusted TLS 443/5061/5081, TCP 5080 and 36 exact NAT mappings passed. The renewal hook completed successfully;
future forced renewal/reboot has not been tested.

The old gateway and renewal timer are disabled, its container exited 0, and only its phone proxy site was removed
after a root-private backup and same-PID Caddy reload; other bytes/routes/upstreams are unchanged. All 26 existing
French and 7 other old-host containers were preserved. Temporary migration access/keypairs and exchange plaintext
duplicates were removed; old private database/secret backups remain intact. Completion evidence:
`/private/tmp/dringg-france-migration/migration-completion-evidence.json`; detailed phase evidence is in
[DEPLOYMENT.md](../infrastructure/hosted-push-gateway/DEPLOYMENT.md).

Real calls, media, FCM wake and reboot after this migration remain unverified. The real-account emulator was not
connected for these checks; no private UI/log/data reads or resets occurred. Earlier Android 120/four-case Settings,
user-reported emulator behavior and synthetic SIPv8 results retain their original source/host scope.


## Hosted caller-name encoding correction (2026-11-16)

The installed Android artifact already handles legacy caller bytes at its native boundary. Isolated actual Asterisk reproduction instead showed the original legacy byte still present in the raw From header while AGI caller name and the forwarded phone From were already replaced. The hosted worker now repairs only a public caller name that already contains U+FFFD, when the raw SIP From display is malformed UTF-8 and its bounded lossy form exactly matches Asterisk’s current name. It uses a whole-display Windows-1252 fallback before a literal AGI caller-name update. Valid Unicode, restricted/anonymous identities, mismatches, oversized and escaped/unsupported headers are left unchanged; number and presentation are preserved. The full backend suite passed 150/150 tests. Four isolated network-none Asterisk 20.6 cases under the 96-PID/384 MiB/0.75-CPU limits reproduced the pre-fix loss and verified repaired Latin-1/CP1252 smart quotes plus unchanged valid UTF-8 on the actual TLS phone From header; cancellation left zero channels. Android/JNI/notification code and APK `82035297…414c37`/native core `f0777527…8053c` are unchanged. Binary/source provenance confirms the existing native legacy fallback and byte-array UTF-8 bridge; no Android rebuild is needed. The worker-only French image `10dad1631db620ac10adfbcf4d9de714fde0362da961edca43871ca51aedc430` is deployed. Remote 4/4 image validation passed under the same limits; public health 200, anonymous-account 401 and hostname-trusted SIP TLS 5061 passed. Provider registration is Registered with zero channels, and the gateway/renewal timer are active. Database/secret mounts, runtime isolation, DNS/network and all 26 other containers were preserved. Real-provider repeat calls, Android notification display after this fix and answered media remain separate field checks.

Local evidence: `/private/tmp/dringg-caller-encoding-build-evidence.json`, `/private/tmp/dringg-caller-encoding-native-evidence.json` and `/private/tmp/dringgphone-caller-native-provenance.json`. Existing emulator ringing, Settings and cold-wake results retain their earlier source/host scopes; no physical-phone result is inferred.

The first packaged native fixture failed at its readiness gate before caller cases. A fixture-only change uses 250ms polling and a bounded 45-second startup budget; the unchanged production worker then passed all four cases under the exact resource limits. This is test-harness timing evidence, not a proven CPU-starvation cause or a production readiness/policy change. Limited-run evidence: `/private/tmp/dringg-caller-encoding-limited-native-evidence.json`.

Rollout evidence: `/private/tmp/dringgphone-caller-release/build-result-1fb3076dcf8f.json`, `activate-result-1fb3076dcf8f.json`, `post-status-1fb3076dcf8f.json` and `public-final-evidence.json`. The last three filenames are in the same private release directory. No Android rebuild, install or data change was made.

Temporary private upload/archive/SFTP proof copies were removed; private release/proof records were retained, no new SSH credential was created, and final status remains Registered/zero channels with gateway/renewal timer active. Consolidated evidence: `/private/tmp/dringgphone-caller-release/caller-encoding-completion-evidence.json` (mode 0600).
