# Dringg Phone for Android

Kotlin + Jetpack Compose (Material 3 components, Dringg theme from the design tokens), single activity, minSdk 26
(Android 8), target/compile SDK 37. Package `org.dringg.phone`; debug builds use `org.dringg.phone.dev` (own data, own
Keystore alias). No DI framework or analytics. Default builds use AndroidX/Kotlin only; optional `-Pdringg.fcm=true`
builds add Firebase Messaging for hosted incoming calls, with collection/auto-init disabled until explicit opt-in.
The SIP engine is the native C++ core, reached through the Kotlin binding and JNI shim in `bindings/kotlin`.

## Structure

| Module | Path | What |
|---|---|---|
| `:core-logic` | `apps/android/core-logic` | Pure Kotlin/JVM (no Android dependency): the port of `DringgAppCore` - domain types, `AppState`, the pure `reduce`, `Store` (intents, account storage, restore), `IntentQueue`, `DialPadModel`, `TransferSheetModel`, `HistoryModel`, `NetworkCoordinator` + `PathChangePolicy`, presentation (text sanitising, call-state table, call cards, transfer, history rows, account form validation, registration pill + notice, app status, audio notice, diagnostics report), design tokens, `FakeEngine`. |
| `:dringg` | `bindings/kotlin` | The Kotlin binding + JNI shim (see `bindings/kotlin/README.md`). |
| `:app` | `apps/android/app` | Compose UI, `AppContainer` (composition root), `AppViewModel`, `NativeEngine` (EngineClient over the binding), Keystore secret store, Android network monitor, demo engine (debug only). |

`app/src/main/kotlin/org/dringg/phone/`
- `AppContainer.kt` (wiring: identity, prefs, secrets, store, intent queue, engine holder, log ring, network), `DringgApplication.kt`, `MainActivity.kt` (edge-to-edge).
- `engine/NativeEngine.kt` (binding to domain mapping; a database refused by the core runs without history and says why; TLS unavailable with a reason), `EngineHolder`.
- `security/SecretStorage.kt`: `AesGcmCipherBox`, `AndroidKeystoreKey`, `FileSecretStore` (see Credentials).
- `platform/AndroidPlatform.kt`: SharedPreferences, clock, `AndroidNetworkMonitor` (default-network callback to path snapshots, DNS servers for the core).
- `platform/SystemCaBundle.kt`: export of the system CAs to the PEM bundle the core trusts (see TLS trust).
- `ui/`: `AppViewModel`, `DringgApp` (scaffold, bottom navigation Keypad/Calls/History/Contacts/Settings, incoming banner, microphone gate), `ContactsController`, `theme/` (tokens to Material 3 colour scheme, typography, shapes, icons), `components/`, `screens/` (Keypad, Calls + transfer sheet, History, Contacts, Settings + account form + Diagnostics).
- `telecom/CallIntegration.kt`, `TelecomCallIntegration.kt`, `AndroidTelecomDriver.kt`, `CallAudioState.kt`: Jetpack `androidx.core:core-telecom` call registration and live audio-endpoint routing (speaker, earpiece, wired headset, Bluetooth) alongside `RingtoneCallIntegration`. `telecom/BackgroundCalling.kt` and `BackgroundCallingService.kt`: opt-in persistent SIP registration service with status/incoming notifications. `IncomingCallNotice.kt` selects and sanitizes the displayed caller; `IncomingCallActionReceiver.kt` queues notification declines.
- `push/HostedGateway*.kt`, `AccountPresenceProof.kt`: automatic installation enrollment and account-scoped realtime, explicit hosted provider upload, bounded HTTPS, encrypted gateway credentials, fail-closed native routing. `src/fcm/.../push` holds Firebase/token handling; `src/noFcm` keeps ordinary builds independent of Firebase.
- `src/debug/.../demo/DemoSupport.kt`: the scripted demo engine; `src/release/...` a stub (release builds contain no demo).

## Prerequisites

- JDK: `JAVA_HOME` defaults to Android Studio's JBR when unset (`/Applications/Android Studio.app/Contents/jbr/Contents/Home` on macOS). Gradle runs `--offline`, so dependencies must already be in the local Gradle cache.
- Native builds need the core library `build/android/jniLibs/arm64-v8a/libdringg.so` (`pnpm build:core:android`) and CMake + Ninja for AGP: set `cmake.dir=/opt/homebrew` in the git-ignored `apps/android/local.properties` (details and the header override `-Pdringg.coreInclude` in `bindings/kotlin/README.md`).
- Version pins are in `gradle/libs.versions.toml` (Gradle wrapper, AGP built-in Kotlin, Compose). `espresso-core` is pinned to 3.7.0 for androidTest: the 3.5.0 that Compose ui-test pulls in calls `InputManager.getInstance()`, which no longer exists on Android 17 / API 37.

## Build, test, run

From the repository root (pnpm entries are in `scripts/run.mjs`; extra arguments go to Gradle):
```
pnpm test:android            # JVM tests: :core-logic:test :dringg:testDebugUnitTest :app:testDebugUnitTest
pnpm build:android           # :app:assembleDebug + lint of :app and :dringg (native when build/android/jniLibs/arm64-v8a/libdringg.so exists)
scripts/android-emulator.sh start    # headless AVD "dringg-test" (no-op when a device is connected); `stop` shuts down only what it started
pnpm dev:android             # installs the NATIVE debug app on the running device/emulator and starts it
pnpm test:android:device     # instrumented tests of :dringg and :app with the native core on the running device/emulator
```
`dev:android` and `test:android:device` need `libdringg.so` (`pnpm build:core:android`) and a running device. Live tests
are skipped (and reported as skipped) without these variables:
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
export JAVA_HOME="/Applications/Android Studio.app/Contents/jbr/Contents/Home"
./gradlew --offline :core-logic:test :dringg:testDebugUnitTest :app:testDebugUnitTest
./gradlew --offline :app:assembleDebug -Pdringg.native=true        # with the real core (see bindings/kotlin/README.md)
./gradlew --offline :app:assembleDebug -Pdringg.demo=true          # debug build on the scripted demo engine (no native library)
./gradlew --offline :app:lintDebug :dringg:lintDebug
./gradlew --offline :dringg:connectedDebugAndroidTest :app:connectedDebugAndroidTest -Pdringg.native=true
./gradlew --offline :app:installDebug -Pdringg.native=true -Pdringg.nullAudio=true   # debug only: null sound device (headless emulator)
"$HOME/Library/Android/sdk/platform-tools/adb" shell am start -n org.dringg.phone.dev/org.dringg.phone.MainActivity
```
Without `-Pdringg.native=true` and without `-Pdringg.demo=true` the app starts and shows "Engine failed: the phone engine
library is not part of this build" (nothing is faked). Demo mode shows a "Demo mode" line on every screen; in it, domains
containing `timeout` show the "No answer from the server" notice, `reject` a 403, destination `busy` a 486; Settings >
Diagnostics has "Simulate incoming call".

### Minified startup regression

`-Pdringg.localRelease=true` exercises release shrinking with the local debug key and `.dev` identity; it does not read
`keystore.properties`. Add `-Pdringg.releaseSmoke=true` for the disposable `org.dringg.phone.smoke` identity, which
preserves installed production/debug data:
```sh
pnpm release:android -Pdringg.localRelease=true -Pdringg.releaseSmoke=true
"$HOME/Library/Android/sdk/platform-tools/adb" install -r apps/android/app/build/outputs/apk/release/app-release.apk
python3 scripts/test-android-release-startup.py
```
The black-box test performs two cold launches, opens Diagnostics through the real UI, and requires engine ready, verified
TLS and zero saved accounts. It prints only a small result object, never the report. Use `--serial` when several devices
are connected. Do not add real accounts to the smoke app. The test does not erase data, request microphone access, place
calls or enroll hosted calling. With `-Pdringg.fcm=true`, smoke builds reuse the development Firebase resources; the smoke
identity is not a registered Firebase client, so this is SIP startup evidence only.

## Release build

`pnpm release:android` builds the minified, signed APK at `apps/android/app/build/outputs/apk/release/app-release.apk`
(application id `org.dringg.phone`, installs next to the debug build `org.dringg.phone.dev`).

Signing is read from the git-ignored `apps/android/keystore.properties` (`storeFile`, `storePassword`, `keyAlias`,
`keyPassword`; `storeFile` relative to `apps/android`). The keystore (`keys/*.jks`) and that file are never committed.
Back both up: Android only installs an update over an existing app when it is signed with the same key. Without the
properties file the release APK is built unsigned (a warning says so) and cannot be installed. Debug (`.dev`) and
`.smoke` packages are separate identities with their own data and signatures.

## Optional Firebase and hosted calling

The Firebase project `dringgphone` has Android clients for production and debug packages. Its ignored client
configuration is `app/google-services.json`; FCM builds require it (or `-Pdringg.firebaseConfig=/path/to/config`).
`-Pdringg.fcm=true` includes Firebase Messaging; ordinary builds have no Google runtime dependency.

FCM builds add **Hosted incoming calls** at `https://phone.dringg.com` with TLS SIP gateway `phone.dringg.com:5061`.
Choose an existing saved SIP account and confirm its provider-credential upload. Installation enrollment and
matching-account realtime happen automatically, using the Keystore P256 identity and a credential-derived proof; provider
upload stays a separate consented action. A ready, server-acknowledged FCM token gates reading/uploading the saved
provider password. A bounded in-memory consent request completes after an asynchronous token arrives, rejects account
edits and is cancelled on process death. Device identity and generated gateway credentials stay encrypted in no-backup
storage. Gateway source is in `infrastructure/hosted-push-gateway`; see its README and `DEPLOYMENT.md`, and
[the Android background-call record](../../docs/ANDROID_BACKGROUND_CALLS.md).

**Master devices.** Saved SIP accounts identify their devices automatically (Firebase and no-Firebase builds). A
credential-derived account proof joins only matching SIP accounts to the same realtime group; presence setup preserves the
original SIP settings, password and direct route. "Receive calls here" attaches this device's generated route to an
already-enabled shared gateway account without uploading the provider again. The bounded authenticated realtime
connection advertises readiness only when accounts are enabled and natively registered. Computers take priority in
automatic mode; manual changes stay pending until a fresh server observation confirms them, and existing calls continue.
A fresh decision for another device suppresses newly arriving provider forks with a branch-local 486. Suspended hosted
phones use push fallback; no permanent foreground network service is added. The beta accepts three saved-account claims per
installation and eight members per shared account. Proofs and passwords never enter UI state, logs or web storage.

**Routing and availability.** Hosted routing and On/Off availability are separate. Off unregisters/persists locally before
requesting an upstream pause, keeps its route on network failure and shows pending remote state. "Use direct SIP instead"
preserves the existing On/Off choice. "Disconnect hosted calling and go offline" turns hosted profiles off before remote
revocation; it does not restore online direct registration. The UI discloses server credential storage, gateway routing
and the effects of removal on linked devices. Failed remote deletion preserves the route for retry. Unknown hosted
metadata blocks native direct-registration fallback and local original-account deletion. Account changes wait for calls to
finish. Only a real SIP INVITE rings; high-priority data-only FCM messages request a bounded service wake.

**Direct SIP peer-withdrawal recovery.** The client negotiates an account-scoped withdrawal epoch, then uses the serial
engine queue for one guarded registration refresh on the remaining enabled direct master. Identity, routing and authority
checks and live-call deferral preserve account settings and active calls. Ordinary direct recovery uses HTTPS
coordination and does not need hosted credential upload. See
[ADR 0018](../../docs/architecture/decisions/0018-direct-sip-registration-recovery.md).

## Move to device and call pickup

**Move to device** parks an active call with a blind transfer to the account's parking code (Settings > account, "Move
calls between devices": code such as `8{slot}` and slot range such as `701-720`) and offers it through the gateway's
`/v1/handoff/*` endpoints to the account's other devices; the first to take over dials the slot, otherwise this device
dials it back. The model (port of the desktop's, same phases and timings) is `core-logic/.../handoff/`; it is owned by
`AppContainer.handoff` and runs on the intent queue; the gateway client is fetched on every sync revision change by
`HostedGatewayController`. A target shows "Take over call from {device}" in the app, and through the incoming-call
notification and limited call screen when the background service is running. **Pick up** (contact row, while the contact
rings) dials the account's "Call pickup code" followed by the extension. Retrieve, takeover and pickup calls show the real
party (`PartyMemo`); history rows and the engine log come from the core and still show the dialled slot or code.

Limit: a phone whose app process is not running (or is suspended without the background service) is not woken for a
handoff; the gateway has no push for it yet, so such a phone is only offered calls while Dringg Phone is running.

## Background incoming calls

Android **Force stop / Stop** terminates the app and its services; users must reopen Dringg Phone to receive calls again.
The background service handles ordinary activity closure and does not bypass Force stop.

In Settings > Incoming calls, enable **Receive calls in the background** and allow notifications (off by default,
including after an upgrade). The app then shows an ongoing status notification (startup, waiting for registration,
listening, no enabled accounts, engine unavailable) and keeps the shared SIP engine running when the activity closes.
Accounts still need to register and the device needs a network connection.

An incoming CallStyle notification offers **Answer** and **Decline** and opens a limited call screen. Visible Answer
requires microphone permission and acknowledged microphone foreground capability. Decline uses an explicit, immutable,
process-session-scoped action on the serial engine queue. The notice disappears when the call is answered, declined,
cancelled, connected, or the engine stops; with several incoming calls it follows the oldest unhandled one. Optional
full-screen access in Settings permits lock-screen presentation; the screen keeps Hang up through the answered call and
requires unlocking before opening the full app. Direct immutable Activity intents and process-session validation prevent
stale Answer/open actions; core calls stay on serial IO.

`BackgroundCallingService` is non-exported, uses `stopWithTask=false` and requests `START_STICKY` recovery. It promotes
itself before starting the engine, whose startup and account restoration run off the main thread. Its `specialUse` type
declares persistent SIP registration while awaiting calls from providers without push support; `phoneCall` is reserved for
a future Telecom integration. A partial wake lock is held only for enabled accounts or live calls, renewed every five
minutes with a ten-minute timeout. The service uses more battery; Doze and manufacturer battery managers can still delay or
block network access. The setting links to Android's battery optimization settings and never changes battery policy
silently. There is no boot receiver, alarm restart or Telecom integration. See
[the background-call record](../../docs/ANDROID_BACKGROUND_CALLS.md).

**Incoming ringtone.** The bundled clip is `app/src/main/res/raw/ringtone.mp3` (source `assets/audio/ringtone.mp3`). With
the call service running, Android owns the insistent notification ringtone on the versioned `incoming-calls-v2` channel;
without it, `RingtoneCallIntegration` keeps one MediaPlayer for all pending incoming calls. Both respect system ring
volume, channel sound, silent and DND policy; the app changes neither volume nor audio routes. Demo/injected/null-audio
alerts stay silent.

**Exit app.** Settings > Exit app stops calling until an explicit launcher open. Active calls require confirmation; saved
accounts, passwords and background-call preferences are preserved. A durable manual-exit gate suppresses FCM, service,
incoming-notification and native startup/network entry points; only opening the main app from its launcher clears it.
Native shutdown and own-device gateway release run off the UI thread, and a three-second watchdog terminates the process if
cleanup stalls (unreachable gateway cleanup is best effort; shared provider accounts stay enabled). This is application
exit, not Android's privileged Force stop.

## Contacts

The Contacts tab works without a SIP account or a running engine. Contacts have a required name and number/SIP address,
optional email and multiline notes; search covers all four fields; Copy, Call (on the keypad's selected account or the
default registered one; keeps the keypad draft) and confirmed Delete. English and French.

Each contact shows server-reported availability (Available, Busy, Away, Offline, Unknown) as a colored dot with an
accessible label. The app subscribes through the keypad's selected registered account, falling back to the first
registered one, for the first 64 search matches while Contacts is in the foreground and the network is online (a hint
explains the limit). Unsupported/failed subscriptions stay Unknown; registering locally never implies availability, and
Offline needs a remote closed-presence notification. Availability is advisory, transient, and never enters contacts
storage or exported CSV.

Contacts live in the app-private `files/contacts.csv` beside the call database, with their own versioned format and
stable IDs; debug and production packages have separate data directories. Changes are validated completely, replaced
atomically and published only after the save succeeds. A corrupt or unreadable file blocks modifications until a
successful reload and is never silently replaced. No contacts permission or sync service is needed.

Import and Export use Android's document picker. Interchange is UTF-8 CSV with required `name,address` headers and
optional `email,notes`; `phone`, `number`, `phone number`, `sip` and `sip address` are accepted aliases for `address`.
Quoted commas, escaped quotes, multiline notes, CRLF and a UTF-8 BOM are supported. Import validates all records before
saving, skips existing destinations and reports imported/skipped counts. SIP user names and parameters are case-sensitive;
scheme and host comparison is not. Export includes the whole address book even while search filters the list. Limits:
5 MiB CSV, 10,000 contacts, 256/1024/320/4096 UTF-8 bytes for name/address/email/notes. The same CSV format is used by the
desktop and iOS apps; shared fixtures are in `tests/fixtures/contacts`.

## TLS trust (system certificate authorities)

The core has no Android system trust store (`DG_TLS_TRUST_SYSTEM` returns `DG_ERR_INVALID_STATE` with TLS on Android).
At engine start the app exports the device's SYSTEM CAs (`AndroidCAStore`, aliases `system:` only; user-added CAs are not
trusted) to `noBackupFilesDir/tls/system-ca-bundle.pem` (PEM, sorted by alias, rewritten atomically only when the set
changes) and creates the engine with `enable_tls = 1`, `DG_TLS_TRUST_FILE_ONLY` and that file (`platform/SystemCaBundle.kt`,
`AppContainer.native`). Certificates are always verified (chain + host name). If the store cannot be read or the core
refuses the bundle, the engine runs without TLS and the account form says why. Settings > Diagnostics shows TLS state,
trust mode, CA count and bundle presence (never the contents). Revocation is not checked (core).

## DNS

At engine start the app passes the active network's DNS servers (`LinkProperties.dnsServers`, IPv4 and non-link-local
IPv6, at most 4) as `dns_servers`. When the default network's DNS servers change later (Wi-Fi to cellular, VPN, DHCP
renewal, or coming online after an offline start), the app updates the running engine live via
`dg_engine_set_dns_servers()` on the serial intent queue before triggering `dg_engine_handle_network_change()`, keeping
active calls connected and re-registering host-name accounts without restarting the app. When the device goes offline,
empty server lists are ignored so the engine keeps its last known servers until a satisfied network provides valid ones.
Diagnostics logs record DNS server count updates (never raw IP addresses). Accounts with IP literals are unaffected.

## Design identity

Tokens are in `core-logic` `design/Tokens.kt` (pinned by the token tests; see `docs/specifications/ui-design-system.md`
amendment 3): violet-tinted palette (accent #5746E0 / #A69BFF, bg #F5F5FA / #0E0E14), radii 6/10/14/20, header with
initials badge + tinted state pill per account, icon navigation with the accent-tinted selected pill, round 64 dp dial keys
with pressed scale/tint and long-press haptics, 56 dp pill call button, call cards and incoming banner with 20 dp radius
and pill actions. Mobile type scale 12/13/16/17/22/34 sp on the Material roles the spec names; no Material default palette
and no dynamic colour. One deliberate deviation from the desktop tokens: the pill tint is opaque 6 % (light) / 18 % (dark)
instead of a 14 % alpha, because 14 % leaves `state-ok` text at 4.1:1 in light mode; a test pins >= 4.5:1 for every state
colour on its tint.

The adaptive launcher icon uses separate sculpted Dringg Cobalt background and foreground layers (`res/drawable-nodpi/ic_launcher_bg_artwork.png` and `ic_launcher_fg_artwork.png`, sized for the centered 66 dp safe zone on the 108 dp canvas, generated by `scripts/generate-app-icons.swift`), while `ic_launcher_foreground.xml` supplies Android 13+ monochrome themed icons (synced with `assets/icons/dringg.svg`).

## Credentials

Passwords are encrypted with AES-256-GCM using a non-exportable key in the Android Keystore (alias
`<applicationId>.sip`, StrongBox when available) and stored one file per account in `noBackupFilesDir/credentials`
(`version || IV || ciphertext+tag`, the account uuid as associated data, atomic rename). No EncryptedSharedPreferences.
Backup and device transfer are disabled (`allowBackup=false`, data extraction rules exclude everything). The password is
read at engine start and handed to the core only (`dg_account_config.password`); it is never in `AppState`, logs or
`toString` output. Non-secret account settings live in the core's SQLite database (`filesDir/dringg.sqlite`, ADR 0004);
"this account has a password" is a hint in SharedPreferences.

## Permissions

- `RECORD_AUDIO`: requested only when the user first places or answers a call (or calls back), after a short rationale. Outgoing placement keeps the microphone-off behavior on denial; incoming Answer waits for access and leaves the call ringing/declinable.
- `ACCESS_LOCAL_NETWORK` (Android 17): declared but not requested yet. On API 37 every packet to a private address fails with `EPERM` ("Operation not permitted", `pjsua_acc_set_registration ... pj_status 120001`) unless this runtime permission (group NEARBY_DEVICES) is granted. The tests grant it through UiAutomation; until the app requests it, a PBX on the LAN (or the emulator's 10.0.2.2) is unreachable on Android 17 until the user grants it in Settings > Apps. Public servers are not affected.
- `POST_NOTIFICATIONS` (Android 13+): requested only when enabling background or hosted calling; denial leaves that setting off and offers the app's system settings.
- `FOREGROUND_SERVICE`, `FOREGROUND_SERVICE_SPECIAL_USE`, `WAKE_LOCK` for the opted-in registration service. `FOREGROUND_SERVICE_MICROPHONE` is added only after visible Answer; no microphone is opened merely to ring. `USE_FULL_SCREEN_INTENT` supports the limited incoming screen (API 34+ access status/action in Settings, notification fallback). `MANAGE_OWN_CALLS` (normal install-time permission) supports Jetpack `core-telecom` call audio routing. The receiver, call Activity and service are non-exported. No default-dialer role, call-log permission, or direct battery-exemption request.

## Accessibility

Every control has a TalkBack name ("Call", "Delete", "Mute" with state, dial keys "2, A B C", "star", "pound", long-press
"Type plus"); state pills read text + SIP detail; the incoming banner is an assertive live region; history rows read a
full sentence with Call back / Copy / Delete actions; headings are marked. Sizes are sp/dp with minimum heights only,
touch targets >= 48 dp, landscape uses a two-column keypad, reduced motion (animator scale 0) removes the ring pulse and
spinners.

## Languages (English base, French)

- Screen texts: `app/src/main/res/values/strings.xml` (English) and `values-<lang>/strings.xml`; `res/xml/locales_config.xml` lists the languages for the per-app language setting (Android 13+). Other device languages fall back to English.
- Sentences produced by `core-logic` (status pills, notices, errors, history times): `core-logic/.../i18n/` (`Strings` interface, `EnglishStrings`, `FrenchStrings`, `L10n`); the app points `L10n` at the Android locale in `syncLanguage()`.
- Add a language: `values-xx/strings.xml`, one `<locale>` in `locales_config.xml`, one `XxStrings : Strings` listed in `L10n.all`. `LocalisationTest` (core-logic) and `StringsParityTest` (app) fail on a missing or untranslated key.
- Also add the language to `localeFilters` in `app/build.gradle.kts` (otherwise library translations are stripped from the APK); `StringsParityTest` fails if `localeFilters` and `locales_config.xml` differ.
- Not translated: log text, SIP/TLS/SRTP tokens, the diagnostics report, demo-mode texts, the brand name.

## Known limitations and open work

- Not yet verified or implemented: physical-device behavior (real audio, Doze, OEM battery managers, StrongBox), TalkBack/large-font/landscape/tablet checks, x86_64, audible ringing and lock-screen behavior on hardware.
- Runtime request of `ACCESS_LOCAL_NETWORK` (Android 17) with a rationale, ideally only for accounts whose server resolves to a private address; the account notice should say why registration fails.
- Settings > Audio default-device preferences and USB DAC channel mapping remain out of scope for now (in-call speakerphone, earpiece, wired headset, and Bluetooth routing are handled through Jetpack `core-telecom`).
- `tel:` / `sip:` links: intent filters that prefill the keypad, hostile URIs refused.
- TLS: open are user-added CAs, revocation (core), and a core-side Android trust store that would make the CA export unnecessary.
- DNS: re-create the engine (or let the core take new servers) when the network's DNS servers change.
