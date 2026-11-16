# Dringg Phone for Android (AND-001 first slice, AND-002 native core)

Kotlin + Jetpack Compose (Material 3 components, Dringg theme from the design tokens), single activity, minSdk 26,
target/compile SDK 37. Package `org.dringg.phone`; debug builds `org.dringg.phone.dev` (own data, own Keystore alias).
No DI framework, no analytics or telemetry of any kind, no third-party libraries beyond AndroidX/Kotlin.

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
- `src/debug/.../demo/DemoSupport.kt`: the scripted demo engine; `src/release/...` a stub (release builds contain no demo).

## Build, test, run (exact commands)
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

Incoming calls use the supplied Universfield clip, bundled as `app/src/main/res/raw/ringtone.mp3` (the unchanged
source is `assets/audio/ringtone.mp3` at the repository root). One native MediaPlayer loops the clip for all pending
incoming calls. It stops as soon as the user answers/declines the last ringing call, the caller cancels, the call
connects, or the engine shuts down. Repeated state updates and additional incoming calls do not restart or overlap it.

The process-owned `RingtoneCallIntegration` is subscribed by `AppContainer`, independent of the visible screen.
Playback uses Android ringtone/sonification audio attributes and the system ring volume/muting policy; it never
changes volume, audio routes or microphone state. Demo, injected tests and null-audio builds remain silent by default.
This does not implement AND-009/010/011: background registration, Telecom and incoming-call notifications still need
their planned service/system integrations. The ringtone can only sound for calls the running process receives.

Validation on Windows: ringtone controller JVM tests, debug APK assembly and Android lint passed with
`-Pdringg.native=false`. Device playback, ring volume/silent/DND behavior and interaction with live call audio still
need verification on Android hardware.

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
the call proceeds either way and a denial shows "Microphone access is off" with a link to the system settings.
`ACCESS_LOCAL_NETWORK` (Android 17) is declared but not requested yet (see Verified).
`POST_NOTIFICATIONS` is declared but never requested in this slice (nothing notifies yet). No foreground service,
no `MANAGE_OWN_CALLS`, no full-screen intent.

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
Telecom/core-telecom (not implemented), foreground service / background registration, Doze and OEM battery managers,
any visual check (no screen capture here; the owner checks visuals), TalkBack/large-font/landscape, x86_64.

**Android 17 local network access.** On API 37 every packet to a private address fails with `EPERM` ("Operation not
permitted", seen as `pjsua_acc_set_registration ... pj_status 120001`) unless the RUNTIME permission
`android.permission.ACCESS_LOCAL_NETWORK` (group NEARBY_DEVICES, dangerous) is granted. The manifest declares it; the tests
grant it through UiAutomation; the app does NOT request it yet, so on Android 17 a PBX on the LAN (or the emulator's
10.0.2.2) is unreachable until the user grants it in Settings > Apps. Public servers are not affected.

## Follow-up tasks
1. Runtime request of `ACCESS_LOCAL_NETWORK` (Android 17) with a rationale, ideally only for accounts whose server resolves
   to a private address; the account notice should say why registration fails ("Operation not permitted").
2. Telecom via `androidx.core:core-telecom` (AND-010): `CallsManager` behind `telecom/CallIntegration.kt`.
3. Foreground service opt-in (AND-009, ADR 0007): keep the registration while in the background, with a settings switch.
4. Audio routing / Bluetooth (AND-012): speaker, earpiece, headset, Bluetooth via CallEndpoint/AudioManager (the in-call
   Speaker control and Settings > Audio are placeholders now).
5. Notifications (AND-011): incoming-call notification with full-screen intent, POST_NOTIFICATIONS / USE_FULL_SCREEN_INTENT.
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
