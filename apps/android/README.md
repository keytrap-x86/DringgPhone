# Dringg Phone for Android (AND-001 first slice, AND-002 native core)

Kotlin + Jetpack Compose (Material 3 components, Dringg theme from the design tokens), single activity, minSdk 26,
target/compile SDK 37. Package `org.dringg.phone`; debug builds `org.dringg.phone.dev` (own data, own Keystore alias).
No DI framework or analytics. Default builds use AndroidX/Kotlin; optional `-Pdringg.fcm=true` builds add Firebase
Messaging for hosted incoming calls, with collection/auto-init disabled until explicit opt-in.

## Current production field build (2026-11-27)

Production **0.1.7 / version code 8**, `org.dringg.phone`, is available as the
[universal release APK](../../build/releases/android-direct-recovery-0.1.7-20261127/DringgPhone-0.1.7-direct-recovery-universal-release.apk):
**26,767,758 bytes**, SHA256 `a905feddbe4b08f3ee602a5b7e554fb29c2fd01ab5892050166f10d7743b3802`.
It requires Android 8/API 26+, targets 37, and contains ARM64/x86_64 native SIP, real audio, FCM and the direct-registration
recovery fix. R8/resource shrinking, non-debug/non-demo settings, signature and 16-KiB native/ZIP checks pass.
The certificate SHA256 `c7ccb01fdd71959a3a1d5c88ad3554b0d0af4613315dba4166508a9150d90e2a` matches the preserved
production release: this is the production update identity, while `.dev` and `.smoke` retain separate data/signatures.
The actual installed device version/signature was not inspected; preserve data by updating the matching production app.

[Build receipt](../../build/releases/android-direct-recovery-0.1.7-20261127/BUILD-RECEIPT.json) and
[independent final-APK audit](../../build/releases/android-direct-recovery-0.1.7-20261127/INDEPENDENT-APK-VALIDATION.json)
confirm the R8 recovery/header, strict epoch parsing and guarded JNI registration chain. JVM evidence contains
224 rerun tests (27 binding + 197 app) plus 223 unchanged reused core results: 447 passing results, not 447 fresh executions.
Binding/app used DebugUnitTest tasks; no release-JVM variant execution is claimed. Release lint has zero errors and two known
ChromeOsAbiSupport warnings. No installation, device/provider call, push delivery or hardware audio was tested.
The [field guide](../../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) selects this production APK;
the earlier Dev APK is retained historically. Signed Mac packages and backend scope remain unchanged.

## Hosted master devices

Saved SIP accounts identify their devices automatically in normal Firebase and no-Firebase builds. A native
Keystore P256 identity enrolls the installation, and a credential-derived account proof joins only matching SIP
accounts to the same realtime group. Presence setup preserves the original SIP settings, password and direct route.
Provider credentials upload only after explicit hosted-calling consent. “Receive calls here” can attach this device’s
generated route for an already-enabled shared gateway account without uploading or enabling the provider again.

The bounded authenticated realtime connection advertises readiness only when accounts are enabled and natively registered.
Computers take priority in automatic mode. Each keypad account shows a compact neutral receiving-calls row, an ellipsized destination with its full accessible
name, a short eligible “Receive here” action and automatic selection in a native overflow menu. The row uses 48 dp
touch targets and 8 dp top spacing; large text adapts naturally. Unknown observations show only “Reconnecting…”. Manual changes remain pending until a fresh server
observation confirms the selection; existing calls continue. Existing shared routes reconnect only after atomic native
idle removal and actual gateway registration. Their On/Off switch controls this device without pausing other devices.
One-second held polls and conflated native-state signals bound healthy readiness refreshes without overlapping requests.
The three-second authority deadline starts when each request starts, uses a sleep-aware monotonic clock and caps legacy
15-second replies. Independent heartbeats continue during slower presence, route or push maintenance; transient failures
retain authority only until its existing deadline, and known lost connectivity clears it immediately. Native instance
identities and exact applied gateway routes fence cached proofs, readiness headers and displayed masters after edits. A
fresh decision for another device suppresses newly arriving provider forks with branch-local 486; existing calls
continue. Suspended hosted phones use push fallback; no permanent foreground network service is added. The beta
accepts three saved-account claims per installation and eight members per shared account. Proofs and passwords
never enter UI state, logs or web storage. Live phone/computer ringing and physical-device background behavior
remain separate verification work.

## Exit app

Settings → Exit app stops calling until an explicit launcher open. Active calls require confirmation; saved accounts,
passwords and background-call preferences are preserved. A durable manual-exit gate suppresses FCM, service, incoming
notification and native startup/network entry points. Only opening the main app from its launcher clears that gate.
Native shutdown and own-device gateway release/token removal run off the UI thread. An independent three-second
watchdog terminates this application's process even if cleanup stalls; unreachable gateway cleanup is best effort
and shared provider accounts stay enabled. Android may start a bare process for system/Firebase callbacks, but those
callbacks cannot restart calling while the exit gate is set. This is application exit, not Android's privileged
system Force stop operation.

The staged production release is now **0.1.7 (version code 8)**; its current artifact and validation are recorded above.

Historical production validation: **0.1.6 (version code 7)** at
`build/releases/DringgPhone-0.1.6-arm64-v8a-release.apk`. It uses the same production signing certificate as 0.1.1,
the verified current native SIP core, Firebase, real audio and release shrinking. Release lint and all 185 app JVM tests in both Firebase flavors passed. APK/ELF
16 KB alignment, package/version and certificate continuity are verified. The final 0.1.6 development-signed `.smoke`
build passed two native engine cold starts with TLS verification configured, plus Exit/notification-entry-block/launcher-reopen
checks on the isolated Android 17 arm64 16 KB emulator. Eight device tests cover six compact UI layouts
(320/360 dp French light/dark, English and 2× text), route metadata and native identity lifecycle. The production package was not installed, and live provider calls, real FCM delivery
after Exit and multi-device ringing remain separate checks. Sanitized release and smoke evidence is beside the APKs.

## Launcher icon

The adaptive launcher icon uses the shared white Dringg handset on a blue gradient. Its native vector layers stay
sharp at every density; the 44 dp handset fits within the centered 66 dp safe zone on the 108 dp canvas. Android
supplies the launcher mask, and the foreground also supplies Android 13+ themed monochrome icons. Both debug and
release packages use the same artwork. The shared vector source is `assets/icons/dringg.svg` at the repository root.

## Structure
| Module | Path | What |
|---|---|---|
| `:core-logic` | `apps/android/core-logic` | Pure Kotlin/JVM (no Android dependency): the port of `DringgAppCore` / `dringg-app-core` - domain types, `AppState`, the pure `reduce`, `Store` (intents, account storage, restore), `IntentQueue` (serial intent queue), `DialPadModel`, `TransferSheetModel`, `HistoryModel`, `NetworkCoordinator` + `PathChangePolicy`, presentation (text sanitising, call-state table, call card, multi-call rows, transfer, history rows, account form validation, registration pill + notice, app status, audio notice, diagnostics report), design tokens (refreshed identity), `FakeEngine`. |
| `:dringg` | `bindings/kotlin` | The Kotlin binding + JNI shim (see `bindings/kotlin/README.md`). |
| `:app` | `apps/android/app` | Compose UI, `AppContainer` (composition root), `AppViewModel`, `NativeEngine` (EngineClient over the binding), Keystore secret store, Android network monitor, demo engine (debug only). |

`app/src/main/kotlin/org/dringg/phone/`
- `AppContainer.kt` (wiring: identity, prefs, secrets, store, intent queue, engine holder, log ring, network), `DringgApplication.kt`, `MainActivity.kt` (edge-to-edge).
- `engine/NativeEngine.kt` (binding -> domain mapping; DB refused by the core => runs without history and says why; TLS unavailable with a reason), `EngineHolder`.
- `security/SecretStorage.kt`: `AesGcmCipherBox` + `AndroidKeystoreKey` + `FileSecretStore` (see Credentials).
- `platform/AndroidPlatform.kt`: SharedPreferences, clock, `AndroidNetworkMonitor` (default-network callback -> path snapshots, DNS servers for the core).
- `platform/SystemCaBundle.kt`: export of the system CAs (`AndroidCAStore`, `system:` aliases) to the PEM bundle the core trusts (see TLS trust).
- `ui/`: `AppViewModel`, `DringgApp` (scaffold, bottom navigation Keypad/Calls/History/Contacts/Settings, incoming banner, microphone gate), `ContactsController` (contacts state and queued file operations), `theme/` (tokens -> Material 3 colour scheme, typography, shapes; icons), `components/`, `screens/` (Keypad, Calls + transfer sheet, History, Contacts, Settings + account form + Diagnostics).
- `telecom/CallIntegration.kt`: the SEAM for core-telecom (not implemented; TODO list there).
- `telecom/BackgroundCalling.kt`, `BackgroundCallingService.kt`: user opt-in, persistent SIP registration service and status/incoming notifications. `IncomingCallNotice.kt` selects and sanitizes the displayed caller; `IncomingCallActionReceiver.kt` queues notification declines.
- `push/HostedGateway*.kt` and `AccountPresenceProof.kt`: automatic installation enrollment and account-scoped realtime; explicit hosted provider upload; bounded HTTPS, encrypted gateway credentials, fail-closed native routing and safe UI projection. Optional `src/fcm/.../push` contains Firebase/token handling; `src/noFcm` keeps ordinary builds independent of Firebase.
- `src/debug/.../demo/DemoSupport.kt`: the scripted demo engine; `src/release/...` a stub (release builds contain no demo).

## Build, test, run (exact commands)

Current phone update: Android 0.1.7/code 8. The production APK is
`build/releases/android-direct-recovery-0.1.7-20261127/DringgPhone-0.1.7-direct-recovery-universal-release.apk`;
its production package/certificate match the preserved 0.1.6/code 7 baseline for an in-place update. Installed device state
was not inspected. Historic APKs are preserved; `.dev`/`.smoke` packages are separate test identities.

From the repository root (pnpm entries in `scripts/run.mjs`; `JAVA_HOME` defaults to Android Studio's JBR when unset; Gradle
runs `--offline`; extra arguments go to Gradle):
```
pnpm test:android            # JVM tests: :core-logic:test (200) :dringg:testDebugUnitTest (19) :app:testDebugUnitTest (22)
pnpm build:android           # :app:assembleDebug + lint of :app and :dringg (native when build/android/jniLibs/arm64-v8a/libdringg.so exists)
scripts/android-emulator.sh start    # headless AVD "dringg-test" (no-op when a device is connected); `stop` shuts down only what it started
pnpm dev:android             # installs the NATIVE debug app on the running device/emulator and starts it
pnpm test:android:device     # instrumented tests of :dringg and :app with the native core on the running device/emulator
```
`dev:android` and `test:android:device` need `build/android/jniLibs/arm64-v8a/libdringg.so` (`pnpm build:core:android`)
and a running device. Live tests (skipped and reported as skipped without these variables):
```
DRINGG_IT_PASSWORD_1002=...           # from infrastructure/sip-test-server/test-accounts.env (never printed)
DRINGG_IT_ANDROID_SERVER=10.0.2.2     # default: the host's 127.0.0.1 as seen from the emulator
DRINGG_IT_MEDIA=1                     # only when the server advertises an emulator-reachable address:
                                      #   (cd infrastructure/sip-test-server && EXTERNAL_ADDRESS=10.0.2.2 ./up.sh), restore with ./up.sh
DRINGG_IT_TLS_SERVER=127.0.0.1:5061   # TLS tests; needs `adb reverse tcp:5061 tcp:5061` (the server certificate names
                                      #   localhost/127.0.0.1/::1 only)
DRINGG_IT_TLS_MISMATCH_SERVER=10.0.2.2:5061   # expected to FAIL verification (name not in the certificate)
DRINGG_IT_TLS_CA=infrastructure/sip-test-server/certs/ca.crt   # the test CA, appended to a copy of the system bundle in the test only
```
Gradle directly:
```
cd apps/android
export JAVA_HOME="/Applications/Android Studio.app/Contents/jbr/Contents/Home"   # the only JDK on this machine
./gradlew --offline :core-logic:test :dringg:testDebugUnitTest :app:testDebugUnitTest
./gradlew --offline :app:assembleDebug -Pdringg.native=true        # with the real core (see bindings/kotlin/README.md)
./gradlew --offline :app:assembleDebug -Pdringg.demo=true          # debug build on the scripted demo engine (no native library)
./gradlew --offline :app:lintDebug :dringg:lintDebug
./gradlew --offline :dringg:connectedDebugAndroidTest :app:connectedDebugAndroidTest -Pdringg.native=true
./gradlew --offline :app:installDebug -Pdringg.native=true -Pdringg.nullAudio=true   # debug only: null sound device (headless emulator)
"$HOME/Library/Android/sdk/platform-tools/adb" shell am start -n org.dringg.phone.dev/org.dringg.phone.MainActivity
```
Native builds need CMake + Ninja for AGP: `cmake.dir=/opt/homebrew` in the git-ignored `apps/android/local.properties`
(details and the header override `-Pdringg.coreInclude` in bindings/kotlin/README.md).
Without `-Pdringg.native=true` and without `-Pdringg.demo=true` the app starts and shows "Engine failed: the phone engine
library is not part of this build" (truthful; nothing is faked). Demo mode shows a "Demo mode" line on every screen; in
it, domains containing `timeout` show the "No answer from the server" notice, `reject` a 403, destination `busy` a 486;
Settings > Diagnostics has "Simulate incoming call".

### Minified startup regression

Use `-Pdringg.localRelease=true` to exercise release shrinking with the local debug key and `.dev` identity.
This mode does not read `keystore.properties`. Add `-Pdringg.releaseSmoke=true` for the disposable
`org.dringg.phone.smoke` identity, preserving installed production/debug data:

```sh
pnpm release:android -Pdringg.localRelease=true -Pdringg.releaseSmoke=true
"$HOME/Library/Android/sdk/platform-tools/adb" install -r apps/android/app/build/outputs/apk/release/app-release.apk
python3 scripts/test-android-release-startup.py
```

The black-box test performs two cold launches, opens Diagnostics through the real UI, and requires engine ready,
verified TLS and zero saved accounts. It prints only a small result object, never the report. Use `--serial` when
multiple devices are connected. Do not add real accounts to the disposable smoke app. The test does not erase data,
request microphone access, place calls or enroll hosted calling. With optional `-Pdringg.fcm=true`, smoke builds reuse
the development Firebase resources; the smoke identity is not a registered Firebase client, so this is SIP startup
evidence only. Normal `.dev`/production builds retain their matching Firebase client resources.

The November 17 correction removes synchronized presence-set updates that R8 inlined into the native account
wrapper with invalid monitor exception handlers. ART rejected the entire wrapper class after the SIP core had
started, producing the contradictory “engine failed” diagnostics. Concurrent set operations preserve thread safety
without those monitor handlers. Startup preparation/factory failures now expose bounded stage/class/status/code
locations in Diagnostics, excluding exception messages, causes and source paths.

## Contacts (2026-11-16)

The Contacts tab works without a SIP account or a running SIP engine. Add and edit a required name and number/SIP
address, with optional email and multiline notes. Search matches all four fields; Copy puts the destination on the
clipboard; Call places a call on the keypad's selected account (or the default registered account) and opens Calls
when accepted. It uses the normal microphone prompt and engine/account/call-limit checks, preserves the keypad draft,
and shows any failure while remaining in Contacts. Deleting a contact asks
for confirmation. The editor, validation errors and import/export feedback are available in English and French.

Each contact shows server-reported availability with a colored dot and an accessible English/French label:
Available, Busy, Away, Offline or Unknown. The app subscribes through the keypad's selected registered SIP account,
falling back to the first registered account. Unsupported/failed subscriptions stay Unknown; a successful local
registration never implies that a contact is available. Offline requires a remote closed-presence notification.
Availability is advisory and does not disable Call.

While Contacts is in the foreground and the network is online, subscriptions cover the first 64 search matches.
A hint explains the limit when there are more matches and suggests narrowing the search. Changing the search,
contact destination or account reconciles the subscriptions; leaving Contacts, backgrounding the activity,
disconnecting or losing registration removes them and clears stale status. Delayed events from removed
subscriptions are ignored. Availability is transient and never enters contacts storage or exported CSV.

Contacts are stored in the app-private `files/contacts.csv`, beside the call database but with their own versioned
format and stable IDs. Debug and production packages have separate Android data directories. The model validates a
complete change before saving, replaces the file atomically, and publishes changes only after the save succeeds.
A corrupt or unreadable file blocks modifications until a successful reload; it is never silently replaced with an
empty book. No contacts permission, address-book access, synchronization service, or new dependency is required.

Import and Export use Android's document picker. Interchange is UTF-8 CSV with required `name,address` headers and
optional `email,notes`; `phone`, `number`, `phone number`, `sip` and `sip address` are accepted aliases for `address`.
Quoted commas, escaped quotes, multiline notes, CRLF and a UTF-8 BOM are supported. Telephone separators are
normalized. An import validates all records before saving, skips existing destinations, and reports imported/skipped
counts. SIP user names and parameters remain case-sensitive; scheme and host comparison is case-insensitive.
Export includes the whole address book even while search filters the list. Limits: 5 MiB CSV, 10,000 contacts,
256/1024/320/4096 UTF-8 bytes for name/address/email/notes. The same CSV format is used by desktop and iOS.

Core tests cover CRUD/reload, failed reads/writes, malformed imports, duplicate rules, strict UTF-8, atomic file
replacement and the shared `tests/fixtures/contacts` files. Controller tests cover filtered export, cancel and import
feedback; ViewModel tests verify direct calling, account selection, microphone-gate deferral and unavailable/failed calls.
Presence tests cover state mapping, the 64-contact limit, account/filter/network reconciliation, early and stale
callbacks, rapid disconnect/reconnect invalidation, failed-subscription retry suppression, and calling a contact whose reported state is Offline. Native picker/device interaction
and visual/TalkBack checks still require an Android device or emulator.

Validation on Windows (2026-11-16): all 217 `:core-logic:test` tests and 22 `:dringg:testDebugUnitTest` tests pass,
as do the 24 app tests in `org.dringg.phone.ui.*`, `org.dringg.phone.i18n.*` and `org.dringg.phone.engine.*`.
The debug APK assembles, `:app:lintDebug` reports no issues, and the contacts Compose instrumentation test compiles.
The modified JNI event and presence entry points pass an MSVC syntax check against the core and JDK headers; a
JVM test verifies the native callback parameter signature. This host has no Android NDK/core shared library or
connected device, so the APK is built without the native engine. Android native linking, instrumentation execution,
TalkBack rendering and live SIP presence still require a device/emulator and a core rebuilt from the same revision.
The complete app JVM
suite exposes three existing Windows-host failures in untouched file-replacement code: two `FileSecretStoreTest`
cases and `SystemCaBundleTest.writeKeepsSystemEntriesOnlySortedAndRewritesOnlyOnChange`. The contacts repository uses
atomic NIO replacement; its initial-save, overwrite and reload test passes on this host.

## Incoming ringtone

Incoming calls use the supplied Universfield clip, bundled as `app/src/main/res/raw/ringtone.mp3` (unchanged source `assets/audio/ringtone.mp3`). With the call service running, Android owns the insistent incoming CallStyle notification ringtone on the versioned `incoming-calls-v2` channel; the process MediaPlayer is stopped before posting. Without the service, the process-owned `RingtoneCallIntegration` keeps one MediaPlayer for all pending incoming calls. Subscriber-ordered state prevents an old Incoming snapshot from restarting playback after cancellation. Demo/injected/null-audio alerts remain silent.

Both owners use Android ringtone attributes and respect system ring volume, channel sound/blocking, silent and DND policy. The app does not change volume or audio routes. System-owned notification sound avoids relying on app playback from a background-started FCM service on Android 17. Audible playback and physical ring-volume/DND behavior still need executed hardware evidence.

Incoming notifications provide Answer/Decline and a restricted call screen. Optional full-screen access in Settings permits lock-screen presentation; while the phone is in use Android may show a persistent heads-up call banner. The screen retains Hang up through the answered call and requires unlocking before opening the full app. Direct immutable Activity intents and process-session validation prevent stale Answer/open actions; core calls remain on serial IO. Telecom is a separate follow-up. See [the current validation record](../../docs/ANDROID_BACKGROUND_CALLS.md).

## Background incoming calls (2026-11-16)

The reported issue was clarified as Android **Force stop / Stop**. Android intentionally terminates the app and its
services; users must reopen Dringg Phone to receive calls again. The background service handles ordinary activity
closure and does not bypass explicit Force stop / Stop.

In Settings > Incoming calls, enable **Receive calls in the background** and allow notifications. This is off by
default, including after an upgrade. The app then shows an ongoing status notification and keeps the shared SIP
engine running when the activity closes or is removed from recent apps. SIP accounts still need to register and
the device needs a network connection. The status notification reports startup, waiting for registration, listening,
no enabled accounts, or an unavailable engine; it does not claim that an unregistered account is reachable.

An incoming CallStyle notification offers **Answer** and **Decline** and opens the limited call screen. Visible Answer
requires microphone permission and acknowledged microphone foreground capability before answering. Decline uses an explicit, immutable, process-session-scoped action
on the serial engine queue. The notice disappears when the call is answered, declined, cancelled, connected, or the
engine stops; with multiple incoming calls it follows the oldest unhandled call. Disabling the setting removes
waiting for new calls while preserving a call-owned microphone service until its answered call ends.

`BackgroundCallingService` is non-exported, uses `stopWithTask=false` and requests `START_STICKY` recovery after
system process reclamation. It promotes itself before starting the engine, whose startup and account restoration
run off the main thread. Its `specialUse` type declares persistent SIP registration while awaiting calls from
providers without push support; `phoneCall` is reserved for the future ongoing Telecom integration. A partial
wake lock is held only for enabled accounts or live calls, renewed every five minutes with a ten-minute timeout,
and released when no longer needed or when the service stops.

This service uses more battery. Android Doze and manufacturer battery managers can still delay or block network
access. The setting links to Android battery optimization settings so the user can allow background operation;
it does not silently change battery policy. Android **Force stop** and the system task manager's **Stop** require
reopening the app. Service-only mode has no boot restart. There is no app boot receiver, alarm restart, Telecom or
guarantee of deep-sleep delivery. Optional hosted FCM support is described below. See
[the implementation and validation record](../../docs/ANDROID_BACKGROUND_CALLS.md)
for executed checks and the remaining hardware tests.

Behavior validation passed 221 core-logic, 26 binding and 75 app JVM tests in each default/FCM variant, native debug
assembly, debug/release Kotlin compilation and zero-warning lint. Android 17 / API 37 arm64 evidence includes 9 native
lifecycle/callback checks rerun against the fixed core and two actual native TCP reset cases with 87 assertions.
Earlier checks included 2 real-service tests with a silent injected engine and 1 real Google Play Services/Firebase token test. The automatic wake test
checks its 30-second expiry and absence of phantom calls. R8 release code/minification passed; no signed release
APK was built or published. A separate live zero-account FCM fixture also passed: HTTPS enrollment/token 204,
ordinary process death, actual server send, a new process/service without an Activity or phantom call, 30.1-second
wake expiry and precise fixture cleanup. Final synthetic SIPv8 then passed the actual AGI/FCM → new Android process →
TLS registration → incoming SIP/180 path, exactly one phone attempt, no recovery until the first Ended event, caller
cancellation/notice retraction, lease expiry and complete cleanup. A later wake-only recovery was outside the call.
These checks do not establish external-provider calls, audible playback/media, physical-device/Doze behavior or Force stop bypass.

## Optional Firebase and hosted calling

The separate Firebase project `dringgphone` has Android clients for production and debug packages. Its ignored client
configuration is `app/google-services.json`; FCM builds require it (or `-Pdringg.firebaseConfig=/path/to/config`).
Use `-Pdringg.fcm=true` to include Messaging 26.0.2. Ordinary builds have no Google runtime dependency.

FCM builds add **Hosted incoming calls** at `https://phone.dringg.com` with TLS SIP gateway `phone.dringg.com:5061`. Choose an existing saved SIP account and confirm its provider-credential upload. Installation enrollment and matching-account realtime already happen automatically using the Keystore P256 identity and credential-derived proof, while provider upload remains a separate consented action. A ready, server-acknowledged FCM token still gates reading/uploading the saved provider password. A bounded in-memory consent request completes after an asynchronous token arrives, rejects account edits and is cancelled on process death. Device identity and generated gateway credentials stay encrypted in no-backup storage.

Hosted routing and On/Off availability are separate. Off unregisters/persists locally before requesting an upstream pause, keeps its route on network failure and shows pending remote state. Use direct SIP instead preserves the existing On/Off choice. Disconnect hosted calling and go offline turns hosted profiles off before remote revocation; it does not restore online direct registration. The UI separately shows Phone → Dringg and the gateway’s timestamped Provider observation.

The UI discloses server credential storage, gateway routing, pending provider/delivery verification and linked-device
effects of removal. Failed remote deletion preserves the route for retry. Unknown hosted metadata blocks native
direct-registration fallback and local original-account deletion. Account changes wait for calls to finish. Only a
real SIP INVITE rings; high-priority fresh data-only FCM messages request a bounded service wake.

Gateway source is in `infrastructure/hosted-push-gateway`. The authorized beta is deployed; public HTTPS, SIP TLS,
network isolation and real server-to-Firebase-to-cold-Android wake have executed evidence. The bounded endpoint-readiness
image is deployed and the fixed debug APK is built. Final SIPv8 passed cold-process incoming, caller cancellation,
notice retraction and bounded lease expiry with one phone leg. External-provider call forwarding, audible ringing,
media and physical Doze behavior remain open gates. Earlier beta records used operator-managed fixture setup;
current saved-account realtime setup runs automatically. Distribution-signed releases are built locally; no APK was published. See
[the Android record](../../docs/ANDROID_BACKGROUND_CALLS.md) and the gateway deployment guide.

## TLS trust (system certificate authorities)
The core has no Android system trust store (`DG_TLS_TRUST_SYSTEM` returns `DG_ERR_INVALID_STATE` with TLS on Android), and
nothing is shipped or downloaded. At engine start the app exports the device's SYSTEM CAs (the `AndroidCAStore` KeyStore,
aliases `system:` only; user-added `user:` CAs are not trusted, like any app targeting API 24+ without a network security
config) to `noBackupFilesDir/tls/system-ca-bundle.pem` (PEM, sorted by alias, rewritten atomically only when the set
changes, e.g. after a system update or when the user disables a CA) and creates the engine with `enable_tls = 1`,
`DG_TLS_TRUST_FILE_ONLY` and that file (`platform/SystemCaBundle.kt`, `AppContainer.native`). Certificates are always
verified (chain + host name). If the store cannot be read or the core refuses the bundle, the engine runs without TLS and
the account form says why. Settings > Diagnostics shows "TLS: on/off; trust: ...; certificate authorities: N; bundle file:
present/missing" (never the contents). The emulator image (Android 17) has 120 system CAs. Revocation is not checked (core).

## DNS
At engine start the app passes the active network's DNS servers (`LinkProperties.dnsServers`, IPv4 and non-link-local IPv6,
at most 4) as `dns_servers`. The core keeps an explicit list for the engine's lifetime (dringg.h). When the default
network's DNS servers change later (Wi-Fi -> cellular), the engine is NOT re-created (that would end live calls and every
account would have to be re-added): the change is logged in Diagnostics ("the network's DNS servers changed ... until
the app is restarted"), and host-name accounts resolve with the old servers until the next app start. Accounts with IP
literals are unaffected. Follow-up: re-create the engine on a DNS change when no call is in progress, or let the core
accept new servers on `dg_engine_handle_network_change`.

## Version pins (`gradle/libs.versions.toml`)
Gradle 9.6.1 (wrapper), AGP 9.3.3 (built-in Kotlin), Kotlin 2.4.21 (+ Compose compiler plugin 2.4.21), coroutines
1.11.0, AndroidX core-ktx 1.18.0, activity-compose 1.13.0, lifecycle 2.11.0, Compose UI/foundation 1.12.1,
Material 3 1.4.0, material-icons-core 1.7.8, JUnit 4.13.2, androidx.test core/runner/rules 1.7.0, ext-junit 1.3.0,
espresso-core 3.7.0 (androidTest only, pinned above the 3.5.0 that compose ui-test pulls in: 3.5.0 calls
`InputManager.getInstance()`, which no longer exists on Android 17 / API 37, and every Compose test failed with
`NoSuchMethodException`; 3.7.0 was already in the Gradle cache).
All were already in the local Gradle cache as one consistent set (the same AGP/Kotlin/Compose combination built here
without a single download); compatibility was confirmed by building, linting and testing with compileSdk 37 (no AGP
"untested compileSdk" warning). The official release notes were not consulted online (no network use beyond Maven).
Not used (not needed): Turbine, navigation-compose, datastore, material-icons-extended, core-telecom (later).

## Design identity
Same refreshed identity as the desktop app (`docs/specifications/ui-design-system.md` amendment 3; values from
`apps/desktop/crates/dringg-app-core/src/design/mod.rs`, ported 1:1 into `core-logic` `design/Tokens.kt` and pinned by the
token tests): violet-tinted palette (accent #5746E0 / #A69BFF, bg #F5F5FA / #0E0E14), radii 6/10/14/20, header with
initials badge + tinted state pill per account, icon navigation with the accent-tinted selected pill, round 64 dp dial keys
with pressed scale/tint and long-press haptics, pill call button 56 dp tall, call cards and incoming banner with 20 dp
radius and pill actions. Mobile type scale (spec 3, 12/13/16/17/22/34 sp) on the Material roles the spec names. No
Material default palette and no dynamic colour. One deliberate deviation: the pill tint is opaque 6 % (light) / 18 %
(dark) instead of the desktop's 14 % alpha, because 14 % leaves `state-ok` text at 4.1:1 in light mode; a test now pins
>= 4.5:1 for every state colour on its tint.

## Credentials
Passwords are encrypted with AES-256-GCM using a non-exportable key in the Android Keystore (alias
`<applicationId>.sip`, StrongBox when available) and stored one file per account in `noBackupFilesDir/credentials`
(`version || IV || ciphertext+tag`, the account uuid as associated data, atomic rename). No EncryptedSharedPreferences.
Backup and device transfer are disabled (`allowBackup=false`, data extraction rules exclude everything). The password is
read at engine start and handed to the core only (`dg_account_config.password`); it is never in `AppState`, logs or
`toString` output. Non-secret account settings live in the core's SQLite database (`filesDir/dringg.sqlite`, ADR 0004);
"this account has a password" is a hint in SharedPreferences (the core has no such field).

## Permissions
`RECORD_AUDIO` is requested only when the user first places or answers a call (or calls back), after a short rationale;
outgoing placement retains the existing microphone-off behavior, while incoming Answer waits for access and leaves the call ringing/declinable on denial.
`ACCESS_LOCAL_NETWORK` (Android 17) is declared but not requested yet (see Verified).
`POST_NOTIFICATIONS` is requested on Android 13+ only when enabling background or hosted calling; denial leaves that setting
off and offers the app's system settings. The manifest declares `FOREGROUND_SERVICE`, `FOREGROUND_SERVICE_SPECIAL_USE`
and `WAKE_LOCK` for the opted-in registration service. `FOREGROUND_SERVICE_MICROPHONE` is added only after visible Answer; no microphone is opened merely to ring. `USE_FULL_SCREEN_INTENT` supports the limited incoming screen, with API34+ access status/action in Settings and notification fallback. Its receiver, call Activity and service are non-exported. No `MANAGE_OWN_CALLS`, default-dialer role or direct battery-exemption request is used.

## Accessibility
Every control has a TalkBack name matching the other apps ("Call", "Delete", "Mute" with state on/off, dial keys "2, A B
C", "star", "pound", long-press "Type plus"); state pills read text + SIP detail; the incoming banner is an assertive live
region ("Incoming call from Bob"); history rows read the full sentence with Call back / Copy / Delete actions; headings
are marked. Sizes are sp/dp with minimum heights only (text grows with the font scale), touch targets >= 48 dp,
landscape uses a two-column keypad, reduced motion (animator scale 0) removes the ring pulse and spinners.

## Verified vs not verified (AND-002, 2026-11-14)
Verified on this machine:
- JVM: `pnpm test:android` = 241 tests (core-logic 200, binding 19, app 22: incl. `SystemCaBundleTest` PEM writer, alias
  filter, rewrite-only-on-change), 0 failures; `assembleDebug` native and JVM-only; lint 0 errors (binding: 1 warning,
  ChromeOS x86_64 ABI).
- Emulator (AVD `dringg-test`, Android 17 / API 37, arm64-v8a, 16 KB pages, headless), native build, `pnpm test:android:device`:
  - default server config (`EXTERNAL_ADDRESS=127.0.0.1`): binding 12 passed / 3 skipped (calls), app 9 passed / 1 skipped
    (end-to-end call);
  - server restarted with `EXTERNAL_ADDRESS=10.0.2.2` (restored afterwards, smoke test passed): binding 15/15, app 10/10:
    `ComposeFlowsTest` 4, `KeystoreSecretStoreTest` 2, `SystemCaTlsTest` 3 (bundle 120 system CAs / 180497 bytes, not
    rewritten when unchanged; TLS 1002@127.0.0.1:5061 via `adb reverse` FAILS with system CAs only "503 SSL certificate
    verification error (PJSIP_TLS_ECERTVERIF)" and REGISTERS (200) with the test CA appended; 1002@10.0.2.2:5061 fails
    verification even with the test CA because the server certificate names only localhost/127.0.0.1/::1 = correct),
    `NativeEndToEndTest` 1 (UI: account form -> "Registered" pill -> dial 600 -> card "Connected", duration 00:00 -> 00:02,
    RTP rx/tx 131/131 -> End call -> History row "Outgoing, 600@10.0.2.2, ... duration 00:02").
  - `pnpm dev:android` installs and starts the native app; it writes `files/dringg.sqlite` and `no_backup/tls/system-ca-bundle.pem`.
NOT verified: real audio (every emulator call used the null sound device; OpenSL ES untested), a physical device,
Telecom/core-telecom (not implemented), Doze and OEM battery managers,
any visual check (no screen capture here; the owner checks visuals), TalkBack/large-font/landscape, x86_64.
The background service was added after this AND-002 record; its separate evidence and limits are tracked in
[`docs/ANDROID_BACKGROUND_CALLS.md`](../../docs/ANDROID_BACKGROUND_CALLS.md).

**Android 17 local network access.** On API 37 every packet to a private address fails with `EPERM` ("Operation not
permitted", seen as `pjsua_acc_set_registration ... pj_status 120001`) unless the RUNTIME permission
`android.permission.ACCESS_LOCAL_NETWORK` (group NEARBY_DEVICES, dangerous) is granted. The manifest declares it; the tests
grant it through UiAutomation; the app does NOT request it yet, so on Android 17 a PBX on the LAN (or the emulator's
10.0.2.2) is unreachable until the user grants it in Settings > Apps. Public servers are not affected.

## Follow-up tasks
1. Runtime request of `ACCESS_LOCAL_NETWORK` (Android 17) with a rationale, ideally only for accounts whose server resolves
   to a private address; the account notice should say why registration fails ("Operation not permitted").
2. Telecom via `androidx.core:core-telecom` (AND-010): `CallsManager` behind `telecom/CallIntegration.kt`.
3. Foreground service opt-in (AND-009, ADR 0007): implemented; complete physical-device, screen-off, process-recovery,
   Doze and OEM battery-manager validation recorded in `docs/ANDROID_BACKGROUND_CALLS.md`.
4. Audio routing / Bluetooth (AND-012): speaker, earpiece, headset, Bluetooth via CallEndpoint/AudioManager (the in-call
   Speaker control and Settings > Audio are placeholders now).
5. Notifications (AND-011): CallStyle Answer/Decline, limited call screen, optional full-screen access and system-owned ringing are implemented. Focused JVM checks and 9 isolated Android screen/service checks pass; verify audible/automatic lock-screen and actual media behavior on hardware. System Telecom integration remains open.
6. `tel:` / `sip:` links (AND-013): intent filters that prefill the keypad, hostile URIs refused.
7. TLS: done with the exported system CAs (see TLS trust); open: user-added CAs (opt-in?), revocation (core), a core-side
   Android trust store (CORE-040) would make the export unnecessary.
8. Real-device checks: TalkBack, font scale 200 %, landscape/tablet two-pane, Doze, OEM battery managers, StrongBox.
9. DNS: re-create the engine (or let the core take new servers) when the network's DNS servers change (see DNS).

## Release build

`pnpm release:android` builds the minified, signed APK at `app/build/outputs/apk/release/app-release.apk`
(application id `org.dringg.phone`, installs next to the debug build `org.dringg.phone.dev`).

Signing is read from the git-ignored `apps/android/keystore.properties` (`storeFile`, `storePassword`, `keyAlias`,
`keyPassword`; `storeFile` relative to `apps/android`). The keystore (`keys/*.jks`) and that file are never committed.
Back both up: Android only installs an update over an existing app when it is signed with the same key. Without the
properties file the release APK is built unsigned (a warning says so) and cannot be installed.

Verified 2026-11-15 on the arm64 emulator (Android 17): the release APK installs, starts, and Diagnostics reports
"Engine ready" (the code shrinker keeps the JNI entry points). Not verified in release: registration, calls, audio.

## Languages (English base, French)
- Screen texts: `app/src/main/res/values/strings.xml` (English) and `values-<lang>/strings.xml`; `res/xml/locales_config.xml` lists the languages for the per-app language setting (Android 13+). Other device languages fall back to English.
- Sentences produced by `core-logic` (status pills, notices, errors, history times): `core-logic/.../i18n/` (`Strings` interface, `EnglishStrings`, `FrenchStrings`, `L10n`); the app points `L10n` at the Android locale in `syncLanguage()` (Application and activity `onCreate`; a locale change re-creates the activity).
- Add a language: `values-xx/strings.xml`, one `<locale>` in `locales_config.xml`, one `XxStrings : Strings` listed in `L10n.all`. `LocalisationTest` (core-logic) and `StringsParityTest` (app) fail on a missing or untranslated key.
- A new language must also be added to `localeFilters` in `app/build.gradle.kts` (otherwise the libraries' translations for it are stripped from the APK). `StringsParityTest` fails if `localeFilters` and `locales_config.xml` differ.
- Not translated: log text, SIP/TLS/SRTP tokens, the diagnostics report, demo-mode texts, the brand name.

## Incoming screen validation update (2026-11-16)

Native FCM debug/app-test assembly and zero-warning/error lint passed. Focused checks passed 7 ringtone ownership, 3 incoming-session policy and 66 core Store tests. A separate disposable Android 17/API37 arm64/16KB AVD passed 6 incoming-screen cases, 2 CallStyle/service cases and 1 visible Answer with POST_NOTIFICATIONS denied. These use a silent fake engine and do not validate audible playback or media. They cover actual runtime mic grant continuation, denial, stale sessions, queued cancellation, long caller controls, microphone-type promotion and call-owned end cleanup. The real-account AVD was preserved. Secure-PIN, automatic locked-screen launch, actual microphone/media and physical-device audio/Doze remain unverified; see the [Android record](../../docs/ANDROID_BACKGROUND_CALLS.md).

## Saved-account setup and Offline validation

The automatic saved-SIP setup/independent availability patch is implemented in source; all 113 app JVM tests (18 suites, no failures/errors/skips), native FCM debug assembly and zero-warning/error lint pass. Disposable Android Keystore instrumentation passed 1/1 with four Python/four Java proof verifications, retry/reconstruction/revocation coverage and zero SIP accounts. The revised schema5 backend is deployed and all 9 metadata-only public HTTPS enrollment smoke checks passed with exact cleanup. The final debug APK was updated with -r on the real-account emulator without clearing data; real-provider hosted routing/media still requires explicit user enable/test. Backend source passed 134 tests and actual isolated Asterisk unregister/resume proof. These results do not establish a live external-provider pause or new client enrollment. Legacy administrator invitations remain an internal operator/test mechanism. See the [current Android record](../../docs/ANDROID_BACKGROUND_CALLS.md).

Current handoff: **113/113 app JVM tests**, zero-warning/error lint and debug build passed. Native FCM debug APK
SHA256 `aa6db40e8dc7b7a19e9a81b14436fbcd25d21fbd64555a722cab01e322ebc313`; backend image
`3839918f94165a9e543169a0409a4dff3b99864e8ab0b5570db3fd9404dbf07a` is deployed. Nine public automatic-enrollment/
revocation smoke checks passed with exact cleanup. The final APK was installed with `-r` on emulator-5554 with
unchanged UID and preserved data, then launched. Real-provider hosted routing/media and physical-hardware behavior
remain unverified; provider credentials still require the user’s explicit account enable/test.

## Direct SIP peer-withdrawal recovery (2026-11-26)

The client negotiates an account-scoped withdrawal epoch, then uses the existing serial engine queue for one guarded
registration refresh on the remaining enabled direct master. Identity/routing/authority checks and live-call deferral
preserve account settings and active calls. 447 JVM tests, compilation and lint pass. The schema9 coordination backend
is deployed in France (2026-11-27), with public HTTPS health passed; real-device/provider recovery remains unverified.
Its public SIP 5061 reachability check has a separate unresolved limit; ordinary direct recovery uses HTTPS coordination.
See [ADR 0018](../../docs/architecture/decisions/0018-direct-sip-registration-recovery.md) and [TEST_REPORT.md](../../docs/TEST_REPORT.md).
The [backend deployment receipt](../../build/releases/direct-recovery-gateway-20261127.json) records successful
schema9 cutover/HTTPS coordination and the separate unresolved public gateway SIP 5061 check.

The prepared field-test APK is
`build/field-tests/2026-11-26-direct-recovery/Android/20261126T221809Z/DringgPhone-0.1.6-dev-direct-recovery-universal.apk`
(SHA256 `ed88836c977e551e936eeabc204ac1e23fb4b98ca1150eb5754012c1c98ad7f5`). It uses the separate
`org.dringg.phone.dev` identity, version `0.1.6-dev`/code 7 and the existing local development certificate; it requires
Android 8/API 26+ and contains current-source arm64-v8a and x86_64 native cores. The APK includes native SIP and FCM,
with demo and null audio disabled. Assembly, lint, signature, native-library alignment and packaged recovery/header
checks passed. No install, device/emulator launch, live registration/call, FCM delivery or WeAccess recovery was executed
for this artifact. The existing production APK/signing identity is unchanged. Use an ordinary direct account for the
test; account-scoped coordination does not require uploading provider credentials for hosted calling. See the
[field-test guide](../../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) and
[build receipt](../../build/field-tests/2026-11-26-direct-recovery/Android/20261126T221809Z/BUILD-RECEIPT.json).
