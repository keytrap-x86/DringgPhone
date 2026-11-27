# DringgPhone

## Build downloads

All distributable builds are collected directly in the git-ignored root [`releases/`](releases/) folder, including
standalone Windows executables, Android APKs and macOS `.app` bundles. Release build commands stage their outputs
there automatically. Run `pnpm release:collect` to collect existing outputs; [`releases/README.md`](releases/README.md)
and `releases/manifest.json` list the files and checksums.

An open-source, native, cross-platform SIP softphone: one shared C++20 core (PJSIP/PJSUA2 behind a
stable C ABI) and a native app per platform (WinUI 3, SwiftUI, Jetpack Compose, Qt 6). Works with
standard SIP servers and providers; no proprietary cloud, no mandatory account.

**Status: early development.** No platform is supported yet. See `docs/planning/milestones.md` and
`.agent/project-state.json` for what is actually built and tested.

## Tauri desktop application

The Svelte 5 / Tauri v2 application lives in [`apps/tauri`](apps/tauri/README.md) and reuses the real SIP core and Rust domain logic. Run `pnpm --dir apps/tauri install --frozen-lockfile` and `pnpm dev:tauri` after building the core archive. The existing Swift and GPUI apps are retained. The Tauri development identity keeps their data separate; migration is an explicit in-app action.

See [`docs/FEATURE_PARITY.md`](docs/FEATURE_PARITY.md) and [`docs/TEST_REPORT.md`](docs/TEST_REPORT.md) for implemented behavior, executed tests, and outstanding platform/release gates.

## Layout

| Path | Contents |
|---|---|
| `core/` | Shared native core; public interface is `core/include/dringg/dringg.h` |
| `bindings/` | Thin language bindings (C#, Swift, Kotlin/JNI, Qt) |
| `apps/` | Native applications |
| `tools/` | `dringg-cli`, a headless harness over the C ABI |
| `tests/`, `infrastructure/` | Integration/interop tests and the containerized SIP servers they run against |
| `third_party/` | Dependency pins and PJSIP build configuration |
| `docs/` | Architecture, specifications, planning |

## Build the core (macOS / Linux)

Prerequisites: CMake ≥ 3.25, Ninja, a C++20 compiler, OpenSSL 3, Opus, pkg-config
(macOS: `brew install cmake ninja pkg-config openssl@3 opus`).

```sh
./scripts/build-pjsip.sh          # builds the pinned PJSIP into third_party/install/<triple>
cmake --preset dev && cmake --build --preset dev && ctest --preset dev
```
### Linux (container)

Needs only Docker. Builds the pinned PJSIP for Linux and runs the `dev` and `asan`
presets (the latter with LeakSanitizer) inside an Ubuntu 24.04 container:

```sh
./scripts/linux-container-build.sh            # or: ./scripts/linux-container-build.sh dev
```

The container's `build/` and `.deps/` are Docker volumes, so host build dirs stay untouched.

## Build the core (Windows, MSVC x64)

Prerequisites: Visual Studio 2022 or Build Tools 2022 with "Desktop development with C++" (MSVC v143 x64 and a
Windows SDK; VS's bundled CMake and Ninja are used), Node + pnpm, and Rust `x86_64-pc-windows-msvc` for the desktop
app. From a plain terminal (the tasks enter the Visual Studio environment themselves, for their own process only):

```bat
pnpm build:core:windows   & rem pinned OpenSSL, Opus, SQLite, PJSIP + the core -> build\desktop\core-windows-x64\DringgCore.lib
pnpm test:core            & rem core unit tests (CMake preset windows-dev)
pnpm dev:desktop          & rem the desktop app (debug, development app id)
```

The dependency build (`scripts/build-deps-windows.ps1`) fetches checksum-verified pinned sources and two portable
build tools (Strawberry Perl, NASM) into the git-ignored `.deps/`; nothing is installed system-wide. Details: ADR 0001.

## Everyday commands (pnpm)

`package.json` is only a task runner (no JavaScript dependencies); each script calls `scripts/run.mjs`,
a Node script that works on macOS, Linux and Windows. Tasks that do not exist on a host say why.

| Command | What it does | Hosts |
|---|---|---|
| `pnpm dev:desktop` | Build and run the Rust + GPUI desktop app (debug, development app id). Extra flags after `--`, e.g. `pnpm dev:desktop -- --null-audio` | all |
| `pnpm build:desktop` / `pnpm start:desktop` | Release build of the desktop app / run it | all |
| `pnpm build:desktop:mygo [--platform os/arch]` | Build/package the separate Go/MyGo Dev app and collect the complete archive in `releases/`; defaults to the host platform | Windows x64; macOS/Linux with platform core inputs |
| `pnpm release:desktop:mygo` | Build the MyGo release as one fully static EXE, with no runtime library extraction; collect it in `releases/` | Windows x64 |
| `pnpm test:desktop`, `pnpm test:rust` | Desktop workspace tests + lint; Rust binding tests | all |
| `pnpm dev:macos` | Build and open a development copy of the macOS app (own bundle id and data) | macOS |
| `pnpm test:macos` | Unit tests of the shared Apple logic (`apps/apple-shared`) and of the macOS app (`apps/macos`), both | macOS |
| `pnpm build:macos` / `pnpm open:macos` | Bundle the macOS app into `build/macos-app` / open it | macOS |
| `pnpm build:core`, `pnpm test:core` | Core build and tests: unit + live tests (`dev` preset) on macOS/Linux; unit tests (`windows-dev` preset) on Windows | all |
| `pnpm test:core:all` | Core tests under dev, asan and tsan | macOS, Linux |
| `pnpm build:deps:apple [--clean] [slice]` | Build pinned OpenSSL, Opus and PJSIP as static libs for macOS 14, iOS 16 device and iOS simulator (`third_party/install/<slice>/`) | macOS |
| `pnpm build:deps:windows [--clean]` | Build pinned OpenSSL, Opus, SQLite and PJSIP with MSVC x64 (`/MD`) into `third_party/install/windows-x64/` | Windows |
| `pnpm build:core:windows` | Dependencies (if needed), the core (Release) and ONE static `build/desktop/core-windows-x64/DringgCore.lib` for the desktop app and the Rust binding | Windows |
| `pnpm build:core:apps` | Repackage the core after core changes: one `DringgCore.xcframework` (macOS, iOS device, iOS simulator) for the Apple apps, plus the macOS static lib for the desktop app; builds the deps first if needed | macOS |
| `pnpm test:swift:ios` | DringgKit XCTest suite on the iOS simulator (`DRINGG_IT_PASSWORD_1002` set: live echo-call tests too) | macOS |
| `pnpm test:integration`, `pnpm test:linux` | End-to-end suite against the SIP test server; Linux container build | macOS, Linux |
| `pnpm server:up` / `pnpm server:down` | Start / stop the Asterisk test server (Docker) | macOS, Linux |
| `pnpm deps` | Build the pinned PJSIP (Windows: = `build:deps:windows`) | all |
| `pnpm build`, `pnpm test` | Everything the current host can build / test | all |

On Windows the desktop and Rust tasks need `pnpm build:core:windows` first; they set up the MSVC environment
themselves when `cl.exe` is not on `PATH`. What is verified on Windows and what still needs a person at the machine:
`apps/desktop/README.md` ("Windows") and `apps/desktop/WINDOWS-CHECKLIST.md`.

`pnpm release:desktop:mygo` produces `releases/DringgPhone-MyGo-<version>-windows-x64.exe`: the optimized MyGo release,
SIP core and C/C++ runtimes linked into one executable, with embedded resources and no unpacking at startup.
It uses the separate `org.dringg.phone.mygo` release identity and checks for Windows system-library imports only.
The build uses Go 1.27.4, MSVC, 7-Zip and a checksum-pinned portable LLVM 21.1.8 compiler in `.deps/`.
The executable is unsigned; executed build and runtime evidence belongs in `docs/TEST_REPORT.md`.

`pnpm build:desktop:mygo` remains the Dev package workflow. On Windows it uses native PowerShell, Go and MSVC to build
the x64 shared core, validate/package its runtime dependencies and collect `releases/DringgPhone-MyGo-<version>-windows-x64.zip`.
Go builds use the offline module cache. macOS delivery builds
use the standing Developer ID/notarization configuration; Linux and Windows cross-builds require matching core-library
inputs. `pnpm release:collect --kind desktop-mygo-release` collects a verified standalone release;
`--kind desktop-mygo --platform windows/amd64` collects an existing complete Dev package.
See [`apps/desktop-mygo/README.md`](apps/desktop-mygo/README.md) for prerequisites and validation limits.

## License

GPL-3.0-or-later. See `LICENSE` and `docs/architecture/decisions/0005-license.md`.
