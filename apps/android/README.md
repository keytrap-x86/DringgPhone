# Dringg Phone for Android (AND-001 ... first slice)

Kotlin + Jetpack Compose (Material 3 components, Dringg theme from the design tokens), single activity, minSdk 26,
target/compile SDK 37. Package `org.dringg.phone`; debug builds `org.dringg.phone.dev` (own data, own Keystore alias).
No DI framework, no analytics or telemetry of any kind, no third-party libraries beyond AndroidX/Kotlin.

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
- `ui/`: `AppViewModel`, `DringgApp` (scaffold, bottom navigation Keypad/Calls/History/Settings, incoming banner, microphone gate), `theme/` (tokens -> Material 3 colour scheme, typography, shapes; icons), `components/`, `screens/` (Keypad, Calls + transfer sheet, History, Settings + account form + Diagnostics).
- `telecom/CallIntegration.kt`: the SEAM for core-telecom (not implemented; TODO list there).
- `src/debug/.../demo/DemoSupport.kt`: the scripted demo engine; `src/release/...` a stub (release builds contain no demo).

## Build, test, run (exact commands)
```
cd apps/android
export JAVA_HOME="/Applications/Android Studio.app/Contents/jbr/Contents/Home"   # the only JDK on this machine
./gradlew :core-logic:test                 # 199 JVM tests (the ported specification)
./gradlew :dringg:testDebugUnitTest        # 18 binding tests against a fake C ABI
./gradlew :app:testDebugUnitTest           # 18 app tests (secret storage, engine mapping, ViewModel flows, demo engine)
./gradlew :app:assembleDebug               # app/build/outputs/apk/debug/app-debug.apk
./gradlew :app:lintDebug :dringg:lintDebug
./gradlew :app:assembleDebug -Pdringg.demo=true          # debug build on the scripted demo engine (no native library)
./gradlew :app:connectedDebugAndroidTest -Pdringg.demo=true   # instrumented tests (needs a running emulator)
./gradlew :app:assembleDebug -Pdringg.native=true        # with the real core (see bindings/kotlin/README.md)
"$HOME/Library/Android/sdk/platform-tools/adb" install -r app/build/outputs/apk/debug/app-debug.apk
"$HOME/Library/Android/sdk/platform-tools/adb" shell am start -n org.dringg.phone.dev/org.dringg.phone.MainActivity
```
Without `-Pdringg.native=true` and without `-Pdringg.demo=true` the app starts and shows "Engine failed: the phone engine
library is not part of this build" (truthful; nothing is faked). Demo mode shows a "Demo mode" line on every screen; in
it, domains containing `timeout` show the "No answer from the server" notice, `reject` a 403, destination `busy` a 486;
Settings > Diagnostics has "Simulate incoming call".

Wanted pnpm entries for `scripts/run.mjs` (that file belongs to the build task):
- `dev:android`  = `cd apps/android && ./gradlew :app:installDebug -Pdringg.demo=true` (or `-Pdringg.native=true` once the core exists), then `adb shell am start -n org.dringg.phone.dev/org.dringg.phone.MainActivity`
- `build:android` = `cd apps/android && ./gradlew :app:assembleDebug :app:lintDebug :dringg:lintDebug`
- `test:android`  = `cd apps/android && ./gradlew :core-logic:test :dringg:testDebugUnitTest :app:testDebugUnitTest`
(all with `JAVA_HOME` set to Android Studio's JBR as above).

## Version pins (`gradle/libs.versions.toml`)
Gradle 9.6.1 (wrapper), AGP 9.3.3 (built-in Kotlin), Kotlin 2.4.21 (+ Compose compiler plugin 2.4.21), coroutines
1.11.0, AndroidX core-ktx 1.18.0, activity-compose 1.13.0, lifecycle 2.11.0, Compose UI/foundation 1.12.1,
Material 3 1.4.0, material-icons-core 1.7.8, JUnit 4.13.2, androidx.test core/runner/rules 1.7.0, ext-junit 1.3.0.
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
`POST_NOTIFICATIONS` is declared but never requested in this slice (nothing notifies yet). No foreground service,
no `MANAGE_OWN_CALLS`, no full-screen intent.

## Accessibility
Every control has a TalkBack name matching the other apps ("Call", "Delete", "Mute" with state on/off, dial keys "2, A B
C", "star", "pound", long-press "Type plus"); state pills read text + SIP detail; the incoming banner is an assertive live
region ("Incoming call from Bob"); history rows read the full sentence with Call back / Copy / Delete actions; headings
are marked. Sizes are sp/dp with minimum heights only (text grows with the font scale), touch targets >= 48 dp,
landscape uses a two-column keypad, reduced motion (animator scale 0) removes the ring pulse and spinners.

## Verified vs not verified
Verified on this machine (JVM): all unit tests above, `assembleDebug`, lint (0 errors), and that Gradle configures with
and without `-Pdringg.native=true`. NOT verified: any visual check (no screen capture here; the owner checks visuals),
the instrumented tests (`ComposeFlowsTest`: account form validation, keypad typing + call button reason, incoming banner
answer, history call-back; `KeystoreSecretStoreTest` with the real Keystore) when no emulator was running, everything
with the real core (native link, registration against Asterisk via 10.0.2.2, audio), TalkBack/large-font/landscape on a
device, behaviour in the background.

## Follow-up tasks
1. JNI native link: build the core for Android (`scripts/build-core-android.sh`), build with `-Pdringg.native=true`, run
   `:dringg:connectedDebugAndroidTest` (BIND-022) and the app against Asterisk; decide whether the JNI layer stays a
   separate `libdringg_jni.so` (current) or is linked into `libdringg.so`.
2. Telecom via `androidx.core:core-telecom` (AND-010): `CallsManager` behind `telecom/CallIntegration.kt`.
3. Foreground service opt-in (AND-009, ADR 0007): keep the registration while in the background, with a settings switch.
4. Audio routing / Bluetooth (AND-012): speaker, earpiece, headset, Bluetooth via CallEndpoint/AudioManager (the in-call
   Speaker control and Settings > Audio are placeholders now).
5. Notifications (AND-011): incoming-call notification with full-screen intent, POST_NOTIFICATIONS / USE_FULL_SCREEN_INTENT.
6. `tel:` / `sip:` links (AND-013): intent filters that prefill the keypad, hostile URIs refused.
7. TLS: ship a CA bundle (core: `DG_TLS_TRUST_FILE_ONLY`; Android has no system trust store in the core yet) and enable TLS.
8. Real-device checks: TalkBack, font scale 200 %, landscape/tablet two-pane, Doze, OEM battery managers, StrongBox.
