# bindings/kotlin: the Kotlin binding (BIND-020, BIND-021, BIND-022)

Gradle Android library module `:dringg` (namespace `org.dringg.binding`), built from `apps/android` (its
`settings.gradle.kts` includes this directory). It wraps the core's C ABI, `core/include/dringg/dringg.h`, following
`docs/architecture/native-interop.md`. Licence: GPL-3.0-or-later, like the rest of the repository.

## Layout
| Path | What |
|---|---|
| `src/main/kotlin/org/dringg/binding/DringgEngine.kt` | The engine (`AutoCloseable`): accounts, calls, presence subscriptions, transfer, audio devices / app-controlled session, saved accounts, history, network change, events, log. |
| `Types.kt`, `Event.kt`, `Persistence.kt` | Value types: enums as sealed classes with `Unknown(raw)` (values from a newer core never crash), `AccountId`/`CallId` value classes, `DringgException(status, message)`, the sealed `Event` hierarchy (`Unknown(type)` for new event types), `SavedAccount`, `HistoryEntry`. |
| `NativeBridge.kt` | The internal interface with one function per `dg_*` call (primitive types only) and the two callback sinks. |
| `JniBridge.kt` | `NativeBridge` over `libdringg_jni.so` (the `external` declarations). Loads lazily; without the library every call returns `DG_ERR_INVALID_STATE` (no `UnsatisfiedLinkError` escapes). |
| `jni/` | The hand-written C++ shim, one file per area: `dringg_jni_common.{h,cpp}` (helpers, thread attach, log queue, `JNI_OnLoad`), `_engine.cpp` (create/destroy, network change, event and log callbacks), `_calls.cpp` (accounts, calls, transfer), `_audio.cpp`, `_storage.cpp` (saved accounts, history). `CMakeLists.txt` builds `libdringg_jni.so`. |
| `src/test/` | JVM unit tests against `FakeNativeBridge` (a scriptable stand-in for the C ABI). |
| `src/androidTest/` | `EngineLifecycleTest` against the REAL library (BIND-022): skipped by assumption when the native library is not packaged. |

## API (mirrors DringgKit / the Rust `dringg` crate)
```kotlin
val engine = DringgEngine.create(
    EngineConfiguration(databasePath = "$filesDir/dringg.sqlite", dnsServers = listOf("192.0.2.53")),
    onEvent = { e -> store.applyEvent(e) },        // core event thread, in order, lossless
    onLog = { level, line -> ring.append(level, line) },  // shim log thread; must not call the engine
)
val acc = engine.addAccount(AccountConfiguration("1003", "pbx.example", password = pw, uuid = saved.uuid))
val call = engine.makeCall(acc, "600")
val presence = engine.subscribePresence(acc, "600") // configured account's SIP server/auth/routes
engine.unsubscribePresence(presence)
engine.events   // SharedFlow<Event> for additional collectors (collect on Dispatchers.Main in the app)
engine.close()  // idempotent; deferred to a new thread when called on the event thread
```
Every failure is a `DringgException` with the raw `status` (`code` gives the typed `StatusCode`) and the core's
thread-local `dg_last_error_message()` as message. Calls block until the core's engine thread ran them: never call them
on the UI thread (the app uses a serial intent queue).

`AccountConfiguration` optionally accepts `pushProvider`, `pushParam` and `pushPrid` for the existing C core's RFC 8599
REGISTER Contact parameters. They default to null, preserve opaque token case, and validate the core's ASCII character
sets and 32/255/512-character bounds before entering JNI. Changing a token requires removing and re-adding the account;
the application must coordinate that with live calls. These parameters do not add a push SDK, gateway, or wake handler.
`Event.CallStateChanged.pushToken` carries the gateway's `X-Dringg-Call-Token` UUID and defaults to null when absent or
outside an older core's event struct. The shim copies it during the callback. Account/event string representations
redact tokens, and temporary device-token byte arrays are wiped after the native call (including failed calls).

`Event.PresenceChanged` carries the subscription/account IDs, completed remote URI, SIP status/reason and
`PresenceState` (Unknown, Available, Busy, Away, Offline, Ringing, InCall, or an unrecognized future value). The core allows up to
`MAX_PRESENCE_SUBSCRIPTIONS` (64) watchers. Unsupported or failed subscriptions report Unknown; Offline comes
only from remote closed presence. IDs are not reused within an engine, and clients must ignore queued events for
unsubscribed IDs. Presence is transient and does not modify contact or account persistence. The JNI shim and
`libdringg.so` must be rebuilt together from this revision to include the additive presence entry points.

## Rules the shim follows (checked in review, see the header of `jni/dringg_jni_common.h`)
- Every struct handed to the core is zeroed and gets `struct_size = sizeof` of this header's version (`dg_engine_config` 120
  bytes with `audio_session_mode` + `reserved0`, `dg_account_config`, `dg_call_stats`, `dg_audio_device`, `dg_saved_account`,
  `dg_history_entry`).
- Event fields are read only when the core's `dg_event.struct_size` covers them (`transfer_state`, `audio_state`, `push_token`,
  `presence_id`, `presence_state` and any
  later field read as 0 from an older core). Strings are copied into Java `byte[]` inside the callback and decoded as real
  UTF-8 in Kotlin (`NewStringUTF` would reject 4-byte sequences); no core pointer is retained.
- Kotlin strings go to C as UTF-8 bytes; a NUL inside is refused (`InvalidArgument`), fixed-size fields are checked for
  length in bytes and never truncated. The password travels as a byte array that both Kotlin and C++ wipe after the call.
- Threads: the core's event thread is attached to the JVM once as a daemon ("dringg-events") and detached by a pthread
  key destructor when it exits. The core's log callback runs on arbitrary threads (PJSIP threads included): it only
  queues the line (bounded, 2000 lines, overflow counted and reported); the shim's own "dringg-log" thread delivers them,
  so no PJSIP thread ever calls into the JVM. Every callback that creates local references uses Push/PopLocalFrame.
- Lifetime: global refs to the event/log sinks are taken at create and released only after `dg_engine_destroy` returned
  and the log thread was joined. Kotlin guards every call with a read lock; `close()` takes the write lock, and a call that
  waits while `close()` runs gives up with `InvalidState` instead of blocking (no deadlock with a listener on the event
  thread). `close()` on the event thread is handed to a new thread (the core refuses destroy there).
- No C++ exception crosses a JNI or C boundary (every entry point and callback is wrapped); a Java exception from a sink
  is cleared (the Kotlin sinks never throw: listener exceptions are counted in `listenerFailureCount`).

## Building

JVM only (default; no NDK, no core needed):
```
cd apps/android
export JAVA_HOME="/Applications/Android Studio.app/Contents/jbr/Contents/Home"
./gradlew :dringg:testDebugUnitTest :dringg:assembleDebug
```

### What the native build expects (`-Pdringg.native=true`)
| Input | Default | Override |
|---|---|---|
| Core library | `build/android/jniLibs/<abi>/libdringg.so` (written by `scripts/build-core-android.sh`), else `third_party/install/android-<abi>/lib/libdringg.so` | `-Pdringg.coreLib=/abs/path/libdringg.so` (single ABI) |
| Library contract | ONE shared library `libdringg.so` exporting the `dg_*` C ABI with default visibility, built for API 26, static libc++ (`c++_static`), 16 KB-aligned LOAD segments, NEEDED only NDK system libraries | - |
| Header | `core/include/dringg/dringg.h` (authoritative; the prebuilt must be built from the same revision) | `-Pdringg.coreInclude=<dir holding dringg/dringg.h>` (relative to the repository root or absolute), e.g. the committed header while the working tree's is being changed: `git show HEAD:core/include/dringg/dringg.h > build/android/include-head/dringg/dringg.h` then `-Pdringg.coreInclude=build/android/include-head` |
| ABIs | `arm64-v8a` (the `dringg-test` AVD on Apple Silicon and phones) | `-Pdringg.abis=arm64-v8a,x86_64` |
| NDK | `NDK_VERSION` from `third_party/android-ndk.version` (30.0.16248370) | `-Pdringg.ndkVersion=...` |
| STL of the shim | `c++_static` (like the core: no `libc++_shared.so` to package; no C++ object crosses the C ABI); the shim links with `--exclude-libs,ALL`, so it exports only `JNI_OnLoad` and the 32 `Java_*` functions | `-Pdringg.stl=c++_shared` |
| CMake + Ninja | >= 3.22.1. The SDK has no CMake package here and none is downloaded: AGP uses the HOST CMake through `cmake.dir=<dir whose bin/ holds cmake and ninja>` in the git-ignored `apps/android/local.properties` (this Mac: `cmake.dir=/opt/homebrew`, CMake 4.4.4). The build script reads that installation's version and sets `externalNativeBuild.cmake.version` to it (`-Pdringg.cmakeVersion=x.y.z` forces one). Without `cmake.dir` and without an SDK CMake, `-Pdringg.native=true` stops with an error that says what to add (and names a host CMake it found). | `sdkmanager "cmake;<version>"` also works |

Output: `libdringg_jni.so` (the shim, linked with `-z max-page-size=16384`, `--no-undefined`, NEEDED `libdringg.so libm libdl
libc`) plus the IMPORTED `libdringg.so`, both packaged by AGP into the AAR/APK under `lib/<abi>/` (stored uncompressed and
16 KB-aligned in the APK: `zipalign -c -P 16 -v 4 app-debug.apk` passes). `System.loadLibrary("dringg_jni")` then loads
`libdringg.so` as its dependency. The two libraries stay separate (the core is built and checked on its own by
`scripts/build-core-android.sh`; the shim is rebuilt by Gradle in seconds).
```
cd apps/android
export JAVA_HOME="/Applications/Android Studio.app/Contents/jbr/Contents/Home"
./gradlew --offline :dringg:assembleDebug -Pdringg.native=true
./gradlew --offline :app:assembleDebug -Pdringg.native=true           # the app then uses NativeEngine
./gradlew --offline :dringg:connectedDebugAndroidTest -Pdringg.native=true   # on a running emulator (scripts/android-emulator.sh start)
```
From the repository root: `pnpm test:android:device` runs the binding's and the app's instrumented suites (see
apps/android/README.md for the live-test variables).

### Instrumented tests (`src/androidTest`, real library)
| Class | What | Needs |
|---|---|---|
| `EngineLifecycleTest` | ABI version; 20x create/destroy with registrations and logs in flight and no callback after `close()`; events in order on the core event thread (`dringg-events`), logs on the shim thread (`dringg-log`); `close()` from the event thread is deferred and a new engine can be created afterwards; status + `dg_last_error_message()` mapping (NotFound, InvalidArgument, configuration errors: FILE_ONLY without CA file, SYSTEM trust with TLS on Android = InvalidState, empty CA file, host-name DNS server); closed engine refuses calls; persistence in memory and on disk across a restart; second engine refused | nothing |
| `LiveServerTest` | 1002 registers over UDP and TCP; wrong password => FAILED 401/403; with `dringgMedia=true`: call 600 with the null device, RTP both ways from `dg_call_get_stats`, hold/resume (media LOCAL_HOLD -> ACTIVE, RTP again), DTMF sent, hang-up, history row; DTMF `1234#` received from 606; 603 call-back answered, RTP both ways, ended | instrumentation arguments `dringgServer`, `dringgPassword1002` (`dringgMedia=true` for calls); skipped without them |

The test APK has its own manifest (`src/androidTest/AndroidManifest.xml`) with `INTERNET`: without it the core cannot create
its sockets ("no udp transport could be created").

## Verification status (AND-002, 2026-11-14)
- JVM unit tests (`DringgEngineTest`, 19): enum round trips and unknown values, decoding of every event type (incl. fields
  an older core did not set, real UTF-8 and repaired invalid bytes), create/destroy/idempotent close, close on the event
  thread, no deadlock while closing, listener ordering and contained exceptions, SharedFlow delivery, log delivery, all
  intents mapping to ABI calls, password wiping, thread-local error messages, fixed-size field limits in bytes, uuid
  normalisation, tolerance of lists shrinking while read, history paging, audio device selection, trust-mode encoding.
- Native link: `libdringg_jni.so` builds with AGP 9.3.3 + host CMake 4.4.4 / Ninja (`cmake.dir=/opt/homebrew`) against the
  prebuilt `build/android/jniLibs/arm64-v8a/libdringg.so`, warning-free (`-Wall -Wextra -Werror`); exports only
  `JNI_OnLoad` + 32 `Java_*`; LOAD segments aligned 0x4000; both `.so` packaged in the APK and `zipalign -c -P 16` passes.
- On the emulator (AVD `dringg-test`, Android 17 / API 37, arm64-v8a, 16 KB pages, headless) against the REAL library:
  `EngineLifecycleTest` 9/9 passed; `LiveServerTest` 6/6 passed with the test server started with `EXTERNAL_ADDRESS=10.0.2.2`
  (registration UDP + TCP 200; wrong password FAILED 401; call 600 opus/48000 RTP rx/tx >= 50 each, hold -> resume RTP
  1 -> 101 both ways, DTMF `123#` sent, BYE 200, history row answered; DTMF `1234#` received from 606; 603 call-back
  INCOMING answered, RTP rx/tx >= 50, ended 200). With the default server config (`127.0.0.1`) the 3 registration tests
  pass and the 3 call tests are skipped by design.
- Fixed on the way: (1) the binding sent `DG_TLS_TRUST_FILE_ONLY` without a CA file when TLS was off, which the core
  refuses (`api_engine.cpp` validates the mode even with `enable_tls = 0`, contrary to the header text "read ... only when
  enable_tls = 1"), so every app engine start would have failed; the binding now sends SYSTEM when TLS is off and no CA
  file is given. (2) The test APK lacked `INTERNET`. (3) Android 17 blocks every packet to a private address (10.0.2.2)
  with `EPERM` unless the RUNTIME permission `ACCESS_LOCAL_NETWORK` is granted; the live tests grant it via UiAutomation.
- NOT verified: x86_64 (built only on request, not run), a physical device, real audio (all calls use the null device).

RFC 8599 binding parity validation (2026-11-16): `:dringg:testDebugUnitTest` passes all 26 tests (19 engine, 3 presence,
4 push). The new push tests cover optional/default fields, unchanged opaque-token forwarding, exact C syntax/bounds,
rejected URI/header injection, temporary-token wiping on success/failure, copied callback tokens and redacted string
representations. `:dringg:assembleDebug -Pdringg.native=true` also passes for arm64-v8a, rebuilding the JNI shim against
the local core library. These checks do not verify FCM delivery, REGISTER packets, push-to-INVITE matching on a device,
or the updated JNI callback at runtime; those require the corresponding app/gateway integration and device tests.
