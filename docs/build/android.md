# Android build of the core (BUILD-ANDROID)

The shared C++ core, its pinned dependencies, and a native test run on the emulator. Host: macOS on Apple
Silicon with the Android SDK at `~/Library/Android/sdk` (`ANDROID_HOME` overrides it). The Kotlin binding and
the app (Gradle, `apps/android`) consume `build/android/jniLibs/<abi>/libdringg.so`; see "Kotlin binding and app" below.

## Commands

```sh
pnpm deps:android               # scripts/android-toolchain.sh: pinned NDK into <sdk>/ndk/<version>
pnpm deps:android --avd         #   ... and the headless test AVD "dringg-test"
pnpm build:deps:android         # OpenSSL, Opus, SQLite, PJSIP -> third_party/install/android-arm64-v8a/
pnpm build:core:android         # libdringg.so + merged static archive -> build/android/
pnpm build:core:android --tests # ... plus the doctest suite as an Android executable
pnpm test:core:android          # run that suite on the emulator (started headless if no device is attached)
pnpm test:core:android --live   # ... plus the live tests against `pnpm server:up` (10.0.2.2 from the emulator)
```

Every script is idempotent: the NDK is checked through its `source.properties`, and each dependency has a
stamp file (versions, NDK, API level, config_site.h hash). `--clean` rebuilds the dependencies. The ABI is
an argument (`arm64-v8a` is the default; `x86_64` builds too but has not been run).
No Gradle, sdkmanager or Android Studio is needed. Host tools: Homebrew `cmake` and `ninja`, plus the
NDK's CMake toolchain file.

## Pins

| What | Version | Source | Checksum |
|---|---|---|---|
| Android NDK | r30 `30.0.16248370` ("Latest LTS" on developer.android.com/ndk/downloads, Nov 2026) | `https://dl.google.com/android/repository/android-ndk-r30-darwin.zip` | SHA-1 `c060be96767eefbb8e0a27796d6f43115fc1a0c4` (from Google's `repository2-3.xml`); SHA-256 `d125634d…6739f` recorded in `third_party/android-ndk.sha256` |
| minSdk | 26 | `third_party/android-ndk.version` (`ANDROID_API`) | |
| OpenSSL / Opus / PJSIP | 3.6.5 / 1.6.1 / 2.17 | the shared pins in `third_party/*.version` | `third_party/*.sha256` |
| SQLite | 3.54.1 amalgamation | `third_party/sqlite.version` (the Windows pin) | `third_party/sqlite.sha256` |

The NDK archive is checked against the size and SHA-1 that Google publishes in the SDK repository metadata.
That metadata has no SHA-256; the SHA-256 of the verified file is recorded in the pin file and checked on
later downloads. The licence step: the script needs `<sdk>/licenses/android-sdk-license` (it exists once the
Android SDK License has been accepted, for example in Android Studio) or the explicit flag
`--accept-android-sdk-license`. The AVD is written by hand (`config.ini`), so cmdline-tools/sdkmanager is not
downloaded. It uses the installed image `system-images;android-37.1;google_apis_playstore_ps16k;arm64-v8a`
(16 KB pages).

## Decisions in the build

- **Audio: OpenSL ES**, the native backend that PJSIP ships, with no extra dependency. Oboe is not an
  approved dependency, and media-engine.md M-6 stays open. PJSIP's default Android backend (`android_jni_dev.c`)
  calls AudioRecord/AudioTrack through JNI from PJSIP threads, which threading-model.md rules out, so it is off.
  The settings live in the `__ANDROID__` block of `third_party/config_site.h`: `PJMEDIA_AUDIO_DEV_HAS_OPENSL 1`,
  `PJMEDIA_AUDIO_DEV_HAS_ANDROID_JNI 0`, `PJ_JNI_HAS_JNI_ONLOAD 0`, `PJMEDIA_HAS_ANDROID_MEDIACODEC 0`.
  No audio has been tested on a device or emulator yet: the tests use the null device.
- **No JVM inside PJSIP.** `configure` picks `guid_android.c` for Android. That file calls `java.util.UUID`
  through JNI from any thread, and with no JVM it returns NULL. `scripts/build-pjsip-android.sh` replaces it
  with `guid_simple.c` in the extracted copy. pjlib defines no `JNI_OnLoad`; the app's JNI layer owns it.
- **PJSIP 2.17 compile fix.** `opensl_dev.c` uses `opensl_to_pj_error()` before defining it. NDK clang makes
  that an error; it is downgraded to a warning (`-Wno-error=implicit-function-declaration`), and the
  implicit `int(int)` call matches the real signature on every Android ABI.
- **SQLite**: the NDK has no SQLite that an app may link, so the pinned amalgamation is compiled in with the
  same options as on Windows (`SQLITE_THREADSAFE=1`, `SQLITE_OMIT_LOAD_EXTENSION`).
- **One shared library.** `libdringg.so` contains the whole core plus PJSIP, OpenSSL, Opus, SQLite and the
  static libc++ (`ANDROID_STL=c++_static`). It exports only `dg_*` (32 functions; the version script also
  admits `JNI_On*` and `Java_*` for the JNI layer). NEEDED lists only `libc libm libdl liblog libOpenSLES`.
  Every LOAD segment is 16 KB aligned. `scripts/build-core-android.sh` checks all three properties.
  If a second C++ `.so` is ever added to the app, both must switch to `c++_shared`.
- **No stale absolute paths.** The installed `libpjproject.pc` is made relocatable
  (`prefix=${pcfiledir}/../..`), and the OpenSSL/Opus `.pc` files are removed. The root CMake reads the
  relocatable `.pc`. The Android branch in `core/CMakeLists.txt` adds the dependency `lib/` directory, takes
  SQLite from the prefix, and drops PJSIP's `-lstdc++` (the NDK would turn it into `libc++_shared.so`).
- **TLS trust: `DG_TLS_TRUST_SYSTEM` is unsupported on Android (FILE_ONLY only), as on iOS and Windows.**
  `dg_engine_create` with SYSTEM returns `DG_ERR_INVALID_STATE`, so the app passes a CA bundle as `tls_ca_file`:
  it exports the device's system CAs (`AndroidCAStore`, `system:` aliases) to a PEM file at start (AND-002). Follow-up: CORE-040. The tests use `core/tests/tls/test-anchor.pem` with FILE_ONLY
  on Android, as on Windows.
- **Test binary at API 28.** The test harness uses `posix_spawnp`, which needs API 28, so only
  `dringg_core_tests` is compiled and linked for API 28. The core inside it, and `libdringg.so`, stay at API 26.

## Outputs

```
third_party/install/android-<abi>/{include,lib}        OpenSSL, Opus, SQLite (static)
third_party/install/android-<abi>/pjsip/{include,lib}  PJSIP (static)
build/android/jniLibs/<abi>/libdringg.so               stripped, Gradle jniLibs layout
build/android/static/<abi>/libDringgCore.a             one merged static archive (core + all dependencies)
build/android/include/dringg/dringg.h
build/android/<abi>/core/tests/dringg_core_tests       with --tests
```

## Verification status (2026-11-14)

Emulator: AVD `dringg-test`, `sdk_gphone16k_arm64`, Android 17 (API 37), arm64-v8a, 16 KB pages, headless.
The runner (`scripts/test-core-android.sh`) runs one process per test case and uses the name filter of
`scripts/test-core.sh`: names containing "live" make up the live group.

| Group | Cases | Passed | Failed | Notes |
|---|---|---|---|---|
| offline | 260 | 260 | 0 | Among the passes, 72 skip because SIPp is not on the device, and 7 skip because there is no `openssl` CLI. These are the suite's own skip paths. |
| live (server `pnpm server:up`, reached as 10.0.2.2) | 26 | 16 | 10 | All registration tests pass (UDP, TCP, wrong password, re-register, R8), as do busy, cancel and history. The failures are call/media tests; see below. |

The 10 failing live call tests are caused by the test server topology, not the core. Asterisk advertises
`EXTERNAL_ADDRESS=127.0.0.1` (infrastructure/sip-test-server) in SDP and Record-Route. Inside the emulator,
127.0.0.1 is the emulator itself, so outgoing RTP never reaches Asterisk (`tx 404 rx 0`). Requests that the
server starts (BYE, incoming INVITE) cannot reach the emulator through its user-mode NAT either.
Running them from an emulator would need a server started with `EXTERNAL_ADDRESS=10.0.2.2` (not done: the
server is shared with the host suites) or a physical device on the LAN.

Also verified: the NDK install is checksum-verified and idempotent. OpenSSL, Opus, SQLite and PJSIP build
for arm64-v8a and x86_64 (`configure`: OpenSSL found, SRTP uses OpenSSL, Opus found). `libdringg.so` passes
its export, alignment and NEEDED checks for both ABIs. The macOS `scripts/test-core.sh dev` still passes
(263 offline + 27 live).

Not verified: running the x86_64 build (it is built only; the emulator here is arm64); audio through
OpenSL ES; physical devices; Linux build hosts
(the NDK pin is the darwin archive).

Follow-ups seen on the emulator:
- `DG_TLS_TRUST_SYSTEM` is unsupported on Android (FILE_ONLY only), as on iOS and Windows (CORE-040).
- DNS: there is no system resolver discovery on Android (no `/etc/resolv.conf`; the core reports
  "none (no system resolver discovery on this platform)"). Without `dns_servers`, the engine logs a warning
  and resolves host names with a blocking `getaddrinfo` on the engine thread, with no SRV. This needs a platform decision, like the Apple system resolver
  (CORE-041).

## Kotlin binding and app (AND-002)

The JNI shim (`bindings/kotlin/jni`, `libdringg_jni.so`) is built by AGP's externalNativeBuild against the prebuilt
`libdringg.so` with `-Pdringg.native=true`; the two libraries stay separate and both are packaged in the APK
(uncompressed, 16 KB-aligned: `zipalign -c -P 16 -v 4` passes). CMake and Ninja come from the host:
`cmake.dir=/opt/homebrew` in the git-ignored `apps/android/local.properties` (no SDK CMake package, nothing downloaded);
without it the build stops and says what to add. `-Pdringg.coreInclude=<dir>` compiles the shim against another copy
of `dringg/dringg.h` (e.g. the committed one while the working tree's header is being changed).

```sh
scripts/android-emulator.sh start   # headless AVD dringg-test (no-op if a device is connected); `stop` afterwards
pnpm test:android                   # JVM tests (241)
pnpm build:android                  # debug APK (native when the core is built) + lint
pnpm dev:android                    # install + start the native debug app on the running device
pnpm test:android:device            # instrumented tests of the binding and the app (live ones need DRINGG_IT_* variables,
                                    # see apps/android/README.md)
```

Emulator results (2026-11-14, Android 17 / API 37, arm64-v8a, 16 KB pages, headless): binding instrumented 15/15 and
app instrumented 10/10 with the test server restarted as `EXTERNAL_ADDRESS=10.0.2.2` (registration UDP/TCP, 401 on a
wrong password, echo call with RTP both ways, hold/resume, DTMF both directions, 603 call-back answered, TLS against
the system CAs + test CA, end-to-end UI call with History); with the default server config the call tests are skipped
(binding 12 + 3 skipped, app 9 + 1 skipped). The binding/app call tests pass once the server advertises 10.0.2.2,
which confirms the topology explanation above (the core's own doctest live suite was not re-run here). Android 17 additionally requires the runtime
permission `ACCESS_LOCAL_NETWORK` for any private address (10.0.2.2 included); without it sockets fail with `EPERM`.
Not verified: real audio, physical devices, Telecom, foreground service, Doze.
