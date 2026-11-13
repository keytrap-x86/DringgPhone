# Task backlog — M5–M12 (platform builds, bindings, apps, interop, hardening, release)

Continuation of `task-backlog.md` (M0–M4); same YAML format and conventions (`agent_tier` 0 = scripted, no agent judgement needed;
1 = low-cost, 2 = strong reasoning, 3 = independent verification). Live status is in `.agent/*.json`; this file specifies each task.
Items inside YAML lists are separated by commas, so item text contains none. Status of every task here: **not started**.

Global rules (in addition to those in `task-backlog.md`):

- Every task implicitly forbids files outside `allowed_paths`, new dependencies, unrelated refactoring, and edits to `core/include/dringg/dringg.h` unless listed (only `IOS-007` and `PUSH-001` list it here; both are serialised with other header-touching core tasks).
- Tasks are sized 15–60 min of agent time. `allowed_paths` are disjoint between tasks of one lane (one lane = one app, binding or script family), so tasks of a lane's tier may run in parallel once their dependencies close.
- A `validation` entry containing **NOT VALIDATABLE ON DEV HOST** / **NOT AVAILABLE** / **BLOCKED** means the task may be closed as *built-unverified* at best; the claim rules in `testing-strategy.md` apply and the platform must not be reported as supported on that evidence.
- Dev-host build commands for Apple targets require `DEVELOPER_DIR` pointing at Xcode 27.2. Android Gradle runs require `JAVA_HOME` set to the JDK bundled in Android Studio. Qt work runs in Docker (no Qt on the host).
- `DOC-002` (`docs/specifications/ui-design-system.md`) and platform integration notes (`docs/architecture/platform-integrations.md`) are dependencies for UI tasks; if absent when a task is scheduled the task is blocked, not improvised.
- Platform tasks that need a core capability name the `CORE-*` task in `dependencies`; they must not start earlier.
- Owner-gated work (accounts, certificates, paid infrastructure, downloads >100 MB such as the NDK, publishing) is flagged in the task text and in `risk-register.md`.

## Summary

| Family | Tasks | Milestone(s) | Notes |
|---|---|---|---|
| BUILD-020/021, 030/031, 039/040/041, 050/051/052, 060–063 | 14 | M5–M9 | Windows build only runnable in CI; BUILD-039 installs the NDK (prerequisite, needs download approval) |
| BIND-001/002, 010/011, 020–022, 030/031 | 9 | M5–M8 | each binding has callback-lifetime tests |
| MAC-001–015 | 15 | M6 | fully verifiable on dev host except hardware audio |
| LNX-001–013 | 13 | M7 | headless in Docker; desktop/audio not verifiable here |
| WIN-001–014 | 14 | M5 | none of the UI is verifiable on dev host |
| AND-001–016 | 16 | M8 | emulator only; Telecom/Doze/FCM on real devices unverified |
| IOS-001–014, PUSH-001 | 15 | M9 | simulator only; CallKit/PushKit/audio need a physical iPhone |
| IOP-001–007 | 7 | M10 | IOP-003 blocked on owner accounts; IOP-007 needs Windows |
| SEC-001–009 | 9 | M11 | SEC-001/002 are tier 3 |
| PERF-001–003, A11Y-001–005 | 8 | M11 | |
| REL-001–010 | 10 | M12 | REL-010 blocked on the owner |
| **Total** | **130** | | |

```yaml
- id: BUILD-020
  title: Windows PJSIP+OpenSSL+Opus build script
  milestone: M5
  priority: high
  dependencies: [BUILD-001]
  scope: [PowerShell script building the pinned PJSIP tarball with MSVC x64 using shared config_site.h, OpenSSL 3 and Opus built or fetched at pinned versions with sha256, install to third_party/install/x86_64-windows]
  allowed_paths: [scripts/build-pjsip-windows.ps1, third_party/windows/**]
  acceptance_criteria: [Script has strict mode and sha256 verification, produces pjproject libs plus OpenSSL and Opus for x64, same codec compile-out set as the host build, no network fetch without a pinned hash]
  validation: [PSScriptAnalyzer if installable, bash syntax review only, NOT VALIDATABLE ON DEV HOST (needs windows-latest or a Windows machine) - execution evidence comes from BUILD-021 CI log]
  agent_tier: 2
  estimated_complexity: high

- id: BUILD-021
  title: Windows CI job for PJSIP build and core
  milestone: M5
  priority: high
  dependencies: [BUILD-020, CI-001]
  scope: [GitHub Actions job on windows-latest running BUILD-020 then configuring and building dringg_core and unit tests, cache keyed on pin plus config_site.h, upload dringg_core.dll and import lib as artifacts]
  allowed_paths: [.github/workflows/windows-core.yml]
  acceptance_criteria: [Workflow lints clean, pinned action SHAs, least-privilege permissions, job runs only on push to main and pull requests touching core or third_party, green run attached once a remote exists]
  validation: [actionlint, CANNOT be claimed green before a remote repository exists, runner-minute cost noted in docs/planning/cost-strategy.md]
  agent_tier: 1
  estimated_complexity: medium

- id: BUILD-030
  title: Linux container build of PJSIP and core
  milestone: M7
  priority: high
  dependencies: [BUILD-001]
  scope: [Dockerfile for Debian-stable build image with toolchain OpenSSL dev Opus dev, script building pinned PJSIP and dringg_core inside it for linux/arm64 and linux/amd64, install to third_party/install/<triple>]
  allowed_paths: [infrastructure/build/linux/**, scripts/build-pjsip-linux.sh]
  acceptance_criteria: [docker build succeeds, script exits 0 for linux/arm64 on the dev host, libdringg_core.so and unit tests build, ctest passes in the container]
  validation: [docker build, docker run script, ctest inside container, amd64 slice via emulation only if time allows and labelled emulated]
  agent_tier: 1
  estimated_complexity: medium

- id: BUILD-031
  title: Linux CI job using the build container
  milestone: M7
  priority: medium
  dependencies: [BUILD-030, CI-001]
  scope: [GitHub Actions job on ubuntu runner reusing the build image, run dev asan ubsan presets, tsan job separate]
  allowed_paths: [.github/workflows/linux-core.yml]
  acceptance_criteria: [Workflow lints clean, image cache keyed on Dockerfile hash, pinned action SHAs]
  validation: [actionlint, green run not claimable before a remote exists]
  agent_tier: 1
  estimated_complexity: low

- id: BUILD-039
  title: Prerequisite - install Android NDK and cmdline tools
  milestone: M8
  priority: high
  dependencies: []
  scope: [Script that uses the existing Android SDK sdkmanager to install a pinned NDK (r27 LTS or newer if the owner prefers) and CMake into the SDK, accepts licences only when the orchestrator passes an explicit flag, prints versions, ANDROID_NDK_HOME documented. This is a download of roughly 1 GB so the orchestrator must record approval before running]
  allowed_paths: [scripts/setup-android-ndk.sh]
  acceptance_criteria: [Script is idempotent, after running ls $ANDROID_SDK_ROOT/ndk/<pin> exists and ndk-build --version works, sdkmanager run uses the JDK bundled in Android Studio]
  validation: [Run on dev host after recorded approval, verify with ndk-build --version]
  agent_tier: 0
  estimated_complexity: low

- id: BUILD-040
  title: Android arm64-v8a PJSIP+OpenSSL+Opus build
  milestone: M8
  priority: high
  dependencies: [BUILD-039, BUILD-001]
  scope: [Script cross-compiling OpenSSL 3 Opus and pinned PJSIP with NDK clang for aarch64 API 26 using shared config_site.h, install to third_party/install/aarch64-linux-android]
  allowed_paths: [scripts/build-pjsip-android.sh, third_party/android/**]
  acceptance_criteria: [libpjproject static libs present, configure reports OpenSSL and Opus, no Oboe or OpenSL decision made here - audio backend choice recorded in third_party/android/README for owner review, script takes ABI as argument]
  validation: [Run on dev host after BUILD-039, file(1) on archives shows aarch64]
  agent_tier: 1
  estimated_complexity: high

- id: BUILD-041
  title: Android x86_64 build for the emulator
  milestone: M8
  priority: high
  dependencies: [BUILD-040]
  scope: [Extend the script usage to x86_64 (emulator ABI) without editing BUILD-040 files - separate wrapper and per-ABI install dir]
  allowed_paths: [scripts/build-pjsip-android-all.sh, third_party/android/x86_64/**]
  acceptance_criteria: [x86_64 libs built, emulator can load them (smoke in AND-001 later)]
  validation: [Run on dev host, file(1) shows x86-64]
  agent_tier: 1
  estimated_complexity: medium

- id: BUILD-050
  title: iOS device slice PJSIP+OpenSSL+Opus build
  milestone: M9
  priority: high
  dependencies: [BUILD-001]
  scope: [Script building OpenSSL Opus and pinned PJSIP for arm64 iphoneos with Xcode toolchain (DEVELOPER_DIR) minimum iOS version from platform spec, install to third_party/install/arm64-ios]
  allowed_paths: [scripts/build-pjsip-ios.sh, third_party/ios/device/**]
  acceptance_criteria: [Archives are arm64 iphoneos (vtool shows platform IOS), config_site.h shared, no video]
  validation: [Run on dev host with DEVELOPER_DIR, vtool -show-build on objects]
  agent_tier: 1
  estimated_complexity: high

- id: BUILD-051
  title: iOS simulator slice build
  milestone: M9
  priority: high
  dependencies: [BUILD-050]
  scope: [Same toolchain for iphonesimulator arm64 (and x86_64 only if the owner wants Intel simulators)]
  allowed_paths: [scripts/build-pjsip-ios-sim.sh, third_party/ios/simulator/**]
  acceptance_criteria: [Archives report platform IOSSIMULATOR, separate install dir from device]
  validation: [Run on dev host]
  agent_tier: 1
  estimated_complexity: medium

- id: BUILD-052
  title: iOS xcframework for dringg_core
  milestone: M9
  priority: high
  dependencies: [BUILD-050, BUILD-051, CORE-003]
  scope: [Build dringg_core static per slice and assemble dringg_core.xcframework with headers and module map]
  allowed_paths: [scripts/make-ios-xcframework.sh, third_party/ios/xcframework/**]
  acceptance_criteria: [xcodebuild -checkFirstLaunchStatus unaffected, xcframework Info.plist lists device and simulator slices, Swift package (BIND-001) links it in a scratch consumer]
  validation: [Run on dev host, consumer build for simulator only]
  agent_tier: 1
  estimated_complexity: medium

- id: BUILD-060
  title: macOS core shared library and xcframework packaging
  milestone: M6
  priority: high
  dependencies: [BUILD-001, CORE-003]
  scope: [Produce libdringg_core.dylib install-name @rpath and a dringg_core.xcframework for macOS arm64 with headers and module map]
  allowed_paths: [scripts/package-core-macos.sh, third_party/macos/**]
  acceptance_criteria: [otool -L shows only system libs, xcframework consumable by BIND-001, symbols limited to dg_*]
  validation: [Run on dev host, nm -gU lists only dg_ exports]
  agent_tier: 1
  estimated_complexity: medium

- id: BUILD-061
  title: Windows core DLL packaging
  milestone: M5
  priority: medium
  dependencies: [BUILD-020, CORE-003]
  scope: [Package dringg_core.dll plus import lib plus PDB layout for the C# binding and MSIX, dependency walk shows only system DLLs and the VC runtime option documented]
  allowed_paths: [scripts/package-core-windows.ps1]
  acceptance_criteria: [Script produces layout under dist/windows/<arch>, dumpbin exports only dg_*]
  validation: [NOT VALIDATABLE ON DEV HOST, CI artifact inspection only]
  agent_tier: 1
  estimated_complexity: medium

- id: BUILD-062
  title: Linux core shared library and pkg-config packaging
  milestone: M7
  priority: medium
  dependencies: [BUILD-030, CORE-003]
  scope: [Install rules for libdringg_core.so with SONAME pkg-config file and headers for the Qt app and Flatpak or AppImage]
  allowed_paths: [scripts/package-core-linux.sh, core/dringg_core.pc.in]
  acceptance_criteria: [readelf shows SONAME, pkg-config --cflags --libs dringg_core works in the container, RPATH policy documented]
  validation: [Docker build and pkg-config check in the container]
  agent_tier: 1
  estimated_complexity: low

- id: BUILD-063
  title: Android native library packaging for the AAR
  milestone: M8
  priority: medium
  dependencies: [BUILD-040, BUILD-041, CORE-003]
  scope: [Build libdringg_core.so per ABI and stage into jniLibs layout consumed by bindings/kotlin, strip and 16 KB page-size alignment check]
  allowed_paths: [scripts/package-core-android.sh, third_party/android/jniLibs/**]
  acceptance_criteria: [Both ABIs staged, readelf -l shows LOAD alignment 0x4000 or greater, no unexpected NEEDED entries]
  validation: [Run on dev host after BUILD-040 and BUILD-041]
  agent_tier: 1
  estimated_complexity: medium

- id: BIND-001
  title: Swift package - module map and engine wrapper
  milestone: M6
  priority: high
  dependencies: [BUILD-060, CORE-003]
  scope: [SwiftPM package DringgKit exposing a Clang module over dringg.h, Engine class wrapping dg_engine with create and destroy and typed throwing calls, no business logic]
  allowed_paths: [bindings/swift/Package.swift, bindings/swift/Sources/DringgKit/Engine*.swift, bindings/swift/Sources/CDringg/**]
  acceptance_criteria: [swift build succeeds on the dev host, status codes mapped to a Swift Error enum including unknown values, struct_size set by the wrapper]
  validation: [DEVELOPER_DIR=Xcode, swift build, swift test]
  agent_tier: 1
  estimated_complexity: medium

- id: BIND-002
  title: Swift AsyncStream events and callback-lifetime tests
  milestone: M6
  priority: high
  dependencies: [BIND-001]
  scope: [Event decoding into Sendable value types inside the callback, AsyncStream consumer, Unmanaged.passRetained user_data released after destroy returns, tests repeating create destroy 50 times with events in flight, unknown enum values tolerated]
  allowed_paths: [bindings/swift/Sources/DringgKit/Events*.swift, bindings/swift/Tests/**]
  acceptance_criteria: [Tests assert no event after destroy and no leak (instruments or malloc stack logging noted), TSan run with swift test --sanitize=thread is clean]
  validation: [swift test, swift test --sanitize=thread]
  agent_tier: 2
  estimated_complexity: high

- id: BIND-010
  title: C# binding with LibraryImport
  milestone: M5
  priority: high
  dependencies: [BUILD-061, CORE-003]
  scope: [Class library Dringg.Interop with source-generated LibraryImport declarations matching dringg.h, SafeHandle for dg_engine, struct layouts with explicit sizes, UTF-8 marshalling]
  allowed_paths: [bindings/csharp/Dringg.Interop/**]
  acceptance_criteria: [dotnet build net10.0 succeeds on the dev host, layout tests compare sizeof with values emitted by a small C helper built from the header]
  validation: [dotnet build, dotnet test the layout tests against the macOS dylib (host build proves marshalling only - Windows load path NOT VALIDATABLE ON DEV HOST)]
  agent_tier: 1
  estimated_complexity: medium

- id: BIND-011
  title: C# events and callback-lifetime tests
  milestone: M5
  priority: high
  dependencies: [BIND-010]
  scope: [UnmanagedCallersOnly static callback, GCHandle to engine wrapper as user_data freed after destroy, copy payloads inside the callback, exception never escapes, event channel abstraction independent of DispatcherQueue]
  allowed_paths: [bindings/csharp/Dringg.Interop.Events/**, bindings/csharp/Dringg.Interop.Tests/**]
  acceptance_criteria: [Tests run create destroy x50 with events in flight on macOS dylib, no callback after destroy, GC.Collect stress does not crash]
  validation: [dotnet test on dev host against macOS dylib, Windows execution NOT VALIDATABLE ON DEV HOST]
  agent_tier: 2
  estimated_complexity: high

- id: BIND-020
  title: JNI shim
  milestone: M8
  priority: high
  dependencies: [BUILD-063, CORE-003]
  scope: [Hand-written C++ JNI layer calling dg_*, global ref to listener, event thread attached once as daemon and detached at thread exit, no JNI calls from PJSIP threads, exceptions cleared and mapped]
  allowed_paths: [bindings/kotlin/jni/**]
  acceptance_criteria: [Builds for both ABIs with the NDK, static review checklist for local ref leaks included in the file header, no logic beyond marshalling]
  validation: [Run NDK build on dev host, execution on emulator via BIND-022]
  agent_tier: 2
  estimated_complexity: high

- id: BIND-021
  title: Kotlin API and SharedFlow events
  milestone: M8
  priority: high
  dependencies: [BIND-020]
  scope: [Kotlin wrapper DringgEngine with suspend-free calls and SharedFlow of sealed Event classes, collection on Dispatchers.Main is the app concern, AutoCloseable semantics]
  allowed_paths: [bindings/kotlin/src/main/**, bindings/kotlin/build.gradle.kts]
  acceptance_criteria: [Gradle assemble succeeds, public API has no JNI types, unknown enum values mapped to Unknown]
  validation: [Gradle with JDK from Android Studio, Gradle with JAVA_HOME set to the Android Studio bundled JDK 21, emulator only]
  agent_tier: 1
  estimated_complexity: medium

- id: BIND-022
  title: Kotlin binding callback-lifetime tests
  milestone: M8
  priority: high
  dependencies: [BIND-021, BUILD-041]
  scope: [Instrumented tests on the x86_64 emulator - repeated create destroy with events in flight, listener global ref released, thread attach detach checked]
  allowed_paths: [bindings/kotlin/src/androidTest/**]
  acceptance_criteria: [Tests pass on emulator, no callback after close, logcat shows no JNI warnings (CheckJNI enabled)]
  validation: [Gradle connectedAndroidTest on emulator, arm64 device NOT AVAILABLE]
  agent_tier: 2
  estimated_complexity: high

- id: BIND-030
  title: Qt C++ RAII wrapper
  milestone: M7
  priority: high
  dependencies: [BUILD-062, CORE-003]
  scope: [Header-only dringg.hpp in namespace dringg with Engine owning dg_engine and QObject adapter emitting signals via QueuedConnection, non-copyable, value-type events]
  allowed_paths: [bindings/qt/include/**, bindings/qt/CMakeLists.txt]
  acceptance_criteria: [Compiles with C++20 in the Qt container, no raw handles exposed, user_data lifetime tied to Engine]
  validation: [Docker build with Qt 6 image (Qt not installed on host)]
  agent_tier: 1
  estimated_complexity: medium

- id: BIND-031
  title: Qt wrapper callback-lifetime tests
  milestone: M7
  priority: high
  dependencies: [BIND-030]
  scope: [Qt Test cases for create destroy loops with events in flight and destruction on the receiving thread, queued signals after destroy are dropped safely]
  allowed_paths: [bindings/qt/tests/**]
  acceptance_criteria: [Tests pass in container under ASan and TSan]
  validation: [Docker, ctest with asan and tsan presets]
  agent_tier: 2
  estimated_complexity: high

- id: MAC-001
  title: macOS app skeleton
  milestone: M6
  priority: high
  dependencies: [BIND-001, DOC-002]
  scope: [Xcode project for a SwiftUI macOS app with local package dependency on bindings/swift, bundle id and entitlements placeholders (sandbox on, network client, audio input, keychain), app README recording how to build with DEVELOPER_DIR]
  allowed_paths: [apps/macos/DringgPhone.xcodeproj/**, apps/macos/DringgPhone/App/**, apps/macos/README.md]
  acceptance_criteria: [App launches to an empty window, build succeeds, no signing identity required for debug]
  validation: [xcodebuild -scheme DringgPhone build with DEVELOPER_DIR, launch via run skill]
  agent_tier: 1
  estimated_complexity: medium

- id: MAC-002
  title: Design tokens
  milestone: M6
  priority: high
  dependencies: [MAC-001, DOC-002]
  scope: [Colour spacing typography radius tokens as Swift constants and asset catalogue colours with light dark and increased-contrast variants taken from docs/specifications/ui-design-system.md]
  allowed_paths: [apps/macos/DringgPhone/DesignSystem/**]
  acceptance_criteria: [Every token in the spec has a Swift symbol, no hard-coded colours elsewhere, preview shows light and dark]
  validation: [xcodebuild build, SwiftUI preview screenshot]
  agent_tier: 1
  estimated_complexity: low

- id: MAC-003
  title: App state store
  milestone: M6
  priority: high
  dependencies: [MAC-001, BIND-002]
  scope: [Observable store projecting the event stream into accounts calls registration state, commands exposed as async methods, single source of truth, no SIP logic]
  allowed_paths: [apps/macos/DringgPhone/Store/**]
  acceptance_criteria: [Unit tests drive the store with a fake event source for UI logic only, store-level tests never count as interop evidence, registration and call transitions covered]
  validation: [xcodebuild test]
  agent_tier: 2
  estimated_complexity: medium

- id: MAC-004
  title: Keychain secret store and accounts UI
  milestone: M6
  priority: high
  dependencies: [MAC-003, MAC-002, CORE-002]
  scope: [KeychainSecretStore (kSecClassGenericPassword per account id), accounts list add edit remove sheet with transport and SRTP and TLS verify options, password handed to core at launch only]
  allowed_paths: [apps/macos/DringgPhone/Accounts/**]
  acceptance_criteria: [Password absent from UserDefaults and logs, edit never displays stored password, account registers vs Asterisk on dev host]
  validation: [xcodebuild test, manual register vs Asterisk container, security find-generic-password check recorded]
  agent_tier: 1
  estimated_complexity: medium

- id: MAC-005
  title: Dial pad
  milestone: M6
  priority: high
  dependencies: [MAC-003, MAC-002]
  scope: [Dial pad view keyboard entry paste sanitising DTMF tones in call and dial string input via core validation]
  allowed_paths: [apps/macos/DringgPhone/DialPad/**]
  acceptance_criteria: [Digits and */# work from keyboard and mouse, invalid characters rejected by core error shown, VoiceOver labels present]
  validation: [xcodebuild test]
  agent_tier: 1
  estimated_complexity: low

- id: MAC-006
  title: Active call card
  milestone: M6
  priority: high
  dependencies: [MAC-003, MAC-002]
  scope: [Call card with peer state timer mute hold DTMF keypad hang up and call quality hint from dg_call_get_stats]
  allowed_paths: [apps/macos/DringgPhone/CallCard/**]
  acceptance_criteria: [Call vs Asterisk 600 shows connected timer mute and hold reflect core events, stats poll rate limited]
  validation: [xcodebuild test, manual call vs echo 600 on dev host]
  agent_tier: 1
  estimated_complexity: medium

- id: MAC-007
  title: Multi-call list
  milestone: M6
  priority: medium
  dependencies: [MAC-006, CORE-032]
  scope: [List of calls with swap hold merge-prepare transfer entry points enabled only for core-supported operations]
  allowed_paths: [apps/macos/DringgPhone/CallList/**]
  acceptance_criteria: [Second incoming call during active call is presented, answering holds first per core policy]
  validation: [xcodebuild test, manual two-call scenario vs Asterisk]
  agent_tier: 1
  estimated_complexity: medium

- id: MAC-008
  title: Incoming call notification
  milestone: M6
  priority: high
  dependencies: [MAC-003, MAC-001]
  scope: [UNUserNotificationCenter alert with Answer and Decline actions, request authorisation lazily, fallback in-app banner when denied]
  allowed_paths: [apps/macos/DringgPhone/Notifications/**]
  acceptance_criteria: [Incoming call from Asterisk 603 produces notification and actions work, denied permission path shows in-app UI]
  validation: [manual vs Asterisk 603 on dev host, xcodebuild test for action mapping]
  agent_tier: 1
  estimated_complexity: medium

- id: MAC-009
  title: Audio device picker
  milestone: M6
  priority: medium
  dependencies: [MAC-003, CORE-034]
  scope: [Input output picker bound to core device ABI with hot-plug refresh and system-default option]
  allowed_paths: [apps/macos/DringgPhone/Audio/**]
  acceptance_criteria: [Selection takes effect on next and current call, unplug of selected device falls back with a visible notice]
  validation: [manual with real headset on dev host (hardware), null-device unit tests]
  agent_tier: 1
  estimated_complexity: medium

- id: MAC-010
  title: Call history view
  milestone: M6
  priority: medium
  dependencies: [MAC-003, CORE-022]
  scope: [Paged history list with redial delete and clear, privacy setting for disabling history]
  allowed_paths: [apps/macos/DringgPhone/History/**]
  acceptance_criteria: [History row appears after a real call, delete removes the row from the SQLite file]
  validation: [xcodebuild test, manual]
  agent_tier: 1
  estimated_complexity: low

- id: MAC-011
  title: Settings
  milestone: M6
  priority: medium
  dependencies: [MAC-003, CORE-037]
  scope: [Settings window - codec priority transport defaults ringtone launch at login (SMAppService) logging level with redaction note]
  allowed_paths: [apps/macos/DringgPhone/Settings/**]
  acceptance_criteria: [Changes persisted by core or UserDefaults per ADR 0004, codec order reflected in negotiated codec vs Asterisk]
  validation: [xcodebuild test, manual]
  agent_tier: 1
  estimated_complexity: medium

- id: MAC-012
  title: Menu-bar item and dock behaviour
  milestone: M6
  priority: medium
  dependencies: [MAC-003]
  scope: [MenuBarExtra with registration status and active call controls, dock badge for missed calls, close-window keeps engine running per setting]
  allowed_paths: [apps/macos/DringgPhone/MenuBar/**]
  acceptance_criteria: [Menu item reflects registration, quit hangs up calls cleanly via engine destroy]
  validation: [xcodebuild build, manual]
  agent_tier: 1
  estimated_complexity: low

- id: MAC-013
  title: "sip: and tel: URL handler"
  milestone: M6
  priority: medium
  dependencies: [MAC-005]
  scope: [CFBundleURLTypes for sip tel sips, open URL routes into dial with confirmation before calling, hostile URL strings rejected via core validation]
  allowed_paths: [apps/macos/DringgPhone/URLHandling/**, apps/macos/DringgPhone/Info-URLTypes.plist]
  acceptance_criteria: ["open sip:600@host launches and prefills", "CRLF injection string refused"]
  validation: [manual open command, xcodebuild test for parser]
  agent_tier: 1
  estimated_complexity: low

- id: MAC-014
  title: Network-change monitor
  milestone: M6
  priority: medium
  dependencies: [MAC-003, CORE-036]
  scope: [NWPathMonitor wrapper calling dg_engine_handle_network_change on path change with debounce, sleep wake handling]
  allowed_paths: [apps/macos/DringgPhone/Network/**]
  acceptance_criteria: [Toggling Wi-Fi off and on triggers one handle call, registration recovers vs Asterisk]
  validation: [manual Wi-Fi toggle on dev host, unit tests for debounce]
  agent_tier: 2
  estimated_complexity: medium

- id: MAC-015
  title: macOS UI tests
  milestone: M6
  priority: medium
  dependencies: [MAC-004, MAC-005, MAC-006]
  scope: [XCUITest suite - launch add account against test server dial 600 hang up, screenshots stored as artifacts]
  allowed_paths: [apps/macos/DringgPhoneUITests/**]
  acceptance_criteria: [Suite passes locally against the Asterisk container, tests skip clearly when the server is down]
  validation: [xcodebuild test with DEVELOPER_DIR and test server up]
  agent_tier: 1
  estimated_complexity: medium

- id: LNX-001
  title: Qt 6 application skeleton and UI technology record
  milestone: M7
  priority: high
  dependencies: [BIND-030, DOC-002]
  scope: [CMake Qt6 app target with main window and engine wiring, record the QML versus Widgets choice only if ui-design-system.md does not already decide it (open decision for the owner otherwise)]
  allowed_paths: [apps/linux/CMakeLists.txt, apps/linux/src/main.cpp, apps/linux/README.md]
  acceptance_criteria: [Builds in the Qt container, starts offscreen with QT_QPA_PLATFORM=offscreen]
  validation: [Docker build and offscreen start, Container build and headless Qt Test via Docker, GUI and desktop audio NOT VALIDATABLE ON DEV HOST (needs a Linux desktop or runner with display)]
  agent_tier: 1
  estimated_complexity: medium

- id: LNX-002
  title: Design tokens
  milestone: M7
  priority: high
  dependencies: [LNX-001, DOC-002]
  scope: [Theme object (colours spacing type scale) from the design spec with light dark high-contrast variants following the Qt colour scheme]
  allowed_paths: [apps/linux/src/theme/**]
  acceptance_criteria: [All spec tokens present, theme follows system dark mode signal]
  validation: [Docker offscreen render test, visual check NOT VALIDATABLE ON DEV HOST without display]
  agent_tier: 1
  estimated_complexity: low

- id: LNX-003
  title: App state model
  milestone: M7
  priority: high
  dependencies: [LNX-001, BIND-031]
  scope: [QAbstractListModel based accounts and calls models fed from the event stream]
  allowed_paths: [apps/linux/src/model/**]
  acceptance_criteria: [Qt Test drives models with a fake event source (UI logic only, not interop evidence)]
  validation: [Docker ctest]
  agent_tier: 2
  estimated_complexity: medium

- id: LNX-004
  title: libsecret credential store
  milestone: M7
  priority: high
  dependencies: [LNX-003, CORE-002]
  scope: [SecretStore using libsecret schema with account id attribute, fallback refuses plaintext storage and shows a clear message when no secret service is running]
  allowed_paths: [apps/linux/src/secrets/**]
  acceptance_criteria: [Password never in QSettings or logs, store retrieve delete tested against gnome-keyring in the container]
  validation: [Docker with dbus and gnome-keyring headless, desktop keyring prompts NOT VALIDATABLE ON DEV HOST]
  agent_tier: 1
  estimated_complexity: medium

- id: LNX-005
  title: Accounts UI
  milestone: M7
  priority: high
  dependencies: [LNX-004, LNX-002]
  scope: [Account list and edit dialog mapping to dg_account_config]
  allowed_paths: [apps/linux/src/ui/accounts/**]
  acceptance_criteria: [Add edit remove work, password field cleared after save]
  validation: [Docker offscreen Qt Test, Container build and headless Qt Test via Docker, GUI and desktop audio NOT VALIDATABLE ON DEV HOST (needs a Linux desktop or runner with display)]
  agent_tier: 1
  estimated_complexity: medium

- id: LNX-006
  title: Dial pad and call card
  milestone: M7
  priority: high
  dependencies: [LNX-003, LNX-002]
  scope: [Dial pad plus active call card with mute hold DTMF hang up timer]
  allowed_paths: [apps/linux/src/ui/call/**]
  acceptance_criteria: [Controls reflect core events, keyboard accessible]
  validation: [Docker offscreen tests, manual call vs Asterisk NOT VALIDATABLE without Linux audio]
  agent_tier: 1
  estimated_complexity: medium

- id: LNX-007
  title: Multi-call list
  milestone: M7
  priority: medium
  dependencies: [LNX-006, CORE-032]
  scope: [Call list with swap and hold]
  allowed_paths: [apps/linux/src/ui/calllist/**]
  acceptance_criteria: [Second call shown and holds first]
  validation: [Docker offscreen tests, Container build and headless Qt Test via Docker, GUI and desktop audio NOT VALIDATABLE ON DEV HOST (needs a Linux desktop or runner with display)]
  agent_tier: 1
  estimated_complexity: medium

- id: LNX-008
  title: freedesktop notifications for incoming calls
  milestone: M7
  priority: high
  dependencies: [LNX-003]
  scope: [org.freedesktop.Notifications via QDBus with Answer Decline actions, capability check for actions support, in-app fallback]
  allowed_paths: [apps/linux/src/notifications/**]
  acceptance_criteria: [Action callbacks mapped, fallback when server lacks actions]
  validation: [Docker with a mock notification daemon (dbus-run-session) proves the D-Bus messages only, real desktop rendering NOT VALIDATABLE ON DEV HOST]
  agent_tier: 1
  estimated_complexity: medium

- id: LNX-009
  title: Audio device picker (PipeWire and PulseAudio)
  milestone: M7
  priority: medium
  dependencies: [LNX-003, CORE-034]
  scope: [Device list via core ABI, document which PJSIP backend (ALSA through PipeWire-pulse) is in use and what hot-plug looks like, no new backend decision here]
  allowed_paths: [apps/linux/src/audio/**]
  acceptance_criteria: [Picker lists devices in container with null sink, selection applied]
  validation: [Docker with null sink only, real PipeWire PulseAudio hardware audio NOT VALIDATABLE ON DEV HOST]
  agent_tier: 1
  estimated_complexity: medium

- id: LNX-010
  title: History and settings
  milestone: M7
  priority: medium
  dependencies: [LNX-003, CORE-022, CORE-037]
  scope: [History view and settings page (codecs transport logging)]
  allowed_paths: [apps/linux/src/ui/history/**, apps/linux/src/ui/settings/**]
  acceptance_criteria: [Rows after calls, settings persisted]
  validation: [Docker offscreen tests]
  agent_tier: 1
  estimated_complexity: medium

- id: LNX-011
  title: "Tray icon and sip: tel: desktop handler"
  milestone: M7
  priority: medium
  dependencies: [LNX-003]
  scope: [StatusNotifierItem tray with fallback to none, .desktop file with x-scheme-handler/sip and tel, single-instance activation forwarding the URL]
  allowed_paths: [apps/linux/src/tray/**, apps/linux/data/*.desktop]
  acceptance_criteria: [desktop-file-validate passes, second launch forwards URL to the running instance]
  validation: [Docker desktop-file-validate and unit tests, tray rendering NOT VALIDATABLE ON DEV HOST]
  agent_tier: 1
  estimated_complexity: medium

- id: LNX-012
  title: Network change monitoring
  milestone: M7
  priority: medium
  dependencies: [LNX-003, CORE-036]
  scope: [QNetworkInformation reachability and NetworkManager D-Bus fallback calling handle_network_change with debounce]
  allowed_paths: [apps/linux/src/network/**]
  acceptance_criteria: [Debounce unit-tested, call issued on change signal]
  validation: [Docker unit tests with simulated signals, real network switching NOT VALIDATABLE ON DEV HOST]
  agent_tier: 2
  estimated_complexity: medium

- id: LNX-013
  title: Qt Test suite and Linux manual checklist
  milestone: M7
  priority: medium
  dependencies: [LNX-005, LNX-006]
  scope: [Aggregate offscreen UI tests plus a manual checklist file for audio devices and notifications to be run on a Linux desktop]
  allowed_paths: [apps/linux/tests/**, apps/linux/MANUAL_CHECKLIST.md]
  acceptance_criteria: [ctest passes in container, checklist items map to testing-strategy.md manual section]
  validation: [Docker ctest, checklist execution NOT VALIDATABLE ON DEV HOST]
  agent_tier: 1
  estimated_complexity: low

- id: WIN-001
  title: WinUI 3 solution skeleton
  milestone: M5
  priority: high
  dependencies: [BIND-011, DOC-002]
  scope: [Solution with WinUI 3 app (Windows App SDK) referencing bindings/csharp, unpackaged and MSIX-ready layout, global.json pinning .NET 10 SDK]
  allowed_paths: [apps/windows/Dringg.sln, apps/windows/Dringg.App/App*, apps/windows/README.md]
  acceptance_criteria: [Solution builds on windows-latest, .NET 10 SDK on macOS cannot build WinUI 3]
  validation: [CI build only. NOT VALIDATABLE ON DEV HOST (no Windows machine), CI compile on windows-latest only once a remote exists, status stays built-unverified until run on Windows hardware or VM]
  agent_tier: 1
  estimated_complexity: medium

- id: WIN-002
  title: Design tokens
  milestone: M5
  priority: high
  dependencies: [WIN-001, DOC-002]
  scope: [ResourceDictionary of brushes spacing typography radii from the design spec with Light Dark HighContrast theme dictionaries]
  allowed_paths: [apps/windows/Dringg.App/Themes/**]
  acceptance_criteria: [All spec tokens defined, high-contrast dictionary present]
  validation: [CI build. NOT VALIDATABLE ON DEV HOST (no Windows machine), CI compile on windows-latest only once a remote exists, status stays built-unverified until run on Windows hardware or VM]
  agent_tier: 1
  estimated_complexity: low

- id: WIN-003
  title: App state store
  milestone: M5
  priority: high
  dependencies: [WIN-001, BIND-011]
  scope: [View-model store projecting events to observable state via DispatcherQueue marshalling, commands as async methods]
  allowed_paths: [apps/windows/Dringg.Core/Store/**, apps/windows/Dringg.Core.Tests/Store/**]
  acceptance_criteria: [xUnit tests with fake event source run on dotnet test net10.0 on the dev host (logic only, not interop evidence)]
  validation: [dotnet test of the platform-neutral library on dev host, WinUI parts NOT VALIDATABLE ON DEV HOST (no Windows machine), CI compile on windows-latest only once a remote exists, status stays built-unverified until run on Windows hardware or VM]
  agent_tier: 2
  estimated_complexity: medium

- id: WIN-004
  title: Credential Locker secret store
  milestone: M5
  priority: high
  dependencies: [WIN-003, CORE-002]
  scope: [PasswordVault based SecretStore behind an interface, password provided to core at launch only]
  allowed_paths: [apps/windows/Dringg.App/Security/**]
  acceptance_criteria: [Interface unit-tested with a fake, real vault round trip evidence only from Windows]
  validation: [Interface tests on dev host, vault behaviour NOT VALIDATABLE ON DEV HOST (no Windows machine), CI compile on windows-latest only once a remote exists, status stays built-unverified until run on Windows hardware or VM]
  agent_tier: 1
  estimated_complexity: medium

- id: WIN-005
  title: Accounts UI
  milestone: M5
  priority: high
  dependencies: [WIN-004, WIN-002]
  scope: [Accounts list and edit flyout]
  allowed_paths: [apps/windows/Dringg.App/Views/Accounts/**]
  acceptance_criteria: [Builds in CI, behaviour verified on Windows]
  validation: [CI build. NOT VALIDATABLE ON DEV HOST (no Windows machine), CI compile on windows-latest only once a remote exists, status stays built-unverified until run on Windows hardware or VM]
  agent_tier: 1
  estimated_complexity: medium

- id: WIN-006
  title: Dial pad and call card
  milestone: M5
  priority: high
  dependencies: [WIN-003, WIN-002]
  scope: [Dial pad and call card views with call controls]
  allowed_paths: [apps/windows/Dringg.App/Views/Call/**]
  acceptance_criteria: [Builds in CI, behaviour verified on Windows]
  validation: [CI build. NOT VALIDATABLE ON DEV HOST (no Windows machine), CI compile on windows-latest only once a remote exists, status stays built-unverified until run on Windows hardware or VM]
  agent_tier: 1
  estimated_complexity: medium

- id: WIN-007
  title: Multi-call list
  milestone: M5
  priority: medium
  dependencies: [WIN-006, CORE-032]
  scope: [Call list with swap hold]
  allowed_paths: [apps/windows/Dringg.App/Views/CallList/**]
  acceptance_criteria: [Builds in CI]
  validation: [CI build. NOT VALIDATABLE ON DEV HOST (no Windows machine), CI compile on windows-latest only once a remote exists, status stays built-unverified until run on Windows hardware or VM]
  agent_tier: 1
  estimated_complexity: medium

- id: WIN-008
  title: Toast notifications for incoming calls
  milestone: M5
  priority: high
  dependencies: [WIN-003]
  scope: [AppNotificationManager toast with Answer Decline buttons and activation routing into the running instance, packaged-identity requirement documented]
  allowed_paths: [apps/windows/Dringg.App/Notifications/**]
  acceptance_criteria: [Activation argument parser unit-tested on dev host, toast display on Windows]
  validation: [Parser tests on dev host, toast NOT VALIDATABLE ON DEV HOST (no Windows machine), CI compile on windows-latest only once a remote exists, status stays built-unverified until run on Windows hardware or VM]
  agent_tier: 1
  estimated_complexity: medium

- id: WIN-009
  title: WASAPI audio device picker
  milestone: M5
  priority: medium
  dependencies: [WIN-003, CORE-034]
  scope: [Picker over core device ABI, MMDevice hot-plug notification triggering core refresh, default-device follow option]
  allowed_paths: [apps/windows/Dringg.App/Audio/**]
  acceptance_criteria: [Builds in CI, device selection verified on Windows hardware]
  validation: [CI build. NOT VALIDATABLE ON DEV HOST (no Windows machine), CI compile on windows-latest only once a remote exists, status stays built-unverified until run on Windows hardware or VM]
  agent_tier: 1
  estimated_complexity: medium

- id: WIN-010
  title: History and settings
  milestone: M5
  priority: medium
  dependencies: [WIN-003, CORE-022, CORE-037]
  scope: [History and settings pages]
  allowed_paths: [apps/windows/Dringg.App/Views/History/**, apps/windows/Dringg.App/Views/Settings/**]
  acceptance_criteria: [Builds in CI]
  validation: [CI build. NOT VALIDATABLE ON DEV HOST (no Windows machine), CI compile on windows-latest only once a remote exists, status stays built-unverified until run on Windows hardware or VM]
  agent_tier: 1
  estimated_complexity: medium

- id: WIN-011
  title: "Tray icon and sip: tel: protocol activation"
  milestone: M5
  priority: medium
  dependencies: [WIN-003]
  scope: [Notification-area icon (H.NotifyIcon or equivalent decision recorded in the task result) and URI protocol registration in the manifest with single-instance redirection]
  allowed_paths: [apps/windows/Dringg.App/Shell/**]
  acceptance_criteria: [Manifest declares sip tel sips, URL parser unit-tested]
  validation: [Parser tests on dev host, shell behaviour NOT VALIDATABLE ON DEV HOST (no Windows machine), CI compile on windows-latest only once a remote exists, status stays built-unverified until run on Windows hardware or VM]
  agent_tier: 1
  estimated_complexity: medium

- id: WIN-012
  title: Network change monitor
  milestone: M5
  priority: medium
  dependencies: [WIN-003, CORE-036]
  scope: [NetworkInformation.NetworkStatusChanged wrapper with debounce calling handle_network_change, modern standby resume handling]
  allowed_paths: [apps/windows/Dringg.Core/Network/**, apps/windows/Dringg.Core.Tests/Network/**]
  acceptance_criteria: [Debounce logic tested on dev host with fake clock]
  validation: [dotnet test on dev host, real network switch NOT VALIDATABLE ON DEV HOST (no Windows machine), CI compile on windows-latest only once a remote exists, status stays built-unverified until run on Windows hardware or VM]
  agent_tier: 2
  estimated_complexity: medium

- id: WIN-013
  title: MSIX packaging project
  milestone: M5
  priority: medium
  dependencies: [WIN-001, BUILD-061]
  scope: [Packaging project producing unsigned MSIX with capabilities (internetClient microphone) and core DLL bundled, signing is REL-003]
  allowed_paths: [apps/windows/Dringg.Package/**]
  acceptance_criteria: [CI produces an unsigned MSIX artifact, manifest lint]
  validation: [CI build. NOT VALIDATABLE ON DEV HOST (no Windows machine), CI compile on windows-latest only once a remote exists, status stays built-unverified until run on Windows hardware or VM]
  agent_tier: 1
  estimated_complexity: medium

- id: WIN-014
  title: Windows UI test project
  milestone: M5
  priority: medium
  dependencies: [WIN-005, WIN-006]
  scope: [UI automation tests via WinAppDriver or Windows Application Driver successor (decision recorded in the task result) dialling the test server]
  allowed_paths: [apps/windows/Dringg.UITests/**]
  acceptance_criteria: [Tests compile in CI, execution requires a Windows desktop session]
  validation: [Compile in CI only. NOT VALIDATABLE ON DEV HOST (no Windows machine), CI compile on windows-latest only once a remote exists, status stays built-unverified until run on Windows hardware or VM]
  agent_tier: 1
  estimated_complexity: medium

- id: AND-001
  title: Android project skeleton
  milestone: M8
  priority: high
  dependencies: [BIND-022, DOC-002]
  scope: [Gradle Kotlin DSL project with Compose app module depending on bindings/kotlin, minSdk and targetSdk set from platform spec, Gradle wrapper pinned]
  allowed_paths: [apps/android/settings.gradle.kts, apps/android/app/build.gradle.kts, apps/android/app/src/main/AndroidManifest.xml, apps/android/app/src/main/java/**/MainActivity.kt]
  acceptance_criteria: [assembleDebug succeeds, app starts on the x86_64 emulator with empty screen]
  validation: [Gradle with JAVA_HOME from Android Studio, emulator launch]
  agent_tier: 1
  estimated_complexity: medium

- id: AND-002
  title: Compose theme and tokens
  milestone: M8
  priority: high
  dependencies: [AND-001, DOC-002]
  scope: [Material 3 theme from design tokens with dynamic colour decision following the spec, light dark and contrast variants]
  allowed_paths: [apps/android/app/src/main/java/**/ui/theme/**]
  acceptance_criteria: [All tokens defined, preview renders]
  validation: [Gradle assemble, Gradle with JAVA_HOME set to the Android Studio bundled JDK 21, emulator only]
  agent_tier: 1
  estimated_complexity: low

- id: AND-003
  title: App state ViewModels
  milestone: M8
  priority: high
  dependencies: [AND-001, BIND-021]
  scope: [ViewModels collecting the SharedFlow on Dispatchers.Main and exposing StateFlow UI state]
  allowed_paths: [apps/android/app/src/main/java/**/state/**, apps/android/app/src/test/**/state/**]
  acceptance_criteria: [JVM unit tests with fake event flow (logic only, not interop evidence)]
  validation: [Gradle test, Gradle with JAVA_HOME set to the Android Studio bundled JDK 21, emulator only]
  agent_tier: 2
  estimated_complexity: medium

- id: AND-004
  title: Keystore-backed secret store
  milestone: M8
  priority: high
  dependencies: [AND-003, CORE-002]
  scope: [AES-GCM key in Android Keystore wrapping credentials in app storage (do not depend on deprecated EncryptedSharedPreferences), password handed to core at start]
  allowed_paths: [apps/android/app/src/main/java/**/security/**]
  acceptance_criteria: [Instrumented test round-trips on emulator, ciphertext at rest verified via run-as pull, hardware-backed attestation NOT VALIDATABLE on emulator]
  validation: [connectedAndroidTest on emulator, real StrongBox NOT AVAILABLE]
  agent_tier: 1
  estimated_complexity: medium

- id: AND-005
  title: Accounts UI
  milestone: M8
  priority: high
  dependencies: [AND-004, AND-002]
  scope: [Compose screens for account list and edit]
  allowed_paths: [apps/android/app/src/main/java/**/ui/accounts/**]
  acceptance_criteria: [Account registers vs Asterisk reachable from the emulator via 10.0.2.2]
  validation: [Gradle build, emulator manual against container]
  agent_tier: 1
  estimated_complexity: medium

- id: AND-006
  title: Dial pad and in-call screen
  milestone: M8
  priority: high
  dependencies: [AND-003, AND-002]
  scope: [Dial pad composable and in-call screen with mute hold DTMF speaker hang up]
  allowed_paths: [apps/android/app/src/main/java/**/ui/call/**]
  acceptance_criteria: [Call to 600 from emulator shows connected timer]
  validation: [Emulator vs Asterisk, audio on emulator uses host mic mapping and is not a device audio test]
  agent_tier: 1
  estimated_complexity: medium

- id: AND-007
  title: Multi-call UI
  milestone: M8
  priority: medium
  dependencies: [AND-006, CORE-032]
  scope: [Call list swap and hold]
  allowed_paths: [apps/android/app/src/main/java/**/ui/calllist/**]
  acceptance_criteria: [Second call presented and first held]
  validation: [Emulator vs Asterisk]
  agent_tier: 1
  estimated_complexity: medium

- id: AND-008
  title: Runtime permissions flow
  milestone: M8
  priority: high
  dependencies: [AND-001]
  scope: [RECORD_AUDIO POST_NOTIFICATIONS (API 33+) and phone-account related permissions requested in context with rationale, denial paths tested]
  allowed_paths: [apps/android/app/src/main/java/**/permissions/**]
  acceptance_criteria: [Each denial leaves the app usable with clear state]
  validation: [Instrumented tests with GrantPermissionRule on emulator]
  agent_tier: 1
  estimated_complexity: medium

- id: AND-009
  title: Foreground service holding registration
  milestone: M8
  priority: high
  dependencies: [AND-003, AND-008]
  scope: [Opt-in foreground service (type phoneCall or microphone per target API rules) keeping the engine registered, notification channel, battery optimisation guidance screen, stops when user disables]
  allowed_paths: [apps/android/app/src/main/java/**/service/**]
  acceptance_criteria: [Service survives backgrounding on emulator, incoming call arrives while the app is backgrounded, Doze behaviour on real devices NOT VALIDATABLE ON DEV HOST]
  validation: [Emulator test of service lifecycle, real device Doze and OEM battery killers NOT AVAILABLE]
  agent_tier: 2
  estimated_complexity: high

- id: AND-010
  title: Telecom integration
  milestone: M8
  priority: high
  dependencies: [AND-009, AND-006]
  scope: [Jetpack core-telecom CallsManager (self-managed) registering incoming and outgoing calls and handling focus and routing callbacks, fallback decision when the platform rejects]
  allowed_paths: [apps/android/app/src/main/java/**/telecom/**]
  acceptance_criteria: [Calls registered with the system, answer decline from system UI mapped to core, Bluetooth and car behaviour NOT VALIDATABLE on emulator]
  validation: [Emulator instrumented tests, physical device NOT AVAILABLE]
  agent_tier: 2
  estimated_complexity: high

- id: AND-011
  title: Incoming call notification and full-screen intent
  milestone: M8
  priority: high
  dependencies: [AND-010]
  scope: [High-priority notification with full-screen intent for locked screen and Answer Decline actions, USE_FULL_SCREEN_INTENT grant handling on API 34+]
  allowed_paths: [apps/android/app/src/main/java/**/incoming/**]
  acceptance_criteria: [Notification shown for incoming 603 call, lock-screen presentation on real device NOT VALIDATABLE on dev host]
  validation: [Emulator manual vs Asterisk 603]
  agent_tier: 1
  estimated_complexity: medium

- id: AND-012
  title: Audio routing
  milestone: M8
  priority: medium
  dependencies: [AND-010]
  scope: [AudioManager communication device selection earpiece speaker Bluetooth wired with route change events]
  allowed_paths: [apps/android/app/src/main/java/**/audio/**]
  acceptance_criteria: [Route list updates on emulator device changes, Bluetooth hardware NOT AVAILABLE]
  validation: [Emulator tests]
  agent_tier: 1
  estimated_complexity: medium

- id: AND-013
  title: History settings and deep links
  milestone: M8
  priority: medium
  dependencies: [AND-003, CORE-022, CORE-037]
  scope: [History screen settings screen and intent filters for sip and tel]
  allowed_paths: [apps/android/app/src/main/java/**/ui/history/**, apps/android/app/src/main/java/**/ui/settings/**, apps/android/app/src/main/java/**/deeplink/**]
  acceptance_criteria: [adb am start with sip URI prefills dial, hostile URI refused]
  validation: [Emulator adb tests]
  agent_tier: 1
  estimated_complexity: medium

- id: AND-014
  title: Network callback monitor
  milestone: M8
  priority: medium
  dependencies: [AND-003, CORE-036]
  scope: [ConnectivityManager default-network callback with debounce calling handle_network_change]
  allowed_paths: [apps/android/app/src/main/java/**/network/**]
  acceptance_criteria: [Debounce unit-tested, emulator airplane toggle triggers one handle call]
  validation: [Gradle test, emulator adb toggle]
  agent_tier: 2
  estimated_complexity: medium

- id: AND-015
  title: Optional FCM wake integration
  milestone: M8
  priority: low
  dependencies: [AND-009, PUSH-001]
  scope: [FCM data-message receiver starting the foreground service and registering the push token via the PUSH-001 hook, disabled unless the owner supplies a gateway (ADR 0007), no Google dependency in the default build flavour]
  allowed_paths: [apps/android/app/src/fcm/**]
  acceptance_criteria: [Default flavour has no Firebase dependency, fcm flavour builds, end-to-end push NOT VALIDATABLE without owner-approved gateway]
  validation: [Gradle assemble both flavours, push delivery BLOCKED on owner decision]
  agent_tier: 1
  estimated_complexity: medium

- id: AND-016
  title: Android instrumented UI tests
  milestone: M8
  priority: medium
  dependencies: [AND-005, AND-006]
  scope: [Compose UI tests - add account call 600 hang up, screenshots as artifacts]
  allowed_paths: [apps/android/app/src/androidTest/**]
  acceptance_criteria: [Suite passes on emulator against the Asterisk container]
  validation: [connectedAndroidTest]
  agent_tier: 1
  estimated_complexity: medium

- id: IOS-001
  title: iOS app skeleton
  milestone: M9
  priority: high
  dependencies: [BIND-002, BUILD-052, DOC-002]
  scope: [Xcode project for SwiftUI iOS app depending on bindings/swift and the iOS xcframework, capabilities declared (audio background mode voip only if ADR 0007 outcome requires)]
  allowed_paths: [apps/ios/DringgPhone.xcodeproj/**, apps/ios/DringgPhone/App/**, apps/ios/README.md]
  acceptance_criteria: [Builds for simulator, launches in the simulator]
  validation: [xcodebuild for iphonesimulator with DEVELOPER_DIR, physical iPhone NOT AVAILABLE ON DEV HOST, simulator-only result must be labelled simulator-only]
  agent_tier: 1
  estimated_complexity: medium

- id: IOS-002
  title: Design tokens
  milestone: M9
  priority: high
  dependencies: [IOS-001, DOC-002]
  scope: [iOS token constants and asset catalogue with Dynamic Type scale]
  allowed_paths: [apps/ios/DringgPhone/DesignSystem/**]
  acceptance_criteria: [All spec tokens present]
  validation: [xcodebuild build]
  agent_tier: 1
  estimated_complexity: low

- id: IOS-003
  title: App state store
  milestone: M9
  priority: high
  dependencies: [IOS-001, BIND-002]
  scope: [Observable store of the event stream, scene lifecycle hooks for engine start stop]
  allowed_paths: [apps/ios/DringgPhone/Store/**]
  acceptance_criteria: [Unit tests with fake events (logic only)]
  validation: [xcodebuild test on simulator]
  agent_tier: 2
  estimated_complexity: medium

- id: IOS-004
  title: Keychain store and accounts UI
  milestone: M9
  priority: high
  dependencies: [IOS-003, IOS-002, CORE-002]
  scope: [Keychain items with kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly and accounts screens]
  allowed_paths: [apps/ios/DringgPhone/Accounts/**]
  acceptance_criteria: [Password only in Keychain, account registers vs Asterisk from the simulator]
  validation: [xcodebuild test, simulator manual vs container]
  agent_tier: 1
  estimated_complexity: medium

- id: IOS-005
  title: Dial pad and in-call screen
  milestone: M9
  priority: high
  dependencies: [IOS-003, IOS-002]
  scope: [Dial pad in-call controls DTMF]
  allowed_paths: [apps/ios/DringgPhone/Call/**]
  acceptance_criteria: [Call to 600 from simulator connects, simulator audio is not device audio evidence]
  validation: [simulator manual]
  agent_tier: 1
  estimated_complexity: medium

- id: IOS-006
  title: Multi-call UI
  milestone: M9
  priority: medium
  dependencies: [IOS-005, CORE-032]
  scope: [Call list swap hold]
  allowed_paths: [apps/ios/DringgPhone/CallList/**]
  acceptance_criteria: [Second call presented and first held]
  validation: [simulator manual vs Asterisk]
  agent_tier: 1
  estimated_complexity: medium

- id: IOS-007
  title: Core audio-session ABI hook
  milestone: M9
  priority: high
  dependencies: [CORE-034]
  scope: [Additive ABI functions telling the core that the platform has activated or deactivated the audio session so the sound device starts or stops, per threading-model.md platform notes]
  allowed_paths: [core/include/dringg/dringg.h, core/src/audio_session.*, core/tests/audio_session_*.cpp]
  acceptance_criteria: [Append-only ABI, unit tests with null device, no regression of existing tests]
  validation: [presets dev and asan, reviewed by tier 2 as it edits the public header]
  agent_tier: 2
  estimated_complexity: medium

- id: IOS-008
  title: AVAudioSession manager
  milestone: M9
  priority: high
  dependencies: [IOS-007, IOS-001]
  scope: [AVAudioSession category playAndRecord mode voiceChat route handling interruptions media services reset, activation driven from CallKit didActivate]
  allowed_paths: [apps/ios/DringgPhone/AudioSession/**]
  acceptance_criteria: [Interruption and route-change handlers unit-tested with fakes, real interruption behaviour NOT VALIDATABLE on simulator]
  validation: [xcodebuild test, physical iPhone NOT AVAILABLE ON DEV HOST, simulator-only result must be labelled simulator-only]
  agent_tier: 2
  estimated_complexity: high

- id: IOS-009
  title: CallKit provider and controller
  milestone: M9
  priority: high
  dependencies: [IOS-008, IOS-003]
  scope: [CXProvider and CXCallController mapping core call events to system call UI, hold swap DTMF mute actions, ringtone and icon]
  allowed_paths: [apps/ios/DringgPhone/CallKit/**]
  acceptance_criteria: [Simulator can show CallKit transaction logs for outgoing calls, full incoming CallKit UI audio hand-off requires physical device and is NOT VALIDATABLE on dev host]
  validation: [xcodebuild test for mapping, physical iPhone NOT AVAILABLE ON DEV HOST, simulator-only result must be labelled simulator-only]
  agent_tier: 2
  estimated_complexity: high

- id: IOS-010
  title: Foreground incoming call presentation (ADR 0007 baseline)
  milestone: M9
  priority: high
  dependencies: [IOS-009]
  scope: [In-app incoming call UI plus local notification when the app is foreground or recently backgrounded, UI states clearly that background reception needs a push-capable server]
  allowed_paths: [apps/ios/DringgPhone/Incoming/**]
  acceptance_criteria: [Incoming 603 call while foreground in simulator presented, limitation text matches ADR 0007]
  validation: [simulator manual]
  agent_tier: 1
  estimated_complexity: medium

- id: IOS-011
  title: PushKit VoIP push integration (optional; ADR 0007 open)
  milestone: M9
  priority: low
  dependencies: [IOS-009, PUSH-001]
  scope: [PushKit registry delegate reporting to CallKit within the required time on every push, token handed to the core hook, compiled out unless an owner-approved gateway or PBX exists]
  allowed_paths: [apps/ios/DringgPhone/Push/**]
  acceptance_criteria: [Builds behind a feature flag, end-to-end push NOT VALIDATABLE without Apple Developer account physical device and gateway, BLOCKED on owner decision]
  validation: [xcodebuild build, delivery BLOCKED]
  agent_tier: 2
  estimated_complexity: high

- id: IOS-012
  title: History settings and URL handling
  milestone: M9
  priority: medium
  dependencies: [IOS-003, CORE-022, CORE-037]
  scope: [History settings and sip tel URL scheme handling]
  allowed_paths: [apps/ios/DringgPhone/History/**, apps/ios/DringgPhone/Settings/**, apps/ios/DringgPhone/URLHandling/**]
  acceptance_criteria: [open via xcrun simctl openurl sip URI prefills dial, hostile URI refused]
  validation: [xcodebuild test, simctl]
  agent_tier: 1
  estimated_complexity: medium

- id: IOS-013
  title: Network path monitor and app-lifecycle recovery
  milestone: M9
  priority: medium
  dependencies: [IOS-003, CORE-036]
  scope: [NWPathMonitor with debounce plus re-register on foreground, engine suspend policy]
  allowed_paths: [apps/ios/DringgPhone/Network/**]
  acceptance_criteria: [Debounce tested, foreground resume re-registers vs Asterisk in simulator]
  validation: [xcodebuild test, simulator manual]
  agent_tier: 2
  estimated_complexity: medium

- id: IOS-014
  title: iOS XCUITest suite
  milestone: M9
  priority: medium
  dependencies: [IOS-004, IOS-005]
  scope: [XCUITest add account dial 600 hang up in the simulator]
  allowed_paths: [apps/ios/DringgPhoneUITests/**]
  acceptance_criteria: [Suite passes on simulator against the container]
  validation: [xcodebuild test -destination simulator, physical iPhone NOT AVAILABLE ON DEV HOST, simulator-only result must be labelled simulator-only]
  agent_tier: 1
  estimated_complexity: medium

- id: PUSH-001
  title: Core push-token and RFC 8599 Contact parameter hooks
  milestone: M9
  priority: medium
  dependencies: [CORE-012]
  scope: [Additive ABI to set pn-provider pn-param pn-prid on an account Contact, no push infrastructure in the core (ADR 0007)]
  allowed_paths: [core/include/dringg/dringg.h, core/src/push_params.*, core/tests/push_*.cpp]
  acceptance_criteria: [Unit tests assert the Contact header parameters, append-only ABI, integration against Asterisk is limited to header acceptance]
  validation: [presets, REGISTER captured with sngrep or SIPp]
  agent_tier: 2
  estimated_complexity: medium

- id: IOP-001
  title: Interoperability matrix definition and harness
  milestone: M10
  priority: high
  dependencies: [IT-013]
  scope: [tests/interoperability/matrix.yaml listing server x transport x codec x SRTP x scenario plus runner producing a results JSON with core version and server version]
  allowed_paths: [tests/interoperability/**]
  acceptance_criteria: [Runner executes subset vs Asterisk and FreeSWITCH, result files include commit and server image digest]
  validation: [pytest on dev host]
  agent_tier: 1
  estimated_complexity: medium

- id: IOP-002
  title: Asterisk and FreeSWITCH full matrix run from the macOS core
  milestone: M10
  priority: high
  dependencies: [IOP-001]
  scope: [Run the whole matrix (UDP TCP TLS, Opus G.722 PCMA PCMU, SRTP on off, hold transfer DTMF) and file failures as tasks]
  allowed_paths: [docs/specifications/sip-interoperability.md]
  acceptance_criteria: [Every cell is PASS FAIL or NOT RUN with evidence path, no cell passed by mock]
  validation: [pytest matrix on dev host]
  agent_tier: 1
  estimated_complexity: medium

- id: IOP-003
  title: Real provider and PBX runs (owner-supplied accounts)
  milestone: M10
  priority: medium
  dependencies: [IOP-002]
  scope: [Run register and call subset against provider accounts the owner supplies, credentials via env only never committed]
  allowed_paths: [tests/interoperability/providers/**]
  acceptance_criteria: [Results appended with provider name only if the owner allows naming, BLOCKED until accounts are provided]
  validation: [BLOCKED on owner, cannot be simulated]
  agent_tier: 1
  estimated_complexity: low

- id: IOP-004
  title: macOS to iOS-simulator app-to-app calls via Asterisk
  milestone: M10
  priority: high
  dependencies: [MAC-015, IOS-014, IOP-001]
  scope: [Scripted call between macOS app and iOS simulator app through Asterisk with RTP counters from both ends]
  allowed_paths: [tests/interoperability/apps/macos_ios_sim/**]
  acceptance_criteria: [Both directions pass, evidence labelled simulator]
  validation: [XCUITest plus pytest on dev host]
  agent_tier: 1
  estimated_complexity: medium

- id: IOP-005
  title: Android emulator to macOS app calls
  milestone: M10
  priority: medium
  dependencies: [AND-016, MAC-015, IOP-001]
  scope: [App-to-app calls through Asterisk with emulator reaching host via 10.0.2.2]
  allowed_paths: [tests/interoperability/apps/android_macos/**]
  acceptance_criteria: [Both directions pass with codec and RTP evidence]
  validation: [Dev host emulator, physical device NOT AVAILABLE]
  agent_tier: 1
  estimated_complexity: medium

- id: IOP-006
  title: Linux app calls to and from other platforms
  milestone: M10
  priority: medium
  dependencies: [LNX-013, IOP-001]
  scope: [App-to-app calls with the Linux app (container or Linux desktop)]
  allowed_paths: [tests/interoperability/apps/linux/**]
  acceptance_criteria: [Matrix rows updated, real audio path NOT VALIDATABLE on dev host]
  validation: [Container headless calls only, Container build and headless Qt Test via Docker, GUI and desktop audio NOT VALIDATABLE ON DEV HOST (needs a Linux desktop or runner with display)]
  agent_tier: 1
  estimated_complexity: medium

- id: IOP-007
  title: Windows app calls to and from other platforms
  milestone: M10
  priority: medium
  dependencies: [WIN-014, IOP-001]
  scope: [App-to-app calls with the Windows app]
  allowed_paths: [tests/interoperability/apps/windows/**]
  acceptance_criteria: [Matrix rows updated from a Windows run]
  validation: [NOT VALIDATABLE ON DEV HOST, requires Windows hardware or VM supplied by the owner]
  agent_tier: 1
  estimated_complexity: medium

- id: SEC-001
  title: Independent security review of core and C ABI
  milestone: M11
  priority: high
  dependencies: [CORE-037, BIND-002]
  scope: [Independent tier-3 read-only review - ABI struct_size handling lifetimes exceptions credentials log redaction SQLite use]
  allowed_paths: []
  acceptance_criteria: [Findings with file line and failure scenario, each confirmed finding becomes a corrective task, reviewer is a different model instance from the author]
  validation: [read-only, n/a]
  agent_tier: 3
  estimated_complexity: high

- id: SEC-002
  title: Independent security review of bindings and apps secret handling
  milestone: M11
  priority: high
  dependencies: [MAC-004, IOS-004, AND-004, LNX-004, WIN-004]
  scope: [Review secret storage log content crash reports URL handlers push token handling across apps]
  allowed_paths: []
  acceptance_criteria: [Findings list with severity, WIN and unavailable-platform parts reviewed statically and labelled so]
  validation: [read-only, n/a]
  agent_tier: 3
  estimated_complexity: high

- id: SEC-003
  title: TLS policy tests
  milestone: M11
  priority: high
  dependencies: [IT-003]
  scope: [Tests for minimum TLS version cipher policy hostname and SAN verification expired cert wrong CA SNI using Asterisk with generated certificates]
  allowed_paths: [tests/security/tls/**, infrastructure/sip-test-server/certs/**]
  acceptance_criteria: [All negative cases fail closed with specific reason, tls_verify_server default asserted]
  validation: [pytest on dev host]
  agent_tier: 1
  estimated_complexity: medium

- id: SEC-004
  title: Fuzz campaign - URI and dial-string
  milestone: M11
  priority: high
  dependencies: [CORE-010]
  scope: [Extend corpus and run the libFuzzer target for a long bounded campaign with ASan UBSan, triage and minimise findings]
  allowed_paths: [core/fuzz/corpus/uri/**, tests/security/fuzz-reports/uri/**]
  acceptance_criteria: [Campaign log with total executions and duration, zero crashes or each crash filed as a task]
  validation: [libFuzzer on dev host (duration recorded)]
  agent_tier: 1
  estimated_complexity: medium

- id: SEC-005
  title: Fuzz campaign - ABI struct_size and event handling
  milestone: M11
  priority: high
  dependencies: [CORE-012]
  scope: [Fuzz target feeding arbitrary struct_size and field content to dg_account_add and call functions]
  allowed_paths: [core/fuzz/abi_fuzz.cpp, tests/security/fuzz-reports/abi/**]
  acceptance_criteria: [Target builds, no crash in bounded campaign, oversize and zero struct_size cases covered]
  validation: [libFuzzer on dev host]
  agent_tier: 1
  estimated_complexity: medium

- id: SEC-006
  title: SIP message parsing fuzz and SIPp malformed scenarios
  milestone: M11
  priority: medium
  dependencies: [IT-002]
  scope: [Harness feeding malformed SIP from SIPp scenarios to a running dringg-cli, assert no crash and sane failure]
  allowed_paths: [tests/security/sipp/**]
  acceptance_criteria: [Malformed messages never crash the engine, results logged]
  validation: [SIPp in Docker on dev host]
  agent_tier: 1
  estimated_complexity: medium

- id: SEC-007
  title: Dependency scanning in CI
  milestone: M11
  priority: high
  dependencies: [CI-001]
  scope: [Workflow running OSV or equivalent against pinned versions (PJSIP OpenSSL Opus SQLite) plus Dependabot for actions, weekly schedule]
  allowed_paths: [.github/workflows/dependency-scan.yml, .github/dependabot.yml]
  acceptance_criteria: [Lints clean, scheduled run documented, PJSIP has no package manager so a manual advisory check list file is included]
  validation: [actionlint, green run needs a remote]
  agent_tier: 1
  estimated_complexity: low

- id: SEC-008
  title: SBOM generation
  milestone: M11
  priority: medium
  dependencies: [SEC-007]
  scope: [Script generating SPDX or CycloneDX SBOM from pins (PJSIP OpenSSL Opus libsrtp SQLite doctest and per-platform deps)]
  allowed_paths: [scripts/generate-sbom.sh, third_party/sbom/**]
  acceptance_criteria: [SBOM validates with a schema checker, versions match pin files]
  validation: [run on dev host]
  agent_tier: 1
  estimated_complexity: medium

- id: SEC-009
  title: OpenSSL on Apple trust store evaluation (ADR 0006)
  milestone: M11
  priority: high
  dependencies: [MAC-004, IOS-004]
  scope: [Evaluate exporting system roots to PEM versus PJSIP Apple network backend, produce a recommendation record without changing the backend]
  allowed_paths: [docs/architecture/decisions/0010-apple-trust-store-evaluation.md]
  acceptance_criteria: [Document lists behaviour on enterprise roots and revocation, decision remains the owner or orchestrator]
  validation: [dev host experiments with a private CA]
  agent_tier: 2
  estimated_complexity: medium

- id: PERF-001
  title: Performance budgets and measurement harness
  milestone: M11
  priority: medium
  dependencies: [IOP-002]
  scope: [Define budgets (call setup time idle CPU in-call CPU memory) in a spec and a script measuring them from dringg-cli on macOS]
  allowed_paths: [docs/specifications/performance-budgets.md, tests/perf/**]
  acceptance_criteria: [Budgets stated with method, baseline numbers recorded as measured on named hardware]
  validation: [run on dev host]
  agent_tier: 1
  estimated_complexity: medium

- id: PERF-002
  title: Long-duration soak and call churn
  milestone: M11
  priority: medium
  dependencies: [PERF-001]
  scope: [1-hour and 500-call churn run for leaks and thread growth under ASan and plain builds]
  allowed_paths: [tests/perf/soak/**]
  acceptance_criteria: [No leak growth beyond threshold, thread count stable]
  validation: [dev host run, duration recorded]
  agent_tier: 1
  estimated_complexity: medium

- id: PERF-003
  title: Mobile battery and wake-up measurement plan
  milestone: M11
  priority: low
  dependencies: [AND-009, IOS-013]
  scope: [Procedure and scripts for battery and wake-up measurement with the foreground service or foreground iOS usage]
  allowed_paths: [tests/perf/mobile/**]
  acceptance_criteria: [Plan reviewed, measurements require physical devices and are NOT VALIDATABLE on dev host]
  validation: [procedure only, physical devices NOT AVAILABLE]
  agent_tier: 1
  estimated_complexity: low

- id: A11Y-001
  title: Accessibility criteria and checklist
  milestone: M11
  priority: medium
  dependencies: [DOC-002]
  scope: [Per-platform checklist covering screen reader names focus order keyboard operation contrast reduced motion dynamic text]
  allowed_paths: [docs/specifications/accessibility-checklist.md]
  acceptance_criteria: [Each criterion testable and mapped to platform tooling]
  validation: [review]
  agent_tier: 1
  estimated_complexity: low

- id: A11Y-002
  title: macOS and iOS accessibility audit (VoiceOver)
  milestone: M11
  priority: medium
  dependencies: [A11Y-001, MAC-015, IOS-014]
  scope: [Run checklist with VoiceOver and Accessibility Inspector, fix via tasks]
  allowed_paths: [docs/specifications/a11y-reports/apple.md]
  acceptance_criteria: [Report with pass fail per item, iOS device-only items labelled NOT VALIDATABLE on simulator]
  validation: [Accessibility Inspector on dev host]
  agent_tier: 1
  estimated_complexity: medium

- id: A11Y-003
  title: Android TalkBack audit
  milestone: M11
  priority: medium
  dependencies: [A11Y-001, AND-016]
  scope: [Run checklist with Accessibility Scanner or TalkBack on emulator]
  allowed_paths: [docs/specifications/a11y-reports/android.md]
  acceptance_criteria: [Report, physical-device TalkBack gestures NOT VALIDATABLE on dev host]
  validation: [emulator]
  agent_tier: 1
  estimated_complexity: medium

- id: A11Y-004
  title: Windows Narrator and keyboard audit
  milestone: M11
  priority: medium
  dependencies: [A11Y-001, WIN-014]
  scope: [Run checklist with Narrator Accessibility Insights]
  allowed_paths: [docs/specifications/a11y-reports/windows.md]
  acceptance_criteria: [Report produced on Windows]
  validation: [NOT VALIDATABLE ON DEV HOST, requires Windows hardware]
  agent_tier: 1
  estimated_complexity: medium

- id: A11Y-005
  title: Linux Orca and keyboard audit
  milestone: M11
  priority: medium
  dependencies: [A11Y-001, LNX-013]
  scope: [Run checklist with Orca and Accerciser]
  allowed_paths: [docs/specifications/a11y-reports/linux.md]
  acceptance_criteria: [Report produced on a Linux desktop]
  validation: [NOT VALIDATABLE ON DEV HOST, requires Linux desktop]
  agent_tier: 1
  estimated_complexity: medium

- id: REL-001
  title: Third-party licence notice generator
  milestone: M12
  priority: high
  dependencies: [SEC-008]
  scope: [Script generating THIRD_PARTY_NOTICES per platform from SBOM and pin files with full licence texts]
  allowed_paths: [scripts/generate-notices.sh, LICENSES/**, THIRD_PARTY_NOTICES.md]
  acceptance_criteria: [Every shipped dependency has a notice, GPL source-offer statement included, check fails on unknown licence]
  validation: [run on dev host]
  agent_tier: 1
  estimated_complexity: medium

- id: REL-002
  title: macOS packaging sign and notarise script
  milestone: M12
  priority: high
  dependencies: [MAC-015, BUILD-060, REL-001]
  scope: [Script building the .app archive signing with Developer ID hardened runtime notarising and stapling into a dmg, reads identity from env, unsigned dev path default]
  allowed_paths: [scripts/release-macos.sh, apps/macos/ExportOptions.plist]
  acceptance_criteria: [Unsigned dmg builds on the dev host, signed and notarised path needs an Apple Developer ID and owner approval - NOT VALIDATABLE until supplied]
  validation: [Unsigned build on dev host, notarytool run BLOCKED on owner-provided credentials]
  agent_tier: 1
  estimated_complexity: high

- id: REL-003
  title: Windows MSIX signing and packaging
  milestone: M12
  priority: high
  dependencies: [WIN-013, REL-001]
  scope: [Signing workflow step using a certificate from CI secrets, timestamping, test-signing path for CI]
  allowed_paths: [scripts/release-windows.ps1]
  acceptance_criteria: [Unsigned and test-signed MSIX built in CI, trusted signature needs a purchased certificate - BLOCKED on owner]
  validation: [CI only. NOT VALIDATABLE ON DEV HOST (no Windows machine), CI compile on windows-latest only once a remote exists, status stays built-unverified until run on Windows hardware or VM]
  agent_tier: 1
  estimated_complexity: medium

- id: REL-004
  title: Linux packaging (Flatpak or AppImage - spike and implement chosen)
  milestone: M12
  priority: medium
  dependencies: [LNX-013, BUILD-062, REL-001]
  scope: [Build both a Flatpak manifest and an AppImage recipe as a spike and document trade-offs, implement the format the owner selects]
  allowed_paths: [packaging/linux/**, scripts/release-linux.sh]
  acceptance_criteria: [Both artifacts build in the container, selected format recorded as owner decision, runtime launch NOT VALIDATABLE without a Linux desktop]
  validation: [Container build, Container build and headless Qt Test via Docker, GUI and desktop audio NOT VALIDATABLE ON DEV HOST (needs a Linux desktop or runner with display)]
  agent_tier: 1
  estimated_complexity: medium

- id: REL-005
  title: Android AAB and APK signing
  milestone: M12
  priority: high
  dependencies: [AND-016, BUILD-063, REL-001]
  scope: [Gradle release config reading keystore from env, AAB and APK outputs, 16 KB alignment and target API checks, Play Console account is owner-owned]
  allowed_paths: [scripts/release-android.sh, apps/android/app/release.gradle.kts]
  acceptance_criteria: [Unsigned or debug-signed release builds on dev host, upload keystore creation is the owner step]
  validation: [Gradle with Android Studio JDK, Play upload BLOCKED on owner]
  agent_tier: 1
  estimated_complexity: medium

- id: REL-006
  title: iOS archive and distribution path (blocked on ADR 0005)
  milestone: M12
  priority: medium
  dependencies: [IOS-014, REL-001]
  scope: [Archive script producing an unsigned xcarchive, distribution route (App Store TestFlight outside store) depends on R-01]
  allowed_paths: [scripts/release-ios.sh]
  acceptance_criteria: [Unsigned archive builds for device, no submission until the owner resolves R-01 and provides a developer account]
  validation: [xcodebuild archive unsigned, submission BLOCKED on owner]
  agent_tier: 1
  estimated_complexity: medium

- id: REL-007
  title: Reproducible release workflow
  milestone: M12
  priority: high
  dependencies: [REL-002, REL-003, REL-004, REL-005]
  scope: [Tag-triggered GitHub Actions workflow building all artifacts from pinned sources with SOURCE_DATE_EPOCH checksums provenance attestation draft release only]
  allowed_paths: [.github/workflows/release.yml]
  acceptance_criteria: [Workflow lints clean, rebuild twice produces identical checksums where platform tooling allows (differences documented), creates a DRAFT release only, runner-minute estimate recorded]
  validation: [actionlint, run needs a remote, macOS and Windows runner cost needs owner approval]
  agent_tier: 2
  estimated_complexity: high

- id: REL-008
  title: Release notes and changelog generation
  milestone: M12
  priority: medium
  dependencies: [REL-001]
  scope: [Script generating release notes from conventional commit history and task ids with known-limitations section pulled from risk register statuses]
  allowed_paths: [scripts/release-notes.sh, CHANGELOG.md]
  acceptance_criteria: [Output lists only evidenced features per platform per testing-strategy.md]
  validation: [run on dev host]
  agent_tier: 1
  estimated_complexity: low

- id: REL-009
  title: Pre-release verification evidence bundle
  milestone: M12
  priority: high
  dependencies: [REL-007, IOP-002, SEC-001]
  scope: [Collect test results interop matrix security review closure and a per-platform support-claim table into one evidence document]
  allowed_paths: [docs/releases/evidence-template.md]
  acceptance_criteria: [Each claimed platform row links evidence, unvalidated platforms listed as unverified]
  validation: [review by tier 3]
  agent_tier: 3
  estimated_complexity: medium

- id: REL-010
  title: Owner approval to publish
  milestone: M12
  priority: high
  dependencies: [REL-009]
  scope: [BLOCKED ON THE PROJECT OWNER. Owner reviews evidence bundle licence position (R-01) signing costs and explicitly approves publishing, no agent may publish or push tags to a public release before this task is closed by the owner]
  allowed_paths: [docs/releases/owner-approval.md]
  acceptance_criteria: [Owner approval recorded verbatim with date and scope per platform]
  validation: [none - human decision only]
  agent_tier: 3
  estimated_complexity: low
```
