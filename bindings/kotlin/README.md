# bindings/kotlin: the Kotlin binding (BIND-020, BIND-021, BIND-022)

Gradle Android library module `:dringg` (namespace `org.dringg.binding`), built from `apps/android` (its
`settings.gradle.kts` includes this directory). It wraps the core's C ABI, `core/include/dringg/dringg.h`, following
`docs/architecture/native-interop.md`. Licence: GPL-3.0-or-later, like the rest of the repository.

## Layout
| Path | What |
|---|---|
| `src/main/kotlin/org/dringg/binding/DringgEngine.kt` | The engine (`AutoCloseable`): accounts, calls, transfer, audio devices / app-controlled session, saved accounts, history, network change, events, log. |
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
engine.events   // SharedFlow<Event> for additional collectors (collect on Dispatchers.Main in the app)
engine.close()  // idempotent; deferred to a new thread when called on the event thread
```
Every failure is a `DringgException` with the raw `status` (`code` gives the typed `StatusCode`) and the core's
thread-local `dg_last_error_message()` as message. Calls block until the core's engine thread ran them: never call them
on the UI thread (the app uses a serial intent queue).

## Rules the shim follows (checked in review, see the header of `jni/dringg_jni_common.h`)
- Every struct handed to the core is zeroed and gets `struct_size = sizeof` of this header's version (`dg_engine_config` 120
  bytes with `audio_session_mode` + `reserved0`, `dg_account_config`, `dg_call_stats`, `dg_audio_device`, `dg_saved_account`,
  `dg_history_entry`).
- Event fields are read only when the core's `dg_event.struct_size` covers them (`transfer_state`, `audio_state` and any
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
| Header | `core/include/dringg/dringg.h` (authoritative; the prebuilt must be built from the same revision) | - |
| ABIs | `arm64-v8a` (the `dringg-test` AVD on Apple Silicon and phones) | `-Pdringg.abis=arm64-v8a,x86_64` |
| NDK | `NDK_VERSION` from `third_party/android-ndk.version` (30.0.16248370) | `-Pdringg.ndkVersion=...` |
| STL of the shim | `c++_static` (like the core: no `libc++_shared.so` to package; no C++ object crosses the C ABI) | `-Pdringg.stl=c++_shared` |
| CMake | >= 3.22.1. The SDK has no CMake package installed; either `sdkmanager "cmake;<version>"` or point AGP at a host CMake with `cmake.dir=<dir containing bin/cmake>` in `apps/android/local.properties` | - |

Output: `libdringg_jni.so` (the shim, linked with `-z max-page-size=16384`, `--no-undefined`) plus the IMPORTED
`libdringg.so`, both packaged by AGP into the AAR/APK under `lib/<abi>/`. `System.loadLibrary("dringg_jni")` then loads
`libdringg.so` as its dependency.
```
cd apps/android
./gradlew :dringg:assembleDebug -Pdringg.native=true
./gradlew :app:assembleDebug -Pdringg.native=true          # the app then uses NativeEngine
./gradlew :dringg:connectedDebugAndroidTest -Pdringg.native=true   # BIND-022 on a running emulator
```

## Verification status
- JVM unit tests (`DringgEngineTest`, 18): enum round trips and unknown values, decoding of every event type (incl. fields
  an older core did not set, real UTF-8 and repaired invalid bytes), create/destroy/idempotent close, close on the event
  thread, no deadlock while closing, listener ordering and contained exceptions, SharedFlow delivery, log delivery, all
  intents mapping to ABI calls, password wiping, thread-local error messages, fixed-size field limits in bytes, uuid
  normalisation, tolerance of lists shrinking while read, history paging, audio device selection.
- The C++ shim compiles warning-free (`-Wall -Wextra -Werror`) in a syntax-only check with the NDK r30 clang for
  `aarch64-linux-android26`; the 32 JNI symbol names match the Kotlin `external` declarations (scripted comparison).
- NOT verified: linking against a real `libdringg.so`, loading on a device/emulator and the instrumented
  `EngineLifecycleTest` (no core library existed when this was written).
